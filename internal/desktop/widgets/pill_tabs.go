package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// PillTabs sizes each tab to its own label in a horizontally scrolling strip.
func PillTabs[I ui.ListValue[nui.TabItem]](theme nui.Theme, value *ui.Signal[string], items I, label func() string) ui.Element {
	slots := nui.Slots{
		nui.List:    s.Of(s.Padding(2), s.Radius(6)),
		nui.Trigger: s.Of(s.Grow(0), s.Padding(3, 6), s.Radius(4)),
	}
	return nui.Tabs(theme, value, items, func() nui.TabsOptions {
		return nui.TabsOptions{Size: nui.XS, Label: label(), Content: nui.Set(false), Decoration: nui.Decoration{Slots: slots}}
	}).Style(s.NoShrink(true))
}
