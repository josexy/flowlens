package shell

import (
	"fmt"
	"image/color"
	"math"
	"testing"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	appservice "github.com/josexy/flowlens/internal/services/app_service"
	"github.com/josexy/flowlens/locales"
)

func TestRenderTrafficOverview(t *testing.T) {
	f := prepareFixture(t)
	f.app.Counts = func() (int, int) { return 100000, 12 }
	f.data.Updater = store.NewUpdaterStore(f.data.Runtime, nil)
	f.data.Updater.Snapshot = appservice.UpdateSnapshot{Phase: appservice.UpdatePhaseAvailable, Release: &appservice.UpdateRelease{Version: "1.2.0"}}
	f.data.BreakpointQueue = &store.BreakpointQueueStore{CapacityWarning: true}
	f.mount(t)
	f.data.Settings.ToggleOverview(store.DistributionPanel)
	f.settle()
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		f.tester.SetLocale(lang)
		for _, dark := range []bool{false, true} {
			f.tester.Resize(1024, 768)
			f.tester.SetPreferences(ui.Preferences{TextScale: 1.25})
			setRenderTheme(t, f.data, dark)
			rendertest.SettleTheme(f.tester)
			if err := f.tester.Focus(locales.OverviewHideDistribution()); err != nil {
				t.Fatal(err)
			}
			f.tester.Key(0, ui.KeyTab)
			f.settle()
			if !f.tester.Focused(locales.OverviewShowTimeline()) {
				t.Fatal("Tab did not reach the second overview control")
			}
			if !f.tester.HasText(locales.OverviewHideDistribution()) || !f.tester.HasText(locales.OverviewShowTimeline()) || !f.tester.HasText(locales.StatusUpdateAvailableVersion("v1.2.0")) {
				t.Fatal(f.tester.Texts())
			}
			rendertest.Shoot(t, f.tester, fmt.Sprintf("overview-status-%s-dark-%t", lang, dark))
		}
	}
}

func TestRenderAvailableUpdateButton(t *testing.T) {
	f := prepareFixture(t)
	f.data.Updater = store.NewUpdaterStore(f.data.Runtime, nil)
	f.data.Updater.Snapshot = appservice.UpdateSnapshot{Phase: appservice.UpdatePhaseAvailable, Release: &appservice.UpdateRelease{Version: "1.2.0"}}
	f.app.Counts = func() (int, int) { return 128, 3 }
	f.mount(t)
	label := locales.StatusUpdateAvailableVersion("v1.2.0")
	for _, dark := range []bool{false, true} {
		setRenderTheme(t, f.data, dark)
		rendertest.SettleTheme(f.tester)
		button, ok := f.tester.AccessByRole(ui.RoleButton, label)
		if !ok || button.Bounds.W != 24 || button.Bounds.H != 24 {
			t.Fatalf("available update button bounds=%+v", button)
		}
		bounds := button.Bounds
		palette := f.data.Settings.Theme().Config.Resolve(dark, ui.Preferences{})
		frame := f.tester.Image()
		dotX, dotY := int(bounds.X+bounds.W-4.5), int(bounds.Y+4.5)
		wantDot := color.RGBA{R: palette.Success.R, G: palette.Success.G, B: palette.Success.B, A: palette.Success.A}
		if pixel := frame.RGBAAt(dotX, dotY); !nearColor(pixel, wantDot, 10) {
			t.Fatalf("dark=%v: top-right notification dot=%v, want near %v", dark, pixel, wantDot)
		}
		wantRing := color.RGBA{R: palette.Background.R, G: palette.Background.G, B: palette.Background.B, A: palette.Background.A}
		if pixel := frame.RGBAAt(dotX, int(bounds.Y+1)); !nearColor(pixel, wantRing, 10) || nearColor(pixel, wantDot, 10) {
			t.Fatalf("dark=%v: notification ring=%v, want distinct background near %v", dark, pixel, wantRing)
		}
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		rendertest.Shoot(t, f.tester, "status-update-button-"+suffix)
		rendertest.RequireTooltip(t, f.tester, label, label)
	}
}

// nearColor allows slight renderer antialiasing along curved edges across platforms.
func nearColor(a, b color.RGBA, tolerance int) bool {
	diff := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return diff(a.R, b.R) <= tolerance && diff(a.G, b.G) <= tolerance && diff(a.B, b.B) <= tolerance && diff(a.A, b.A) <= tolerance
}

func setRenderTheme(t *testing.T, data *store.Store, dark bool) {
	t.Helper()
	mode := theme.ModeLight
	if dark {
		mode = theme.ModeDark
	}
	if err := data.Settings.SetThemeMode(mode); err != nil {
		t.Fatal(err)
	}
}

func TestStatusBarDividerUsesOneDevicePixel(t *testing.T) {
	const height = 480
	f := newFixture(t)
	f.tester.Resize(960, height)
	for _, dark := range []bool{false, true} {
		setRenderTheme(t, f.data, dark)
		palette := f.data.Settings.Theme().Config.Resolve(dark, ui.Preferences{})
		for _, scale := range []float32{1, 1.25, 1.5, 2} {
			f.tester.SetScale(scale)
			for _, zoom := range []float32{1, 1.19} {
				f.tester.SetPreferences(ui.Preferences{TextScale: zoom})
				f.tester.Frame()
				y := int(math.Round(float64((height - statusBarHeight*zoom) * scale)))
				frame := f.tester.Image()
				for offset, want := range []s.Color{palette.Elevated, palette.Border, palette.Background} {
					pixel := color.RGBA{R: want.R, G: want.G, B: want.B, A: want.A}
					if got := frame.RGBAAt(4, y+offset-1); got != pixel {
						t.Fatalf("dark=%v scale=%v zoom=%v pixel %d: got %v, want %v", dark, scale, zoom, y+offset-1, got, pixel)
					}
				}
			}
		}
	}
}

func TestMainWindowToastIsTopCenterWithoutProgress(t *testing.T) {
	f := newFixture(t)
	f.app.Notifier.Success("Main saved")
	f.tester.Frame()
	f.tester.Frame()
	rect, ok := f.tester.Find("Main saved")
	if !ok {
		t.Fatalf("%v", f.tester.Texts())
	}
	if center := rect.X + rect.W/2; center < 640-60 || center > 640+60 || rect.Y > 120 {
		t.Fatalf("toast at %+v, want top-center of 1280×800", rect)
	}
	if _, ok := f.tester.AccessByRole(ui.RoleProgress, ""); ok {
		t.Fatal("toast shows a progress bar")
	}
}
