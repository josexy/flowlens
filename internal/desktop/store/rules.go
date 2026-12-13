package store

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/pkg/ruleset"
)

const (
	maxRuleNameBytes    = 256
	maxRulePatternBytes = 16384
)

// Field problems of a rule.
const (
	RuleErrorNameRequired = "name_required"
	RuleErrorNameTooLong  = "name_too_long"
	RuleErrorURLRequired  = "url_required"
	RuleErrorURLTooLong   = "url_too_long"
)

// Kinds of pending mutation.
const (
	RuleMutationSave        = "save"
	RuleMutationDelete      = "delete"
	RuleMutationRuleEnabled = "ruleEnabled"
	RuleMutationEnabled     = "enabled"
	RuleMutationReorder     = "reorder"
)

// RuleBackend reads and changes one kind of rule.
type RuleBackend[R any] interface {
	GetState(ctx context.Context) (ruleset.State[R], error)
	SaveRule(rule R, expectedRevision int64) (ruleset.State[R], error)
	DeleteRule(id string, expectedRevision int64) (ruleset.State[R], error)
	SetRuleEnabled(id string, enabled bool, expectedRevision int64) (ruleset.State[R], error)
	SetEnabled(enabled bool, expectedRevision int64) (ruleset.State[R], error)
	ReorderRules(ids []string, expectedRevision int64) (ruleset.State[R], error)
}

// RuleKind tells a RuleStore about one kind of rule.
type RuleKind[R any] struct {
	// Job names the store's background jobs, such as "rewrite".
	Job string
	// New returns the content of a new rule.
	New func(name string) R
	// Same reports whether two rules have the same editable content.
	Same func(a, b R) bool
	// Clone detaches a rule's editable containers; strings are shared. Nil
	// means rules have none.
	Clone func(rule R) R
	// Check, when set, returns the problem of the kind's own fields, or "".
	Check func(rule *R) string
}

// RuleFieldErrors names the problems of a rule's fields.
type RuleFieldErrors struct {
	Name, URLPattern string
	// Other is the problem of the kind's own fields.
	Other string
}

// Empty reports whether no field has a problem.
func (e RuleFieldErrors) Empty() bool { return e.Name == "" && e.URLPattern == "" && e.Other == "" }

// First returns one of the problems.
func (e RuleFieldErrors) First() string {
	if e.Name != "" {
		return e.Name
	}
	if e.URLPattern != "" {
		return e.URLPattern
	}
	return e.Other
}

// RuleDraft is an edited copy of a rule.
type RuleDraft[R any] struct {
	EditorKey           string
	Rule                *R
	Baseline            *R
	Conflict            bool
	ValidationAttempted bool
}

// RuleMutation is the write in progress.
type RuleMutation[R any] struct {
	Kind, ID  string
	Candidate *R
	Enabled   bool
}

// RuleRow is one row of the rule list.
type RuleRow[R any] struct {
	Key   string
	Rule  *R
	Saved *R
}

// RuleSaveResult tells how a save went.
type RuleSaveResult struct {
	Saved  bool
	RuleID string
}

// RuleStore holds one kind of rule and its drafts.
type RuleStore[R any, P ruleset.Ptr[R]] struct {
	changes
	rt      Runtime
	kind    RuleKind[R]
	backend RuleBackend[R]
	connect Topic[ruleset.Changed]

	State      ruleset.State[R]
	SelectedID string
	Loading    bool
	Pending    *RuleMutation[R]
	Error      string

	drafts     map[string]*RuleDraft[R]
	draftOrder []string

	off               func()
	refreshing        bool
	waiters           []func()
	requestedRevision int64
	generation        uint64
	draftCounter      int
}

// NewRuleStore returns an unloaded store that follows changes, when connect
// is set.
func NewRuleStore[R any, P ruleset.Ptr[R]](rt Runtime, kind RuleKind[R], backend RuleBackend[R], connect Topic[ruleset.Changed]) *RuleStore[R, P] {
	return &RuleStore[R, P]{rt: rt, kind: kind, backend: backend, connect: connect, State: ruleset.State[R]{Revision: -1}, drafts: map[string]*RuleDraft[R]{}, requestedRevision: -1}
}

// meta returns the fields every kind of rule has.
func (s *RuleStore[R, P]) meta(rule *R) *ruleset.Meta { return P(rule).RuleMeta() }

// CloneRule copies a rule's editable containers; strings are shared.
func (s *RuleStore[R, P]) CloneRule(rule R) *R {
	if s.kind.Clone != nil {
		rule = s.kind.Clone(rule)
	}
	return &rule
}

// SameContent compares what the editor can change. Enabled state and
// ordering are published separately.
func (s *RuleStore[R, P]) SameContent(a, b R) bool { return s.kind.Same(a, b) }

func (s *RuleStore[R, P]) dirty(draft *RuleDraft[R]) bool {
	return draft.Baseline == nil || !s.kind.Same(*draft.Rule, *draft.Baseline)
}

func (s *RuleStore[R, P]) validate(rule *R) RuleFieldErrors {
	m := s.meta(rule)
	var errors RuleFieldErrors
	switch {
	case isBlank(m.Name):
		errors.Name = RuleErrorNameRequired
	case len(m.Name) > maxRuleNameBytes:
		errors.Name = RuleErrorNameTooLong
	}
	switch {
	case isBlank(m.URLPattern):
		errors.URLPattern = RuleErrorURLRequired
	case len(m.URLPattern) > maxRulePatternBytes:
		errors.URLPattern = RuleErrorURLTooLong
	}
	if s.kind.Check != nil {
		errors.Other = s.kind.Check(rule)
	}
	return errors
}

func isBlank(value string) bool { return strings.TrimSpace(value) == "" }

func (s *RuleStore[R, P]) savedRule(id string) *R {
	for index := range s.State.Rules {
		if s.meta(&s.State.Rules[index]).ID == id {
			return &s.State.Rules[index]
		}
	}
	return nil
}

func (s *RuleStore[R, P]) setDraft(key string, draft *RuleDraft[R]) {
	if _, ok := s.drafts[key]; !ok {
		s.draftOrder = append(s.draftOrder, key)
	}
	s.drafts[key] = draft
}

func (s *RuleStore[R, P]) deleteDraft(key string) {
	if _, ok := s.drafts[key]; ok {
		delete(s.drafts, key)
		s.draftOrder = slices.DeleteFunc(s.draftOrder, func(candidate string) bool { return candidate == key })
	}
}

// SelectedDraft returns the draft on show.
func (s *RuleStore[R, P]) SelectedDraft() *RuleDraft[R] { return s.drafts[s.SelectedID] }

// SelectedRule returns the rule on show.
func (s *RuleStore[R, P]) SelectedRule() *R {
	if draft := s.SelectedDraft(); draft != nil {
		return draft.Rule
	}
	return nil
}

// Draft returns a draft by key.
func (s *RuleStore[R, P]) Draft(id string) *RuleDraft[R] { return s.drafts[id] }

// Busy reports whether a write is in progress.
func (s *RuleStore[R, P]) Busy() bool { return s.Pending != nil }

// Ready reports whether the saved rules have loaded.
func (s *RuleStore[R, P]) Ready() bool { return s.State.Revision >= 0 }

// IsDirty reports whether a draft has unsaved edits.
func (s *RuleStore[R, P]) IsDirty(id string) bool {
	draft := s.drafts[id]
	return draft != nil && s.dirty(draft)
}

// DirtyIDs lists the drafts with unsaved edits.
func (s *RuleStore[R, P]) DirtyIDs() []string {
	var ids []string
	for _, key := range s.draftOrder {
		if s.dirty(s.drafts[key]) {
			ids = append(ids, key)
		}
	}
	return ids
}

// HasDirtyDrafts reports whether any draft has unsaved edits.
func (s *RuleStore[R, P]) HasDirtyDrafts() bool {
	return slices.ContainsFunc(s.draftOrder, func(key string) bool { return s.dirty(s.drafts[key]) })
}

// Rows lists the saved rules, then the unsaved drafts.
func (s *RuleStore[R, P]) Rows() []RuleRow[R] {
	rows := make([]RuleRow[R], 0, len(s.State.Rules)+len(s.draftOrder))
	for index := range s.State.Rules {
		saved := &s.State.Rules[index]
		key := s.meta(saved).ID
		row := RuleRow[R]{Key: key, Rule: saved, Saved: saved}
		if draft := s.drafts[key]; draft != nil {
			row.Rule = draft.Rule
		}
		rows = append(rows, row)
	}
	for _, key := range s.draftOrder {
		if s.savedRule(key) == nil {
			rows = append(rows, RuleRow[R]{Key: key, Rule: s.drafts[key].Rule})
		}
	}
	return rows
}

// FieldErrors returns a draft's problems once validation has been tried.
func (s *RuleStore[R, P]) FieldErrors(id string) RuleFieldErrors {
	if draft := s.drafts[id]; draft != nil && draft.ValidationAttempted {
		return s.validate(draft.Rule)
	}
	return RuleFieldErrors{}
}

// Validate checks a draft and marks it as checked.
func (s *RuleStore[R, P]) Validate(id string) bool {
	defer s.publish()
	draft := s.drafts[id]
	if draft == nil {
		return false
	}
	draft.ValidationAttempted = true
	s.Error = ""
	return s.FieldErrors(id).Empty()
}

func syncRuleMetadata(rule, saved *ruleset.Meta) {
	rule.ID, rule.Enabled, rule.CreatedAt, rule.UpdatedAt, rule.UnavailableReason = saved.ID, saved.Enabled, saved.CreatedAt, saved.UpdatedAt, saved.UnavailableReason
}

func (s *RuleStore[R, P]) applySnapshot(next ruleset.State[R]) {
	defer s.publish()
	if next.Revision <= s.State.Revision {
		return
	}
	saved := map[string]*R{}
	for index := range next.Rules {
		saved[s.meta(&next.Rules[index]).ID] = &next.Rules[index]
	}
	for _, key := range slices.Clone(s.draftOrder) {
		draft := s.drafts[key]
		if s.meta(draft.Rule).ID == "" {
			continue
		}
		current := saved[key]
		saving := s.Pending != nil && s.Pending.Kind == RuleMutationSave && s.Pending.ID == key
		// Our own change event can arrive before the save returns. Keep the
		// editor stable and let the response acknowledge the content.
		if saving && current != nil && s.kind.Same(*current, *s.Pending.Candidate) {
			syncRuleMetadata(s.meta(draft.Rule), s.meta(current))
			continue
		}
		switch {
		case !s.dirty(draft) && !saving:
			switch {
			case current != nil && s.kind.Same(*draft.Rule, *current):
				syncRuleMetadata(s.meta(draft.Rule), s.meta(current))
				draft.Baseline, draft.Conflict = current, false
			case current != nil:
				s.drafts[key] = &RuleDraft[R]{EditorKey: draft.EditorKey, Rule: s.CloneRule(*current), Baseline: current}
			default:
				s.deleteDraft(key)
			}
		case current == nil || draft.Baseline == nil || !s.kind.Same(*current, *draft.Baseline):
			draft.Conflict = true
		default:
			s.meta(draft.Rule).Enabled = s.meta(current).Enabled
		}
	}
	s.State = next
	s.reconcileSelection()
}

func (s *RuleStore[R, P]) reconcileSelection() {
	if s.SelectedID == "" || (s.drafts[s.SelectedID] == nil && s.savedRule(s.SelectedID) == nil) {
		s.SelectedID = ""
		if rows := s.Rows(); len(rows) > 0 {
			s.SelectedID = rows[0].Key
		}
	}
	if s.SelectedID != "" {
		s.Select(s.SelectedID)
	}
}

// Refresh reads the saved state. Reads coalesce, and a read overtaken by a
// change is repeated.
func (s *RuleStore[R, P]) Refresh(showLoading bool, done func()) {
	defer s.publish()
	if showLoading {
		s.Loading = true
	}
	if done != nil {
		s.waiters = append(s.waiters, done)
	}
	if s.refreshing {
		return
	}
	s.refreshing = true
	s.read(s.generation)
}

func (s *RuleStore[R, P]) read(token uint64) {
	target := s.requestedRevision
	runtime.Run(s.rt.Jobs, s.kind.Job+":read", s.backend.GetState, func(next ruleset.State[R], err error) {
		if token != s.generation {
			return
		}
		if err != nil {
			s.Error = err.Error()
			s.finishRefresh()
			return
		}
		s.applySnapshot(next)
		if s.requestedRevision <= next.Revision || s.requestedRevision <= target {
			s.finishRefresh()
			return
		}
		s.read(token)
	})
}

func (s *RuleStore[R, P]) finishRefresh() {
	defer s.publish()
	s.Loading, s.refreshing = false, false
	waiters := s.waiters
	s.waiters = nil
	for _, waiter := range waiters {
		waiter()
	}
}

// Initialize follows changes and loads the state once.
func (s *RuleStore[R, P]) Initialize() {
	if s.off == nil && s.connect != nil {
		generation := s.generation
		s.off = s.connect.Subscribe(func(changed ruleset.Changed) {
			s.rt.Dispatcher.Post(func() {
				if generation == s.generation {
					s.handleChanged(changed.Revision)
				}
			})
		})
	}
	if s.State.Revision < 0 && !s.refreshing {
		s.Refresh(true, nil)
	}
}

func (s *RuleStore[R, P]) handleChanged(revision int64) {
	if revision <= s.State.Revision {
		return
	}
	s.requestedRevision = max(s.requestedRevision, revision)
	s.Refresh(false, nil)
}

// Select shows a rule, drafting it on first use.
func (s *RuleStore[R, P]) Select(id string) {
	defer s.publish()
	if s.drafts[id] == nil {
		saved := s.savedRule(id)
		if saved == nil {
			return
		}
		s.setDraft(id, &RuleDraft[R]{EditorKey: id, Rule: s.CloneRule(*saved), Baseline: saved})
	}
	s.SelectedID = id
}

// Create starts a new disabled rule.
func (s *RuleStore[R, P]) Create(name string) {
	defer s.publish()
	s.draftCounter++
	id := fmt.Sprintf("draft:%d", s.draftCounter)
	rule := s.kind.New(name)
	s.setDraft(id, &RuleDraft[R]{EditorKey: id, Rule: &rule})
	s.SelectedID = id
	s.Error = ""
}

// DraftChanged publishes in-place edits from the active editor. A
// previous form may still be unmounting when a selection is replaced.
func (s *RuleStore[R, P]) DraftChanged(rule *R) {
	if rule != nil && rule == s.SelectedRule() {
		s.Error = ""
		s.publish()
	}
}

// Update replaces the selected draft's content.
func (s *RuleStore[R, P]) Update(rule R) {
	defer s.publish()
	if draft := s.SelectedDraft(); draft != nil && s.meta(draft.Rule).UnavailableReason == "" {
		draft.Rule = s.CloneRule(rule)
		s.Error = ""
	}
}

// Revert restores a draft's saved content.
func (s *RuleStore[R, P]) Revert(id string) {
	defer s.publish()
	if id == "" {
		id = s.SelectedID
	}
	if saved := s.savedRule(id); saved != nil {
		key := id
		if draft := s.drafts[id]; draft != nil {
			key = draft.EditorKey
		}
		s.setDraft(id, &RuleDraft[R]{EditorKey: key, Rule: s.CloneRule(*saved), Baseline: saved})
	} else {
		s.deleteDraft(id)
	}
	s.reconcileSelection()
	s.Error = ""
}

// AcceptConflict keeps a draft's edits over a change made elsewhere.
func (s *RuleStore[R, P]) AcceptConflict(id string) {
	defer s.publish()
	if id == "" {
		id = s.SelectedID
	}
	draft := s.drafts[id]
	if draft == nil {
		return
	}
	rule := s.meta(draft.Rule)
	if saved := s.savedRule(id); saved != nil {
		draft.Baseline = saved
		rule.Enabled = s.meta(saved).Enabled
	} else {
		rule.ID, rule.Enabled, draft.Baseline = "", false, nil
	}
	draft.Conflict = false
}

func (s *RuleStore[R, P]) mutate(mutation RuleMutation[R], operation func(revision int64) (ruleset.State[R], error), after func(ruleset.State[R]), done func(bool)) {
	if s.Busy() || !s.Ready() {
		done(false)
		return
	}
	s.Pending, s.Error = &mutation, ""
	s.publish()
	revision := s.State.Revision
	runtime.Run(s.rt.Jobs, s.kind.Job+":mutate", func(context.Context) (ruleset.State[R], error) {
		return operation(revision)
	}, func(next ruleset.State[R], err error) {
		if err != nil {
			message := err.Error()
			s.Refresh(false, func() {
				s.Error = message
				s.Pending = nil
				s.publish()
				done(false)
			})
			return
		}
		if after != nil {
			after(next)
		}
		s.applySnapshot(next)
		s.reconcileSelection()
		s.Pending = nil
		s.publish()
		done(true)
	})
}

// Save writes a draft.
func (s *RuleStore[R, P]) Save(id string, done func(RuleSaveResult)) {
	if id == "" {
		id = s.SelectedID
	}
	draft := s.drafts[id]
	if s.Busy() || draft == nil || draft.Conflict || !s.Validate(id) {
		done(RuleSaveResult{})
		return
	}
	if !s.dirty(draft) {
		done(RuleSaveResult{Saved: true, RuleID: s.meta(draft.Rule).ID})
		return
	}
	candidate := s.CloneRule(*draft.Rule)
	candidateID := s.meta(candidate).ID
	prior := map[string]bool{}
	for index := range s.State.Rules {
		prior[s.meta(&s.State.Rules[index]).ID] = true
	}
	savedID := ""
	s.mutate(RuleMutation[R]{Kind: RuleMutationSave, ID: id, Candidate: candidate}, func(revision int64) (ruleset.State[R], error) {
		return s.backend.SaveRule(*candidate, revision)
	}, func(next ruleset.State[R]) {
		var saved *R
		for index := range next.Rules {
			rule := &next.Rules[index]
			if ruleID := s.meta(rule).ID; (candidateID != "" && ruleID == candidateID) || (candidateID == "" && !prior[ruleID]) {
				saved = rule
				break
			}
		}
		if saved == nil {
			return
		}
		savedID = s.meta(saved).ID
		s.deleteDraft(id)
		current := saved
		if s.State.Revision > next.Revision {
			current = s.savedRule(savedID)
		}
		edited := !s.kind.Same(*draft.Rule, *candidate)
		nextID := ""
		switch {
		case current != nil:
			nextID = s.meta(current).ID
			editable := draft.Rule
			if !edited && !s.kind.Same(*draft.Rule, *current) {
				editable = s.CloneRule(*current)
			}
			syncRuleMetadata(s.meta(editable), s.meta(current))
			s.setDraft(nextID, &RuleDraft[R]{EditorKey: draft.EditorKey, Rule: editable, Baseline: current, Conflict: edited && !s.kind.Same(*current, *saved)})
		case edited:
			nextID = id
			rule := s.meta(draft.Rule)
			rule.ID, rule.Enabled = "", false
			s.setDraft(id, &RuleDraft[R]{EditorKey: draft.EditorKey, Rule: draft.Rule, Conflict: true})
		}
		if s.SelectedID == id {
			s.SelectedID = nextID
			if s.SelectedID == "" {
				if rows := s.Rows(); len(rows) > 0 {
					s.SelectedID = rows[0].Key
				}
			}
			if s.SelectedID != "" {
				s.Select(s.SelectedID)
			}
		}
	}, func(persisted bool) {
		done(RuleSaveResult{Saved: persisted && savedID != "", RuleID: savedID})
	})
}

// SaveAll writes every dirty draft, stopping at the first failure.
func (s *RuleStore[R, P]) SaveAll(done func(bool)) {
	if s.Busy() {
		done(false)
		return
	}
	ids := s.DirtyIDs()
	var next func(int)
	next = func(index int) {
		if index == len(ids) {
			done(!s.HasDirtyDrafts())
			return
		}
		s.Save(ids[index], func(result RuleSaveResult) {
			if !result.Saved {
				s.Select(ids[index])
				done(false)
				return
			}
			next(index + 1)
		})
	}
	next(0)
}

// DiscardAll restores every dirty draft.
func (s *RuleStore[R, P]) DiscardAll() {
	defer s.publish()
	for _, id := range s.DirtyIDs() {
		if saved := s.savedRule(id); saved != nil {
			s.setDraft(id, &RuleDraft[R]{EditorKey: s.drafts[id].EditorKey, Rule: s.CloneRule(*saved), Baseline: saved})
		} else {
			s.deleteDraft(id)
		}
	}
	s.reconcileSelection()
	s.Error = ""
}

// Remove deletes a rule and its draft.
func (s *RuleStore[R, P]) Remove(id string, done func(bool)) {
	if id == "" {
		id = s.SelectedID
	}
	if s.savedRule(id) == nil {
		s.Revert(id)
		done(true)
		return
	}
	s.mutate(RuleMutation[R]{Kind: RuleMutationDelete, ID: id}, func(revision int64) (ruleset.State[R], error) {
		return s.backend.DeleteRule(id, revision)
	}, func(ruleset.State[R]) { s.deleteDraft(id) }, done)
}

// SetEnabled turns the whole kind on or off.
func (s *RuleStore[R, P]) SetEnabled(enabled bool, done func(bool)) {
	s.mutate(RuleMutation[R]{Kind: RuleMutationEnabled, Enabled: enabled}, func(revision int64) (ruleset.State[R], error) {
		return s.backend.SetEnabled(enabled, revision)
	}, nil, done)
}

// SetRuleEnabled turns one rule on or off.
func (s *RuleStore[R, P]) SetRuleEnabled(id string, enabled bool, done func(bool)) {
	s.mutate(RuleMutation[R]{Kind: RuleMutationRuleEnabled, ID: id, Enabled: enabled}, func(revision int64) (ruleset.State[R], error) {
		return s.backend.SetRuleEnabled(id, enabled, revision)
	}, nil, done)
}

// Reorder arranges the saved rules.
func (s *RuleStore[R, P]) Reorder(ids []string, done func(bool)) {
	ids = slices.Clone(ids)
	s.mutate(RuleMutation[R]{Kind: RuleMutationReorder}, func(revision int64) (ruleset.State[R], error) {
		return s.backend.ReorderRules(ids, revision)
	}, nil, done)
}

// Cleanup stops following changes.
func (s *RuleStore[R, P]) Cleanup() {
	defer s.publish()
	s.generation++
	if s.off != nil {
		s.off()
		s.off = nil
	}
	s.refreshing, s.Loading = false, false
	s.waiters = nil
}
