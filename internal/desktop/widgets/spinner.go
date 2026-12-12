package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Spinner keeps the loading status visible when animations are disabled.
func Spinner(theme nui.Theme) ui.Element {
	side := func() float32 { return theme.Get().FontSize * 1.25 }
	return ui.Box().Style(s.Width(side), s.Height(side), s.NoShrink(true)).Role(ui.RoleProgress).Range(0, 1, float64(-1)).Children(func() {
		ui.Show(func() bool { return theme.Get().Motion.Disabled }, func() {
			ui.Icon(lucide.LoaderCircle()).Style(s.Width(s.Fill), s.Height(s.Fill))
		}, func() {
			ui.Spinner().Role(ui.RoleNone).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	})
}
