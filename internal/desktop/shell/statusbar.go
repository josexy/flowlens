package shell

import (
	"context"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	appservice "github.com/josexy/flowlens/internal/services/app_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	statusBarHeight  = 28
	githubProjectURL = "https://github.com/josexy/flowlens"
)

type environmentDialog struct {
	open    *ui.Signal[bool]
	loading *ui.Signal[bool]
	info    *ui.Signal[*appservice.EnvironmentInfo]
}

func (a *App) statusBar(theme nui.Theme) {
	a.Store.Settings.OnLayoutError = func(err error) { a.Notifier.Error(locales.StatusLayoutSaveFailed(err.Error())) }
	ui.OnCleanup(func() { a.Store.Settings.OnLayoutError = nil })
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(statusBarHeight), s.NoShrink(true), s.Align(s.Center), s.Justify(s.End), s.Padding(0, 16, 0, 16), s.Background(func() s.Color { return theme.Get().Background }))
	row.Draw(func(p *ui.Painter, bounds ui.Rect) {
		p.Fill(ui.Rect{X: bounds.X, Y: bounds.Y, W: bounds.W, H: 1 / p.Scale()}, theme.Peek().Border, 0)
	})
	row.Children(func() {
		if queue := a.Store.BreakpointQueue; queue != nil {
			ui.Show(func() bool { queue.Observe(); return len(queue.Items) > 0 || queue.CapacityWarning }, func() {
				label := func() string {
					queue.Observe()
					if queue.CapacityWarning {
						return locales.BreakpointsQueueFull()
					}
					return locales.BreakpointsWaiting(strconv.Itoa(len(queue.Items)))
				}
				ui.Box().Key("breakpoints").Style(s.Position(s.Absolute), s.Left(16), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					nui.Button(theme, label, nui.ButtonOptions{Leading: lucide.CirclePause(), Color: nui.Warning, Variant: nui.Soft, Size: nui.XS}).OnClick(func() {
						if a.Host.OpenBreakpoints != nil {
							a.Host.OpenBreakpoints()
						}
					})
				})
			})
		}
		counts := func() string {
			total, selected := 0, 0
			if a.Counts != nil {
				total, selected = a.Counts()
			}
			text := locales.StatusTotal(strconv.Itoa(total))
			if selected > 0 {
				text += " " + locales.StatusSelected(strconv.Itoa(selected))
			}
			return text
		}
		ui.Row().Style(s.Position(s.Absolute), s.Left(192), s.Right(192), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).IgnoreInput(true).Children(func() {
			ui.Text(counts).Style(s.SingleLine(true), s.Shrink(1), apptheme.FontSize(14), s.FontWeight(500), s.TextColor(func() s.Color { return theme.Get().Muted }))
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(func() {
			ui.Show(a.showLayoutToggle, func() {
				a.overviewToggle(theme, store.DistributionPanel, "distribution", lucide.Waypoints(), locales.OverviewShowDistribution, locales.OverviewHideDistribution)
				a.overviewToggle(theme, store.TimelinePanel, "timeline", lucide.ChartNoAxesColumn(), locales.OverviewShowTimeline, locales.OverviewHideTimeline)
			})
			a.statusButton(theme, "environment", func() statusAction {
				return statusAction{label: locales.StatusActionEnvironment(), icon: lucide.Info()}
			}, a.showEnvironment)
			a.statusButton(theme, "github", func() statusAction {
				return statusAction{label: locales.StatusActionGithub(), icon: widgets.GitHubIcon()}
			}, a.openGithub)
			a.statusButton(theme, "update", func() statusAction {
				label, icon, color := a.updateStatus()
				available := a.Store.Updater != nil && a.Store.Updater.Phase() == appservice.UpdatePhaseAvailable
				if available {
					if release := a.Store.Updater.Snapshot.Release; release != nil && release.Version != "" {
						label = locales.StatusUpdateAvailableVersion("v" + release.Version)
					}
				}
				return statusAction{label: label, icon: icon, color: color, notification: available}
			}, a.openUpdate)
			ui.Show(a.showLayoutToggle, func() {
				a.statusButton(theme, "layout", func() statusAction {
					settings := a.Store.Settings
					label, icon := locales.StatusSwitchHorizontalLayout(), lucide.Rows2()
					if settings.TrafficDetailLayout() == settingservice.TrafficDetailLayoutHorizontal {
						label, icon = locales.StatusSwitchVerticalLayout(), lucide.Columns2()
					}
					return statusAction{label: label, icon: icon, disabled: settings.Current == nil || settings.SavingTrafficDetailConfig}
				}, a.toggleDetailLayout)
			})
		})
	})
}

func (a *App) overviewToggle(theme nui.Theme, panel store.OverviewPanel, key string, icon *ui.SVG, show, hide func() string) {
	settings := a.Store.Settings
	on := func() bool {
		o := settings.TrafficOverview()
		if panel == store.DistributionPanel {
			return o.Distribution
		}
		return o.Timeline
	}
	button := a.statusButton(theme, key, func() statusAction {
		label := show
		if on() {
			label = hide
		}
		return statusAction{label: label(), icon: icon, disabled: settings.Current == nil}
	}, func() { settings.ToggleOverview(panel) })
	button.Role(ui.RoleSwitch).Checked(on).FocusRing(true).Style(theme.Style(func(t nui.Tokens) s.Attr {
		return s.Checked(s.Background(t.Primary.Alpha(.14)), s.TextColor(t.Primary))
	}))
	a.overviewToggles[panel] = button
	ui.OnCleanup(func() { a.overviewToggles[panel] = ui.Element{} })
}

// FocusOverviewToggle returns focus when its panel is dismissed.
func (a *App) FocusOverviewToggle(panel store.OverviewPanel) {
	if el := a.overviewToggles[panel]; el.Valid() {
		el.Focus(ui.FocusOptions{PreventScroll: true})
	}
}

// showLayoutToggle reports whether a traffic table, which the layout applies
// to, is on show.
func (a *App) showLayoutToggle() bool {
	a.Store.Workbench.Observe()
	if a.Store.Workbench.ActiveContent != store.ContentTraffic {
		return false
	}
	if a.Store.Workspace == nil {
		return true
	}
	switch a.Store.Workspace.ActiveTab().Type {
	case logic.TabTypeCapture, logic.TabTypeHistory:
		return true
	}
	return false
}

// updateStatus describes the update state for the status bar.
func (a *App) updateStatus() (string, *ui.SVG, nui.Color) {
	updater := a.Store.Updater
	if updater == nil {
		return locales.UpdaterActionCheck(), lucide.RefreshCw(), nui.Neutral
	}
	switch updater.Phase() {
	case appservice.UpdatePhaseReady:
		return locales.UpdaterActionRestart(), lucide.CircleCheck(), nui.Primary
	case appservice.UpdatePhaseError:
		return locales.StatusUpdateError(), lucide.CircleAlert(), nui.Error
	case appservice.UpdatePhaseChecking:
		return locales.UpdaterCheckingTitle(), lucide.LoaderCircle(), nui.Neutral
	case appservice.UpdatePhaseInstalling:
		return locales.UpdaterInstallingTitle(), lucide.LoaderCircle(), nui.Primary
	case appservice.UpdatePhaseAvailable:
		return locales.StatusUpdateAvailable(), lucide.Download(), nui.Primary
	}
	return locales.UpdaterActionCheck(), lucide.RefreshCw(), nui.Neutral
}

type statusAction struct {
	label                  string
	icon                   *ui.SVG
	color                  nui.Color
	disabled, notification bool
}

func (a *App) statusButton(theme nui.Theme, key string, read func() statusAction, run func()) ui.Element {
	action := ui.NewMemo(read)
	label := func() string { return action.Get().label }
	button := ui.ButtonBase().Key(key).Style(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		theme.Style(func(t nui.Tokens) s.Attr {
			fg := t.Muted
			switch action.Get().color {
			case nui.Primary:
				fg = t.Primary
			case nui.Error:
				fg = t.Error
			}
			return s.Of(s.TextColor(fg), s.Hover(s.Background(t.Primary.Alpha(.06)), s.TextColor(t.Primary)), s.Pressed(s.Background(t.Primary.Alpha(.08)), s.TextColor(t.Primary)))
		})).Label(label).Disabled(func() bool { return action.Get().disabled }).OnClick(run)
	button.Children(func() {
		ui.Icon(func() *ui.SVG { return action.Get().icon }).Style(s.Width(16), s.Height(16))
		ui.Show(func() bool { return action.Get().notification }, func() {
			ui.Box().Key("notification").Style(s.Position(s.Absolute), s.Top(1), s.Right(1), s.Width(7), s.Height(7), s.Radius(3.5), s.BorderWidth(1),
				theme.Style(func(t nui.Tokens) s.Attr { return s.Of(s.BorderColor(t.Background), s.Background(t.Success)) })).IgnoreInput(true).AccessHidden(true)
		})
	})
	nui.Tooltip(theme, button, label, nui.TooltipOptions{})
	return button
}

func (a *App) openGithub() {
	if a.Host.OpenURL == nil {
		return
	}
	if err := a.Host.OpenURL(githubProjectURL); err != nil {
		a.Notifier.Error(locales.StatusGithubOpenFailed(err.Error()))
	}
}

func (a *App) openUpdate() {
	if a.Host.OpenUpdate != nil {
		a.Host.OpenUpdate()
	}
}

func (a *App) toggleDetailLayout() {
	a.Store.Settings.ToggleTrafficDetailLayout(func(err error) {
		if err != nil {
			a.Notifier.Error(locales.StatusLayoutSaveFailed(err.Error()))
		}
	})
}

func (a *App) showEnvironment() {
	a.environment.open.Set(true)
	if a.environment.info.Peek() == nil && !a.environment.loading.Peek() {
		a.loadEnvironment()
	}
}

func (a *App) loadEnvironment() {
	if a.Host.Environment == nil {
		return
	}
	a.environment.loading.Set(true)
	load := a.Host.Environment
	runtime.Run(a.Store.Runtime.Jobs, "shell/environment", func(context.Context) (appservice.EnvironmentInfo, error) {
		return load(), nil
	}, func(info appservice.EnvironmentInfo, err error) {
		a.environment.loading.Set(false)
		if err != nil {
			a.Notifier.Error(locales.StatusEnvironmentLoadFailed(err.Error()))
			return
		}
		a.environment.info.Set(&info)
	})
}

func (a *App) environmentModal(theme nui.Theme) {
	nui.Modal(theme, a.environment.open, func() nui.ModalOptions { return nui.ModalOptions{Title: locales.StatusEnvironmentTitle()} }, func(palette nui.Theme) {
		a.Dispatcher.NoteModal()
		ui.Show(a.environment.loading, func() {
			ui.Row().Style(s.Width(s.Fill), s.MinHeight(112), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				widgets.Spinner(palette).Style(s.Width(16), s.Height(16), s.TextColor(func() s.Color { return palette.Get().Muted }))
				ui.Text(locales.AppLoading).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return palette.Get().Muted }))
			})
		})
		ui.Dynamic(func() {
			info := a.environment.info.Get()
			if info == nil {
				return
			}
			widgets.KeyValueTable(palette, []widgets.KeyValue{
				{Key: locales.StatusEnvironmentAppVersion(), Value: info.AppVersion},
				{Key: locales.StatusEnvironmentGo(), Value: info.GoVersion},
				{Key: locales.StatusEnvironmentMygo(), Value: info.MyGoVersion},
				{Key: locales.StatusEnvironmentBuildCommit(), Value: info.BuildCommit},
				{Key: locales.StatusEnvironmentPlatform(), Value: info.GOOS + "/" + info.GOARCH},
			})
		})
	})
}
