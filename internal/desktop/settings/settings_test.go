package settings

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/keytest"
	"github.com/josexy/flowlens/internal/desktop/locale"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/logger"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	pythonpluginservice "github.com/josexy/flowlens/internal/services/python_plugin_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	shortcutservice "github.com/josexy/flowlens/internal/services/shortcut_service"
	"github.com/josexy/flowlens/locales"
)

type shortcutApplier struct {
	service *settingservice.SettingService
	fail    error
	result  *shortcutservice.ShortcutApplyResult
	applied int
}

func (s *shortcutApplier) ApplyShortcutConfig(config *settingservice.ShortcutConfig) (*shortcutservice.ShortcutApplyResult, error) {
	s.applied++
	if s.fail != nil {
		return nil, s.fail
	}
	if s.result != nil {
		return s.result, nil
	}
	if err := s.service.SaveShortcutConfig(config); err != nil {
		return nil, err
	}
	return &shortcutservice.ShortcutApplyResult{Applied: true, Config: config}, nil
}

func (s *shortcutApplier) GetShortcutRuntimeState() shortcutservice.ShortcutRuntimeState {
	return shortcutservice.ShortcutRuntimeState{}
}

type proxyApplier struct {
	result proxyservice.ProxyConfigApplyResult
}

func (p *proxyApplier) ApplyCurrentProxyConfig() (proxyservice.ProxyConfigApplyResult, error) {
	return p.result, nil
}

type fakeStorage struct{ f *fixture }

func (s fakeStorage) ClearCacheFiles() (proxyservice.LocalDataClearResult, error) {
	s.f.note("clear-cache")
	return proxyservice.LocalDataClearResult{Scope: proxyservice.LocalDataScopeCache, Cleared: true}, s.f.clearErr
}

func (s fakeStorage) ClearCacheAndHistory() (proxyservice.LocalDataClearResult, error) {
	s.f.note("clear-all")
	return proxyservice.LocalDataClearResult{Scope: proxyservice.LocalDataScopeCacheAndHistory, Cleared: true, HistoryCleared: true}, s.f.clearErr
}

type fixture struct {
	t         *testing.T
	service   *settingservice.SettingService
	data      *store.Store
	window    *runtimetest.Window
	tester    *ui.Tester
	view      *View
	notifier  *widgets.Notifier
	pickers   []FilePicker
	confirm   *widgets.ConfirmDialog
	dispatch  *shortcuts.Dispatcher
	proxy     *proxyApplier
	shortcut  *shortcutApplier
	mu        sync.Mutex
	calls     []string
	info      *settingservice.CACertificateInfo
	trust     *settingservice.CACertificateTrustStatus
	trustErr  error
	trustFail error
	log       logger.LogStatus
	size      proxyservice.LocalDataSize
	clearErr  error
	python    *pythonpluginservice.RuntimeStatus
	testErr   error
	found     []pythonpluginservice.InterpreterCandidate
	picked    string
	closed    int
	restarts  int
}

func (f *fixture) note(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fixture) called(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.calls, call)
}

func newFixture(t *testing.T, frames ...widgets.WindowFrame) *fixture {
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
	t.Cleanup(rt.Close)
	f := &fixture{t: t, service: service, window: window, notifier: &widgets.Notifier{}, confirm: &widgets.ConfirmDialog{}, proxy: &proxyApplier{}, shortcut: &shortcutApplier{service: service}}
	f.info = &settingservice.CACertificateInfo{CertExists: true, KeyExists: true, ValidPair: true, IsCA: true, Subject: "FlowLens CA", SHA256Fingerprint: "ab:cd"}
	f.trust = &settingservice.CACertificateTrustStatus{Supported: true, SHA256Fingerprint: "ab:cd"}
	f.log = logger.LogStatus{Enabled: true, Level: logger.LogLevelInfo}
	f.size = proxyservice.LocalDataSize{CacheBytes: 2048, HistoryBytes: 1024}
	f.python = &pythonpluginservice.RuntimeStatus{Enabled: false}
	f.data = store.New(rt, store.Dependencies{Settings: store.SettingsDependencies{Backend: service, Shortcuts: f.shortcut, Proxy: f.proxy, Python: fakePython{f}}, Storage: fakeStorage{f}})
	if err := f.data.Settings.Load(); err != nil {
		t.Fatal(err)
	}
	f.dispatch = shortcuts.NewDispatcher(f.data.Settings.Shortcuts)
	f.view = New(f.data, Host{
		ListFonts: func() []settingservice.FontOption {
			return []settingservice.FontOption{{Label: "Inter", Value: "Inter"}, {Label: "Fira Code", Value: "Fira Code"}}
		},
		CAInfo:  func() (*settingservice.CACertificateInfo, error) { return f.info, nil },
		CATrust: func() (*settingservice.CACertificateTrustStatus, error) { return f.trust, f.trustFail },
		GenerateCA: func(overwrite bool) error {
			if overwrite {
				f.note("generate:overwrite")
			} else {
				f.note("generate")
			}
			return nil
		},
		InstallCA: func(fingerprint string) error {
			f.note("install:" + fingerprint)
			if f.trustErr != nil {
				return f.trustErr
			}
			f.trust = &settingservice.CACertificateTrustStatus{Supported: true, Present: true, Installed: true, SHA256Fingerprint: fingerprint}
			return nil
		},
		UninstallCA: func(fingerprint string) error {
			f.note("uninstall:" + fingerprint)
			f.trust = &settingservice.CACertificateTrustStatus{Supported: true, SHA256Fingerprint: fingerprint}
			return nil
		},
		PickFile: func(picker FilePicker) (string, error) {
			f.pickers = append(f.pickers, picker)
			return f.picked, nil
		},
		PickFiles: func(picker FilePicker) ([]string, error) {
			f.pickers = append(f.pickers, picker)
			return []string{"/ca/a.pem", "/ca/a.pem", "/ca/b.pem"}, nil
		},
		RestartProxy: func() { f.restarts++ },
		LogStatus:    func() (*logger.LogStatus, error) { copied := f.log; return &copied, nil },
		SetLog: func(enabled bool) (*logger.LogStatus, error) {
			f.log.Enabled = enabled
			copied := f.log
			return &copied, nil
		},
		SetLevel: func(level logger.LogLevel) (*logger.LogStatus, error) {
			f.log.Level = level
			f.note("level:" + string(level))
			copied := f.log
			return &copied, nil
		},
		ClearLogs:    func() error { f.note("clear-logs"); return nil },
		OpenLogDir:   func() error { f.note("open-logs"); return nil },
		DataSize:     func() (proxyservice.LocalDataSize, error) { return f.size, nil },
		PythonStatus: func() (*pythonpluginservice.RuntimeStatus, error) { return f.python, nil },
		TestPython: func(string) (*pythonpluginservice.RuntimeStatus, error) {
			if f.testErr != nil {
				return nil, f.testErr
			}
			return &pythonpluginservice.RuntimeStatus{Ready: true, Implementation: "CPython", PythonMajor: 3, PythonMinor: 13, PythonPatch: 1}, nil
		},
		FindPython: func(string) ([]pythonpluginservice.InterpreterCandidate, error) { return f.found, nil },
		Close:      func() { f.closed++ },
	}, f.dispatch, f.notifier, f.confirm)
	if len(frames) > 0 {
		f.view.Host.Frame = frames[0]
	}
	f.view.MacOS = false
	f.view.Begin()
	t.Cleanup(f.view.End)
	f.tester = rendertest.New(t, f.view.Build, 1300, 1400)
	f.tester.SetLocale("en")
	f.settle()
	return f
}

type fakePython struct{ f *fixture }

func (p fakePython) ConfigureRuntime(config settingservice.PythonPluginConfig) (*pythonpluginservice.RuntimeStatus, error) {
	p.f.note("configure-python")
	if err := p.f.service.SavePythonPluginConfig(&config); err != nil {
		return nil, err
	}
	return &pythonpluginservice.RuntimeStatus{Enabled: config.Enabled}, nil
}

func (p fakePython) GetRuntimeStatus() (*pythonpluginservice.RuntimeStatus, error) {
	return p.f.python, nil
}

func (f *fixture) settle() {
	for range 6 {
		f.data.Runtime.Jobs.Wait()
		f.window.Drain()
		f.tester.Frame()
	}
}

func (f *fixture) click(label string) {
	f.t.Helper()
	if err := f.tester.Click(label); err != nil {
		f.t.Fatalf("click %q: %v\n%v", label, err, f.tester.Texts())
	}
	f.settle()
}

func (f *fixture) has(text string) bool { return f.tester.HasText(text) }

// clickControl clicks the control beside a row's label.
func (f *fixture) clickControl(label string) {
	f.t.Helper()
	for _, role := range []ui.AccessRole{ui.RoleSwitch, ui.RolePopUpButton, ui.RoleTextField} {
		if node, ok := f.tester.AccessByRole(role, label); ok {
			f.tester.ClickAt(node.Bounds.Center())
			f.settle()
			return
		}
	}
	f.t.Fatalf("no control %q in %v", label, f.tester.Texts())
}

// clickAction clicks the button at the end of a row.
func (f *fixture) clickAction(label string) {
	f.t.Helper()
	rect, ok := f.tester.Find(label)
	if !ok {
		f.t.Fatalf("no %q in %v", label, f.tester.Texts())
	}
	y := rect.Y + rect.H/2
	for _, node := range f.tester.AccessAll() {
		bounds := node.Bounds
		if node.Role == ui.RoleButton && bounds.X > rect.X+rect.W && bounds.Y <= y && y <= bounds.Y+bounds.H {
			f.tester.ClickAt(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
			f.settle()
			return
		}
	}
	f.t.Fatalf("no action beside %q", label)
}

// dismissToasts waits for the notifications to go away.
func (f *fixture) dismissToasts() {
	f.tester.Advance(30 * time.Second)
	f.settle()
}

func (f *fixture) open(tab string) {
	f.t.Helper()
	f.click(tab)
}

func (f *fixture) draft() *settingservice.Settings { return f.data.Settings.Draft }

func TestSixSectionsAndDraftsSurviveNavigation(t *testing.T) {
	f := newFixture(t)
	for _, label := range []string{locales.SettingsTabGeneral(), locales.SettingsTabProxy(), locales.SettingsTabPythonPlugins(), locales.SettingsTabShortcuts(), locales.SettingsTabLogs(), locales.SettingsTabStorage()} {
		if !f.has(label) {
			t.Fatalf("no %q", label)
		}
		f.click(label)
	}
	f.open(locales.SettingsTabGeneral())
	f.draft().CommonConfig.LogDisabled = true
	f.view.syncDirty()
	f.settle()
	f.open(locales.SettingsTabStorage())
	f.draft().CacheConfig.MaxWsMessages = 42
	f.view.syncDirty()
	f.settle()
	f.open(locales.SettingsTabGeneral())
	if !f.draft().CommonConfig.LogDisabled || !f.view.Dirty() {
		t.Fatal("changes stay while switching sections")
	}
	f.click(locales.SettingsSave())
	if f.view.Dirty() {
		t.Fatal("saved together")
	}
	stored, err := f.service.Snapshot()
	if err != nil || !stored.CommonConfig.LogDisabled || stored.CacheConfig.MaxWsMessages != 42 {
		t.Fatalf("%v %+v %+v", err, stored.CommonConfig, stored.CacheConfig)
	}
	if !f.data.Settings.Current.CommonConfig.LogDisabled {
		t.Fatal("every window follows")
	}
	if !f.has(locales.SettingsSavedNotice()) && !f.has(locales.SettingsSavedAppliedNotice()) {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func (f *fixture) setLanguage(language string) {
	f.t.Helper()
	if err := f.data.Settings.SetLanguage(language); err != nil {
		f.t.Fatal(err)
	}
	f.tester.SetLocale(locale.Tag(language))
	f.settle()
}

func TestLanguageChangesKeepSettingsDraftAndLogs(t *testing.T) {
	f := newFixture(t, widgets.WindowFrame{Custom: true, Title: locales.MenuSettings})
	draft := f.draft()
	size := draft.CommonConfig.AppFontSize + 1
	draft.CommonConfig.AppFontSize = size
	f.view.syncDirty()
	f.open(locales.SettingsTabShortcuts())
	f.open(locales.SettingsTabLogs())
	for _, language := range []string{"zh", "en", "zh", "en"} {
		f.setLanguage(language)
		if f.draft() != draft || !f.view.Dirty() || !f.has(locales.SettingsLogLevelLabel()) || !f.has(locales.SettingsLogOpenDir()) {
			t.Fatalf("language %s: same draft=%v, visible=%v", language, f.draft() == draft, f.tester.Texts())
		}
	}
	f.click(locales.SettingsSave())
	if f.view.Dirty() || f.data.Settings.Current.CommonConfig.AppFontSize != size {
		t.Fatal("language change lost the pending edit")
	}
}

func TestLanguageChangeKeepsShortcutSearch(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabShortcuts())
	f.click(locales.ShortcutsSearchPlaceholder())
	f.tester.Type(locales.ShortcutsCommandsAppOpenSettings())
	f.settle()
	f.setLanguage("zh")
	if !f.has(locales.ShortcutsEmptySearch()) || !f.tester.Focused(locales.ShortcutsSearchPlaceholder()) {
		t.Fatal("shortcut search lost focus or still matched the previous translation")
	}
	f.tester.Key(ui.Cmd, ui.KeyZ)
	f.settle()
	if f.view.shortcuts.search.Peek() != "" || !f.has(locales.ShortcutsCommandsAppOpenSettings()) {
		t.Fatal("undo did not restore the translated shortcut list")
	}
}

func TestLanguageChangeKeepsCertificatePathEditor(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabProxy())
	f.clickControl(locales.SettingsCaUseBuiltin())
	f.clickControl(locales.ToolbarCaCertPath())
	proxy := f.draft().ProxyConfig
	before := proxy.CACertPath
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("draft.crt")
	f.setLanguage("zh")
	if f.draft() == nil || proxy.CACertPath != "draft.crt" || !f.tester.Focused(locales.ToolbarCaCertPath()) {
		t.Fatal("certificate path lost its draft or focus")
	}
	f.tester.Key(ui.Cmd, ui.KeyZ)
	f.settle()
	if proxy.CACertPath != before {
		t.Fatal("undo lost the original certificate path")
	}
	f.click(locales.SettingsSelectCaCertFile())
	if got := f.lastPicker(); got.Title != locales.SettingsSelectCaCertFile() || got.Message != locales.SettingsSelectCaCertFileMessage() {
		t.Fatalf("picker used the previous language: %+v", got)
	}
}

func TestExternalLanguageAndThemeChangesDoNotDirtyOpenDraft(t *testing.T) {
	f := newFixture(t)
	assertDirty := func(want bool) {
		t.Helper()
		button, ok := f.tester.AccessByRole(ui.RoleButton, locales.SettingsSave())
		if !ok || button.Disabled == want || f.view.Dirty() != want {
			t.Fatalf("want dirty=%v, view=%v, save=%+v", want, f.view.Dirty(), button)
		}
	}

	if err := f.data.Settings.SetThemeMode("dark"); err != nil {
		t.Fatal(err)
	}
	f.settle()
	assertDirty(false)
	if err := f.data.Settings.SetLanguage("zh"); err != nil {
		t.Fatal(err)
	}
	f.settle()
	assertDirty(false)

	fontSize := f.draft().CommonConfig.AppFontSize
	f.draft().CommonConfig.AppFontSize++
	f.view.syncDirty()
	f.settle()
	assertDirty(true)

	if err := f.data.Settings.SetThemeMode("light"); err != nil {
		t.Fatal(err)
	}
	if err := f.data.Settings.SetLanguage("en"); err != nil {
		t.Fatal(err)
	}
	f.settle()
	assertDirty(true)
	if f.draft().CommonConfig.AppFontSize != fontSize+1 {
		t.Fatal("external changes overwrote the settings draft")
	}

	f.click(locales.SettingsSave())
	saved, err := f.service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if saved.CommonConfig.ThemeMode != "light" || saved.CommonConfig.Language != "en" || saved.CommonConfig.AppFontSize != fontSize+1 {
		t.Fatalf("save lost external or draft settings: %+v", saved.CommonConfig)
	}
}

func TestToolbarProxyChangesDoNotDirtyOpenDraft(t *testing.T) {
	f := newFixture(t)
	for _, mutate := range []func(*settingservice.ProxyConfig){
		func(config *settingservice.ProxyConfig) { config.DNSCacheEnabled = true },
		func(config *settingservice.ProxyConfig) { config.DNSCacheTTLSeconds = 120 },
	} {
		if !f.data.Settings.UpdateProxyConfig(mutate, nil) {
			t.Fatal("UpdateProxyConfig refused")
		}
		f.settle()
		button, ok := f.tester.AccessByRole(ui.RoleButton, locales.SettingsSave())
		if f.view.Dirty() || !ok || !button.Disabled {
			t.Fatalf("toolbar change left unsaved changes: %v, save=%+v", f.data.Settings.DirtySections(), button)
		}
	}

	f.draft().CommonConfig.AppFontSize++
	f.view.syncDirty()
	wantSize := f.draft().CommonConfig.AppFontSize
	f.settle()
	f.click(locales.SettingsSave())
	saved, err := f.service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !saved.ProxyConfig.DNSCacheEnabled || saved.ProxyConfig.DNSCacheTTLSeconds != 120 || saved.CommonConfig.AppFontSize != wantSize {
		t.Fatalf("save reverted toolbar settings: proxy=%+v, font=%d", saved.ProxyConfig, saved.CommonConfig.AppFontSize)
	}
}

func TestFailedSaveKeepsNewerColumnLayout(t *testing.T) {
	f := newFixture(t)
	f.data.Settings.SetTrafficColumnLayout([]string{"host", "id"}, map[string]float32{"host": 300})
	f.settle()
	f.draft().CommonConfig.AppFontSize++
	f.view.syncDirty()
	wantSize := f.draft().CommonConfig.AppFontSize
	f.open(locales.SettingsTabShortcuts())
	f.click(locales.ShortcutsClearFor(locales.ShortcutsCommandsAppSave()))
	f.shortcut.fail = errors.New("registration failed")
	f.click(locales.SettingsSave())
	if got := f.data.Settings.DirtySections(); !slices.Equal(got, []store.SettingsSection{store.SectionCommon, store.SectionShortcuts}) {
		t.Fatalf("failed save marked unedited sections: %v", got)
	}

	f.shortcut.fail = nil
	f.data.Settings.SetTrafficColumnLayout([]string{"id", "host"}, nil)
	f.settle()
	f.click(locales.SettingsSave())
	saved, err := f.service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(saved.TrafficTableConfig.ColumnOrder, []string{"id", "host"}) || saved.CommonConfig.AppFontSize != wantSize || f.view.Dirty() {
		t.Fatalf("retry lost the newer layout: order=%v, font=%d, dirty=%v", saved.TrafficTableConfig.ColumnOrder, saved.CommonConfig.AppFontSize, f.view.Dirty())
	}
}

func TestCloseConfirmsWhenDirty(t *testing.T) {
	f := newFixture(t)
	if !f.view.CloseRequested() {
		t.Fatal("a clean window closes")
	}
	f.view.Begin()
	f.settle()
	f.draft().CommonConfig.LogDisabled = true
	f.view.syncDirty()
	f.settle()
	if f.view.CloseRequested() || !f.confirm.Open() {
		t.Fatal("asks first")
	}
	f.settle()
	if !f.has(locales.SettingsQuitDirtyMessage()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.confirm.Accept()
	f.settle()
	if f.closed != 1 || f.data.Settings.Draft != nil {
		t.Fatal(f.closed)
	}
}

func TestSaveKeepsNewerLayout(t *testing.T) {
	f := newFixture(t)
	f.draft().CommonConfig.LogDisabled = true
	f.view.syncDirty()
	f.settle()
	layout := settingservice.TrafficDetailLayoutVertical
	if f.data.Settings.TrafficDetailLayout() == layout {
		layout = settingservice.TrafficDetailLayoutHorizontal
	}
	if err := f.service.SaveTrafficDetailConfig(&settingservice.TrafficDetailConfig{Layout: layout}); err != nil {
		t.Fatal(err)
	}
	f.click(locales.SettingsSave())
	stored, _ := f.service.Snapshot()
	if stored.TrafficDetailConfig.Layout != layout {
		t.Fatal(stored.TrafficDetailConfig.Layout)
	}
}

func TestGeneralPreviewAndRestartNotice(t *testing.T) {
	f := newFixture(t)
	f.draft().CommonConfig.ThemePrimaryColor = "emerald"
	f.view.syncDirty()
	f.settle()
	if f.data.Settings.Theme().PrimaryColor != "emerald" {
		t.Fatal("live preview", f.data.Settings.Theme().PrimaryColor)
	}
	f.view.CloseRequested()
	f.confirm.Accept()
	f.settle()
	if f.data.Settings.Theme().PrimaryColor == "emerald" {
		t.Fatal("closing discards the preview")
	}
	f.view.Begin()
	f.settle()
	window := f.draft().WindowConfig
	if window.FrameMode == settingservice.WindowFrameModeCustom {
		window.FrameMode = settingservice.WindowFrameModeSystem
		f.view.syncDirty()
	} else {
		window.FrameMode = settingservice.WindowFrameModeCustom
		f.view.syncDirty()
	}
	f.settle()
	if !f.has(locales.SettingsWindowFrameModeRestartNotice()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.draft().CommonConfig.AppFontSize = 20
	f.view.syncDirty()
	f.settle()
	if !f.has(locales.SettingsFontPreviewText()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.click(locales.SettingsFontSizeReset() + " " + locales.SettingsAppFontSizeLabel())
	if f.draft().CommonConfig.AppFontSize != 16 {
		t.Fatal(f.draft().CommonConfig.AppFontSize)
	}
	f.clickControl(locales.SettingsAppFontLabel())
	if !f.view.general.fontsLoaded {
		t.Fatal("fonts load when the list opens")
	}
	if !f.has("Inter") {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestRestoreDefaultsFillsDraft(t *testing.T) {
	f := newFixture(t)
	f.draft().CommonConfig.AppFontSize = 22
	f.view.syncDirty()
	f.draft().ProxyConfig.Port = 9999
	f.view.syncDirty()
	f.settle()
	f.click(locales.SettingsSave())
	f.click(locales.SettingsReset())
	if f.draft().CommonConfig.AppFontSize != 16 || f.draft().ProxyConfig.Port != 8080 || !f.view.Dirty() {
		t.Fatalf("%+v", f.draft().CommonConfig)
	}
}

func TestRestoreDefaultsClearsRevertedEdits(t *testing.T) {
	f := newFixture(t)
	// Establish a saved default draft, including all sections reset touches.
	f.click(locales.SettingsReset())
	if f.view.Dirty() {
		f.click(locales.SettingsSave())
	}
	f.draft().CommonConfig.AppFontSize = 22
	f.view.syncDirty()
	f.draft().ProxyConfig.Port = 9999
	f.view.syncDirty()
	f.settle()
	f.click(locales.SettingsReset())
	button, ok := f.tester.AccessByRole(ui.RoleButton, locales.SettingsSave())
	if f.view.Dirty() || !ok || !button.Disabled {
		t.Fatalf("restoring the saved defaults left changes: %v, save=%+v", f.data.Settings.DirtySections(), button)
	}
}

func TestCustomUpstreamMustBeValid(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabProxy())
	proxy := f.draft().ProxyConfig
	proxy.UpstreamMode = settingservice.UpstreamProxyModeCustom
	f.view.syncDirty()
	proxy.UpstreamProxy = ""
	f.view.syncDirty()
	f.settle()
	f.click(locales.SettingsSave())
	if !f.has(locales.SettingsUpstreamProxyCustomRequired()) || !f.view.Dirty() {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.dismissToasts()
	proxy.UpstreamProxy = "not a url"
	f.view.syncDirty()
	f.settle()
	f.click(locales.SettingsSave())
	if !f.view.Dirty() {
		t.Fatal("invalid is blocked")
	}
	f.dismissToasts()
	proxy.UpstreamProxy = "http://127.0.0.1:8888"
	f.view.syncDirty()
	f.settle()
	f.click(locales.SettingsSave())
	if f.view.Dirty() {
		t.Fatalf("%v", f.tester.Texts())
	}
	stored, _ := f.service.Snapshot()
	if stored.ProxyConfig.UpstreamProxy != "http://127.0.0.1:8888" {
		t.Fatal(stored.ProxyConfig.UpstreamProxy)
	}
}

func TestRestartPromptAfterProxyChange(t *testing.T) {
	f := newFixture(t)
	f.proxy.result = proxyservice.ProxyConfigApplyResult{Applied: true, RestartRequired: true, RestartReasons: []proxyservice.ProxyRestartReason{proxyservice.ProxyRestartReasonListenAddress}}
	f.open(locales.SettingsTabProxy())
	f.draft().ProxyConfig.UpstreamMode = settingservice.UpstreamProxyModeNone
	f.view.syncDirty()
	f.settle()
	f.click(locales.SettingsSave())
	if !f.has(locales.SettingsSavedPartialRestartNotice(locales.SettingsRestartReasonListenAddressChanged())) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.click(locales.CaptureRestart())
	if f.restarts != 1 {
		t.Fatal(f.restarts)
	}
}

func TestCustomCAModeRequiresPathsAndDisablesGeneration(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabProxy())
	proxy := f.draft().ProxyConfig
	proxy.UseBuiltinCA = false
	f.view.syncDirty()
	f.settle()
	if !f.has(locales.ToolbarCaCertPath()) || !f.has(locales.ToolbarCaKeyPath()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	if ca := f.view.caState(proxy.UseBuiltinCA, f.view.caConfigDirty()); !ca.GenerationDisabled || caGenerationHintText(ca.GenerationHint) != locales.SettingsCaTrustErrorsCaCustomGenerationDisabled() {
		t.Fatal("generation is off in custom mode")
	}
	f.click(locales.SettingsSave())
	if !f.has(locales.SettingsCaTrustErrorsCaCustomPathsRequired()) || !f.view.Dirty() {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.picked = "/certs/ca.crt"
	f.click(locales.SettingsSelectCaCertFile())
	if proxy.CACertPath != "/certs/ca.crt" {
		t.Fatal(proxy.CACertPath)
	}
	proxy.CAKeyPath = "/certs/ca.key"
	f.view.syncDirty()
	f.dismissToasts()
	f.click(locales.SettingsSave())
	if f.view.Dirty() {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestEveryTrustStatus(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabProxy())
	if !f.has(locales.SettingsCaTrustNotInstalled()) || !f.has(locales.SettingsCaStatusReady()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	cases := []struct {
		name    string
		trust   *settingservice.CACertificateTrustStatus
		fail    error
		want    string
		blocked bool
	}{
		{"installed", &settingservice.CACertificateTrustStatus{Supported: true, Present: true, Installed: true, SHA256Fingerprint: "ab"}, nil, locales.SettingsCaTrustInstalled(), false},
		{"partial", &settingservice.CACertificateTrustStatus{Supported: true, Present: true, SHA256Fingerprint: "ab"}, nil, locales.SettingsCaTrustPartial(), false},
		{"error", &settingservice.CACertificateTrustStatus{Supported: true, Error: "query failed", SHA256Fingerprint: "ab"}, nil, locales.SettingsCaTrustStatusUnavailable(), true},
		{"unknown", nil, errors.New("no store"), locales.SettingsCaTrustStatusUnavailable(), true},
	}
	for _, testCase := range cases {
		f.trust, f.trustFail = testCase.trust, testCase.fail
		f.view.loadCA()
		f.settle()
		if !f.has(testCase.want) {
			t.Fatalf("%s: %v", testCase.name, f.tester.Texts())
		}
		if ca := f.view.caState(true, false); testCase.blocked && (ca.ActionHint != logic.CAActionHintUnavailable || !ca.ActionDisabled || !ca.GenerationDisabled) {
			t.Fatalf("%s: %+v", testCase.name, ca)
		}
	}
	f.trust, f.trustFail = &settingservice.CACertificateTrustStatus{Supported: false}, nil
	f.view.loadCA()
	f.settle()
	if f.has(locales.SettingsCaTrustNotInstalled()) || f.has(locales.SettingsCaTrustInstall()) {
		t.Fatalf("Linux offers no trust control: %v", f.tester.Texts())
	}
}

func TestTrustInstallUninstallAndCanceled(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabProxy())
	f.click(locales.SettingsCaTrustInstall())
	if !f.called("install:ab:cd") || !f.has(locales.SettingsCaTrustInstalled()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.click(locales.SettingsCaTrustUninstall())
	if !f.called("uninstall:ab:cd") || !f.has(locales.SettingsCaTrustNotInstalled()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.trustErr = errors.New("ca_trust_canceled")
	f.click(locales.SettingsCaTrustInstall())
	if f.has(locales.SettingsCaTrustInstallFailed("ca_trust_canceled")) {
		t.Fatal("cancel is silent")
	}
	f.trustErr = errors.New("ca_trust_timeout")
	f.click(locales.SettingsCaTrustInstall())
	if !f.has(locales.SettingsCaTrustInstallFailed(locales.SettingsCaTrustErrorsCaTrustTimeout())) {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestRegenerateNeedsUninstallAndConfirmation(t *testing.T) {
	f := newFixture(t)
	f.trust = &settingservice.CACertificateTrustStatus{Supported: true, Present: true, Installed: true, SHA256Fingerprint: "ab:cd"}
	f.open(locales.SettingsTabProxy())
	f.draft().ProxyConfig.RootCAPaths = []string{"/ca/root.pem"}
	f.view.syncDirty()
	f.draft().ProxyConfig.ClientCerts = []settingservice.ClientCertConfig{{Enabled: true, Hostname: "api.example.com"}}
	f.view.syncDirty()
	f.settle()

	uninstall, regenerate := locales.SettingsCaTrustUninstall(), locales.SettingsRegenerateCa()
	checkDisabled := func(label string, disabled bool) {
		t.Helper()
		button, found := f.tester.AccessByRole(ui.RoleButton, label)
		if !found || button.Disabled != disabled {
			t.Fatalf("%q disabled = %t, want %t (found: %t)", label, button.Disabled, disabled, found)
		}
	}
	checkDisabled(uninstall, false)
	checkDisabled(regenerate, true)
	if f.has(locales.SettingsCaActionsSaveFirst()) || !f.has(locales.SettingsCaTrustUninstallFirst()) {
		t.Fatal("pending upstream TLS changes should not hide the guidance to uninstall the CA")
	}
	f.click(uninstall)
	if !f.called("uninstall:ab:cd") || f.has(locales.SettingsCaTrustUninstallFirst()) {
		t.Fatal("uninstall did not clear the regeneration block")
	}
	checkDisabled(regenerate, false)

	f.click(locales.SettingsRegenerateCa())
	if !f.confirm.Open() || !f.has(locales.SettingsRegenerateCaConfirm()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.confirm.Accept()
	f.settle()
	if !f.called("generate:overwrite") || !f.has(locales.SettingsCaGeneratedRestartNotice()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	draft := f.draft().ProxyConfig
	stored, err := f.service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !f.view.Dirty() || !slices.Equal(draft.RootCAPaths, []string{"/ca/root.pem"}) || len(draft.ClientCerts) != 1 || len(stored.ProxyConfig.RootCAPaths)+len(stored.ProxyConfig.ClientCerts) != 0 {
		t.Fatal("managing the capture CA changed or saved the upstream TLS draft")
	}
}

func TestCaptureCAChangesRequireSaving(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabProxy())
	proxy := f.draft().ProxyConfig
	saved := *proxy
	for _, test := range []struct {
		name   string
		change func(*settingservice.ProxyConfig)
	}{
		{"mode", func(p *settingservice.ProxyConfig) { p.UseBuiltinCA = !p.UseBuiltinCA }},
		{"certificate path", func(p *settingservice.ProxyConfig) { p.CACertPath = "/ca/new.crt" }},
		{"private key path", func(p *settingservice.ProxyConfig) { p.CAKeyPath = "/ca/new.key" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.change(proxy)
			f.view.syncDirty()
			f.settle()
			if !f.has(locales.SettingsCaActionsSaveFirst()) {
				t.Fatal("no guidance to save the capture CA configuration")
			}
			for _, label := range []string{locales.SettingsCaTrustInstall(), locales.SettingsRegenerateCa()} {
				if button, found := f.tester.AccessByRole(ui.RoleButton, label); !found || !button.Disabled {
					t.Fatalf("%q should be disabled", label)
				}
			}

			*proxy = saved
			f.view.syncDirty()
			f.settle()
			if f.has(locales.SettingsCaActionsSaveFirst()) {
				t.Fatal("save guidance remained after restoring the saved CA configuration")
			}
			for _, label := range []string{locales.SettingsCaTrustInstall(), locales.SettingsRegenerateCa()} {
				if button, found := f.tester.AccessByRole(ui.RoleButton, label); !found || button.Disabled {
					t.Fatalf("%q should be enabled", label)
				}
			}
		})
	}
}

func TestInvalidBuiltinCAStillOffersGeneration(t *testing.T) {
	f := newFixture(t)
	f.info = &settingservice.CACertificateInfo{Error: "expired"}
	f.open(locales.SettingsTabProxy())
	if !f.has(locales.SettingsCaTrustErrorsCaBuiltinUnavailable()) || f.called("generate") {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.click(locales.SettingsGenerateCa())
	if !f.called("generate") {
		t.Fatal("offers generation")
	}
}

func TestRootsAndClientCertificatesPersist(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabProxy())
	f.click(locales.SettingsAddRootCaAction())
	f.click(locales.SettingsSelectFiles())
	if got := f.draft().ProxyConfig.RootCAPaths; !slices.Equal(got, []string{"/ca/a.pem", "/ca/b.pem"}) {
		t.Fatal(got)
	}
	f.click(locales.SettingsAddClientCert())
	f.settle()
	if !f.has(locales.SettingsClientCertMissingFields(strings.Join([]string{locales.SettingsClientCertTargetHost(), locales.SettingsClientCertFile(), locales.SettingsClientKeyFile()}, locales.SettingsFieldSeparator()))) {
		t.Fatalf("%v", f.tester.Texts())
	}
	cert := &f.draft().ProxyConfig.ClientCerts[0]
	cert.Hostname, cert.CertPath, cert.KeyPath = "api.example.com", "/c.pem", "/k.pem"
	f.view.syncDirty()
	f.settle()
	f.click(locales.SettingsSave())
	stored, _ := f.service.Snapshot()
	if len(stored.ProxyConfig.RootCAPaths) != 2 || len(stored.ProxyConfig.ClientCerts) != 1 || stored.ProxyConfig.ClientCerts[0].Hostname != "api.example.com" {
		t.Fatalf("%+v", stored.ProxyConfig)
	}
}

func TestIncompleteTLSSectionsCanCollapse(t *testing.T) {
	t.Run("root CA with an empty path", func(t *testing.T) {
		f := newFixture(t)
		f.open(locales.SettingsTabProxy())
		f.draft().ProxyConfig.RootCAPaths = []string{"/ca/draft.pem"}
		f.view.syncDirty()
		f.settle()
		f.click(locales.SettingsAddRootCaAction())
		f.click(locales.SettingsAddPathManually())
		pathField := locales.SettingsRootCaPathPlaceholder() + " 2"
		if !f.has(pathField) {
			t.Fatal("adding a path did not expand the Root CA list")
		}
		f.click(locales.SettingsSectionRootCas())
		if f.has(pathField) {
			t.Fatal("Root CA list stayed open with an empty path")
		}
		f.tester.Key(0, ui.KeySpace)
		f.settle()
		if paths := f.draft().ProxyConfig.RootCAPaths; !f.has(pathField) || !slices.Equal(paths, []string{"/ca/draft.pem", ""}) {
			t.Fatalf("reopening the Root CA list did not restore draft paths: %q", paths)
		}
	})

	t.Run("incomplete client certificate", func(t *testing.T) {
		f := newFixture(t)
		f.open(locales.SettingsTabProxy())
		f.click(locales.SettingsAddClientCert())
		hostField := locales.SettingsClientCertTargetHost() + " 1"
		f.click(hostField)
		f.tester.Type("api.example.com")
		f.settle()
		f.click(locales.SettingsSectionClientCerts())
		if f.has(hostField) || !f.has(locales.SettingsClientCertsIncomplete("1")) {
			t.Fatal("client certificate list did not collapse with the incomplete summary visible")
		}
		f.tester.Key(0, ui.KeyEnter)
		f.settle()
		if !f.has(hostField) || !f.has("api.example.com") {
			t.Fatal("reopening the client certificate list did not restore the draft hostname")
		}
	})
}

func TestPythonTrustConfirmationDetectAndTest(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabPythonPlugins())
	config := f.draft().PythonPluginConfig
	f.clickControl(locales.SettingsPythonPluginsEnabledLabel())
	if config.Enabled || !f.confirm.Open() || !f.has(locales.SettingsPythonTrustedCodeConfirmMessage()) {
		t.Fatal("asks first", config.Enabled)
	}
	f.click(locales.CommonCancel())
	if config.Enabled {
		t.Fatal("declining keeps it off")
	}
	f.clickControl(locales.SettingsPythonPluginsEnabledLabel())
	f.confirm.Accept()
	f.settle()
	if !config.Enabled {
		t.Fatal("accepted")
	}
	f.found = nil
	f.click(locales.SettingsPythonInterpreterDetect())
	if !f.has(locales.SettingsPythonInterpreterDetectNone()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.found = []pythonpluginservice.InterpreterCandidate{{InterpreterPath: "/usr/bin/python3.13", Implementation: "CPython", PythonMajor: 3, PythonMinor: 13, PythonPatch: 1}, {InterpreterPath: "/usr/bin/python3.11", Implementation: "CPython", PythonMajor: 3, PythonMinor: 11, Current: true}}
	f.click(locales.SettingsPythonInterpreterDetect())
	if !f.view.python.discovery.Peek() || f.view.python.selected.Peek() != "/usr/bin/python3.11" || !f.has("CPython 3.13.1") || !f.has(locales.SettingsPythonInterpreterDetectLatest()) {
		t.Fatalf("%+v %v", f.view.python, f.tester.Texts())
	}
	f.click("/usr/bin/python3.13")
	f.click(locales.SettingsPythonInterpreterDetectUse())
	if config.InterpreterPath != "/usr/bin/python3.13" || !f.has(locales.SettingsPythonInterpreterTestSuccess("CPython 3.13.1")) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.testErr = errors.New("bad interpreter")
	f.click(locales.SettingsPythonInterpreterTest())
	if !f.has(locales.SettingsPythonInterpreterTestFailed("bad interpreter")) {
		t.Fatalf("%v", f.tester.Texts())
	}
	config.InterpreterPath = "/other"
	f.view.syncDirty()
	f.settle()
	if f.has(locales.SettingsPythonInterpreterTestFailed("bad interpreter")) {
		t.Fatal("result resets with the path")
	}
	f.click(locales.SettingsSave())
	if !f.called("configure-python") {
		t.Fatal(f.calls)
	}
	f.data.Settings.PythonStatus = &pythonpluginservice.RuntimeStatus{Enabled: true, Error: "worker crashed"}
	f.view.syncDirty()
	f.settle()
	if !f.has("worker crashed") || !f.has(locales.PythonRuntimeError()) {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func holdKey(f *fixture, mods ui.Modifiers, key ui.Key) {
	f.tester.Key(mods, key)
	f.settle()
}

func TestShortcutRecordConflictClearRestore(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabShortcuts())
	config := f.draft().Shortcuts
	label := locales.ShortcutsCommandsAppSave()
	f.view.shortcuts.search.Set("save")
	f.settle()
	if !f.has(label) || f.has(locales.ShortcutsCommandsWorkspaceNewHttpRequest()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.view.shortcuts.search.Set("zzz")
	f.settle()
	if !f.has(locales.ShortcutsEmptySearch()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.view.shortcuts.search.Set("")
	f.settle()
	f.click(locales.ShortcutsRecordFor(label))
	if f.view.shortcuts.recording.Peek() != shortcuts.AppSave || !f.has(locales.ShortcutsRecording()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	holdKey(f, 0, ui.KeyEscape)
	if f.view.shortcuts.recording.Peek() != "" {
		t.Fatal("escape cancels")
	}
	if _, overridden := config.Overrides[shortcuts.AppSave]; overridden {
		t.Fatal("no change")
	}
	f.click(locales.ShortcutsRecordFor(label))
	holdKey(f, ui.Ctrl, ui.KeyK)
	override := config.Overrides[shortcuts.AppSave]
	if override.Binding == nil || override.Binding.Key != "k" || !slices.Contains(override.Binding.Modifiers, settingservice.ShortcutModifierPrimary) {
		t.Fatalf("%+v", override)
	}
	newTab := locales.ShortcutsCommandsWorkspaceNewHttpRequest()
	f.click(locales.ShortcutsRecordFor(newTab))
	holdKey(f, ui.Ctrl, ui.KeyK)
	if !f.confirm.Open() {
		t.Fatal("asks about the conflict")
	}
	f.confirm.Accept()
	f.settle()
	if config.Overrides[shortcuts.AppSave].Binding != nil || config.Overrides[shortcuts.WorkspaceNewHTTPRequest].Binding.Key != "k" {
		t.Fatalf("%+v", config.Overrides)
	}
	f.click(locales.ShortcutsRecordFor(newTab))
	holdKey(f, 0, ui.KeyBackspace)
	if config.Overrides[shortcuts.WorkspaceNewHTTPRequest].Binding != nil {
		t.Fatal("backspace clears")
	}
	f.click(locales.ShortcutsResetFor(newTab))
	if _, overridden := config.Overrides[shortcuts.WorkspaceNewHTTPRequest]; overridden {
		t.Fatal("restored")
	}
	f.click(locales.ShortcutsClearFor(newTab))
	f.settle()
	f.click(locales.ShortcutsResetAll())
	f.confirm.Accept()
	f.settle()
	for _, command := range shortcuts.Catalog {
		if _, overridden := config.Overrides[command.ID]; overridden {
			t.Fatal(command.ID)
		}
	}
}

func TestShortcutRuntimeStatusAndScope(t *testing.T) {
	f := newFixture(t)
	f.data.Settings.ShortcutRuntime = shortcutservice.ShortcutRuntimeState{Commands: map[string]shortcutservice.ShortcutCommandRuntimeState{shortcuts.AppShowMainWindow: {Status: shortcutservice.ShortcutStatusConflict}}, Warnings: []shortcutservice.ShortcutWarning{shortcutservice.WarningMacNonANSICompatibility}}
	f.draft().Shortcuts.Overrides = map[string]settingservice.ShortcutOverride{shortcuts.AppShowMainWindow: {Binding: &settingservice.ShortcutBinding{Key: "h", Modifiers: []settingservice.ShortcutModifier{settingservice.ShortcutModifierPrimary}}, Scope: settingservice.ShortcutScopeGlobal}}
	f.view.syncDirty()
	f.open(locales.SettingsTabShortcuts())
	if !f.has(locales.ShortcutsRuntimeConflict()) || !f.has(locales.ShortcutsWarningsMacNonANSICompatibility()) || !f.has(locales.ShortcutsScopeGlobal()) {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestUnsavedShortcutIsDiscarded(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabShortcuts())
	f.click(locales.ShortcutsClearFor(locales.ShortcutsCommandsAppSave()))
	if !f.view.Dirty() {
		t.Fatal("dirty")
	}
	f.view.CloseRequested()
	f.confirm.Accept()
	f.settle()
	if f.shortcut.applied != 0 {
		t.Fatal("not applied")
	}
	stored, _ := f.service.Snapshot()
	if stored.Shortcuts != nil {
		if _, overridden := stored.Shortcuts.Overrides[shortcuts.AppSave]; overridden {
			t.Fatal("not stored")
		}
	}
}

func TestLogLevelAppliesImmediately(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabLogs())
	f.clickControl(locales.SettingsLogLevelLabel())
	f.click(locales.SettingsLogLevelDebug())
	if !f.called("level:debug") || f.log.Level != logger.LogLevelDebug || f.view.Dirty() {
		t.Fatal(f.calls)
	}
	f.clickControl(locales.SettingsLogEnabledLabel())
	if f.log.Enabled {
		t.Fatal("toggled")
	}
	f.click(locales.SettingsLogOpenDir())
	if !f.called("open-logs") {
		t.Fatal(f.calls)
	}
	f.click(locales.SettingsLogClearLogs())
	if !f.has(locales.SettingsLogClearLogsConfirm()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.confirm.Accept()
	f.settle()
	if !f.called("clear-logs") || !f.has(locales.SettingsLogSuccessClearedLogs()) {
		t.Fatal(f.calls)
	}
}

func TestStorageUsageAndEveryCleanupConfirms(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabStorage())
	if !f.has(formatSize(2048)) || !f.has(formatSize(1024)) || !f.has(formatSize(3072)) {
		t.Fatalf("%v", f.tester.Texts())
	}
	cases := []struct {
		label, confirm, call, done string
	}{
		{locales.SettingsClearCacheFiles(), locales.SettingsClearCacheFilesConfirm(), "clear-cache", locales.SettingsClearCacheSuccess()},
		{locales.SettingsClearAllData(), locales.SettingsClearAllDataConfirm(), "clear-all", locales.SettingsClearAllDataSuccess()},
	}
	for _, testCase := range cases {
		f.clickAction(testCase.label)
		if f.called(testCase.call) || !f.has(testCase.confirm) {
			t.Fatalf("%s asks first", testCase.label)
		}
		f.confirm.Accept()
		f.settle()
		if !f.called(testCase.call) || !f.has(testCase.done) {
			t.Fatalf("%v", f.tester.Texts())
		}
	}
}

func TestStorageCleanupFailureShowsErrorAndUnblocks(t *testing.T) {
	f := newFixture(t)
	f.clearErr = errors.New("remove cache directory: busy")
	f.open(locales.SettingsTabStorage())
	f.clickAction(locales.SettingsClearCacheFiles())
	f.confirm.Accept()
	f.settle()
	if !f.called("clear-cache") || f.has(locales.SettingsClearCacheSuccess()) || f.view.storage.pending {
		t.Fatalf("%v", f.tester.Texts())
	}
	if !f.has(f.clearErr.Error()) {
		t.Fatalf("error not shown: %v", f.tester.Texts())
	}
}

func TestSaveShortcutRunsSave(t *testing.T) {
	f := newFixture(t)
	if f.dispatch.Invoke(shortcuts.AppSave) {
		t.Fatal("nothing to save")
	}
	f.draft().CommonConfig.LogDisabled = true
	f.view.syncDirty()
	f.settle()
	if !f.dispatch.Invoke(shortcuts.AppSave) {
		t.Fatal("runs")
	}
	f.settle()
	if f.view.Dirty() {
		t.Fatal("saved")
	}
}

func TestFailedSaveKeepsDraft(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabShortcuts())
	f.shortcut.fail = errors.New("registrar broke")
	f.click(locales.ShortcutsClearFor(locales.ShortcutsCommandsAppSave()))
	f.click(locales.SettingsSave())
	if !f.view.Dirty() || !f.has(locales.SettingsSaveFailed("registrar broke")) {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestPartialShortcutSaveKeepsOnlyUnappliedChangesDirty(t *testing.T) {
	f := newFixture(t)
	f.shortcut.result = &shortcutservice.ShortcutApplyResult{Config: f.data.Settings.Current.Clone().Shortcuts}
	f.draft().CommonConfig.AppFontSize++
	f.view.syncDirty()
	wantSize := f.draft().CommonConfig.AppFontSize
	f.open(locales.SettingsTabShortcuts())
	f.click(locales.ShortcutsClearFor(locales.ShortcutsCommandsAppSave()))
	f.click(locales.SettingsSave())
	if got := f.data.Settings.DirtySections(); !slices.Equal(got, []store.SettingsSection{store.SectionShortcuts}) {
		t.Fatalf("partial save must retain only unapplied shortcuts: %v", got)
	}
	stored, err := f.service.Snapshot()
	if err != nil || stored.CommonConfig.AppFontSize != wantSize {
		t.Fatalf("ordinary settings did not save: %v", err)
	}
	f.shortcut.result = nil
	f.click(locales.SettingsSave())
	if f.view.Dirty() {
		t.Fatal("successful retry did not clear unsaved changes")
	}
}

func TestDiscardForUpdateUsesItsOwnWording(t *testing.T) {
	f := newFixture(t)
	f.draft().CommonConfig.LogDisabled = true
	f.view.syncDirty()
	f.settle()
	proceeded, canceled := 0, 0
	f.view.AskDiscardBeforeQuit(true, func() { proceeded++ }, func() { canceled++ })
	f.settle()
	if !f.has(locales.SettingsUpdateDirtyMessage()) || !f.has(locales.SettingsUpdateDirtyConfirm()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.confirm.Cancel()
	if canceled != 1 || proceeded != 0 || !f.view.Dirty() {
		t.Fatal(canceled, proceeded)
	}
	f.view.AskDiscardBeforeQuit(true, func() { proceeded++ }, func() { canceled++ })
	f.confirm.Accept()
	f.settle()
	if proceeded != 1 || f.closed != 1 {
		t.Fatal(proceeded, f.closed)
	}
}

func TestCustomFrameDrawsWindowControls(t *testing.T) {
	title := func() string { return "Settings window" }
	closes := 0
	f := newFixture(t, widgets.WindowFrame{Custom: true, Title: title, Close: func() { closes++ }})
	if !f.has(title()) {
		t.Fatal(f.tester.Texts())
	}
	f.click("Close")
	if closes != 1 {
		t.Fatal(closes)
	}
	f.tester.Close()
	mac := newFixture(t, widgets.WindowFrame{Custom: true, MacOS: true, Title: title})
	if mac.has("Minimize") {
		t.Fatal("macOS keeps its native controls")
	}
	mac.tester.Close()
	system := newFixture(t, widgets.WindowFrame{Title: title})
	if system.has(title()) {
		t.Fatal("system title rendered twice")
	}
}

func TestNavigationUsesKeyboardAndKeepsDraft(t *testing.T) {
	f := newFixture(t)
	f.draft().CommonConfig.LogDisabled = true
	f.view.syncDirty()
	f.settle()
	keytest.TabTo(t, f.tester, locales.SettingsTabProxy())
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if f.view.tab.Peek() != tabProxy || !f.draft().CommonConfig.LogDisabled || !f.view.Dirty() {
		t.Fatal("keyboard navigation lost the settings draft")
	}
	f.tester.Key(ui.Shift, ui.KeyTab)
	if !f.tester.Focused(locales.SettingsTabGeneral()) {
		t.Fatal("Shift+Tab did not return to General")
	}
	f.tester.Key(0, ui.KeySpace)
	f.settle()
	if f.view.tab.Peek() != tabGeneral || !f.draft().CommonConfig.LogDisabled {
		t.Fatal("Space did not return to General with its draft")
	}
}

func (f *fixture) lastPicker() FilePicker {
	f.t.Helper()
	if len(f.pickers) == 0 {
		f.t.Fatal("no file dialog opened")
	}
	return f.pickers[len(f.pickers)-1]
}

func TestFilePickersCarryMessagesAndFilters(t *testing.T) {
	f := newFixture(t)
	// Tall enough for the whole Proxy page.
	f.tester.Resize(1300, 4000)
	f.open(locales.SettingsTabProxy())
	proxy := f.draft().ProxyConfig
	proxy.UseBuiltinCA = false
	f.view.syncDirty()
	proxy.RootCAPaths = []string{"/ca/one.pem"}
	f.view.syncDirty()
	f.view.proxy.rootsOpen.Set(true)
	f.settle()
	f.click(locales.SettingsAddClientCert())
	certificates, keys := locales.SettingsCertificateFileFilter(), locales.SettingsPrivateKeyFileFilter()
	cases := []struct {
		click           string
		title, message  string
		filter          string
		patternsPresent bool
	}{
		{locales.SettingsSelectCaCertFile(), locales.SettingsSelectCaCertFile(), locales.SettingsSelectCaCertFileMessage(), certificates, true},
		{locales.SettingsSelectCaKeyFile(), locales.SettingsSelectCaKeyFile(), locales.SettingsSelectCaKeyFileMessage(), keys, true},
		{locales.SettingsSelectRootCaFile(), locales.SettingsSelectRootCaFile(), locales.SettingsSelectRootCaFileMessage(), certificates, true},
		{locales.SettingsSelectClientCertFile(), locales.SettingsSelectClientCertFile(), locales.SettingsSelectClientCertFileMessage(), certificates, true},
		{locales.SettingsSelectClientKeyFile(), locales.SettingsSelectClientKeyFile(), locales.SettingsSelectClientKeyFileMessage(), keys, true},
	}
	for _, test := range cases {
		f.click(test.click)
		got := f.lastPicker()
		if got.Title != test.title || got.Message != test.message || got.FilterName != test.filter || (len(got.Patterns) > 0) != test.patternsPresent {
			t.Fatalf("%s: %+v", test.click, got)
		}
	}
	f.view.pickRoots(proxy)
	f.settle()
	if got := f.lastPicker(); got.Title != locales.SettingsSelectRootCaFiles() || got.Message != locales.SettingsSelectRootCaFilesMessage() || got.FilterName != certificates {
		t.Fatalf("root CA files: %+v", got)
	}
	f.open(locales.SettingsTabPythonPlugins())
	f.click(locales.SettingsPythonInterpreterBrowse())
	if got := f.lastPicker(); got.Title != locales.SettingsPythonInterpreterPickerTitle() || got.Message != locales.SettingsPythonInterpreterPickerMessage() || len(got.Patterns) != 0 {
		t.Fatalf("interpreter: %+v", got)
	}
}

func TestStorageExportSwitchEditsDraftAndResets(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabStorage())
	label := locales.SettingsRedactHarLabel()
	if !f.has(locales.SettingsSectionExport()) {
		t.Fatalf("no export section in %v", f.tester.Texts())
	}
	control, ok := f.tester.AccessByRole(ui.RoleSwitch, label)
	if !ok || control.Checked {
		t.Fatalf("switch = %+v, %t", control, ok)
	}
	f.tester.ClickAt(ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2})
	f.settle()
	if control, _ := f.tester.AccessByRole(ui.RoleSwitch, label); !control.Checked || !f.draft().ExportConfig.RedactHAR {
		t.Fatal("the switch did not edit the draft")
	}
	if !f.view.Dirty() || !slices.Contains(f.data.Settings.DirtySections(), store.SectionExport) || f.data.Settings.RedactHARExports() {
		t.Fatalf("dirty = %v, redact = %t", f.data.Settings.DirtySections(), f.data.Settings.RedactHARExports())
	}
	f.click(locales.SettingsSave())
	stored, err := f.service.Snapshot()
	if err != nil || !stored.ExportConfig.RedactHAR || !f.data.Settings.RedactHARExports() || f.view.Dirty() {
		t.Fatalf("saved = %+v, %v", stored.ExportConfig, err)
	}

	f.click(locales.SettingsReset())
	if control, _ := f.tester.AccessByRole(ui.RoleSwitch, label); control.Checked || f.draft().ExportConfig.RedactHAR || !f.view.Dirty() {
		t.Fatal("restoring defaults did not turn the switch off")
	}
	f.click(locales.SettingsSave())
	stored, err = f.service.Snapshot()
	if err != nil || stored.ExportConfig.RedactHAR || f.data.Settings.RedactHARExports() {
		t.Fatalf("saved after reset = %+v, %v", stored.ExportConfig, err)
	}
}

func TestInterpreterPickerDoesNotReplaceNewTypingAndUndoReturnsToSavedValue(t *testing.T) {
	f := newFixture(t)
	f.open(locales.SettingsTabPythonPlugins())
	config := f.draft().PythonPluginConfig
	original := config.InterpreterPath
	wait := make(chan struct{})
	release := sync.OnceFunc(func() { close(wait) })
	t.Cleanup(release)
	f.view.Host.PickFile = func(FilePicker) (string, error) { <-wait; return "obsolete.exe", nil }
	f.view.browsePython(config)
	input, ok := f.tester.AccessByRole(ui.RoleTextField, locales.SettingsPythonInterpreterLabel())
	if !ok {
		t.Fatal("interpreter input missing")
	}
	f.tester.ClickAt(input.Bounds.Center())
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("new.exe")
	release()
	f.settle()
	if config.InterpreterPath != "new.exe" || !f.view.Dirty() {
		t.Fatal("picker overwrote newer typing", config.InterpreterPath)
	}
	f.tester.Key(ui.Cmd, ui.KeyZ)
	f.settle()
	if config.InterpreterPath != original || f.view.Dirty() {
		t.Fatal("undo left an unsaved draft", config.InterpreterPath)
	}
}

func TestClosingDuringCertificateReadDiscardsItsCompletion(t *testing.T) {
	f := newFixture(t)
	wait := make(chan struct{})
	release := sync.OnceFunc(func() { close(wait) })
	t.Cleanup(release)
	f.view.Host.CAInfo = func() (*settingservice.CACertificateInfo, error) { <-wait; return nil, errors.New("late failure") }
	f.view.selectTab(tabProxy)
	f.tester.Frame()
	if !f.view.CloseRequested() {
		t.Fatal("clean window blocked")
	}
	f.view.Begin()
	release()
	f.settle()
	if f.has(locales.SettingsErrorLoadCaInfo()) || f.view.Dirty() {
		t.Fatal("closed settings reported a late result")
	}
}

func TestDeniedTrustInstallationLeavesSavedCAAndTrustUnchanged(t *testing.T) {
	f := newFixture(t)
	f.trustErr = errors.New("permission denied")
	f.open(locales.SettingsTabProxy())
	f.click(locales.SettingsCaTrustInstall())
	if !f.called("install:ab:cd") || f.trust.Installed || f.view.Dirty() || !f.has(locales.SettingsCaTrustInstallFailed("permission denied")) {
		t.Fatal("denied installation was not reported", f.tester.Texts())
	}
}

func TestShortcutRemainsLocalUntilSaveUpdatesAnAlreadyMountedWindow(t *testing.T) {
	f := newFixture(t)
	other := shortcuts.NewDispatcher(f.data.Settings.Shortcuts)
	hint := func() string { return strings.Join(other.Hint(shortcuts.AppSave), "+") }
	before := hint()
	mounts := 0
	peer := rendertest.New(t, func() {
		mounts++
		ui.Text(hint)
	}, 320, 120)
	peer.Frame()
	f.open(locales.SettingsTabShortcuts())
	f.click(locales.ShortcutsRecordFor(locales.ShortcutsCommandsAppSave()))
	holdKey(f, ui.Ctrl, ui.KeyK)
	peer.Frame()
	if !peer.HasText(before) {
		t.Fatal("unsaved key changed another window")
	}
	f.click(locales.SettingsSave())
	peer.Frame()
	if mounts != 1 || hint() == before || !peer.HasText(hint()) {
		t.Fatal("saved key did not update mounted hint", peer.Texts())
	}
}

func TestDiscardRestoresThemeInAnotherMountedWindow(t *testing.T) {
	f := newFixture(t)
	mounts := 0
	current := func() string { return f.data.Settings.Theme().PrimaryColor }
	saved := current()
	peer := rendertest.New(t, func() { mounts++; ui.Text(current) }, 320, 100)
	peer.Frame()
	f.draft().CommonConfig.ThemePrimaryColor = "emerald"
	f.view.syncDirty()
	peer.Frame()
	if !peer.HasText("emerald") {
		t.Fatal("peer did not preview draft")
	}
	if f.view.CloseRequested() {
		t.Fatal("closing lost an unsaved draft")
	}
	f.confirm.Accept()
	f.settle()
	peer.Frame()
	if mounts != 1 || !peer.HasText(saved) {
		t.Fatal("discard did not restore the saved appearance", peer.Texts())
	}
}
