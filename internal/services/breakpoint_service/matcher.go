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

func (s *Snapshot) Match(rawURL string) []Rule {
	if s == nil || !s.State.Enabled {
		return nil
	}
	var rules []Rule
	for _, entry := range s.Entries {
		if entry.Rule.Enabled && entry.Compiled.FindStringSubmatch(rawURL) != nil {
			rules = append(rules, entry.Rule)
		}
	}
	return rules
}

func compileRule(r Rule) (*urlpattern.Matcher, error) {
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > 256 || !utf8.ValidString(r.Name) {
		return nil, errors.New("rule name must contain 1–256 UTF-8 bytes")
	}
	if !r.BreakRequest && !r.BreakResponse {
		return nil, errors.New("at least one breakpoint phase is required")
	}
	return urlpattern.Compile(r.URLPattern)
}
