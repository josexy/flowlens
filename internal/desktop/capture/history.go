package capture

import (
	"context"
	"runtime"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	desktopruntime "github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	historyItemPrefix = store.CaptureItemHistoryPrefix
	jobPickHAR        = "capture:pick-har"
)

// HistorySource shows a saved session.
type HistorySource struct {
	History *store.HistoryStore
}

func (s HistorySource) ObserveEntries() uint64 { return s.History.Traffic.ObserveEntries() }
func (s HistorySource) ObserveMarks() uint64   { return s.History.Traffic.ObserveMarks() }
func (s HistorySource) ObserveFocus() uint64   { return s.History.Traffic.ObserveFocus() }
func (s HistorySource) Generation() uint64     { return s.History.Traffic.Generation() }

// Filter implements Source.
func (s HistorySource) Filter() *store.FilterStore { return s.History.Filter }

// SelectedEntry implements Source.
func (s HistorySource) SelectedEntry() *logic.TrafficEntry { return s.History.Traffic.Selected }

// SelectEntry implements Source.
func (s HistorySource) SelectEntry(entry *logic.TrafficEntry) { s.History.Traffic.Select(entry) }

// ShowDetail implements Source.
func (s HistorySource) ShowDetail() bool { return s.History.Traffic.ShowDetailPanel }

// SetShowDetail implements Source.
func (s HistorySource) SetShowDetail(show bool) { s.History.Traffic.SetShowDetailPanel(show) }

// Highlight implements Source.
func (s HistorySource) Highlight(id uint64) string { return s.History.Traffic.Highlights[id] }

// SetHighlight implements Source.
func (s HistorySource) SetHighlight(id uint64, color string) {
	s.History.Traffic.SetHighlight(id, color)
}

// Delete implements Source.
func (s HistorySource) Delete(ids []uint64) { s.History.Traffic.Delete(ids) }

// LoadEntry implements Source, replacing the row summary with full action inputs.
func (s HistorySource) LoadEntry(entry *logic.TrafficEntry, done func(*logic.TrafficEntry, *proxyservice.TrafficBodyView)) {
	s.History.Traffic.GetEntry(entry.ID, done)
}

// PendingFocus implements Source.
func (s HistorySource) PendingFocus() uint64 { return s.History.Traffic.PendingFocusID }

// ClearPendingFocus implements Source.
func (s HistorySource) ClearPendingFocus() { s.History.Traffic.FocusEntry(0) }

// SetSelectedCount implements Source.
func (s HistorySource) SetSelectedCount(count int) { s.History.Traffic.SetSelectedCount(count) }

// Live implements Source.
func (s HistorySource) Live() LiveControl { return nil }

func historyKeyOf(item string) (string, bool) { return strings.CutPrefix(item, historyItemPrefix) }

// selectedHistory returns the opened history's key, if one is shown.
func (w *Workspace) selectedHistory() (string, bool) {
	if w.Data.History == nil {
		return "", false
	}
	return historyKeyOf(w.Data.Workbench.CaptureSelection)
}

func (w *Workspace) openHistory(key string) {
	w.selectItem(historyItemPrefix + key)
	w.Data.History.Select(key)
	if w.Data.History.Traffic.Key == key {
		w.HistoryTable.scroll.ScrollTo(0, 0)
	}
}

// A failed replacement must not relabel the old rows or activate a tab
// that the user left while the read was in flight.
func (w *Workspace) historyLoadFailed(key, previous string) {
	if w.historyCursor.Peek() == key {
		w.historyCursor.Set(previous)
	}
	if ws := w.Data.Workspace; ws != nil {
		ws.RestoreHistoryTab(key, previous, w.historyTitle(previous))
	}
	if w.Data.Workbench.CaptureSelection == historyItemPrefix+key {
		item := store.CaptureItemLive
		if previous != "" {
			item = historyItemPrefix + previous
		}
		w.lastSelection = item
		w.Data.Workbench.SetCaptureSelection(item)
	}
}

func historyLabel(metadata *proxyservice.HistoryMetadata) string {
	if metadata.Alias != "" {
		return metadata.Alias
	}
	if metadata.CreatedAt == 0 {
		return "-"
	}
	return time.UnixMilli(metadata.CreatedAt).Format("2006-01-02")
}

func historyTime(metadata *proxyservice.HistoryMetadata) string {
	if metadata.CreatedAt == 0 {
		return "-"
	}
	return time.UnixMilli(metadata.CreatedAt).Format("15:04:05")
}

func (w *Workspace) importLabel() string {
	history := w.Data.History
	if history.Importing && history.TotalFiles > 0 {
		return locales.HarImportProgress(strconv.Itoa(history.CurrentFile), strconv.Itoa(history.TotalFiles))
	}
	return locales.HarImportTitle()
}

// historySidebar builds the list of saved sessions.
func (w *Workspace) historySidebar(theme nui.Theme) {
	history := w.Data.History
	if history == nil {
		return
	}
	items := ui.NewMemoFunc(func() []*proxyservice.HistoryMetadata {
		history.Observe()
		return history.Metadata
	}, func(a, b []*proxyservice.HistoryMetadata) bool {
		return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
	})
	ui.Watch(func() uint64 { history.Observe(); return history.ListVersion }, func(_, _ uint64) {
		w.closeHistoryMenu()
		if key := w.historyCursor.Peek(); key != "" && history.MetadataFor(key) == nil {
			w.historyCursor.Set("")
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(32), s.NoShrink(true), s.Margin(4, 0, 0, 0), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(0, 6, 0, 8),
		s.Background(func() s.Color { return theme.Get().Elevated }), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(locales.HistoryTitle).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), apptheme.FontSize(14), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Muted }))
			ui.Box().Style(s.Padding(1, 6), s.Radius(8), s.Background(func() s.Color { tk := theme.Get(); return tk.Elevated.Mix(tk.Background, 0.18) })).Children(func() {
				ui.Text(func() string { return strconv.Itoa(len(items.Get())) }).Style(s.SingleLine(true), apptheme.FontSize(14), s.LineHeight(1.6), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
		})
		ui.Row().Style(s.NoShrink(true), s.Gap(2), s.Align(s.Center)).Children(func() {
			toolbarButton(theme, func() toolButton {
				history.Observe()
				return toolButton{key: "import", icon: lucide.FileInput(), tooltip: w.importLabel(), disabled: history.Importing || w.clearingHistory.Get(), run: func() { w.ImportHAR(nil) }}
			})
			toolbarButton(theme, func() toolButton {
				history.Observe()
				return toolButton{key: "refresh", icon: lucide.RefreshCw(), tooltip: locales.CommonRefresh(), disabled: history.Loading, run: history.LoadList}
			})
			toolbarButton(theme, func() toolButton {
				history.Observe()
				return toolButton{key: "clear-all", icon: lucide.Trash(), tooltip: locales.HistoryClearAll(), disabled: len(history.Metadata) == 0 || w.clearingHistory.Get() || history.Importing, run: w.askClearHistories}
			})
		})
	})
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Show(func() bool { return len(items.Get()) == 0 }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(16)).Children(func() {
				ui.Show(func() bool { history.Observe(); return history.Loading }, func() {
					widgets.Spinner(theme).Style(s.Width(20), s.Height(20), s.TextColor(func() s.Color { return theme.Get().Muted }))
				}, func() {
					ui.Text(locales.HistoryEmpty).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
				})
			})
		}, func() { w.buildHistoryList(theme, items) })
	})
}

func (w *Workspace) buildHistoryList(theme nui.Theme, items *ui.Memo[[]*proxyservice.HistoryMetadata]) {
	history := w.Data.History
	var pressed *proxyservice.HistoryMetadata
	list := ui.List(items, func(m *proxyservice.HistoryMetadata) string { return m.Key }, func(m *proxyservice.HistoryMetadata, r ui.ListRow) {
		r.Element().OnMenuPress(func(ui.Point) { pressed = m })
		ui.Box().Style(s.Width(s.Fill), s.Background(func() s.Color { return theme.Get().Background })).OnClick(func() {
			if w.historyList == nil || !w.historyList.Valid() || history.MetadataFor(m.Key) != m {
				return
			}
			w.historyList.Focus()
			w.historyCursor.Set(m.Key)
			w.openHistory(m.Key)
		}).Children(func() {
			w.historyRow(theme, m)
		})
	}).Select(w.historyCursor).RowLabel(historyLabel).Label(locales.HistoryTitle).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 6))
	w.historyList = list
	list.TrackScroll(w.historyScroll)
	list.OnActivate(func(m *proxyservice.HistoryMetadata) { w.openHistory(m.Key) })
	list.OnMenuPress(func(ui.Point) {
		if pressed == nil {
			pressed = &proxyservice.HistoryMetadata{}
		}
	})
	ui.Watch(w.historyMenu.Get, func(open, _ bool) {
		if open {
			if pressed == nil {
				pressed = history.MetadataFor(w.historyCursor.Peek())
			}
			w.historyMenuTarget = pressed
			pressed = nil
		} else {
			w.historyMenuTarget = nil
		}
	})
	ui.Watch(w.historyScroll.Y, func(next, prev float32) {
		if next != prev {
			w.closeHistoryMenu()
		}
	})
	widgets.ContextMenu(theme, list.Element, w.historyMenu, func() []nui.MenuItem {
		if w.historyMenuTarget == nil {
			return nil
		}
		return w.historyMenuItems(w.historyMenuTarget)
	}, func() nui.MenuOptions { return nui.MenuOptions{Label: locales.HistoryTitle()} })
	ui.OnCleanup(func() {
		if w.historyList == list {
			w.historyList = nil
			w.closeHistoryMenu()
		}
	})
}

func (w *Workspace) HistorySidebarHidden() { w.closeHistoryMenu() }

func (w *Workspace) closeHistoryMenu() {
	w.historyMenuTarget = nil
	w.historyMenu.Set(false)
}

func (w *Workspace) historyRow(theme nui.Theme, metadata *proxyservice.HistoryMetadata) {
	w.historyRowBuilds++
	c := ui.Current()
	active := func() bool {
		w.Data.Workbench.Observe()
		return w.Data.Workbench.CaptureSelection == historyItemPrefix+metadata.Key
	}
	height := func() float32 { return max(float32(38), apptheme.TextSize(c, 14)*1.5+apptheme.TextSize(c, 12)*4/3+2) }
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(height), s.Align(s.Center), s.Justify(s.Start), s.Gap(6), s.Padding(0, 8), s.Margin(2, 0, 0, 0), s.Radius(6), sidebarRowStyle(theme, active, false)).Children(func() {
		ui.Icon(lucide.Archive()).Style(s.Width(15), s.Height(15), s.NoShrink(true), sidebarColor(theme, active))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(historyLabel(metadata)).Style(s.SingleLine(true), apptheme.FontSize(14), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Text }))
			ui.Text(historyTime(metadata)).Style(s.SingleLine(true), apptheme.FontSize(12), s.LineHeight(16.0/12.0), s.TextColor(func() s.Color { return theme.Get().Muted }))
		})
		CountPill(theme, func() string { return strconv.Itoa(metadata.Total) }, active)
	})
}

// historyMenuItems are the actions on a saved session.
func (w *Workspace) historyMenuItems(metadata *proxyservice.HistoryMetadata) []nui.MenuItem {
	w.Data.History.Observe()
	metadata = w.Data.History.MetadataFor(metadata.Key)
	if metadata == nil {
		return nil
	}
	valid := func() bool { return w.Data.History.MetadataFor(metadata.Key) == metadata }
	disabled := w.exporter == nil || w.exporter.Busy() || !logic.IsHARExportableHistoryFormat(int(metadata.FormatVersion))
	return []nui.MenuItem{
		sessionExportItem(disabled, func(format logic.TrafficExportFormat) {
			if !valid() {
				return
			}
			hint := metadata.Alias
			if hint == "" {
				hint = metadata.Key
			}
			w.exporter.Export(format, ExportOptions{HistoryKey: metadata.Key, FilenameHint: hint})
		}),
		{ID: "rename", Label: locales.HistoryRename(), Icon: lucide.Pencil(), Disabled: w.clearingHistory.Get(), OnSelect: func() {
			if valid() {
				w.showHistoryAliasDialog(metadata.Key)
			}
		}},
		{ID: "delete", Label: locales.CommonDelete(), Icon: lucide.Trash(), Color: nui.Error, OnSelect: func() {
			if valid() {
				w.askDeleteHistory(metadata)
			}
		}},
	}
}

// sessionExportItem is the Export submenu of the live capture or a saved
// session: CSV and HAR.
func sessionExportItem(disabled bool, export func(logic.TrafficExportFormat)) nui.MenuItem {
	formats := []logic.TrafficExportFormat{logic.ExportCSV, logic.ExportHAR}
	children := make([]nui.MenuItem, len(formats))
	for index, format := range formats {
		children[index] = nui.MenuItem{ID: "export-" + string(format), Label: exportFormatLabel(format), Disabled: disabled, OnSelect: func() { export(format) }}
	}
	return nui.MenuItem{ID: "export", Label: locales.TrafficExportTitle(), Icon: lucide.FileDown(), Children: children}
}

func (w *Workspace) askDeleteHistory(metadata *proxyservice.HistoryMetadata) {
	key := metadata.Key
	w.Confirm.Ask(widgets.ConfirmRequest{
		Title: locales.CommonDelete(), Message: locales.HistoryDeleteConfirm(), CancelLabel: locales.CommonCancel(),
		Confirm: widgets.ConfirmAction{Label: locales.CommonDelete(), Color: nui.Error, Run: func() {
			w.Data.History.Delete(key, func(err error) {
				if err != nil {
					w.Notifier.Error(err.Error())
					return
				}
				if w.Data.Workbench.CaptureSelection == historyItemPrefix+key {
					w.Data.Workbench.SelectCaptureItem(store.CaptureItemLive)
				}
				w.Notifier.Success(locales.CommonDeleted())
			})
		}},
	})
}

func (w *Workspace) askClearHistories() {
	w.Confirm.Ask(widgets.ConfirmRequest{
		Title: locales.HistoryClearAll(), Message: locales.HistoryClearAllConfirm(), CancelLabel: locales.CommonCancel(),
		Confirm: widgets.ConfirmAction{Label: locales.HistoryClearAll(), Color: nui.Error, Run: func() {
			w.clearingHistory.Set(true)
			w.Data.History.ClearAll(func(err error) {
				w.clearingHistory.Set(false)
				if err != nil {
					w.Notifier.Error(err.Error())
					return
				}
				if _, open := w.selectedHistory(); open {
					w.Data.Workbench.SelectCaptureItem(store.CaptureItemLive)
				}
			})
		}},
	})
}

// How long HAR import results stay, as in FlowLens 1.0.5: longer when a file
// failed, so its reason can be read.
const (
	harImportResultTime = 5 * time.Second
	harImportFailedTime = 8 * time.Second
)

// ImportHAR imports paths, or asks for files when paths is nil.
func (w *Workspace) ImportHAR(paths []string) {
	history := w.Data.History
	if history == nil || history.Importing {
		return
	}
	if paths != nil {
		w.startImport(paths)
		return
	}
	if w.Host.PickHARFiles == nil {
		return
	}
	pick := w.Host.PickHARFiles
	desktopruntime.Run(w.Data.Runtime.Jobs, jobPickHAR, func(context.Context) ([]string, error) {
		return pick()
	}, func(chosen []string, err error) {
		if err != nil {
			w.Notifier.Error(locales.HarImportFailed(err.Error()))
			return
		}
		w.startImport(chosen)
	})
}

func (w *Workspace) startImport(paths []string) {
	w.Data.History.ImportHAR(paths, runtime.GOOS == "windows", w.finishImport)
}

func (w *Workspace) finishImport(summary store.HARImportSummary) {
	history := w.Data.History
	if summary.First != nil {
		history.LoadList()
		w.openHistory(summary.First.Key)
		// The list refresh is asynchronous. Use the import result's metadata
		// now, rather than leaving the new tab named after its internal key.
		if workspace := w.Data.Workspace; workspace != nil {
			workspace.OpenHistoryTab(summary.First.Key, historyTabTitle(summary.First))
		}
	}
	result := locales.HarImportResult(strconv.Itoa(summary.Failed), strconv.Itoa(summary.Files), strconv.Itoa(summary.Imported), strconv.Itoa(summary.Missing), strconv.Itoa(summary.Skipped))
	first := ""
	if summary.FirstFailedFile != "" {
		reason := summary.FirstFailure
		if summary.NoEntries {
			reason = locales.HarImportNoEntries()
		}
		first = locales.HarImportFileFailed(reason, summary.FirstFailedFile)
	}
	failed, finished := w.Notifier.WithTimeout(harImportFailedTime), w.Notifier.WithTimeout(harImportResultTime)
	switch {
	case summary.Failed > 0 && summary.Files == 0:
		failed.Error(first)
	case summary.Failed > 0:
		failed.Titled(widgets.SeverityWarning, first, result)
	case summary.Skipped > 0 || summary.Missing > 0:
		finished.Warning(result)
	default:
		finished.Success(result)
	}
}

// dropTarget makes content accept dropped HAR files.
func (w *Workspace) dropTarget(theme nui.Theme, element ui.Element) {
	history := w.Data.History
	if history == nil {
		return
	}
	over := ui.NewSignal(false)
	element.OnFileDragOver(over.Set).OnFileDrop(func(paths []string) {
		over.Set(false)
		if len(paths) > 0 {
			w.ImportHAR(paths)
		}
	})
	element.Children(func() {
		ui.Show(func() bool { history.Observe(); return over.Get() && !history.Importing }, func() {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Align(s.Center), s.Justify(s.Center),
				s.Background(func() s.Color { return theme.Get().Elevated.Alpha(0.9) }), s.BorderWidth(2), s.BorderColor(func() s.Color { return theme.Get().Primary })).Children(func() {
				ui.Text(locales.HarImportDropHint).Style(apptheme.FontSize(14), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Primary }))
			})
		})
	})
}

func (w *Workspace) historyPane(theme nui.Theme) {
	history := w.Data.History
	ui.Show(func() bool {
		history.Observe()
		history.Traffic.ObserveEntries()
		return history.Traffic.Key == "" && !history.LoadingHistory
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(locales.HistorySelectHint).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
		})
	}, func() {
		BuildFilterBar(theme, history.Filter, &w.historyFilterFocus)
		area := ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Show(func() bool {
				store.HistoryDetailData{History: history}.ObserveDetail()
				return w.HistoryDetail != nil && history.Traffic.Selected != nil && history.Traffic.ShowDetailPanel
			}, func() {
				w.buildSplit(theme, "history", func() { w.historyTable(theme) }, func() { w.HistoryDetail(theme) })
			}, func() { w.historyTable(theme) })
		})
		w.dropTarget(theme, area)
	})
}

func (w *Workspace) historyTable(theme nui.Theme) {
	loading := func() bool { w.Data.History.Observe(); return w.Data.History.LoadingHistory }
	ui.Box().Key("history-table").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Disabled(loading).DimDisabled(false).Children(func() { w.HistoryTable.Build(theme) })
		ui.Watch(loading, func(on, _ bool) {
			if on {
				w.HistoryTable.menu.Set(false)
			}
		})
		ui.Show(loading, func() {
			ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.ZIndex(1), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color { return theme.Get().Background.Alpha(0.65) })).Role(ui.RoleStatus).Label(locales.AppLoading).Busy(true).Children(func() {
				widgets.Spinner(theme).Style(s.Width(24), s.Height(24), s.TextColor(func() s.Color { return theme.Get().Primary }))
			})
		})
	})
}
