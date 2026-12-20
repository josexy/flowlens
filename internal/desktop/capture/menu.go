package capture

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	maxEditEntries      = 50
	quickResendCount    = 5
	quickResendInterval = 1000
)

type highlightColor struct {
	name  string
	color string
	label func() string
}

var highlightColors = []highlightColor{
	{"red", "#ef4444", locales.ContextMenuTrafficTableHighlightRed},
	{"orange", "#f97316", locales.ContextMenuTrafficTableHighlightOrange},
	{"yellow", "#eab308", locales.ContextMenuTrafficTableHighlightYellow},
	{"green", "#22c55e", locales.ContextMenuTrafficTableHighlightGreen},
	{"blue", "#3b82f6", locales.ContextMenuTrafficTableHighlightBlue},
	{"purple", "#a855f7", locales.ContextMenuTrafficTableHighlightPurple},
}

var errRequestBodyUnavailable = errors.New("request body unavailable")

// selectedEntries returns the chosen rows in table order.
func (t *Table) selectedEntries() []*logic.TrafficEntry {
	entries := make([]*logic.TrafficEntry, 0, t.selection.PeekLen())
	for _, entry := range t.rows {
		if t.selection.PeekHas(entry.ID) {
			entries = append(entries, entry)
		}
	}
	return entries
}

func allOf(entries []*logic.TrafficEntry, match func(*logic.TrafficEntry) bool) bool {
	return len(entries) > 0 && !slices.ContainsFunc(entries, func(entry *logic.TrafficEntry) bool { return !match(entry) })
}

func anyOf(entries []*logic.TrafficEntry, match func(*logic.TrafficEntry) bool) bool {
	return slices.ContainsFunc(entries, match)
}

// tableMenuTarget is what the table's context menu acts on: the header, or
// rows, or nothing, which opens no menu.
type tableMenuTarget struct {
	header bool
	ids    []uint64
}

// Keep the popup on the pane. A visibility change replaces the native table,
// including the header that received the original menu request.
func (t *Table) columnMenu(theme nui.Theme, pane ui.Element) func(ui.Element) {
	point := ui.NewSignal(ui.Point{})
	anchor := ui.Box().PassThrough(true).AccessHidden(true).Style(s.Position(s.Absolute), s.Width(0), s.Height(0),
		s.Left(func() float32 { return point.Get().X }), s.Top(func() float32 { return point.Get().Y }))
	widgets.ContextMenu(theme, anchor, t.headerOpen, t.columnMenuItems, func() nui.MenuOptions {
		return nui.MenuOptions{Label: locales.TrafficColumns(), Offset: nui.Set(float32(2))}
	})
	var keyboard bool
	ui.Watch(t.headerOpen.Get, func(open, was bool) {
		if !was || open || !t.menuTarget.header {
			return
		}
		t.menuTarget = tableMenuTarget{}
		if !keyboard {
			return
		}
		// Let the popup restore focus first. The header may have gone
		// away, or the user may have clicked another control.
		c := ui.Current()
		c.Post(func() {
			if pane.Valid() && !t.headerOpen.Peek() && !c.Root().FocusWithin() && t.list != nil && t.list.Valid() {
				t.list.Focus(ui.FocusOptions{PreventScroll: true, FocusVisible: true})
			}
		})
	})
	return func(cell ui.Element) {
		var press *ui.Point
		cell.OnMenuPress(func(at ui.Point) { press = &at })
		requested := ui.NewSignal(false)
		ui.ContextMenuBase(cell, requested)
		ui.Watch(requested.Get, func(open, _ bool) {
			if !open {
				return
			}
			requested.Set(false)
			// Keyboard requests have no pointer press. Open below the header.
			r := cell.Bounds()
			at := ui.Point{X: r.X, Y: r.Y + r.H}
			keyboard = press == nil
			if !keyboard {
				at, press = *press, nil
			}
			x, y, ok := pane.WindowToLocal(at.X, at.Y)
			if ok {
				point.Set(ui.Point{X: x, Y: y})
				t.menuTarget = tableMenuTarget{header: true}
				t.headerOpen.Set(true)
			}
		})
	}
}

// The list chooses a right-clicked row before the context trigger runs.
// A secondary press on empty space has no row. The keyboard acts directly
// on the selection, regardless of pointer position.
func (t *Table) bindMenu(theme nui.Theme, list ui.Element, keyboard *ui.Signal[bool]) {
	pointer := false
	blank := ui.NewSignal(false)
	ui.Watch(keyboard.Get, func(active, _ bool) {
		if active {
			blank.Set(false)
			pointer = false
		}
	})
	list.OnMenuPress(func(at ui.Point) {
		pointer = true
		y := at.Y - list.LayoutBounds().Y + ui.Untrack(t.scroll.Y)
		h := widgets.TableRowHeight(theme.Peek())
		t.menuTarget = tableMenuTarget{}
		blank.Set(y < 0 || y >= float32(len(t.rows))*h)
		if !blank.Peek() {
			t.menuTarget.ids = t.selectedIDs()
		}
		if t.menu.Peek() {
			pointer = false
			t.revision.Set(t.revision.Peek() + 1)
		}
	})
	ui.Watch(t.menu.Get, func(open, was bool) {
		if open && !pointer {
			t.menuTarget = tableMenuTarget{ids: t.selectedIDs()}
		}
		if was && !open {
			t.menuTarget = tableMenuTarget{}
		}
		pointer = false
	})
	widgets.ContextMenu(theme, list, t.menu, t.menuItems, func() nui.MenuOptions { return nui.MenuOptions{Disabled: blank.Get()} })
}

// selectedIDs returns the IDs of the rows selected, in table order.
func (t *Table) selectedIDs() []uint64 {
	entries := t.selectedEntries()
	ids := make([]uint64, len(entries))
	for index, entry := range entries {
		ids[index] = entry.ID
	}
	return ids
}

// menuItems returns the items of the table's context menu.
func (t *Table) menuItems() []nui.MenuItem {
	if t.menuTarget.header {
		return t.columnMenuItems()
	}
	t.revision.Get()
	t.selection.Len()
	entries := t.selectedEntries()
	if !sameTargets(entries, t.menuTarget.ids) {
		return nil
	}
	return t.guardActions(t.entryMenuItems(entries), entries, true)
}

func sameTargets(entries []*logic.TrafficEntry, ids []uint64) bool {
	if len(entries) != len(ids) {
		return false
	}
	for i, entry := range entries {
		if entry.ID != ids[i] {
			return false
		}
	}
	return true
}

// A menu callback can outlive its popup. Re-check the source, selection
// and record pointers at invocation, including nested menu actions.
func (t *Table) guardActions(items []nui.MenuItem, entries []*logic.TrafficEntry, requireSelection bool) []nui.MenuItem {
	generation := t.source.Generation()
	key := t.historyKey()
	var protect func([]nui.MenuItem)
	protect = func(items []nui.MenuItem) {
		for i := range items {
			item := &items[i]
			if run := item.OnSelect; run != nil {
				item.OnSelect = func() {
					if generation != t.source.Generation() || key != t.historyKey() {
						return
					}
					t.refreshRows()
					if !requireSelection {
						for _, row := range entries {
							if index := t.rowIndex(row.ID); index < 0 || t.rows[index] != row {
								return
							}
						}
					}
					if !requireSelection || slices.Equal(entries, t.selectedEntries()) {
						run()
					}
				}
			}
			protect(item.Children)
		}
	}
	protect(items)
	return items
}

// entryMenuItems returns the actions on entries, as 1.0.5's traffic menu
// listed them, or none without entries.
func (t *Table) entryMenuItems(entries []*logic.TrafficEntry) []nui.MenuItem {
	if len(entries) == 0 {
		return nil
	}
	first := entries[0]
	multiple := len(entries) > 1
	items := []nui.MenuItem{{
		ID: "show-details", Label: locales.ContextMenuTrafficTableShowDetails(), Disabled: multiple,
		OnSelect: func() { t.showDetails(first) },
	}, {
		ID: "view-in-window", Label: locales.ContextMenuTrafficTableViewInWindow(), Disabled: multiple || t.deps.OpenDetailWindow == nil,
		OnSelect: func() {
			if !multiple && t.deps.OpenDetailWindow != nil {
				t.deps.OpenDetailWindow(first, t.historyKey())
			}
		},
	}}
	if t.deps.Exporter != nil {
		items = append(items, t.exportMenuItem(entries))
	}
	canCurl := func(entry *logic.TrafficEntry) bool { return logic.CapabilitiesOf(entry).CanCopyCurl }
	if !multiple && first.BreakpointState != "" && t.historyKey() == "" && t.deps.OpenBreakpoint != nil {
		items = append(items, nui.MenuItem{ID: "breakpoint", Label: locales.BreakpointsOpenExecutor(), OnSelect: func() { t.deps.OpenBreakpoint(first) }})
	}
	if anyOf(entries, canCurl) {
		items = append(items, widgets.MenuSeparator("d1"),
			nui.MenuItem{ID: "copy-curl", Label: locales.ContextMenuTrafficTableCopyCurl(), OnSelect: func() { t.copyCurl(entries) }})
	}
	items = append(items, widgets.MenuSeparator("d2"), t.copyMenuItem(entries))
	if allOf(entries, func(entry *logic.TrafficEntry) bool { return logic.CapabilitiesOf(entry).CanEditRequest }) {
		items = append(items, widgets.MenuSeparator("d3"),
			nui.MenuItem{ID: "edit", Label: locales.ContextMenuTrafficTableEdit(), OnSelect: func() { t.editEntries(entries) }})
	}
	if !multiple && logic.CapabilitiesOf(first).CanResend {
		items = append(items, t.resendMenuItem(first))
	}
	return append(items,
		widgets.MenuSeparator("d4"), t.highlightMenuItem(entries),
		widgets.MenuSeparator("d5"),
		nui.MenuItem{ID: "delete", Label: locales.CommonDelete(), Color: nui.Error, OnSelect: func() { t.requestDelete(entries) }},
	)
}

func (t *Table) historyKey() string {
	if t.HistoryKey == nil {
		return ""
	}
	return t.HistoryKey()
}

func (t *Table) exportSelection(format logic.TrafficExportFormat, entries []*logic.TrafficEntry) {
	if len(entries) == 0 {
		return
	}
	ids := make([]uint64, len(entries))
	for index, entry := range entries {
		ids[index] = entry.ID
	}
	// As 1.0.5: a saved session's alias names the file, else the count.
	hint := "flowlens-selection-" + strconv.Itoa(len(entries))
	if t.HistoryAlias != nil {
		if alias := t.HistoryAlias(); alias != "" {
			hint = alias + "-selection"
		}
	}
	t.deps.Exporter.Export(format, ExportOptions{
		HistoryKey: t.historyKey(), IDs: ids, Entry: entries[0], FilenameHint: hint,
	})
}

func (t *Table) exportMenuItem(entries []*logic.TrafficEntry) nui.MenuItem {
	exporting := t.deps.Exporter.Busy()
	var children []nui.MenuItem
	for index, group := range logic.TrafficExportGroups {
		if index > 0 {
			children = append(children, widgets.MenuSeparator("export-separator-"+strconv.Itoa(index)))
		}
		for _, format := range group {
			unavailable := exporting || !anyOf(entries, func(entry *logic.TrafficEntry) bool { return logic.CanExportTraffic(entry, format) })
			children = append(children, nui.MenuItem{
				ID: "export-" + string(format), Label: exportFormatLabel(format), Disabled: unavailable,
				OnSelect: func() { t.exportSelection(format, entries) },
			})
		}
	}
	return nui.MenuItem{ID: "export", Label: locales.TrafficExportTitle(), Children: children}
}

func (t *Table) copyMenuItem(entries []*logic.TrafficEntry) nui.MenuItem {
	copyValues := func(values []string) {
		text := strings.Join(values, "\n")
		t.clipboard.Set(&text)
		t.deps.Notifier.Success(locales.ContextMenuTrafficTableCopied())
	}
	field := func(id, label string, name logic.CopyField) nui.MenuItem {
		return nui.MenuItem{ID: id, Label: label, OnSelect: func() {
			values := make([]string, len(entries))
			for index, entry := range entries {
				values[index] = logic.TrafficCopyValue(entry, name)
			}
			copyValues(values)
		}}
	}
	var children []nui.MenuItem
	if allOf(entries, logic.IsRawTCP) {
		children = append(children, field("copy-target", locales.ContextMenuTrafficTableCopyTarget(), logic.CopyTarget))
	} else {
		children = append(children,
			field("copy-url", locales.ContextMenuTrafficTableCopyUrl(), logic.CopyURL),
			field("copy-domain", locales.ContextMenuTrafficTableCopyDomain(), logic.CopyDomain),
			field("copy-path", locales.ContextMenuTrafficTableCopyPath(), logic.CopyPath),
			widgets.MenuSeparator("copy-separator-1"),
		)
	}
	children = append(children,
		field("copy-server-ip", locales.ContextMenuTrafficTableCopyServerip(), logic.CopyServerIP),
		field("copy-client-ip", locales.ContextMenuTrafficTableCopyClientip(), logic.CopyClientIP),
		field("copy-server-addr", locales.ContextMenuTrafficTableCopyServeraddr(), logic.CopyServerAddr),
		field("copy-client-addr", locales.ContextMenuTrafficTableCopyClientaddr(), logic.CopyClientAddr),
		widgets.MenuSeparator("copy-separator-2"),
		nui.MenuItem{ID: "copy-row", Label: locales.ContextMenuTrafficTableCopyRow(), OnSelect: func() {
			values := make([]string, len(entries))
			for index, entry := range entries {
				values[index] = t.rowText(entry)
			}
			copyValues(values)
		}},
	)
	return nui.MenuItem{ID: "copy", Label: locales.CommonCopy(), Children: children}
}

// rowText returns the visible columns of a row, separated by tabs.
func (t *Table) rowText(entry *logic.TrafficEntry) string {
	columns := t.visibleColumns()
	values := make([]string, len(columns))
	for index, column := range columns {
		values[index] = t.columnText(entry, column.key)
	}
	return strings.Join(values, "\t")
}

func (t *Table) columnText(entry *logic.TrafficEntry, key logic.TrafficColumnKey) string {
	orUnknown := func(value string) string {
		if value == "" {
			return logic.UnknownValue
		}
		return value
	}
	switch key {
	case logic.ColumnID:
		return strconv.FormatUint(entry.ID, 10)
	case logic.ColumnMethod:
		return logic.TrafficMethodLabel(entry)
	case logic.ColumnHost:
		return orUnknown(logic.TrafficTarget(entry))
	case logic.ColumnPath:
		return logic.TrafficPathLabel(entry)
	case logic.ColumnProcess:
		return t.processText(entry)
	case logic.ColumnStatusCode:
		return logic.TrafficStatusLabel(entry)
	case logic.ColumnType:
		return logic.TrafficTypeLabel(entry)
	case logic.ColumnDestination:
		return logic.TrafficDestinationIP(entry)
	case logic.ColumnProtocol:
		return orUnknown(logic.TrafficProtocol(entry))
	case logic.ColumnDuration:
		return logic.TrafficDurationLabel(entry)
	case logic.ColumnSize:
		return logic.TrafficSizeLabel(entry)
	default:
		return ""
	}
}

func (t *Table) processText(entry *logic.TrafficEntry) string {
	if entry.Metadata == nil || entry.Metadata.Process == nil {
		return logic.UnknownValue
	}
	process := entry.Metadata.Process
	switch process.Status {
	case proxyservice.ProcessStatusPending:
		return locales.TrafficProcessIdentifying()
	case proxyservice.ProcessStatusResolved:
		return processName(process)
	default:
		return logic.UnknownValue
	}
}

// collectBodies loads the bodies of entries one after another, stopping at the
// first failure.
func (t *Table) collectBodies(entries []*logic.TrafficEntry, done func([]*proxyservice.TrafficBodyView, error)) {
	generation := t.source.Generation()
	bodies := make([]*proxyservice.TrafficBodyView, 0, len(entries))
	var next func(int)
	next = func(index int) {
		if index == len(entries) {
			done(bodies, nil)
			return
		}
		t.source.LoadEntry(entries[index], func(entry *logic.TrafficEntry, view *proxyservice.TrafficBodyView) {
			if generation != t.source.Generation() {
				return
			}
			if entry == nil || view == nil || view.RequestBodyUnavailable {
				done(nil, errRequestBodyUnavailable)
				return
			}
			entries[index] = entry
			bodies = append(bodies, view)
			next(index + 1)
		})
	}
	next(0)
}

func (t *Table) copyCurl(entries []*logic.TrafficEntry) {
	var http []*logic.TrafficEntry
	for _, entry := range entries {
		if logic.CapabilitiesOf(entry).CanCopyCurl {
			http = append(http, entry)
		}
	}
	skipped := len(entries) - len(http)
	t.collectBodies(http, func(bodies []*proxyservice.TrafficBodyView, err error) {
		if err != nil {
			t.deps.Notifier.Error(locales.DetailRequestBodyUnavailable())
			return
		}
		commands := make([]string, len(http))
		for index, entry := range http {
			commands[index] = logic.BuildCurl(entry, bodies[index].RequestBody, bodies[index].RequestBodyBinary)
		}
		text := strings.Join(commands, "\n\n")
		t.clipboard.Set(&text)
		if skipped > 0 {
			t.deps.Notifier.Success(locales.ContextMenuTrafficTableCurlCopiedSkipped(strconv.Itoa(len(commands)), strconv.Itoa(skipped)))
			return
		}
		t.deps.Notifier.Success(locales.ContextMenuTrafficTableCopied())
	})
}

func (t *Table) grpcEditJob() string { return fmt.Sprintf("capture:edit-grpc:%p", t) }

func (t *Table) editEntries(entries []*logic.TrafficEntry) {
	if t.deps.OpenEditor == nil {
		return
	}
	if len(entries) > maxEditEntries {
		t.deps.Notifier.Warning(locales.ContextMenuTrafficTableEditLimit(strconv.Itoa(maxEditEntries)))
		return
	}
	generation, historyKey := t.source.Generation(), t.historyKey()
	current := func() bool { return generation == t.source.Generation() && historyKey == t.historyKey() }
	active, single := t.active.Peek(), len(entries) == 1
	var open func(int, bool)
	open = func(index int, focus bool) {
		if index == len(entries) || !current() {
			return
		}
		entry := entries[index]
		if proxyservice.IsGRPC(entry) {
			if t.GRPC == nil {
				t.deps.Notifier.Warning(locales.GrpcUnavailable())
				open(index+1, focus)
				return
			}
			valid := func() bool {
				if !current() || single && (t.active.Peek() != active || t.list == nil) {
					return false
				}
				t.refreshRows()
				return t.rowIndex(entry.ID) >= 0
			}
			t.GRPC.EditGRPCRequest(t.grpcEditJob(), entry.ID, focus, valid, func(key string, err error) {
				if err != nil {
					if single && valid() {
						if !t.selection.PeekHas(entry.ID) {
							t.replaceSelection(t.rowIndex(entry.ID))
						}
						t.GRPC.ShowGRPCRequest()
						t.showDetails(entry)
					}
					t.deps.Notifier.Warning(err.Error())
				}
				open(index+1, focus && key == "")
			})
			return
		}
		t.source.LoadEntry(entry, func(entry *logic.TrafficEntry, view *proxyservice.TrafficBodyView) {
			if !current() {
				return
			}
			if entry == nil || view != nil && view.RequestBodyUnavailable {
				t.deps.Notifier.Error(locales.DetailRequestBodyUnavailable())
				open(index+1, focus)
				return
			}
			t.deps.OpenEditor(entry, view, focus, historyKey, func(err error) {
				if err != nil {
					t.deps.Notifier.Error(err.Error())
				}
				open(index+1, focus && err != nil)
			})
		})
	}
	open(0, true)
}

func (t *Table) resendMenuItem(entry *logic.TrafficEntry) nui.MenuItem {
	children := make([]nui.MenuItem, 0, quickResendCount+2)
	for count := 1; count <= quickResendCount; count++ {
		children = append(children, nui.MenuItem{
			ID: "resend-" + strconv.Itoa(count), Label: locales.ContextMenuTrafficTableResendN(strconv.Itoa(count)),
			OnSelect: func() { t.quickResend(entry, count) },
		})
	}
	children = append(children, widgets.MenuSeparator("resend-separator"),
		nui.MenuItem{ID: "resend-times", Label: locales.ResendModalTitle(), OnSelect: func() { t.resend.show(entry.ID) }})
	return nui.MenuItem{ID: "resend", Label: locales.ContextMenuTrafficTableResend(), Children: children}
}

func (t *Table) quickResend(entry *logic.TrafficEntry, count int) {
	if t.deps.Resend == nil {
		return
	}
	generation := t.source.Generation()
	t.source.LoadEntry(entry, func(entry *logic.TrafficEntry, view *proxyservice.TrafficBodyView) {
		if generation != t.source.Generation() {
			return
		}
		if entry == nil || view != nil && view.RequestBodyUnavailable {
			t.deps.Notifier.Error(locales.DetailRequestBodyUnavailable())
			return
		}
		t.resend.quick(t, entry.ID, proxyservice.ResendConfig{IntervalMs: quickResendInterval, Count: count, UseProxy: true})
	})
}

func (t *Table) highlightMenuItem(entries []*logic.TrafficEntry) nui.MenuItem {
	apply := func(color string) {
		for _, entry := range entries {
			t.source.SetHighlight(entry.ID, color)
		}
	}
	children := make([]nui.MenuItem, 0, len(highlightColors)+2)
	for _, option := range highlightColors {
		children = append(children, widgets.SwatchMenuItem("highlight-"+option.name, option.label(), option.color, func() { apply(option.color) }))
	}
	children = append(children, widgets.MenuSeparator("highlight-separator"),
		nui.MenuItem{ID: "highlight-clear", Label: locales.CommonClear(), OnSelect: func() { apply("") }})
	return nui.MenuItem{ID: "highlight", Label: locales.ContextMenuTrafficTableHighlight(), Children: children}
}

func (t *Table) requestDelete(entries []*logic.TrafficEntry) {
	ids := make([]uint64, len(entries))
	for index, entry := range entries {
		ids[index] = entry.ID
	}
	if len(ids) == 1 {
		t.source.Delete(ids)
		return
	}
	generation := t.source.Generation()
	t.deps.Confirm.Ask(widgets.ConfirmRequest{
		Title:   locales.CommonDelete(),
		Message: locales.ContextMenuTrafficTableDeleteMultiConfirm(strconv.Itoa(len(ids))),
		Confirm: widgets.ConfirmAction{Label: locales.CommonDelete(), Color: nui.Error, Run: func() {
			if generation == t.source.Generation() && sameTargets(t.selectedEntries(), ids) {
				t.deleteConfirmed(ids)
			}
		}},
		CancelLabel: locales.CommonCancel(),
	})
}

func (t *Table) deleteConfirmed(ids []uint64) {
	t.source.Delete(ids)
	t.deps.Notifier.Success(locales.ContextMenuTrafficTableDeleteMultiSuccess(strconv.Itoa(len(ids))))
}
