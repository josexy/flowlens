package store

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/pkg/database"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	shortcutservice "github.com/josexy/flowlens/internal/services/shortcut_service"
)

type harness struct {
	store   *SettingsStore
	service *settingservice.SettingService
	window  *runtimetest.Window
	rt      Runtime
}

func (h *harness) settle() {
	h.rt.Jobs.Wait()
	h.window.Drain()
}

type fakeShortcuts struct {
	applied bool
	err     error
	calls   int
}

func (f *fakeShortcuts) ApplyShortcutConfig(config *settingservice.ShortcutConfig) (*shortcutservice.ShortcutApplyResult, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return &shortcutservice.ShortcutApplyResult{Applied: f.applied, Config: &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{}}}, nil
}

func (f *fakeShortcuts) GetShortcutRuntimeState() shortcutservice.ShortcutRuntimeState {
	return shortcutservice.ShortcutRuntimeState{}
}

type fakeProxy struct{ calls int }

func (f *fakeProxy) ApplyCurrentProxyConfig() (proxyservice.ProxyConfigApplyResult, error) {
	f.calls++
	return proxyservice.ProxyConfigApplyResult{Applied: true}, nil
}

func newHarness(t *testing.T, shortcuts ShortcutApplier, proxy ProxyConfigApplier) *harness {
	t.Helper()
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
	rt := NewRuntime()
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	store := NewSettingsStore(rt, SettingsDependencies{Backend: service, Shortcuts: shortcuts, Proxy: proxy})
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	return &harness{store: store, service: service, window: window, rt: rt}
}

func TestDraftIsIndependentOfCurrent(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	h.store.Draft.ProxyConfig.Port = 1
	if h.store.Current.ProxyConfig.Port == 1 {
		t.Fatal("editing the draft changed the saved settings")
	}
}

func TestUpdateSettingsSavePreservesTimestampAndAppliesConfiguration(t *testing.T) {
	h := newHarness(t, nil, nil)
	var applied []settingservice.UpdateConfig
	h.store.deps.Update = func(config settingservice.UpdateConfig) { applied = append(applied, config) }
	h.store.BeginEdit()
	h.store.Draft.UpdateConfig.AutoCheckEnabled = true
	h.store.Draft.UpdateConfig.CheckInterval = settingservice.UpdateCheckIntervalWeekly
	h.store.SyncDirty()
	if !slices.Equal(h.store.DirtySections(), []SettingsSection{SectionUpdate}) {
		t.Fatalf("dirty=%v", h.store.DirtySections())
	}
	if err := h.service.SaveUpdateLastCheckedAt(123); err != nil {
		t.Fatal(err)
	}
	var saveErr error
	if !h.store.Save(func(_ SaveResult, err error) { saveErr = err }) {
		t.Fatal("save refused")
	}
	h.settle()
	if saveErr != nil {
		t.Fatal(saveErr)
	}
	want := settingservice.UpdateConfig{AutoCheckEnabled: true, CheckInterval: settingservice.UpdateCheckIntervalWeekly, LastCheckedAt: 123}
	if len(applied) != 1 || applied[0] != want || *h.store.Current.UpdateConfig != want || h.store.Dirty() {
		t.Fatalf("saved=%+v applied=%+v", h.store.Current.UpdateConfig, applied)
	}
	h.store.Draft.CommonConfig.AppFontSize++
	h.store.SyncDirty()
	h.store.Save(nil)
	h.settle()
	if len(applied) != 1 {
		t.Fatal("unrelated save reapplied update schedule")
	}
	h.store.ResetDraftToDefaults(nil)
	if got := *h.store.Draft.UpdateConfig; got.AutoCheckEnabled || got.CheckInterval != settingservice.UpdateCheckIntervalDaily || got.LastCheckedAt != 123 {
		t.Fatalf("reset=%+v", got)
	}
}

func TestUpdateSettingsMergeAndNormalization(t *testing.T) {
	draft, latest := &settingservice.Settings{}, &settingservice.Settings{}
	NormalizeSettings(draft)
	NormalizeSettings(latest)
	draft.UpdateConfig.AutoCheckEnabled = true
	draft.UpdateConfig.CheckInterval = settingservice.UpdateCheckInterval6Hours
	draft.UpdateConfig.LastCheckedAt = 1
	latest.UpdateConfig.LastCheckedAt = 2
	merged := MergeSettingsForSave(draft, latest, []SettingsSection{SectionUpdate})
	if !merged.UpdateConfig.AutoCheckEnabled || merged.UpdateConfig.CheckInterval != settingservice.UpdateCheckInterval6Hours || merged.UpdateConfig.LastCheckedAt != 2 {
		t.Fatalf("merge=%+v", merged.UpdateConfig)
	}
	merged.UpdateConfig.LastCheckedAt = 3
	if latest.UpdateConfig.LastCheckedAt != 2 || draft.UpdateConfig.LastCheckedAt != 1 {
		t.Fatal("merge aliases input")
	}
	draft.UpdateConfig.CheckInterval = "invalid"
	NormalizeSettings(draft)
	if draft.UpdateConfig.CheckInterval != settingservice.UpdateCheckIntervalDaily {
		t.Fatal("invalid interval survived")
	}
}

func TestFailedUpdateSettingsSaveDoesNotApplySchedule(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.deps.Backend = failingSettingsBackend{SettingsBackend: h.service}
	h.store.deps.Update = func(settingservice.UpdateConfig) { t.Error("failed save applied schedule") }
	h.store.BeginEdit()
	h.store.Draft.UpdateConfig.AutoCheckEnabled = true
	h.store.SyncDirty()
	var saveErr error
	h.store.Save(func(_ SaveResult, err error) { saveErr = err })
	h.settle()
	if saveErr == nil || !h.store.Dirty() {
		t.Fatal("save failure lost dirty state")
	}
}

type failingSettingsBackend struct{ SettingsBackend }

func (failingSettingsBackend) Save() error { return errors.New("test save failure") }

func TestNewerPreferencesSurviveASettingsSave(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()

	// Other surfaces write narrow preferences after the Settings window opened.
	if err := h.service.SaveTrafficDetailConfig(&settingservice.TrafficDetailConfig{Layout: settingservice.TrafficDetailLayoutHorizontal}); err != nil {
		t.Fatal(err)
	}
	python := settingservice.PythonPluginConfig{Enabled: true, InterpreterPath: "/usr/bin/python3", HookTimeoutMs: 1234}
	if err := h.service.SavePythonPluginConfig(&python); err != nil {
		t.Fatal(err)
	}
	shortcuts := &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{
		"app.save": {Binding: nil, Scope: settingservice.ShortcutScopeApplication},
	}}
	if err := h.service.SaveShortcutConfig(shortcuts); err != nil {
		t.Fatal(err)
	}

	h.store.Draft.CommonConfig.AppFontSize = 18
	h.store.Draft.CommonConfig.DisableAnimations = true
	h.store.MarkDirty(SectionCommon)
	var saveErr error
	if !h.store.Save(func(_ SaveResult, err error) { saveErr = err }) {
		t.Fatal("Save refused")
	}
	h.settle()
	if saveErr != nil {
		t.Fatal(saveErr)
	}

	got, err := h.service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if got.CommonConfig.AppFontSize != 18 {
		t.Fatalf("saved font size = %d", got.CommonConfig.AppFontSize)
	}
	if !got.CommonConfig.DisableAnimations {
		t.Fatal("animation preference was not saved with the common section")
	}
	if got.TrafficDetailConfig.Layout != settingservice.TrafficDetailLayoutHorizontal {
		t.Fatalf("detail layout = %q", got.TrafficDetailConfig.Layout)
	}
	if got.PythonPluginConfig.InterpreterPath != "/usr/bin/python3" || got.PythonPluginConfig.HookTimeoutMs != 1234 {
		t.Fatalf("python = %+v", got.PythonPluginConfig)
	}
	if _, ok := got.Shortcuts.Overrides["app.save"]; !ok {
		t.Fatalf("shortcuts = %+v", got.Shortcuts)
	}
	if h.store.Current.TrafficDetailConfig.Layout != settingservice.TrafficDetailLayoutHorizontal {
		t.Fatal("the window's saved state lost the newer layout")
	}
}

func TestSavingCommonKeepsLatestModeAndLanguageButTakesColors(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	if err := h.service.SetThemeMode("dark"); err != nil {
		t.Fatal(err)
	}
	if err := h.service.SetLanguage("en"); err != nil {
		t.Fatal(err)
	}
	h.store.Draft.CommonConfig.ThemePrimaryColor = "rose"
	h.store.Draft.CommonConfig.ThemeNeutralColor = "zinc"
	h.store.MarkDirty(SectionCommon)
	h.store.Save(nil)
	h.settle()
	got, _ := h.service.Snapshot()
	common := got.CommonConfig
	if common.ThemeMode != "dark" || common.Language != "en" || common.ThemePrimaryColor != "rose" || common.ThemeNeutralColor != "zinc" {
		t.Fatalf("common = %+v", common)
	}
}

func TestOnlyDirtySectionsAreWritten(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	h.store.Draft.ProxyConfig.Port = 9000
	h.store.Draft.CommonConfig.AppFontSize = 20
	h.store.MarkDirty(SectionCommon)
	h.store.Save(nil)
	h.settle()
	got, _ := h.service.Snapshot()
	if got.ProxyConfig.Port == 9000 || got.CommonConfig.AppFontSize != 20 {
		t.Fatalf("port %d, font %d", got.ProxyConfig.Port, got.CommonConfig.AppFontSize)
	}
}

func TestWindowSectionKeepsCurrentGeometry(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	if err := h.service.UpdateWindowConfig(&settingservice.WindowConfig{Width: 1500, Height: 900}); err != nil {
		t.Fatal(err)
	}
	h.store.Draft.WindowConfig.Width = 1
	h.store.Draft.WindowConfig.FrameMode = settingservice.WindowFrameModeSystem
	h.store.Draft.WindowConfig.MainWindowCloseBehavior = settingservice.MainWindowCloseBehaviorQuit
	h.store.MarkDirty(SectionWindow)
	h.store.Save(nil)
	h.settle()
	got, _ := h.service.Snapshot()
	if got.WindowConfig.Width != 1500 || got.WindowConfig.FrameMode != settingservice.WindowFrameModeSystem || got.WindowConfig.MainWindowCloseBehavior != settingservice.MainWindowCloseBehaviorQuit {
		t.Fatalf("window = %+v", got.WindowConfig)
	}
}

func TestDuplicateSavesAreIgnoredWhileBusy(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	h.store.MarkDirty(SectionCommon)
	count := 0
	if !h.store.Save(func(SaveResult, error) { count++ }) {
		t.Fatal("first Save refused")
	}
	if h.store.Save(func(SaveResult, error) { count++ }) {
		t.Fatal("second Save accepted")
	}
	if !h.store.Saving {
		t.Fatal("store not busy during save")
	}
	h.settle()
	if h.store.Saving || count != 1 || h.store.Dirty() {
		t.Fatalf("saving=%v count=%d dirty=%v", h.store.Saving, count, h.store.Dirty())
	}
}

func TestPreviewAppliesEverywhereAndDiscardRestoresSavedPalette(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	h.store.Draft.CommonConfig.ThemePrimaryColor = "rose"
	h.store.PreviewDraftAppearance()
	if h.store.Theme().PrimaryColor != "rose" {
		t.Fatalf("preview = %q", h.store.Theme().PrimaryColor)
	}
	if h.window.Invalidated() == 0 {
		t.Fatal("preview did not redraw windows")
	}
	h.store.EndEdit()
	if h.store.Theme().PrimaryColor != "blue" {
		t.Fatalf("after discard = %q", h.store.Theme().PrimaryColor)
	}
}

func TestThemeModeAppliesToNativeWindows(t *testing.T) {
	h := newHarness(t, nil, nil)
	if err := h.service.SetThemeMode(theme.ModeDark); err != nil {
		t.Fatal(err)
	}
	var applied []string
	settings := NewSettingsStore(h.rt, SettingsDependencies{
		Backend:        h.service,
		ApplyThemeMode: func(mode string) { applied = append(applied, mode) },
	})
	if err := settings.Load(); err != nil {
		t.Fatal(err)
	}
	settings.BeginEdit()
	settings.Draft.CommonConfig.ThemePrimaryColor = "rose"
	settings.PreviewDraftAppearance()
	for _, mode := range []string{theme.ModeAuto, theme.ModeLight} {
		if err := settings.SetThemeMode(mode); err != nil {
			t.Fatal(err)
		}
		if resolved := settings.Theme(); resolved.Mode != mode || resolved.PrimaryColor != "rose" {
			t.Fatalf("theme after selecting %q = %q, %q", mode, resolved.Mode, resolved.PrimaryColor)
		}
	}
	settings.EndEdit()
	if want := []string{theme.ModeDark, theme.ModeAuto, theme.ModeLight}; !slices.Equal(applied, want) {
		t.Fatalf("applied native theme modes = %v, want %v", applied, want)
	}
}

func TestAnimationPreviewInvalidatesAllWindowsAndDiscards(t *testing.T) {
	h := newHarness(t, nil, nil)
	settingsWindow, updateWindow := &runtimetest.Window{}, &runtimetest.Window{}
	h.rt.Dispatcher.Register("settings", settingsWindow)
	h.rt.Dispatcher.Register("update", updateWindow)
	h.store.BeginEdit()
	h.store.Draft.CommonConfig.DisableAnimations = true
	h.store.PreviewDraftAppearance()
	if !h.store.Theme().Config.DisableAnimations || h.store.Current.CommonConfig.DisableAnimations {
		t.Fatal("preview must change the theme without changing saved settings")
	}
	for _, window := range []*runtimetest.Window{h.window, settingsWindow, updateWindow} {
		if window.Invalidated() == 0 {
			t.Fatal("preview did not redraw an open window")
		}
	}
	before := updateWindow.Invalidated()
	h.store.EndEdit()
	if h.store.Theme().Config.DisableAnimations || updateWindow.Invalidated() <= before {
		t.Fatal("discard did not restore animations across windows")
	}
}

func TestSaveKeepsPreviewedPaletteAsTheNewBaseline(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	h.store.Draft.CommonConfig.ThemePrimaryColor = "rose"
	h.store.MarkDirty(SectionCommon)
	h.store.PreviewDraftAppearance()
	h.store.Save(nil)
	h.settle()
	h.store.EndEdit()
	if h.store.Theme().PrimaryColor != "rose" {
		t.Fatalf("after save and close = %q", h.store.Theme().PrimaryColor)
	}
}

func TestFontSizesPreviewAndSaveIndependently(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	h.store.Draft.CommonConfig.AppFontSize = 20
	h.store.PreviewDraftAppearance()
	if got := h.store.Theme(); got.AppFontSize != 20 || got.CodeFontSize != 13 {
		t.Fatalf("preview: %d/%d", got.AppFontSize, got.CodeFontSize)
	}
	h.store.EndEdit()
	if got := h.store.Theme(); got.AppFontSize != 16 {
		t.Fatalf("after discard: %d", got.AppFontSize)
	}
}

func TestInvalidFontSizesAreNormalized(t *testing.T) {
	settings := &settingservice.Settings{CommonConfig: &settingservice.CommonConfig{AppFontSize: 99, CodeFontSize: 1}}
	NormalizeSettings(settings)
	if settings.CommonConfig.AppFontSize != 16 || settings.CommonConfig.CodeFontSize != 13 {
		t.Fatalf("common = %+v", settings.CommonConfig)
	}
}

func TestNormalizeFillsMissingSections(t *testing.T) {
	settings := &settingservice.Settings{}
	NormalizeSettings(settings)
	if settings.ProxyConfig.Port != 8080 || !settings.ProxyConfig.UseBuiltinCA || settings.CacheConfig.MaxWsMessages != 1000 ||
		settings.HistoryRetentionConfig.Value != 7 || !settings.ProcessAttributionConfig.Enabled || settings.PythonPluginConfig.HookTimeoutMs != 5000 ||
		settings.ExportConfig == nil || settings.ExportConfig.RedactHAR {
		t.Fatalf("settings = %+v", settings)
	}
}

func TestUpstreamModeIsInferredFromOlderSettings(t *testing.T) {
	for _, test := range []struct {
		config settingservice.ProxyConfig
		want   settingservice.UpstreamProxyMode
	}{
		{settingservice.ProxyConfig{UpstreamProxy: "http://p"}, settingservice.UpstreamProxyModeCustom},
		{settingservice.ProxyConfig{DisableProxy: true}, settingservice.UpstreamProxyModeNone},
		{settingservice.ProxyConfig{}, settingservice.UpstreamProxyModeSystem},
		{settingservice.ProxyConfig{UpstreamMode: settingservice.UpstreamProxyModeNone, UpstreamProxy: "x"}, settingservice.UpstreamProxyModeNone},
	} {
		config := test.config
		if got := resolveUpstreamMode(&config); got != test.want {
			t.Errorf("%+v: got %q, want %q", test.config, got, test.want)
		}
	}
}

func TestFailedShortcutApplyKeepsDraftDirty(t *testing.T) {
	boom := errors.New("registration failed")
	h := newHarness(t, &fakeShortcuts{err: boom}, nil)
	h.store.BeginEdit()
	h.store.Draft.Shortcuts.Overrides["app.save"] = settingservice.ShortcutOverride{Scope: settingservice.ShortcutScopeApplication}
	h.store.MarkDirty(SectionShortcuts)
	var got error
	h.store.Save(func(_ SaveResult, err error) { got = err })
	h.settle()
	if !errors.Is(got, boom) {
		t.Fatalf("error = %v", got)
	}
	if !h.store.Dirty() {
		t.Fatal("failed save cleared the dirty state")
	}
	if _, ok := h.store.Draft.Shortcuts.Overrides["app.save"]; !ok {
		t.Fatal("failed save lost the edit")
	}
	if _, ok := h.store.Current.Shortcuts.Overrides["app.save"]; ok {
		t.Fatal("failed save changed the saved settings")
	}
}

func TestPartiallyAppliedShortcutsStayDirty(t *testing.T) {
	h := newHarness(t, &fakeShortcuts{applied: false}, nil)
	h.store.BeginEdit()
	h.store.MarkDirty(SectionShortcuts)
	var result SaveResult
	h.store.Save(func(r SaveResult, _ error) { result = r })
	h.settle()
	if result.Complete || !h.store.Dirty() {
		t.Fatalf("complete=%v dirty=%v", result.Complete, h.store.Dirty())
	}
}

func TestProxyConfigIsAppliedOnlyWhenProxySectionChanged(t *testing.T) {
	proxy := &fakeProxy{}
	h := newHarness(t, nil, proxy)
	h.store.BeginEdit()
	h.store.MarkDirty(SectionCommon)
	h.store.Save(nil)
	h.settle()
	if proxy.calls != 0 {
		t.Fatalf("applied %d times", proxy.calls)
	}
	h.store.MarkDirty(SectionProxy)
	h.store.Save(nil)
	h.settle()
	if proxy.calls != 1 || h.store.LastProxyApplyResult == nil {
		t.Fatalf("calls=%d result=%v", proxy.calls, h.store.LastProxyApplyResult)
	}
}

func TestThemeModeAndLanguageUpdateCurrentAndDraft(t *testing.T) {
	h := newHarness(t, nil, nil)
	var language string
	h.store.deps.ApplyLocale = func(value string) { language = value }
	h.store.BeginEdit()
	if err := h.store.SetThemeMode("dark"); err != nil {
		t.Fatal(err)
	}
	if err := h.store.SetLanguage("en"); err != nil {
		t.Fatal(err)
	}
	if h.store.Current.CommonConfig.ThemeMode != "dark" || h.store.Draft.CommonConfig.Language != "en" || language != "en" || h.store.Language() != "en" {
		t.Fatalf("current=%+v draft=%+v language=%q", h.store.Current.CommonConfig, h.store.Draft.CommonConfig, language)
	}
	if h.store.Theme().Mode != "dark" {
		t.Fatalf("theme = %q", h.store.Theme().Mode)
	}
	if h.store.SyncDirty(); h.store.Dirty() {
		t.Fatalf("outside changes counted as edits: %v", h.store.DirtySections())
	}
}

func TestOutsideProxyChangesFollowAnUneditedDraft(t *testing.T) {
	h := newHarness(t, nil, &fakeProxy{})
	h.store.BeginEdit()
	for _, mutate := range []func(*settingservice.ProxyConfig){
		func(config *settingservice.ProxyConfig) { config.DNSCacheEnabled = true },
		func(config *settingservice.ProxyConfig) { config.DNSCacheTTLSeconds = 120 },
	} {
		if !h.store.UpdateProxyConfig(mutate, nil) {
			t.Fatal("UpdateProxyConfig refused")
		}
		h.settle()
		if h.store.SyncDirty(); h.store.Dirty() {
			t.Fatalf("outside proxy change counted as an edit: %v", h.store.DirtySections())
		}
	}
	if proxy := h.store.Draft.ProxyConfig; !proxy.DNSCacheEnabled || proxy.DNSCacheTTLSeconds != 120 {
		t.Fatalf("draft proxy = %+v", proxy)
	}

	h.store.Draft.CommonConfig.AppFontSize = 18
	h.store.SyncDirty()
	h.store.Save(nil)
	h.settle()
	if got, _ := h.service.Snapshot(); !got.ProxyConfig.DNSCacheEnabled || got.ProxyConfig.DNSCacheTTLSeconds != 120 || got.CommonConfig.AppFontSize != 18 {
		t.Fatalf("saved proxy = %+v, font = %d", got.ProxyConfig, got.CommonConfig.AppFontSize)
	}
}

func TestOutsideProxyChangesKeepAnEditedDraft(t *testing.T) {
	h := newHarness(t, nil, &fakeProxy{})
	h.store.BeginEdit()
	h.store.Draft.ProxyConfig.Port = 9000
	h.store.UpdateProxyConfig(func(config *settingservice.ProxyConfig) { config.DNSCacheTTLSeconds = 120 }, nil)
	h.settle()
	if h.store.Draft.ProxyConfig.Port != 9000 {
		t.Fatal("outside change replaced the proxy edit")
	}
	if h.store.SyncDirty(); !slices.Equal(h.store.DirtySections(), []SettingsSection{SectionProxy}) {
		t.Fatalf("dirty = %v", h.store.DirtySections())
	}
}

type failingSettingsUpdate struct {
	SettingsBackend
	err error
}

func (f failingSettingsUpdate) UpdatePreservingShortcuts(*settingservice.Settings) error {
	return f.err
}

func TestFailedSaveMovesTheBaselineOfUneditedSections(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	h.store.SetTrafficColumnLayout([]string{"host", "id"}, map[string]float32{"host": 300})
	h.settle()

	backend := h.store.deps.Backend
	h.store.deps.Backend = failingSettingsUpdate{SettingsBackend: backend, err: errors.New("database unavailable")}
	h.store.Draft.CommonConfig.AppFontSize = 18
	h.store.SyncDirty()
	var saveErr error
	h.store.Save(func(_ SaveResult, err error) { saveErr = err })
	h.settle()
	if saveErr == nil {
		t.Fatal("save succeeded")
	}
	if order := h.store.Draft.TrafficTableConfig.ColumnOrder; !slices.Equal(order, []string{"host", "id"}) {
		t.Fatalf("draft column order = %v", order)
	}
	if h.store.SyncDirty(); !slices.Equal(h.store.DirtySections(), []SettingsSection{SectionCommon}) {
		t.Fatalf("dirty = %v", h.store.DirtySections())
	}

	// A newer layout from the main window survives the retry.
	h.store.deps.Backend = backend
	h.store.SetTrafficColumnLayout([]string{"id", "host"}, nil)
	h.settle()
	h.store.Save(nil)
	h.settle()
	got, _ := h.service.Snapshot()
	if !slices.Equal(got.TrafficTableConfig.ColumnOrder, []string{"id", "host"}) || got.CommonConfig.AppFontSize != 18 {
		t.Fatalf("saved column order = %v, font = %d", got.TrafficTableConfig.ColumnOrder, got.CommonConfig.AppFontSize)
	}
}

func TestTrafficDetailLayoutToggleSaves(t *testing.T) {
	h := newHarness(t, nil, nil)
	if h.store.TrafficDetailLayout() != settingservice.TrafficDetailLayoutVertical {
		t.Fatal("default layout")
	}
	h.store.ToggleTrafficDetailLayout(nil)
	h.settle()
	got, _ := h.service.Snapshot()
	if got.TrafficDetailConfig.Layout != settingservice.TrafficDetailLayoutHorizontal || h.store.TrafficDetailLayout() != settingservice.TrafficDetailLayoutHorizontal {
		t.Fatalf("layout = %q", got.TrafficDetailConfig.Layout)
	}
}

func TestLastVisibleColumnCannotBeHidden(t *testing.T) {
	h := newHarness(t, nil, nil)
	for _, key := range logic.TrafficColumnKeys[1:] {
		if !h.store.SetTrafficColumnVisible(key, false, nil) {
			t.Fatalf("hide %q refused", key)
		}
		h.settle()
	}
	if h.store.SetTrafficColumnVisible(logic.TrafficColumnKeys[0], false, nil) {
		t.Fatal("last visible column was hidden")
	}
	h.store.ShowAllTrafficColumns(nil)
	h.settle()
	if hidden := h.store.HiddenTrafficColumns(); len(hidden) != 0 {
		t.Fatalf("hidden = %v", hidden)
	}
	got, _ := h.service.Snapshot()
	if !slices.Equal(got.TrafficTableConfig.HiddenColumns, []string{}) && got.TrafficTableConfig.HiddenColumns != nil {
		t.Fatalf("saved hidden = %v", got.TrafficTableConfig.HiddenColumns)
	}
}

type tableSaveBackend struct {
	SettingsBackend
	writes, fail int
}

func (b *tableSaveBackend) SaveTrafficTableConfig(config *settingservice.TrafficTableConfig) error {
	b.writes++
	if b.writes == b.fail {
		return errors.New("table save failed")
	}
	return b.SettingsBackend.SaveTrafficTableConfig(config)
}

func TestColumnChangesDuringSaveRollBackToLastSuccessfulLayout(t *testing.T) {
	for _, fail := range []int{1, 2} {
		h := newHarness(t, nil, nil)
		s := h.store
		backend := &tableSaveBackend{SettingsBackend: h.service, fail: fail}
		s.deps.Backend = backend
		var results []error
		done := func(err error) { results = append(results, err) }
		s.SetTrafficColumnVisible(logic.ColumnHost, false, done)
		s.SetTrafficColumnLayout([]string{"method", "id"}, map[string]float32{"method": 140})
		s.SetTrafficColumnVisible(logic.ColumnPath, false, done)
		if !slices.Equal(s.HiddenTrafficColumns(), []string{"host", "path"}) || len(s.Current.TrafficTableConfig.HiddenColumns) != 0 {
			t.Fatal("pending settings were not isolated from the saved snapshot")
		}
		h.settle()
		h.settle()
		if backend.writes != 2 || s.SavingTrafficTableConfig || len(results) != 2 || results[fail-1] == nil || results[2-fail] != nil {
			t.Fatalf("failed save %d: writes=%d results=%v", fail, backend.writes, results)
		}
		want, width := []string{"host", "path"}, float32(140)
		if fail == 2 {
			want, width = []string{"host"}, 0
		}
		saved, err := h.service.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		_, widths := s.TrafficColumnLayout()
		if !slices.Equal(s.HiddenTrafficColumns(), want) || widths["method"] != width ||
			!slices.Equal(saved.TrafficTableConfig.HiddenColumns, want) || saved.TrafficTableConfig.ColumnWidths["method"] != width {
			t.Fatalf("failed save %d: displayed=%v, saved=%v", fail, s.trafficTableConfig(), saved.TrafficTableConfig)
		}
	}
}

func TestDetailLayoutTogglesAndReloads(t *testing.T) {
	h := newHarness(t, nil, nil)
	if h.store.TrafficDetailLayout() != settingservice.TrafficDetailLayoutVertical {
		t.Fatal(h.store.TrafficDetailLayout())
	}
	var saved error
	if !h.store.ToggleTrafficDetailLayout(func(err error) { saved = err }) {
		t.Fatal("toggle")
	}
	if h.store.TrafficDetailLayout() != settingservice.TrafficDetailLayoutHorizontal || !h.store.SavingTrafficDetailConfig {
		t.Fatal("optimistic layout")
	}
	if h.store.ToggleTrafficDetailLayout(nil) {
		t.Fatal("overlapping toggle")
	}
	h.settle()
	if saved != nil || h.store.SavingTrafficDetailConfig {
		t.Fatal(saved)
	}
	if err := h.store.Load(); err != nil {
		t.Fatal(err)
	}
	if h.store.TrafficDetailLayout() != settingservice.TrafficDetailLayoutHorizontal {
		t.Fatal("reload")
	}
}

type failingDetailSave struct {
	SettingsBackend
	err error
}

func TestOverviewWritesPreserveLayoutAndDraft(t *testing.T) {
	h := newHarness(t, nil, &fakeProxy{})
	s := h.store
	clock := new(fakeClock)
	s.clock = clock
	s.BeginEdit()
	s.Draft.CommonConfig.AppFontSize = 18
	s.MarkDirty(SectionCommon)
	stale := s.Current.Clone()
	before := s.Current.TrafficDetailConfig
	s.SetTrafficDetailSplit("history:vertical", 68)
	s.ToggleOverview(DistributionPanel)
	s.ToggleOverview(TimelinePanel)
	s.SetOverviewHeight(205)
	s.SetOverviewHeight(240)
	s.SetTrafficDetailSplit(settingservice.TrafficOverviewSplit, 60)
	if s.Current.TrafficDetailConfig.Overview.Distribution || !s.TrafficOverview().Timeline {
		t.Fatal("preview leaked")
	}
	h.settle()
	clock.tick(detailSaveDelay)
	h.settle()
	if !s.ToggleTrafficDetailLayout(nil) {
		t.Fatal("detail toggle blocked")
	}
	h.settle()
	s.acceptPreferences(stale, before)
	if !s.TrafficOverview().Distribution || s.Draft.CommonConfig.AppFontSize != 18 {
		t.Fatal("old completion replaced layout or draft")
	}
	s.Save(nil)
	h.settle()
	s.UpdateProxyConfig(func(cfg *settingservice.ProxyConfig) { cfg.DisableHTTP2 = !cfg.DisableHTTP2 }, nil)
	h.settle()
	check := func() {
		t.Helper()
		if got := s.TrafficOverview(); got != (settingservice.TrafficOverviewConfig{Distribution: true, Timeline: true, Height: 240}) || s.TrafficDetailSplit(settingservice.TrafficOverviewSplit, 0) != 60 || s.TrafficDetailSplit("history:vertical", 0) != 68 || s.TrafficDetailLayout() != settingservice.TrafficDetailLayoutHorizontal {
			t.Fatal(s.layout())
		}
	}
	check()
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestOverviewFailedWriteKeepsLaterEdit(t *testing.T) {
	h := newHarness(t, nil, nil)
	s := h.store
	s.BeginEdit()
	s.Draft.CommonConfig.AppFontSize = 19
	s.MarkDirty(SectionCommon)
	s.clock = new(fakeClock)
	s.deps.Backend = failingDetailSave{SettingsBackend: h.service, err: errors.New("layout write")}
	failed := 0
	s.OnLayoutError = func(error) { failed++ }
	s.ToggleOverview(DistributionPanel)
	s.SetOverviewHeight(240)
	h.settle()
	if got := s.TrafficOverview(); got.Distribution || got.Height != 240 || failed != 1 || s.Current.TrafficDetailConfig.Overview.Height != 200 {
		t.Fatal(got, failed)
	}
	s.deps.Backend = h.service
	s.clock.(*fakeClock).tick(detailSaveDelay)
	h.settle()
	if got := s.Current.TrafficDetailConfig.Overview; got.Distribution || got.Height != 240 || !s.Dirty() || s.Draft.CommonConfig.AppFontSize != 19 {
		t.Fatal(got)
	}
}

func TestOverviewQuitFlushesLatestLayout(t *testing.T) {
	h := newHarness(t, nil, nil)
	defer h.rt.Close()
	s := h.store
	clock := new(fakeClock)
	s.clock = clock
	if s.WaitForLayoutSave(nil) {
		t.Fatal("idle layout blocked quit")
	}
	s.ToggleOverview(TimelinePanel)
	s.SetOverviewHeight(260)
	s.SetTrafficDetailSplit(settingservice.TrafficOverviewSplit, 61)
	calls := 0
	if !s.WaitForLayoutSave(func() { calls++ }) || !s.WaitForLayoutSave(func() { t.Fatal("duplicate quit resumed") }) {
		t.Fatal("quit did not wait for pending layout")
	}
	if s.stopDetailSave != nil || calls != 0 {
		t.Fatal("pending debounce or synchronous resume")
	}
	h.settle()
	h.settle()
	if calls != 1 || s.WaitForLayoutSave(nil) {
		t.Fatal("quit did not resume exactly once")
	}
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	if !s.TrafficOverview().Timeline || s.TrafficOverview().Height != 260 || s.TrafficDetailSplit(settingservice.TrafficOverviewSplit, 0) != 61 {
		t.Fatal("lost in-flight or debounced change")
	}
	// A divider edit alone also starts its write immediately on quit.
	s.SetOverviewHeight(270)
	if !s.WaitForLayoutSave(func() { calls++ }) {
		t.Fatal("skipped pending debounce")
	}
	h.settle()
	clock.tick(detailSaveDelay)
	if calls != 2 || s.SavingTrafficDetailConfig || s.Current.TrafficDetailConfig.Overview.Height != 270 {
		t.Fatal("stale timer or missing last edit")
	}
}

func (f failingDetailSave) SaveTrafficDetailConfig(*settingservice.TrafficDetailConfig) error {
	return f.err
}

func TestFailedDetailLayoutSaveRestoresAndKeepsDraft(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.deps.Backend = failingDetailSave{SettingsBackend: h.service, err: errors.New("database unavailable")}
	h.store.BeginEdit()
	h.store.Draft.CommonConfig.LogLevel = "debug"
	h.store.MarkDirty(SectionCommon)
	var saved error
	h.store.ToggleTrafficDetailLayout(func(err error) { saved = err })
	h.settle()
	if saved == nil || h.store.TrafficDetailLayout() != settingservice.TrafficDetailLayoutVertical || !h.store.Dirty() || h.store.Draft.CommonConfig.LogLevel != "debug" {
		t.Fatalf("%v %s %v", saved, h.store.TrafficDetailLayout(), h.store.Dirty())
	}
}

func TestInvalidDetailLayoutUsesVertical(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.Current.TrafficDetailConfig = &settingservice.TrafficDetailConfig{Layout: "diagonal"}
	if h.store.TrafficDetailLayout() != settingservice.TrafficDetailLayoutVertical {
		t.Fatal(h.store.TrafficDetailLayout())
	}
	h.store.Current.TrafficDetailConfig = nil
	if h.store.TrafficDetailLayout() != settingservice.TrafficDetailLayoutVertical {
		t.Fatal("missing")
	}
}

func TestDetailSplitsSurviveLayoutToggle(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.SetTrafficDetailSplit("requestResponse:vertical", 62)
	h.store.ToggleTrafficDetailLayout(nil)
	h.settle()
	if got := h.store.TrafficDetailSplit("requestResponse:vertical", 0); got != 62 {
		t.Fatal(got)
	}
	snapshot, err := h.service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.TrafficDetailConfig.Splits["requestResponse:vertical"] != 62 {
		t.Fatalf("%+v", snapshot.TrafficDetailConfig)
	}
}

// echoShortcuts applies every candidate as it is.
type echoShortcuts struct {
	applied *settingservice.ShortcutConfig
}

func (e *echoShortcuts) ApplyShortcutConfig(config *settingservice.ShortcutConfig) (*shortcutservice.ShortcutApplyResult, error) {
	e.applied = config
	return &shortcutservice.ShortcutApplyResult{Applied: true, Config: config}, nil
}

func (e *echoShortcuts) GetShortcutRuntimeState() shortcutservice.ShortcutRuntimeState {
	return shortcutservice.ShortcutRuntimeState{}
}

func TestDisabledShortcutRoundTripsThroughASave(t *testing.T) {
	shortcuts := &echoShortcuts{}
	h := newHarness(t, shortcuts, nil)
	h.store.BeginEdit()
	h.store.Draft.Shortcuts = &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{
		"app.save": {Binding: nil, Scope: settingservice.ShortcutScopeApplication},
	}}
	h.store.MarkDirty(SectionShortcuts)
	var saveErr error
	if !h.store.Save(func(_ SaveResult, err error) { saveErr = err }) {
		t.Fatal("Save refused")
	}
	h.settle()
	if saveErr != nil {
		t.Fatal(saveErr)
	}
	for name, config := range map[string]*settingservice.ShortcutConfig{"applied": shortcuts.applied, "current": h.store.Current.Shortcuts} {
		override, ok := config.Overrides["app.save"]
		if !ok || override.Binding != nil {
			t.Fatalf("%s override = %+v, %t, want the disabled shortcut", name, override, ok)
		}
	}
	if h.store.Current.Shortcuts == h.store.Draft.Shortcuts {
		t.Fatal("the saved shortcuts share storage with the draft")
	}
}

func TestExportSectionTracksDirtyStateAndSaves(t *testing.T) {
	h := newHarness(t, nil, nil)
	if h.store.RedactHARExports() {
		t.Fatal("HAR redaction is on by default")
	}
	h.store.BeginEdit()
	h.store.Draft.ExportConfig.RedactHAR = true
	h.store.SyncDirty()
	if !slices.Equal(h.store.DirtySections(), []SettingsSection{SectionExport}) {
		t.Fatalf("dirty=%v", h.store.DirtySections())
	}
	h.store.Draft.ExportConfig.RedactHAR = false
	h.store.SyncDirty()
	if h.store.Dirty() {
		t.Fatalf("turning the switch back left dirty=%v", h.store.DirtySections())
	}
	h.store.Draft.ExportConfig.RedactHAR = true
	h.store.SyncDirty()
	var saveErr error
	if !h.store.Save(func(_ SaveResult, err error) { saveErr = err }) {
		t.Fatal("save refused")
	}
	h.settle()
	if saveErr != nil {
		t.Fatal(saveErr)
	}
	if !h.store.RedactHARExports() || h.store.Dirty() {
		t.Fatalf("after save: redact=%v dirty=%v", h.store.RedactHARExports(), h.store.DirtySections())
	}
	got, _ := h.service.Snapshot()
	if !got.ExportConfig.RedactHAR {
		t.Fatal("the backend did not receive the export section")
	}
}

func TestDraftExportChangeDoesNotAffectExports(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	h.store.Draft.ExportConfig.RedactHAR = true
	h.store.SyncDirty()
	if h.store.RedactHARExports() {
		t.Fatal("an unsaved draft change turned redaction on")
	}
	if !h.store.Dirty() {
		t.Fatal("the unsaved change is not reported")
	}
	h.store.EndEdit()
	if h.store.RedactHARExports() {
		t.Fatal("a discarded draft turned redaction on")
	}
}

func TestExportSectionMergeKeepsOutsideUpdates(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()

	// The cache section changes outside the Settings window after it opened.
	latest, _ := h.service.Snapshot()
	latest.CacheConfig.MaxWsMessages = 4321
	if err := h.service.UpdatePreservingShortcuts(latest); err != nil {
		t.Fatal(err)
	}
	if err := h.service.Save(); err != nil {
		t.Fatal(err)
	}

	h.store.Draft.ExportConfig.RedactHAR = true
	h.store.SyncDirty()
	h.store.Save(nil)
	h.settle()
	got, _ := h.service.Snapshot()
	if !got.ExportConfig.RedactHAR || got.CacheConfig.MaxWsMessages != 4321 {
		t.Fatalf("export=%+v cache=%+v", got.ExportConfig, got.CacheConfig)
	}

	// Saving another section keeps an export value saved elsewhere.
	draft, latest := &settingservice.Settings{}, &settingservice.Settings{ExportConfig: &settingservice.ExportConfig{RedactHAR: true}}
	merged := MergeSettingsForSave(draft, latest, []SettingsSection{SectionCommon})
	if !merged.ExportConfig.RedactHAR {
		t.Fatal("a save of another section dropped the export value")
	}
	merged = MergeSettingsForSave(draft, latest, []SettingsSection{SectionExport})
	if merged.ExportConfig.RedactHAR {
		t.Fatal("the dirty export section did not take the draft value")
	}
	merged.ExportConfig.RedactHAR = true
	if draft.ExportConfig.RedactHAR {
		t.Fatal("merge aliases the draft")
	}
}

func TestResetDraftTurnsHARRedactionOff(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.store.BeginEdit()
	h.store.Draft.ExportConfig.RedactHAR = true
	h.store.SyncDirty()
	h.store.Save(nil)
	h.settle()

	h.store.ResetDraftToDefaults(nil)
	if h.store.Draft.ExportConfig.RedactHAR || !slices.Contains(h.store.DirtySections(), SectionExport) {
		t.Fatalf("reset: export=%+v dirty=%v", h.store.Draft.ExportConfig, h.store.DirtySections())
	}
	if !h.store.RedactHARExports() {
		t.Fatal("an unsaved reset changed the saved value")
	}
	// The Settings window resynchronizes dirty sections after each change.
	h.store.SyncDirty()
	var saveErr error
	h.store.Save(func(_ SaveResult, err error) { saveErr = err })
	h.settle()
	if saveErr != nil {
		t.Fatal(saveErr)
	}
	if h.store.RedactHARExports() {
		t.Fatal("saving the reset left redaction on")
	}
	got, _ := h.service.Snapshot()
	if got.ExportConfig.RedactHAR {
		t.Fatal("the reset was not persisted")
	}
}
