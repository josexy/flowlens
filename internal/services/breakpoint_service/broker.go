package breakpointservice

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"time"
)

var (
	ErrQueueFull = errors.New("breakpoint queue full")
	ErrDisabled  = errors.New("breakpoints disabled")
	ErrStale     = errors.New("breakpoint is no longer waiting")
	ErrShutdown  = errors.New("breakpoint broker shut down")
)

// QueueFullError identifies a rejected reservation. Notify is true only for
// the first rejection since the queue reached capacity, including preparations.
type QueueFullError struct {
	QueueRevision uint64
	Notify        bool
}

func (*QueueFullError) Error() string { return ErrQueueFull.Error() }
func (*QueueFullError) Unwrap() error { return ErrQueueFull }

// Broker serializes admission and terminal decisions. Callbacks and events are
// always invoked outside mu. Each reservation must be released by its owner,
// including if preparation fails before Pause is entered.
type Broker struct {
	mu               sync.Mutex
	events           *Events
	enabled, stopped bool
	nextID, revision uint64
	capacityWarned   bool
	items            map[uint64]*Reservation
	owners           sync.WaitGroup
	work             sync.WaitGroup
}

type Reservation struct {
	broker      *Broker
	id          uint64
	ctx         context.Context
	cancel      context.CancelFunc
	stopCancel  func() bool
	state       ItemState // protected by broker.mu
	pending     Pending
	reader      BodyReader
	validate    ValidateFunc
	done        chan resolutionResult
	work        sync.WaitGroup // readers and validation admitted under broker.mu
	releaseOnce sync.Once
}
type resolutionResult struct {
	Resolution
	err error
}

func newBroker(events *Events) *Broker {
	return &Broker{events: events, items: make(map[uint64]*Reservation)}
}

func (b *Broker) changedLocked() QueueChanged {
	b.revision++
	return QueueChanged{QueueRevision: b.revision, Occupied: len(b.items)}
}
func (b *Broker) publish(event QueueChanged) {
	if event.QueueRevision != 0 {
		b.events.Pending.Publish(event)
	}
}

func (b *Broker) Reserve(ctx context.Context, phase Phase) (*Reservation, error) {
	b.mu.Lock()
	if err := ctx.Err(); err != nil {
		b.mu.Unlock()
		return nil, err
	}
	if b.stopped {
		b.mu.Unlock()
		return nil, ErrShutdown
	}
	if !b.enabled {
		b.mu.Unlock()
		return nil, ErrDisabled
	}
	if phase != Request && phase != Response {
		b.mu.Unlock()
		return nil, errors.New("invalid breakpoint phase")
	}
	if len(b.items) >= MaxPausedExchanges {
		err := &QueueFullError{QueueRevision: b.revision, Notify: !b.capacityWarned}
		b.capacityWarned = true
		b.mu.Unlock()
		return nil, err
	}
	b.nextID++
	child, cancel := context.WithCancel(ctx)
	r := &Reservation{broker: b, id: b.nextID, ctx: child, cancel: cancel, state: Preparing, done: make(chan resolutionResult, 1)}
	r.pending = Pending{PauseID: r.id, Phase: phase}
	b.items[r.id] = r
	b.owners.Add(1)
	// Register before unlocking; a pre-canceled parent cannot race Release.
	r.stopCancel = context.AfterFunc(child, func() { b.cancelItem(r) })
	event := b.changedLocked()
	b.mu.Unlock()
	b.publish(event)
	return r, nil
}

func (r *Reservation) Context() context.Context { return r.ctx }
func (r *Reservation) ID() uint64               { return r.id }

// Forwarding distinguishes an unmodified Execute All during preparation from
// abort/cancellation: only the latter must interrupt the network pre-read.
func (r *Reservation) Forwarding() bool {
	r.broker.mu.Lock()
	defer r.broker.mu.Unlock()
	return r.state == Resolved
}

// Pause transfers a detached description to the UI and waits without timeout.
// The caller retains ownership of body resources until this call and Release
// have drained all reader leases and validation callbacks.
// onWaiting runs synchronously, outside the broker lock, only after admission
// to Waiting. A reservation drained during preparation never calls it.
func (r *Reservation) Pause(p Pending, reader BodyReader, validate ValidateFunc, onWaiting func()) (Resolution, bool, error) {
	b := r.broker
	b.mu.Lock()
	if r.state != Preparing {
		b.mu.Unlock()
		result, err := r.await()
		return result, false, err
	}
	p.PauseID, p.Phase, p.State = r.id, r.pending.Phase, Waiting
	p.StartedAtMicros = time.Now().UnixMicro()
	r.pending, r.reader, r.validate, r.state = clonePending(p), reader, validate, Waiting
	event := b.changedLocked()
	b.mu.Unlock()
	if onWaiting != nil {
		onWaiting()
	}
	b.publish(event)
	result, err := r.await()
	return result, true, err
}
func (r *Reservation) await() (Resolution, error) {
	result := <-r.done
	// No new reader/validator can be admitted after the terminal transition.
	r.work.Wait()
	return result.Resolution, result.err
}

func (b *Broker) finishLocked(r *Reservation, state ItemState, result resolutionResult) QueueChanged {
	if r.state == Resolved || r.state == Canceled || r.state == Aborted {
		return QueueChanged{}
	}
	r.state = state
	delete(b.items, r.id)
	b.capacityWarned = false
	r.done <- result
	r.cancel()
	return b.changedLocked()
}
func (b *Broker) cancelItem(r *Reservation) {
	b.mu.Lock()
	err := r.ctx.Err()
	if err == nil {
		err = context.Canceled
	}
	event := b.finishLocked(r, Canceled, resolutionResult{err: err})
	b.mu.Unlock()
	b.publish(event)
}

func (r *Reservation) Release() {
	r.releaseOnce.Do(func() {
		r.broker.cancelItem(r)
		r.stopCancel()
		r.cancel()
		r.work.Wait()
		// A preparer may be drained before it ever calls Pause.
		select {
		case result := <-r.done:
			if result.Prepared != nil {
				_ = result.Prepared.Close()
			}
		default:
		}
		r.broker.owners.Done()
	})
}

func (b *Broker) List() (uint64, []Pending) {
	b.mu.Lock()
	defer b.mu.Unlock()
	items := make([]Pending, 0, len(b.items))
	for _, r := range b.items {
		if r.state != Preparing {
			p := clonePending(r.pending)
			p.State = r.state
			items = append(items, p)
		}
	}
	slices.SortFunc(items, func(a, b Pending) int {
		if a.PauseID < b.PauseID {
			return -1
		}
		if a.PauseID > b.PauseID {
			return 1
		}
		return 0
	})
	return b.revision, items
}

func (b *Broker) Resolve(id uint64, decision Decision) error {
	if decision.Action != Execute && decision.Action != ExecuteSkipRemaining && decision.Action != Abort {
		return errors.New("invalid breakpoint decision")
	}
	b.mu.Lock()
	r := b.items[id]
	if r == nil || r.state != Waiting {
		b.mu.Unlock()
		return ErrStale
	}
	if decision.Action == Abort {
		event := b.finishLocked(r, Aborted, resolutionResult{Resolution: Resolution{Action: Abort}})
		b.mu.Unlock()
		b.publish(event)
		return nil
	}
	r.state = Validating
	r.work.Add(1)
	b.work.Add(1)
	validate := r.validate
	event := b.changedLocked()
	b.mu.Unlock()
	defer b.work.Done()
	defer r.work.Done()
	b.publish(event)
	var prepared PreparedDecision
	var err error
	if validate != nil {
		prepared, err = validate(r.ctx, cloneDecision(decision))
	}
	b.mu.Lock()
	if r.state != Validating || r.ctx.Err() != nil {
		b.mu.Unlock()
		if prepared != nil {
			_ = prepared.Close()
		}
		return ErrStale
	}
	if err != nil {
		r.state = Waiting
		event = b.changedLocked()
		b.mu.Unlock()
		if prepared != nil {
			_ = prepared.Close()
		}
		b.publish(event)
		return err
	}
	event = b.finishLocked(r, Resolved, resolutionResult{Resolution: Resolution{decision.Action, prepared}})
	b.mu.Unlock()
	b.publish(event)
	return nil
}

func (b *Broker) ReadBody(ctx context.Context, id uint64) ([]byte, error) {
	b.mu.Lock()
	r := b.items[id]
	if r == nil || r.state == Preparing || r.reader == nil {
		b.mu.Unlock()
		return nil, ErrStale
	}
	r.work.Add(1)
	b.work.Add(1)
	reader := r.reader
	b.mu.Unlock()
	defer b.work.Done()
	defer r.work.Done()
	readCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(r.ctx, cancel)
	defer stop()
	defer cancel()
	if err := readCtx.Err(); err != nil {
		return nil, err
	}
	stream, err := reader.Open(readCtx)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	var data []byte
	buffer := make([]byte, 32*1024)
	for {
		if err := readCtx.Err(); err != nil {
			return nil, err
		}
		n, err := stream.Read(buffer)
		if len(data)+n > MaxBodyBytes {
			return nil, errors.New("breakpoint body exceeds 8 MiB")
		}
		data = append(data, buffer[:n]...)
		if err == io.EOF {
			return data, readCtx.Err()
		}
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, io.ErrNoProgress
		}
	}
}

// updateGate is called after persistence commits, while service mutations are
// serialized. A drain and its admission change share one linearization point.
// It returns a notification to publish after leaving the broker lock.
func (b *Broker) updateGate(enabled bool, drain Action) QueueChanged {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped {
		return QueueChanged{}
	}
	b.enabled = enabled
	if drain == "" {
		return QueueChanged{}
	}
	return b.drainLocked(drain)
}
func (b *Broker) drainLocked(action Action) QueueChanged {
	var event QueueChanged
	for _, r := range b.items {
		state := Resolved
		if action == Abort {
			state = Aborted
		}
		event = b.finishLocked(r, state, resolutionResult{Resolution: Resolution{Action: action}})
	}
	return event
}

// ResolveAll applies unmodified decisions to the currently admitted set only.
// In-flight validators lose the race and dispose of their prepared results.
func (b *Broker) ResolveAll(action Action) error {
	if action != Execute && action != Abort {
		return errors.New("invalid bulk breakpoint decision")
	}
	b.mu.Lock()
	event := b.drainLocked(action)
	b.mu.Unlock()
	b.publish(event)
	return nil
}

func (b *Broker) Shutdown() {
	b.mu.Lock()
	b.stopped, b.enabled = true, false
	event := b.drainLocked(Abort)
	b.mu.Unlock()
	b.publish(event)
	b.work.Wait()
	b.owners.Wait()
}
