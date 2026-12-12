package theme

import (
	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Begin installs the window's appearance once. MyGo handles monitor DPI.
// Use zoom for the separate desktop text scale so fixed geometry and editors
// grow too. Nuxt will multiply the token text scale by this preference itself.
func Begin(config func() nui.AppConfig) nui.Theme {
	c := ui.Current()
	scale := ui.NewMemo(func() float32 {
		if z := c.Preferences().TextScale; z > 0 {
			return z
		}
		return 1
	})
	ui.Watch(scale.Get, func(z, _ float32) { c.SetZoom(z) })
	palette := nui.App(func() nui.AppConfig {
		cfg := config()
		for _, t := range []*nui.Tokens{&cfg.Light, &cfg.Dark} {
			if t.TextScale <= 0 {
				t.TextScale = 1
			}
			t.TextScale /= scale.Get()
		}
		return cfg
	})
	// Native transitions can already be running when a preview or system
	// theme changes. Suppress the transition in the frame that applies it.
	ui.Watch(func() *ui.Theme { return c.Theme() }, func(_, _ *ui.Theme) {
		if palette.Peek().Motion.Disabled {
			c.DisableAnimations()
		}
	})
	return palette
}
