package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/pkg/logger"
	historyservice "github.com/josexy/flowlens/internal/services/history_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

const (
	jobHistoryList   = "history:list"
	jobHistoryLoad   = "history:load"
	jobHistoryDetail = "history:detail"
	jobHistoryBody   = "history:body"
	jobHistoryAction = "history:action:"
	jobHistoryDelete = "history:delete"
	jobHistoryRename = "history:rename"
	jobHistoryClear  = "history:clear"
	jobHistoryImport = "history:import"
)

// HistoryBackend is the history service as the stores use it.
type HistoryBackend interface {
	ListHistoryKeys() ([]*proxyservice.HistoryMetadata, error)
	// ListHistoryEntries transfers exclusive ownership of its result backing
	// array on success. The backend retains no mutable access to the array;
	// published summary records are immutable.
	ListHistoryEntries(ctx context.Context, key string) ([]*logic.TrafficEntry, error)
	GetHistoryEntry(ctx context.Context, key string, id uint64) (*proxyservice.TrafficEntry, error)
	InspectHistoryBody(ctx context.Context, key string, id uint64) (*proxyservice.TrafficBodyView, error)
	GetHistoryDetail(ctx context.Context, key string, id uint64) (historyservice.HistoryDetail, error)
	DeleteHistory(key string) error
	RenameHistory(ctx context.Context, key, alias string) (*proxyservice.HistoryMetadata, error)
	ClearHistories() error
	ImportHAR(ctx context.Context, request historyservice.HARImportRequest) (proxyservice.HARImportResult, error)
}

// HistoryTraffic holds the entries of the opened history.
type HistoryTraffic struct {
	trafficChanges
	detailTransition
	rt      Runtime
	backend HistoryBackend

	Key             string
	Entries         []*logic.TrafficEntry
	EntriesVersion  uint64
	Selected        *logic.TrafficEntry
	DetailEntry     *logic.TrafficEntry
	DetailLoading   bool
	SelectedCount   int
	BodyView        *proxyservice.TrafficBodyView
	BodyViewVersion uint64
	BodyViewLoading bool
	ShowDetailPanel bool
	Highlights      map[uint64]string
	PendingFocusID  uint64
	// OnReset releases views of the previous history without waiting for a frame.
	OnReset func()

	jobSuffix     string
	bodyToken     uint64
	bodySequence  uint64
	bodyRequested bool
	bodyAttempted bool
	clock         Clock
}

func (t *HistoryTraffic) setBodyView(view *proxyservice.TrafficBodyView) {
	t.BodyView = view
	t.BodyViewVersion++
}

func (t *HistoryTraffic) clearBody() {
	t.deferred = false
	t.CommitDetail()
	t.resetBody()
}

func (t *HistoryTraffic) resetBody() {
	if t.rt.Jobs != nil {
		t.rt.Jobs.Cancel(jobHistoryDetail + t.jobSuffix)
		t.rt.Jobs.Cancel(jobHistoryBody + t.jobSuffix)
	}
	t.DetailEntry = nil
	t.DetailLoading = false
	t.bodyRequested, t.bodyAttempted = false, false
	t.bodyToken++
	if t.BodyView != nil {
		t.setBodyView(nil)
	}
	t.BodyViewLoading = false
	if t.retained == nil && t.OnDetailReset != nil {
		t.OnDetailReset()
	}
}

func (t *HistoryTraffic) retainDetail() {
	if t.retained != nil || t.DetailEntry == nil || !t.ShowDetailPanel {
		return
	}
	t.retained = &DetailSnapshot{Entry: t.DetailEntry, Body: t.BodyView, Version: t.BodyViewVersion, Loading: t.BodyViewLoading}
	if t.clock == nil {
		t.clock = dispatcherClock{dispatcher: t.rt.Dispatcher}
	}
	t.startDeadline(t.clock)
}

// DeferDetail moves the selection immediately. Further arrows share the
// original transition deadline and never read an intermediate record.
func (t *HistoryTraffic) DeferDetail(entry *logic.TrafficEntry) {
	t.Selected = entry
	if t.deferred {
		return
	}
	t.deferred = true
	t.retainDetail()
	t.resetBody()
	t.detailChanges.publish()
}

// Select makes entry the selected one; nil closes the detail panel.
func (t *HistoryTraffic) Select(entry *logic.TrafficEntry) {
	defer t.detailChanges.publish()
	var previous uint64
	if t.Selected != nil {
		previous = t.Selected.ID
	}
	t.Selected = entry
	if entry == nil {
		t.clearBody()
		t.ShowDetailPanel = false
		return
	}
	if previous != entry.ID {
		t.retainDetail()
		t.resetBody()
	}
	t.loadDetail()
}

// SetShowDetailPanel opens or closes the detail panel.
func (t *HistoryTraffic) SetShowDetailPanel(show bool) {
	defer t.detailChanges.publish()
	t.ShowDetailPanel = show
	if !show {
		t.rt.releaseTrafficMemory(0, t.BodyView)
		t.clearBody()
		return
	}
	t.loadDetail()
}

func (t *HistoryTraffic) loadDetail() {
	t.deferred = false
	entry := t.Selected
	if entry == nil || !t.ShowDetailPanel || t.Key == "" {
		return
	}
	if t.DetailEntry != nil || t.DetailLoading {
		return
	}
	t.bodyToken++
	token, key, id := t.bodyToken, t.Key, entry.ID
	t.DetailLoading = true
	runtime.Run(t.rt.Jobs, jobHistoryDetail+t.jobSuffix, func(ctx context.Context) (*proxyservice.TrafficEntry, error) {
		return t.backend.GetHistoryEntry(ctx, key, id)
	}, func(detail *proxyservice.TrafficEntry, err error) {
		if token != t.bodyToken {
			return
		}
		defer t.detailChanges.publish()
		t.DetailLoading = false
		if err == nil && (detail == nil || detail.ID != id) {
			err = fmt.Errorf("history detail %d was not returned", id)
		}
		if err != nil {
			logger.G().Errorf("Failed to get history traffic entry: %v", err)
			t.ReleaseRetainedDetail()
			return
		}
		t.DetailEntry = detail
		if t.bodyRequested {
			t.RequestBody()
		}
	})
}

// RequestBody is a guarded demand signal from a body-dependent inspection pane.
// Redraws neither duplicate an in-flight request nor retry a failed read.
func (t *HistoryTraffic) RequestBody() {
	if t.Selected == nil || !t.ShowDetailPanel || t.Key == "" || t.Selected.Type == "tcp" {
		return
	}
	t.bodyRequested = true
	if t.DetailEntry == nil || t.BodyView != nil || t.bodyAttempted {
		return
	}
	t.bodyAttempted, t.BodyViewLoading = true, true
	defer t.detailChanges.publish()
	token, key, id := t.bodyToken, t.Key, t.Selected.ID
	runtime.Run(t.rt.Jobs, jobHistoryBody+t.jobSuffix, func(ctx context.Context) (*proxyservice.TrafficBodyView, error) {
		return t.backend.InspectHistoryBody(ctx, key, id)
	}, func(body *proxyservice.TrafficBodyView, err error) {
		if token != t.bodyToken {
			return
		}
		defer t.detailChanges.publish()
		t.BodyViewLoading = false
		if err == nil && body == nil {
			err = fmt.Errorf("history body %d was not returned", id)
		}
		if err != nil {
			logger.G().Errorf("Failed to get history traffic body view: %v", err)
			t.ReleaseRetainedDetail()
			return
		}
		t.setBodyView(body)
	})
}

// GetEntry loads complete action inputs without adding them to the row list.
func (t *HistoryTraffic) GetEntry(id uint64, done func(*logic.TrafficEntry, *proxyservice.TrafficBodyView)) {
	if t.Key == "" {
		done(nil, nil)
		return
	}
	key := t.Key
	t.bodySequence++
	runtime.Run(t.rt.Jobs, fmt.Sprintf("%s%d", jobHistoryAction, t.bodySequence), func(ctx context.Context) (historyservice.HistoryDetail, error) {
		return t.backend.GetHistoryDetail(ctx, key, id)
	}, func(detail historyservice.HistoryDetail, err error) {
		if err != nil {
			logger.G().Errorf("Failed to get history traffic body view: %v", err)
			done(nil, nil)
			return
		}
		done(detail.Entry, detail.Body)
	})
}

// Load replaces the entries.
func (t *HistoryTraffic) Load(key string, entries []*logic.TrafficEntry) {
	var connections historyConnections
	for _, entry := range entries {
		connections.observe(entry)
	}
	t.load(key, entries, connections.shared)
}

func (t *HistoryTraffic) load(key string, entries []*logic.TrafficEntry, connections connectionOwners) {
	t.Reset()
	t.Key = key
	t.Entries = entries
	t.connections = connections
	t.EntriesVersion++
	defer t.entries.publish()
}

// Reset empties the store.
func (t *HistoryTraffic) Reset() {
	t.expireAll()
	t.rt.releaseTrafficMemory(len(t.Entries), t.BodyView)
	t.sourceEpoch++
	defer t.counts.publish()
	defer t.focus.publish()
	defer t.detailChanges.publish()
	if t.rt.Jobs != nil {
		t.rt.Jobs.CancelPrefix(jobHistoryAction)
	}
	t.clearBody()
	t.Key, t.Entries, t.Selected, t.SelectedCount, t.ShowDetailPanel, t.PendingFocusID = "", nil, nil, 0, false, 0
	t.connections = nil
	t.EntriesVersion++
	defer t.entries.publish()
	t.Highlights = map[uint64]string{}
	if t.OnReset != nil {
		t.OnReset()
	}
}

// Delete removes entries from the opened history's view. The file itself is
// unchanged.
func (t *HistoryTraffic) Delete(ids []uint64) {
	remove := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		t.expire(id)
		remove[id] = true
		delete(t.Highlights, id)
	}
	t.Entries = slices.DeleteFunc(slices.Clone(t.Entries), func(entry *logic.TrafficEntry) bool { return remove[entry.ID] })
	t.EntriesVersion++
	defer t.entries.publish()
	if t.Selected != nil && remove[t.Selected.ID] {
		t.Select(nil)
	}
}

// SetHighlight colors a row; an empty color removes the highlight.
func (t *HistoryTraffic) SetHighlight(id uint64, color string) {
	defer t.marks.publish()
	if color != "" {
		t.Highlights[id] = color
		return
	}
	delete(t.Highlights, id)
}

func (t *HistoryTraffic) FocusEntry(id uint64) { t.PendingFocusID = id; t.focus.publish() }

func (t *HistoryTraffic) SetSelectedCount(n int) {
	if t.SelectedCount != n {
		t.SelectedCount = n
		t.counts.publish()
	}
}

// HARImportSummary reports a finished import.
type HARImportSummary struct {
	Files, Imported, Skipped, Missing, Failed int
	FirstFailedFile, FirstFailure             string
	// NoEntries tells that the first failure was a file with nothing to import.
	NoEntries bool
	// First is the first history created.
	First *proxyservice.HistoryMetadata
}

// HistoryStore lists saved histories and holds the opened one.
type HistoryStore struct {
	changes
	rt      Runtime
	backend HistoryBackend

	Metadata []*proxyservice.HistoryMetadata
	// ListVersion changes whenever Metadata is replaced.
	ListVersion       uint64
	SelectedKey       string
	Loading           bool
	LoadingHistory    bool
	LoadingHistoryKey string
	// OnLoadFailed restores the workspace's single history tab after a failed read.
	OnLoadFailed func(key, previous string)
	Importing    bool
	CurrentFile  int
	TotalFiles   int

	Traffic *HistoryTraffic
	Filter  *FilterStore
}

// NewHistoryStore returns an empty store.
func NewHistoryStore(rt Runtime, backend HistoryBackend) *HistoryStore {
	traffic := &HistoryTraffic{rt: rt, backend: backend, Highlights: map[uint64]string{}}
	return &HistoryStore{
		rt: rt, backend: backend, Traffic: traffic,
		Filter: NewFilterStore(func() ([]*logic.TrafficEntry, uint64) { return traffic.Entries, traffic.EntriesVersion }, logic.TrafficSnapshot),
	}
}

func (s *HistoryStore) clearSelection() {
	defer s.publish()
	s.rt.Jobs.Cancel(jobHistoryLoad)
	s.SelectedKey, s.LoadingHistory, s.LoadingHistoryKey = "", false, ""
	s.Traffic.Reset()
	s.Filter.ClearFilters()
	s.Filter.Release()
}

// CloseOpened releases the opened history: a load in progress, its entries,
// details, highlights, and filter results. The list of saved histories stays.
func (s *HistoryStore) CloseOpened() {
	s.clearSelection()
}

// LoadList refreshes the list, newest first. A selected history that no longer
// exists is closed.
func (s *HistoryStore) LoadList() {
	s.Loading = true
	s.publish()
	runtime.Run(s.rt.Jobs, jobHistoryList, func(context.Context) ([]*proxyservice.HistoryMetadata, error) {
		return s.backend.ListHistoryKeys()
	}, func(list []*proxyservice.HistoryMetadata, err error) {
		s.Loading = false
		defer s.publish()
		if err != nil {
			logger.G().Errorf("Failed to list history keys: %v", err)
			return
		}
		list = slices.DeleteFunc(slices.Clone(list), func(item *proxyservice.HistoryMetadata) bool { return item == nil })
		slices.SortStableFunc(list, func(a, b *proxyservice.HistoryMetadata) int { return cmp.Compare(b.CreatedAt, a.CreatedAt) })
		s.Metadata = list
		s.ListVersion++
		if s.SelectedKey != "" && !s.hasKey(s.SelectedKey) {
			s.clearSelection()
		}
	})
}

func (s *HistoryStore) hasKey(key string) bool {
	return slices.ContainsFunc(s.Metadata, func(item *proxyservice.HistoryMetadata) bool { return item.Key == key })
}

// MetadataFor returns the metadata of a history.
func (s *HistoryStore) MetadataFor(key string) *proxyservice.HistoryMetadata {
	index := slices.IndexFunc(s.Metadata, func(item *proxyservice.HistoryMetadata) bool { return item.Key == key })
	if index < 0 {
		return nil
	}
	return s.Metadata[index]
}

// Select opens a history. A failure keeps what was open.
func (s *HistoryStore) Select(key string) {
	if s.SelectedKey == key && (s.Traffic.Key == key || s.LoadingHistoryKey == key) {
		return
	}
	s.SelectedKey, s.LoadingHistory, s.LoadingHistoryKey = key, true, key
	s.publish()
	type historyRows struct {
		entries     []*logic.TrafficEntry
		connections connectionOwners
	}
	runtime.Run(s.rt.Jobs, jobHistoryLoad, func(ctx context.Context) (historyRows, error) {
		entries, err := s.backend.ListHistoryEntries(ctx, key)
		if err != nil {
			return historyRows{}, err
		}
		// Decoded identities can differ from the file's index keys. Validate
		// once, before publication; never retain a second identity index.
		seen := make(map[uint64]struct{}, len(entries))
		var connections historyConnections
		for i, entry := range entries {
			if i%1024 == 0 && ctx.Err() != nil {
				return historyRows{}, ctx.Err()
			}
			if entry == nil {
				continue
			}
			if _, duplicate := seen[entry.ID]; duplicate {
				return historyRows{}, fmt.Errorf("history contains duplicate row ID %d", entry.ID)
			}
			seen[entry.ID] = struct{}{}
			connections.observe(entry)
		}
		return historyRows{entries, connections.shared}, ctx.Err()
	}, func(rows historyRows, err error) {
		s.LoadingHistory, s.LoadingHistoryKey = false, ""
		defer s.publish()
		if err != nil {
			logger.G().Errorf("Failed to get history: %v", err)
			s.SelectedKey = s.Traffic.Key
			if s.SelectedKey == "" {
				s.Traffic.Reset()
			}
			if s.OnLoadFailed != nil {
				s.OnLoadFailed(key, s.SelectedKey)
			}
			return
		}
		s.Filter.ClearSelectedHosts()
		s.Filter.ClearSelectedProcesses()
		// Drop the previous history's filter results before the new entries
		// replace it.
		s.Filter.Release()
		// Successful reads transfer their array. DeleteFunc compacts in place
		// and clears the removed tail without cloning the full pointer list.
		s.Traffic.load(key, slices.DeleteFunc(rows.entries, func(entry *logic.TrafficEntry) bool { return entry == nil }), rows.connections)
	})
}

// Rename changes metadata without replacing the open history's entries or view.
func (s *HistoryStore) Rename(key, alias string, done func(*proxyservice.HistoryMetadata, error)) {
	backend := s.backend
	runtime.Run(s.rt.Jobs, jobHistoryRename, func(ctx context.Context) (*proxyservice.HistoryMetadata, error) {
		return backend.RenameHistory(ctx, key, alias)
	}, func(metadata *proxyservice.HistoryMetadata, err error) {
		if err == nil && (metadata == nil || metadata.Key != key) {
			err = fmt.Errorf("renamed history %s was not returned", key)
		}
		if err == nil {
			s.rt.Jobs.Cancel(jobHistoryList)
			s.Loading = false
			defer s.publish()
			if index := slices.IndexFunc(s.Metadata, func(item *proxyservice.HistoryMetadata) bool { return item.Key == key }); index >= 0 {
				s.Metadata = slices.Clone(s.Metadata)
				s.Metadata[index] = metadata
			}
			// A deletion may already have removed the key while completion was
			// queued. Updating a name must never add it back to the list.
			s.ListVersion++
		}
		if done != nil {
			done(metadata, err)
		}
	})
}

// Delete removes a saved history.
func (s *HistoryStore) Delete(key string, done func(error)) {
	runtime.Run(s.rt.Jobs, jobHistoryDelete, func(context.Context) (struct{}, error) {
		return struct{}{}, s.backend.DeleteHistory(key)
	}, func(_ struct{}, err error) {
		if err == nil {
			s.rt.Jobs.Cancel(jobHistoryList)
			s.Loading = false
			defer s.publish()
			s.Metadata = slices.DeleteFunc(slices.Clone(s.Metadata), func(item *proxyservice.HistoryMetadata) bool { return item.Key == key })
			s.ListVersion++
			if s.SelectedKey == key {
				s.clearSelection()
			}
		}
		if done != nil {
			done(err)
		}
	})
}

// forgetAll empties the list and closes the opened history after every saved
// history was removed. A list load in progress is abandoned, so it cannot
// bring removed entries back.
func (s *HistoryStore) forgetAll() {
	s.rt.Jobs.Cancel(jobHistoryList)
	s.Metadata, s.Loading = nil, false
	s.ListVersion++
	s.clearSelection()
}

// ClearAll removes every saved history.
func (s *HistoryStore) ClearAll(done func(error)) {
	runtime.Run(s.rt.Jobs, jobHistoryClear, func(context.Context) (struct{}, error) {
		return struct{}{}, s.backend.ClearHistories()
	}, func(_ struct{}, err error) {
		if err == nil {
			s.forgetAll()
		}
		if done != nil {
			done(err)
		}
	})
}

// ImportHAR imports files one after another, reporting progress.
func (s *HistoryStore) ImportHAR(paths []string, windows bool, done func(HARImportSummary)) bool {
	unique := logic.UniqueHARImportPaths(paths, windows)
	if s.Importing || len(unique) == 0 {
		return false
	}
	s.Importing, s.CurrentFile, s.TotalFiles = true, 0, len(unique)
	s.publish()
	runtime.Run(s.rt.Jobs, jobHistoryImport, func(ctx context.Context) (HARImportSummary, error) {
		var summary HARImportSummary
		fail := func(path, message string, noEntries bool) {
			summary.Failed++
			if summary.FirstFailedFile == "" {
				summary.FirstFailedFile, summary.FirstFailure, summary.NoEntries = logic.HARImportFileName(path), message, noEntries
			}
		}
		for index, path := range unique {
			s.rt.Dispatcher.Post(func() { s.CurrentFile = index + 1; s.publish() })
			result, err := s.backend.ImportHAR(ctx, historyservice.HARImportRequest{Path: path})
			if err != nil {
				logger.G().Errorf("Failed to import HAR file %s: %v", path, err)
				fail(path, err.Error(), false)
				continue
			}
			summary.Imported += result.Imported
			summary.Skipped += result.Skipped
			summary.Missing += result.MissingBodies
			if result.Metadata == nil {
				fail(path, "", true)
				continue
			}
			summary.Files++
			if summary.First == nil {
				summary.First = result.Metadata
			}
		}
		return summary, nil
	}, func(summary HARImportSummary, _ error) {
		s.Importing, s.CurrentFile, s.TotalFiles = false, 0, 0
		defer s.publish()
		if done != nil {
			done(summary)
		}
	})
	return true
}

// HistoryDetailData shows the selection of the opened history in a detail panel.
type HistoryDetailData struct{ History *HistoryStore }

// RetainedDetail supplies the disabled previous view during a brief row change.
func (d HistoryDetailData) RetainedDetail() *DetailSnapshot {
	return d.History.Traffic.RetainedDetail()
}

// CommitDetail hands the new record to the mounted viewers.
func (d HistoryDetailData) CommitDetail() { d.History.Traffic.CommitDetail() }

// ReleaseRetainedDetail discards the snapshot and its viewers.
func (d HistoryDetailData) ReleaseRetainedDetail() { d.History.Traffic.ReleaseRetainedDetail() }

// SelectedEntry returns the selected entry.
func (d HistoryDetailData) SelectedEntry() *logic.TrafficEntry { return d.History.Traffic.DetailEntry }

// PendingEntry identifies the selection for pending layout only, never for
// rendering its summary headers as complete details.
func (d HistoryDetailData) PendingEntry() *logic.TrafficEntry {
	if d.History.Traffic.deferred || d.History.Traffic.DetailLoading {
		return d.History.Traffic.Selected
	}
	return nil
}

// SetBodyDemand loads a saved payload on first use. It remains available
// within this selection without an ongoing subscription.
func (d HistoryDetailData) SetBodyDemand(want bool) (released bool) {
	if want {
		d.History.Traffic.RequestBody()
	}
	return false
}

// BodyView returns the selected entry's bodies.
func (d HistoryDetailData) BodyView() *proxyservice.TrafficBodyView {
	return d.History.Traffic.BodyView
}

// BodyVersion changes whenever BodyView does.
func (d HistoryDetailData) BodyVersion() uint64 { return d.History.Traffic.BodyViewVersion }

// BodyLoading reports whether bodies are loading.
func (d HistoryDetailData) BodyLoading() bool { return d.History.Traffic.BodyViewLoading }

// ObserveDetail follows accepted metadata, body and retention transitions.
func (d HistoryDetailData) ObserveDetail() uint64 { return d.History.Traffic.detailChanges.Observe() }
