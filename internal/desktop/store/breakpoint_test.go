package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/desktop/logic"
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
	read    func(context.Context, uint64) ([]byte, error)
	resolve func(uint64, breakpointservice.Decision) error
}

func (*breakpointQueueFake) List() (uint64, []breakpointservice.Pending) { return 0, nil }
func (f *breakpointQueueFake) ReadBody(ctx context.Context, id uint64) ([]byte, error) {
	return f.read(ctx, id)
}
func (f *breakpointQueueFake) Resolve(id uint64, d breakpointservice.Decision) error {
	if f.resolve != nil {
		return f.resolve(id, d)
	}
	return errors.New("invalid header")
}
func (*breakpointQueueFake) ResolveAll(breakpointservice.Action) error { return nil }

func TestBreakpointManagedHeaderDraft(t *testing.T) {
	for _, phase := range []breakpointservice.Phase{breakpointservice.Request, breakpointservice.Response} {
		for _, edit := range []string{"disable", "delete", "clear"} {
			t.Run(string(phase)+"/"+edit, func(t *testing.T) {
				d := BreakpointMessageDraft{Original: breakpointservice.Pending{Phase: phase, Method: "POST", StatusCode: 200, Headers: []breakpointservice.HeaderField{{Name: "Content-Length", Value: "4"}, {Name: "Transfer-Encoding", Value: "chunked"}, {Name: "Trailer", Value: "X-End"}, {Name: "X-Keep", Value: ""}}}}
				d.Restore()
				switch edit {
				case "disable":
					for i := range 3 {
						d.HeaderRows[i].Enabled = false
					}
				case "delete":
					d.HeaderRows = d.HeaderRows[3:]
				case "clear":
					d.HeaderRows = nil
				}
				got := d.Decision(breakpointservice.ExecuteSkipRemaining)
				want := []breakpointservice.HeaderField{{Name: "X-Keep", Value: ""}}
				if edit == "clear" {
					want = nil
				}
				if got.Headers == nil || !slices.Equal(*got.Headers, want) || got.Body != nil {
					t.Fatalf("draft restored managed fields or changed body: %+v", got)
				}
			})
		}
	}
}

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
	d := &BreakpointMessageDraft{Original: breakpointservice.Pending{Phase: breakpointservice.Request, Method: "GET", Path: "/p", Query: original}}
	d.Restore()
	if d.Target != "/p?a=1&&b=2&flag&=v" {
		t.Fatal(d.Target)
	}
	d.AddQuery()
	d.SyncTarget()
	if decision := d.Decision(breakpointservice.Execute); decision.Query != nil || d.Target != "/p?a=1&&b=2&flag&=v" {
		t.Fatalf("blank added row altered query: %+v %q", decision.Query, d.Target)
	}
	d.QueryRows[0].Value = "edited"
	d.SyncTarget()
	decision := d.Decision(breakpointservice.Execute)
	if decision.Query == nil || len(*decision.Query) != len(original) || !slices.Equal((*decision.Query)[1:], original[1:]) || d.Target != "/p?a=edited&&b=2&flag&=v" {
		t.Fatalf("untouched empty segments and bare flags lost: %+v %q", decision.Query, d.Target)
	}
	d.QueryRows[len(d.QueryRows)-1].Value = "new"
	d.SyncTarget()
	decision = d.Decision(breakpointservice.Execute)
	if len(*decision.Query) != len(original)+1 || (*decision.Query)[len(original)].RowID <= 5 || d.Target != "/p?a=edited&&b=2&flag&=v&=new" {
		t.Fatal("nonempty added row was discarded or reused an original ID", d.Target)
	}
}

func TestBreakpointTargetAndQueryRowsSync(t *testing.T) {
	original := breakpointservice.ParseQuery("keep=%2f&dup=1&dup=1&flag&q=old")
	newDraft := func() *BreakpointMessageDraft {
		d := &BreakpointMessageDraft{Original: breakpointservice.Pending{Phase: breakpointservice.Request, Method: "GET", Path: "/a%2Fb", Query: original}}
		d.Restore()
		d.SyncTarget()
		return d
	}
	sent := func(d *BreakpointMessageDraft) string {
		t.Helper()
		decision := d.Decision(breakpointservice.Execute)
		query := original
		if decision.Query != nil {
			query = *decision.Query
		}
		raw, err := breakpointservice.FormatQuery(original, query)
		if err != nil {
			t.Fatal(err)
		}
		path := d.Original.Path
		if decision.Path != nil {
			path = *decision.Path
		}
		if raw == "" {
			return path
		}
		return path + "?" + raw
	}
	d := newDraft()
	if d.Target != "/a%2Fb?keep=%2f&dup=1&dup=1&flag&q=old" || d.HasChanges() {
		t.Fatal("initial target", d.Target)
	}
	// Typing a new segment keeps untouched raw segments, duplicates, and flags.
	d.Target = "/a%2Fb?keep=%2f&dup=1&dup=1&flag&q=old&new=a%20b"
	d.SyncTarget()
	if len(d.QueryRows) != 6 || d.QueryRows[5].Key != "new" || d.QueryRows[5].Value != "a b" || d.QueryRows[5].RowID <= 5 || sent(d) != d.Target {
		t.Fatalf("typed segment: %+v %q", d.QueryRows, sent(d))
	}
	for i, row := range d.QueryRows[:5] {
		if row.QueryParam != original[i] {
			t.Fatal("untouched row lost its identity", row)
		}
	}
	// Removing one duplicate keeps the other's identity.
	d.Target = "/a%2Fb?keep=%2f&dup=1&flag&q=old&new=a%20b"
	d.SyncTarget()
	if len(d.QueryRows) != 5 || d.QueryRows[1].RowID != 2 || sent(d) != d.Target {
		t.Fatal("duplicate removal", d.QueryRows, sent(d))
	}
	// Editing a row re-renders the field and re-encodes only that row.
	d.QueryRows[3].Value = "a&b"
	d.SyncTarget()
	if d.Target != "/a%2Fb?keep=%2f&dup=1&flag&q=a%26b&new=a%20b" || sent(d) != d.Target {
		t.Fatal("row edit", d.Target, sent(d))
	}
	// Disabled rows stay in the table after the typed ones; blank added rows are not shown.
	d.QueryRows[0].Enabled = false
	d.AddQuery()
	d.SyncTarget()
	if d.Target != "/a%2Fb?dup=1&flag&q=a%26b&new=a%20b" {
		t.Fatal("disabled or blank row shown", d.Target)
	}
	d.Target = "/a%2Fb?dup=1&flag&q=a%26b&new=a%20b&x"
	d.SyncTarget()
	last := d.QueryRows[len(d.QueryRows)-2:]
	if len(d.QueryRows) != 7 || d.QueryRows[4].Key != "x" || last[0].Enabled || last[0].Key != "keep" || !last[1].Added || sent(d) != d.Target {
		t.Fatal("disabled or blank rows lost", d.QueryRows)
	}
	// A path-only edit changes only the path.
	d = newDraft()
	d.Target = "/c%2Fd?keep=%2f&dup=1&dup=1&flag&q=old"
	d.SyncTarget()
	decision := d.Decision(breakpointservice.Execute)
	if decision.Path == nil || *decision.Path != "/c%2Fd" || decision.Query != nil || !d.HasChanges() {
		t.Fatal("path edit", decision)
	}
	// Removing the query leaves no "?" and sends an empty query.
	d.Target = "/c%2Fd"
	d.SyncTarget()
	if decision := d.Decision(breakpointservice.Execute); len(d.QueryRows) != 0 || decision.Query == nil || len(*decision.Query) != 0 {
		t.Fatal("cleared query", decision)
	}
	d.Restore()
	if d.Target != "/a%2Fb?keep=%2f&dup=1&dup=1&flag&q=old" || d.Path != "/a%2Fb" || d.HasChanges() {
		t.Fatal("restore", d.Target)
	}
	// Editing only the path preserves the full table, including edited rows,
	// disabled rows in place, and added rows with their existing identities.
	d.QueryRows[0].Enabled = false
	d.QueryRows[4].Value = "a b"
	d.AddQuery()
	d.AddQuery()
	d.QueryRows[len(d.QueryRows)-1].Key = "new"
	d.SyncTarget()
	before, nextID := slices.Clone(d.QueryRows), d.nextRowID
	d.Target = "/other" + strings.TrimPrefix(d.Target, d.Path)
	d.SyncTarget()
	if !slices.Equal(d.QueryRows, before) || d.nextRowID != nextID || sent(d) != d.Target {
		t.Fatal("path-only edit rebuilt query rows", d.QueryRows, d.Target)
	}
	// A row edit made before the same sync still reaches the new target.
	d.QueryRows[4].Value = "changed again"
	d.Target = "/next" + strings.TrimPrefix(d.Target, d.Path)
	d.SyncTarget()
	if d.Path != "/next" || !strings.Contains(d.Target, "q=changed+again") || sent(d) != d.Target {
		t.Fatal("path-only edit lost a pending row edit", d.Target)
	}
	// Resolve syncs a Target edit even if no frame called SyncTarget first.
	rt, await := breakpointRuntime(t)
	var resolved breakpointservice.Decision
	backend := &breakpointQueueFake{resolve: func(_ uint64, decision breakpointservice.Decision) error {
		resolved = decision
		return nil
	}}
	s := NewBreakpointQueueStore(rt, backend, nil, nil)
	defer s.Cleanup()
	s.apply(1, []breakpointservice.Pending{{PauseID: 1, Phase: breakpointservice.Request, Method: "GET", Path: "/a%2Fb", Query: original, Body: breakpointservice.BodyInfo{Availability: "available"}}})
	s.Selected().Target = "/synced?k=v"
	s.Resolve(breakpointservice.Execute)
	await(func() bool { return !s.Selected().Resolving })
	if resolved.Path == nil || *resolved.Path != "/synced" || resolved.Query == nil || len(*resolved.Query) != 1 || (*resolved.Query)[0].Key != "k" {
		t.Fatalf("Resolve did not sync Target: %+v", resolved)
	}
}

func TestBreakpointTargetSyncRepeatedQueryRows(t *testing.T) {
	const count = 4096
	original := breakpointservice.ParseQuery(strings.Repeat("x&", count-1) + "x")
	d := &BreakpointMessageDraft{Original: breakpointservice.Pending{Phase: breakpointservice.Request, Method: "GET", Path: "/", Query: original}}
	d.Restore()
	d.QueryRows[1].Enabled = false
	d.AddQuery()
	d.SyncTarget()
	d.Target += "&new=1&x&x"
	d.SyncTarget()
	if len(d.QueryRows) != count+4 {
		t.Fatal("query rows lost", len(d.QueryRows))
	}
	for i := range count - 1 {
		want := original[i]
		if i >= 1 {
			want = original[i+1]
		}
		if d.QueryRows[i].QueryParam != want {
			t.Fatalf("duplicate row %d lost its ordered identity", i)
		}
	}
	for i := count - 1; i < count+2; i++ {
		if d.QueryRows[i].RowID <= uint64(count+1) || i > count-1 && d.QueryRows[i].RowID <= d.QueryRows[i-1].RowID {
			t.Fatal("new rows reused an old identity", d.QueryRows[i])
		}
	}
	last := d.QueryRows[count+2:]
	if last[0].Enabled || last[0].QueryParam != original[1] || !last[1].Added || last[1].Key != "" || last[1].Value != "" {
		t.Fatal("disabled or blank added row lost", last)
	}
	decision := d.Decision(breakpointservice.Execute)
	raw, err := breakpointservice.FormatQuery(original, *decision.Query)
	if err != nil || d.Target != "/?"+raw {
		t.Fatal("target and sent query differ", err)
	}
}

func BenchmarkBreakpointTargetSync(b *testing.B) {
	for _, count := range []int{1000, 10000, 20000} {
		for _, edit := range []string{"path", "query"} {
			b.Run(fmt.Sprintf("%s/%d", edit, count), func(b *testing.B) {
				raw := strings.Repeat("x&", count-1) + "x"
				d := &BreakpointMessageDraft{Original: breakpointservice.Pending{Phase: breakpointservice.Request, Method: "GET", Path: "/", Query: breakpointservice.ParseQuery(raw)}}
				d.Restore()
				targets := [2]string{"/first?" + raw, "/second?" + raw}
				if edit == "query" {
					targets = [2]string{"/?" + raw + "&a=1", "/?" + raw + "&a=2"}
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; b.Loop(); i++ {
					d.Target = targets[i%2]
					d.SyncTarget()
				}
			})
		}
	}
}

func TestBreakpointInitialBodyTypes(t *testing.T) {
	var reads []uint64
	rt, await := breakpointRuntime(t)
	backend := &breakpointQueueFake{read: func(ctx context.Context, id uint64) ([]byte, error) {
		reads = append(reads, id)
		return []byte("text"), ctx.Err()
	}}
	s := NewBreakpointQueueStore(rt, backend, nil, nil)
	defer s.Cleanup()
	available := func(size int64, editable bool) breakpointservice.BodyInfo {
		return breakpointservice.BodyInfo{Availability: "available", Size: size, Editable: editable}
	}
	for _, tt := range []struct {
		name    string
		pending breakpointservice.Pending
		initial breakpointservice.BodyKind
		locked  bool
		read    bool
	}{
		{"empty", breakpointservice.Pending{Phase: breakpointservice.Request, Body: available(0, true)}, breakpointservice.BodyNone, false, false},
		{"text", breakpointservice.Pending{Phase: breakpointservice.Request, Body: available(4, true)}, breakpointservice.BodyText, false, true},
		{"binary", breakpointservice.Pending{Phase: breakpointservice.Response, StatusCode: 200, Body: available(4, false)}, breakpointservice.BodyFile, false, false},
		{"streaming", breakpointservice.Pending{Phase: breakpointservice.Response, StatusCode: 200, Body: breakpointservice.BodyInfo{Availability: "streaming"}}, breakpointservice.BodyFile, true, false},
		{"oversized", breakpointservice.Pending{Phase: breakpointservice.Response, StatusCode: 200, Body: breakpointservice.BodyInfo{Availability: "too_large", Truncated: true, Size: 9 << 20}}, breakpointservice.BodyFile, true, false},
		{"bodyless editable", breakpointservice.Pending{Phase: breakpointservice.Response, StatusCode: 204, Body: available(0, true)}, breakpointservice.BodyNone, true, false},
		{"bodyless", breakpointservice.Pending{Phase: breakpointservice.Response, StatusCode: 204, Body: available(0, false)}, breakpointservice.BodyNone, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reads = nil
			tt.pending.PauseID = 1
			s.apply(s.Revision+1, nil)
			s.apply(s.Revision+1, []breakpointservice.Pending{tt.pending})
			await(func() bool { return s.Selected().BodyLoaded })
			d := s.Selected()
			if d.InitialBodyType() != tt.initial || d.BodyType != tt.initial || d.BodyLocked() != tt.locked || (len(reads) != 0) != tt.read {
				t.Fatalf("type=%s locked=%v reads=%v", d.BodyType, d.BodyLocked(), reads)
			}
			if !tt.read && d.BodyText != "" {
				t.Fatal("non-text body copied into the interface")
			}
			if d.Decision(breakpointservice.Execute).Body != nil || d.HasChanges() {
				t.Fatal("fresh body is dirty")
			}
		})
	}
	// 204 to 200 unlocks an empty None body; 200 to 204 locks it again.
	d := s.Selected()
	d.StatusCode = 200
	if d.BodyLocked() || d.BodyType != breakpointservice.BodyNone || d.Decision(breakpointservice.Execute).Body != nil {
		t.Fatal("204 to 200 did not start as None")
	}
	d.BodyType, d.BodyText = breakpointservice.BodyText, "new"
	if body := d.Decision(breakpointservice.Execute).Body; body == nil || body.Kind != breakpointservice.BodyText || body.Text != "new" {
		t.Fatal("new body not sent", body)
	}
	d.Original.StatusCode, d.StatusCode = 200, 204
	if !d.BodyLocked() || d.Decision(breakpointservice.Execute).Body != nil {
		t.Fatal("200 to 204 did not lock the body")
	}
}

func TestBreakpointRestoreSnapshotAndBodyEligibility(t *testing.T) {
	rt, await := breakpointRuntime(t)
	backend := &breakpointQueueFake{read: func(ctx context.Context, id uint64) ([]byte, error) { return []byte("original body"), ctx.Err() }}
	s := NewBreakpointQueueStore(rt, backend, nil, nil)
	defer s.Cleanup()
	s.apply(1, []breakpointservice.Pending{
		{PauseID: 1, Phase: breakpointservice.Response, StatusCode: 200, Method: "GET", Body: breakpointservice.BodyInfo{Editable: true, Availability: "available", Size: 13}, Query: []breakpointservice.QueryParam{{RowID: 1, Key: "flag", RawSegment: "flag"}}, Headers: []breakpointservice.HeaderField{{Name: "X-Test", Value: "original"}}},
		{PauseID: 2, Phase: breakpointservice.Request, Method: "POST", Path: "/p", Body: breakpointservice.BodyInfo{Availability: "available", Size: 8}},
	})
	await(func() bool { return s.Selected().BodyLoaded })
	d := s.Selected()
	if d.HasChanges() || d.BodyType != breakpointservice.BodyText {
		t.Fatal("fresh snapshot is dirty")
	}
	d.QueryRows[0].Enabled = false
	d.AddQuery()
	d.HeaderRows[0].Value = "edited"
	d.StatusCode, d.BodyText, d.BodyEdited, d.Error = 204, "edited body", true, "validation error"
	if !d.HasChanges() || !d.BodyLocked() || d.Decision(breakpointservice.Execute).Body != nil {
		t.Fatal("bodyless draft eligibility is incorrect")
	}
	d.StatusCode = 200
	if body := d.Decision(breakpointservice.Execute).Body; body == nil || body.Kind != breakpointservice.BodyText || body.Text != "edited body" {
		t.Fatal("edited text not sent", body)
	}
	// Switching types keeps the text and sends only the selected type.
	d.BodyType = breakpointservice.BodyNone
	if body := d.Decision(breakpointservice.Execute).Body; body == nil || body.Kind != breakpointservice.BodyNone || d.BodyText != "edited body" {
		t.Fatal("None", body)
	}
	d.BodyType = breakpointservice.BodyFile
	if body := d.Decision(breakpointservice.Execute).Body; body == nil || body.Kind != breakpointservice.BodyFile || body.FilePath != "" {
		t.Fatal("File without a choice over a text original", body)
	}
	fresh := d.BeginFileChoice()
	d.BodyFile = &logic.RequestFileValue{Path: "/tmp/body.bin", Name: "body.bin", Size: 3}
	if body := d.Decision(breakpointservice.Execute).Body; body == nil || body.FilePath != "/tmp/body.bin" || !fresh() {
		t.Fatal("chosen file", body)
	}
	revision := d.BodyRevision
	d.Restore()
	if fresh() || d.HasChanges() || d.BodyEdited || d.Error != "" || d.StatusCode != 200 || d.BodyText != "original body" || d.BodyType != breakpointservice.BodyText || d.BodyFile != nil || d.BodyRevision <= revision || d.BodyLocked() {
		t.Fatalf("restore lost original snapshot: %+v", d)
	}
	if !d.BodyLoaded || len(d.QueryRows) != 1 || d.HeaderRows[0].Value != "original" {
		t.Fatal("restore failed to restore rows or retained body")
	}
	if d.Decision(breakpointservice.Execute).Body != nil {
		t.Fatal("unchanged text sent")
	}
	// An original File body forwards unless a file is chosen. A choice still
	// pending when the item is deselected is discarded.
	pending := d.BeginFileChoice()
	s.Select(2)
	await(func() bool { return s.Selected().BodyLoaded })
	if pending() {
		t.Fatal("deselecting did not discard a pending choice")
	}
	r := s.Selected()
	if r.BodyType != breakpointservice.BodyFile || r.Decision(breakpointservice.Execute).Body != nil {
		t.Fatal("original File body sent")
	}
	r.Method, r.Target = "PUT", "/q"
	r.SyncTarget()
	r.BodyFile = &logic.RequestFileValue{Path: "/tmp/body.bin"}
	decision := r.Decision(breakpointservice.Execute)
	if !r.HasChanges() || decision.Method == nil || *decision.Method != "PUT" || decision.Path == nil || *decision.Path != "/q" || decision.Body == nil || decision.Body.FilePath != "/tmp/body.bin" {
		t.Fatal("request line or file not sent", decision)
	}
	r.ClearFile()
	if r.Decision(breakpointservice.Execute).Body != nil {
		t.Fatal("cleared file sent")
	}
	r.Restore()
	if r.Method != "POST" || r.Path != "/p" || r.Target != "/p" || r.HasChanges() {
		t.Fatal("restore lost request line", r.Method, r.Target)
	}
	for _, code := range []int{204, 304} {
		d.Original.StatusCode, d.Original.Body, d.StatusCode = code, breakpointservice.BodyInfo{Availability: "available"}, code
		if !d.BodyLocked() {
			t.Fatal("original bodyless response unlocked")
		}
		d.StatusCode = 200
		if d.BodyLocked() {
			t.Fatal("new body is locked")
		}
		d.Original.Method = "HEAD"
		if !d.BodyLocked() {
			t.Fatal("HEAD body unlocked")
		}
		d.Original.Method = "GET"
	}
}
