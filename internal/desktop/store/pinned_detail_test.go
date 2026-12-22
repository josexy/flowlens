package store

import (
	"testing"

	"github.com/josexy/flowlens/internal/desktop/logic"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

func TestPinnedLiveInspectorsAreIndependent(t *testing.T) {
	rows := entryRange(1, 3)
	rows[1].Type = "ws"
	rows[2].Method = "POST"
	rows[2].Request = &proxyservice.HTTPMessage{Proto: "HTTP/2.0", HeaderFields: []proxyservice.HTTPHeaderField{{Name: "content-type", Value: "application/grpc"}}}
	h := newTrafficHarness(t, rows)
	defer h.rt.Close()
	s := h.store
	defer s.Cleanup()
	s.Select(rows[0])
	s.SetShowDetailPanel(true)
	s.SetBodyDemand(true)
	first, second, rpc := s.PinDetail(rows[0]), s.PinDetail(rows[1]), s.PinDetail(rows[2])
	if s.PinDetail(rows[0]) != first {
		t.Fatal("duplicate owner")
	}
	first.Live.SetBodyDemand(true)
	second.Live.SetBodyDemand(true)
	refreshed := 0
	off := rpc.Live.WatchGRPC(3, 0, func() { refreshed++ })
	defer off()
	h.settle()
	if h.backend.bodyCalls != 3 || first.Live.BodyView == nil || second.Live.BodyView == nil || s.BodyView == nil {
		t.Fatal("concurrent reads displaced one another")
	}
	h.emit(proxyservice.TrafficLiveUpdateEvent{Update: sseChunk(1, 0, "one")}, proxyservice.TrafficLiveUpdateEvent{Update: wsMessage(2, 0)})
	h.tick()
	if s.BodyView.ResponseBody != "one" || first.Live.BodyView.ResponseBody != "one" || len(second.Live.BodyView.WebSocketMessages) != 1 || second.Live.BodyView.ResponseBody != "" {
		t.Fatal("streams crossed")
	}
	s.SetSurfaceActive(false)
	h.emit(proxyservice.TrafficPatchEvent{Patch: *createdPatch(1, 2)}, proxyservice.TrafficLiveUpdateEvent{Update: sseChunk(1, 3, "!")}, proxyservice.TrafficLiveUpdateEvent{Update: proxyservice.TrafficLiveUpdate{TrafficID: 3, Kind: proxyservice.TrafficLiveUpdateGRPC, GRPC: &proxyservice.GRPCProgress{Sequence: 1}}})
	h.tick()
	if s.BodyView != nil || first.Live.BodyView.ResponseBody != "one!" || first.Live.Selected.Revision != 2 || refreshed != 1 {
		t.Fatal("switching the main page stopped a viewer")
	}
	first.Close()
	h.emit(proxyservice.TrafficLiveUpdateEvent{Update: wsMessage(2, 1)})
	h.tick()
	if first.Live.BodyView != nil || first.Live.Selected != nil || len(second.Live.BodyView.WebSocketMessages) != 2 {
		t.Fatal("closing one viewer affected another")
	}
	expired := 0
	second.OnExpire = func() { expired++ }
	rpc.OnExpire = func() { expired++ }
	s.Delete([]uint64{2})
	if expired != 1 || second.Live.BodyView != nil || rpc.Live.Selected == nil {
		t.Fatal("delete invalidated the wrong records")
	}
	h.emit(proxyservice.TrafficResetEvent{}, proxyservice.TrafficEntryEvent{Entry: trafficEntry(3)})
	h.settle()
	if expired != 2 || len(s.pinned) != 0 || rpc.Live.grpc != nil || rpc.Live.Selected != nil {
		t.Fatal("reset retained viewers")
	}
}

func TestPinnedRecoverySurvivesEviction(t *testing.T) {
	h := newTrafficHarness(t, entryRange(1, TrafficEntryCap))
	defer h.rt.Close()
	defer h.store.Cleanup()
	h.emit(proxyservice.TrafficPatchEvent{Patch: *createdPatch(1, 2)})
	p := h.store.PinDetail(h.store.Entries[0])
	if p.Live.Selected.Revision != 2 {
		t.Fatal("missed buffered patch")
	}
	h.emit(proxyservice.TrafficEntryEvent{Entry: trafficEntry(TrafficEntryCap + 1)})
	h.tick()
	if h.store.holdsEntry(1) || p.Live.Selected == nil {
		t.Fatal("pin changed table eviction")
	}
	h.backend.setSnapshot(append([]*logic.TrafficEntry{withStatus(withRevision(trafficEntry(1), 3), 204)}, entryRange(2, TrafficEntryCap)...))
	h.drop(proxyservice.LiveTrafficPatch)
	if h.store.holdsEntry(1) || p.Live.Selected.StatusCode != 204 {
		t.Fatal("dropped patch was not recovered independently")
	}
	observation := &proxyservice.NetworkObservation{RuleName: "original"}
	h.emit(proxyservice.TrafficPatchEvent{Patch: proxyservice.TrafficEntryPatch{TrafficID: 1, Revision: 4, NetworkConditions: observation}})
	h.tick()
	if p.Live.Selected.NetworkConditions != observation || h.backend.bodyCalls != 0 || h.store.holdsEntry(1) {
		t.Fatal("lost pinned diagnostics or triggered extra body load")
	}
	h.backend.bodies[1] = &proxyservice.TrafficBodyView{ResponseBody: "latest"}
	p.Live.SetBodyDemand(true)
	h.rt.Jobs.Wait()
	p.Close()
	reopened := h.store.PinDetail(trafficEntry(1))
	h.settle()
	if p.Live.BodyView != nil || reopened.Live.BodyView != nil || reopened == p {
		t.Fatal("late result reached a closed or replacement owner")
	}
}

func TestPinnedHistoryReadsAreIndependent(t *testing.T) {
	h, backend, settle := newHistoryHarness(t)
	rows := entryRange(1, 3)
	backend.entries["new"] = rows
	s := h.Traffic
	s.Load("new", rows)
	s.Select(rows[0])
	s.SetShowDetailPanel(true)
	a, b := s.PinDetail(rows[1]), s.PinDetail(rows[2])
	left, right := a.History.Traffic, b.History.Traffic
	settle()
	if s.DetailEntry != rows[0] || left.DetailEntry != rows[1] || right.DetailEntry != rows[2] || right.BodyView != nil {
		t.Fatal("staged reads shared a job")
	}
	s.RequestBody()
	left.RequestBody()
	right.RequestBody()
	s.Delete([]uint64{2})
	settle()
	if s.BodyView == nil || left.BodyView != nil || left.DetailEntry != nil || right.BodyView == nil {
		t.Fatal("history deletion interfered with surviving reads")
	}
	s.Load("old", []*logic.TrafficEntry{trafficEntry(3)})
	if right.BodyView != nil || right.Selected != nil || len(s.pinned) != 0 {
		t.Fatal("history replacement retained data")
	}
}
