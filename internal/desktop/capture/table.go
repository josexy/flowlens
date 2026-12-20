package capture

import (
	"context"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type columnDefinition struct {
	key      logic.TrafficColumnKey
	title    func() string
	width    float32
	minWidth float32
	align    s.Alignment
}

var columnDefinitions = []columnDefinition{
	{key: logic.ColumnID, title: locales.TrafficId, width: 80, minWidth: 60},
	{key: logic.ColumnMethod, title: locales.TrafficMethod, width: 100, minWidth: 70},
	{key: logic.ColumnHost, title: locales.TrafficHost, width: 200, minWidth: 120},
	{key: logic.ColumnPath, title: locales.TrafficPath, width: 0, minWidth: 120},
	{key: logic.ColumnProcess, title: locales.TrafficProcess, width: 160, minWidth: 120},
	{key: logic.ColumnStatusCode, title: locales.TrafficStatus, width: 80, minWidth: 70},
	{key: logic.ColumnType, title: locales.TrafficType, width: 80, minWidth: 70},
	{key: logic.ColumnDestination, title: locales.TrafficDestination, width: 150, minWidth: 120},
	{key: logic.ColumnProtocol, title: locales.TrafficProtocol, width: 100, minWidth: 80},
	{key: logic.ColumnDuration, title: locales.TrafficDuration, width: 100, minWidth: 80},
	{key: logic.ColumnSize, title: locales.TrafficSize, width: 100, minWidth: 80},
}

// TableDependencies are what a table needs besides its traffic.
type TableDependencies struct {
	Dispatcher     *shortcuts.Dispatcher
	OpenBreakpoint func(entry *logic.TrafficEntry)
	Runtime        store.Runtime
	Settings       *store.SettingsStore
	Notifier       *widgets.Notifier
	Confirm        *widgets.ConfirmDialog
	Icons          *widgets.ProcessIcons
	Resend         func(ctx context.Context, id uint64, config proxyservice.ResendConfig) (proxyservice.ResendResult, error)
	OpenEditor     func(entry *logic.TrafficEntry, body *proxyservice.TrafficBodyView, focus bool, historyKey string, done func(error))
	Exporter       *Exporter
	MacOS          bool
}

// GRPCInspector reads a request independently of the mounted panes. An error
// means that the user needs the request view to resolve or choose the input.
type GRPCInspector interface {
	EditGRPCRequest(job string, id uint64, focus bool, current func() bool, done func(string, error))
	ShowGRPCRequest()
}

// Only mounted rows own a position and record signal. A large history
// requires one numeric ID per entry besides the borrowed sorted view.
type visibleRecord struct {
	index *ui.Signal[int]
	value *ui.Signal[*logic.TrafficEntry]
	cells int
}

// Table owns the durable state. list only points to a mounted native list.
type Table struct {
	source Source
	deps   TableDependencies

	items             *ui.Signal[[]uint64]
	selection         *ui.Set[uint64]
	active, inspected *ui.Signal[uint64]
	sort              *ui.Signal[ui.SortOrder]
	layout            *ui.Signal[ui.TableLayout]
	scroll            *ui.ScrollState
	list              *ui.ListElement[uint64, uint64]
	mounted           map[uint64]*visibleRecord
	revision          *ui.Signal[uint64]
	epoch             *ui.Signal[uint64]
	activityRange     *ui.Signal[time.Duration]
	overviews         [2]*overviewView
	overviewArea      ui.Size
	overviewSnapshots [2]overviewSnapshot
	sorter            *logic.TrafficTableSorter
	rows              []*logic.TrafficEntry
	rowsVersion       uint64
	rowsSort          logic.TrafficSort
	rowsComputed      bool
	timelineIDs       []uint64
	timelineVersion   uint64
	fullOrder         []string

	hovered, wasAtEdge, focusRequested bool
	revealing                          bool
	arrowMove                          bool
	stopDetailDelay                    func()

	menu, headerOpen         *ui.Signal[bool]
	menuTarget               tableMenuTarget
	resend                   resendDialog
	clipboard                *ui.Signal[*string]
	HistoryKey, HistoryAlias func() string
	GRPC                     GRPCInspector
	CellBuilds               int
}

func NewTable(source Source, deps TableDependencies) *Table {
	return &Table{source: source, deps: deps, resend: newResendDialog(), sorter: logic.NewTrafficTableSorter(source.Filter().ProcessingPolicy()),
		items: ui.NewSignalFunc([]uint64(nil), nil), selection: ui.NewSet[uint64](), activityRange: ui.NewSignal(time.Duration(0)),
		active: ui.NewSignal(uint64(0)), inspected: ui.NewSignal(uint64(0)), sort: ui.NewSignal(ui.SortOrder{}),
		layout: ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal), scroll: ui.NewScrollState(),
		mounted: make(map[uint64]*visibleRecord), revision: ui.NewSignal(uint64(0)), epoch: ui.NewSignal(uint64(0)),
		clipboard: ui.NewSignal[*string](nil), menu: ui.NewSignal(false), headerOpen: ui.NewSignal(false), wasAtEdge: true,
	}
}

// Reset releases a discarded source immediately, including hidden views.
// A new native list also discards the previous Shift anchor and drag.
func (t *Table) Reset() {
	t.overviewSnapshots = [2]overviewSnapshot{}
	for _, v := range t.overviews {
		if v != nil {
			v.stop()
			v.result.Set(nil)
		}
	}
	if t.GRPC != nil {
		t.deps.Runtime.Jobs.Cancel(t.grpcEditJob())
	}
	t.cancelDetailDelay()
	t.rows, t.rowsComputed, t.rowsVersion, t.rowsSort = nil, false, 0, logic.TrafficSort{}
	t.timelineIDs, t.timelineVersion = nil, 0
	t.sorter = logic.NewTrafficTableSorter(t.source.Filter().ProcessingPolicy())
	t.hovered, t.wasAtEdge, t.focusRequested, t.revealing = false, true, false, false
	t.scroll.ScrollTo(0, 0)
	t.menuTarget = tableMenuTarget{}
	t.menu.Set(false)
	t.headerOpen.Set(false)
	t.clipboard.Set(nil)
	t.resend.reset()
	t.items.Set(nil)
	t.activityRange.Set(0)
	t.active.Set(0)
	t.inspected.Set(0)
	t.selection.Replace()
	t.epoch.Set(t.epoch.Peek() + 1)
}

func (t *Table) trafficSort() logic.TrafficSort {
	sort := t.sort.Peek()
	if sort.Column == "" {
		return logic.TrafficSort{}
	}
	order := logic.SortAsc
	if sort.Descending {
		order = logic.SortDesc
	}
	return logic.TrafficSort{Key: logic.TrafficColumnKey(sort.Column), Order: order}
}

func (t *Table) visibleColumns() []columnDefinition {
	hidden := map[string]bool{}
	for _, key := range t.deps.Settings.HiddenTrafficColumns() {
		hidden[key] = true
	}
	columns := make([]columnDefinition, 0, len(columnDefinitions))
	for _, column := range columnDefinitions {
		if !hidden[string(column.key)] {
			columns = append(columns, column)
		}
	}
	return columns
}

func (t *Table) loadLayout() {
	order, widths := t.deps.Settings.TrafficColumnLayout()
	t.fullOrder = logic.CompleteColumnOrder(order)
	t.layout.Set(ui.TableLayout{Order: slices.Clone(t.fullOrder), Widths: widths})
}

// Persist only a completed gesture. Hidden columns keep their original slots.
func (t *Table) syncLayout(visible []columnDefinition) {
	layout := t.layout.Peek()
	moved := t.displayOrder(visible)
	order := logic.MergeVisibleColumnOrder(t.fullOrder, moved)
	widths := maps.Clone(layout.Widths)
	delete(widths, "row-fill")
	t.fullOrder = order
	t.deps.Settings.SetTrafficColumnLayout(order, widths)
}

// A wide time selection can share the table's immutable ID array. Publish
// a slice only when the filter confirms a single run of the same revision.
func (t *Table) timelineWindow(filter *store.FilterStore) (items []uint64, full bool) {
	n := len(t.rows)
	if filter.ProcessingPolicy() != logic.TrafficSnapshot || t.rowsSort != (logic.TrafficSort{}) || n <= store.TrafficEntryCap {
		t.timelineIDs = nil
		return nil, false
	}
	offset, total, version := filter.TimelineWindow()
	if version == t.timelineVersion && len(t.timelineIDs) == total && offset >= 0 && n*2 >= total {
		return t.timelineIDs[offset : offset+n : offset+n], false
	}
	// Never keep a second array for sparse matches or a large backing
	// array for a small result.
	t.timelineIDs, t.timelineVersion = nil, version
	return nil, n == total
}

// refreshRows consumes a borrowed result synchronously. Only a changed
// order reaches the native key scan. Patches update just mounted records.
func (t *Table) refreshRows() bool {
	filter := t.source.Filter()
	version := filter.Version()
	sort := t.trafficSort()
	if t.rowsComputed && version == t.rowsVersion && sort == t.rowsSort {
		return false
	}
	t.rowsComputed, t.rowsVersion, t.rowsSort = true, version, sort
	t.rows = t.sorter.Sort(filter.Filtered(), sort, version)
	current := t.items.Peek()
	items, full := t.timelineWindow(filter)
	changed := len(current) != len(t.rows)
	if !changed && items != nil {
		changed = !slices.Equal(current, items)
	} else if !changed {
		for i, item := range current {
			if t.rows[i].ID != item {
				changed = true
				break
			}
		}
	}
	if changed {
		if items == nil {
			items = make([]uint64, len(t.rows))
			for i, row := range t.rows {
				items[i] = row.ID
			}
		}
		// A timeline selection can replace tens of thousands of IDs.
		// Only probe mounted cells within their current ID range. This
		// also works for noncontiguous IDs and arbitrary sort orders.
		low, high := uint64(math.MaxUint64), uint64(0)
		for id := range t.mounted {
			low, high = min(low, id), max(high, id)
		}
		for i, id := range items {
			if id < low || id > high {
				continue
			}
			if mounted := t.mounted[id]; mounted != nil {
				mounted.index.Set(i)
			}
		}
		t.pruneSelection(items)
		t.items.Set(items)
	}
	if full {
		t.timelineIDs = t.items.Peek()
	}
	for id, mounted := range t.mounted {
		i := mounted.index.Peek()
		if i >= 0 && i < len(t.rows) && t.rows[i].ID == id {
			mounted.value.Set(t.rows[i])
		}
	}
	t.syncChoice(true)
	t.revision.Set(t.revision.Peek() + 1)
	return true
}

func (t *Table) bindRow(id uint64) *visibleRecord {
	row := t.mounted[id]
	if row == nil {
		i := t.rowIndex(id)
		var entry *logic.TrafficEntry
		if i >= 0 {
			entry = t.rows[i]
		}
		row = &visibleRecord{value: ui.NewSignal(entry), index: ui.NewSignal(i)}
		t.mounted[id] = row
	}
	row.cells++
	ui.OnCleanup(func() {
		row.cells--
		if row.cells == 0 {
			delete(t.mounted, id)
		}
	})
	return row
}

func (t *Table) atLatestEdge(first, last int) bool {
	return logic.IsAtLatestEdge(t.rowsSort, first, last-1, len(t.rows))
}

func (t *Table) showNewRequests() {
	live := t.source.Live()
	if live == nil {
		return
	}
	t.revealing = true
	live.ResumeLiveEviction()
	t.refreshRows()
	newest := -1
	var newestID uint64
	for index, entry := range t.rows {
		if entry.ID > newestID {
			newest, newestID = index, entry.ID
		}
	}
	if newest >= 0 && t.list != nil {
		t.list.ScrollTo(newest, s.Start)
	}
	if t.hovered {
		live.PauseLiveEviction()
	}
}

func (t *Table) applyPendingFocus() bool {
	id := t.source.PendingFocus()
	if id == 0 || t.list == nil {
		return false
	}
	index := t.rowIndex(id)
	if index < 0 {
		return false
	}
	t.replaceSelection(index)
	t.list.ScrollTo(index, s.Start)
	t.source.ClearPendingFocus()
	return true
}

func (t *Table) refresh() {
	before := t.items.Peek()
	previousSort := t.rowsSort
	t.refreshRows()
	if t.list == nil {
		return
	}
	if t.applyPendingFocus() {
		return
	}
	if t.source.Live() == nil || t.hovered || t.list.DragSelecting() {
		return
	}
	after := t.items.Peek()
	if len(after) == 0 || len(before) == len(after) && &before[0] == &after[0] {
		return
	}
	if !t.wasAtEdge && len(before) > 0 && previousSort == t.rowsSort {
		return
	}
	switch logic.TrafficLatestEdge(t.rowsSort) {
	case logic.EdgeStart:
		t.list.ScrollTo(0, s.Start)
	case logic.EdgeEnd:
		t.list.ScrollTo(len(after)-1, s.End)
	}
}

func (t *Table) holdWhileReading(hovered bool) {
	if t.list == nil || t.source.Live() == nil {
		return
	}
	first, last := t.list.Visible()
	if first == last {
		return
	}
	atEdge := t.atLatestEdge(first, last)
	entered, left := hovered && !t.hovered, !hovered && t.hovered
	t.hovered, t.wasAtEdge = hovered, atEdge
	live := t.source.Live()
	switch {
	case !t.revealing && (entered || !atEdge && logic.TrafficLatestEdge(t.rowsSort) != logic.EdgeUnknown || t.list.DragSelecting()):
		live.PauseLiveEviction()
	case left && atEdge && live.PendingLiveEntryCount() == 0:
		live.ResumeLiveEviction()
	}
	if atEdge || logic.TrafficLatestEdge(t.rowsSort) == logic.EdgeUnknown {
		t.revealing = false
	}
}

type columnSet struct {
	hidden              uint16
	epoch               uint64
	fixedPath, pathLast bool
}

func (t *Table) Build(theme nui.Theme) {
	c := ui.Current()
	ui.OnCleanup(t.suspendDetail)
	ui.Watch(t.clipboard.Get, func(text, _ *string) {
		if text != nil {
			c.WriteClipboard(*text)
			t.clipboard.Set(nil)
		}
	})
	ui.WatchFunc(func() ui.TableLayout {
		order, widths := t.deps.Settings.TrafficColumnLayout()
		return ui.TableLayout{Order: order, Widths: widths}
	}, func(_, _ ui.TableLayout) { t.loadLayout() }, ui.TableLayout.Equal)
	// The native table only publishes the layout when a gesture commits.
	// Observe it outside the table mount, since fixing Path replaces its
	// elastic tail in the same transaction.
	ui.WatchFunc(t.layout.Get, func(next, previous ui.TableLayout) {
		if previous.Order != nil && !next.Equal(previous) {
			t.syncLayout(ui.Untrack(t.visibleColumns))
		}
	}, ui.TableLayout.Equal)
	hidden := ui.NewMemo(func() uint16 {
		keys := t.deps.Settings.HiddenTrafficColumns()
		var mask uint16
		for i, column := range columnDefinitions {
			if slices.Contains(keys, string(column.key)) {
				mask |= 1 << i
			}
		}
		return mask
	})
	ui.Watch(hidden.Get, func(mask, _ uint16) {
		for i, column := range columnDefinitions {
			if mask&(1<<i) != 0 && string(column.key) == t.sort.Peek().Column {
				t.sort.Set(ui.SortOrder{})
			}
		}
	})
	type input struct {
		entries, filter, epoch uint64
		sort                   ui.SortOrder
	}
	ui.Watch(func() input {
		return input{t.source.ObserveEntries(), t.source.Filter().Observe(), t.epoch.Get(), t.sort.Get()}
	}, func(next, prev input) {
		if next.sort.Column != "" && next.sort.Column == prev.sort.Column && prev.sort.Descending && !next.sort.Descending {
			t.sort.Set(ui.SortOrder{})
		}
		t.refresh()
	})
	ui.WatchFunc(func() int { t.active.Get(); return t.selection.Len() }, func(_, _ int) {
		t.syncChoice(true)
		// On return to live capture the previous mount's timer is gone.
		// A history table resumes separately once its session is ready.
		if t.stopDetailDelay == nil && t.source.Live() != nil && t.source.Details().DetailDeferred() {
			t.resumeDetail()
		}
	}, nil)
	pane := ui.Column().Key("traffic-table-pane").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(func() s.Color { return theme.Get().Background }))
	pane.Children(func() {
		bindHeader := t.columnMenu(theme, pane)
		ui.DynamicOn(func() columnSet {
			layout := t.layout.Get()
			mask := hidden.Get()
			last := ""
			for _, name := range layout.Order {
				for i, column := range columnDefinitions {
					if name == string(column.key) && mask&(1<<i) == 0 {
						last = name
						break
					}
				}
			}
			return columnSet{mask, t.epoch.Get(), layout.Widths[string(logic.ColumnPath)] > 0, last == string(logic.ColumnPath)}
		}, func(set columnSet) { t.buildTable(theme, set, bindHeader) })
		if live := t.source.Live(); live != nil {
			ui.Show(func() bool { return live.PendingLiveEntryCount() > 0 }, func() { t.newRequestsButton(theme, live) })
		}
	})
	t.resend.build(theme, t)
}

func (t *Table) buildTable(theme nui.Theme, set columnSet, bindHeader func(ui.Element)) {
	visible := make([]columnDefinition, 0, len(columnDefinitions))
	for i, column := range columnDefinitions {
		if set.hidden&(1<<i) == 0 {
			visible = append(visible, column)
		}
	}
	flex := !set.fixedPath && slices.ContainsFunc(visible, func(col columnDefinition) bool { return col.key == logic.ColumnPath })
	fill := !flex || set.pathLast
	columns := make([]nui.TableColumn[uint64], 0, len(visible)+1)
	order := ui.NewMemoFunc(func() []string { t.layout.Get(); return t.displayOrder(visible) }, slices.Equal[[]string])
	build := func(key logic.TrafficColumnKey) func(uint64) {
		return func(item uint64) {
			row := t.bindRow(item)
			if key != "" {
				t.CellBuilds++
			}
			t.buildCell(theme, key, item, row, order, fill)
		}
	}
	for _, column := range visible {
		// headerCell binds both the visible title and the native column name.
		columns = append(columns, nui.TableColumn[uint64]{ID: string(column.key), Width: column.width, MinWidth: column.minWidth, Align: column.align, Sortable: nui.Set(true), Cell: build(column.key)})
	}
	if fill {
		var width float32
		if flex {
			width = 16
		}
		columns = append(columns, nui.TableColumn[uint64]{ID: "row-fill", Width: width, Fixed: true, Cell: build("")})
	}
	var pointer bool
	var mods ui.Modifiers
	table := widgets.Table(theme, t.items, func(item uint64) uint64 { return item }, columns, func() nui.KeyedTableOptions[uint64] {
		return nui.KeyedTableOptions[uint64]{Label: locales.TrafficColumns(), ManualSorting: true, Selected: t.selection, Active: t.active, Sort: t.sort, Columns: t.layout, BuildEmpty: func() {},
			OnActivate: func(id uint64) {
				if mods != 0 {
					return
				}
				if pointer && t.source.ShowDetail() {
					t.CloseDetails()
					return
				}
				if i := t.rowIndex(id); i >= 0 {
					t.showDetails(t.rows[i])
				}
			},
		}
	})
	// The native header reserves a track at the right even on an empty
	// table. Match the rest of the header band behind that track.
	table.Style(s.Background(func() s.Color { return headerBackground(theme.Get(), false) }))
	table.KeepOffset(true).DragSelect().HeaderCell(t.headerCell(theme, visible, bindHeader))
	list := table.Rows.Label(locales.TrafficColumns)
	// Keep the native scrollbar over the row. MyGo reserves a track in
	// every row, even in the absence of a scrollbar. Extend the rows by
	// that track, then inset the native thumb back inside the viewport.
	ui.Watch(func() float32 { return (ui.ScrollbarStyle{}).Resolve(theme.Get().Native()).TrackWidth }, func(track, _ float32) {
		list.ScrollbarInsets(s.Edges{Right: track})
	})
	list.Style(s.Background(func() s.Color { return theme.Get().Background }), s.MarginRight(func() float32 { return -(ui.ScrollbarStyle{}).Resolve(theme.Get().Native()).TrackWidth }))
	list.SelectionColor(s.Transparent)
	t.list = list
	if t.source.PendingFocus() == 0 && t.source.Live() != nil && t.wasAtEdge && logic.TrafficLatestEdge(t.rowsSort) == logic.EdgeEnd && !t.hovered {
		t.scroll.ScrollTo(0, math.MaxFloat32)
	}
	// A reveal may have arrived while this page was hidden. Replace
	// TrackScroll's restoration intent before binding the new list.
	if id := t.source.PendingFocus(); id != 0 {
		if index := t.rowIndex(id); index >= 0 {
			t.scroll.ScrollTo(0, float32(index)*widgets.TableRowHeight(theme.Peek()))
		}
	}
	list.TrackScroll(t.scroll)
	ui.Watch(t.source.ObserveFocus, func(_, _ uint64) { t.applyPendingFocus() })
	if t.focusRequested {
		list.Focus()
		t.focusRequested = false
	}
	ui.OnCleanup(func() {
		if list.FocusWithin() {
			t.focusRequested = true
		}
		if t.list == list {
			if live := t.source.Live(); live != nil && t.hovered && t.wasAtEdge {
				live.ReleaseLiveHover()
			}
			t.hovered = false
			t.list = nil
		}
	})
	keyboard := ui.NewSignal(false)
	list.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			t.arrowMove = false
			keyboard.Set(false)
			pointer, mods = true, ev.Mods
		case ui.InputKeyDown:
			// The native list still owns movement, ranges and scrolling.
			t.arrowMove = ev.Key == ui.KeyUp || ev.Key == ui.KeyDown
			keyboard.Set(true)
			pointer, mods = false, ev.Mods
		case ui.InputKeyUp:
			t.arrowMove = false
		case ui.InputPointerUp:
			if ev.Canceled {
				pointer = false
			} else if t.stopDetailDelay != nil {
				// Clicking the pending row may leave native selection unchanged.
				t.resumeDetail()
			}
			t.holdWhileReading(t.hovered)
		}
	})
	table.OnHover(t.holdWhileReading)
	ui.Watch(func() [2]float32 { return [2]float32{t.scroll.Y(), t.scroll.MaxY()} }, func(_, _ [2]float32) { t.holdWhileReading(t.hovered) })
	t.bindMenu(theme, list.Element, keyboard)
}

func (t *Table) newRequestsButton(theme nui.Theme, live LiveControl) {
	ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(12), s.Justify(s.Center)).Children(func() {
		nui.Button(theme, func() string { return locales.TrafficShowNewRequests(strconv.Itoa(live.PendingLiveEntryCount())) }, func() nui.ButtonOptions {
			icon := lucide.RefreshCw()
			t.sort.Get()
			switch logic.TrafficLatestEdge(t.trafficSort()) {
			case logic.EdgeStart:
				icon = lucide.ArrowUpToLine()
			case logic.EdgeEnd:
				icon = lucide.ArrowDownToLine()
			}
			return nui.ButtonOptions{Size: nui.SM, Leading: icon}
		}).OnClick(t.showNewRequests)
	})
}

func durationLabel(entry *logic.TrafficEntry) string {
	duration, known := logic.TrafficTotalDurationMicros(entry)
	if !known {
		return logic.FormatDurationMicros(0, -1)
	}
	return logic.FormatDurationMicros(0, duration)
}

func sizeLabel(entry *logic.TrafficEntry) string {
	size, known := logic.TrafficTotalSizeBytes(entry)
	if !known {
		return logic.FormatFileSize(logic.UnknownSize)
	}
	return logic.FormatFileSize(size)
}

func processName(process *proxyservice.ProcessInfo) string {
	switch {
	case process.DisplayName != "":
		return process.DisplayName
	case process.ProcessName != "":
		return process.ProcessName
	case process.PID != 0:
		return locales.TrafficProcessPid(strconv.FormatUint(uint64(process.PID), 10))
	default:
		return ""
	}
}

// columnMenuItems lets the user show and hide columns, as 1.0.5's header
// menu did: choosing a column keeps the menu open.
func (t *Table) columnMenuItems() []nui.MenuItem {
	settings := t.deps.Settings
	visible := t.visibleColumns()
	shown := make(map[logic.TrafficColumnKey]bool, len(visible))
	for _, column := range visible {
		shown[column.key] = true
	}
	onFailure := func(err error) {
		if err != nil {
			t.deps.Notifier.Error(locales.TrafficColumnSettingsSaveFailed(err.Error()))
		}
	}
	items := make([]nui.MenuItem, 0, len(columnDefinitions)+3)
	items = append(items, nui.MenuItem{ID: "columns", Label: locales.TrafficColumns(), Kind: nui.MenuLabel})
	for _, column := range columnDefinitions {
		checked := shown[column.key]
		items = append(items, nui.MenuItem{
			ID: "column-" + string(column.key), Label: column.title(), Checked: nui.Set(checked), Close: nui.Set(false),
			Disabled:        checked && len(visible) == 1,
			OnCheckedChange: func(on bool) { settings.SetTrafficColumnVisible(column.key, on, onFailure) },
		})
	}
	return append(items, widgets.MenuSeparator("columns-separator"), nui.MenuItem{
		ID: "show-all-columns", Label: locales.TrafficShowAllColumns(), Icon: lucide.ListChecks(), Close: nui.Set(false),
		Disabled: len(visible) == len(columnDefinitions),
		OnSelect: func() { settings.ShowAllTrafficColumns(onFailure) },
	})
}
