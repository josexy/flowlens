# Tasks

## 1. Localization and Copy

- [x] 1.1 Add matching English and Simplified Chinese keys to `locales/en.json` and `locales/zh-Hans.json` for Rewrite Rules and Breakpoints toolbar labels, concise status tooltips (loading/unavailable, master off/on with enabled/total counts), and context menu items (`Enable` / `Open`), and run `task i18n:generate`; verify generated accessors compile with `go test ./locales`.

## 2. Eager Rule Store Initialization and Quit Cleanup

- [x] 2.1 Update `internal/app/app.go` (`openMainWindow`) to call `data.Rewrite.Initialize()` and `data.Breakpoint.Initialize()` on startup and add `data.Rewrite.Cleanup()` alongside `data.Breakpoint.Cleanup()` in `mygo.App.OnQuit`; verify with `go test ./internal/app ./internal/desktop/store` including checking that eager initialization does not trigger `ruleQuitGuard` when no edits have been made.

## 3. Capture Toolbar Quick Controls and Context Menus

- [x] 3.1 Add `rewriteMenu` and `breakpointMenu` (`nui.MenuState`) to `toolbarState` and implement the shared generic rule toolbar control in `internal/desktop/capture/toolbar.go` (`lucide.Repeat2` and `lucide.CirclePause` quick buttons guarded for nil stores, left-click master toggle using `DisableAndExecuteAll` for Breakpoints when `BreakpointQueue` has waiting exchanges, optimistic pending state, error toast feedback, and bounded scrollable `widgets.ContextMenu` with stay-open checkboxes, unavailable-rule disabling, draft exclusion, master-off editing, empty state, and `Open` navigation via `Workbench.ShowSection`); verify with `task vet:ui`.
- [x] 3.2 Add unit and UI integration tests in `internal/desktop/capture/toolbar_test.go` covering Rewrite and Breakpoint left-click toggles, atomic Breakpoint `DisableAndExecuteAll` when waiting exchanges exist vs. `SetEnabled(false)` when idle, right-click and keyboard (`Menu` / `Shift+F10`) context menus, multi-rule stay-open toggling across async writes, toggling while master switch is off, unavailable rules disabled and unsaved drafts excluded, empty-ruleset menu opening, section navigation, persistence failure rollback/toast, and light/dark theme + narrow-width render snapshots; verify with `go test ./internal/desktop/capture -count=1`.
- [x] 3.3 Update `docs/user-guide.md` under Rewrite Rules and Breakpoints to document the capture toolbar quick toggle icons, atomic disable-and-release behavior for waiting breakpoints, and right-click rule selection menus; verify links and wording match implemented behavior.

## 4. Integration Verification and Spec Validation

- [x] 4.1 Run affected Go test suites per `AGENTS.md`: `go test ./internal/desktop/capture ./internal/desktop/rewrite ./internal/desktop/breakpoint ./internal/desktop/store ./internal/app -count=1` and `task vet:ui`; verify all pass without regressions.
- [x] 4.2 Run render inspection for the updated toolbar in light and dark themes (`FLOWLENS_RENDER_DIR` with `go test ./internal/desktop/capture -run TestRender -count=1` or targeted toolbar render test) and visually inspect or verify pixel/layout stability across standard and narrow widths; record runtime acceptance results (or note any display/platform limitations if manual desktop interaction could not be executed).
- [x] 4.3 Run `openspec validate toolbar-rule-quick-toggles --strict --no-interactive` and perform a final comparison of implementation, delta specs, and acceptance evidence.

## Workflow follow-up

Verification on Windows, 2026-12-05 (`CGO_ENABLED=0`):

- `task i18n:generate`, `go test ./locales`, and `task vet:ui` passed.
- `go test ./internal/app ./internal/desktop/store` and `go test ./internal/desktop/capture -count=1` passed.
- `go test ./internal/desktop/capture ./internal/desktop/rewrite ./internal/desktop/breakpoint ./internal/desktop/store ./internal/app -count=1` passed for all five packages.
- Follow-up polish: menus use **Enable** / **启用**, stay 150 DIP wide (avoiding horizontal width jumps when toggling checkmarks), and preserve item opacity and focus while ignoring conflicting clicks during writes. Removed redundant `internal/app/rule_quit_guard_test.go` (covered by existing `lifecycle_test.go` and `store/rewrite_test.go`) and consolidated `toolbar_test.go` into 3 focused tests.
- `$env:FLOWLENS_RENDER_DIR=Join-Path $env:TEMP 'flowlens-toolbar-rule-polish-task_90c64b62a8e8'; go test ./internal/desktop/capture -run TestRenderToolbarRules -count=1` passed (0.606s package time) and wrote two visually inspected PNGs outside the repository: light zh-Hans at 900 DIP and dark en at 1400 DIP. Both show single-line ellipsis with the checkmark visible.
- Follow-up `go test ./locales ./internal/desktop/capture ./internal/app -count=1` passed in 45.10s wall time (capture 43.391s); `task i18n:generate` and `task vet:ui` passed again. The focused rule-toolbar tests take 1.531s; full capture-suite improvement over the reported 46–50s is modest.
- `openspec validate toolbar-rule-quick-toggles --strict --no-interactive` and `git diff --check` passed.
- Acceptance used headless MyGo Tester with real SQLite rule services and breakpoint broker; native desktop interaction and other operating systems were not exercised.
- Coordinator review updated `docs/user-guide.md`, `docs/technical/http-rewrite-rules.md:88`, and `locales/{en,zh-Hans}.json` (key ordering, concise tooltips, `Enable`/`Open` menu labels, and regenerated `locales/catalog_gen.go`), then re-ran verification.

- Archive the change with `openspec-archive-change` after implementation, review, and strict validation pass.
