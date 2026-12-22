package capture

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/keytest"
	"github.com/josexy/flowlens/internal/desktop/internal/menutest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/ruleset"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	rewriteservice "github.com/josexy/flowlens/internal/services/rewrite_service"
	"github.com/josexy/flowlens/locales"
)

type toolbarRuleBackend[R any] struct {
	store.RuleBackend[R]
	mu    sync.Mutex
	calls []string
	err   error
}

func (b *toolbarRuleBackend[R]) record(call string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, call)
	return b.err
}

func (b *toolbarRuleBackend[R]) fail(err error) { b.mu.Lock(); b.err = err; b.mu.Unlock() }
func (b *toolbarRuleBackend[R]) log() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.calls)
}

func (b *toolbarRuleBackend[R]) SetEnabled(enabled bool, rev int64) (ruleset.State[R], error) {
	if err := b.record(fmt.Sprint("master:", enabled)); err != nil {
		return ruleset.State[R]{}, err
	}
	return b.RuleBackend.SetEnabled(enabled, rev)
}

func (b *toolbarRuleBackend[R]) SetRuleEnabled(id string, enabled bool, rev int64) (ruleset.State[R], error) {
	if err := b.record("rule:" + id); err != nil {
		return ruleset.State[R]{}, err
	}
	return b.RuleBackend.SetRuleEnabled(id, enabled, rev)
}

type toolbarBreakpointBackend struct {
	*toolbarRuleBackend[store.BreakpointRule]
	service *breakpointservice.BreakpointService
}

func (b *toolbarBreakpointBackend) DisableAndResolveAll(action breakpointservice.Action, rev int64) (store.BreakpointState, error) {
	if err := b.record("drain:" + string(action)); err != nil {
		return store.BreakpointState{}, err
	}
	return b.service.DisableAndResolveAll(action, rev)
}

type toolbarRuleFixture struct {
	*fixture
	rewrites    *toolbarRuleBackend[store.RewriteRule]
	breakpoints *toolbarBreakpointBackend
}

func newToolbarRuleFixture(t *testing.T, width int, populated bool) *toolbarRuleFixture {
	t.Helper()
	f := newFixtureSized(t, nil, width, 800)
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rewrites, breakpoints := rewriteservice.New(db), breakpointservice.New(db)
	t.Cleanup(func() { _ = rewrites.Shutdown(); _ = breakpoints.Shutdown() })
	if err := rewrites.Load(); err != nil {
		t.Fatal(err)
	}
	if err := breakpoints.Load(); err != nil {
		t.Fatal(err)
	}
	if populated {
		for index, name := range []string{"First rule", "Second rule"} {
			if _, err := rewrites.SaveRule(store.RewriteRule{Name: name, Method: "ALL", URLPattern: "https://example.com/*", Action: rewriteservice.Action{Version: 1, Type: "request", Body: rewriteservice.BodyAction{Mode: "none"}}}, int64(index)); err != nil {
				t.Fatal(err)
			}
			if _, err := breakpoints.SaveRule(store.BreakpointRule{Name: name, Method: "ALL", URLPattern: "https://example.com/*", BreakRequest: true}, int64(index)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := rewrites.SetRuleEnabled(rewrites.Snapshot().State.Rules[0].ID, true, 2); err != nil {
			t.Fatal(err)
		}
		if _, err := breakpoints.SetRuleEnabled(breakpoints.Snapshot().State.Rules[0].ID, true, 2); err != nil {
			t.Fatal(err)
		}
	}
	rb := &toolbarRuleBackend[store.RewriteRule]{RuleBackend: rewrites}
	bb := &toolbarBreakpointBackend{toolbarRuleBackend: &toolbarRuleBackend[store.BreakpointRule]{RuleBackend: breakpoints}, service: breakpoints}
	f.data.Rewrite = store.NewRewriteStore(f.data.Runtime, rb, &rewrites.Events.Changed)
	f.data.Breakpoint = store.NewBreakpointStore(f.data.Runtime, bb, &breakpoints.Events.Changed)
	policies := conditions.New(db)
	policies.ServiceStartup(t.Context())
	f.data.Conditions = store.NewConditionStore(f.data.Runtime, policies, &policies.Changed)
	f.data.Conditions.Initialize()
	t.Cleanup(func() { f.data.Conditions.Cleanup(); policies.ServiceShutdown() })
	f.data.BreakpointQueue = store.NewBreakpointQueueStore(f.data.Runtime, breakpoints.Broker, &breakpoints.Events.Pending, nil)
	t.Cleanup(func() { f.data.Rewrite.Cleanup(); f.data.Breakpoint.Cleanup(); f.data.BreakpointQueue.Cleanup() })
	f.data.Rewrite.Initialize()
	f.data.Breakpoint.Initialize()
	f.data.BreakpointQueue.Initialize()
	f.mount.Set(f.mount.Peek() + 1)
	f.settle()
	return &toolbarRuleFixture{fixture: f, rewrites: rb, breakpoints: bb}
}

func requireRuleMenuItem(t *testing.T, f *fixture, label string, checked, disabled bool) ui.AccessInfo {
	t.Helper()
	item, ok := menutest.Item(f.tester, label)
	if !ok || item.Checked != checked || item.Disabled != disabled {
		t.Fatalf("menu item %q = %+v (ok=%v), want checked=%v disabled=%v", label, item, ok, checked, disabled)
	}
	return item
}

func TestToolbarRuleTogglesAndMenus(t *testing.T) {
	f := newToolbarRuleFixture(t, 1400, true)
	rewriteLabel, bpLabel := locales.MenuRewriteRules(), locales.MenuBreakpoints()

	// Tooltips reflect off/on counts, and left-click toggles master without disabling anchor.
	if btn, ok := f.tester.AccessByRole(ui.RoleButton, rewriteLabel); !ok || btn.Description != locales.ToolbarRulesOff("1", rewriteLabel, "2") {
		t.Fatalf("off tooltip = %q", btn.Description)
	}
	f.click(rewriteLabel)
	if btn, ok := f.tester.AccessByRole(ui.RoleButton, rewriteLabel); !ok || !f.data.Rewrite.State.Enabled || btn.Description != locales.ToolbarRulesOn("1", rewriteLabel, "2") {
		t.Fatalf("on tooltip = %q, enabled = %v", btn.Description, f.data.Rewrite.State.Enabled)
	}
	f.click(rewriteLabel) // back to off for master-off rule toggle test

	// Open menu while master is off: multi-toggle stays open without dimming or jumping focus.
	if err := menutest.Open(f.tester, f.settle, rewriteLabel); err != nil {
		t.Fatal(err)
	}
	item := requireRuleMenuItem(t, f.fixture, "Second rule", false, false)
	f.tester.MoveTo(ui.Point{X: item.Bounds.X + item.Bounds.W/2, Y: item.Bounds.Y + item.Bounds.H/2})
	f.tester.Advance(time.Second)
	f.tester.Frame()
	item = requireRuleMenuItem(t, f.fixture, "Second rule", false, false)
	before := f.tester.Image()
	openItem := requireRuleMenuItem(t, f.fixture, locales.ToolbarRulesOpen(), false, false)

	f.tester.ClickAt(ui.Point{X: item.Bounds.X + item.Bounds.W/2, Y: item.Bounds.Y + item.Bounds.H/2})
	f.tester.Frame()
	after := f.tester.Image()
	clicked := requireRuleMenuItem(t, f.fixture, "Second rule", true, false)
	if !clicked.Focused || clicked.Bounds != item.Bounds {
		t.Fatalf("pending write moved focus or bounds: %+v", clicked)
	}
	rendertest.RequireSamePixels(t, before, after, openItem.Bounds, "Open")
	// Second click while busy is ignored; menu stays open after settle.
	f.tester.ClickAt(ui.Point{X: item.Bounds.X + item.Bounds.W/2, Y: item.Bounds.Y + item.Bounds.H/2})
	f.settle()
	if !menutest.Shown(f.tester) || !f.data.Rewrite.State.Rules[1].Enabled || f.data.Rewrite.State.Enabled {
		t.Fatal("stay-open toggle failed or unexpectedly enabled master")
	}

	// Write failure rolls back and notifies without closing the menu.
	f.rewrites.fail(errors.New("disk full"))
	if err := menutest.Choose(f.tester, f.settle, locales.ToolbarRulesEnable()); err != nil {
		t.Fatal(err)
	}
	requireRuleMenuItem(t, f.fixture, locales.ToolbarRulesEnable(), false, false)
	if !menutest.Shown(f.tester) {
		t.Fatal("failed write closed menu")
	}
	if _, ok := f.tester.Find(locales.ToolbarOperationFailed("disk full")); !ok {
		t.Fatal("missing error toast")
	}
	f.rewrites.fail(nil)

	// Navigation closes menu and opens section.
	if err := menutest.Choose(f.tester, f.settle, locales.ToolbarRulesOpen()); err != nil {
		t.Fatal(err)
	}
	if menutest.Shown(f.tester) || f.data.Workbench.ActiveSection != store.WorkspaceRewriteRules {
		t.Fatal("Open did not navigate to Rewrite Rules")
	}

	// Unavailable rules are disabled, unsaved drafts are omitted, blank names fall back to URL pattern.
	f.data.Breakpoint.State.Rules[0].UnavailableReason = "Unsupported"
	f.data.Breakpoint.State.Rules[1].Name = ""
	f.data.Breakpoint.Create("Unsaved draft")
	if err := menutest.Open(f.tester, f.settle, bpLabel); err != nil {
		t.Fatal(err)
	}
	requireRuleMenuItem(t, f.fixture, "First rule", true, true)
	requireRuleMenuItem(t, f.fixture, "https://example.com/*", false, false)
	if _, ok := menutest.Item(f.tester, "Unsaved draft"); ok {
		t.Fatal("unsaved draft appeared in menu")
	}
	menutest.Close(f.tester, f.settle)

	// Empty ruleset + keyboard context-menu key still opens menu with empty placeholder.
	empty := newToolbarRuleFixture(t, 1400, false)
	keytest.TabTo(t, empty.tester, bpLabel)
	empty.tester.Key(ui.Shift, ui.KeyF10)
	empty.settle()
	requireRuleMenuItem(t, empty.fixture, locales.BreakpointRulesNoRules(), false, true)
	requireRuleMenuItem(t, empty.fixture, locales.ToolbarRulesOpen(), false, false)
}

func TestToolbarBreakpointDisableExecutesWaiting(t *testing.T) {
	for _, viaMenu := range []bool{false, true} {
		t.Run(fmt.Sprint("menu=", viaMenu), func(t *testing.T) {
			f := newToolbarRuleFixture(t, 1400, true)
			f.click(locales.MenuBreakpoints())
			if viaMenu {
				if err := menutest.Open(f.tester, f.settle, locales.MenuBreakpoints()); err != nil {
					t.Fatal(err)
				}
			}
			reservation, err := f.breakpoints.service.Broker.Reserve(t.Context(), breakpointservice.Request)
			if err != nil {
				t.Fatal(err)
			}
			ready, done := make(chan struct{}), make(chan breakpointservice.Resolution, 1)
			go func() {
				defer reservation.Release()
				res, _, _ := reservation.Pause(breakpointservice.Pending{RuleName: "First rule"}, nil, nil, func() { close(ready) })
				done <- res
			}()
			<-ready
			f.settle()
			if viaMenu {
				if err := menutest.Choose(f.tester, f.settle, locales.ToolbarRulesEnable()); err != nil {
					t.Fatal(err)
				}
			} else {
				f.click(locales.MenuBreakpoints())
			}
			select {
			case res := <-done:
				if res.Action != breakpointservice.Execute || res.Prepared != nil {
					t.Fatalf("unexpected resolution: %+v", res)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("waiting exchange was not released")
			}
			f.settle()
			if f.data.Breakpoint.State.Enabled || !slices.Equal(f.breakpoints.log(), []string{"master:true", "drain:execute"}) {
				t.Fatalf("expected atomic drain, got %v", f.breakpoints.log())
			}
		})
	}
}

func TestRenderToolbarRules(t *testing.T) {
	for _, tc := range []struct {
		language string
		dark     bool
		width    int
	}{{"zh-Hans", false, 900}, {"en", true, 1400}} {
		t.Run(fmt.Sprintf("%s-dark=%v-width=%d", tc.language, tc.dark, tc.width), func(t *testing.T) {
			f := newToolbarRuleFixture(t, tc.width, true)
			i18n.SetLocaleFunc(func() string { return tc.language })
			f.tester.SetLocale(tc.language)
			f.setDark(tc.dark)
			f.click(locales.MenuRewriteRules())
			longName := strings.Repeat("超长规则-LongRule", 6)
			f.data.Rewrite.State.Rules[0].Name = longName
			for index := range 16 {
				rule := f.data.Rewrite.State.Rules[0]
				rule.ID, rule.Name = fmt.Sprint("r-", index), fmt.Sprint("Saved rule ", index+3)
				f.data.Rewrite.State.Rules = append(f.data.Rewrite.State.Rules, rule)
			}
			if err := menutest.Open(f.tester, f.settle, locales.MenuRewriteRules()); err != nil {
				t.Fatal(err)
			}
			f.tester.Advance(time.Second)
			f.tester.Frame()
			menu, ok := f.tester.AccessByRole(ui.RoleMenu, "")
			if !ok || menu.Bounds.W > 150 || menu.Bounds.H > 360 {
				t.Fatalf("unbounded menu %+v", menu)
			}
			long := requireRuleMenuItem(t, f.fixture, longName, true, false)
			short := requireRuleMenuItem(t, f.fixture, "Second rule", false, false)
			if math.Abs(float64(long.Bounds.H-short.Bounds.H)) > 0.01 {
				t.Fatalf("long label wrapped: %+v vs %+v", long.Bounds, short.Bounds)
			}
			rendertest.Shoot(t, f.tester, "toolbar-rules-"+t.Name())
		})
	}
}

func TestQuickSettingSavesKeepProxyControlsStable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, state := range []string{"stopped", "recording", "paused"} {
			t.Run(state+map[bool]string{false: "-light", true: "-dark"}[dark], func(t *testing.T) {
				f := newFixture(t)
				f.setDark(dark)
				label := locales.ToolbarStart()
				if state != "stopped" {
					f.click(label)
					label = locales.ToolbarPauseRecording()
				}
				if state == "paused" {
					f.click(label)
					label = locales.ToolbarResumeRecording()
				}
				f.tester.MoveTo(ui.Point{X: 1, Y: 1})
				f.tester.SetFocused(false)
				f.tester.Advance(time.Second)
				f.tester.Frame()
				before := f.tester.Image()
				status := f.data.Proxy.Status
				primary, ok := f.tester.AccessByRole(ui.RoleButton, label)
				if !ok || primary.Disabled {
					t.Fatal("primary action unavailable before saving")
				}
				controls := []ui.AccessInfo{primary}
				if state != "stopped" {
					arrow, ok := f.tester.AccessByRole(ui.RoleMenuButton, locales.ToolbarProxyActions())
					if !ok || arrow.Disabled {
						t.Fatal("proxy menu unavailable before saving")
					}
					controls = append(controls, arrow)
				}
				// Leave the save completion queued so its pending frames can be inspected.
				if err := f.tester.Click(locales.ToolbarDisableHttp2()); err != nil {
					t.Fatal(err)
				}
				if !f.workspace.toolbar.applying.Peek() || !f.data.Settings.Saving {
					t.Fatal("quick setting did not start saving")
				}
				for range 3 {
					f.tester.Frame()
					f.tester.Advance(100 * time.Millisecond)
					for _, control := range controls {
						info, ok := f.tester.AccessByRole(control.Role, control.Name)
						if !ok || !info.Disabled || info.Bounds != control.Bounds {
							t.Fatalf("%s moved or lost its pending-write guard", control.Name)
						}
						rendertest.RequireSamePixels(t, before, f.tester.Image(), control.Bounds, control.Name)
					}
				}
				if f.dispatch.Invoke(shortcuts.CaptureToggleProxy) || f.dispatch.Invoke(shortcuts.CaptureToggleRecording) {
					t.Fatal("conflicting command ran while saving")
				}
				rendertest.Shoot(t, f.tester, "proxy-pending-"+t.Name())
				f.settle()
				if !f.data.Settings.Current.ProxyConfig.DisableHTTP2 || f.workspace.toolbar.applying.Peek() || f.data.Proxy.Status != status {
					t.Fatal("quick setting failed to save or changed proxy status")
				}
				for _, control := range controls {
					info, ok := f.tester.AccessByRole(control.Role, control.Name)
					if !ok || info.Disabled || info.Bounds != control.Bounds {
						t.Fatalf("%s did not recover after saving", control.Name)
					}
					rendertest.RequireSamePixels(t, before, f.tester.Image(), control.Bounds, control.Name)
				}
			})
		}
	}
}

func TestQuickSettingSavesKeepFieldsStable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, kind := range []string{"port", "dns-apply", "dns-clear", "hosts", "alias"} {
			t.Run(kind+map[bool]string{false: "-light", true: "-dark"}[dark], func(t *testing.T) {
				f := newFixture(t)
				f.setDark(dark)
				var pending func()
				type control struct {
					role  ui.AccessRole
					label string
				}
				var controls []control
				switch kind {
				case "port":
					f.click("Proxy port: 8080")
					pending = func() { f.workspace.toolbar.applying.Set(true) }
					controls = []control{{ui.RoleTextField, locales.ToolbarPort()}, {ui.RoleButton, locales.CommonCancel()}}
				case "dns-apply", "dns-clear":
					f.click(locales.ToolbarDnsCache())
					pending = func() {
						f.workspace.toolbar.dnsApplying.Set(kind == "dns-apply")
						f.workspace.toolbar.dnsClearing.Set(kind == "dns-clear")
					}
					controls = []control{{ui.RoleSwitch, locales.ToolbarDnsCacheEnabled()}, {ui.RoleTextField, locales.ToolbarDnsCacheTtl()}}
				case "hosts":
					f.workspace.toolbar.hosts.show(f.workspace.proxyConfig())
					f.workspace.toolbar.hosts.add(&f.workspace.toolbar.hosts.include)
					f.tester.Frame()
					f.tester.Type("*.example.com")
					f.settle()
					pending = func() { f.workspace.toolbar.applying.Set(true) }
					controls = []control{{ui.RoleTextField, locales.SettingsIncludeHosts()}, {ui.RoleButton, locales.CommonCancel()}}
				case "alias":
					f.workspace.ShowAliasDialog()
					f.settle()
					pending = func() { f.workspace.alias.saving.Set(true) }
					controls = []control{{ui.RoleTextField, locales.CaptureRename()}, {ui.RoleButton, locales.CommonCancel()}}
				}
				f.tester.MoveTo(ui.Point{X: 1, Y: 1})
				f.tester.SetFocused(false)
				f.tester.Advance(time.Second)
				f.tester.Frame()
				before := f.tester.Image()
				bounds := make([]ui.Rect, len(controls))
				for index, control := range controls {
					info, ok := f.tester.AccessByRole(control.role, control.label)
					if !ok || info.Disabled {
						t.Fatalf("control unavailable before saving: %s", control.label)
					}
					bounds[index] = info.Bounds
				}
				pending()
				for range 3 {
					f.tester.Frame()
					f.tester.Advance(100 * time.Millisecond)
					for index, control := range controls {
						info, ok := f.tester.AccessByRole(control.role, control.label)
						if !ok || !info.Disabled || info.Bounds != bounds[index] {
							t.Errorf("control moved or lost its pending-write guard: %s", control.label)
						}
						rendertest.RequireSamePixels(t, before, f.tester.Image(), bounds[index], control.label)
					}
				}
				rendertest.Shoot(t, f.tester, "capture-pending-"+t.Name())
			})
		}
	}
}

// wheelOverFilterTabs tracks the strip and the table across one wheel step.
func wheelOverFilterTabs(t *testing.T, width int) (tabMoved float32, firstBefore, firstAfter int) {
	t.Helper()
	f := newFixtureSized(t, manyEntries(300), width, 800)
	table := f.workspace.Table
	table.list.ScrollTo(100, s.Start)
	f.settle()
	firstBefore, _ = table.list.Visible()
	// Find includes clipped tabs whose centers can land in the search box.
	// Use the visible bounds of a tab that stays in view across the scroll.
	tabBounds := func() ui.Rect {
		t.Helper()
		tab, ok := f.tester.AccessByRole(ui.RoleTab, locales.FilterSse())
		if !ok || tab.Offscreen {
			t.Fatalf("SSE filter tab is not visible at width %d", width)
		}
		return tab.Bounds
	}
	before := tabBounds()
	f.tester.Wheel(before.Center(), 0, 120, false, 0)
	f.settle()
	f.tester.Advance(time.Second)
	f.settle()
	firstAfter, _ = table.list.Visible()
	return before.X - tabBounds().X, firstBefore, firstAfter
}

func TestWheelScrollsOverflowingFilterTabs(t *testing.T) {
	for _, width := range []int{800, 900} {
		moved, before, after := wheelOverFilterTabs(t, width)
		if moved != 120 {
			t.Fatalf("width %d: the tabs moved %v, want 120", width, moved)
		}
		if before != after {
			t.Fatalf("width %d: the table scrolled from row %d to %d", width, before, after)
		}
	}
}

func TestWheelLeavesFittingFilterTabs(t *testing.T) {
	// The tabs fit: the strip leaves the wheel to the content around it
	// (widgets.TestWheelPassesOnWhenStripDoesNotOverflow), and the filter bar
	// is not inside the table, so neither moves.
	moved, before, after := wheelOverFilterTabs(t, 3000)
	if moved != 0 || before != after {
		t.Fatalf("the tabs moved %v and the table from row %d to %d", moved, before, after)
	}
}

func TestRenderConditionMenuWidth(t *testing.T) {
	f := newToolbarRuleFixture(t, 1400, false)
	c := f.data.Conditions
	state := c.Applied
	state.Enabled, state.Mode = true, conditions.ByRules
	state.Rules = []conditions.Rule{{
		Meta: ruleset.Meta{Name: "API", URLPattern: "*", Enabled: true}, Method: "ALL", Profile: conditions.Preset("3g"),
	}}
	c.Write(state, nil)
	f.settle()
	open := func() float32 {
		t.Helper()
		if err := menutest.Open(f.tester, f.settle, f.workspace.conditionStatus(true)); err != nil {
			t.Fatal(err)
		}
		f.tester.Advance(time.Second)
		f.settle()
		requireRuleMenuItem(t, f.fixture, locales.NetworkRules(), true, false)
		menu, ok := f.tester.AccessByRole(ui.RoleMenu, locales.NetworkTitle())
		if !ok {
			t.Fatal("missing network conditions menu")
		}
		return menu.Bounds.W
	}
	for _, lang := range []string{"zh-Hans", "en"} {
		i18n.SetLocaleFunc(func() string { return lang })
		f.tester.SetLocale(lang)
		f.settle()
		if width := open(); width > 140 {
			t.Errorf("%s: short network profiles occupy %g DIP", lang, width)
		}
		rendertest.ShootThemes(t, f.tester, "conditions-menu-"+lang, f.setDark)
		menutest.Close(f.tester, f.settle)
	}

	// Allow room for both the empty-state description and the check mark.
	state = c.Applied
	state.Rules = nil
	c.Write(state, nil)
	settings := f.data.Settings
	settings.BeginEdit()
	defer settings.EndEdit()
	settings.Draft.CommonConfig.AppFontSize = 24
	settings.PreviewDraftAppearance()
	f.settle()
	width := open()
	tk := settings.Theme().Config.Light
	text := ui.ShapeText(locales.NetworkNoRules(), s.Of(s.Font(tk.Font), s.FontSize(tk.FontSize)), 0).Width
	if !f.tester.HasText(locales.NetworkNoRules()) || width < text+40 || width > text+65 {
		t.Errorf("menu width %g DIP does not fit the checked %g DIP description", width, text)
	}
	rendertest.Shoot(t, f.tester, "conditions-menu-large")
}

func TestRenderConditionToolbar(t *testing.T) {
	for _, width := range []int{900, 1400} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			f := newToolbarRuleFixture(t, width, false)
			opens := 0
			f.workspace.Host.OpenConditions = func() { opens++ }
			c := f.data.Conditions
			current := f.data.Workbench.ActiveSection
			label := f.workspace.conditionStatus(true)
			f.click(label)
			keytest.TabTo(t, f.tester, label)
			f.tester.Key(0, ui.KeyEnter)
			f.settle()
			if c.Applied.Enabled || opens != 2 || f.data.Workbench.ActiveSection != current {
				t.Fatal("opening gauge changed workspace", opens)
			}
			if width == 900 {
				f.tester.Key(0, ui.KeyContextMenu)
			} else {
				f.tester.Key(ui.Shift, ui.KeyF10)
			}
			f.settle()
			requireRuleMenuItem(t, f.fixture, locales.NetworkRules(), false, false)
			if err := menutest.Choose(f.tester, f.settle, "3G"); err != nil {
				t.Fatal(err)
			}
			if !c.Applied.Enabled || c.Applied.Global.Preset != "3g" {
				t.Fatal("preset", c.Error)
			}
			for _, locale := range []string{"en", "zh-Hans"} {
				f.data.Proxy.Status.Running = locale == "zh-Hans"
				f.data.Proxy.Status.RecordingPaused = f.data.Proxy.Status.Running
				f.data.Proxy.Status.Address = "127.0.0.1:8080"
				f.mount.Set(f.mount.Peek() + 1)
				i18n.SetLocaleFunc(func() string { return locale })
				f.tester.SetLocale(locale)
				f.settle()
				rendertest.ShootThemes(t, f.tester, "conditions-toolbar-"+locale+"-"+t.Name(), f.setDark)
			}
			for _, key := range []string{locales.NetworkRules(), locales.NetworkOff()} {
				if err := menutest.Open(f.tester, f.settle, f.workspace.conditionStatus(true)); err != nil {
					t.Fatal(err)
				}
				if err := menutest.Choose(f.tester, f.settle, key); err != nil {
					t.Fatal(err)
				}
				if c.Applied.Mode != conditions.ByRules || c.Applied.Enabled != (key == locales.NetworkRules()) {
					t.Fatal(c.Applied)
				}
			}
			c.Applied.Revision = -1
			c.Error = "test load failed"
			f.mount.Set(f.mount.Peek() + 1)
			f.settle()
			if err := menutest.Open(f.tester, f.settle, f.workspace.conditionStatus(true)); err != nil {
				t.Fatal(err)
			}
			requireRuleMenuItem(t, f.fixture, "4G", false, true)
			requireRuleMenuItem(t, f.fixture, locales.ToolbarRulesOpen(), false, false)
		})
	}
}
