package proxyservice

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/database"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	rewriteservice "github.com/josexy/flowlens/internal/services/rewrite_service"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
)

func TestBreakpointRecordingPauseGenerationAndStop(t *testing.T) {
	for _, mode := range []string{"recording-paused", "clear", "restart-capture", "stop"} {
		t.Run(mode, func(t *testing.T) {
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
			} else if err := b.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute}); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if (err != nil) != (mode == "stop") {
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
	for _, tt := range []struct {
		method         string
		original, next int
		body           *string
		valid          bool
	}{
		{"HEAD", 200, 200, nil, true}, {"GET", 304, 304, nil, true}, {"GET", 600, 600, nil, true},
		{"GET", 200, 103, nil, false}, {"GET", 200, 600, nil, false}, {"GET", 200, 204, nil, true}, {"GET", 200, 304, nil, true},
		{"GET", 204, 200, new("text"), true}, {"GET", 304, 200, new("text"), true},
		{"GET", 206, 206, new("text"), false}, {"GET", 206, 200, new("text"), true},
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
			p, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, StatusCode: &tt.next, BodyText: tt.body})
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
			headers := []breakpointservice.HeaderField{{Name: "Content-Type", Value: test.finalType}}
			p, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, StatusCode: &test.next, Headers: &headers, BodyText: test.body})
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
	}{{"HEAD", 200, 200}, {"GET", 304, 304}, {"GET", 200, 204}} {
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
			headers := []breakpointservice.HeaderField{{Name: "Content-Type", Value: "text/plain"}}
			p, err := m.validate(t.Context(), breakpointservice.Decision{Action: breakpointservice.Execute, StatusCode: &tt.next, Headers: &headers})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			if err := m.apply(p.(*preparedBreakpointDecision)); err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tt.next || resp.Header.Get("Content-Encoding") != "" {
				t.Fatal(resp.StatusCode, resp.Header)
			}
		})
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
			paused, err := s.runBreakpoints(t.Context(), &m, b.Snapshot().Match(req.Method, req.URL.String()), req.URL.String(), x)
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
			if first.OriginalURL == first.URL || !strings.HasPrefix(first.URL, target.URL) || first.RuleIndex != 1 || first.RuleCount != 2 {
				t.Fatal(first)
			}
			rows := first.Query
			rows[3].Value = "a b"
			headers := append(first.Headers, breakpointservice.HeaderField{Name: "X-Test", Value: "first"})
			body := "edited request"
			if err := b.Broker.Resolve(first.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute, Query: &rows, Headers: &headers, BodyText: &body}); err != nil {
				t.Fatal(err)
			}
			second := waitBreakpoint(t, b.Broker, first.PauseID)
			loaded, err := b.Broker.ReadBody(t.Context(), second.PauseID)
			if err != nil || string(loaded) != body || !strings.Contains(second.URL, "q=a+b") {
				t.Fatal(second, string(loaded), err)
			}
			headers = second.Headers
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
			if err != nil || string(loaded) != "rewritten response" || res.Phase != breakpointservice.Response {
				t.Fatal(res, string(loaded), err)
			}
			entries := s.GetTraffic()
			if len(entries) != 1 || entries[0].BreakpointState != "response" || entries[0].Response.Metrics.State == HTTPMessageStateCompleted || entries[0].lifecycle.settled() {
				t.Fatalf("premature response settlement: %+v", entries)
			}
			status := 201
			body = "edited response"
			if err := b.Broker.Resolve(res.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute, StatusCode: &status, BodyText: &body}); err != nil {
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
			if entry.BreakpointState != "" || len(entry.BreakpointExecutions) != 3 || entry.ResponseMetricsSource != "downstream" || entry.Response.Metrics.State != HTTPMessageStateCompleted {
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
		result, _, err := prepareBreakpointText(t.Context(), "edited", encoding)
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
	files, _ := os.ReadDir(root)
	if len(files) != 0 {
		t.Fatal("spool leaked", files)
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
	m := effectiveHTTPMessage{req: req, result: rewriteResult{fields: fields}, body: owner, query: breakpointQuery(req.URL.RawQuery)}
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
	rows := breakpointQuery(req.URL.RawQuery)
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
