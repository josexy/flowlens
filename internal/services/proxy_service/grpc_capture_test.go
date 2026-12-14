package proxyservice

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	"github.com/josexy/mitmproxy-go/v2"
	http "github.com/josexy/xhttp"
)

func grpcFrame(value string) []byte {
	raw := make([]byte, 5+len(value))
	binary.BigEndian.PutUint32(raw[1:], uint32(len(value)))
	copy(raw[5:], value)
	return raw
}

type testCatalog struct{ value *protoschema.Catalog }

func (c *testCatalog) Catalog() *protoschema.Catalog { return c.value }

func rpcRequest(t *testing.T, body []byte) *http.Request {
	t.Helper()
	req, err := http.NewRequest("POST", "https://chat.test/demo.Chat/Talk", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Proto, req.ProtoMajor, req.ProtoMinor = "HTTP/2.0", 2, 0
	req.Header.Set("Content-Type", "application/grpc")
	return req
}

func captureRPC(t *testing.T, s *ProxyService, req, rsp []byte) [2]io.ReadCloser {
	t.Helper()
	var readers [2]io.ReadCloser
	resp, err := s.httpInterceptor(nil)(newRawTCPMetadataContext(), rpcRequest(t, req), mitmproxy.HTTPDelegatedInvokerFunc(func(req *http.Request) (*http.Response, error) {
		readers[0] = req.Body
		return &http.Response{Proto: "HTTP/2.0", ProtoMajor: 2, StatusCode: 200, Header: http.Header{"Content-Type": {"application/grpc"}}, Body: io.NopCloser(bytes.NewReader(rsp)), ContentLength: -1}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	readers[1] = resp.Body
	t.Cleanup(s.grpcCapture.reset)
	for _, r := range readers {
		t.Cleanup(func() { r.Close() })
	}
	return readers
}

func drainRPC(t *testing.T, sides [2]io.ReadCloser) {
	t.Helper()
	for _, r := range sides {
		if _, err := io.Copy(io.Discard, r); err != nil {
			t.Fatal(err)
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGRPCCaptureWithoutViewer(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	s.running = true
	s.ensureBodyCacheLocked()
	t.Cleanup(s.grpcCapture.reset)
	cfg := &testCatalog{protoschema.NewCatalog([]protoschema.Target{{Unbound: true, Ref: protoschema.Ref{SetID: "example"}, Methods: []protoschema.Method{{Path: "/demo.Chat/Talk"}}}})}
	s.SetProtoCatalog(cfg)
	reqBytes := append(grpcFrame("one"), grpcFrame("two")...)
	rspBytes := append(grpcFrame("response"), []byte{0, 0, 0}...)
	var forwarded io.ReadCloser
	start := func() *http.Response {
		resp, err := s.httpInterceptor(nil)(newRawTCPMetadataContext(), rpcRequest(t, reqBytes), mitmproxy.HTTPDelegatedInvokerFunc(func(req *http.Request) (*http.Response, error) {
			forwarded = req.Body
			buf := make([]byte, 8)
			if _, err := io.ReadFull(forwarded, buf); err != nil || !bytes.Equal(buf, reqBytes[:8]) {
				t.Fatal(buf, err)
			}
			return &http.Response{Proto: "HTTP/2.0", ProtoMajor: 2, StatusCode: 200, Header: http.Header{"Content-Type": {"application/grpc+proto"}}, Body: io.NopCloser(bytes.NewReader(rspBytes)), ContentLength: -1}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := start()
	cfg.value = protoschema.NewCatalog(nil)
	gen := s.GetTrafficExportGeneration()
	setRecordingPause(t, s, true)
	if got, err := io.ReadAll(resp.Body); err != nil || !bytes.Equal(got, rspBytes) {
		t.Fatal(got, err)
	}
	resp.Body.Close()
	if got, err := io.ReadAll(forwarded); err != nil || !bytes.Equal(got, reqBytes[8:]) {
		t.Fatal(got, err)
	}
	forwarded.Close()
	snapshot, err := s.GRPCSnapshot(t.Context(), 1, gen)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Total() != 3 || snapshot.Match.Ref.SetID != "example" || snapshot.Pending[1].Prefix != 3 || !snapshot.Ended[1] {
		t.Fatalf("%+v", snapshot.GRPCInfo)
	}
	rows, err := snapshot.Rows(t.Context(), grpcwire.Request, 0)
	if err != nil || len(rows) != 2 || rows[0].Direction != grpcwire.Request || rows[1].Offset != 8 {
		t.Fatal(rows, err)
	}
	replies, err := snapshot.Rows(t.Context(), grpcwire.Response, 0)
	if err != nil || len(replies) != 1 || replies[0].Position != 1 || replies[0].Direction != grpcwire.Response {
		t.Fatal(replies, err)
	}
	view, err := s.GetTrafficBodyView(1)
	if err != nil || view.RequestBody != string(reqBytes) || view.ResponseBody != string(rspBytes) || !view.RequestBodyBinary {
		t.Fatal(view, err)
	}
	skipped := start()
	skipped.Body.Close()
	forwarded.Close()
	if _, err := s.GRPCSnapshot(t.Context(), 2, gen); err == nil {
		t.Fatal("paused capture indexed")
	}
	setRecordingPause(t, s, false)
	late := start()
	s.DeleteTraffic([]uint64{2})
	forwarded.Close()
	late.Body.Close()
	if _, err := s.GRPCSnapshot(t.Context(), 2, gen); err == nil {
		t.Fatal("resurrected deleted RPC")
	}
	if err := s.ClearTraffic(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GRPCSnapshot(t.Context(), 1, gen); err == nil {
		t.Fatal("stale generation")
	}
}

func TestGRPCConcurrentPages(t *testing.T) {
	journal := newGRPCJournal(t.TempDir())
	defer journal.close()
	c := &grpcTrack{journal: journal}
	c.info.Framed = [2]bool{true, true}
	var wg sync.WaitGroup
	for side := range 2 {
		wg.Go(func() {
			for i := 0; i < 600; i++ {
				c.observe(grpcwire.Direction(side), int64(i*5), grpcFrame(""))
			}
		})
	}
	wg.Wait()
	snap := c.snapshot()
	counts := [2]uint64{}
	for d, count := range snap.Count {
		for counts[d] < count {
			rows, err := snap.Rows(t.Context(), grpcwire.Direction(d), counts[d])
			if err != nil || len(rows) == 0 {
				t.Fatal(d, counts, err)
			}
			for _, f := range rows {
				if int(f.Direction) != d || f.Offset != counts[d]*5 || f.Position != counts[d]+1 {
					t.Fatal(f, counts)
				}
				counts[d]++
			}
		}
	}
	if counts != [2]uint64{600, 600} {
		t.Fatal(counts)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := snap.Rows(ctx, grpcwire.Request, 0); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestGRPCBreakpointAdmission(t *testing.T) {
	s := newTestProxyService(t, nil)
	attachBreakpointRules(t, s, breakpointservice.Rule{Name: "both", URLPattern: "*", BreakRequest: true, BreakResponse: true})
	for _, tc := range []struct {
		typ, method string
		major       int
		skip        bool
	}{
		{"application/grpc", "POST", 2, true},
		{"Application/GRPC+Proto; charset=utf-8", "POST", 2, true},
		{"application/grpc+json", "POST", 2, true},
		{"application/grpc+custom", "POST", 2, true},
		{"application/grpc-web", "POST", 2, false},
		{"application/grpc-web-text+proto", "POST", 2, false},
		{"application/grpcfoo", "POST", 2, false},
		{"application/grpc", "POST", 1, false},
		{"application/grpc", "GET", 2, false},
		{"application/protobuf", "POST", 2, false},
	} {
		req, err := http.NewRequest(tc.method, "https://example.test/test.Chat/Watch", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.ProtoMajor = tc.major
		req.Header.Set("Content-Type", tc.typ)
		rules := s.matchBreakpointRequest(req)
		if tc.skip && (len(rules) != 0 || hasResponseBreakpoint(rules)) || !tc.skip && (len(rules) != 1 || !rules[0].BreakRequest || !hasResponseBreakpoint(rules)) {
			t.Fatalf("%+v: %+v", tc, rules)
		}
	}
}

func TestGRPCSealAfterHeldBack(t *testing.T) {
	s := newSpillTestService(t)
	req := bytes.Repeat(grpcFrame("send"), 300)
	resp := bytes.Repeat(grpcFrame("reply"), 517)
	readers := captureRPC(t, s, req, resp)
	addSettledEntries(t, s, captureMemoryWindow+1)
	spillAll(s)
	if s.captureSpillStore().Has(1) {
		t.Fatal("active RPC spilled")
	}
	drainRPC(t, readers)
	before := s.grpcCapture.snapshot(1)
	spillAll(s)
	store := s.captureSpillStore()
	if !store.Has(1) || s.grpcCapture.calls[1] != nil {
		t.Fatal("not sealed")
	}
	snap := s.grpcCapture.snapshot(1)
	if snap == nil || snap.GRPCInfo != before.GRPCInfo || snap.Total() != 817 {
		t.Fatalf("%+v", snap)
	}
	for d, count := range snap.Count {
		for start := uint64(0); start < count; start += grpcPageRows - 1 {
			rows, err := snap.Rows(t.Context(), grpcwire.Direction(d), start)
			if err != nil || uint64(len(rows)) != min(grpcPageRows, count-start) || rows[0].Position != start+1 {
				t.Fatal(d, start, len(rows), err)
			}
		}
	}
	v, err := store.Body(1)
	if err != nil || v.RequestBody != string(req) || v.ResponseBody != string(resp) {
		t.Fatal(v, err)
	}
	s.DeleteTraffic([]uint64{1})
	if s.grpcCapture.snapshot(1) != nil {
		t.Fatal("retained")
	}
	if _, err := snap.Rows(t.Context(), grpcwire.Request, 0); err == nil {
		t.Fatal("deleted page")
	}
}

func TestGRPCIndexFailureIsolation(t *testing.T) {
	s := newSpillTestService(t)
	raw := bytes.Repeat(grpcFrame("data"), 256)
	readers := captureRPC(t, s, raw, raw)
	j := s.grpcCapture.journal
	// Block the disk writer until the nonblocking queue is saturated.
	j.disk.Lock()
	j.pending = make(chan pageWrite, 1)
	fill := func() {
		j.enqueue(pageWrite{target: &grpcPage{done: make(chan struct{})}, data: []byte{0}, failed: &s.grpcCapture.calls[1].failed})
	}
	fill()
	for len(j.pending) > 0 {
		time.Sleep(time.Millisecond)
	}
	fill()
	for _, r := range readers {
		got, err := io.ReadAll(r)
		if err != nil || !bytes.Equal(raw, got) {
			j.disk.Unlock()
			t.Fatal(err)
		}
		r.Close()
	}
	j.disk.Unlock()
	if !s.grpcCapture.snapshot(1).Degraded {
		t.Fatal("queue overflow not reported")
	}
	view, err := s.GetTrafficBodyView(1)
	if err != nil || view.ResponseBody != string(raw) || view.RequestBody != string(raw) {
		t.Fatal(err)
	}
	drainRPC(t, captureRPC(t, s, grpcFrame("ok"), grpcFrame("ok")))
	if next := s.grpcCapture.snapshot(2); next.Degraded || next.Total() != 2 {
		t.Fatal(next)
	}
	flushRPCHistory(t, s)
}

func TestGRPCJournalFailedAndPendingWrites(t *testing.T) {
	dir := t.TempDir()
	locked := filepath.Join(dir, "blocked")
	if err := os.WriteFile(locked, nil, 0600); err != nil {
		t.Fatal(err)
	}
	raw := bytes.Repeat(grpcFrame(""), 256)
	j := newGRPCJournal(locked)
	c := &grpcTrack{journal: j}
	c.info.Framed[0] = true
	c.observe(grpcwire.Request, 0, raw)
	<-c.pages[0][0].done
	if !c.snapshot().Degraded {
		t.Fatal("unavailable journal")
	}
	j.close()
	j = newGRPCJournal(dir)
	defer j.close()
	c = &grpcTrack{journal: j}
	c.info.Framed[0] = true
	j.disk.Lock()
	c.observe(grpcwire.Request, 0, raw)
	g := grpcCapture{journal: j, calls: map[uint64]*grpcTrack{1: c}}
	snap := c.snapshot()
	retired := make(chan struct{})
	go func() { g.delete(1); close(retired) }()
	for g.snapshot(1) != nil {
		time.Sleep(time.Millisecond)
	}
	j.disk.Unlock()
	<-retired
	if _, err := snap.Rows(context.Background(), grpcwire.Request, 0); err == nil {
		t.Fatal("late page published")
	}
}

func TestGRPCDirectionalOffsets(t *testing.T) {
	j := newGRPCJournal(t.TempDir())
	defer j.close()
	c := &grpcTrack{journal: j}
	c.info.Framed = [2]bool{true, true}
	var seen [2]uint64
	for i := 0; i < 4000; i++ {
		d := grpcwire.Request
		if i%10 == 1 || i > 3400 {
			d = grpcwire.Response
		}
		c.observe(d, int64(seen[d]*5), grpcFrame(""))
		seen[d]++
	}
	snap := c.snapshot()
	for _, d := range []grpcwire.Direction{grpcwire.Request, grpcwire.Response} {
		for start := uint64(0); start < snap.Count[d]; start += GRPCPageSize - 1 {
			rows, err := snap.Rows(t.Context(), d, start)
			if err != nil || uint64(len(rows)) != min(snap.Count[d]-start, GRPCPageSize) {
				t.Fatal(d, start, err)
			}
			for i, row := range rows {
				if row.Position != row.Offset/5+1 || row.Direction != d || row.Position != uint64(i)+start+1 {
					t.Fatal(row)
				}
			}
		}
	}
}
