package breakpointservice

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/josexy/flowlens/internal/pkg/ruleset"
	"github.com/josexy/flowlens/internal/pkg/urlpattern"
)

// Snapshot is immutable after publication. Match returns detached rules in
// execution order; the caller retains this selection across both phases.
type Snapshot ruleset.Snapshot[Rule, *urlpattern.Matcher]

func (s *Snapshot) Match(method, rawURL string) []Rule {
	if s == nil || !s.State.Enabled || method == "CONNECT" {
		return nil
	}
	var rules []Rule
	for _, entry := range s.Entries {
		rule := entry.Rule
		if !rule.Enabled || (rule.Method != "ALL" && rule.Method != method) {
			continue
		}
		if entry.Compiled.FindStringSubmatch(rawURL) != nil {
			rules = append(rules, rule)
		}
	}
	return rules
}

func compileRule(r Rule) (*urlpattern.Matcher, error) {
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > 256 || !utf8.ValidString(r.Name) {
		return nil, errors.New("rule name must contain 1–256 UTF-8 bytes")
	}
	switch r.Method {
	case "ALL", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE":
	default:
		return nil, errors.New("unsupported HTTP method")
	}
	if !r.BreakRequest && !r.BreakResponse {
		return nil, errors.New("at least one breakpoint phase is required")
	}
	return urlpattern.Compile(r.URLPattern)
}
