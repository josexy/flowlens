package store

import "strings"

// WorkspaceSection is a page of the workbench.
type WorkspaceSection string

// Workbench sections, in sidebar order.
const (
	WorkspaceCapture       WorkspaceSection = "capture"
	WorkspaceCategory      WorkspaceSection = "category"
	WorkspaceAPICollection WorkspaceSection = "apiCollection"
	WorkspaceRewriteRules  WorkspaceSection = "rewriteRules"
	WorkspaceBreakpoints   WorkspaceSection = "breakpoints"
	WorkspacePythonPlugins WorkspaceSection = "pythonPlugins"
	WorkspaceMemStats      WorkspaceSection = "memstats"
)

// WorkspaceSections lists the sections in sidebar order.
var WorkspaceSections = []WorkspaceSection{
	WorkspaceCapture, WorkspaceCategory, WorkspaceAPICollection, WorkspaceRewriteRules, WorkspaceBreakpoints, WorkspacePythonPlugins, WorkspaceMemStats,
}

// ContentSurface is what fills the content area.
type ContentSurface string

// Content surfaces.
const (
	ContentTraffic       ContentSurface = "traffic"
	ContentRewriteRules  ContentSurface = "rewriteRules"
	ContentBreakpoints   ContentSurface = "breakpoints"
	ContentPythonPlugins ContentSurface = "pythonPlugins"
	ContentMemStats      ContentSurface = "memstats"
)

// CaptureItemLive selects the live capture in the Capture section.
const CaptureItemLive = "capture"

// CaptureItemHistoryPrefix begins the Capture section item of a saved
// history, followed by its key.
const CaptureItemHistoryPrefix = "history:"

// WorkbenchStore holds which page the main window shows.
type WorkbenchStore struct {
	changes
	ActiveSection           WorkspaceSection
	ActiveContent           ContentSurface
	SecondarySidebarVisible bool
	// SecondarySidebarPercent is the sidebar's share of the content width, kept
	// while the sidebar is collapsed.
	SecondarySidebarPercent float32
	// CaptureSelection is the item chosen in the Capture section, retained
	// while other sections are shown.
	CaptureSelection string
	// PythonHelpScope is the API help scope on show, "" when closed.
	PythonHelpScope string
}

// NewWorkbenchStore returns the state of a new window.
func NewWorkbenchStore() *WorkbenchStore {
	return &WorkbenchStore{
		ActiveSection:           WorkspaceCapture,
		ActiveContent:           ContentTraffic,
		SecondarySidebarVisible: true,
		SecondarySidebarPercent: 17,
		CaptureSelection:        CaptureItemLive,
	}
}

func contentForSection(section WorkspaceSection) ContentSurface {
	switch section {
	case WorkspaceRewriteRules:
		return ContentRewriteRules
	case WorkspaceBreakpoints:
		return ContentBreakpoints
	case WorkspacePythonPlugins:
		return ContentPythonPlugins
	case WorkspaceMemStats:
		return ContentMemStats
	default:
		return ContentTraffic
	}
}

func (w *WorkbenchStore) publishChange(before WorkbenchStore) {
	if *w != before {
		w.publish()
	}
}

// ActivateSection opens a section. Activating the open section toggles its
// secondary sidebar.
func (w *WorkbenchStore) ActivateSection(section WorkspaceSection) {
	defer w.publishChange(*w)
	next := contentForSection(section)
	if w.ActiveSection == section {
		if w.ActiveContent != next {
			w.ActiveContent = next
			w.SecondarySidebarVisible = true
			return
		}
		w.SecondarySidebarVisible = !w.SecondarySidebarVisible
		return
	}
	w.ActiveSection = section
	w.SecondarySidebarVisible = true
	w.ActiveContent = next
}

// ShowSection opens a section and its sidebar, never toggling it.
func (w *WorkbenchStore) ShowSection(section WorkspaceSection) {
	defer w.publishChange(*w)
	w.ActiveSection = section
	w.ActiveContent = contentForSection(section)
	w.SecondarySidebarVisible = true
}

// SelectCaptureItem shows an item of the Capture section.
func (w *WorkbenchStore) SelectCaptureItem(item string) {
	defer w.publishChange(*w)
	w.ActiveSection = WorkspaceCapture
	w.SecondarySidebarVisible = true
	w.CaptureSelection = item
	w.ActiveContent = ContentTraffic
}

// LeaveHistory selects the live capture in place of a saved history after
// saved histories were removed. The active section stays.
func (w *WorkbenchStore) LeaveHistory() {
	if strings.HasPrefix(w.CaptureSelection, CaptureItemHistoryPrefix) {
		w.SetCaptureSelection(CaptureItemLive)
	}
}

// OpenPythonHelp shows the API help for a scope.
func (w *WorkbenchStore) OpenPythonHelp(scope string) {
	if w.PythonHelpScope != scope {
		w.PythonHelpScope = scope
		w.publish()
	}
}

// ClosePythonHelp hides the API help.
func (w *WorkbenchStore) ClosePythonHelp() { w.OpenPythonHelp("") }

// SetCaptureSelection follows the active tab without changing the sidebar.
func (w *WorkbenchStore) SetCaptureSelection(item string) {
	if w.CaptureSelection != item {
		w.CaptureSelection = item
		w.publish()
	}
}

// ResizeSidebar remembers the last expanded width.
func (w *WorkbenchStore) ResizeSidebar(percent float32) {
	if w.SecondarySidebarPercent != percent {
		w.SecondarySidebarPercent = percent
		w.publish()
	}
}
