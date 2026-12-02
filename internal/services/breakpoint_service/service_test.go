package breakpointservice

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/database"
)

func testService(t *testing.T) *BreakpointService {
	t.Helper()
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := New(db)
	if err = s.Load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Shutdown() })
	return s
}
func mustGetState(t *testing.T, s *BreakpointService) State {
	t.Helper()
	state, err := s.GetState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state
}
func testRule() Rule {
	return Rule{Name: "test", URLPattern: "https://api.example.com/users/*?token=*", BreakRequest: true, BreakResponse: true}
}

func TestValidationAndUnsupportedRulePreservation(t *testing.T) {
	s := testService(t)
	for _, r := range []Rule{
		{Name: " ", URLPattern: "*", BreakRequest: true},
		{Name: "name", URLPattern: "*"},
		{Name: "name", URLPattern: `bad\?`, BreakResponse: true},
	} {
		if _, err := s.SaveRule(r, 0); err == nil {
			t.Fatalf("saved invalid rule: %+v", r)
		}
	}
	// A future pattern syntax must survive edits, master toggles and reorders.
	if _, err := s.db.Exec(`INSERT INTO breakpoint_rules VALUES('future','future',1,0,'\?',1,0,1,1)`); err != nil {
		t.Fatal(err)
	}
	s = New(s.db)
	t.Cleanup(func() { s.Shutdown() })
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	if mustGetState(t, s).Rules[0].UnavailableReason == "" {
		t.Fatal("unsupported rule available")
	}
	if _, err := s.SetRuleEnabled("future", true, 0); err == nil {
		t.Fatal("unsupported rule enabled")
	}
	st, err := s.SaveRule(testRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	id := st.Rules[1].ID
	st, err = s.ReorderRules([]string{id, "future"}, st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	st, err = s.SetEnabled(true, st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Snapshot().Match("https://api.example.com/users/a?token=b")) != 0 {
		t.Fatal("disabled or unsupported rule executed")
	}
	var pattern string
	var enabled bool
	if err := s.db.QueryRow(`SELECT url_pattern,enabled FROM breakpoint_rules WHERE id='future'`).Scan(&pattern, &enabled); err != nil || pattern != `\?` || !enabled {
		t.Fatalf("unsupported row changed: %q %v %v", pattern, enabled, err)
	}
	if _, err := s.DeleteRule("future", st.Revision); err != nil {
		t.Fatal(err)
	}
}

func TestOrderedMatchesReuseCompiledPatternsAndDatabaseRevision(t *testing.T) {
	s := testService(t)
	st, err := s.SaveRule(testRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	st, err = s.SaveRule(testRule(), st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	a, b := st.Rules[0].ID, st.Rules[1].ID
	before := s.Snapshot()
	if _, err := s.db.Exec(`CREATE TRIGGER reject_pattern_update BEFORE UPDATE OF url_pattern ON breakpoint_rules BEGIN SELECT RAISE(ABORT,'unexpected pattern update'); END`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{a, b} {
		st, err = s.SetRuleEnabled(id, true, st.Revision)
		if err != nil {
			t.Fatal(err)
		}
	}
	st, err = s.ReorderRules([]string{b, a}, st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	st, err = s.SetEnabled(true, st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	after := s.Snapshot()
	if before.rules[0].matcher != after.rules[1].matcher || before.rules[0].rule.Enabled {
		t.Fatal("matcher recompiled or snapshot changed")
	}
	matches := after.Match("https://api.example.com/users/a?token=b")
	if len(matches) != 2 || matches[0].ID != b || matches[1].ID != a {
		t.Fatalf("order: %+v", matches)
	}
	for _, tt := range []struct {
		url   string
		count int
	}{
		{"HTTPS://API.EXAMPLE.COM/users/A%2Fb?token=X", 2},
		{"https://api.example.com/Users/a?token=x", 0},
	} {
		if got := after.Match(tt.url); len(got) != tt.count {
			t.Fatalf("match %q: %+v", tt.url, got)
		}
	}
	for _, ids := range [][]string{{a}, {a, a}, {b, "missing"}} {
		if _, err := s.ReorderRules(ids, st.Revision); err == nil {
			t.Fatal("invalid reorder accepted")
		}
	}
	other := New(s.db)
	t.Cleanup(func() { other.Shutdown() })
	if err := other.Load(); err != nil {
		t.Fatal(err)
	}
	if _, err := other.SetEnabled(false, st.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetEnabled(false, st.Revision); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("database conflict: %v", err)
	}
	if s.Snapshot() != after {
		t.Fatal("conflict published snapshot")
	}
}
func TestSnapshotsRevisionPersistenceAndRollback(t *testing.T) {
	s := testService(t)
	st, err := s.SaveRule(testRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if st.Rules[0].Enabled {
		t.Fatal("new rules must be disabled")
	}
	st, err = s.SetRuleEnabled(st.Rules[0].ID, true, st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	st, err = s.SetEnabled(true, st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	old := s.Snapshot()
	matches := old.Match("https://api.example.com/users/a?token=b")
	if len(matches) != 1 {
		t.Fatal(matches)
	}
	rule := st.Rules[0]
	rule.Name = "updated"
	st, err = s.SaveRule(rule, st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if matches[0].Name != "test" || old.Match("https://api.example.com/users/a?token=b")[0].Name != "test" {
		t.Fatal("mutation changed old snapshot")
	}
	if _, err = s.SetEnabled(false, st.Revision-1); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
	reloaded := New(s.db)
	if err = reloaded.Load(); err != nil {
		t.Fatal(err)
	}
	if mustGetState(t, reloaded).Revision != st.Revision {
		t.Fatal("persistence")
	}
	_, err = s.db.Exec(`CREATE TRIGGER fail_breakpoint BEFORE UPDATE ON breakpoint_rules BEGIN SELECT RAISE(ABORT,'test'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetRuleEnabled(rule.ID, false, st.Revision); err == nil {
		t.Fatal("expected DB failure")
	}
	if mustGetState(t, s).Revision != st.Revision || !mustGetState(t, s).Rules[0].Enabled {
		t.Fatal("failed save published")
	}
	reloaded = New(s.db)
	if err = reloaded.Load(); err != nil {
		t.Fatal(err)
	}
	if mustGetState(t, reloaded).Revision != st.Revision {
		t.Fatal("failed save committed revision")
	}
}
func TestConcurrentWritersAndDetachedRules(t *testing.T) {
	s := testService(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for range 8 {
		wg.Go(func() {
			_, err := s.SaveRule(testRule(), 0)
			if err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			} else if !errors.Is(err, ErrRevisionConflict) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if success != 1 {
		t.Fatal(success)
	}
	state := mustGetState(t, s)
	state.Rules[0].Name = "mutated"
	if mustGetState(t, s).Rules[0].Name == "mutated" {
		t.Fatal("mutable snapshot exposed")
	}
	if _, err := s.ReorderRules([]string{"missing"}, 1); err == nil {
		t.Fatal("invalid order accepted")
	}
}

func waitForRuleDatabaseRead(t *testing.T, db *sql.DB, previous int64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for db.Stats().WaitCount == previous {
		if time.Now().After(deadline) {
			t.Fatal("loader did not request the held database connection")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestStartupLoadsOnceWithoutBlockingAndGuardsConsumers(t *testing.T) {
	seed := testService(t)
	state, err := seed.SaveRule(testRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	state, err = seed.SetRuleEnabled(state.Rules[0].ID, true, state.Revision)
	if err != nil {
		t.Fatal(err)
	}
	state, err = seed.SetEnabled(true, state.Revision)
	if err != nil {
		t.Fatal(err)
	}
	s := New(seed.db)
	t.Cleanup(func() { s.Shutdown() })
	held, err := seed.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	previousWaits := seed.db.Stats().WaitCount
	startup := make(chan error, 1)
	go func() { startup <- s.ServiceStartup(t.Context()) }()
	select {
	case err := <-startup:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("service startup waited for SQLite")
	}
	for range 8 {
		if err := s.ServiceStartup(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	waitForRuleDatabaseRead(t, seed.db, previousWaits)
	if s.Snapshot() != nil {
		t.Fatal("published an empty snapshot before loading rules")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if _, err := s.GetState(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pending read did not honor caller cancellation: %v", err)
	}
	mutations := []func() (State, error){
		func() (State, error) { return s.SaveRule(testRule(), state.Revision) },
		func() (State, error) { return s.DeleteRule(state.Rules[0].ID, state.Revision) },
		func() (State, error) { return s.SetRuleEnabled(state.Rules[0].ID, false, state.Revision) },
		func() (State, error) { return s.SetEnabled(false, state.Revision) },
		func() (State, error) { return s.ReorderRules([]string{state.Rules[0].ID}, state.Revision) },
	}
	for _, mutate := range mutations {
		if _, err := mutate(); err == nil || !strings.Contains(err.Error(), "still loading") {
			t.Fatalf("mutation bypassed startup readiness: %v", err)
		}
	}
	if got := seed.db.Stats().WaitCount - previousWaits; got != 1 {
		t.Fatalf("startup launched %d database readers, want one", got)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancelReady := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancelReady()
	got, err := s.GetState(ctx)
	if err != nil || got.Revision != state.Revision || !got.Enabled || len(got.Rules) != 1 || !got.Rules[0].Enabled {
		t.Fatalf("initial state did not preserve saved rules: %+v, %v", got, err)
	}
	if matches := s.Snapshot().Match("https://api.example.com/users/a?token=b"); len(matches) != 1 {
		t.Fatalf("published state without its compiled matcher: %v", matches)
	}
	// Neither repeat startup nor a canceled API caller may start another load.
	if _, err := seed.db.Exec(`UPDATE breakpoint_state SET revision=999 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if err := s.Load(); err != nil || mustGetState(t, s).Revision != state.Revision {
		t.Fatalf("initial load was not coalesced: %v", err)
	}
}

func TestStartupFailureDoesNotPublishPartialRules(t *testing.T) {
	seed := testService(t)
	state, err := seed.SaveRule(testRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	// The first rule decodes successfully; reading the second fails at Scan.
	_, err = seed.db.Exec(`INSERT INTO breakpoint_rules SELECT 'broken',name,enabled,1,url_pattern,break_request,break_response,'invalid timestamp',updated_at FROM breakpoint_rules WHERE id=?`, state.Rules[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	s := New(seed.db)
	t.Cleanup(func() { s.Shutdown() })
	if err := s.ServiceStartup(t.Context()); err != nil {
		t.Fatalf("load failure terminated application startup: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	_, loadErr := s.GetState(ctx)
	if loadErr == nil || !strings.Contains(loadErr.Error(), "invalid timestamp") {
		t.Fatalf("read hid the load failure: %v", loadErr)
	}
	if s.Snapshot() != nil {
		t.Fatal("failed load published a partial snapshot")
	}
	if _, err := s.SetEnabled(true, state.Revision); err != loadErr {
		t.Fatalf("mutation did not preserve the load failure: %v", err)
	}
	var revision int64
	if err := seed.db.QueryRow(`SELECT revision FROM breakpoint_state WHERE id=1`).Scan(&revision); err != nil || revision != state.Revision {
		t.Fatalf("failed load changed persisted rules: %d, %v", revision, err)
	}
}

func TestStartupShutdownCancelsAndJoinsDatabaseRead(t *testing.T) {
	seed := testService(t)
	held, err := seed.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	s := New(seed.db)
	t.Cleanup(func() { s.Shutdown() })
	previousWaits := seed.db.Stats().WaitCount
	if err := s.ServiceStartup(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitForRuleDatabaseRead(t, seed.db, previousWaits)
	done := make(chan error, 1)
	go func() { done <- s.Shutdown() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not cancel the pending database read")
	}
	select {
	case <-s.loadDone:
	default:
		t.Fatal("shutdown returned before the loader exited")
	}
	if _, err := s.GetState(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatalf("closed service remained available: %v", err)
	}
	if _, err := s.SaveRule(testRule(), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("closed service accepted a mutation: %v", err)
	}
	if s.Snapshot() != nil {
		t.Fatal("canceled load published a snapshot")
	}
	if err := s.Shutdown(); err != nil {
		t.Fatalf("repeated shutdown failed: %v", err)
	}
}

func TestShutdownBeforeStartupDoesNotAccessDatabase(t *testing.T) {
	s := New(nil)
	if err := s.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if err := s.ServiceStartup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitReady(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown service restarted its loader: %v", err)
	}
}

func TestShutdownWaitsForMutationNotification(t *testing.T) {
	s := testService(t)
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	s.Events.Changed.Subscribe(func(Changed) { close(entered); <-release })
	mutationDone := make(chan error, 1)
	go func() { _, err := s.SaveRule(testRule(), 0); mutationDone <- err }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("mutation did not reach its notification")
	}
	shutdownDone := make(chan error, 1)
	go func() { shutdownDone <- s.Shutdown() }()
	<-s.loadCtx.Done()
	select {
	case err := <-shutdownDone:
		t.Fatalf("shutdown returned before mutation notification completed: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	close(release)
	for _, done := range []<-chan error{mutationDone, shutdownDone} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("mutation/shutdown did not finish")
		}
	}
	notified := 0
	s.Events.Changed.Subscribe(func(Changed) { notified++ })
	if _, err := s.SaveRule(testRule(), 0); err == nil && notified != 0 {
		t.Fatal("a change after shutdown was published")
	}
}
