// Package startupfailure builds the window FlowLens shows when it cannot start,
// so the user sees why and can retry instead of the application vanishing.
package startupfailure

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Stage is the startup step that failed.
type Stage string

// Startup steps, in the order they run.
const (
	StageDatabase Stage = "database"
	StageSettings Stage = "settings"
	StageServices Stage = "services"
)

// Failure is why startup stopped.
type Failure struct {
	Stage Stage
	Error string
}

// View is the content of the startup failure window.
type View struct {
	Config nui.AppConfig
	// Retry runs startup again and blocks until it ends. On failure the
	// application reports it with Fail; on success it replaces the window.
	Retry    func()
	OpenLogs func() error
	Quit     func()
	// Spawn runs slow work off the main thread and Post returns to it.
	Spawn func(func())
	Post  func(func())

	state *ui.Signal[retryState]
}

type retryState struct {
	failure           Failure
	retrying, opening bool
	notice            string
}

func (v *View) current() *ui.Signal[retryState] {
	if v.state == nil {
		v.state = ui.NewSignal(retryState{})
	}
	return v.state
}

// Fail shows why the latest attempt failed and allows another.
func (v *View) Fail(failure Failure) {
	state := v.current().Peek()
	state.failure, state.retrying, state.notice = failure, false, ""
	v.state.Set(state)
}

// Retrying reports whether resources from an attempt still need releasing.
func (v *View) Retrying() bool { return v.current().Get().retrying }

func (v *View) retry() {
	state := v.current().Peek()
	if state.retrying {
		return
	}
	state.retrying, state.notice = true, ""
	v.state.Set(state)
	v.Spawn(v.Retry)
}

func (v *View) openLogs() {
	state := v.current().Peek()
	if state.opening {
		return
	}
	state.opening, state.notice = true, ""
	v.state.Set(state)
	open, post := v.OpenLogs, v.Post
	v.Spawn(func() {
		err := open()
		post(func() {
			next := v.state.Peek()
			next.opening = false
			if err != nil {
				next.notice = err.Error()
			}
			v.state.Set(next)
		})
	})
}

func stageLabel(stage Stage) string {
	switch stage {
	case StageDatabase:
		return locales.StartupFailureStageDatabase()
	case StageSettings:
		return locales.StartupFailureStageSettings()
	default:
		return locales.StartupFailureStageServices()
	}
}

// Build shows the window.
func (v *View) Build() {
	state := v.current()
	theme := apptheme.Begin(func() nui.AppConfig { return v.Config })
	ui.Column().Key("startup-failure").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return theme.Get().Background }), s.Padding(24), s.Gap(16)).Children(func() {
		ui.Column().Key("head").Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text(locales.StartupFailureTitle).Style(apptheme.FontSize(18), s.FontWeight(s.Bold), s.TextColor(func() s.Color { return theme.Get().Highlighted }), s.Width(s.Fill))
			ui.Text(locales.StartupFailureDescription).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
		})
		label := func() string { return stageLabel(state.Get().failure.Stage) }
		ui.Row().Key("stage").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Role(ui.RoleStatus).Label(label).Children(func() {
			ui.Icon(lucide.CircleX()).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(func() s.Color { return theme.Get().Error }))
			ui.Text(label).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Error }))
		})
		ui.ScrollView().Key("details").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Radius(8), s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Get().Border }), s.Background(func() s.Color { return theme.Get().Elevated })).Children(func() {
			ui.Column().Key("text").Style(s.Width(s.Fill), s.Padding(12, 16)).Children(func() {
				ui.Text(func() string { return state.Get().failure.Error }).Key("error").Style(apptheme.FontSize(13), s.TextColor(func() s.Color { return theme.Get().Text }), s.Width(s.Fill)).Role(ui.RoleAlert).Selectable()
			})
		})
		ui.Show(func() bool { return state.Get().notice != "" }, func() {
			ui.Text(func() string { return locales.StartupFailureOpenLogsFailed(state.Get().notice) }).Key("notice").Style(apptheme.FontSize(13), s.TextColor(func() s.Color { return theme.Get().Error }), s.Width(s.Fill)).Role(ui.RoleAlert).Selectable()
		})
		ui.Row().Key("actions").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			nui.Button(theme, locales.StartupFailureOpenLogs, func() nui.ButtonOptions {
				return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.FolderOpen(), Loading: state.Get().opening}
			}).OnClick(v.openLogs)
			ui.Box().Style(s.Grow(1))
			nui.Button(theme, locales.StartupFailureQuit, func() nui.ButtonOptions {
				return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Disabled: v.Retrying()}
			}).OnClick(func() {
				if !v.Retrying() {
					v.Quit()
				}
			})
			nui.Button(theme, locales.StartupFailureRetry, func() nui.ButtonOptions {
				return nui.ButtonOptions{Leading: lucide.RotateCw(), Loading: v.Retrying()}
			}).OnClick(v.retry)
		})
	})
}
