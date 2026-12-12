package shell

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const primarySidebarWidth = 44

type sidebarItem struct {
	section store.WorkspaceSection
	label   func() string
	icon    func() *ui.SVG
}

var sidebarItems = []sidebarItem{
	{store.WorkspaceCapture, locales.MenuCapture, lucide.Radio},
	{store.WorkspaceCategory, locales.MenuCategory, lucide.FolderOpen},
	{store.WorkspaceAPICollection, locales.MenuApiCollection, lucide.GitBranch},
	{store.WorkspaceRewriteRules, locales.MenuRewriteRules, lucide.Repeat2},
	{store.WorkspaceBreakpoints, locales.MenuBreakpoints, lucide.CirclePause},
	{store.WorkspacePythonPlugins, locales.MenuPythonPlugins, lucide.FileCode},
	{store.WorkspaceMemStats, locales.MenuMemstats, lucide.Activity},
}

func nextThemeMode(mode string) string {
	switch mode {
	case theme.ModeAuto:
		return theme.ModeLight
	case theme.ModeLight:
		return theme.ModeDark
	default:
		return theme.ModeAuto
	}
}

func themeModeLabel(mode string) string {
	switch mode {
	case theme.ModeLight:
		return locales.ThemeLight()
	case theme.ModeDark:
		return locales.ThemeDark()
	default:
		return locales.ThemeAuto()
	}
}

func themeModeIcon(mode string) *ui.SVG {
	switch mode {
	case theme.ModeLight:
		return lucide.Sun()
	case theme.ModeDark:
		return lucide.Moon()
	default:
		return lucide.MonitorSmartphone()
	}
}

func (a *App) primarySidebar(palette nui.Theme) {
	column := ui.Column().Style(s.Width(primarySidebarWidth), s.NoShrink(true), s.Height(s.Fill), s.Padding(6, 4, 4, 4),
		s.BorderWidth(0, 1, 0, 0), s.Shadow(s.BoxShadow{X: 8, Blur: 20, Spread: -18, Color: s.RGBA(15, 23, 42, 0.32)}),
		palette.Style(func(t nui.Tokens) s.Attr { return s.Of(s.Background(t.Elevated), s.BorderColor(t.Border)) }))
	column.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			for _, item := range sidebarItems {
				active := func() bool { a.Store.Workbench.Observe(); return a.Store.Workbench.ActiveSection == item.section }
				a.sidebarButton(palette, string(item.section), item.label, item.icon, active, sectionCommands[item.section], func() {
					a.Store.Workbench.ActivateSection(item.section)
				})
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Margin(6, 0, 0, 0), s.Padding(4, 0, 4, 0)).Children(func() {
			a.sidebarButton(palette, "theme", func() string { return themeModeLabelText(a.currentThemeMode()) }, func() *ui.SVG { return themeModeIcon(a.currentThemeMode()) }, nil, "", a.toggleThemeMode)
			a.sidebarButton(palette, "language", locales.LanguageSwitch, lucide.Languages, nil, "", a.toggleLanguage)
			a.sidebarButton(palette, "settings", locales.MenuSettings, lucide.Settings, nil, shortcuts.AppOpenSettings, a.openSettings)
		})
	})
}

func themeModeLabelText(mode string) string { return locales.ThemeTooltip(themeModeLabel(mode)) }

func (a *App) sidebarButton(palette nui.Theme, key string, label func() string, icon func() *ui.SVG, active func() bool, command string, run func()) {
	button := ui.ButtonBase().Key(key).Group().Style(s.Width(s.Fill), s.Height(primarySidebarWidth-8), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		palette.Style(func(t nui.Tokens) s.Attr {
			if active != nil && active() {
				return s.Of(s.Background(t.Primary.Alpha(0.12).Over(t.Elevated)), s.TextColor(t.Primary))
			}
			return s.Of(s.TextColor(t.Muted), s.Hover(s.TextColor(t.Text)), s.Pressed(s.TextColor(t.Text)))
		})).Label(label).OnClick(run)
	button.Children(func() {
		if active != nil {
			ui.Box().Key("indicator").Style(s.Position(s.Absolute), s.Left(3), s.Width(2), s.Radius(1), palette.Style(func(t nui.Tokens) s.Attr {
				if active() {
					return s.Of(s.Top(9), s.Bottom(9), s.Background(t.Primary))
				}
				preview := s.Background(t.Primary.Alpha(.38))
				return s.Of(s.Top(12), s.Bottom(12), s.GroupHover(preview), s.GroupPressed(preview))
			})).IgnoreInput(true)
		}
		ui.Icon(icon).Style(s.Width(18), s.Height(18), s.NoShrink(true))
	})
	nui.Tooltip(palette, button, label, func() nui.TooltipOptions {
		return nui.TooltipOptions{Kbds: a.kbds(command)}
	})
}

// sectionCommands are the shortcuts that show each section.
var sectionCommands = map[store.WorkspaceSection]string{
	store.WorkspaceCapture:       shortcuts.WorkbenchCapture,
	store.WorkspaceCategory:      shortcuts.WorkbenchCategory,
	store.WorkspaceAPICollection: shortcuts.WorkbenchAPICollection,
	store.WorkspaceRewriteRules:  shortcuts.WorkbenchRewriteRules,
	store.WorkspaceBreakpoints:   shortcuts.WorkbenchBreakpoints,
	store.WorkspacePythonPlugins: shortcuts.WorkbenchPythonPlugins,
	store.WorkspaceMemStats:      shortcuts.WorkbenchMemStats,
}

// kbds returns the keys bound to a command, for tooltips.
func (a *App) kbds(commandID string) []string {
	command, ok := shortcuts.CommandByID(commandID)
	if !ok {
		return nil
	}
	config := a.Store.Settings.Shortcuts()
	resolved := shortcuts.ResolveCommand(command, config)
	if resolved.Binding == nil {
		return nil
	}
	return shortcuts.KbdKeys(resolved.Binding, a.MacOS)
}

func (a *App) currentThemeMode() string { return a.Store.Settings.Theme().Mode }

func (a *App) toggleThemeMode() {
	if err := a.Store.Settings.SetThemeMode(nextThemeMode(a.currentThemeMode())); err != nil {
		a.Notifier.Error(err.Error())
	}
}

func (a *App) toggleLanguage() {
	next := "zh"
	if a.Store.Settings.Language() == "zh" {
		next = "en"
	}
	if err := a.Store.Settings.SetLanguage(next); err != nil {
		a.Notifier.Error(err.Error())
	}
}
