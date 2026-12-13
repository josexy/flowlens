package runtime

import (
	"slices"
	"sync"
	"time"
)

// CoalesceInterval is how long a Coalescer gathers values before it hands
// them to the main thread.
const CoalesceInterval = 16 * time.Millisecond

// Coalescer gathers values that producers add from any goroutine and hands
// them to the main thread in ordered batches, one dispatcher post per batch,
// so a burst causes one interface update per interval rather than one per
// value. While a batch waits for the main thread, new values wait in the
// coalescer, bounded by its bound function, and no further batch is posted.
type Coalescer[T any] struct {
	post     func(func())
	deliver  func(batch []T)
	bound    func(pending []T) []T
	interval time.Duration

	mu       sync.Mutex
	pending  []T
	posted   []T
	boundAt  int
	timer    *time.Timer
	inFlight bool
	closed   bool
}

// NewCoalescer returns a coalescer that delivers batches on the main thread
// through dispatcher. bound, when set, returns the pending values to keep, so
// that they stay bounded while the main thread is busy. It runs whenever the
// pending values have doubled since it last ran, so its cost is spread over
// the values added, and once more before a batch is posted: pending values
// stay within twice what bound keeps, and every batch is bounded.
func NewCoalescer[T any](dispatcher *Dispatcher, deliver func(batch []T), bound func(pending []T) []T) *Coalescer[T] {
	return &Coalescer[T]{post: dispatcher.Post, deliver: deliver, bound: bound, interval: CoalesceInterval}
}

// Add queues value for the next batch. After Close it does nothing.
func (c *Coalescer[T]) Add(value T) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.pending = append(c.pending, value)
	if c.bound != nil && len(c.pending) >= c.boundAt {
		c.pending = c.bound(c.pending)
		c.boundAt = 2 * len(c.pending)
	}
	c.armLocked()
}

// Discard drops the values that have not been posted yet.
func (c *Coalescer[T]) Discard() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending, c.boundAt = nil, 0
}

// DiscardWhere drops matching values until delivery begins, including
// a batch waiting in the dispatcher. The predicate runs under the lock.
func (c *Coalescer[T]) DiscardWhere(drop func(T) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = slices.DeleteFunc(c.pending, drop)
	c.posted = slices.DeleteFunc(c.posted, drop)
	c.boundAt = 2 * len(c.pending)
}

// Close stops delivery and releases queued batches without waiting for the main thread.
func (c *Coalescer[T]) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.posted = nil
	c.pending, c.boundAt = nil, 0
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

func (c *Coalescer[T]) armLocked() {
	if c.timer != nil || c.inFlight || len(c.pending) == 0 {
		return
	}
	c.timer = time.AfterFunc(c.interval, c.flush)
}

func (c *Coalescer[T]) flush() {
	c.mu.Lock()
	c.timer = nil
	if c.closed || len(c.pending) == 0 {
		c.mu.Unlock()
		return
	}
	batch := c.pending
	if c.bound != nil {
		batch = c.bound(batch)
	}
	c.pending, c.boundAt = nil, 0
	c.inFlight = true
	c.posted = batch
	c.mu.Unlock()
	c.post(func() {
		c.mu.Lock()
		c.inFlight = false
		ready := c.posted
		c.posted = nil
		closed := c.closed
		c.armLocked()
		c.mu.Unlock()
		if !closed && len(ready) > 0 {
			c.deliver(ready)
		}
	})
}
