# Tasks

## 1. Remove System Title Bar Mode & Update Locales

- [x] 1.1 Remove `WindowFrameModeSystem`, active frame-mode tracking (`SetActiveWindowFrameMode`/`GetActiveWindowFrameMode`), and `FrameMode` from `internal/services/setting_service` while verifying legacy SQLite `window` JSON containing `"frameMode": "system"` loads cleanly without error; update `internal/services/setting_service` tests and verify with `CGO_ENABLED=0 go test ./internal/services/setting_service`.
- [x] 1.2 Remove `ActiveFrameMode`, `UsesCustomFrame`, `sanitizeFrameMode`, and `GetActiveWindowFrameMode` from `internal/desktop/store/settings.go` and remove the General settings title bar selector and restart notice from `internal/desktop/settings/general.go`; update `internal/desktop/store` and `internal/desktop/settings` tests (including `settings/render_test.go`) and verify with `CGO_ENABLED=0 go test ./internal/desktop/store ./internal/desktop/settings`.
- [x] 1.3 Remove obsolete `settingsWindowFrameMode*` locale keys and add bottom-left status bar proxy tooltip keys (`statusProxyRunningCopy`, `statusProxyPausedCopy`) in both `locales/en.json` and `locales/zh-Hans.json`, regenerate with `task i18n:generate`, and verify `locales` compiles cleanly.

## 2. Unify Custom Title Bar & Shared Address Formatting

- [x] 2.1 Move `ProxyDisplayAddress` into `internal/desktop/logic` (preserving existing scheme formatting behavior) with unit tests in `internal/desktop/logic` and verify with `CGO_ENABLED=0 go test ./internal/desktop/logic`.
- [x] 2.2 Refactor `internal/desktop/widgets/titlebar.go` (`WindowFrame`) to always render the custom title bar (removing the `Custom` no-op gate), support icon-only main-window mode (44 px left brand box on Windows/Linux, native traffic lights with no title on macOS), configurable height (default 32 px for secondary windows, 38 px for main window), and a right-aligned `Trailing` slot separated from Windows/Linux window controls by a vertical divider; update `internal/desktop/widgets/titlebar_test.go` and verify with `CGO_ENABLED=0 go test ./internal/desktop/widgets`.
- [x] 2.3 Update `internal/app/app.go`, `internal/app/window.go`, `internal/app/settings_window.go`, and `internal/app/update_window.go` so main, Settings, and Software Update windows unconditionally use custom title bar options (`mygo.TitleBarHidden`, `HideWindowButtons = !macOS`); update `internal/app` tests and verify with `CGO_ENABLED=0 go test ./internal/app`.

## 3. Relocate Proxy Controls to Main Title Bar & Clear Traffic to Live Filter Bar

- [x] 3.1 Extract the right-side proxy quick settings (all 11 buttons, popovers, host-filter dialog) and compact `nui.SM` split Start/Pause/Resume/Stop control from `capture.Workspace.buildToolbar` so they mount in `shell.App`'s title bar trailing slot and overlay/shortcut hooks across all six workbench sections, removing the standalone proxy toolbar row from `capture.Workspace.Content`; wire `internal/app/app.go` accordingly and verify with `CGO_ENABLED=0 go test ./internal/desktop/capture ./internal/desktop/shell`.
- [x] 3.2 Update `BuildFilterBar` in `internal/desktop/capture/filterbar.go` to accept an optional trailing slot, place the Clear Traffic (`Trash`) icon button with tooltip and resolved shortcut binding to the right of the search input on live capture, and omit it on saved history filter bars; update `internal/desktop/capture` tests (toolbar, filter bar, layout, shortcuts) and verify with `CGO_ENABLED=0 go test ./internal/desktop/capture`.

## 4. Bottom-Left Status Bar Proxy Indicator & Documentation

- [x] 4.1 Add the bottom-left icon-only proxy status button in `internal/desktop/shell/statusbar.go` (no adjacent port/address text; stopped/running-recording/running-paused colors; localized tooltip showing status and formatted listening address; click copies address to clipboard with success notification when running and is disabled when stopped); add/update `internal/desktop/shell/shell_test.go` and `render_test.go` covering Windows/Linux, macOS, both themes, both languages, all three proxy states, clipboard copy, and cross-section shortcuts, and verify with `CGO_ENABLED=0 go test ./internal/desktop/shell`.
- [x] 4.2 Update `docs/user-guide.md` to reflect the unified custom title bar with right-aligned global proxy controls, bottom-left status bar proxy status/copy icon, live filter bar Clear Traffic button, and removal of the title bar mode setting; verify no stale references to "system title bar" or "native title bar" remain in user-facing docs.

## 5. End-to-End Verification & Acceptance Comparison

- [x] 5.1 Run full static and automated verification: `task vet:ui`, `CGO_ENABLED=0 go test ./internal/app ./internal/services/setting_service ./internal/desktop/widgets ./internal/desktop/shell ./internal/desktop/capture ./internal/desktop/settings ./internal/desktop/store ./internal/desktop/logic ./internal/desktop/update`, and `FLOWLENS_RENDER_DIR=/tmp/flowlens-renders go test ./internal/desktop/shell ./internal/desktop/capture ./internal/desktop/settings -run TestRender -count=1` (inspecting rendered frames in light/dark themes and both languages, noting any platform runtime checks that cannot run on this host).
- [x] 5.2 Run `openspec validate unify-titlebar-proxy-controls --strict --no-interactive` and perform a final comparison of implementation, specs, and acceptance evidence (recording compilation vs. runtime acceptance status on Windows, macOS, and Linux).

## Workflow follow-up

- Archive the `unify-titlebar-proxy-controls` change via `openspec-archive-change` once implementation and verification are complete.
- Run `openspec validate --specs --strict --no-interactive` after archiving.
