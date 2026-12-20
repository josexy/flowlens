package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// MutedPage gives a window or embedded panel a muted background and keeps
// neutral badges and button hovers distinct from it.
func MutedPage(theme nui.Theme, content func(controls nui.Theme)) ui.Element {
	controls := theme.Derive(func(t nui.Tokens) nui.Tokens {
		if !t.HighContrast && t.Elevated == t.MutedBackground {
			t.Elevated = t.Accented
		}
		return t
	})
	return ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return theme.Get().MutedBackground })).Children(func() {
		content(controls)
	})
}

// PaneToolbar keeps the content at the same height across traffic and editor tabs.
func PaneToolbar(leading, actions func()) {
	c := ui.Current()
	// Fit one line of pill tabs, their padding, and 2 DIP above and below.
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(func() float32 { return apptheme.TextSize(c, 16) + 16 }), s.Align(s.Center), s.Justify(s.End), s.Gap(6), s.Padding(2, 8)).Children(func() {
		if leading != nil {
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(leading)
		}
		if actions != nil {
			ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(4)).Children(actions)
		}
	})
}

// PaneTitle builds a toolbar with a text label before the actions.
func PaneTitle[T ui.StringValue](theme nui.Theme, title T, actions func()) {
	PaneToolbar(func() {
		ui.Text(title).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
	}, actions)
}

// PaneContent fills the space below a toolbar with common side and bottom insets.
func PaneContent(content func()) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(0, 8, 8, 8)).Children(content)
}

// PaneWarning shows a notice below the content so it does not shift its top edge.
func PaneWarning(theme nui.Theme, message func() string) {
	ui.Show(func() bool { return message() != "" }, func() {
		ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, 8, 6, 8)).Children(func() {
			nui.Alert(theme, func() nui.AlertOptions {
				return nui.AlertOptions{Description: message(), Color: nui.Warning, Variant: nui.Soft, Icon: lucide.TriangleAlert()}
			})
		})
	})
}
