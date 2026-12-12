package settings

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const defaultFontID = "__default_font__"

type generalState struct {
	fonts                  []settingservice.FontOption
	fontsLoaded, fontsBusy bool
	fontRevision           uint64
}

func number[T ~int | ~int64](v *View, theme nui.Theme, label func() string, target *T, minimum, maximum, step float64, disabled func() bool) {
	draft := v.Data.Settings.Draft
	value := widgets.EditValue(func() float64 { v.observe(); return float64(*target) }, func(next float64) {
		if v.Data.Settings.Draft == draft && !v.committing {
			*target = T(next)
			v.syncDirty()
		}
	})
	ui.Box().Style(s.Width(176)).Children(func() {
		nui.InputNumber(theme, value, func() nui.InputNumberOptions {
			return nui.InputNumberOptions{InputOptions: nui.InputOptions{Label: label(), Disabled: disabled != nil && disabled()},
				Orientation: nui.Vertical, Min: nui.Set(minimum), Max: nui.Set(maximum), Step: step}
		})
	})
}

func (v *View) loadFonts() {
	state := &v.general
	if state.fontsLoaded || state.fontsBusy || v.Host.ListFonts == nil {
		return
	}
	state.fontsBusy = true
	list := v.Host.ListFonts
	run(v, "fonts", func() ([]settingservice.FontOption, error) { return list(), nil }, func(fonts []settingservice.FontOption, _ error) {
		state.fontsBusy, state.fontsLoaded, state.fonts = false, true, fonts
		state.fontRevision++
	})
}

func (v *View) fontItems(common *settingservice.CommonConfig) []nui.ListboxItem {
	items := []nui.ListboxItem{{ID: defaultFontID, Label: locales.SettingsFontDefault()}}
	seen := map[string]bool{defaultFontID: true}
	add := func(id, label string) {
		if id != "" && !seen[id] {
			seen[id] = true
			if label == "" {
				label = id
			}
			items = append(items, nui.ListboxItem{ID: id, Label: label})
		}
	}
	add(common.AppFontFamily, "")
	add(common.CodeFontFamily, "")
	for _, font := range v.general.fonts {
		add(font.Value, font.Label)
	}
	return items
}

func (v *View) fontRow(theme nui.Theme, label func() string, family *string, size *int, preview, fallback func() string, items *ui.Memo[[]nui.ListboxItem]) {
	row(theme, label, nil, func() {
		selected := widgets.EditValue(func() string {
			v.observe()
			if *family == "" {
				return defaultFontID
			}
			return *family
		}, func(id string) {
			if id == defaultFontID {
				id = ""
			}
			*family = id
			v.syncDirty()
		})
		ui.Box().Style(s.Width(320)).Children(func() {
			nui.SelectMenu(theme, selected, items, func() nui.SelectMenuOptions {
				v.observe()
				return nui.SelectMenuOptions{ListboxOptions: nui.ListboxOptions{Label: label()}, Loading: v.general.fontsBusy,
					SearchPlaceholder: locales.SettingsFontSearchPlaceholder(), OnOpenChange: func(open bool) {
						if open {
							v.loadFonts()
						}
					}}
			})
		})
		ui.Text(preview).Style(s.Font(func() string {
			if font := selected.Get(); font != defaultFontID {
				return font
			}
			return fallback()
		}), s.FontSize(func() float32 { v.observe(); return float32(*size) }), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
	})
}

func (v *View) sizeRow(theme nui.Theme, label func() string, value *int, minimum, maximum, fallback int) {
	row(theme, label, nil, func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			number(v, theme, label, value, float64(minimum), float64(maximum), 1, nil)
			ui.Text(locales.SettingsUnitPixels).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
			nui.Button(theme, "", func() nui.ButtonOptions {
				v.observe()
				return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: lucide.RotateCcw(), Disabled: *value == fallback, AccessibleLabel: locales.SettingsFontSizeReset() + " " + label()}
			}).OnClick(func() { *value = fallback; v.syncDirty() })
		})
	})
}

func (v *View) colorRow(theme nui.Theme, label func() string, names []string, target *string) {
	row(theme, label, nil, func() {
		value := bind(v, target)
		ui.Box().Style(s.Width(320)).Children(func() {
			const size, gap = 12, 8
			choices := func() []nui.Option[string] {
				items := make([]nui.Option[string], len(names))
				for i, id := range names {
					colors, _ := nui.PaletteByName(id)
					items[i] = option(id, paletteText(id))
					items[i].Build = func(nui.Theme) {
						ui.Row().Style(s.Align(s.Center), s.Gap(gap)).Children(func() {
							ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Background(colors.Shade(500)), s.NoShrink(true)).AccessHidden(true)
							ui.Text(func() string { return paletteText(id) }).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						})
					}
				}
				return items
			}
			nui.Select(theme, value, choices, func() nui.SelectOptions {
				return nui.SelectOptions{Label: label(), Decoration: nui.Decoration{Slots: nui.Slots{nui.Label: s.PaddingStart(size + gap)}}}
			}).DimDisabled(false)
			ui.Box().Style(s.Position(s.Absolute), s.Left(10), s.Top(0), s.Bottom(0), s.Width(size), s.Align(s.Center), s.Justify(s.Center)).IgnoreInput(true).AccessHidden(true).Children(func() {
				ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Background(func() s.Color { colors, _ := nui.PaletteByName(value.Get()); return colors.Shade(500) }))
			})
		})
	})
}

func choice[T comparable](v *View, theme nui.Theme, label func() string, target *T, options func() []nui.Option[T], disabled func() bool) {
	ui.Box().Style(s.Width(320)).Children(func() {
		nui.Select(theme, bind(v, target), options, func() nui.SelectOptions {
			v.observe()
			return nui.SelectOptions{Label: label(), Disabled: disabled != nil && disabled()}
		})
	})
}

func (v *View) generalPage(theme nui.Theme, draft *settingservice.Settings) {
	common, window := draft.CommonConfig, draft.WindowConfig
	v.section(theme, locales.SettingsSectionAppearance, false, nil, func() {
		v.colorRow(theme, locales.SettingsThemeColorsPrimary, nui.PrimaryPaletteNames(), &common.ThemePrimaryColor)
		v.colorRow(theme, locales.SettingsThemeColorsNeutral, nui.NeutralPaletteNames(), &common.ThemeNeutralColor)
		row(theme, locales.SettingsAnimationsLabel, locales.SettingsAnimationsHint, func() {
			value := widgets.EditValue(func() bool { v.observe(); return !common.DisableAnimations }, func(on bool) { common.DisableAnimations = !on; v.syncDirty() })
			nui.Switch(theme, value, nui.SwitchOptions{}).DimDisabled(false).Label(locales.SettingsAnimationsLabel)
		})
		type fonts struct {
			app, code, locale string
			revision          uint64
		}
		c := ui.Current()
		source := ui.NewMemo(func() fonts {
			v.observe()
			return fonts{common.AppFontFamily, common.CodeFontFamily, c.Locale(), v.general.fontRevision}
		})
		items := ui.NewMemoFunc(func() []nui.ListboxItem { source.Get(); return v.fontItems(common) }, nil)
		v.fontRow(theme, locales.SettingsAppFontLabel, &common.AppFontFamily, &common.AppFontSize, locales.SettingsFontPreviewText, func() string { return theme.Get().Font }, items)
		v.sizeRow(theme, locales.SettingsAppFontSizeLabel, &common.AppFontSize, apptheme.MinAppFontSize, apptheme.MaxAppFontSize, apptheme.DefaultAppFontSize)
		v.fontRow(theme, locales.SettingsCodeFontLabel, &common.CodeFontFamily, &common.CodeFontSize, locales.SettingsCodeFontPreviewText, func() string { return theme.Get().MonoFont }, items)
		v.sizeRow(theme, locales.SettingsCodeFontSizeLabel, &common.CodeFontSize, apptheme.MinCodeFontSize, apptheme.MaxCodeFontSize, apptheme.DefaultCodeFontSize)
	})
	v.section(theme, locales.SettingsSectionBehavior, false, nil, func() {
		row(theme, locales.SettingsWindowFrameModeLabel, nil, func() {
			choice(v, theme, locales.SettingsWindowFrameModeLabel, &window.FrameMode, func() []nui.Option[settingservice.WindowFrameMode] {
				return []nui.Option[settingservice.WindowFrameMode]{
					{Value: settingservice.WindowFrameModeCustom, Label: locales.SettingsWindowFrameModeCustom()},
					{Value: settingservice.WindowFrameModeSystem, Label: locales.SettingsWindowFrameModeSystem()},
				}
			}, nil)
		})
		row(theme, locales.SettingsMainWindowCloseBehaviorLabel, nil, func() {
			choice(v, theme, locales.SettingsMainWindowCloseBehaviorLabel, &window.MainWindowCloseBehavior, func() []nui.Option[settingservice.MainWindowCloseBehavior] {
				return []nui.Option[settingservice.MainWindowCloseBehavior]{
					{Value: settingservice.MainWindowCloseBehaviorHideToTray, Label: locales.SettingsMainWindowCloseBehaviorHideToTray()},
					{Value: settingservice.MainWindowCloseBehaviorQuit, Label: locales.SettingsMainWindowCloseBehaviorQuit()},
				}
			}, nil)
		})
		ui.Show(func() bool { v.observe(); return window.FrameMode != v.Data.Settings.ActiveFrameMode }, func() {
			nui.Alert(theme, func() nui.AlertOptions {
				return nui.AlertOptions{Title: locales.SettingsWindowFrameModeRestartNotice(), Color: nui.Warning, Variant: nui.Soft}
			})
		})
	})
	v.section(theme, locales.SettingsSectionUpdates, false, nil, func() {
		config := draft.UpdateConfig
		row(theme, locales.SettingsUpdatesAutomatic, nil, func() {
			nui.Switch(theme, bind(v, &config.AutoCheckEnabled), nui.SwitchOptions{}).DimDisabled(false).Label(locales.SettingsUpdatesAutomatic)
		})
		row(theme, locales.SettingsUpdatesInterval, nil, func() {
			choice(v, theme, locales.SettingsUpdatesInterval, &config.CheckInterval, func() []nui.Option[settingservice.UpdateCheckInterval] {
				return []nui.Option[settingservice.UpdateCheckInterval]{
					{Value: settingservice.UpdateCheckInterval6Hours, Label: locales.SettingsUpdatesEvery6Hours()},
					{Value: settingservice.UpdateCheckInterval12Hours, Label: locales.SettingsUpdatesEvery12Hours()},
					{Value: settingservice.UpdateCheckIntervalDaily, Label: locales.SettingsUpdatesDaily()},
					{Value: settingservice.UpdateCheckIntervalWeekly, Label: locales.SettingsUpdatesWeekly()},
				}
			}, func() bool { return !config.AutoCheckEnabled })
		})
	})
}
