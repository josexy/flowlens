package settings

import (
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
	fonts                                                  []settingservice.FontOption
	fontsLoaded, fontsBusy                                 bool
	appFont, codeFont                                      nui.SelectMenuState
	appValue, codeValue                                    nui.SelectionState[string]
	primaryChoice, neutralChoice, frameChoice, closeChoice widgets.SelectState[string]
	updateInterval                                         widgets.SelectState[settingservice.UpdateCheckInterval]
	fontLocale, appFamily, codeFamily                      string
	fontRevision, seenFontRevision                         uint64
	fontReady                                              bool
	appSize, codeSize                                      integerField
}

// integerField edits an integer with bounds.
type integerField struct {
	value nui.Optional[float64]
	state nui.NumberState
	seen  int
	ready bool
}

func (f *integerField) build(c *ui.Context, theme nui.Theme, key, label string, target *int, minimum, maximum, step float64, disabled bool) {
	if !f.ready || *target != f.seen {
		f.value, f.seen, f.ready = nui.Set(float64(*target)), *target, true
	}
	ui.Box(c.Key(key)).Width(176).Children(func() {
		nui.InputNumber(c.Key("input"), theme, &f.value, &f.state, nui.InputNumberOptions{Label: label, Disabled: disabled, Orientation: nui.Vertical, Min: nui.Set(minimum), Max: nui.Set(maximum), Step: step})
	})
	if f.value.Set {
		*target = int(f.value.Value)
		f.seen = *target
	}
}

func (v *View) loadFonts() {
	state := &v.general
	if state.fontsLoaded || state.fontsBusy || v.Host.ListFonts == nil {
		return
	}
	state.fontsBusy = true
	run(v, "fonts", func() ([]settingservice.FontOption, error) { return v.Host.ListFonts(), nil }, func(fonts []settingservice.FontOption, _ error) {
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

// prepareFonts rebuilds submitted data only after discovery, locale or a saved
// font changes, including a configured family missing from the system list.
func (v *View) prepareFonts(locale string, common *settingservice.CommonConfig) {
	state := &v.general
	if state.fontReady && state.fontLocale == locale && state.seenFontRevision == state.fontRevision && state.appFamily == common.AppFontFamily && state.codeFamily == common.CodeFontFamily {
		return
	}
	items := v.fontItems(common)
	state.appFont.SetItems(items)
	state.codeFont.SetItems(items)
	state.fontReady, state.fontLocale, state.seenFontRevision = true, locale, state.fontRevision
	state.appFamily, state.codeFamily = common.AppFontFamily, common.CodeFontFamily
}

func (v *View) fontRow(c *ui.Context, palette nui.Theme, key, label string, family *string, size int, preview string, state *nui.SelectMenuState, selected *nui.SelectionState[string], fallback string) {
	row(c, palette, key, label, "", func() {
		current := defaultFontID
		if *family != "" {
			current = *family
		}
		if selected.Len() != 1 || !selected.Has(current) {
			selected.Set([]string{current})
		}
		ui.Box(c.Key("menu")).Width(320).Children(func() {
			nui.SelectMenu(c.Key("select"), palette, selected, state, nui.SelectMenuOptions{
				ListboxOptions: nui.ListboxOptions{Label: label, Loading: v.general.fontsBusy, OnChange: func() {
					values := selected.Values()
					if len(values) == 1 {
						*family = values[0]
						if *family == defaultFontID {
							*family = ""
						}
					}
				}}, SearchPlaceholder: locales.SettingsFontSearchPlaceholder(),
				OnOpenChange: func(open bool) {
					if open {
						v.loadFonts()
					}
				},
			})
		})
		font := *family
		if font == "" {
			font = fallback
		}
		ui.Text(c.Key("preview"), preview).Font(font).FontSize(float32(size)).TextColor(palette.Muted).FillWidth()
	})
}

func paletteOptions(names []string) []nui.ListboxItem {
	items := make([]nui.ListboxItem, len(names))
	for index, name := range names {
		items[index] = nui.ListboxItem{ID: name, Label: paletteText(name)}
	}
	return items
}

func (v *View) sizeRow(c *ui.Context, palette nui.Theme, key, label string, field *integerField, value *int, minimum, maximum, fallback int) {
	row(c, palette, key, label, "", func() {
		ui.Row(c.Key("line")).Gap(6).AlignItems(ui.Center).Disabled(v.committing).DimDisabled(false).Children(func() {
			field.build(c, palette, "number", label, value, float64(minimum), float64(maximum), 1, false)
			ui.Text(c, locales.SettingsUnitPixels()).FontSize(apptheme.TextSize(c, 14)).TextColor(palette.Muted)
			blocked := v.committing || *value == fallback
			reset := nui.Button(c.Key("reset"), palette, "", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: lucide.RotateCcw(), Disabled: *value == fallback, AccessibleLabel: locales.SettingsFontSizeReset() + " " + label})
			if !blocked {
				reset.OnClick(func() { *value = fallback })
			}
		})
	})
}

func (v *View) generalPage(c *ui.Context, palette nui.Theme, draft *settingservice.Settings) {
	common, window := draft.CommonConfig, draft.WindowConfig
	state := &v.general
	v.section(c, palette, "appearance", locales.SettingsSectionAppearance(), false, nil, func() {
		colorRow := func(key, label string, names []string, target *string, choice *widgets.SelectState[string]) {
			const swatchSize, swatchGap = 12, 8
			row(c, palette, key, label, "", func() {
				ui.Box(c.Key("menu")).Width(320).Children(func() {
					choices := choice.Prepare(c.Locale(), func() []nui.Option[string] {
						options := make([]nui.Option[string], len(names))
						for index, item := range paletteOptions(names) {
							options[index] = option(item.ID, item.Label)
							colors, _ := nui.PaletteByName(item.ID)
							options[index].Build = func(c *ui.Context, _ nui.Theme) {
								ui.Box(c).Size(swatchSize, swatchSize).Radius(swatchSize / 2).Background(colors.Shade(500)).Shrink(0).AccessHidden(true)
								ui.Text(c, item.Label).SingleLine().Grow(1).MinWidth(0)
							}
						}
						return options
					})
					select_ := nui.Select(c.Key("select"), palette, target, choices, nui.SelectOptions{
						Label: label, Disabled: v.committing,
						Style: func(slot nui.Slot, element ui.Element) {
							switch slot {
							case nui.Label:
								element.PaddingStart(swatchSize + swatchGap)
							case nui.Item:
								element.AlignItems(ui.Center).Gap(swatchGap)
							}
						},
					}).DimDisabled(false)
					select_.Children(func() {
						colors, _ := nui.PaletteByName(*target)
						ui.Box(c.Key("swatch")).Absolute().Left(10).Top(0).Bottom(0).Width(swatchSize).Center().IgnoreInput(true).AccessHidden(true).Children(func() {
							ui.Box(c).Size(swatchSize, swatchSize).Radius(swatchSize / 2).Background(colors.Shade(500))
						})
					})
				})
			})
		}
		colorRow("primary", locales.SettingsThemeColorsPrimary(), nui.PrimaryPaletteNames(), &common.ThemePrimaryColor, &state.primaryChoice)
		colorRow("neutral", locales.SettingsThemeColorsNeutral(), nui.NeutralPaletteNames(), &common.ThemeNeutralColor, &state.neutralChoice)
		row(c, palette, "animations", locales.SettingsAnimationsLabel(), locales.SettingsAnimationsHint(), func() {
			enabled := !common.DisableAnimations
			nui.Switch(c.Key("switch"), palette, &enabled, nui.SwitchOptions{Disabled: v.committing}).DimDisabled(false).
				Label(locales.SettingsAnimationsLabel()).OnClick(func() { common.DisableAnimations = !enabled })
		})
		v.prepareFonts(c.Locale(), common)
		v.fontRow(c, palette, "app-font", locales.SettingsAppFontLabel(), &common.AppFontFamily, common.AppFontSize, locales.SettingsFontPreviewText(), &state.appFont, &state.appValue, palette.Font)
		v.sizeRow(c, palette, "app-size", locales.SettingsAppFontSizeLabel(), &state.appSize, &common.AppFontSize, apptheme.MinAppFontSize, apptheme.MaxAppFontSize, apptheme.DefaultAppFontSize)
		v.fontRow(c, palette, "code-font", locales.SettingsCodeFontLabel(), &common.CodeFontFamily, common.CodeFontSize, locales.SettingsCodeFontPreviewText(), &state.codeFont, &state.codeValue, palette.MonoFont)
		v.sizeRow(c, palette, "code-size", locales.SettingsCodeFontSizeLabel(), &state.codeSize, &common.CodeFontSize, apptheme.MinCodeFontSize, apptheme.MaxCodeFontSize, apptheme.DefaultCodeFontSize)
	})
	v.section(c, palette, "behavior", locales.SettingsSectionBehavior(), false, nil, func() {
		row(c, palette, "frame", locales.SettingsWindowFrameModeLabel(), "", func() {
			value := string(window.FrameMode)
			ui.Box(c.Key("menu")).Width(320).Children(func() {
				nui.Select(c.Key("select"), palette, &value, state.frameChoice.Prepare(c.Locale(), func() []nui.Option[string] {
					return []nui.Option[string]{
						option(string(settingservice.WindowFrameModeCustom), locales.SettingsWindowFrameModeCustom()),
						option(string(settingservice.WindowFrameModeSystem), locales.SettingsWindowFrameModeSystem()),
					}
				}), nui.SelectOptions{Label: locales.SettingsWindowFrameModeLabel()})
			})
			window.FrameMode = settingservice.WindowFrameMode(value)
		})
		row(c, palette, "close", locales.SettingsMainWindowCloseBehaviorLabel(), "", func() {
			value := string(window.MainWindowCloseBehavior)
			ui.Box(c.Key("menu")).Width(320).Children(func() {
				nui.Select(c.Key("select"), palette, &value, state.closeChoice.Prepare(c.Locale(), func() []nui.Option[string] {
					return []nui.Option[string]{
						option(string(settingservice.MainWindowCloseBehaviorHideToTray), locales.SettingsMainWindowCloseBehaviorHideToTray()),
						option(string(settingservice.MainWindowCloseBehaviorQuit), locales.SettingsMainWindowCloseBehaviorQuit()),
					}
				}), nui.SelectOptions{Label: locales.SettingsMainWindowCloseBehaviorLabel()})
			})
			window.MainWindowCloseBehavior = settingservice.MainWindowCloseBehavior(value)
		})
		if window.FrameMode != v.Data.Settings.ActiveFrameMode {
			nui.Alert(c.Key("restart"), palette, nui.AlertOptions{Title: locales.SettingsWindowFrameModeRestartNotice(), Color: nui.Warning, Variant: nui.Soft})
		}
	})
	v.section(c, palette, "updates", locales.SettingsSectionUpdates(), false, nil, func() {
		config := draft.UpdateConfig
		row(c, palette, "automatic", locales.SettingsUpdatesAutomatic(), "", func() {
			nui.Switch(c.Key("switch"), palette, &config.AutoCheckEnabled, nui.SwitchOptions{Disabled: v.committing}).
				DimDisabled(false).Label(locales.SettingsUpdatesAutomatic())
		})
		row(c, palette, "interval", locales.SettingsUpdatesInterval(), "", func() {
			ui.Box(c.Key("menu")).Width(320).Children(func() {
				nui.Select(c.Key("select"), palette, &config.CheckInterval, state.updateInterval.Prepare(c.Locale(), func() []nui.Option[settingservice.UpdateCheckInterval] {
					return []nui.Option[settingservice.UpdateCheckInterval]{
						{Value: settingservice.UpdateCheckInterval6Hours, Label: locales.SettingsUpdatesEvery6Hours()},
						{Value: settingservice.UpdateCheckInterval12Hours, Label: locales.SettingsUpdatesEvery12Hours()},
						{Value: settingservice.UpdateCheckIntervalDaily, Label: locales.SettingsUpdatesDaily()},
						{Value: settingservice.UpdateCheckIntervalWeekly, Label: locales.SettingsUpdatesWeekly()},
					}
				}), nui.SelectOptions{Label: locales.SettingsUpdatesInterval(), Disabled: !config.AutoCheckEnabled}).
					DimDisabled(!config.AutoCheckEnabled)
			})
		})
	})
}
