// Package capture builds the traffic capture workspace: the proxy toolbar, the
// filter bar, the traffic table, and the actions on its rows.
package capture

import (
	"context"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Limits of the split between the table and the detail panel.
const (
	defaultTableSplit = 60
	minTableSplit     = 20
	maxTableSplit     = 90
)

// Host is what the workspace needs from the rest of the application.
type Host struct {
	OpenConditions      func()
	FocusOverviewToggle func(store.OverviewPanel)
	OpenDetailWindow    func(entry *logic.TrafficEntry, historyKey string)
	OpenBreakpoint      func(entry *logic.TrafficEntry)
	// ListLocalIPs lists the addresses the proxy can listen on. It runs in a background job.
	ListLocalIPs func() []settingservice.LocalIPAddress
	// Resend sends a captured request again.
	Resend func(ctx context.Context, id uint64, config proxyservice.ResendConfig) (proxyservice.ResendResult, error)
	// OpenEditor opens a captured request in a new editor tab.
	OpenEditor func(entry *logic.TrafficEntry, body *proxyservice.TrafficBodyView, focus bool, historyKey string, done func(error))
	// Export holds what exporting needs. Exporting is unavailable when nil.
	Export *ExportHost
	// PickHARFiles asks for files to import.
	PickHARFiles func() ([]string, error)
}

// Workspace is the live capture page of the main window.
type Workspace struct {
	Data       *store.Store
	Host       Host
	Dispatcher *shortcuts.Dispatcher
	Notifier   *widgets.Notifier
	Confirm    *widgets.ConfirmDialog
	// Detail, when set, builds the panel for the selected entry.
	Detail func(theme nui.Theme)
	// ReleaseDetail drops the live selection's viewer caches and jobs.
	ReleaseDetail func()
	// History, when set, builds the saved sessions below the capture item.
	History func(theme nui.Theme)

	Table *Table
	// HistoryTable shows the opened saved session.
	HistoryTable *Table
	// HistoryDetail, when set, builds the detail panel of a saved session.
	HistoryDetail func(theme nui.Theme)
	// ReleaseHistoryDetail drops the saved session's viewer caches and jobs.
	ReleaseHistoryDetail func()
	// TabBar, when set, builds the workspace tab strip.
	TabBar func(theme nui.Theme)
	// RequestTab, when set, builds a request editor tab.
	RequestTab func(theme nui.Theme, tab *logic.WorkspaceTab)

	exporter                        *Exporter
	historyFilterFocus, filterFocus func()
	clearingHistory                 *ui.Signal[bool]
	category                        categoryView
	lastSelection, lastActive       string
	historyListSeen                 uint64
	historyRowBuilds                int
	historyList                     *ui.ListElement[*proxyservice.HistoryMetadata, string]
	historyScroll                   *ui.ScrollState
	historyCursor                   *ui.Signal[string]
	historyMenu                     *ui.Signal[bool]
	historyMenuTarget               *proxyservice.HistoryMetadata
	toolbar                         toolbarState
	alias                           aliasDialog
}

// New returns the capture workspace.
func New(data *store.Store, host Host, dispatcher *shortcuts.Dispatcher, notifier *widgets.Notifier, confirm *widgets.ConfirmDialog, icons *widgets.ProcessIcons) *Workspace {
	w := &Workspace{Data: data, Host: host, Dispatcher: dispatcher, Notifier: notifier, Confirm: confirm, historyCursor: ui.NewSignal(""), historyScroll: ui.NewScrollState(), historyMenu: ui.NewSignal(false), clearingHistory: ui.NewSignal(false), alias: newAliasDialog(), toolbar: newToolbar(), category: newCategoryView()}
	if host.Export != nil {
		w.exporter = &Exporter{Host: *host.Export, Runtime: data.Runtime, Notifier: notifier, RedactHAR: data.Settings.RedactHARExports}
	}
	deps := TableDependencies{
		Dispatcher:       dispatcher,
		OpenBreakpoint:   host.OpenBreakpoint,
		OpenDetailWindow: host.OpenDetailWindow,
		Settings:         data.Settings, Notifier: notifier, Confirm: confirm, Icons: icons,
		Resend: host.Resend, OpenEditor: host.OpenEditor, Exporter: w.exporter,
		Runtime: data.Runtime, MacOS: shortcuts.IsMacOS(),
	}
	w.Table = NewTable(LiveSource{Traffic: data.Traffic, Filters: data.Filter}, deps)
	data.Traffic.OnDetailReset = func() {
		if w.ReleaseDetail != nil {
			w.ReleaseDetail()
		}
	}
	data.Traffic.OnReset = func() {
		data.Filter.Release()
		w.Table.Reset()
		if w.category.context == "capture" {
			w.category.reset()

		}
	}
	if data.History != nil {
		data.History.OnLoadFailed = w.historyLoadFailed
		w.HistoryTable = NewTable(HistorySource{History: data.History}, deps)
		data.History.Traffic.OnDetailReset = func() {
			if w.ReleaseHistoryDetail != nil {
				w.ReleaseHistoryDetail()
			}
		}
		data.History.Traffic.OnReset = func() {
			data.History.Filter.Release()
			w.HistoryTable.Reset()
			if strings.HasPrefix(w.category.context, "history:") {
				w.category.reset()

			}
		}
		w.HistoryTable.HistoryKey = func() string { return data.History.Traffic.Key }
		w.HistoryTable.HistoryAlias = func() string {
			key := data.History.Traffic.Key
			for _, metadata := range data.History.Metadata {
				if metadata.Key == key {
					return metadata.Alias
				}
			}
			return ""
		}
		w.History = w.historySidebar
	}
	w.refreshLocalIPs()
	return w
}

// Sidebar builds the capture list of the secondary sidebar.
func (w *Workspace) Sidebar(theme nui.Theme) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		w.captureItem(theme)
		if w.History != nil {
			w.History(theme)
		}
	})
}

func (w *Workspace) captureItem(theme nui.Theme) {
	active := func() bool {
		w.Data.Workbench.Observe()
		return w.Data.Workbench.CaptureSelection == store.CaptureItemLive
	}
	label := func() string {
		w.Data.Proxy.Observe()
		if alias := strings.TrimSpace(w.Data.Proxy.Status.CaptureAlias); alias != "" {
			return alias
		}
		return locales.MenuCapture()
	}
	open := func() { w.selectItem(store.CaptureItemLive) }
	row := ui.Row().Key("capture-item").Role(ui.RoleGroup).TabStop(false).Style(s.MinHeight(32), s.NoShrink(true), s.Align(s.Center), s.Gap(6), s.Padding(0, 8), s.Margin(4, 6, 0, 6), s.Radius(6), sidebarRowStyle(theme, active, true))
	row.OnClick(open).Children(func() {
		ui.ButtonBase().Key("open").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Justify(s.Start), s.Gap(8), s.Radius(4)).FocusRing(true).Label(label).OnClick(open).Children(func() {
			ui.Icon(lucide.Radio()).Style(s.Width(16), s.Height(16), s.NoShrink(true), sidebarColor(theme, active))
			ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(14), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Text }))
		})
		restart := nui.Button(theme, "", func() nui.ButtonOptions {
			return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: lucide.SkipForward(), AccessibleLabel: locales.CaptureRestart()}
		}).OnClick(w.Restart)
		nui.Tooltip(theme, restart, locales.CaptureRestart, nui.TooltipOptions{})
		CountPill(theme, func() string {
			w.Data.Traffic.ObserveStatistics()
			return strconv.FormatInt(w.Data.Traffic.Statistics.Total, 10)
		}, nil)
	})
	widgets.ContextMenu(theme, row, nil, w.captureMenuItems, func() nui.MenuOptions { return nui.MenuOptions{Label: label()} })
}

// captureMenuItems are the actions on the live capture.
func (w *Workspace) captureMenuItems() []nui.MenuItem {
	var items []nui.MenuItem
	if w.exporter != nil {
		w.Data.Proxy.Observe()
		alias := w.Data.Proxy.Status.CaptureAlias
		items = append(items, sessionExportItem(w.exporter.Busy(), func(format logic.TrafficExportFormat) {
			w.exporter.Export(format, ExportOptions{FilenameHint: alias})
		}))
	}
	return append(items, nui.MenuItem{ID: "rename", Label: locales.CaptureRename(), Icon: lucide.Pencil(), OnSelect: w.ShowAliasDialog})
}

// selectionBackground tints the base surface shared by the sidebar and table.
func selectionBackground(theme nui.Tokens) s.Color {
	return theme.Primary.Alpha(0.12).Over(theme.Background)
}

func sidebarRowStyle(theme nui.Theme, active func() bool, live bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		tk := theme.Get()
		bg := s.Transparent
		if live {
			bg = tk.Elevated.Mix(tk.Background, 0.12)
		}
		if active() {
			return s.Of(s.Background(selectionBackground(tk)), s.BorderWidth(1), s.BorderColor(s.Transparent))
		}
		return s.Of(s.Background(bg), s.Hover(s.Background(tk.Elevated)), s.BorderWidth(1), s.BorderColor(s.Transparent))
	})
}

func sidebarColor(theme nui.Theme, active func() bool) s.Attr {
	return s.TextColor(func() s.Color {
		if active() {
			return theme.Get().Primary
		}
		return theme.Get().Muted.Alpha(0.7)
	})
}

func CountPill(theme nui.Theme, count func() string, active func() bool) ui.Element {
	return ui.Box().Style(s.MinHeight(20), s.MinWidth(22), s.Padding(0, 7), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(func() s.Color {
			tk := theme.Get()
			if active != nil && active() {
				return tk.Primary.Alpha(0.14).Over(tk.Elevated)
			}
			return tk.Elevated.Alpha(0.88)
		})).Children(func() {
		ui.Text(count).Style(s.SingleLine(true), apptheme.FontSize(14), s.LineHeight(20.0/14.0), s.TextColor(func() s.Color {
			if active != nil && active() {
				return theme.Get().Primary
			}
			return theme.Get().Muted
		}))
	})
}

func (w *Workspace) Content(theme nui.Theme) {
	w.declareShortcuts()
	// Both tables share the visibility preference. A closed timeline must
	// never leave a hidden time filter, even on the inactive traffic tab.
	type overviewVisibility struct{ distribution, timeline, saved bool }
	ui.Watch(func() overviewVisibility {
		o := w.Data.Settings.TrafficOverview()
		return overviewVisibility{o.Distribution, o.Timeline, w.Data.Settings.TimelineSaved()}
	}, func(o, _ overviewVisibility) {
		if w.HistoryTable != nil {
			if !o.distribution {
				w.HistoryTable.overviewSnapshots[store.DistributionPanel].history = nil
			}
			if !o.timeline {
				w.HistoryTable.overviewSnapshots[store.TimelinePanel].history = nil
			}
		}
		w.Data.Filter.SetTimelineVisible(o.timeline, o.saved)
		if w.Data.History != nil {
			w.Data.History.Filter.SetTimelineVisible(o.timeline, o.saved)
		}
	})
	if history := w.Data.History; history != nil {
		ui.Watch(func() uint64 { history.Observe(); return history.ListVersion }, func(_, _ uint64) { w.pruneHistoryTab() })
	}
	if ws := w.Data.Workspace; ws != nil {
		ui.Watch(func() [2]uint64 { return [2]uint64{w.Data.Workbench.Observe(), ws.Observe()} }, func(_, _ [2]uint64) { w.syncTabs() })
	}
	w.buildToolbar(theme)
	if w.TabBar != nil {
		w.TabBar(theme)
	}
	type page struct {
		tab     *logic.WorkspaceTab
		history bool
	}
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.DynamicOn(func() page {
			w.Data.Workbench.Observe()
			if tab := w.requestTab(); tab != nil && w.RequestTab != nil {
				return page{tab: tab}
			}
			_, saved := w.selectedHistory()
			return page{history: saved}
		}, func(p page) {
			switch {
			case p.tab != nil:
				w.RequestTab(theme, p.tab)
			case p.history:
				w.historyPane(theme)
			default:
				BuildFilterBar(theme, w.Data.Filter, &w.filterFocus)
				w.overviewAndTable(theme, w.Table, func() { w.tableAndDetail(theme) })
			}
		})
	})
	w.alias.build(theme, w)
}

func (w *Workspace) requestTab() *logic.WorkspaceTab {
	if w.Data.Workspace == nil {
		return nil
	}
	tab := w.Data.Workspace.ActiveTab()
	if tab.HTTP == nil && tab.WebSocket == nil && tab.GRPC == nil {
		return nil
	}
	return tab
}

func (w *Workspace) pruneHistoryTab() {
	if w.Data.Workspace == nil || w.Data.History == nil || w.Data.History.ListVersion == w.historyListSeen {
		return
	}
	w.historyListSeen = w.Data.History.ListVersion
	w.Data.Workspace.PruneHistoryTab(func(key string) bool { return w.Data.History.MetadataFor(key) != nil })
	if tab := w.Data.Workspace.FindTab(logic.HistoryTabKey); tab != nil {
		if metadata := w.Data.History.MetadataFor(tab.HistoryKey); metadata != nil {
			w.Data.Workspace.UpdateHistoryTabTitle(metadata.Key, historyTabTitle(metadata))
		}
	}
}

// historyTitle names a saved session's tab.
func (w *Workspace) historyTitle(key string) string {
	if w.Data.History == nil {
		return key
	}
	metadata := w.Data.History.MetadataFor(key)
	if metadata == nil {
		return key
	}
	return historyTabTitle(metadata)
}

func historyTabTitle(metadata *proxyservice.HistoryMetadata) string {
	switch {
	case metadata.Alias != "":
		return metadata.Alias
	case metadata.CreatedAt == 0:
		return "-"
	default:
		return time.UnixMilli(metadata.CreatedAt).Format("2006-01-02 15:04")
	}
}

// selectItem shows a Capture section item in its workspace tab.
func (w *Workspace) selectItem(item string) {
	w.Data.Workbench.SelectCaptureItem(item)
	w.lastSelection = item
	workspace := w.Data.Workspace
	if workspace == nil {
		return
	}
	if key, open := historyKeyOf(item); open {
		workspace.OpenHistoryTab(key, w.historyTitle(key))
	} else {
		workspace.ActivateCapture()
	}
	w.lastActive = workspace.ActiveKey
}

// syncTabs keeps the capture selection and active workspace tab equal without
// changing the selected sidebar section or expanding a collapsed sidebar.
func (w *Workspace) syncTabs() {
	workspace := w.Data.Workspace
	if workspace == nil {
		return
	}
	defer w.syncHistoryData()
	workbench := w.Data.Workbench
	if selection := workbench.CaptureSelection; selection != w.lastSelection {
		w.selectItem(selection)
		return
	}
	if workspace.ActiveKey == w.lastActive {
		if _, open := historyKeyOf(workbench.CaptureSelection); open && workspace.FindTab(logic.HistoryTabKey) == nil {
			w.lastSelection = store.CaptureItemLive
			workbench.SetCaptureSelection(store.CaptureItemLive)
		}
		return
	}
	w.lastActive = workspace.ActiveKey
	selection := workbench.CaptureSelection
	switch tab := workspace.ActiveTab(); tab.Type {
	case logic.TabTypeCapture:
		selection = store.CaptureItemLive
	case logic.TabTypeHistory:
		selection = historyItemPrefix + tab.HistoryKey
	}
	if _, open := historyKeyOf(selection); open && workspace.FindTab(logic.HistoryTabKey) == nil {
		selection = store.CaptureItemLive
	}
	workbench.SetCaptureSelection(selection)
	w.lastSelection = selection
}

// syncHistoryData closes a history whose workspace tab was removed.
func (w *Workspace) syncHistoryData() {
	history := w.Data.History
	if history == nil {
		return
	}
	if w.Data.Workspace.FindTab(logic.HistoryTabKey) == nil &&
		(history.Traffic.Key != "" || history.SelectedKey != "" || history.LoadingHistory) {
		history.CloseOpened()
	}
}

func (w *Workspace) detailVisible() bool {
	return w.Detail != nil && w.Data.Traffic.Selected != nil && w.Data.Traffic.ShowDetailPanel
}

func (w *Workspace) tableAndDetail(theme nui.Theme) {
	w.Data.Traffic.SetSurfaceActive(true)
	ui.OnCleanup(func() { w.Data.Traffic.SetSurfaceActive(false) })
	w.buildSplit(theme, "tableDetail", func() bool {
		w.Data.Traffic.ObserveDetail()
		return !w.detailVisible()
	}, func() { w.Table.Build(theme) }, func() { w.Detail(theme) })
}

func (w *Workspace) buildSplit(theme nui.Theme, prefix string, hidden func() bool, table, detail func()) {
	settings := w.Data.Settings
	layout := ui.NewMemo(settings.TrafficDetailLayout)
	name := func() string { return prefix + ":" + string(layout.Peek()) }
	split := ui.NewSignal(float32(defaultTableSplit))
	ui.Watch(layout.Get, func(_, _ settingservice.TrafficDetailLayout) {
		split.Set(settings.TrafficDetailSplit(name(), defaultTableSplit))
	})
	widgets.PercentSplitter(theme, split, widgets.SplitOptions{
		Min: minTableSplit, Max: maxTableSplit,
		Vertical:   func() bool { return layout.Get() == settingservice.TrafficDetailLayoutHorizontal },
		HideSecond: ui.NewMemo(hidden).Get,
		OnChange:   func(percent float32) { settings.SetTrafficDetailSplit(name(), percent) },
	}, table, detail).Style(s.Width(s.Fill), s.Height(s.Fill))
}

func (w *Workspace) declareShortcuts() {
	w.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.CaptureFocusFilter,
		Run: func() {
			if w.historyFilterFocus != nil {
				w.historyFilterFocus()
			} else if w.filterFocus != nil {
				w.filterFocus()
			}
		},
	})
	w.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.CaptureToggleProxy,
		When: func() bool {
			w.Data.Proxy.Observe()
			return !w.Data.Proxy.Toggling && !w.toolbar.applying.Get()
		},
		Run: w.toggleProxy,
	})
	w.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.CaptureToggleRecording,
		When: func() bool {
			w.Data.Proxy.Observe()
			return w.Data.Proxy.Status.Running && !w.Data.Proxy.Toggling && !w.toolbar.applying.Get()
		},
		Run: w.toggleRecording,
	})
	w.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.CaptureToggleSystemProxy,
		When: func() bool {
			proxy := w.Data.Proxy
			proxy.Observe()
			return proxy.SystemProxy.Supported && !proxy.SystemProxyApplying && (proxy.SystemProxy.ModeSupported || proxy.SystemProxy.Active)
		},
		Run: w.toggleSystemProxy,
	})
	w.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.CaptureClearTraffic,
		When:      w.canClearTraffic,
		Run:       w.clearTraffic,
	})
}
