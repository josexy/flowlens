# Design

## Context

See [proposal.md](proposal.md) for motivation and scope.

Current architecture constraints observed in the codebase:
- `internal/desktop/widgets/titlebar.go` defines `WindowFrame`, shared by the main window (`internal/desktop/shell/titlebar.go`), Settings (`internal/app/settings_window.go`), and Software Update (`internal/app/update_window.go`). Currently `titleBarHeight = 32`, and `Build` is a no-op when `Custom` is false.
- `mygo@v0.10.0` (`ui/input.go`) resolves `DragWindow()` via `dragRegionAt`: any interactive descendant (`ButtonBase`, dropdowns, popovers, scrollables) handles pointer events normally, while uncovered background within the `DragWindow()` row drags the window and double-clicks to maximize/restore.
- `internal/desktop/capture/toolbar.go` owns proxy quick settings (11 buttons, `modeMenu`, `hostMenu`, `portPopover`, `dnsPopover`, `hostFilterDialog`), the split Start/Pause/Resume/Stop control, and `clearTraffic`, built inside `Workspace.Content` above the workspace tab bar. Because `Workspace.Content` is only rendered for Capture, Categories, and API Collections, proxy controls and proxy shortcuts (`CaptureToggleProxy`, `CaptureToggleRecording`, `CaptureToggleSystemProxy`) disappear in Rewrite Rules, Python Plugins, and Memory Statistics.
- `internal/desktop/shell/statusbar.go` reserves `Left(192)` and `Right(192)` around the centered traffic count text, leaving the entire bottom-left 192 px unused.
- `internal/services/setting_service` persists `WindowConfig` as JSON in SQLite with `frameMode` (`"custom"` or `"system"`), and `setting_service` / `store.SettingsStore` / `internal/app` carry runtime `ActiveWindowFrameMode` plumbing solely to defer frame-mode changes until restart.
- `MIN_WINDOW_WIDTH = 1024`, `MIN_WINDOW_HEIGHT = 768`.

## Goals / Non-Goals

**Goals:**
- Unify all FlowLens windows (main, Settings, Software Update) onto custom title bar mode while preserving existing SQLite settings compatibility.
- Embed all 11 quick proxy settings and the compact split proxy control right-aligned in the main window title bar across all workbench sections, while preserving ≥ 250–300 px of continuous draggable empty title bar space at 1024 px width in both Chinese and English.
- Surface proxy status and 1-click listening address copy via an icon-only, color-coded bottom-left status bar button.
- Place Clear Traffic in the live capture filter bar to the right of the search input (omitted in saved history filter bars).
- Keep module ownership clean and avoid circular dependencies between `shell`, `capture`, and `widgets`.

**Non-Goals:**
- Re-architecting proxy service state machines, `store.ProxyStore`, or `store.SettingsStore` proxy mutation APIs.
- Adding overflow menus for the 11 quick proxy settings or changing their popovers/modals/validation rules.
- Changing the Startup Failure recovery window (which has its own minimal error frame) beyond keeping it unaffected.

## Decisions

### 1. Title Bar Composition via `widgets.WindowFrame` Slots (Owner: `internal/desktop/widgets` + `internal/desktop/shell`)

**Decision:** Simplify `widgets.WindowFrame` so custom title bar rendering is unconditional (remove the `Custom bool` no-op gate), and extend it with optional layout fields for main-window customization:
- `HideTitle bool` (or omitting `Title` when empty): when true on Windows/Linux, render only the 18 px `AppIcon()` centered inside a 44 px left brand box aligned vertically with the 44 px primary sidebar (`primarySidebarWidth = 44`), with no title text; on macOS, omit the centered title and keep `bar.Left` for native traffic lights.
- `Height float32` (defaulting to `32` for secondary windows, set to `38` for the main window so `nui.SM` proxy controls have balanced vertical breathing room).
- `Trailing func(c *ui.Context, theme nui.Theme)`: rendered on the right side of the title bar before the Windows/Linux window control buttons (and separated from them by a subtle `1 px × 16 px` `theme.Border` vertical divider with `8 px` horizontal margin, preventing accidental clicks on Minimize).

**Layout structure inside the main window title bar (`height = max(bar.Height, 38)`):**
```text
Windows/Linux: [44px AppIcon]  [Grow(1) continuous DragWindow area]  [QuickSettings strip] [gap 6] [Split Proxy Control (SM)] [gap 8 | 1px divider | gap 4] [- □ ×]
macOS:         [bar.Left traffic lights]  [Grow(1) continuous DragWindow area]  [QuickSettings strip] [gap 6] [Split Proxy Control (SM)] [gap 10]
```
- The `Grow(1)` middle spacer is non-interactive inside the `DragWindow()` row, guaranteeing a single continuous drag/double-click-maximize zone (~300–340 px wide at 1024 px in Chinese, ~260–300 px in English).
- Secondary windows (`Settings`, `Software Update`) pass `Title: ...`, `Trailing: nil`, keeping their exact existing appearance and 32 px height.

**Alternatives considered:**
- *Building a completely separate title bar widget in `shell`*: duplicates window control buttons (`minimize`, `maximize` with `.MaximizeButton()`, `close` with platform `closeHoverColor()`) and macOS `c.TitleBar()` inset handling. Extending `widgets.WindowFrame` reuses one verified chrome implementation.

### 2. Proxy Control Ownership & Package Placement (Owner: `internal/desktop/shell` or injected from `internal/desktop/capture`)

**Decision:** Move the proxy control bar state and rendering (the 11 quick settings, port/DNS popovers, host-filter modal, split Start/Pause/Resume/Stop button, and global proxy shortcut registration) into a dedicated controller owned at the main-window level (either `shell.ProxyControls` in `internal/desktop/shell` or a `capture.ProxyControls` component wired into `shell.App`).

Recommended split to minimize churn while keeping module boundaries clean:
- Keep proxy toolbar control logic (`ProxyControls` struct: `Build(c, theme)`, `Overlay(c, theme)` for the host-filter modal, `DeclareShortcuts()`) in `internal/desktop/capture` (or move cleanly into `internal/desktop/shell/proxybar.go` if preferred — note `internal/app` already wires `capture` and `shell` together without `shell` importing `capture`!).
- **Specifically, keeping `shell` free of importing `capture`**: add `TitleBarTrailing func(c *ui.Context, theme nui.Theme)` (or `TopControls`) on `shell.App`, wire `capture.ProxyControls.Build` into `app.TitleBarTrailing`, wire `capture.ProxyControls.Overlay` into `app.Overlays`, and wire `capture.ProxyControls.DeclareShortcuts` into `app.View` (right after `a.declareShortcuts()`, before `a.Dispatcher.Install(c)`).
- Why this is superior:
  1. Preserves existing package dependency direction (`internal/app` → `shell` and `capture`; `shell` never imports `capture`).
  2. Keeps proxy toolbar code (`toolbar.go`, `dialogs.go` host filter) and existing `internal/desktop/capture/toolbar_test.go` tests in `internal/desktop/capture` with minimal code motion, while rendering globally in `shell.App.View` across all 6 workbench sections!
  3. Modal overlays (`hostFilterDialog`) automatically call `a.Dispatcher.NoteModal()` when open in `app.Overlays` (or inside `hostFilterDialog.build`), blocking background shortcuts uniformly.
  4. `ProxyControls` uses a compact icon-only `nui.SM` `FieldGroup` (`Power` when stopped; `Pause` / `Play` paired directly with an error-outlined `Power` Stop Proxy button when running, with concise label-only hover tooltips and accessible labels) keeping a stable width (`segmentWidth*2 - 1`) across all states without a dropdown menu.

**Async & threading contract:**
- `ListLocalIPs` runs via `runtime.Run(jobs, localIPsJob, ...)` on `Host.ListLocalIPs`, guarded against overlapping invocations (`jobs.Active(localIPsJob)`), publishing results back on the main thread with a monotonic `hostRevision`.
- Proxy toggle, recording pause/resume, system proxy toggle, DNS cache refresh/apply/clear, and `UpdateProxyConfig` remain mediated by `store.ProxyStore` and `store.SettingsStore` on the main thread; `applying` / `Toggling` / `dnsApplying` / `dnsClearing` flags prevent conflicting clicks during in-flight mutations.

### 3. Status Bar Bottom-Left Proxy Indicator & Clipboard Copy (Owner: `internal/desktop/shell`)

**Decision:** Update `shell.App.statusBar` (`internal/desktop/shell/statusbar.go`):
- Change the outer `ui.Row` from `Justify(ui.End)` to `Justify(ui.SpaceBetween)` (keeping `PaddingX(16)` and the centered `Absolute().Left(192).Right(192)` count display unchanged so counts stay dead-center).
- On the left side, render a single `24 × 24` icon-only button matching `colorStatusButton` styling (`lucide.Radio()`, `16 × 16` icon, `Radius(6)`):
  - **Stopped** (`!proxy.Status.Running`): `theme.Error` (or muted/error tone consistent with the old red dot — using `theme.Error` makes stopped vs. running unmistakably clear in both light and dark themes), `disabled = true` (or non-interactive click), tooltip = `locales.ToolbarProxyNotRunning()`.
  - **Running & recording** (`proxy.Status.Running && !proxy.Status.RecordingPaused`): `theme.Success`, clickable, tooltip = localized running address + copy hint (e.g. `Running: http://127.0.0.1:8888 (Click to copy)` / `代理运行中: http://127.0.0.1:8888（点击复制）`).
  - **Running & paused** (`proxy.Status.Running && proxy.Status.RecordingPaused`): `theme.Warning`, clickable, tooltip = localized paused + address + copy hint (e.g. `Paused: http://127.0.0.1:8888 (Click to copy)` / `已暂停录制: http://127.0.0.1:8888（点击复制）`).
- Clicking while running writes the formatted listening address (`ProxyDisplayAddress(address, mode)`) via `c.Services()` / deferred `a.clipboard` field written with `c.WriteClipboard(*a.clipboard)` on the next build pass (following the `mygo-maintenance` rule: never capture `*ui.Context` in callbacks), and shows `a.Notifier.Success(locales.ToolbarCopied())`.
- Formatting helper `ProxyDisplayAddress` moves to `internal/desktop/logic` (pure rule, owned by `internal/desktop/logic` per `AGENTS.md`) so both `shell` and `capture` share one implementation without importing each other.

### 4. Clear Traffic Placement in Live Capture Filter Bar (Owner: `internal/desktop/capture`)

**Decision:** Update `BuildFilterBar` in `internal/desktop/capture/filterbar.go` to accept an optional trailing slot or action callback (e.g. `trailing func(c *ui.Context, theme nui.Theme)`):
- `Workspace.Content` (live capture view) passes the Clear Traffic icon button (`lucide.Trash()`, `nui.Error`, `nui.Ghost`, `nui.SM`, `Square: true`, disabled when `len(w.Data.Traffic.Entries) == 0`, tooltip with `locales.ToolbarClear()` and `w.kbds(shortcuts.CaptureClearTraffic)`), placed directly to the right of the 200 px search box.
- `Workspace.historyPane` (saved history view) passes `nil`, so saved histories never display a dead Clear Traffic button.
- `CaptureClearTraffic` shortcut remains scoped to `Workspace.declareShortcuts()` with `When: func() bool { return w.captureTabActive() && len(w.Data.Traffic.Entries) > 0 }` so it only fires when live capture is active and non-empty.

### 5. Removal of System Title Bar Mode & Persistence Compatibility (Owner: `internal/services/setting_service`, `internal/desktop/store`, `internal/desktop/settings`, `internal/app`)

**Decision:**
- **Window creation (`internal/app/app.go`, `internal/app/window.go`, `internal/app/settings_window.go`, `internal/app/update_window.go`)**:
  - Always set `options.TitleBarStyle = mygo.TitleBarHidden` and `options.HideWindowButtons = !macOS` on main, Settings, and Software Update windows.
  - Remove `windowFrameModeFromConfig`, `useCustomFrame`, and `SetActiveWindowFrameMode` calls.
- **Settings UI (`internal/desktop/settings/general.go`)**:
  - Remove the "Window Title Bar" (`frame`) selector row, `frameChoice` state field, and the `SettingsWindowFrameModeRestartNotice` warning alert from General → Behavior (leaving "Main Window Close Behavior" as the sole Behavior setting).
- **Store (`internal/desktop/store/settings.go`)**:
  - Remove `ActiveFrameMode`, `UsesCustomFrame()`, `sanitizeFrameMode`, and `GetActiveWindowFrameMode()` from `SettingsBackend`.
  - Keep `NormalizeSettings` normalizing any legacy `WindowConfig.FrameMode` to `""` or omitting it cleanly without dirtying drafts.
- **Service & Persistence (`internal/services/setting_service/`)**:
  - Remove `WindowFrameModeSystem`, `activeWindowFrameMode`, `SetActiveWindowFrameMode`, and `GetActiveWindowFrameMode()`.
  - For `WindowConfig` JSON compatibility: because Go's `encoding/json.Unmarshal` silently ignores unknown JSON fields (and `setting_repository.go` unmarshals into `*WindowConfig` without `DisallowUnknownFields`), removing `FrameMode` from `WindowConfig` (or leaving it normalized/omitted) safely ignores legacy `"frameMode": "system"` stored in existing SQLite rows on load and omits it on subsequent saves. No database schema migration is required; rollback to an older version still defaults missing `frameMode` to `"custom"`!
  - Let's double-check `setting_repository.go` during implementation to confirm `DisallowUnknownFields` is not set.
- **Locales (`locales/en.json`, `locales/zh-Hans.json`)**:
  - Remove unused keys: `settingsWindowFrameModeCustom`, `settingsWindowFrameModeLabel`, `settingsWindowFrameModeRestartNotice`, `settingsWindowFrameModeSystem`.
  - Add bottom-left status bar tooltip keys (e.g., `statusProxyRunningCopy` / `statusProxyPausedCopy` with `{{address}}` placeholder, reusing `toolbarProxyNotRunning` and `toolbarCopied`) in both `en.json` and `zh-Hans.json`, then run `task i18n:generate`.

## Risks / Trade-offs

- **[Crowded title bar at 1024 px with English text + 125%/150% Windows text scaling]** → At `MIN_WINDOW_WIDTH = 1024`, Windows text scaling zooms the UI viewport via `c.SetZoom(scale)` in `theme.Begin`. With 11 quick icons + `nui.SM` split button (~490–530 px unscaled), at 150% zoom effective width is ~682 DIPs, which still fits (`44 + 520 + 126 = 690` — very close at 150%!). **Mitigation**: Use tight `Gap(2)` inside the 11-icon quick-settings group (~298 px instead of ~340 px) and compact `nui.SM` padding on the split control, keeping total trailing controls around ~440–470 DIPs so even at 150% text scale at 1024 px there remains draggable whitespace; verify with `TestRender` across light/dark themes and both languages.
- **[Accidental Minimize click next to split proxy button on Windows/Linux]** → **Mitigation**: Separate the right-aligned proxy controls from the window control buttons with an explicit `1 px × 16 px` `theme.Border` divider and `8 px` padding on the left of the divider, and keep the Clear Traffic button in the filter bar rather than beside Minimize.
- **[Host-filter modal & popovers anchored to title bar]** → Popovers (`portPopover`, `dnsPopover`) and dropdowns (`modeMenu`, `hostMenu`, `proxyMenu`) open downward from the top edge of the window, which actually gives them *more* vertical room than before. Verify in `ui.Tester` tests that clicking title-bar buttons opens menus/popovers and does not initiate window dragging.
- **[Existing tests assuming `locales.AppTitle()` in main window or `WindowFrameModeSystem`]** → `shell_test.go`, `settings_test.go`, `settings/render_test.go`, `store/settings_test.go`, `setting_service_test.go`, and `capture/toolbar_test.go` reference these behaviors directly and must be updated alongside the implementation to assert the new unified custom title bar, status bar indicator, and filter bar Clear Traffic behavior.
