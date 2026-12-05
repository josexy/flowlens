# Proposal

## Why

During live proxy debugging, users frequently need to enable or disable rewrite rules and breakpoints—or toggle individual rules—without navigating away from the active Capture, Category, or API Collection workspace. Adding quick toggle controls for Rewrite Rules and Breakpoints directly to the capture toolbar removes repeated sidebar switching while preserving existing rule-management and breakpoint-drain contracts.

## What Changes

- Add Rewrite Rules (`Repeat2`) and Breakpoints (`CirclePause`) icon buttons to the capture toolbar's quick-settings bar.
- Left-click on either icon toggles that feature's master switch directly through the existing rule stores:
  - Rewrite Rules toggles `Data.Rewrite.SetEnabled(!enabled)`.
  - Breakpoints turns on with `Data.Breakpoint.SetEnabled(true)`, and when turning off while paused exchanges are waiting in `Data.BreakpointQueue`, invokes `Data.Breakpoint.DisableAndExecuteAll` so waiting exchanges are released atomically instead of left stalled.
- Right-click (and keyboard `Menu` / `Shift+F10`) on either icon opens a context menu displaying:
  - Master switch toggle item (`Enable` / `启用`; turning Breakpoints off while exchanges are waiting executes all waiting exchanges atomically).
  - All saved rules in execution order as stay-open checkbox items (`Close: false`) so multiple rules can be toggled in one visit. Users can still check or uncheck individual rules while the master switch is off; unavailable rules remain visible and disabled; unsaved drafts are excluded.
  - An **Open** navigation item to switch to the corresponding Rewrite Rules or Breakpoints section, and an explicit disabled empty-state item when no saved rules exist so the context menu still opens cleanly.
- Visually distinguish active vs. inactive toolbar states and report master state and enabled/total saved rule counts concisely in localized tooltips.
- Eagerly initialize `Data.Rewrite` and `Data.Breakpoint` when the main window opens (and clean up both on quit) so toolbar state and rule lists are immediately available without visiting their sidebar sections first. Backend services already load and compile both rulesets at startup, so eager store initialization adds no additional SQLite reads or rule compilation.
- Add matching English and Simplified Chinese copy in `locales/{en,zh-Hans}.json`, regenerate `locales/` accessors, and update `docs/user-guide.md`.

### Non-Goals

- Python plugin quick toggles are out of scope for this change (Python hooks apply only to the HTTP Request Editor and rely on external CPython runtime configuration).
- Creating, editing, deleting, or reordering rules remains in the Rewrite Rules and Breakpoints sidebar sections.

## Capabilities

### New Capabilities

_(None)_

### Modified Capabilities

- `traffic-capture`: Add quick Rewrite Rules and Breakpoints master-toggle buttons and per-rule selection context menus to the capture toolbar, including atomic breakpoint disable-and-execute behavior when exchanges are waiting.

## Impact

- **UI & Wiring**: `internal/desktop/capture` (`toolbar.go`, `workspace.go`, tests), `internal/app/app.go` (eager store initialization, quit cleanup, and sidebar section navigation callbacks).
- **Stores & Services**: Reuses existing `store.RewriteStore`, `store.BreakpointStore`, `store.BreakpointQueueStore`, `rewrite_service`, and `breakpoint_service` without backend, persistence, or protocol changes.
- **Localization & Docs**: `locales/en.json`, `locales/zh-Hans.json`, generated `locales/` files, and `docs/user-guide.md`.
- **Completion Criteria**: Toolbar quick toggles and menus pass Go unit/UI tests across light/dark themes and both locales, `task vet:ui` passes, existing rule quit-guard and capture toolbar stability tests remain green, and `openspec validate toolbar-rule-quick-toggles --strict --no-interactive` passes.
