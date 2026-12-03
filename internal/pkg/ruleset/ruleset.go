// Package ruleset keeps an ordered list of URL rules in SQLite and publishes
// immutable revisions of it. Rewrite and breakpoint rules share it; each kind
// adds its own columns, comparison, and compiled form.
package ruleset

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/josexy/flowlens/internal/pkg/logger"
	"github.com/josexy/flowlens/internal/serviceruntime"
)

// ErrRevisionConflict reports a write against a revision that is no longer
// current, in this process or in SQLite.
var ErrRevisionConflict = errors.New("rules revision conflict; reload before saving")

// Meta holds the fields every kind of rule has. Rule types embed it.
type Meta struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	URLPattern string `json:"urlPattern"`
	CreatedAt  int64  `json:"createdAt"`
	UpdatedAt  int64  `json:"updatedAt"`
	// UnavailableReason tells why a stored rule cannot run or be edited, such
	// as a configuration from a newer version. Its row stays unchanged.
	UnavailableReason string `json:"unavailableReason"`
}

// RuleMeta returns the shared fields of the rule that embeds m.
func (m *Meta) RuleMeta() *Meta { return m }

// Ptr is a pointer to a rule type that embeds Meta.
type Ptr[R any] interface {
	*R
	RuleMeta() *Meta
}

// State is one revision of the rules, in execution order.
type State[R any] struct {
	Revision int64 `json:"revision"`
	Enabled  bool  `json:"enabled"`
	Rules    []R   `json:"rules"`
}

// Changed tells that a mutation committed a new revision.
type Changed struct {
	Revision int64 `json:"revision"`
}

// Entry is an available rule with what matching needs.
type Entry[R, C any] struct {
	Rule     R
	Compiled C
}

// Snapshot is a published revision. It never changes after publication.
type Snapshot[R, C any] struct {
	State State[R]
	// Entries are the available rules in order, enabled or not.
	Entries []Entry[R, C]
}

// Kind tells a Set how one kind of rule is stored, compared, and compiled.
type Kind[R, C any] struct {
	// Name names the rules in tables and messages: "rewrite" rules live in
	// rewrite_state and rewrite_rules.
	Name string
	// Columns are the kind's own columns of the rules table. Every rules table
	// also has id, name, enabled, sort_order, url_pattern, created_at, and
	// updated_at.
	Columns []string
	// Scan returns where to read Columns. A non-nil decode runs after the read;
	// its error marks the rule unavailable with that message.
	Scan func(rule *R) (dest []any, decode func() error)
	// Values returns what to write to Columns.
	Values func(rule *R) ([]any, error)
	// Same reports whether two rules have the same editable content.
	Same func(a, b R) bool
	// Clone detaches a rule's containers. Nil means rules have none.
	Clone func(rule R) R
	// Compile validates a rule and builds what matching needs.
	Compile func(rule R) (C, error)
	// OnPublish, when set, runs under the set's lock each time a revision is
	// published, by the initial load or a mutation, before Changed.
	OnPublish func(state State[R])
}

// Set holds one kind of rule. It loads the rules once in the background and
// changes them only through revisioned mutations, each published as a new
// Snapshot after it commits.
type Set[R any, P Ptr[R], C any] struct {
	kind    Kind[R, C]
	db      *sql.DB
	changed *serviceruntime.Topic[Changed]
	sql     statements

	mu       sync.Mutex
	snapshot atomic.Pointer[Snapshot[R, C]]
	// stopped ends change notifications once Shutdown returns.
	stopped bool

	loadOnce   sync.Once
	loadDone   chan struct{}
	loadCtx    context.Context
	loadCancel context.CancelFunc
	loadErr    error // written once, before loadDone closes
}

type statements struct {
	state, rules, commit, move, touch, upsert, remove string
}

// New returns a set that loads once Start or Load is called and publishes
// committed revisions on changed.
func New[R any, P Ptr[R], C any](db *sql.DB, kind Kind[R, C], changed *serviceruntime.Topic[Changed]) *Set[R, P, C] {
	if kind.Clone == nil {
		kind.Clone = func(rule R) R { return rule }
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Set[R, P, C]{kind: kind, db: db, changed: changed, sql: newStatements(kind), loadDone: make(chan struct{}), loadCtx: ctx, loadCancel: cancel}
}

func newStatements[R, C any](kind Kind[R, C]) statements {
	state, rules := kind.Name+"_state", kind.Name+"_rules"
	read := append([]string{"id", "name", "enabled", "url_pattern", "created_at", "updated_at"}, kind.Columns...)
	write := append([]string{"id", "name", "enabled", "sort_order", "url_pattern", "created_at", "updated_at"}, kind.Columns...)
	var updates []string
	for _, column := range append([]string{"name", "enabled", "sort_order", "url_pattern", "updated_at"}, kind.Columns...) {
		updates = append(updates, column+"=excluded."+column)
	}
	return statements{
		state:  "SELECT enabled, revision FROM " + state + " WHERE id=1",
		rules:  "SELECT " + strings.Join(read, ",") + " FROM " + rules + " ORDER BY sort_order,id",
		commit: "UPDATE " + state + " SET enabled=?,revision=? WHERE id=1 AND revision=?",
		move:   "UPDATE " + rules + " SET sort_order=? WHERE id=?",
		touch:  "UPDATE " + rules + " SET enabled=?,sort_order=?,updated_at=? WHERE id=?",
		upsert: "INSERT INTO " + rules + "(" + strings.Join(write, ",") + ") VALUES(?" + strings.Repeat(",?", len(write)-1) + ") ON CONFLICT(id) DO UPDATE SET " + strings.Join(updates, ","),
		remove: "DELETE FROM " + rules + " WHERE id=?",
	}
}

func meta[R any, P Ptr[R]](rule *R) *Meta { return P(rule).RuleMeta() }

// Current returns the published revision, or nil before the first load.
func (s *Set[R, P, C]) Current() *Snapshot[R, C] { return s.snapshot.Load() }

// Start loads the rules in the background, once. Canceling ctx cancels the
// load.
func (s *Set[R, P, C]) Start(ctx context.Context) {
	s.loadOnce.Do(func() {
		stop := context.AfterFunc(ctx, s.loadCancel)
		if ctx.Err() != nil {
			s.loadCancel()
		}
		go func() {
			defer close(s.loadDone)
			defer stop()
			if err := s.load(s.loadCtx); err != nil {
				s.loadErr = fmt.Errorf("load %s rules: %w", s.kind.Name, err)
				if !errors.Is(err, context.Canceled) {
					logger.G().Errorf("Load %s rules failed: %v", s.kind.Name, err)
				}
			}
		}()
	})
}

// Load waits for the same initial load Start begins. A set loads once; later
// changes go through revisioned mutations.
func (s *Set[R, P, C]) Load() error {
	s.Start(context.Background())
	return s.WaitReady(context.Background())
}

// WaitReady keeps consumers from treating an unpublished snapshot as disabled
// rules. Canceling a caller does not cancel the shared load.
func (s *Set[R, P, C]) WaitReady(ctx context.Context) error {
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

func (s *Set[R, P, C]) readinessError() error {
	if err := s.loadCtx.Err(); err != nil {
		return err
	}
	select {
	case <-s.loadDone:
		return s.loadErr
	default:
		return fmt.Errorf("%s rules are still loading", s.kind.Name)
	}
}

// Shutdown cancels and joins the load and ends change notifications. It also
// covers early application startup failures, before Start ran. SQLite must
// remain open until it returns.
func (s *Set[R, P, C]) Shutdown() error {
	s.loadCancel()
	s.Start(context.Background())
	<-s.loadDone
	s.mu.Lock()
	// Wait for any committed mutation's notification before releasing the app.
	s.stopped = true
	s.mu.Unlock()
	return nil
}

func (s *Set[R, P, C]) load(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	state := State[R]{Rules: []R{}}
	if err := s.db.QueryRowContext(ctx, s.sql.state).Scan(&state.Enabled, &state.Revision); err != nil {
		return fmt.Errorf("load %s state: %w", s.kind.Name, err)
	}
	rows, err := s.db.QueryContext(ctx, s.sql.rules)
	if err != nil {
		return err
	}
	defer rows.Close()
	var entries []Entry[R, C]
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var rule R
		m := meta[R, P](&rule)
		dest, decode := s.kind.Scan(&rule)
		if err := rows.Scan(append([]any{&m.ID, &m.Name, &m.Enabled, &m.URLPattern, &m.CreatedAt, &m.UpdatedAt}, dest...)...); err != nil {
			return err
		}
		var decodeErr error
		if decode != nil {
			decodeErr = decode()
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if decodeErr != nil {
			m.UnavailableReason = decodeErr.Error()
		} else if compiled, err := s.kind.Compile(rule); err != nil {
			m.UnavailableReason = err.Error()
		} else {
			entries = append(entries, Entry[R, C]{s.kind.Clone(rule), compiled})
		}
		state.Rules = append(state.Rules, rule)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	s.snapshot.Store(&Snapshot[R, C]{state, entries})
	if s.kind.OnPublish != nil {
		s.kind.OnPublish(state)
	}
	return nil
}

// GetState returns a detached copy of the current revision once it has
// loaded.
func (s *Set[R, P, C]) GetState(ctx context.Context) (State[R], error) {
	if err := s.WaitReady(ctx); err != nil {
		return State[R]{}, err
	}
	return s.clone(s.snapshot.Load().State), nil
}

func (s *Set[R, P, C]) clone(state State[R]) State[R] {
	state.Rules = slices.Clone(state.Rules)
	for i := range state.Rules {
		state.Rules[i] = s.kind.Clone(state.Rules[i])
	}
	return state
}

// same compares stored content: the kind's content and availability, not the
// switch, order, or timestamps.
func (s *Set[R, P, C]) same(a, b R) bool {
	return meta[R, P](&a).UnavailableReason == meta[R, P](&b).UnavailableReason && s.kind.Same(a, b)
}

func (s *Set[R, P, C]) conflict() error { return fmt.Errorf("%s %w", s.kind.Name, ErrRevisionConflict) }

func (s *Set[R, P, C]) missing() error { return fmt.Errorf("%s rule no longer exists", s.kind.Name) }

// Mutate applies edit to a copy of revision, which must be current, commits
// it, and publishes it. committed, when set, runs under the set's lock after
// OnPublish and before Changed. The SQLite revision is checked as well as the
// published one, so writers in other processes conflict too.
func (s *Set[R, P, C]) Mutate(revision int64, edit func(*State[R]) error, committed func(State[R])) (State[R], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.readinessError(); err != nil {
		return State[R]{}, err
	}
	old := s.snapshot.Load()
	if old == nil {
		return State[R]{}, fmt.Errorf("%s rules are not loaded", s.kind.Name)
	}
	if old.State.Revision != revision {
		return State[R]{}, s.conflict()
	}
	candidate := s.clone(old.State)
	if err := edit(&candidate); err != nil {
		return State[R]{}, err
	}
	oldIndex := make(map[string]int, len(old.State.Rules))
	for i := range old.State.Rules {
		oldIndex[meta[R, P](&old.State.Rules[i]).ID] = i
	}
	oldEntries := make(map[string]Entry[R, C], len(old.Entries))
	for _, entry := range old.Entries {
		oldEntries[meta[R, P](&entry.Rule).ID] = entry
	}
	var entries []Entry[R, C]
	for i := range candidate.Rules {
		rule := &candidate.Rules[i]
		m := meta[R, P](rule)
		// Unavailable rows stay untouched in SQLite when other rules change.
		if m.UnavailableReason != "" {
			continue
		}
		entry, reusable := oldEntries[m.ID]
		if reusable && s.same(entry.Rule, *rule) {
			// Compiled values never change; only the switch, order, or
			// timestamps differ. Never change the previous snapshot.
			entry.Rule = s.kind.Clone(*rule)
		} else {
			compiled, err := s.kind.Compile(*rule)
			if err != nil {
				return State[R]{}, fmt.Errorf("%s: %w", m.Name, err)
			}
			entry = Entry[R, C]{s.kind.Clone(*rule), compiled}
		}
		entries = append(entries, entry)
	}
	candidate.Revision++
	tx, err := s.db.Begin()
	if err != nil {
		return State[R]{}, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(s.sql.commit, candidate.Enabled, candidate.Revision, revision)
	if err != nil {
		return State[R]{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return State[R]{}, err
	}
	if n != 1 {
		return State[R]{}, s.conflict()
	}
	keep := make(map[string]bool, len(candidate.Rules))
	for i := range candidate.Rules {
		rule := &candidate.Rules[i]
		m := meta[R, P](rule)
		keep[m.ID] = true
		previous, existed := oldIndex[m.ID]
		if m.UnavailableReason != "" {
			if !existed || previous != i {
				if _, err = tx.Exec(s.sql.move, i, m.ID); err != nil {
					return State[R]{}, err
				}
			}
			continue
		}
		if existed && s.same(old.State.Rules[previous], *rule) {
			// Metadata-only writes never name the kind's columns.
			before := meta[R, P](&old.State.Rules[previous])
			if previous != i || before.Enabled != m.Enabled || before.UpdatedAt != m.UpdatedAt {
				if _, err = tx.Exec(s.sql.touch, m.Enabled, i, m.UpdatedAt, m.ID); err != nil {
					return State[R]{}, err
				}
			}
			continue
		}
		values, err := s.kind.Values(rule)
		if err != nil {
			return State[R]{}, err
		}
		if _, err = tx.Exec(s.sql.upsert, append([]any{m.ID, m.Name, m.Enabled, i, m.URLPattern, m.CreatedAt, m.UpdatedAt}, values...)...); err != nil {
			return State[R]{}, err
		}
	}
	for i := range old.State.Rules {
		if id := meta[R, P](&old.State.Rules[i]).ID; !keep[id] {
			if _, err = tx.Exec(s.sql.remove, id); err != nil {
				return State[R]{}, err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return State[R]{}, err
	}
	s.snapshot.Store(&Snapshot[R, C]{candidate, entries})
	if s.kind.OnPublish != nil {
		s.kind.OnPublish(candidate)
	}
	if committed != nil {
		committed(candidate)
	}
	if !s.stopped {
		s.changed.Publish(Changed{candidate.Revision})
	}
	return s.clone(candidate), nil
}

// SaveRule adds a rule without an ID, disabled, or replaces the content of the
// rule with its ID.
func (s *Set[R, P, C]) SaveRule(rule R, expectedRevision int64) (State[R], error) {
	return s.Mutate(expectedRevision, func(state *State[R]) error {
		rule = s.kind.Clone(rule)
		m := meta[R, P](&rule)
		m.UnavailableReason = ""
		now := time.Now().UnixMicro()
		m.UpdatedAt = now
		if m.ID == "" {
			m.ID = uuid.NewString()
			m.Enabled = false
			m.CreatedAt = now
			state.Rules = append(state.Rules, rule)
			return nil
		}
		for i := range state.Rules {
			if old := meta[R, P](&state.Rules[i]); old.ID == m.ID {
				m.CreatedAt = old.CreatedAt
				state.Rules[i] = rule
				return nil
			}
		}
		return s.missing()
	}, nil)
}

// DeleteRule removes a rule.
func (s *Set[R, P, C]) DeleteRule(id string, expectedRevision int64) (State[R], error) {
	return s.Mutate(expectedRevision, func(state *State[R]) error {
		for i := range state.Rules {
			if meta[R, P](&state.Rules[i]).ID == id {
				state.Rules = slices.Delete(state.Rules, i, i+1)
				return nil
			}
		}
		return s.missing()
	}, nil)
}

// SetRuleEnabled turns one available rule on or off.
func (s *Set[R, P, C]) SetRuleEnabled(id string, enabled bool, expectedRevision int64) (State[R], error) {
	return s.Mutate(expectedRevision, func(state *State[R]) error {
		for i := range state.Rules {
			if m := meta[R, P](&state.Rules[i]); m.ID == id {
				if m.UnavailableReason != "" {
					return errors.New(m.UnavailableReason)
				}
				m.Enabled = enabled
				m.UpdatedAt = time.Now().UnixMicro()
				return nil
			}
		}
		return s.missing()
	}, nil)
}

// SetEnabled turns the whole kind on or off.
func (s *Set[R, P, C]) SetEnabled(enabled bool, expectedRevision int64) (State[R], error) {
	return s.Mutate(expectedRevision, func(state *State[R]) error { state.Enabled = enabled; return nil }, nil)
}

// ReorderRules arranges the rules; ids must name each rule once.
func (s *Set[R, P, C]) ReorderRules(ids []string, expectedRevision int64) (State[R], error) {
	return s.Mutate(expectedRevision, func(state *State[R]) error {
		if len(ids) != len(state.Rules) {
			return errors.New("rule order must contain every rule")
		}
		byID := make(map[string]R, len(ids))
		for i := range state.Rules {
			byID[meta[R, P](&state.Rules[i]).ID] = state.Rules[i]
		}
		ordered := make([]R, 0, len(ids))
		for _, id := range ids {
			rule, ok := byID[id]
			if !ok {
				return errors.New("rule order contains missing or duplicate IDs")
			}
			ordered = append(ordered, rule)
			delete(byID, id)
		}
		state.Rules = ordered
		return nil
	}, nil)
}
