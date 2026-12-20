package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/keytest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/update"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/serviceruntime"
	appservice "github.com/josexy/flowlens/internal/services/app_service"
	memstatsservice "github.com/josexy/flowlens/internal/services/mem_stats_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	shortcutservice "github.com/josexy/flowlens/internal/services/shortcut_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type fixture struct {
	app     *App
	data    *store.Store
	tester  *ui.Tester
	window  *runtimetest.Window
	service *settingservice.SettingService
	closed  int
	minimal int
}

func (f *fixture) settle() {
	f.data.Runtime.Jobs.Wait()
	f.window.Drain()
	f.tester.Frame()
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := prepareFixture(t)
	f.mount(t)
	return f
}

func prepareFixture(t *testing.T) *fixture {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "flowlens.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	service := settingservice.New(db)
	if err := service.Load(); err != nil {
		t.Fatal(err)
	}
	if err := service.SetLanguage("en"); err != nil {
		t.Fatal(err)
	}
	rt := store.NewRuntime()
	t.Cleanup(rt.Close)
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	data := store.New(rt, store.Dependencies{Settings: store.SettingsDependencies{Backend: service}})
	if err := data.Settings.Load(); err != nil {
		t.Fatal(err)
	}
	f := &fixture{data: data, window: window, service: service}
	f.app = New(data, Host{
		MinimizeWindow:       func() { f.minimal++ },
		ToggleMaximizeWindow: func() {},
		IsWindowMaximized:    func() bool { return false },
		CloseWindow:          func() { f.closed++ },
		OpenURL:              func(string) error { return nil },
		Environment: func() appservice.EnvironmentInfo {
			return appservice.EnvironmentInfo{AppVersion: "v9", GoVersion: "go1", MyGoVersion: "v0.8.3", BuildCommit: "abc", GOOS: "linux", GOARCH: "arm64"}
		},
	})
	f.app.MacOS = false
	f.app.Surfaces[store.WorkspaceCapture] = Surface{
		Sidebar: func(_ nui.Theme) { ui.Text("capture-sidebar") },
		Content: func(_ nui.Theme) { ui.Text("capture-content") },
	}
	f.app.Surfaces[store.WorkspaceRewriteRules] = Surface{
		Sidebar: func(_ nui.Theme) { ui.Text("rewrite-sidebar") },
		Content: func(_ nui.Theme) { ui.Text("rewrite-content") },
	}
	return f
}

func (f *fixture) mount(t *testing.T) {
	t.Helper()
	f.tester = rendertest.New(t, f.app.View, 1280, 800)
	f.tester.SetLocale("en")
}

func TestSwitchingSectionsChangesSurfaces(t *testing.T) {
	f := newFixture(t)
	if !f.tester.HasText("capture-sidebar") || !f.tester.HasText("capture-content") {
		t.Fatalf("texts %q", f.tester.Texts())
	}
	if err := f.tester.Click(locales.MenuRewriteRules()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if !f.tester.HasText("rewrite-sidebar") || f.tester.HasText("capture-content") {
		t.Fatalf("texts %q", f.tester.Texts())
	}
}

func TestCollapsingTheSecondarySidebarKeepsItsWidth(t *testing.T) {
	f := newFixture(t)
	f.data.Workbench.ResizeSidebar(30)
	if err := f.tester.Click(locales.MenuCapture()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if f.tester.HasText("capture-sidebar") || !f.tester.HasText("capture-content") {
		t.Fatalf("collapsed: %q", f.tester.Texts())
	}
	if err := f.tester.Click(locales.MenuCapture()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if !f.tester.HasText("capture-sidebar") || f.data.Workbench.SecondarySidebarPercent != 30 {
		t.Fatalf("expanded: %q, %v", f.tester.Texts(), f.data.Workbench.SecondarySidebarPercent)
	}
}

func TestWorkbenchShortcutsSwitchSections(t *testing.T) {
	f := newFixture(t)
	f.tester.Key(ui.Cmd, ui.Key4)
	f.tester.Frame()
	if f.data.Workbench.ActiveSection != store.WorkspaceRewriteRules {
		t.Fatalf("section %q", f.data.Workbench.ActiveSection)
	}
}

func TestCustomTitleBarShowsControlsOnWindowsAndLinux(t *testing.T) {
	f := newFixture(t)
	if !f.tester.HasText(locales.AppTitle()) {
		t.Fatalf("texts %q", f.tester.Texts())
	}
	if err := f.tester.Click("Minimize"); err != nil {
		t.Fatal(err)
	}
	if err := f.tester.Click("Close"); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if f.minimal != 1 || f.closed != 1 {
		t.Fatalf("minimize %d, close %d", f.minimal, f.closed)
	}
}

func TestMacOSKeepsNativeWindowControls(t *testing.T) {
	f := prepareFixture(t)
	f.app.MacOS = true
	f.mount(t)
	f.tester.Frame()
	if _, found := f.tester.Find("Minimize"); found {
		t.Fatal("macOS draws no window controls of its own")
	}
}

func TestSystemTitleBarHidesTheCustomOne(t *testing.T) {
	f := prepareFixture(t)
	f.data.Settings.ActiveFrameMode = settingservice.WindowFrameModeSystem
	f.mount(t)
	f.tester.Frame()
	if f.tester.HasText(locales.AppTitle()) {
		t.Fatalf("texts %q", f.tester.Texts())
	}
}

func TestChangingTheFrameModeWaitsForRestart(t *testing.T) {
	f := newFixture(t)
	f.data.Settings.BeginEdit()
	f.data.Settings.Draft.WindowConfig.FrameMode = settingservice.WindowFrameModeSystem
	f.data.Settings.MarkDirty(store.SectionWindow)
	f.data.Settings.Save(nil)
	f.settle()
	if !f.data.Settings.UsesCustomFrame() || !f.tester.HasText(locales.AppTitle()) {
		t.Fatal("the running window keeps its mode until restart")
	}
}

func TestStatusBarShowsCounts(t *testing.T) {
	f := prepareFixture(t)
	counts := ui.NewSignal([2]int{})
	f.app.Counts = func() (int, int) { n := counts.Get(); return n[0], n[1] }
	f.mount(t)
	counts.Set([2]int{12, 3})
	f.tester.Frame()
	want := locales.StatusTotal("12") + " " + locales.StatusSelected("3")
	if !f.tester.HasText(want) {
		t.Fatalf("texts %q", f.tester.Texts())
	}
}

func TestOverviewControls(t *testing.T) {
	f := prepareFixture(t)
	f.app.Counts = func() (int, int) { return 12345, 2 }
	f.data.BreakpointQueue = &store.BreakpointQueueStore{CapacityWarning: true}
	f.mount(t)
	f.tester.Resize(1024, 768)
	f.settle()
	first, _ := f.tester.AccessByRole(ui.RoleSwitch, locales.OverviewShowDistribution())
	second, _ := f.tester.AccessByRole(ui.RoleSwitch, locales.OverviewShowTimeline())
	env, _ := f.tester.Find(locales.StatusActionEnvironment())
	counts, _ := f.tester.Find(locales.StatusTotal("12345") + " " + locales.StatusSelected("2"))
	if first.Bounds.W != 24 || first.Bounds.X >= second.Bounds.X || second.Bounds.X >= env.X || !f.tester.HasText(locales.BreakpointsQueueFull()) || counts.Center().X < 511 || counts.Center().X > 513 {
		t.Fatalf("status layout %v %v %v %v", first.Bounds, second.Bounds, env, counts)
	}
	for _, tc := range []struct {
		label string
		d, t  bool
	}{
		{locales.OverviewShowDistribution(), true, false}, {locales.OverviewShowTimeline(), true, true},
		{locales.OverviewHideDistribution(), false, true}, {locales.OverviewHideTimeline(), false, false},
	} {
		if err := f.tester.Focus(tc.label); err != nil {
			t.Fatal(err)
		}
		f.tester.Key(0, ui.KeySpace)
		f.settle()
		got := f.data.Settings.TrafficOverview()
		if got.Distribution != tc.d || got.Timeline != tc.t {
			t.Fatal(tc.label, got)
		}
	}
	f.data.Workbench.ShowSection(store.WorkspaceRewriteRules)
	f.settle()
	if f.tester.HasText(locales.OverviewShowDistribution()) || f.tester.HasText(locales.OverviewShowTimeline()) {
		t.Fatal("overview in non-traffic section")
	}
}

type layoutFailure struct{ *settingservice.SettingService }

func (layoutFailure) SaveTrafficDetailConfig(*settingservice.TrafficDetailConfig) error {
	return os.ErrPermission
}

func TestOverviewStatusWriteFailure(t *testing.T) {
	f := prepareFixture(t)
	f.data.Settings = store.NewSettingsStore(f.data.Runtime, store.SettingsDependencies{Backend: layoutFailure{f.service}})
	if err := f.data.Settings.Load(); err != nil {
		t.Fatal(err)
	}
	f.mount(t)
	if err := f.tester.Click(locales.OverviewShowTimeline()); err != nil {
		t.Fatal(err)
	}
	f.settle()
	f.tester.Frame()
	if !f.tester.HasText(locales.OverviewShowTimeline()) || !f.tester.HasText(locales.StatusLayoutSaveFailed(os.ErrPermission.Error())) {
		t.Fatal(f.tester.Texts())
	}
}

func TestEnvironmentInformation(t *testing.T) {
	f := newFixture(t)
	if err := f.tester.Click(locales.StatusActionEnvironment()); err != nil {
		t.Fatal(err)
	}
	f.settle()
	f.tester.Frame()
	for _, text := range []string{"v9", "go1", "abc", "linux/arm64"} {
		if !f.tester.HasText(text) {
			t.Fatalf("missing %q in %q", text, f.tester.Texts())
		}
	}
}

func TestLayoutToggleSavesTheLayout(t *testing.T) {
	f := newFixture(t)
	if err := f.tester.Click(locales.StatusSwitchHorizontalLayout()); err != nil {
		t.Fatal(err)
	}
	f.settle()
	got, _ := f.service.Snapshot()
	if got.TrafficDetailConfig.Layout != settingservice.TrafficDetailLayoutHorizontal {
		t.Fatalf("layout %q", got.TrafficDetailConfig.Layout)
	}
}

func TestShutdownIndicatorReportsWhenDrawn(t *testing.T) {
	f := newFixture(t)
	reported := 0
	f.app.Host.ShutdownUIReady = func() { reported++ }
	f.data.BeginShutdown()
	f.tester.Frame()
	f.tester.Frame()
	if !f.tester.HasText(locales.AppShutdownTitle()) || reported != 1 {
		t.Fatalf("reported %d, texts %q", reported, f.tester.Texts())
	}
}

func TestStatusBarFollowsUpdateState(t *testing.T) {
	f := prepareFixture(t)
	opened := 0
	f.app.Host.OpenUpdate = func() { opened++ }
	rt := store.NewRuntime()
	t.Cleanup(rt.Close)
	f.data.Updater = store.NewUpdaterStore(rt, nil)
	f.mount(t)
	cases := map[appservice.UpdatePhase]string{
		appservice.UpdatePhaseIdle:       locales.UpdaterActionCheck(),
		appservice.UpdatePhaseUpToDate:   locales.UpdaterActionCheck(),
		appservice.UpdatePhaseChecking:   locales.UpdaterCheckingTitle(),
		appservice.UpdatePhaseAvailable:  locales.StatusUpdateAvailable(),
		appservice.UpdatePhaseInstalling: locales.UpdaterInstallingTitle(),
		appservice.UpdatePhaseReady:      locales.UpdaterActionRestart(),
		appservice.UpdatePhaseError:      locales.StatusUpdateError(),
	}
	for phase, label := range cases {
		f.data.Updater.ApplySnapshot(appservice.UpdateSnapshot{Phase: phase})
		f.tester.Frame()
		f.tester.Frame()
		if !f.tester.HasText(label) {
			t.Fatalf("%s: no %q in %q", phase, label, f.tester.Texts())
		}
		if err := f.tester.Click(label); err != nil {
			t.Fatal(err)
		}
		f.tester.Frame()
	}
	if opened != len(cases) {
		t.Fatal(opened)
	}
}

func TestStatusBarUpdateButtonVersionAndFallback(t *testing.T) {
	f := prepareFixture(t)
	rt := store.NewRuntime()
	t.Cleanup(rt.Close)
	f.data.Updater = store.NewUpdaterStore(rt, nil)
	opened := 0
	f.app.Host.OpenUpdate = func() { opened++ }
	f.app.Counts = func() (int, int) { return 1000000, 1000000 }
	f.mount(t)
	f.tester.Resize(1024, 768)
	for _, release := range []*appservice.UpdateRelease{nil, {}, {Version: "1.2.0"}, {Version: "2026.12.01-preview-with-a-very-long-version"}} {
		f.tester.MoveTo(ui.Point{X: 1, Y: 1})
		f.data.Updater.ApplySnapshot(appservice.UpdateSnapshot{Phase: appservice.UpdatePhaseAvailable, Release: release})
		f.tester.Frame()
		f.tester.Frame()
		label := locales.StatusUpdateAvailable()
		if release != nil && release.Version != "" {
			label = locales.StatusUpdateAvailableVersion("v" + release.Version)
			if _, found := f.tester.Find("v" + release.Version); found {
				t.Fatal("version should appear only in the label and tooltip")
			}
		}
		button, ok := f.tester.AccessByRole(ui.RoleButton, label)
		if !ok || button.Bounds.W != 24 || button.Bounds.H != 24 {
			t.Fatalf("update button bounds=%+v", button)
		}
		count, ok := f.tester.Find(locales.StatusTotal("1000000") + " " + locales.StatusSelected("1000000"))
		if !ok || count.X+count.W > button.Bounds.X || count.Y < button.Bounds.Y-4 {
			t.Fatalf("update button overlaps counter: %+v %+v", button.Bounds, count)
		}
		if center := count.X + count.W/2; center < 511 || center > 513 {
			t.Fatalf("counter is not centered: %+v", count)
		}
		rendertest.RequireTooltip(t, f.tester, label, label)
		if err := f.tester.Click(label); err != nil {
			t.Fatal(err)
		}
		f.tester.Frame()
		// The decorative dot must pass clicks through to the update button.
		f.tester.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W - 4.5, Y: button.Bounds.Y + 4.5})
		f.tester.Frame()
	}
	if opened != 8 {
		t.Fatalf("opened %d times", opened)
	}
}

func TestThemeAndLanguageToggles(t *testing.T) {
	f := newFixture(t)
	mode := f.app.currentThemeMode()
	f.app.toggleThemeMode()
	if f.app.currentThemeMode() != nextThemeMode(mode) {
		t.Fatalf("mode %q", f.app.currentThemeMode())
	}
	f.app.toggleLanguage()
	if f.data.Settings.Language() != "zh" {
		t.Fatalf("language %q", f.data.Settings.Language())
	}
}

func TestShutdownCardBlocksWorkbench(t *testing.T) {
	f := newFixture(t)
	reported := 0
	f.app.Host.ShutdownUIReady = func() { reported++ }
	f.tester.Frame()
	rewrite, ok := f.tester.Find(locales.MenuRewriteRules())
	if !ok {
		t.Fatal("no Rewrite Rules button")
	}
	f.data.BeginShutdown()
	for range 4 {
		f.tester.Frame()
	}
	for _, text := range []string{locales.AppShutdownTitle(), locales.AppShutdownDescription()} {
		if !f.tester.HasText(text) {
			t.Fatalf("missing %q in %q", text, f.tester.Texts())
		}
	}
	if _, ok := f.tester.AccessByRole(ui.RoleProgress, ""); !ok {
		t.Fatal("no spinner")
	}
	f.tester.ClickAt(rewrite.Center())
	f.tester.Frame()
	f.tester.Key(0, ui.KeyEscape)
	f.tester.Frame()
	f.tester.Frame()
	if f.data.Workbench.ActiveSection != store.WorkspaceCapture {
		t.Fatalf("workbench took a click while shutting down: %v", f.data.Workbench.ActiveSection)
	}
	if !f.tester.HasText(locales.AppShutdownDescription()) {
		t.Fatal("Escape dismissed the indicator")
	}
	if reported != 1 {
		t.Fatalf("ShutdownUIReady called %d times", reported)
	}
}

func TestSidebarHiddenNotifiesEachTransitionOnce(t *testing.T) {
	f := prepareFixture(t)
	calls := 0
	f.app.Surfaces[store.WorkspaceCategory] = Surface{
		Sidebar:       func(_ nui.Theme) { ui.Text("categories") },
		SidebarHidden: func() { calls++ },
	}
	f.mount(t)
	for _, section := range store.WorkspaceSections {
		if section == store.WorkspaceCategory {
			continue
		}
		f.data.Workbench.ShowSection(store.WorkspaceCategory)
		f.settle()
		before := calls
		f.data.Workbench.ShowSection(section)
		for range 3 {
			f.settle()
		}
		if calls != before+1 {
			t.Fatalf("%s: hide called %d times", section, calls-before)
		}
	}
	f.data.Workbench.ShowSection(store.WorkspaceCategory)
	f.settle()
	before := calls
	f.data.Workbench.ActivateSection(store.WorkspaceCategory)
	for range 3 {
		f.settle()
	}
	if calls != before+1 {
		t.Fatal("collapse did not notify exactly once")
	}
	f.data.Workbench.ShowSection(store.WorkspaceCategory)
	f.settle()
	if calls != before+1 {
		t.Fatal("reopen notified hidden")
	}
}

func TestHiddenSidebarCannotKeepKeyboardActivation(t *testing.T) {
	f := prepareFixture(t)
	activated := 0
	f.app.Surfaces[store.WorkspaceCapture] = Surface{Sidebar: func(_ nui.Theme) {
		ui.ButtonBase().Label("sidebar-entry").Style(s.Width(100), s.Height(40)).OnClick(func() { activated++ })
	}}
	f.mount(t)
	f.settle()
	keytest.TabTo(t, f.tester, "sidebar-entry")
	f.data.Workbench.ActivateSection(store.WorkspaceCapture)
	f.settle()
	f.tester.Key(0, ui.KeyEnter)
	if activated != 0 || f.tester.Focused("sidebar-entry") {
		t.Fatal("collapsed sidebar kept keyboard activation")
	}
	f.data.Workbench.ActivateSection(store.WorkspaceCapture)
	f.settle()
	keytest.TabTo(t, f.tester, "sidebar-entry")
	f.data.Workbench.ActivateSection(store.WorkspaceRewriteRules)
	f.settle()
	f.tester.Key(0, ui.KeySpace)
	if activated != 0 || f.tester.Focused("sidebar-entry") {
		t.Fatal("inactive page kept keyboard activation")
	}
}

type fakeMemStatsBackend struct{}

func (fakeMemStatsBackend) GetMemStats() memstatsservice.MemSnapshot {
	return memstatsservice.MemSnapshot{}
}
func (fakeMemStatsBackend) GetMonitoringStatus() memstatsservice.MonitoringStatus {
	return memstatsservice.MonitoringStatus{Monitoring: true, IntervalMs: 2000}
}
func (fakeMemStatsBackend) StartMonitoring(int64) {}
func (fakeMemStatsBackend) StopMonitoring()       {}

func TestMemStatsSamplesOnlyRedrawWhenSectionIsActive(t *testing.T) {
	f := prepareFixture(t)
	settingsWin := &runtimetest.Window{}
	f.data.Runtime.Dispatcher.Register("settings", settingsWin)

	memStore := store.NewMemStatsStore(f.data.Runtime, fakeMemStatsBackend{})
	f.data.MemStats = memStore
	var samples serviceruntime.Topic[memstatsservice.MemSnapshot]
	memStore.SetActive(f.data.Workbench.ActiveSection == store.WorkspaceMemStats)
	memStore.Initialize(&samples, f.data.Runtime.Dispatcher.PostMain)
	t.Cleanup(memStore.Cleanup)

	f.app.Surfaces[store.WorkspaceMemStats] = Surface{
		Sidebar: func(_ nui.Theme) { ui.Text("memstats-sidebar") },
		Content: func(_ nui.Theme) { ui.Text("memstats-content") },
	}
	f.mount(t)
	f.settle()

	baseUpdates := f.window.Updated()
	baseSettings := settingsWin.Invalidated()

	// On the default Capture section, samples buffer without redrawing any window.
	samples.Publish(memstatsservice.MemSnapshot{Timestamp: 1000})
	samples.Publish(memstatsservice.MemSnapshot{Timestamp: 2000})
	if f.window.Updated() != baseUpdates || settingsWin.Invalidated() != baseSettings {
		t.Fatalf("inactive section redrew: main=%d settings=%d", f.window.Updated()-baseUpdates, settingsWin.Invalidated()-baseSettings)
	}
	if len(memStore.Samples) != 0 {
		t.Fatalf("samples flushed while inactive: %d", len(memStore.Samples))
	}

	// Switching to Memory Statistics flushes buffered samples on that frame.
	f.data.Workbench.ShowSection(store.WorkspaceMemStats)
	f.tester.Frame()
	if len(memStore.Samples) != 2 || memStore.Latest == nil || memStore.Latest.Timestamp != 2000 {
		t.Fatalf("after switching to memstats: len=%d latest=%+v", len(memStore.Samples), memStore.Latest)
	}

	// While active, a new sample redraws the main window only (not secondary windows).
	samples.Publish(memstatsservice.MemSnapshot{Timestamp: 3000})
	if f.window.Updated() != baseUpdates+1 {
		t.Fatalf("active section updates = %d, want 1", f.window.Updated()-baseUpdates)
	}
	f.settle()
	if settingsWin.Invalidated() != baseSettings {
		t.Fatalf("secondary window invalidated %d times for memstats", settingsWin.Invalidated()-baseSettings)
	}
	if len(memStore.Samples) != 3 || memStore.Latest.Timestamp != 3000 {
		t.Fatalf("active sample not applied: len=%d latest=%+v", len(memStore.Samples), memStore.Latest)
	}

	// Switching back away stops redrawing again.
	f.data.Workbench.ShowSection(store.WorkspaceCapture)
	f.tester.Frame()
	beforeLeave := f.window.Updated()
	samples.Publish(memstatsservice.MemSnapshot{Timestamp: 4000})
	if f.window.Updated() != beforeLeave {
		t.Fatalf("leaving memstats still scheduled %d redraws", f.window.Updated()-beforeLeave)
	}
}

func TestTabChangesKeepSidebarAndUpdateLayoutAction(t *testing.T) {
	f := prepareFixture(t)
	w := f.data.Workbench
	w.ShowSection(store.WorkspaceCategory)
	w.ResizeSidebar(32)
	ws := store.NewWorkspaceStore(f.data.Runtime, nil, nil, nil)
	f.data.Workspace = ws
	f.mount(t)
	for _, visible := range []bool{true, false} {
		if !visible {
			w.ActivateSection(store.WorkspaceCategory)
		}
		check := func(traffic bool) {
			t.Helper()
			f.tester.Frame()
			if f.tester.HasText(locales.OverviewShowTimeline()) != traffic || f.tester.HasText(locales.OverviewShowDistribution()) != traffic || f.tester.HasText(locales.StatusSwitchHorizontalLayout()) != traffic || w.SecondarySidebarVisible != visible || w.SecondarySidebarPercent != 32 || w.ActiveSection != store.WorkspaceCategory {
				t.Fatalf("sidebar=%+v, traffic=%v, texts=%q", w, traffic, f.tester.Texts())
			}
		}
		ws.OpenHistoryTab("one", "one")
		check(true)
		req := ws.CreateHTTPRequestTab(logic.DraftNew, nil)
		check(false)
		ws.ActivateCapture()
		check(true)
		ws.Activate(req)
		ws.CloseTab(logic.HistoryTabKey)
		check(false)
		ws.CloseTab(req)
		check(true)
	}
}

// Both windows stay idle. Only service delivery, preference changes and paint
// drive these frames. No input event or resize is needed to refresh the UI.
func TestIdleWorkbenchSharesStateWithReopenedUpdateWindow(t *testing.T) {
	f := prepareFixture(t)
	data := f.data
	data.Updater = store.NewUpdaterStore(data.Runtime, nil)
	data.Traffic = store.NewTrafficStore(data.Runtime, nil, data.Events, nil)
	f.app.Counts = func() (int, int) { data.Traffic.ObserveCounts(); return 10, data.Traffic.SelectedCount }
	mounts := 0
	hint := func() string { return "Save " + strings.Join(f.app.Dispatcher.Hint(shortcuts.AppSave), "+") }
	f.app.Surfaces[store.WorkspaceCapture] = Surface{Content: func(nui.Theme) { mounts++; ui.Text(hint) }}
	f.mount(t)
	f.settle()
	original := hint()
	data.Settings.ShortcutsChanged(shortcutservice.ShortcutApplyResult{Applied: true, Config: &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{shortcuts.AppSave: {}}}})
	data.Traffic.SetSelectedCount(3)
	f.settle()
	if hint() == original || !f.tester.HasText(hint()) || !f.tester.HasText(locales.StatusTotal("10")+" "+locales.StatusSelected("3")) {
		t.Fatal(f.tester.Texts())
	}
	dispatcher := data.Runtime.Dispatcher
	for i, language := range []string{"zh", "en", "zh"} {
		secondary := &runtimetest.Window{}
		dispatcher.Register("update", secondary)
		notices := &widgets.Notifier{}
		view := update.New(data, update.Host{Frame: widgets.WindowFrame{Custom: true, Title: locales.UpdaterWindowTitle}}, notices)
		peer := rendertest.New(t, view.Build, 600, 640)
		peer.Frame()
		if i > 0 && !peer.HasText("v1.2.3") {
			t.Fatal("lost current release on reopen", peer.Texts())
		}
		mode, tag := theme.ModeDark, "zh-Hans"
		if language == "en" {
			mode, tag = theme.ModeLight, "en"
		}
		if err := data.Settings.SetThemeMode(mode); err != nil {
			t.Fatal(err)
		}
		if err := data.Settings.SetLanguage(language); err != nil {
			t.Fatal(err)
		}
		// Tester stands in for the native locale event on each window.
		f.tester.SetLocale(tag)
		peer.SetLocale(tag)
		dispatcher.Post(func() {
			data.Updater.ApplySnapshot(appservice.UpdateSnapshot{Revision: uint64(i + 1), Phase: appservice.UpdatePhaseAvailable, Release: &appservice.UpdateRelease{Version: "1.2.3"}})
			notices.Info("secondary only")
		})
		f.settle()
		peer.Frame()
		rendertest.SettleTheme(f.tester)
		rendertest.SettleTheme(peer)
		if !f.tester.HasText(locales.StatusUpdateAvailableVersion("v1.2.3")) || !peer.HasText(locales.UpdaterAvailableTitle("1.2.3")) || !peer.HasText(locales.UpdaterWindowTitle()) {
			t.Fatalf("windows out of sync: %q / %q", f.tester.Texts(), peer.Texts())
		}
		if !peer.HasText("secondary only") || f.tester.HasText("secondary only") {
			t.Fatal("notification went to the wrong window")
		}
		for _, tester := range []*ui.Tester{f.tester, peer} {
			pixel := tester.Image().RGBAAt(8, 90)
			if (pixel.R < 128) != (mode == theme.ModeDark) {
				t.Fatalf("theme %s, background %+v", mode, pixel)
			}
		}
		peer.Close()
		dispatcher.Unregister("update")
		old := secondary.Invalidated()
		dispatcher.Post(func() { data.Traffic.SetSelectedCount(4 + i) })
		f.settle()
		if secondary.Invalidated() != old || mounts != 1 {
			t.Fatalf("closed window received work or workbench remounted %d times", mounts)
		}
	}
}
