package networkconditions

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/database"
	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type fixture struct {
	*View
	tt     *ui.Tester
	t      *testing.T
	settle func()
	mode   *ui.Signal[string]
	db     *sql.DB
}

func setup(t *testing.T) *fixture {
	return setupWithMotion(t, false)
}

func setupWithMotion(t *testing.T, animate bool) *fixture {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "ui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	svc := conditions.New(db)
	svc.ServiceStartup(t.Context())
	t.Cleanup(func() { svc.ServiceShutdown() })
	rt := store.NewRuntime()
	t.Cleanup(rt.Close)
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	data := store.NewConditionStore(rt, svc, &svc.Changed)
	t.Cleanup(data.Cleanup)
	data.Initialize()
	rt.Jobs.Wait()
	window.Drain()
	f := &fixture{View: New(data), t: t, mode: ui.NewSignal("light"), db: db}
	t.Cleanup(f.End)
	f.tt = rendertest.New(t, func() {
		f.Build(widgets.WindowFrame{Custom: true, Title: locales.NetworkTitle}, func() nui.AppConfig {
			return theme.Resolve(theme.Appearance{Mode: f.mode.Get(), DisableAnimations: !animate}).Config
		})
	}, 800, 560)
	f.tt.SetLocale("en")
	f.settle = func() {
		for range 3 {
			rt.Jobs.Wait()
			window.Drain()
			f.tt.Frame()
		}
		f.tt.Advance(300 * time.Millisecond)
		f.tt.Frame()
	}
	f.settle()
	return f
}
func (f *fixture) click(label string) {
	f.t.Helper()
	if err := f.tt.Click(label); err != nil {
		f.t.Fatalf("click %s: %v %v", label, err, f.tt.Texts())
	}
	f.settle()
}
func TestDraftAndGuards(t *testing.T) {
	f := setup(t)
	f.click(locales.ToolbarRulesEnable())
	if !f.store.Applied.Enabled {
		t.Fatal("master")
	}
	f.click("4G")
	if !f.Dirty() || f.store.Applied.Global.Preset != "3g" {
		t.Fatal("preview")
	}
	f.click(locales.CommonApply())
	if f.Dirty() || f.store.Applied.Global.Preset != "4g" {
		t.Fatal("apply", f.store.Error)
	}
	f.click(locales.NetworkRules())
	f.click(locales.RewriteRulesNewRule())
	first := f.draft.Peek().selected.Peek()
	if first == nil || first.rule.Enabled || first.rule.Method != "ALL" {
		t.Fatal(first)
	}
	f.click(locales.CommonApply())
	if !f.validating.Peek() || !f.Dirty() {
		t.Fatal("invalid draft applied")
	}
	field, ok := f.tt.AccessByRole(ui.RoleTextField, locales.RewriteRulesUrlPattern())
	if !ok {
		t.Fatal("no URL field", f.tt.Texts())
	}
	f.tt.ClickAt(field.Bounds.Center())
	f.tt.Type("https://example.org/*")
	f.settle()
	if first.rule.URLPattern != "https://example.org/*" {
		t.Fatal(first.rule)
	}
	f.mode.Set("dark")
	f.settle()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	f.tt.SetLocale("zh-Hans")
	f.settle()
	if field, ok = f.tt.AccessByRole(ui.RoleTextField, locales.RewriteRulesUrlPattern()); !ok || !field.Focused {
		t.Fatal("focus lost")
	}
	f.store.Quick("off", nil)
	f.settle()
	if !f.conflict() || f.store.Applied.Enabled || first != f.draft.Peek().selected.Peek() {
		t.Fatal("conflict")
	}
	f.click(locales.RewriteRulesKeepDraft())
	f.click(locales.CommonApply())
	if f.Dirty() || len(f.store.Applied.Rules) != 1 || f.store.Applied.Enabled || f.store.Applied.Global.Preset != "4g" {
		t.Fatal(f.store.Applied, f.store.Error)
	}
	f.click(locales.RewriteRulesNewRule())
	f.click(locales.RewriteRulesMoveUp())
	if f.draft.Peek().rows[0].rule.ID != "" {
		t.Fatal("move up")
	}
	f.click(locales.RewriteRulesDelete())
	f.confirm.Cancel()
	f.settle()
	if len(f.draft.Peek().rows) != 2 {
		t.Fatal("unconfirmed deletion")
	}
	f.click(locales.RewriteRulesRevert())
	if f.Dirty() || len(f.draft.Peek().rows) != 1 {
		t.Fatal("revert")
	}
	f.click(locales.CommonGlobal())
	next := 0
	if !f.Guard(true, func() { next++ }) {
		t.Fatal("unguarded restart")
	}
	f.confirm.Cancel()
	f.settle()
	if next != 0 || !f.Dirty() {
		t.Fatal("cancel")
	}
	f.Guard(false, func() { next++ })
	f.confirm.Accept()
	f.settle()
	if next != 1 || f.Dirty() {
		t.Fatal("apply before close")
	}
	f.click("3G")
	f.db.Close()
	f.Guard(true, func() { next++ })
	f.confirm.Accept()
	f.settle()
	if next != 1 || !f.Dirty() || f.store.Error == "" {
		t.Fatal("failed write lost draft")
	}
}

func TestFailedMasterSwitchDoesNotWriteBack(t *testing.T) {
	f := setup(t)
	// Reject only the requested change. A spurious rollback write would
	// succeed and clear the original error.
	if _, err := f.db.Exec(`CREATE TRIGGER reject_enable BEFORE UPDATE ON network_condition_state
		WHEN NEW.enabled = 1 BEGIN SELECT RAISE(ABORT, 'enable failed'); END`); err != nil {
		t.Fatal(err)
	}
	before := f.store.Applied.Revision
	f.click(locales.ToolbarRulesEnable())
	toggle, ok := f.tt.AccessByRole(ui.RoleSwitch, locales.ToolbarRulesEnable())
	if !ok || toggle.Checked || f.store.Applied.Enabled || f.store.Applied.Revision != before || f.store.Error == "" {
		t.Fatalf("rollback: switch=%+v state=%+v error=%q", toggle, f.store.Applied, f.store.Error)
	}
}

func TestRenderConditionConflictDuringGuard(t *testing.T) {
	f := setup(t)
	f.click("4G")
	next := 0
	proceed := func() { next++ }
	f.Guard(false, proceed)
	f.settle()
	f.store.Quick("3g", nil)
	f.settle()
	for _, update := range []bool{false, true} {
		if update {
			f.mode.Set("dark")
			i18n.SetLocaleFunc(func() string { return "zh-Hans" })
			f.tt.SetLocale("zh-Hans")
			f.Guard(true, proceed)
			f.settle()
		}
		if !f.tt.HasText(locales.NetworkResolveConflict()) {
			t.Fatal("missing conflict guidance", f.tt.Texts())
		}
		for _, button := range f.tt.AccessAll() {
			if button.Role == ui.RoleButton && button.Name == locales.CommonApply() && !button.Disabled {
				t.Fatal("apply still enabled during conflict")
			}
		}
		rendertest.Shoot(t, f.tt, "conditions-conflict-"+f.mode.Peek())
		f.confirm.Accept()
		f.settle()
		if !f.confirm.Open() || !f.Guarding() || !f.Dirty() || next != 0 || f.store.Applied.Global.Preset != "3g" {
			t.Fatal("conflicting draft was accepted")
		}
		f.click(locales.CommonCancel())
	}
	f.click(locales.RewriteRulesKeepDraft())
	f.Guard(false, proceed)
	f.confirm.Accept()
	f.settle()
	if f.Dirty() || next != 1 || f.store.Applied.Global.Preset != "4g" || !f.store.Applied.Enabled {
		t.Fatal("resolved draft did not apply once")
	}
}

func TestRulePatternWhitespace(t *testing.T) {
	f := setup(t)
	f.click(locales.NetworkRules())
	f.click(locales.RewriteRulesNewRule())
	field, ok := f.tt.AccessByRole(ui.RoleTextField, locales.RewriteRulesUrlPattern())
	if !ok {
		t.Fatal("missing URL pattern field")
	}
	f.tt.ClickAt(field.Bounds.Center())
	f.tt.Type("   ")
	f.settle()
	f.click(locales.CommonApply())
	if !f.Dirty() || len(f.store.Applied.Rules) != 0 || !f.tt.HasText(locales.RewriteRulesValidationUrlRequired()) {
		t.Fatal("blank pattern should keep the draft and show the required field error", f.tt.Texts())
	}
	const pattern = "https://example.org/a%20b/*"
	f.tt.ClickAt(field.Bounds.Center())
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type(" " + pattern + " ")
	f.settle()
	f.click(locales.CommonApply())
	if f.Dirty() || len(f.store.Applied.Rules) != 1 || f.store.Applied.Rules[0].URLPattern != pattern {
		t.Fatal("padded pattern was not trimmed on apply", f.store.Applied)
	}
}

func TestFooterWhileEditing(t *testing.T) {
	for _, animate := range []bool{true, false} {
		t.Run(fmt.Sprintf("animations=%t", animate), func(t *testing.T) {
			f := setupWithMotion(t, animate)
			if animate {
				f.mode.Set("dark")
				f.settle()
			}
			revert, apply := locales.RewriteRulesRevert(), locales.CommonApply()
			click := func(label string) {
				t.Helper()
				if err := f.tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			click("4G")
			first := f.tt.Image()
			f.settle()
			enabled := f.tt.Image()
			buttons := map[string]ui.Rect{}
			for _, label := range []string{revert, apply} {
				btn, ok := f.tt.AccessByRole(ui.RoleButton, label)
				if !ok || btn.Disabled {
					t.Fatalf("%s unavailable after editing", label)
				}
				buttons[label] = btn.Bounds
				rendertest.RequireSamePixels(t, enabled, first, btn.Bounds, label)
			}

			check := func(locked, applying bool) {
				t.Helper()
				for range 3 {
					frame := f.tt.Image()
					for label, bounds := range buttons {
						btn, ok := f.tt.AccessByRole(ui.RoleButton, label)
						if !ok || btn.Bounds != bounds || btn.Disabled != locked || btn.Busy != (label == apply && applying) {
							t.Fatalf("unexpected %s state during edit or write: %+v", label, btn)
						}
						if !btn.Busy {
							rendertest.RequireSamePixels(t, enabled, frame, bounds, label)
						}
					}
					f.tt.Frame()
				}
			}
			for _, preset := range []string{"3G", "4G", "3G"} {
				click(preset)
				check(false, false)
			}
			field, ok := f.tt.AccessByRole(ui.RoleTextField, locales.NetworkLatency())
			if !ok {
				t.Fatal("missing latency input")
			}
			f.tt.ClickAt(field.Bounds.Center())
			for _, digit := range []string{"1", "0"} {
				f.tt.Type(digit)
				check(false, false)
			}
			click(locales.ToolbarRulesEnable())
			check(true, false)
			f.settle()
			check(false, false)
			click(apply)
			check(true, true)
			f.settle()
		})
	}
}

func TestRenderNetworkConditions(t *testing.T) {
	f := setup(t)
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		f.tt.SetLocale(lang)
		for _, mode := range []string{"dark", "light"} {
			f.mode.Set(mode)
			for _, width := range []int{720, 800} {
				f.tt.Resize(float32(width), 560)
				f.revert()
				f.settle()
				name := fmt.Sprintf("conditions-%s-%s-%d", lang, mode, width)
				rendertest.Shoot(t, f.tt, name+"-global")
				f.click(locales.NetworkRules())
				f.click(locales.RewriteRulesNewRule())
				f.click(locales.CommonApply())
				rendertest.Shoot(t, f.tt, name+"-invalid")
				f.revert()
				f.settle()
				f.click("4G")
				f.apply(nil)
				f.tt.Frame()
				rendertest.Shoot(t, f.tt, name+"-pending")
				f.settle()
			}
		}
	}
}
