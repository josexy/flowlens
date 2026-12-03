package breakpointservice

import (
	"database/sql"
	"path/filepath"
	"slices"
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

func TestEditableMethodsAndStatusCodes(t *testing.T) {
	if slices.Contains(EditableMethods, "HEAD") || slices.Contains(EditableMethods, "CONNECT") {
		t.Fatal("HEAD or CONNECT offered", EditableMethods)
	}
	for _, tt := range []struct {
		from, to string
		change   bool
	}{
		{"GET", "HEAD", true}, {"HEAD", "GET", true}, {"HEAD", "HEAD", false}, {"GET", "POST", false}, {"PROPFIND", "PROPFIND", false},
	} {
		if IsHEADChange(tt.from, tt.to) != tt.change {
			t.Errorf("IsHEADChange(%s, %s)", tt.from, tt.to)
		}
	}
	if len(EditableStatusCodes) != 58 || !slices.IsSorted(EditableStatusCodes) {
		t.Fatal("status codes", len(EditableStatusCodes))
	}
	for _, tt := range []struct {
		code  int
		valid bool
	}{
		{100, false}, {103, false}, {199, false}, {200, true}, {209, false}, {226, true}, {304, true}, {306, false}, {418, true}, {451, true}, {509, false}, {511, true}, {599, false}, {600, false},
	} {
		if IsEditableStatus(tt.code) != tt.valid {
			t.Errorf("IsEditableStatus(%d)", tt.code)
		}
	}
}

func TestQueryParseAndFormat(t *testing.T) {
	original := ParseQuery("keep=%2f&bare&&q=old&dup=1&dup=1&bad=%zz&sp=a+b")
	if len(original) != 8 || original[1] != (QueryParam{RowID: 2, Key: "bare", RawSegment: "bare"}) || original[2].RawSegment != "" || original[6].Value != "%zz" || original[7].Value != "a b" {
		t.Fatal(original)
	}
	if ParseQuery("") != nil {
		t.Fatal("empty query has rows")
	}
	format := func(edited []QueryParam) string {
		t.Helper()
		raw, err := FormatQuery(original, edited)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	// Untouched rows, duplicates, bare flags, and empty segments keep raw text.
	if got := format(original); got != "keep=%2f&bare&&q=old&dup=1&dup=1&bad=%zz&sp=a+b" {
		t.Fatal(got)
	}
	edited := slices.Clone(original)
	edited[3].Value = "a b&c"
	edited[1].HasEquals = true
	if got := format(edited); got != "keep=%2f&bare=&&q=a+b%26c&dup=1&dup=1&bad=%zz&sp=a+b" {
		t.Fatal(got)
	}
	for _, tt := range []struct {
		name string
		row  QueryParam
		want string
	}{
		{"typed escape", QueryParam{Key: "q", Value: "a b", RawSegment: "q=a%20b", HasEquals: true}, "q=a%20b"},
		{"typed plus", QueryParam{Key: "q", Value: "a b", RawSegment: "q=a+b", HasEquals: true}, "q=a+b"},
		{"typed slash", QueryParam{Key: "path", Value: "/x/y", RawSegment: "path=/x/y", HasEquals: true}, "path=/x/y"},
		{"typed bare flag", QueryParam{Key: "flag", RawSegment: "flag"}, "flag"},
		{"typed empty segment", QueryParam{}, ""},
		{"typed empty value", QueryParam{Key: "e", RawSegment: "e=", HasEquals: true}, "e="},
		{"space re-encoded", QueryParam{Key: "q", Value: "a b", RawSegment: "q=a b", HasEquals: true}, "q=a+b"},
		{"hash re-encoded", QueryParam{Key: "q", Value: "a#b", RawSegment: "q=a#b", HasEquals: true}, "q=a%23b"},
		{"bad escape re-encoded", QueryParam{Key: "q", Value: "%zz", RawSegment: "q=%zz", HasEquals: true}, "q=%25zz"},
		{"non-ASCII re-encoded", QueryParam{Key: "q", Value: "é", RawSegment: "q=é", HasEquals: true}, "q=%C3%A9"},
		{"stale segment re-encoded", QueryParam{Key: "q", Value: "new value", RawSegment: "q=old", HasEquals: true}, "q=new+value"},
		{"blank row", QueryParam{HasEquals: true}, "="},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.row.RowID = 100
			if got := format([]QueryParam{tt.row}); got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
		})
	}
	// A blank added row is left out by the caller; the original stays exact.
	if got := format(slices.Clone(original)); got != "keep=%2f&bare&&q=old&dup=1&dup=1&bad=%zz&sp=a+b" {
		t.Fatal(got)
	}
	for _, rows := range [][]QueryParam{{{RowID: 0, Key: "a"}}, {{RowID: 1, Key: "keep"}, {RowID: 1, Key: "keep"}}} {
		if _, err := FormatQuery(original, rows); err == nil {
			t.Fatal("invalid row IDs accepted", rows)
		}
	}
}
