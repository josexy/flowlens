package breakpointservice

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/josexy/flowlens/internal/pkg/urlpattern"
)

type compiledRule struct {
	rule    Rule
	matcher *urlpattern.Matcher
}

// Snapshot is immutable after publication. Match returns detached rules in
// execution order; the caller retains this selection across both phases.
type Snapshot struct {
	state State
	rules []compiledRule
}

func cloneState(s State) State {
	s.Rules = slices.Clone(s.Rules)
	return s
}

func (s *Snapshot) Match(rawURL string) []Rule {
	if s == nil || !s.state.Enabled {
		return nil
	}
	var rules []Rule
	for _, c := range s.rules {
		if c.rule.Enabled && c.matcher.FindStringSubmatch(rawURL) != nil {
			rules = append(rules, c.rule)
		}
	}
	return rules
}

func compileRule(r Rule) (compiledRule, error) {
	c := compiledRule{rule: r}
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > 256 || !utf8.ValidString(r.Name) {
		return c, errors.New("rule name must contain 1–256 UTF-8 bytes")
	}
	if !r.BreakRequest && !r.BreakResponse {
		return c, errors.New("at least one breakpoint phase is required")
	}
	var err error
	c.matcher, err = urlpattern.Compile(r.URLPattern)
	return c, err
}
