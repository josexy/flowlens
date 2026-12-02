package ruleset

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/serviceruntime"
)

// testRule has a container, like rewrite actions, so copies must be detached.
type testRule struct {
	Meta
	Tags []string
}

type testSet = Set[testRule, *testRule, *string]

const testSchema = `
CREATE TABLE test_state (id INTEGER PRIMARY KEY CHECK (id = 1), enabled INTEGER NOT NULL, revision INTEGER NOT NULL);
INSERT INTO test_state VALUES(1, 0, 0);
CREATE TABLE test_rules (id TEXT PRIMARY KEY, name TEXT NOT NULL, enabled INTEGER NOT NULL, sort_order INTEGER NOT NULL, url_pattern TEXT NOT NULL, tags TEXT NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);`

func newTestSet(db *sql.DB, changed *serviceruntime.Topic[Changed]) *testSet {
	if changed == nil {
		changed = &serviceruntime.Topic[Changed]{}
	}
	return New[testRule, *testRule](db, Kind[testRule, *string]{
		Name:    "test",
		Columns: []string{"tags"},
		Scan: func(rule *testRule) ([]any, func() error) {
			var tags string
			return []any{&tags}, func() error {
				if json.Unmarshal([]byte(tags), &rule.Tags) != nil {
					return errors.New("invalid tags")
				}
				return nil
			}
		},
		Values: func(rule *testRule) ([]any, error) {
			tags, err := json.Marshal(rule.Tags)
			return []any{string(tags)}, err
		},
		Same: func(a, b testRule) bool {
			return a.Name == b.Name && a.URLPattern == b.URLPattern && slices.Equal(a.Tags, b.Tags)
		},
		Clone: func(rule testRule) testRule { rule.Tags = slices.Clone(rule.Tags); return rule },
		Compile: func(rule testRule) (*string, error) {
			if strings.TrimSpace(rule.Name) == "" {
				return nil, errors.New("name required")
			}
			if rule.URLPattern == "" {
				return nil, errors.New("pattern required")
			}
			return &rule.URLPattern, nil
		},
	}, changed)
}

// loadedSet returns a loaded set on a new database.
func loadedSet(t *testing.T) (*testSet, *sql.DB) {
	t.Helper()
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(testSchema); err != nil {
		t.Fatal(err)
	}
	return reload(t, db), db
}

// reload returns a second, loaded set on db.
func reload(t *testing.T, db *sql.DB) *testSet {
	t.Helper()
	s := newTestSet(db, nil)
	t.Cleanup(func() { s.Shutdown() })
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	return s
}

func mustGetState(t *testing.T, s *testSet) State[testRule] {
	t.Helper()
	state, err := s.GetState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func newRule() testRule {
	return testRule{Name: "test", URLPattern: "https://example.com/*", Tags: []string{"a"}}
}

func TestMutationsPersistPublishAndRollBack(t *testing.T) {
	s, db := loadedSet(t)
	st, err := s.SaveRule(newRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if st.Rules[0].Enabled || st.Rules[0].CreatedAt == 0 || st.Rules[0].ID == "" {
		t.Fatalf("new rules must be stored disabled: %+v", st.Rules[0])
	}
	st, err = s.SetRuleEnabled(st.Rules[0].ID, true, st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	st, err = s.SetEnabled(true, st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	old := s.Current()
	rule := st.Rules[0]
	rule.Name, rule.Tags[0] = "updated", "b"
	if st, err = s.SaveRule(rule, st.Revision); err != nil {
		t.Fatal(err)
	}
	if got := old.State.Rules[0]; got.Name != "test" || got.Tags[0] != "a" || old.Entries[0].Rule.Name != "test" {
		t.Fatal("mutation changed an old snapshot")
	}
	if _, err = s.SetEnabled(false, st.Revision-1); !errors.Is(err, ErrRevisionConflict) || !strings.HasPrefix(err.Error(), "test rules revision conflict") {
		t.Fatal(err)
	}
	if got := mustGetState(t, reload(t, db)); got.Revision != st.Revision || !got.Enabled || got.Rules[0].Name != "updated" || got.Rules[0].Tags[0] != "b" || !got.Rules[0].Enabled {
		t.Fatalf("persistence: %+v", got)
	}
	if _, err = db.Exec(`CREATE TRIGGER fail_rules BEFORE UPDATE ON test_rules BEGIN SELECT RAISE(ABORT,'test'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetRuleEnabled(rule.ID, false, st.Revision); err == nil {
		t.Fatal("expected DB failure")
	}
	if got := mustGetState(t, s); got.Revision != st.Revision || !got.Rules[0].Enabled {
		t.Fatal("failed save published")
	}
	if mustGetState(t, reload(t, db)).Revision != st.Revision {
		t.Fatal("failed save committed revision")
	}
}

func TestConcurrentWritersAndDetachedRules(t *testing.T) {
	s, _ := loadedSet(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for range 8 {
		wg.Go(func() {
			_, err := s.SaveRule(newRule(), 0)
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
	state.Rules[0].Name, state.Rules[0].Tags[0] = "mutated", "mutated"
	if got := mustGetState(t, s).Rules[0]; got.Name == "mutated" || got.Tags[0] == "mutated" || s.Current().Entries[0].Rule.Tags[0] == "mutated" {
		t.Fatal("mutable snapshot exposed")
	}
	for _, ids := range [][]string{{"missing"}, {state.Rules[0].ID, state.Rules[0].ID}} {
		if _, err := s.ReorderRules(ids, 1); err == nil {
			t.Fatalf("invalid order accepted: %v", ids)
		}
	}
	if _, err := s.DeleteRule("missing", 1); err == nil || err.Error() != "test rule no longer exists" {
		t.Fatal(err)
	}
}

func TestMetadataWritesKeepCompiledRulesAndKindColumns(t *testing.T) {
	s, db := loadedSet(t)
	st, err := s.SaveRule(newRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if st, err = s.SaveRule(newRule(), st.Revision); err != nil {
		t.Fatal(err)
	}
	id, otherID := st.Rules[0].ID, st.Rules[1].ID
	before := s.Current()
	// Switch and order writes must not even name the kind's columns.
	if _, err = db.Exec(`CREATE TRIGGER reject_tags_update BEFORE UPDATE OF tags ON test_rules BEGIN SELECT RAISE(ABORT, 'unexpected tags write'); END`); err != nil {
		t.Fatal(err)
	}
	if st, err = s.SetEnabled(true, st.Revision); err != nil {
		t.Fatal(err)
	}
	if st, err = s.SetRuleEnabled(id, true, st.Revision); err != nil {
		t.Fatal(err)
	}
	if st, err = s.ReorderRules([]string{otherID, id}, st.Revision); err != nil {
		t.Fatal(err)
	}
	after := s.Current()
	if after.Entries[1].Compiled != before.Entries[0].Compiled || after.Entries[0].Compiled != before.Entries[1].Compiled {
		t.Fatal("metadata mutation recompiled an unchanged rule")
	}
	if before.Entries[0].Rule.Enabled || !after.Entries[1].Rule.Enabled || after.Entries[1].Rule.ID != id {
		t.Fatal("mutation changed a published snapshot or lost its order")
	}
	if _, err = db.Exec(`DROP TRIGGER reject_tags_update`); err != nil {
		t.Fatal(err)
	}
	// Editing one rule must leave the other rows' columns untouched as well.
	if _, err = db.Exec(`CREATE TRIGGER reject_other_tags_update BEFORE UPDATE OF tags ON test_rules WHEN OLD.id != '` + id + `' BEGIN SELECT RAISE(ABORT, 'unrelated tags write'); END`); err != nil {
		t.Fatal(err)
	}
	edited := st.Rules[1]
	edited.Tags = []string{"edited"}
	if st, err = s.SaveRule(edited, st.Revision); err != nil {
		t.Fatal(err)
	}
	other := reload(t, db)
	loaded := mustGetState(t, other)
	if !loaded.Enabled || loaded.Rules[0].ID != otherID || !loaded.Rules[1].Enabled || !slices.Equal(loaded.Rules[1].Tags, edited.Tags) {
		t.Fatalf("incremental writes did not survive reload: %+v", loaded)
	}
	// Another writer's commit makes this set's revision stale in SQLite.
	if _, err = other.SetEnabled(false, st.Revision); err != nil {
		t.Fatal(err)
	}
	published := s.Current()
	if _, err = s.SetEnabled(false, st.Revision); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("database conflict: %v", err)
	}
	if s.Current() != published {
		t.Fatal("conflict published a snapshot")
	}
}

func TestUnavailableRowsStayUnchanged(t *testing.T) {
	_, db := loadedSet(t)
	// Rows this version cannot decode or compile must survive every edit.
	if _, err := db.Exec(`INSERT INTO test_rules VALUES('future','future',1,0,'*','{"v":99}',1,1), ('broken','broken',0,1,'','[]',1,1)`); err != nil {
		t.Fatal(err)
	}
	s := reload(t, db)
	st := mustGetState(t, s)
	if st.Rules[0].UnavailableReason != "invalid tags" || st.Rules[1].UnavailableReason != "pattern required" || len(s.Current().Entries) != 0 {
		t.Fatalf("unavailable rules: %+v", st.Rules)
	}
	if _, err := s.SetRuleEnabled("broken", true, st.Revision); err == nil || err.Error() != "pattern required" {
		t.Fatalf("unavailable rule enabled: %v", err)
	}
	st, err := s.SaveRule(newRule(), st.Revision)
	if err != nil {
		t.Fatal(err)
	}
	id := st.Rules[2].ID
	if st, err = s.ReorderRules([]string{id, "broken", "future"}, st.Revision); err != nil {
		t.Fatal(err)
	}
	if st, err = s.SetEnabled(true, st.Revision); err != nil {
		t.Fatal(err)
	}
	if entries := s.Current().Entries; len(entries) != 1 || entries[0].Rule.ID != id {
		t.Fatalf("unavailable rule compiled: %+v", entries)
	}
	var tags string
	var enabled bool
	var order int
	if err := db.QueryRow(`SELECT tags,enabled,sort_order FROM test_rules WHERE id='future'`).Scan(&tags, &enabled, &order); err != nil || tags != `{"v":99}` || !enabled || order != 2 {
		t.Fatalf("unavailable row changed or kept its old order: %q %v %d %v", tags, enabled, order, err)
	}
	if _, err := s.DeleteRule("future", st.Revision); err != nil {
		t.Fatal(err)
	}
	if rules := mustGetState(t, reload(t, db)).Rules; len(rules) != 2 || rules[0].ID != id || rules[1].ID != "broken" {
		t.Fatalf("reload: %+v", rules)
	}
}

func waitForDatabaseRead(t *testing.T, db *sql.DB, previous int64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for db.Stats().WaitCount == previous {
		if time.Now().After(deadline) {
			t.Fatal("loader did not request the held database connection")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestStartLoadsOnceWithoutBlockingAndGuardsConsumers(t *testing.T) {
	seed, db := loadedSet(t)
	state, err := seed.SaveRule(newRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if state, err = seed.SetRuleEnabled(state.Rules[0].ID, true, state.Revision); err != nil {
		t.Fatal(err)
	}
	if state, err = seed.SetEnabled(true, state.Revision); err != nil {
		t.Fatal(err)
	}
	s := newTestSet(db, nil)
	t.Cleanup(func() { s.Shutdown() })
	held, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	previousWaits := db.Stats().WaitCount
	started := make(chan struct{})
	go func() { s.Start(t.Context()); close(started) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("Start waited for SQLite")
	}
	for range 8 {
		s.Start(t.Context())
	}
	waitForDatabaseRead(t, db, previousWaits)
	if s.Current() != nil {
		t.Fatal("published an empty snapshot before loading rules")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if _, err := s.GetState(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pending read did not honor caller cancellation: %v", err)
	}
	id := state.Rules[0].ID
	mutations := []func() (State[testRule], error){
		func() (State[testRule], error) { return s.SaveRule(newRule(), state.Revision) },
		func() (State[testRule], error) { return s.DeleteRule(id, state.Revision) },
		func() (State[testRule], error) { return s.SetRuleEnabled(id, false, state.Revision) },
		func() (State[testRule], error) { return s.SetEnabled(false, state.Revision) },
		func() (State[testRule], error) { return s.ReorderRules([]string{id}, state.Revision) },
	}
	for _, mutate := range mutations {
		if _, err := mutate(); err == nil || err.Error() != "test rules are still loading" {
			t.Fatalf("mutation bypassed startup readiness: %v", err)
		}
	}
	if got := db.Stats().WaitCount - previousWaits; got != 1 {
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
	if entries := s.Current().Entries; len(entries) != 1 || *entries[0].Compiled != got.Rules[0].URLPattern {
		t.Fatalf("published state without its compiled rule: %+v", entries)
	}
	// Neither repeated starts nor a canceled caller may start another load.
	if _, err := db.Exec(`UPDATE test_state SET revision=999 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if err := s.Load(); err != nil || mustGetState(t, s).Revision != state.Revision {
		t.Fatalf("initial load was not coalesced: %v", err)
	}
}

func TestLoadFailureDoesNotPublishPartialRules(t *testing.T) {
	seed, db := loadedSet(t)
	state, err := seed.SaveRule(newRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	// The first rule decodes; reading the second fails at Scan.
	if _, err = db.Exec(`INSERT INTO test_rules SELECT 'broken',name,enabled,1,url_pattern,tags,'invalid timestamp',updated_at FROM test_rules WHERE id=?`, state.Rules[0].ID); err != nil {
		t.Fatal(err)
	}
	s := newTestSet(db, nil)
	t.Cleanup(func() { s.Shutdown() })
	s.Start(t.Context())
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	_, loadErr := s.GetState(ctx)
	if loadErr == nil || !strings.HasPrefix(loadErr.Error(), "load test rules: ") || !strings.Contains(loadErr.Error(), "invalid timestamp") {
		t.Fatalf("read hid the load failure: %v", loadErr)
	}
	if s.Current() != nil {
		t.Fatal("failed load published a partial snapshot")
	}
	if _, err := s.SetEnabled(true, state.Revision); err != loadErr {
		t.Fatalf("mutation did not preserve the load failure: %v", err)
	}
	var revision int64
	if err := db.QueryRow(`SELECT revision FROM test_state WHERE id=1`).Scan(&revision); err != nil || revision != state.Revision {
		t.Fatalf("failed load changed persisted rules: %d, %v", revision, err)
	}
}

func TestShutdownCancelsAndJoinsDatabaseRead(t *testing.T) {
	_, db := loadedSet(t)
	held, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	s := newTestSet(db, nil)
	previousWaits := db.Stats().WaitCount
	s.Start(t.Context())
	waitForDatabaseRead(t, db, previousWaits)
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
		t.Fatalf("closed set remained available: %v", err)
	}
	if _, err := s.SaveRule(newRule(), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("closed set accepted a mutation: %v", err)
	}
	if s.Current() != nil {
		t.Fatal("canceled load published a snapshot")
	}
	if err := s.Shutdown(); err != nil {
		t.Fatalf("repeated shutdown failed: %v", err)
	}
}

func TestShutdownBeforeStartDoesNotAccessDatabase(t *testing.T) {
	s := newTestSet(nil, nil)
	if err := s.Shutdown(); err != nil {
		t.Fatal(err)
	}
	s.Start(t.Context())
	if err := s.WaitReady(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatalf("shut down set restarted its loader: %v", err)
	}
}

func TestShutdownWaitsForMutationNotification(t *testing.T) {
	_, db := loadedSet(t)
	var changed serviceruntime.Topic[Changed]
	s := newTestSet(db, &changed)
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	changed.Subscribe(func(Changed) { close(entered); <-release })
	mutationDone := make(chan error, 1)
	go func() { _, err := s.SaveRule(newRule(), 0); mutationDone <- err }()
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
	changed.Subscribe(func(Changed) { notified++ })
	if _, err := s.SaveRule(newRule(), 0); err == nil && notified != 0 {
		t.Fatal("a change after shutdown was published")
	}
}
