package historyservice

import (
	"context"
	"fmt"
	"sync"

	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

type grpcReaders struct {
	mu     sync.Mutex
	open   map[*proxyservice.GRPCSnapshot]string
	closed bool
}

// InspectGRPC reconstructs the selected call from its two saved bodies.
// Metadata-only views never open a reader.
func (s *HistoryService) InspectGRPC(ctx context.Context, key string, id uint64) (*proxyservice.GRPCSnapshot, error) {
	s.storageMu.RLock()
	defer s.storageMu.RUnlock()
	index, err := s.historyIndexContext(ctx, key)
	if err != nil {
		return nil, err
	}
	pos, ok := index.entries.Get(id)
	if !ok {
		return nil, fmt.Errorf("traffic entry not found: %d", id)
	}
	dir, err := getHistoryStoragePath()
	if err != nil {
		return nil, err
	}
	g := &s.grpc
	var snap *proxyservice.GRPCSnapshot
	snap, err = proxyservice.OpenGRPCHistory(ctx, dir, key, id, pos.headerIndex, pos.bodyIndex, func() {
		g.mu.Lock()
		delete(g.open, snap)
		g.mu.Unlock()
	})
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		snap.Close()
		return nil, context.Canceled
	}
	if g.open == nil {
		g.open = make(map[*proxyservice.GRPCSnapshot]string)
	}
	g.open[snap] = key
	g.mu.Unlock()
	return snap, nil
}

func (g *grpcReaders) close(key string) {
	g.mu.Lock()
	if key == "" {
		g.closed = true
	}
	var readers []*proxyservice.GRPCSnapshot
	for r, k := range g.open {
		if key == "" || k == key {
			readers = append(readers, r)
		}
	}
	g.mu.Unlock()
	for _, r := range readers {
		r.Close()
	}
}
