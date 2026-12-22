package proxyservice

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	"github.com/josexy/mitmproxy-go/v2"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
)

func startTimingProbe(t *testing.T, proto int, handler http.Handler, interceptor mitmproxy.HTTPInterceptor) (*http.Client, string) {
	t.Helper()
	setTestConfigDir(t)
	server := httptest.NewUnstartedServer(handler)
	server.EnableHTTP2 = proto == 2
	// Give the origin ample connection credit. A stalled upload can
	// exhaust its stream window without consuming a sibling's capacity.
	server.Config.HTTP2 = &http.HTTP2Config{MaxReceiveBufferPerConnection: 32 << 20}
	server.StartTLS()
	t.Cleanup(server.Close)
	client := startInterceptorProxy(t, newTestProxyService(t, nil), interceptor, mitmproxy.WithUpstreamHTTPTrace(), mitmproxy.WithSkipVerifySSLFromServer(), mitmproxy.WithDisableProxy(), conditionReceiveWindows())
	tr := client.Transport.(*http.Transport)
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	tr.ForceAttemptHTTP2 = proto == 2
	return client, server.URL
}

func TestConditionsTransportBoundaries(t *testing.T) {
	for _, proto := range []int{1, 2} {
		for _, mode := range []string{"normal", "pre-read", "bodyless", "canceled"} {
			t.Run(fmt.Sprint(proto, "/", mode), func(t *testing.T) {
				const payload = "encoded entity"
				var mu sync.Mutex
				events := map[mitmproxy.HTTPExchangeTimingPhase]mitmproxy.HTTPExchangeTimingEvent{}
				sent := make(chan mitmproxy.HTTPResponseSendResult, 2)
				origin := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.ProtoMajor != proto {
						t.Errorf("upstream protocol %s", r.Proto)
					}
					if mode == "bodyless" {
						w.WriteHeader(204)
						return
					}
					io.WriteString(w, payload)
				})
				client, url := startTimingProbe(t, proto, origin, func(ctx context.Context, r *http.Request, call mitmproxy.HTTPDelegatedInvoker) (*http.Response, error) {
					if !mitmproxy.ObserveHTTPExchangeTiming(ctx, func(e mitmproxy.HTTPExchangeTimingEvent) {
						mu.Lock()
						defer mu.Unlock()
						events[e.Phase] = e
					}) {
						return nil, errors.New("no upstream trace")
					}
					resp, err := call.Invoke(r)
					if err != nil {
						return nil, err
					}
					if err = mitmproxy.SetHTTPResponseSendObserver(resp, func(result mitmproxy.HTTPResponseSendResult) {
						// Upstream uses QPC on Windows, the send result uses the system
						// clock. Establish causality from actual callbacks across clocks.
						mu.Lock()
						ended := events[mitmproxy.HTTPExchangeResponseEnded].Complete
						mu.Unlock()
						if !ended {
							t.Error("downstream callback before upstream EOF")
						}
						sent <- result
					}); err != nil {
						return nil, err
					}
					if mode == "pre-read" || mode == "canceled" {
						b, err := io.ReadAll(resp.Body)
						resp.Body.Close()
						if err != nil {
							return resp, err
						}
						resp.Body = io.NopCloser(bytes.NewReader(b))
					}
					time.Sleep(5 * time.Millisecond)
					if len(sent) != 0 {
						t.Error("premature send completion")
					}
					if mode == "canceled" {
						return resp, errors.Join(context.Canceled, mitmproxy.ErrDropHTTP)
					}
					return resp, nil
				})
				resp, err := client.Get(url)
				want := payload
				if mode == "bodyless" {
					want = ""
				}
				if mode == "canceled" {
					if err == nil {
						resp.Body.Close()
						t.Fatal("canceled send succeeded")
					}
				} else {
					if err != nil {
						t.Fatal(err)
					}
					b, err := io.ReadAll(resp.Body)
					resp.Body.Close()
					if err != nil || string(b) != want || resp.ProtoMajor != proto {
						t.Fatal(resp.Proto, string(b), err)
					}
				}
				select {
				case result := <-sent:
					mu.Lock()
					defer mu.Unlock()
					start, write, first, end := events[mitmproxy.HTTPExchangeRequestStarted], events[mitmproxy.HTTPExchangeRequestEnded], events[mitmproxy.HTTPExchangeResponseStarted], events[mitmproxy.HTTPExchangeResponseEnded]
					if len(events) != 4 || start.Timestamp.IsZero() || !write.Complete || !end.Complete || write.Timestamp.Before(start.Timestamp) || first.Timestamp.Before(start.Timestamp) || end.Timestamp.Before(first.Timestamp) || result.EndedAt.IsZero() || len(sent) > 0 {
						t.Fatalf("trace %+v send %+v", events, result)
					}
					if mode == "canceled" {
						if !result.Canceled || result.Err == nil || !result.StartedAt.IsZero() || result.BodyBytes != 0 {
							t.Fatal(result)
						}
					} else if result.Err != nil || result.StartedAt.IsZero() || result.EndedAt.Before(result.StartedAt) || result.BodyBytes != int64(len(want)) || (mode != "normal" && result.StartedAt.Before(end.Timestamp)) {
						t.Fatal(result)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("missing send result")
				}
			})
		}
	}
}

func TestConditionCaptureAttempts(t *testing.T) {
	for _, tc := range []struct {
		err   error
		state HTTPMessageState
	}{{context.Canceled, HTTPMessageStateCanceled}, {io.ErrUnexpectedEOF, HTTPMessageStateFailed}, {context.DeadlineExceeded, HTTPMessageStateFailed}} {
		s := newTestProxyService(t, nil)
		e := s.newTrafficEntry(TrafficEntry{Type: "https", Request: &HTTPMessage{}})
		x := newCaptureExchange(s, t.Context(), e)
		x.release = e.lifecycle.hold()
		sim := &conditionExchange{}
		sim.attach(x)
		x.awaitDownstreamSend = true
		start := time.Now()
		startCaptureAttempt(x, start, 1, false)
		x.requestBodyFinished(50, true, nil)
		emitHTTPExchangeTiming(x, mitmproxy.HTTPExchangeResponseStarted, start.Add(time.Millisecond), 1, false, nil)
		emitHTTPExchangeTiming(x, mitmproxy.HTTPExchangeRequestEnded, start.Add(time.Millisecond), 1, false, io.ErrUnexpectedEOF)
		before := e.NetworkConditions
		sim.upload.bandwidth.Add(17000)
		startCaptureAttempt(x, start.Add(3*time.Millisecond), 2, false)
		emitHTTPExchangeTiming(x, mitmproxy.HTTPExchangeResponseEnded, start.Add(4*time.Millisecond), 1, true, nil)
		if o := e.NetworkConditions; o.Request.BodySize != -1 || o.Request.EndedAtMicros != -1 || o.Response.StartedAtMicros != -1 || o.Response.EndedAtMicros != -1 || o.Request.StartedAtMicros != start.UnixMicro() || before.Request.BodySize != 50 || o.Upload.BandwidthMicros != 17 {
			t.Fatal(o, before)
		}
		first := start.Add(7 * time.Millisecond)
		emitHTTPExchangeTiming(x, mitmproxy.HTTPExchangeResponseStarted, first, 2, false, nil)
		emitHTTPExchangeTiming(x, mitmproxy.HTTPExchangeResponseEnded, first.Add(time.Microsecond), 2, true, nil)
		x.rawBodyFinished(120, true, nil)
		x.observeConditionSend(mitmproxy.HTTPResponseSendResult{StartedAt: first, EndedAt: first.Add(4 * time.Millisecond), BodyBytes: 12, Err: tc.err, Canceled: true}, false)
		o := e.NetworkConditions
		if o.Downstream.State != tc.state || o.Downstream.BodySize != 12 || o.Response.State != HTTPMessageStateCompleted || o.Response.BodySize != 120 || e.Response.Metrics.EndedAtMicros != first.UnixMicro()+1 || o.Request.EndedAtMicros != -1 {
			t.Fatal(o)
		}
		x.settle()
		requireUnsettled(t, e.lifecycle)
		emitHTTPExchangeTiming(x, mitmproxy.HTTPExchangeRequestEnded, first.Add(5*time.Millisecond), 2, true, nil)
		requireSettled(t, e.lifecycle)
		if e.NetworkConditions.Request.EndedAtMicros <= e.NetworkConditions.Response.EndedAtMicros {
			t.Fatal("overlap lost")
		}
	}
}

func TestConditionUneditedResponsePause(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	enableConditionRule(t, s, "ALL", "*", 20)
	rules := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "inspect", URLPattern: "*", BreakResponse: true})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "origin") }))
	defer origin.Close()
	client := startRecordingTestProxy(t, s)
	done := make(chan error, 1)
	go func() {
		resp, err := client.Get(origin.URL)
		if err == nil {
			_, err = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		done <- err
	}()
	item := waitBreakpoint(t, rules.Broker, 0)
	if err := rules.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: breakpointservice.Execute}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	e := lastConditionEntry(t, s)
	o := e.NetworkConditions
	if e.ResponseMetricsSource != "downstream" || o.Response.EndedAtMicros < 0 || o.Response.EndedAtMicros >= o.Downstream.StartedAtMicros || o.Downstream.EndedAtMicros != e.Response.Metrics.EndedAtMicros || o.Response.BodySize != 6 {
		t.Fatalf("%+v %+v", o, e.Response)
	}
}

func TestConditionLiveBoundaries(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	e := s.newTrafficEntry(TrafficEntry{Type: "http", Request: &HTTPMessage{}})
	x := newCaptureExchange(s, t.Context(), e)
	sim := &conditionExchange{}
	sim.selection.RuleName = "unique-live-marker"
	sim.attach(x)
	x.publishMetricsLocked(true)
	rev := e.Revision
	for range 5000 {
		sim.upload.bandwidth.Add(1234)
	}
	if rev != e.Revision || e.NetworkConditions.Upload.BandwidthMicros != 0 {
		t.Fatal("grant published")
	}
	x.publishMetricsLocked(true)
	p := newTrafficMetricsPatch(e)
	if p.NetworkConditions.Upload.BandwidthMicros != 6170 {
		t.Fatal(p)
	}
	ev := TrafficPatchEvent{Patch: p}
	b := newLiveEventBatcher(liveEventBatcherOptions{MaxPendingBytes: ev.liveSize() - 1}, func(LiveBatch) {})
	defer b.Close()
	if !errors.Is(b.Publish(ev), errLiveEventDropped) {
		t.Fatal("uncharged live annotation")
	}
	if err := s.RestartCapture(false); err != nil {
		t.Fatal(err)
	}
	replacement := s.newTrafficEntry(TrafficEntry{Type: "http", Request: &HTTPMessage{}})
	if replacement.ID != e.ID || !s.storeTrafficEntry(replacement) {
		t.Fatal("ID reuse")
	}
	x.observeConditionSend(mitmproxy.HTTPResponseSendResult{EndedAt: time.Now()}, false)
	if current, _ := s.trafficEntries.Get(e.ID); current.NetworkConditions != nil {
		t.Fatal("stale diagnostics restored")
	}
}

func TestConditionExportBoundaries(t *testing.T) {
	f := spillFixtures()[0]
	before := encodedHBIN(t, f)
	f.entry.NetworkConditions = &NetworkObservation{RuleName: "unique-live-marker"}
	if !bytes.Equal(before, encodedHBIN(t, f)) {
		t.Fatal("HBIN changed")
	}
	for _, options := range []HARWriteOptions{{}, {Redact: true}} {
		for _, fixture := range harGoldenFixtures() {
			_, plain, _ := writeTestHAR(t, fixture.inputs(), options)
			inputs := fixture.inputs()
			for _, input := range inputs {
				if input.Entry != nil {
					input.Entry.NetworkConditions = f.entry.NetworkConditions
				}
			}
			_, annotated, _ := writeTestHAR(t, inputs, options)
			if !bytes.Equal(plain, annotated) {
				t.Fatal(fixture.name, "live annotations changed HAR")
			}
		}
	}
}
