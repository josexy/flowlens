// Package breakpointservice owns persisted rules and the live pause queue.
// It has no transport or desktop dependencies.
package breakpointservice

type Rule struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Enabled           bool   `json:"enabled"`
	URLPattern        string `json:"urlPattern"`
	BreakRequest      bool   `json:"breakRequest"`
	BreakResponse     bool   `json:"breakResponse"`
	CreatedAt         int64  `json:"createdAt"`
	UpdatedAt         int64  `json:"updatedAt"`
	UnavailableReason string `json:"unavailableReason"`
}

type State struct {
	Revision int64  `json:"revision"`
	Enabled  bool   `json:"enabled"`
	Rules    []Rule `json:"rules"`
}

type Changed struct {
	Revision int64 `json:"revision"`
}
