package proxyservice

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	bodyspool "github.com/josexy/flowlens/internal/pkg/body_spool"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
)

func TestBreakpointRetainBodySnapshots(t *testing.T) {
	for _, tt := range []struct {
		name, payload, encoding, contentType string
		binary, unavailable, invalidEncoding bool
	}{
		{name: "empty"},
		{name: "text", payload: "retained 中文"},
		{name: "binary", payload: "\x00\xff\x01", binary: true},
		{name: "gzip", payload: "decoded once", encoding: "gzip"},
		{name: "encoding chain", payload: "decoded once", encoding: "gzip, br"},
		{name: "unsupported", payload: "opaque encoded bytes", encoding: "unknown", binary: true},
		{name: "unsupported chain", payload: "opaque encoded bytes", encoding: "gzip, unknown", binary: true},
		{name: "damaged gzip", payload: "invalid gzip", encoding: "gzip", invalidEncoding: true, unavailable: true},
		{name: "spooled", payload: strings.Repeat("x", (4<<20)+1)},
		{name: "at limit", payload: strings.Repeat("x", breakpointservice.MaxBodyBytes)},
		{name: "over limit", payload: strings.Repeat("x", breakpointservice.MaxBodyBytes+1), unavailable: true},
		{name: "decoded over limit", payload: strings.Repeat("x", breakpointservice.MaxBodyBytes+1), encoding: "gzip", unavailable: true},
		{name: "streaming response", payload: "data: event\n\n", contentType: "text/event-stream", unavailable: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSpillTestService(t)
			spoolDir := t.TempDir()
			t.Setenv("TMP", spoolDir)
			t.Setenv("TEMP", spoolDir)
			t.Setenv("TMPDIR", spoolDir)
			data := []byte(tt.payload)
			if tt.encoding != "" && !tt.invalidEncoding && !hasUnsupportedContentEncoding(tt.encoding) {
				var err error
				data, err = encodeDecodedBodyForContentEncoding(data, tt.encoding)
				if err != nil {
					t.Fatal(err)
				}
			}
			req, _ := http.NewRequest(http.MethodPost, "http://snapshot.test/", bytes.NewReader(data))
			fields := []HTTPHeaderField{{"Content-Type", "text/plain"}}
			if tt.contentType != "" {
				fields[0].Value = tt.contentType
			}
			if tt.encoding != "" {
				for _, encoding := range strings.Split(tt.encoding, ",") {
					fields = append(fields, HTTPHeaderField{"Content-Encoding", strings.TrimSpace(encoding)})
				}
			}
			owner, _, err := prepareBreakpointBody(t.Context(), req, req.Body, req.ContentLength, fields, false)
			if err != nil {
				t.Fatal(err)
			}
			defer owner.Close()
			entry := s.newTrafficEntry(TrafficEntry{Type: "http", Method: req.Method, URL: req.URL.String(),
				Response: &HTTPMessage{HeaderFields: fields, Metrics: newPendingHTTPMessageMetrics(-1)}})
			s.storeTrafficEntry(entry)
			before := *entry.Response.Metrics
			if err := s.retainBreakpointBody(entry, owner, false); err != nil {
				t.Fatal(err)
			}
			if err := owner.Close(); err != nil {
				t.Fatal(err)
			}
			if files, _ := filepath.Glob(filepath.Join(spoolDir, "flowlens-breakpoint-body-*")); len(files) != 0 {
				t.Fatalf("breakpoint spool survived retention: %v", files)
			}
			view, err := s.GetTrafficBodyView(entry.ID)
			if err != nil {
				t.Fatal(err)
			}
			if view.ResponseBodyUnavailable != tt.unavailable {
				t.Fatalf("unavailable = %t, want %t", view.ResponseBodyUnavailable, tt.unavailable)
			}
			if !tt.unavailable && (view.ResponseBody != tt.payload || view.ResponseBodyBinary != tt.binary) {
				t.Fatalf("body bytes/binary changed: size %d, binary %t", len(view.ResponseBody), view.ResponseBodyBinary)
			}
			if *entry.Response.Metrics != before {
				t.Fatal("retaining a snapshot changed transport metrics")
			}
			if tt.name == "spooled" {
				value, _ := s.trafficBodies.Load(entry.ID)
				if value.(*TrafficBodies).responseBody.memory != nil {
					t.Fatal("large snapshot did not use the capture cache")
				}
			}
			inner, err := s.getTrafficBodyViewInner(entry.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer inner.closeReqBodyReaderSafely()
			defer inner.closeRspBodyReaderSafely()
			_, saved := directHBIN(t, spillFixture{entry: entry, body: func() *trafficBodyViewInner { return &inner }})
			if !reflect.DeepEqual(view, saved) {
				t.Fatal("history round trip changed the retained body")
			}
		})
	}
}

func TestBreakpointRetainBodyRejectsStaleEntries(t *testing.T) {
	for _, mode := range []string{"unrecorded", "deleted", "cleared", "restarted", "delete during attach"} {
		t.Run(mode, func(t *testing.T) {
			s := newSpillTestService(t)
			entry := s.newTrafficEntry(TrafficEntry{Type: "http", Request: &HTTPMessage{Metrics: newPendingHTTPMessageMetrics(-1)}})
			s.storeTrafficEntry(entry)
			switch mode {
			case "unrecorded":
				s.DeleteTraffic([]uint64{entry.ID})
				entry = nil
			case "deleted":
				s.DeleteTraffic([]uint64{entry.ID})
			case "cleared":
				if err := s.ClearTraffic(); err != nil {
					t.Fatal(err)
				}
			case "restarted":
				if err := s.RestartCapture(false); err != nil {
					t.Fatal(err)
				}
			case "delete during attach":
				s.captureAttachPrecheckHook = func() { s.DeleteTraffic([]uint64{entry.ID}) }
			}
			owner := &breakpointBodyOwner{buffered: true, decodedOK: true,
				decoded: bodyspool.Payload{Inline: bytes.Repeat([]byte("x"), 64<<10)},
				info:    breakpointservice.BodyInfo{Availability: "available", Size: 64 << 10}}
			if err := s.retainBreakpointBody(entry, owner, true); err != nil {
				t.Fatal(err)
			}
			s.trafficBodies.Range(func(_, _ any) bool { t.Error("stale entry retained bodies"); return true })
			if len(s.GetTraffic()) != 0 {
				t.Fatal("retention resurrected a traffic entry")
			}
			if files, _ := os.ReadDir(s.bodyCache.SessionDir()); len(files) != 0 {
				t.Fatal("stale entry left cache files", files)
			}
		})
	}
}

func TestBreakpointRetainBodyReadFailureDoesNotPublishPartialCopy(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "truncated", true: "missing"}[missing], func(t *testing.T) {
			s := newSpillTestService(t)
			entry := s.newTrafficEntry(TrafficEntry{Type: "http", Request: &HTTPMessage{Metrics: newPendingHTTPMessageMetrics(-1)}})
			s.storeTrafficEntry(entry)
			path := filepath.Join(t.TempDir(), "snapshot")
			if !missing {
				if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 64<<10), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			owner := &breakpointBodyOwner{buffered: true, decodedOK: true,
				decoded: bodyspool.Payload{File: &bodyspool.File{Path: path, Size: 128 << 10}},
				info:    breakpointservice.BodyInfo{Availability: "available", Size: 128 << 10}}
			if err := s.retainBreakpointBody(entry, owner, true); err == nil {
				t.Fatal("broken snapshot was retained")
			}
			view, err := s.GetTrafficBodyView(entry.ID)
			if err != nil || !view.RequestBodyUnavailable {
				t.Fatal("failed copy published an available body", err)
			}
			if files, _ := os.ReadDir(s.bodyCache.SessionDir()); len(files) != 0 {
				t.Fatal("failed copy left cache files", files)
			}
			if !missing {
				if err := os.Remove(path); err != nil {
					t.Fatal("snapshot reader still open", err)
				}
			}
		})
	}
}

func TestBreakpointRetainBodyCacheFailureFallsBackToMemory(t *testing.T) {
	s := newSpillTestService(t)
	cacheDir := s.bodyCache.SessionDir()
	if err := os.Remove(cacheDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cacheDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	entry := s.newTrafficEntry(TrafficEntry{Type: "http", Request: &HTTPMessage{Metrics: newPendingHTTPMessageMetrics(-1)}})
	s.storeTrafficEntry(entry)
	payload := bytes.Repeat([]byte("x"), 64<<10)
	owner := &breakpointBodyOwner{buffered: true, decodedOK: true, decoded: bodyspool.Payload{Inline: payload},
		info: breakpointservice.BodyInfo{Availability: "available", Size: int64(len(payload))}}
	if err := s.retainBreakpointBody(entry, owner, true); err != nil {
		t.Fatal(err)
	}
	view, err := s.GetTrafficBodyView(entry.ID)
	if err != nil || view.RequestBodyUnavailable || view.RequestBody != string(payload) {
		t.Fatal("cache failure lost the retained body", err)
	}
}

func TestBreakpointAbortAllRetainsRequestAndSpooledResponse(t *testing.T) {
	setTestConfigDir(t)
	spoolDir := t.TempDir()
	t.Setenv("TMP", spoolDir)
	t.Setenv("TEMP", spoolDir)
	t.Setenv("TMPDIR", spoolDir)
	responseBody := strings.Repeat("r", (4<<20)+1)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, responseBody)
	}))
	defer origin.Close()
	s := newTestProxyService(t, nil)
	b := attachBreakpointRules(t, s,
		breakpointservice.Rule{Name: "request", URLPattern: origin.URL + "/request", BreakRequest: true},
		breakpointservice.Rule{Name: "response", URLPattern: origin.URL + "/response", BreakResponse: true})
	client := startRecordingTestProxy(t, s)
	t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
	done := make(chan error, 2)
	var last uint64
	for _, phase := range []string{"request", "response"} {
		go func() {
			resp, err := client.Post(origin.URL+"/"+phase, "text/plain", strings.NewReader("request body"))
			if resp != nil {
				resp.Body.Close()
			}
			done <- err
		}()
		last = waitBreakpoint(t, b.Broker, last).PauseID
	}
	if err := b.Broker.ResolveAll(breakpointservice.Abort); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("Abort All allowed an exchange to succeed")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Abort All did not finish")
		}
	}
	entries := s.GetTraffic()
	if len(entries) != 2 {
		t.Fatalf("captured %d entries, want 2", len(entries))
	}
	for _, entry := range entries {
		view, err := s.GetTrafficBodyView(entry.ID)
		if err != nil || view.RequestBodyUnavailable || view.RequestBody != "request body" {
			t.Fatal("Abort All lost a request body", err)
		}
		if entry.Path == "/response" && (view.ResponseBodyUnavailable || view.ResponseBody != responseBody) {
			t.Fatal("Abort All lost the spooled response")
		}
		if entry.Error == nil || entry.Response.Metrics.State == HTTPMessageStateCompleted || entry.Response.Metrics.BodySize != -1 {
			t.Fatal("Abort All fabricated a successful response", entry.Response.Metrics)
		}
		if entry.Path == "/request" && (entry.Request.Metrics.StartedAtMicros != -1 || entry.Request.Metrics.EndedAtMicros != -1 || entry.Request.Metrics.BodySize != -1) {
			t.Fatal("retention fabricated request transport metrics", entry.Request.Metrics)
		}
	}
	if files, _ := filepath.Glob(filepath.Join(spoolDir, "flowlens-breakpoint-body-*")); len(files) != 0 {
		t.Fatal("Abort All leaked breakpoint spools", files)
	}
}

func TestBreakpointAbortRetainsCommittedEditsOnly(t *testing.T) {
	for _, response := range []bool{false, true} {
		t.Run(map[bool]string{false: "request", true: "response"}[response], func(t *testing.T) {
			setTestConfigDir(t)
			s := newTestProxyService(t, nil)
			b := attachBreakpointRules(t, s,
				breakpointservice.Rule{Name: "first", URLPattern: "*", BreakRequest: !response, BreakResponse: response},
				breakpointservice.Rule{Name: "second", URLPattern: "*", BreakRequest: !response, BreakResponse: response})
			t.Cleanup(func() { b.Broker.ResolveAll(breakpointservice.Abort) })
			req, _ := http.NewRequest(http.MethodPost, "http://snapshot.test/", strings.NewReader("original"))
			fields := []HTTPHeaderField{{"Host", "snapshot.test"}, {"Content-Type", "text/plain"}, {"Content-Length", "8"}}
			if response {
				fields = fields[1:]
			}
			message := &effectiveHTTPMessage{req: req, result: rewriteResult{fields: fields}}
			entry := s.newTrafficEntry(TrafficEntry{Type: "http", Method: req.Method, URL: req.URL.String(),
				Request: &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: fields, Metrics: newPendingHTTPMessageMetrics(-1)}})
			if response {
				message.resp = &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(strings.NewReader("original")), ContentLength: 8}
				entry.Response = &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: fields, Metrics: newPendingHTTPMessageMetrics(-1)}
			}
			s.storeTrafficEntry(entry)
			x := newCaptureExchange(s, t.Context(), entry)
			done := make(chan error, 1)
			go func() {
				_, err := s.runBreakpoints(t.Context(), message, b.Snapshot().Match(req.Method, req.URL.String()), req.Method, req.URL.String(), x)
				done <- err
			}()
			first := waitBreakpoint(t, b.Broker, 0)
			headers := first.Headers
			for i := range headers {
				if strings.EqualFold(headers[i].Name, "Content-Type") {
					headers[i].Value = "application/json"
				}
			}
			const committed = `{"committed":true}`
			if err := b.Broker.Resolve(first.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute, Headers: &headers, Body: textReplacement(committed)}); err != nil {
				t.Fatal(err)
			}
			second := waitBreakpoint(t, b.Broker, first.PauseID)
			if err := b.Broker.Resolve(second.PauseID, breakpointservice.Decision{Action: breakpointservice.Abort, Body: textReplacement("unexecuted draft")}); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("abort succeeded")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("abort did not finish")
			}
			view, err := s.GetTrafficBodyView(entry.ID)
			if err != nil {
				t.Fatal(err)
			}
			body, unavailable, captured := view.RequestBody, view.RequestBodyUnavailable, s.GetTraffic()[0].Request
			if response {
				body, unavailable, captured = view.ResponseBody, view.ResponseBodyUnavailable, s.GetTraffic()[0].Response
			}
			if unavailable || body != committed || firstHeaderFieldValue(captured.HeaderFields, "Content-Type") != "application/json" {
				t.Fatal("abort retained the wrong effective body or headers")
			}
		})
	}
}
