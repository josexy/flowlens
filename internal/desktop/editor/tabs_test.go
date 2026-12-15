package editor

import (
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/menutest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	apicollectionservice "github.com/josexy/flowlens/internal/services/api_collection_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	shortcutservice "github.com/josexy/flowlens/internal/services/shortcut_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// dragTab drags the tab titled title by dx in steps, holding at the end for
// hold frames before letting go.
func (f *fixture) dragTab(title string, dx float32, hold int) {
	f.t.Helper()
	x, y := f.center(title)
	f.tester.Press(ui.Point{X: x, Y: y}, 0)
	f.tester.Frame()
	const steps = 12
	for step := 1; step <= steps; step++ {
		f.tester.MoveTo(ui.Point{X: x + dx*float32(step)/steps, Y: y})
		f.tester.Frame()
	}
	for range hold {
		f.tester.Advance(16 * time.Millisecond)
		f.tester.Frame()
	}
	f.tester.Release(ui.Point{X: x + dx, Y: y})
	f.settle()
}

func TestDraggedTabFollowsPointerAndNeighborsSlide(t *testing.T) {
	f := newFake(t)
	a := f.titled(f.newHTTP(), "A-tab")
	f.titled(f.newHTTP(), "B-tab")
	f.tester.Advance(time.Second)
	f.settle()
	ax, ay := f.center("A-tab")
	bx, _ := f.center("B-tab")
	f.tester.Press(ui.Point{X: ax, Y: ay}, 0)
	f.tester.Frame()
	for step := float32(1); step <= 6; step++ {
		f.tester.MoveTo(ui.Point{X: ax + 20*step, Y: ay})
		f.tester.Frame()
	}
	movedA, _ := f.center("A-tab")
	movedB, _ := f.center("B-tab")
	if movedA < ax+100 {
		t.Fatalf("dragged tab at %v, pointer at %v", movedA, ax+120)
	}
	if movedB >= bx {
		t.Fatalf("neighbor at %v did not slide from %v", movedB, bx)
	}
	f.tester.Release(ui.Point{X: ax + 120, Y: ay})
	f.settle()
	if keys := f.tabKeys(); keys[2] != a.Key {
		t.Fatalf("%v", keys)
	}
}

func TestDragPastHiddenTabsScrollsTheStrip(t *testing.T) {
	f := newFake(t)
	f.manyTabs(20)
	f.data.Workspace.Activate(f.data.Workspace.Tabs[1].Key)
	f.settle()
	f.tester.Advance(2 * time.Second)
	f.settle()
	first := f.data.Workspace.Tabs[1]
	before := f.editor.tabScroll.X()
	// Drag to the strip's right edge and hold there while it scrolls.
	x, _ := f.center("tab 0")
	f.dragTab("tab 0", 1330-x, 90)
	if f.editor.tabScroll.X() <= before+100 {
		t.Fatalf("strip scrolled from %v to %v", before, f.editor.tabScroll.X())
	}
	at := slices.IndexFunc(f.data.Workspace.Tabs, func(tab *logic.WorkspaceTab) bool { return tab.Key == first.Key })
	// Without scrolling, the tab could pass at most the ten tabs in view.
	if at <= 11 {
		t.Fatalf("tab dropped at %d, not past hidden tabs", at)
	}
	if f.data.Workspace.ActiveKey != first.Key {
		t.Fatal("dragged active tab is no longer active")
	}
}

func TestCaptureStaysFirst(t *testing.T) {
	f := newFake(t)
	a := f.titled(f.newHTTP(), "A-tab")
	f.titled(f.newHTTP(), "B-tab")
	f.settle()
	// Dragging Capture moves nothing.
	f.dragTab("Capture", 300, 0)
	if keys := f.tabKeys(); keys[0] != logic.CaptureTabKey {
		t.Fatalf("%v", keys)
	}
	// Dragging a tab far before Capture stops after it.
	f.dragTab("B-tab", -900, 0)
	if keys := f.tabKeys(); keys[0] != logic.CaptureTabKey || keys[2] != a.Key {
		t.Fatalf("%v", keys)
	}
}

func TestPressWithoutMovingActivates(t *testing.T) {
	f := newFake(t)
	a := f.titled(f.newHTTP(), "A-tab")
	b := f.titled(f.newHTTP(), "B-tab")
	f.settle()
	if f.data.Workspace.ActiveKey != b.Key {
		t.Fatal(f.data.Workspace.ActiveKey)
	}
	f.click("A-tab")
	if f.data.Workspace.ActiveKey != a.Key || !slices.Equal(f.tabKeys(), []string{logic.CaptureTabKey, a.Key, b.Key}) {
		t.Fatalf("active %s, tabs %v", f.data.Workspace.ActiveKey, f.tabKeys())
	}
}

// requireTabInView fails unless the tab titled title shows whole within the
// strip.
func (f *fixture) requireTabInView(title string) {
	f.t.Helper()
	f.tester.Advance(time.Second)
	f.settle()
	rect, ok := f.tester.Find(title)
	if !ok {
		f.t.Fatalf("no tab %q", title)
	}
	// Find clips to the strip: a partly hidden tab is narrower than a tab.
	if rect.W < tabMinWidth-1 {
		f.t.Fatalf("tab %q shows %v, not whole", title, rect)
	}
	// The scroll buttons and new-tab button sit past the strip.
	if rect.X < 0 || rect.X+rect.W > 1400-30 {
		f.t.Fatalf("tab %q at %v is outside the strip", title, rect)
	}
}

func (f *fixture) manyTabs(n int) {
	for index := range n {
		tab := f.newHTTP()
		f.titled(tab, "tab "+strconv.Itoa(index))
	}
	f.data.Workspace.Activate(f.data.Workspace.Tabs[1].Key)
	f.settle()
	f.tester.Advance(time.Second)
	f.settle()
}

func TestOpeningSavedRequestRevealsItsTab(t *testing.T) {
	f := newFake(t)
	f.manyTabs(20)
	// The first request tab is active, far from the end of the strip.
	if f.editor.tabScroll.MaxX() <= 0 || f.editor.tabScroll.X() > f.editor.tabScroll.MaxX()-400 {
		t.Fatalf("%+v", f.editor.tabScroll)
	}
	_, err := f.data.Workspace.OpenSavedAPI(&apicollectionservice.APICollectionRequest{
		ID: "saved-1", Name: "saved request", Type: apicollectionservice.APICollectionNodeTypeHTTP,
		HTTP: &apicollectionservice.SavedHTTPRequest{Method: "GET", URL: "http://example.com/"},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.settle()
	f.requireTabInView("saved request")
}

func TestShortcutToHiddenTabRevealsIt(t *testing.T) {
	f := newFake(t)
	f.manyTabs(20)
	// From the first request tab, Ctrl+Shift+Tab twice wraps past Capture to
	// the last tab, far past the visible strip.
	f.tester.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	f.settle()
	f.tester.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	f.settle()
	last := f.data.Workspace.Tabs[len(f.data.Workspace.Tabs)-1]
	if f.data.Workspace.ActiveKey != last.Key {
		t.Fatalf("active %s, want %s", f.data.Workspace.ActiveKey, last.Key)
	}
	f.requireTabInView(DisplayTitle(last))
	f.tester.Key(ui.Ctrl, ui.KeyTab)
	f.settle()
	if f.data.Workspace.ActiveKey != logic.CaptureTabKey {
		t.Fatal(f.data.Workspace.ActiveKey)
	}
	f.requireTabInView(DisplayTitle(f.data.Workspace.Tabs[0]))
}

func TestWheelScrollsOverflowingWorkspaceTabs(t *testing.T) {
	f := newFake(t)
	for range 20 {
		f.newHTTP()
	}
	f.data.Workspace.Activate(f.data.Workspace.Tabs[0].Key)
	f.settle()
	// Let the strip come to rest on the Capture tab.
	f.tester.Advance(3 * time.Second)
	f.settle()
	if f.editor.tabScroll.MaxX() <= 0 || f.editor.tabScroll.X() != 0 {
		t.Fatalf("tabs do not overflow, or the strip is not at its start: %+v", f.editor.tabScroll)
	}
	f.tester.Wheel(ui.Point{X: 700, Y: tabBarHeight / 2}, 0, 120, false, 0)
	f.settle()
	f.tester.Advance(time.Second)
	f.settle()
	if f.editor.tabScroll.X() != 120 {
		t.Fatalf("tab strip x = %v, want 120", f.editor.tabScroll.X())
	}
}

func TestWheelOverFewWorkspaceTabsDoesNotScroll(t *testing.T) {
	f := newFake(t)
	f.newHTTP()
	f.tester.Wheel(ui.Point{X: 300, Y: tabBarHeight / 2}, 0, 120, false, 0)
	f.settle()
	if f.editor.tabScroll.X() != 0 || f.editor.tabScroll.MaxX() != 0 {
		t.Fatalf("%+v", f.editor.tabScroll)
	}
}

// openTabMenu right-clicks the tab titled title, and waits for its menu to
// pop in.
func openTabMenu(t *testing.T, f *fixture, title string) {
	t.Helper()
	menutest.Close(f.tester, f.settle)
	if err := menutest.Open(f.tester, f.settle, title); err != nil {
		t.Fatal(err)
	}
	f.tester.Advance(time.Second)
	f.settle()
}

// capsAfter returns, lowercased, the texts on show after label: an item's
// shortcut caps follow its label.
func capsAfter(t *testing.T, f *fixture, label string) string {
	t.Helper()
	texts := f.tester.Texts()
	at := slices.Index(texts, label)
	if at < 0 {
		t.Fatalf("no %q in %v", label, texts)
	}
	return strings.ToLower(strings.Join(texts[at+1:min(at+4, len(texts))], " "))
}

func TestRenderTabMenuLabels(t *testing.T) {
	f := newFake(t)
	var saved string
	f.editor.Host.SaveTab = func(key string) { saved = key }
	tab := f.titled(f.newHTTP(), "Menu test")
	f.tester.Resize(680, 540)
	check := func(lang string) {
		t.Helper()
		label := locales.In(lang).ApiCollectionSaveModalTitle()
		item, ok := menutest.Item(f.tester, label)
		keys := f.editor.kbds(shortcuts.AppSave)
		if !ok || len(keys) == 0 {
			t.Fatalf("missing %q or its shortcut", label)
		}
		key, ok := f.tester.Find(strings.ToUpper(nui.FormatKey(keys[0], runtime.GOOS)))
		tk := f.data.Settings.Theme().Config.Light
		text := ui.ShapeText(label, s.Of(s.Font(tk.Font), s.FontSize(tk.FontSize)), 0).Width
		// Leave the row inset, column gap and keycap inset between the
		// start of the item and the first shortcut glyph.
		if !ok || !item.Bounds.Contains(key.Center()) || key.X-item.Bounds.X < text+16*tk.Density-0.5 {
			t.Errorf("%q truncated beside %v: label width %v, item %v, key %v", label, keys, text, item.Bounds, key)
		}
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		f.tester.SetLocale(lang)
		f.settle()
		openTabMenu(t, f, "Menu test")
		check(lang)
		rendertest.ShootThemes(t, f.tester, "tab-menu-"+lang, func(dark bool) {
			f.setDark(dark)
			openTabMenu(t, f, "Menu test")
		})
	}
	// Changing the binding or text size while open must also resize the menu.
	settings := f.data.Settings
	binding := &settingservice.ShortcutBinding{Key: "s", Modifiers: []settingservice.ShortcutModifier{
		settingservice.ShortcutModifierPrimary, settingservice.ShortcutModifierAlt, settingservice.ShortcutModifierShift,
	}}
	settings.ShortcutsChanged(shortcutservice.ShortcutApplyResult{Config: &settingservice.ShortcutConfig{
		Overrides: map[string]settingservice.ShortcutOverride{shortcuts.AppSave: {Binding: binding, Scope: settingservice.ShortcutScopeApplication}},
	}})
	f.settle()
	check("zh-Hans")
	settings.BeginEdit()
	defer settings.EndEdit()
	for _, size := range []int{12, 24} {
		settings.Draft.CommonConfig.AppFontSize = size
		settings.PreviewDraftAppearance()
		f.settle()
		check("zh-Hans")
	}
	rendertest.Shoot(t, f.tester, "tab-menu-large")
	if err := menutest.Choose(f.tester, f.settle, locales.In("zh-Hans").ApiCollectionSaveModalTitle()); err != nil || saved != tab.Key {
		t.Fatalf("Save API selected %q, want %q: %v", saved, tab.Key, err)
	}
}

func TestTabMenuShowsShortcuts(t *testing.T) {
	f := newFake(t)
	tab := f.newHTTP()
	openTabMenu(t, f, locales.WorkspaceTabBarUntitled())
	index := slices.Index(f.tabKeys(), tab.Key)
	byID := func() map[string]nui.MenuItem {
		items := map[string]nui.MenuItem{}
		for _, item := range f.editor.tabMenuItems(index, tab) {
			items[item.ID] = item
		}
		return items
	}
	items := byID()
	for id, command := range map[string]string{"save-api": shortcuts.AppSave, "close": shortcuts.WorkspaceCloseTab} {
		keys := f.editor.kbds(command)
		if len(keys) == 0 || items[id].Shortcut != strings.Join(keys, "+") {
			t.Fatalf("%s shows %q, want %v", id, items[id].Shortcut, keys)
		}
		after := capsAfter(t, f, items[id].Label)
		for _, key := range keys {
			if !strings.Contains(after, strings.ToLower(nui.FormatKey(key, runtime.GOOS))) {
				t.Fatalf("no %q cap after %q: %q", key, items[id].Label, after)
			}
		}
	}
	rendertest.ShootThemes(t, f.tester, "tab-menu", func(dark bool) {
		f.setDark(dark)
		openTabMenu(t, f, locales.WorkspaceTabBarUntitled())
	})
	menutest.Close(f.tester, f.settle)

	// Disabling Close Tab removes its hint.
	f.data.Settings.Current.Shortcuts = &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{
		shortcuts.WorkspaceCloseTab: {Binding: nil},
	}}
	if items = byID(); items["close"].Shortcut != "" || items["save-api"].Shortcut == "" {
		t.Fatalf("close %q, save %q", items["close"].Shortcut, items["save-api"].Shortcut)
	}
}

// The new tab button opens its menu with one click, and its items create
// tabs.
func TestNewTabButtonOpensItsMenu(t *testing.T) {
	f := newFake(t)
	before := len(f.tabKeys())
	f.click(locales.WorkspaceTabBarNew())
	if !f.editor.newMenu.Peek() {
		t.Fatal("one click on New leaves its menu closed")
	}
	f.click(locales.WorkspaceTabBarNewHttp())
	if f.editor.newMenu.Peek() || len(f.tabKeys()) != before+1 {
		t.Fatalf("menu open %v, tabs %v", f.editor.newMenu.Peek(), f.tabKeys())
	}
	f.click(locales.WorkspaceTabBarNew())
	f.click(locales.WorkspaceTabBarNewWs())
	if len(f.tabKeys()) != before+2 {
		t.Fatalf("tabs %v", f.tabKeys())
	}
}

func TestRenderNewGRPCShortcut(t *testing.T) {
	f := newFake(t)
	ws := f.data.Workspace
	before := len(ws.Tabs)
	press := func() {
		f.tester.Key(ui.Cmd, ui.KeyG)
		f.settle()
	}
	press()
	if len(ws.Tabs) != before || f.editor.menuShortcut(shortcuts.WorkspaceNewGRPC) != "" {
		t.Fatal("new gRPC should start unbound")
	}
	binding := &settingservice.ShortcutBinding{Key: "g", Modifiers: []settingservice.ShortcutModifier{settingservice.ShortcutModifierPrimary}}
	f.data.Settings.ShortcutsChanged(shortcutservice.ShortcutApplyResult{Config: &settingservice.ShortcutConfig{
		Overrides: map[string]settingservice.ShortcutOverride{shortcuts.WorkspaceNewGRPC: {Binding: binding, Scope: settingservice.ShortcutScopeApplication}},
	}})
	f.settle()
	press()
	g := ws.ActiveTab().GRPC
	if len(ws.Tabs) != before+1 || g == nil || g.Call != nil || ws.IsDirty(ws.ActiveKey) {
		t.Fatalf("expected one blank gRPC tab, got %v", f.tabKeys())
	}
	f.click(locales.WorkspaceTabBarNew())
	f.tester.Advance(time.Second)
	f.settle()
	after := capsAfter(t, f, locales.GrpcNew())
	for _, key := range shortcuts.KbdKeys(binding, shortcuts.IsMacOS()) {
		if !strings.Contains(after, strings.ToLower(nui.FormatKey(key, runtime.GOOS))) {
			t.Fatalf("missing %q after New gRPC in %q", key, after)
		}
	}
	rendertest.ShootThemes(t, f.tester, "new-grpc-shortcut", f.setDark)
	menutest.Close(f.tester, f.settle)
	f.data.Settings.ShortcutsChanged(shortcutservice.ShortcutApplyResult{Config: &settingservice.ShortcutConfig{}})
	f.settle()
	press()
	if len(ws.Tabs) != before+1 || f.editor.menuShortcut(shortcuts.WorkspaceNewGRPC) != "" {
		t.Fatal("reset should remove the binding and menu hint")
	}
}

func TestNewTabMenuShowsBindings(t *testing.T) {
	f := newFake(t)
	f.editor.newMenu.Set(true)
	f.settle()
	f.tester.Advance(time.Second)
	f.settle()
	texts := f.tester.Texts()
	label := slices.Index(texts, locales.WorkspaceTabBarNewHttp())
	if label < 0 {
		t.Fatalf("no New HTTP in %v", texts)
	}
	keys := f.editor.kbds(shortcuts.WorkspaceNewHTTPRequest)
	if len(keys) == 0 {
		t.Fatal("New HTTP has no default binding")
	}
	// The item's caps follow its label.
	after := strings.Join(texts[label:], " ")
	for _, key := range keys {
		if !strings.Contains(strings.ToLower(after), strings.ToLower(nui.FormatKey(key, runtime.GOOS))) {
			t.Fatalf("no %q cap after New HTTP in %v", key, texts[label:])
		}
	}
}
