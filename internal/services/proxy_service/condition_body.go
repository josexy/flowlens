package proxyservice

import (
	"io"
	"sync"
	"time"

	"github.com/josexy/mitmproxy-go/v2"
	http "github.com/josexy/xhttp"
)

// Reserve credit for sibling uploads before a reused connection can be
// throttled. The connection window covers all 250 xhttp stream windows.
func conditionReceiveWindows() mitmproxy.Option {
	return mitmproxy.WithHTTP2ReceiveWindows(16<<20, 64<<10)
}

// The sole pending chunk is already in the caller's buffer. Never read
// ahead to fill a quantum, in particular for event streams and trailers.
type conditionBody struct {
	source    io.ReadCloser
	flow      *conditionFlow
	wait      conditionWait
	closed    chan struct{}
	closeOnce sync.Once
	closeErr  error
	observe   func(time.Duration)
}

func (s *conditionScheduler) pace(source io.ReadCloser, key conditionKey, rate int64, w conditionWait, observe func(time.Duration)) io.ReadCloser {
	if source == nil || source == http.NoBody || rate == 0 {
		return source
	}
	return &conditionBody{source: source, flow: s.flow(key, rate), wait: w, closed: make(chan struct{}), observe: observe}
}
func (b *conditionBody) Read(p []byte) (int, error) {
	active, err := b.wait.check(b.closed)
	if err != nil {
		return 0, err
	}
	if !active {
		return b.source.Read(p)
	}
	n, err := b.source.Read(p[:min(len(p), b.flow.remaining)])
	if n > 0 {
		start := time.Now()
		waitErr := b.flow.grant(b.wait, b.closed, n)
		if b.observe != nil {
			b.observe(time.Since(start))
		}
		if waitErr != nil {
			return 0, waitErr
		}
	}
	return n, err
}
func (b *conditionBody) Close() error {
	b.closeOnce.Do(func() { close(b.closed); b.closeErr = b.source.Close() })
	return b.closeErr
}
