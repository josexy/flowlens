package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// ContextMenu belongs to the mounted anchor. Descriptors read current
// targets only while open. The native trigger handles right click and Shift+F10.
func ContextMenu(theme nui.Theme, anchor ui.Element, open *ui.Signal[bool], build func() []nui.MenuItem, options func() nui.MenuOptions) {
	if open == nil {
		open = ui.NewSignal(false)
	}
	ui.OnCleanup(func() { open.Set(false) })
	size := ui.Current().Size()
	items := ui.NewMemoFunc(func() []nui.MenuItem {
		if !open.Get() {
			return nil
		}
		return build()
	}, nil)
	ui.Watch(func() bool { return open.Get() && len(items.Get()) == 0 }, func(empty, _ bool) {
		if empty {
			open.Set(false)
		}
	})
	nui.ContextMenu(theme, anchor, open, items, func() nui.MenuOptions {
		var o nui.MenuOptions
		if options != nil {
			o = options()
		}
		if !o.MaxHeight.Set {
			o.MaxHeight = nui.Set(max(float32(0), size.Get().Height-24))
		}
		return o
	})
}

// DropdownMenu lets Nuxt own the click and keyboard trigger, including
// opening directly on the last choice with ArrowUp.
func DropdownMenu(theme nui.Theme, anchor ui.Element, open *ui.Signal[bool], build func() []nui.MenuItem, options func() nui.MenuOptions) {
	if open != nil {
		ui.OnCleanup(func() { open.Set(false) })
	}
	if options == nil {
		options = func() nui.MenuOptions { return nui.MenuOptions{} }
	}
	nui.DropdownMenu(theme, anchor, open, build, options)
}

// MenuSeparator is a separator of a menu, which needs an ID of its own.
func MenuSeparator(id string) nui.MenuItem {
	return nui.MenuItem{ID: id, Kind: nui.MenuSeparator}
}

// Menu icons are 20 DIP at the menus' MD size, and a swatch 12 DIP across.
const (
	menuIconSize   float32 = 20
	menuSwatchSize float32 = 12
)

// SwatchMenuItem is a menu item led by a round swatch of color, a hex as
// #ef4444, as 1.0.5 drew a highlight color: 12 DIP across with a 1 DIP
// outline of 20% black, where an item's icon goes. An item's Icon takes the
// color of its text, so the swatch is drawn rather than given as one.
func SwatchMenuItem(id, label, color string, onSelect func()) nui.MenuItem {
	return nui.MenuItem{ID: id, Label: label, OnSelect: onSelect, Decoration: nui.Decoration{Slots: nui.Slots{
		nui.Body: s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5)),
	}}, Build: func(_ nui.Theme) {
		ui.Box().Style(s.Width(menuIconSize), s.Height(menuIconSize), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Box().Style(s.Width(menuSwatchSize), s.Height(menuSwatchSize), s.Radius(menuSwatchSize/2),
				s.Background(s.Hex(color)), s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, 0.2))).Label("swatch " + color)
		})
		ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
	}}
}
