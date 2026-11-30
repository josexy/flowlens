package shell

import (
	"fmt"
	"image/color"
	"math"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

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
	f.tester.SetSize(960, height)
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
				for offset, want := range []ui.Color{palette.Elevated, palette.Border, palette.Background} {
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

func TestRenderUnifiedMainChrome(t *testing.T) {
	for _, platform := range []struct {
		name  string
		macOS bool
	}{
		{name: "win-linux", macOS: false},
		{name: "macos", macOS: true},
	} {
		for _, language := range []string{"en", "zh-Hans"} {
			for _, dark := range []bool{false, true} {
				for _, state := range []struct {
					name    string
					running bool
					paused  bool
				}{
					{name: "stopped", running: false, paused: false},
					{name: "recording", running: true, paused: false},
					{name: "paused", running: true, paused: true},
				} {
					name := fmt.Sprintf("%s-%s-dark-%t-%s", platform.name, language, dark, state.name)
					t.Run(name, func(t *testing.T) {
						f := newFixture(t)
						i18n.SetLocaleFunc(func() string { return language })
						f.tester.SetLocale(language)
						f.tester.SetSize(1024, 768)
						setRenderTheme(t, f.data, dark)
						f.app.MacOS = platform.macOS
						if platform.macOS {
							f.tester.SetTitleBar(ui.TitleBar{Height: 38, Left: 76})
						}
						f.data.Proxy = store.NewProxyStore(f.data.Runtime, nil)
						f.data.Proxy.Status = proxyservice.ProxyStatus{
							Running:         state.running,
							RecordingPaused: state.paused,
							Address:         "127.0.0.1:8080",
						}
						f.app.TitleBarTrailing = func(c *ui.Context, palette nui.Theme) {
							ui.Row(c.Key("sample-proxy-controls")).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
								ui.Row(c.Key("sample-quick")).AlignItems(ui.Center).Gap(2).Shrink(0).Children(func() {
									for index, icon := range []*ui.SVG{
										lucide.Network(), lucide.Router(), lucide.Hash(), lucide.MonitorUp(),
										lucide.Plug(), lucide.Heading2(), lucide.Database(), lucide.Globe(),
										lucide.FileArchive(), lucide.ShieldCheck(), lucide.ListFilter(),
									} {
										nui.Button(c.Key(fmt.Sprintf("q-%d", index)), palette, "", nui.ButtonOptions{
											Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: icon,
											AccessibleLabel: fmt.Sprintf("quick-%d", index),
											UI:              nui.Styles{nui.Root: {PaddingX: nui.Set[float32](4), PaddingY: nui.Set[float32](4)}},
										})
									}
								})
								label, icon := locales.ToolbarStart(), lucide.Power()
								if state.running {
									label, icon = locales.ToolbarPauseRecording(), lucide.Pause()
									if state.paused {
										label, icon = locales.ToolbarResumeRecording(), lucide.Play()
									}
								}
								nui.Button(c.Key("sample-split"), palette, "", nui.ButtonOptions{
									Color: nui.Primary, Variant: nui.Solid, Size: nui.SM, Square: true, Leading: icon,
									AccessibleLabel: label,
								}).Width(55).Justify(ui.Center)
							})
						}
						rendertest.SettleTheme(f.tester)
						title, ok := f.tester.Find("FlowLens")
						if !ok || title.W <= 0 {
							t.Fatalf("main title bar must show the application name: %v", f.tester.Texts())
						}
						firstQuick, ok := f.tester.Find("quick-0")
						if !ok {
							t.Fatal("missing title bar quick settings")
						}
						leftEdge := float32(44)
						if platform.macOS {
							leftEdge = 76
						}
						if math.Abs(float64(title.X-leftEdge)) > 0.5 {
							t.Fatalf("application name starts at %.1f, want %.1f", title.X, leftEdge)
						}
						if dragWidth := firstQuick.X - title.X - title.W; dragWidth < 200 {
							t.Fatalf("draggable title bar space = %.1f px, want >= 200 px at 1024 px width", dragWidth)
						}
						rendertest.Shoot(t, f.tester, "shell-unified-"+name)
					})
				}
			}
		}
	}
}
