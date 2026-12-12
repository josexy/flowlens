package breakpoint

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	nui "github.com/josexy/nuxt-ui-go/ui"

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

type ruleBackend struct {
	*breakpointservice.BreakpointService
	wait      <-chan struct{}
	deleteErr error
}

func (b *ruleBackend) SaveRule(rule store.BreakpointRule, revision int64) (store.BreakpointState, error) {
	if b.wait != nil {
		<-b.wait
	}
	return b.BreakpointService.SaveRule(rule, revision)
}
func (b *ruleBackend) DeleteRule(id string, revision int64) (store.BreakpointState, error) {
	if b.deleteErr != nil {
		return store.BreakpointState{}, b.deleteErr
	}
	return b.BreakpointService.DeleteRule(id, revision)
}

type fixture struct {
	backend *ruleBackend
	view    *View
	data    *store.Store
	tester  *ui.Tester
	window  *runtimetest.Window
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
	rules := &ruleBackend{BreakpointService: breakpointservice.New(db)}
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
	data := store.New(rt, store.Dependencies{Settings: store.SettingsDependencies{Backend: settings}, Breakpoint: rules, BreakpointChanges: &rules.Events.Changed, BreakpointQueue: rules.Broker, BreakpointPending: &rules.Events.Pending})
	if err := data.Settings.Load(); err != nil {
		t.Fatal(err)
	}
	dispatch := shortcuts.NewDispatcher(func() *settingservice.ShortcutConfig { return nil })
	f := &fixture{data: data, window: window, backend: rules}
	f.view = New(data, ruleview.Host{}, dispatch)
	f.tester = rendertest.New(t, func() {
		palette := theme.Begin(func() nui.AppConfig { return data.Settings.Theme().Config })
		root := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill))
		root.Children(func() {
			ui.Box().Style(s.Width(300), s.Height(s.Fill)).Children(func() { f.view.Sidebar(palette) })
			ui.Box().Style(s.Grow(1), s.Basis(0), s.Height(s.Fill)).Children(func() { f.view.Content(palette) })
		})
		f.view.Overlay(palette)
		dispatch.Install(root)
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
	s.DraftChanged(s.SelectedRule())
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
	s.DraftChanged(s.SelectedRule())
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
			f.data.Breakpoint.DraftChanged(f.data.Breakpoint.SelectedRule())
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
	method, ok := f.tester.AccessByRole(ui.RolePopUpButton, locales.RewriteRulesMethod())
	if !ok {
		t.Fatal("missing method selector")
	}
	f.tester.ClickAt(method.Bounds.Center())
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

func (f *fixture) click(t *testing.T, label string) {
	t.Helper()
	if err := f.tester.Click(label); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
}

func TestEditsSurviveSaveStaleRevisionAndFailedDelete(t *testing.T) {
	f := newFixture(t)
	rules := f.data.Breakpoint
	wait := make(chan struct{})
	release := sync.OnceFunc(func() { close(wait) })
	t.Cleanup(release)
	f.backend.wait = wait
	r := rules.SelectedRule()
	r.Name = "submitted"
	rules.DraftChanged(r)
	f.tester.Frame()
	f.click(t, locales.CommonSave())
	if !rules.Busy() {
		t.Fatal("missing pending save")
	}
	r.Name = "edited while saving"
	r.URLPattern = "*"
	rules.DraftChanged(r)
	f.tester.Frame()
	release()
	f.await(t, func() bool { return !rules.Busy() })
	if d := rules.SelectedDraft(); d.Rule != r || d.Baseline.Name != "submitted" || d.Conflict || !rules.HasDirtyDrafts() || !f.tester.HasText(locales.BreakpointsBroadWarning()) {
		t.Fatalf("save replaced later edits: %+v", d)
	}
	remote := rules.State.Rules[0]
	remote.Name = "remote"
	if _, err := f.backend.SaveRule(remote, rules.State.Revision); err != nil {
		t.Fatal(err)
	}
	// The external event has not yet reached the main thread.
	rules.Save("", func(result store.RuleSaveResult) {
		if result.Saved {
			t.Error("stale write succeeded")
		}
	})
	f.await(t, func() bool { return !rules.Busy() && rules.SelectedDraft().Conflict })
	f.click(t, locales.RewriteRulesKeepDraft())
	f.backend.deleteErr = errors.New("disk full")
	f.click(t, locales.RewriteRulesDelete())
	f.tester.Advance(time.Second)
	f.click(t, locales.CommonDelete())
	f.await(t, func() bool { return !rules.Busy() })
	if !f.tester.HasText("disk full") || rules.SelectedRule().Name != "edited while saving" || !rules.HasDirtyDrafts() {
		t.Fatal("delete failure lost the draft")
	}
	f.backend.deleteErr = nil
	f.click(t, locales.CommonDelete())
	f.await(t, func() bool { return !rules.Busy() && len(rules.State.Rules) == 0 })
}

func TestOrderAndDisableWithWaitingExchange(t *testing.T) {
	f := newFixture(t)
	rules, queue := f.data.Breakpoint, f.data.BreakpointQueue
	queue.Initialize()
	t.Cleanup(queue.Cleanup)
	rules.Create("Second")
	rules.Save("", func(store.RuleSaveResult) {})
	f.await(t, func() bool { return !rules.Busy() && len(rules.State.Rules) == 2 })
	id := rules.SelectedID
	rules.Reorder([]string{id, rules.State.Rules[0].ID}, func(bool) {})
	f.await(t, func() bool { return !rules.Busy() && rules.State.Rules[0].ID == id })
	f.click(t, locales.RewriteRulesEnableRule("Second"))
	f.await(t, func() bool { return !rules.Busy() && rules.State.Rules[0].Enabled })
	f.click(t, locales.BreakpointRulesEnableAll())
	f.await(t, func() bool { return !rules.Busy() && rules.State.Enabled })
	reservation, err := f.backend.Broker.Reserve(t.Context(), breakpointservice.Request)
	if err != nil {
		t.Fatal(err)
	}
	defer reservation.Release()
	resolved := make(chan breakpointservice.Action, 1)
	go func() {
		result, _, _ := reservation.Pause(breakpointservice.Pending{}, nil, nil, nil)
		resolved <- result.Action
	}()
	f.await(t, func() bool { return len(queue.Items) == 1 })
	f.click(t, locales.BreakpointsDisableExecuteAll())
	f.await(t, func() bool { return !rules.Busy() && !rules.State.Enabled && len(queue.Items) == 0 })
	select {
	case action := <-resolved:
		if action != breakpointservice.Execute {
			t.Fatal(action)
		}
	case <-time.After(time.Second):
		t.Fatal("no decision")
	}
}
