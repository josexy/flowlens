package store

import (
	"testing"

	"github.com/josexy/flowlens/internal/desktop/logic"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

func TestGRPCBurstRefresh(t *testing.T) {
	e := trafficEntry(1)
	e.Method = "POST"
	e.Request = &proxyservice.HTTPMessage{Proto: "HTTP/2.0", HeaderFields: []proxyservice.HTTPHeaderField{{Name: "content-type", Value: "application/grpc"}}}
	h := newTrafficHarness(t, []*logic.TrafficEntry{e})
	h.store.Select(e)
	h.store.SetShowDetailPanel(true)
	count := 0
	off := h.store.WatchGRPC(1, 12, func() { count++ })
	progress := &proxyservice.GRPCProgress{Generation: 12}
	for i := range 600 {
		progress.Sequence = uint64(i)
		h.emit(proxyservice.TrafficLiveUpdateEvent{Update: proxyservice.TrafficLiveUpdate{TrafficID: 1, Kind: proxyservice.TrafficLiveUpdateGRPC, GRPC: progress}})
	}
	h.drop(proxyservice.LiveTrafficLiveUpdate)
	h.tick()
	if count != 1 || len(h.store.pendingLive) != 0 || h.store.bodyWanted {
		t.Fatal(count)
	}
	// Raw on the opposite side briefly needs the whole HTTP body. Leaving
	// it must not lose either the gRPC listener or a queued progress update.
	h.store.SetBodyDemand(true)
	h.settle()
	h.drop(proxyservice.LiveTrafficLiveUpdate)
	if !h.store.SetBodyDemand(false) || h.store.BodyView != nil || h.store.desiredLive != 1 {
		t.Fatal("HTTP body release interrupted the active gRPC pane")
	}
	h.tick()
	if count != 2 {
		t.Fatal("lost the queued gRPC refresh", count)
	}
	h.drop(proxyservice.LiveTrafficLiveUpdate)
	off()
	h.tick()
	if count != 2 || h.store.desiredLive != 0 {
		t.Fatal(count)
	}
}
