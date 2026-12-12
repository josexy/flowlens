package theme

import (
	"image/color"
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestWindowBordersRemainVisibleAcrossThemeChanges(t *testing.T) {
	for _, name := range neutralColors {
		t.Run(name, func(t *testing.T) {
			config := Resolve(Appearance{Mode: ModeAuto, NeutralColor: name}).Config
			var palette nui.Theme
			tester := rendertest.New(t, func() {
				palette = Begin(func() nui.AppConfig { return config })
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10), s.Gap(10), palette.Style(func(t nui.Tokens) s.Attr { return s.Background(t.Background) })).Children(func() {
					for _, surface := range []struct {
						name  string
						color func(nui.Tokens) s.Color
					}{
						{"background", func(t nui.Tokens) s.Color { return t.Background }},
						{"muted", func(t nui.Tokens) s.Color { return t.MutedBackground }},
						{"elevated", func(t nui.Tokens) s.Color { return t.Elevated }},
					} {
						ui.Box().Style(s.Width(120), s.Height(40), palette.Style(func(t nui.Tokens) s.Attr {
							return s.Of(s.BorderWidth(1), s.BorderColor(t.Border), s.Background(surface.color(t)))
						})).Label(surface.name)
					}
					nui.Badge(palette, "404", nui.BadgeOptions{Color: nui.Warning, Variant: nui.Soft}).Label("status")
				})
			}, 160, 220)
			for _, dark := range []bool{false, true, false} {
				tester.SetDark(dark)
				rendertest.SettleTheme(tester)
				applied := palette.Peek()
				if applied.Dark != dark {
					t.Fatalf("theme did not switch: dark=%v, want %v", applied.Dark, dark)
				}
				if !dark && applied.Border != nui.NewTokens(false, applied.Palettes).Border {
					t.Fatal("light border changed")
				}
				frame := tester.Image()
				badge, ok := tester.Find("status")
				if !ok || badge.W == 0 || badge.H == 0 {
					t.Fatal("missing status badge")
				}
				if frame.RGBAAt(int(badge.X+3), int(badge.Center().Y)) == frame.RGBAAt(1, 1) {
					t.Fatal("status badge lost its tint")
				}
				border := applied.Border
				want := color.RGBA{R: border.R, G: border.G, B: border.B, A: border.A}
				for _, surface := range []string{"background", "muted", "elevated"} {
					rect, ok := tester.Find(surface)
					if !ok {
						t.Fatalf("missing %s surface", surface)
					}
					x, y := int(rect.X), int(rect.Y+rect.H/2)
					if got := frame.RGBAAt(x, y); got != want {
						t.Errorf("dark=%v %s border is %v, want %v", dark, surface, got, want)
					}
					if frame.RGBAAt(x, y) == frame.RGBAAt(x+2, y) {
						t.Errorf("dark=%v: border disappears into %s surface", dark, surface)
					}
				}
			}
		})
	}
}

func TestWindowAnimationPreference(t *testing.T) {
	for _, mode := range []string{ModeLight, ModeDark} {
		t.Run(mode, func(t *testing.T) {
			config := ui.NewSignalFunc(Resolve(Appearance{Mode: mode}).Config, nil)
			goal, open := ui.NewSignal(float32(0)), ui.NewSignal(false)
			var shown *ui.Animated
			var applied nui.Theme
			tester := rendertest.New(t, func() {
				applied = Begin(config.Get)
				shown = ui.AnimateTo(goal.Get, ui.Animation{Duration: time.Second})
				ui.Box().Style(s.Width(10), s.Height(10), ui.LivePose(ui.AnimatedPose{X: shown}))
				nui.Modal(applied, open, nui.ModalOptions{Title: "Dialog"}, func(nui.Theme) {
					ui.Text("Dialog content")
				})
			}, 600, 400)
			goal.Set(100)
			open.Set(true)
			tester.Frame()
			tester.Advance(50 * time.Millisecond)
			if v := shown.Peek(); v <= 0 || v >= goal.Peek() {
				t.Fatalf("native animation did not start: %v", v)
			}
			saved := config.Peek()
			preview := saved
			preview.DisableAnimations = true
			config.Set(preview)
			open.Set(false)
			goal.Set(200)
			tester.Frame()
			if !applied.Peek().Motion.Disabled || shown.Peek() != goal.Peek() || tester.HasText("Dialog content") || tester.FrameRequested() {
				t.Fatalf("disabling animations left native motion at %v, modal=%v pending=%v", shown.Peek(), tester.HasText("Dialog content"), tester.FrameRequested())
			}
			open.Set(true)
			tester.Frame()
			if !tester.HasText("Dialog content") || tester.FrameRequested() {
				t.Fatal("modal did not reopen immediately with animation disabled")
			}
			open.Set(false)
			tester.Frame()
			config.Set(saved)
			goal.Set(300)
			tester.Frame()
			tester.Advance(50 * time.Millisecond)
			if v := shown.Peek(); applied.Peek().Motion.Disabled || v <= 200 || v >= goal.Peek() {
				t.Fatalf("native motion did not resume: %v", v)
			}
			tester.Advance(time.Second)
			if shown.Peek() != goal.Peek() || tester.FrameRequested() {
				t.Fatal("resumed animation did not finish")
			}
			tester.SetPreferences(ui.Preferences{ReduceMotion: true})
			if !applied.Peek().Motion.Reduce || applied.Peek().Motion.Disabled {
				t.Fatal("system reduced motion must remain distinct from disabling animations")
			}
		})
	}
}

func TestWindowTextScaleKeepsControlsAndGeometryTogether(t *testing.T) {
	config := Resolve(Appearance{}).Config
	for _, name := range []string{"open", "reopen"} {
		t.Run(name, func(t *testing.T) {
			var applied nui.Theme
			tester := rendertest.New(t, func() {
				applied = Begin(func() nui.AppConfig { return config })
				ui.Column().Children(func() {
					ui.Box().Style(s.Width(52), s.Height(38)).Label("fixed geometry")
					nui.Button(applied, "control", nui.ButtonOptions{})
				})
			}, 800, 600)
			tester.SetPreferences(ui.Preferences{TextScale: 1, ReduceMotion: true})
			tester.Frame()
			baseline, _ := tester.Find("control")
			for _, dpi := range []float32{1, 1.5, 2, 1} {
				tester.SetScale(dpi)
				for _, scale := range []float32{1, 1.19, 1.5, 2, 1} {
					contrast := scale == 1.5
					tester.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true, HighContrast: contrast})
					tester.Frame()
					fixed, _ := tester.Find("fixed geometry")
					control, _ := tester.Find("control")
					if math.Abs(float64(fixed.W-52*scale)) > 0.1 || math.Abs(float64(fixed.H-38*scale)) > 0.1 {
						t.Fatalf("DPI %v scale %v geometry %+v", dpi, scale, fixed)
					}
					if math.Abs(float64(control.H-baseline.H*scale)) > 1 {
						t.Fatalf("DPI %v scale %v height %v baseline %v", dpi, scale, control.H, baseline.H)
					}
					tokens := applied.Peek()
					if tokens.HighContrast != contrast || !tokens.Motion.Reduce || math.Abs(float64(tokens.TextScale-1)) > 0.0001 {
						t.Fatalf("preferences lost or double scaling at %v", scale)
					}
					if got := tokens.Native().FontSize * scale; math.Abs(float64(got-14*scale)) > 0.001 {
						t.Fatalf("effective text %v want %v", got, 14*scale)
					}
				}
			}
		})
	}
}

func TestEditorSurvivesPreviewAndRollback(t *testing.T) {
	saved := Resolve(Appearance{Mode: ModeAuto}).Config
	cfg := ui.NewSignalFunc(saved, nil)
	draft := ui.NewSignal("saved")
	var field *ui.TextInputElement
	tester := rendertest.New(t, func() {
		palette := Begin(cfg.Get)
		field = nui.Input(palette, draft, nui.InputOptions{Label: "draft"})
	}, 620, 340)
	tester.Key(0, ui.KeyTab)
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("unsaved")
	tester.Key(ui.Shift, ui.KeyLeft)
	before := field
	cfg.Set(Resolve(Appearance{Mode: ModeDark, AppFontSize: 24, PrimaryColor: "rose", DisableAnimations: true}).Config)
	tester.Frame()
	cfg.Set(saved)
	tester.SetDark(true)
	tester.SetDark(false)
	if a, b := field.TextSelection(); field != before || a != 6 || b != 7 || draft.Peek() != "unsaved" || !tester.Focused("draft") {
		t.Fatalf("lost focused draft or selection %q [%d,%d]", draft.Peek(), a, b)
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	if draft.Peek() != "saved" {
		t.Fatalf("lost undo history %q", draft.Peek())
	}
}
