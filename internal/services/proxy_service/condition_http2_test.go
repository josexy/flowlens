package proxyservice

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/josexy/mitmproxy-go/v2"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptrace"
)

// Require actual downstream connection identity, including after RST_STREAM.
// Limiting connections alone could miss a transparent reconnect.
type conditionConnections struct {
	mu   sync.Mutex
	seen map[net.Conn]int
}

func (c *conditionConnections) track(ctx context.Context) context.Context {
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.seen == nil {
			c.seen = make(map[net.Conn]int)
		}
		c.seen[i.Conn]++
	}})
}
func (c *conditionConnections) require(t *testing.T, connections, requests int) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, count := range c.seen {
		n += count
	}
	if len(c.seen) != connections || n != requests {
		t.Fatalf("connections %v, want %d for %d requests", c.seen, connections, requests)
	}
}

func (s *conditionScheduler) requireIdle(t *testing.T) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, b := range s.budgets {
		if n := b.ready.Len(); n != 0 {
			t.Errorf("scope %v retained %d waiters", k, n)
		}
	}
}

func TestConditionHTTP2DownloadIsolation(t *testing.T) {
	var connections conditionConnections
	var s conditionScheduler
	const window = 64 << 10
	large := bytes.Repeat([]byte("entity"), 1<<20)
	heldSent := make(chan mitmproxy.HTTPResponseSendResult, 1)
	crossed := make(chan struct{})
	var once sync.Once
	origin := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Errorf("origin %s", r.Proto)
		}
		switch r.URL.Path {
		case "/held", "/large":
			w.Write(large)
		default:
			io.WriteString(w, "ok")
		}
	})
	client, url := startTimingProbe(t, 2, origin, func(ctx context.Context, r *http.Request, call mitmproxy.HTTPDelegatedInvoker) (*http.Response, error) {
		resp, err := call.Invoke(r)
		if err != nil || r.URL.Path == "/bypass" {
			return resp, err
		}
		scope := "shared"
		if r.URL.Path == "/other" {
			scope = "independent"
		}
		if r.URL.Path == "/held" {
			if err := mitmproxy.SetHTTPResponseSendObserver(resp, func(result mitmproxy.HTTPResponseSendResult) { heldSent <- result }); err != nil {
				return resp, err
			}
		}
		var count int
		resp.Body = s.pace(resp.Body, conditionKey{rule: scope}, 4<<20, conditionWait{ctx: ctx}, func(time.Duration) {
			if r.URL.Path == "/held" {
				count++
				// The writer can hold one pending chunk beyond the advertised window.
				if count > 1 {
					once.Do(func() { close(crossed) })
				}
			}
		})
		return resp, nil
	})
	tr := client.Transport.(*http.Transport)
	tr.HTTP2 = &http.HTTP2Config{MaxReceiveBufferPerStream: window}
	tr.MaxConnsPerHost = 1
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	get := func(ctx context.Context, path string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(connections.track(ctx), "GET", url+path, nil)
		if err != nil {
			return nil, err
		}
		return client.Do(req)
	}
	held, err := get(ctx, "/held")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Body.Close()
	if held.ProtoMajor != 2 {
		t.Fatal(held.Proto)
	}
	select {
	case <-crossed:
	case <-time.After(time.Second):
		t.Fatal("held stream did not start")
	}
	check := func(path string, want []byte) error {
		resp, err := get(t.Context(), path)
		if err != nil {
			return err
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || !bytes.Equal(b, want) || resp.ProtoMajor != 2 {
			return fmt.Errorf("%s %s got %d bytes: %v", path, resp.Proto, len(b), err)
		}
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- check("/large", large) }()
	for _, path := range []string{"/short", "/other", "/bypass"} {
		if err := check(path, []byte("ok")); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-heldSent:
		t.Fatalf("stalled stream finished: %+v", result)
	default:
	}
	cancel()
	select {
	case result := <-heldSent:
		if result.Err == nil || result.BodyBytes < window || result.BodyBytes >= int64(len(large)) {
			t.Fatalf("reset %+v", result)
		}
		t.Logf("held accepted=%d, ready sibling=%d", result.BodyBytes, len(large))
	case <-time.After(2 * time.Second):
		t.Fatal("missing reset result")
	}
	if err := check("/still-alive", []byte("ok")); err != nil {
		t.Fatal(err)
	}
	connections.require(t, 1, 6)
	s.requireIdle(t)
}

// Exercise both windows in the ingress direction. The origin declines to
// read the first upload. HEADERS still work at zero connection DATA credit.
func TestConditionHTTP2UploadIsolation(t *testing.T) {
	for _, limited := range []bool{false, true} {
		t.Run(fmt.Sprintf("limited=%t", limited), func(t *testing.T) {
			var connections conditionConnections
			var s conditionScheduler
			const window = 1 << 20
			var produced conditionEndpoint
			var forwarded conditionEndpoint
			var bypassRead conditionEndpoint
			var bypassBytes conditionEndpoint
			received := make(chan struct{})
			release := make(chan struct{})
			defer close(release)
			origin := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.ProtoMajor != 2 {
					t.Errorf("upstream %s", r.Proto)
				}
				switch r.URL.Path {
				case "/held":
					select {
					case <-r.Context().Done():
					case <-release:
					}
					return
				case "/bypass":
					close(received)
					if _, err := io.Copy(&bypassBytes, r.Body); err != nil {
						return
					}
				}
				io.WriteString(w, "ok")
			})
			client, url := startTimingProbe(t, 2, origin, func(ctx context.Context, r *http.Request, call mitmproxy.HTTPDelegatedInvoker) (*http.Response, error) {
				if r.URL.Path == "/bypass" {
					r.Body = struct {
						io.Reader
						io.Closer
					}{io.TeeReader(r.Body, &bypassRead), r.Body}
				}
				if r.URL.Path == "/held" {
					if limited {
						r.Body = s.pace(r.Body, conditionKey{upload: true}, 4<<20, conditionWait{ctx: ctx}, nil)
					}
					r.Body = struct {
						io.Reader
						io.Closer
					}{io.TeeReader(r.Body, &forwarded), r.Body}
				}
				return call.Invoke(r)
			})
			client.Transport.(*http.Transport).MaxConnsPerHost = 1
			send := func(ctx context.Context, path string, body io.Reader) error {
				req, err := http.NewRequestWithContext(connections.track(ctx), "POST", url+path, body)
				if err != nil {
					return err
				}
				resp, err := client.Do(req)
				if err != nil {
					return err
				}
				defer resp.Body.Close()
				b, err := io.ReadAll(resp.Body)
				if err != nil || resp.ProtoMajor != 2 || string(b) != "ok" {
					return fmt.Errorf("%s %q %v", resp.Proto, b, err)
				}
				return nil
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			held := make(chan error, 1)
			go func() { held <- send(ctx, "/held", io.TeeReader(io.LimitReader(conditionData{}, 8*window), &produced)) }()
			deadline := time.Now().Add(2 * time.Second)
			for {
				before := produced.n.Load()
				if time.Now().After(deadline) {
					t.Fatalf("no backpressure: %d produced, %d forwarded", before, forwarded.n.Load())
				}
				time.Sleep(30 * time.Millisecond)
				if before > window && before == produced.n.Load() && forwarded.n.Load() >= window {
					break
				}
			}
			t.Logf("before sibling: produced %d, read at proxy %d", produced.n.Load(), forwarded.n.Load())
			if err := send(t.Context(), "/headers", nil); err != nil {
				t.Fatal(err)
			}
			bypass := make(chan error, 1)
			go func() { bypass <- send(t.Context(), "/bypass", bytes.NewReader([]byte("ok"))) }()
			select {
			case <-received:
			case <-time.After(time.Second):
				t.Fatal("missing bypass headers")
			}
			blocked := false
			select {
			case err := <-bypass:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				blocked = true
			}
			t.Logf("before reset: bypass proxy %d/2, origin %d/2", bypassRead.n.Load(), bypassBytes.n.Load())
			cancel()
			if err := <-held; err == nil {
				t.Error("held stream succeeded")
			}
			if blocked {
				if err := <-bypass; err != nil {
					t.Fatal(err)
				}
				t.Logf("after reset: bypass body %d/2", bypassBytes.n.Load())
			}
			if err := send(t.Context(), "/alive", nil); err != nil {
				t.Fatal(err)
			}
			connections.require(t, 1, 4)
			s.requireIdle(t)
			if blocked {
				t.Error("sibling DATA blocked while the held stream consumed connection credit")
			}
		})
	}
}
