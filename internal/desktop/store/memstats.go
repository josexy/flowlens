package store

import (
	"context"
	"sync"

	"github.com/josexy/flowlens/internal/desktop/runtime"
	memstatsservice "github.com/josexy/flowlens/internal/services/mem_stats_service"
)

// MaxMemStatsSamples bounds the samples kept for the chart.
const MaxMemStatsSamples = 600

// DefaultMemStatsInterval is the sampling interval until one is chosen.
const DefaultMemStatsInterval int64 = 2000

// MemStatsBackend is the runtime statistics service.
type MemStatsBackend interface {
	GetMemStats() memstatsservice.MemSnapshot
	GetMonitoringStatus() memstatsservice.MonitoringStatus
	StartMonitoring(intervalMs int64)
	StopMonitoring()
}

// sampleRing buffers up to MaxMemStatsSamples incoming snapshots in arrival
// order while reusing its backing array once full.
type sampleRing struct {
	items []memstatsservice.MemSnapshot
	head  int
	count int
}

func (r *sampleRing) push(sample memstatsservice.MemSnapshot) {
	if len(r.items) < MaxMemStatsSamples {
		if len(r.items) == cap(r.items) {
			r.items = growSampleSlice(r.items, len(r.items)+1)
		}
		r.items = append(r.items, sample)
		r.count = len(r.items)
		return
	}
	r.items[r.head] = sample
	r.head++
	if r.head == MaxMemStatsSamples {
		r.head = 0
	}
}

func (r *sampleRing) clear() {
	if cap(r.items) > 16 {
		r.items = nil
	} else {
		r.items = r.items[:0]
	}
	r.head = 0
	r.count = 0
}

// growSampleSlice returns a slice with samples' contents and capacity at least
// minCap, capped at MaxMemStatsSamples.
func growSampleSlice(samples []memstatsservice.MemSnapshot, minCap int) []memstatsservice.MemSnapshot {
	target := min(minCap, MaxMemStatsSamples)
	nextCap := max(cap(samples)*2, 16)
	if nextCap < target {
		nextCap = target
	}
	if nextCap > MaxMemStatsSamples {
		nextCap = MaxMemStatsSamples
	}
	grown := make([]memstatsservice.MemSnapshot, len(samples), nextCap)
	copy(grown, samples)
	return grown
}

// MemStatsStore holds the samples of the Memory Statistics section.
type MemStatsStore struct {
	changes
	Samples    []memstatsservice.MemSnapshot
	Latest     *memstatsservice.MemSnapshot
	Monitoring bool
	IntervalMs int64
	// Version changes whenever Samples does.
	Version uint64

	latest  memstatsservice.MemSnapshot
	rt      Runtime
	backend MemStatsBackend
	off     func()

	pendingMu   sync.Mutex
	active      bool
	flushPosted bool
	post        func(func())
	flushFn     func()
	pending     sampleRing
}

// NewMemStatsStore returns an empty store. It starts active so standalone views
// and tests receive samples immediately until SetActive(false) is called.
func NewMemStatsStore(rt Runtime, backend MemStatsBackend) *MemStatsStore {
	s := &MemStatsStore{
		rt:         rt,
		backend:    backend,
		IntervalMs: DefaultMemStatsInterval,
		active:     true,
	}
	s.flushFn = s.flush
	return s
}

// SetActive reports whether the Memory Statistics section is currently shown.
// While inactive, incoming samples are buffered without posting UI redraws;
// becoming active flushes any buffered samples synchronously on the main thread.
func (s *MemStatsStore) SetActive(active bool) {
	version := s.Version
	s.pendingMu.Lock()
	s.active = active
	if active {
		s.drainPendingLocked()
	}
	s.pendingMu.Unlock()
	if s.Version != version {
		s.publish()
	}
}

// Add records a sample, dropping the oldest beyond the limit while reusing the
// backing array in place once full.
func (s *MemStatsStore) Add(sample memstatsservice.MemSnapshot) {
	s.pendingMu.Lock()
	s.drainPendingLocked()
	s.pendingMu.Unlock()
	buf := [1]memstatsservice.MemSnapshot{sample}
	s.appendTwo(buf[:], nil)
	s.publish()
}

func (s *MemStatsStore) appendTwo(first, second []memstatsservice.MemSnapshot) {
	incoming := len(first) + len(second)
	if incoming == 0 {
		return
	}
	if incoming >= MaxMemStatsSamples {
		if cap(s.Samples) != MaxMemStatsSamples {
			s.Samples = make([]memstatsservice.MemSnapshot, MaxMemStatsSamples)
		} else {
			s.Samples = s.Samples[:MaxMemStatsSamples]
		}
		if incoming == MaxMemStatsSamples {
			n := copy(s.Samples, first)
			copy(s.Samples[n:], second)
		} else {
			skip := incoming - MaxMemStatsSamples
			if skip >= len(first) {
				copy(s.Samples, second[skip-len(first):])
			} else {
				n := copy(s.Samples, first[skip:])
				copy(s.Samples[n:], second)
			}
		}
	} else if len(s.Samples)+incoming <= MaxMemStatsSamples {
		if cap(s.Samples) < len(s.Samples)+incoming || cap(s.Samples) > MaxMemStatsSamples {
			s.Samples = growSampleSlice(s.Samples, len(s.Samples)+incoming)
		}
		s.Samples = append(s.Samples, first...)
		s.Samples = append(s.Samples, second...)
	} else {
		keep := MaxMemStatsSamples - incoming
		start := len(s.Samples) - keep
		if cap(s.Samples) != MaxMemStatsSamples {
			kept := make([]memstatsservice.MemSnapshot, MaxMemStatsSamples)
			copy(kept, s.Samples[start:])
			n := copy(kept[keep:], first)
			copy(kept[keep+n:], second)
			s.Samples = kept
		} else {
			s.Samples = s.Samples[:MaxMemStatsSamples]
			copy(s.Samples[:keep], s.Samples[start:start+keep])
			n := copy(s.Samples[keep:], first)
			copy(s.Samples[keep+n:], second)
		}
	}
	s.latest = s.Samples[len(s.Samples)-1]
	s.Latest = &s.latest
	s.Version++
}

func (s *MemStatsStore) drainPendingLocked() {
	if s.pending.count == 0 {
		return
	}
	if s.pending.head == 0 {
		s.appendTwo(s.pending.items[:s.pending.count], nil)
	} else {
		s.appendTwo(s.pending.items[s.pending.head:], s.pending.items[:s.pending.head])
	}
	s.pending.clear()
}

func (s *MemStatsStore) onSample(sample memstatsservice.MemSnapshot) {
	s.pendingMu.Lock()
	s.pending.push(sample)
	var post func(func())
	if s.active && !s.flushPosted && s.post != nil {
		s.flushPosted = true
		post = s.post
	}
	s.pendingMu.Unlock()
	if post != nil {
		post(s.flushFn)
	}
}

func (s *MemStatsStore) flush() {
	version := s.Version
	s.pendingMu.Lock()
	s.flushPosted = false
	if s.active {
		s.drainPendingLocked()
	}
	s.pendingMu.Unlock()
	if s.Version != version {
		s.publish()
	}
}

// Clear empties the samples and discards any buffered incoming samples.
func (s *MemStatsStore) Clear() {
	if s.rt.Jobs != nil {
		s.rt.Jobs.Cancel("memstats:fetch")
	}
	s.pendingMu.Lock()
	s.pending.clear()
	s.pendingMu.Unlock()
	s.Samples, s.Latest = nil, nil
	s.latest = memstatsservice.MemSnapshot{}
	s.Version++
	s.publish()
}

// Initialize reads the service's state and subscribes to its samples.
func (s *MemStatsStore) Initialize(samples Topic[memstatsservice.MemSnapshot], post func(func())) {
	if s.off != nil {
		return
	}
	s.pendingMu.Lock()
	s.post = post
	s.pendingMu.Unlock()
	s.off = samples.Subscribe(s.onSample)
	runtime.Run(s.rt.Jobs, "memstats:status", func(context.Context) (memstatsservice.MonitoringStatus, error) {
		return s.backend.GetMonitoringStatus(), nil
	}, func(status memstatsservice.MonitoringStatus, err error) {
		if err != nil {
			return
		}
		s.Monitoring = status.Monitoring
		if status.IntervalMs > 0 {
			s.IntervalMs = status.IntervalMs
		}
		s.publish()
	})
}

// Cleanup stops listening for samples.
func (s *MemStatsStore) Cleanup() {
	if s.rt.Jobs != nil {
		s.rt.Jobs.CancelPrefix("memstats:")
	}
	if s.off != nil {
		s.off()
		s.off = nil
	}
	s.pendingMu.Lock()
	s.post = nil
	s.flushPosted = false
	s.pending.clear()
	s.pendingMu.Unlock()
}

func (s *MemStatsStore) run(key string, work func()) {
	runtime.Run(s.rt.Jobs, "memstats:"+key, func(context.Context) (struct{}, error) {
		work()
		return struct{}{}, nil
	}, nil)
}

// Start begins monitoring at the current interval.
func (s *MemStatsStore) Start() {
	interval := s.IntervalMs
	s.rt.Jobs.Cancel("memstats:status")
	s.Monitoring = true
	s.publish()
	s.run("monitor", func() { s.backend.StartMonitoring(interval) })
}

// Stop pauses monitoring.
func (s *MemStatsStore) Stop() {
	s.rt.Jobs.Cancel("memstats:status")
	s.Monitoring = false
	s.publish()
	s.run("monitor", s.backend.StopMonitoring)
}

// SetInterval changes the interval, and monitoring continues at the new one.
func (s *MemStatsStore) SetInterval(intervalMs int64) {
	if intervalMs == s.IntervalMs || intervalMs <= 0 {
		return
	}
	s.IntervalMs = intervalMs
	if s.Monitoring {
		s.Start()
	} else {
		s.publish()
	}
}

// FetchOnce takes one sample now.
func (s *MemStatsStore) FetchOnce() {
	runtime.Run(s.rt.Jobs, "memstats:fetch", func(context.Context) (memstatsservice.MemSnapshot, error) {
		return s.backend.GetMemStats(), nil
	}, func(sample memstatsservice.MemSnapshot, err error) {
		if err == nil {
			s.Add(sample)
		}
	})
}
