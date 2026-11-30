package capture

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/locales"
)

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
				f.tester.Move(1, 1)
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
					stop, ok := f.tester.AccessByRole(ui.RoleButton, locales.ToolbarStop())
					if !ok || stop.Disabled {
						t.Fatal("stop button unavailable before saving")
					}
					controls = append(controls, stop)
				}
				// Leave the save completion queued so its pending frames can be inspected.
				if err := f.tester.Click(locales.ToolbarDisableHttp2()); err != nil {
					t.Fatal(err)
				}
				if !f.workspace.toolbar.applying || !f.data.Settings.Saving {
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
				if !f.data.Settings.Current.ProxyConfig.DisableHTTP2 || f.workspace.toolbar.applying || f.data.Proxy.Status != status {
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
					role  ui.Role
					label string
				}
				var controls []control
				switch kind {
				case "port":
					f.click("Proxy port: 8080")
					pending = func() { f.workspace.toolbar.applying = true }
					controls = []control{{ui.RoleTextField, locales.ToolbarPort()}, {ui.RoleButton, locales.CommonCancel()}}
				case "dns-apply", "dns-clear":
					f.click(locales.ToolbarDnsCache())
					pending = func() {
						f.workspace.toolbar.dnsApplying = kind == "dns-apply"
						f.workspace.toolbar.dnsClearing = kind == "dns-clear"
					}
					controls = []control{{ui.RoleSwitch, locales.ToolbarDnsCacheEnabled()}, {ui.RoleTextField, locales.ToolbarDnsCacheTtl()}}
				case "hosts":
					f.workspace.toolbar.hosts.show(f.workspace.proxyConfig())
					f.workspace.toolbar.hosts.include = []hostFilterRow{{id: 1, value: "*.example.com"}}
					f.settle()
					pending = func() { f.workspace.toolbar.applying = true }
					controls = []control{{ui.RoleTextField, locales.SettingsIncludeHosts()}, {ui.RoleButton, locales.CommonCancel()}}
				case "alias":
					f.workspace.ShowAliasDialog()
					f.settle()
					pending = func() { f.workspace.alias.saving = true }
					controls = []control{{ui.RoleTextField, locales.CaptureSetAlias()}, {ui.RoleButton, locales.CommonCancel()}}
				}
				f.tester.Move(1, 1)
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

// wheelOverFilterTabs turns a vertical wheel over the filter type tabs at
// width and returns how far the Binary tab and the table's first visible row
// moved.
func wheelOverFilterTabs(t *testing.T, width int) (tabMoved float32, firstBefore, firstAfter int) {
	t.Helper()
	f := newFixtureSized(t, manyEntries(300), width, 800)
	table := f.workspace.Table
	table.state.List.ScrollTo(100, ui.Start)
	f.settle()
	firstBefore, _ = table.state.List.Visible()
	before, ok := f.tester.Find("Binary")
	if !ok {
		t.Fatal("Binary tab")
	}
	over, ok := f.tester.Find("JSON")
	if !ok {
		t.Fatal("JSON tab")
	}
	f.tester.Wheel(over.X+over.W/2, over.Y+over.H/2, 0, 120)
	f.settle()
	f.tester.Advance(time.Second)
	f.settle()
	firstAfter, _ = table.state.List.Visible()
	after, _ := f.tester.Find("Binary")
	return before.X - after.X, firstBefore, firstAfter
}

func TestWheelScrollsOverflowingFilterTabs(t *testing.T) {
	moved, before, after := wheelOverFilterTabs(t, 900)
	if moved != 120 {
		t.Fatalf("the tabs moved %v, want 120", moved)
	}
	if before != after {
		t.Fatalf("the table scrolled from row %d to %d", before, after)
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

func TestNarrowTitleBarKeepsProxyControlsReachable(t *testing.T) {
	const width = 460
	f := newFixtureSized(t, nil, width, 400)
	f.click(locales.ToolbarStart())
	inWindow := func(label string, bounds ui.Rect) {
		t.Helper()
		if bounds.W <= 0 || bounds.X < 0 || bounds.X+bounds.W > width {
			t.Fatalf("%s is outside a %d px window: %+v", label, width, bounds)
		}
	}
	pause, ok := f.tester.AccessByRole(ui.RoleButton, locales.ToolbarPauseRecording())
	if !ok {
		t.Fatal("missing Pause")
	}
	inWindow("Pause", pause.Bounds)
	stop, ok := f.tester.AccessByRole(ui.RoleButton, locales.ToolbarStop())
	if !ok {
		t.Fatal("missing Stop Proxy")
	}
	inWindow("Stop Proxy", stop.Bounds)
	closeButton, ok := f.tester.Find("Close")
	if !ok {
		t.Fatal("missing Close")
	}
	inWindow("Close", closeButton)

	// The quick settings that do not fit scroll into view with the wheel.
	filterLabel := locales.ToolbarHostFilterTooltip("0")
	filter, ok := f.tester.AccessByRole(ui.RoleButton, filterLabel)
	if !ok || filter.Bounds.X+filter.Bounds.W <= pause.Bounds.X {
		t.Fatalf("expected the domain filter to overflow the strip: %+v (ok=%v)", filter.Bounds, ok)
	}
	port, ok := f.tester.Find(locales.ToolbarQuickPort("8080"))
	if !ok {
		t.Fatal("missing port quick setting")
	}
	f.tester.Wheel(port.X+port.W/2, port.Y+port.H/2, 0, 240)
	f.settle()
	f.tester.Advance(time.Second)
	f.settle()
	filter, _ = f.tester.AccessByRole(ui.RoleButton, filterLabel)
	if filter.Bounds.X+filter.Bounds.W > pause.Bounds.X {
		t.Fatalf("wheel did not reveal the domain filter: filter=%+v pause=%+v", filter.Bounds, pause.Bounds)
	}
	f.click(filterLabel)
	if !f.workspace.toolbar.hosts.open {
		t.Fatal("domain filter dialog did not open after scrolling it into view")
	}
}
