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
	return Rule{Name: "test", Method: "ALL", URLPattern: "https://api.example.com/users/*?token=*", BreakRequest: true, BreakResponse: true}
}

func TestValidationAndPersistedInvalidPatterns(t *testing.T) {
	s, db := testService(t)
	for _, r := range []Rule{
		{Name: " ", Method: "ALL", URLPattern: "*", BreakRequest: true},
		{Name: "name", Method: "ALL", URLPattern: "*"},
		{Name: "name", Method: "ALL", URLPattern: `bad\?`, BreakResponse: true},
		{Name: "name", Method: "", URLPattern: "*", BreakRequest: true},
		{Name: "name", Method: "CONNECT", URLPattern: "*", BreakRequest: true},
		{Name: "name", Method: "CUSTOM", URLPattern: "*", BreakRequest: true},
	} {
		if _, err := s.SaveRule(r, 0); err == nil {
			t.Fatalf("saved invalid rule: %+v", r)
		}
	}
	// A future pattern syntax or method loads unavailable and never matches.
	if _, err := db.Exec(`INSERT INTO breakpoint_rules VALUES('future','future',1,0,'ALL','\?',1,0,1,1),('future-method','future-method',1,1,'QUERY','*',1,0,1,1)`); err != nil {
		t.Fatal(err)
	}
	s = loadService(t, db)
	st := mustGetState(t, s)
	if len(st.Rules) != 2 || st.Rules[0].UnavailableReason == "" || !st.Rules[0].BreakRequest || st.Rules[0].BreakResponse || st.Rules[1].UnavailableReason == "" || st.Rules[1].Method != "QUERY" {
		t.Fatalf("persisted rules: %+v", st.Rules)
	}
	if _, err := s.SetEnabled(true, st.Revision); err != nil {
		t.Fatal(err)
	}
	if len(s.Snapshot().Match("GET", "https://example.com/?")) != 0 || len(s.Snapshot().Match("QUERY", "https://example.com/")) != 0 {
		t.Fatal("unsupported rule executed")
	}
}

func TestOrderedMatches(t *testing.T) {
	s, _ := testService(t)
	st, err := s.SaveRule(testRule(), 0)
	if err != nil {
		t.Fatal(err)
	}
	postRule := testRule()
	postRule.Name, postRule.Method = "post-only", "POST"
	if st, err = s.SaveRule(postRule, st.Revision); err != nil {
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
	if len(s.Snapshot().Match("POST", "https://api.example.com/users/a?token=b")) != 0 {
		t.Fatal("rules matched while breakpoints were off")
	}
	if _, err = s.SetEnabled(true, st.Revision); err != nil {
		t.Fatal(err)
	}
	matches := s.Snapshot().Match("POST", "https://api.example.com/users/a?token=b")
	if len(matches) != 2 || matches[0].ID != b || matches[1].ID != a {
		t.Fatalf("order: %+v", matches)
	}
	getMatches := s.Snapshot().Match("GET", "https://api.example.com/users/a?token=b")
	if len(getMatches) != 1 || getMatches[0].ID != a {
		t.Fatalf("method filter for GET: %+v", getMatches)
	}
	if got := s.Snapshot().Match("CONNECT", "https://api.example.com/users/a?token=b"); len(got) != 0 {
		t.Fatalf("CONNECT matched: %+v", got)
	}
	for _, tt := range []struct {
		method string
		url    string
		count  int
	}{
		{"POST", "HTTPS://API.EXAMPLE.COM/users/A%2Fb?token=X", 2},
		{"GET", "HTTPS://API.EXAMPLE.COM/users/A%2Fb?token=X", 1},
		{"POST", "https://api.example.com/Users/a?token=x", 0},
	} {
		if got := s.Snapshot().Match(tt.method, tt.url); len(got) != tt.count {
			t.Fatalf("match %s %q: %+v", tt.method, tt.url, got)
		}
	}
}
