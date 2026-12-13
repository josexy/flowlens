// Package settings builds the Settings window.
package settings

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/logger"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	pythonpluginservice "github.com/josexy/flowlens/internal/services/python_plugin_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// FilePicker describes a file dialog: its title, the message the platform
// shows where it has one (macOS), and the files it offers by extension
// under FilterName, besides all files.
type FilePicker struct {
	Title, Message, FilterName string
	Patterns                   []string
}

// Host is what the window needs from the services.
type Host struct {
	ListFonts   func() []settingservice.FontOption
	CAInfo      func() (*settingservice.CACertificateInfo, error)
	CATrust     func() (*settingservice.CACertificateTrustStatus, error)
	GenerateCA  func(overwrite bool) error
	InstallCA   func(fingerprint string) error
	UninstallCA func(fingerprint string) error
	PickFile    func(FilePicker) (string, error)
	PickFiles   func(FilePicker) ([]string, error)
	// RestartProxy restarts a running proxy so that saved changes take effect.
	RestartProxy func()

	LogStatus  func() (*logger.LogStatus, error)
	SetLog     func(enabled bool) (*logger.LogStatus, error)
	SetLevel   func(level logger.LogLevel) (*logger.LogStatus, error)
	ClearLogs  func() error
	OpenLogDir func() error

	DataSize func() (proxyservice.LocalDataSize, error)

	PythonStatus func() (*pythonpluginservice.RuntimeStatus, error)
	TestPython   func(path string) (*pythonpluginservice.RuntimeStatus, error)
	FindPython   func(path string) ([]pythonpluginservice.InterpreterCandidate, error)

	// Frame is the window's title bar in custom title bar mode.
	Frame widgets.WindowFrame
	// Close closes the window.
	Close func()
}

// Sections of the window.
const (
	tabGeneral   = "general"
	tabProxy     = "proxy"
	tabPython    = "pythonPlugins"
	tabShortcuts = "shortcuts"
	tabLogs      = "logs"
	tabStorage   = "storage"
)

const saveNoticeDuration = 5 * time.Second

// View is the content of the Settings window.
type View struct {
	Data       *store.Store
	Host       Host
	Dispatcher *shortcuts.Dispatcher
	Notifier   *widgets.Notifier
	Confirm    *widgets.ConfirmDialog
	// sections counts the sections built on the page so far.
	sections int
	MacOS    bool

	tab            *ui.Signal[string]
	revision       *ui.Signal[uint64]
	generation     uint64
	pickerRevision uint64
	committing     bool
	notice         string
	noticeKind     nui.Color
	notices        *ui.Signal[uint64]
	showNotice     bool

	general   generalState
	proxy     proxyState
	python    pythonState
	shortcuts shortcutState
	logs      logState
	storage   storageState
	started   bool
}

// New returns the window's content.
func New(data *store.Store, host Host, dispatcher *shortcuts.Dispatcher, notifier *widgets.Notifier, confirm *widgets.ConfirmDialog) *View {
	return &View{
		Data: data, Host: host, Dispatcher: dispatcher, Notifier: notifier, Confirm: confirm, MacOS: shortcuts.IsMacOS(),
		tab: ui.NewSignal(tabGeneral), revision: ui.NewSignal(uint64(0)), notices: ui.NewSignal(uint64(0)),
		proxy:     proxyState{details: ui.NewSignal(false), rootsOpen: ui.NewSignal(false), certsOpen: ui.NewSignal(false)},
		python:    pythonState{discovery: ui.NewSignal(false), selected: ui.NewSignal("")},
		shortcuts: shortcutState{search: ui.NewSignal(""), recording: ui.NewSignal("")},
	}
}

// Begin starts editing a private copy of the settings.
func (v *View) Begin() {
	v.Data.Settings.BeginEdit()
	v.generation++
	v.tab.Set(tabGeneral)
	v.started = true
	v.showNotice = false
	v.notify()
}

// Dirty reports whether the window holds unsaved changes.
func (v *View) Dirty() bool { return v.started && v.Data.Settings.Dirty() }

// syncDirty updates each section's unsaved state and previews the draft.
func (v *View) syncDirty() {
	settings := v.Data.Settings
	if settings.Draft == nil || v.committing {
		return
	}
	settings.SyncDirty()
	if settings.Dirty() {
		v.showNotice = false
	}
	settings.PreviewDraftAppearance()
	v.notify()
}

// validate returns why the draft cannot be saved.
func (v *View) validate() string {
	proxy := v.Data.Settings.Draft.ProxyConfig
	if proxy.UpstreamMode == settingservice.UpstreamProxyModeCustom && !validUpstream(proxy.UpstreamProxy) {
		return locales.SettingsUpstreamProxyCustomRequired()
	}
	if !proxy.UseBuiltinCA && (strings.TrimSpace(proxy.CACertPath) == "" || strings.TrimSpace(proxy.CAKeyPath) == "") {
		return locales.SettingsCaTrustErrorsCaCustomPathsRequired()
	}
	return ""
}

func validUpstream(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "socks5", "socks5h":
		return true
	}
	return false
}

var caErrorCode = regexp.MustCompile(`\bca_(?:trust|builtin|custom)_[a-z_]+\b`)

// caErrorMessage translates the error codes of the certificate operations.
func caErrorMessage(err error) string {
	detail := err.Error()
	if text, ok := caErrorText(caErrorCode.FindString(detail)); ok {
		return text
	}
	return detail
}

func (v *View) save() {
	settings := v.Data.Settings
	if v.committing || settings.Saving || settings.Draft == nil {
		return
	}
	if problem := v.validate(); problem != "" {
		v.Notifier.Error(problem)
		return
	}
	v.committing = true
	generation := v.generation
	started := settings.Save(func(result store.SaveResult, err error) {
		v.committing = false
		if !v.started || generation != v.generation {
			return
		}
		defer v.notify()
		if err != nil {
			v.Notifier.Error(locales.SettingsSaveFailed(caErrorMessage(err)))
			return
		}
		v.setSavedNotice()
		if v.tab.Peek() == tabProxy {
			v.loadCA()
		}
	})
	if !started {
		v.committing = false
	}
}

func (v *View) setSavedNotice() {
	settings := v.Data.Settings
	v.showNotice = true
	v.notices.Set(v.notices.Peek() + 1)
	defer v.notify()
	switch shortcut, proxy := settings.LastShortcutResult, settings.LastProxyApplyResult; {
	case shortcut != nil && !shortcut.Applied:
		v.notice, v.noticeKind = shortcutApplyErrorText(shortcut.ErrorCode), nui.Error
	case proxy != nil && proxy.Applied && !proxy.RestartRequired:
		v.notice, v.noticeKind = locales.SettingsSavedAppliedNotice(), nui.Success
	case proxy != nil && proxy.RestartRequired:
		reasons := make([]string, len(proxy.RestartReasons))
		for index, reason := range proxy.RestartReasons {
			reasons[index] = restartReasonText(reason)
		}
		v.notice, v.noticeKind = locales.SettingsSavedPartialRestartNotice(strings.Join(reasons, ", ")), nui.Warning
	default:
		v.notice, v.noticeKind = locales.SettingsSavedNotice(), nui.Success
	}
}

func (v *View) reset() {
	settings := v.Data.Settings
	if settings.Draft == nil {
		return
	}
	ids := make([]string, len(shortcuts.Catalog))
	for index, command := range shortcuts.Catalog {
		ids[index] = command.ID
	}
	settings.ResetDraftToDefaults(ids)
	v.invalidatePickers()
	v.syncDirty()
}

// CloseRequested decides whether the window may close, asking first when
// changes would be lost.
func (v *View) CloseRequested() bool {
	if !v.Dirty() {
		v.End()
		return true
	}
	v.Confirm.Ask(widgets.ConfirmRequest{
		Title: locales.SettingsQuitDirtyTitle(), Message: locales.SettingsQuitDirtyMessage(), CancelLabel: locales.SettingsQuitDirtyCancel(),
		Confirm: widgets.ConfirmAction{Label: locales.SettingsQuitDirtyConfirm(), Color: nui.Warning, Run: func() {
			v.End()
			if v.Host.Close != nil {
				v.Host.Close()
			}
		}},
	})
	return false
}

// End discards the window's draft and cancels its pending work. The close
// guard may already have ended the session before the native window closes.
func (v *View) End() {
	if !v.started {
		return
	}
	v.generation++
	v.Data.Runtime.Jobs.CancelPrefix("settings-window:")
	v.shortcuts.stop()
	v.invalidatePickers()
	v.Data.Settings.EndEdit()
	v.started = false
	v.notify()
}

// AskDiscardBeforeQuit asks whether to lose unsaved changes before quitting
// or updating.
func (v *View) AskDiscardBeforeQuit(update bool, proceed, cancel func()) {
	title, text, confirm := locales.SettingsQuitDirtyTitle(), locales.SettingsQuitDirtyMessage(), locales.SettingsQuitDirtyConfirm()
	if update {
		text, confirm = locales.SettingsUpdateDirtyMessage(), locales.SettingsUpdateDirtyConfirm()
	}
	v.Confirm.Ask(widgets.ConfirmRequest{
		Title: title, Message: text, CancelLabel: locales.SettingsQuitDirtyCancel(), OnCancel: cancel,
		Confirm: widgets.ConfirmAction{Label: confirm, Color: nui.Warning, Run: func() {
			v.End()
			if v.Host.Close != nil {
				v.Host.Close()
			}
			proceed()
		}},
	})
}

func (v *View) declareShortcuts() {
	settings := v.Data.Settings
	v.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.AppSave, Priority: 10,
		When: func() bool { return settings.Dirty() && !settings.Saving && !v.committing },
		Run:  v.save,
	})
}

type navItem struct {
	key   string
	label func() string
	icon  *ui.SVG
}

func navItems() []navItem {
	return []navItem{
		{tabGeneral, locales.SettingsTabGeneral, lucide.Settings()},
		{tabProxy, locales.SettingsTabProxy, lucide.Server()},
		{tabPython, locales.SettingsTabPythonPlugins, lucide.FileCode()},
		{tabShortcuts, locales.SettingsTabShortcuts, lucide.Keyboard()},
		{tabLogs, locales.SettingsTabLogs, lucide.FileText()},
		{tabStorage, locales.SettingsTabStorage, lucide.Archive()},
	}
}

func (v *View) selectTab(key string) {
	if key == v.tab.Peek() {
		return
	}
	if v.tab.Peek() == tabShortcuts {
		v.shortcuts.stop()
	}
	v.tab.Set(key)
	switch key {
	case tabStorage:
		v.loadDataSize()
	case tabProxy:
		v.loadCA()
	case tabLogs:
		v.loadLogs()
	case tabPython:
		v.refreshPython()
	}
}

func (v *View) observe() {
	v.revision.Get()
	v.Data.Settings.Observe()
}

func (v *View) notify() { v.revision.Set(v.revision.Peek() + 1) }

func (v *View) busy() bool { v.observe(); return v.committing || v.Data.Settings.Saving }

// bind mirrors external replacements, including reset and undo, without
// treating a programmatic value as a user edit.
func bind[T comparable](v *View, target *T) *ui.Signal[T] {
	draft := v.Data.Settings.Draft
	return widgets.EditValue(func() T { v.observe(); return *target }, func(next T) {
		if v.Data.Settings.Draft == draft && !v.committing {
			*target = next
			v.syncDirty()
		}
	})
}

// Build mounts the window and the controls of the active section.
func (v *View) Build() {
	settings := v.Data.Settings
	theme := apptheme.Begin(func() nui.AppConfig { return settings.Theme().Config })
	v.declareShortcuts()
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return theme.Get().MutedBackground }))
	root.Children(func() {
		v.Host.Frame.Build(theme)
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			v.nav(theme)
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
				type page struct {
					tab   string
					draft *settingservice.Settings
					proxy *settingservice.ProxyConfig
				}
				ui.DynamicOn(func() page {
					v.observe()
					p := page{tab: v.tab.Get(), draft: settings.Draft}
					if p.tab == tabProxy && p.draft != nil {
						p.proxy = p.draft.ProxyConfig
					}
					return p
				}, func(p page) { v.page(theme, p.tab, p.draft) })
				v.footer(theme)
			})
		})
	})
	v.Notifier.Show(theme)
	ui.Show(v.Confirm.Open, v.Dispatcher.NoteModal)
	v.Confirm.Build(theme)
	v.Dispatcher.Install(root)
}

func (v *View) nav(theme nui.Theme) {
	ui.Column().Style(s.Width(148), s.NoShrink(true), s.Height(s.Fill), s.Gap(2), s.Padding(10, 6), s.Background(func() s.Color { return theme.Get().Background }), s.BorderWidth(0, 1, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		ui.Text(func() string { return strings.ToUpper(locales.MenuSettings()) }).Style(apptheme.FontSize(14), s.FontWeight(600), s.LetterSpacing(.84), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Padding(0, 8, 10, 8))
		for _, item := range navItems() {
			active := func() bool { return v.tab.Get() == item.key }
			ui.ButtonBase().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Start), s.Gap(6), s.Padding(5, 8), s.Radius(6), s.Dynamic(func() s.Attr {
				t := theme.Get()
				if active() {
					return s.Of(s.Background(t.Primary.Alpha(.12)), s.TextColor(t.Primary), s.FontWeight(600))
				}
				return s.Of(s.TextColor(t.Toned), s.FontWeight(400), s.Hover(s.Background(t.Elevated), s.TextColor(t.Text)))
			})).FocusRing(true).AccessSelected(active).Label(item.label).OnClick(func() { v.selectTab(item.key) }).Children(func() {
				ui.Show(active, func() {
					ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(6), s.Bottom(6), s.Width(3), s.Radius(1.5), s.Background(func() s.Color { return theme.Get().Primary })).IgnoreInput(true)
				})
				ui.Icon(item.icon).Style(s.Width(15), s.Height(15), s.NoShrink(true))
				ui.Text(item.label).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), apptheme.FontSize(14))
			})
		}
	})
}

func (v *View) page(theme nui.Theme, tab string, draft *settingservice.Settings) {
	v.sections = 0
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(1072), s.Padding(0, 16, 12, 16)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(12, 0, 10, 0), s.Margin(0, 0, 14, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
				for _, item := range navItems() {
					if item.key == tab {
						ui.Text(item.label).Style(apptheme.FontSize(18), s.LineHeight(1.35), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Text }))
					}
				}
			})
			if draft == nil {
				widgets.Spinner(theme)
				return
			}
			ui.Column().Style(s.Width(s.Fill)).Disabled(v.busy).DimDisabled(false).Children(func() {
				switch tab {
				case tabProxy:
					v.proxyPage(theme, draft)
				case tabPython:
					v.pythonPage(theme, draft)
				case tabShortcuts:
					v.shortcutsPage(theme, draft)
				case tabLogs:
					v.logsPage(theme)
				case tabStorage:
					v.storagePage(theme, draft)
				default:
					v.generalPage(theme, draft)
				}
			})
		})
	})
}

func (v *View) footer(theme nui.Theme) {
	settings := v.Data.Settings
	c := ui.Current()
	var cancel func()
	ui.Watch(v.notices.Get, func(next, _ uint64) {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		if next != 0 {
			cancel = c.After(saveNoticeDuration, func() { v.showNotice = false; v.notify() })
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	ui.Show(func() bool { v.observe(); return v.showNotice && !settings.Dirty() }, func() {
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(6), s.Padding(10, 32), s.Background(func() s.Color { return theme.Get().Elevated })).Children(func() {
			nui.Alert(theme, func() nui.AlertOptions {
				v.observe()
				return nui.AlertOptions{Title: v.notice, Color: v.noticeKind, Variant: nui.Subtle}
			})
			ui.Show(func() bool {
				v.observe()
				proxy := settings.LastProxyApplyResult
				return proxy != nil && proxy.RestartRequired && v.Host.RestartProxy != nil
			}, func() {
				nui.Button(theme, locales.CaptureRestart, nui.ButtonOptions{Variant: nui.Outline, Color: nui.Warning}).OnClick(v.Host.RestartProxy)
			})
		})
	})
	dirty := func() bool { v.observe(); return settings.Dirty() }
	ui.Show(func() bool { return v.tab.Get() != tabLogs || dirty() || v.busy() }, func() {
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Justify(s.End), s.Gap(8), s.Padding(6, 16), s.Background(func() s.Color { return theme.Get().Elevated }), s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
			ui.Show(func() bool { return v.tab.Get() == tabLogs && dirty() }, func() {
				ui.Text(locales.SettingsOtherUnsavedNotice).Style(s.Grow(1), s.Basis(0), apptheme.FontSize(14), s.LineHeight(1.6), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
			nui.Button(theme, locales.SettingsReset, func() nui.ButtonOptions {
				return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.RefreshCw(), Disabled: v.busy()}
			}).DimDisabled(false).Style(s.MinWidth(88), s.NoShrink(true)).OnClick(v.reset)
			nui.Button(theme, locales.SettingsSave, func() nui.ButtonOptions {
				return nui.ButtonOptions{Leading: lucide.Save(), Disabled: !dirty() || v.busy(), Loading: v.busy()}
			}).Style(s.MinWidth(88), s.NoShrink(true)).OnClick(v.save)
		})
	})
}

func (v *View) section(theme nui.Theme, title func() string, danger bool, actions, body func()) {
	v.sections++
	group := ui.Column().Style(s.Width(s.Fill))
	if v.sections > 1 {
		group.Style(s.Margin(14, 0, 0, 0), s.Padding(12, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border }))
	}
	group.Children(func() {
		if title != nil || actions != nil {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10), s.Margin(0, 0, 8, 0)).Children(func() {
				if title != nil {
					ui.Text(title).Style(apptheme.FontSize(14), s.LineHeight(1.4), s.FontWeight(700), s.TextColor(func() s.Color {
						if danger {
							return theme.Get().Error
						}
						return theme.Get().Text
					}))
				}
				if actions != nil {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(actions)
				}
			})
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(body)
	})
}

func row(theme nui.Theme, label, hint func() string, body func()) {
	alignment := s.Center
	if hint != nil {
		alignment = s.Start
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.MinHeight(32), s.Padding(2, 0), s.Align(alignment)).Children(func() {
		name := ui.Text(label).Style(s.Width(170), s.NoShrink(true), apptheme.FontSize(14), s.LineHeight(1.4), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Toned }))
		if hint != nil {
			name.Style(s.Margin(6, 0, 0, 0))
		}
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6)).Children(func() {
			body()
			if hint != nil {
				ui.Text(hint).Style(apptheme.FontSize(14), s.LineHeight(1.6), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
			}
		})
	})
}

func option(value, label string) nui.Option[string] {
	return nui.Option[string]{Value: value, Label: label}
}

// run performs work off the main thread.
func run[T any](v *View, job string, work func() (T, error), done func(T, error)) {
	generation := v.generation
	v.notify()
	runtime.Run(v.Data.Runtime.Jobs, "settings-window:"+job, func(context.Context) (T, error) { return work() }, func(value T, err error) {
		if !v.started || v.generation != generation {
			return
		}
		done(value, err)
		v.notify()
	})
}
