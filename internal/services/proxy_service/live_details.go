package proxyservice

import (
	"context"
	"sync"
)

// Only active payload panes need stream events. Keep this lock independent of
// capture I/O: changing a tab or closing a window runs on the UI thread.
type liveDetails struct {
	mu         sync.RWMutex
	generation uint64
	readers    map[uint64]int
}

func (d *liveDetails) watching(id uint64) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.readers[id] != 0
}

func (d *liveDetails) remove(id uint64) {
	d.mu.Lock()
	delete(d.readers, id)
	d.mu.Unlock()
}

func (d *liveDetails) reset(generation uint64) {
	d.mu.Lock()
	d.readers = nil
	d.generation = generation
	d.mu.Unlock()
}

// SubscribeTrafficDetail admits one copy of each event regardless of the
// number of viewers. An old window cannot release a new capture's reader.
func (s *ProxyService) SubscribeTrafficDetail(id, generation uint64) func() {
	d := &s.liveDetails
	d.mu.Lock()
	defer d.mu.Unlock()
	if id == 0 || generation != d.generation {
		return func() {}
	}
	if d.readers == nil {
		d.readers = make(map[uint64]int)
	}
	d.readers[id]++
	return sync.OnceFunc(func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.generation == generation {
			if d.readers[id] > 1 {
				d.readers[id]--
			} else {
				delete(d.readers, id)
			}
		}
	})
}

// InspectTrafficEntry recovers a pinned record after a dropped event, even
// after it has left the table window. Spilled metadata describes a settled
// record and carries no runtime revision.
func (s *ProxyService) InspectTrafficEntry(ctx context.Context, id, generation uint64) (*TrafficEntry, error) {
	s.captureLifecycleMu.RLock()
	defer s.captureLifecycleMu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ref, ok := s.resolveCaptureEntry(id)
	if !ok || generation != s.captureGeneration {
		return nil, errSpillEntryNotFound
	}
	entry, err := ref.Entry()
	if err == nil && ref.spill != nil {
		entry.captureGeneration = generation
	}
	return entry, err
}
