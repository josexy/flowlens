package capture

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"
	"weak"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/menutest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

func TestCategoryListboxKeepsHiddenSelections(t *testing.T) {
	f := categoryFixture(t)
	f.click("api.test")
	f.click("cdn.test")
	f.workspace.category.search.Set("cdn")
	f.settle()
	f.click("cdn.test")
	if !slices.Equal(f.data.Filter.SelectedHosts, []string{"api.test"}) {
		t.Fatalf("search discarded a hidden selection: %v", f.data.Filter.SelectedHosts)
	}
	f.workspace.category.search.Set("")
	f.settle()
	f.click(locales.CategoryHost())
	f.click(locales.CategoryHost())
	if !f.checkMark("api.test") || f.checkMark("cdn.test") {
		t.Fatal("listbox did not restore selection after remounting")
	}
	f.click("api.test")
	f.click("Browser")
	f.click(locales.CategoryProcessUnidentified())
	if len(f.data.Filter.SelectedProcessKeys) != 2 || len(f.data.Filter.Filtered()) != 2 {
		t.Fatalf("process multiselect: %v", f.data.Filter.SelectedProcessKeys)
	}
	f.click(locales.CategoryProcess())
	f.click(locales.CategoryProcess())
	if !f.checkMark("Browser") || !f.checkMark(locales.CategoryProcessUnidentified()) {
		t.Fatal("process checks were lost after remounting")
	}
	f.click("Browser")
	if !slices.Equal(f.data.Filter.SelectedProcessKeys, []string{logic.ProcessCategoryUnavailableKey}) {
		t.Fatal(f.data.Filter.SelectedProcessKeys)
	}
}

func TestCategoryTreePreservesExpansionAndSelection(t *testing.T) {
	f := categoryFixture(t)
	f.click(locales.CategoryHost())
	f.click(locales.CategoryProcess())
	f.click("cdn.test")
	f.click("assets")
	f.click("app.js")
	leaf := f.workspace.category.activeLeaf.Peek()
	for _, query := range []string{"api", "", "nothing matches", ""} {
		f.workspace.category.search.Set(query)
		f.settle()
	}
	f.data.Traffic.AddOrUpdate(entry(3, "new.test"))
	f.data.Traffic.FlushPending()
	f.tester.Advance(time.Second)
	f.settle()
	item, ok := f.tester.AccessByRole(ui.RoleTreeItem, "app.js")
	if !ok || !item.Selected || f.workspace.category.activeLeaf.Peek() != leaf {
		t.Fatalf("expanded selected leaf lost after search/refresh: %+v", item)
	}
	f.click(locales.CategoryStructure())
	f.click(locales.CategoryStructure())
	item, ok = f.tester.AccessByRole(ui.RoleTreeItem, "app.js")
	if !ok || !item.Selected {
		t.Fatal("accordion remount lost the selected leaf")
	}
	rendertest.ShootThemes(t, f.tester, "category-expanded", f.setDark)
}

func TestCategoryLeafMenusUseCurrentSource(t *testing.T) {
	for _, source := range []string{"capture", "history"} {
		t.Run(source, func(t *testing.T) {
			live := entry(1, "api.test")
			saved := entry(1, "api.test")
			live.Path, live.URL = "/item", "http://api.test/item?source=capture"
			saved.Path, saved.URL = "/item", "http://api.test/item?source=history"
			h := newHistoryFixture(t, live)
			f := h.fixture
			f.tester.SetPreferences(ui.Preferences{ReduceMotion: true})
			if source == "history" {
				h.history.entries["k1"] = []*logic.TrafficEntry{saved}
				f.click("session one")
			}
			f.showCategories.Set(true)
			f.settle()
			f.click(locales.CategoryHost())
			f.click(locales.CategoryProcess())
			f.click("api.test")
			f.click("item")
			selected := f.data.Traffic.Selected
			if source == "history" {
				selected = f.data.History.Traffic.Selected
			}
			want := "http://api.test/item?source=" + source
			if selected == nil || selected.URL != want {
				t.Fatalf("leaf focused the wrong source: %+v", selected)
			}
			if err := menutest.Open(f.tester, f.settle, "item"); err != nil {
				t.Fatal(err)
			}
			f.choose(locales.CommonCopy(), locales.ContextMenuTrafficTableCopyUrl())
			if got := f.tester.Clipboard(); got != want {
				t.Fatalf("menu copied %q, want %q", got, want)
			}
			// Mouse selection must keep the tree's keyboard navigation and menu.
			f.click("item")
			f.tester.Key(ui.Shift, ui.KeyF10)
			f.settle()
			if !menutest.Shown(f.tester) {
				t.Fatal("Shift+F10 did not open the active leaf menu")
			}
			menutest.Close(f.tester, f.settle)
			f.tester.Key(0, ui.KeyLeft)
			f.tester.Key(0, ui.KeyLeft)
			f.settle()
			if _, ok := f.tester.AccessByRole(ui.RoleTreeItem, "item"); ok {
				t.Fatal("Left did not collapse the parent after using the menu")
			}
		})
	}
}

func TestCategoryTreeStartsBelowHeaderAfterClearingHostFilter(t *testing.T) {
	h := newHistoryFixture(t)
	f := h.fixture
	h.history.entries["k1"] = manyEntries(150)
	f.click("session one")
	f.tester.SetScale(1.5)
	f.showCategories.Set(true)
	f.settle()
	v := &f.workspace.category
	first := v.filteredRoots[0].Label
	// The filtered host is temporarily the first tree row. On clearing the
	// filter, two rows return above it while the tree is still offscreen.
	filter := v.filteredRoots[2].Label
	f.click(filter)
	if len(v.filteredRoots) != 1 {
		t.Fatalf("host filter left %d roots", len(v.filteredRoots))
	}
	f.click(filter)
	f.click(locales.CategoryHost())
	header, ok := f.tester.AccessByRole(ui.RoleDisclosure, locales.CategoryStructure())
	if !ok || header.Offscreen {
		t.Fatal("missing Structure header")
	}
	start, _ := v.tree.Visible()
	row, ok := f.tester.AccessByRole(ui.RoleTreeItem, first)
	if start != 0 || !ok || row.Offscreen || row.Bounds.Y != header.Bounds.Y+header.Bounds.H {
		t.Fatalf("tree starts at index %d, row %v, header %v", start, row.Bounds, header.Bounds)
	}
	f.tester.ClickAt(header.Bounds.Center())
	if v.tree != nil || v.expanded.PeekLen() != 0 {
		t.Fatal("a tree row intercepted the Structure header click")
	}
}

func TestCategoryListsKeepOuterOffsetAfterClearingSearch(t *testing.T) {
	entries := manyEntries(150)
	for _, entry := range entries {
		entry.Metadata = &proxyservice.Metadata{Process: &proxyservice.ProcessInfo{
			Status: proxyservice.ProcessStatusResolved, AppID: entry.Host, DisplayName: "App " + entry.Host,
		}}
	}
	f := newFixture(t, entries...)
	f.showCategories.Set(true)
	f.settle()
	v := &f.workspace.category
	v.search.Set(v.hosts[12].Host)
	f.settle()
	v.search.Set("")
	f.settle()
	host, _ := v.hostList.Visible()
	f.click(locales.CategoryHost())
	process, _ := v.processList.Visible()
	if host != 0 || process != 0 || v.scroll.Y() != 0 {
		t.Fatalf("first host %d, first process %d, outer offset %v", host, process, v.scroll.Y())
	}
}

func TestCategoryGroupsShareOuterScroll(t *testing.T) {
	entries := manyEntries(5000)
	for i, entry := range entries[:80] {
		entry.Metadata = &proxyservice.Metadata{Process: &proxyservice.ProcessInfo{
			Status: proxyservice.ProcessStatusResolved, AppID: fmt.Sprintf("app-%03d", i), DisplayName: fmt.Sprintf("App %03d", i),
		}}
	}
	f := newFixture(t, entries...)
	f.showCategories.Set(true)
	f.tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	f.settle()
	view := &f.workspace.category
	if first, last := view.hostList.Visible(); last-first > 40 {
		t.Fatalf("host list built an unbounded viewport: %d..%d", first, last)
	}
	f.tester.Scroll(ui.Point{X: 120, Y: 150}, 0, 480)
	f.settle()
	if view.scroll.Y() != 480 {
		t.Fatalf("wheel over hosts moved an inner list instead of the outer scroller: %v", view.scroll.Y())
	}
	if first, _ := view.hostList.Visible(); first < 10 {
		t.Fatalf("host viewport did not follow the outer scroller: first=%d", first)
	}
	// Every group contributes its complete height, while its native control
	// builds only the visible window. Wheel input anywhere moves the same bar.
	for _, group := range []*categoryViewport{&view.processView, &view.structureView} {
		scroll, ok := f.tester.AccessByRole(ui.RoleScroll, locales.CategoryTitle())
		if !ok {
			t.Fatal("no outer category scroller")
		}
		view.scroll.ScrollTo(0, view.scroll.Y()+group.bounds().Y-scroll.Bounds.Y)
		f.settle()
		before := view.scroll.Y()
		f.tester.Scroll(ui.Point{X: 120, Y: 150}, 0, 240)
		f.settle()
		if view.scroll.Y() != before+240 {
			t.Fatalf("wheel over group did not move outer scroll: %v -> %v", before, view.scroll.Y())
		}
	}
	view.scroll.ScrollTo(0, view.scroll.MaxY())
	f.settle()
	if start, end := view.tree.Visible(); end-start > 40 {
		n := end - start
		t.Fatalf("tree built %d rows for its bounded viewport", n)
	}
	if first, last := view.tree.Visible(); first < 4900 || last != len(entries) {
		t.Fatalf("cannot scroll to late tree nodes: first=%d", first)
	}
	for _, dark := range []bool{false, true} {
		f.setDark(dark)
		rendertest.SettleTheme(f.tester)
		rendertest.Shoot(t, f.tester, fmt.Sprintf("category-large-dark-%v", dark))
	}
	for _, height := range []int{500, 950} {
		f.tester.Resize(1400, float32(height))
		f.tester.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1.25})
		f.settle()
		view.scroll.ScrollTo(0, view.scroll.MaxY())
		f.settle()
		last := view.filteredRoots[len(view.filteredRoots)-1].Label
		item, ok := f.tester.AccessByRole(ui.RoleTreeItem, last)
		scroll, _ := f.tester.AccessByRole(ui.RoleScroll, locales.CategoryTitle())
		if !ok || item.Offscreen || item.Bounds.Y+item.Bounds.H > scroll.Bounds.Y+scroll.Bounds.H+1 {
			t.Fatalf("last row clipped after resize/text scaling: %+v, viewport=%v", item, scroll.Bounds)
		}
	}
}

func TestCategoryKeyboardRevealsRowsInOuterScroll(t *testing.T) {
	f := newFixture(t, manyEntries(200)...)
	f.tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	f.showCategories.Set(true)
	f.settle()
	view := &f.workspace.category
	hosts, _ := view.facets(f.data.Filter)
	f.tabToCategory(ui.RoleListItem, hosts[0].Host)
	f.tester.Key(0, ui.KeyEnd)
	f.settle()
	last := hosts[len(hosts)-1].Host
	if view.scroll.Y() == 0 || view.hostActive.Peek() != last {
		t.Fatalf("End failed to scroll the outer container: y=%v, active=%q", view.scroll.Y(), view.hostActive.Peek())
	}
	checkVisible := func(role ui.AccessRole, label string) {
		t.Helper()
		item, ok := f.tester.AccessByRole(role, label)
		viewport, _ := f.tester.AccessByRole(ui.RoleScroll, locales.CategoryTitle())
		if !ok || item.Offscreen || item.Bounds.Y < viewport.Bounds.Y || item.Bounds.Y+item.Bounds.H > viewport.Bounds.Y+viewport.Bounds.H+1 {
			t.Fatalf("%q is outside shared viewport: %+v, viewport=%v", label, item, viewport.Bounds)
		}
	}
	checkVisible(ui.RoleListItem, last)
	f.tester.Key(0, ui.KeyHome)
	f.settle()
	checkVisible(ui.RoleListItem, hosts[0].Host)
	f.tabToCategory(ui.RoleDisclosure, locales.CategoryHost())
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	f.click(locales.CategoryProcess())
	f.tabToCategory(ui.RoleTreeItem, hosts[0].Host)
	f.tester.Key(0, ui.KeyEnd)
	f.settle()
	checkVisible(ui.RoleTreeItem, last)
	f.tester.Key(0, ui.KeyRight)
	f.tester.Key(0, ui.KeyRight)
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	leaf := structureByKey(view.filteredRoots, view.activeLeaf.Peek())
	if leaf == nil {
		t.Fatal("keyboard did not select the last request")
	}
	checkVisible(ui.RoleTreeItem, leaf.Label)
	before := view.scroll.Y()
	for range 8 {
		f.settle()
	}
	if view.scroll.Y() != before {
		t.Fatalf("shared scroll drifted without input: %v -> %v", before, view.scroll.Y())
	}
}

func TestCategoryReopenMatchesSettledOnFirstFrame(t *testing.T) {
	entries := manyEntries(60)
	for i := range 25 {
		entries[i].Metadata = &proxyservice.Metadata{Process: &proxyservice.ProcessInfo{
			Status: proxyservice.ProcessStatusResolved, AppID: fmt.Sprintf("app-%02d", i), DisplayName: fmt.Sprintf("App %02d", i),
		}}
	}
	f := newFixture(t, entries...)
	f.tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	view := &f.workspace.category

	// First open must not collapse the inner viewport to 32 DIPs on frame 1.
	f.showCategories.Set(true)
	f.tester.Frame()
	if view.hostView.viewportHeight < 200 {
		t.Fatalf("first open frame collapsed host viewport height to %v", view.hostView.viewportHeight)
	}
	f.settle()

	sidebarPixels := func() []byte {
		img := f.tester.Image()
		b := img.Bounds()
		w := min(240, b.Dx())
		out := make([]byte, 0, w*b.Dy()*4)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			row := img.Pix[(y-b.Min.Y)*img.Stride : (y-b.Min.Y)*img.Stride+w*4]
			out = append(out, row...)
		}
		return out
	}

	assertReopenFirstFrame := func(name string, scrollY float32, selectedHost string) {
		t.Helper()
		if selectedHost != "" {
			f.data.Filter.SetSelectedHosts([]string{selectedHost})
		} else {
			f.data.Filter.SetSelectedHosts(nil)
		}
		view.scroll.ScrollTo(0, scrollY)
		f.settle()
		want := sidebarPixels()

		// Switch away to another sidebar so the category subtree unmounts.
		f.showCategories.Set(false)
		f.workspace.CategorySidebarHidden()
		f.settle()

		// Switch back and check the very first rendered frame (no settle).
		f.showCategories.Set(true)
		f.tester.Frame()
		firstFrame := sidebarPixels()
		f.settle()
		settled := sidebarPixels()

		if !slices.Equal(firstFrame, settled) {
			t.Fatalf("%s: first frame after switching back differed from settled frame (viewportH=%v, scrollY=%v)", name, view.hostView.viewportHeight, view.scroll.Y())
		}
		if !slices.Equal(firstFrame, want) {
			t.Fatalf("%s: first frame after switching back differed from pre-hide frame", name)
		}
	}

	// 1) Top of sidebar with a far-down selected/active host (must not ScrollIntoView jump).
	assertReopenFirstFrame("top-with-distant-selected", 0, entries[40].Host)
	// 2) Scrolled into Hosts with host[0] selected (must not ScrollIntoView jump to top).
	assertReopenFirstFrame("scrolled-hosts", 480, entries[0].Host)
	// 3) Scrolled into Processes.
	scroll, _ := f.tester.AccessByRole(ui.RoleScroll, locales.CategoryTitle())
	processY := view.scroll.Y() + view.processView.bounds().Y - scroll.Bounds.Y + 120
	assertReopenFirstFrame("scrolled-processes", processY, "")
	// 4) Scrolled into Structure.
	scroll, _ = f.tester.AccessByRole(ui.RoleScroll, locales.CategoryTitle())
	structureY := view.scroll.Y() + view.structureView.bounds().Y - scroll.Bounds.Y + 240
	assertReopenFirstFrame("scrolled-structure", structureY, "")

	// 5) Growing the window while hidden must not clip frame 1 to the old smaller height.
	f.showCategories.Set(false)
	f.workspace.CategorySidebarHidden()
	f.settle()
	f.tester.Resize(1400, 1000)
	f.settle()
	f.showCategories.Set(true)
	f.tester.Frame()
	if view.hostView.viewportHeight < 800 {
		t.Fatalf("reopen after taller window resize clipped host viewport height to %v", view.hostView.viewportHeight)
	}
}

func TestSelectingTwoHostsChecksBoth(t *testing.T) {
	f := categoryFixture(t)
	f.click("api.test")
	f.click("cdn.test")
	for _, host := range []string{"api.test", "cdn.test"} {
		if !f.checkMark(host) {
			t.Fatalf("%s has no check mark", host)
		}
	}
	if got := f.data.Filter.SelectedHosts; !slices.Contains(got, "api.test") || !slices.Contains(got, "cdn.test") {
		t.Fatalf("%v", got)
	}
	if n := len(f.data.Filter.Filtered()); n != 2 {
		t.Fatalf("%d rows for either host", n)
	}
	f.click("cdn.test")
	if f.checkMark("cdn.test") {
		t.Fatal("unchosen host still checked")
	}
	if n := len(f.data.Filter.Filtered()); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

// checkMark reports whether the category row of label shows an accent check
// mark at its end.
func (f *fixture) checkMark(label string) bool {
	f.t.Helper()
	item, ok := f.tester.AccessByRole(ui.RoleListItem, label)
	if !ok {
		f.t.Fatalf("no row %q", label)
	}
	row := item.Bounds
	theme := f.theme()
	accent, text, background := rgba(theme.Primary), rgba(theme.Text), rgba(theme.Background)
	frame := f.tester.Image()
	for x := row.X + row.W - 32; x < row.X+row.W-8; x++ {
		for y := row.Y + 4; y < row.Y+row.H-4; y++ {
			if p := frame.RGBAAt(int(x), int(y)); closer(p, accent, background) && closer(p, accent, text) {
				return true
			}
		}
	}
	return false
}

func TestCategoryRowsShowNoCounts(t *testing.T) {
	f := categoryFixture(t)
	// Each host has one entry; 1.0.5 showed no "1" beside it. The sidebar
	// is built first, so a count there would be the first "1".
	if one, ok := f.tester.Find(strconv.Itoa(1)); ok && one.X < 240 {
		t.Fatalf("a count is shown at %v", one)
	}
	item, _ := f.tester.AccessByRole(ui.RoleListItem, "api.test")
	row := item.Bounds
	if row.H < 28 || row.H > 32 {
		t.Fatalf("row %v", row)
	}
}

func TestCategoryAccordionCollapsesAndRestoresItems(t *testing.T) {
	f := categoryFixture(t)
	f.click(locales.CategoryHost())
	if _, ok := f.tester.Find(locales.CategoryTitle() + ": " + locales.CategoryHost()); ok {
		t.Fatal("collapsed host list is still mounted")
	}
	f.click(locales.CategoryHost())
	if _, ok := f.tester.Find(locales.CategoryTitle() + ": " + locales.CategoryHost()); !ok {
		t.Fatal("expanding did not bring the hosts back")
	}
}

func TestCategoryHeadersAndContentMoveTogether(t *testing.T) {
	// Keep normal motion enabled. The section below a closing virtual list
	// must be ready for the next click, even before a transition would finish.
	f := newFixture(t, manyEntries(1000)...)
	f.showCategories.Set(true)
	f.settle()
	f.tester.Advance(time.Second)
	header := func(label string) ui.AccessInfo {
		t.Helper()
		item, ok := f.tester.AccessByRole(ui.RoleDisclosure, label)
		if !ok || item.Offscreen || item.Bounds.H != 32 || item.Bounds.W != 240 {
			t.Fatalf("expected a full-width 32 DIP header for %q, got %v", label, item.Bounds)
		}
		return item
	}
	hosts := header(locales.CategoryHost()).Bounds
	if pixel := f.tester.Image().RGBAAt(int(hosts.Center().X), int(hosts.Center().Y)); pixel != rgba(f.theme().Background) {
		t.Fatalf("section header background = %v, want sidebar background", pixel)
	}
	arrow := ui.Point{X: hosts.X + hosts.W - 20, Y: hosts.Center().Y}
	f.tester.ClickAt(arrow)
	processes := header(locales.CategoryProcess()).Bounds
	if processes.Y != hosts.Y+hosts.H+1 || f.workspace.category.hostList != nil {
		t.Fatalf("closing hosts left a gap between %v and %v or retained its list", hosts, processes)
	}
	f.tester.ClickAt(processes.Center())
	structure := header(locales.CategoryStructure()).Bounds
	if structure.Y != processes.Y+processes.H+1 || f.workspace.category.processList != nil {
		t.Fatal("second click did not collapse processes")
	}
	for range 3 {
		f.tester.ClickAt(arrow)
		if !header(locales.CategoryHost()).Expanded || f.workspace.category.hostList == nil {
			t.Fatal("reopening hosts did not restore the list")
		}
		f.tester.ClickCount(arrow, 2)
		if header(locales.CategoryStructure()).Bounds != structure {
			t.Fatal("rapidly toggling hosts displaced Structure")
		}
	}
	f.tester.Advance(time.Second)
	if header(locales.CategoryProcess()).Expanded || !header(locales.CategoryStructure()).Expanded ||
		header(locales.CategoryStructure()).Bounds != structure {
		t.Fatal("a delayed transition changed the visible sections")
	}
}

func TestCategorySearchShowsEmptyGroups(t *testing.T) {
	f := categoryFixture(t)
	f.workspace.category.search.Set("cdn")
	f.settle()
	f.requireText(locales.CategoryEmptyFiltered())
	f.tabToCategory(ui.RoleTreeItem, "cdn.test")
	f.tester.Key(0, ui.KeySpace)
	f.settle()
	f.requireText("assets")
	f.click(locales.CategoryProcess())
	f.requireNoText(locales.CategoryEmptyFiltered())
	f.click(locales.CategoryProcess())
	f.workspace.category.search.Set("")
	f.settle()
	f.requireNoText(locales.CategoryEmptyFiltered())
	f.requireText("Browser")
}

func TestCategoryStructureBranchClicksKeepScrolledPosition(t *testing.T) {
	f := newFixture(t, manyEntries(200)...)
	f.showCategories.Set(true)
	f.settle()
	f.click(locales.CategoryHost())
	f.click(locales.CategoryProcess())
	v := &f.workspace.category
	v.scroll.ScrollTo(0, 1207)
	f.settle()
	root := v.filteredRoots[42]
	row := func(node *logic.StructureNode) ui.AccessInfo {
		t.Helper()
		item, ok := f.tester.AccessByRole(ui.RoleTreeItem, node.Label)
		if !ok || item.Offscreen {
			t.Fatalf("missing tree row %q", node.Label)
		}
		return item
	}
	bounds := row(root).Bounds
	f.tester.ClickAt(ui.Point{X: bounds.X + bounds.W - 18, Y: bounds.Center().Y})
	f.settle()
	if !row(root).Expanded || row(root).Selected || row(root).Bounds != bounds || v.scroll.Y() != 1207 {
		t.Fatalf("clicking an arrow moved or selected its branch: %+v, scroll=%v", row(root), v.scroll.Y())
	}
	leaf := root.Children[0]
	f.tester.ClickAt(row(leaf).Bounds.Center())
	f.settle()
	if v.activeLeaf.Peek() != leaf.Key {
		t.Fatal("leaf click did not select the request")
	}
	f.tester.ClickAt(bounds.Center())
	f.settle()
	if row(root).Expanded || v.activeLeaf.Peek() != leaf.Key || row(root).Bounds != bounds {
		t.Fatal("collapse lost the selected leaf or moved the branch")
	}
	f.tester.Key(0, ui.KeySpace)
	f.settle()
	if !row(root).Expanded || !row(leaf).Selected || row(root).Selected {
		t.Fatal("reopening the branch with Space did not restore the selected leaf")
	}
	f.tester.ClickAt(bounds.Center())
	f.tester.ClickCount(bounds.Center(), 2)
	f.settle()
	if !row(root).Expanded || !row(leaf).Selected {
		t.Fatal("two consecutive clicks must toggle the branch exactly twice")
	}
}

func TestCategoryCachesFollowBaseRevisionSearchAndLocale(t *testing.T) {
	f := newFixture(t, entry(1, "chosen.test"), entry(2, "outside.test"))
	f.showCategories.Set(true)
	f.settle()
	v := &f.workspace.category
	before := [3]int{v.facetBuilds, v.rootBuilds, v.itemBuilds}
	for range 8 {
		f.tester.Frame()
	}
	if before != [3]int{v.facetBuilds, v.rootBuilds, v.itemBuilds} {
		t.Fatal("unchanged frame rebuilt categories")
	}
	f.data.Filter.SetSelectedHosts([]string{"chosen.test"})
	f.settle()
	before = [3]int{v.facetBuilds, v.rootBuilds, v.itemBuilds}
	updated := entry(2, "new-outside.test")
	updated.Revision = 2
	f.data.Traffic.AddOrUpdate(updated)
	f.data.Traffic.FlushPending()
	f.window.Drain()
	f.tester.Frame()
	if v.facetBuilds != before[0] {
		t.Fatal("live update bypassed category refresh throttle")
	}
	f.tester.Advance(categoryRefreshInterval)
	f.settle()
	if v.facetBuilds != before[0]+1 || v.rootBuilds != before[1] || !slices.ContainsFunc(v.hosts, func(h logic.HostSummaryItem) bool { return h.Host == "new-outside.test" }) {
		t.Fatal("base-only update did not refresh facets independently")
	}
	before = [3]int{v.facetBuilds, v.rootBuilds, v.itemBuilds}
	v.search.Set("new-outside")
	f.settle()
	if v.facetBuilds != before[0] || v.rootBuilds != before[1] || v.itemBuilds != before[2]+2 || !slices.Equal(f.data.Filter.SelectedHosts, []string{"chosen.test"}) {
		t.Fatal("sidebar search rebuilt source data or lost hidden selection")
	}
	list := f.workspace.Table.list
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	f.tester.SetLocale("zh-Hans")
	f.settle()
	if list == nil || list != f.workspace.Table.list || v.rootBuilds != before[1] {
		t.Fatal("translating categories remounted the traffic table or rebuilt the structure tree")
	}
	if v.facetBuilds != before[0]+1 || v.fallback != locales.CategoryProcessUnidentified() {
		t.Fatal("locale did not invalidate labels")
	}
}

func TestCategoryIntentSurvivesTemporaryTableFilter(t *testing.T) {
	f := newFixture(t, entry(1, "a.test"), entry(2, "b.test"))
	f.showCategories.Set(true)
	f.settle()
	v := &f.workspace.category
	const key = "host:b.test"
	if !slices.ContainsFunc(v.roots, func(root *logic.StructureNode) bool { return root.Key == key }) {
		t.Fatalf("missing %s root", key)
	}
	v.expanded.Add(key)
	f.data.Filter.SetSearch("no-match")
	f.settle()
	f.data.Filter.SetSearch("")
	f.settle()
	if !v.expanded.PeekHas(key) {
		t.Fatal("a temporary table search discarded category expansion")
	}
}

func TestCategoryHistoryTimeSelectionAndDeferredBranches(t *testing.T) {
	f := newHistoryFixture(t)
	rows := make([]*logic.TrafficEntry, 12000)
	for i := range rows {
		rows[i] = overviewEntry(uint64(i+1), "App", fmt.Sprintf("host%d.test", i%10), int64(i), int64(i+1))
	}
	f.history.entries["k1"] = rows
	f.click("session one")
	f.showCategories.Set(true)
	f.settle()
	v := &f.workspace.category
	filter := f.data.History.Filter
	if len(v.roots) != 10 || v.roots[0].Children == nil || len(v.roots[0].Children) != 0 {
		t.Fatal("closed host materialized paths or lost its expander")
	}
	v.expanded.Add("host:host0.test")
	f.settle()
	if len(v.roots[0].Children) != 1200 || len(v.roots[1].Children) != 0 {
		t.Fatal("expanded the wrong hosts")
	}
	v.sections.Set([]string{sectionHost, sectionProcess})
	f.settle()
	before := v.rootBuilds
	filter.SetTimeSelection(logic.TimelineSpan{Start: 1000, End: 11000})
	f.settle()
	if v.rootBuilds != before || v.roots != nil || v.filteredRoots != nil || v.cancelTree != nil {
		t.Fatal("collapsed structure retained or built a tree")
	}
	v.sections.Set([]string{sectionStructure})
	f.tester.Frame()
	f.data.Runtime.Jobs.Wait()
	if v.cancelTree == nil || v.roots != nil {
		t.Fatal("large tree was not deferred")
	}
	// Supersede the queued 10,000-row result before it can publish.
	filter.SetTimeSelection(logic.TimelineSpan{Start: 2000, End: 10000})
	f.settle()
	if len(v.roots) != 10 || len(v.roots[0].Children) != 800 || v.cancelTree != nil {
		t.Fatal("old time interval published")
	}
	filter.SetTimeSelection(logic.TimelineSpan{})
	f.tester.Frame()
	f.data.Runtime.Jobs.Wait()
	f.showCategories.Set(false)
	f.tester.Frame()
	f.settle()
	if v.roots != nil || v.filteredRoots != nil || v.cancelTree != nil {
		t.Fatal("hidden categories accepted a late result")
	}
}

func TestCategoryHideReleasesLargeTreeAndPreservesIntent(t *testing.T) {
	f := newFixtureSized(t, nil, 1400, 800, &fakeHistoryBackend{})
	entries := rangeOfEntries(100000)
	f.data.History.Traffic.Load("large", entries)
	f.data.Workbench.SelectCaptureItem(historyItemPrefix + "large")
	f.showCategories.Set(true)
	f.settle()
	v := &f.workspace.category
	rootKey := v.roots[0].Key
	v.expanded.Add(rootKey)
	v.search.Set("h")
	f.data.History.Filter.SetSelectedHosts([]string{entries[0].Host})
	f.settle()
	rootKey = v.roots[0].Key
	v.expanded.Add(rootKey)
	v.scroll.ScrollTo(0, 50)
	f.settle()
	oldRoot := weak.Make(v.roots[0])
	menu := v.menu
	v.target = v.roots[0]
	menu.Set(true)
	f.showCategories.Set(false)
	f.workspace.CategorySidebarHidden()
	if v.entryCount != 0 || v.roots != nil || v.tree != nil || v.hostSelection.Len() != 0 || v.processSelection.Len() != 0 || menu.Peek() {
		t.Fatal("hidden category retains derived data/menu")
	}
	if v.context != "history:large" || v.search.Peek() != "h" || !v.expanded.PeekHas(rootKey) || v.scroll.Y() != 50 || len(f.data.History.Filter.SelectedHosts) != 1 {
		t.Fatal("hide discarded same-source intent")
	}
	f.settle()
	runtime.GC()
	runtime.GC()
	if oldRoot.Value() != nil {
		t.Fatal("hidden sidebar retained old tree through UI callbacks")
	}
	before := [3]int{v.facetBuilds, v.rootBuilds, v.itemBuilds}
	f.showCategories.Set(true)
	f.settle()
	if v.facetBuilds != before[0]+1 || v.rootBuilds != before[1]+1 || v.itemBuilds != before[2]+2 || !v.expanded.PeekHas(rootKey) {
		t.Fatal("reopen failed to rebuild exactly once/restore expansion")
	}
	if v.scroll.Y() > v.scroll.MaxY() {
		t.Fatal("reopen did not clamp scroll")
	}
	f.showCategories.Set(false)
	f.workspace.CategorySidebarHidden()
	f.data.History.Traffic.Load("replacement", []*logic.TrafficEntry{entry(1, "fresh.test")})
	f.data.Workbench.SelectCaptureItem(historyItemPrefix + "replacement")
	if v.context != "" || v.expanded.PeekLen() != 0 || v.activeLeaf.Peek() != "" {
		t.Fatal("hidden source replacement kept source intent")
	}
	f.data.History.CloseOpened()
	if v.entryCount != 0 || v.roots != nil {
		t.Fatal("hidden close restored derived data")
	}
	runtime.KeepAlive(f)
}

func TestHistoryMemoryCyclesSettleAfterCollection(t *testing.T) {
	f := newFixtureSized(t, nil, 1400, 800, &fakeHistoryBackend{})
	beforeRecords := collectedHeap()
	records := rangeOfEntries(100000)
	afterRecords := collectedHeap()
	var discarded []weak.Pointer[logic.TrafficEntry]
	cycle := func() {
		source := slices.Clone(records)
		// A distinct visible record must become collectable, even when
		// the renderer keeps its style table at its high-water size.
		first := *source[0]
		source[0] = &first
		discarded = append(discarded, weak.Make(&first))
		f.data.History.Traffic.Load("cycle", source)
		f.data.Workbench.SelectCaptureItem(historyItemPrefix + "cycle")
		f.data.History.Filter.SetSearch("h")
		table := f.workspace.HistoryTable
		table.sort.Set(ui.SortOrder{Column: string(logic.ColumnStatusCode)})
		f.showCategories.Set(true)
		f.settle()
		for _, row := range table.rows {
			table.selection.Add(row.ID)
		}
		table.selection.Replace()
		f.data.History.Filter.SetSearch("h1.test")
		f.settle()
		f.showCategories.Set(false)
		f.workspace.CategorySidebarHidden()
		f.data.History.CloseOpened()
		f.data.Workbench.SelectCaptureItem(store.CaptureItemLive)
		f.settle()
		if table.rows != nil || len(table.items.Peek()) != 0 || f.workspace.category.entryCount != 0 || f.workspace.category.tree != nil {
			t.Fatal("cycle left history working state reachable")
		}
	}
	// The first close frees the views. MyGo's style slots first reach
	// their reusable capacity on the next mount. Measure both steps.
	cycle()
	firstClose := collectedHeap()
	cycle()
	before := collectedHeap()
	t.Logf("first remount heap delta %d B", int64(before.HeapAlloc)-int64(firstClose.HeapAlloc))
	for range 4 {
		cycle()
	}
	after := collectedHeap()
	growth := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("100k source records: %d B; four post-warmup cycles: heap delta=%d B, object delta=%d", int64(afterRecords.HeapAlloc)-int64(beforeRecords.HeapAlloc), growth, int64(after.HeapObjects)-int64(before.HeapObjects))
	for i, record := range discarded {
		if record.Value() != nil {
			t.Fatalf("close %d retained a source record", i+1)
		}
	}
	if growth > 2<<20 {
		t.Fatalf("collected lifecycle heap grew by %d B", growth)
	}
	runtime.KeepAlive(records)
	runtime.KeepAlive(f)
}
