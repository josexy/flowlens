// Package update builds the Software Update window.
package update

import (
	"math"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	appservice "github.com/josexy/flowlens/internal/services/app_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Host is what the window needs from the application.
type Host struct {
	OpenURL func(string) error
	// Close closes the window without asking.
	Close func()
	// Frame is the window's title bar in custom title bar mode.
	Frame widgets.WindowFrame
}

// View is the content of the Software Update window.
type View struct {
	Data     *store.Store
	Host     Host
	Notifier *widgets.Notifier
	// Application actions survive close. Detach their window-only error sink on unmount.
	actionError func(error)
}

// New returns the window's content.
func New(data *store.Store, host Host, notifier *widgets.Notifier) *View {
	return &View{Data: data, Host: host, Notifier: notifier}
}

func (v *View) report(err error) {
	if err != nil {
		v.Notifier.Error(locales.UpdaterActionFailed(err.Error()))
	}
}

func (v *View) openRelease() {
	release := v.Data.Updater.Snapshot.Release
	if release == nil || !logic.IsSafeUpdateURL(release.ReleaseURL) {
		v.Notifier.Error(locales.UpdaterActionFailed(locales.UpdaterInvalidReleaseUrl()))
		return
	}
	v.report(v.Host.OpenURL(release.ReleaseURL))
}

func (v *View) openLink(address string) {
	if logic.IsSafeUpdateURL(address) {
		v.report(v.Host.OpenURL(address))
	}
}

func (v *View) runPrimary() {
	updater := v.Data.Updater
	switch updater.Phase() {
	case appservice.UpdatePhaseAvailable:
		if updater.SelfUpdate() {
			updater.Download(v.actionError)
		} else {
			v.openRelease()
		}
	case appservice.UpdatePhaseReady:
		updater.Restart(v.actionError)
	case appservice.UpdatePhaseError:
		failure := updater.Snapshot.Failure
		switch {
		case failure != nil && failure.Stage == appservice.UpdatePhaseChecking:
			updater.Check(v.actionError)
		case failure != nil && failure.Stage == appservice.UpdatePhaseReady:
			updater.Restart(v.actionError)
		default:
			updater.Download(v.actionError)
		}
	default:
		updater.Check(v.actionError)
	}
}

func (v *View) closeWindow() {
	if v.Host.Close != nil {
		v.Host.Close()
	}
}

type presentation struct {
	icon               *ui.SVG
	color              s.Color
	title, description string
}

func (v *View) status(theme nui.Tokens) presentation {
	updater := v.Data.Updater
	switch updater.Phase() {
	case appservice.UpdatePhaseChecking:
		return presentation{lucide.Radar(), theme.Info, locales.UpdaterCheckingTitle(), locales.UpdaterCheckingDescription()}
	case appservice.UpdatePhaseUpToDate:
		return presentation{lucide.CircleCheckBig(), theme.Success, locales.UpdaterUpToDateTitle(), locales.UpdaterUpToDateDescription()}
	case appservice.UpdatePhaseAvailable:
		version := ""
		if release := updater.Snapshot.Release; release != nil {
			version = release.Version
		}
		if updater.SelfUpdate() {
			return presentation{lucide.PackageOpen(), theme.Primary, locales.UpdaterAvailableTitle(version), locales.UpdaterAvailableSelfDescription()}
		}
		return presentation{lucide.ExternalLink(), theme.Primary, locales.UpdaterAvailableTitle(version), locales.UpdaterAvailableManualDescription()}
	case appservice.UpdatePhaseInstalling:
		description := locales.UpdaterInstallingDescription()
		if !updater.Snapshot.CanCancel {
			description = locales.UpdaterFinishingDescription()
		}
		return presentation{lucide.Download(), theme.Primary, locales.UpdaterInstallingTitle(), description}
	case appservice.UpdatePhaseReady:
		return presentation{lucide.Power(), theme.Success, locales.UpdaterReadyTitle(), locales.UpdaterReadyDescription()}
	case appservice.UpdatePhaseError:
		description := locales.UpdaterErrorDescription()
		if failure := updater.Snapshot.Failure; failure != nil && failure.Message != "" {
			description = failure.Message
		}
		title := locales.UpdaterErrorTitle()
		if failure := updater.Snapshot.Failure; failure != nil && failure.Stage == appservice.UpdatePhaseReady {
			title = locales.UpdaterRestartErrorTitle()
		}
		return presentation{lucide.CircleAlert(), theme.Error, title, description}
	}
	return presentation{lucide.RefreshCw(), theme.Muted, locales.UpdaterIdleTitle(), locales.UpdaterIdleDescription()}
}

func formatSize(bytes float64) string {
	return logic.FormatFileSizeWith(int64(bytes), logic.FileSizeOptions{Precision: 1})
}

func progressSummary(progress *appservice.UpdateProgress) string {
	written := formatSize(float64(progress.Written))
	total := locales.UpdaterUnknownSize()
	if progress.Total > 0 {
		total = formatSize(float64(progress.Total))
	}
	if progress.Rate > 0 {
		return locales.UpdaterProgressWithRate(formatSize(progress.Rate)+"/s", total, written)
	}
	return locales.UpdaterProgress(total, written)
}

func (v *View) downloadProgress(theme nui.Theme) {
	u := v.Data.Updater
	type reading struct {
		summary string
		percent float64
		known   bool
	}
	current := ui.NewMemo(func() reading {
		u.Observe()
		p := u.Snapshot.Progress
		if p == nil || !u.Snapshot.CanCancel {
			return reading{}
		}
		r := reading{summary: progressSummary(p), known: p.Total > 0}
		if r.known {
			r.percent = math.Min(100, math.Max(0, float64(p.Written)/float64(p.Total)*100))
		}
		return r
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		nui.Progress(theme, func() float64 { return current.Get().percent }, func() nui.ProgressOptions {
			return nui.ProgressOptions{Label: locales.UpdaterDownloadProgress(), Size: nui.SM, Indeterminate: !current.Get().known}
		})
		ui.Show(func() bool { return current.Get().summary != "" }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Gap(16)).Children(func() {
				font := s.Of(apptheme.FontSize(12), s.Font(func() string { return theme.Get().MonoFont }), s.TextColor(func() s.Color { return theme.Get().Muted }))
				ui.Text(func() string { return current.Get().summary }).Style(font)
				ui.Show(func() bool { return current.Get().known }, func() {
					ui.Text(func() string { return strconv.Itoa(int(math.Round(current.Get().percent))) + "%" }).Style(font)
				})
			})
		})
	})
}

func (v *View) statusHeader(theme nui.Theme) {
	status := ui.NewMemo(func() presentation { return v.status(theme.Get()) })
	ui.Row().Key("status").Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Start)).Children(func() {
		ui.Box().Key("icon").Style(s.Width(48), s.Height(48), s.NoShrink(true)).Children(func() {
			if icon := widgets.AppIcon(); icon != nil {
				ui.Image(icon).Fit(ui.Contain).Key("image").Style(s.Width(48), s.Height(48))
			}
		})
		ui.Column().Key("text").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(8)).Children(func() {
			ui.Text(func() string { return status.Get().title }).Style(s.Width(s.Fill), apptheme.FontSize(20), s.LineHeight(1.25), s.FontWeight(s.Bold), s.TextColor(func() s.Color { return theme.Get().Text }))
			ui.Text(func() string {
				v.Data.Updater.Observe()
				return locales.UpdaterCurrentVersion(v.Data.Updater.Snapshot.CurrentVersion)
			}).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
		})
	})
	ui.Row().Key("message").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start)).Children(func() {
		ui.Icon(func() *ui.SVG { return status.Get().icon }).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Margin(2, 0, 0, 0), s.TextColor(func() s.Color { return status.Get().color }))
		ui.Text(func() string { return status.Get().description }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(14), s.LineHeight(1.45), s.TextColor(func() s.Color { return theme.Get().Toned }))
	})
	ui.Show(func() bool { return v.Data.Updater.Phase() == appservice.UpdatePhaseInstalling }, func() { v.downloadProgress(theme) })
}

func publishedAt(value string) string {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return logic.UnknownValue
	}
	return logic.FormatDateLocal(parsed)
}

func (v *View) notes(theme nui.Theme) {
	// The service can clone Release on every progress event. Keep the notes mounted
	// while its fields are unchanged so scrolling and selection survive.
	ui.DynamicOn(func() appservice.UpdateRelease {
		v.Data.Updater.Observe()
		if r := v.Data.Updater.Snapshot.Release; r != nil {
			return *r
		}
		return appservice.UpdateRelease{}
	}, func(release appservice.UpdateRelease) {
		if release == (appservice.UpdateRelease{}) {
			return
		}
		ui.Column().Key("notes").Style(s.Width(s.Fill), s.Gap(12), s.Padding(20, 0, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border }), s.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Row().Key("heading").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Text(locales.UpdaterReleaseNotes).Style(apptheme.FontSize(14), s.FontWeight(s.Bold), s.TextColor(func() s.Color { return theme.Get().Text }))
				nui.Badge(theme, "v"+release.Version, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Subtle, Size: nui.SM})
			})
			if release.PublishedAt != "" {
				ui.Text(func() string { return locales.UpdaterPublishedAt() + ": " + publishedAt(release.PublishedAt) }).Style(s.Width(s.Fill), apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
			}
			if release.Notes == "" {
				ui.Text(locales.UpdaterReleaseNotesEmpty).Style(s.Width(s.Fill), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
			} else {
				markdown.View(release.Notes, &markdown.Options{OnLink: v.openLink})
			}
		})
	})
}

func (v *View) canInstall() bool {
	u := v.Data.Updater
	return u.SelfUpdate() && u.Snapshot.Release != nil && (u.Phase() == appservice.UpdatePhaseAvailable ||
		(u.Phase() == appservice.UpdatePhaseError && u.Snapshot.Failure != nil && u.Snapshot.Failure.Stage == appservice.UpdatePhaseInstalling))
}

func (v *View) footer(theme nui.Theme) {
	u := v.Data.Updater
	ui.Column().Key("footer").Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(16), s.Padding(16, 24), s.Background(func() s.Color { return theme.Get().Background }), s.BorderColor(func() s.Color { return theme.Get().Border }), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Show(v.canInstall, func() {
			choice := widgets.EditValue(func() bool { u.Observe(); return u.RestartAfterInstall }, u.SetRestartAfterInstall)
			nui.Checkbox(theme, choice, func() nui.CheckboxOptions {
				u.Observe()
				return nui.CheckboxOptions{Label: locales.UpdaterRestartAfterInstall(), Description: locales.UpdaterRestartAfterInstallHint(), Disabled: u.ActionPending}
			})
		})
		ui.Show(func() bool { return u.Phase() == appservice.UpdatePhaseInstalling }, func() {
			ui.Text(func() string {
				u.Observe()
				if u.Snapshot.RestartAfterInstall {
					return locales.UpdaterAutoRestartDescription()
				}
				return locales.UpdaterManualRestartDescription()
			}).Style(s.Width(s.Fill), apptheme.FontSize(12), s.LineHeight(1.4), s.TextColor(func() s.Color { return theme.Get().Muted }))
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			nui.Button(theme, func() string {
				if u.Busy() {
					return locales.UpdaterActionBackground()
				}
				if u.Phase() == appservice.UpdatePhaseReady {
					return locales.UpdaterActionLater()
				}
				return locales.CommonClose()
			}, nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral}).OnClick(v.closeWindow)
			ui.Spacer()
			v.footerActions(theme)
		})
	})
}

func (v *View) footerActions(theme nui.Theme) {
	u := v.Data.Updater
	ui.Show(func() bool { u.Observe(); return u.Snapshot.CanCancel }, func() {
		nui.Button(theme, locales.CommonCancel, func() nui.ButtonOptions {
			u.Observe()
			return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Loading: u.ActionPending, Disabled: u.ActionPending}
		}).OnClick(func() { u.Cancel(v.actionError) })
	}, func() {
		type action struct {
			label string
			icon  *ui.SVG
		}
		primary := ui.NewMemo(func() action {
			switch u.Phase() {
			case appservice.UpdatePhaseAvailable:
				if !u.SelfUpdate() {
					return action{locales.UpdaterActionOpenRelease(), lucide.ExternalLink()}
				}
				if u.RestartAfterInstall {
					return action{locales.UpdaterActionInstallRestart(), lucide.Download()}
				}
				return action{locales.UpdaterActionDownload(), lucide.Download()}
			case appservice.UpdatePhaseReady:
				return action{locales.UpdaterActionRestart(), lucide.Power()}
			case appservice.UpdatePhaseError:
				return action{locales.UpdaterActionRetry(), lucide.RefreshCw()}
			case appservice.UpdatePhaseIdle, appservice.UpdatePhaseUpToDate:
				return action{locales.UpdaterActionCheck(), lucide.Search()}
			}
			return action{}
		})
		ui.Show(func() bool { return primary.Get().label != "" }, func() {
			nui.Button(theme, func() string { return primary.Get().label }, func() nui.ButtonOptions {
				u.Observe()
				return nui.ButtonOptions{Leading: primary.Get().icon, Loading: u.ActionPending, Disabled: u.ActionPending}
			}).OnClick(v.runPrimary)
		})
	})
}

// Build shows the window. Operations belong to the service, not this view.
func (v *View) Build() {
	report := v.report
	v.actionError = func(err error) {
		if report != nil {
			report(err)
		}
	}
	ui.OnCleanup(func() { report = nil; v.actionError = nil })
	theme := apptheme.Begin(func() nui.AppConfig { return v.Data.Settings.Theme().Config })
	ui.Column().Key("update").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return theme.Get().Background })).Children(func() {
		v.Host.Frame.Build(theme)
		ui.ScrollView().Key("scroll").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Column().Key("content").Style(s.Width(s.Fill), s.MaxWidth(760), s.Margin(0, s.AutoMargin, 0, s.AutoMargin), s.Gap(20), s.Padding(24)).Children(func() {
				v.statusHeader(theme)
				v.notes(theme)
			})
		})
		v.footer(theme)
	})
	v.Notifier.Show(theme)
}
