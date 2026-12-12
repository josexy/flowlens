# FlowLens desktop migration requirements

**Planning baseline** · 2026-12-12 · FlowLens `7f3b852` (2.0.4) · No implementation work is completed by this document.

Use this document to review scope before implementation and to connect each requirement to evidence during the port. The [proposal](proposal.md) identifies the intended changes, [design](design.md) describes ownership and alternatives, and [tasks](tasks.md) orders the work. Links to a delta describe the proposed change. Existing capability specifications continue to govern behavior outside those deltas.

## Target and compatibility policy

| Item | Starting point | Target |
| --- | --- | --- |
| MyGo | `v0.11.1` | [v1.0.0-beta.11](https://github.com/egoist/mygo/blob/v1.0.0-beta.11/docs/ui/migration.md), commit `391364077e27fa38b3fc1030569aca603e18cd5c` |
| Nuxt UI Go | `6d4e5efc5aa2` | [29eb3d75e745](https://github.com/josexy/nuxt-ui-go/blob/29eb3d75e745109b6c60d7b657038356a0a68270/docs/migration.md), module `v0.3.1-0.20261212045450-29eb3d75e745` |
| Production builds | Go 1.27.4, project CLI, cgo disabled | Keep the published modules, native window content and release targets. No sibling checkout or local module replacement |
| Linux runtime | GTK 3 | GTK 4.14 or later, no WebKitGTK requirement. Unchanged package names and platform coverage |
| Windows and macOS | Existing architectures, Windows text-size preference, macOS 13.0 | Keep native integration and minimum version. Verify at runtime |

The working tree already contained the new module pins and a MyGo skill change during the investigation. Preserve those changes. The later Nuxt commit `f3876cc` changed only skill guidance. Do not float the dependency to a branch head.

**Allowed differences.** Native tooltip placement and delay, toast decoration, menu movement, focus colors, control padding and animation timing may vary within the specified layout, accessibility, motion and meaning constraints. Preserve explicit sizes, icons, timeouts, action placement rules and shortcut hints where specified.

**Regressions.** Lost drafts, misrouted actions, duplicate sends, hidden controls receiving commands, inaccessible actions, stale data after a successful operation, silent expansion of export scope, byte changes, leaked subscriptions or persistent full-list work per patch fail acceptance. A screenshot or a successful compile alone cannot clear these failures.

## Requirements and ownership

Task numbers refer to groups in [tasks.md](tasks.md). Paths in the ownership column are under `internal/desktop` unless stated otherwise. Each row gives an observable way to test the contract.

### Windows and shared interaction

| ID and contract | Owner and task groups | Required evidence |
| --- | --- | --- |
| M01 · [Desktop shell](../../specs/desktop-shell/spec.md) · [delta](specs/desktop-shell/spec.md) | `shell`, `startupfailure`, `internal/app` · 5, 10, 12 | Open main, Settings, Update, Executor and startup recovery. Test retry, second launch, tray hide/restore, titles and geometry. Keep workbench sidebar independent of tab changes. Show fresh counts without extra input. Cancel each quit guard and complete one normal shutdown |
| M02 · [Event delivery](../../specs/service-event-delivery/spec.md) | `runtime`, `store/event_router.go` · 3, 6, 7, 10 | Exercise a stalled UI with one claimed live batch, 512 pending events or 4 MiB, ordered updates, drop reporting and snapshot recovery. Preserve reset/end handling. Cancel a load, close its window, deliver late results and stop with a batch pending. Subscribers return promptly |
| M03 · [Appearance](../../specs/appearance/spec.md) · [delta](specs/appearance/spec.md) | `theme`, `store/settings.go`, `widgets/titlebar.go` · 2, 9, 12 | Preview and discard palettes, fonts, animation changes and high contrast in multiple windows. Follow the system theme. Exercise 100/150/200% text size, DPI moves, legible borders, editors and badges. Verify one scale factor and stable focus/undo |
| M04 · [Localization](../../specs/localization/spec.md) · [delta](specs/localization/spec.md) | `locale`, `locales/` at repository root, tray and window owners · 2, 5, 9, 10 | Switch Chinese → English → Chinese with unsaved text, selected items and status counts. Verify composed captions, control labels, dynamic choices, menu hints, tray, help, known errors and unknown error details. Restart confirms persistence |
| M05 · [Shared interaction](../../specs/interaction-conventions/spec.md) · [delta](specs/interaction-conventions/spec.md) | `widgets` and callers · 4–10 | Tab to actions, edit repeated rows, undo, redo, cancel IME composition and dismiss nested menus. Remove a popup anchor. Test wheel routing and edge drag. Verify top-center notifications without a bar for 1.8/3/4 seconds by severity and 5/8 seconds for HAR import, including partial failure |
| M06 · [Shortcut scopes](../../specs/keyboard-shortcuts/spec.md) · [delta](specs/keyboard-shortcuts/spec.md) | `shortcuts`, Settings, `internal/app` · 3, 9, 10 | Edit, rebind, clear and record keys. Check primary modifier by platform, conflict cancellation, global-registration failure, clear versus default, modal and text focus, hidden pages and a reopened window. Verify that Send and Save target the current document once. Executor has no application shortcuts |

### Traffic and editing

| ID and contract | Owner and task groups | Required evidence |
| --- | --- | --- |
| M07 · [Live capture](../../specs/traffic-capture/spec.md) · [delta](specs/traffic-capture/spec.md) | `capture`, `store/traffic.go` and `widgets/table.go` · 4, 7 | Exercise retention at 5,000 visible entries, in-progress records, holding away from the newest edge and resuming. Preserve total counts, full-value filters and sorting, unknown values last, high IDs, Ctrl/Cmd/Shift/drag selection, highlights and column settings. Clear icons and reject stale reads. No bulk action follows recycled positions |
| M08 · [History and exports](../../specs/traffic-history/spec.md) | `capture`, `store/history.go` and `store/filter.go` · 7 | Open 100,000 summary rows, keep all reachable, switch to a same-ID session and fail a duplicate-ID load. Exercise hide/reopen Categories, rename, deletion, HAR import and redacted/unredacted export. Preserve alias hints, original scope, source generation, atomic writes and missing/skipped counts. Compare ordering to the recorded baseline and flag the known discrepancy in the design |
| M09 · [Inspection](../../specs/traffic-inspection/spec.md) · [delta](specs/traffic-inspection/spec.md) | `inspect` and `logic/hexdump.go` · 5, 7 | Verify ordered headers, trailers, TLS and exact bytes. Distinguish zero bytes from unavailable. Exercise the 180 ms history deadline, 512 KiB formatting boundary, 10,000 form rows and 8 KiB inline text limit, large multipart files, images, SSE, WebSocket and 500 MiB Hex. Close hidden viewers, reject stale results and verify release |
| M10 · [Request workspace](../../specs/request-workspace/spec.md) | `editor`, `store/workspace.go`, `widgets/code_view.go` · 4, 6 | Keep Capture first. Reorder, reveal, edit, switch and close tabs. Verify request URL and query changes both ways, duplicate headers, cookies, file choices, script switches, save/send after undo and owned response buffers. Stop and resend while old chunks arrive. Preserve independent WebSocket sessions and console execution IDs |
| M11 · [API Collections](../../specs/api-collections/spec.md) | `collection`, `store/collection.go` · 8 | Exercise collapsed branches, dragging directly from request and folder rows, edge scrolling, invalid descendants, root moves, stale drops, inline creation, rename and save dialogs. Reopen HTTP and WebSocket requests with protocol, proxy, TLS fingerprint, header order, script defaults and managed files intact |
| M12 · [Rewrite rules](../../specs/rewrite-rules/spec.md) | `rewrite`, `ruleview` and `store/rules.go` · 8, 10 | Change selection mid-edit and mid-save, reorder, invalidate previews, retry a failed delete and resolve a revision conflict. Verify saved toggles and unsaved edits stay distinct, including quit and restart guards |
| M13 · [Breakpoints](../../specs/breakpoints/spec.md) | `breakpoint`, `breakpointwindow` and `store/breakpoint_queue.go` · 8, 10 | Verify first pause focus, later arrivals, timer visibility, phase-specific draft, raw query segments, duplicate rows, managed headers, locked bodies, stale file chooser, revert, validation failure, single/bulk decisions, close confirmation and draining before proxy stop |
| M14 · [Python plugins](../../specs/python-plugins/spec.md) | `plugins`, `pythonapi`, `editor/console.go` · 6, 8 | Exercise trust, file editing and validation, revision conflicts, ordered matching, parameter drafts, API help and completions. Output stays in the matching request console, ordered in 16 ms flush intervals. Failed validation keeps the previous revision. No changes to hook scope, isolated worker protocol or body spooling |

### Preferences, operations and distribution

| ID and contract | Owner and task groups | Required evidence |
| --- | --- | --- |
| M15 · [Settings](../../specs/application-settings/spec.md) | `settings` and `store/settings.go` · 3, 9 | Verify save, discard, reset, failure, restart-only notices and concurrent layout, shortcut, update timestamp and interpreter changes. Validate certificate status, platform availability and cancellation through existing fakes. Preserve saved HAR redaction and system proxy ownership |
| M16 · [Updates](../../specs/application-updates/spec.md) | `update`, `store/updater.go` and `internal/app` · 9–12 | Show idle progress, silent-check promotion, cancel, rejection of stale revisions, failed signatures, manual installation and guarded restart. Close and reopen mid-download without duplicating or canceling the application-owned operation |
| M17 · [Memory](../../specs/memory-statistics/spec.md) | `memstats` and `store/memstats.go` · 9 | First view samples once when appropriate. Pause, clear, change interval, hide and resize. Retain the newest 600 samples, missing-value gaps, expanded details and series visibility. No extra sampling on reflow. Stop on shutdown |
| M18 · [Build and release](../../specs/build-and-release/spec.md) · [delta](specs/build-and-release/spec.md) | Module files, packaging, CI and release notes · 1, 11–13 | Check published module pins, no-cgo builds, package identity, Linux GTK minimum and WebKit independence, supported architectures, signatures and checksum coverage. Verify an older updater can display the prerequisite warning and show a recovery route |
| M19 · [Website](../../specs/project-website/spec.md) · [delta](specs/project-website/spec.md) | `_website/src/i18n` · 11 | Read both download pages without scripts. Preserve release fallback, checksum and release-note links, first-launch warnings and manual 1.0.x guidance. Keep website verification independent of application checks |

## Observations to reproduce

These are inputs to planning from Windows amd64 and Go 1.27.4. They are not acceptance results for the migrated application.

| Independent check | Observation | Consequence |
| --- | --- | --- |
| Compile-only `go test -mod=readonly -run '^$' ./...` | Old pins compiled all 57 packages. Both target-only and mechanically rewritten copies failed in 25 packages, including dependent and helper packages | Start with shared packages. Separate compile checks from passing functional tests |
| `go tool mygo migrate-ui .` | 131 files eligible, including 48 test files, with 1,045 TODOs. Forty direct UI importers had no rewrite | Review every caller and plain-state mutation path, including files with no TODO |
| One-column Nuxt table, 760 × 420, 28-unit rows | 5k/50k/100k rows built 13 cells on mount and zero on idle in each case. A new pointer for the first record rebuilt one cell but invoked the key function 5,041/50,041/100,041 times on list publication | Measure visible work and full-list traversal separately. Do not use these isolated counts as universal timing guarantees |
| Same-key mutation and removal | Cloning the outer slice after mutating a pointer left old text. Removing key 1 left selection and active key 1, with no user callback | Observe current row data separately from membership and explicitly prune stale identities |
| Text and appearance | A 14-unit baseline at 150% became 31.5 with both zoom and automatic text scale. Normalizing the token scale produced 21 | Recheck all roots under actual Windows DPI and accessibility settings |
| Translation and input | 1,273 accessors changed on generation. A direct translated label went from one remount to zero. Concatenated text still caused a remount until bound. Undo changed the input value without another change callback | Regenerate accessors, bind composed strings and observe committed edits directly |
| Image decoding | Existing registrations decoded BMP and AVIF samples. WebP failed after upgrading and passed with explicit WebP registration | Test production imports independently of test-only image encoders |
| Linux sample | The Debian control record of a minimal application using the existing packaging config required `libgtk-4-1 (>= 4.14)`. The script invoked a GTK prerequisite check | Repeat against the actual application and verify old-client update behavior independently |

## Documentation to migrate with implementation

| Files | Required revision |
| --- | --- |
| [AGENTS.md](../../../AGENTS.md) | Replace per-frame context, element and theme assumptions. Document mounted lifetime, signal reads, main-thread writes, native tests and cleanup |
| [Memory diagnostics](../../../docs/technical/memory-diagnostics.md) | Replace the old borrowed Nuxt table, cell callback, SelectState and menu sweep descriptions. Record visibility, snapshot ownership, release and matched benchmark methods |
| [Building](../../../docs/technical/building.md), [macOS verification](../../../docs/technical/macos-native-verification.md) | Update pinned CLI and Linux prerequisites. Use the macOS guide for evidence, editing it only if commands or required checks change |
| [English README](../../../README.md), [Chinese README](../../../README.zh-CN.md), [release workflow](../../../.github/workflows/release.yml), [changelog](../../../CHANGELOG.md) | Correct current Linux guidance and prepare the first affected release note. Preserve historical releases and the version in `mygo.json`. Never invent a release number for the migration |
| [Website English](../../../_website/src/i18n/en.ts), [website Chinese](../../../_website/src/i18n/zh-cn.ts) | Update Linux download notes together. Preserve the release resolver and artifact checks unless names actually change |
| [User guide](../../../docs/user-guide.md), [traffic formats](../../../docs/technical/traffic-metrics-and-har.md), [rewrite](../../../docs/technical/http-rewrite-rules.md), [breakpoints](../../../docs/technical/http-breakpoints.md), [plugins](../../../docs/technical/python-plugins.md) and [Chinese plugin guide](../../../docs/technical/python-plugins.zh-CN.md) | Audit user steps, limits and naming against the migrated UI. Change only affected passages. Check examples and embedded Python help if their instructions change |

## Direct UI import inventory

The following file names are relative to `internal/`. The baseline contains 97 application files, five test helpers and 69 `_test.go` files. This inventory is a review aid. State stores, service bridges, generated locales, platform glue and packaging can be affected even without a UI import. An entry here does not require a gratuitous edit.

| Directory | Source and helpers | Tests |
| --- | --- | --- |
| `app` | `app.go`, `breakpoint_window.go`, `settings_window.go`, `startup_recovery.go`, `update_window.go` | — |
| `desktop/breakpoint` | `form.go`, `view.go` | `breakpoint_test.go` |
| `desktop/breakpointwindow` | `view.go` | `view_test.go` |
| `desktop/capture` | `category.go`, `category_scroll.go`, `dialogs.go`, `filterbar.go`, `history.go`, `menu.go`, `selection.go`, `table.go`, `table_style.go`, `toolbar.go`, `workspace.go` | `benchmark_test.go`, `capture_test.go`, `category_test.go`, `context_menu_test.go`, `history_test.go`, `layout_test.go`, `navigation_test.go`, `recording_test.go`, `rename_test.go`, `table_style_test.go`, `table_test.go`, `toolbar_test.go` |
| `desktop/collection` | `create.go`, `save.go`, `tree.go`, `view.go` | `collection_test.go`, `dialogs_test.go`, `drag_test.go`, `render_test.go`, `tree_test.go` |
| `desktop/editor` | `console.go`, `editor.go`, `http.go`, `requestline.go`, `response.go`, `rows.go`, `settings.go`, `tabbar.go`, `websocket.go` | `body_test.go`, `console_test.go`, `editor_test.go`, `layout_test.go`, `response_form_test.go`, `tabs_test.go` |
| `desktop/inspect` | `body.go`, `form.go`, `hex.go`, `image.go`, `loading.go`, `messages.go`, `overview.go`, `panel.go`, `part.go`, `raw.go`, `sse.go`, `tables.go` | `body_test.go`, `form_test.go`, `headers_test.go`, `hex_selection_test.go`, `history_transition_test.go`, `image_test.go`, `inspect_test.go`, `layout_test.go`, `part_test.go`, `tls_test.go` |
| `desktop/internal/keytest` | `keytest.go` | — |
| `desktop/internal/menutest` | `menutest.go` | — |
| `desktop/internal/rendertest` | `hover.go`, `rendertest.go`, `stability.go` | `rendertest_test.go` |
| `desktop/locale` | — | `locale_test.go` |
| `desktop/memstats` | `view.go` | `layout_test.go`, `view_test.go` |
| `desktop/plugins` | `help.go`, `rules.go`, `view.go` | `files_test.go`, `help_layout_test.go`, `plugins_test.go`, `render_test.go` |
| `desktop/pythonapi` | `attach.go` | — |
| `desktop/rewrite` | `form.go`, `view.go` | `render_test.go`, `rewrite_test.go` |
| `desktop/ruleview` | `quit.go`, `view.go` | — |
| `desktop/settings` | `general.go`, `pages.go`, `proxy.go`, `view.go` | `copy_test.go`, `general_test.go`, `render_test.go`, `settings_test.go` |
| `desktop/shell` | `app.go`, `sidebar.go`, `statusbar.go`, `titlebar.go` | `render_test.go`, `shell_test.go` |
| `desktop/shortcuts` | `binding.go`, `dispatcher.go` | `shortcuts_test.go` |
| `desktop/startupfailure` | `view.go` | `view_test.go` |
| `desktop/store` | `settings.go` | — |
| `desktop/theme` | `colors.go`, `editor.go`, `fonts.go`, `theme.go`, `typography.go`, `window.go` | `theme_test.go`, `window_test.go` |
| `desktop/update` | `view.go` | `render_test.go`, `view_test.go` |
| `desktop/widgets` | `app_icon.go`, `code_view.go`, `confirm.go`, `context_menu.go`, `detail_dialog.go`, `editable_grid.go`, `editable_rows.go`, `empty.go`, `field_grid.go`, `focus.go`, `icons.go`, `key_value_table.go`, `notify.go`, `pane.go`, `pill_tabs.go`, `process_icon.go`, `reorder_list.go`, `request_line.go`, `row_activator.go`, `select.go`, `spinner.go`, `tab_strip.go`, `table.go`, `titlebar.go`, `wheel.go` | `choice_state_test.go`, `code_view_test.go`, `detail_dialog_test.go`, `dialogs_test.go`, `editable_grid_test.go`, `field_grid_test.go`, `reorder_list_test.go`, `request_line_test.go`, `spinner_test.go`, `tab_strip_test.go`, `table_and_icons_test.go`, `titlebar_test.go` |

## Acceptance record

For every M01–M19 row, attach the implementation revision, relevant test names and results, platform and input conditions, and a reference to a native run or benchmark where required. Distinguish passed, failed, unavailable and pre-existing discrepancies. Report failed and unavailable checks with the owner and next verification step. Keep sensitive traffic, personal file paths, private keys and production data out of evidence.
