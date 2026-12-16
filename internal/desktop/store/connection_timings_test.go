package store

import (
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/desktop/logic"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

func connectionEntry(id uint64, start, dial int64) *logic.TrafficEntry {
	entry := trafficEntry(id)
	entry.Metadata = &proxyservice.Metadata{
		LocalSourceAddr: "127.0.0.1:5000", LocalDestinationAddr: "127.0.0.1:8080",
		LocalConnectionEstablishedAt: time.UnixMicro(10),
		ConnectionTimings: &proxyservice.HTTPConnectionTimings{
			DNSStartedAtMicros: dial - 1, DNSEndedAtMicros: dial - 1,
			ConnectStartedAtMicros: dial, ConnectEndedAtMicros: dial + 2,
			TLSStartedAtMicros: -1, TLSEndedAtMicros: -1,
		},
	}
	entry.Request = &proxyservice.HTTPMessage{Metrics: &proxyservice.HTTPMessageMetrics{StartedAtMicros: start, EndedAtMicros: start + 5}}
	return entry
}

func TestConnectionReuseFollowsObservedTCP(t *testing.T) {
	first, second := connectionEntry(2, 100, 20), connectionEntry(1, 101, 20)
	h := newTrafficHarness(t, []*logic.TrafficEntry{second})
	t.Cleanup(h.rt.Close)
	t.Cleanup(h.store.Cleanup)
	if h.store.ConnectionReused(second) {
		t.Fatal("setup before the request alone implied reuse")
	}
	h.store.applyBatch([]*logic.TrafficEntry{first})
	if !h.store.ConnectionReused(second) || h.store.ConnectionReused(first) {
		t.Fatal("out-of-order HTTP/2 requests must use upstream time, not row or arrival order")
	}
	equalStart := connectionEntry(3, 100, 20)
	if !h.store.ConnectionReused(equalStart) {
		t.Fatal("equal request starts must use ID order")
	}
	redial := connectionEntry(4, 200, 170)
	different := connectionEntry(5, 200, 20)
	different.Metadata.LocalConnectionEstablishedAt = time.UnixMicro(11)
	incomplete := connectionEntry(6, 200, 20)
	incomplete.Metadata.ConnectionTimings.ConnectEndedAtMicros = -1
	for _, entry := range []*logic.TrafficEntry{redial, different, incomplete, trafficEntry(7)} {
		if h.store.ConnectionReused(entry) {
			t.Fatalf("entry %d has no matching TCP setup", entry.ID)
		}
	}
	h.store.ResetState()
	if h.store.ConnectionReused(second) {
		t.Fatal("capture reset kept old ownership")
	}
}

func TestConnectionReuseSurvivesEviction(t *testing.T) {
	first := connectionEntry(1, 100, 20)
	h := newTrafficHarness(t, []*logic.TrafficEntry{first})
	t.Cleanup(h.rt.Close)
	t.Cleanup(h.store.Cleanup)
	var last *logic.TrafficEntry
	for batch := range 3 {
		entries := make([]*logic.TrafficEntry, TrafficEntryCap)
		for i := range entries {
			id := batch*TrafficEntryCap + i + 2
			entries[i] = connectionEntry(uint64(id), int64(id+1000), int64(id+30))
		}
		last = connectionEntry(entries[len(entries)-1].ID, int64(100000+batch), 20)
		entries[len(entries)-1] = last
		h.store.applyBatch(entries)
	}
	if !h.store.ConnectionReused(last) || len(h.store.connections) > 2*TrafficEntryCap {
		t.Fatalf("reuse lost or index unbounded after eviction: %d connections", len(h.store.connections))
	}
}

func TestHistoryConnectionReuseUsesWholeSource(t *testing.T) {
	h, backend, settle := newHistoryHarness(t)
	first, second := connectionEntry(12, 100, 20), connectionEntry(11, 101, 20)
	backend.entries["new"] = []*logic.TrafficEntry{second, first, connectionEntry(13, 210, 200)}
	h.Select("new")
	settle()
	if len(h.Traffic.connections) != 1 || !h.Traffic.ConnectionReused(second) || h.Traffic.ConnectionReused(first) {
		t.Fatal("history ownership did not follow original connection timings")
	}
	h.Traffic.Delete([]uint64{first.ID})
	if !h.Traffic.ConnectionReused(second) {
		t.Fatal("hiding the first row changed the connection")
	}
	h.CloseOpened()
	if len(h.Traffic.connections) != 0 {
		t.Fatal("closed history retained connection owners")
	}
}
