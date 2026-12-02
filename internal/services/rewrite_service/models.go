// Package rewriteservice owns persisted, revisioned HTTP rewrite rules. It has
// no network dependencies; proxy_service applies matched actions to traffic.
package rewriteservice

import "github.com/josexy/flowlens/internal/pkg/ruleset"

const (
	ConfigVersion  = 1
	MaxBodyBytes   = 8 * 1024 * 1024
	ActionRedirect = "redirect"
	ActionRequest  = "request"
	ActionResponse = "response"
)

type FieldOperation struct {
	Operation string `json:"operation"`
	Name      string `json:"name"`
	Value     string `json:"value"`
}
type BodyAction struct {
	Mode        string `json:"mode"`
	Text        string `json:"text"`
	Pattern     string `json:"pattern"`
	Replacement string `json:"replacement"`
}
type Action struct {
	Version    int              `json:"version"`
	Type       string           `json:"type"`
	TargetURL  string           `json:"targetURL"`
	HostPolicy string           `json:"hostPolicy"`
	Headers    []FieldOperation `json:"headers"`
	Query      []FieldOperation `json:"query"`
	Body       BodyAction       `json:"body"`
}
type Rule struct {
	ruleset.Meta
	Method string `json:"method"`
	Action Action `json:"action"`
}

// State is one revision of the rewrite rules.
type State = ruleset.State[Rule]

// Changed tells that a mutation committed a new revision.
type Changed = ruleset.Changed

type PreviewResult struct {
	Matched   bool     `json:"matched"`
	Captures  []string `json:"captures"`
	TargetURL string   `json:"targetURL"`
}

type BodyPreviewResult struct {
	MatchCount int    `json:"matchCount"`
	Output     string `json:"output"`
}
