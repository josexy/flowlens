package store

import (
	"context"
	"fmt"

	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/pkg/logger"
)

// PinnedDetail owns one window's selection. Exactly one of Live or History
// is populated. The source indexes open viewers separately from visible rows.
type PinnedDetail struct {
	Live     *TrafficStore
	History  *HistoryStore
	OnExpire func()

	source                   *trafficChanges
	id                       uint64
	recovering, recoverAgain bool
}

func (t *trafficChanges) pin(id uint64) *PinnedDetail {
	if t.pinned == nil {
		t.pinned = make(map[uint64]*PinnedDetail)
	}
	p := &PinnedDetail{source: t, id: id}
	t.pinned[id] = p
	return p
}

// PinDetail starts with the latest accepted record, including changes still
// waiting for the table's next batch. Each stream cursor belongs to one pane pair.
func (s *TrafficStore) PinDetail(entry *logic.TrafficEntry) *PinnedDetail {
	if existing := s.pinned[entry.ID]; existing != nil {
		return existing
	}
	if latest, ok := s.pending.Get(entry.ID); ok && latest.Revision >= entry.Revision {
		entry = latest
	}
	p := s.pin(entry.ID)
	p.Live = newLiveInspector(s.rt, s.backend, s.clock)
	p.Live.liveReady = true
	p.Live.connectionSource = &s.trafficChanges
	p.Live.Select(entry)
	p.Live.SetShowDetailPanel(true)
	if s.resyncInFlight || s.resyncRequested {
		p.recover()
	}
	return p
}

// PinDetail keeps a single history target with the same staged metadata
// and body loading as the table, without retaining another list of rows.
func (t *HistoryTraffic) PinDetail(entry *logic.TrafficEntry) *PinnedDetail {
	if existing := t.pinned[entry.ID]; existing != nil {
		return existing
	}
	p := t.pin(entry.ID)
	h := &HistoryTraffic{rt: t.rt, backend: t.backend, Key: t.Key, jobSuffix: fmt.Sprintf(":%p", p)}
	h.connectionSource = &t.trafficChanges
	p.History = &HistoryStore{Traffic: h}
	h.Select(entry)
	h.SetShowDetailPanel(true)
	return p
}

func (p *PinnedDetail) update(entry *logic.TrafficEntry) {
	s := p.Live
	before := s.Selected
	if entry == before || before == nil || entry.ID != before.ID || entry.Revision < before.Revision || entry.CaptureGeneration() != before.CaptureGeneration() {
		return
	}
	s.Selected = entry
	s.refreshBodyForTerminalMessages(before, entry)
	s.detailChanges.publish()
}

// Table recovery only reads the newest rows. Coalesce drops into at most
// one in-flight read and one retry if more changes overtake the result.
func (p *PinnedDetail) recover() {
	if p.recovering {
		p.recoverAgain = true
		return
	}
	s := p.Live
	backend, id, generation := s.backend, p.id, s.Selected.CaptureGeneration()
	start := s.Selected.Revision
	p.recovering = true
	runtime.Run(s.rt.Jobs, s.inspectionJob+":record", func(ctx context.Context) (*logic.TrafficEntry, error) {
		return backend.InspectTrafficEntry(ctx, id, generation)
	}, func(entry *logic.TrafficEntry, err error) {
		p.recovering = false
		if p.source == nil {
			return
		}
		if err != nil || entry == nil {
			logger.G().Errorf("Recovering traffic detail %d: %v", id, err)
		} else {
			if entry.Revision == 0 {
				// HBIN omits the revision. The spilled record is terminal.
				settled := *entry
				settled.Revision = s.Selected.Revision
				entry = &settled
			} else if entry.Revision < s.Selected.Revision && s.Selected.Revision != start {
				p.recoverAgain = true
			}
			p.update(entry)
		}
		if p.recoverAgain {
			p.recoverAgain = false
			p.recover()
		}
	})
}

func (t *trafficChanges) expireAll() {
	for id := range t.pinned {
		t.expire(id)
	}
}

func (t *trafficChanges) expire(id uint64) {
	if p := t.pinned[id]; p != nil {
		expired := p.OnExpire
		p.Close()
		if expired != nil {
			expired()
		}
	}
}

// Close synchronously drops all work, even for a minimized window.
func (p *PinnedDetail) Close() {
	if p.source == nil {
		return
	}
	delete(p.source.pinned, p.id)
	p.source, p.OnExpire = nil, nil
	if s := p.Live; s != nil {
		s.rt.Jobs.Cancel(s.inspectionJob + ":record")
		s.rt.releaseTrafficMemory(0, s.BodyView)
		s.connectionSource = nil
		s.Select(nil)
	} else {
		h := p.History.Traffic
		h.connectionSource = nil
		h.rt.releaseTrafficMemory(0, h.BodyView)
		h.Select(nil)
	}
}
