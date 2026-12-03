package breakpoint

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/ruleview"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/pkg/database"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
)

type fixture struct {
	view   *View
	data   *store.Store
	tester *ui.Tester
	window *runtimetest.Window
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "ui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	settings := settingservice.New(db)
	if err := settings.Load(); err != nil {
		t.Fatal(err)
	}
	rules := breakpointservice.New(db)
	if err := rules.Load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rules.Shutdown() })
	if _, err := rules.SaveRule(breakpointservice.Rule{Name: "API debugging", Method: "POST", URLPattern: "*://api.example.com/*", BreakRequest: true, BreakResponse: true}, 0); err != nil {
		t.Fatal(err)
	}
	rt := store.NewRuntime()
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	t.Cleanup(rt.Close)
	data := store.New(rt, store.Dependencies{Settings: store.SettingsDependencies{Backend: settings}, Breakpoint: rules, BreakpointChanges: &rules.Events.Changed})
	if err := data.Settings.Load(); err != nil {
		t.Fatal(err)
	}
	dispatch := shortcuts.NewDispatcher(func() *settingservice.ShortcutConfig { return nil })
	f := &fixture{data: data, window: window}
	f.view = New(data, ruleview.Host{}, dispatch)
	f.tester = ui.NewTester(func(c *ui.Context) {
		palette := theme.Begin(c, data.Settings.Theme().Config)
		dispatch.Begin()
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(300).FillHeight().Children(func() { f.view.Sidebar(c, palette) })
			ui.Box(c).Grow(1).Basis(0).FillHeight().Children(func() { f.view.Content(c, palette) })
		})
		f.view.Overlay(c, palette)
		dispatch.Install(c)
	}, 1200, 780)
	f.tester.SetLocale("en")
	t.Cleanup(data.Breakpoint.Cleanup)
	f.await(t, func() bool { return data.Breakpoint.Ready() })
	return f
}
func (f *fixture) await(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ready() {
		f.window.Drain()
		f.tester.Frame()
		if time.Now().After(deadline) {
			t.Fatal("view timed out")
		}
		time.Sleep(time.Millisecond)
	}
	f.window.Drain()
	f.tester.Frame()
}

func TestRuleSaveDeleteAndQuitGuard(t *testing.T) {
	f := newFixture(t)
	s := f.data.Breakpoint
	if err := f.tester.Click(locales.RewriteRulesNewRule()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	s.SelectedRule().Name = "New pause"
	s.SelectedRule().Method = "PUT"
	s.SelectedRule().URLPattern = "*"
	f.tester.Frame()
	if err := f.tester.Click(locales.CommonSave()); err != nil {
		t.Fatal(err)
	}
	f.await(t, func() bool { return !s.Busy() && !s.HasDirtyDrafts() })
	if len(s.State.Rules) != 2 || s.State.Rules[1].Method != "PUT" {
		t.Fatalf("save did not persist method: %+v", s.State.Rules)
	}
	if !f.tester.HasText("PUT") || !f.tester.HasText("POST") {
		t.Fatalf("method badges missing: %v", f.tester.Texts())
	}
	s.SelectedRule().Name = "Unsaved"
	f.tester.Frame()
	var decision ruleview.QuitDecision
	f.view.AskQuit(ruleview.QuitPrompt{Respond: func(d ruleview.QuitDecision) { decision = d }})
	f.tester.Frame()
	if !f.tester.HasText(locales.BreakpointRulesQuitTitle()) {
		t.Fatal("quit prompt missing", f.tester.Texts())
	}
	f.tester.Advance(time.Second)
	if err := f.tester.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if decision != ruleview.DecisionCancel || !s.HasDirtyDrafts() || f.view.QuitPending() {
		t.Fatal("cancel lost draft")
	}
	if err := f.tester.Click(locales.RewriteRulesDelete()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	f.tester.Advance(time.Second)
	if err := f.tester.Click(locales.CommonDelete()); err != nil {
		t.Fatal(err)
	}
	f.await(t, func() bool { return !s.Busy() && len(s.State.Rules) == 1 })
	if s.HasDirtyDrafts() {
		t.Fatal("delete saved or retained dirty draft")
	}
}
func TestRenderBreakpoints(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			f := newFixture(t)
			i18n.SetLocaleFunc(func() string { return lang })
			f.tester.SetLocale(lang)
			f.data.Breakpoint.SelectedRule().URLPattern = "*"
			rendertest.ShootThemes(t, f.tester, "breakpoints-"+lang, func(dark bool) {
				mode := theme.ModeLight
				if dark {
					mode = theme.ModeDark
				}
				if err := f.data.Settings.SetThemeMode(mode); err != nil {
					t.Fatal(err)
				}
				f.tester.Frame()
				f.tester.Frame()
			})
		})
	}
}

func TestMethodSelectAndSearch(t *testing.T) {
	f := newFixture(t)
	s := f.data.Breakpoint
	if s.SelectedRule().Method != "POST" {
		t.Fatalf("initial method = %q, want POST", s.SelectedRule().Method)
	}
	if err := f.tester.Click(locales.RewriteRulesMethod()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if err := f.tester.Click("DELETE"); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if s.SelectedRule().Method != "DELETE" || !s.IsDirty(s.SelectedID) {
		t.Fatalf("method selection did not update dirty draft: %+v", s.SelectedRule())
	}
	if err := f.tester.Click(locales.CommonSave()); err != nil {
		t.Fatal(err)
	}
	f.await(t, func() bool { return !s.Busy() && !s.HasDirtyDrafts() })
	if s.State.Rules[0].Method != "DELETE" {
		t.Fatalf("saved method = %q, want DELETE", s.State.Rules[0].Method)
	}
	if err := f.tester.Click(locales.RewriteRulesSearch()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	f.tester.Type("delete")
	f.tester.Frame()
	if rows := f.view.Rows(); len(rows) != 1 || rows[0].Rule.Method != "DELETE" {
		t.Fatalf("search by method did not match rule: %+v", rows)
	}
}

func TestBroadPatternWarning(t *testing.T) {
	for _, pattern := range []string{"*", "*://*", "*://*/*", "http://*", "https://*", "http://*/*", "https://*/*"} {
		if !broadPattern(pattern) {
			t.Errorf("missing warning: %q", pattern)
		}
	}
	for _, pattern := range []string{"", "   ", "http://", "https://", "https://api.example.com/*", "http://*/users", "*://api.example.com/*", "https://*?a=1"} {
		if broadPattern(pattern) {
			t.Errorf("unexpected warning: %q", pattern)
		}
	}
}
