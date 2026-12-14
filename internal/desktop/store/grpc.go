package store

import proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"

type rpcSubscription struct {
	id, generation uint64
	refresh, stop  func()
}

// WatchGRPC subscribes to the selected call without requesting a full body.
// Each burst, including any drop notices, causes one authoritative prefix read.
func (s *TrafficStore) WatchGRPC(id, generation uint64, refresh func()) func() {
	if id == 0 || id != s.selectedID() || !s.inspecting() || !proxyservice.IsGRPC(s.Selected) {
		return func() {}
	}
	s.stopGRPC()
	g := &rpcSubscription{id: id, generation: generation, refresh: refresh}
	s.grpc = g
	s.setDesiredLive(id)
	return func() {
		if s.grpc == g {
			s.stopGRPC()
			if !s.bodyWanted {
				s.setDesiredLive(0)
			}
		}
	}
}

func (s *TrafficStore) stopGRPC() {
	if g := s.grpc; g != nil && g.stop != nil {
		g.stop()
	}
	s.grpc = nil
}
func (s *TrafficStore) queueGRPC() {
	g := s.grpc
	if g == nil || g.stop != nil || !s.inspecting() || s.selectedID() != g.id {
		return
	}
	g.stop = s.clock.After(liveUpdateBatchInterval, func() {
		g.stop = nil
		if s.grpc == g && s.inspecting() && s.selectedID() == g.id {
			g.refresh()
		}
	})
}
