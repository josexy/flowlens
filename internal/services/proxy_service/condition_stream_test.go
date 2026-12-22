package proxyservice

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	"github.com/josexy/mitmproxy-go/v2"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
)

func lastConditionEntry(t *testing.T, s *ProxyService) *TrafficEntry {
	t.Helper()
	id, life := newestLifecycle(t, s)
	requireSettled(t, life)
	e, ok := s.trafficEntries.Get(id)
	if !ok || e.NetworkConditions == nil {
		t.Fatalf("missing observation %d", id)
	}
	return e
}

func TestConditionStreaming(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	enableConditionRule(t, s, "ALL", "*", 0)
	client := startRecordingTestProxy(t, s)
	client.Transport.(*http.Transport).ForceAttemptHTTP2 = true
	encoded, err := encodeDecodedBodyForContentEncoding(bytes.Repeat([]byte("abcde"), 30000), "gzip")
	if err != nil {
		t.Fatal(err)
	}
	for _, mime := range []string{"text/event-stream", "application/x-ndjson", "application/octet-stream"} {
		t.Run(mime, func(t *testing.T) {
			next := make(chan struct{})
			origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				received, err := io.ReadAll(r.Body)
				if err != nil || !bytes.Equal(received, encoded) {
					t.Errorf("upload %d: %v", len(received), err)
				}
				w.Header().Set("Content-Type", mime)
				w.Header().Add("X-Repeat", "first")
				w.Header().Add("X-Repeat", "second")
				w.Header().Set("Trailer", "Digest")
				if mime == "application/octet-stream" {
					w.Header().Set("Content-Encoding", "gzip")
					w.Write(encoded)
				} else {
					io.WriteString(w, "data: 1\n\n")
					w.(http.Flusher).Flush()
					select {
					case <-next:
					case <-r.Context().Done():
						return
					}
					io.WriteString(w, "data: 2\n\n")
				}
				w.Header().Set("Digest", "done")
			}))
			if mime == "application/octet-stream" {
				origin.Start()
			} else {
				origin.EnableHTTP2 = true
				origin.StartTLS()
			}
			defer origin.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "POST", origin.URL, io.NopCloser(bytes.NewReader(encoded)))
			req.Header.Set("Content-Encoding", "gzip")
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var want []byte
			if mime != "application/octet-stream" {
				first := make([]byte, len("data: 1\n\n"))
				if _, err := io.ReadFull(resp.Body, first); err != nil || string(first) != "data: 1\n\n" {
					t.Fatal(string(first), err)
				}
				close(next)
				want = []byte("data: 2\n\n")
			} else {
				want = encoded
			}
			got, err := io.ReadAll(resp.Body)
			if err != nil || !bytes.Equal(got, want) || resp.Trailer.Get("Digest") != "done" || strings.Join(resp.Header.Values("X-Repeat"), ",") != "first,second" {
				t.Fatal(len(got), err, resp.Header, resp.Trailer)
			}
			e := lastConditionEntry(t, s)
			o := e.NetworkConditions
			if o.Request.BodySize != int64(len(encoded)) || o.Downstream.BodySize != o.Response.BodySize || o.Response.EndedAtMicros != e.Response.Metrics.EndedAtMicros || o.Response.State != HTTPMessageStateCompleted || o.Downstream.State != HTTPMessageStateCompleted || len(e.Response.TrailerFields) != 1 {
				t.Fatalf("%+v %+v", o, e.Response)
			}
		})
	}
}

func TestConditionOffDuringTransfer(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	c := attachConditions(t, s)
	c.Enabled = true
	c.Global = conditions.Profile{Preset: conditions.Custom, UploadKbps: 1, DownloadKbps: 1}
	c, err := s.conditions.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	client := startRecordingTestProxy(t, s)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, strings.Repeat("a", 2000)) }))
	defer origin.Close()
	result := make(chan error, 1)
	go func() {
		resp, err := client.Get(origin.URL)
		if err == nil {
			b, e := io.ReadAll(resp.Body)
			resp.Body.Close()
			err = e
			if len(b) != 2000 {
				err = io.ErrUnexpectedEOF
			}
		}
		result <- err
	}()
	deadline := time.Now().Add(time.Second)
	for {
		rows := s.GetTraffic()
		if len(rows) == 1 && rows[0].StatusCode == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no headers")
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(40 * time.Millisecond)
	for _, v := range []bool{false, true} {
		c.Enabled = v
		c, err = s.conditions.Apply(c)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	o := lastConditionEntry(t, s).NetworkConditions
	if !o.Download.Interrupted || o.Download.BandwidthMicros <= 0 || o.Downstream.BodySize != 2000 {
		t.Fatal(o)
	}
}

// Use the running listener's handler and context with an unbuffered downstream.
// A partial read leaves the HTTP/1 writer blocked without relying on TCP buffers.
func conditionHTTP1Pipe(t *testing.T, svc *ProxyService, target string, observe func(TrafficEntryPatch, context.CancelFunc)) net.Conn {
	t.Helper()
	startRecordingTestProxy(t, svc)
	ctx, cancel := context.WithCancel(svc.server.BaseContext(svc.ln))
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Close = true
	ctx = mitmproxy.AppendToRequestContext(ctx, mitmproxy.ReqContext{Hostport: req.URL.Host, Request: req})
	if observe != nil {
		svc.emitTrafficPatchHook = func(p TrafficEntryPatch) { observe(p, cancel) }
	}
	client, proxy := net.Pipe()
	client.SetDeadline(time.Now().Add(5 * time.Second))
	done := make(chan struct{})
	handler := svc.proxyHandler
	go func() {
		defer close(done)
		_ = handler.Serve(ctx, proxy)
	}()
	t.Cleanup(func() {
		client.Close()
		waitForSignal(t, done, "HTTP/1 session exit")
	})
	return client
}

func TestConditionStopBlockedDownstreamWrite(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	enableConditionRule(t, s, "ALL", "*", 0)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "body")
	}))
	defer origin.Close()
	conn := conditionHTTP1Pipe(t, s, origin.URL, nil)
	status := make([]byte, len("HTTP/1.1 200"))
	if _, err := io.ReadFull(conn, status); err != nil || string(status) != "HTTP/1.1 200" {
		t.Fatalf("response start %q: %v", status, err)
	}
	stopDuringConditionRead(t, s)
}

func TestConditionCaptureAtResponseEnd(t *testing.T) {
	for _, phase := range []string{"normal", "unchanged rewrite", "empty", "truncated", "before delay", "last grant"} {
		t.Run(phase, func(t *testing.T) {
			setTestConfigDir(t)
			payload := "last chunk"
			if phase == "empty" {
				payload = ""
			}
			length, wantState := len(payload), HTTPMessageStateCompleted
			if phase == "truncated" {
				length++
				wantState = HTTPMessageStateFailed
			}
			var s *ProxyService
			if phase == "unchanged rewrite" {
				rule := rewriteTestRule("response")
				rule.URLPattern = "*"
				rule.Action.Body.Mode, rule.Action.Body.Pattern = "regex", "not present"
				rule.Action.Body.Replacement = "unused"
				s = newRewriteTestService(t, rule)
			} else {
				s = newTestProxyService(t, nil)
			}
			enableConditionRule(t, s, "ALL", "*", 20)
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", fmt.Sprint(length))
				io.WriteString(w, payload)
			}))
			defer origin.Close()
			terminal := make(chan string, 1)
			conn := conditionHTTP1Pipe(t, s, origin.URL, func(p TrafficEntryPatch, cancel context.CancelFunc) {
				if phase == "before delay" && p.ResponseHeaders != nil {
					cancel()
				}
				if p.Metrics == nil || p.Metrics.Response == nil || p.Metrics.Response.State != wantState {
					return
				}
				// The inspector refreshes only on the first terminal transition.
				if phase == "last grant" {
					cancel()
				}
				view, err := s.GetTrafficBodyView(p.TrafficID)
				if err != nil {
					t.Error(err)
					return
				}
				select {
				case terminal <- view.ResponseBody:
				default:
				}
			})
			wire, err := io.ReadAll(conn)
			if err != nil {
				t.Fatal(err)
			}
			e := lastConditionEntry(t, s)
			o := e.NetworkConditions
			if phase == "before delay" {
				if len(wire) != 0 || o.Downstream.StartedAtMicros != -1 || o.Response.BodySize != -1 || e.Response.Metrics.BodySize != -1 || e.Response.Metrics.State != HTTPMessageStateCanceled {
					t.Fatalf("unread response: primary=%+v observations=%+v", e.Response.Metrics, o)
				}
				return
			}
			if phase == "unchanged rewrite" && len(e.RewriteExecutions) != 1 {
				t.Fatal("expected a response pre-read")
			}
			if len(terminal) == 0 || <-terminal != payload {
				t.Error("incomplete body on terminal publication")
			}
			view, err := s.GetTrafficBodyView(e.ID)
			metrics := e.Response.Metrics
			if err != nil || view.ResponseBody != payload || metrics.BodySize != int64(len(payload)) ||
				metrics.State != wantState || metrics.EndedAtMicros != o.Response.EndedAtMicros || e.ResponseMetricsSource == "downstream" {
				t.Fatalf("captured body=%+v err=%v metrics=%+v", view, err, e.Response.Metrics)
			}
			if phase == "last grant" {
				if bytes.HasSuffix(wire, []byte(payload)) || o.Downstream.State == HTTPMessageStateCompleted {
					t.Fatalf("canceled delivery %q: %+v", wire, o.Downstream)
				}
			} else if phase != "truncated" && !bytes.HasSuffix(wire, []byte(payload)) {
				t.Fatalf("unexpected delivery %q", wire)
			}
		})
	}
}

func TestConditionStopBlockedBody(t *testing.T) {
	setTestConfigDir(t)
	svc := newTestProxyService(t, nil)
	enableConditionRule(t, svc, "ALL", "*", 0)
	client := startRecordingTestProxy(t, svc)
	blocked := make(chan struct{})
	release := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: 1\n\n")
		w.(http.Flusher).Flush()
		close(blocked)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer origin.Close()
	defer close(release)
	done := make(chan struct{})
	go func() {
		defer close(done)
		resp, err := client.Get(origin.URL)
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()
	waitForSignal(t, blocked, "blocked body")
	stopDuringConditionRead(t, svc)
	waitForSignal(t, done, "disconnect")
}

func TestConditionStopBlockedUpload(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	enableConditionRule(t, s, "ALL", "*", 0)
	client := startRecordingTestProxy(t, s)
	proxyURL, _ := client.Transport.(*http.Transport).Proxy(nil)
	ready := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(ready)
		io.Copy(io.Discard, r.Body)
	}))
	defer origin.Close()
	conn, err := net.DialTimeout("tcp", proxyURL.Host, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := fmt.Fprintf(conn, "POST %s/ HTTP/1.1\r\nHost: %s\r\nContent-Length: 100000\r\n\r\nprefix", origin.URL, strings.TrimPrefix(origin.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	waitForSignal(t, ready, "partial request")
	stopDuringConditionRead(t, s)
}

func stopDuringConditionRead(t *testing.T, svc *ProxyService) {
	t.Helper()
	_, life := newestLifecycle(t, svc)
	stopped := make(chan struct{})
	go func() { svc.Stop(); close(stopped) }()
	waitForSignal(t, stopped, "stop during a blocked body read")
	requireSettled(t, life)
}
