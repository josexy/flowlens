package shell

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/keytest"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/serviceruntime"
	appservice "github.com/josexy/flowlens/internal/services/app_service"
	memstatsservice "github.com/josexy/flowlens/internal/services/mem_stats_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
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
		Sidebar: func(c *ui.Context, _ nui.Theme) { ui.Text(c, "capture-sidebar") },
		Content: func(c *ui.Context, _ nui.Theme) { ui.Text(c, "capture-content") },
	}
	f.app.Surfaces[store.WorkspaceRewriteRules] = Surface{
		Sidebar: func(c *ui.Context, _ nui.Theme) { ui.Text(c, "rewrite-sidebar") },
		Content: func(c *ui.Context, _ nui.Theme) { ui.Text(c, "rewrite-content") },
	}
	f.tester = ui.NewTester(f.app.View, 1280, 800)
	f.tester.SetLocale("en")
	return f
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
	f.data.Workbench.SecondarySidebarPercent = 30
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
	if !f.tester.HasText("FlowLens") {
		t.Fatalf("main title bar should show the application name, got %q", f.tester.Texts())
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
	f := newFixture(t)
	f.app.MacOS = true
	f.tester.Frame()
	if !f.tester.HasText("FlowLens") {
		t.Fatalf("macOS main title bar should show the application name, got %q", f.tester.Texts())
	}
	if _, found := f.tester.Find("Minimize"); found {
		t.Fatal("macOS draws no window controls of its own")
	}
}

func TestTitleBarTrailingAndGlobalShortcutsStayActiveAcrossSections(t *testing.T) {
	f := newFixture(t)
	clicks := 0
	f.app.TitleBarTrailing = func(c *ui.Context, theme nui.Theme) {
		nui.Button(c.Key("global-proxy"), theme, "Global Proxy", nui.ButtonOptions{Size: nui.SM}).OnClick(func() { clicks++ })
	}
	f.tester.Frame()
	if err := f.tester.Click(locales.MenuRewriteRules()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if !f.tester.HasText("rewrite-content") || !f.tester.HasText("Global Proxy") {
		t.Fatalf("trailing control missing after switching sections: %q", f.tester.Texts())
	}
	if err := f.tester.Click("Global Proxy"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatalf("clicks = %d, want 1", clicks)
	}
}

func TestStatusBarShowsCounts(t *testing.T) {
	f := newFixture(t)
	f.app.Counts = func() (int, int) { return 12, 3 }
	f.tester.Frame()
	want := locales.StatusTotal("12") + " " + locales.StatusSelected("3")
	if !f.tester.HasText(want) {
		t.Fatalf("texts %q", f.tester.Texts())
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
	f.data.ShuttingDown = true
	f.tester.Frame()
	f.tester.Frame()
	if !f.tester.HasText(locales.AppShutdownTitle()) || reported != 1 {
		t.Fatalf("reported %d, texts %q", reported, f.tester.Texts())
	}
}

func TestStatusBarFollowsUpdateState(t *testing.T) {
	f := newFixture(t)
	opened := 0
	f.app.Host.OpenUpdate = func() { opened++ }
	rt := store.NewRuntime()
	t.Cleanup(rt.Close)
	f.data.Updater = store.NewUpdaterStore(rt, nil)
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
		f.data.Updater.Snapshot.Phase = phase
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
	f.data.ShuttingDown = true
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
	f.tester.ClickAt(rewrite.X+rewrite.W/2, rewrite.Y+rewrite.H/2)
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
	f := newFixture(t)
	calls := 0
	f.app.Surfaces[store.WorkspaceCategory] = Surface{
		Sidebar:       func(c *ui.Context, _ nui.Theme) { ui.Text(c, "categories") },
		SidebarHidden: func() { calls++ },
	}
	for _, section := range store.WorkspaceSections {
		if section == store.WorkspaceCategory {
			continue
		}
		f.data.Workbench.ActiveSection = store.WorkspaceCategory
		f.data.Workbench.SecondarySidebarVisible = true
		f.settle()
		before := calls
		f.data.Workbench.ActiveSection = section
		for range 3 {
			f.settle()
		}
		if calls != before+1 {
			t.Fatalf("%s: hide called %d times", section, calls-before)
		}
	}
	f.data.Workbench.ActiveSection = store.WorkspaceCategory
	f.data.Workbench.SecondarySidebarVisible = true
	f.settle()
	before := calls
	f.data.Workbench.SecondarySidebarVisible = false
	for range 3 {
		f.settle()
	}
	if calls != before+1 {
		t.Fatal("collapse did not notify exactly once")
	}
	f.data.Workbench.SecondarySidebarVisible = true
	f.settle()
	if calls != before+1 {
		t.Fatal("reopen notified hidden")
	}
}

func TestHiddenSidebarCannotKeepKeyboardActivation(t *testing.T) {
	f := newFixture(t)
	activated := 0
	f.app.Surfaces[store.WorkspaceCapture] = Surface{Sidebar: func(c *ui.Context, _ nui.Theme) {
		ui.ButtonBase(c).Label("sidebar-entry").Size(100, 40).OnClick(func() { activated++ })
	}}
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
	f := newFixture(t)
	settingsWin := &runtimetest.Window{}
	f.data.Runtime.Dispatcher.Register("settings", settingsWin)

	memStore := store.NewMemStatsStore(f.data.Runtime, fakeMemStatsBackend{})
	f.data.MemStats = memStore
	var samples serviceruntime.Topic[memstatsservice.MemSnapshot]
	memStore.SetActive(f.data.Workbench.ActiveSection == store.WorkspaceMemStats)
	memStore.Initialize(&samples, f.data.Runtime.Dispatcher.PostMain)
	t.Cleanup(memStore.Cleanup)

	f.app.Surfaces[store.WorkspaceMemStats] = Surface{
		Sidebar: func(c *ui.Context, _ nui.Theme) { ui.Text(c, "memstats-sidebar") },
		Content: func(c *ui.Context, _ nui.Theme) { ui.Text(c, "memstats-content") },
	}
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

func countText(texts []string, want string) int {
	count := 0
	for _, text := range texts {
		if text == want {
			count++
		}
	}
	return count
}

func TestStatusBarProxyIndicatorStatesAndClipboardCopy(t *testing.T) {
	f := newFixture(t)
	f.data.Proxy = store.NewProxyStore(f.data.Runtime, nil)

	// 1. Stopped state: disabled, no adjacent address/port text, tooltip opens on hover, click does not copy.
	f.data.Proxy.Status = proxyservice.ProxyStatus{Running: false}
	f.tester.Frame()
	stopped, ok := f.tester.AccessByRole(ui.RoleButton, locales.ToolbarProxyNotRunning())
	if !ok || !stopped.Disabled {
		t.Fatalf("stopped proxy indicator: %+v (ok=%v)", stopped, ok)
	}
	if stopped.Bounds.X > 48 || stopped.Bounds.Y < 800-statusBarHeight {
		t.Fatalf("expected stopped indicator at bottom-left, got %+v", stopped.Bounds)
	}
	settingsBtn, ok := f.tester.AccessByRole(ui.RoleButton, locales.MenuSettings())
	if !ok {
		t.Fatal("missing sidebar settings button")
	}
	proxyCenter := stopped.Bounds.X + stopped.Bounds.W/2
	sidebarCenter := settingsBtn.Bounds.X + settingsBtn.Bounds.W/2
	if math.Abs(float64(proxyCenter-sidebarCenter)) > 0.5 {
		t.Fatalf("proxy indicator center %.2f does not align with primary sidebar center %.2f", proxyCenter, sidebarCenter)
	}
	for _, text := range f.tester.Texts() {
		if strings.Contains(text, "127.0.0.1") || strings.Contains(text, ":8080") {
			t.Fatalf("status bar should not show adjacent address/port text: %q", text)
		}
	}
	beforeStoppedTip := countText(f.tester.Texts(), locales.ToolbarProxyNotRunning())
	f.tester.Move(stopped.Bounds.X+stopped.Bounds.W/2, stopped.Bounds.Y+stopped.Bounds.H/2)
	f.tester.Advance(time.Second)
	f.tester.Frame()
	if countText(f.tester.Texts(), locales.ToolbarProxyNotRunning()) <= beforeStoppedTip {
		t.Fatalf("stopped proxy tooltip popup did not open on hover: %v", f.tester.Texts())
	}
	f.tester.ClickAt(stopped.Bounds.X+stopped.Bounds.W/2, stopped.Bounds.Y+stopped.Bounds.H/2)
	f.tester.Frame()
	if f.tester.Clipboard() != "" {
		t.Fatalf("stopped indicator copied %q", f.tester.Clipboard())
	}

	// 2. Running & recording: enabled, tooltip has formatted HTTP address, click copies and notifies.
	f.tester.Move(1, 1)
	f.data.Proxy.Status = proxyservice.ProxyStatus{Running: true, RecordingPaused: false, Address: "127.0.0.1:8080"}
	f.data.Settings.Current.ProxyConfig.Mode = settingservice.ProxyModeHTTP
	f.tester.Frame()
	wantRunningTip := locales.StatusProxyRunningCopy("http://127.0.0.1:8080")
	running, ok := f.tester.AccessByRole(ui.RoleButton, wantRunningTip)
	if !ok || running.Disabled {
		t.Fatalf("running proxy indicator: %+v (ok=%v)", running, ok)
	}
	beforeRunningTip := countText(f.tester.Texts(), wantRunningTip)
	f.tester.Move(running.Bounds.X+running.Bounds.W/2, running.Bounds.Y+running.Bounds.H/2)
	f.tester.Advance(time.Second)
	f.tester.Frame()
	if countText(f.tester.Texts(), wantRunningTip) <= beforeRunningTip {
		t.Fatalf("running proxy tooltip popup %q did not open in %v", wantRunningTip, f.tester.Texts())
	}
	f.tester.ClickAt(running.Bounds.X+running.Bounds.W/2, running.Bounds.Y+running.Bounds.H/2)
	f.tester.Frame()
	f.tester.Frame()
	if got := f.tester.Clipboard(); got != "http://127.0.0.1:8080" {
		t.Fatalf("clipboard = %q, want %q", got, "http://127.0.0.1:8080")
	}
	if !f.tester.HasText(locales.ToolbarCopied()) {
		t.Fatalf("missing copy confirmation toast %q in %v", locales.ToolbarCopied(), f.tester.Texts())
	}

	// 3. Running & paused (SOCKS5): enabled, tooltip indicates paused with socks5:// address, click still copies.
	f.tester.Move(1, 1)
	f.tester.SetClipboard("")
	f.data.Proxy.Status = proxyservice.ProxyStatus{Running: true, RecordingPaused: true, Address: "127.0.0.1:1080"}
	f.data.Settings.Current.ProxyConfig.Mode = settingservice.ProxyModeSOCKS5
	f.tester.Frame()
	wantPausedTip := locales.StatusProxyPausedCopy("socks5://127.0.0.1:1080")
	paused, ok := f.tester.AccessByRole(ui.RoleButton, wantPausedTip)
	if !ok || paused.Disabled {
		t.Fatalf("paused proxy indicator: %+v (ok=%v)", paused, ok)
	}
	beforePausedTip := countText(f.tester.Texts(), wantPausedTip)
	f.tester.Move(paused.Bounds.X+paused.Bounds.W/2, paused.Bounds.Y+paused.Bounds.H/2)
	f.tester.Advance(time.Second)
	f.tester.Frame()
	if countText(f.tester.Texts(), wantPausedTip) <= beforePausedTip {
		t.Fatalf("paused proxy tooltip popup %q did not open in %v", wantPausedTip, f.tester.Texts())
	}
	f.tester.ClickAt(paused.Bounds.X+paused.Bounds.W/2, paused.Bounds.Y+paused.Bounds.H/2)
	f.tester.Frame()
	f.tester.Frame()
	if got := f.tester.Clipboard(); got != "socks5://127.0.0.1:1080" {
		t.Fatalf("clipboard = %q, want %q", got, "socks5://127.0.0.1:1080")
	}
}

func TestGlobalProxyShortcutsWorkAcrossAllWorkbenchSections(t *testing.T) {
	f := newFixture(t)
	var proxyToggles, recordToggles, sysToggles int
	f.app.GlobalShortcuts = append(f.app.GlobalShortcuts, func() {
		f.app.Dispatcher.Handle(shortcuts.Handler{CommandID: shortcuts.CaptureToggleProxy, Run: func() { proxyToggles++ }})
		f.app.Dispatcher.Handle(shortcuts.Handler{CommandID: shortcuts.CaptureToggleRecording, Run: func() { recordToggles++ }})
		f.app.Dispatcher.Handle(shortcuts.Handler{CommandID: shortcuts.CaptureToggleSystemProxy, Run: func() { sysToggles++ }})
	})

	for _, section := range store.WorkspaceSections {
		f.data.Workbench.ShowSection(section)
		f.tester.Frame()
		if !f.app.Dispatcher.Invoke(shortcuts.CaptureToggleProxy) ||
			!f.app.Dispatcher.Invoke(shortcuts.CaptureToggleRecording) ||
			!f.app.Dispatcher.Invoke(shortcuts.CaptureToggleSystemProxy) {
			t.Fatalf("global proxy shortcuts unavailable in section %q", section)
		}
	}
	want := len(store.WorkspaceSections)
	if proxyToggles != want || recordToggles != want || sysToggles != want {
		t.Fatalf("counts proxy=%d record=%d sys=%d, want %d each", proxyToggles, recordToggles, sysToggles, want)
	}

	// Open a modal: global proxy shortcuts must be blocked while modal is active.
	f.app.environment.open = true
	f.tester.Frame()
	if f.app.Dispatcher.Invoke(shortcuts.CaptureToggleProxy) ||
		f.app.Dispatcher.Invoke(shortcuts.CaptureToggleRecording) ||
		f.app.Dispatcher.Invoke(shortcuts.CaptureToggleSystemProxy) {
		t.Fatal("global proxy shortcuts ran while a modal was open")
	}
}
