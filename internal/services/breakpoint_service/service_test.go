package breakpointservice

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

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
