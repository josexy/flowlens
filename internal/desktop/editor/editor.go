// Package editor builds the request workspace: the tab strip above the traffic
// pages and the HTTP and WebSocket editors.
package editor

import (
	"context"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/inspect"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Host is what the editors need from the rest of the application.
type Host struct {
	// ResolveFile reads the facts of a chosen file.
	ResolveFile func(path string) (*logic.RequestFileValue, error)
	// PickFile asks for a file; an empty path means canceled.
	PickFile func() (string, error)
	// PythonEnabled reports whether Python plugins are configured.
	PythonEnabled func() bool
	// ShowPythonHelp opens the plugin reference.
	ShowPythonHelp func()
	// SaveTab saves a request tab, asking where when it is new.
	SaveTab func(key string)
	// SaveCapture saves the current capture to history and starts a new session.
	SaveCapture func()
	// CanSaveCapture reports whether the current capture can be saved now.
	CanSaveCapture func() bool
	// Dialogs, when set, builds dialogs of the tab strip.
	Dialogs func(theme nui.Theme)
	// Inspect is what the shared viewers need.
	Inspect inspect.Dependencies
}

// Editor holds the views of the workspace tabs.
type Editor struct {
	Data       *store.Store
	Host       Host
	Dispatcher *shortcuts.Dispatcher
	Notifier   *widgets.Notifier
	Confirm    *widgets.ConfirmDialog

	https     map[string]*httpPane
	previews  inspect.PreviewCache
	sockets   map[string]*socketPane
	grpcs     map[string]*grpcPane
	tabScroll *ui.ScrollState
	newMenu   *ui.Signal[bool]
}

// New returns the editors of a window.
func New(data *store.Store, host Host, dispatcher *shortcuts.Dispatcher, notifier *widgets.Notifier, confirm *widgets.ConfirmDialog) *Editor {
	e := &Editor{Data: data, Host: host, Dispatcher: dispatcher, Notifier: notifier, Confirm: confirm, https: map[string]*httpPane{}, sockets: map[string]*socketPane{}, newMenu: ui.NewSignal(false), tabScroll: ui.NewScrollState()}
	data.Workspace.OnTabClosed = e.releaseTab
	data.Workspace.OnResponseChanged = func(key string) {
		if pane := e.https[key]; pane != nil {
			pane.response.syncResponse()
		}
	}
	return e
}

func (e *Editor) pythonEnabled() bool { return e.Host.PythonEnabled != nil && e.Host.PythonEnabled() }

func (e *Editor) releaseTab(key string) {
	if pane := e.https[key]; pane != nil {
		pane.response.body.Reset()
		delete(e.https, key)
	}
	delete(e.sockets, key)
	delete(e.grpcs, key)
}

// Build shows a request tab.
func (e *Editor) Build(theme nui.Theme, tab *logic.WorkspaceTab) {
	switch {
	case tab.GRPC != nil:
		if e.grpcs == nil {
			e.grpcs = make(map[string]*grpcPane)
		}
		pane := e.grpcs[tab.Key]
		if pane == nil {
			pane = newGRPCPane(e, tab)
			e.grpcs[tab.Key] = pane
		}
		pane.build(theme)
	case tab.HTTP != nil:
		pane := e.https[tab.Key]
		if pane == nil {
			pane = newHTTPPane(e, tab)
			e.https[tab.Key] = pane
		}
		pane.build(theme)
	case tab.WebSocket != nil:
		pane := e.sockets[tab.Key]
		if pane == nil {
			pane = newSocketPane(e, tab)
			e.sockets[tab.Key] = pane
		}
		pane.build(theme)
	}
}

func (e *Editor) copy(text, success string) {
	ui.Current().WriteClipboard(text)
	if success != "" {
		e.Notifier.Success(success)
	}
}

// pickFile asks for a file off the main thread and resolves it. fresh guards
// against an older pick finishing after a newer choice.
func (e *Editor) pickFile(job string, fresh func() bool, done func(*logic.RequestFileValue)) {
	pick, resolve := e.Host.PickFile, e.Host.ResolveFile
	if pick == nil || resolve == nil {
		return
	}
	runtime.Run(e.Data.Runtime.Jobs, "editor:pick:"+job, func(context.Context) (*logic.RequestFileValue, error) {
		path, err := pick()
		if err != nil || strings.TrimSpace(path) == "" {
			return nil, err
		}
		return resolve(path)
	}, func(file *logic.RequestFileValue, err error) {
		if !fresh() {
			return
		}
		if err != nil {
			e.Notifier.Error(err.Error())
			return
		}
		if file != nil {
			done(file)
		}
	})
}

// useDroppedFile accepts a single dropped file.
func (e *Editor) useDroppedFile(job string, paths []string, fresh func() bool, done func(*logic.RequestFileValue)) {
	resolve := e.Host.ResolveFile
	if resolve == nil {
		return
	}
	path := ""
	if len(paths) == 1 {
		path = strings.TrimSpace(paths[0])
	}
	if path == "" {
		e.Notifier.Error(locales.WorkspaceHttpRequestFilePathUnresolved())
		return
	}
	runtime.Run(e.Data.Runtime.Jobs, "editor:drop:"+job, func(context.Context) (*logic.RequestFileValue, error) {
		return resolve(path)
	}, func(file *logic.RequestFileValue, err error) {
		if !fresh() {
			return
		}
		if err != nil {
			e.Notifier.Error(err.Error())
			return
		}
		if file != nil {
			done(file)
		}
	})
}

func (e *Editor) declareShortcuts() {
	workspace := e.Data.Workspace
	e.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.AppSave,
		When: func() bool {
			key := workspace.ActiveTab().Key
			workspace.ObserveDraft(key)
			return e.Host.SaveTab != nil && workspace.IsDirty(key)
		},
		Run: func() { e.Host.SaveTab(workspace.ActiveKey) },
	})
	e.Dispatcher.Handle(shortcuts.Handler{CommandID: shortcuts.WorkspaceNewHTTPRequest, Run: func() { workspace.CreateHTTPRequestTab(logic.DraftNew, nil) }})
	e.Dispatcher.Handle(shortcuts.Handler{CommandID: shortcuts.WorkspaceNewWebSocket, Run: func() { workspace.CreateWebSocketClientTab(logic.DraftNew, nil) }})
	e.Dispatcher.Handle(shortcuts.Handler{CommandID: shortcuts.WorkspaceNewGRPC, Run: func() { e.OpenGRPC(nil) }})
	e.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.WorkspaceCloseTab,
		When:      func() bool { return workspace.ActiveTab().Closable },
		Run:       func() { e.closeWithPrompt(workspace.ActiveKey) },
	})
	several := func() bool { return len(workspace.Tabs) > 1 }
	e.Dispatcher.Handle(shortcuts.Handler{CommandID: shortcuts.WorkspaceNextTab, When: several, Run: workspace.ActivateNext})
	e.Dispatcher.Handle(shortcuts.Handler{CommandID: shortcuts.WorkspacePreviousTab, When: several, Run: workspace.ActivatePrevious})
}

var timeTitlePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$`)

// DisplayTitle returns the text a tab shows.
func DisplayTitle(tab *logic.WorkspaceTab) string {
	switch tab.Type {
	case logic.TabTypeCapture:
		return locales.MenuCapture()
	case logic.TabTypeHTTPRequest, logic.TabTypeWebSocketClient, logic.TabTypeGRPC:
		if tab.Title == "" {
			return locales.WorkspaceTabBarUntitled()
		}
		return tab.Title
	}
	if timeTitlePattern.MatchString(tab.Title) {
		return tab.Title[5:]
	}
	return tab.Title
}

func tabIcon(kind string) *ui.SVG {
	switch kind {
	case logic.TabTypeCapture:
		return lucide.Radio()
	case logic.TabTypeHistory:
		return lucide.Archive()
	case logic.TabTypeHTTPRequest:
		return lucide.Braces()
	case logic.TabTypeGRPC:
		return lucide.Network()
	default:
		return lucide.MessagesSquare()
	}
}

// shortcutConfig returns the user's shortcut overrides, or nil.
func (e *Editor) shortcutConfig() *settingservice.ShortcutConfig {
	if e.Data.Settings != nil {
		return e.Data.Settings.Shortcuts()
	}
	return nil
}

// menuShortcut returns the binding of a command as a menu item shows it, as
// 1.0.5's menus showed theirs, "" for none.
func (e *Editor) menuShortcut(commandID string) string {
	return strings.Join(e.kbds(commandID), "+")
}

func (e *Editor) kbds(commandID string) []string {
	command, ok := shortcuts.CommandByID(commandID)
	if !ok {
		return nil
	}
	resolved := shortcuts.ResolveCommand(command, e.shortcutConfig())
	if resolved.Binding == nil {
		return nil
	}
	return shortcuts.KbdKeys(resolved.Binding, shortcuts.IsMacOS())
}
