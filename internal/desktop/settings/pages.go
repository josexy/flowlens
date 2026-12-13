package settings

import (
	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/logger"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type logState struct {
	status                            *logger.LogStatus
	loaded, updatingEnabled, updating bool
	enabledTarget                     bool
	level                             string

	opening, clearing bool
}

func (v *View) loadLogs() {
	state := &v.logs
	if state.loaded || v.Host.LogStatus == nil {
		return
	}
	state.loaded = true
	run(v, "logs", v.Host.LogStatus, func(status *logger.LogStatus, err error) {
		if err != nil {
			state.loaded = false
			v.Notifier.Error(locales.SettingsLogErrorLoad(err.Error()))
			return
		}
		state.status, state.level = status, string(status.Level)
	})
}

func logLevelOptions() []nui.Option[string] {
	return []nui.Option[string]{
		option(string(logger.LogLevelTrace), locales.SettingsLogLevelTrace()), option(string(logger.LogLevelDebug), locales.SettingsLogLevelDebug()),
		option(string(logger.LogLevelInfo), locales.SettingsLogLevelInfo()), option(string(logger.LogLevelWarn), locales.SettingsLogLevelWarn()),
		option(string(logger.LogLevelError), locales.SettingsLogLevelError()),
	}
}

func (v *View) logsPage(theme nui.Theme) {
	state := &v.logs
	ui.Show(func() bool { v.observe(); return state.status != nil }, func() {
		row(theme, locales.SettingsLogEnabledLabel, nil, func() {
			enabled := widgets.EditValue(func() bool {
				v.observe()
				if state.updatingEnabled {
					return state.enabledTarget
				}
				return state.status.Enabled
			}, func(next bool) {
				state.enabledTarget, state.updatingEnabled = next, true
				update := v.Host.SetLog
				run(v, "log-enabled", func() (*logger.LogStatus, error) { return update(next) }, func(status *logger.LogStatus, err error) {
					state.updatingEnabled = false
					if err != nil {
						v.Notifier.Error(locales.SettingsLogErrorToggle(err.Error()))
						return
					}
					state.status, state.level = status, string(status.Level)
				})
			})
			nui.Switch(theme, enabled, func() nui.SwitchOptions {
				v.observe()
				return nui.SwitchOptions{Disabled: state.updatingEnabled || state.updating, Loading: state.updatingEnabled}
			}).DimDisabled(false).Label(locales.SettingsLogEnabledLabel)
		})
		row(theme, locales.SettingsLogLevelLabel, nil, func() {
			value := widgets.EditValue(func() string { v.observe(); return state.level }, func(next string) {
				previous, update := string(state.status.Level), v.Host.SetLevel
				state.updating, state.level = true, next
				run(v, "log-level", func() (*logger.LogStatus, error) { return update(logger.LogLevel(next)) }, func(status *logger.LogStatus, err error) {
					state.updating = false
					if err != nil {
						state.level = previous
						v.Notifier.Error(locales.SettingsLogErrorLevel(err.Error()))
						return
					}
					state.status, state.level = status, string(status.Level)
				})
			})
			ui.Box().Style(s.Width(240)).Children(func() {
				nui.Select(theme, value, logLevelOptions, func() nui.SelectOptions {
					v.observe()
					return nui.SelectOptions{Label: locales.SettingsLogLevelLabel(), Disabled: state.updating || state.updatingEnabled}
				}).DimDisabled(false)
			})
		})
	})
	v.section(theme, locales.SettingsLogMaintenanceLabel, false, nil, func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			nui.Button(theme, locales.SettingsLogOpenDir, func() nui.ButtonOptions {
				v.observe()
				return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.FolderOpen(), Loading: state.opening}
			}).OnClick(func() {
				state.opening = true
				open := v.Host.OpenLogDir
				run(v, "log-open", func() (struct{}, error) { return struct{}{}, open() }, func(_ struct{}, err error) {
					state.opening = false
					if err != nil {
						v.Notifier.Error(locales.SettingsLogErrorOpenDir(err.Error()))
					}
				})
			})
			nui.Button(theme, locales.SettingsLogClearLogs, func() nui.ButtonOptions {
				v.observe()
				return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Warning, Leading: lucide.Trash(), Loading: state.clearing}
			}).OnClick(func() {
				v.Confirm.Ask(confirmRequest(locales.SettingsLogClearLogs(), locales.SettingsLogClearLogsConfirm(), locales.SettingsLogClearLogs(), nui.Warning, func() {
					state.clearing = true
					clearLogs := v.Host.ClearLogs
					run(v, "log-clear", func() (struct{}, error) { return struct{}{}, clearLogs() }, func(_ struct{}, err error) {
						state.clearing = false
						if err != nil {
							v.Notifier.Error(locales.SettingsLogErrorClearLogs(err.Error()))
							return
						}
						v.Notifier.Success(locales.SettingsLogSuccessClearedLogs())
					})
				}))
			})
		})
	})
}

type storageState struct {
	size               proxyservice.LocalDataSize
	sequence           int
	pending            bool
	cacheDone, allDone bool
}

func (v *View) loadDataSize() {
	if v.Host.DataSize == nil {
		return
	}
	state := &v.storage
	state.sequence++
	sequence := state.sequence
	run(v, "data-size", v.Host.DataSize, func(size proxyservice.LocalDataSize, err error) {
		if err == nil && sequence == state.sequence {
			state.size = size
		}
	})
}

// clearData removes local data through the store, which refreshes the other
// windows even if this one closes first.
func (v *View) clearData(scope proxyservice.LocalDataClearScope, done *bool) {
	state := &v.storage
	if state.pending {
		return
	}
	state.pending, state.cacheDone, state.allDone = true, false, false
	v.notify()
	generation := v.generation
	v.Data.ClearLocalData(scope, func(err error) {
		if generation != v.generation || !v.started {
			return
		}
		defer v.notify()
		state.pending = false
		if err != nil {
			v.Notifier.Error(err.Error())
		} else {
			*done = true
		}
		v.loadDataSize()
	})
}

func formatSize(bytes int64) string {
	return logic.FormatFileSizeWith(bytes, logic.FileSizeOptions{Precision: 1})
}

func (v *View) dangerRow(theme nui.Theme, title, description func() string, color nui.Color, variant nui.Variant, run func()) {
	nui.Card(theme, func() nui.CardOptions {
		t := theme.Get()
		border := t.Border
		if color == nui.Error {
			border = t.Error.Alpha(.35).Over(t.Border)
		}
		return nui.CardOptions{Variant: nui.Subtle, Decoration: nui.Decoration{Slots: nui.Slots{nui.Root: s.BorderColor(border), nui.Body: s.Padding(12)}}}
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(title).Style(apptheme.FontSize(14), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Text }))
				ui.Text(description).Style(apptheme.FontSize(14), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
			})
			nui.Button(theme, locales.CommonClear, func() nui.ButtonOptions {
				v.observe()
				return nui.ButtonOptions{Color: color, Variant: variant, Leading: lucide.Trash(), Disabled: v.storage.pending, AccessibleLabel: title()}
			}).Style(s.NoShrink(true)).OnClick(run)
		})
	}).Style(s.Width(s.Fill))
}

func (v *View) storagePage(theme nui.Theme, draft *settingservice.Settings) {
	state := &v.storage
	cache, retention := draft.CacheConfig, draft.HistoryRetentionConfig
	v.section(theme, locales.SettingsSectionCache, false, nil, func() {
		row(theme, locales.SettingsCacheThresholdLabel, locales.SettingsCacheThresholdHint, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				number(v, theme, locales.SettingsCacheThresholdAccessibleLabel, &cache.BodyCacheThresholdBytes, 1, 1<<40, 1, nil)
				ui.Text(locales.SettingsUnitBytes).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
		})
		row(theme, locales.SettingsWsMaxMessagesLabel, locales.SettingsWsMaxMessagesHint, func() {
			number(v, theme, locales.SettingsWsMaxMessagesLabel, &cache.MaxWsMessages, 1, 1<<30, 1, nil)
		})
	})
	v.section(theme, locales.SettingsSectionHistoryRetention, false, nil, func() {
		row(theme, locales.SettingsHistoryRetentionEnabledLabel, locales.SettingsHistoryRetentionEnabledHint, func() {
			nui.Switch(theme, bind(v, &retention.Enabled), nui.SwitchOptions{}).Label(locales.SettingsHistoryRetentionEnabledLabel)
		})
		row(theme, locales.SettingsHistoryRetentionPeriodLabel, locales.SettingsHistoryRetentionPeriodHint, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				number(v, theme, locales.SettingsHistoryRetentionPeriodLabel, &retention.Value, 1, 9999, 1, func() bool { v.observe(); return !retention.Enabled })
				ui.Box().Style(s.Width(140)).Children(func() {
					nui.Select(theme, bind(v, &retention.Unit), func() []nui.Option[settingservice.HistoryRetentionUnit] {
						return []nui.Option[settingservice.HistoryRetentionUnit]{
							{Value: settingservice.HistoryRetentionUnitHour, Label: locales.SettingsHistoryRetentionUnitHour()},
							{Value: settingservice.HistoryRetentionUnitDay, Label: locales.SettingsHistoryRetentionUnitDay()},
							{Value: settingservice.HistoryRetentionUnitWeek, Label: locales.SettingsHistoryRetentionUnitWeek()},
							{Value: settingservice.HistoryRetentionUnitMonth, Label: locales.SettingsHistoryRetentionUnitMonth()},
							{Value: settingservice.HistoryRetentionUnitYear, Label: locales.SettingsHistoryRetentionUnitYear()},
						}
					}, func() nui.SelectOptions {
						v.observe()
						return nui.SelectOptions{Label: locales.SettingsHistoryRetentionUnitLabel(), Disabled: !retention.Enabled}
					})
				})
			})
		})
	})
	v.section(theme, locales.SettingsSectionExport, false, nil, func() {
		row(theme, locales.SettingsRedactHarLabel, nil, func() {
			nui.Switch(theme, bind(v, &draft.ExportConfig.RedactHAR), nui.SwitchOptions{}).Label(locales.SettingsRedactHarLabel)
		})
	})
	v.section(theme, locales.SettingsSectionDiskUsage, false, nil, func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
			tile := func(label func() string, value func() int64) {
				nui.Card(theme, nui.CardOptions{Variant: nui.Subtle, Decoration: nui.Decoration{Slots: nui.Slots{nui.Body: s.Of(s.Padding(9, 10), s.Gap(4))}}}, func() {
					ui.Text(label).Style(s.SingleLine(true), apptheme.FontSize(14), s.LineHeight(1.4), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Muted }))
					ui.Text(func() string { v.observe(); return formatSize(value()) }).Style(apptheme.FontSize(14), s.LineHeight(1.35), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Toned }))
				}).Style(s.MinWidth(118))
			}
			tile(locales.SettingsDiskUsageCache, func() int64 { return state.size.CacheBytes })
			tile(locales.SettingsDiskUsageHistory, func() int64 { return state.size.HistoryBytes })
			tile(locales.SettingsDiskUsageTotal, func() int64 { return state.size.CacheBytes + state.size.HistoryBytes })
		})
	})
	v.section(theme, locales.SettingsSectionDanger, true, nil, func() {
		ui.Show(func() bool { v.observe(); return state.cacheDone || state.allDone }, func() {
			nui.Alert(theme, func() nui.AlertOptions {
				v.observe()
				title := locales.SettingsClearCacheSuccess()
				if state.allDone {
					title = locales.SettingsClearAllDataSuccess()
				}
				return nui.AlertOptions{Title: title, Color: nui.Success, Variant: nui.Subtle}
			})
		})
		v.dangerRow(theme, locales.SettingsClearCacheFiles, locales.SettingsClearCacheFilesDesc, nui.Neutral, nui.Outline, func() {
			v.Confirm.Ask(confirmRequest(locales.SettingsClearCacheFiles(), locales.SettingsClearCacheFilesConfirm(), locales.CommonClear(), nui.Warning, func() { v.clearData(proxyservice.LocalDataScopeCache, &state.cacheDone) }))
		})
		v.dangerRow(theme, locales.SettingsClearAllData, locales.SettingsClearAllDataDesc, nui.Error, nui.Solid, func() {
			v.Confirm.Ask(confirmRequest(locales.SettingsClearAllData(), locales.SettingsClearAllDataConfirm(), locales.CommonClear(), nui.Error, func() { v.clearData(proxyservice.LocalDataScopeCacheAndHistory, &state.allDone) }))
		})
	})
}
