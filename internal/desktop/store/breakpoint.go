package store

import breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"

// Breakpoint rules and their drafts.
type (
	BreakpointRule  = breakpointservice.Rule
	BreakpointState = breakpointservice.State
	BreakpointDraft = RuleDraft[BreakpointRule]
)

// BreakpointErrorPhaseRequired is the problem of a rule that pauses neither
// requests nor responses.
const BreakpointErrorPhaseRequired = "phase_required"

// BreakpointBackend reads and changes breakpoint rules.
type BreakpointBackend interface {
	RuleBackend[BreakpointRule]
	DisableAndResolveAll(action breakpointservice.Action, expectedRevision int64) (BreakpointState, error)
}

// BreakpointStore holds breakpoint rules and their drafts.
type BreakpointStore struct {
	*RuleStore[BreakpointRule, *BreakpointRule]
	backend BreakpointBackend
}

// NewBreakpointStore returns an unloaded store that follows changes, when
// connect is set.
func NewBreakpointStore(rt Runtime, backend BreakpointBackend, connect Topic[breakpointservice.Changed]) *BreakpointStore {
	rules := NewRuleStore[BreakpointRule, *BreakpointRule](rt, RuleKind[BreakpointRule]{
		Job: "breakpoint",
		New: func(name string) BreakpointRule {
			return BreakpointRule{Name: name, Method: "ALL", URLPattern: "*://api.example.com/*", BreakRequest: true}
		},
		Same: breakpointservice.SameContent,
		Check: func(rule *BreakpointRule) string {
			if !rule.BreakRequest && !rule.BreakResponse {
				return BreakpointErrorPhaseRequired
			}
			return ""
		},
	}, backend, connect)
	return &BreakpointStore{RuleStore: rules, backend: backend}
}

// DisableAndExecuteAll turns breakpoints off and executes every waiting
// exchange unchanged.
func (s *BreakpointStore) DisableAndExecuteAll(done func(bool)) {
	s.mutate(RuleMutation[BreakpointRule]{Kind: RuleMutationEnabled}, func(revision int64) (BreakpointState, error) {
		return s.backend.DisableAndResolveAll(breakpointservice.Execute, revision)
	}, nil, done)
}
