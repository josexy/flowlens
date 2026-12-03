package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/serviceruntime"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
)

func breakpointRuntime(t *testing.T) (Runtime, func(func() bool)) {
	t.Helper()
	rt := NewRuntime()
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	t.Cleanup(rt.Close)
	await := func(ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !ready() {
			window.Drain()
			if time.Now().After(deadline) {
				t.Fatal("breakpoint store timed out")
			}
			time.Sleep(time.Millisecond)
		}
		window.Drain()
	}
	return rt, await
}
func TestBreakpointRulesNeedAPhaseAndDisableExecutesAll(t *testing.T) {
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	backend := breakpointservice.New(db)
	defer backend.Shutdown()
	if err := backend.Load(); err != nil {
		t.Fatal(err)
	}
	rt, await := breakpointRuntime(t)
	s := NewBreakpointStore(rt, backend, &backend.Events.Changed)
	defer s.Cleanup()
	s.Initialize()
	await(s.Ready)
	s.Create("first")
	if rule := s.SelectedRule(); rule.Method != "ALL" || !rule.BreakRequest || rule.BreakResponse || rule.URLPattern != "*://api.example.com/*" {
		t.Fatalf("new rule: %+v", rule)
	}
	s.SelectedRule().BreakRequest = false
	if s.Validate(s.SelectedID) || s.FieldErrors(s.SelectedID).Other != BreakpointErrorPhaseRequired {
		t.Fatal("saved rule without a phase")
	}
	s.SelectedRule().BreakResponse = true
	complete := false
	s.SaveAll(func(ok bool) { complete = ok })
	await(func() bool { return complete })
	enabled := false
	s.SetEnabled(true, func(ok bool) { enabled = ok })
	await(func() bool { return enabled && backend.Snapshot().State.Enabled })
	reservation, err := backend.Broker.Reserve(t.Context(), breakpointservice.Request)
	if err != nil {
		t.Fatal(err)
	}
	defer reservation.Release()
	resolved := make(chan breakpointservice.Action, 1)
	go func() {
		result, _, _ := reservation.Pause(breakpointservice.Pending{}, nil, nil, nil)
		resolved <- result.Action
	}()
	await(func() bool { _, items := backend.Broker.List(); return len(items) == 1 })
	done := false
	s.DisableAndExecuteAll(func(ok bool) { done = ok })
	await(func() bool { return done })
	if s.State.Enabled || s.Busy() {
		t.Fatal("breakpoints stayed on")
	}
	select {
	case action := <-resolved:
		if action != breakpointservice.Execute {
			t.Fatal(action)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiting exchange was not executed")
	}
}

type breakpointQueueFake struct {
	read func(context.Context, uint64) ([]byte, error)
}

func (*breakpointQueueFake) List() (uint64, []breakpointservice.Pending) { return 0, nil }
func (f *breakpointQueueFake) ReadBody(ctx context.Context, id uint64) ([]byte, error) {
	return f.read(ctx, id)
}
func (*breakpointQueueFake) Resolve(uint64, breakpointservice.Decision) error {
	return errors.New("invalid header")
}
func (*breakpointQueueFake) ResolveAll(breakpointservice.Action) error { return nil }

func TestBreakpointQueueRevisionsBodyReleaseAndQueryIdentity(t *testing.T) {
	rt, await := breakpointRuntime(t)
	backend := &breakpointQueueFake{read: func(ctx context.Context, id uint64) ([]byte, error) { return []byte("body"), ctx.Err() }}
	s := NewBreakpointQueueStore(rt, backend, nil, nil)
	defer s.Cleanup()
	items := []breakpointservice.Pending{
		{PauseID: 1, Phase: breakpointservice.Request, Body: breakpointservice.BodyInfo{Editable: true, Availability: "available"}, Query: []breakpointservice.QueryParam{{RowID: 1, Key: "a", Value: "/", RawSegment: "a=%2f", HasEquals: true}}},
		{PauseID: 2, Phase: breakpointservice.Response, StatusCode: 200, Body: breakpointservice.BodyInfo{Editable: true, Availability: "available"}},
	}
	s.apply(2, items)
	await(func() bool { return s.Selected().BodyLoaded })
	d := s.Selected()
	d.AddQuery()
	d.QueryRows[1].Key = "b"
	d.QueryRows[1].Value = "new"
	s.Select(2)
	if d.BodyText != "" || d.BodyLoaded {
		t.Fatal("unmodified body retained on deselect")
	}
	s.apply(1, nil)
	if len(s.Items) != 2 {
		t.Fatal("stale revision removed queue")
	}
	await(func() bool { return s.Selected().BodyLoaded })
	s.Selected().BodyText = "edited"
	s.Selected().BodyEdited = true
	s.Select(1)
	if s.Drafts[2].BodyText != "edited" {
		t.Fatal("edited body discarded")
	}
	decision := d.Decision(breakpointservice.Execute)
	if decision.Query == nil || (*decision.Query)[0].RawSegment != "a=%2f" || (*decision.Query)[1].RowID <= 1 {
		t.Fatal("query identity lost", decision)
	}
	s.apply(3, items[1:])
	if s.Drafts[1] != nil || s.SelectedID != 2 {
		t.Fatal("resolved item retained")
	}
}

func TestBreakpointQueueCapacityIncludesPreparing(t *testing.T) {
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	backend := breakpointservice.New(db)
	defer backend.Shutdown()
	if err := backend.Load(); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.SetEnabled(true, 0); err != nil {
		t.Fatal(err)
	}
	var reservations []*breakpointservice.Reservation
	defer func() {
		for _, r := range reservations {
			r.Release()
		}
	}()
	reserve := func() {
		t.Helper()
		r, err := backend.Broker.Reserve(t.Context(), breakpointservice.Response)
		if err != nil {
			t.Fatal(err)
		}
		reservations = append(reservations, r)
	}
	for range breakpointservice.MaxPausedExchanges {
		reserve()
	}
	rt, await := breakpointRuntime(t)
	s := NewBreakpointQueueStore(rt, backend.Broker, &backend.Events.Pending, &backend.Events.Skipped)
	var warned []string
	s.OnSkipped = func(event breakpointservice.Skipped) { warned = append(warned, event.Execution.Reason) }
	s.Initialize()
	defer s.Cleanup()
	await(func() bool { return !rt.Jobs.Active("breakpoint-queue:list") })
	skip := func() {
		t.Helper()
		_, err := backend.Broker.Reserve(t.Context(), breakpointservice.Response)
		var full *breakpointservice.QueueFullError
		if !errors.As(err, &full) {
			t.Fatalf("queue must still be full: %v", err)
		}
		if full.Notify {
			backend.Events.Skipped.Publish(breakpointservice.Skipped{Execution: breakpointservice.BreakpointExecution{Outcome: "skipped", Reason: breakpointservice.SkipQueueFull}, QueueRevision: full.QueueRevision})
		}
		processed := false
		rt.Dispatcher.Post(func() { processed = true })
		await(func() bool { return processed })
	}
	skip()
	// A refresh sees no waiting items, but all 64 slots remain occupied.
	s.Refresh()
	await(func() bool { return !rt.Jobs.Active("breakpoint-queue:list") })
	if !s.CapacityWarning || len(s.Items) != 0 {
		t.Fatal("refresh ignored preparing reservations")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		reservations[0].Pause(breakpointservice.Pending{Body: breakpointservice.BodyInfo{Truncated: true}}, nil, nil, nil)
	}()
	defer func() { _ = backend.Broker.ResolveAll(breakpointservice.Abort); <-done }()
	await(func() bool { return len(s.Items) == 1 })
	for range 3 {
		skip()
	}
	if !s.CapacityWarning || !slices.Equal(warned, []string{breakpointservice.SkipQueueFull}) {
		t.Fatal("preparing-to-waiting reset the full queue warning", warned)
	}
	backend.Events.Skipped.Publish(breakpointservice.Skipped{Execution: breakpointservice.BreakpointExecution{Reason: breakpointservice.SkipRequestTooLarge}})
	await(func() bool { return len(warned) == 2 })
	if err := backend.Broker.Resolve(reservations[0].ID(), breakpointservice.Decision{Action: breakpointservice.Abort}); err != nil {
		t.Fatal(err)
	}
	<-done
	reservations[0].Release()
	await(func() bool { return !s.CapacityWarning })
	reserve()
	skip()
	if !s.CapacityWarning || !slices.Equal(warned, []string{breakpointservice.SkipQueueFull, breakpointservice.SkipRequestTooLarge, breakpointservice.SkipQueueFull}) {
		t.Fatal("refilled queue did not warn again", warned)
	}
}

func TestBreakpointQueueCapacityIgnoresStaleEvents(t *testing.T) {
	rt, await := breakpointRuntime(t)
	changes := &serviceruntime.Topic[breakpointservice.QueueChanged]{}
	skips := &serviceruntime.Topic[breakpointservice.Skipped]{}
	s := NewBreakpointQueueStore(rt, &breakpointQueueFake{}, changes, skips)
	s.Initialize()
	defer s.Cleanup()
	drain := func() {
		processed := false
		rt.Dispatcher.Post(func() { processed = true })
		await(func() bool { return processed })
	}
	warn := func(revision uint64) {
		skips.Publish(breakpointservice.Skipped{Execution: breakpointservice.BreakpointExecution{Reason: breakpointservice.SkipQueueFull}, QueueRevision: revision})
		drain()
	}
	warn(64)
	changes.Publish(breakpointservice.QueueChanged{QueueRevision: 63, Occupied: 63})
	drain()
	if !s.CapacityWarning {
		t.Fatal("old admission event cleared a newer full queue warning")
	}
	changes.Publish(breakpointservice.QueueChanged{QueueRevision: 66, Occupied: 63})
	drain()
	warn(65)
	if s.CapacityWarning {
		t.Fatal("late warning restored a drained queue's capacity indicator")
	}
	// The first warning can arrive after a preparation finishes in a full queue.
	changes.Publish(breakpointservice.QueueChanged{QueueRevision: 68, Occupied: 64})
	drain()
	warn(67)
	if !s.CapacityWarning {
		t.Fatal("newer full queue state hid its delayed warning")
	}
}

func TestBreakpointQueueCancelsObsoleteBodyRead(t *testing.T) {
	rt, await := breakpointRuntime(t)
	canceled := make(chan struct{})
	backend := &breakpointQueueFake{read: func(ctx context.Context, id uint64) ([]byte, error) {
		if id == 1 {
			<-ctx.Done()
			close(canceled)
			return nil, ctx.Err()
		}
		return []byte("second"), nil
	}}
	s := NewBreakpointQueueStore(rt, backend, nil, nil)
	defer s.Cleanup()
	s.apply(1, []breakpointservice.Pending{{PauseID: 1, Body: breakpointservice.BodyInfo{Editable: true}}, {PauseID: 2, Body: breakpointservice.BodyInfo{Editable: true}}})
	s.Select(2)
	await(func() bool { return s.Selected().BodyLoaded })
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("old body read not canceled")
	}
	if s.Selected().BodyText != "second" || s.Drafts[1].BodyText != "" {
		t.Fatal("old read repopulated state")
	}
}

func TestBreakpointBlankAddedQueryPreservesOriginalSegments(t *testing.T) {
	original := []breakpointservice.QueryParam{
		{RowID: 1, Key: "a", Value: "1", RawSegment: "a=1", HasEquals: true},
		{RowID: 2},
		{RowID: 3, Key: "b", Value: "2", RawSegment: "b=2", HasEquals: true},
		{RowID: 4, Key: "flag", RawSegment: "flag"},
		{RowID: 5, Value: "v", RawSegment: "=v", HasEquals: true},
	}
	d := &BreakpointMessageDraft{Original: breakpointservice.Pending{Phase: breakpointservice.Request, Query: original}}
	d.Restore()
	d.AddQuery()
	if decision := d.Decision(breakpointservice.Execute); decision.Query != nil {
		t.Fatalf("blank added row altered query: %+v", *decision.Query)
	}
	d.QueryRows[0].Value = "edited"
	decision := d.Decision(breakpointservice.Execute)
	if decision.Query == nil || len(*decision.Query) != len(original) || !slices.Equal((*decision.Query)[1:], original[1:]) {
		t.Fatalf("untouched empty segments and bare flags lost: %+v", decision.Query)
	}
	d.QueryRows[len(d.QueryRows)-1].Value = "new"
	decision = d.Decision(breakpointservice.Execute)
	if len(*decision.Query) != len(original)+1 || (*decision.Query)[len(original)].RowID <= 5 {
		t.Fatal("nonempty added row was discarded or reused an original ID")
	}
}

func TestBreakpointRestoreSnapshotAndBodyEligibility(t *testing.T) {
	rt, await := breakpointRuntime(t)
	backend := &breakpointQueueFake{read: func(ctx context.Context, id uint64) ([]byte, error) { return []byte("original body"), ctx.Err() }}
	s := NewBreakpointQueueStore(rt, backend, nil, nil)
	defer s.Cleanup()
	s.apply(1, []breakpointservice.Pending{{PauseID: 1, Phase: breakpointservice.Response, StatusCode: 200, Body: breakpointservice.BodyInfo{Editable: true}, Query: []breakpointservice.QueryParam{{RowID: 1, Key: "flag", RawSegment: "flag"}}, Headers: []breakpointservice.HeaderField{{Name: "X-Test", Value: "original"}}}})
	await(func() bool { return s.Selected().BodyLoaded })
	d := s.Selected()
	if d.HasChanges() {
		t.Fatal("fresh snapshot is dirty")
	}
	d.QueryRows[0].Enabled = false
	d.AddQuery()
	d.HeaderRows[0].Value = "edited"
	d.StatusCode, d.BodyText, d.BodyEdited, d.Error = 204, "edited body", true, "validation error"
	if !d.HasChanges() || d.BodyEditable() || d.Decision(breakpointservice.Execute).BodyText != nil {
		t.Fatal("bodyless draft eligibility is incorrect")
	}
	revision := d.BodyRevision
	d.Restore()
	if d.HasChanges() || d.BodyEdited || d.Error != "" || d.StatusCode != 200 || d.BodyText != "original body" || d.BodyRevision <= revision || !d.BodyEditable() {
		t.Fatalf("restore lost original snapshot: %+v", d)
	}
	if !d.BodyLoaded || len(d.QueryRows) != 1 || d.HeaderRows[0].Value != "original" {
		t.Fatal("restore failed to restore rows or retained body")
	}
	for _, code := range []int{204, 304} {
		d.Original.StatusCode, d.Original.Body.Editable, d.StatusCode = code, false, code
		if d.BodyEditable() {
			t.Fatal("original bodyless response editable")
		}
		d.StatusCode = 200
		if !d.BodyEditable() {
			t.Fatal("new body is not editable")
		}
		d.Original.Method = "HEAD"
		if d.BodyEditable() {
			t.Fatal("HEAD body became editable")
		}
		d.Original.Method = "GET"
	}
}
