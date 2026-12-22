package proxyservice

import (
	"context"
	"io"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	http "github.com/josexy/xhttp"
)

func SetNetworkConditions(s *ProxyService, c *conditions.Service) { s.conditions = c }

type conditionListener struct {
	ctx       context.Context
	service   *conditions.Service
	scheduler conditionScheduler
	draw      func(int64) int64
	mu        sync.Mutex
	active    sync.WaitGroup
}

func newConditionListener(ctx context.Context, c *conditions.Service) *conditionListener {
	return &conditionListener{ctx: ctx, service: c, draw: rand.Int64N}
}

// Cancel under the admission lock so the last active.Add precedes Wait.
func (l *conditionListener) stop(cancel context.CancelFunc) {
	l.mu.Lock()
	cancel()
	l.mu.Unlock()
	l.active.Wait()
}

type conditionExchange struct {
	listener         *conditionListener
	selection        conditions.Selection
	offset           int64
	wait             conditionWait
	finish           func()
	upload, download conditionTotals
	capture          *captureExchange
}

type conditionTotals struct {
	delay, bandwidth atomic.Int64
	interrupted      atomic.Bool
}

func (l *conditionListener) selectRequest(r *http.Request, rawURL string) *conditionExchange {
	if l.service == nil || !eligibleHTTPExchange(r) {
		return nil
	}
	http11 := r.ProtoMajor == 1 && r.ProtoMinor == 1
	if !http11 && r.ProtoMajor != 2 {
		return nil
	}
	// URL.String discards the entire RawPath if it contains a literal such
	// as "中", turning an unrelated %2F into a slash. Repair only the match URL.
	if escaped := escapePathLiterals(r.URL.RawPath); escaped != r.URL.RawPath {
		u := *r.URL
		u.RawPath = escaped
		rawURL = u.String()
	}
	choice, ok := l.service.Match(r.Method, rawURL)
	if !ok {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ctx.Err() != nil {
		return nil
	}
	l.active.Add(1)
	sim := &conditionExchange{listener: l, selection: choice, wait: conditionWait{ctx: r.Context(), stop: l.ctx.Done(), release: choice.Release}, finish: sync.OnceFunc(l.active.Done)}
	if j := choice.Profile.JitterMS; j > 0 {
		sim.offset = l.draw(2*j+1) - j
	}
	return sim
}

func (s *conditionExchange) delay(upload bool) error {
	total := s.selection.Profile.LatencyMS + s.offset
	ms, totals := total-total/2, &s.download
	if upload {
		ms, totals = total/2, &s.upload
	}
	if active, err := s.wait.check(nil); !active || ms == 0 {
		return err
	}
	start := time.Now()
	active, err := s.wait.wait(nil, nil, time.Duration(ms)*time.Millisecond)
	totals.delay.Add(int64(time.Since(start)))
	if !active {
		totals.interrupted.Store(true)
	}
	if x := s.capture; x != nil {
		x.mu.Lock()
		x.publishMetricsLocked(true)
		x.mu.Unlock()
	}
	return err
}

func (s *conditionExchange) pace(source io.ReadCloser, upload bool) io.ReadCloser {
	rate, totals := s.selection.Profile.DownloadKbps, &s.download
	if upload {
		rate, totals = s.selection.Profile.UploadKbps, &s.upload
	}
	if rate == conditions.Unlimited {
		return source
	}
	key := conditionKey{rule: s.selection.RuleID, upload: upload}
	return s.listener.scheduler.pace(source, key, conditions.BytesPerSecond(rate), s.wait, func(d time.Duration) {
		totals.bandwidth.Add(int64(d))
		if active, _ := s.wait.check(nil); !active {
			totals.interrupted.Store(true)
		}
	})
}
func (s *conditionExchange) paceRequest(req *http.Request) {
	req.Body = s.pace(req.Body, true)
	if get := req.GetBody; get != nil && s.selection.Profile.UploadKbps != conditions.Unlimited {
		req.GetBody = func() (io.ReadCloser, error) {
			src, err := get()
			if err != nil {
				return nil, err
			}
			return s.pace(src, true), nil
		}
	}
}
