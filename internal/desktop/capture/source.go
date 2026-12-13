package capture

import (
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

// LiveControl holds a live table's window while it is being read.
type LiveControl interface {
	PauseLiveEviction()
	ReleaseLiveHover()
	ResumeLiveEviction()
	PendingLiveEntryCount() int
}

// DetailControl separates native row selection from loading the open panel.
type DetailControl interface {
	Select(entry *logic.TrafficEntry)
	DeferDetail(entry *logic.TrafficEntry)
	DetailDeferred() bool
	ReleaseRetainedDetail()
	SetShowDetailPanel(show bool)
}

// Source is the traffic a table shows, live or saved.
type Source interface {
	ObserveEntries() uint64
	ObserveMarks() uint64
	ObserveFocus() uint64
	Generation() uint64
	Filter() *store.FilterStore
	SelectedEntry() *logic.TrafficEntry
	Details() DetailControl
	ShowDetail() bool
	Highlight(id uint64) string
	SetHighlight(id uint64, color string)
	Delete(ids []uint64)
	LoadEntry(entry *logic.TrafficEntry, done func(*logic.TrafficEntry, *proxyservice.TrafficBodyView))
	PendingFocus() uint64
	ClearPendingFocus()
	SetSelectedCount(count int)
	// Live returns the live window's controls, or nil for saved traffic.
	Live() LiveControl
}

// LiveSource shows the current capture.
type LiveSource struct {
	Traffic *store.TrafficStore
	Filters *store.FilterStore
}

func (s LiveSource) ObserveEntries() uint64 { return s.Traffic.ObserveEntries() }
func (s LiveSource) ObserveMarks() uint64   { return s.Traffic.ObserveMarks() }
func (s LiveSource) ObserveFocus() uint64   { return s.Traffic.ObserveFocus() }
func (s LiveSource) Generation() uint64     { return s.Traffic.Generation() }

// Filter implements Source.
func (s LiveSource) Filter() *store.FilterStore { return s.Filters }

// SelectedEntry implements Source.
func (s LiveSource) SelectedEntry() *logic.TrafficEntry { return s.Traffic.Selected }

// Details implements Source.
func (s LiveSource) Details() DetailControl { return s.Traffic }

// ShowDetail implements Source.
func (s LiveSource) ShowDetail() bool { return s.Traffic.ShowDetailPanel }

// Highlight implements Source.
func (s LiveSource) Highlight(id uint64) string { return s.Traffic.Highlights[id] }

// SetHighlight implements Source.
func (s LiveSource) SetHighlight(id uint64, color string) { s.Traffic.SetHighlight(id, color) }

// Delete implements Source.
func (s LiveSource) Delete(ids []uint64) { s.Traffic.Delete(ids) }

// LoadEntry implements Source. Live rows already contain the full entry.
func (s LiveSource) LoadEntry(entry *logic.TrafficEntry, done func(*logic.TrafficEntry, *proxyservice.TrafficBodyView)) {
	s.Traffic.GetBodyView(entry.ID, func(body *proxyservice.TrafficBodyView) { done(entry, body) })
}

// PendingFocus implements Source.
func (s LiveSource) PendingFocus() uint64 { return s.Traffic.PendingFocusID }

// ClearPendingFocus implements Source.
func (s LiveSource) ClearPendingFocus() { s.Traffic.ClearPendingFocus() }

// SetSelectedCount implements Source.
func (s LiveSource) SetSelectedCount(count int) { s.Traffic.SetSelectedCount(count) }

// Live implements Source.
func (s LiveSource) Live() LiveControl { return s.Traffic }
