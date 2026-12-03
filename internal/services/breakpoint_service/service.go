package breakpointservice

import (
	"context"
	"database/sql"
	"errors"

	"github.com/josexy/flowlens/internal/pkg/ruleset"
	"github.com/josexy/flowlens/internal/pkg/urlpattern"
	"github.com/josexy/flowlens/internal/serviceruntime"
)

// Events are the values the breakpoint service publishes. Subscribers must not
// block.
type Events struct {
	// Changed tells that a mutation committed a new revision of the rules.
	Changed serviceruntime.Topic[Changed]
	Pending serviceruntime.Topic[QueueChanged]
	Skipped serviceruntime.Topic[Skipped]
}

// BreakpointService owns the breakpoint rules and the pause queue. The
// embedded set loads the rules, guards readiness, and persists revisioned
// mutations; each published revision sets the broker's admission gate.
type BreakpointService struct {
	*ruleset.Set[Rule, *Rule, *urlpattern.Matcher]
	Broker *Broker
	// Events publishes rule and queue changes.
	Events Events
}

func New(db *sql.DB) *BreakpointService {
	s := &BreakpointService{}
	s.Broker = newBroker(&s.Events)
	s.Set = ruleset.New[Rule, *Rule](db, ruleset.Kind[Rule, *urlpattern.Matcher]{
		Name:    "breakpoint",
		Columns: []string{"method", "break_request", "break_response"},
		Scan: func(rule *Rule) ([]any, func() error) {
			return []any{&rule.Method, &rule.BreakRequest, &rule.BreakResponse}, nil
		},
		Values: func(rule *Rule) ([]any, error) {
			return []any{rule.Method, rule.BreakRequest, rule.BreakResponse}, nil
		},
		Same:    SameContent,
		Compile: compileRule,
		OnPublish: func(state State) {
			s.Broker.publish(s.Broker.updateGate(state.Enabled, ""))
		},
	}, &s.Events.Changed)
	return s
}

// Snapshot returns the published revision, or nil before the first load.
func (s *BreakpointService) Snapshot() *Snapshot {
	if s == nil {
		return nil
	}
	return (*Snapshot)(s.Current())
}

func (s *BreakpointService) ServiceStartup(ctx context.Context) error {
	s.Start(ctx)
	return nil
}

func (s *BreakpointService) ServiceShutdown() error { return s.Shutdown() }

// Shutdown stops rule loading and changes, then aborts every paused exchange
// and waits for body readers and validators. It also covers early application
// startup failures; SQLite must remain open until it returns.
func (s *BreakpointService) Shutdown() error {
	err := s.Set.Shutdown()
	s.Broker.Shutdown()
	return err
}

// SameContent reports whether two rules have the same editable content.
func SameContent(a, b Rule) bool {
	return a.Name == b.Name && a.Method == b.Method && a.URLPattern == b.URLPattern && a.BreakRequest == b.BreakRequest && a.BreakResponse == b.BreakResponse
}

// DisableAndResolveAll persists the master switch before atomically closing
// admission and draining every reservation, including preparations/validators.
// A database failure leaves both admission and waiting items unchanged.
func (s *BreakpointService) DisableAndResolveAll(action Action, expectedRevision int64) (State, error) {
	if action != Execute && action != Abort {
		return State{}, errors.New("invalid bulk breakpoint decision")
	}
	return s.Mutate(expectedRevision, func(state *State) error { state.Enabled = false; return nil }, func(State) {
		s.Broker.publish(s.Broker.updateGate(false, action))
	})
}
