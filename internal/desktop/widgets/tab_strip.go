package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// TabStripOptions configures a TabStrip.
type TabStripOptions struct {
	// Label names the tabs for assistive technology.
	Label func() string
	// PaddingX insets the tabs from the strip's edges; the border still runs
	// the strip's full width.
	PaddingX float32
	// Trailing builds what sits at the strip's end, such as response chips.
	Trailing func()
	// OnChange reports a user choice. Programmatic changes are silent.
	OnChange func(id string)
	// Disabled freezes tab input without dimming or disabling trailing actions.
	Disabled func() bool
}

// TabStrip is a row of underlined tabs whose bottom border runs across the
// whole strip, as FlowLens 1.0.5 drew request and response tabs, rather than
// only under the tabs. The tabs scroll sideways when they overflow, with the
// wheel too, and trailing content stays at the end.
func TabStrip[I ui.ListValue[nui.TabItem]](theme nui.Theme, value *ui.Signal[string], items I, o TabStripOptions) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Stretch), s.Gap(8), s.Padding(0, o.PaddingX, 0, o.PaddingX))
	row.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Label("tab-strip")
	row.Children(func() {
		// The tabs reach 1 px into the row's border, so the active underline
		// covers it, as Nuxt's indicator covers its list's border.
		strip := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Margin(0, 0, -1, 0)).Key("strip").Scrollbars(false).
			Disabled(func() bool { return o.Disabled != nil && o.Disabled() }).DimDisabled(false)
		WheelScroll(strip).Children(func() {
			nui.Tabs(theme, value, items, func() nui.TabsOptions {
				options := nui.TabsOptions{Content: nui.Set(false), Underline: true, OnChange: o.OnChange,
					Decoration: nui.Decoration{Slots: nui.Slots{nui.List: s.BorderColor(s.Transparent)}}}
				if o.Label != nil {
					options.Label = o.Label()
				}
				return options
			})
		})
		if o.Trailing != nil {
			ui.Row().Key("trailing").Style(s.NoShrink(true), s.Align(s.Center), s.Gap(4)).Children(o.Trailing)
		}
	})
	return row
}
