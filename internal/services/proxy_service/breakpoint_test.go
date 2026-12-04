package proxyservice

import (
	"bufio"
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/fs"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	rewriteservice "github.com/josexy/flowlens/internal/services/rewrite_service"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
)

func TestBreakpointManagedFramingTransmission(t *testing.T) {
	for _, secure := range []bool{false, true} {
		for _, tc := range []struct {
			name                                          string
			conflict, replace, trailers, stream, ordinary bool
		}{
			{name: "delete", ordinary: true},
			{name: "conflict", conflict: true, ordinary: true},
			{name: "replace-delete", replace: true, ordinary: true},
			{name: "replace-conflict", conflict: true, replace: true, ordinary: true},
			{name: "stream", conflict: true, trailers: true, stream: true},
			{name: "stream-edited", conflict: true, trailers: true, stream: true, ordinary: true},
			{name: "replace-trailers", conflict: true, replace: true, trailers: true, ordinary: true},
		} {
			t.Run(fmt.Sprintf("http2=%v/%s", secure, tc.name), func(t *testing.T) {
				setTestConfigDir(t)
				const prefix, suffix = "data: first\n\n", "data: final\n\n"
				originalRequest := strings.Repeat("x", 388565)
				wantRequest, wantResponse := originalRequest, prefix+suffix
				if tc.replace {
					wantRequest, wantResponse = "edited request", "edited response"
				}
				tail := make(chan struct{})
				releaseTail := sync.OnceFunc(func() { close(tail) })
				defer releaseTail()
				check := func(data []byte, length int64, proto int, blocks []http.HeaderBlock, trailers http.Header, want string, stream bool) {
					t.Helper()
					fields, truncated := initialHeaderFields(blocks)
					wantLength, lengths := int64(len(want)), []string{fmt.Sprint(len(want))}
					var transfer []string
					if stream {
						wantLength, lengths = -1, nil
						if !secure {
							transfer = []string{"chunked"}
						}
					}
					if string(data) != want || length != wantLength || secure != (proto == 2) || truncated || len(fields) == 0 {
						t.Errorf("wire body=%d length=%d proto=%d fields=%v", len(data), length, proto, fields)
					}
					if !slices.Equal(headerValues(fields, "Content-Length"), lengths) || !slices.Equal(headerValues(fields, "Transfer-Encoding"), transfer) {
						t.Errorf("wrong wire framing: %v", fields)
					}
					if tc.ordinary && firstHeaderFieldValue(fields, "X-Ordinary") != "edited" {
						t.Error("ordinary edit lost")
					}
					if stream {
						if len(trailers) != 1 || trailers.Get("X-End") != "final trailer" {
							t.Errorf("live trailer changed: %v", trailers)
						}
					} else {
						if len(trailers) != 0 || len(headerValues(fields, "Trailer")) != 0 {
							t.Errorf("unexpected trailers: %v %v", fields, trailers)
						}
						for _, block := range blocks {
							if block.Kind == http.HeaderBlockTrailer && len(block.Fields) != 0 {
								t.Errorf("old wire trailer survived replacement: %v", block)
							}
						}
					}
				}
				origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					data, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					check(data, r.ContentLength, r.ProtoMajor, http.RequestHeaderBlocks(r), r.Trailer, wantRequest, false)
					w.Header().Set("Content-Type", "text/plain")
					if tc.stream {
						w.Header().Set("Content-Type", "text/event-stream")
					}
					if tc.trailers {
						w.Header().Set("Trailer", "X-End")
					} else {
						w.Header().Set("Content-Length", fmt.Sprint(len(prefix+suffix)))
					}
					_, _ = io.WriteString(w, prefix)
					w.(http.Flusher).Flush()
					if tc.stream {
						select {
						case <-tail:
						case <-r.Context().Done():
							return
						}
					}
					_, _ = io.WriteString(w, suffix)
					if tc.trailers {
						w.Header().Set("X-End", "final trailer")
					}
				}))
				origin.EnableHTTP2 = secure
				if secure {
					origin.StartTLS()
				} else {
					origin.Start()
				}
				t.Cleanup(origin.Close)
				s := newTestProxyService(t, nil)
				b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "framing", URLPattern: "*", BreakRequest: true, BreakResponse: true})
				client := startRecordingTestProxy(t, s)
				client.Transport.(*http.Transport).ForceAttemptHTTP2 = secure
				t.Cleanup(func() { _ = b.Broker.ResolveAll(breakpointservice.Abort) })
				type result struct {
					response *http.Response
					err      error
				}
				received := make(chan result, 1)
				go func() {
					req, _ := http.NewRequest("POST", origin.URL, strings.NewReader(originalRequest))
					req.Header.Set("Content-Type", "text/plain")
					resp, err := client.Do(req)
					received <- result{resp, err}
				}()
				var after uint64
				for _, want := range []string{wantRequest, wantResponse} {
					item := waitBreakpoint(t, b.Broker, after)
					after = item.PauseID
					if item.Phase == breakpointservice.Response && tc.stream && (item.Body.Availability != "streaming" || item.Body.Size != -1) {
						t.Fatalf("stream pre-read or assigned length: %+v", item.Body)
					}
					headers := slices.DeleteFunc(slices.Clone(item.Headers), func(f breakpointservice.HeaderField) bool { return breakpointManagedHeader(f.Name) })
					if tc.conflict {
						headers = conflictingBreakpointFraming(headers)
					}
					if tc.ordinary {
						headers = append(headers, breakpointservice.HeaderField{Name: "X-Ordinary", Value: "edited"})
					}
					// Reject injection without releasing the pause; the corrected draft below succeeds.
					if tc.name == "delete" {
						bad := append(slices.Clone(headers), breakpointservice.HeaderField{Name: "Content-Length", Value: "4\r\nX: injected"})
						if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute, Headers: &bad}); err == nil {
							t.Fatal("accepted injection")
						}
						_, items := b.Broker.List()
						if len(items) != 1 || items[0].PauseID != item.PauseID {
							t.Fatal("invalid decision released the pause")
						}
					}
					d := breakpointservice.Decision{Action: breakpointservice.ExecuteSkipRemaining, Headers: &headers}
					if tc.replace {
						d.Body = textReplacement(want)
					}
					resolved := make(chan error, 1)
					go func() { resolved <- b.Broker.Resolve(item.PauseID, d) }()
					select {
					case err := <-resolved:
						if err != nil {
							t.Fatal(err)
						}
					case <-time.After(time.Second):
						t.Fatal("Execute waited for the withheld stream tail")
					}
				}
				var got result
				select {
				case got = <-received:
				case <-time.After(3 * time.Second):
					t.Fatal("response headers waited for the withheld stream tail")
				}
				if got.err != nil {
					t.Fatal(got.err)
				}
				defer got.response.Body.Close()
				releaseTail()
				data, err := io.ReadAll(got.response.Body)
				if err != nil {
					t.Fatal(err)
				}
				check(data, got.response.ContentLength, got.response.ProtoMajor, http.ResponseHeaderBlocks(got.response), got.response.Trailer, wantResponse, tc.stream)
			})
		}
	}
}

func TestBreakpointRecordingPauseGenerationAndStop(t *testing.T) {
	for _, test := range []struct {
		mode  string
		abort bool
	}{
		{mode: "recording-paused"}, {mode: "clear"}, {mode: "restart-capture"}, {mode: "stop"},
		{mode: "recording-paused", abort: true}, {mode: "clear", abort: true}, {mode: "restart-capture", abort: true},
	} {
		mode := test.mode
		action := breakpointservice.Execute
		if test.abort {
			action = breakpointservice.Abort
		}
		t.Run(mode+"/"+string(action), func(t *testing.T) {
			setTestConfigDir(t)
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
			defer origin.Close()
			s := newTestProxyService(t, nil)
			b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "pause", URLPattern: origin.URL + "/*", BreakRequest: true})
			client := startRecordingTestProxy(t, s)
			t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
			if mode == "recording-paused" {
				setRecordingPause(t, s, true)
			}
			done := make(chan error, 1)
			go func() {
				resp, err := client.Get(origin.URL + "/pause")
				if err == nil {
					_, err = io.ReadAll(resp.Body)
					resp.Body.Close()
				}
				done <- err
			}()
			item := waitBreakpoint(t, b.Broker, 0)
			if mode == "recording-paused" && item.Traffic != nil {
				t.Fatal("recording pause acquired a traffic reference")
			}
			if mode == "clear" || mode == "restart-capture" {
				var err error
				if mode == "clear" {
					err = s.ClearTraffic()
				} else {
					err = s.RestartCapture(false)
				}
				if err != nil {
					t.Fatal(err)
				}
				fresh := s.newTrafficEntry(TrafficEntry{URL: "http://fresh.test/"})
				s.storeTrafficEntry(fresh)
				if item.Traffic == nil || item.Traffic.CaptureGeneration == fresh.captureGeneration {
					t.Fatal("capture generation did not change")
				}
			}
			if mode == "stop" {
				if _, err := s.Stop(); err != nil {
					t.Fatal(err)
				}
			} else if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: action}); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if (err != nil) != (mode == "stop" || test.abort) {
					t.Fatal(mode, err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("exchange did not finish")
			}
			_, pending := b.Broker.List()
			if len(pending) != 0 {
				t.Fatal("queue did not drain")
			}
			entries := s.GetTraffic()
			if mode == "recording-paused" && len(entries) != 0 {
				t.Fatal("recording pause captured traffic")
			}
			if mode == "clear" || mode == "restart-capture" {
				if len(entries) != 1 || entries[0].URL != "http://fresh.test/" || entries[0].BreakpointState != "" {
					t.Fatal("late result resurrected old traffic", entries)
				}
			}
			if test.abort {
				s.trafficBodies.Range(func(_, _ any) bool { t.Error("abort retained unrecorded or obsolete bodies"); return true })
			}
		})
	}
}

func TestBreakpointAbortBodyAvailabilitySurvivesHistory(t *testing.T) {
	for _, phase := range []string{"request", "response"} {
		t.Run(phase, func(t *testing.T) {
			setTestConfigDir(t)
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				io.WriteString(w, "response body")
			}))
			defer origin.Close()
			s := newTestProxyService(t, nil)
			b := attachBreakpointRules(t, s, breakpointservice.Rule{
				Name: "pause", URLPattern: origin.URL + "/*",
				BreakRequest: phase == "request", BreakResponse: phase == "response",
			})
			client := startRecordingTestProxy(t, s)
			t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
			payload := strings.Repeat("x", 23942)
			done := make(chan error, 1)
			go func() {
				resp, err := client.Post(origin.URL+"/pause", "application/octet-stream", strings.NewReader(payload))
				if err == nil {
					resp.Body.Close()
				}
				done <- err
			}()
			item := waitBreakpoint(t, b.Broker, 0)
			if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Abort}); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("aborted exchange succeeded")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("aborted exchange did not finish")
			}
			entry := s.GetTraffic()[0]
			if entry.Error == nil || entry.BreakpointState != "" {
				t.Fatalf("aborted capture = %+v", entry)
			}
			live, err := s.GetTrafficBodyView(entry.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.flushHistoryToDisk(true); err != nil {
				t.Fatal(err)
			}
			historyDir, err := getHistoryStoragePath()
			if err != nil {
				t.Fatal(err)
			}
			file, err := os.Open(filepath.Join(historyDir, fs.GetHBinFileName(s.CurrentHistoryKey())))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			metadata, err := DecodeHistoryMetadata(file)
			if err != nil {
				t.Fatal(err)
			}
			savedEntry, err := DecodeTrafficEntryWithVersion(file, metadata.FormatVersion)
			if err != nil {
				t.Fatal(err)
			}
			if savedEntry.Error == nil || *savedEntry.Request.Metrics != *entry.Request.Metrics || *savedEntry.Response.Metrics != *entry.Response.Metrics {
				t.Fatal("history changed abort error or transport metrics")
			}
			saved, err := DecodeTrafficBodyWithVersion(file, metadata.FormatVersion)
			if err != nil {
				t.Fatal(err)
			}
			for _, view := range []*TrafficBodyView{live, saved} {
				if view.RequestBodyUnavailable || view.ResponseBodyUnavailable != (phase == "request") {
					t.Fatalf("%s abort: live unavailable = %t/%t, saved unavailable = %t/%t", phase,
						live.RequestBodyUnavailable, live.ResponseBodyUnavailable, saved.RequestBodyUnavailable, saved.ResponseBodyUnavailable)
				}
				if view.RequestBody != payload || !view.RequestBodyBinary {
					t.Fatal("abort lost or reclassified the request body")
				}
				if phase == "response" && view.ResponseBody != "response body" {
					t.Fatal("abort lost the response body")
				}
			}
			kind, expected := TrafficExportRequestBody, payload
			if phase == "response" {
				kind, expected = TrafficExportResponseBody, "response body"
			}
			exportPath := filepath.Join(t.TempDir(), "body.bin")
			result, err := s.ExportTraffic(t.Context(), TrafficExportRequest{Kind: kind, Path: exportPath, TargetType: "file", TrafficIDs: []uint64{entry.ID}})
			if err != nil || result.Exported != 1 || result.Skipped != 0 {
				t.Fatal("export retained body", result, err)
			}
			if data, err := os.ReadFile(exportPath); err != nil || string(data) != expected {
				t.Fatal("exported payload changed", err)
			}
			harPath := filepath.Join(t.TempDir(), "abort.har")
			if result, err := s.ExportHAR(HARExportRequest{Path: harPath, TrafficIDs: []uint64{entry.ID}}); err != nil || result.Exported != 1 {
				t.Fatal("export retained HAR", result, err)
			}
			harData, err := os.ReadFile(harPath)
			if err != nil {
				t.Fatal(err)
			}
			var document harEnvelope
			if err := json.Unmarshal(harData, &document); err != nil {
				t.Fatal(err)
			}
			if len(document.Log.Entries) != 1 || document.Log.Entries[0].Request.PostData == nil {
				t.Fatal("HAR lost the retained request body")
			}
			harEntry := document.Log.Entries[0]
			post := harEntry.Request.PostData
			decoded, err := base64.StdEncoding.DecodeString(post.Text)
			if err != nil || post.Encoding != "base64" || string(decoded) != payload {
				t.Fatal("HAR changed the binary request snapshot", err)
			}
			if phase == "response" && (harEntry.Response.Content.Text == nil || *harEntry.Response.Content.Text != "response body") {
				t.Fatal("HAR lost the retained response snapshot")
			}
			if phase == "request" && harEntry.Request.BodySize != -1 || harEntry.Response.BodySize != -1 {
				t.Fatal("HAR fabricated transport body sizes")
			}
			// Exercise the same HBIN body writer and reader used when a settled
			// live entry spills out of the in-memory window.
			spill := newCaptureSpillStore(t.TempDir())
			defer spill.Close()
			inner, err := s.getTrafficBodyViewInner(entry.ID)
			if err != nil {
				t.Fatal(err)
			}
			err = spill.Append(entry, &inner)
			inner.closeReqBodyReaderSafely()
			inner.closeRspBodyReaderSafely()
			if err != nil {
				t.Fatal(err)
			}
			spilled, err := spill.Body(entry.ID)
			if err != nil || spilled.RequestBody != live.RequestBody || spilled.ResponseBody != live.ResponseBody || spilled.RequestBodyUnavailable != live.RequestBodyUnavailable || spilled.ResponseBodyUnavailable != live.ResponseBodyUnavailable {
				t.Fatal("spilling changed retained body", err)
			}
		})
	}
}

func TestBreakpointHTTP2AbortIsolatesSiblingStream(t *testing.T) {
	setTestConfigDir(t)
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	origin.EnableHTTP2 = true
	origin.StartTLS()
	defer origin.Close()
	s := newTestProxyService(t, nil)
	b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "pause", URLPattern: origin.URL + "/pause*", BreakRequest: true})
	client := startRecordingTestProxy(t, s)
	client.Transport.(*http.Transport).ForceAttemptHTTP2 = true
	t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
	done := make(chan error, 1)
	go func() {
		resp, err := client.Get(origin.URL + "/pause")
		if err == nil {
			resp.Body.Close()
		}
		done <- err
	}()
	item := waitBreakpoint(t, b.Broker, 0)
	if item.Protocol != "HTTP/2.0" {
		t.Fatalf("expected HTTP/2: %s", item.Protocol)
	}
	for _, f := range item.Headers {
		if strings.HasPrefix(f.Name, ":") {
			t.Fatal("pseudo-header exposed", f)
		}
	}
	resp, err := client.Get(origin.URL + "/sibling")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(data) != "ok" || resp.ProtoMajor != 2 {
		t.Fatal(resp, string(data), err)
	}
	if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Abort}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("aborted stream succeeded")
	}
	resp, err = client.Get(origin.URL + "/still-alive")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
}

func TestBreakpointRequestEditorExecuteCompletesCapture(t *testing.T) {
	for _, protocol := range []SendRequestProtocol{SendRequestProtocolHTTP1, SendRequestProtocolHTTP2} {
		for _, phase := range []string{"request", "response", "both"} {
			t.Run(string(protocol)+"/"+phase, func(t *testing.T) {
				setTestConfigDir(t)
				origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/plain")
					io.WriteString(w, "ok")
				}))
				origin.EnableHTTP2 = true
				origin.StartTLS()
				defer origin.Close()
				s := newTestProxyService(t, nil)
				b := attachBreakpointRules(t, s, breakpointservice.Rule{
					Name: "pause", URLPattern: origin.URL + "/*",
					BreakRequest: phase != "response", BreakResponse: phase != "request",
				})
				client := startRecordingTestProxy(t, s)
				t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
				proxyURL, err := client.Transport.(*http.Transport).Proxy(nil)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() {
					response, err := s.SendHTTPRequest(t.Context(), SendRequestConfig{
						Protocol: protocol, ProxyMode: SendRequestProxyModeCustom,
						CustomProxy: proxyURL.String(), TimeoutMs: 5000, SkipVerifyTLS: true,
					}, http.MethodGet, origin.URL+"/pause", []HTTPHeaderField{{Name: "accept-encoding", Value: "identity"}}, SendRequestBody{BodyType: SendRequestBodyTypeNone}, nil)
					if err == nil && (response.StatusCode != 200 || response.Body != "ok") {
						err = fmt.Errorf("unexpected response: %+v", response)
					}
					done <- err
				}()
				count := 1
				if phase == "both" {
					count = 2
				}
				var after uint64
				for range count {
					item := waitBreakpoint(t, b.Broker, after)
					after = item.PauseID
					if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute}); err != nil {
						t.Fatal(err)
					}
				}
				select {
				case err := <-done:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(6 * time.Second):
					t.Fatal("request editor send did not finish")
				}
				deadline := time.Now().Add(time.Second)
				for {
					var live *TrafficEntry
					for _, entry := range s.GetTraffic() {
						if len(entry.BreakpointExecutions) == count {
							live = entry
						}
					}
					if live != nil && live.lifecycle.settled() {
						if live.Error != nil || live.Response.Metrics.State != HTTPMessageStateCompleted {
							t.Fatalf("executed capture: error=%+v response=%+v", live.Error, live.Response.Metrics)
						}
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("executed capture did not settle")
					}
					time.Sleep(time.Millisecond)
				}
			})
		}
	}
}

func TestBreakpointRequestEditorSSEDisconnectPreservesResponse(t *testing.T) {
	for _, protocol := range []SendRequestProtocol{SendRequestProtocolHTTP1, SendRequestProtocolHTTP2} {
		for _, phase := range []string{"none", "request", "response", "both"} {
			t.Run(string(protocol)+"/"+phase, func(t *testing.T) {
				setTestConfigDir(t)
				const event = "data: first\n\n"
				origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if phase == "request" || phase == "both" {
						if r.URL.RawQuery != "aaa=bbb" || r.Header.Get("Vvv") != "vvvv" {
							t.Errorf("request edits lost: query=%q headers=%v", r.URL.RawQuery, r.Header)
						}
					}
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, event)
					w.(http.Flusher).Flush()
					<-r.Context().Done()
				}))
				origin.EnableHTTP2 = true
				origin.StartTLS()
				t.Cleanup(origin.Close)
				s := newTestProxyService(t, nil)
				var b *breakpointservice.BreakpointService
				if phase != "none" {
					b = attachBreakpointRules(t, s, breakpointservice.Rule{
						Name: "pause SSE", URLPattern: origin.URL + "/*",
						BreakRequest: phase != "response", BreakResponse: phase != "request",
					})
				}
				client := startRecordingTestProxy(t, s)
				if b != nil {
					t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
				}
				proxyURL, err := client.Transport.(*http.Transport).Proxy(nil)
				if err != nil {
					t.Fatal(err)
				}
				chunks := make(chan string, 8)
				s.emitHTTPRequestEventHook = func(event HTTPRequestStreamEvent) {
					if event.EventType == "chunk" {
						chunks <- string(event.Chunk)
					}
				}
				type sendResult struct {
					response SendRequestResponse
					err      error
				}
				done := make(chan sendResult, 1)
				go func() {
					response, err := s.SendHTTPRequest(t.Context(), SendRequestConfig{
						Protocol: protocol, ProxyMode: SendRequestProxyModeCustom,
						CustomProxy: proxyURL.String(), TimeoutMs: 5000, SkipVerifyTLS: true,
					}, http.MethodGet, origin.URL+"/sse", []HTTPHeaderField{{Name: "accept-encoding", Value: "identity"}}, SendRequestBody{BodyType: SendRequestBodyTypeNone}, nil)
					done <- sendResult{response, err}
				}()
				count := 0
				if phase != "none" {
					count = 1
					if phase == "both" {
						count = 2
					}
				}
				var after uint64
				for range count {
					item := waitBreakpoint(t, b.Broker, after)
					after = item.PauseID
					decision := breakpointservice.Decision{Action: breakpointservice.Execute}
					if item.Phase == breakpointservice.Request {
						query := []breakpointservice.QueryParam{{RowID: 1, Key: "aaa", Value: "bbb", HasEquals: true}}
						headers := append(item.Headers, breakpointservice.HeaderField{Name: "vvv", Value: "vvvv"})
						decision.Query, decision.Headers = &query, &headers
					} else if item.Body.Availability != "streaming" || item.Body.Editable {
						t.Fatalf("SSE was buffered: %+v", item.Body)
					}
					if err := b.Broker.Resolve(item.PauseID, decision); err != nil {
						t.Fatal(err)
					}
				}
				var sent sendResult
				select {
				case sent = <-done:
				case <-time.After(6 * time.Second):
					t.Fatal("SSE did not open after release")
				}
				if sent.err != nil || !sent.response.Streaming || sent.response.StatusCode != 200 {
					t.Fatalf("SSE response=%+v error=%v", sent.response, sent.err)
				}
				t.Cleanup(func() { _ = s.DisconnectHTTPRequestStream(sent.response.StreamSessionID) })
				select {
				case chunk := <-chunks:
					if chunk != event {
						t.Fatalf("SSE chunk = %q", chunk)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("SSE event did not reach request editor")
				}
				if err := s.DisconnectHTTPRequestStream(sent.response.StreamSessionID); err != nil {
					t.Fatal(err)
				}
				deadline := time.Now().Add(2 * time.Second)
				for {
					entries := s.GetTraffic()
					if len(entries) == 1 && entries[0].lifecycle.settled() {
						entry := entries[0]
						if entry.Error != nil || entry.StatusCode != 200 {
							t.Fatalf("disconnect lost SSE response: status=%d error=%+v metrics=%+v", entry.StatusCode, entry.Error, entry.Response.Metrics)
						}
						if (phase == "response" || phase == "both") && entry.Response.Metrics.State != HTTPMessageStateCanceled {
							t.Fatalf("stopped downstream stream was not canceled: %+v", entry.Response.Metrics)
						}
						body, err := s.GetTrafficBodyView(entry.ID)
						if err != nil || body.ResponseBodyUnavailable || body.ResponseBody != event {
							t.Fatalf("received SSE bytes lost after disconnect: body=%+v error=%v", body, err)
						}
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("SSE capture did not settle")
					}
					time.Sleep(time.Millisecond)
				}
			})
		}
	}
}

func TestBreakpointUpstreamTruncatedHeadersReturnBadGateway(t *testing.T) {
	setTestConfigDir(t)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		// An incomplete status line reproduces EOF before a usable response.
		_, _ = rw.WriteString("HTTP/1.1 200")
		_ = rw.Flush()
	}))
	t.Cleanup(origin.Close)
	s := newTestProxyService(t, nil)
	b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "inspect", URLPattern: origin.URL + "/*", BreakRequest: true, BreakResponse: true})
	client := startRecordingTestProxy(t, s)
	t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
	done := make(chan error, 1)
	go func() {
		resp, err := client.Get(origin.URL + "/sse")
		if err == nil {
			defer resp.Body.Close()
			body, readErr := io.ReadAll(resp.Body)
			if readErr != nil || resp.StatusCode != http.StatusBadGateway {
				err = fmt.Errorf("status=%d body=%q error=%v", resp.StatusCode, body, readErr)
			}
		}
		done <- err
	}()
	item := waitBreakpoint(t, b.Broker, 0)
	if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("truncated response did not fail")
	}
	entries := s.GetTraffic()
	if len(entries) != 1 || entries[0].Error == nil {
		t.Fatalf("missing upstream failure: %+v", entries)
	}
	entry := entries[0]
	if !strings.Contains(entry.Error.Error, "upstream connection closed before response headers") || !strings.Contains(entry.Error.Error, "unexpected EOF") || entry.Response.Metrics.State != HTTPMessageStateFailed {
		t.Fatalf("missing EOF stage: error=%+v metrics=%+v", entry.Error, entry.Response.Metrics)
	}
	if entry.StatusCode != 0 {
		t.Fatalf("proxy-generated 502 recorded as origin status: %d", entry.StatusCode)
	}
	_, pending := b.Broker.List()
	if len(pending) != 0 {
		t.Fatal("failed upstream produced a response pause")
	}
}

func TestBreakpointResponseStatusValidation(t *testing.T) {
	var registered []int
	for code := 200; code <= 599; code++ {
		if http.StatusText(code) != "" {
			registered = append(registered, code)
		}
	}
	if !slices.Equal(registered, breakpointservice.EditableStatusCodes) {
		t.Fatalf("editable status codes drifted from xhttp: %v", registered)
	}
	for _, tt := range []struct {
		method         string
		original, next int
		body           *breakpointservice.BodyReplacement
		valid          bool
	}{
		{"HEAD", 200, 200, nil, true}, {"GET", 304, 304, nil, true}, {"GET", 600, 600, nil, true}, {"GET", 209, 209, nil, true},
		{"GET", 200, 103, nil, false}, {"GET", 200, 600, nil, false}, {"GET", 200, 209, nil, false}, {"GET", 200, 306, nil, false},
		{"GET", 200, 204, nil, true}, {"GET", 200, 304, nil, true}, {"GET", 200, 226, nil, true}, {"GET", 209, 200, nil, true},
		{"GET", 204, 200, textReplacement("text"), true}, {"GET", 304, 200, textReplacement("text"), true},
		{"GET", 206, 206, textReplacement("text"), false}, {"GET", 206, 206, &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyNone}, false},
		{"GET", 206, 200, textReplacement("text"), true},
	} {
		t.Run(fmt.Sprintf("%s/%d/%d", tt.method, tt.original, tt.next), func(t *testing.T) {
			req, _ := http.NewRequest(tt.method, "http://example.com/", nil)
			fields := []HTTPHeaderField{{"Content-Type", "text/plain"}, {"Content-Length", "4"}, {"ETag", "old"}}
			resp := &http.Response{StatusCode: tt.original, ContentLength: 4, Body: io.NopCloser(strings.NewReader("body")), Header: rewriteHeaderMap(fields)}
			if tt.original == 204 || tt.original == 304 || tt.method == "HEAD" {
				resp.Body = http.NoBody
			}
			owner, _, err := prepareBreakpointBody(t.Context(), req, resp.Body, resp.ContentLength, fields, false)
			if err != nil {
				t.Fatal(err)
			}
			defer owner.Close()
			m := effectiveHTTPMessage{req: req, resp: resp, result: rewriteResult{fields: fields}, body: owner}
			headers := conflictingBreakpointFraming(breakpointOrdinaryHeaders(fields))
			p, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, StatusCode: &tt.next, Headers: &headers, Body: tt.body})
			if (err == nil) != tt.valid {
				t.Fatal(err)
			}
			if err != nil {
				return
			}
			defer p.Close()
			prepared := p.(*preparedBreakpointDecision)
			if tt.original == tt.next && tt.body == nil && prepared.changed {
				t.Fatal("no-op altered status/body representation")
			}
			if err := m.apply(prepared); err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tt.next {
				t.Fatal(resp.StatusCode)
			}
			if tt.original == tt.next && tt.body == nil && (resp.ContentLength != 4 || resp.Header.Get("Content-Length") != "4") {
				t.Fatal("representation length changed", resp.ContentLength, resp.Header)
			}
			if tt.next != tt.original && (tt.next == 204 || tt.next == 304) && (resp.Body != http.NoBody || resp.Header.Get("Content-Length") != "") {
				t.Fatal("bodyless status retained framing")
			}
		})
	}
}

func TestBreakpointResponseBodyStatusAndHeaderEdits(t *testing.T) {
	for _, test := range []struct {
		name               string
		original, next     int
		oldType, finalType string
		body               *string
	}{
		{"new-json-body", 304, 200, "image/png", "application/json", new(`{"ok":true}`)},
		{"text-over-binary", 200, 200, "image/png", "application/json", new(`{"ok":true}`)},
		{"remove-content-length", 200, 204, "text/plain", "text/plain", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", "http://example.com/", nil)
			fields := []HTTPHeaderField{{"Content-Type", test.oldType}, {"Content-Length", "4"}}
			resp := &http.Response{StatusCode: test.original, ContentLength: 4, Body: io.NopCloser(strings.NewReader("body")), Header: rewriteHeaderMap(fields)}
			if test.original == 304 {
				resp.Body, resp.ContentLength = http.NoBody, 0
			}
			owner, _, err := prepareBreakpointBody(t.Context(), req, resp.Body, resp.ContentLength, fields, false)
			if err != nil {
				t.Fatal(err)
			}
			defer owner.Close()
			m := effectiveHTTPMessage{req: req, resp: resp, result: rewriteResult{fields: fields}, body: owner}
			headers := conflictingBreakpointFraming([]breakpointservice.HeaderField{{Name: "Content-Type", Value: test.finalType}})
			var body *breakpointservice.BodyReplacement
			if test.body != nil {
				body = textReplacement(*test.body)
			}
			p, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, StatusCode: &test.next, Headers: &headers, Body: body})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			if err := m.apply(p.(*preparedBreakpointDecision)); err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != test.next {
				t.Fatal(resp.StatusCode, err)
			}
			if test.body != nil {
				if string(data) != *test.body || resp.Header.Get("Content-Type") != test.finalType || resp.ContentLength != int64(len(*test.body)) {
					t.Fatal("new body was not applied", string(data), resp.Header)
				}
			} else if len(data) != 0 || resp.Header.Get("Content-Length") != "" {
				t.Fatal("bodyless response retained entity/framing")
			}
		})
	}
}

func TestBreakpointBodylessResponseEditsContentEncoding(t *testing.T) {
	encoded, err := encodeDecodedBodyForContentEncoding([]byte("body"), "gzip")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		method         string
		original, next int
	}{{"HEAD", 200, 200}, {"GET", 304, 304}, {"GET", 200, 204}, {"GET", 204, 200}} {
		t.Run(fmt.Sprintf("%s/%d/%d", tt.method, tt.original, tt.next), func(t *testing.T) {
			req, _ := http.NewRequest(tt.method, "http://example.com/", nil)
			fields := []HTTPHeaderField{{"Content-Type", "text/plain"}, {"Content-Encoding", "gzip"}}
			resp := &http.Response{StatusCode: tt.original, Body: http.NoBody, Header: rewriteHeaderMap(fields)}
			if tt.method == "GET" && tt.original == 200 {
				resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(encoded)), int64(len(encoded))
			}
			owner, _, err := prepareBreakpointBody(t.Context(), req, resp.Body, resp.ContentLength, fields, false)
			if err != nil {
				t.Fatal(err)
			}
			defer owner.Close()
			m := effectiveHTTPMessage{req: req, resp: resp, result: rewriteResult{fields: fields}, body: owner}
			headers := conflictingBreakpointFraming([]breakpointservice.HeaderField{{Name: "Content-Type", Value: "text/plain"}})
			p, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, StatusCode: &tt.next, Headers: &headers})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			if err := m.apply(p.(*preparedBreakpointDecision)); err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tt.next || resp.Header.Get("Content-Encoding") != "" || tt.original == tt.next && resp.Header.Get("Content-Length") != "" {
				t.Fatal(resp.StatusCode, resp.Header)
			}
			// A new body after a bodyless status starts as None: empty, not encoded.
			if data, err := io.ReadAll(resp.Body); err != nil || len(data) != 0 || tt.original == 204 && resp.ContentLength != 0 {
				t.Fatal("bodyless transition produced a body", data, err)
			}
		})
	}
}

// breakpointBodyMessage prepares a paused request or response carrying body.
func breakpointBodyMessage(t *testing.T, method string, status int, fields []HTTPHeaderField, body []byte) *effectiveHTTPMessage {
	t.Helper()
	req, _ := http.NewRequest(method, "http://example.com/", nil)
	var stream io.ReadCloser = http.NoBody
	if len(body) > 0 {
		stream = io.NopCloser(bytes.NewReader(body))
	}
	m := &effectiveHTTPMessage{req: req, result: rewriteResult{fields: fields}}
	if status == 0 {
		req.Body, req.ContentLength, req.Header = stream, int64(len(body)), rewriteHeaderMap(fields)
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	} else {
		m.resp = &http.Response{StatusCode: status, Body: stream, ContentLength: int64(len(body)), Header: rewriteHeaderMap(fields)}
	}
	if len(headerValues(fields, "Trailer")) > 0 {
		trailers := http.Header{"X-Old": {"old trailer"}}
		if m.resp == nil {
			req.Trailer = trailers
		} else {
			m.resp.Trailer = trailers
		}
	}
	owner, _, err := prepareBreakpointBody(t.Context(), req, stream, int64(len(body)), fields, status == 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Close() })
	m.body = owner
	return m
}

// executeBreakpointBody validates and applies d, then reads and closes the
// forwarded body.
func executeBreakpointBody(t *testing.T, m *effectiveHTTPMessage, d breakpointservice.Decision) ([]byte, http.Header, int64, error) {
	t.Helper()
	d.Action = breakpointservice.Execute
	p, err := m.validate(t.Context(), d)
	if err != nil {
		return nil, nil, 0, err
	}
	defer p.Close()
	if err := m.apply(p.(*preparedBreakpointDecision)); err != nil {
		t.Fatal(err)
	}
	if p.(*preparedBreakpointDecision).bodyChanged {
		trailers, transfer := m.req.Trailer, m.req.TransferEncoding
		if m.resp != nil {
			trailers, transfer = m.resp.Trailer, m.resp.TransferEncoding
		} else if m.req.GetBody != nil {
			t.Fatal("replacement retained GetBody")
		}
		if len(trailers) != 0 || len(transfer) != 0 {
			t.Fatal("replacement retained actual trailers or transfer encoding")
		}
		for _, name := range []string{"Trailer", "Transfer-Encoding", "ETag", "Digest", "Content-Range"} {
			if len(headerValues(m.result.fields, name)) != 0 {
				t.Fatal("replacement retained stale field", name)
			}
		}
	}
	body, header, length := m.req.Body, m.req.Header, m.req.ContentLength
	if m.resp != nil {
		body, header, length = m.resp.Body, m.resp.Header, m.resp.ContentLength
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	return data, header, length, nil
}

func TestBreakpointBodyReplacementKinds(t *testing.T) {
	files := t.TempDir()
	root := t.TempDir()
	t.Setenv("TMP", root)
	t.Setenv("TEMP", root)
	t.Setenv("TMPDIR", root)
	// Registered first, so it runs after every message owner closes.
	t.Cleanup(func() {
		if leaked, _ := os.ReadDir(root); len(leaked) != 0 {
			t.Error("spool leaked", leaked)
		}
	})
	binary := make([]byte, 256)
	for i := range binary {
		binary[i] = byte(i)
	}
	chosen := filepath.Join(files, "body.png")
	if err := os.WriteFile(chosen, binary, 0o600); err != nil {
		t.Fatal(err)
	}
	none := &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyNone}
	file := func(path string) *breakpointservice.BodyReplacement {
		return &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyFile, FilePath: path}
	}
	for _, status := range []int{0, 200} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			fields := func(encoding ...string) []HTTPHeaderField {
				f := []HTTPHeaderField{{"Content-Type", "text/plain"}, {"Content-Length", "8"}, {"ETag", `"x"`}, {"Digest", "sha-256=abc"}, {"Trailer", "X-Old"}}
				for _, e := range encoding {
					f = append(f, HTTPHeaderField{"Content-Encoding", e})
				}
				return f
			}
			plain := func() *effectiveHTTPMessage {
				return breakpointBodyMessage(t, "POST", status, fields(), []byte("original"))
			}
			encoded := func(encoding ...string) *effectiveHTTPMessage {
				data, err := encodeDecodedBodyForContentEncoding([]byte("original"), strings.Join(encoding, ", "))
				if err != nil {
					t.Fatal(err)
				}
				return breakpointBodyMessage(t, "POST", status, fields(encoding...), data)
			}

			headers := conflictingBreakpointFraming(breakpointOrdinaryHeaders(fields("gzip")))
			data, header, length, err := executeBreakpointBody(t, encoded("gzip"), breakpointservice.Decision{Headers: &headers, Body: none})
			if err != nil || len(data) != 0 || length != 0 || header.Get("Content-Length") != "0" || header.Get("Content-Type") != "text/plain" || header.Get("Content-Encoding") != "gzip" || header.Get("ETag") != "" || header.Get("Digest") != "" {
				t.Fatal("None", data, header, length, err)
			}
			headers = conflictingBreakpointFraming(breakpointOrdinaryHeaders(fields()))
			data, header, length, err = executeBreakpointBody(t, plain(), breakpointservice.Decision{Headers: &headers, Body: textReplacement("replaced text")})
			if err != nil || string(data) != "replaced text" || length != 13 || header.Get("Content-Length") != "13" || header.Get("ETag") != "" {
				t.Fatal("Text", string(data), header, length, err)
			}
			for _, encoding := range [][]string{{"gzip"}, {"gzip", "br"}, {"zstd"}} {
				headers = conflictingBreakpointFraming(breakpointOrdinaryHeaders(fields(encoding...)))
				data, header, length, err = executeBreakpointBody(t, encoded(encoding...), breakpointservice.Decision{Headers: &headers, Body: file(chosen)})
				if err != nil || length != int64(len(data)) || header.Get("Content-Length") != fmt.Sprint(len(data)) || header.Get("Content-Type") != "text/plain" {
					t.Fatal("File", encoding, header, length, err)
				}
				decoded, err := getDecodedReader(io.NopCloser(bytes.NewReader(data)), strings.Join(encoding, ", "))
				if err != nil {
					t.Fatal(err)
				}
				if got, err := io.ReadAll(decoded); err != nil || !bytes.Equal(got, binary) {
					t.Fatal("File bytes were not encoded as decoded content", encoding, err)
				}
				decoded.Close()
			}

			// A file is read at Execute, so a later change is what is sent.
			changing := filepath.Join(files, "changing.txt")
			if err := os.WriteFile(changing, []byte("first"), 0o600); err != nil {
				t.Fatal(err)
			}
			decision := breakpointservice.Decision{Body: file(changing)}
			if err := os.WriteFile(changing, []byte("second version"), 0o600); err != nil {
				t.Fatal(err)
			}
			if data, _, _, err := executeBreakpointBody(t, plain(), decision); err != nil || string(data) != "second version" {
				t.Fatal("file read before Execute", string(data), err)
			}
			if err := os.Truncate(changing, breakpointservice.MaxBodyBytes+1); err != nil {
				t.Fatal(err)
			}

			png := []breakpointservice.HeaderField{{Name: "Content-Type", Value: "image/png"}, {Name: "Content-Length", Value: "8"}, {Name: "ETag", Value: `"x"`}, {Name: "Digest", Value: "sha-256=abc"}}
			for name, d := range map[string]breakpointservice.Decision{
				"empty path":           {Body: file("")},
				"missing file":         {Body: file(filepath.Join(files, "missing"))},
				"directory":            {Body: file(files)},
				"grown after choice":   {Body: file(changing)},
				"binary final type":    {Headers: &png, Body: textReplacement("text")},
				"invalid UTF-8":        {Body: textReplacement("\xff")},
				"NUL byte":             {Body: textReplacement("a\x00b")},
				"unknown body kind":    {Body: &breakpointservice.BodyReplacement{Kind: "form"}},
				"unsupported encoding": {Headers: &[]breakpointservice.HeaderField{{Name: "Content-Type", Value: "text/plain"}, {Name: "Content-Length", Value: "8"}, {Name: "Content-Encoding", Value: "compress"}}, Body: textReplacement("text")},
			} {
				m := plain()
				if _, _, _, err := executeBreakpointBody(t, m, d); err == nil {
					t.Fatal("invalid replacement accepted:", name)
				}
				if forward, err := io.ReadAll(m.body.forward); err != nil || string(forward) != "original" {
					t.Fatal("rejected replacement changed the paused body", name, string(forward), err)
				}
			}

			// Text needs only a text final Content-Type, whatever the original was.
			json := []breakpointservice.HeaderField{{Name: "Content-Type", Value: "application/json"}, {Name: "Content-Length", Value: "8"}}
			binaryOriginal := breakpointBodyMessage(t, "POST", status, []HTTPHeaderField{{"Content-Type", "image/png"}, {"Content-Length", "8"}}, binary[:8])
			if binaryOriginal.body.info.Editable || binaryOriginal.body.info.Availability != "available" {
				t.Fatal(binaryOriginal.body.info)
			}
			if data, header, _, err := executeBreakpointBody(t, binaryOriginal, breakpointservice.Decision{Headers: &json, Body: textReplacement(`{"ok":true}`)}); err != nil || string(data) != `{"ok":true}` || header.Get("Content-Type") != "application/json" {
				t.Fatal("Text over binary original", string(data), err)
			}
			binaryOriginal = breakpointBodyMessage(t, "POST", status, []HTTPHeaderField{{"Content-Type", "image/png"}, {"Content-Length", "8"}}, binary[:8])
			if _, _, _, err := executeBreakpointBody(t, binaryOriginal, breakpointservice.Decision{Body: textReplacement("text")}); err == nil {
				t.Fatal("Text accepted with a binary final Content-Type")
			}
		})
	}

	// Oversized files are refused before reading, and oversized output after encoding.
	large := filepath.Join(files, "large.bin")
	if err := os.WriteFile(large, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(large, breakpointservice.MaxBodyBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := executeBreakpointBody(t, breakpointBodyMessage(t, "POST", 0, nil, []byte("x")), breakpointservice.Decision{Body: file(large)}); err == nil || !strings.Contains(err.Error(), "8 MiB") {
		t.Fatal("oversized file accepted", err)
	}
	random := make([]byte, breakpointservice.MaxBodyBytes)
	_, _ = cryptorand.Read(random)
	incompressible := filepath.Join(files, "random.bin")
	if err := os.WriteFile(incompressible, random, 0o600); err != nil {
		t.Fatal(err)
	}
	gzipped := breakpointBodyMessage(t, "POST", 0, []HTTPHeaderField{{"Content-Encoding", "gzip"}}, []byte("x"))
	if _, _, _, err := executeBreakpointBody(t, gzipped, breakpointservice.Decision{Body: file(incompressible)}); err == nil || !strings.Contains(err.Error(), "encoded body exceeds 8 MiB") {
		t.Fatal("oversized encoded output accepted", err)
	}
	if data, _, length, err := executeBreakpointBody(t, breakpointBodyMessage(t, "POST", 0, nil, []byte("x")), breakpointservice.Decision{Body: file(incompressible)}); err != nil || length != breakpointservice.MaxBodyBytes || !bytes.Equal(data, random) {
		t.Fatal("8 MiB file rejected", length, err)
	}

	// Unbuffered and bodyless messages cannot be replaced; TRACE carries no body.
	stream := breakpointBodyMessage(t, "GET", 200, []HTTPHeaderField{{"Content-Type", "text/event-stream"}}, []byte("data: x\n\n"))
	if _, _, _, err := executeBreakpointBody(t, stream, breakpointservice.Decision{Body: none}); err == nil {
		t.Fatal("streaming body replaced")
	}
	head := breakpointBodyMessage(t, "HEAD", 200, []HTTPHeaderField{{"Content-Type", "text/plain"}}, nil)
	if _, _, _, err := executeBreakpointBody(t, head, breakpointservice.Decision{Body: textReplacement("x")}); err == nil {
		t.Fatal("HEAD response body replaced")
	}
	trace := "TRACE"
	for _, tt := range []struct {
		method string
		body   string
		d      breakpointservice.Decision
		valid  bool
	}{
		{"POST", "body", breakpointservice.Decision{Method: &trace}, false},
		{"POST", "body", breakpointservice.Decision{Method: &trace, Body: none}, true},
		{"GET", "", breakpointservice.Decision{Method: &trace}, true},
		{"TRACE", "", breakpointservice.Decision{Body: textReplacement("x")}, false},
		{"TRACE", "", breakpointservice.Decision{Body: file(chosen)}, false},
		{"TRACE", "client body", breakpointservice.Decision{}, true},
	} {
		m := breakpointBodyMessage(t, tt.method, 0, []HTTPHeaderField{{"Content-Type", "text/plain"}}, []byte(tt.body))
		if _, _, _, err := executeBreakpointBody(t, m, tt.d); (err == nil) != tt.valid {
			t.Fatal("TRACE body rule", tt.method, tt.body, err)
		}
	}

	if data, err := os.ReadFile(chosen); err != nil || !bytes.Equal(data, binary) {
		t.Fatal("chosen file changed", err)
	}
}

type breakpointDrainReader struct {
	io.Reader
	drain func()
}

func (r *breakpointDrainReader) Read(p []byte) (int, error) {
	if r.drain != nil {
		drain := r.drain
		r.drain = nil
		drain()
	}
	return r.Reader.Read(p)
}

func TestBreakpointPreparingDrainDoesNotPause(t *testing.T) {
	for _, response := range []bool{false, true} {
		t.Run(fmt.Sprint(response), func(t *testing.T) {
			s := newTestProxyService(t, nil)
			b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "pause", URLPattern: "*", BreakRequest: true, BreakResponse: true})
			req, _ := http.NewRequest("POST", "http://example.com/", nil)
			body := io.NopCloser(&breakpointDrainReader{Reader: strings.NewReader("body"), drain: func() {
				state, err := b.GetState(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if _, err := b.DisableAndResolveAll(breakpointservice.Execute, state.Revision); err != nil {
					t.Fatal(err)
				}
			}})
			m := effectiveHTTPMessage{req: req, result: rewriteResult{fields: []HTTPHeaderField{{"Content-Type", "text/plain"}}}}
			if response {
				m.resp = &http.Response{StatusCode: 200, Body: body, ContentLength: 4}
			} else {
				req.Body, req.ContentLength = body, 4
			}
			entry := s.newTrafficEntry(TrafficEntry{URL: req.URL.String(), Request: &HTTPMessage{}, Response: &HTTPMessage{}})
			x := newCaptureExchange(s, t.Context(), entry)
			published := 0
			s.emitTrafficHook = func(entry *TrafficEntry) {
				published++
				if entry.BreakpointState != "" {
					t.Errorf("preparing drain published Paused: %s", entry.BreakpointState)
				}
			}
			paused, err := s.runBreakpoints(t.Context(), &m, b.Snapshot().Match(req.Method, req.URL.String()), req.Method, req.URL.String(), x)
			if err != nil || paused {
				t.Fatalf("preparing drain reported paused=%v: %v", paused, err)
			}
			if published == 0 || len(entry.BreakpointExecutions) != 1 || entry.BreakpointExecutions[0].WaitDurationMicros != 0 {
				t.Fatalf("preparing drain lost execution or fabricated wait: %+v", entry.BreakpointExecutions)
			}
			forward := m.req.Body
			if response {
				forward = m.resp.Body
			}
			defer forward.Close()
			data, err := io.ReadAll(forward)
			if err != nil || string(data) != "body" {
				t.Fatalf("preparing drain lost body: %q %v", data, err)
			}
		})
	}
}

func TestBreakpointTrafficPatchIncludesStateAndExecutions(t *testing.T) {
	entry := &TrafficEntry{ID: 1, BreakpointState: "request", BreakpointExecutions: []BreakpointExecution{{RuleName: "pause", Outcome: "executed"}}}
	patch := newTrafficPatch(entry)
	entry.BreakpointState = ""
	if patch.BreakpointState == nil || *patch.BreakpointState != "request" || len(patch.BreakpointExecutions) != 1 || patch.BreakpointExecutions[0].RuleName != "pause" {
		t.Fatal("patch omitted or aliased breakpoint state", patch)
	}
	cleared := newTrafficPatch(entry)
	if cleared.BreakpointState == nil || *cleared.BreakpointState != "" {
		t.Fatal("patch cannot clear paused state")
	}
}

func textReplacement(text string) *breakpointservice.BodyReplacement {
	return &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyText, Text: text}
}

func attachBreakpointRules(t *testing.T, s *ProxyService, rules ...breakpointservice.Rule) *breakpointservice.BreakpointService {
	t.Helper()
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "breakpoints.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	b := breakpointservice.New(db)
	t.Cleanup(func() { b.Shutdown() })
	if err := b.Load(); err != nil {
		t.Fatal(err)
	}
	st, err := b.GetState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range rules {
		if rule.Method == "" {
			rule.Method = "ALL"
		}
		st, err = b.SaveRule(rule, st.Revision)
		if err != nil {
			t.Fatal(err)
		}
		st, err = b.SetRuleEnabled(st.Rules[len(st.Rules)-1].ID, true, st.Revision)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.SetEnabled(true, st.Revision); err != nil {
		t.Fatal(err)
	}
	SetBreakpointService(s, b)
	return b
}
func waitBreakpoint(t *testing.T, b *breakpointservice.Broker, after uint64) breakpointservice.Pending {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, items := b.List()
		for _, item := range items {
			if item.PauseID > after {
				return item
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("breakpoint did not arrive")
	return breakpointservice.Pending{}
}

func TestBreakpointsFollowRewriteAndPreserveSequentialEdits(t *testing.T) {
	const escapedPath = "/caf%C3%A9/edited%2Fpath"
	for _, secure := range []bool{false, true} {
		t.Run(fmt.Sprint(secure), func(t *testing.T) {
			setTestConfigDir(t)
			origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect did not take effect") }))
			origin.EnableHTTP2 = secure
			if secure {
				origin.StartTLS()
			} else {
				origin.Start()
			}
			defer origin.Close()
			target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, err := io.ReadAll(r.Body)
				if err != nil || string(data) != "edited request" || r.URL.RawQuery != "keep=%2f&bare&&q=a+b" || r.Header.Get("X-Test") != "second" {
					t.Errorf("upstream: %s %q %v %v", r.URL, data, r.Header, err)
				}
				// The edited method and typed raw path reach the rewrite target with its Host.
				if r.Method != "PUT" || r.URL.EscapedPath() != escapedPath || r.Host != r.Context().Value(http.LocalAddrContextKey).(net.Addr).String() || secure != (r.ProtoMajor == 2) {
					t.Errorf("upstream request line: %s %s %s host=%s", r.Proto, r.Method, r.URL.EscapedPath(), r.Host)
				}
				w.Header().Set("Content-Type", "text/plain")
				w.Header().Set("Etag", "old")
				io.WriteString(w, "origin")
			}))
			target.EnableHTTP2 = secure
			if secure {
				target.StartTLS()
			} else {
				target.Start()
			}
			defer target.Close()
			redirect := rewriteTestRule(rewriteservice.ActionRedirect)
			redirect.URLPattern = origin.URL + "/*"
			redirect.Action.TargetURL = target.URL + "/${1}"
			response := rewriteTestRule(rewriteservice.ActionResponse)
			response.URLPattern = redirect.URLPattern
			response.Action.Body = rewriteservice.BodyAction{Mode: "replace", Text: "rewritten response"}
			s := newRewriteTestService(t, redirect, response)
			b := attachBreakpointRules(t, s,
				breakpointservice.Rule{Name: "first", URLPattern: redirect.URLPattern, BreakRequest: true, BreakResponse: true},
				breakpointservice.Rule{Name: "second", URLPattern: redirect.URLPattern, BreakRequest: true},
			)
			client := startRecordingTestProxy(t, s)
			client.Transport.(*http.Transport).ForceAttemptHTTP2 = secure
			client.Timeout = 5 * time.Second
			done := make(chan error, 1)
			go func() {
				req, _ := http.NewRequest("POST", origin.URL+"/path?keep=%2f&bare&&q=old", strings.NewReader("request"))
				req.Header.Set("Content-Type", "text/plain")
				resp, err := client.Do(req)
				if err == nil {
					defer resp.Body.Close()
					data, readErr := io.ReadAll(resp.Body)
					err = readErr
					if string(data) != "edited response" || resp.StatusCode != 201 || resp.Header.Get("Etag") != "" {
						err = errors.New("wrong final response")
					}
				}
				done <- err
			}()
			first := waitBreakpoint(t, b.Broker, 0)
			if first.OriginalURL == first.URL || !strings.HasPrefix(first.URL, target.URL) || first.RuleIndex != 1 || first.RuleCount != 2 || first.Method != "POST" || first.OriginalMethod != "POST" || first.Path != "/path" {
				t.Fatal(first)
			}
			rows := first.Query
			rows[3].Value = "a b"
			headers := append(conflictingBreakpointFraming(first.Headers), breakpointservice.HeaderField{Name: "X-Test", Value: "first"}, breakpointservice.HeaderField{Name: "X-Repeat", Value: "one"}, breakpointservice.HeaderField{Name: "x-repeat", Value: ""})
			body, method, path := "edited request", "PUT", "/caf\u00e9/edited%2Fpath"
			if err := b.Broker.Resolve(first.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute, Method: &method, Path: &path, Query: &rows, Headers: &headers, Body: textReplacement(body)}); err != nil {
				t.Fatal(err)
			}
			second := waitBreakpoint(t, b.Broker, first.PauseID)
			loaded, err := b.Broker.ReadBody(t.Context(), second.PauseID)
			if err != nil || string(loaded) != body || second.URL != target.URL+escapedPath+"?keep=%2f&bare&&q=a+b" || second.Method != "PUT" || second.OriginalMethod != "POST" || second.Path != escapedPath {
				t.Fatal(second, string(loaded), err)
			}
			if entries := s.GetTraffic(); len(entries) != 1 || entries[0].Method != "PUT" || entries[0].URL != second.URL {
				t.Fatal("traffic entry missed the edited request line", entries[0].Method, entries[0].URL)
			}
			wantHeaders := slices.DeleteFunc(slices.Clone(first.Headers), func(f breakpointservice.HeaderField) bool { return breakpointManagedHeader(f.Name) })
			wantHeaders = append(wantHeaders, breakpointservice.HeaderField{Name: "X-Test", Value: "first"}, breakpointservice.HeaderField{Name: "X-Repeat", Value: "one"}, breakpointservice.HeaderField{Name: "x-repeat", Value: ""}, breakpointservice.HeaderField{Name: "Content-Length", Value: fmt.Sprint(len(body))})
			if !slices.Equal(second.Headers, wantHeaders) {
				t.Fatalf("next pause did not retain effective layout: got %v want %v", second.Headers, wantHeaders)
			}
			headers = conflictingBreakpointFraming(second.Headers)
			for i := range headers {
				if strings.EqualFold(headers[i].Name, "X-Test") {
					headers[i].Value = "second"
				}
			}
			if err := b.Broker.Resolve(second.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute, Headers: &headers}); err != nil {
				t.Fatal(err)
			}
			res := waitBreakpoint(t, b.Broker, second.PauseID)
			loaded, err = b.Broker.ReadBody(t.Context(), res.PauseID)
			if err != nil || string(loaded) != "rewritten response" || res.Phase != breakpointservice.Response || res.Method != "PUT" || res.OriginalMethod != "POST" {
				t.Fatal(res, string(loaded), err)
			}
			entries := s.GetTraffic()
			if len(entries) != 1 || entries[0].BreakpointState != "response" || entries[0].Response.Metrics.State == HTTPMessageStateCompleted || entries[0].lifecycle.settled() {
				t.Fatalf("premature response settlement: %+v", entries)
			}
			status := 201
			body = "edited response"
			headers = conflictingBreakpointFraming(res.Headers)
			if err := b.Broker.Resolve(res.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute, StatusCode: &status, Headers: &headers, Body: textReplacement(body)}); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				entries = s.GetTraffic()
				if entries[0].lifecycle.settled() {
					break
				}
				time.Sleep(time.Millisecond)
			}
			entry := entries[0]
			for _, message := range []*HTTPMessage{entry.Request, entry.Response} {
				length := len("edited request")
				if message == entry.Response {
					length = len("edited response")
				}
				if message.HeadersTruncated || message.HeaderOrderUnavailable || len(headerValues(message.HeaderFields, "Transfer-Encoding")) != 0 || len(headerValues(message.HeaderFields, "Trailer")) != 0 || !slices.Equal(headerValues(message.HeaderFields, "Content-Length"), []string{fmt.Sprint(length)}) {
					t.Fatal("capture retained draft framing or lost metadata", message.HeaderFields)
				}
			}
			if !slices.Equal(headerValues(entry.Request.HeaderFields, "X-Repeat"), []string{"one", ""}) || firstHeaderFieldValue(entry.Request.HeaderFields, "X-Test") != "second" {
				t.Fatal("capture lost ordinary edits", entry.Request.HeaderFields)
			}
			if entry.BreakpointState != "" || len(entry.BreakpointExecutions) != 3 || entry.ResponseMetricsSource != "downstream" || entry.Response.Metrics.State != HTTPMessageStateCompleted || entry.Method != "PUT" || entry.Path != "/caf\u00e9/edited/path" {
				t.Fatalf("final capture: %+v", entry)
			}
		})
	}
}

func TestBreakpointBodyBoundsAndSpoolOwnership(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMP", root)
	t.Setenv("TEMP", root)
	t.Setenv("TMPDIR", root)
	for _, request := range []bool{true, false} {
		data := strings.Repeat("x", breakpointservice.MaxBodyBytes+4)
		req, _ := http.NewRequest("POST", "http://example.com", io.NopCloser(strings.NewReader(data)))
		owner, skip, err := prepareBreakpointBody(t.Context(), req, req.Body, -1, []HTTPHeaderField{{"Content-Type", "text/plain"}}, request)
		if err != nil || skip != request || owner.info.Editable || owner.info.Availability != "too_large" {
			t.Fatal(owner, skip, err)
		}
		forwarded, err := io.ReadAll(owner.forward)
		if err != nil || string(forwarded) != data {
			t.Fatal("stitched body lost bytes", err)
		}
		if err := owner.Close(); err != nil {
			t.Fatal(err)
		}
		files, _ := os.ReadDir(root)
		if len(files) != 0 {
			t.Fatal("spool leaked", files)
		}
	}
	for _, encoding := range []string{"gzip", "br", "gzip, br", "deflate", "zstd", "snappy"} {
		encoded, err := encodeDecodedBodyForContentEncoding([]byte("original"), encoding)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest("POST", "http://example.com", bytes.NewReader(encoded))
		fields := []HTTPHeaderField{{"Content-Type", "text/plain"}}
		for _, token := range strings.Split(encoding, ",") {
			fields = append(fields, HTTPHeaderField{"Content-Encoding", strings.TrimSpace(token)})
		}
		owner, _, err := prepareBreakpointBody(t.Context(), req, req.Body, req.ContentLength, fields, true)
		if err != nil || !owner.info.Editable {
			t.Fatal(encoding, owner.info, err)
		}
		reader, err := owner.Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := io.ReadAll(reader)
		reader.Close()
		if err != nil || string(decoded) != "original" {
			t.Fatal(encoding, string(decoded), err)
		}
		owner.Close()
		result, _, err := prepareBreakpointReplacement(t.Context(), strings.NewReader("edited"), encoding)
		if err != nil {
			t.Fatal(err)
		}
		decodedReader, err := getDecodedReader(result, encoding)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err = io.ReadAll(decodedReader)
		decodedReader.Close()
		result.Close()
		if err != nil || string(decoded) != "edited" {
			t.Fatal(encoding, string(decoded), err)
		}
	}
	// Changing Content-Encoding re-encodes any decoded original, binary included.
	binary := []byte{0x89, 'P', 'N', 'G', 0, 1, 2, 0xff}
	gzipped, err := encodeDecodedBodyForContentEncoding(binary, "gzip")
	if err != nil {
		t.Fatal(err)
	}
	fields := func(encoding string) []HTTPHeaderField {
		return []HTTPHeaderField{{"Content-Type", "application/octet-stream"}, {"Content-Encoding", encoding}, {"Content-Length", fmt.Sprint(len(gzipped))}, {"Trailer", "X-Old"}, {"Digest", "old"}}
	}
	headers := func(encoding string) *[]breakpointservice.HeaderField {
		h := []breakpointservice.HeaderField{{Name: "Content-Type", Value: "application/octet-stream"}, {Name: "Content-Length", Value: fmt.Sprint(len(gzipped))}}
		if encoding != "" {
			h = append(h, breakpointservice.HeaderField{Name: "Content-Encoding", Value: encoding})
		}
		h = conflictingBreakpointFraming(h)
		return &h
	}
	for _, status := range []int{0, 200} {
		for _, encoding := range []string{"", "br"} {
			m := breakpointBodyMessage(t, "POST", status, fields("gzip"), gzipped)
			if m.body.info.Editable || !m.body.decodedOK {
				t.Fatal("binary body was not decoded", m.body.info)
			}
			data, header, length, err := executeBreakpointBody(t, m, breakpointservice.Decision{Headers: headers(encoding)})
			if err != nil || length != int64(len(data)) || header.Get("Content-Encoding") != encoding {
				t.Fatal("binary re-encode", encoding, header, err)
			}
			decoded, err := getDecodedReader(io.NopCloser(bytes.NewReader(data)), encoding)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := io.ReadAll(decoded); err != nil || !bytes.Equal(got, binary) {
				t.Fatal("binary payload changed", got, err)
			}
			decoded.Close()
		}
		// Undecodable, unsupported, and unbuffered originals keep their encoding.
		for name, m := range map[string]*effectiveHTTPMessage{
			"undecodable": breakpointBodyMessage(t, "POST", status, fields("gzip"), []byte("not gzip")),
			"unsupported": breakpointBodyMessage(t, "POST", status, fields("compress"), []byte("compressed")),
		} {
			if m.body.decodedOK || m.body.info.Availability != "available" {
				t.Fatal(name, m.body.info)
			}
			if _, _, _, err := executeBreakpointBody(t, m, breakpointservice.Decision{Headers: headers("")}); err == nil {
				t.Fatal("encoding change accepted for", name)
			}
			// A replacement does not need the original decoded.
			text := breakpointservice.BodyReplacement{Kind: breakpointservice.BodyText, Text: "replaced"}
			plain := []breakpointservice.HeaderField{{Name: "Content-Type", Value: "text/plain"}}
			if data, _, _, err := executeBreakpointBody(t, m, breakpointservice.Decision{Headers: &plain, Body: &text}); err != nil || string(data) != "replaced" {
				t.Fatal("replacement of", name, string(data), err)
			}
		}
		// An empty original stays empty, like None.
		if data, header, _, err := executeBreakpointBody(t, breakpointBodyMessage(t, "POST", status, fields("gzip")[:2], nil), breakpointservice.Decision{Headers: headers("")}); err != nil || len(data) != 0 || header.Get("Content-Encoding") != "" {
			t.Fatal("empty body re-encoded", data, err)
		}
	}
	stream := breakpointBodyMessage(t, "GET", 200, []HTTPHeaderField{{"Content-Type", "text/event-stream"}, {"Content-Encoding", "gzip"}}, gzipped)
	if _, _, _, err := executeBreakpointBody(t, stream, breakpointservice.Decision{Headers: &[]breakpointservice.HeaderField{{Name: "Content-Type", Value: "text/event-stream"}}}); err == nil {
		t.Fatal("encoding change accepted for an unbuffered body")
	}
	stream.body.Close()
	files, _ := os.ReadDir(root)
	if len(files) != 0 {
		t.Fatal("spool leaked", files)
	}

	// A File preparation spools above 4 MiB. Every discarded preparation and
	// every outcome deletes that spool and never touches the chosen file.
	chosen := filepath.Join(t.TempDir(), "large.txt")
	content := bytes.Repeat([]byte("0123456789abcdef"), 5<<20/16)
	if err := os.WriteFile(chosen, content, 0o600); err != nil {
		t.Fatal(err)
	}
	fileBody := &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyFile, FilePath: chosen}
	trace := "TRACE"
	direct := breakpointBodyMessage(t, "POST", 0, []HTTPHeaderField{{"Content-Type", "text/plain"}}, []byte("body"))
	prepared, err := direct.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, Body: fileBody})
	if err != nil {
		t.Fatal(err)
	}
	if spooled, _ := os.ReadDir(root); !slices.ContainsFunc(spooled, func(e os.DirEntry) bool { return strings.HasPrefix(e.Name(), "flowlens-breakpoint-edited-") }) {
		t.Fatal("large File body was not spooled", spooled)
	}
	// The broker closes a preparation that lost to cancellation, a bulk action, or shutdown.
	prepared.Close()
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := direct.validate(canceled, breakpointservice.Decision{Action: breakpointservice.Execute, Body: fileBody}); err == nil {
		t.Fatal("canceled File preparation succeeded")
	}
	direct.body.Close()
	if leaked, _ := os.ReadDir(root); len(leaked) != 0 {
		t.Fatal("discarded File preparation leaked", leaked)
	}
	s := newTestProxyService(t, nil)
	b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "pause", URLPattern: "*", BreakRequest: true})
	var last uint64
	for _, outcome := range []string{"execute", "abort", "disconnect", "stop"} {
		ctx, cancel := context.WithCancel(t.Context())
		req, _ := http.NewRequestWithContext(ctx, "POST", "http://example.com/", strings.NewReader("body"))
		m := &effectiveHTTPMessage{req: req, result: rewriteResult{fields: []HTTPHeaderField{{"Content-Type", "text/plain"}, {"Content-Length", "4"}}}}
		done := make(chan error, 1)
		go func() {
			_, err := s.runBreakpoints(ctx, m, b.Snapshot().Match(req.Method, req.URL.String()), req.Method, req.URL.String(), nil)
			done <- err
		}()
		item := waitBreakpoint(t, b.Broker, last)
		last = item.PauseID
		// A rejected preparation is superseded by the next Execute.
		if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute, Method: &trace, Body: fileBody}); err == nil {
			t.Fatal("TRACE with a File body accepted")
		}
		if spooled, _ := os.ReadDir(root); slices.ContainsFunc(spooled, func(e os.DirEntry) bool { return strings.HasPrefix(e.Name(), "flowlens-breakpoint-edited-") }) {
			t.Fatal("rejected File preparation kept its spool", spooled)
		}
		switch outcome {
		case "execute":
			if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute, Body: fileBody}); err != nil {
				t.Fatal(err)
			}
		case "abort":
			if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Abort}); err != nil {
				t.Fatal(err)
			}
		case "disconnect":
			cancel()
		case "stop":
			b.Broker.Shutdown()
		}
		if err := <-done; (err == nil) != (outcome == "execute") {
			t.Fatal(outcome, err)
		}
		if outcome == "execute" {
			data, err := io.ReadAll(m.req.Body)
			m.req.Body.Close()
			if err != nil || !bytes.Equal(data, content) || m.req.ContentLength != int64(len(content)) {
				t.Fatal("File body not forwarded", len(data), err)
			}
		}
		cancel()
		if leaked, _ := os.ReadDir(root); len(leaked) != 0 {
			t.Fatal(outcome, "leaked spool", leaked)
		}
	}
	if data, err := os.ReadFile(chosen); err != nil || !bytes.Equal(data, content) {
		t.Fatal("chosen file changed or deleted", err)
	}
}

func TestBreakpointValidationDoesNotMutateRequest(t *testing.T) {
	req, _ := http.NewRequest("POST", "http://example.com/path?keep=%2f&bare&&x=1", strings.NewReader("body"))
	fields := []HTTPHeaderField{{"Host", "example.com"}, {"Content-Type", "text/plain"}, {"Content-Length", "4"}}
	owner, _, err := prepareBreakpointBody(t.Context(), req, req.Body, 4, fields, true)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	m := effectiveHTTPMessage{req: req, result: rewriteResult{fields: fields}, body: owner, query: breakpointservice.ParseQuery(req.URL.RawQuery)}
	for _, headers := range [][]breakpointservice.HeaderField{
		{{Name: ":path", Value: "/bad"}}, {{Name: "Bad Name", Value: "x"}}, {{Name: "X", Value: "x\r\ny"}}, {{Name: "Host", Value: "evil/path"}}, {{Name: "Host", Value: "x:99999"}},
	} {
		if _, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, Headers: &headers}); err == nil {
			t.Fatal("invalid headers accepted", headers)
		}
		if req.URL.RawQuery != "keep=%2f&bare&&x=1" || req.Host != "example.com" {
			t.Fatal("validation mutated request")
		}
	}
	chosen := filepath.Join(t.TempDir(), "body.txt")
	if err := os.WriteFile(chosen, []byte("file body"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, d := range []breakpointservice.Decision{
		{Body: &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyFile, FilePath: filepath.Join(filepath.Dir(chosen), "missing")}},
		{Body: &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyFile, FilePath: filepath.Dir(chosen)}},
		{Headers: &[]breakpointservice.HeaderField{{Name: "Bad Name", Value: "x"}}, Body: &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyFile, FilePath: chosen}},
		{Method: new("TRACE"), Body: &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyFile, FilePath: chosen}},
	} {
		d.Action = breakpointservice.Execute
		if _, err := m.validate(t.Context(), d); err == nil {
			t.Fatal("invalid File decision accepted")
		}
		if req.Method != "POST" || req.URL.RawQuery != "keep=%2f&bare&&x=1" || req.ContentLength != 4 {
			t.Fatal("File validation mutated request")
		}
	}
	if data, err := os.ReadFile(chosen); err != nil || string(data) != "file body" {
		t.Fatal("chosen file changed", err)
	}
	rows := breakpointservice.ParseQuery(req.URL.RawQuery)
	rows[3].Value = "two words"
	prepared, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, Query: &rows})
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	if prepared.(*preparedBreakpointDecision).rawQuery != "keep=%2f&bare&&x=two+words" {
		t.Fatal("raw query changed")
	}
	if req.URL.RawQuery != "keep=%2f&bare&&x=1" {
		t.Fatal("validation committed early")
	}
	if forward, err := io.ReadAll(owner.forward); err != nil || string(forward) != "body" {
		t.Fatal("validation consumed the paused body", string(forward), err)
	}
}

func TestBreakpointRequestLineValidation(t *testing.T) {
	for _, major := range []int{1, 2} {
		t.Run(fmt.Sprintf("HTTP/%d", major), func(t *testing.T) {
			message := func(t *testing.T, method string) effectiveHTTPMessage {
				t.Helper()
				req, _ := http.NewRequest(method, "https://example.com/old%2Fpath?keep=%2f&x=1", nil)
				req.Proto, req.ProtoMajor, req.ProtoMinor = "HTTP/1.1", 1, 1
				fields := []HTTPHeaderField{{"Host", "example.com"}, {"Accept", "*/*"}}
				if major == 2 {
					req.Proto, req.ProtoMajor, req.ProtoMinor = "HTTP/2.0", 2, 0
					fields = []HTTPHeaderField{{":method", method}, {":scheme", "https"}, {":authority", "example.com"}, {":path", req.URL.RequestURI()}, {"accept", "*/*"}}
				}
				owner, _, err := prepareBreakpointBody(t.Context(), req, req.Body, 0, fields, true)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { owner.Close() })
				return effectiveHTTPMessage{req: req, result: rewriteResult{fields: fields}, body: owner, query: breakpointservice.ParseQuery(req.URL.RawQuery)}
			}
			pseudo := func(m effectiveHTTPMessage, name string) string {
				for _, f := range m.result.fields {
					if f.Name == name {
						return f.Value
					}
				}
				return ""
			}

			m := message(t, "GET")
			method, path := "POST", "/new%2Fpath"
			rows := slices.Clone(m.query)
			rows[1].Value = "2"
			p, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, Method: &method, Path: &path, Query: &rows})
			if err != nil {
				t.Fatal(err)
			}
			if m.req.Method != "GET" || m.req.URL.EscapedPath() != "/old%2Fpath" {
				t.Fatal("validation committed early")
			}
			if err := m.apply(p.(*preparedBreakpointDecision)); err != nil {
				t.Fatal(err)
			}
			if m.req.Method != "POST" || m.req.URL.RequestURI() != "/new%2Fpath?keep=%2f&x=2" || m.req.URL.Path != "/new/path" || m.req.Host != "example.com" {
				t.Fatal("request line not applied", m.req.Method, m.req.URL)
			}
			if major == 2 && (pseudo(m, ":method") != "POST" || pseudo(m, ":path") != "/new%2Fpath?keep=%2f&x=2" || pseudo(m, ":authority") != "example.com") {
				t.Fatal("pseudo-headers not regenerated", m.result.fields)
			}

			for _, tt := range []struct{ path, want string }{
				{"/caf\u00e9/a%2Fb/%7e", "/caf%C3%A9/a%2Fb/%7e"},
				{"/\u4e2d/a%2fb/%25", "/%E4%B8%AD/a%2fb/%25"},
				{"/caf\u00e9/%252F/%25", "/caf%C3%A9/%252F/%25"},
				{"/a{b}/%2f/%25", "/a%7Bb%7D/%2f/%25"},
				{"/caf%c3%a9/a%2fb/%7e", "/caf%c3%a9/a%2fb/%7e"},
				// Characters valid in a path stay as typed beside ones that need escaping.
				{"/café/a(1)/it's!*/[x]/$&+,;=:@-._~", "/caf%C3%A9/a(1)/it's!*/[x]/$&+,;=:@-._~"},
				{"/a(1)/it's!*/[x]", "/a(1)/it's!*/[x]"},
				{"/中|/%2F^", "/%E4%B8%AD%7C/%2F%5E"},
			} {
				t.Run(tt.path, func(t *testing.T) {
					m := message(t, "GET")
					prepared, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, Path: &tt.path})
					if err != nil {
						t.Fatal(err)
					}
					defer prepared.Close()
					if err := m.apply(prepared.(*preparedBreakpointDecision)); err != nil {
						t.Fatal(err)
					}
					defer m.req.Body.Close()
					want := tt.want + "?keep=%2f&x=1"
					if got := m.req.URL.RequestURI(); got != want {
						t.Fatalf("typed %q: request target = %q, want %q", tt.path, got, want)
					}
					if major == 2 && pseudo(m, ":path") != want {
						t.Fatalf("HTTP/2 :path = %q, want %q", pseudo(m, ":path"), want)
					}
				})
			}

			for _, tt := range []struct{ from, to, path string }{
				{"PROPFIND", "PROPFIND", ""}, {"HEAD", "HEAD", ""}, {"GET", "TRACE", ""}, {"DELETE", "OPTIONS", "/caf\u00e9/x%20y"},
			} {
				m := message(t, tt.from)
				d := breakpointservice.Decision{Action: breakpointservice.Execute, Method: &tt.to}
				if tt.path != "" {
					d.Path = &tt.path
				}
				p, err := m.validate(t.Context(), d)
				if err != nil {
					t.Fatal(tt, err)
				}
				prepared := p.(*preparedBreakpointDecision)
				if tt.from == tt.to && prepared.changed {
					t.Fatal("kept method changed request", tt)
				}
				if tt.path != "" {
					if err := m.apply(prepared); err != nil || m.req.URL.EscapedPath() != "/caf%C3%A9/x%20y" {
						t.Fatal(m.req.URL.EscapedPath(), err)
					}
				}
			}

			for _, tt := range []struct {
				from   string
				method *string
				path   *string
			}{
				{"GET", new("CONNECT"), nil}, {"GET", new("BAD METHOD"), nil}, {"GET", new(""), nil}, {"GET", new("HEAD"), nil},
				{"HEAD", new("GET"), nil}, {"GET", new("PROPFIND"), nil}, {"PROPFIND", new("HEAD"), nil},
				{"GET", nil, new("")}, {"GET", nil, new("relative")}, {"GET", nil, new("/a b")}, {"GET", nil, new("/a\tb")},
				{"GET", nil, new("/a#b")}, {"GET", nil, new("/a?b")}, {"GET", nil, new("/a%zz")}, {"GET", nil, new("/a%2")}, {"GET", nil, new("/a\u3000b")},
			} {
				m := message(t, tt.from)
				if _, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, Method: tt.method, Path: tt.path}); err == nil {
					t.Fatal("invalid request line accepted", tt.from, tt.method, tt.path)
				}
				if m.req.Method != tt.from || m.req.URL.String() != "https://example.com/old%2Fpath?keep=%2f&x=1" || len(m.result.fields) == 0 || m.result.fields[0].Value != map[int]string{1: "example.com", 2: tt.from}[major] {
					t.Fatal("rejected decision mutated request", m.req.Method, m.req.URL)
				}
			}

			if major == 1 {
				long := "/" + strings.Repeat("a", 64*1024)
				if _, err := message(t, "GET").validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, Path: &long}); err == nil || !strings.Contains(err.Error(), "64 KiB") {
					t.Fatal("HTTP/1 head size ignored the edited request target", err)
				}
			}
			res := message(t, "GET")
			res.resp = &http.Response{StatusCode: 200, Body: http.NoBody, Header: http.Header{}}
			if _, err := res.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, Method: &method}); err == nil {
				t.Fatal("response phase changed the request method")
			}
		})
	}
}

func TestBreakpointHTTP1ClientDisconnectReleasesQueue(t *testing.T) {
	for _, closeHeader := range []bool{false, true} {
		for _, reset := range []bool{false, true} {
			t.Run(fmt.Sprintf("close=%v/reset=%v", closeHeader, reset), func(t *testing.T) {
				origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("paused request reached upstream") }))
				defer origin.Close()
				s := newTestProxyService(t, nil)
				b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "pause", URLPattern: "*", BreakRequest: true})
				client := startRewriteCaptureProxy(t, s)
				t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
				req, _ := http.NewRequest("GET", origin.URL+"/pause", nil)
				proxyURL, _ := client.Transport.(*http.Transport).Proxy(req)
				conn, err := net.Dial("tcp", proxyURL.Host)
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				extra := ""
				if closeHeader {
					extra = "Connection: close\r\n"
				}
				if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\n%s\r\n", req.URL, req.URL.Host, extra); err != nil {
					t.Fatal(err)
				}
				item := waitBreakpoint(t, b.Broker, 0)
				if reset {
					conn.(*net.TCPConn).SetLinger(0)
					conn.Close()
				} else {
					conn.(*net.TCPConn).CloseWrite()
				}
				deadline := time.Now().Add(time.Second)
				for time.Now().Before(deadline) {
					_, items := b.Broker.List()
					if len(items) == 0 {
						return
					}
					time.Sleep(time.Millisecond)
				}
				t.Fatalf("client disconnect left pause %d waiting", item.PauseID)
			})
		}
	}
}

func TestBreakpointHTTP1AbortClosesPipeline(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("paused request reached origin") }))
	defer origin.Close()
	s := newTestProxyService(t, nil)
	b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "pipeline", URLPattern: "*", BreakRequest: true})
	client := startRewriteCaptureProxy(t, s)
	t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
	req, _ := http.NewRequest("GET", origin.URL, nil)
	proxyURL, _ := client.Transport.(*http.Transport).Proxy(req)
	conn, err := net.Dial("tcp", proxyURL.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, path := range []string{"/one", "/two"} {
		if _, err := fmt.Fprintf(conn, "GET %s%s HTTP/1.1\r\nHost: %s\r\n\r\n", origin.URL, path, req.URL.Host); err != nil {
			t.Fatal(err)
		}
	}
	first := waitBreakpoint(t, b.Broker, 0)
	second := waitBreakpoint(t, b.Broker, first.PauseID)
	if strings.HasSuffix(second.URL, "/one") {
		first, second = second, first
	}
	if err := b.Broker.Resolve(first.PauseID, breakpointservice.Decision{Action: breakpointservice.Abort}); err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	data, err := io.ReadAll(conn)
	if len(data) != 0 {
		t.Fatalf("abort emitted substitute response: %q", data)
	}
	if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("abort left HTTP/1 connection open")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, items := b.Broker.List()
		if len(items) == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("sibling pipeline pause survived connection abort")
}

func shortenBreakpointBodyTimeout(t *testing.T) {
	t.Helper()
	previous := breakpointBodyTimeout
	breakpointBodyTimeout = 200 * time.Millisecond
	t.Cleanup(func() { breakpointBodyTimeout = previous })
}

func TestBreakpointPreReadTimeoutDegrades(t *testing.T) {
	shortenBreakpointBodyTimeout(t)
	root := t.TempDir()
	t.Setenv("TMP", root)
	t.Setenv("TEMP", root)
	t.Setenv("TMPDIR", root)
	fields := []HTTPHeaderField{{"Content-Type", "text/plain"}}
	for _, request := range []bool{true, false} {
		t.Run(fmt.Sprint("read/", request), func(t *testing.T) {
			req, _ := http.NewRequest("POST", "http://example.com", nil)
			reader, writer := io.Pipe()
			go writer.Write([]byte("head"))
			owner, skip, err := prepareBreakpointBody(t.Context(), req, reader, -1, fields, request)
			if err != nil || skip != request || owner.buffered || owner.info.Editable || !owner.info.Truncated || owner.info.Availability != breakpointBodyTimedOut {
				t.Fatal(owner.info, skip, err)
			}
			// The read in flight at expiry belongs to forwarding.
			go func() {
				writer.Write([]byte("tail"))
				writer.Close()
			}()
			forwarded, err := io.ReadAll(owner.forward)
			if err != nil || string(forwarded) != "headtail" {
				t.Fatal("stitched body lost bytes", string(forwarded), err)
			}
			if err := owner.Close(); err != nil {
				t.Fatal(err)
			}
			if files, _ := os.ReadDir(root); len(files) != 0 {
				t.Fatal("spool leaked", files)
			}
		})
	}
	t.Run("slot", func(t *testing.T) {
		for range cap(breakpointBodySlots) {
			breakpointBodySlots <- struct{}{}
		}
		req, _ := http.NewRequest("POST", "http://example.com", nil)
		owner, skip, err := prepareBreakpointBody(t.Context(), req, io.NopCloser(strings.NewReader("body")), 4, fields, true)
		for range cap(breakpointBodySlots) {
			<-breakpointBodySlots
		}
		if err != nil || !skip || owner.info.Availability != breakpointBodyTimedOut {
			t.Fatal(owner.info, skip, err)
		}
		if forwarded, err := io.ReadAll(owner.forward); err != nil || string(forwarded) != "body" {
			t.Fatal("slot timeout consumed the body", string(forwarded), err)
		}
		owner.Close()
	})
	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		req, _ := http.NewRequest("GET", "http://example.com", nil)
		reader, writer := io.Pipe()
		time.AfterFunc(20*time.Millisecond, cancel)
		owner, _, err := prepareBreakpointBody(ctx, req, reader, -1, fields, false)
		if !errors.Is(err, context.Canceled) {
			t.Fatal("cancellation did not fail the pre-read", err)
		}
		owner.Close()
		if _, err := writer.Write([]byte("x")); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal("cancellation did not close the network body", err)
		}
		if files, _ := os.ReadDir(root); len(files) != 0 {
			t.Fatal("spool leaked", files)
		}
	})
}

func TestBreakpointHTTP1PreReadTimeoutSkipsAndForwards(t *testing.T) {
	shortenBreakpointBodyTimeout(t)
	root := t.TempDir()
	t.Setenv("TMP", root)
	t.Setenv("TEMP", root)
	t.Setenv("TMPDIR", root)
	received := make(chan string, 1)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		received <- string(data)
		io.WriteString(w, "ok")
	}))
	defer origin.Close()
	s := newTestProxyService(t, nil)
	b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "slow upload", URLPattern: "*", BreakRequest: true})
	skips := make(chan breakpointservice.Skipped, 1)
	off := b.Events.Skipped.Subscribe(func(e breakpointservice.Skipped) {
		select {
		case skips <- e:
		default:
		}
	})
	defer off()
	client := startRewriteCaptureProxy(t, s)
	t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
	req, _ := http.NewRequest("POST", origin.URL, nil)
	proxyURL, _ := client.Transport.(*http.Transport).Proxy(req)
	conn, err := net.Dial("tcp", proxyURL.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	body := strings.Repeat("x", 100)
	if _, err := fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\nContent-Length: 100\r\n\r\n%s", origin.URL, req.URL.Host, body[:1]); err != nil {
		t.Fatal(err)
	}
	select {
	case skipped := <-skips:
		if skipped.Execution.Reason != breakpointservice.SkipRequestTimedOut {
			t.Fatal(skipped)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pre-read timeout did not skip the breakpoint")
	}
	if _, err := io.WriteString(conn, body[1:]); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || string(data) != "ok" {
		t.Fatal(resp.StatusCode, string(data), err)
	}
	if got := <-received; got != body {
		t.Fatalf("origin received %d of %d bytes", len(got), len(body))
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		files, _ := filepath.Glob(filepath.Join(root, "flowlens-breakpoint-body-*"))
		if len(files) == 0 && len(breakpointBodySlots) == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timed out pre-read retained spool or concurrency slot")
}

func TestBreakpointFullQueueWarnsOnceAndRecordsEverySkip(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer origin.Close()
	s := newTestProxyService(t, nil)
	b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "full", URLPattern: "*", BreakRequest: true})
	client := startRewriteCaptureProxy(t, s)
	var reservations []*breakpointservice.Reservation
	defer func() {
		for _, r := range reservations {
			r.Release()
		}
	}()
	reserve := func() {
		t.Helper()
		r, err := b.Broker.Reserve(t.Context(), breakpointservice.Request)
		if err != nil {
			t.Fatal(err)
		}
		reservations = append(reservations, r)
	}
	for range breakpointservice.MaxPausedExchanges {
		reserve()
	}
	skips := make(chan breakpointservice.Skipped, 8)
	off := b.Events.Skipped.Subscribe(func(event breakpointservice.Skipped) {
		select {
		case skips <- event:
		default:
		}
	})
	defer off()
	send := func() {
		t.Helper()
		resp, err := client.Get(origin.URL)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || string(body) != "ok" {
			t.Fatalf("skipped request did not forward: %d %q %v", resp.StatusCode, body, err)
		}
	}
	for range 3 {
		send()
	}
	if len(skips) != 1 {
		t.Fatalf("full queue emitted %d notifications, want 1", len(skips))
	}
	first := <-skips
	reservations[0].Release()
	reserve()
	for range 2 {
		send()
	}
	if len(skips) != 1 {
		t.Fatalf("refilled queue emitted %d notifications, want 1", len(skips))
	}
	second := <-skips
	if first.QueueRevision == 0 || second.QueueRevision <= first.QueueRevision {
		t.Fatal("full queue notification lost its revision")
	}
	entries := s.GetTraffic()
	if len(entries) != 5 {
		t.Fatalf("captured %d requests, want 5", len(entries))
	}
	for _, entry := range entries {
		if len(entry.BreakpointExecutions) != 1 || entry.BreakpointExecutions[0].Outcome != "skipped" || entry.BreakpointExecutions[0].Reason != breakpointservice.SkipQueueFull {
			t.Fatal("notification suppression lost a traffic execution record", entry.BreakpointExecutions)
		}
	}
}

func TestBreakpointOversizedRequestSkipsAndStreamingResponsePauses(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		t.Run(fmt.Sprint(streaming), func(t *testing.T) {
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n, err := io.Copy(io.Discard, r.Body)
				if err != nil || n != breakpointservice.MaxBodyBytes+1 {
					t.Errorf("forwarded bytes: %d %v", n, err)
				}
				if streaming {
					w.Header().Set("Content-Type", "text/event-stream")
				}
				io.WriteString(w, "data: ok\n\n")
			}))
			defer origin.Close()
			s := newTestProxyService(t, nil)
			b := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "large", URLPattern: "*", BreakRequest: true, BreakResponse: streaming})
			client := startRewriteCaptureProxy(t, s)
			t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
			skips := make(chan breakpointservice.Skipped, 2)
			off := b.Events.Skipped.Subscribe(func(e breakpointservice.Skipped) {
				select {
				case skips <- e:
				default:
				}
			})
			defer off()
			done := make(chan error, 1)
			go func() {
				resp, err := client.Post(origin.URL, "text/plain", io.NopCloser(strings.NewReader(strings.Repeat("x", breakpointservice.MaxBodyBytes+1))))
				if err == nil {
					_, err = io.ReadAll(resp.Body)
					resp.Body.Close()
				}
				done <- err
			}()
			if streaming {
				item := waitBreakpoint(t, b.Broker, 0)
				if item.Phase != breakpointservice.Response || item.Body.Editable || item.Body.Availability != "streaming" {
					t.Fatal(item)
				}
				if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute}); err != nil {
					t.Fatal(err)
				}
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			select {
			case skipped := <-skips:
				if skipped.Execution.Reason != "request body too large" {
					t.Fatal(skipped)
				}
			case <-time.After(time.Second):
				t.Fatal("missing skip notification")
			}
			entries := s.GetTraffic()
			if len(entries) != 1 || len(entries[0].BreakpointExecutions) == 0 || entries[0].BreakpointExecutions[0].Outcome != "skipped" {
				t.Fatal("missing skip execution record")
			}
		})
	}
}

func TestBreakpointLiveMetadataIsDetachedAndAccounted(t *testing.T) {
	entry := &TrafficEntry{BreakpointState: "request", BreakpointExecutions: []BreakpointExecution{{Phase: breakpointservice.Request, RuleID: "id", RuleName: "name", Outcome: "skipped", Reason: strings.Repeat("x", 1024)}}}
	clone := cloneTrafficEntryForEvent(entry)
	entry.BreakpointExecutions[0].Reason = "changed"
	if clone.BreakpointExecutions[0].Reason == "changed" {
		t.Fatal("event aliases working entry")
	}
	if (TrafficEntryEvent{Entry: clone}).liveSize() < 1024 {
		t.Fatal("entry did not charge execution text")
	}
	patch := TrafficEntryPatch{BreakpointState: &clone.BreakpointState, BreakpointExecutions: clone.BreakpointExecutions}
	if (TrafficPatchEvent{Patch: patch}).liveSize() < 1024 {
		t.Fatal("patch did not charge execution text")
	}
	var encoded bytes.Buffer
	if err := hbinWriteEntryHeader(&encoded, clone); err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeTrafficEntry(&encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.BreakpointState != "" || len(decoded.BreakpointExecutions) != 0 {
		t.Fatal("memory-only metadata entered HBIN")
	}
}
func TestProxyStartRejectsFailedBreakpointLoad(t *testing.T) {
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	rules := breakpointservice.New(db)
	defer rules.Shutdown()
	if err := rules.ServiceStartup(t.Context()); err != nil {
		t.Fatal(err)
	}
	svc := newTestProxyService(t, nil)
	defer svc.baseCancel()
	SetBreakpointService(svc, rules)
	_, err = svc.Start()
	if err == nil || !strings.Contains(err.Error(), "breakpoint rules unavailable") || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("proxy startup hid the rule load failure: %v", err)
	}
	if svc.GetStatus().Running {
		t.Fatal("proxy started after failed rule loading")
	}
}

func TestProxyShutdownInterruptsStartWaitingForBreakpoints(t *testing.T) {
	setTestConfigDir(t)
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	held, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	rules := breakpointservice.New(db)
	defer rules.Shutdown()
	if err := rules.ServiceStartup(t.Context()); err != nil {
		t.Fatal(err)
	}
	svc := newTestProxyService(t, nil)
	SetBreakpointService(svc, rules)
	entered := make(chan struct{})
	svc.lifecycleOperationHook = func(operation string) {
		if operation == "start" {
			close(entered)
		}
	}
	startDone := make(chan error, 1)
	go func() { _, err := svc.Start(); startDone <- err }()
	<-entered
	stopDone := make(chan error, 1)
	go func() { stopDone <- svc.Shutdown() }()
	for _, done := range []<-chan error{startDone, stopDone} {
		select {
		case err := <-done:
			if done == startDone && !errors.Is(err, context.Canceled) || done == stopDone && err != nil {
				t.Fatalf("unexpected lifecycle result: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("shutdown deadlocked with proxy startup waiting for rules")
		}
	}
}

func TestBreakpointMethodFiltering(t *testing.T) {
	setTestConfigDir(t)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.Method)
	}))
	defer origin.Close()
	s := newTestProxyService(t, nil)
	b := attachBreakpointRules(t, s, breakpointservice.Rule{
		Name:         "post only",
		Method:       "POST",
		URLPattern:   origin.URL + "/items*",
		BreakRequest: true,
	})
	client := startRecordingTestProxy(t, s)
	t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })

	// Non-matching method passes straight through without pausing.
	resp, err := client.Get(origin.URL + "/items")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != "GET" {
		t.Fatalf("GET response = (%q, %v), want (GET, nil)", string(body), err)
	}
	if _, items := b.Broker.List(); len(items) != 0 {
		t.Fatalf("GET paused unexpectedly: %+v", items)
	}

	// Matching method pauses and resumes on Execute.
	done := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		r, err := client.Post(origin.URL+"/items", "text/plain", strings.NewReader("payload"))
		if err != nil {
			errCh <- err
			return
		}
		data, err := io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil {
			errCh <- err
			return
		}
		done <- string(data)
	}()
	item := waitBreakpoint(t, b.Broker, 0)
	if item.Method != "POST" || item.RuleName != "post only" {
		t.Fatalf("unexpected paused item: %+v", item)
	}
	if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-errCh:
		t.Fatal(err)
	case got := <-done:
		if got != "POST" {
			t.Fatalf("POST response = %q, want POST", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("POST did not complete after Execute")
	}
}
