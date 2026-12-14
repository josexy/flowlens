package store

import (
	"context"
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

type delayedDiscovery struct {
	*stubRequests
	started, release chan struct{}
}

func (d delayedDiscovery) NewGRPCCall(string, proxyservice.GRPCDraft, func(string)) *proxyservice.GRPCCall {
	return nil
}
func (d delayedDiscovery) DiscoverGRPC(ctx context.Context, cfg proxyservice.GRPCDraft) ([]byte, error) {
	close(d.started)
	<-d.release
	return []byte("stale response"), nil
}
func TestGRPCObsoleteDiscovery(t *testing.T) {
	h := newWorkspaceHarness(t)
	d := delayedDiscovery{h.backend, make(chan struct{}), make(chan struct{})}
	h.store.backend = d
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint = "https://alpha.test"
	key := h.store.CreateGRPCTab(draft)
	accepted := false
	h.store.DiscoverGRPC(key, func(string, []byte, error) { accepted = true })
	<-d.started
	tab := h.store.FindTab(key)
	tab.GRPC.Draft.Endpoint = "https://beta.test"
	h.store.DraftChanged(key)
	close(d.release)
	h.settle()
	if accepted || tab.GRPC.Discovering || tab.GRPC.Problem != "" {
		t.Fatal("obsolete preview applied")
	}
}
func TestGRPCObsoleteOperationEvent(t *testing.T) {
	h := newWorkspaceHarness(t)
	key := h.store.CreateGRPCTab(proxyservice.NewGRPCDraft())
	tab := h.store.FindTab(key)
	tab.GRPC.Call = proxyservice.New(nil).NewGRPCCall("current", proxyservice.NewGRPCDraft(), nil)
	tab.GRPC.State.Sequence = 7
	h.store.refreshGRPC(tab, "obsolete")
	if tab.GRPC.State.Sequence != 7 || tab.GRPC.State.Terminal {
		t.Fatal("operation identity lost")
	}
	h.store.CloseTab(key)
	h.store.refreshGRPC(tab, "current")
	if h.store.FindTab(key) != nil {
		t.Fatal("stale callback reopened a tab")
	}
}
