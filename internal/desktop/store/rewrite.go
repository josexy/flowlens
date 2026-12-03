package store

import rewriteservice "github.com/josexy/flowlens/internal/services/rewrite_service"

// Rewrite rules and their store.
type (
	RewriteRule    = rewriteservice.Rule
	RewriteState   = rewriteservice.State
	RewriteBackend = RuleBackend[RewriteRule]
	RewriteStore   = RuleStore[RewriteRule, *RewriteRule]
	RewriteDraft   = RuleDraft[RewriteRule]
)

// NewRewriteStore returns an unloaded store that follows changes, when
// connect is set.
func NewRewriteStore(rt Runtime, backend RewriteBackend, connect Topic[rewriteservice.Changed]) *RewriteStore {
	return NewRuleStore[RewriteRule, *RewriteRule](rt, RuleKind[RewriteRule]{
		Job:   "rewrite",
		New:   newRewriteRule,
		Same:  rewriteservice.SameContent,
		Clone: rewriteservice.CloneRule,
	}, backend, connect)
}

func newRewriteRule(name string) RewriteRule {
	return RewriteRule{Name: name, Method: "ALL", URLPattern: "https://example.com/*", Action: rewriteservice.Action{
		Version: 1, Type: rewriteservice.ActionRequest, HostPolicy: "target", Headers: []rewriteservice.FieldOperation{}, Query: []rewriteservice.FieldOperation{}, Body: rewriteservice.BodyAction{Mode: "none"},
	}}
}
