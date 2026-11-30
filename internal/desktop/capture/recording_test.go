package capture

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestRecordingSplitButton(t *testing.T) {
	f := newFixture(t, entry(1, "retained.test"))
	start, ok := f.tester.AccessByRole(ui.RoleButton, "Start Proxy")
	if !ok {
		t.Fatal("missing start control")
	}
	f.click("Start Proxy")
	primary, ok := f.tester.AccessByRole(ui.RoleButton, "Pause")
	stop, stopOK := f.tester.AccessByRole(ui.RoleButton, "Stop Proxy")
	if !ok || !stopOK || primary.Bounds.X != start.Bounds.X || math.Abs(float64(stop.Bounds.X+stop.Bounds.W-start.Bounds.X-start.Bounds.W)) > 1 {
		t.Fatalf("proxy control changed width: start=%+v primary=%+v stop=%+v", start.Bounds, primary.Bounds, stop.Bounds)
	}
	f.click("Pause")
	f.requireNoText("Paused")
	if !f.data.Proxy.Status.Running || !f.data.Proxy.Status.RecordingPaused || f.backend.starts != 1 || f.backend.stops != 0 || len(f.data.Traffic.Entries) != 1 {
		t.Fatal("pause changed listener lifecycle or retained traffic")
	}
	resume, ok := f.tester.AccessByRole(ui.RoleButton, "Resume")
	if !ok || resume.Bounds != primary.Bounds {
		t.Fatalf("resume moved the primary action: %+v / %+v", resume.Bounds, primary.Bounds)
	}
	f.click("Resume")
	if f.data.Proxy.Status.RecordingPaused {
		t.Fatal("recording did not resume")
	}
	f.click("Stop Proxy")
	if f.data.Proxy.Status.Running || !f.tester.Focused("Start Proxy") {
		t.Fatal("stopping did not return focus to Start Proxy")
	}
}

func TestRecordingCommandAndBusyGuard(t *testing.T) {
	f := newFixture(t)
	if f.dispatch.Invoke(shortcuts.CaptureToggleRecording) {
		t.Fatal("recording shortcut started a stopped proxy")
	}
	f.click("Start Proxy")
	block := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(block) }) }
	t.Cleanup(unblock)
	f.backend.pauseBlock = block
	if !f.dispatch.Invoke(shortcuts.CaptureToggleRecording) {
		t.Fatal("recording command unavailable")
	}
	f.tester.Frame()
	for _, label := range []string{"Pause", "Stop Proxy"} {
		control, ok := f.tester.AccessByRole(ui.RoleButton, label)
		if !ok || !control.Disabled {
			t.Fatalf("pending operation left %q enabled", label)
		}
	}
	if f.dispatch.Invoke(shortcuts.CaptureToggleRecording) || f.dispatch.Invoke(shortcuts.CaptureToggleProxy) {
		t.Fatal("conflicting command ran during pause operation")
	}
	unblock()
	f.settle()
	if !f.data.Proxy.Status.RecordingPaused {
		t.Fatal("pause did not complete")
	}
	if !f.dispatch.Invoke(shortcuts.CaptureToggleProxy) {
		t.Fatal("proxy command unavailable")
	}
	f.settle()
	if f.data.Proxy.Status.Running || f.backend.stops != 1 {
		t.Fatal("existing proxy shortcut resumed recording instead of stopping")
	}
}

func TestRecordingFailureAndRestartState(t *testing.T) {
	f := newFixture(t)
	f.click("Start Proxy")
	f.backend.pauseErr = errors.New("pause failed")
	f.click("Pause")
	if f.data.Proxy.Status.RecordingPaused || !strings.Contains(f.data.Proxy.LastError, "pause failed") {
		t.Fatal("failed pause changed the visible state")
	}
	f.requireText("pause failed")
	f.backend.pauseErr = nil
	f.click("Pause")
	f.data.Proxy.Restart(nil)
	f.settle()
	if !f.data.Proxy.Status.RecordingPaused {
		t.Fatal("configuration restart resumed recording")
	}
	f.backend.startErr = errors.New("restart failed")
	f.data.Proxy.Restart(nil)
	f.settle()
	if f.data.Proxy.Status.Running || f.data.Proxy.LastError != "restart failed" {
		t.Fatal("restart failure did not publish the stopped backend status")
	}
}

func TestRecordingIgnoresStaleStatus(t *testing.T) {
	f := newFixture(t)
	var events proxyservice.Events
	f.data.Proxy.Initialize(&events)
	f.click("Start Proxy")
	stale := f.data.Proxy.Status
	f.click("Pause")
	events.Status.Publish(stale)
	f.settle()
	if !f.data.Proxy.Status.RecordingPaused {
		t.Fatal("late status event reverted the pause")
	}
}

func TestRenderRecordingSplitButton(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		t.Run(language, func(t *testing.T) {
			f := newFixture(t)
			i18n.SetLocaleFunc(func() string { return language })
			mode := "light"
			f.tester = ui.NewTester(func(c *ui.Context) {
				palette := apptheme.Begin(c, apptheme.Resolve(apptheme.Appearance{Mode: mode}).Config)
				ui.Column(c).Fill().Background(palette.Background).Children(func() {
					widgets.WindowFrame{LeadingTitle: true, Title: locales.AppTitle(), Height: 38, Trailing: f.workspace.ProxyControls}.Build(c, palette)
				})
			}, 1200, 160)
			f.tester.SetLocale(language)
			for _, state := range []string{"stopped", "recording", "paused"} {
				f.data.Proxy.Status = proxyservice.ProxyStatus{Running: state != "stopped", RecordingPaused: state == "paused", Address: "127.0.0.1:8080"}
				for _, appearance := range []string{"light", "dark"} {
					mode = appearance
					rendertest.SettleTheme(f.tester)
					label := locales.ToolbarStart()
					if state == "recording" {
						label = locales.ToolbarPauseRecording()
					}
					if state == "paused" {
						label = locales.ToolbarResumeRecording()
					}
					control, ok := f.tester.AccessByRole(ui.RoleButton, label)
					if !ok || control.Bounds.W <= 0 || control.Bounds.X+control.Bounds.W > 1200 {
						t.Fatalf("%s %s: missing/clipped primary %+v", state, appearance, control)
					}
					if state != "stopped" {
						stop, stopOK := f.tester.AccessByRole(ui.RoleButton, locales.ToolbarStop())
						if !stopOK || stop.Bounds.W <= 0 || stop.Bounds.X+stop.Bounds.W > 1200 {
							t.Fatalf("%s %s: missing/clipped stop button %+v", state, appearance, stop)
						}
					}
					rendertest.Shoot(t, f.tester, "proxy-split-"+language+"-"+state+"-"+appearance)
					if state == "paused" {
						f.tester.SetSize(740, 160)
						f.settle()
						rendertest.SettleTheme(f.tester)
						primary, _ := f.tester.AccessByRole(ui.RoleButton, label)
						quick, quickFound := f.tester.Find(locales.ToolbarQuickMode("HTTP"))
						if !quickFound || quick.X < 0 || quick.X+quick.W > primary.Bounds.X || primary.Bounds.X+primary.Bounds.W > 740 {
							t.Fatalf("controls overlap or are clipped in narrow toolbar: quick=%+v primary=%+v", quick, primary.Bounds)
						}
						rendertest.Shoot(t, f.tester, "proxy-split-narrow-"+language+"-"+appearance)
						f.tester.SetSize(1200, 160)
					}
				}
			}
		})
	}
}

func TestRecordingKeyboardFocusSurvivesStopAndStart(t *testing.T) {
	f := newFixture(t)
	f.click(locales.ToolbarStart())
	f.workspace.toolbar.proxyAction.Focus()
	f.tester.Frame()
	for _, label := range []string{locales.ToolbarResumeRecording(), locales.ToolbarPauseRecording()} {
		f.tester.Key(0, ui.KeySpace)
		f.settle()
		if !f.tester.Focused(label) {
			t.Fatalf("lost keyboard focus after switching to %s", label)
		}
	}
	f.click(locales.ToolbarStop())
	if !f.tester.Focused(locales.ToolbarStart()) {
		t.Fatal("stop did not focus Start Proxy")
	}
	f.tester.Key(0, ui.KeySpace)
	f.settle()
	if !f.tester.Focused(locales.ToolbarPauseRecording()) {
		t.Fatalf("restarting moved focus away from primary action; stop focused: %v", f.tester.Focused(locales.ToolbarStop()))
	}
	f.tester.Key(0, ui.KeySpace)
	f.settle()
	if !f.data.Proxy.Status.RecordingPaused {
		t.Fatal("Space did not pause after restarting")
	}
}

func TestRecordingControlsDimOnceDuringOperations(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t)
			variant := nui.Solid
			color := nui.Primary
			f.tester = ui.NewTester(func(c *ui.Context) {
				palette := apptheme.Begin(c, apptheme.Resolve(apptheme.Appearance{Mode: mode, DisableAnimations: true}).Config)
				ui.Column(c).Fill().Background(palette.Background).Children(func() {
					widgets.WindowFrame{LeadingTitle: true, Title: locales.AppTitle(), Height: 38, Trailing: f.workspace.ProxyControls}.Build(c, palette)
					nui.Button(c, palette, "Reference", nui.ButtonOptions{Color: color, Variant: variant, Size: nui.SM, Disabled: true}).Width(160).Height(28)
					nui.Button(c, palette, "StopReference", nui.ButtonOptions{Color: nui.Error, Variant: nui.Outline, Size: nui.SM, Disabled: true}).Width(160).Height(28)
				})
			}, 1200, 140)
			f.data.Proxy.Toggling = true
			for _, state := range []string{"stopped", "recording", "paused"} {
				f.data.Proxy.Status = proxyservice.ProxyStatus{Running: state != "stopped", RecordingPaused: state == "paused"}
				primaryLabel := locales.ToolbarStart()
				variant, color = nui.Solid, nui.Primary
				switch state {
				case "recording":
					primaryLabel = locales.ToolbarPauseRecording()
					variant, color = nui.Outline, nui.Neutral
				case "paused":
					primaryLabel = locales.ToolbarResumeRecording()
				}
				f.tester.Frame()
				frame := f.tester.Image()
				check := func(label, refName string) {
					control, ok := f.tester.Access(label)
					if !ok || !control.Disabled {
						t.Fatalf("%s is not guarded during a proxy operation", label)
					}
					reference, _ := f.tester.Find(refName)
					want := frame.RGBAAt(int(reference.X+4), int(reference.Y+reference.H/2))
					got := frame.RGBAAt(int(control.Bounds.X+4), int(control.Bounds.Y+control.Bounds.H/2))
					if got != want {
						t.Errorf("%s dims more than a standard disabled button: got %v, want %v", label, got, want)
					}
				}
				check(primaryLabel, "Reference")
				if state != "stopped" {
					check(locales.ToolbarStop(), "StopReference")
				}
				rendertest.Shoot(t, f.tester, "proxy-operation-"+state+"-"+mode)
			}
		})
	}
}

func TestRecordingControlTooltipsShowLabelsWithoutShortcuts(t *testing.T) {
	f := newFixture(t)
	f.data.Settings.Current.Shortcuts = &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{
		shortcuts.CaptureToggleProxy:     {Binding: &settingservice.ShortcutBinding{Key: "F12", Modifiers: []settingservice.ShortcutModifier{"control"}}},
		shortcuts.CaptureToggleRecording: {Binding: &settingservice.ShortcutBinding{Key: "F11", Modifiers: []settingservice.ShortcutModifier{"control"}}},
	}}
	f.settle()
	f.click(locales.ToolbarStart())

	pause, ok := f.tester.AccessByRole(ui.RoleButton, locales.ToolbarPauseRecording())
	if !ok {
		t.Fatal("missing Pause button")
	}
	f.tester.Move(pause.Bounds.X+pause.Bounds.W/2, pause.Bounds.Y+pause.Bounds.H/2)
	f.tester.Advance(time.Second)
	f.tester.Frame()
	if !f.tester.HasText(locales.ToolbarPauseRecording()) || f.tester.HasText("F11") || strings.Contains(strings.ToUpper(pause.Description), "F11") {
		t.Fatalf("pause tooltip should show label without shortcut: desc=%q texts=%v", pause.Description, f.tester.Texts())
	}

	stop, ok := f.tester.AccessByRole(ui.RoleButton, locales.ToolbarStop())
	if !ok {
		t.Fatal("missing Stop Proxy button")
	}
	f.tester.Move(stop.Bounds.X+stop.Bounds.W/2, stop.Bounds.Y+stop.Bounds.H/2)
	f.tester.Advance(time.Second)
	f.tester.Frame()
	if !f.tester.HasText(locales.ToolbarStop()) || f.tester.HasText("F12") || strings.Contains(strings.ToUpper(stop.Description), "F12") {
		t.Fatalf("stop tooltip should show label without shortcut: desc=%q texts=%v", stop.Description, f.tester.Texts())
	}
}

func TestRecordingControlGeometryAcrossStates(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		for _, size := range []int{12, 16, 24} {
			for _, zoom := range []float32{1, 1.25} {
				t.Run(fmt.Sprintf("%s-%d-%.2f", language, size, zoom), func(t *testing.T) {
					f := newFixture(t)
					i18n.SetLocaleFunc(func() string { return language })
					label := locales.ToolbarStart()
					var minIconWidth float32
					f.tester = ui.NewTester(func(c *ui.Context) {
						palette := apptheme.Begin(c, apptheme.Resolve(apptheme.Appearance{AppFontSize: size, DisableAnimations: true}).Config)
						minIconWidth = apptheme.TextSize(c, 16) * zoom
						ui.Column(c).Fill().Background(palette.Background).Children(func() {
							widgets.WindowFrame{LeadingTitle: true, Title: locales.AppTitle(), Height: 38, Trailing: f.workspace.ProxyControls}.Build(c, palette)
						})
					}, 1200, 180)
					f.tester.SetLocale(language)
					f.tester.SetPreferences(ui.Preferences{TextScale: zoom})
					start, _ := f.tester.Find(label)
					quick, _ := f.tester.Find(locales.ToolbarQuickMode("HTTP"))
					for _, state := range []string{"stopped", "recording", "paused", "recording", "stopped"} {
						f.data.Proxy.Status = proxyservice.ProxyStatus{Running: state != "stopped", RecordingPaused: state == "paused"}
						label = locales.ToolbarStart()
						switch state {
						case "recording":
							label = locales.ToolbarPauseRecording()
						case "paused":
							label = locales.ToolbarResumeRecording()
						}
						for _, busy := range []bool{false, true} {
							f.data.Proxy.Toggling = busy
							f.tester.Frame()
							primary, ok := f.tester.Find(label)
							if !ok || primary.W < minIconWidth || primary.X < 0 || primary.X+primary.W > 1200 {
								t.Fatalf("%s busy=%v: icon clipped: %+v, minimum width %v", state, busy, primary, minIconWidth)
							}
							control := primary
							if state != "stopped" {
								stop, ok := f.tester.Find(locales.ToolbarStop())
								if !ok || stop.Y != primary.Y || stop.H != primary.H {
									t.Fatalf("%s: grouped proxy buttons misaligned", state)
								}
								control.W = stop.X + stop.W - primary.X
							}
							currentQuick, _ := f.tester.Find(locales.ToolbarQuickMode("HTTP"))
							if control.X != start.X || control.Y != start.Y || control.H != start.H || math.Abs(float64(control.W-start.W)) > 1 || currentQuick != quick {
								t.Fatalf("%s busy=%v shifted the titlebar proxy controls: start=%+v current=%+v", state, busy, start, control)
							}
						}
					}
				})
			}
		}
	}
}
