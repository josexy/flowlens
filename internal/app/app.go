// Package app assembles FlowLens: it starts the services and opens the windows.
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/breakpoint"
	"github.com/josexy/flowlens/internal/desktop/capture"
	"github.com/josexy/flowlens/internal/desktop/collection"
	"github.com/josexy/flowlens/internal/desktop/editor"
	"github.com/josexy/flowlens/internal/desktop/inspect"
	"github.com/josexy/flowlens/internal/desktop/locale"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/memstats"
	"github.com/josexy/flowlens/internal/desktop/plugins"
	"github.com/josexy/flowlens/internal/desktop/protolibrary"
	"github.com/josexy/flowlens/internal/desktop/pythonapi"
	"github.com/josexy/flowlens/internal/desktop/rewrite"
	"github.com/josexy/flowlens/internal/desktop/ruleview"
	"github.com/josexy/flowlens/internal/desktop/shell"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/startupfailure"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	appdatabase "github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/logger"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	"github.com/josexy/flowlens/internal/serviceruntime"
	apicollectionservice "github.com/josexy/flowlens/internal/services/api_collection_service"
	appservice "github.com/josexy/flowlens/internal/services/app_service"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	historyservice "github.com/josexy/flowlens/internal/services/history_service"
	loggingservice "github.com/josexy/flowlens/internal/services/logging_service"
	memstatsservice "github.com/josexy/flowlens/internal/services/mem_stats_service"
	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	pythonpluginservice "github.com/josexy/flowlens/internal/services/python_plugin_service"
	rewriteservice "github.com/josexy/flowlens/internal/services/rewrite_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	shortcutservice "github.com/josexy/flowlens/internal/services/shortcut_service"
	"github.com/josexy/flowlens/locales"
)

const (
	globalShortcutDebounce = 250 * time.Millisecond
	shutdownMinimumVisible = 300 * time.Millisecond
	shutdownUIReadyTimeout = 2 * time.Second
)

// startupSteps are the stages that must happen in this order: a second instance
// has to exit before it can touch the database.
type startupSteps struct {
	enableBootstrapLogging func()
	acquireInstanceLock    func() bool
	// startProfiling, when set, serves profiles until the returned stop runs.
	startProfiling func() (stop func())
	openDatabase   func() (*sql.DB, error)
	// startServices returns a *startupError naming the failed step, or another
	// error for one of the services.
	startServices func(*sql.DB) (*launched, error)
	reportFailure func(*startupError)
	// serve runs the event loop: the main window when first started, or the
	// startup failure window, which uses retry to start again.
	serve func(first *launched, failure *startupError, retry startupAttempt)
}

// startupAttempt runs the steps that can fail.
type startupAttempt func() (started *launched, failure *startupError)

func (s startupSteps) run() {
	s.enableBootstrapLogging()
	if !s.acquireInstanceLock() {
		return
	}
	if s.startProfiling != nil {
		defer s.startProfiling()()
	}
	started, failure := s.attempt()
	s.serve(started, failure, func() (*launched, *startupError) {
		s.enableBootstrapLogging()
		return s.attempt()
	})
}

// attempt starts the application once. A failed attempt releases what it
// opened, so the next one starts again from the beginning.
func (s startupSteps) attempt() (*launched, *startupError) {
	db, err := s.openDatabase()
	if err != nil {
		return nil, s.failed(startupFailed(startupfailure.StageDatabase, err))
	}
	started, err := s.startServices(db)
	if err != nil {
		closeDatabase(db)
		var failure *startupError
		if !errors.As(err, &failure) {
			failure = startupFailed(startupfailure.StageServices, err)
		}
		return nil, s.failed(failure)
	}
	return started, nil
}

func (s startupSteps) failed(failure *startupError) *startupError {
	s.reportFailure(failure)
	return failure
}

func closeDatabase(db *sql.DB) {
	if db == nil {
		return
	}
	if err := db.Close(); err != nil {
		logger.G().Warnf("Close application database failed: %v", err)
	}
}

// Run starts the application and returns when it exits.
func Run() {
	mygo.App.SetName(applicationName())
	startupSteps{
		enableBootstrapLogging: enableBootstrapLogging,
		acquireInstanceLock:    mygo.App.RequestSingleInstanceLock,
		startProfiling:         startProfiling,
		openDatabase:           appdatabase.Open,
		startServices:          startServices,
		reportFailure:          reportStartupFailure,
		serve:                  serve,
	}.run()
}

type services struct {
	app           *appservice.AppService
	setting       *settingservice.SettingService
	rewrite       *rewriteservice.RewriteService
	breakpoint    *breakpointservice.BreakpointService
	conditions    *conditions.Service
	proxy         *proxyservice.ProxyService
	python        *pythonpluginservice.PythonPluginService
	memStats      *memstatsservice.MemStatsService
	history       *historyservice.HistoryService
	apiCollection *apicollectionservice.APICollectionService
	protos        *protoservice.Service
	logging       *loggingservice.LoggingService
	shortcut      *shortcutservice.ShortcutService
	lifecycle     *serviceruntime.Lifecycle
}

func newServices(db *sql.DB, invokeShortcut func(string), shortcutsChanged func(shortcutservice.ShortcutApplyResult)) (_ *services, startErr error) {
	appSvc := appservice.New()
	configureUpdates(appSvc)
	settingSvc := settingservice.New(db)
	if err := settingSvc.Load(); err != nil {
		return nil, startupFailed(startupfailure.StageSettings, err)
	}
	updateConfig, err := settingservice.GetUpdateConfig(settingSvc)
	if err != nil {
		return nil, startupFailed(startupfailure.StageSettings, err)
	}
	var lastChecked time.Time
	if updateConfig.LastCheckedAt != 0 {
		lastChecked = time.Unix(updateConfig.LastCheckedAt, 0)
	}
	appSvc.SetAutoUpdateCheck(autoUpdateCheckConfig(updateConfig), lastChecked, func(at time.Time) {
		if err := settingSvc.SaveUpdateLastCheckedAt(at.Unix()); err != nil {
			logger.G().Warnf("Save successful update check time: %v", err)
		}
	})
	defer func() {
		if startErr != nil {
			failure := startupFailed(startupfailure.StageServices, startErr)
			failure.language = currentLanguage(settingSvc)
			startErr = failure
		}
	}()
	configureLogging(settingSvc)
	logger.G().Info("FlowLens startup initialized")

	rewriteSvc := rewriteservice.New(db)
	breakpointSvc := breakpointservice.New(db)
	conditionSvc := conditions.New(db)
	protos, err := protoservice.New(context.Background(), db)
	if err != nil {
		return nil, fmt.Errorf("load Proto Library: %w", err)
	}
	proxySvc := proxyservice.New(settingSvc)
	proxySvc.SetProtoCatalog(protos)
	proxyservice.SetRewriteService(proxySvc, rewriteSvc)
	proxyservice.SetBreakpointService(proxySvc, breakpointSvc)
	proxyservice.SetNetworkConditions(proxySvc, conditionSvc)
	pythonSvc, err := pythonpluginservice.New(db, settingSvc)
	if err != nil {
		return nil, fmt.Errorf("initialize Python plugin service: %w", err)
	}
	proxySvc.SetHTTPRequestPluginRunner(pythonSvc)
	memStatsSvc := memstatsservice.New()
	historySvc := historyservice.NewWithDB(db, settingSvc, proxySvc)
	proxySvc.SetHistoryCleaner(historySvc)
	apiCollectionSvc := apicollectionservice.New(db)
	if err := apiCollectionSvc.Load(); err != nil {
		return nil, fmt.Errorf("load API collection: %w", err)
	}
	shortcutSvc := shortcutservice.NewWithNotifier(newSystemShortcuts(), settingSvc, invokeShortcut, shortcutsChanged)
	loggingSvc := loggingservice.New(settingSvc)

	lifecycle := serviceruntime.NewLifecycle(context.Background())
	lifecycle.Register(appSvc, settingSvc, shortcutSvc, loggingSvc, pythonSvc, proxySvc, memStatsSvc, historySvc, apiCollectionSvc)
	// The rule reader starts after synchronous database consumers: SQLite's
	// single connection must not make them wait for rule compilation.
	lifecycle.Register(rewriteSvc, breakpointSvc, conditionSvc)
	return &services{
		protos: protos,
		app:    appSvc, setting: settingSvc, rewrite: rewriteSvc, proxy: proxySvc, python: pythonSvc,
		breakpoint: breakpointSvc,
		conditions: conditionSvc,
		memStats:   memStatsSvc, history: historySvc, apiCollection: apiCollectionSvc, logging: loggingSvc,
		shortcut: shortcutSvc, lifecycle: lifecycle,
	}, nil
}

func configureLogging(settingSvc *settingservice.SettingService) {
	config, err := settingservice.GetLogConfig(settingSvc)
	if err != nil {
		config = settingservice.LogConfig{Enabled: true, Level: string(logger.DefaultLogLevel())}
	}
	if _, err := logger.Configure(logger.Config{
		Enabled:      config.Enabled,
		Level:        logger.NormalizeLogLevel(config.Level),
		LogDir:       logger.DefaultLogDir(),
		MaxSizeBytes: logger.DefaultLogMaxSizeBytes,
		MaxBackups:   logger.DefaultLogMaxBackups,
		Console:      mygo.IsDev(),
		DebugMode:    mygo.IsDev(),
	}); err != nil {
		logger.G().Errorf("Configure logger failed: %v", err)
	}
}

// launched is a started application whose main window is yet to open.
type launched struct {
	db     *sql.DB
	all    *services
	rt     store.Runtime
	data   *store.Store
	window *settingservice.WindowConfig

	showMain    atomic.Pointer[func()]
	application *shell.App
}

// startServices builds and starts the services and the interface state. When
// it fails, it stops what it started; the caller still owns db.
func startServices(db *sql.DB) (_ *launched, startErr error) {
	started := &launched{db: db}
	invoker := &shortcutInvoker{
		onMain: mygo.RunOnMain,
		show: func() {
			if show := started.showMain.Load(); show != nil {
				(*show)()
			}
		},
		toggleProxy:   func() { started.application.Dispatcher.Invoke(shortcuts.CaptureToggleProxy) },
		debounce:      globalShortcutDebounce,
		afterDebounce: func(delay time.Duration, run func()) { time.AfterFunc(delay, run) },
	}
	invokeShortcut := invoker.invoke
	rt := store.NewRuntime()
	defer func() {
		if startErr != nil {
			rt.Close()
		}
	}()
	var data *store.Store
	all, err := newServices(db, invokeShortcut, func(result shortcutservice.ShortcutApplyResult) {
		rt.Dispatcher.Post(func() { data.Settings.ShortcutsChanged(result) })
	})
	if err != nil {
		return nil, err
	}
	// Later failures can be shown in the language the user chose.
	failed := func(stage startupfailure.Stage, err error) error {
		failure := startupFailed(stage, err)
		failure.language = currentLanguage(all.setting)
		return failure
	}
	data = store.New(rt, store.Dependencies{
		Settings: store.SettingsDependencies{
			Backend: all.setting, Shortcuts: all.shortcut, Proxy: all.proxy, Python: all.python, ApplyLocale: locale.Apply,
			ApplyThemeMode: applyNativeThemeMode,
			Update: func(config settingservice.UpdateConfig) {
				all.app.ConfigureAutoUpdateCheck(autoUpdateCheckConfig(config))
			},
		},
		Storage:    all.proxy,
		Traffic:    all.proxy,
		Proxy:      all.proxy,
		History:    all.history,
		Requests:   all.proxy,
		Saved:      all.apiCollection,
		Collection: all.apiCollection,
		Rewrite:    all.rewrite,
		Conditions: all.conditions, ConditionChanges: &all.conditions.Changed,
		Breakpoint: all.breakpoint, BreakpointQueue: all.breakpoint.Broker,
		BreakpointChanges: &all.breakpoint.Events.Changed, BreakpointPending: &all.breakpoint.Events.Pending, BreakpointSkipped: &all.breakpoint.Events.Skipped,
		Plugins:        all.python,
		Updater:        all.app,
		MemStats:       all.memStats,
		PluginEvents:   store.PluginEvents{Registry: &all.python.Events.Registry, Status: &all.python.Events.Status},
		RewriteChanges: &all.rewrite.Events.Changed,
	})
	if err := data.Settings.Load(); err != nil {
		return nil, failed(startupfailure.StageSettings, err)
	}
	initialWindowConfig := currentWindowConfig(all.setting)
	settingservice.SetActiveWindowFrameMode(all.setting, windowFrameModeFromConfig(initialWindowConfig))
	data.Settings.ActiveFrameMode = all.setting.GetActiveWindowFrameMode()
	if err := all.lifecycle.Start(); err != nil {
		return nil, failed(startupfailure.StageServices, err)
	}
	started.all, started.rt, started.data, started.window = all, rt, data, initialWindowConfig
	return started, nil
}

// stop releases a started application once the event loop has ended.
func (l *launched) stop() {
	logger.G().Info("Application shutdown started")
	if err := l.all.lifecycle.Stop(); err != nil {
		logger.G().Warnf("Stop services: %v", err)
	}
	l.rt.Close()
	closeDatabase(l.db)
	logger.G().Info("Application shutdown completed")
}

// serve runs the event loop. When startup failed, it shows why instead of
// exiting, and opens the main window once a retry succeeds.
func serve(first *launched, failure *startupError, retry startupAttempt) {
	defer logger.Close()
	logger.SetDirectoryOpener(mygo.Shell.OpenPath)
	recovery := newStartupRecovery(first, retry)
	mygo.App.WhenReady(func() {
		if first != nil {
			openMainWindow(first, nil)
			return
		}
		recovery.fail(failure)
	})
	if err := mygo.App.Run(); err != nil {
		logger.G().Errorf("Application run failed: %v", err)
	}
	if started := recovery.finish(); started != nil {
		started.stop()
	}
}

// openMainWindow builds the main window. shown, when set, runs once the window
// is visible.
func openMainWindow(started *launched, shown func()) {
	all, data, windowConfig := started.all, started.data, started.window
	locale.Apply(data.Settings.Language())
	if err := theme.RegisterFonts(); err != nil {
		logger.G().Warnf("Register fonts: %v", err)
	}

	useCustomFrame := data.Settings.UsesCustomFrame()
	macOS := runtime.GOOS == "darwin"
	displays := screenRects()
	placement := mainWindowPlacement(windowConfig, displays)

	var window *mygo.Window
	show := func() { showWindow(window) }
	app := shell.New(data, shell.Host{
		MinimizeWindow: func() { window.Minimize() },
		ToggleMaximizeWindow: func() {
			if window.IsMaximized() {
				window.Unmaximize()
			} else {
				window.Maximize()
			}
		},
		IsWindowMaximized: func() bool { return window.IsMaximized() },
		CloseWindow:       func() { window.Close() },
		OpenURL:           mygo.Shell.OpenExternal,
		Environment:       all.app.GetEnvironmentInfo,
	})
	started.application = app
	breakpointWindow := &breakpointWindowController{all: all, data: data}
	app.Host.OpenBreakpoints = func() { breakpointWindow.open(0) }
	icons := widgets.NewProcessIcons(data.Runtime.Jobs, all.proxy.GetProcessIcon)
	data.ClearProcessIcons = icons.Clear
	// A batch opens subsequent tabs in the background, regardless of protocol.
	afterEdit := func(focus bool, done func(string, error)) func(string, error) {
		if focus {
			return done
		}
		previous := data.Workspace.ActiveKey
		return func(key string, err error) {
			if key != "" {
				data.Workspace.Activate(previous)
			}
			done(key, err)
		}
	}
	detailWindows := &trafficDetailWindows{all: all, data: data}
	conditionWindow := &conditionWindowController{data: data}
	captureWorkspace := capture.New(data, capture.Host{
		OpenConditions:      conditionWindow.open,
		OpenDetailWindow:    detailWindows.open,
		FocusOverviewToggle: app.FocusOverviewToggle,
		OpenBreakpoint:      breakpointWindow.openTraffic,
		ListLocalIPs:        all.setting.ListLocalIPv4Addresses,
		Resend:              all.proxy.ResendRequest,
		Export: &capture.ExportHost{
			Generation: all.proxy.GetTrafficExportGeneration, ExportLive: all.proxy.ExportTraffic, ExportHistory: all.history.ExportTraffic,
			ExportLiveHAR: all.proxy.ExportHAR, ExportHistoryHAR: all.history.ExportHAR,
			PickSavePath: func(filename, filterName, extension string) (string, error) {
				return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, DefaultPath: filename, Filters: []mygo.FileFilter{{Name: filterName, Extensions: []string{extension}}}})
			},
			PickDirectory: func(title string) (string, error) {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: title, Directory: true})
				if err != nil || len(paths) == 0 {
					return "", err
				}
				return paths[0], nil
			},
		},
		OpenEditor: func(entry *logic.TrafficEntry, body *proxyservice.TrafficBodyView, focus bool, historyKey string, done func(error)) {
			source := logic.DraftCaptureEdit
			if historyKey != "" {
				source = logic.DraftHistoryEdit
			}
			data.Workspace.OpenFromTraffic(entry, body, source, historyKey, afterEdit(focus, func(_ string, err error) { done(err) }))
		},
		PickHARFiles: func() ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Multiple: true, Filters: []mygo.FileFilter{{Name: locales.HarImportFileFilter(), Extensions: []string{"har"}}}})
		},
	}, app.Dispatcher, &app.Notifier, &app.Confirm, icons)
	libraryWindow := &protoLibraryWindowController{data: data}
	library := protolibrary.New(all.protos, data.Runtime.Jobs, protolibrary.Host{
		Show: libraryWindow.open, Pick: libraryWindow.pick,
	})
	libraryWindow.library = library
	var requestEditor *editor.Editor
	editRPC := func(edit inspect.GRPCEdit) {
		edit.Done = afterEdit(!edit.Background, edit.Done)
		requestEditor.OpenGRPC(&edit)
	}
	detailWindows.base = inspect.Dependencies{
		Library: library, EditGRPC: editRPC,
		Runtime: data.Runtime, Settings: data.Settings, Notifier: &app.Notifier, Icons: icons,
		PickSavePath: func(filename string) (string, error) {
			return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, DefaultPath: filename})
		},
		SaveBody: all.proxy.SaveBodyToFile,
	}
	detail := inspect.NewPanel(inspect.LiveData{Traffic: data.Traffic}, detailWindows.dependencies(data.Traffic, nil))
	detailWindows.live = detail
	detail.OnClose = captureWorkspace.Table.CloseDetails
	captureWorkspace.Detail = detail.Build
	captureWorkspace.Table.GRPC = detail
	captureWorkspace.ReleaseDetail = detail.Release
	historyDetail := inspect.NewPanel(store.HistoryDetailData{History: data.History}, detailWindows.dependencies(nil, data.History))
	detailWindows.history = historyDetail
	historyDetail.OnClose = captureWorkspace.HistoryTable.CloseDetails
	captureWorkspace.HistoryDetail = historyDetail.Build
	captureWorkspace.HistoryTable.GRPC = historyDetail
	captureWorkspace.ReleaseHistoryDetail = historyDetail.Release
	collections := collection.New(data, &app.Notifier, &app.Confirm)
	requestEditor = editor.New(data, editor.Host{
		SaveTab:        collections.SaveTab,
		SaveCapture:    captureWorkspace.SaveCapture,
		CanSaveCapture: captureWorkspace.CanSaveCapture,
		ShowPythonHelp: func() { data.Workbench.OpenPythonHelp(pythonapi.ScopeInline) },
		Dialogs:        collections.Dialogs,
		ResolveFile: func(path string) (*logic.RequestFileValue, error) {
			file, err := all.proxy.ResolveRequestDraftFile(path)
			if err != nil || file == nil {
				return nil, err
			}
			return &logic.RequestFileValue{Path: file.Path, Name: file.Name, Size: file.Size}, nil
		},
		PickFile: func() (string, error) {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		},
		PythonEnabled: func() bool {
			data.Settings.Observe()
			current := data.Settings.Current
			return current != nil && current.PythonPluginConfig != nil && current.PythonPluginConfig.Enabled
		},
		Inspect: inspect.Dependencies{
			Library: library,
			Runtime: data.Runtime, Settings: data.Settings, Notifier: &app.Notifier, Icons: icons,
			PickSavePath: func(filename string) (string, error) {
				return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, DefaultPath: filename})
			},
			SaveBody: all.proxy.SaveBodyToFile,
		},
	}, app.Dispatcher, &app.Notifier, &app.Confirm)
	library.Host.OpenRequest = func(ref protoschema.Ref, path string) {
		if data.Workbench.ActiveContent != store.ContentTraffic {
			data.Workbench.ShowSection(store.WorkspaceAPICollection)
		}
		requestEditor.OpenGRPCMethod(ref, path)
		show()
	}
	captureWorkspace.TabBar = requestEditor.TabBar
	captureWorkspace.RequestTab = requestEditor.Build
	rules := rewrite.New(data, rewrite.Host{
		Preview: all.rewrite.Preview, PreviewBody: all.rewrite.PreviewBody,
		Kbds:   captureWorkspace.Kbds,
		Select: func() { data.Workbench.ShowSection(store.WorkspaceRewriteRules) },
	}, app.Dispatcher, &app.Notifier)
	helpPanel := plugins.NewHelp(data.Workbench, &app.Notifier, func() string { return locale.Tag(data.Settings.Language()) })
	helpPanel.Context = func() string {
		data.Workspace.Observe()
		return string(data.Workbench.ActiveSection) + "|" + string(data.Workbench.ActiveContent) + "|" + data.Workspace.ActiveKey
	}
	app.SidePanel = helpPanel
	pluginsView := plugins.New(data, app.Dispatcher, &app.Notifier)
	pluginsView.Kbds = captureWorkspace.Kbds
	pluginsView.OpenHelp = data.Workbench.OpenPythonHelp
	pluginsView.Select = func() { data.Workbench.ShowSection(store.WorkspacePythonPlugins) }
	app.Surfaces[store.WorkspacePythonPlugins] = shell.Surface{Sidebar: pluginsView.Sidebar, Content: pluginsView.Content}
	app.Surfaces[store.WorkspaceRewriteRules] = shell.Surface{Sidebar: rules.Sidebar, Content: rules.Content}
	breakpoints := breakpoint.New(data, ruleview.Host{Kbds: captureWorkspace.Kbds, Select: func() { data.Workbench.ShowSection(store.WorkspaceBreakpoints) }}, app.Dispatcher)
	app.Surfaces[store.WorkspaceBreakpoints] = shell.Surface{Sidebar: breakpoints.Sidebar, Content: breakpoints.Content}
	app.Overlays = append(app.Overlays, breakpoints.Overlay)
	statistics := memstats.New(data.MemStats)
	statistics.Select = func() { data.Workbench.ShowSection(store.WorkspaceMemStats) }
	app.Surfaces[store.WorkspaceMemStats] = shell.Surface{Sidebar: statistics.Sidebar, Content: statistics.Content}
	app.Overlays = append(app.Overlays, rules.Overlay)
	settingsWindow := newSettingsWindowController(all, data, func() { captureWorkspace.Restart() })
	updateWindow := &updateWindowController{data: data}
	app.Host.OpenSettings = settingsWindow.open
	app.Host.OpenUpdate = updateWindow.open
	app.Surfaces[store.WorkspaceAPICollection] = shell.Surface{Sidebar: collections.Sidebar, Content: captureWorkspace.Content}
	app.Surfaces[store.WorkspaceCategory] = shell.Surface{Sidebar: captureWorkspace.CategorySidebar, Content: captureWorkspace.Content, SidebarHidden: captureWorkspace.CategorySidebarHidden}
	data.History.LoadList()
	app.Surfaces[store.WorkspaceCapture] = shell.Surface{Sidebar: captureWorkspace.Sidebar, Content: captureWorkspace.Content, SidebarHidden: captureWorkspace.HistorySidebarHidden}
	app.Counts = func() (int, int) { return activeTrafficCounts(data) }

	options := mygo.WindowOptions{
		Title:     appservice.APP_NAME,
		Width:     placement.Width,
		Height:    placement.Height,
		MinWidth:  appservice.MIN_WINDOW_WIDTH,
		MinHeight: appservice.MIN_WINDOW_HEIGHT,
		Hidden:    true,
		Content:   ui.View(app.View),
	}
	if placement.Positioned {
		options.X, options.Y = placement.X, placement.Y
	}
	if useCustomFrame {
		options.TitleBarStyle = mygo.TitleBarHidden
		options.HideWindowButtons = !macOS
	}
	window = mygo.NewWindow(options)
	detailWindows.owner = window
	data.Runtime.Dispatcher.SetMain(window)
	data.BreakpointQueue.OnCountChanged = breakpointWindow.countChanged
	data.BreakpointQueue.OnSkipped = func(event breakpointservice.Skipped) {
		app.Notifier.Warning(locales.BreakpointsSkipped(logic.BreakpointReason(event.Execution.Reason), event.Execution.RuleName))
	}
	data.Rewrite.Initialize()
	data.Conditions.Initialize()
	data.Breakpoint.Initialize()
	data.BreakpointQueue.Initialize()
	mygo.App.OnQuit(func() {
		data.BreakpointQueue.Cleanup()
		data.Rewrite.Cleanup()
		data.Conditions.Cleanup()
		data.Breakpoint.Cleanup()
		if breakpointWindow.view != nil {
			breakpointWindow.view.Cleanup()
		}
	})
	disconnect := data.Events.Connect(&all.proxy.Events.Live, data.Runtime.Dispatcher.Post)
	offGRPC := data.Events.OnDropped(proxyservice.LiveGRPC, func(uint64) { data.Workspace.RecoverGRPC() })
	mygo.App.OnQuit(func() {
		offGRPC()
		disconnect()
		data.Proxy.Cleanup()
		data.Updater.Cleanup()
		data.MemStats.Cleanup()
		data.Plugins.Cleanup()
		data.Traffic.Cleanup()
		data.Workspace.Cleanup()
	})
	mygo.App.OnQuit(data.Workspace.ConnectPluginLogs(&all.python.Events.Log))
	data.Proxy.Initialize(&all.proxy.Events)
	data.Traffic.Initialize(func(err error) {
		if err != nil {
			logger.G().Errorf("Load captured traffic: %v", err)
		}
	})

	var ready atomic.Bool
	started.showMain.Store(&show)
	mygo.App.OnSecondInstance(func([]string, string) {
		logger.G().Info("Second FlowLens instance launch requested, showing main window")
		mygo.RunOnMain(show)
	})

	lifecycle := &appLifecycle{
		window:   window,
		onMain:   mygo.RunOnMain,
		settings: all.setting,
		saveGeom: func() { updateWindowConfigFromRuntimeIfStartupReady(all.setting, window, &ready) },
	}
	lifecycle.coordinator = newGracefulShutdownCoordinator(gracefulShutdownCoordinatorConfig{
		uiReadyTimeout: shutdownUIReadyTimeout,
		minimumVisible: shutdownMinimumVisible,
		showLoading: func() {
			data.Runtime.Dispatcher.Post(func() {
				data.BeginShutdown()
				detailWindows.closeAll()
				if libraryWindow.window != nil {
					libraryWindow.window.Close()
				}
				show()
			})
		},
		prepare: func() error {
			// Release outstanding gRPC readers before history and proxy
			// shutdown wait for storage. The normal save guard still owns saves.
			for _, prefix := range []string{"inspect:grpc:", "workspace:grpc:", "proto-library:"} {
				data.Runtime.Jobs.CancelPrefix(prefix)
			}
			return prepareShutdown(all)
		},
		onPrepareError: func(err error) { logger.G().Errorf("Application shutdown preparation completed with errors: %v", err) },
		quit: func() {
			if lifecycle.relaunch.Load() {
				mygo.App.Relaunch()
				return
			}
			mygo.App.Quit()
		},
	})
	detailWindows.blocked = lifecycle.coordinator.InProgress
	conditionWindow.blocked, conditionWindow.canClose = lifecycle.coordinator.InProgress, lifecycle.coordinator.CanQuit
	settingsWindow.blocked, updateWindow.blocked = lifecycle.coordinator.InProgress, lifecycle.coordinator.InProgress
	settingsWindow.canClose = lifecycle.coordinator.CanQuit
	libraryWindow.blocked, libraryWindow.canClose = lifecycle.coordinator.InProgress, lifecycle.coordinator.CanQuit
	breakpointWindow.blocked, breakpointWindow.canClose = lifecycle.coordinator.InProgress, lifecycle.coordinator.CanQuit
	restartForUpdate := &updateRestartHandler{
		blocked: func(proceed func()) bool { return lifecycle.blockedByGuards(quitReasonUpdate, proceed) },
		onMain:  mygo.RunOnMain,
		restart: lifecycle.restartForUpdate,
		failed:  all.app.RestartFailed,
	}
	all.app.SetRestartRequester(func() { go restartForUpdate.request() })
	mygo.App.OnQuit(func() { all.app.SetRestartRequester(nil) })
	data.Updater.Initialize(&all.app.Events.UpdateState, data.Runtime.Dispatcher.Post)
	data.MemStats.SetActive(data.Workbench.ActiveSection == store.WorkspaceMemStats)
	data.MemStats.Initialize(&all.memStats.Events.Snapshot, data.Runtime.Dispatcher.PostMain)
	app.Host.ShutdownUIReady = func() { lifecycle.coordinator.UIReady() }
	rewriteGuard := &ruleQuitGuard{view: rules, show: show}
	breakpointGuard := &ruleQuitGuard{view: breakpoints, show: show}
	lifecycle.guards = append(lifecycle.guards, settingsWindow.quitGuard, rewriteGuard.guard, breakpointGuard.guard, conditionWindow.guard, breakpointWindow.quitGuard,
		func(_ string, proceed func()) bool { return library.WaitForSave(proceed) },
		func(_ string, proceed func()) bool { return data.Settings.WaitForLayoutSave(proceed) })

	mygo.App.OnBeforeQuit(func(event *mygo.QuitEvent) {
		if lifecycle.BeforeQuit() {
			event.PreventDefault()
		}
	})
	window.OnClose(func(event *mygo.CloseEvent) {
		if lifecycle.MainWindowClosing() {
			event.PreventDefault()
		}
	})
	window.OnMove(func() { updateWindowConfigFromRuntimeIfStartupReady(all.setting, window, &ready) })
	window.OnResize(func() { updateWindowConfigFromRuntimeIfStartupReady(all.setting, window, &ready) })

	tray, trayErr := newAppTray(show, lifecycle.RequestQuit)
	lifecycle.trayAvailable.Store(trayErr == nil)
	if trayErr != nil {
		logger.G().Warnf("System tray unavailable: %v", trayErr)
	} else {
		mygo.App.OnQuit(tray.destroy)
	}

	window.OnReadyToShow(func() {
		restoreSavedWindowState(windowConfig, window, screenRects())
		show()
		if shown != nil {
			shown()
		}
		ready.Store(true)
		go startGlobalShortcuts(all.shortcut)
	})
}

// activeTrafficCounts counts the traffic of the active workspace tab: a saved
// session's, or the live capture's.
func activeTrafficCounts(data *store.Store) (total, selected int) {
	history := data.History
	fromHistory := false
	if data.Workspace != nil && history != nil {
		tab := data.Workspace.ActiveTab()
		switch {
		case tab.Type == logic.TabTypeHistory:
			fromHistory = true
		case tab.HTTP != nil:
			fromHistory = tab.HTTP.Source == logic.DraftHistoryEdit
		case tab.WebSocket != nil:
			fromHistory = tab.WebSocket.Source == logic.DraftHistoryEdit
		}
	}
	if !fromHistory {
		data.Traffic.ObserveStatistics()
		data.Traffic.ObserveCounts()
		return int(data.Traffic.Statistics.Total), data.Traffic.SelectedCount
	}
	history.Observe()
	traffic := history.Traffic
	traffic.ObserveEntries()
	traffic.ObserveCounts()
	if history.LoadingHistory || history.SelectedKey != traffic.Key {
		return len(traffic.Entries), 0
	}
	return len(traffic.Entries), traffic.SelectedCount
}

func startGlobalShortcuts(shortcut *shortcutservice.ShortcutService) {
	result, err := shortcut.Start()
	switch {
	case err != nil:
		logger.G().Errorf("Initialise global shortcuts failed: %v", err)
	case result != nil && !result.Applied:
		logger.G().Warnf("Initialise global shortcuts was not fully applied: code=%s error=%s", result.ErrorCode, result.ErrorMessage)
	}
}

func screenRects() []windowRect {
	displays := mygo.Screen.Displays()
	rects := make([]windowRect, len(displays))
	for index, display := range displays {
		area := display.WorkArea
		rects[index] = windowRect{X: area.X, Y: area.Y, Width: area.Width, Height: area.Height}
	}
	return rects
}

// prepareShutdown stops background work before the process exits, in the order
// the services depend on each other.
func prepareShutdown(all *services) error {
	var failures []error
	note := func(step string, err error) {
		if err != nil {
			wrapped := fmt.Errorf("%s: %w", step, err)
			failures = append(failures, wrapped)
			logger.G().Errorf("Shutdown step failed: %v", wrapped)
		}
	}
	all.app.ShutdownUpdater()
	note("stop rewrite rule loading", all.rewrite.Shutdown())
	if all.conditions != nil {
		note("stop network condition loading", all.conditions.ServiceShutdown())
	}
	note("release global shortcuts", all.shortcut.Shutdown())
	note("save settings", all.setting.Save())
	note("stop memory monitoring", all.memStats.Shutdown())
	note("wait for history maintenance", all.history.Shutdown())
	if all.breakpoint != nil {
		note("abort active breakpoints", all.breakpoint.Shutdown())
	}
	note("stop proxy services", all.proxy.Shutdown())
	note("stop Python plugin workers", all.python.Shutdown())
	return errors.Join(failures...)
}
