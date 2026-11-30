# Proposal

## Why

The main window currently stacks a largely empty 32 px custom title bar directly above a 44 px capture-only proxy toolbar, wasting vertical workspace height while hiding global proxy controls whenever the user switches to Rewrite Rules, Python Plugins, or Memory Statistics. Moving proxy actions into an icon-only main title bar, relocating compact proxy status to the unused bottom-left status bar slot, placing Clear Traffic beside the live capture search box, and standardizing on the custom title bar removes redundant chrome and makes proxy controls accessible everywhere.

## What Changes

- **Main window unified title bar**:
  - Remove the `FlowLens` title text from the main window title bar, keeping only the app icon on the left on Windows/Linux (aligned with the 44 px primary sidebar) and native traffic lights on macOS.
  - Move the proxy toolbar's right-side controls (all 11 quick proxy setting buttons and the compact split Start/Pause/Resume/Stop control) into the main window title bar, right-aligned with generous continuous drag space on the left and a clear divider before the Windows/Linux window controls.
  - Remove the standalone capture proxy toolbar row from the capture workspace, reclaiming ~38–40 px of vertical space and keeping proxy controls and proxy shortcuts (`Toggle Proxy`, `Toggle Recording`, `Toggle System Proxy`) active across every workbench section.
- **Status bar bottom-left proxy status indicator**:
  - Replace the verbose toolbar address banner with an icon-only proxy status button at the left edge of the status bar (no port or address text next to the icon).
  - Encode state by icon color (stopped vs. running & recording vs. running & paused), show the status and listening address in its tooltip, and copy the formatted listening address directly to the clipboard on click when running.
- **Live capture Clear Traffic placement**:
  - Move the Clear Traffic (`Trash`) icon button from the proxy toolbar to the right side of the live capture filter bar's search input, where it applies only to live capture (omitted on saved history filter bars) and keeps its tooltip and shortcut binding.
- **BREAKING — Remove system title bar mode**:
  - Remove the "System Title Bar" option (`WindowFrameModeSystem`), its Settings UI control, restart notice, and runtime frame-mode switching across main and secondary windows. FlowLens uniformly uses the custom title bar on Windows, Linux, and macOS (native traffic lights retained on macOS).
  - Preserve backward compatibility when reading existing SQLite `window` settings containing legacy `frameMode: "system"` values by normalizing/ignoring the legacy value on load without failing startup or settings save.

## Scope, Non-Goals, and Completion Criteria

### In Scope
- Unified main window title bar with right-aligned proxy controls and left app icon (Win/Linux) or native window controls (macOS).
- Secondary windows (Settings, Software Update) always using custom title bar mode while retaining their window titles.
- Status bar bottom-left icon-only proxy status indicator with tooltip and click-to-copy.
- Live capture filter bar hosting Clear Traffic to the right of the search input.
- Removal of system title bar mode UI, runtime plumbing, obsolete locale keys, and docs references, with graceful handling of legacy saved settings.
- Global registration of proxy shortcuts (`CaptureToggleProxy`, `CaptureToggleRecording`, `CaptureToggleSystemProxy`) in the main window shell.

### Non-Goals
- Redesigning the primary sidebar (theme/language/settings bottom controls), workspace tab strip, or traffic table layout.
- Collapsing or hiding any of the 11 quick proxy setting buttons into overflow menus.
- Changing proxy networking behavior, capture/recording semantics, HBIN/HAR formats, Python plugins, process attribution, or update/tray mechanics.

### Completion Criteria
1. Main window renders a single custom title bar with app icon only (Win/Linux) or native traffic lights (macOS), continuous draggable whitespace, and right-aligned proxy quick settings + split start/pause/resume/stop control; the old proxy toolbar row is gone.
2. Proxy controls and proxy shortcuts work across all six workbench sections; secondary windows retain titled custom title bars.
3. Status bar bottom-left shows the color-coded proxy status icon (no address/port text), displays status/address in its tooltip, and copies the address on click when running.
4. Live capture filter bar shows Clear Traffic to the right of the search input; saved history filter bar does not.
5. System title bar mode is removed from Settings, runtime frame checks, locales, specs, and docs, while existing databases with `frameMode: "system"` load cleanly.
6. All affected Go tests, `task vet:ui`, `task i18n:generate`, render checks, and strict OpenSpec validation pass.

## Capabilities

### New Capabilities
<!-- None; all changes modify existing desktop UI and settings capabilities. -->

### Modified Capabilities
- `desktop-shell`: Always use custom title bar mode across main and secondary windows; make the main title bar icon-only on the left with right-aligned global proxy controls; add the bottom-left icon-only proxy status and copy control to the status bar.
- `application-settings`: Remove the title bar mode selector and restart notice from General settings while loading legacy saved settings cleanly.
- `traffic-capture`: Relocate proxy quick settings and the split proxy control from a capture-only toolbar to the global main title bar, move proxy status/copy to the status bar, and move Clear Traffic to the live capture filter bar beside the search input.
- `keyboard-shortcuts`: Scope `Toggle Proxy`, `Toggle Recording`, and `Toggle System Proxy` handlers to the main window across all workbench sections instead of only capture-backed sections.
- `interaction-conventions`: Update the Clear Traffic icon-button tooltip scenario to reflect its placement in the live capture filter bar.

## Impact

- **Affected Owners**:
  - `internal/app`: Remove frame-mode branching when creating main, Settings, and Software Update windows; wire proxy control host callbacks (e.g., `ListLocalIPs`) to the shell.
  - `internal/desktop/widgets`: Extend `WindowFrame` (or add a composable slot/titleless mode) so the main window supports icon-only branding and right-aligned custom content while secondary windows keep centered/left titles; remove the `Custom: false` no-op branch.
  - `internal/desktop/shell`: Host the global proxy control strip in the title bar, host the host-filter dialog overlay and proxy shortcuts at shell scope, and add the bottom-left proxy status icon + clipboard copy in `statusbar.go`.
  - `internal/desktop/capture`: Remove `buildToolbar` from `Workspace.Content`; extract/relocate proxy toolbar controls to a shared/shell owner; add optional trailing action support to `BuildFilterBar` for Clear Traffic on live capture only.
  - `internal/desktop/settings` & `internal/desktop/store` & `internal/services/setting_service`: Remove the General settings title bar mode selector, restart alert, and active frame-mode tracking; normalize/ignore legacy `frameMode` JSON on load.
  - `locales/` & `docs/user-guide.md`: Remove obsolete `settingsWindowFrameMode*` keys, add any needed status bar proxy tooltip copy in both `en.json` and `zh-Hans.json`, regenerate `catalog_gen.go`, and update user guide descriptions.
- **Platform Behavior**:
  - **Windows / Linux**: Custom title bar renders app icon only on the left (44 px), flexible drag region, right-aligned proxy controls, vertical divider, and Minimize/Maximize/Close buttons.
  - **macOS**: Custom title bar preserves native traffic lights (`c.TitleBar().Left`), flexible drag region, and right-aligned proxy controls with no duplicate window controls.
- **Persistence & Protocols**: No SQLite schema migration or wire/HBIN/HAR/Python protocol changes; legacy `windowConfig.frameMode` JSON values in SQLite remain readable and harmless.
- **Unaffected Areas**: Proxy forwarding/MITM engine, HBIN/HAR import/export, API Collections, Rewrite Rules logic, Python plugin workers, process attribution, updater mechanics, and `_website/`.
