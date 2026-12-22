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
	partial  *conditionFlow // last grant left part of this flow's turn unused
	through  time.Time      // virtual finish of the last grant
	fraction float64        // sub-nanosecond service carried into the next debit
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
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		alarm = timer.C
	} else if ready == nil {
		return w.check(closed)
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
// A short reader can finish its turn if no sibling has spent credit since
// its last grant. Never reserve a place while the reader is doing I/O.
func (f *conditionFlow) grant(w conditionWait, closed <-chan struct{}, n int) error {
	s := f.scheduler
	turn := make(chan struct{}, 1)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	b := s.budget(f.key, now)
	var node *list.Element
	if b.partial == f {
		b.wakeHead()
		node = b.ready.PushFront(turn)
	} else {
		node = b.ready.PushBack(turn)
	}
	defer b.remove(node)
	// Limit idle credit at arrival. Recomputing this floor when the timer
	// fires would discard its overshoot and slow down every full turn.
	floor := now.Add(-conditionBurst)
	var due time.Time
	var cost float64
	for {
		var delay time.Duration
		if b.ready.Front() == node {
			// A short read may have displaced us and advanced the clock.
			start := b.through
			if start.Before(floor) {
				start = floor
			}
			cost = float64(n)*float64(time.Second)/float64(f.bytesPerSecond) + b.fraction
			due = start.Add(time.Duration(cost))
			delay = time.Until(due)
			if delay <= 0 {
				break
			}
		}
		s.mu.Unlock()
		ok, err := w.wait(turn, closed, delay)
		s.mu.Lock()
		if !ok {
			return err
		}
	}
	if ok, err := w.check(closed); !ok {
		return err
	}
	b.through = due
	b.fraction = cost - float64(time.Duration(cost))
	b.partial = nil
	f.remaining -= n
	if f.remaining == 0 {
		f.remaining = f.quantum
	} else {
		b.partial = f
	}
	return nil
}

func (b *conditionBudget) remove(node *list.Element) {
	first := b.ready.Front() == node
	b.ready.Remove(node)
	if first {
		b.wakeHead()
	}
}

func (b *conditionBudget) wakeHead() {
	if head := b.ready.Front(); head != nil {
		select {
		case head.Value.(chan struct{}) <- struct{}{}:
		default:
		}
	}
}
