// Package breakpointservice owns persisted rules and the live pause queue.
// It has no transport or desktop dependencies.
package breakpointservice

import "github.com/josexy/flowlens/internal/pkg/ruleset"

type Rule struct {
	ruleset.Meta
	Method        string `json:"method"`
	BreakRequest  bool   `json:"breakRequest"`
	BreakResponse bool   `json:"breakResponse"`
}

// State is one revision of the breakpoint rules.
type State = ruleset.State[Rule]

// Changed tells that a mutation committed a new revision.
type Changed = ruleset.Changed
