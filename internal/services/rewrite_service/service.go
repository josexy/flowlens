package rewriteservice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/josexy/flowlens/internal/pkg/ruleset"
	"github.com/josexy/flowlens/internal/serviceruntime"
)

// Events are the values the rewrite service publishes. Subscribers must not
// block.
type Events struct {
	// Changed tells that a mutation committed a new revision of the rules.
	Changed serviceruntime.Topic[Changed]
}

// RewriteService owns the rewrite rules. The embedded set loads them, guards
// readiness, and persists revisioned mutations.
type RewriteService struct {
	*ruleset.Set[Rule, *Rule, compiledRule]
	// Events publishes rule changes.
	Events Events
}

func New(db *sql.DB) *RewriteService {
	s := &RewriteService{}
	s.Set = ruleset.New[Rule, *Rule](db, ruleset.Kind[Rule, compiledRule]{
		Name:    "rewrite",
		Columns: []string{"method", "action_json"},
		Scan:    scanRule,
		Values:  ruleValues,
		Same:    SameContent,
		Clone:   CloneRule,
		Compile: compileRule,
	}, &s.Events.Changed)
	return s
}

func scanRule(rule *Rule) ([]any, func() error) {
	var action string
	return []any{&rule.Method, &action}, func() error {
		if json.Unmarshal([]byte(action), &rule.Action) != nil {
			return errors.New("invalid persisted action configuration")
		}
		return nil
	}
}

func ruleValues(rule *Rule) ([]any, error) {
	action, err := json.Marshal(rule.Action)
	if err != nil {
		return nil, err
	}
	return []any{rule.Method, string(action)}, nil
}

// Snapshot returns the published revision, or nil before the first load.
func (s *RewriteService) Snapshot() *Snapshot {
	if s == nil {
		return nil
	}
	return (*Snapshot)(s.Current())
}

func (s *RewriteService) ServiceStartup(ctx context.Context) error {
	s.Start(ctx)
	return nil
}

func (s *RewriteService) ServiceShutdown() error { return s.Shutdown() }

// SameContent reports whether two rules have the same editable content.
// Strings are immutable: comparing must not serialize large body strings.
func SameContent(a, b Rule) bool {
	return a.Name == b.Name && a.Method == b.Method && a.URLPattern == b.URLPattern &&
		a.Action.Version == b.Action.Version && a.Action.Type == b.Action.Type &&
		a.Action.TargetURL == b.Action.TargetURL && a.Action.HostPolicy == b.Action.HostPolicy &&
		a.Action.Body == b.Action.Body && slices.Equal(a.Action.Headers, b.Action.Headers) && slices.Equal(a.Action.Query, b.Action.Query)
}

func (s *RewriteService) Preview(rule Rule, method, rawURL string) (PreviewResult, error) {
	c, err := compileRule(rule)
	if err != nil {
		return PreviewResult{}, err
	}
	result := PreviewResult{Captures: []string{}}
	if method == "CONNECT" || (rule.Method != "ALL" && rule.Method != method) {
		return result, nil
	}
	groups := c.matcher.FindStringSubmatch(rawURL)
	if groups == nil {
		return result, nil
	}
	result.Matched = true
	result.Captures = groups[1:]
	if rule.Action.Type == ActionRedirect {
		result.TargetURL, err = (Match{rule, groups[1:], c.body}).TargetURL()
	}
	return result, err
}
