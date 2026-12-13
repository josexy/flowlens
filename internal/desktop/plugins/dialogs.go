package plugins

import (
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type modal struct {
	open, busy *ui.Signal[bool]
	err        *ui.Signal[string]
}

func newModal() modal { return modal{ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal("")} }

func (d *modal) show() {
	d.err.Set("")
	d.open.Set(true)
}

func (d *modal) build(theme nui.Theme, v *View, title, confirm func() string, destructive, described bool, submit func(), body func(nui.Theme)) {
	nui.Modal(theme, d.open, func() nui.ModalOptions {
		return nui.ModalOptions{Title: title(), Width: nui.Set[float32](440), Dismissible: nui.Set(!d.busy.Get()), Close: &nui.ButtonOptions{Disabled: d.busy.Get()}, Footer: func(t nui.Theme) {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				nui.Button(t, locales.CommonCancel, func() nui.ButtonOptions {
					return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Disabled: d.busy.Get()}
				}).DimDisabled(false).OnClick(func() { d.open.Set(false) })
				nui.Button(t, confirm, func() nui.ButtonOptions {
					o := nui.ButtonOptions{Leading: lucide.Check(), Disabled: d.busy.Get(), Loading: d.busy.Get()}
					if destructive {
						o.Color, o.Leading = nui.Error, lucide.Trash()
					}
					if described {
						o.AccessibleLabel = confirm() + " " + title()
					}
					return o
				}).DimDisabled(false).OnClick(submit)
			})
		}}
	}, func(palette nui.Theme) {
		v.Dispatcher.NoteModal()
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() { body(palette); message(palette, d.err.Get) })
	})
}

func (d *modal) input(theme nui.Theme, label, hint func() string, value *ui.Signal[string], submit func()) {
	nui.FormField(theme, func() nui.FormFieldOptions {
		o := nui.FormFieldOptions{Label: label(), Required: hint == nil}
		if hint != nil {
			o.Hint = hint()
		}
		return o
	}, func(field nui.Theme) {
		nui.Input(field, value, func() nui.InputOptions {
			return nui.InputOptions{Label: label(), Disabled: d.busy.Get(), OnSubmit: func(string) { submit() }}
		}).AutoFocus().DimDisabled(false).Style(s.Width(s.Fill))
	})
}

type pluginDialog struct {
	modal
	id                string
	name, description *ui.Signal[string]
}

func newPluginDialog() pluginDialog {
	return pluginDialog{modal: newModal(), name: ui.NewSignal(""), description: ui.NewSignal("")}
}
func (d *pluginDialog) showEmpty() { d.show("", "", "") }
func (d *pluginDialog) show(id, name, description string) {
	d.id = id
	d.name.Set(name)
	d.description.Set(description)
	d.modal.show()
}

func (d *pluginDialog) build(theme nui.Theme, v *View, editing bool) {
	title, confirm, success := locales.PythonPluginsCreateTitle, locales.PythonPluginsCreate, locales.PythonPluginsCreateSuccess
	if editing {
		title, confirm, success = locales.PythonPluginsEditPlugin, locales.CommonSave, locales.PythonPluginsMetadataSaved
	}
	submit := func() {
		if d.busy.Peek() || !d.open.Peek() {
			return
		}
		name, description := d.name.Peek(), d.description.Peek()
		if strings.TrimSpace(name) == "" {
			d.err.Set(locales.PythonPluginsNameRequired())
			return
		}
		d.busy.Set(true)
		d.err.Set("")
		done := func(_ *store.Plugin, err error) {
			d.busy.Set(false)
			if err != nil {
				d.err.Set(err.Error())
				return
			}
			d.open.Set(false)
			v.Notifier.Success(success())
		}
		if editing {
			v.Data.Plugins.UpdateMetadata(d.id, name, description, done)
		} else {
			v.Data.Plugins.CreatePlugin(name, description, done)
		}
	}
	d.modal.build(theme, v, title, confirm, false, true, submit, func(t nui.Theme) {
		d.input(t, locales.CommonName, nil, d.name, submit)
		nui.FormField(t, func() nui.FormFieldOptions { return nui.FormFieldOptions{Label: locales.PythonPluginsDescription()} }, func(field nui.Theme) {
			nui.Textarea(field, d.description, func() nui.TextareaOptions {
				return nui.TextareaOptions{Label: locales.PythonPluginsDescription(), Disabled: d.busy.Get(), Rows: 3, MaxRows: 8, AutoResize: true}
			}).DimDisabled(false).Style(s.Width(s.Fill))
		})
	})
}

type fileDialog struct {
	modal
	rename          *ui.Signal[bool]
	path            *ui.Signal[string]
	owner, original string
}

func newFileDialog() fileDialog {
	return fileDialog{modal: newModal(), rename: ui.NewSignal(false), path: ui.NewSignal("")}
}

func (d *fileDialog) show(rename bool, path string) {
	d.rename.Set(rename)
	d.original = path
	d.path.Set(path)
	d.modal.show()
}

func (d *fileDialog) submit(v *View) {
	if !d.open.Peek() || d.busy.Peek() {
		return
	}
	plugins := v.Data.Plugins
	if d.owner != plugins.SelectedPluginID || d.rename.Peek() && d.original != plugins.SelectedFilePath {
		d.open.Set(false)
		return
	}
	path := strings.TrimSpace(d.path.Peek())
	if path == "" {
		d.err.Set(locales.PythonPluginsFilePathRequired())
		return
	}
	d.err.Set("")
	d.busy.Set(true)
	finish := func(_ *store.Plugin, err error) {
		d.busy.Set(false)
		if err != nil {
			d.err.Set(err.Error())
			return
		}
		d.open.Set(false)
	}
	if d.rename.Peek() {
		plugins.RenameFile(path, finish)
	} else {
		plugins.CreateFile(path, finish)
	}
}

func (d *fileDialog) build(theme nui.Theme, v *View) {
	ui.Watch(d.open.Get, func(open, _ bool) {
		if open {
			d.owner = v.Data.Plugins.SelectedPluginID
		}
	})
	title := func() string {
		if d.rename.Get() {
			return locales.PythonPluginsRenameFile()
		}
		return locales.PythonPluginsNewFile()
	}
	submit := func() { d.submit(v) }
	d.modal.build(theme, v, title, locales.PythonPluginsConfirm, false, false, submit, func(t nui.Theme) {
		d.input(t, locales.PythonPluginsFilePath, locales.PythonPluginsFilePathHint, d.path, submit)
	})
}

type deletion struct {
	modal
	id, name string
}

func (d *deletion) show(id, name string) {
	d.id, d.name = id, name
	d.modal.show()
}

type confirmState struct{ file, plugin deletion }

func newConfirmState() confirmState {
	return confirmState{file: deletion{modal: newModal()}, plugin: deletion{modal: newModal()}}
}

func (d *deletion) build(theme nui.Theme, v *View, file bool) {
	plugins := v.Data.Plugins
	title, warning, failure, success := locales.PythonPluginsDeletePlugin, locales.PythonPluginsDeletePluginConfirm, locales.PythonPluginsDeleteFailed, locales.PythonPluginsDeleteSuccess
	if file {
		title, warning, failure, success = locales.PythonPluginsDeleteFile, locales.PythonPluginsDeleteFileConfirm, locales.PythonPluginsDeleteFileFailed, locales.PythonPluginsFileDeleted
	}
	submit := func() {
		if d.busy.Peek() || !d.open.Peek() {
			return
		}
		if d.id != plugins.SelectedPluginID || file && d.name != plugins.SelectedFilePath {
			d.open.Set(false)
			return
		}
		d.busy.Set(true)
		finish := func(err error) {
			d.busy.Set(false)
			if err != nil {
				v.Notifier.Error(failure(err.Error()))
				return
			}
			d.open.Set(false)
			v.Notifier.Success(success())
		}
		if file {
			plugins.DeleteFile(func(_ *store.Plugin, err error) { finish(err) })
		} else {
			plugins.DeletePlugin(d.id, finish)
		}
	}
	d.modal.build(theme, v, title, locales.CommonDelete, true, false, submit, func(palette nui.Theme) {
		ui.Text(func() string { return warning(d.name) }).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return palette.Get().Text }), s.Width(s.Fill))
	})
}

func (v *View) dialogs(theme nui.Theme) {
	v.metadata.build(theme, v, true)
	v.fileModal.build(theme, v)
	v.deleting.file.build(theme, v, true)
	v.deleting.plugin.build(theme, v, false)
}
