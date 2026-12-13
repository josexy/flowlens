package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// RowSelection reports the actual choice when a list uses Select for its
// keyboard cursor. MyGo also publishes the cursor as selected when it moves
// or the list gains focus, even if the underlying choice hasn't changed.
func RowSelection(list ui.Element, r ui.ListRow, selected func() bool) {
	ui.Effect(func() {
		if r.Selected() {
			list.FocusWithin()
		}
		chosen := selected()
		r.Element().Checked(chosen).AccessSelected(chosen)
	})
}

// TreeRow gives a virtual TreeBase row Nuxt's nested guides and inset surface.
func TreeRow(theme nui.Theme, tree ui.Element, r ui.TreeRow, selected func() bool) ui.Element {
	RowSelection(tree, r.ListRow, selected)
	item := r.Element()
	const indent, guideInset = 26, 6
	depth := r.Depth()
	if depth > 0 {
		ui.Effect(func() { theme.Get(); item.Repaint() })
		item.Draw(func(p *ui.Painter, bounds ui.Rect) {
			t := theme.Peek()
			for level := range depth {
				offset := float32((level+1)*indent-guideInset) * t.Density
				if offset >= bounds.W {
					break
				}
				p.Fill(ui.Rect{X: bounds.X + offset, Y: bounds.Y, W: 1, H: bounds.H}, t.Border, 0)
			}
		})
	}
	return ui.Row().Style(s.Grow(1), s.Basis(0), s.AlignSelf(s.Stretch), s.MinWidth(0), s.Align(s.Center),
		s.MarginY(1), s.Gap(6), s.Padding(0, 7), s.Radius(6), s.BorderWidth(1),
		theme.Style(func(t nui.Tokens) s.Attr {
			ring := s.Transparent
			if r.Selected() && tree.FocusVisible() {
				ring = t.Primary
			}
			colors := s.Of(s.TextColor(t.Text), s.Hover(s.TextColor(t.Highlighted), s.Background(t.Elevated.Alpha(.5))))
			if selected() {
				colors = s.Of(s.TextColor(t.Primary), s.Background(t.Elevated))
			}
			return s.Of(s.MarginStart(float32(depth*indent)*t.Density), s.BorderColor(ring), colors)
		}))
}

// TreeChevron is the trailing disclosure for a branch. Its caller decides
// whether expanding also changes selection.
func TreeChevron(r ui.TreeRow) ui.Element {
	c := ui.Current()
	size := func() float32 { return apptheme.TextSize(c, 20) }
	return ui.Icon(lucide.ChevronDown()).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Rotate(func() float32 {
		if r.Expanded() {
			return 180
		}
		return 0
	}))
}
