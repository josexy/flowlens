# Design

## Context

See `proposal.md` for motivation and scope. Relevant existing structure:

- The capture toolbar lives in `internal/desktop/capture/toolbar.go` (`Workspace.buildToolbar` -> `quickSettings`) and renders above every tab in the Capture, Category, and API Collection surfaces (`internal/desktop/capture/workspace.go`).
- Rewrite and Breakpoint rules share `store.RuleStore[R, P]` (`internal/desktop/store/rules.go`), backed by `ruleset.Set` (`internal/pkg/ruleset/ruleset.go`). Both backend services already call `ruleset.Set.Start()` during application startup (`internal/app/app.go`), loading and compiling rules in the background before any UI view opens.
- Currently, `Data.Rewrite.Initialize()` and `Data.Breakpoint.Initialize()` are called lazily when the user first visits their respective sidebar sections (`internal/desktop/ruleview/view.go`), and `internal/app/app.go` calls `data.Breakpoint.Cleanup()` on quit without a matching `data.Rewrite.Cleanup()`.
- Breakpoint waiting exchanges are tracked in `Data.BreakpointQueue` (`internal/desktop/store/breakpoint_queue.go`), which is already eagerly initialized at window startup. `Data.Breakpoint.DisableAndExecuteAll` atomically persists `Enabled = false` and releases all waiting exchanges unchanged.
- `nui.Button` uses `ui.ButtonBase` + `OnClick` (it does not register a custom `HandleInput`), while `nui.ContextMenu` registers `HandleInput` that consumes only right-click (`InputPointerDown` with `Button == 1`) plus `Menu` / `Shift+F10` shortcuts, leaving left-click, hover, focus, and tooltips intact. However, `nui.ContextMenu` immediately closes an open menu whenever `anchor.IsDisabled()` or `MenuOptions.Disabled` is true.

## Goals / Non-Goals

**Goals:**
- Provide fast, low-clutter master toggle and per-rule toggle controls for Rewrite Rules and Breakpoints in the capture toolbar using existing stores and services.
- Keep context menus open across multiple rule toggles without premature dismissal during asynchronous writes.
- Keep toolbar state, sidebar rule views, and the Breakpoints Executor queue synchronized from startup through shutdown.
- Preserve existing light/dark theme styling, keyboard accessibility, focus behavior, localized copy (`en` / `zh-Hans`), and rule quit-guard behavior.

**Non-Goals:**
- Adding Python plugin quick toggles or changing `SettingsStore` / `python_plugin_service`.
- Adding new SQLite columns, backend RPCs, or rule-editing/reordering workflows inside the toolbar menu.
- Introducing new global or in-app keyboard shortcuts for toggling rules (existing section-switch shortcuts remain unchanged).

## Decisions

### 1. Ownership and Data Flow
- **`internal/desktop/capture` (`toolbar.go`, `workspace.go`)**: Owns the toolbar quick buttons, context menu states (`rewriteMenu`, `breakpointMenu` in `toolbarState`), tooltip formatting, click/menu handlers, and error toasts via `w.Notifier.Error`.
- **`internal/app/app.go`**: Owns eager initialization of `data.Rewrite.Initialize()` and `data.Breakpoint.Initialize()` in `openMainWindow` (alongside `data.BreakpointQueue.Initialize()` and `data.Proxy.Initialize`), plus calling `data.Rewrite.Cleanup()` alongside `data.Breakpoint.Cleanup()` in `mygo.App.OnQuit`.
- **Section navigation**: Reuses `w.Data.Workbench.ShowSection(store.WorkspaceRewriteRules)` / `ShowSection(store.WorkspaceBreakpoints)` directly from `Workspace`, avoiding unnecessary new `capture.Host` callbacks.
- **Nil-store guard**: Render each quick button only when its store (`w.Data.Rewrite` / `w.Data.Breakpoint`) is non-nil, preserving compatibility with existing `capture` unit tests that build partial store fixtures.

*Alternative considered*: Keeping lazy initialization in `ruleview` and initializing only on first toolbar hover/click. Rejected because the toolbar icons must immediately show whether rules are active when FlowLens opens. Because backend `ruleset.Set` already loads at startup, eager `RuleStore.Initialize()` only subscribes to `Topic[ruleset.Changed]` and copies the in-memory `State` slice asynchronously via `runtime.Run`, using existing revision/generation stale-result guards.

### 2. Shared Generic Rule Toolbar Control
Factor a small generic helper in `internal/desktop/capture/toolbar.go` parameterized by `[R any, P ruleset.Ptr[R]]` over `*store.RuleStore[R, P]` to avoid duplicating toggle logic, enabled-count calculation, menu construction, and revision tracking between Rewrite Rules and Breakpoints.

Configuration fields for each kind:
- Element keys (`"rewrite-rules"`, `"breakpoints"`), icons (`lucide.Repeat2`, `lucide.CirclePause`), and target `store.WorkspaceSection`.
- Optional waiting-count provider and custom disable handler for Breakpoints: when turning Breakpoints off while `w.Data.BreakpointQueue != nil && len(w.Data.BreakpointQueue.Items) > 0`, invoke `w.Data.Breakpoint.DisableAndExecuteAll` instead of `SetEnabled(false)`.
- Localized copy callbacks (accessible label, master on/off tooltips with `enabled/total` counts, menu labels, empty state, and open-section action).

### 3. Visual Layout, Theme Parity, and Concise Status Feedback
- Place the Rewrite Rules (`lucide.Repeat2`) and Breakpoints (`lucide.CirclePause`) buttons directly after `host-filter` inside `quickSettings` without an extra divider, using the same `quick: true` compact square button styling (`quickButtonPadding`, `nui.Ghost`, `nui.SM`).
- Active color follows existing `toolbarButton` conventions (`nui.Primary` when master switch is enabled, `nui.Neutral` when disabled), ensuring contrast in both light and dark themes.
- Tooltip stays concise and matches existing toolbar tooltips:
  - Loading/unavailable: `{kind}: loading…` / `{kind}: unavailable`.
  - Master off/on: `{kind}: off ({enabled}/{total})` / `{kind}: on ({enabled}/{total})` (`{kind}：已关闭（{enabled}/{total}）` / `{kind}：已开启（{enabled}/{total}）`).
- Left-click uses optimistic pending display (`rules.Pending.Enabled` when `Pending.Kind == RuleMutationEnabled`) matching `ruleview`, and surfaces `rules.Error` via `w.Notifier.Error` if a toolbar-initiated mutation returns `ok == false`.

### 4. Keeping the Context Menu Open During Asynchronous Writes
`nui.ContextMenu` closes immediately whenever `anchor.IsDisabled()` or `MenuOptions.Disabled` evaluates to `true`. If toggling a checkbox inside the menu caused the anchor button to become disabled while `rules.Busy()` is true, `Close: nui.Set(false)` would be defeated and the menu would close after every single click.

Therefore:
- Keep the toolbar button anchor enabled while `rules.Busy()` is true (mirroring `booleanButton`, which checks `w.toolbar.applying` inside `OnClick` rather than setting `Disabled: true`). Ignore left-clicks while `!rules.Ready() || rules.Busy()`.
- Inside the open context menu, keep toggle items enabled during writes so opacity and focus stay stable; their callbacks ignore clicks while `rules.Busy()`. Disable items only when `!rules.Ready()` or the rule is unavailable, and show optimistic `Checked` state for the currently mutating item (`rules.Pending`). Pass a compact revision tuple to `widgets.ContextMenu`:
  - Store identity, `rules.Ready()`, `rules.State.Revision`, `rules.State.Enabled`, and pending kind/id/enabled.
- Because `widgets.ContextMenu` wraps `OnCheckedChange`/`OnSelect` to invalidate its cached menu submission and rebuilds on revision changes, the menu stays open and updates cleanly when the async write finishes or rolls back on error.

*Alternative considered*: Building a custom `nui.Popover` with custom checkbox rows instead of `widgets.ContextMenu`. Rejected because the user specifically requested right-click menu behavior, `nui.MenuItem` already supports stay-open checkboxes (`Close: nui.Set(false)`), keyboard navigation, and bounded scrolling natively, and `widgets.ContextMenu` keeps behavior uniform with the rest of FlowLens.

### 5. Context Menu Structure and Edge Cases
Items are built strictly from `rules.State.Rules` (saved rules in execution order; unsaved drafts in `rules.Rows()` with `row.Saved == nil` are omitted) with no item icons, staying consistent with `interaction-conventions`'s `Menu item icons` requirement:

1. **Master control**:
   - A stay-open checkbox labeled **Enable** / **启用** (`Close: nui.Set(false)`) toggling the master switch. Its unchecked state directly indicates when the master switch is off without an extra disabled banner row. For Breakpoints when turning off with waiting exchanges > 0, it runs `DisableAndExecuteAll`.
2. **Separator**.
3. **Saved rules list** (fixed menu width 150 DIP so toggling checkmarks never shifts menu width, `MaxHeight`: `min(windowHeight-24, 360)`):
   - If `len(rules.State.Rules) == 0`: one disabled empty-state item (`No rewrite rules` / `No breakpoint rules`) so `widgets.ContextMenu` never suppresses menu open on an empty list.
   - Otherwise, one stay-open checkbox item per saved rule:
     - Label: saved rule name (falling back to URL pattern if blank), truncated on one line with the checkmark kept visible.
     - Disabled when `rule.UnavailableReason != ""` or `!rules.Ready()`.
     - `OnCheckedChange` calls `rules.SetRuleEnabled(id, checked, ...)` and reports failure via `w.Notifier.Error`.
4. **Separator** + **Open** item (`Open` / `打开`), closing the menu and calling `w.Data.Workbench.ShowSection(...)`.

### 6. Quit-Guard and Startup Lifecycle Safety
`RuleStore.applySnapshot` calls `reconcileSelection()`, which creates a clean draft (`Baseline == saved`, so `dirty(draft) == false`) for the first saved rule when initialized. `ruleQuitGuard` checks `view.Dirty()` (`HasDirtyDrafts()`), which remains `false` unless the user actually edits a rule in the sidebar. Existing `internal/app` quit-guard tests plus a targeted test verifying clean eager initialization will confirm no spurious quit prompt can appear.

## Risks / Trade-offs

- **[Risk] Toolbar horizontal crowding in narrow windows** → Mitigation: Only 2 compact square icon buttons (~56 DIP total) are added (Python plugins deferred), and the left status text already has `Grow(1).Basis(0).MinWidth(0)` with single-line clipping. Render tests at standard and narrow window widths in both locales will verify layout stability.
- **[Risk] Rapid consecutive clicks inside the context menu while a SQLite write is in flight** → Mitigation: Callback guards ignore conflicting clicks while `Busy()`; optimistic checkmarks show the pending change without dimming items or moving focus.
- **[Risk] Right-click discoverability on icon buttons** → Mitigation: Documented in the user guide and accessible via keyboard `Menu` / `Shift+F10` when focused while keeping tooltips compact like neighboring proxy settings.
- **[Risk] Anchor button interaction conflict between `nui.Button` (`OnClick`), `nui.Tooltip`, and `widgets.ContextMenu`** → Mitigation: Verified in `nuxt-ui-go` that `nui.ContextMenu` only consumes right-click (`Button == 1`) and `Menu`/`Shift+F10`; dedicated UI integration tests in `internal/desktop/capture` will exercise left-click, right-click, keyboard context-menu open, tooltip presence, and multi-toggle persistence.
