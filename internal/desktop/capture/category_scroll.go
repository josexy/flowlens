package capture

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// categoryViewport holds only the last geometry. Its mount owns the elements.
type categoryViewport struct {
	bounds         func() ui.Rect
	viewportHeight float32
}

type categoryLayout struct {
	frame, outer, list ui.Element
	inner              *ui.ScrollState
	align              func(int, s.Alignment, ...ui.Animation)
	rowHeight          func() float32
	size               *categoryViewport
	offset             float32
	keyboard           bool
}

func (p *categoryLayout) ContentSize() (float32, float32) { return 0, 0 }

func (p *categoryLayout) Place(width, height float32) {
	shown := p.frame.Shown() // Reposition on every change to the visible clip.
	rect, viewport := p.frame.LayoutBounds(), p.outer.LayoutBounds()
	rowHeight := ui.Untrack(p.rowHeight)
	// Place on a whole-row boundary and let the outer clip handle
	// partial rows. The native list can take this index before layout,
	// even on the first frame after the sidebar returns.
	limit := min(height, max(float32(32), viewport.H))
	y := max(float32(0), viewport.Y-rect.Y)
	if !shown.Empty() {
		y = shown.Y
	}
	index := int(min(y, max(float32(0), height-limit)) / rowHeight)
	y = float32(index) * rowHeight
	limit = min(height-y, limit+rowHeight)
	p.size.viewportHeight = limit
	if p.offset != y {
		p.offset = y
		p.align(index, s.Start)
	}
	p.list.Place(0, y, width, limit)
}

// Keep one scroll range across all accordion sections. The lists and tree
// use KeepOffset so a data change cannot move their top row independently
// of the outer offset. Clip any overscan to its own section.
func (v *categoryViewport) build(theme nui.Theme, outer ui.Element, scroll *ui.ScrollState, count func() int, content func() (ui.Element, func(int, s.Alignment, ...ui.Animation))) {
	c := ui.Current()
	rowHeight := func() float32 { return apptheme.TextSize(c, 20) + 12*theme.Get().Density }
	height := func() float32 { return float32(max(1, count())) * rowHeight() }
	p := &categoryLayout{outer: outer, inner: ui.NewScrollState(), size: v, offset: -1, rowHeight: rowHeight}
	p.frame = ui.Box().Style(s.Width(s.Fill), s.Height(height), s.NoShrink(true), s.Overflow(s.Clip)).Placer(p)
	v.bounds = p.frame.LayoutBounds
	p.frame.Children(func() { p.list, p.align = content(); p.list.TrackScroll(p.inner).Scrollbars(false) })
	p.list.OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.DY == 0 || ev.Mods&(ui.Ctrl|ui.Super|ui.Shift) != 0 {
			return false
		}
		scroll.ScrollTo(0, min(scroll.MaxY(), max(float32(0), scroll.Y()+ev.DY)))
		return true
	})
	p.list.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputKeyDown {
			p.keyboard = true
		}
		if ev.Kind == ui.InputPointerDown {
			p.keyboard = false
		}
	})
	ui.Watch(p.inner.Y, func(y, _ float32) {
		if !p.keyboard || !p.list.FocusWithin() || math.Abs(float64(y-p.offset)) < 0.05 {
			return
		}
		p.keyboard = false
		origin := p.frame.LayoutBounds().Y - outer.LayoutBounds().Y + scroll.Y()
		scroll.ScrollTo(0, max(float32(0), origin+y))
	})
	ui.OnCleanup(func() { *v = categoryViewport{} })
}

func categoryIcon(theme nui.Theme, icon *ui.SVG) {
	ui.Icon(icon).Style(appthemeSize(20), s.NoShrink(true), s.TextColor(func() s.Color { return theme.Get().Muted }))
}

func appthemeSize(size float32) s.Attr {
	c := ui.Current()
	return s.Dynamic(func() s.Attr { x := apptheme.TextSize(c, size); return s.Of(s.Width(x), s.Height(x)) })
}

func categoryLabel(label string) {
	ui.Text(label).Style(apptheme.FontSize(14), s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true))
}

// The list cursor is independent of the applied multi-selection. Filtering
// choices may move the cursor without removing hidden checks.
func categoryList[T any](theme nui.Theme, outer ui.Element, scroll *ui.ScrollState, v *categoryViewport, label func() string, items func() []T, active *ui.Signal[string], selected *ui.Set[string], key, text func(T) string, toggle func(string), icon func(T)) *ui.ListElement[T, string] {
	c := ui.Current()
	var list *ui.ListElement[T, string]
	ui.WatchFunc(items, func(rows, _ []T) {
		for _, item := range rows {
			if key(item) == active.Peek() {
				return
			}
		}
		if len(rows) > 0 {
			active.Set(key(rows[0]))
		} else {
			active.Set("")
		}
	}, nil)
	v.build(theme, outer, scroll, func() int { return len(items()) }, func() (ui.Element, func(int, s.Alignment, ...ui.Animation)) {
		list = ui.List(items, key, func(item T, r ui.ListRow) {
			id := key(item)
			chosen := func() bool { return selected.Has(id) }
			widgets.RowSelection(list.Element, r, chosen)
			row := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Align(s.Center), s.Radius(6),
				theme.Style(func(t nui.Tokens) s.Attr {
					fg, bg, ring := t.Text, s.Transparent, s.Transparent
					if r.Selected() {
						fg, bg = t.Highlighted, t.Elevated.Alpha(.5)
						if list.FocusVisible() {
							ring = t.Primary
						}
					}
					return s.Of(s.Padding(0, 6*t.Density-1), s.Gap(6*t.Density), s.TextColor(fg),
						s.BorderWidth(1), s.BorderColor(ring), s.Background(bg))
				}))
			row.OnHover(func(hovered bool) {
				if hovered {
					active.Set(id)
				}
			})
			row.OnClick(func() {
				list.Focus(ui.FocusOptions{PreventScroll: true})
				active.Set(id)
				toggle(id)
			}).Children(func() {
				icon(item)
				categoryLabel(text(item))
				ui.Show(chosen, func() {
					ui.Icon(lucide.Check()).Style(appthemeSize(16), s.NoShrink(true), s.TextColor(func() s.Color { return theme.Get().Primary }))
				})
			})
		}).Select(active).RowLabel(text).Label(func() string { return locales.CategoryTitle() + ": " + label() })
		list.KeepOffset(true).SelectionColor(s.Transparent)
		list.Multiselectable(true)
		ui.Watch(func() float32 { return apptheme.TextSize(c, 20) + 12*theme.Get().Density }, func(h, _ float32) { list.RowHeight(h) })
		list.OnActivate(func(item T) { toggle(key(item)) })
		list.OnShortcut(0, ui.KeySpace, func() {
			if id := active.Peek(); id != "" {
				toggle(id)
			}
		})
		return list.Element, list.ScrollTo
	})
	return list
}
