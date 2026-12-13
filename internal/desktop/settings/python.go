package settings

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	pythonpluginservice "github.com/josexy/flowlens/internal/services/python_plugin_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func confirmRequest(title, text, confirm string, color nui.Color, run func()) widgets.ConfirmRequest {
	return widgets.ConfirmRequest{Title: title, Message: text, CancelLabel: locales.CommonCancel(), Confirm: widgets.ConfirmAction{Label: confirm, Color: color, Run: run}}
}

type pythonState struct {
	picking, finding, testing bool
	accepted                  bool
	status                    *pythonpluginservice.RuntimeStatus
	testError                 string
	candidates                []pythonpluginservice.InterpreterCandidate
	discovery                 *ui.Signal[bool]
	selected                  *ui.Signal[string]
}

func (v *View) invalidatePickers() {
	v.pickerRevision++
	v.python.discovery.Set(false)
	v.python.status = nil
	v.python.testError = ""
	v.python.picking, v.python.testing, v.python.finding = false, false, false
}

func (v *View) refreshPython() {
	if v.Host.PythonStatus == nil {
		return
	}
	run(v, "python-status", v.Host.PythonStatus, func(status *pythonpluginservice.RuntimeStatus, err error) {
		if err == nil {
			v.Data.Settings.PythonStatus = status
		}
	})
}

func runtimeVersion(status *pythonpluginservice.RuntimeStatus) string {
	if status == nil || !status.Ready {
		return ""
	}
	return fmt.Sprintf("%s %d.%d.%d", status.Implementation, status.PythonMajor, status.PythonMinor, status.PythonPatch)
}

func (v *View) runtimeBadge() (string, nui.Color) {
	v.observe()
	status := v.Data.Settings.PythonStatus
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

func (v *View) requestPython(config *settingservice.PythonPluginConfig, enabled bool) {
	if !enabled || v.python.accepted {
		config.Enabled = enabled
		v.syncDirty()
		return
	}
	v.Confirm.Ask(widgets.ConfirmRequest{
		Title: locales.SettingsPythonTrustedCodeTitle(), Message: locales.SettingsPythonTrustedCodeConfirmMessage(), CancelLabel: locales.CommonCancel(),
		Confirm: widgets.ConfirmAction{Label: locales.SettingsPythonTrustedCodeConfirm(), Color: nui.Warning, Run: func() {
			if v.Data.Settings.Draft == nil || v.Data.Settings.Draft.PythonPluginConfig != config {
				return
			}
			v.python.accepted = true
			config.Enabled = true
			v.syncDirty()
		}},
	})
}

func (v *View) testPython(path string) {
	state := &v.python
	state.testing, state.status, state.testError = true, nil, ""
	test, revision := v.Host.TestPython, v.pickerRevision
	run(v, "python-test", func() (*pythonpluginservice.RuntimeStatus, error) { return test(path) }, func(status *pythonpluginservice.RuntimeStatus, err error) {
		if revision != v.pickerRevision {
			return
		}
		state.testing = false
		if v.Data.Settings.Draft == nil || v.Data.Settings.Draft.PythonPluginConfig.InterpreterPath != path {
			return
		}
		if err != nil {
			state.testError = err.Error()
			return
		}
		state.status = status
	})
}

func (v *View) useInterpreter(config *settingservice.PythonPluginConfig, path string) {
	if path == "" {
		return
	}
	v.python.discovery.Set(false)
	config.InterpreterPath = path
	v.syncDirty()
	v.testPython(path)
}

func (v *View) detectPython(config *settingservice.PythonPluginConfig) {
	state := &v.python
	state.finding = true
	current := config.InterpreterPath
	find, revision := v.Host.FindPython, v.pickerRevision
	run(v, "python-find", func() ([]pythonpluginservice.InterpreterCandidate, error) { return find(current) }, func(candidates []pythonpluginservice.InterpreterCandidate, err error) {
		if revision != v.pickerRevision {
			return
		}
		state.finding = false
		if v.Data.Settings.Draft == nil || v.Data.Settings.Draft.PythonPluginConfig != config || config.InterpreterPath != current {
			return
		}
		if err != nil {
			v.Notifier.Error(locales.SettingsPythonInterpreterDetectFailed(err.Error()))
			return
		}
		state.candidates = candidates
		switch len(candidates) {
		case 0:
			v.Notifier.Warning(locales.SettingsPythonInterpreterDetectNone())
		case 1:
			v.useInterpreter(config, candidates[0].InterpreterPath)
		default:
			state.selected.Set(candidates[0].InterpreterPath)
			for _, candidate := range candidates {
				if candidate.Current {
					state.selected.Set(candidate.InterpreterPath)
				}
			}
			state.discovery.Set(true)
		}
	})
}

func (v *View) browsePython(config *settingservice.PythonPluginConfig) {
	state := &v.python
	pick, prior, revision := v.Host.PickFile, config.InterpreterPath, v.pickerRevision
	state.picking = true
	picker := FilePicker{Title: locales.SettingsPythonInterpreterPickerTitle(), Message: locales.SettingsPythonInterpreterPickerMessage()}
	run(v, "python-pick", func() (string, error) { return pick(picker) }, func(path string, err error) {
		if revision != v.pickerRevision {
			return
		}
		state.picking = false
		if v.Data.Settings.Draft == nil || v.Data.Settings.Draft.PythonPluginConfig != config || config.InterpreterPath != prior {
			return
		}
		if err != nil {
			v.Notifier.Error(locales.SettingsPythonInterpreterPickerFailed(err.Error()))
			return
		}
		if trimmed := strings.TrimSpace(path); trimmed != "" {
			config.InterpreterPath = trimmed
			v.syncDirty()
		}
	})
}

func (v *View) pythonPage(theme nui.Theme, draft *settingservice.Settings) {
	config, state := draft.PythonPluginConfig, &v.python
	ui.Watch(func() string { v.observe(); return config.InterpreterPath }, func(path, previous string) {
		if path != previous {
			state.status, state.testError = nil, ""
			v.notify()
		}
	})
	v.section(theme, locales.SettingsSectionPythonPlugins, false, nil, func() {
		row(theme, locales.SettingsPythonPluginsEnabledLabel, nil, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				enabled := ui.NewSignal(config.Enabled)
				ui.Watch(func() bool { v.observe(); return config.Enabled }, func(on, _ bool) { enabled.Set(on) })
				nui.Switch(theme, enabled, nui.SwitchOptions{OnChange: func(on bool) {
					v.requestPython(config, on)
					// Asking for trust must leave the actual setting off.
					enabled.Set(config.Enabled)
				}}).Label(locales.SettingsPythonPluginsEnabledLabel)
				nui.Badge(theme, func() string { label, _ := v.runtimeBadge(); return label }, func() nui.BadgeOptions {
					_, color := v.runtimeBadge()
					return nui.BadgeOptions{Color: color, Variant: nui.Soft}
				})
			})
		})
		row(theme, locales.SettingsPythonInterpreterLabel, nil, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					nui.Input(theme, bind(v, &config.InterpreterPath), func() nui.InputOptions {
						return nui.InputOptions{Label: locales.SettingsPythonInterpreterLabel(), Placeholder: locales.SettingsPythonInterpreterPlaceholder()}
					}).Style(s.Width(s.Fill))
				})
				browse := nui.Button(theme, "", func() nui.ButtonOptions {
					v.observe()
					return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Square: true, Leading: lucide.FolderOpen(), AccessibleLabel: locales.SettingsPythonInterpreterBrowse(), Disabled: state.finding || state.testing, Loading: state.picking}
				}).OnClick(func() { v.browsePython(config) })
				nui.Tooltip(theme, browse, locales.SettingsPythonInterpreterBrowse, nui.TooltipOptions{})
			})
			ui.Row().Style(s.Gap(6)).Children(func() {
				nui.Button(theme, locales.SettingsPythonInterpreterDetect, func() nui.ButtonOptions {
					v.observe()
					return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.ScanSearch(), Disabled: state.picking || state.testing, Loading: state.finding}
				}).OnClick(func() { v.detectPython(config) })
				nui.Button(theme, locales.SettingsPythonInterpreterTest, func() nui.ButtonOptions {
					v.observe()
					return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.FlaskConical(), Disabled: strings.TrimSpace(config.InterpreterPath) == "" || state.finding || state.picking, Loading: state.testing}
				}).OnClick(func() { v.testPython(config.InterpreterPath) })
			})
			ui.Show(func() bool { v.observe(); return runtimeVersion(state.status) != "" || state.testError != "" }, func() {
				nui.Alert(theme, func() nui.AlertOptions {
					v.observe()
					if state.testError != "" {
						return nui.AlertOptions{Description: locales.SettingsPythonInterpreterTestFailed(state.testError), Color: nui.Error, Variant: nui.Soft, Icon: lucide.CircleX()}
					}
					return nui.AlertOptions{Description: locales.SettingsPythonInterpreterTestSuccess(runtimeVersion(state.status)), Color: nui.Success, Variant: nui.Soft, Icon: lucide.CircleCheck()}
				})
			})
		})
		row(theme, locales.SettingsPythonHookTimeoutLabel, nil, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				number(v, theme, locales.SettingsPythonHookTimeoutAccessibleLabel, &config.HookTimeoutMs, 100, 60000, 100, nil)
				ui.Text(locales.SettingsUnitMilliseconds).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
		})
		ui.DynamicOn(func() *pythonpluginservice.RuntimeStatus { v.observe(); return v.Data.Settings.PythonStatus }, func(status *pythonpluginservice.RuntimeStatus) {
			if status != nil && status.Error != "" {
				nui.Alert(theme, func() nui.AlertOptions {
					return nui.AlertOptions{Title: locales.PythonRuntimeError(), Description: status.Error, Color: nui.Error, Variant: nui.Soft}
				})
			} else if version := runtimeVersion(status); version != "" {
				ui.Show(func() bool { v.observe(); return state.status == nil || !state.status.Ready }, func() {
					ui.Text(func() string { return locales.SettingsPythonRuntimeVersion(version) }).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
				})
			}
		})
	})
	v.discoveryDialog(theme, config)
}

func (v *View) discoveryDialog(palette nui.Theme, config *settingservice.PythonPluginConfig) {
	state := &v.python
	nui.Modal(palette, state.discovery, func() nui.ModalOptions {
		return nui.ModalOptions{Title: locales.SettingsPythonInterpreterDetectTitle(), Width: nui.Set[float32](560), Footer: func(theme nui.Theme) {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				nui.Button(theme, locales.CommonCancel, nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral}).OnClick(func() { state.discovery.Set(false) })
				nui.Button(theme, locales.SettingsPythonInterpreterDetectUse, func() nui.ButtonOptions { return nui.ButtonOptions{Disabled: state.selected.Get() == ""} }).OnClick(func() { v.useInterpreter(config, state.selected.Peek()) })
			})
		}}
	}, func(theme nui.Theme) {
		v.Dispatcher.NoteModal()
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text(locales.SettingsPythonInterpreterDetectDescription).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
			if len(state.candidates) == 0 {
				return
			}
			highest := state.candidates[0]
			for _, candidate := range state.candidates {
				path := candidate.InterpreterPath
				selected := func() bool { return state.selected.Get() == path }
				version := fmt.Sprintf("%s %d.%d.%d", candidate.Implementation, candidate.PythonMajor, candidate.PythonMinor, candidate.PythonPatch)
				ui.ButtonBase().Style(s.Direction(s.Vertical), s.Width(s.Fill), s.Align(s.Start), s.Gap(2), s.Padding(8), s.BorderWidth(1), s.Dynamic(func() s.Attr {
					t := theme.Get()
					if selected() {
						return s.Of(s.Radius(t.Radius), s.BorderColor(t.Primary), s.Background(t.Primary.Alpha(.08)))
					}
					return s.Of(s.Radius(t.Radius), s.BorderColor(t.Border))
				})).Label(path).AccessSelected(selected).OnClick(func() { state.selected.Set(path) }).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Text(version).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }))
						if runtimeEqual := candidate.PythonMajor == highest.PythonMajor && candidate.PythonMinor == highest.PythonMinor && candidate.PythonPatch == highest.PythonPatch; runtimeEqual {
							nui.Badge(theme, locales.SettingsPythonInterpreterDetectLatest, nui.BadgeOptions{Color: nui.Success, Variant: nui.Soft, Size: nui.SM})
						}
						if candidate.Current {
							nui.Badge(theme, locales.SettingsPythonInterpreterDetectCurrent, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Soft, Size: nui.SM})
						}
					})
					ui.Text(path).Style(apptheme.FontSize(12), s.Font(func() string { return theme.Get().MonoFont }), s.TextColor(func() s.Color { return theme.Get().Muted }))
				})
			}
		})
	})
}
