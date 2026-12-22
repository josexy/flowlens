package proxyservice

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
)

func TestConditionScheduler(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s conditionScheduler
		w := conditionWait{ctx: t.Context()}
		start := time.Now()
		key := conditionKey{}
		for range 3000 {
			// A new exchange for every byte cannot obtain a new burst.
			if err := s.flow(key, 375).grant(w, nil, 1); err != nil {
				t.Fatal(err)
			}
		}
		if d := time.Since(start); d < 8*time.Second-time.Nanosecond || d > 8*time.Second {
			t.Fatal(d)
		}
		time.Sleep(50 * time.Millisecond)
		start = time.Now()
		for range 3 {
			if err := s.flow(key, 1000).grant(w, nil, 10); err != nil {
				t.Fatal(err)
			}
		}
		if d := time.Since(start); d < 20*time.Millisecond || d > 30*time.Millisecond {
			t.Fatal("burst", d)
		}
		// Concurrent connections and old/new rates each spend their own
		// service time on one clock. Other scopes and directions overlap.
		start = time.Now()
		for i, k := range []conditionKey{key, key, {upload: true}, {rule: "a"}, {rule: "b"}} {
			go func() {
				rate := int64(1000 + i*1000)
				f := s.flow(k, rate)
				for range 10 {
					if err := f.grant(w, nil, f.quantum); err != nil {
						t.Error(err)
						return
					}
				}
			}()
			synctest.Wait()
		}
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		s.mu.Lock()
		for k, b := range s.budgets {
			if (b.ready.Len() > 0) != (k == key) {
				t.Errorf("queue %v %d", k, b.ready.Len())
			}
		}
		s.mu.Unlock()
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		if b := s.budgets[key]; b.ready.Len() != 0 || b.through.Sub(start) != 200*time.Millisecond {
			t.Fatalf("%+v", b)
		}
	})
}

func TestConditionRotation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s conditionScheduler
		w := conditionWait{ctx: t.Context()}
		key := conditionKey{}
		start := time.Now()
		for range 3 {
			go func() {
				f := s.flow(key, 1000)
				for range 10 {
					if err := f.grant(w, nil, 10); err != nil {
						t.Error(err)
						return
					}
				}
			}()
			synctest.Wait()
		}
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			if err := s.flow(key, 1000).grant(conditionWait{ctx: ctx}, nil, 10); !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		if err := s.flow(key, 1000).grant(w, nil, 1); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d != 31*time.Millisecond {
			t.Fatal("first rotation", d)
		}
		time.Sleep(270 * time.Millisecond)
		synctest.Wait()
		if b := s.budgets[key]; b.ready.Len() != 0 || b.through.Sub(start) != 301*time.Millisecond {
			t.Fatalf("idle redistribution %+v", b)
		}
	})
}

func TestConditionUnequalReadsShareBytes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s conditionScheduler
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var totals [2]int
		for i, size := range []int{5, 10} {
			go func() {
				// Both sources stay ready. One needs two reads per 10-byte turn.
				body := s.pace(io.NopCloser(conditionData{}), conditionKey{}, 1000, conditionWait{ctx: ctx}, nil)
				defer body.Close()
				buf := make([]byte, size)
				for {
					n, err := body.Read(buf)
					totals[i] += n
					if err != nil {
						return
					}
				}
			}()
			synctest.Wait()
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		cancel()
		synctest.Wait()
		a, b := float64(totals[0]), float64(totals[1])
		jain := (a + b) * (a + b) / (2 * (a*a + b*b))
		t.Logf("bytes=%v Jain=%.3f", totals, jain)
		if a+b < 2850 || a+b > 3150 || jain < .95 {
			t.Fatal("unequal reads violated throughput or fairness limits")
		}
		s.requireIdle(t)
	})
}

func TestConditionReaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newConditionListener(t.Context(), nil)
		sim := &conditionExchange{listener: l, wait: conditionWait{ctx: t.Context()}}
		sim.selection.Profile = conditions.Profile{Preset: conditions.Custom, UploadKbps: 8, DownloadKbps: 8}
		if sim.pace(nil, true) != nil || sim.pace(http.NoBody, false) != http.NoBody {
			t.Fatal("missing vs empty")
		}
		for _, n := range []int{1, 7, 33, 8192} {
			const content = "123456789012345678901234567890"
			req := httptest.NewRequest("POST", "https://a/", io.NopCloser(iotest.DataErrReader(strings.NewReader(content))))
			req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(content)), nil }
			sim.paceRequest(req)
			retry, err := req.GetBody()
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range []io.ReadCloser{req.Body, retry} {
				start := time.Now()
				var out bytes.Buffer
				b := make([]byte, n)
				for {
					got, e := r.Read(b)
					if got > 10 {
						t.Fatal("unbounded read", got)
					}
					out.Write(b[:got])
					if e == io.EOF {
						break
					}
					if e != nil {
						t.Fatal(e)
					}
				}
				if out.String() != content || time.Since(start) != 30*time.Millisecond {
					t.Fatal(out.String(), time.Since(start))
				}
				r.Close()
			}
		}
		if sim.upload.snapshot().BandwidthMicros != 240000 {
			t.Fatal(sim.upload.snapshot())
		}
	})
}

func TestConditionWaitCancellation(t *testing.T) {
	for _, phase := range []string{"request", "response", "bandwidth", "closed", "off", "timeout"} {
		t.Run(phase, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newConditionListener(t.Context(), nil)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if phase == "timeout" {
					var stop context.CancelFunc
					ctx, stop = context.WithTimeout(ctx, 2*time.Millisecond)
					defer stop()
				}
				release := make(chan struct{})
				sim := &conditionExchange{listener: l, wait: conditionWait{ctx: ctx, release: release}}
				sim.selection.Profile = conditions.Profile{Preset: conditions.Custom, LatencyMS: 400, UploadKbps: 1, DownloadKbps: 1}
				results := make(chan error, 2)
				var readers []io.ReadCloser
				if phase == "request" || phase == "response" {
					go func() { results <- sim.delay(phase == "request") }()
				} else {
					for range 2 {
						r := sim.pace(io.NopCloser(strings.NewReader("ab")), true)
						readers = append(readers, r)
						go func() {
							b, err := io.ReadAll(r)
							if phase == "off" && string(b) != "ab" {
								t.Error(b)
							}
							results <- err
						}()
					}
				}
				time.Sleep(2 * time.Millisecond)
				want := error(context.Canceled)
				switch phase {
				case "timeout":
					want = context.DeadlineExceeded
				case "off":
					close(release)
					want = nil
				case "closed":
					for _, r := range readers {
						r.Close()
					}
					want = io.ErrClosedPipe
				default:
					cancel()
				}
				for range max(1, len(readers)) {
					if err := <-results; !errors.Is(err, want) {
						t.Fatal(err)
					}
				}

				if phase == "response" {
					if sim.download.snapshot().DelayMicros != 2000 {
						t.Fatal(sim.download.snapshot())
					}
				} else if phase != "closed" && !sim.upload.snapshot().Interrupted {
					t.Fatal("missed interrupted wait")
				}
				l.scheduler.requireIdle(t)
			})
		})
	}
}
