package rewriteservice

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/database"
)

func testService(t *testing.T) (*RewriteService, *sql.DB) {
	t.Helper()
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return loadService(t, db), db
}

func loadService(t *testing.T, db *sql.DB) *RewriteService {
	t.Helper()
	s := New(db)
	t.Cleanup(func() { s.Shutdown() })
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	return s
}
func mustGetState(t *testing.T, s *RewriteService) State {
	t.Helper()
	state, err := s.GetState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state
}
func testRule() Rule {
	return Rule{Name: "test", Method: "ALL", URLPattern: "https://api.example.com/users/*?token=*", Action: Action{Version: 1, Type: ActionRedirect, TargetURL: "https://test.example.com/accounts/${1}?token=${2}", HostPolicy: "target", Body: BodyAction{Mode: "none"}}}
}
func TestPatternAndTarget(t *testing.T) {
	s, _ := testService(t)
	rule := testRule()
	for _, tt := range []struct {
		url, method, target string
		match               bool
	}{
		{"HTTPS://API.EXAMPLE.COM/users/a%2Fb?token=x%2By", "POST", "https://test.example.com/accounts/a%2Fb?token=x%2By", true},
		{"https://api.example.com/Users/a?token=x", "GET", "", false},
		{"https://api.example.com/users/a?Token=x", "GET", "", false},
		{"https://api.example.com/users/a?token=x", "CONNECT", "", false},
	} {
		p, err := s.Preview(rule, tt.method, tt.url)
		if err != nil || p.Matched != tt.match || p.TargetURL != tt.target {
			t.Fatalf("%+v: %+v %v", tt, p, err)
		}
	}
	rule.URLPattern = `https://api.example.com/\*?q=*`
	rule.Action.TargetURL = "https://test.example.com/$${literal}/${1}"
	p, err := s.Preview(rule, "GET", "https://api.example.com/*?q=Ab%20Cd")
	if err != nil || !p.Matched || p.TargetURL != "https://test.example.com/${literal}/Ab%20Cd" {
		t.Fatalf("escaped pattern %+v %v", p, err)
	}
	rule.Method = "POST"
	p, err = s.Preview(rule, "GET", "https://api.example.com/*?q=x")
	if err != nil || p.Matched {
		t.Fatal(p, err)
	}
}

func TestUnknownVersionPreserved(t *testing.T) {
	_, db := testService(t)
	raw := `{"version":99,"future":{"keep":true}}`
	_, err := db.Exec(`INSERT INTO rewrite_rules VALUES('future','future',1,0,'ALL','*',?,1,1)`, raw)
	if err != nil {
		t.Fatal(err)
	}
	s := loadService(t, db)
	if mustGetState(t, s).Rules[0].UnavailableReason == "" {
		t.Fatal("unknown config available")
	}
	if _, err = s.SetEnabled(true, 0); err != nil {
		t.Fatal(err)
	}
	if len(s.Snapshot().Match("GET", "https://example.com")) != 0 {
		t.Fatal("unknown config executed")
	}
	var got string
	if err = db.QueryRow(`SELECT action_json FROM rewrite_rules WHERE id='future'`).Scan(&got); err != nil || got != raw {
		t.Fatal(got, err)
	}
}

func TestRemovedActionsRejectedAndPersistedRulesUnavailable(t *testing.T) {
	for _, action := range []string{"dropRequest", "dropResponse"} {
		t.Run(action, func(t *testing.T) {
			s, db := testService(t)
			rule := testRule()
			rule.Action.Type = action
			if _, err := s.SaveRule(rule, 0); err == nil || !strings.Contains(err.Error(), "unsupported rewrite action") {
				t.Fatalf("removed action saved: %v", err)
			}
			if _, err := s.Preview(rule, "GET", "https://api.example.com/users/a?token=b"); err == nil {
				t.Fatal("removed action previewed")
			}
			if state := mustGetState(t, s); state.Revision != 0 || len(state.Rules) != 0 {
				t.Fatalf("rejected action changed state: %+v", state)
			}

			raw := `{"version":1,"type":"` + action + `","body":{"mode":"none"}}`
			if _, err := db.Exec(`INSERT INTO rewrite_rules VALUES('removed','removed',1,0,'ALL','*',?,1,1)`, raw); err != nil {
				t.Fatal(err)
			}
			s = loadService(t, db)
			if got := mustGetState(t, s).Rules[0].UnavailableReason; got != "unsupported rewrite action" {
				t.Fatalf("removed action available: %q", got)
			}
			if _, err := s.SetRuleEnabled("removed", true, 0); err == nil {
				t.Fatal("removed action enabled")
			}
			state, err := s.SetEnabled(true, 0)
			if err != nil {
				t.Fatal(err)
			}
			state, err = s.SaveRule(testRule(), state.Revision)
			if err != nil {
				t.Fatal(err)
			}
			state, err = s.SetRuleEnabled(state.Rules[1].ID, true, state.Revision)
			if err != nil {
				t.Fatal(err)
			}
			matches := s.Snapshot().Match("GET", "https://api.example.com/users/a?token=b")
			if len(matches) != 1 || matches[0].Rule.Action.Type != ActionRedirect {
				t.Fatalf("unsupported action executed or valid rule lost: %+v", matches)
			}
			var persisted string
			if err := db.QueryRow(`SELECT action_json FROM rewrite_rules WHERE id='removed'`).Scan(&persisted); err != nil || persisted != raw {
				t.Fatalf("unsupported configuration changed: %q, %v", persisted, err)
			}
			if _, err := s.DeleteRule("removed", state.Revision); err != nil {
				t.Fatal(err)
			}
			s = loadService(t, db)
			if rules := mustGetState(t, s).Rules; len(rules) != 1 || rules[0].Action.Type != ActionRedirect {
				t.Fatalf("unsupported rule deletion failed: %+v", rules)
			}
		})
	}
}
func TestHeaderValidationAndBodyReplacement(t *testing.T) {
	s, _ := testService(t)
	rule := testRule()
	rule.Action.Type = ActionRequest
	rule.Action.Headers = []FieldOperation{{"add", "Content-Length", "4"}}
	if _, err := s.SaveRule(rule, 0); err == nil {
		t.Fatal("managed header accepted")
	}
	rule.Action.Headers = nil
	rule.Action.Body = BodyAction{Mode: "regex", Pattern: `(foo)(\d+)`, Replacement: `${2}:$1:$$`}
	c, err := compileRule(rule)
	if err != nil {
		t.Fatal(err)
	}
	m := Match{Rule: rule, body: c.body}
	got, changed, err := m.ReplaceBody(context.Background(), "foo42 foo99")
	if err != nil || !changed || got != "42:foo:$ 99:foo:$" {
		t.Fatal(got, changed, err)
	}
	got, changed, err = m.ReplaceBody(context.Background(), "bar")
	if err != nil || changed || got != "bar" {
		t.Fatal(got, changed, err)
	}
	m.Rule.Action.Body.Replacement = strings.Repeat("a", MaxBodyBytes)
	if _, _, err = m.ReplaceBody(context.Background(), "foo1foo2"); err == nil {
		t.Fatal("oversized expansion accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err = m.ReplaceBody(ctx, "foo1"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestActualURLComponentCaseAndDynamicTargets(t *testing.T) {
	s, _ := testService(t)
	r := testRule()
	r.URLPattern = "https://*FOO*"
	r.Action.Type = ActionRequest
	p, err := s.Preview(r, "GET", "https://example.com/foo")
	if err != nil || p.Matched {
		t.Fatal(p, err)
	}
	r.URLPattern = "*EXAMPLE.com/Path"
	p, err = s.Preview(r, "GET", "https://example.COM/Path")
	if err != nil || !p.Matched {
		t.Fatal(p, err)
	}
	r = testRule()
	r.URLPattern = "*://example.com:*/*"
	r.Action.TargetURL = "${1}://next.example.com:${2}/${3}"
	p, err = s.Preview(r, "GET", "https://example.com:8443/Path")
	if err != nil || p.TargetURL != "https://next.example.com:8443/Path" {
		t.Fatal(p, err)
	}
}
func TestReplacementMatchesGoSyntax(t *testing.T) {
	r := testRule()
	r.Action.Type = ActionRequest
	for _, pattern := range []string{`(?P<word>foo)(\d*)`, `\Boo`, ``, `.`, `(?s).*`} {
		for _, replacement := range []string{`${!$0$0}`, `${word}:$2:$$`, `${}`, `$`, `${1x}`, `${!$1}$1`} {
			r.Action.Body = BodyAction{Mode: "regex", Pattern: pattern, Replacement: replacement}
			c, err := compileRule(r)
			if err != nil {
				t.Fatal(err)
			}
			input := "foo42 foo"
			got, _, err := (Match{Rule: r, body: c.body}).ReplaceBody(context.Background(), input)
			want := c.body.ReplaceAllString(input, replacement)
			if err != nil || got != want {
				t.Fatalf("%q / %q = %q want %q: %v", pattern, replacement, got, want, err)
			}
		}
	}
}

func TestTargetTemplateRejectsInvalidStaticStructure(t *testing.T) {
	s, _ := testService(t)
	r := testRule()
	for _, target := range []string{"relative/${1}", "https://user:pass@example.com/${1}", "https://example.com:99999/${1}", "https://example.com/${1}#fragment", "relative/$${1}"} {
		r.Action.TargetURL = target
		if _, err := s.SaveRule(r, 0); err == nil {
			t.Fatalf("saved invalid target %q", target)
		}
	}
	r.Action.TargetURL = "HTTPS://example.com/${1}"
	if _, err := s.SaveRule(r, 0); err != nil {
		t.Fatal(err)
	}
}

func TestTargetTemplateDynamicComponents(t *testing.T) {
	s, _ := testService(t)
	r := testRule()
	r.URLPattern = "https://example.com/*"
	for _, tt := range []struct{ target, capture, want string }{{"https://next.example.com:80${1}/", "80", "https://next.example.com:8080/"}, {"https://[${1}]/", "::1", "https://[::1]/"}} {
		r.Action.TargetURL = tt.target
		p, err := s.Preview(r, "GET", "https://example.com/"+tt.capture)
		if err != nil || p.TargetURL != tt.want {
			t.Fatal(p, err)
		}
	}
}

func TestBodyScanChecksExpiredDeadline(t *testing.T) {
	r := testRule()
	r.Action.Type = ActionRequest
	r.Action.Body = BodyAction{Mode: "regex", Pattern: "a.*b"}
	c, err := compileRule(r)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	_, _, err = (Match{Rule: r, body: c.body}).ReplaceBody(ctx, strings.Repeat("a", MaxBodyBytes))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
