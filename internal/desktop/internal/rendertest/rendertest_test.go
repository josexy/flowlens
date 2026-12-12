package rendertest

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/keytest"
	"github.com/josexy/flowlens/internal/desktop/internal/menutest"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func view() {
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.RGB(30, 60, 90))).Children(func() { ui.Text("render") })
}

func TestShootIsOffWithoutDirectory(t *testing.T) {
	t.Setenv(EnvDir, "")
	tester := New(t, view, 200, 100)
	if path := Shoot(t, tester, "off"); path != "" {
		t.Fatalf("path = %q, want none", path)
	}
	if paths := ShootThemes(t, tester, "off", func(bool) { t.Fatal("setDark called while off") }); paths != nil {
		t.Fatalf("paths = %v", paths)
	}
}

func TestShootThemesWritesTwoImages(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvDir, dir)
	config := nui.DefaultApp()
	interval := ui.NewSignal("2s")
	items := []nui.Option[string]{{Value: "2s", Label: "2s"}}
	tester := New(t, func() {
		palette := nui.App(config)
		nui.Select(palette, interval, items, nui.SelectOptions{Label: "Interval"}).Style(s.Width(140))
	}, 200, 100)
	var modes []bool
	paths := ShootThemes(t, tester, "probe/view", func(dark bool) {
		modes = append(modes, dark)
		tester.SetDark(dark)
	})
	if len(paths) != 2 || filepath.Base(paths[0]) != "probe-view-light.png" || filepath.Base(paths[1]) != "probe-view-dark.png" {
		t.Fatalf("paths = %v", paths)
	}
	for index, palette := range []nui.Tokens{config.Light, config.Dark} {
		img, err := os.Open(paths[index])
		if err != nil {
			t.Fatal(err)
		}
		frame, err := png.Decode(img)
		_ = img.Close()
		if err != nil {
			t.Fatal(err)
		}
		background := palette.Background
		want := color.RGBA{R: background.R, G: background.G, B: background.B, A: background.A}
		// The middle of the Select falls between its label and chevron.
		if got := color.RGBAModel.Convert(frame.At(70, 16)); got != want {
			t.Errorf("%s: Select background %v, want %v", paths[index], got, want)
		}
	}
	if len(modes) != 3 || modes[0] || !modes[1] || modes[2] {
		t.Fatalf("modes = %v, want light, dark, then back to light", modes)
	}
}

func TestRequireTooltipHovers(t *testing.T) {
	config := nui.DefaultApp()
	tester := New(t, func() {
		theme := nui.App(config)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(40)).Children(func() {
			button := nui.Button(theme, "", nui.ButtonOptions{Square: true, Leading: lucide.Copy(), AccessibleLabel: "Copy it"})
			nui.Tooltip(theme, button, "Copy the thing", nui.TooltipOptions{})
		})
	}, 400, 300)
	if tester.HasText("Copy the thing") {
		t.Fatal("tooltip shown before hovering")
	}
	RequireTooltip(t, tester, "Copy it", "Copy the thing")
}

func TestRequireTooltipNeedsATooltip(t *testing.T) {
	config := nui.DefaultApp()
	tester := New(t, func() {
		theme := nui.App(config)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(40)).Children(func() {
			nui.Button(theme, "", nui.ButtonOptions{Square: true, Leading: lucide.Copy(), AccessibleLabel: "Copy it"})
		})
	}, 400, 300)
	probe := &failureProbe{TB: t}
	func() {
		defer func() { _ = recover() }()
		RequireTooltip(probe, tester, "Copy it", "Copy it")
	}()
	if !probe.failed {
		t.Fatal("a control without a tooltip passed")
	}
}

type failureProbe struct {
	testing.TB
	failed bool
}

func (p *failureProbe) Helper() {}
func (p *failureProbe) Fatalf(string, ...any) {
	p.failed = true
	panic("stop")
}

func TestReturningMenuAnchor(t *testing.T) {
	for _, name := range []string{"first", "next"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ui.TakeTurn(t)
			visible := ui.NewSignal(true)
			calls, disposed := 0, 0
			tester := New(t, func() {
				palette := nui.App(nui.DefaultApp())
				ui.Show(visible, func() {
					ui.OnCleanup(func() { disposed++ })
					button := nui.Button(palette, "Options", nui.ButtonOptions{})
					nui.ContextMenu(palette, button, ui.NewSignal(false), []nui.MenuItem{
						{ID: "copy", Label: "Copy", OnSelect: func() { calls++ }},
					}, nui.MenuOptions{})
				})
			}, 480, 320)
			settle := func() { tester.Frame(); tester.Advance(time.Second) }
			keytest.TabTo(t, tester, "Options")
			if err := menutest.Open(tester, settle, "Options"); err != nil {
				t.Fatal(err)
			}
			visible.Set(false)
			settle()
			if disposed != 1 || menutest.Shown(tester) || calls != 0 {
				t.Fatal("retired anchor left its menu active")
			}
			visible.Set(true)
			settle()
			keytest.TabTo(t, tester, "Options")
			if err := menutest.Open(tester, settle, "Options"); err != nil {
				t.Fatal(err)
			}
			if err := menutest.Choose(tester, settle, "Copy"); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("actions %d", calls)
			}
		})
	}
}
