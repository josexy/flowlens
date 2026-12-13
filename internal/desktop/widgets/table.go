package widgets

import (
	"maps"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// TableRowHeight is the fixed row height shared by the table and its
// scroll restoration and secondary-click targets.
func TableRowHeight(t nui.Tokens) float32 { return max(float32(28), t.Native().FontSize*1.5+6) }

// Table fills a pane and exposes the native table for navigation, column
// gestures and context menus. Items and selection use the same domain keys.
// The signals lent through options must remain stable for this mount.
func Table[T any, K nui.TableKey, I ui.ListValue[T]](theme nui.Theme, items I, key func(T) K, columns []nui.TableColumn[T], options func() nui.KeyedTableOptions[K]) *ui.TableElement[T, K] {
	palette := theme.Derive(func(t nui.Tokens) nui.Tokens { t.BorderAccented = t.Border; return t })
	props := ui.NewMemoFunc(func() nui.KeyedTableOptions[K] {
		o := options()
		native := palette.Get().Native()
		o.RowHeight = TableRowHeight(palette.Get())
		slots := make(nui.Slots, len(o.Slots)+3)
		maps.Copy(slots, o.Slots)
		// The pane owns the frame. Nuxt draws its own border as an inset shadow.
		slots[nui.Root] = s.Of(slots[nui.Root], s.Width(s.Fill), s.Height(s.Fill), s.BorderWidth(0), s.Shadow(s.BoxShadow{}), s.Radius(0))
		// Extend cell backgrounds through the table's horizontal padding.
		x := max(native.Spacing, native.FontSize*4/14) * 2.5
		slots[nui.Item] = s.Of(s.Grow(1), s.AlignSelf(s.Stretch), s.Margin(0, -x), s.Padding(0, x), slots[nui.Item])
		slots[nui.SeparatorSlot] = s.Background(s.Transparent)
		o.Slots = slots
		return o
	}, nil)
	table := nui.Table(palette, items, key, columns, props.Get)
	// Nuxt's separator spans one DIP. Keep the original one-device-pixel
	// divider at the bottom of the native eight-spacing-unit header.
	table.Children(func() {
		ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Height(1), s.Top(func() float32 {
			n := palette.Get().Native()
			return 8 * max(n.Spacing, n.FontSize*4/14)
		})).Draw(func(p *ui.Painter, r ui.Rect) {
			r.H = 1 / p.Scale()
			p.Fill(r, palette.Peek().Border, 0)
		})
	})
	return table.Table
}
