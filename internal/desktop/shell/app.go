// Package shell builds the main window: its title bar, sidebars, content area,
// and status bar.
package shell

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	appservice "github.com/josexy/flowlens/internal/services/app_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Host is what the shell needs from the desktop environment.
type Host struct {
	MinimizeWindow       func()
	ToggleMaximizeWindow func()
	IsWindowMaximized    func() bool
	CloseWindow          func()
	OpenURL              func(url string) error
	OpenSettings         func()
	OpenUpdate           func()
	OpenBreakpoints      func()
	Environment          func() appservice.EnvironmentInfo
	// ShutdownUIReady reports that the shutdown indicator has been drawn.
	ShutdownUIReady func()
}

// Surface is the sidebar and content of a workbench section.
type Surface struct {
	Sidebar func(theme nui.Theme)
	Content func(theme nui.Theme)
	// SidebarHidden runs on the main thread once when this visible sidebar
	// is replaced or collapsed, before building its successor.
	SidebarHidden func()
}

// SidePanel is a panel that slides over the window from its edge, as a
// Slideover: the window behind it takes no input while it shows.
type SidePanel interface {
	Visible() bool
	// Build mounts the panel once so it can slide in and out.
	Build(theme nui.Theme)
}

// TrafficCounts supplies the status bar's numbers.
type TrafficCounts func() (total, selected int)

// App is the main window's interface.
type App struct {
	Store      *store.Store
	Host       Host
	Dispatcher *shortcuts.Dispatcher
	Notifier   widgets.Notifier
	Confirm    widgets.ConfirmDialog
	Surfaces   map[store.WorkspaceSection]Surface
	// Overlays remain mounted across section changes.
	Overlays []func(theme nui.Theme)
	// SidePanel, when set, slides over the window while it is visible.
	SidePanel SidePanel
	Counts    TrafficCounts
	// MacOS selects the platform's title bar layout.
	MacOS bool

	environment environmentDialog
	shutdownUI  bool
}

// New returns the main window's interface.
func New(data *store.Store, host Host) *App {
	app := &App{
		Store:    data,
		Host:     host,
		Surfaces: map[store.WorkspaceSection]Surface{},
		MacOS:    shortcuts.IsMacOS(),
	}
	app.environment = environmentDialog{open: ui.NewSignal(false), loading: ui.NewSignal(false), info: ui.NewSignal((*appservice.EnvironmentInfo)(nil))}
	app.Dispatcher = shortcuts.NewDispatcher(data.Settings.Shortcuts)
	return app
}

// View builds the main window.
func (a *App) View() {
	palette := theme.Begin(func() nui.AppConfig { return a.Store.Settings.Theme().Config })
	a.declareShortcuts()
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return palette.Get().Background })).Children(func() {
		a.titleBar(palette)
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			a.primarySidebar(palette)
			a.workspace(palette)
		})
		a.statusBar(palette)
	})
	a.Notifier.Show(palette)
	ui.Show(a.Confirm.Open, a.Dispatcher.NoteModal)
	a.Confirm.Build(palette)
	a.environmentModal(palette)
	if a.SidePanel != nil {
		ui.Show(a.SidePanel.Visible, a.Dispatcher.NoteModal)
		a.SidePanel.Build(palette)
	}
	for _, overlay := range a.Overlays {
		overlay(palette)
	}
	ui.Show(a.Store.ShuttingDown, func() { a.shutdownOverlay(palette) })
	a.Dispatcher.Install(root)
}

func (a *App) workspace(theme nui.Theme) {
	w := a.Store.Workbench
	section := func() store.WorkspaceSection { w.Observe(); return w.ActiveSection }
	if mem := a.Store.MemStats; mem != nil {
		ui.Watch(func() bool { return section() == store.WorkspaceMemStats }, func(active, _ bool) { mem.SetActive(active) })
		ui.OnCleanup(func() { mem.SetActive(false) })
	}
	sidebar := func() {
		// Retire the old sidebar cache before mounting the next section.
		ui.Watch(section, func(id, _ store.WorkspaceSection) {
			if surface := a.Surfaces[id]; surface.Sidebar != nil && surface.SidebarHidden != nil {
				ui.OnCleanup(surface.SidebarHidden)
			}
		})
		ui.DynamicOn(section, func(id store.WorkspaceSection) {
			surface := a.Surfaces[id]
			ui.Column().Key(string(id)).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(func() s.Color { return theme.Get().Background })).Children(func() {
				if surface.Sidebar != nil {
					surface.Sidebar(theme)
				}
			})
		})
	}
	// Capture, Categories and Collections share a content pane. Changing
	// only the sidebar must leave the active request editor mounted.
	content := func() {
		ui.DynamicOn(func() store.ContentSurface { w.Observe(); return w.ActiveContent }, func(id store.ContentSurface) {
			ui.Column().Key(string(id)).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(func() s.Color { return theme.Get().MutedBackground })).Children(func() {
				if build := a.Surfaces[w.ActiveSection].Content; build != nil {
					build(theme)
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(locales.CommonNoContent).Style(s.TextColor(func() s.Color { return theme.Get().Muted }))
				})
			})
		})
	}
	fill := s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill))
	ui.Row().Key("workspace-row").Style(fill).Children(func() {
		width := widgets.EditValue(func() float32 { w.Observe(); return w.SecondarySidebarPercent }, w.ResizeSidebar)
		ui.Show(func() bool { w.Observe(); return w.SecondarySidebarVisible }, func() {
			nui.Splitter(theme, width, nui.SplitterOptions{
				Percent: true, Min: nui.Set[float32](15), Max: nui.Set[float32](42),
			}, sidebar, content).Style(fill)
		}, func() { ui.Box().Style(fill).Children(content) })
	})
}

func (a *App) shutdownOverlay(theme nui.Theme) {
	a.Dispatcher.NoteModal()
	nui.Modal(theme, ui.NewSignal(true), func() nui.ModalOptions {
		return nui.ModalOptions{
			Title: locales.AppShutdownTitle(), Description: locales.AppShutdownDescription(),
			Width: nui.Set[float32](384), Dismissible: nui.Set(false), CloseButton: nui.Set(false),
		}
	}, func(palette nui.Theme) {
		row := ui.Row().Key("shutdown-progress").Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(8))
		row.Children(func() {
			widgets.Spinner(palette).Style(s.Width(32), s.Height(32), s.TextColor(func() s.Color { return palette.Get().Primary })).Label(locales.AppShutdownTitle)
		})
		// A mounted overlay may still be hidden. Acknowledge its first paint.
		row.Draw(func(_ *ui.Painter, bounds ui.Rect) {
			if !a.shutdownUI && bounds.W > 0 && bounds.H > 0 {
				a.shutdownUI = true
				if a.Host.ShutdownUIReady != nil {
					a.Host.ShutdownUIReady()
				}
			}
		})
	})
}

func (a *App) declareShortcuts() {
	workbench := a.Store.Workbench
	for commandID, section := range map[string]store.WorkspaceSection{
		shortcuts.WorkbenchCapture:       store.WorkspaceCapture,
		shortcuts.WorkbenchCategory:      store.WorkspaceCategory,
		shortcuts.WorkbenchAPICollection: store.WorkspaceAPICollection,
		shortcuts.WorkbenchRewriteRules:  store.WorkspaceRewriteRules,
		shortcuts.WorkbenchBreakpoints:   store.WorkspaceBreakpoints,
		shortcuts.WorkbenchPythonPlugins: store.WorkspacePythonPlugins,
		shortcuts.WorkbenchMemStats:      store.WorkspaceMemStats,
	} {
		a.Dispatcher.Handle(shortcuts.Handler{CommandID: commandID, Run: func() { workbench.ActivateSection(section) }})
	}
	a.Dispatcher.Handle(shortcuts.Handler{CommandID: shortcuts.AppOpenSettings, Run: a.openSettings})
}

func (a *App) openSettings() {
	if a.Host.OpenSettings != nil {
		a.Host.OpenSettings()
	}
}
