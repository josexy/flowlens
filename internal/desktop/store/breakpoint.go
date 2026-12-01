package store

import (
	"context"
	"fmt"
	"slices"

	"github.com/josexy/flowlens/internal/desktop/runtime"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
)

// Rule types of the breakpoint service.
type (
	BreakpointRule  = breakpointservice.Rule
	BreakpointState = breakpointservice.State
)

const (
	jobBreakpointRead   = "breakpoint:read"
	jobBreakpointMutate = "breakpoint:mutate"
)

// Kinds of pending mutation.
const (
	BreakpointMutationSave        = "save"
	BreakpointMutationDelete      = "delete"
	BreakpointMutationRuleEnabled = "ruleEnabled"
	BreakpointMutationEnabled     = "enabled"
	BreakpointMutationReorder     = "reorder"
)

// BreakpointBackend reads and changes breakpoint rules.
type BreakpointBackend interface {
	GetState(ctx context.Context) (BreakpointState, error)
	SaveRule(rule BreakpointRule, expectedRevision int64) (BreakpointState, error)
	DeleteRule(id string, expectedRevision int64) (BreakpointState, error)
	SetRuleEnabled(id string, enabled bool, expectedRevision int64) (BreakpointState, error)
	SetEnabled(enabled bool, expectedRevision int64) (BreakpointState, error)
	ReorderRules(ids []string, expectedRevision int64) (BreakpointState, error)
	DisableAndResolveAll(action breakpointservice.Action, expectedRevision int64) (BreakpointState, error)
}

// BreakpointFieldErrors names the problems of a rule's fields.
type BreakpointFieldErrors struct {
	Name, URLPattern, Phase string
}

// Empty reports whether no field has a problem.
func (e BreakpointFieldErrors) Empty() bool {
	return e.Name == "" && e.URLPattern == "" && e.Phase == ""
}

// First returns one of the problems.
func (e BreakpointFieldErrors) First() string {
	if e.Name != "" {
		return e.Name
	}
	if e.URLPattern != "" {
		return e.URLPattern
	}
	return e.Phase
}

// BreakpointDraft is an edited copy of a rule.
type BreakpointDraft struct {
	EditorKey           string
	Rule                *BreakpointRule
	Baseline            *BreakpointRule
	Conflict            bool
	ValidationAttempted bool
}

// Dirty reports whether the draft differs from the saved rule.
func (d *BreakpointDraft) Dirty() bool {
	return d.Baseline == nil || !SameBreakpointRuleContent(*d.Rule, *d.Baseline)
}

// BreakpointMutation is the write in progress.
type BreakpointMutation struct {
	Kind, ID  string
	Candidate *BreakpointRule
	Enabled   bool
}

// BreakpointRow is one row of the rule list.
type BreakpointRow struct {
	Key   string
	Rule  *BreakpointRule
	Saved *BreakpointRule
}

// BreakpointSaveResult tells how a save went.
type BreakpointSaveResult struct {
	Saved  bool
	RuleID string
}

// BreakpointStore holds breakpoint rules and their drafts.
type BreakpointStore struct {
	rt      Runtime
	backend BreakpointBackend
	connect Topic[breakpointservice.Changed]

	State      BreakpointState
	SelectedID string
	Loading    bool
	Pending    *BreakpointMutation
	Error      string

	drafts     map[string]*BreakpointDraft
	draftOrder []string

	off               func()
	refreshing        bool
	waiters           []func()
	requestedRevision int64
	generation        uint64
	draftCounter      int
}

// NewBreakpointStore returns an unloaded store that follows changes, when
// connect is set.
func NewBreakpointStore(rt Runtime, backend BreakpointBackend, connect Topic[breakpointservice.Changed]) *BreakpointStore {
	return &BreakpointStore{rt: rt, backend: backend, connect: connect, State: BreakpointState{Revision: -1}, drafts: map[string]*BreakpointDraft{}, requestedRevision: -1}
}

func validateBreakpointRuleFields(rule *BreakpointRule) BreakpointFieldErrors {
	var errors BreakpointFieldErrors
	switch {
	case isBlank(rule.Name):
		errors.Name = RuleErrorNameRequired
	case len(rule.Name) > maxRuleNameBytes:
		errors.Name = RuleErrorNameTooLong
	}
	switch {
	case isBlank(rule.URLPattern):
		errors.URLPattern = RuleErrorURLRequired
	case len(rule.URLPattern) > maxRulePatternBytes:
		errors.URLPattern = RuleErrorURLTooLong
	}
	if !rule.BreakRequest && !rule.BreakResponse {
		errors.Phase = "phase_required"
	}
	return errors
}

// CloneBreakpointRule copies a rule's editable containers; strings are shared.
func CloneBreakpointRule(rule BreakpointRule) *BreakpointRule { clone := rule; return &clone }
func SameBreakpointRuleContent(a, b BreakpointRule) bool {
	return a.Name == b.Name && a.URLPattern == b.URLPattern && a.BreakRequest == b.BreakRequest && a.BreakResponse == b.BreakResponse
}

func (s *BreakpointStore) savedRule(id string) *BreakpointRule {
	for index := range s.State.Rules {
		if s.State.Rules[index].ID == id {
			return &s.State.Rules[index]
		}
	}
	return nil
}

func (s *BreakpointStore) setDraft(key string, draft *BreakpointDraft) {
	if _, ok := s.drafts[key]; !ok {
		s.draftOrder = append(s.draftOrder, key)
	}
	s.drafts[key] = draft
}

func (s *BreakpointStore) deleteDraft(key string) {
	if _, ok := s.drafts[key]; ok {
		delete(s.drafts, key)
		s.draftOrder = slices.DeleteFunc(s.draftOrder, func(candidate string) bool { return candidate == key })
	}
}

// SelectedDraft returns the draft on show.
func (s *BreakpointStore) SelectedDraft() *BreakpointDraft { return s.drafts[s.SelectedID] }

// SelectedRule returns the rule on show.
func (s *BreakpointStore) SelectedRule() *BreakpointRule {
	if draft := s.SelectedDraft(); draft != nil {
		return draft.Rule
	}
	return nil
}

// Draft returns a draft by key.
func (s *BreakpointStore) Draft(id string) *BreakpointDraft { return s.drafts[id] }

// Busy reports whether a write is in progress.
func (s *BreakpointStore) Busy() bool { return s.Pending != nil }

// Ready reports whether the saved rules have loaded.
func (s *BreakpointStore) Ready() bool { return s.State.Revision >= 0 }

// IsDirty reports whether a draft has unsaved edits.
func (s *BreakpointStore) IsDirty(id string) bool {
	draft := s.drafts[id]
	return draft != nil && draft.Dirty()
}

// DirtyIDs lists the drafts with unsaved edits.
func (s *BreakpointStore) DirtyIDs() []string {
	var ids []string
	for _, key := range s.draftOrder {
		if s.drafts[key].Dirty() {
			ids = append(ids, key)
		}
	}
	return ids
}

// HasDirtyDrafts reports whether any draft has unsaved edits.
func (s *BreakpointStore) HasDirtyDrafts() bool {
	return slices.ContainsFunc(s.draftOrder, func(key string) bool { return s.drafts[key].Dirty() })
}

// Rows lists the saved rules, then the unsaved drafts.
func (s *BreakpointStore) Rows() []BreakpointRow {
	rows := make([]BreakpointRow, 0, len(s.State.Rules)+len(s.draftOrder))
	for index := range s.State.Rules {
		saved := &s.State.Rules[index]
		row := BreakpointRow{Key: saved.ID, Rule: saved, Saved: saved}
		if draft := s.drafts[saved.ID]; draft != nil {
			row.Rule = draft.Rule
		}
		rows = append(rows, row)
	}
	for _, key := range s.draftOrder {
		if s.savedRule(key) == nil {
			rows = append(rows, BreakpointRow{Key: key, Rule: s.drafts[key].Rule})
		}
	}
	return rows
}

// FieldErrors returns a draft's problems once validation has been tried.
func (s *BreakpointStore) FieldErrors(id string) BreakpointFieldErrors {
	if draft := s.drafts[id]; draft != nil && draft.ValidationAttempted {
		return validateBreakpointRuleFields(draft.Rule)
	}
	return BreakpointFieldErrors{}
}

// Validate checks a draft and marks it as checked.
func (s *BreakpointStore) Validate(id string) bool {
	draft := s.drafts[id]
	if draft == nil {
		return false
	}
	draft.ValidationAttempted = true
	s.Error = ""
	return s.FieldErrors(id).Empty()
}

func syncBreakpointRuleMetadata(rule *BreakpointRule, saved *BreakpointRule) {
	rule.ID, rule.Enabled, rule.CreatedAt, rule.UpdatedAt, rule.UnavailableReason = saved.ID, saved.Enabled, saved.CreatedAt, saved.UpdatedAt, saved.UnavailableReason
}

func (s *BreakpointStore) applySnapshot(next BreakpointState) {
	if next.Revision <= s.State.Revision {
		return
	}
	saved := map[string]*BreakpointRule{}
	for index := range next.Rules {
		saved[next.Rules[index].ID] = &next.Rules[index]
	}
	for _, key := range slices.Clone(s.draftOrder) {
		draft := s.drafts[key]
		if draft.Rule.ID == "" {
			continue
		}
		current := saved[key]
		saving := s.Pending != nil && s.Pending.Kind == BreakpointMutationSave && s.Pending.ID == key
		// Our own change event can arrive before the save returns. Keep the
		// editor stable and let the response acknowledge the content.
		if saving && current != nil && SameBreakpointRuleContent(*current, *s.Pending.Candidate) {
			syncBreakpointRuleMetadata(draft.Rule, current)
			continue
		}
		switch {
		case !draft.Dirty() && !saving:
			switch {
			case current != nil && SameBreakpointRuleContent(*draft.Rule, *current):
				syncBreakpointRuleMetadata(draft.Rule, current)
				draft.Baseline, draft.Conflict = current, false
			case current != nil:
				s.drafts[key] = &BreakpointDraft{EditorKey: draft.EditorKey, Rule: CloneBreakpointRule(*current), Baseline: current}
			default:
				s.deleteDraft(key)
			}
		case current == nil || draft.Baseline == nil || !SameBreakpointRuleContent(*current, *draft.Baseline):
			draft.Conflict = true
		default:
			draft.Rule.Enabled = current.Enabled
		}
	}
	s.State = next
	s.reconcileSelection()
}

func (s *BreakpointStore) reconcileSelection() {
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
func (s *BreakpointStore) Refresh(showLoading bool, done func()) {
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

func (s *BreakpointStore) read(token uint64) {
	target := s.requestedRevision
	runtime.Run(s.rt.Jobs, jobBreakpointRead, s.backend.GetState, func(next BreakpointState, err error) {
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

func (s *BreakpointStore) finishRefresh() {
	s.Loading, s.refreshing = false, false
	waiters := s.waiters
	s.waiters = nil
	for _, waiter := range waiters {
		waiter()
	}
}

// Initialize follows changes and loads the state once.
func (s *BreakpointStore) Initialize() {
	if s.off == nil && s.connect != nil {
		s.off = s.connect.Subscribe(func(changed breakpointservice.Changed) {
			s.rt.Dispatcher.Post(func() { s.handleChanged(changed.Revision) })
		})
	}
	if s.State.Revision < 0 && !s.refreshing {
		s.Refresh(true, nil)
	}
}

func (s *BreakpointStore) handleChanged(revision int64) {
	if revision <= s.State.Revision {
		return
	}
	s.requestedRevision = max(s.requestedRevision, revision)
	s.Refresh(false, nil)
}

// Select shows a rule, drafting it on first use.
func (s *BreakpointStore) Select(id string) {
	if s.drafts[id] == nil {
		saved := s.savedRule(id)
		if saved == nil {
			return
		}
		s.setDraft(id, &BreakpointDraft{EditorKey: id, Rule: CloneBreakpointRule(*saved), Baseline: saved})
	}
	s.SelectedID = id
}

// Create starts a new disabled rule.
func (s *BreakpointStore) Create(name string) {
	s.draftCounter++
	id := fmt.Sprintf("draft:%d", s.draftCounter)
	rule := &BreakpointRule{Name: name, URLPattern: "*://api.example.com/*", BreakRequest: true}
	s.setDraft(id, &BreakpointDraft{EditorKey: id, Rule: rule})
	s.SelectedID = id
	s.Error = ""
}

// Update replaces the selected draft's content.
func (s *BreakpointStore) Update(rule BreakpointRule) {
	if draft := s.SelectedDraft(); draft != nil && draft.Rule.UnavailableReason == "" {
		draft.Rule = CloneBreakpointRule(rule)
		s.Error = ""
	}
}

// Revert restores a draft's saved content.
func (s *BreakpointStore) Revert(id string) {
	if id == "" {
		id = s.SelectedID
	}
	if saved := s.savedRule(id); saved != nil {
		key := id
		if draft := s.drafts[id]; draft != nil {
			key = draft.EditorKey
		}
		s.setDraft(id, &BreakpointDraft{EditorKey: key, Rule: CloneBreakpointRule(*saved), Baseline: saved})
	} else {
		s.deleteDraft(id)
	}
	s.reconcileSelection()
	s.Error = ""
}

// AcceptConflict keeps a draft's edits over a change made elsewhere.
func (s *BreakpointStore) AcceptConflict(id string) {
	if id == "" {
		id = s.SelectedID
	}
	draft := s.drafts[id]
	if draft == nil {
		return
	}
	if saved := s.savedRule(id); saved != nil {
		draft.Baseline = saved
		draft.Rule.Enabled = saved.Enabled
	} else {
		draft.Rule.ID, draft.Rule.Enabled, draft.Baseline = "", false, nil
	}
	draft.Conflict = false
}

func (s *BreakpointStore) mutate(mutation BreakpointMutation, operation func(revision int64) (BreakpointState, error), after func(BreakpointState), done func(bool)) {
	if s.Busy() || !s.Ready() {
		done(false)
		return
	}
	s.Pending, s.Error = &mutation, ""
	revision := s.State.Revision
	runtime.Run(s.rt.Jobs, jobBreakpointMutate, func(context.Context) (BreakpointState, error) {
		return operation(revision)
	}, func(next BreakpointState, err error) {
		if err != nil {
			message := err.Error()
			s.Refresh(false, func() {
				s.Error = message
				s.Pending = nil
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
		done(true)
	})
}

// Save writes a draft.
func (s *BreakpointStore) Save(id string, done func(BreakpointSaveResult)) {
	if id == "" {
		id = s.SelectedID
	}
	draft := s.drafts[id]
	if s.Busy() || draft == nil || draft.Conflict || !s.Validate(id) {
		done(BreakpointSaveResult{})
		return
	}
	if !draft.Dirty() {
		done(BreakpointSaveResult{Saved: true, RuleID: draft.Rule.ID})
		return
	}
	candidate := CloneBreakpointRule(*draft.Rule)
	prior := map[string]bool{}
	for index := range s.State.Rules {
		prior[s.State.Rules[index].ID] = true
	}
	savedID := ""
	s.mutate(BreakpointMutation{Kind: BreakpointMutationSave, ID: id, Candidate: candidate}, func(revision int64) (BreakpointState, error) {
		return s.backend.SaveRule(*candidate, revision)
	}, func(next BreakpointState) {
		var saved *BreakpointRule
		for index := range next.Rules {
			rule := &next.Rules[index]
			if (candidate.ID != "" && rule.ID == candidate.ID) || (candidate.ID == "" && !prior[rule.ID]) {
				saved = rule
				break
			}
		}
		if saved == nil {
			return
		}
		savedID = saved.ID
		s.deleteDraft(id)
		current := saved
		if s.State.Revision > next.Revision {
			current = s.savedRule(saved.ID)
		}
		edited := !SameBreakpointRuleContent(*draft.Rule, *candidate)
		nextID := ""
		switch {
		case current != nil:
			nextID = current.ID
			editable := draft.Rule
			if !edited && !SameBreakpointRuleContent(*draft.Rule, *current) {
				editable = CloneBreakpointRule(*current)
			}
			syncBreakpointRuleMetadata(editable, current)
			s.setDraft(current.ID, &BreakpointDraft{EditorKey: draft.EditorKey, Rule: editable, Baseline: current, Conflict: edited && !SameBreakpointRuleContent(*current, *saved)})
		case edited:
			nextID = id
			draft.Rule.ID, draft.Rule.Enabled = "", false
			s.setDraft(id, &BreakpointDraft{EditorKey: draft.EditorKey, Rule: draft.Rule, Conflict: true})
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
		done(BreakpointSaveResult{Saved: persisted && savedID != "", RuleID: savedID})
	})
}

// SaveAll writes every dirty draft, stopping at the first failure.
func (s *BreakpointStore) SaveAll(done func(bool)) {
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
		s.Save(ids[index], func(result BreakpointSaveResult) {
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
func (s *BreakpointStore) DiscardAll() {
	for _, id := range s.DirtyIDs() {
		if saved := s.savedRule(id); saved != nil {
			s.setDraft(id, &BreakpointDraft{EditorKey: s.drafts[id].EditorKey, Rule: CloneBreakpointRule(*saved), Baseline: saved})
		} else {
			s.deleteDraft(id)
		}
	}
	s.reconcileSelection()
	s.Error = ""
}

// Remove deletes a rule and its draft.
func (s *BreakpointStore) Remove(id string, done func(bool)) {
	if id == "" {
		id = s.SelectedID
	}
	if s.savedRule(id) == nil {
		s.Revert(id)
		done(true)
		return
	}
	s.mutate(BreakpointMutation{Kind: BreakpointMutationDelete, ID: id}, func(revision int64) (BreakpointState, error) {
		return s.backend.DeleteRule(id, revision)
	}, func(BreakpointState) { s.deleteDraft(id) }, done)
}

// SetEnabled turns all breakpoints on or off.
func (s *BreakpointStore) SetEnabled(enabled bool, done func(bool)) {
	s.mutate(BreakpointMutation{Kind: BreakpointMutationEnabled, Enabled: enabled}, func(revision int64) (BreakpointState, error) {
		return s.backend.SetEnabled(enabled, revision)
	}, nil, done)
}

// SetRuleEnabled turns one rule on or off.
func (s *BreakpointStore) SetRuleEnabled(id string, enabled bool, done func(bool)) {
	s.mutate(BreakpointMutation{Kind: BreakpointMutationRuleEnabled, ID: id, Enabled: enabled}, func(revision int64) (BreakpointState, error) {
		return s.backend.SetRuleEnabled(id, enabled, revision)
	}, nil, done)
}

// Reorder arranges the saved rules.
func (s *BreakpointStore) Reorder(ids []string, done func(bool)) {
	s.mutate(BreakpointMutation{Kind: BreakpointMutationReorder}, func(revision int64) (BreakpointState, error) {
		return s.backend.ReorderRules(ids, revision)
	}, nil, done)
}

// Cleanup stops following changes.
func (s *BreakpointStore) Cleanup() {
	s.generation++
	if s.off != nil {
		s.off()
		s.off = nil
	}
	s.refreshing, s.Loading = false, false
	s.waiters = nil
}

func (s *BreakpointStore) DisableAndExecuteAll(done func(bool)) {
	s.mutate(BreakpointMutation{Kind: BreakpointMutationEnabled}, func(revision int64) (BreakpointState, error) {
		return s.backend.DisableAndResolveAll(breakpointservice.Execute, revision)
	}, nil, done)
}
