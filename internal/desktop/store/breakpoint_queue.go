package store

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
)

type BreakpointQueueBackend interface {
	List() (uint64, []breakpointservice.Pending)
	ReadBody(context.Context, uint64) ([]byte, error)
	Resolve(uint64, breakpointservice.Decision) error
	ResolveAll(breakpointservice.Action) error
}
type BreakpointQueryRow struct {
	Enabled bool
	Added   bool
	breakpointservice.QueryParam
}

// BreakpointMessageDraft is the editable copy of one paused exchange. Target
// is the path and query shown in the request line; SyncTarget keeps it and the
// query rows equal.
type BreakpointMessageDraft struct {
	changes
	Original                                       breakpointservice.Pending
	Method, Path, Target                           string
	QueryRows                                      []BreakpointQueryRow
	HeaderRows                                     []logic.EditableRow
	StatusCode                                     int
	BodyType                                       breakpointservice.BodyKind
	BodyText                                       string
	BodyFile                                       *logic.RequestFileValue
	BodyEdited, BodyLoaded, BodyLoading, Resolving bool
	Error                                          string
	nextRowID                                      uint64
	originalBodyText                               string
	initialBodyType                                breakpointservice.BodyKind
	BodyRevision                                   uint64
	fileGuard                                      uint64
	seenTarget, seenRows                           string
}

// Edited publishes an in-place field edit. The request target and the
// query grid call SyncTarget before publishing either side.
func (d *BreakpointMessageDraft) Edited() { d.publish() }

func (d *BreakpointMessageDraft) AddQuery() {
	d.nextRowID++
	d.QueryRows = append(d.QueryRows, BreakpointQueryRow{Enabled: true, Added: true, QueryParam: breakpointservice.QueryParam{RowID: d.nextRowID, HasEquals: true}})
}

func (d *BreakpointMessageDraft) Bodyless() bool {
	return d.Original.Phase == breakpointservice.Response && (d.Original.Method == "HEAD" || d.StatusCode == 204 || d.StatusCode == 304 || d.StatusCode < 200)
}

// newBody reports a body-bearing status on a response paused as 204 or 304.
func (d *BreakpointMessageDraft) newBody() bool {
	return !d.Bodyless() && d.Original.Phase == breakpointservice.Response && (d.Original.StatusCode == 204 || d.Original.StatusCode == 304)
}

// BodyLocked reports that the body cannot be replaced: the method or status
// allows no body, or its bytes were not buffered.
func (d *BreakpointMessageDraft) BodyLocked() bool {
	return d.Bodyless() || !d.newBody() && d.Original.Body.Availability != "available"
}

// InitialBodyType is the body type of the paused body: None when it is empty,
// Text when it can be edited as text, and File (the original) otherwise.
func (d *BreakpointMessageDraft) InitialBodyType() breakpointservice.BodyKind {
	return d.initialBodyType
}

func (d *BreakpointMessageDraft) initialType() breakpointservice.BodyKind {
	body := d.Original.Body
	switch {
	case d.Original.Phase == breakpointservice.Response && (d.Original.Method == "HEAD" || d.Original.StatusCode == 204 || d.Original.StatusCode == 304 || d.Original.StatusCode < 200):
		return breakpointservice.BodyNone
	case body.Availability == "available" && body.Size == 0:
		return breakpointservice.BodyNone
	case body.Editable:
		return breakpointservice.BodyText
	}
	return breakpointservice.BodyFile
}

func (d *BreakpointMessageDraft) RestoreQuery() {
	d.QueryRows = nil
	for _, row := range d.Original.Query {
		d.QueryRows = append(d.QueryRows, BreakpointQueryRow{Enabled: true, QueryParam: row})
		d.nextRowID = max(d.nextRowID, row.RowID)
	}
}

func (d *BreakpointMessageDraft) RestoreHeaders() {
	d.HeaderRows = nil
	for _, h := range d.Original.Headers {
		d.HeaderRows = append(d.HeaderRows, logic.EditableRow{Enabled: true, Key: h.Name, Value: h.Value})
	}
}

// Restore discards only edits; the loaded body snapshot and in-flight read stay
// owned by this draft until it is deselected or resolved. A pending file
// choice is discarded.
func (d *BreakpointMessageDraft) Restore() {
	defer d.publish()
	d.Method, d.Path = d.Original.Method, d.Original.Path
	d.RestoreQuery()
	d.RestoreHeaders()
	d.Target = d.renderTarget()
	d.seenTarget, d.seenRows = d.Target, d.querySignature()
	d.StatusCode = d.Original.StatusCode
	d.initialBodyType = d.initialType()
	d.BodyType, d.BodyText, d.BodyFile, d.BodyEdited, d.Error = d.initialBodyType, d.originalBodyText, nil, false, ""
	d.fileGuard++
	d.BodyRevision++
}

// BeginFileChoice starts choosing a body file. The returned check is true
// only while no later choice, clear, revert, or deselection happened.
func (d *BreakpointMessageDraft) BeginFileChoice() func() bool {
	d.fileGuard++
	seen := d.fileGuard
	return func() bool { return d.fileGuard == seen }
}

// ClearFile discards the chosen body file and any pending choice.
func (d *BreakpointMessageDraft) ClearFile() {
	d.fileGuard++
	d.BodyFile = nil
	d.publish()
}

// sentQuery is the query as it will be sent: enabled rows without blank
// added ones.
func (d *BreakpointMessageDraft) sentQuery() []breakpointservice.QueryParam {
	var query []breakpointservice.QueryParam
	for _, r := range d.QueryRows {
		if r.Enabled && (!r.Added || r.Key != "" || r.Value != "") {
			query = append(query, r.QueryParam)
		}
	}
	return query
}

func (d *BreakpointMessageDraft) renderTarget() string {
	query := d.sentQuery()
	if len(query) == 0 {
		return d.Path
	}
	raw, err := breakpointservice.FormatQuery(d.Original.Query, query)
	if err != nil {
		return d.Target
	}
	return d.Path + "?" + raw
}

func (d *BreakpointMessageDraft) querySignature() string {
	var b strings.Builder
	for _, r := range d.QueryRows {
		fmt.Fprintf(&b, "%t %t %d %q %q %q %t\n", r.Enabled, r.Added, r.RowID, r.Key, r.Value, r.RawSegment, r.HasEquals)
	}
	return b.String()
}

// SyncTarget keeps Target and the query rows equal, whichever was edited.
// Call it after editing the target or a query row. A typed segment
// keeps the ID of the first unused enabled row with the same raw text, so
// untouched segments keep their encoding; disabled and blank added rows stay
// after the typed ones. A path-only edit keeps the query table intact.
func (d *BreakpointMessageDraft) SyncTarget() {
	if d.Original.Phase != breakpointservice.Request {
		return
	}
	queryEdited := false
	if d.Target != d.seenTarget {
		path, query, _ := strings.Cut(d.Target, "?")
		_, previousQuery, _ := strings.Cut(d.seenTarget, "?")
		d.Path = path
		queryEdited = query != previousQuery
		if queryEdited {
			// Consume each segment's row IDs in order, including duplicates,
			// without rescanning the table for every typed segment.
			available := make(map[string][]uint64, len(d.QueryRows))
			var kept []BreakpointQueryRow
			for _, old := range d.QueryRows {
				if !old.Enabled || old.Added && old.Key == "" && old.Value == "" {
					kept = append(kept, old)
				} else if !old.Added {
					available[old.RawSegment] = append(available[old.RawSegment], old.RowID)
				}
			}
			params := breakpointservice.ParseQuery(query)
			typed := make([]BreakpointQueryRow, 0, len(params)+len(kept))
			for _, param := range params {
				if ids := available[param.RawSegment]; len(ids) > 0 {
					param.RowID = ids[0]
					available[param.RawSegment] = ids[1:]
				} else {
					d.nextRowID++
					param.RowID = d.nextRowID
				}
				typed = append(typed, BreakpointQueryRow{Enabled: true, QueryParam: param})
			}
			d.QueryRows = append(typed, kept...)
		}
	}
	rows := d.querySignature()
	if !queryEdited && rows != d.seenRows {
		d.Target = d.renderTarget()
	}
	d.seenTarget, d.seenRows = d.Target, rows
}

func (d *BreakpointMessageDraft) QueryChanged() bool {
	if len(d.QueryRows) != len(d.Original.Query) {
		return true
	}
	for i, row := range d.QueryRows {
		if !row.Enabled || row.Added || row.QueryParam != d.Original.Query[i] {
			return true
		}
	}
	return false
}

func (d *BreakpointMessageDraft) HeadersChanged() bool {
	if len(d.HeaderRows) != len(d.Original.Headers) {
		return true
	}
	for i, row := range d.HeaderRows {
		if !row.Enabled || row.Key != d.Original.Headers[i].Name || row.Value != d.Original.Headers[i].Value {
			return true
		}
	}
	return false
}

func (d *BreakpointMessageDraft) HasChanges() bool {
	return d.Method != d.Original.Method || d.Path != d.Original.Path || d.QueryChanged() || d.HeadersChanged() || d.StatusCode != d.Original.StatusCode ||
		d.BodyType != d.initialBodyType || d.BodyEdited || d.BodyText != d.originalBodyText || d.BodyFile != nil || d.Error != ""
}

// body is the body replacement to send, nil when the body forwards unchanged.
func (d *BreakpointMessageDraft) body() *breakpointservice.BodyReplacement {
	if d.BodyLocked() {
		return nil
	}
	switch d.BodyType {
	case breakpointservice.BodyNone:
		if d.initialBodyType == breakpointservice.BodyNone {
			return nil
		}
	case breakpointservice.BodyText:
		if d.initialBodyType == breakpointservice.BodyText && d.BodyText == d.originalBodyText {
			return nil
		}
		return &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyText, Text: d.BodyText}
	case breakpointservice.BodyFile:
		if d.BodyFile != nil {
			return &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyFile, FilePath: d.BodyFile.Path}
		}
		if d.initialBodyType == breakpointservice.BodyFile {
			return nil
		}
		// Validation reports the missing choice where other errors show.
		return &breakpointservice.BodyReplacement{Kind: breakpointservice.BodyFile}
	}
	return &breakpointservice.BodyReplacement{Kind: d.BodyType}
}

func (d *BreakpointMessageDraft) Decision(action breakpointservice.Action) breakpointservice.Decision {
	decision := breakpointservice.Decision{Action: action, Body: d.body()}
	var headers []breakpointservice.HeaderField
	for _, r := range d.HeaderRows {
		if r.Enabled && r.Key != "" {
			headers = append(headers, breakpointservice.HeaderField{Name: r.Key, Value: r.Value})
		}
	}
	if !slices.Equal(headers, d.Original.Headers) {
		decision.Headers = &headers
	}
	if d.Original.Phase == breakpointservice.Request {
		if d.Method != d.Original.Method {
			method := d.Method
			decision.Method = &method
		}
		if d.Path != d.Original.Path {
			path := d.Path
			decision.Path = &path
		}
		if query := d.sentQuery(); !slices.Equal(query, d.Original.Query) {
			decision.Query = &query
		}
	} else if d.StatusCode != d.Original.StatusCode {
		status := d.StatusCode
		decision.StatusCode = &status
	}
	return decision
}

// BreakpointQueueStore is main-thread state. Service event subscribers only
// post to its dispatcher; all body I/O and validation run as cancelable jobs.
type BreakpointQueueStore struct {
	changes
	subscription              uint64
	rt                        Runtime
	backend                   BreakpointQueueBackend
	pending                   Topic[breakpointservice.QueueChanged]
	skips                     Topic[breakpointservice.Skipped]
	off                       []func()
	Revision                  uint64
	Items                     []breakpointservice.Pending
	SelectedID                uint64
	Drafts                    map[uint64]*BreakpointMessageDraft
	Error                     string
	BulkBusy, CapacityWarning bool
	OnCountChanged            func(previous, current int)
	OnSkipped                 func(breakpointservice.Skipped)
	initialized               bool
	capacity                  breakpointservice.QueueChanged
}

func NewBreakpointQueueStore(rt Runtime, backend BreakpointQueueBackend, changes Topic[breakpointservice.QueueChanged], skips Topic[breakpointservice.Skipped]) *BreakpointQueueStore {
	return &BreakpointQueueStore{rt: rt, backend: backend, pending: changes, skips: skips, Drafts: map[uint64]*BreakpointMessageDraft{}}
}

func (s *BreakpointQueueStore) Initialize() {
	if s.initialized {
		return
	}
	s.initialized = true
	generation := s.subscription
	if s.pending != nil {
		s.off = append(s.off, s.pending.Subscribe(func(event breakpointservice.QueueChanged) {
			s.rt.Dispatcher.Post(func() {
				if !s.initialized || generation != s.subscription {
					return
				}
				if event.QueueRevision >= s.capacity.QueueRevision {
					s.capacity = event
					if event.Occupied < breakpointservice.MaxPausedExchanges && s.CapacityWarning {
						s.CapacityWarning = false
						s.publish()
					}
				}
				if event.QueueRevision > s.Revision {
					s.Refresh()
				}
			})
		}))
	}
	if s.skips != nil {
		s.off = append(s.off, s.skips.Subscribe(func(event breakpointservice.Skipped) {
			s.rt.Dispatcher.Post(func() {
				if !s.initialized || generation != s.subscription {
					return
				}
				// The broker deduplicates full-queue warnings. A late warning must
				// not restore the capacity indicator after a newer drain event.
				if event.Execution.Reason == breakpointservice.SkipQueueFull {
					if event.QueueRevision >= s.capacity.QueueRevision {
						s.capacity = breakpointservice.QueueChanged{QueueRevision: event.QueueRevision, Occupied: breakpointservice.MaxPausedExchanges}
					}
					if warn := s.capacity.Occupied >= breakpointservice.MaxPausedExchanges; warn != s.CapacityWarning {
						s.CapacityWarning = warn
						s.publish()
					}
				}
				if s.OnSkipped != nil {
					s.OnSkipped(event)
				}
			})
		}))
	}
	s.Refresh()
}
func (s *BreakpointQueueStore) Refresh() {
	backend := s.backend
	type snapshot struct {
		revision uint64
		items    []breakpointservice.Pending
	}
	runtime.Run(s.rt.Jobs, "breakpoint-queue:list", func(context.Context) (snapshot, error) {
		rev, items := backend.List()
		return snapshot{rev, items}, nil
	}, func(value snapshot, err error) {
		if err != nil {
			s.Error = err.Error()
			s.publish()
			return
		}
		s.apply(value.revision, value.items)
	})
}
func (s *BreakpointQueueStore) apply(revision uint64, items []breakpointservice.Pending) {
	if revision < s.Revision {
		return
	}
	previous := len(s.Items)
	s.Revision, s.Items = revision, items
	keep := make(map[uint64]bool, len(items))
	for _, item := range items {
		keep[item.PauseID] = true
		if s.Drafts[item.PauseID] == nil {
			d := &BreakpointMessageDraft{Original: item}
			d.Restore()
			s.Drafts[item.PauseID] = d
		}
	}
	for id := range s.Drafts {
		if !keep[id] {
			delete(s.Drafts, id)
		}
	}
	if !keep[s.SelectedID] {
		s.SelectedID = 0
		s.rt.Jobs.Cancel("breakpoint-queue:body")
		if len(items) > 0 {
			s.selectItem(items[0].PauseID)
		}
	}
	s.publish()
	if s.OnCountChanged != nil && previous != len(items) {
		s.OnCountChanged(previous, len(items))
	}
}
func (s *BreakpointQueueStore) Selected() *BreakpointMessageDraft {
	s.Observe()
	return s.Drafts[s.SelectedID]
}
func (s *BreakpointQueueStore) Select(id uint64) {
	if d := s.Drafts[id]; d == nil || s.SelectedID == id && (d.BodyLoaded || d.BodyLoading) {
		return
	}
	s.selectItem(id)
	s.publish()
}

func (s *BreakpointQueueStore) selectItem(id uint64) {
	if s.Drafts[id] == nil {
		return
	}
	if s.SelectedID != id {
		if old := s.Selected(); old != nil {
			// A pending file choice belongs to the selection it started in.
			old.fileGuard++
			if !old.BodyEdited {
				old.BodyText = ""
				old.originalBodyText = ""
				old.BodyLoaded = false
				old.BodyLoading = false
			}
		}
		s.rt.Jobs.Cancel("breakpoint-queue:body")
		s.SelectedID = id
	}
	d := s.Selected()
	if d.BodyLoaded || d.BodyLoading {
		return
	}
	// Only nonempty text bodies are read; empty and non-text bytes never enter the interface.
	if d.InitialBodyType() != breakpointservice.BodyText {
		d.BodyLoaded = true
		return
	}
	d.BodyLoading = true
	backend := s.backend
	runtime.Run(s.rt.Jobs, "breakpoint-queue:body", func(ctx context.Context) ([]byte, error) { return backend.ReadBody(ctx, id) }, func(data []byte, err error) {
		if s.SelectedID != id || s.Drafts[id] != d {
			return
		}
		defer s.publish()
		defer d.publish()
		d.BodyLoading = false
		if err != nil {
			d.Error = err.Error()
			return
		}
		d.BodyLoaded = true
		d.originalBodyText = string(data)
		d.BodyText = d.originalBodyText
	})
}
func (s *BreakpointQueueStore) Resolve(action breakpointservice.Action) {
	d, id := s.Selected(), s.SelectedID
	if d == nil || d.Resolving || s.BulkBusy {
		return
	}
	d.SyncTarget()
	decision, backend := d.Decision(action), s.backend
	d.Error, d.Resolving = "", true
	d.publish()
	s.publish()
	runtime.Run(s.rt.Jobs, fmt.Sprintf("breakpoint-queue:resolve:%d", id), func(context.Context) (bool, error) { return true, backend.Resolve(id, decision) }, func(_ bool, err error) {
		if s.Drafts[id] == d {
			d.Resolving = false
			if err != nil {
				d.Error = err.Error()
			}
			d.publish()
			s.publish()
		}
		s.Refresh()
	})
}
func (s *BreakpointQueueStore) ResolveAll(action breakpointservice.Action, done func(bool)) {
	if s.BulkBusy {
		if done != nil {
			done(false)
		}
		return
	}
	s.BulkBusy = true
	s.publish()
	backend := s.backend
	type snapshot struct {
		revision uint64
		items    []breakpointservice.Pending
	}
	runtime.Run(s.rt.Jobs, "breakpoint-queue:bulk", func(context.Context) (snapshot, error) {
		if err := backend.ResolveAll(action); err != nil {
			return snapshot{}, err
		}
		revision, items := backend.List()
		return snapshot{revision, items}, nil
	}, func(next snapshot, err error) {
		s.BulkBusy = false
		if err != nil {
			s.Error = err.Error()
		}
		if err == nil && next.revision >= s.Revision {
			s.apply(next.revision, next.items)
		} else {
			s.publish()
		}
		if done != nil {
			done(err == nil)
		}
	})
}
func (s *BreakpointQueueStore) SelectTraffic(generation, id uint64) bool {
	for _, item := range s.Items {
		if ref := item.Traffic; ref != nil && ref.CaptureGeneration == generation && ref.TrafficID == id {
			s.Select(item.PauseID)
			return true
		}
	}
	return false
}
func (s *BreakpointQueueStore) Cleanup() {
	s.initialized = false
	s.subscription++
	for _, off := range s.off {
		off()
	}
	s.off = nil
	s.rt.Jobs.CancelPrefix("breakpoint-queue:")
	clear(s.Drafts)
	s.Items = nil
	s.SelectedID = 0
	s.BulkBusy = false
	s.publish()
}
