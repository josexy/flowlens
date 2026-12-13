// Package runtime connects background work to the interface. Application state
// changes only on the main thread, so everything a goroutine produces reaches
// the state through a Dispatcher.
package runtime

import "sync"

// Window is the part of a native window that the Dispatcher uses.
type Window interface {
	// Update batches main-thread state changes in the window event loop.
	Update(fn func())
	// Invalidate requests paint. Mounted builders do not run again.
	Invalidate()
}

type queuedPost struct {
	fn              func()
	redrawSecondary bool
}

// Dispatcher delivers work to the main thread. Shared signal bindings update
// their own windows. Explicit invalidations also refresh custom painting.
type Dispatcher struct {
	mu      sync.Mutex
	main    Window
	windows map[string]Window
	queued  []queuedPost
	closed  bool
}

// NewDispatcher returns a Dispatcher without a main window. Functions posted
// before SetMain are kept and run in order once it is set.
func NewDispatcher() *Dispatcher {
	return &Dispatcher{windows: make(map[string]Window)}
}

// SetMain sets the window that carries work onto the main thread. The main
// window stays open for the whole process.
func (d *Dispatcher) SetMain(window Window) {
	d.mu.Lock()
	// Keep main unset until the backlog is posted. A concurrent post while
	// handing off to the native queue must follow earlier pre-main work.
	for !d.closed && len(d.queued) > 0 {
		queued := d.queued
		d.queued = nil
		d.mu.Unlock()
		for _, item := range queued {
			d.deliver(window, item.fn, item.redrawSecondary)
		}
		d.mu.Lock()
	}
	if !d.closed {
		d.main = window
	}
	d.mu.Unlock()
}

// Post runs fn on the main thread and redraws every open window. It is safe
// from any goroutine and returns without waiting. After Close it does nothing.
func (d *Dispatcher) Post(fn func()) {
	d.post(fn, true)
}

// PostMain runs fn on the main thread and redraws only the main window. It is
// safe from any goroutine and returns without waiting. After Close it does
// nothing.
func (d *Dispatcher) PostMain(fn func()) {
	d.post(fn, false)
}

func (d *Dispatcher) post(fn func(), redrawSecondary bool) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	main := d.main
	if main == nil {
		d.queued = append(d.queued, queuedPost{fn: fn, redrawSecondary: redrawSecondary})
		d.mu.Unlock()
		return
	}
	d.mu.Unlock()
	d.deliver(main, fn, redrawSecondary)
}

func (d *Dispatcher) deliver(main Window, fn func(), redrawSecondary bool) {
	main.Update(func() {
		if d.isClosed() {
			return
		}
		fn()
		if redrawSecondary {
			d.invalidateSecondary()
		}
	})
}

func (d *Dispatcher) isClosed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

func (d *Dispatcher) invalidateSecondary() {
	for _, window := range d.secondaryWindows() {
		window.Invalidate()
	}
}

func (d *Dispatcher) secondaryWindows() []Window {
	d.mu.Lock()
	defer d.mu.Unlock()
	windows := make([]Window, 0, len(d.windows))
	for _, window := range d.windows {
		windows = append(windows, window)
	}
	return windows
}

// InvalidateAll redraws every open window.
func (d *Dispatcher) InvalidateAll() {
	d.mu.Lock()
	main, closed := d.main, d.closed
	d.mu.Unlock()
	if closed {
		return
	}
	if main != nil {
		main.Invalidate()
	}
	d.invalidateSecondary()
}

// Register records an open secondary window under name.
func (d *Dispatcher) Register(name string, window Window) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.closed {
		d.windows[name] = window
	}
}

// Unregister forgets a closed secondary window, so it is no longer redrawn.
func (d *Dispatcher) Unregister(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.windows, name)
}

// Window returns the open secondary window registered under name.
func (d *Dispatcher) Window(name string) (Window, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	window, ok := d.windows[name]
	return window, ok
}

// Close stops delivery: functions already posted but not yet run are dropped,
// and later posts do nothing.
func (d *Dispatcher) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	d.main = nil
	d.queued = nil
	d.windows = make(map[string]Window)
}
