// Package plugins builds the Python Plugins section and the API help.
package plugins

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/pythonapi"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	pythonpluginservice "github.com/josexy/flowlens/internal/services/python_plugin_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	pluginRowHeight float32 = 46
	ruleRowHeight   float32 = 36
)

// View is the Python Plugins sidebar and page.
type View struct {
	Data       *store.Store
	Dispatcher *shortcuts.Dispatcher
	Notifier   *widgets.Notifier
	Kbds       func(commandID string) []string
	// OpenHelp shows the API help.
	OpenHelp func(scope string)
	// Select shows the Python Plugins section.
	Select func()

	search, detailTab *ui.Signal[string]
	create, metadata  pluginDialog
	fileModal         fileDialog
	deleting          confirmState
	python            *widgets.CodeView
}

func New(data *store.Store, dispatcher *shortcuts.Dispatcher, notifier *widgets.Notifier) *View {
	return &View{Data: data, Dispatcher: dispatcher, Notifier: notifier, search: ui.NewSignal(""), detailTab: ui.NewSignal("rules"), create: newPluginDialog(), metadata: newPluginDialog(), fileModal: newFileDialog(), deleting: newConfirmState()}
}

func (v *View) filtered() []*store.Plugin {
	v.Data.Plugins.Observe()
	plugins := v.Data.Plugins.Plugins
	query := strings.ToLower(strings.TrimSpace(v.search.Get()))
	if query == "" {
		return plugins
	}
	var matched []*store.Plugin
	for _, plugin := range plugins {
		if strings.Contains(strings.ToLower(plugin.Name+"\n"+plugin.Description), query) {
			matched = append(matched, plugin)
		}
	}
	return matched
}

func (v *View) runtimeBadge() (string, nui.Color) {
	v.Data.Plugins.Observe()
	status := v.Data.Plugins.Runtime
	switch {
	case status == nil:
		return locales.PythonRuntimeUnknown(), nui.Neutral
	case !status.Enabled:
		return locales.PythonRuntimeDisabled(), nui.Neutral
	case status.Error != "":
		return locales.PythonRuntimeError(), nui.Error
	case status.Ready:
		return locales.PythonRuntimeReady(), nui.Success
	default:
		return locales.PythonRuntimeIdle(), nui.Warning
	}
}

func validationLabel(status pythonpluginservice.ValidationStatus) string {
	switch status {
	case "valid":
		return locales.PythonPluginsValidationValid()
	case "invalid":
		return locales.PythonPluginsValidationInvalid()
	default:
		return locales.PythonPluginsValidationUnavailable()
	}
}

func validationColor(theme nui.Tokens, status pythonpluginservice.ValidationStatus) s.Color {
	switch status {
	case "valid":
		return theme.Success
	case "invalid":
		return theme.Error
	default:
		return theme.Warning
	}
}

func action(theme nui.Theme, icon *ui.SVG, label func() string, color nui.Color, variant nui.Variant, disabled func() bool, run func()) {
	b := nui.Button(theme, "", func() nui.ButtonOptions {
		return nui.ButtonOptions{Variant: variant, Color: color, Size: nui.XS, Square: true, Leading: icon, AccessibleLabel: label(), Disabled: disabled != nil && disabled()}
	}).OnClick(run)
	nui.Tooltip(theme, b, label, nui.TooltipOptions{})
}

func (v *View) reportDirectory(err error) {
	if err != nil {
		v.Notifier.Error(locales.PythonPluginsOpenDirectoryFailed(err.Error()))
	}
}

// Sidebar builds the plugin list.
func (v *View) Sidebar(theme nui.Theme) {
	plugins := v.Data.Plugins
	ui.Watch(plugins.Observe, func(_, _ uint64) { plugins.Initialize() })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(6), s.Padding(8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.MinWidth(0), s.Shrink(1)).Children(func() {
					ui.Text(locales.MenuPythonPlugins).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), apptheme.FontSize(14), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
					nui.Badge(theme, func() string { label, _ := v.runtimeBadge(); return label }, func() nui.BadgeOptions {
						_, color := v.runtimeBadge()
						return nui.BadgeOptions{Color: color, Variant: nui.Subtle, Size: nui.SM}
					}).Style(s.NoShrink(true))
				})
				ui.Row().Style(s.Gap(2), s.NoShrink(true)).Children(func() {
					if v.OpenHelp != nil {
						action(theme, lucide.BookOpen(), locales.PythonPluginHelpTitle, nui.Neutral, nui.Ghost, nil, func() { v.OpenHelp(pythonapi.ScopeGlobal) })
					}
					action(theme, lucide.FolderOpen(), locales.PythonPluginsOpenRootDirectory, nui.Neutral, nui.Ghost, nil, func() { plugins.OpenPluginsDirectory(v.reportDirectory) })
					action(theme, lucide.Plus(), locales.PythonPluginsCreate, nui.Primary, nui.Soft, nil, v.create.showEmpty)
				})
			})
			nui.Input(theme, v.search, func() nui.InputOptions {
				return nui.InputOptions{Label: locales.PythonPluginsSearchPlaceholder(), Placeholder: locales.PythonPluginsSearchPlaceholder(), Leading: lucide.Search(), Size: nui.SM}
			}).Style(s.Width(s.Fill))
		})
		ui.Show(func() bool { return len(v.filtered()) == 0 }, func() {
			ui.DynamicOn(func() bool { plugins.Observe(); return plugins.LoadingPlugins && len(plugins.Plugins) == 0 }, func(loading bool) {
				if loading {
					ui.Row().Style(s.Width(s.Fill), s.Height(96), s.Align(s.Center), s.Justify(s.Center)).Children(func() { widgets.Spinner(theme) })
					return
				}
				widgets.EmptyState(theme, func() nui.EmptyOptions {
					title := locales.PythonPluginsEmpty()
					if strings.TrimSpace(v.search.Get()) != "" {
						title = locales.PythonPluginsNoSearchResults()
					}
					return nui.EmptyOptions{Icon: lucide.FileCode(), Title: title}
				})
			})
		})
		widgets.ReorderList(func() widgets.ReorderRows {
			rows := v.filtered()
			next := widgets.ReorderRows{Keys: make([]string, len(rows)), Revision: strconv.FormatUint(plugins.Version, 10)}
			for i, p := range rows {
				next.Keys[i] = p.ID
			}
			if strings.TrimSpace(v.search.Get()) == "" && !plugins.LoadingPlugins && !plugins.IsMutating("plugin:reorder") {
				next.Movable = len(rows)
			}
			return next
		}, func(id string, _ ui.ListRow) { v.pluginRow(theme, id) }, func(ids []string) {
			plugins.ReorderPlugins(ids, func(err error) {
				if err != nil {
					v.Notifier.Error(locales.PythonPluginsReorderFailed(err.Error()))
				}
			})
		}, s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(6, 0))
		message(theme, func() string { plugins.Observe(); return plugins.Error })
	})
	v.create.build(theme, v, false)
}

func (v *View) selectPlugin(id string) {
	if v.Select != nil {
		v.Select()
	}
	v.Data.Plugins.SelectPlugin(id, func(err error) {
		if err != nil {
			v.Notifier.Error(locales.PythonPluginsLoadFailed(err.Error()))
		}
	})
}

func (v *View) pluginRow(theme nui.Theme, id string) {
	plugins := v.Data.Plugins
	plugin := ui.NewMemo(func() *store.Plugin {
		plugins.Observe()
		for _, p := range plugins.Plugins {
			if p.ID == id {
				return p
			}
		}
		return &store.Plugin{}
	})
	selected := func() bool { return plugins.HighlightedPluginID() == id }
	name := func() string { return plugin.Get().Name }
	row := ui.ButtonBase().Role(ui.RoleGroup).Style(s.Width(s.Fill), s.MinHeight(pluginRowHeight), s.Justify(s.Start), s.Align(s.Center), s.Gap(6), s.Padding(5, 6, 5, 4), s.BorderWidth(0, 0, 0, 3), s.Dynamic(func() s.Attr {
		t := theme.Get()
		if selected() {
			return s.Of(s.BorderColor(t.Primary), s.Background(t.Primary.Alpha(.1).Over(t.Background)))
		}
		return s.Of(s.BorderColor(s.Transparent), s.Background(t.Background), s.Hover(s.Background(t.Elevated)))
	})).FocusRing(true).AccessSelected(selected).Label(name)
	row.OnClick(func() { v.selectPlugin(id) })
	row.Children(func() {
		ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true)).Children(func() {
			ui.Icon(lucide.FileCode()).Style(s.Width(16), s.Height(16), s.TextColor(func() s.Color { return theme.Get().Muted }))
			label := func() string { return validationLabel(plugin.Get().ValidationStatus) }
			dot := ui.Box().Style(s.Position(s.Absolute), s.Right(-2), s.Bottom(-2), s.Width(7), s.Height(7), s.Radius(3.5), s.BorderWidth(2), s.BorderColor(func() s.Color { return theme.Get().Background }), s.Background(func() s.Color { return validationColor(theme.Get(), plugin.Get().ValidationStatus) })).Label(label)
			nui.Tooltip(theme, dot, label, nui.TooltipOptions{})
		})
		pluginTitle(theme, plugin.Get, nil)
		key := "plugin:enabled:" + id
		enabled := widgets.EditValue(func() bool { plugins.Observe(); return plugins.PluginEnabled(id) }, func(on bool) {
			plugins.SetPluginEnabled(id, on, func(_ *store.Plugin, err error) {
				if err != nil {
					v.Notifier.Error(locales.PythonPluginsEnableFailed(err.Error()))
				}
			})
		})
		nui.Switch(theme, enabled, func() nui.SwitchOptions {
			busy := plugins.IsMutating(key)
			return nui.SwitchOptions{Size: nui.SM, Disabled: busy, Loading: busy}
		}).DimDisabled(false).Label(func() string { return locales.CommonEnabled() + " " + name() })
	})
}

func dot(theme nui.Theme) {
	ui.Box().Style(s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(3), s.Background(func() s.Color { return theme.Get().Primary }))
}

func pluginTitle(theme nui.Theme, read func() *store.Plugin, dirty func() bool) {
	weight := 500
	if dirty != nil {
		weight = 700
	}
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(func() string { return read().Name }).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1), apptheme.FontSize(14), s.FontWeight(weight), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
			if dirty != nil {
				ui.Show(dirty, func() { dot(theme) })
			}
		})
		ui.Show(func() bool { return read().Description != "" }, func() {
			ui.Text(func() string { return read().Description }).Style(s.SingleLine(true), apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
		})
	})
}

func message(theme nui.Theme, read func() string) {
	ui.Show(func() bool { return read() != "" }, func() {
		nui.Alert(theme, func() nui.AlertOptions {
			return nui.AlertOptions{Description: read(), Color: nui.Error, Variant: nui.Soft}
		}).Style(s.Width(s.Fill), s.NoShrink(true))
	})
}

func fileLanguage(path string) string {
	lower := strings.ToLower(path)
	for suffix, language := range map[string]string{".py": "python", ".json": "json", ".js": "javascript", ".html": "html", ".css": "css", ".xml": "xml"} {
		if strings.HasSuffix(lower, suffix) {
			return language
		}
	}
	return "plaintext"
}

func (v *View) saveFile(showSuccess bool, done func(error)) {
	v.Data.Plugins.SaveFile(func(_ *store.Plugin, err error) {
		if err == nil && showSuccess {
			v.Notifier.Success(locales.PythonPluginsFileSaved())
		}
		if done != nil {
			done(err)
		}
	})
}

func (v *View) saveParams() {
	v.Data.Plugins.SaveParams(func(_ *store.Plugin, err error) {
		if err == nil {
			v.Notifier.Success(locales.PythonPluginsParamsSaved())
		}
	})
}

func (v *View) declareShortcut() {
	plugins := v.Data.Plugins
	v.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.AppSave,
		When: func() bool {
			return !plugins.LoadingWorkspace && ((v.detailTab.Peek() == "params" && plugins.ParamsDirty()) || plugins.EditorDirty())
		},
		Run: func() {
			if v.detailTab.Peek() == "params" && plugins.ParamsDirty() {
				v.saveParams()
				return
			}
			if plugins.EditorDirty() {
				v.saveFile(true, nil)
			}
		},
	})
}

func (v *View) validate() {
	plugins := v.Data.Plugins
	plugin := plugins.SelectedPlugin()
	if plugin == nil {
		return
	}
	run := func() {
		plugins.ValidatePlugin(plugin.ID, func(_ *store.Plugin, err error) {
			if err != nil {
				v.Notifier.Error(locales.PythonPluginsValidationFailed(err.Error()))
				return
			}
			v.Notifier.Success(locales.PythonPluginsValidationSuccess())
		})
	}
	if plugins.EditorDirty() {
		v.saveFile(false, func(err error) {
			if err != nil {
				v.Notifier.Error(locales.PythonPluginsValidationFailed(err.Error()))
				return
			}
			run()
		})
		return
	}
	run()
}

func (v *View) reload() {
	plugins := v.Data.Plugins
	plugin := plugins.SelectedPlugin()
	if plugin == nil {
		return
	}
	plugins.ReloadPlugin(plugin.ID, func(_ *store.Plugin, err error) {
		if err != nil {
			v.Notifier.Error(locales.PythonPluginsReloadFailed(err.Error()))
			return
		}
		v.Notifier.Success(locales.PythonPluginsReloadSuccess())
	})
}

// Content builds the page of the selected plugin.
func (v *View) Content(theme nui.Theme) {
	plugins := v.Data.Plugins
	ui.Watch(plugins.Observe, func(_, _ uint64) { plugins.Initialize() })
	v.declareShortcut()
	loading := func() bool { plugins.Observe(); return plugins.LoadingWorkspace }
	ui.Column().Disabled(loading).DimDisabled(false).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(func() s.Color { return theme.Get().Background })).Children(func() {
		ui.Show(func() bool { return plugins.SelectedPlugin() != nil }, func() {
			read := func() *store.Plugin {
				if p := plugins.SelectedPlugin(); p != nil {
					return p
				}
				return &store.Plugin{}
			}
			v.header(theme, read)
			ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				v.filesPane(theme)
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
					v.editorPane(theme)
					v.detailPane(theme, read)
				})
			})
			v.statusBar(theme, read)
		}, func() {
			widgets.EmptyState(theme, func() nui.EmptyOptions {
				return nui.EmptyOptions{Icon: lucide.FileCode(), Title: locales.PythonPluginsEmpty(), Description: locales.PythonPluginsEmptyHint()}
			})
		})
	})
	v.dialogs(theme)
}

func (v *View) header(theme nui.Theme, read func() *store.Plugin) {
	plugins := v.Data.Plugins
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(6), s.Padding(5, 8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		pluginTitle(theme, read, plugins.EditorDirty)
		save := nui.Button(theme, locales.CommonSave, func() nui.ButtonOptions {
			saving := plugins.IsMutating("file:save:" + read().ID + ":" + plugins.SelectedFilePath)
			return nui.ButtonOptions{Size: nui.SM, Leading: lucide.Save(), Disabled: !plugins.EditorDirty(), Loading: saving}
		}).DimDisabled(false).Style(s.Opacity(func() float32 {
			if plugins.EditorDirty() {
				return 1
			}
			return .5
		})).OnClick(func() { v.saveFile(true, nil) })
		nui.Tooltip(theme, save, locales.PythonPluginsSaveFile, func() nui.TooltipOptions {
			var kbds []string
			if v.Kbds != nil {
				kbds = v.Kbds(shortcuts.AppSave)
			}
			return nui.TooltipOptions{Kbds: kbds}
		})
		validate := nui.Button(theme, locales.PythonPluginsValidate, func() nui.ButtonOptions {
			return nui.ButtonOptions{Size: nui.SM, Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.CircleCheckBig(), Loading: plugins.IsMutating("plugin:validate:" + read().ID)}
		}).OnClick(v.validate)
		nui.Tooltip(theme, validate, locales.PythonPluginsValidateHint, nui.TooltipOptions{})
		reload := nui.Button(theme, "", func() nui.ButtonOptions {
			return nui.ButtonOptions{Size: nui.SM, Variant: nui.Ghost, Color: nui.Neutral, Square: true, Leading: lucide.RefreshCw(), AccessibleLabel: locales.PythonPluginsReload(), Loading: plugins.IsMutating("plugin:reload:" + read().ID)}
		}).OnClick(v.reload)
		nui.Tooltip(theme, reload, locales.PythonPluginsReloadHint, nui.TooltipOptions{})
		action(theme, lucide.Pencil(), locales.PythonPluginsRenamePlugin, nui.Neutral, nui.Ghost, nil, func() { p := read(); v.metadata.show(p.ID, p.Name, p.Description) })
		action(theme, lucide.Trash(), locales.PythonPluginsDeletePlugin, nui.Error, nui.Ghost, nil, func() { p := read(); v.deleting.plugin.show(p.ID, p.Name) })
	})
}

func (v *View) statusBar(theme nui.Theme, read func() *store.Plugin) {
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Height(32), s.Align(s.Center), s.Gap(10), s.Padding(0, 12), s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		nui.Badge(theme, func() string { return validationLabel(read().ValidationStatus) }, func() nui.BadgeOptions {
			color := nui.Warning
			switch read().ValidationStatus {
			case "valid":
				color = nui.Success
			case "invalid":
				color = nui.Error
			}
			return nui.BadgeOptions{Color: color, Variant: nui.Soft, Size: nui.SM}
		})
		label := ui.Text(func() string {
			revision := read().ActiveRevision
			if revision == "" {
				revision = locales.PythonPluginsNoRevision()
			} else {
				revision = revision[:min(12, len(revision))]
			}
			return locales.PythonPluginsRevision(revision)
		}).Style(apptheme.FontSize(12), s.Font(func() string { return theme.Get().MonoFont }), s.TextColor(func() s.Color { return theme.Get().Muted }), s.NoShrink(true))
		nui.Tooltip(theme, label, func() string { return read().ActiveRevision }, nui.TooltipOptions{})
		ui.Text(func() string { return read().ValidationError }).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Error }))
		ui.Text(func() string {
			if read().Enabled {
				return locales.CommonEnabled()
			}
			return locales.CommonDisabled()
		}).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
	})
}
