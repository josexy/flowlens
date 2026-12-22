package proxyservice

import (
	"container/list"
	"context"
	"io"
	"sync"
	"time"
)

// Each budget keeps one clock across policy revisions. Only the queue head
// runs a timer, and no reader holds its place while blocked on network I/O.
type conditionScheduler struct {
	mu      sync.Mutex
	budgets map[conditionKey]*conditionBudget
	sweep   time.Time
}
type conditionKey struct {
	rule   string // empty for Global
	upload bool
}
type conditionBudget struct {
	ready    list.List
	through  time.Time // virtual finish of the last grant
	fraction float64   // sub-nanosecond service carried into the next debit
}

const conditionBurst = 10 * time.Millisecond

type conditionFlow struct {
	scheduler          *conditionScheduler
	key                conditionKey
	bytesPerSecond     int64
	quantum, remaining int
}

func (s *conditionScheduler) flow(key conditionKey, rate int64) *conditionFlow {
	q := int(max(1, min(32<<10, rate/100)))
	return &conditionFlow{scheduler: s, key: key, bytesPerSecond: rate, quantum: q, remaining: q}
}

// Off permanently releases this exchange. Cancellation or reader close
// takes precedence over a grant.
type conditionWait struct {
	ctx           context.Context
	stop, release <-chan struct{}
}

func (w conditionWait) check(closed <-chan struct{}) (bool, error) {
	if err := w.ctx.Err(); err != nil {
		return false, err
	}
	select {
	case <-w.stop:
		return false, context.Canceled
	case <-closed:
		return false, io.ErrClosedPipe
	default:
	}
	select {
	case <-w.release:
		return false, nil
	default:
		return true, nil
	}
}

func (w conditionWait) wait(ready <-chan struct{}, closed <-chan struct{}, delay time.Duration) (bool, error) {
	var alarm <-chan time.Time
	if ready == nil {
		if delay <= 0 {
			return w.check(closed)
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		alarm = timer.C
	}
	select {
	case <-ready:
	case <-alarm:
	case <-w.ctx.Done():
	case <-w.stop:
	case <-w.release:
	case <-closed:
	}
	return w.check(closed)
}

func (s *conditionScheduler) budget(key conditionKey, now time.Time) *conditionBudget {
	if s.budgets == nil {
		s.budgets = make(map[conditionKey]*conditionBudget)
	}
	if !now.Before(s.sweep) {
		for k, b := range s.budgets {
			if b.ready.Len() == 0 && now.Sub(b.through) > conditionBurst {
				delete(s.budgets, k)
			}
		}
		s.sweep = now.Add(time.Second)
	}
	b := s.budgets[key]
	if b == nil {
		b = &conditionBudget{through: now}
		s.budgets[key] = b
	}
	return b
}

// grant charges bytes already read, at most the remainder of this turn.
// A fragmented read can rejoin just behind the current head to finish its
// quantum. A full turn or a new flow always joins at the tail.
func (f *conditionFlow) grant(w conditionWait, closed <-chan struct{}, n int) error {
	s := f.scheduler
	turn := make(chan struct{})
	s.mu.Lock()
	b := s.budget(f.key, time.Now())
	var node *list.Element
	if f.remaining < f.quantum && b.ready.Len() > 0 {
		node = b.ready.InsertAfter(turn, b.ready.Front())
	} else {
		node = b.ready.PushBack(turn)
	}
	if b.ready.Front() != node {
		s.mu.Unlock()
		ok, err := w.wait(turn, closed, 0)
		s.mu.Lock()
		if !ok {
			b.remove(node)
			s.mu.Unlock()
			return err
		}
	}
	// A limited idle credit covers timer overshoot without accumulating
	// bandwidth during network stalls. Commit only after the wait succeeds.
	start := b.through
	if floor := time.Now().Add(-conditionBurst); start.Before(floor) {
		start = floor
	}
	cost := float64(n)*float64(time.Second)/float64(f.bytesPerSecond) + b.fraction
	due := start.Add(time.Duration(cost))
	s.mu.Unlock()
	ok, err := w.wait(nil, closed, time.Until(due))
	s.mu.Lock()
	if ok {
		b.through = due
		b.fraction = cost - float64(time.Duration(cost))
		f.remaining -= n
		if f.remaining == 0 {
			f.remaining = f.quantum
		}
	}
	b.remove(node)
	s.mu.Unlock()
	return err
}

func (b *conditionBudget) remove(node *list.Element) {
	first := b.ready.Front() == node
	b.ready.Remove(node)
	if first && b.ready.Len() > 0 {
		close(b.ready.Front().Value.(chan struct{}))
	}
}
