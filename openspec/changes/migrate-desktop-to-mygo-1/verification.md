# Migration verification

Evidence is organized by the groups in [tasks](tasks.md) and the [requirements matrix](migration-requirements.md). Unless stated otherwise the host is Windows amd64, Intel Core i9-14900HX, Go 1.27.4, CGO_ENABLED=0 and no Go workspace. Native runtime acceptance remains independent of headless checks.

## 1. Baseline and pins (M07–M09, M18)

- `git status --short`, `git diff -- go.mod go.sum`, `go version`, `go env GOOS GOARCH GOWORK CGO_ENABLED` and `task --list` confirmed the two target pins and four new checksums were already in the worktree. The MyGo skill additions and deletions are outside this change. The Taskfile provides run and package. The separate build entry described in build-and-release is absent.
- An isolated `git archive 7f3b852` resolved MyGo v0.11.1 and Nuxt UI Go v0.3.1-0.20261207114019-6d4e5efc5aa2. `go test -mod=readonly -run '^$' ./...` passed across 57 packages. With FLOWLENS_RENDER_DIR set, `go test -count=1 ./internal/app ./internal/desktop/...` passed across 27 packages including four with no test files. The 467 PNGs include the light and dark capture alias, DNS and editor fixtures. Local logs and images are under the ignored `bin/.mygo1-audit/` directory (base-*.txt and base-renders).
- All three benchmark commands in 5.5 and 7.8 passed unchanged in that archive. [Baseline medians](baseline.csv) records 71 workloads, 20 iterations per run, three runs, medians per metric. Empty cells mean the fixture did not report that metric. The 500 MiB Hex frame took 2,875,590 ns, 450,681 bytes and 4,020 allocations per operation.
- A separate test overlay drove a descending Host sort and Shift selection through the existing live and history fixtures. Instrumented `TestProxyHARSelectionKeepsUnselectedConnectionOwner` and `TestHistoryHARSelectionKeepsUnselectedConnectionOwner` identified emitted records by distinct URLs and timing ownership respectively. All assertions passed. The table supplied display order. The selected writers preserved that order, diverging from the ID order in [traffic history](../../specs/traffic-history/spec.md). Keep the existing behavior for this migration.

| Source | Display order | Requested IDs | Emitted IDs | Whole source (nil) |
| --- | --- | --- | --- | --- |
| Live | 2, 1 | 2, 1 | 2, 1 | 2, 1 |
| History | 9002, 9001 | 9002, 9001 | 9002, 9001 | 9001, 9002 |

- `go list -m github.com/egoist/mygo github.com/josexy/nuxt-ui-go` resolved v1.0.0-beta.11 and v0.3.1-0.20261212045450-29eb3d75e745 from the published modules. `go mod tidy -diff` identified only four obsolete checksums. After `go mod tidy`, the diff was empty and `go mod verify` passed.
- In a separate target copy the same compile-only check failed in 25 packages including dependents. Early blockers include removed color constructors, role types, pointer coordinates, keyboard and accessibility calls. `go tool mygo skills get maintenance`, `ui/doc.go` and the two pinned migration guides informed the guidance update. `go tool mygo migrate-ui .` and the isolated `-write` run identified 131 of 171 files with 1,045 manual review notes. Only the applicable color, editor and text-size conversions enter this phase. Use the isolated output as a reference during each owning phase.
- The 40 untouched direct consumers in the inventory are assigned by directory below. A phase includes the listed directories' untouched tests and helper files.

| Phase | Untouched consumers |
| --- | --- |
| 2 | internal/rendertest, locale, theme |
| 3 | shortcuts, store |
| 4 | widgets |
| 5 | inspect, startupfailure |
| 6 | editor, pythonapi |
| 7 | capture |
| 8 | breakpointwindow, collection, plugins, rewrite |
| 9 | memstats, settings, update |
| 10 | app (all five root attachments) |

## 2. Retained test harness, theme and locale (M03–M05)

- `go test -count=1 ./internal/desktop/internal/... ./internal/desktop/theme ./locales ./internal/desktop/locale` passed. `TestReturningMenuAnchor` exercises actual Tab traversal, removal during an open menu, remount, one label-driven action and serialized parallel testers. The shared tester checks untracked reads, static effects and owned writes on cleanup.
- `TestWindowBordersRemainVisibleAcrossThemeChanges` sampled borders and status badge tint in both modes across nine neutral palettes. `TestCustomTextMatchesControlsAcrossSizesAndDPI` confirmed matching control and custom text. Capturing the window context at mount is important because a style binding can rerun outside a window handler.
- `TestWindowTextScaleKeepsControlsAndGeometryTogether` exercised scale and DPI changes including 100%, 150%, 200%, return to 100%, reopening and high contrast. The 14-unit baseline reached 21 at 150%. `TestWindowAnimationPreference` exercised modal changes, native movement and rollback. `TestEditorSurvivesPreviewAndRollback` retained the focused field, text, selection and undo across preview and automatic changes. These are tester results. Monitor moves and real IME remain in phase 12.
- Two `task i18n:generate` runs produced the same SHA-256. All 1,273 messages use generated i18n.Say accessors. `task i18n:check` passed. `TestMessagesAndComponentsSwitchAtRuntime` checked the Chinese → English → Chinese round trip, component and composed labels, a single mount, the original field and its selection and undo. `go tool mygo vet ./internal/desktop/theme` reported no diagnostics. The complete UI check requires the remaining consumers.

## 3. Main-thread publication and commands (M01–M03, M06, M13, M16)

- The grouped `go test -count=1 ./internal/desktop/runtime/... ./internal/serviceruntime/... ./internal/services/proxy_service ./internal/desktop/store ./internal/services/setting_service ./internal/services/shortcut_service ./internal/desktop/shortcuts` run passed. Targeted MyGo vet of store and shortcuts produced no diagnostics. After simplifying the workbench and queue publication helpers, both packages built successfully. Wiring in app, capture and shell requires their respective migration checks.
- `TestPostDuringMainHandoffStaysBehindBacklog`, `TestReplacingWindowBeforeQueuedJobCompletes`, the existing superseded job, shutdown and coalescer cases cover handoff, canceled work and replacement. `TestMountedStoreBindingsSeeReconciledState` and `TestSettingsPublishPreviewRollbackAndShortcutsToIdleWindow` exercised subscriptions, single publication after queue selection, rejected revisions, appearance and shutdown without remount. `TestReinitializedSubscriptionsRejectQueuedResults` checked obsolete updater and proxy callbacks.
- `TestReplacingLiveSourceReleasesQueuedClaim` replaced the live subscription with a pending batch and verified progress before draining the stale callback, one subscriber and safe shutdown. The ten-second stall, ordered dispatch, byte and count limits, drop recovery, lifecycle events and operation-scoped streams also passed. Application quit now registers the disposer. Verify the assembled shutdown path again in 10.3.
- `TestSavedBindingsAndScopesFollowTheMountedWindow`, `TestEditableKeepsUnclaimedNavigationAndTyping`, `TestRecordingCapturesOnePressAndRestoresDispatch` and existing modal, conflict, priority, global registration failure and rollback tests passed. The dispatcher routes bubbling keys in the mounted content and only installs eligible window shortcuts while focus is outside it. Settings control integration and a live cross-window rebind remain in 9.2 and 10.2.

## 4. Shared controls and editor ownership (M01, M04–M08, M10, M12)

- The grouped `go test -count=1 ./internal/pkg/process_attribution ./internal/services/proxy_service ./internal/services/history_service ./internal/services/setting_service ./internal/desktop/widgets ./internal/desktop/shortcuts ./internal/desktop/store` run passed. Targeted MyGo vet passed for widgets. golangci-lint reported zero issues for widgets, shortcuts, store, runtime, test helpers, theme and locale.
- `TestWindowFrameTracksChromeAndControlBounds`, the progress, choices, tabs and grid tests exercised platform chrome, font bounds, disabled controls, localized choices, silent replacement, focus, single-click selection, duplicate fields, IME, removal and stale input. `TestEditableGridBuildsOnlyVisibleRows` also checked bounded construction and idle reuse. Checked 20 generated widget renders, sampling English/light and Chinese/dark title bars at 1.5× plus editable/dark and read-only/light grid editors. Titles, controls, input selection and scroll clipping were visible.
- `TestDraftInputsFollowUndoAndSilentReplacement`, `TestCodeViewFollowsUndoRedoAndAppearanceWithoutReloadingText`, `TestCodeViewCompletionAndStream` and the grid tests verified current committed text and silent application updates. Editor changes follow the document version. A silent assignment preserves a matching buffer. Native IME behavior is a separate phase 12 check.
- The menu, detail, confirmation, notification, scroll and drag tests covered keyboard and pointer paths, nested focus, invalid targets, lifetime, duration and busy interlocks. `TestTableBindsKeysAndVisibleCellDataIndependently`, `TestTableHiddenColumnsPreserveLayoutAndIdentity` and `TestActionTableRepeatedActivationAndKeyboard` exercised key identity, reactive cells, layout and repeated activation. `TestProcessIconDropsRetiredLoadsAndUpdatesMountedCells` and the cache tests exercised retirement, late completion and recovery. A missing icon now retries with a timer while its cell is mounted.
