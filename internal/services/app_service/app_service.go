package appservice

import (
	"context"
	"errors"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/josexy/flowlens/internal/serviceruntime"
)

const (
	APP_NAME       = "FlowLens"
	APP_IDENTIFIER = "com.josexy.flowlens"

	DEFAULT_WINDOW_WIDTH  = 1024
	DEFAULT_WINDOW_HEIGHT = 768
	MIN_WINDOW_WIDTH      = DEFAULT_WINDOW_WIDTH
	MIN_WINDOW_HEIGHT     = DEFAULT_WINDOW_HEIGHT

	myGoModulePath = "github.com/egoist/mygo"
)

// EnvironmentInfo describes the build and runtime environment used by the running application.
type EnvironmentInfo struct {
	AppVersion  string `json:"appVersion"`
	GoVersion   string `json:"goVersion"`
	MyGoVersion string `json:"myGoVersion"`
	BuildCommit string `json:"buildCommit"`
	GOOS        string `json:"goos"`
	GOARCH      string `json:"goarch"`
}

var injectedBuildCommit string

// Version returns the version MyGo embeds from mygo.json. Plain Go builds
// without MyGo metadata use a development version.
func Version() string {
	if version := mygo.App.Version(); version != "" {
		return version
	}
	return "0.0.0-dev"
}

// Events are the values the application service publishes. Subscribers must
// not block.
type Events struct {
	// UpdateState is the update state after every change.
	UpdateState serviceruntime.Topic[UpdateSnapshot]
}

type AppService struct {
	// Events publishes update state changes.
	Events              Events
	updateEngine        UpdateEngine
	updateApplyMode     UpdateApplyMode
	updates             *updateController
	autoUpdateMu        sync.Mutex
	autoUpdateConfig    AutoUpdateCheckConfig
	updateLastCheckedAt time.Time
	updateOnChecked     func(time.Time)
	updateScheduler     *updateScheduler

	restartMu        sync.Mutex
	restartRequester func()
}

func New() *AppService {
	return &AppService{}
}

// SetRestartRequester sets how a staged update asks the application to
// restart, through the same unsaved-work guards as quitting. request runs on
// the goroutine that asked for the restart and must not block.
func (a *AppService) SetRestartRequester(request func()) {
	a.restartMu.Lock()
	defer a.restartMu.Unlock()
	a.restartRequester = request
}

func (a *AppService) requestRestart() {
	a.restartMu.Lock()
	request := a.restartRequester
	a.restartMu.Unlock()
	if request != nil {
		request()
	}
}

// RestartFailed records that restarting for the staged update failed. The
// update stays installed, so the user can restart again.
func (a *AppService) RestartFailed(err error) {
	if a.updates == nil || err == nil || err.Error() == "" {
		return
	}
	a.updates.RestartFailed(err.Error())
}

// SetUpdateEngine sets how updates are found and installed. Without an engine
// update operations report that the application is not ready.
func (a *AppService) SetUpdateEngine(engine UpdateEngine, applyMode UpdateApplyMode) {
	a.updateEngine = engine
	a.updateApplyMode = applyMode
}

func (a *AppService) ServiceStartup(ctx context.Context) error {
	if a.updateEngine == nil {
		return nil
	}
	a.updates = newUpdateController(a.updateEngine, Version(), a.updateApplyMode, a.Events.UpdateState.Publish, a.requestRestart)
	a.autoUpdateMu.Lock()
	a.updateScheduler = newUpdateScheduler(a.updates, a.autoUpdateConfig, a.updateLastCheckedAt, a.updateOnChecked)
	a.updates.onChecked = a.updateScheduler.checked
	a.updateScheduler.start(ctx)
	a.autoUpdateMu.Unlock()
	return nil
}

// ReportUpdateProgress records how far an UpdateEngine's download has come.
func (a *AppService) ReportUpdateProgress(progress Progress) {
	if a.updates != nil {
		a.updates.FrameworkProgress(progress)
	}
}

func (a *AppService) ServiceShutdown() error {
	a.ShutdownUpdater()
	return nil
}

// ShutdownUpdater cancels and waits for any active check or download. It is
// idempotent because graceful shutdown and the service lifecycle may
// both reach it.
func (a *AppService) ShutdownUpdater() {
	a.autoUpdateMu.Lock()
	scheduler := a.updateScheduler
	a.autoUpdateMu.Unlock()
	if scheduler != nil {
		scheduler.stop()
	}
	if a.updates != nil {
		a.updates.Shutdown()
	}
}

// GetUpdateSnapshot returns the authoritative state used by every window.
func (a *AppService) GetUpdateSnapshot() UpdateSnapshot {
	if a.updates == nil {
		return UpdateSnapshot{
			Phase:          UpdatePhaseIdle,
			CurrentVersion: Version(),
			ApplyMode:      UpdateApplyModeManual,
		}
	}
	return a.updates.Snapshot()
}

// CheckForUpdates starts a check without opening the framework updater UI.
func (a *AppService) CheckForUpdates() error {
	if a.updates == nil {
		return errors.New("application is not ready")
	}
	return a.updates.Check()
}

// DownloadUpdate downloads, verifies, and stages the release found by the
// latest successful check.
func (a *AppService) DownloadUpdate(restartAfterInstall bool) error {
	if a.updates == nil {
		return errors.New("application is not ready")
	}
	return a.updates.Download(restartAfterInstall)
}

// CancelUpdate cancels the active check or download and waits for cleanup.
func (a *AppService) CancelUpdate() error {
	if a.updates == nil {
		return errors.New("application is not ready")
	}
	return a.updates.Cancel()
}

// RestartForUpdate requests the application's guarded restart flow, including
// the unsaved-settings confirmation, even if the update window was closed.
func (a *AppService) RestartForUpdate() error {
	if a.updates == nil {
		return errors.New("application is not ready")
	}
	return a.updates.Restart()
}

// GetEnvironmentInfo returns build environment details for the running application.
func (a *AppService) GetEnvironmentInfo() EnvironmentInfo {
	buildInfo, _ := debug.ReadBuildInfo()
	return buildEnvironmentInfo(buildInfo)
}

func buildEnvironmentInfo(buildInfo *debug.BuildInfo) EnvironmentInfo {
	goVersion := runtime.Version()
	if buildInfo != nil && buildInfo.GoVersion != "" {
		goVersion = buildInfo.GoVersion
	}

	return EnvironmentInfo{
		AppVersion:  "v" + Version(),
		GoVersion:   goVersion,
		MyGoVersion: moduleVersion(buildInfo, myGoModulePath),
		BuildCommit: resolveBuildCommit(buildInfo),
		GOOS:        runtime.GOOS,
		GOARCH:      runtime.GOARCH,
	}
}

func resolveBuildCommit(buildInfo *debug.BuildInfo) string {
	if injectedBuildCommit != "" {
		return injectedBuildCommit
	}
	if buildInfo == nil {
		return ""
	}

	var revision string
	for _, setting := range buildInfo.Settings {
		if setting.Key == "vcs.revision" {
			revision = setting.Value
		}
	}
	return revision
}

func moduleVersion(buildInfo *debug.BuildInfo, modulePath string) string {
	if buildInfo == nil {
		return ""
	}
	for _, dependency := range buildInfo.Deps {
		if dependency == nil || dependency.Path != modulePath {
			continue
		}
		if dependency.Replace != nil {
			if dependency.Replace.Version != "" {
				return dependency.Replace.Version
			}
			return "(devel)"
		}
		return dependency.Version
	}
	return ""
}
