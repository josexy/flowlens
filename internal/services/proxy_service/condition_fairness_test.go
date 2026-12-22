package proxyservice

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
)

type conditionEndpoint struct{ n atomic.Int64 }

func (c *conditionEndpoint) Write(p []byte) (int, error) { c.n.Add(int64(len(p))); return len(p), nil }

type conditionData struct{}

func (conditionData) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// Opt in to four minutes of real-time measurements. Use only endpoint
// deltas, never grant counts, cached payloads or timing estimates.
func TestConditionLoopbackFairness(t *testing.T) {
	if os.Getenv("FLOWLENS_CONDITION_BENCH") != "1" {
		t.Skip("set FLOWLENS_CONDITION_BENCH=1 for real-time measurements")
	}
	for _, upload := range []bool{false, true} {
		for _, separate := range []bool{false, true} {
			for _, n := range []int{1, 2, 4, 8, 16} {
				t.Run(fmt.Sprintf("upload=%t/separate=%t/n=%d", upload, separate, n), func(t *testing.T) {
					measureConditionFairness(t, n, upload, separate)
				})
			}
		}
	}
}

func measureConditionFairness(t *testing.T, n int, upload, separate bool) {
	const rate = 250000 // 2 Mbps
	flows := make([]conditionEndpoint, n)
	setTestConfigDir(t)
	svc := newTestProxyService(t, nil)
	c := attachConditions(t, svc)
	var conns conditionConnections
	var baseline atomic.Bool
	baseline.Store(true)
	origin := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Errorf("origin %s", r.Proto)
		}
		if r.URL.Path == "/warm" {
			w.WriteHeader(204)
			return
		}
		i, err := strconv.Atoi(r.URL.Path[1:])
		if err != nil {
			t.Error(err)
			return
		}
		if upload {
			io.Copy(&flows[i], r.Body)
		} else if baseline.Load() {
			io.CopyN(w, conditionData{}, 1<<20)
		} else {
			io.Copy(w, conditionData{})
		}
	})
	server := httptest.NewUnstartedServer(origin)
	server.EnableHTTP2 = true
	server.Config.HTTP2 = &http.HTTP2Config{MaxReceiveBufferPerConnection: 32 << 20}
	server.StartTLS()
	t.Cleanup(server.Close)
	url := server.URL
	client := startRecordingTestProxy(t, svc)
	client.Transport.(*http.Transport).ForceAttemptHTTP2 = true
	if _, err := svc.SetRecordingPaused(true); err != nil {
		t.Fatal(err)
	}
	count := 1
	if separate {
		count = n
	}
	clients := make([]*http.Client, count)
	for i := range clients {
		tr := client.Transport.(*http.Transport).Clone()
		tr.MaxConnsPerHost = 1
		clients[i] = &http.Client{Transport: tr, Timeout: 30 * time.Second}
		t.Cleanup(tr.CloseIdleConnections)
	}
	run := func(ctx context.Context, i int, warm bool) error {
		var body io.Reader
		path := "/" + strconv.Itoa(i)
		if warm {
			path = "/warm"
		} else if upload {
			body = conditionData{}
			if baseline.Load() {
				body = io.LimitReader(body, 1<<20)
			}
		}
		req, err := http.NewRequestWithContext(conns.track(ctx), "POST", url+path, body)
		if err != nil {
			return err
		}
		resp, err := clients[i%count].Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.ProtoMajor != 2 || resp.StatusCode >= 300 {
			return fmt.Errorf("%s %s", resp.Proto, resp.Status)
		}
		_, err = io.Copy(&flows[i], resp.Body)
		return err
	}
	for i := range clients {
		if err := run(t.Context(), i, true); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	if err := run(t.Context(), 0, false); err != nil {
		t.Fatal(err)
	}
	// Strip the coarse Windows monotonic component for the short control.
	base := float64(flows[0].n.Load()) / time.Now().Round(0).Sub(start.Round(0)).Seconds()
	if math.IsInf(base, 0) || base <= rate || flows[0].n.Load() != 1<<20 {
		t.Fatalf("baseline %.1f B/s, %d bytes", base, flows[0].n.Load())
	}
	baseline.Store(false)
	c.Enabled = true
	c.Global = conditions.Profile{Preset: conditions.Custom, UploadKbps: rate / 125, DownloadKbps: rate / 125}
	if _, err := svc.conditions.Apply(c); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	var group sync.WaitGroup
	defer func() { cancel(); group.Wait() }()
	for i := range n {
		group.Go(func() {
			err := run(ctx, i, false)
			if ctx.Err() == nil {
				t.Errorf("flow %d stopped early: %v", i, err)
			}
		})
	}
	time.Sleep(2 * time.Second)
	delta := make([]int64, n)
	start = time.Now()
	for i := range flows {
		delta[i] = -flows[i].n.Load()
	}
	time.Sleep(10 * time.Second)
	elapsed := time.Since(start).Seconds()
	var sum, squares float64
	for i := range flows {
		delta[i] += flows[i].n.Load()
		x := float64(delta[i])
		sum += x
		squares += x * x
		if x <= 0 {
			t.Errorf("flow %d made no progress", i)
		}
	}
	cancel()
	group.Wait()
	conns.require(t, count, count+n+1)
	speed, jain := sum/elapsed, sum*sum/(float64(n)*squares)
	t.Logf("baseline %.0f B/s, %.3fs, %.0f B/s, error %.3f%%, Jain %.5f bytes %v", base, elapsed, speed, 100*(speed/rate-1), jain, delta)
	if math.Abs(speed/rate-1) > 0.05 || jain < 0.95 {
		t.Errorf("rate or fairness outside target")
	}
}
