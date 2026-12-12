package collection

import (
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type nameDialog struct {
	open, busy *ui.Signal[bool]
	name       *ui.Signal[string]
}

func newNameDialog() nameDialog {
	return nameDialog{open: ui.NewSignal(false), busy: ui.NewSignal(false), name: ui.NewSignal("")}
}

func (d *nameDialog) show(name string) {
	d.name.Set(name)
	d.open.Set(true)
}

func (d *nameDialog) options(title string, width float32, label func() string, icon *ui.SVG, invalid func() bool, cancel, submit func()) nui.ModalOptions {
	return nui.ModalOptions{Title: title, Width: nui.Set(width), Dismissible: nui.Set(!d.busy.Get()), Close: &nui.ButtonOptions{Disabled: d.busy.Get()}, OnClose: cancel, Footer: func(palette nui.Theme) {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			nui.Button(palette, locales.CommonCancel, func() nui.ButtonOptions {
				return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Disabled: d.busy.Get()}
			}).DimDisabled(false).OnClick(cancel)
			nui.Button(palette, label, func() nui.ButtonOptions {
				return nui.ButtonOptions{Color: nui.Primary, Leading: icon, Disabled: strings.TrimSpace(d.name.Get()) == "" || d.busy.Get() || invalid != nil && invalid(), Loading: d.busy.Get()}
			}).OnClick(submit)
		})
	}}
}

func (d *nameDialog) input(theme nui.Theme, label, placeholder func() string, submit func()) {
	nui.Input(theme, d.name, func() nui.InputOptions {
		return nui.InputOptions{Label: label(), Placeholder: placeholder(), Disabled: d.busy.Get(), OnSubmit: func(string) { submit() }}
	}).AutoFocus().DimDisabled(false).Style(s.Width(s.Fill))
}

func (d *nameDialog) build(theme nui.Theme, title, placeholder, label func() string, icon *ui.SVG, cancel, submit func()) {
	nui.Modal(theme, d.open, func() nui.ModalOptions { return d.options(title(), 420, label, icon, nil, cancel, submit) }, func(palette nui.Theme) {
		d.input(palette, placeholder, placeholder, submit)
	})
}

func (v *View) createDialog(theme nui.Theme) {
	v.create.build(theme, func() string {
		v.create.open.Get()
		if v.folderParent != "" {
			return locales.ApiCollectionNewChildFolder()
		}
		return locales.ApiCollectionNewFolder()
	}, locales.ApiCollectionFolderNamePlaceholder, locales.ApiCollectionCreate, lucide.FolderPlus(), v.cancelCreate, v.submitCreate)
}
