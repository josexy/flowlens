package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// EmptyState is the borderless, small empty state the panes share: an icon,
// a title and an optional description, centered where nothing is to show.
func EmptyState(theme nui.Theme, options func() nui.EmptyOptions) ui.Element {
	text := s.Of(apptheme.FontSize(14), s.LineHeight(20.0/14))
	slots := nui.Slots{
		nui.Root:        s.Of(s.Padding(16), s.Gap(12)),
		nui.Header:      s.Gap(6),
		nui.Label:       text,
		nui.Description: text,
	}
	return nui.Empty(theme, func() nui.EmptyOptions {
		o := options()
		o.Variant, o.Size, o.Slots = nui.None, nui.SM, slots
		return o
	})
}
