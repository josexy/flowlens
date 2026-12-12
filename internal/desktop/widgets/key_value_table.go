package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// KeyValue is one row of a KeyValueTable.
type KeyValue struct {
	Key, Value string
}

// KeyValueTable shows rows in the order given, keeping duplicates, casing, and
// empty values. Text can be selected and copied.
func KeyValueTable(theme nui.Theme, rows []KeyValue) ui.Element {
	border := s.BorderColor(func() s.Color { return theme.Get().Border })
	body := s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(14), s.LineHeight(1.45), s.TextColor(func() s.Color { return theme.Get().Text }))
	return ui.Column().Style(s.Width(s.Fill), s.BorderWidth(1), border, s.Background(func() s.Color { return theme.Get().Background }), s.Overflow(s.Clip)).Children(func() {
		for index, row := range rows {
			line := ui.Row().Style(s.Width(s.Fill), s.MinHeight(32), s.Align(s.Stretch),
				theme.Style(func(t nui.Tokens) s.Attr { return s.Hover(s.Background(t.Elevated)) }))
			line.Children(func() {
				var top float32
				if index > 0 {
					top = 1
				}
				ui.Row().Style(s.Basis(s.Percent(50)), s.Grow(0), s.NoShrink(true), s.MinWidth(0), s.Align(s.Center), s.Padding(4, 8), border, s.BorderWidth(top, 1, 0, 0)).Children(func() {
					ui.Text(row.Key).Style(body, s.FontWeight(500)).Selectable()
				})
				ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Padding(4, 8), border, s.BorderWidth(top, 0, 0, 0)).Children(func() {
					ui.Text(row.Value).Style(body).Selectable()
				})
			})
		}
	})
}
