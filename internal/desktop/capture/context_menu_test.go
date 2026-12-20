package capture

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/menutest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// menuLabels returns the labels of items, "-" for separators.
func menuLabels(items []nui.MenuItem) []string {
	labels := make([]string, len(items))
	for index, item := range items {
		labels[index] = item.Label
		if item.Kind == nui.MenuSeparator {
			labels[index] = "-"
		}
	}
	return labels
}

// requireMenu checks that the menu on show lists want, and closes it.
func (f *fixture) requireMenu(items []nui.MenuItem, want ...string) {
	f.t.Helper()
	if got := menuLabels(items); !slices.Equal(got, want) {
		f.t.Fatalf("menu %q, want %q", got, want)
	}
	for _, item := range items {
		if item.Kind != nui.MenuAction {
			continue
		}
		if _, ok := menutest.Item(f.tester, item.Label); !ok {
			f.t.Fatalf("no item %q on show in %v", item.Label, f.tester.Texts())
		}
	}
	menutest.Close(f.tester, f.settle)
}

func TestMenusAreDrawnInTheWindowWith105Items(t *testing.T) {
	f := newHistoryFixture(t, entry(1, "a.test"))
	openRowMenu(t, f.fixture, "a.test")
	f.requireMenu(f.workspace.Table.menuItems(), locales.ContextMenuTrafficTableShowDetails(), locales.ContextMenuTrafficTableViewInWindow(), "Export", "-", "Copy as cURL", "-", "Copy", "-", "Edit", "Resend", "-", "Highlight", "-", "Delete")

	if err := menutest.Open(f.tester, f.settle, "Capture"); err != nil {
		t.Fatal(err)
	}
	f.requireMenu(f.workspace.captureMenuItems(), locales.TrafficExportTitle(), locales.CaptureRename())

	if err := menutest.Open(f.tester, f.settle, "session one"); err != nil {
		t.Fatal(err)
	}
	f.requireMenu(f.workspace.historyMenuItems(f.history.list[0]), locales.TrafficExportTitle(), locales.HistoryRename(), locales.CommonDelete())

	if err := menutest.Open(f.tester, f.settle, locales.TrafficMethod()); err != nil {
		t.Fatal(err)
	}
	columns := []string{locales.TrafficColumns()}
	for _, column := range columnDefinitions {
		columns = append(columns, column.title())
	}
	f.requireMenu(f.workspace.Table.menuItems(), append(columns, "-", locales.TrafficShowAllColumns())...)
}

func TestRenderViewInWindowMenu(t *testing.T) {
	f := newHistoryFixture(t, entry(1, "a.test"), entry(2, "b.test"))
	var id uint64
	var key string
	open := func(row *logic.TrafficEntry, history string) { id, key = row.ID, history }
	f.workspace.Table.deps.OpenDetailWindow = open
	f.workspace.HistoryTable.deps.OpenDetailWindow = open
	openRowMenu(t, f.fixture, "a.test")
	f.tester.Advance(time.Second)
	f.settle()
	rendertest.ShootThemes(t, f.tester, "view-in-window-menu", f.setDark)
	f.choose(locales.ContextMenuTrafficTableViewInWindow())
	if id != 1 || key != "" {
		t.Fatal(id, key)
	}
	f.requireSelection([]uint64{1}, 1, false)
	f.clickRow(ui.Cmd, "b.test")
	openRowMenu(t, f.fixture, "b.test")
	if err := menutest.Choose(f.tester, f.settle, locales.ContextMenuTrafficTableViewInWindow()); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("multi-selection: %v", err)
	}
	menutest.Close(f.tester, f.settle)
	f.click("session one")
	f.clickRow(0, "saved.test")
	f.tester.Key(ui.Shift, ui.KeyF10)
	f.settle()
	f.choose(locales.ContextMenuTrafficTableViewInWindow())
	if id != 11 || key != "k1" || f.workspace.HistoryTable.source.ShowDetail() {
		t.Fatal(id, key)
	}
}

func TestTrafficMenuLastItemIsFullyVisibleWithoutScrolling(t *testing.T) {
	f := newHistoryFixture(t, entry(1, "a.test"))
	openRowMenu(t, f.fixture, "a.test")
	f.tester.Advance(time.Second)
	f.settle()
	menu, ok := f.tester.AccessByRole(ui.RoleMenu, "")
	if !ok {
		t.Fatal("no menu")
	}
	last, ok := menutest.Item(f.tester, locales.CommonDelete())
	if !ok || last.Bounds.H == 0 || last.Bounds.Y+last.Bounds.H > menu.Bounds.Y+menu.Bounds.H {
		t.Fatalf("last item %+v is clipped by menu %+v", last.Bounds, menu.Bounds)
	}
	if err := f.tester.Click(locales.CommonDelete()); err != nil {
		t.Fatalf("last item cannot be clicked without scrolling: %v", err)
	}
}

// openHighlightSubmenu opens the Highlight submenu of the open row menu.
func openHighlightSubmenu(t *testing.T, f *fixture) {
	t.Helper()
	if err := menutest.Choose(f.tester, f.settle, locales.ContextMenuTrafficTableHighlight()); err != nil {
		t.Fatalf("%v: %v", err, f.tester.Texts())
	}
	// Menus pop in, growing to their size.
	f.tester.Advance(time.Second)
	f.settle()
}

func TestRenderHighlightMenuWidth(t *testing.T) {
	f := newFixture(t, entry(1, "a.test"))
	for _, lang := range []string{"zh-Hans", "en"} {
		i18n.SetLocaleFunc(func() string { return lang })
		f.tester.SetLocale(lang)
		f.settle()
		openRowMenu(t, f, "a.test")
		openHighlightSubmenu(t, f)
		menu, ok := f.tester.AccessByRole(ui.RoleMenu, locales.ContextMenuTrafficTableHighlight())
		if !ok || menu.Bounds.W > 110 {
			t.Errorf("%s: expected a compact highlight menu, got %+v", lang, menu.Bounds)
		}
		rendertest.ShootThemes(t, f.tester, "highlight-menu-"+lang, f.setDark)
		menutest.Close(f.tester, f.settle)
	}

	// At the largest interface size the English names need more room.
	settings := f.data.Settings
	settings.BeginEdit()
	defer settings.EndEdit()
	settings.Draft.CommonConfig.AppFontSize = 24
	settings.PreviewDraftAppearance()
	f.settle()
	openRowMenu(t, f, "a.test")
	openHighlightSubmenu(t, f)
	menu, ok := f.tester.AccessByRole(ui.RoleMenu, locales.ContextMenuTrafficTableHighlight())
	tk := settings.Theme().Config.Light
	text := ui.ShapeText(locales.ContextMenuTrafficTableHighlightOrange(), s.Of(s.Font(tk.Font), s.FontSize(tk.FontSize)), 0).Width
	if !ok || menu.Bounds.W < text+40 || menu.Bounds.W > text+60 {
		t.Errorf("highlight menu %+v does not fit the swatch and %g DIP label", menu.Bounds, text)
	}
	rendertest.Shoot(t, f.tester, "highlight-menu-large")
}

func TestRenderHighlightSwatchesUse105Colors(t *testing.T) {
	want := []string{"#ef4444", "#f97316", "#eab308", "#22c55e", "#3b82f6", "#a855f7"}
	var got []string
	for _, option := range highlightColors {
		got = append(got, option.color)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("highlight colors %v, want %v", got, want)
	}
	f := newFixture(t, entry(1, "a.test"))
	openRowMenu(t, f, "a.test")
	openHighlightSubmenu(t, f)
	frame := f.tester.Image()
	for _, option := range highlightColors {
		item, ok := menutest.Item(f.tester, option.label())
		if !ok {
			t.Fatalf("no %q in %v", option.label(), f.tester.Texts())
		}
		var r, g, b uint8
		if _, err := fmt.Sscanf(option.color, "#%02x%02x%02x", &r, &g, &b); err != nil {
			t.Fatal(err)
		}
		// The 12 DIP swatch has a 1 DIP outline. Continuous corners on
		// macOS blend the outermost fill pixels with that outline.
		want := color.RGBA{r, g, b, 0xff}
		var fill image.Rectangle
		for y := int(item.Bounds.Y); y < int(item.Bounds.Y+item.Bounds.H); y++ {
			for x := int(item.Bounds.X); x < int(item.Bounds.X+25); x++ {
				if nearSwatchColor(frame.RGBAAt(x, y), want) {
					fill = fill.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		if fill.Dx() < 9 || fill.Dx() > 10 || fill.Dy() < 9 || fill.Dy() > 10 {
			t.Fatalf("swatch of %s has unexpected fill %v", option.color, fill)
		}
		center := fill.Min.Add(fill.Max).Div(2)
		if got := frame.RGBAAt(center.X, center.Y); got != want {
			t.Errorf("swatch of %s has center color %v, want %v", option.color, got, want)
		}
		if dy := item.Bounds.Center().Y - float32(fill.Min.Y+fill.Max.Y)/2; dy < -1 || dy > 1 {
			t.Errorf("swatch %v is not centered on item %v", fill, item.Bounds)
		}
	}
	if _, ok := menutest.Item(f.tester, locales.CommonClear()); !ok {
		t.Fatal("no Clear")
	}
}

func nearSwatchColor(a, b color.RGBA) bool {
	near := func(x, y uint8) bool { return max(x, y)-min(x, y) <= 4 }
	return near(a.R, b.R) && near(a.G, b.G) && near(a.B, b.B) && a.A == b.A
}

// As 1.0.5's: a right-click on a row not selected selects it alone and
// shows it in the detail panel, one on a selected row keeps the selection,
// and one past the rows opens no menu.
func TestRowMenuTargetsAsIn105(t *testing.T) {
	f := newFixture(t, entry(1, "a.test"), entry(2, "b.test"), entry(3, "c.test"))
	f.clickRow(0, "a.test")
	f.clickRow(ui.Shift, "b.test")
	openRowMenu(t, f, "b.test")
	if ids := f.workspace.Table.menuTarget.ids; !slices.Equal(ids, []uint64{1, 2}) {
		t.Fatalf("menu of %v", ids)
	}
	openRowMenu(t, f, "c.test")
	f.requireSelection([]uint64{3}, 3, false)
	if ids := f.workspace.Table.menuTarget.ids; !slices.Equal(ids, []uint64{3}) {
		t.Fatalf("menu of %v", ids)
	}
	menutest.Close(f.tester, f.settle)

	table, ok := f.tester.AccessNamed(locales.TrafficColumns())
	if !ok {
		t.Fatal("no table")
	}
	f.tester.RightClickAt(ui.Point{X: table.Bounds.X + table.Bounds.W/2, Y: table.Bounds.Y + table.Bounds.H - 20})
	f.settle()
	if menutest.Shown(f.tester) {
		t.Fatal("a right-click past the rows opened a menu")
	}
}

// The Menu key and Shift+F10 open the menu of the selection.
func TestRowMenuOpensFromTheKeyboard(t *testing.T) {
	f := newFixture(t, entry(1, "a.test"), entry(2, "b.test"))
	f.clickRow(0, "b.test")
	f.tester.Key(ui.Shift, ui.KeyF10)
	f.settle()
	if !menutest.Shown(f.tester) || !slices.Equal(f.workspace.Table.menuTarget.ids, []uint64{2}) {
		t.Fatalf("menu %v of %v", menutest.Shown(f.tester), f.workspace.Table.menuTarget.ids)
	}
	f.choose("Copy", "Row")
	if got := f.tester.Clipboard(); !strings.HasPrefix(got, "2\tGET\tb.test") {
		t.Fatalf("clipboard %q", got)
	}
}

func scrolledColumnMenuFixture(t *testing.T, source string) (*fixture, *Table) {
	t.Helper()
	f := newHistoryFixture(t, manyEntries(200)...)
	table := f.workspace.Table
	if source == "history" {
		f.history.entries["k1"] = manyEntries(200)
		f.click("session one")
		table = f.workspace.HistoryTable
	}
	table.list.ScrollTo(40, s.Start)
	f.settle()
	f.click("host41.test")
	return f.fixture, table
}

func TestHeaderMenuAfterScrollingKeepsSelection(t *testing.T) {
	for _, source := range []string{"capture", "history"} {
		t.Run(source, func(t *testing.T) {
			f, table := scrolledColumnMenuFixture(t, source)
			for _, title := range []string{locales.TrafficHost(), locales.TrafficPath()} {
				header := headerRect(t, f, title)
				f.tester.RightClickAt(ui.Point{X: header.X + 20, Y: header.Y + header.H/2})
				f.settle()
				if !table.menuTarget.header || !menutest.Shown(f.tester) {
					t.Fatalf("header %q opened target %+v", title, table.menuTarget)
				}
				if _, ok := menutest.Item(f.tester, locales.TrafficShowAllColumns()); !ok {
					t.Fatal("header menu has no column visibility controls")
				}
				if !slices.Equal(table.selectedIDs(), []uint64{41}) || table.source.SelectedEntry().ID != 41 {
					t.Fatalf("header menu changed selection: %v", table.selectedIDs())
				}
				menutest.Close(f.tester, f.settle)
			}
		})
	}
}

func TestRenderColumnMenuUpdatesTableDuringSave(t *testing.T) {
	for _, source := range []string{"capture", "history"} {
		t.Run(source, func(t *testing.T) {
			f, table := scrolledColumnMenuFixture(t, source)
			if source == "capture" {
				f.tester.SetLocale("zh-Hans")
				f.settle()
			}
			if err := menutest.Open(f.tester, f.settle, locales.TrafficHost()); err != nil {
				t.Fatal(err)
			}
			f.tester.Advance(time.Second)
			stable, ok := menutest.Item(f.tester, locales.TrafficSize())
			if !ok {
				t.Fatal("missing Size item")
			}
			before := f.tester.Image()
			// Do not drain the save completion between clicks.
			choose := func(label string) {
				t.Helper()
				if err := menutest.Choose(f.tester, func() { f.tester.Frame() }, label); err != nil {
					t.Fatal(err)
				}
				item, ok := menutest.Item(f.tester, stable.Name)
				if !ok || item.Bounds != stable.Bounds || item.Disabled {
					t.Fatalf("menu moved or dimmed after choosing %q: %+v", label, item)
				}
				rendertest.RequireSamePixels(t, before, f.tester.Image(), stable.Bounds, stable.Name)
			}
			choose(locales.TrafficHost())
			if _, ok := f.tester.AccessByRole(ui.RoleColumnHeader, locales.TrafficHost()); ok {
				t.Fatal("hidden trigger is still a table column")
			}
			f.requireNoText("host41.test")
			choose(locales.TrafficPath())
			if _, ok := f.tester.AccessByRole(ui.RoleColumnHeader, locales.TrafficPath()); ok {
				t.Fatal("second column is still visible")
			}
			f.settle()
			snapshot, err := f.service.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(snapshot.TrafficTableConfig.HiddenColumns, []string{"host", "path"}) {
				t.Fatalf("saved columns: %v", snapshot.TrafficTableConfig)
			}
			rendertest.ShootThemes(t, f.tester, "column-menu-"+source, f.setDark)
			choose(locales.TrafficShowAllColumns())
			f.requireText("host41.test")
			if !slices.Equal(table.selectedIDs(), []uint64{41}) {
				t.Fatal("column changes lost the selection")
			}
			menutest.Close(f.tester, f.settle)
			if menutest.Shown(f.tester) || len(f.data.Settings.HiddenTrafficColumns()) != 0 {
				t.Fatal("Show All or dismissal failed")
			}
		})
	}
}

func TestColumnMenuKeyboardOnEmptyTable(t *testing.T) {
	f := newFixture(t)
	id := locales.TrafficId()
	if err := f.tester.Focus(id); err != nil {
		t.Fatal(err)
	}
	f.tester.Key(0, ui.KeyContextMenu)
	f.settle()
	if !menutest.Shown(f.tester) {
		t.Fatal("the menu key did not open the column menu")
	}
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	if !f.tester.Focused(id) {
		t.Fatal("closing without changing columns lost the trigger")
	}
	f.tester.Key(ui.Shift, ui.KeyF10)
	f.settle()
	for _, visible := range []bool{false, true} {
		f.tester.Key(0, ui.KeyEnter)
		f.settle()
		item, ok := menutest.Item(f.tester, id)
		_, shown := f.tester.AccessByRole(ui.RoleColumnHeader, id)
		if !ok || item.Checked != visible || shown != visible {
			t.Fatalf("ID menu and column disagree: %+v, shown=%t", item, shown)
		}
	}
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	if menutest.Shown(f.tester) {
		t.Fatal("Escape did not dismiss the column menu")
	}
	if !f.tester.Focused(id) && !f.tester.Focused(locales.TrafficColumns()) {
		t.Fatal("closing the column menu lost keyboard focus")
	}
}

func TestRowMenuAfterColumnChangesAndScrolling(t *testing.T) {
	f := newFixtureSized(t, manyEntries(200), 2400, 800)
	table := f.workspace.Table
	for _, layout := range []string{"default", "reordered-hidden", "fixed-path"} {
		if layout == "reordered-hidden" {
			f.data.Settings.SetTrafficColumnVisible(logic.ColumnID, false, nil)
			table.layout.Set(ui.TableLayout{Order: append([]string{"host"}, slices.DeleteFunc(slices.Clone(table.fullOrder), func(key string) bool { return key == "host" })...), Widths: table.layout.Peek().Widths})
		}
		if layout == "fixed-path" {
			table.layout.Set(ui.TableLayout{Widths: map[string]float32{"path": 150}, Order: table.layout.Peek().Order})
		}
		table.list.ScrollTo(40, s.Start)
		f.settle()
		f.clickRow(0, "host41.test")
		f.clickRow(ui.Shift, "host42.test")
		viewport, _ := f.tester.AccessByRole(ui.RoleTable, locales.TrafficColumns())
		row, ok := f.tester.AccessByRole(ui.RoleRow, "42")
		if !ok {
			t.Fatal("scrolled row missing")
		}
		// Include the trailing fill cell when Path has a saved width.
		f.tester.RightClickAt(ui.Point{X: viewport.Bounds.X + viewport.Bounds.W - 8, Y: row.Bounds.Y + row.Bounds.H/2})
		f.settle()
		if !menutest.Shown(f.tester) || !slices.Equal(table.menuTarget.ids, []uint64{41, 42}) {
			t.Fatalf("%s: menu lost the selected group: %+v", layout, table.menuTarget)
		}
		menutest.Close(f.tester, f.settle)
	}
	f.data.Traffic.ResetState()
	f.settle()
	viewport, _ := f.tester.AccessByRole(ui.RoleTable, locales.TrafficColumns())
	f.tester.RightClickAt(ui.Point{X: viewport.Bounds.X + viewport.Bounds.W - 8, Y: viewport.Bounds.Y + 100})
	f.settle()
	if menutest.Shown(f.tester) {
		t.Fatal("empty table reused an old row's committed bounds")
	}
}
