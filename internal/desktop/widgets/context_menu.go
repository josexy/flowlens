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

// SwatchMenuItem uses the menu's leading avatar so Nuxt measures the swatch
// and label together. A custom Build would force the wider custom-row minimum.
func SwatchMenuItem(id, label, color string, onSelect func()) nui.MenuItem {
	return nui.MenuItem{
		ID: id, Label: label, OnSelect: onSelect, Avatar: &nui.AvatarOptions{},
		Decoration: nui.Decoration{Slots: nui.Slots{
			nui.Leading: s.Of(s.Size(12), s.Margin(0, 4), s.Background(s.Hex(color)),
				s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, 0.2))),
		}},
	}
}
