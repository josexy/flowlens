package breakpointservice

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/josexy/flowlens/internal/pkg/logger"
	"github.com/josexy/flowlens/internal/serviceruntime"
)

var ErrRevisionConflict = errors.New("breakpoint rules revision conflict; reload before saving")

// Events are the values the breakpoint service publishes. Subscribers must not
// block.
type Events struct {
	// Changed tells that a mutation committed a new revision of the rules.
	Changed serviceruntime.Topic[Changed]
	Pending serviceruntime.Topic[QueueChanged]
	Skipped serviceruntime.Topic[Skipped]
}

type BreakpointService struct {
	Broker *Broker
	// Events publishes rule changes.
	Events   Events
	db       *sql.DB
	mu       sync.Mutex
	snapshot atomic.Pointer[Snapshot]
	// stopped ends change notifications once Shutdown returns.
	stopped bool

	loadOnce   sync.Once
	loadDone   chan struct{}
	loadCtx    context.Context
	loadCancel context.CancelFunc
	loadErr    error // written once, before loadDone closes
}

func New(db *sql.DB) *BreakpointService {
	ctx, cancel := context.WithCancel(context.Background())
	s := &BreakpointService{db: db, loadDone: make(chan struct{}), loadCtx: ctx, loadCancel: cancel}
	s.Broker = newBroker(&s.Events)
	return s
}
func (s *BreakpointService) Snapshot() *Snapshot {
	if s == nil {
		return nil
	}
	return s.snapshot.Load()
}

func (s *BreakpointService) ServiceStartup(ctx context.Context) error {
	s.startLoading(ctx)
	return nil
}

func (s *BreakpointService) ServiceShutdown() error { return s.Shutdown() }

func (s *BreakpointService) startLoading(parent context.Context) {
	s.loadOnce.Do(func() {
		stop := context.AfterFunc(parent, s.loadCancel)
		if parent.Err() != nil {
			s.loadCancel()
		}
		go func() {
			defer close(s.loadDone)
			defer stop()
			if err := s.load(s.loadCtx); err != nil {
				s.loadErr = fmt.Errorf("load breakpoint rules: %w", err)
				if !errors.Is(err, context.Canceled) {
					logger.G().Errorf("Load breakpoint rules failed: %v", err)
				}
			}
		}()
	})
}

// Load waits for the same initial load used by ServiceStartup. A service owns
// one initial snapshot load; later changes go through revisioned mutations.
func (s *BreakpointService) Load() error {
	s.startLoading(context.Background())
	return s.WaitReady(context.Background())
}

// WaitReady keeps consumers from treating an unpublished snapshot as disabled
// rules. Canceling a caller does not cancel the shared startup load.
func (s *BreakpointService) WaitReady(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.loadDone:
		return s.readinessError()
	}
}

func (s *BreakpointService) readinessError() error {
	if err := s.loadCtx.Err(); err != nil {
		return err
	}
	select {
	case <-s.loadDone:
		return s.loadErr
	default:
		return errors.New("breakpoint rules are still loading")
	}
}

// Shutdown also covers early application startup failures, before the lifecycle has
// started this service. SQLite must remain open until this returns.
func (s *BreakpointService) Shutdown() error {
	s.loadCancel()
	s.Broker.Shutdown()
	s.startLoading(context.Background())
	<-s.loadDone
	s.mu.Lock()
	// Wait for any committed mutation's notification before releasing the app.
	s.stopped = true
	s.mu.Unlock()
	return nil
}

func (s *BreakpointService) load(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	state := State{Rules: []Rule{}}
	if err := s.db.QueryRowContext(ctx, `SELECT enabled, revision FROM breakpoint_state WHERE id=1`).Scan(&state.Enabled, &state.Revision); err != nil {
		return fmt.Errorf("load breakpoint state: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,enabled,url_pattern,break_request,break_response,created_at,updated_at FROM breakpoint_rules ORDER BY sort_order,id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var compiled []compiledRule
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var r Rule
		if err := rows.Scan(&r.ID, &r.Name, &r.Enabled, &r.URLPattern, &r.BreakRequest, &r.BreakResponse, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return err
		}
		if c, err := compileRule(r); err != nil {
			r.UnavailableReason = err.Error()
		} else {
			compiled = append(compiled, c)
		}
		state.Rules = append(state.Rules, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	s.snapshot.Store(&Snapshot{state, compiled})
	s.Broker.updateGate(state.Enabled, "")
	return nil
}
func (s *BreakpointService) GetState(ctx context.Context) (State, error) {
	if err := s.WaitReady(ctx); err != nil {
		return State{}, err
	}
	return cloneState(s.snapshot.Load().state), nil
}

// mutate publishes only after the transaction commits. The database revision is
// checked as well as the in-process snapshot, including across service instances.
func (s *BreakpointService) mutate(revision int64, edit func(*State) error, drain ...Action) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.readinessError(); err != nil {
		return State{}, err
	}
	old := s.snapshot.Load()
	if old == nil {
		return State{}, errors.New("breakpoint service is not loaded")
	}
	if old.state.Revision != revision {
		return State{}, ErrRevisionConflict
	}
	candidate := cloneState(old.state)
	if err := edit(&candidate); err != nil {
		return State{}, err
	}
	oldRules := make(map[string]int, len(old.state.Rules))
	for i, rule := range old.state.Rules {
		oldRules[rule.ID] = i
	}
	oldCompiled := make(map[string]compiledRule, len(old.rules))
	for _, rule := range old.rules {
		oldCompiled[rule.rule.ID] = rule
	}
	var compiled []compiledRule
	for i := range candidate.Rules {
		r := &candidate.Rules[i]
		// Unknown versions stay untouched in SQLite when editing other rules.
		if r.UnavailableReason != "" {
			continue
		}
		c, reusable := oldCompiled[r.ID]
		if !reusable || !sameRuleContent(c.rule, *r) {
			var err error
			c, err = compileRule(*r)
			if err != nil {
				return State{}, fmt.Errorf("%s: %w", r.Name, err)
			}
		} else {
			// Matchers are immutable; only snapshot-local metadata changes for
			// enable/order operations. Never mutate the previous snapshot.
			c.rule = *r
		}
		compiled = append(compiled, c)
	}
	candidate.Revision++
	tx, err := s.db.Begin()
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`UPDATE breakpoint_state SET enabled=?,revision=? WHERE id=1 AND revision=?`, candidate.Enabled, candidate.Revision, revision)
	if err != nil {
		return State{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return State{}, err
	}
	if n != 1 {
		return State{}, ErrRevisionConflict
	}
	keep := make(map[string]bool, len(candidate.Rules))
	for i, r := range candidate.Rules {
		keep[r.ID] = true
		oldIndex, existed := oldRules[r.ID]
		if r.UnavailableReason != "" {
			if !existed || oldIndex != i {
				if _, err = tx.Exec(`UPDATE breakpoint_rules SET sort_order=? WHERE id=?`, i, r.ID); err != nil {
					return State{}, err
				}
			}
			continue
		}
		if existed && sameRuleContent(old.state.Rules[oldIndex], r) {
			previous := old.state.Rules[oldIndex]
			if oldIndex != i || previous.Enabled != r.Enabled || previous.UpdatedAt != r.UpdatedAt {
				_, err = tx.Exec(`UPDATE breakpoint_rules SET enabled=?,sort_order=?,updated_at=? WHERE id=?`, r.Enabled, i, r.UpdatedAt, r.ID)
				if err != nil {
					return State{}, err
				}
			}
			continue
		}
		_, err = tx.Exec(`INSERT INTO breakpoint_rules(id,name,enabled,sort_order,url_pattern,break_request,break_response,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,enabled=excluded.enabled,sort_order=excluded.sort_order,url_pattern=excluded.url_pattern,break_request=excluded.break_request,break_response=excluded.break_response,updated_at=excluded.updated_at`, r.ID, r.Name, r.Enabled, i, r.URLPattern, r.BreakRequest, r.BreakResponse, r.CreatedAt, r.UpdatedAt)
		if err != nil {
			return State{}, err
		}
	}
	for _, r := range old.state.Rules {
		if !keep[r.ID] {
			if _, err = tx.Exec(`DELETE FROM breakpoint_rules WHERE id=?`, r.ID); err != nil {
				return State{}, err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return State{}, err
	}
	s.snapshot.Store(&Snapshot{candidate, compiled})
	var action Action
	if len(drain) != 0 {
		action = drain[0]
	}
	event := s.Broker.updateGate(candidate.Enabled, action)
	s.Broker.publish(event)
	if !s.stopped {
		s.Events.Changed.Publish(Changed{candidate.Revision})
	}
	return cloneState(candidate), nil
}

func sameRuleContent(a, b Rule) bool {
	return a.Name == b.Name && a.URLPattern == b.URLPattern && a.BreakRequest == b.BreakRequest && a.BreakResponse == b.BreakResponse && a.UnavailableReason == b.UnavailableReason
}
func (s *BreakpointService) SaveRule(rule Rule, expectedRevision int64) (State, error) {
	return s.mutate(expectedRevision, func(state *State) error {
		rule.UnavailableReason = ""
		now := time.Now().UnixMicro()
		rule.UpdatedAt = now
		if rule.ID == "" {
			rule.ID = uuid.NewString()
			rule.Enabled = false
			rule.CreatedAt = now
			state.Rules = append(state.Rules, rule)
			return nil
		}
		for i, old := range state.Rules {
			if old.ID == rule.ID {
				rule.CreatedAt = old.CreatedAt
				state.Rules[i] = rule
				return nil
			}
		}
		return errors.New("breakpoint rule no longer exists")
	})
}
func (s *BreakpointService) DeleteRule(id string, expectedRevision int64) (State, error) {
	return s.mutate(expectedRevision, func(state *State) error {
		for i, r := range state.Rules {
			if r.ID == id {
				state.Rules = slices.Delete(state.Rules, i, i+1)
				return nil
			}
		}
		return errors.New("breakpoint rule no longer exists")
	})
}
func (s *BreakpointService) SetRuleEnabled(id string, enabled bool, expectedRevision int64) (State, error) {
	return s.mutate(expectedRevision, func(state *State) error {
		for i := range state.Rules {
			r := &state.Rules[i]
			if r.ID == id {
				if r.UnavailableReason != "" {
					return errors.New(r.UnavailableReason)
				}
				r.Enabled = enabled
				r.UpdatedAt = time.Now().UnixMicro()
				return nil
			}
		}
		return errors.New("breakpoint rule no longer exists")
	})
}
func (s *BreakpointService) SetEnabled(enabled bool, expectedRevision int64) (State, error) {
	return s.mutate(expectedRevision, func(state *State) error { state.Enabled = enabled; return nil })
}

// DisableAndResolveAll persists the master switch before atomically closing
// admission and draining every reservation, including preparations/validators.
// A database failure leaves both admission and waiting items unchanged.
func (s *BreakpointService) DisableAndResolveAll(action Action, expectedRevision int64) (State, error) {
	if action != Execute && action != Abort {
		return State{}, errors.New("invalid bulk breakpoint decision")
	}
	return s.mutate(expectedRevision, func(state *State) error { state.Enabled = false; return nil }, action)
}
func (s *BreakpointService) ReorderRules(ids []string, expectedRevision int64) (State, error) {
	return s.mutate(expectedRevision, func(state *State) error {
		if len(ids) != len(state.Rules) {
			return errors.New("rule order must contain every rule")
		}
		byID := make(map[string]Rule, len(ids))
		for _, r := range state.Rules {
			byID[r.ID] = r
		}
		ordered := make([]Rule, 0, len(ids))
		for _, id := range ids {
			r, ok := byID[id]
			if !ok {
				return errors.New("rule order contains missing or duplicate IDs")
			}
			ordered = append(ordered, r)
			delete(byID, id)
		}
		state.Rules = ordered
		return nil
	})
}
