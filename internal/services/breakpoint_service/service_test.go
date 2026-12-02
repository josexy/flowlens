package breakpointservice

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/josexy/flowlens/internal/pkg/database"
)

func testService(t *testing.T) (*BreakpointService, *sql.DB) {
	t.Helper()
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return loadService(t, db), db
}

func loadService(t *testing.T, db *sql.DB) *BreakpointService {
	t.Helper()
	s := New(db)
	t.Cleanup(func() { s.Shutdown() })
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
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

func TestValidationAndPersistedInvalidPatterns(t *testing.T) {
	s, db := testService(t)
	for _, r := range []Rule{
		{Name: " ", URLPattern: "*", BreakRequest: true},
		{Name: "name", URLPattern: "*"},
		{Name: "name", URLPattern: `bad\?`, BreakResponse: true},
	} {
		if _, err := s.SaveRule(r, 0); err == nil {
			t.Fatalf("saved invalid rule: %+v", r)
		}
	}
	// A future pattern syntax loads unavailable and never matches.
	if _, err := db.Exec(`INSERT INTO breakpoint_rules VALUES('future','future',1,0,'\?',1,0,1,1)`); err != nil {
		t.Fatal(err)
	}
	s = loadService(t, db)
	st := mustGetState(t, s)
	if st.Rules[0].UnavailableReason == "" || !st.Rules[0].BreakRequest || st.Rules[0].BreakResponse {
		t.Fatalf("persisted rule: %+v", st.Rules[0])
	}
	if _, err := s.SetEnabled(true, st.Revision); err != nil {
		t.Fatal(err)
	}
	if len(s.Snapshot().Match("https://example.com/?")) != 0 {
		t.Fatal("unsupported rule executed")
	}
}

func TestOrderedMatches(t *testing.T) {
	s, _ := testService(t)
	st, err := s.SaveRule(testRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if st, err = s.SaveRule(testRule(), st.Revision); err != nil {
		t.Fatal(err)
	}
	a, b := st.Rules[0].ID, st.Rules[1].ID
	for _, id := range []string{a, b} {
		if st, err = s.SetRuleEnabled(id, true, st.Revision); err != nil {
			t.Fatal(err)
		}
	}
	if st, err = s.ReorderRules([]string{b, a}, st.Revision); err != nil {
		t.Fatal(err)
	}
	if len(s.Snapshot().Match("https://api.example.com/users/a?token=b")) != 0 {
		t.Fatal("rules matched while breakpoints were off")
	}
	if _, err = s.SetEnabled(true, st.Revision); err != nil {
		t.Fatal(err)
	}
	matches := s.Snapshot().Match("https://api.example.com/users/a?token=b")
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
		if got := s.Snapshot().Match(tt.url); len(got) != tt.count {
			t.Fatalf("match %q: %+v", tt.url, got)
		}
	}
}
