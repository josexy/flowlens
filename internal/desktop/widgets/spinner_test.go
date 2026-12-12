package widgets

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/theme"
)

func TestSpinnerFollowsAnimationPreference(t *testing.T) {
	for _, mode := range []string{theme.ModeLight, theme.ModeDark} {
		t.Run(mode, func(t *testing.T) {
			config := theme.Resolve(theme.Appearance{Mode: mode}).Config
			cfg := ui.NewSignalFunc(config, nil)
			tester := rendertest.New(t, func() {
				palette := theme.Begin(cfg.Get)

				Spinner(palette).Style(s.Width(24), s.Height(24), s.TextColor(func() s.Color { return palette.Get().Primary })).Label("Loading")
			}, 100, 100)
			tester.SetPreferences(ui.Preferences{ReduceMotion: true})
			before := slices.Clone(tester.Image().Pix)
			tester.Advance(110 * time.Millisecond)
			if bytes.Equal(before, tester.Image().Pix) {
				t.Fatal("reduced motion must retain the loading animation")
			}
			bounds, _ := tester.Find("Loading")
			config.DisableAnimations = true
			cfg.Set(config)
			tester.Frame()
			if _, ok := tester.AccessByRole(ui.RoleProgress, "Loading"); !ok {
				t.Fatal("static loading status is missing from accessibility")
			}
			if staticBounds, _ := tester.Find("Loading"); staticBounds != bounds {
				t.Fatal("disabling motion changed the loading indicator's size")
			}
			before = slices.Clone(tester.Image().Pix)
			tester.Advance(time.Second)
			if !bytes.Equal(before, tester.Image().Pix) || tester.FrameRequested() {
				t.Fatal("disabled loading indicator still animates")
			}
			config.DisableAnimations = false
			cfg.Set(config)
			tester.Frame()
			before = slices.Clone(tester.Image().Pix)
			tester.Advance(110 * time.Millisecond)
			if bytes.Equal(before, tester.Image().Pix) {
				t.Fatal("loading animation did not resume")
			}
		})
	}
}
