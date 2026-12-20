package widgets

import (
	"fmt"
	"math"
	"reflect"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/resources"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestWindowControlHoverReachesTitleBarBottom(t *testing.T) {
	closed := false
	frame := WindowFrame{Custom: true, Title: func() string { return "FlowLens" }, Close: func() { closed = true }}
	theme := nui.NewTokens(true, nui.DefaultPalettes())
	tester := rendertest.New(t, func() {
		frame.BuildPage(nui.Fixed(theme), func(nui.Theme) {
			ui.Box().Style(s.Width(s.Fill), s.Grow(1)).Label("content")
		})
	}, 360, 80)
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		tester.SetScale(scale)
		for _, zoom := range []float32{1, 1.19} {
			tester.SetZoom(zoom)
			content, ok := tester.Find("content")
			if !ok {
				t.Fatal("content missing")
			}
			y := int(math.Round(float64(content.Y*scale))) - 1
			frame := tester.Image()
			if got := frame.RGBAAt(4, y); !sameColor(got, theme.Border) {
				t.Fatalf("scale %v, zoom %v: bottom pixel %v, want divider %v", scale, zoom, got, theme.Border)
			}
			if got := frame.RGBAAt(4, y-1); !sameColor(got, theme.Background) {
				t.Fatalf("scale %v, zoom %v: pixel above divider %v, want background %v", scale, zoom, got, theme.Background)
			}
			if got := frame.RGBAAt(4, y+2); !sameColor(got, theme.MutedBackground) {
				t.Fatalf("scale %v, zoom %v: pixel below divider %v, want page %v", scale, zoom, got, theme.MutedBackground)
			}
		}
	}
	const scale = 1.5
	tester.SetScale(scale)
	tester.SetZoom(1)
	button, ok := tester.Find("Close")
	if !ok {
		t.Fatal("close button missing")
	}
	content, ok := tester.Find("content")
	if !ok {
		t.Fatal("content missing")
	}
	x, bottom := button.X+4, content.Y
	px, py := int(x*scale), int(bottom*scale)-1
	tester.MoveTo(ui.Point{X: x, Y: button.Y + button.H/2})
	if got := tester.Image().RGBAAt(px, py); !sameColor(got, closeHoverColor()) {
		t.Fatalf("close hover bottom pixel is %v, want %v", got, closeHoverColor())
	}
	tester.ClickAt(ui.Point{X: x, Y: bottom - 0.5})
	if !closed {
		t.Fatal("click at the title bar bottom did not close the window")
	}
}

func TestSystemFramePageKeepsHoverVisibleOnThemeChange(t *testing.T) {
	config := theme.Resolve(theme.Appearance{Mode: theme.ModeAuto, NeutralColor: "zinc", DisableAnimations: true}).Config
	tester := rendertest.New(t, func() {
		palette := theme.Begin(func() nui.AppConfig { return config })
		WindowFrame{}.BuildPage(palette, func(controls nui.Theme) {
			nui.Button(controls, "Action", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral}).Style(s.Margin(10), s.Width(120))
		})
	}, 180, 70)
	if err := tester.Hover("Action"); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true, false} {
		tester.SetDark(dark)
		rendertest.SettleTheme(tester)
		tokens := config.Light
		if dark {
			tokens = config.Dark
		}
		frame := tester.Image()
		if got := frame.RGBAAt(2, 2); !sameColor(got, tokens.MutedBackground) {
			t.Fatalf("dark=%v: system frame page %v, want %v", dark, got, tokens.MutedBackground)
		}
		button, ok := tester.Find("Action")
		if !ok || sameColor(frame.RGBAAt(int(button.X+6), int(button.Center().Y)), tokens.MutedBackground) {
			t.Fatalf("dark=%v: button hover disappeared into the page", dark)
		}
	}
}

// bitmapPixelBytes inspects the pinned MyGo bitmap's actual retained CPU pixel
// buffers after painting, including lazily-created mipmaps. Reflection only
// reads slice capacities; it neither mutates MyGo nor depends on unsafe access.
func bitmapPixelBytes(bitmap *ui.Bitmap) int {
	v := reflect.ValueOf(bitmap).Elem()
	bytes := v.FieldByName("img").Elem().FieldByName("Pix").Cap()
	levels := v.FieldByName("levels")
	for i := range levels.Len() {
		bytes += levels.Index(i).Elem().FieldByName("Pix").Cap()
	}
	return bytes
}

func TestAppIconSharesBoundedPixelsAcrossWindows(t *testing.T) {
	icon := AppIcon()
	if icon == nil {
		t.Fatal("application icon failed to decode")
	}
	if w, h := icon.Size(); w <= 0 || h <= 0 || w > 256 || h > 256 {
		t.Fatalf("icon size %dx%d exceeds the shared thumbnail bound", w, h)
	}
	for range 3 {
		tester := rendertest.New(t, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				WindowFrame{Custom: true, Title: func() string { return "FlowLens" }}.Build(nui.Fixed(nui.Light()))
				ui.Image(AppIcon()).Style(s.Width(48), s.Height(48))
			})
		}, 360, 100)
		for _, scale := range []float32{1, 1.5, 2, 4} {
			tester.SetScale(scale)
			tester.Frame()
			_ = tester.Image()
			if got := AppIcon(); got != icon {
				t.Fatal("another window decoded another bitmap")
			}
		}
	}
	bytes := bitmapPixelBytes(icon)
	if bytes < 256*256*4 || bytes >= 512*1024 {
		t.Fatalf("retained bitmap pixels = %d bytes, want base pixels plus mipmaps below 0.5 MiB", bytes)
	}
	t.Logf("shared bitmap retains %d bytes including rendered mipmaps", bytes)
	// Measure the previous full decode with the same display sizes. This
	// isolates pixels from global font/renderer caches and GC sampling noise.
	legacy, err := ui.DecodeBitmap(resources.AppIcon)
	if err != nil {
		t.Fatal(err)
	}
	legacyTester := rendertest.New(t, func() {
		ui.Column().Children(func() {
			ui.Image(legacy).Style(s.Width(18), s.Height(18))
			ui.Image(legacy).Style(s.Width(48), s.Height(48))
		})
	}, 100, 100)
	legacyTester.Frame()
	_ = legacyTester.Image()
	t.Logf("previous full-size bitmap retains %d bytes at the same display sizes", bitmapPixelBytes(legacy))
}

func TestWindowFrameRemainsUsableWithoutAppIcon(t *testing.T) {
	load := appIcon
	appIcon = func() *ui.Bitmap { return nil }
	t.Cleanup(func() { appIcon = load })
	closed := false
	tester := rendertest.New(t, func() {
		WindowFrame{Custom: true, Title: func() string { return "FlowLens" }, Close: func() { closed = true }}.Build(nui.Fixed(nui.Light()))
	}, 360, 80)
	tester.Frame()
	if _, ok := tester.Find("FlowLens"); !ok {
		t.Fatal("missing icon hid the window title")
	}
	if err := tester.Click("Close"); err != nil {
		t.Fatal(err)
	}
	if !closed {
		t.Fatal("missing icon disabled the window controls")
	}
}

func TestRenderAppIcon(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			theme := nui.NewTokens(dark, nui.DefaultPalettes())
			titles := []string{"FlowLens", "Settings", "Software Update"}
			if language == "zh-Hans" {
				titles = []string{"FlowLens", "设置", "软件更新"}
			}
			tester := rendertest.New(t, func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Background)).Children(func() {
					for _, title := range titles {
						WindowFrame{Custom: true, Title: func() string { return title }}.Build(nui.Fixed(theme))
					}
					ui.Image(AppIcon()).Style(s.Width(48), s.Height(48), s.Margin(12))
				})
			}, 360, 180)
			for _, scale := range []float32{1, 1.5, 2, 4} {
				tester.SetScale(scale)
				rendertest.Shoot(t, tester, fmt.Sprintf("app-icon-%s-dark-%t-scale-%g", language, dark, scale))
			}
		}
	}
}

func TestWindowFrameTracksChromeAndControlBounds(t *testing.T) {
	for _, mac := range []bool{false, true} {
		for _, size := range []int{12, 24} {
			t.Run(fmt.Sprintf("mac-%t-size-%d", mac, size), func(t *testing.T) {
				maximized := false
				f := WindowFrame{Custom: true, MacOS: mac, Title: func() string { return "Settings" }, IsMaximized: func() bool { return maximized }}
				tt := rendertest.New(t, func() {
					palette := nui.App(theme.Resolve(theme.Appearance{AppFontSize: size}).Config)
					ui.Column().Style(s.Width(s.Fill)).Children(func() { f.Build(palette) })
				}, 640, 200)
				tt.SetTitleBar(ui.TitleBar{Height: 48, Left: 40})
				title, ok := tt.Find("Settings")
				if !ok || title.X < 40 || title.Y+title.H > 48 || !tt.DragRegionAt(title.Center()) {
					t.Fatalf("title drag bounds %+v", title)
				}
				button, has := tt.Find("Maximize")
				if mac {
					if has || tt.MaximizeButton().W != 0 {
						t.Fatal("duplicate native macOS controls")
					}
					return
				}
				if !has || button.H != 48 || tt.DragRegionAt(button.Center()) || tt.MaximizeButton() != button {
					t.Fatalf("maximize bounds %+v / %+v", button, tt.MaximizeButton())
				}
				maximized = true
				tt.Resize(720, 240)
				if _, ok := tt.Find("Restore"); !ok {
					t.Fatal("maximize action did not follow native resize")
				}
			})
		}
	}
}
