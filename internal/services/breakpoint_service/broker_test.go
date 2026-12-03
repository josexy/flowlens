package breakpointservice

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/ruleset"
)

func enabledBroker(t *testing.T) *Broker {
	t.Helper()
	b := newBroker(&Events{})
	b.updateGate(true, "")
	t.Cleanup(b.Shutdown)
	return b
}
func reserve(t *testing.T, b *Broker) *Reservation {
	t.Helper()
	r, err := b.Reserve(t.Context(), Request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Release)
	return r
}
func pause(t *testing.T, r *Reservation, reader BodyReader, validate ValidateFunc) <-chan resolutionResult {
	t.Helper()
	done := make(chan resolutionResult, 1)
	go func() {
		result, actuallyPaused, err := r.Pause(Pending{Headers: []HeaderField{{"X-Test", "one"}}, Query: []QueryParam{{RowID: 1, Key: "a"}}, Traffic: &TrafficRef{1, 2}}, reader, validate, nil)
		if !actuallyPaused {
			t.Error("waiting reservation did not report a pause")
		}
		done <- resolutionResult{result, err}
	}()
	deadline := time.After(2 * time.Second)
	for {
		_, items := r.broker.List()
		if len(items) > 0 {
			return done
		}
		select {
		case <-deadline:
			t.Fatal("pause did not publish")
		default:
			time.Sleep(time.Millisecond)
		}
	}
}
func receive(t *testing.T, done <-chan resolutionResult) resolutionResult {
	t.Helper()
	select {
	case result := <-done:
		return result
	case <-time.After(2 * time.Second):
		t.Fatal("pause did not finish")
		return resolutionResult{}
	}
}

type preparedProbe struct{ closed atomic.Int32 }

func (p *preparedProbe) Close() error { p.closed.Add(1); return nil }

func TestBrokerCapacityCancellationAndDetachedList(t *testing.T) {
	b := enabledBroker(t)
	var reservations []*Reservation
	for range MaxPausedExchanges {
		reservations = append(reservations, reserve(t, b))
	}
	if _, err := b.Reserve(t.Context(), Request); !errors.Is(err, ErrQueueFull) {
		t.Fatal(err)
	}
	first := reservations[0]
	done := pause(t, first, nil, nil)
	rev, items := b.List()
	items[0].Headers[0].Value = "modified"
	items[0].Query[0].Key = "modified"
	items[0].Traffic.TrafficID = 99
	_, next := b.List()
	if next[0].Headers[0].Value != "one" || next[0].Query[0].Key != "a" || next[0].Traffic.TrafficID != 2 {
		t.Fatal("list leaked mutable state")
	}
	first.cancel()
	if result := receive(t, done); !errors.Is(result.err, context.Canceled) {
		t.Fatal(result)
	}
	if err := b.Resolve(first.ID(), Decision{Action: Execute}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	newRev, _ := b.List()
	if newRev <= rev {
		t.Fatal("cancellation did not increment revision")
	}
	r := reserve(t, b)
	if r.ID() <= reservations[len(reservations)-1].ID() {
		t.Fatal("pause ID reused")
	}
}

func TestBrokerCapacityWarningsFollowReservedSlots(t *testing.T) {
	b := enabledBroker(t)
	var reservations []*Reservation
	for range MaxPausedExchanges {
		reservations = append(reservations, reserve(t, b))
	}
	var warnings atomic.Int32
	var rejections sync.WaitGroup
	for range 16 {
		rejections.Go(func() {
			_, err := b.Reserve(t.Context(), Request)
			var full *QueueFullError
			if !errors.Is(err, ErrQueueFull) || !errors.As(err, &full) {
				t.Errorf("unexpected rejection: %v", err)
				return
			}
			if full.Notify {
				warnings.Add(1)
			}
		})
	}
	rejections.Wait()
	if got := warnings.Load(); got != 1 {
		t.Fatalf("concurrent capacity rejections produced %d warnings", got)
	}
	check := func(wantNotify bool) {
		t.Helper()
		_, err := b.Reserve(t.Context(), Request)
		var full *QueueFullError
		if !errors.As(err, &full) || full.Notify != wantNotify {
			t.Fatalf("rejection %v, want Notify=%t", err, wantNotify)
		}
		if revision, _ := b.List(); full.QueueRevision != revision {
			t.Fatal("warning did not retain the rejected reservation's revision")
		}
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	first := reservations[0]
	done := pause(t, first, nil, func(context.Context, Decision) (PreparedDecision, error) {
		close(entered)
		<-release
		return nil, errors.New("retry validation")
	})
	defer func() { unblock(); _ = b.ResolveAll(Abort); receive(t, done) }()
	check(false)
	resolved := make(chan error, 1)
	go func() { resolved <- b.Resolve(first.ID(), Decision{Action: Execute}) }()
	<-entered
	check(false)
	unblock()
	if err := <-resolved; err == nil || err.Error() != "retry validation" {
		t.Fatal(err)
	}
	check(false)
	// Releasing a preparation also re-arms warnings, even though List never showed it.
	reservations[1].Release()
	reserve(t, b)
	check(true)
	check(false)
}

func TestBrokerValidationRetryAndConcurrentResolve(t *testing.T) {
	b := enabledBroker(t)
	// Both publication and validation can query the broker without deadlock.
	off := b.events.Pending.Subscribe(func(QueueChanged) { b.List() })
	defer off()
	r := reserve(t, b)
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	var calls atomic.Int32
	prepared := &preparedProbe{}
	done := pause(t, r, nil, func(ctx context.Context, d Decision) (PreparedDecision, error) {
		b.List()
		if calls.Add(1) == 1 {
			return nil, errors.New("invalid header")
		}
		close(entered)
		<-release
		return prepared, nil
	})
	if err := b.Resolve(r.ID(), Decision{Action: Execute}); err == nil || err.Error() != "invalid header" {
		t.Fatal(err)
	}
	_, items := b.List()
	if len(items) != 1 || items[0].State != Waiting {
		t.Fatal(items)
	}
	resolved := make(chan error, 1)
	go func() { resolved <- b.Resolve(r.ID(), Decision{Action: ExecuteSkipRemaining}) }()
	<-entered
	if err := b.Resolve(r.ID(), Decision{Action: Abort}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	close(release)
	if err := <-resolved; err != nil {
		t.Fatal(err)
	}
	result := receive(t, done)
	if result.err != nil || result.Action != ExecuteSkipRemaining || result.Prepared != prepared || prepared.closed.Load() != 0 {
		t.Fatal(result)
	}
	result.Prepared.Close()
	r.Release()
	if prepared.closed.Load() != 1 {
		t.Fatal("prepared decision closed twice")
	}
}

func TestBrokerDecisionAndPendingClonesAreDetached(t *testing.T) {
	method, path, status := "POST", "/edited%2Fpath", 201
	headers := []HeaderField{{"X-Test", "one"}}
	query := []QueryParam{{RowID: 1, Key: "a", RawSegment: "a"}}
	body := &BodyReplacement{Kind: BodyFile, FilePath: "/tmp/body.bin"}
	d := Decision{Action: Execute, Method: &method, Path: &path, Headers: &headers, Query: &query, StatusCode: &status, Body: body}
	c := cloneDecision(d)
	*c.Method, *c.Path, *c.StatusCode = "PUT", "/other", 500
	(*c.Headers)[0].Value = "two"
	(*c.Query)[0].Key = "b"
	c.Body.Kind, c.Body.FilePath, c.Body.Text = BodyText, "", "text"
	if method != "POST" || path != "/edited%2Fpath" || status != 201 || headers[0].Value != "one" || query[0].Key != "a" || *body != (BodyReplacement{Kind: BodyFile, FilePath: "/tmp/body.bin"}) {
		t.Fatal("decision clone shares state", d)
	}
	if empty := cloneDecision(Decision{Action: Abort}); empty.Method != nil || empty.Path != nil || empty.Body != nil {
		t.Fatal("clone invented unchanged fields", empty)
	}

	b := enabledBroker(t)
	r := reserve(t, b)
	received := make(chan Decision, 1)
	done := make(chan resolutionResult, 1)
	go func() {
		result, _, err := r.Pause(Pending{Method: "POST", OriginalMethod: "GET", Path: "/a%2Fb"}, nil, func(_ context.Context, d Decision) (PreparedDecision, error) {
			received <- d
			*d.Method, d.Body.FilePath = "PATCH", "changed"
			return nil, errors.New("invalid")
		}, nil)
		done <- resolutionResult{result, err}
	}()
	var items []Pending
	for deadline := time.Now().Add(2 * time.Second); len(items) == 0 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		_, items = b.List()
	}
	if len(items) != 1 || items[0].Path != "/a%2Fb" || items[0].OriginalMethod != "GET" || items[0].Method != "POST" {
		t.Fatal("pending lost request line", items)
	}
	if err := b.Resolve(r.ID(), d); err == nil {
		t.Fatal("validation error lost")
	}
	if got := <-received; got.Method == d.Method || got.Body == d.Body || method != "POST" || body.FilePath != "/tmp/body.bin" {
		t.Fatal("validator received caller state")
	}
	if err := b.Resolve(r.ID(), Decision{Action: Abort}); err != nil {
		t.Fatal(err)
	}
	receive(t, done)
}

func TestBrokerCancelDuringValidationDisposesPreparedResult(t *testing.T) {
	b := enabledBroker(t)
	r := reserve(t, b)
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	prepared := &preparedProbe{}
	done := pause(t, r, nil, func(ctx context.Context, d Decision) (PreparedDecision, error) {
		close(entered)
		<-release
		return prepared, nil
	})
	resolved := make(chan error, 1)
	go func() { resolved <- b.Resolve(r.ID(), Decision{Action: Execute}) }()
	<-entered
	r.cancel()
	select {
	case <-done:
		t.Fatal("pause returned with validator using resources")
	case <-time.After(10 * time.Millisecond):
	}
	close(release)
	if err := <-resolved; !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if result := receive(t, done); !errors.Is(result.err, context.Canceled) {
		t.Fatal(result)
	}
	if prepared.closed.Load() != 1 {
		t.Fatal("stale prepared result leaked")
	}
}

type bodyReaderFunc func(context.Context) (io.ReadCloser, error)

func (f bodyReaderFunc) Open(ctx context.Context) (io.ReadCloser, error) { return f(ctx) }

type leasedReader struct {
	io.Reader
	closed chan struct{}
}

func (r *leasedReader) Close() error { close(r.closed); return nil }

func TestBrokerShutdownDrainsReaderLeasesAndPreparations(t *testing.T) {
	b := enabledBroker(t)
	preparing := reserve(t, b)
	r := reserve(t, b)
	entered, release, closed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	done := pause(t, r, bodyReaderFunc(func(ctx context.Context) (io.ReadCloser, error) {
		close(entered)
		<-release
		return &leasedReader{strings.NewReader("body"), closed}, nil
	}), nil)
	readDone := make(chan error, 1)
	go func() { _, err := b.ReadBody(t.Context(), r.ID()); readDone <- err }()
	<-entered
	shutdown := make(chan struct{})
	go func() { b.Shutdown(); close(shutdown) }()
	<-r.Context().Done()
	select {
	case <-shutdown:
		t.Fatal("shutdown returned with active readers")
	case <-time.After(10 * time.Millisecond):
	}
	close(release)
	if err := <-readDone; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	result := receive(t, done)
	if result.Action != Abort {
		t.Fatal(result)
	}
	select {
	case <-closed:
	default:
		t.Fatal("reader not closed before handoff")
	}
	r.Release()
	preparing.Release()
	select {
	case <-shutdown:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not drain")
	}
	if _, err := b.Reserve(t.Context(), Request); !errors.Is(err, ErrShutdown) {
		t.Fatal(err)
	}
	_, items := b.List()
	if len(items) != 0 {
		t.Fatal(items)
	}
}

func TestDisableAndResolveAllIsAtomicAndPersists(t *testing.T) {
	s, db := testService(t)
	st, err := s.SetEnabled(true, 0)
	if err != nil {
		t.Fatal(err)
	}
	preparing := reserve(t, s.Broker)
	r := reserve(t, s.Broker)
	done := pause(t, r, nil, nil)
	// A failed revision must not close the admission gate or release anything.
	if _, err := s.DisableAndResolveAll(Execute, 0); !errors.Is(err, ruleset.ErrRevisionConflict) {
		t.Fatal(err)
	}
	_, items := s.Broker.List()
	if len(items) != 1 {
		t.Fatal(items)
	}
	st, err = s.DisableAndResolveAll(Execute, st.Revision)
	if err != nil || st.Enabled {
		t.Fatal(st, err)
	}
	if result := receive(t, done); result.Action != Execute || result.err != nil {
		t.Fatal(result)
	}
	called := false
	result, actuallyPaused, err := preparing.Pause(Pending{}, nil, nil, func() { called = true })
	if actuallyPaused || called {
		t.Fatal("drained preparer published Waiting")
	}
	if err != nil || result.Action != Execute {
		t.Fatal(result, err)
	}
	if _, err := s.Broker.Reserve(t.Context(), Request); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
	r.Release()
	preparing.Release()
	if mustGetState(t, loadService(t, db)).Enabled {
		t.Fatal("disable was not persisted")
	}
}

func TestBrokerResolveAllWinsAgainstValidation(t *testing.T) {
	b := enabledBroker(t)
	r := reserve(t, b)
	entered := make(chan struct{})
	prepared := &preparedProbe{}
	done := pause(t, r, nil, func(ctx context.Context, d Decision) (PreparedDecision, error) {
		close(entered)
		<-ctx.Done()
		return prepared, nil
	})
	resolved := make(chan error, 1)
	go func() { resolved <- b.Resolve(r.ID(), Decision{Action: Execute}) }()
	<-entered
	if err := b.ResolveAll(Abort); err != nil {
		t.Fatal(err)
	}
	if err := <-resolved; !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if result := receive(t, done); result.Action != Abort {
		t.Fatal(result)
	}
	if prepared.closed.Load() != 1 {
		t.Fatal("bulk action leaked prepared result")
	}
}

func TestBrokerConcurrentAdmissionAndDisable(t *testing.T) {
	b := enabledBroker(t)
	var wg sync.WaitGroup
	for range 128 {
		wg.Go(func() {
			r, err := b.Reserve(t.Context(), Request)
			if err != nil {
				if !errors.Is(err, ErrQueueFull) && !errors.Is(err, ErrDisabled) {
					t.Error(err)
				}
				return
			}
			defer r.Release()
			<-r.Context().Done()
		})
	}
	event := b.updateGate(false, Execute)
	b.publish(event)
	wg.Wait()
	_, items := b.List()
	if len(items) != 0 {
		t.Fatal(items)
	}
	if _, err := b.Reserve(t.Context(), Request); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
}
