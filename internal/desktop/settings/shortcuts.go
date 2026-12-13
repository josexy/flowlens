package settings

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	shortcutservice "github.com/josexy/flowlens/internal/services/shortcut_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type shortcutState struct {
	search, recording *ui.Signal[string]
}

func (s *shortcutState) stop() { s.recording.Set("") }

func (v *View) keyLabels(binding *shortcuts.Binding) string {
	return strings.Join(shortcuts.KbdKeys(binding, v.MacOS), "+")
}

func (v *View) applyOverride(config *settingservice.ShortcutConfig, command shortcuts.Command, binding *shortcuts.Binding, scope settingservice.ShortcutScope) {
	if config.Overrides == nil {
		config.Overrides = map[string]settingservice.ShortcutOverride{}
	}
	if command.ID == shortcuts.AppShowMainWindow {
		scope = settingservice.ShortcutScopeGlobal
	}
	config.Overrides[command.ID] = settingservice.ShortcutOverride{Binding: binding, Scope: scope}
	v.syncDirty()
}

func scopeOf(config *settingservice.ShortcutConfig, command shortcuts.Command) settingservice.ShortcutScope {
	if command.ID == shortcuts.AppShowMainWindow {
		return settingservice.ShortcutScopeGlobal
	}
	if command.ID == shortcuts.CaptureToggleProxy && config.Overrides != nil && config.Overrides[command.ID].Scope == settingservice.ShortcutScopeGlobal {
		return settingservice.ShortcutScopeGlobal
	}
	return settingservice.ShortcutScopeApplication
}

func (v *View) requestBinding(config *settingservice.ShortcutConfig, command shortcuts.Command, binding *shortcuts.Binding) {
	conflicts := shortcuts.Conflicts(command.ID, binding, config, v.MacOS)
	if len(conflicts) == 0 {
		v.applyOverride(config, command, binding, scopeOf(config, command))
		return
	}
	names := make([]string, len(conflicts))
	for index, conflict := range conflicts {
		names[index] = conflict.Label()
	}
	v.Confirm.Ask(widgets.ConfirmRequest{
		Title: locales.ShortcutsConflictTitle(), Message: locales.ShortcutsConflictMessage(v.keyLabels(binding), command.Label(), strings.Join(names, locales.SettingsFieldSeparator())), CancelLabel: locales.CommonCancel(),
		Confirm: widgets.ConfirmAction{Label: locales.ShortcutsReplace(), Color: nui.Warning, Run: func() {
			v.applyOverride(config, command, binding, scopeOf(config, command))
			for _, conflict := range conflicts {
				v.applyOverride(config, conflict, nil, scopeOf(config, conflict))
			}
		}},
	})
}

func runtimeStatusColor(status shortcutservice.ShortcutRuntimeStatus) nui.Color {
	switch status {
	case shortcutservice.ShortcutStatusActive:
		return nui.Success
	case shortcutservice.ShortcutStatusConflict:
		return nui.Error
	case shortcutservice.ShortcutStatusPortalPending:
		return nui.Warning
	default:
		return nui.Neutral
	}
}

func (v *View) shortcutRuntime() shortcutservice.ShortcutRuntimeState {
	v.observe()
	settings := v.Data.Settings
	if result := settings.LastShortcutResult; result != nil && !result.Applied {
		return result.RuntimeState
	}
	return settings.ShortcutRuntime
}

func (v *View) shortcutsPage(theme nui.Theme, draft *settingservice.Settings) {
	state, config := &v.shortcuts, draft.Shortcuts
	ui.OnCleanup(state.stop)
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			nui.Input(theme, state.search, func() nui.InputOptions {
				return nui.InputOptions{Label: locales.ShortcutsSearchPlaceholder(), Placeholder: locales.ShortcutsSearchPlaceholder(), Leading: lucide.Search()}
			}).Style(s.Width(s.Fill))
		})
		nui.Button(theme, locales.ShortcutsResetAll, nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.RotateCcw()}).OnClick(func() {
			state.stop()
			v.Confirm.Ask(confirmRequest(locales.ShortcutsResetAll(), locales.ShortcutsResetAllConfirm(), locales.ShortcutsResetAll(), nui.Warning, func() {
				for _, command := range shortcuts.Catalog {
					delete(config.Overrides, command.ID)
				}
				v.syncDirty()
			}))
		})
	})
	warnings := ui.NewMemoFunc(func() []shortcutservice.ShortcutWarning {
		warnings := slices.Clone(v.shortcutRuntime().Warnings)
		if result := v.Data.Settings.LastShortcutResult; result != nil {
			warnings = append(warnings, result.Warnings...)
		}
		slices.Sort(warnings)
		return slices.Compact(warnings)
	}, slices.Equal[[]shortcutservice.ShortcutWarning])
	ui.For(warnings, func(w shortcutservice.ShortcutWarning) shortcutservice.ShortcutWarning { return w }, func(w shortcutservice.ShortcutWarning) {
		nui.Alert(theme, func() nui.AlertOptions {
			return nui.AlertOptions{Title: shortcutWarningText(w), Color: nui.Warning, Variant: nui.Soft, Icon: lucide.TriangleAlert()}
		})
	})
	ui.Watch(state.search.Get, func(_, _ string) { state.stop() })
	// Both the search and the translated command names determine the results.
	// Keep the search editor mounted while this list changes.
	ui.Dynamic(func() {
		query := strings.ToLower(strings.TrimSpace(state.search.Get()))
		type group struct {
			label    string
			commands []shortcuts.Command
		}
		var groups []*group
		for _, command := range shortcuts.Catalog {
			category, label := command.Category(), command.Label()
			if query != "" && !strings.Contains(strings.ToLower(category), query) && !strings.Contains(strings.ToLower(label), query) && !strings.Contains(strings.ToLower(command.ID), query) {
				continue
			}
			var target *group
			for _, existing := range groups {
				if existing.label == category {
					target = existing
				}
			}
			if target == nil {
				target = &group{label: category}
				groups = append(groups, target)
			}
			target.commands = append(target.commands, command)
		}
		if len(groups) == 0 {
			ui.Text(locales.ShortcutsEmptySearch).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
			return
		}
		for _, group := range groups {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.Margin(20, 0, 0, 0)).Children(func() {
				ui.Text(group.label).Style(apptheme.FontSize(14), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
				ui.Column().Style(s.Width(s.Fill), s.Radius(8), s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Get().Border }), s.Background(func() s.Color { return theme.Get().Background }), s.Overflow(s.Clip)).Children(func() {
					for i, command := range group.commands {
						if i > 0 {
							ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(func() s.Color { return theme.Get().Border }))
						}
						v.commandRow(theme, config, command)
					}
				})
			})
		}
	})
}

func (v *View) commandRow(theme nui.Theme, config *settingservice.ShortcutConfig, command shortcuts.Command) {
	state := &v.shortcuts
	recording := func() bool { return state.recording.Get() == command.ID }
	binding := func() *shortcuts.Binding { v.observe(); return shortcuts.ResolveCommand(command, config).Binding }
	scope := func() settingservice.ShortcutScope { v.observe(); return scopeOf(config, command) }
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(52), s.Align(s.Center), s.Gap(8), s.Padding(10, 12), s.Background(func() s.Color {
		if recording() {
			return theme.Get().Primary.Alpha(.1)
		}
		return s.Transparent
	})).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(command.Label).Style(s.SingleLine(true), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }))
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				switch command.ID {
				case shortcuts.CaptureToggleProxy:
					ui.Text(locales.ShortcutsScopeGlobal).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
					global := widgets.EditValue(func() bool { return scope() == settingservice.ShortcutScopeGlobal }, func(on bool) {
						next := settingservice.ShortcutScopeApplication
						if on {
							next = settingservice.ShortcutScopeGlobal
						}
						v.applyOverride(config, command, binding(), next)
					})
					nui.Switch(theme, global, nui.SwitchOptions{Size: nui.SM}).Label(locales.ShortcutsScopeLabel)
				case shortcuts.AppShowMainWindow:
					nui.Badge(theme, locales.ShortcutsScopeGlobal, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Soft, Size: nui.SM})
				}
				ui.DynamicOn(func() shortcutservice.ShortcutRuntimeStatus {
					if scope() != settingservice.ShortcutScopeGlobal || binding() == nil {
						return ""
					}
					return v.shortcutRuntime().Commands[command.ID].Status
				}, func(status shortcutservice.ShortcutRuntimeStatus) {
					if status != "" {
						nui.Badge(theme, func() string { return shortcutRuntimeText(status) }, nui.BadgeOptions{Color: runtimeStatusColor(status), Variant: nui.Soft, Size: nui.SM})
					}
				})
			})
		})
		ui.DynamicOn(recording, func(active bool) {
			record := nui.Button(theme, "", func() nui.ButtonOptions {
				return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, AccessibleLabel: locales.ShortcutsRecordFor(command.Label())}
			}).Style(s.Width(160), s.MinHeight(32), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
			if active {
				record.Children(func() { ui.Text(locales.ShortcutsRecording).Style(s.SingleLine(true), s.MinWidth(0)) })
				v.Dispatcher.RecordOn(record, func(outcome shortcuts.RecordOutcome, next *shortcuts.Binding) {
					state.stop()
					switch outcome {
					case shortcuts.RecordClear:
						v.applyOverride(config, command, nil, scope())
					case shortcuts.RecordBinding:
						v.requestBinding(config, command, next)
					}
				})
				return
			}
			record.OnClick(func() { state.recording.Set(command.ID) })
			record.Children(func() {
				ui.DynamicOn(func() bool { return binding() == nil }, func(empty bool) {
					if empty {
						ui.Text(locales.ShortcutsNotSet).Style(s.SingleLine(true), s.MinWidth(0))
						return
					}
					platform := "windows"
					if v.MacOS {
						platform = "darwin"
					}
					nui.Kbd(theme, func() []string { return shortcuts.KbdKeys(binding(), v.MacOS) }, nui.KbdOptions{Size: nui.XS, Platform: platform}).IgnoreInput(true)
				})
			})
		})
		action := func(icon *ui.SVG, label func(string) string, disabled func() bool, run func()) {
			text := func() string { return label(command.Label()) }
			b := nui.Button(theme, "", func() nui.ButtonOptions {
				return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: icon, AccessibleLabel: text(), Disabled: disabled()}
			}).OnClick(func() { state.stop(); run() })
			nui.Tooltip(theme, b, text, nui.TooltipOptions{})
		}
		action(lucide.Eraser(), locales.ShortcutsClearFor, func() bool { return binding() == nil }, func() { v.applyOverride(config, command, nil, scope()) })
		action(lucide.RotateCcw(), locales.ShortcutsResetFor, func() bool { v.observe(); _, ok := config.Overrides[command.ID]; return !ok }, func() { delete(config.Overrides, command.ID); v.syncDirty() })
	})
}
