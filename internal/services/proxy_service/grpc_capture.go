package proxyservice

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	http "github.com/josexy/xhttp"
)

type ProtoCatalog interface{ Catalog() *protoschema.Catalog }

func (s *ProxyService) SetProtoCatalog(library ProtoCatalog) { s.protoCatalog = library }

func IsGRPC(e *TrafficEntry) bool {
	return e != nil && e.Request != nil && (e.Type == "https" || e.Type == "http") &&
		(e.Request.Proto == "HTTP/2.0" || e.Request.Proto == "HTTP/2") &&
		grpcwire.Native(e.Method, 2, firstHeaderFieldValue(e.Request.HeaderFields, "Content-Type"))
}

// GRPCResult keeps the transport status independent of the application result.
// The second return value indicates that the response has not finished yet.
func GRPCResult(e *TrafficEntry) (grpcwire.Code, bool) {
	if !IsGRPC(e) {
		return grpcwire.Code{}, false
	}
	r := e.Response
	if r == nil || r.Metrics != nil && r.Metrics.State == HTTPMessageStatePending {
		return grpcwire.Code{}, e.Error == nil
	}
	if e.rpcSummary != nil {
		return *e.rpcSummary, false
	}
	code := func(fields []HTTPHeaderField) (c grpcwire.Code) {
		for _, f := range fields {
			if strings.EqualFold(f.Name, "grpc-status") {
				c.Add(f.Value)
			}
		}
		return
	}
	return finalRPCCode(r, code(r.HeaderFields), code(r.TrailerFields), len(r.TrailerFields) != 0), false
}

func finalRPCCode(m *HTTPMessage, initial, trailers grpcwire.Code, trailerBlock bool) grpcwire.Code {
	return grpcwire.Final(initial, trailers, trailerBlock, m.Metrics != nil && m.Metrics.BodySize > 0, m.HeadersTruncated || m.TrailersTruncated)
}

func GRPCMessage(e *TrafficEntry) string {
	if e == nil || e.Response == nil {
		return ""
	}
	fields := e.Response.TrailerFields
	if len(fields) == 0 {
		fields = e.Response.HeaderFields
	}
	return grpcwire.StatusMessage(firstHeaderFieldValue(fields, "grpc-message"))
}

// GRPCTarget uses the effective captured authority, never SNI or a peer address.
func GRPCTarget(e *TrafficEntry) (string, string) {
	if !IsGRPC(e) {
		return "", ""
	}
	u, err := url.Parse(e.URL)
	if err != nil || u.User != nil {
		return "", ""
	}
	host, path := "", ""
	for _, f := range e.Request.HeaderFields {
		switch f.Name {
		case ":authority":
			if host != "" || f.Value == "" {
				return "", ""
			}
			host = f.Value
		case ":path":
			if path != "" || f.Value == "" {
				return "", ""
			}
			path = f.Value
		}
	}
	if host == "" {
		host = u.Host
	}
	if path == "" {
		path = u.RequestURI()
	}
	if e.Request.HeadersTruncated && (host == "" || path == "") {
		return "", ""
	}
	return u.Scheme + "://" + host, path
}

type GRPCInfo struct {
	Match       protoschema.Match
	Bytes       [2]uint64
	Count       [2]uint64
	Pending     [2]grpcwire.Pending
	Ended       [2]bool
	Framed      [2]bool
	Unavailable [2]bool
	Degraded    bool
}

func (g GRPCInfo) Total() uint64 { return g.Count[0] + g.Count[1] }

// GRPCSnapshot is a fixed prefix with independent request and response pages.
type GRPCSnapshot struct {
	GRPCInfo
	// Only client log snapshots borrow the immutable schema used by the call.
	ClientSchema *protoschema.Schema `json:"-"`
	Entry        *TrafficEntry
	source       *grpcPayload
	readPage     func(context.Context, grpcwire.Direction, uint64, []byte) error
}

type grpcTrack struct {
	mu      sync.Mutex
	info    GRPCInfo
	parsers [2]grpcwire.Parser
	journal *grpcJournal
	last    [2]*grpcPage
	tail    [2][]grpcwire.Frame
	failed  atomic.Bool
	retired bool
}

func (c *grpcTrack) observe(side grpcwire.Direction, offset int64, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.retired || c.info.Ended[side] {
		return
	}
	if offset < 0 || uint64(offset) != c.info.Bytes[side] {
		c.failed.Store(true)
		return
	}
	c.info.Bytes[side] += uint64(len(data))
	if !c.info.Framed[side] {
		return
	}
	c.parsers[side].Feed(data, func(f grpcwire.Frame) {
		f.Direction = side
		c.info.Count[side]++
		if c.failed.Load() {
			return
		}
		c.tail[side] = append(c.tail[side], f)
		if len(c.tail[side]) == grpcPageRows {
			if c.journal == nil {
				c.failed.Store(true)
				return
			}
			page := &grpcPage{done: make(chan struct{})}
			if prev := c.last[side]; prev != nil {
				page.file = prev.file
			} else {
				page.file = c.journal.next.Add(1)
			}
			first := c.info.Count[side] - grpcPageRows
			raw := encodePage(c.tail[side], first)
			if c.journal.enqueue(pageWrite{target: page, side: side, offset: int64(first/grpcPageRows) * grpcPageSize, data: raw, failed: &c.failed}) {
				c.last[side] = page
			} else {
				c.failed.Store(true)
			}
			c.tail[side] = c.tail[side][:0]
		}
	})
	c.info.Pending[side] = c.parsers[side].Pending()
}

func (c *grpcTrack) snapshot() *GRPCSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	info := c.info
	info.Degraded = c.failed.Load() || c.retired
	// Published pages are immutable. Only the two unfinished pages need copies.
	last, j := c.last, c.journal
	tail := [2][]grpcwire.Frame{slices.Clone(c.tail[0]), slices.Clone(c.tail[1])}
	return &GRPCSnapshot{GRPCInfo: info, readPage: func(ctx context.Context, d grpcwire.Direction, n uint64, buf []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if n < info.Count[d]/grpcPageRows {
			return last[d].read(ctx, j, n, buf)
		}
		copy(buf, encodePage(tail[d], n*grpcPageRows))
		return nil
	}}
}

// detach drops references held by the forwarding callbacks. Whole-session
// resets remove the directory once, without waiting on every individual page.
func (c *grpcTrack) detach() (*grpcJournal, [2]*grpcPage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	j, last := c.journal, c.last
	c.retired = true
	c.journal = nil
	c.last = [2]*grpcPage{}
	c.tail = [2][]grpcwire.Frame{}
	return j, last
}

func (c *grpcTrack) retire() {
	j, last := c.detach()
	for _, p := range last {
		if p != nil {
			<-p.done
			j.removePages(p.file)
		}
	}
}

type grpcCapture struct {
	mu             sync.Mutex
	journal        *grpcJournal
	calls          map[uint64]*grpcTrack
	sealed         map[uint64]grpcSeal
	pendingRemoval []string
}

func (g *grpcCapture) reset() {
	g.mu.Lock()
	j, calls := g.journal, g.calls
	g.journal = nil
	g.calls = nil
	g.sealed = nil
	g.pendingRemoval = slices.DeleteFunc(g.pendingRemoval, func(path string) bool {
		err := os.RemoveAll(path)
		return err == nil || os.IsNotExist(err)
	})
	g.mu.Unlock()
	for _, c := range calls {
		c.detach()
	}
	g.removeJournal(j)
}

func (g *grpcCapture) removeJournal(j *grpcJournal) {
	if path := j.close(); path != "" {
		g.mu.Lock()
		g.pendingRemoval = append(g.pendingRemoval, path)
		g.mu.Unlock()
	}
}

func (g *grpcCapture) delete(id uint64) {
	g.mu.Lock()
	call := g.calls[id]
	delete(g.calls, id)
	ref, sealed := g.sealed[id]
	delete(g.sealed, id)
	j := g.journal
	empty := len(g.calls) == 0 && len(g.sealed) == 0
	if empty {
		g.journal = nil
	}
	g.mu.Unlock()
	if empty {
		if call != nil {
			call.detach()
		}
		g.removeJournal(j)
		return
	}
	if call != nil {
		call.retire()
	}
	if sealed {
		ref.erase(j)
	}
}

func (g *grpcCapture) snapshot(id uint64) *GRPCSnapshot {
	g.mu.Lock()
	call := g.calls[id]
	ref, sealed := g.sealed[id]
	j := g.journal
	g.mu.Unlock()
	if sealed {
		return ref.snapshot(j)
	}
	if call == nil {
		return nil
	}
	return call.snapshot()
}

func (s *ProxyService) startGRPC(e *TrafficEntry) *grpcTrack {
	if !IsGRPC(e) {
		return nil
	}
	endpoint, path := GRPCTarget(e)
	var catalog *protoschema.Catalog
	if s.protoCatalog != nil {
		catalog = s.protoCatalog.Catalog()
	}
	c := &grpcTrack{info: GRPCInfo{Match: catalog.Resolve(endpoint, path)}}
	s.captureLifecycleMu.RLock()
	defer s.captureLifecycleMu.RUnlock()
	if !s.isCurrentTrafficEntryLocked(e) {
		return nil
	}
	s.bodyCacheMu.RLock()
	defer s.bodyCacheMu.RUnlock()
	g := &s.grpcCapture
	g.mu.Lock()
	defer g.mu.Unlock()
	if !s.isCurrentTrafficEntryLocked(e) {
		return nil
	}
	if g.calls == nil {
		g.calls = make(map[uint64]*grpcTrack)
	}
	if g.journal == nil && s.bodyCache != nil {
		g.journal = newGRPCJournal(s.bodyCache.SessionDir())
	}
	c.journal = g.journal
	g.calls[e.ID] = c
	s.markHistoryDirty()
	return c
}

type GRPCProgress struct {
	Generation, Sequence uint64
	Pending              [2]grpcwire.Pending
	Ended                [2]bool
	Terminal             bool
}

func (s *ProxyService) notifyGRPC(c *grpcTrack, e *TrafficEntry, terminal bool) {
	s.captureLifecycleMu.RLock()
	defer s.captureLifecycleMu.RUnlock()
	if !s.isCurrentTrafficEntryLocked(e) {
		return
	}
	s.markHistoryDirty()
	if s.liveTrafficDetailID.Load() != e.ID {
		return
	}
	c.mu.Lock()
	progress := &GRPCProgress{Generation: e.captureGeneration, Sequence: c.info.Total(), Pending: c.info.Pending, Ended: c.info.Ended, Terminal: terminal}
	c.mu.Unlock()
	s.emitTrafficLiveUpdate(TrafficLiveUpdate{TrafficID: e.ID, Kind: TrafficLiveUpdateGRPC, GRPC: progress})
}

func (s *ProxyService) endGRPC(c *grpcTrack, e *TrafficEntry, side grpcwire.Direction) {
	if c == nil {
		return
	}
	c.mu.Lock()
	ended := c.info.Ended[side]
	c.info.Ended[side] = true
	c.mu.Unlock()
	if !ended {
		s.notifyGRPC(c, e, true)
	}
}

func (s *ProxyService) grpcBody(c *grpcTrack, e *TrafficEntry, side grpcwire.Direction, body io.ReadCloser, ct, ce string, done ...func()) io.ReadCloser {
	c.mu.Lock()
	c.info.Framed[side] = grpcwire.Codec(ct) != "" && !hasUnsupportedContentEncoding(ce)
	c.mu.Unlock()
	end := func() { s.endGRPC(c, e, side) }
	if body == nil || body == http.NoBody {
		end()
		return body
	}
	var offset int64
	observe := func(buf []byte) {
		c.observe(side, offset, buf)
		offset += int64(len(buf))
	}
	return s.newCaptureObservedStreamBodyReader(body, e, ce, side == grpcwire.Request, observe, func(int64, []byte) { s.notifyGRPC(c, e, false) }, append(done, end)...)
}

func (s *ProxyService) GRPCSnapshot(ctx context.Context, id, generation uint64) (*GRPCSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.captureLifecycleMu.RLock()
	defer s.captureLifecycleMu.RUnlock()
	if s.captureGeneration != generation {
		return nil, errSpillEntryNotFound
	}
	snapshot := s.grpcCapture.snapshot(id)
	if snapshot == nil {
		return nil, fmt.Errorf("gRPC capture %d unavailable", id)
	}
	return snapshot, nil
}
