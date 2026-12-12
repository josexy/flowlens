# Design

## Context

The [proposal](proposal.md) fixes the dependency pair and describes the scope. Start with the [migration requirements and evidence](migration-requirements.md). Paths below are relative to the repository. A short path beginning with a desktop package name is relative to `internal/desktop/`.

The old window body is both the UI builder and the place where code synchronizes drafts, checks the current selection, drains notifications, updates registrations and schedules another frame. MyGo 1.0 builds each mounted component once. An invalidation repaints the existing tree. It cannot re-evaluate a plain `if`, an option literal, a copied pointer or a menu closure. A passing build covers only part of this migration.

The dependency order matters. `theme` and `shortcuts` unblock the desktop packages. `store` and `widgets` share dependencies on `theme`, `logic` and `runtime`. `inspect` and `pythonapi` feed `editor`. `ruleview` feeds both rule surfaces. `internal/app` composes the migrated views. A working end-to-end application requires the whole dependency graph to compile with the same module versions.

## Goals / Non-Goals

**Goals**

- Update only the affected values and subtrees. Preserve native editor identity, keyboard ownership, bounded work and the existing lifetimes of captured and saved data.
- Make every mutable value's owner, publication point and release condition explicit. Keep service callers, tests and view code on the same business methods.
- Prove the transition through user actions, synthetic time, quantitative workload checks and native acceptance. Preserve the headless development path.

**Non-Goals**

- No second UI engine, global refresh ticker, general compatibility library, runtime feature flag, fork of the UI dependencies, or new storage abstraction.
- No changes to event protocols, proxy admission, attribution, CA trust, update signing, script execution, persistence formats or deployment topology. No switch to a web frontend. Native rendering differences are acceptable under the [existing usability rules](../../specs/appearance/spec.md).
- No shipping, publishing, automatic upgrades of test machines, or historical changes to published release notes as part of this work.

## Decisions

### 1. Keep state in the owner that already defines its lifetime

Use `store.Store` and its child stores as the coordination point. Use one writable representation per value. Small presentation values that widgets write directly can become `*ui.Signal[T]` on their actual owner. Keep complex records, pooled buffers, version checks and service DTOs as ordinary Go data. At the end of an accepted mutation, publish an observable result or an existing version made observable. A getter must read that dependency inside the tracked scope. Reading a plain counter again on repaint is ineffective.

| Lifetime | Authoritative state | What reaches the UI | End of ownership |
| --- | --- | --- | --- |
| Application | Settings, proxy, workbench, history, traffic, update and queue stores | Saved and preview configuration, active identities, current revisions and status | Explicit reset, replacement or shutdown, even while a page is hidden |
| Window | Its view object and host in `internal/app` | Theme handle, shortcut registrations, focus targets, dialogs and notifications | Window close detaches callbacks and references. Tray hide keeps the window alive |
| Document | Workspace tab, rule ID, plugin file or pause ID | Draft, baseline, editor buffer, selected pane, operation ID and error | Explicit close, discard, replacement or resolution under the existing rules |
| Mounted control | Component locals | Hover, transient popup, owned element references and measurements | Branch disposal and `ui.OnCleanup` |
| Worker or service | Service or `runtime.Jobs` | Immutable request inputs and completed results | Completion, cancellation or owner shutdown |

Use `ui.NewSignalFunc` with defined equality for non-comparable values. Snapshots and published collections remain immutable. Copy only the slice, map or records whose ownership demands it. Derive values with `ui.NewMemo` or `ui.NewMemoFunc`. A plain-data `ui.Store` scoped to a complex form is an option if its fields have no other writable owner. Putting the complete application in one observable struct would mix cancellation handles, services and large borrowed slices, and would invalidate unrelated consumers.

Use properties or option getters for text, enabled state, busy indicators and styles. Use `ui.Show` for conditional controls, `ui.For` with stable domain IDs for small changing groups, and virtual lists for large data. Use `ui.DynamicOn` for a deliberate identity boundary such as replacing the current document or changing the visible column definitions. Remounting the window on one revision signal would repeatedly lose focus, selection, undo history and scroll positions.

### 2. Retain the dispatcher and publish after accepted mutations

`runtime.Run` stays the path for UI-initiated blocking work. Snapshot all request data on the main thread, including mutable nested data. Workers take a context and return data or an error. They do not call `ui.Current` or read or write signals, controls, editor state or view fields. Service-internal concurrency stays with the service. The dispatcher retains its pre-main queue, `Post`, `PostMain` and closed checks. A main-window `Update` can carry a batched mutation for shared state. Each window observes that state in its own bindings. Never choose a secondary notification target from the main window's current context.

1. A job uses a stable key scoped to its owner. Replacing it cancels its predecessor. In the main-thread completion, check that the job still owns the key and that the tab, source, window instance, selected ID and relevant revision or sequence still match. A repeated URL or equal row count is insufficient.
2. Apply the result, reconcile derived choices and release obsolete data, then expose the changed observable values together. A superseded success, error or cancellation cannot clear a newer busy flag, open a dialog or restore an old payload. Do not rely on a completion callback that will be suppressed after cancellation for resource cleanup.
3. For service subscriptions retain each returned disposer, unregister on owner exit and make late deliveries harmless. `EventRouter.Connect` claims the live batch before dispatch. Preserve ordered delivery, a single outstanding batch, drop reconciliation and terminal handling. Close must release or invalidate pending ownership without waiting for a frame or callback that can no longer run. Do not mirror the service queue in a second unbounded signal queue.
4. Scope `c.After(duration, callback)` to a live owner, retain its cancel function and validate the current identity. Use the store clock for deadlines that must expire while the panel is hidden. Stop timers and detach window work on disposal. A mounted branch disappearing does not by itself close a request tab, disconnect its WebSocket or cancel an application-owned update.

Keep explicit redraw requests only for genuine painting or host-level needs. Change comments and fake dispatchers that assume an invalidation executes the view. A new per-window job system or a blanket substitution of `ui.NewAsync` would bypass the existing cancellation keys and shutdown contracts.

### 3. Give the five windows a stable root

Convert the method values supplied to `ui.View` in `internal/app/{app,settings_window,update_window,breakpoint_window,startup_recovery}.go` to parameterless builders. Install `theme.Begin` once in each. Capture context only within the live component or its scoped actions. Keep element references locally with `Ref` and validate them before focus, measurement or repaint. Do not put a window context, element or component lifetime into the shared stores.

| Window | Bindings and actions to move out of per-frame execution |
| --- | --- |
| Main | Observe the active surface, tab and sidebar separately. On actual section changes update Memory activation and release hidden Categories. Follow selection counts, update control and paused badges. Keep global overlays outside disposable page content |
| Settings | Start a draft on the existing open path. Track section dirty state, preview and save outcomes. Invalidate jobs for an obsolete instance. Keep persisted, draft and preview values distinct |
| Software Update | Observe `UpdaterStore` revisions. Keep the captured automatic restart choice, operation and cancellation in the existing application owners. Bind progress and Markdown notes to the current release |
| Breakpoints Executor | Observe the queue even when its window is absent. Open and focus on 0→1, retain the selected PauseID on later arrivals, run the elapsed timer only while visible and nonempty. Register no application commands |
| Startup failure | Preserve the lock-before-database sequence. Bind failed step, detail and retry state. A successful retry hands off to one main window. Dispose the old callbacks and reject late startup work |

Keep host close interception, tray fallback, title-bar mode on restart and geometry restoration in `internal/app`. Bind size, safe-area and title-bar readers inside layout properties. A first mount has no previous bounds. Use a visible shutdown branch with the existing ready acknowledgement and fallback timeout. Quit guards remain in their existing order. Canceling any guard must leave the application usable. Stop or drain background owners and waiting breakpoints in the existing shutdown sequence before stopping the proxy. Preserve conditional managed-proxy restoration.

### 4. Centralize theme, locale and primitive control changes

`theme.Resolve` constructs unscaled light and dark `nui.Tokens` with the saved palettes, compact density, font stack, dark border adjustment and modal overrides. `theme.Begin` passes a reactive configuration getter to `nui.App`. Pass its `nui.Theme` to controls and use `theme.Style` or tracked token reads for custom parts. Keep semantic control states distinct from pane, card, table and frame borders. Move chained styles to `github.com/egoist/mygo/style`, slot overrides to `Decoration.Slots`, and event or reference capture out of old style callbacks. Use color constructors and dynamic state attributes, with explicit hover and focus overrides where necessary.

Keep one zoom policy for the whole window. For a positive Windows text factor `z`, watch the preference and apply `SetZoom(z)`. Before Nuxt multiplies by desktop preferences, divide each original theme's text scale by `z` in the configuration getter. Treat missing or nonpositive factors as 1. Never feed already adjusted tokens into the next computation. A text-only adjustment would separate fixed editor and custom geometry from text. Preserve DPI, reduced motion and high contrast independently. `DisableAnimations()` affects changes until the next frame. Apply the Nuxt motion flag continuously and suppress relevant native transitions at their change points, including preview rollback. Keep static progress feedback when animations are disabled.

Regenerate `locales/catalog_gen.go` with the pinned tool so generated messages use `i18n.Say`. A message combined with other text, dynamic labels, dates, column titles and choice lists must follow locale changes inside bindings. Avoid language-dependent branching in the window body. Retain `zh` → `zh-Hans`, English, component translations, localized Python help and the tray language listener. Keep selection by untranslated ID. Rebuilding every window when the language changes loses unsaved local state.

### 5. Bind controls to current actions and input scope

Replace `shortcuts.Dispatcher.Begin/Handle/Install` as a per-frame pipeline with registrations owned by mounted scopes and disposed with them. Retain catalog resolution, priorities, innermost tie-breaking, `When`, the external `Invoke` path and shared button/menu actions. Group by resolved key and modifiers. Rebuild only the registration scope on effective configuration or eligibility changes. Do not register global bindings twice. Evaluate target and focus again at dispatch. Ensure an unhandled key is left to the focused control. An unconditional shortcut whose callback simply returns can consume an otherwise usable key. Use eligible registrations or a central handler that can decline the event. Keep the command routing inside `shortcuts`.

During recording suspend command dispatch, preserve the existing accepted key set, cancellation, clearing and conflict resolution. Use tracked held keys or the native recorder only where its allowed keys and focus behavior match `shortcuts.Record`. Text, code and menu filters take typing first. Restore visible keyboard focus after modal close, including when a row or field disappears.

`widgets` owns each migration once. Replace old select state caches with stable signals and immutable choices keyed by locale and data revision. Continue to use a local sentinel for empty choices. Replace menu state and frame sweeps with an open signal, current descriptors, unique item IDs, scoped anchors and cleanup. Do not toggle a dropdown a second time in its trigger. Use `nui.Modal` with the scoped theme and live return focus. Install one top-center toast viewport on each notifying window before delivery. Drain queued notifications once on the owner thread, including those queued before mount. Keep explicit project timeouts and the HAR result overrides. A toast's native icon or tooltip placement may differ. Preserve required menu icons, swatches, labels and resolved hints.

Use scroll state bound at mount, pointer and wheel handlers, and explicit drag start/over/drop/cancel instead of frame polling. Carry origin identity and revision through a drag. Cancel on model replacement or focus loss. A vertical wheel over an overflowing horizontal strip uses the stronger axis, Ctrl+wheel remains available for image zoom, and an unconsumed wheel event reaches its parent.

### 6. Separate traffic membership, row contents and interaction state

The live and snapshot policies already optimize different workloads. Keep `TrafficStore`, `HistoryTraffic`, `FilterStore`, `logic.TrafficTableSorter` and `capture.Source`. Preserve source validation, full-value filtering, unknown duration and size last in either direction, ascending/descending/unsorted cycling and the original order on reset. `ApplyTrafficPatch` already replaces a record for a newer revision. A mutation behind the same pointer is invisible to a keyed row. A new top-level slice alone does not fix it.

**Publication path**

1. Apply a live batch or an accepted history result on the main thread. Track source identity separately from its contents. Use the existing live generation and a replacement identity for each successfully installed history, including a reload with equal IDs. Preserve the previous good history while a candidate loads or fails. Reject duplicate identities before handing data to a keyed widget.
2. Refresh filters and sorting once for a relevant source, filter or order change. Results are borrowed until the next refresh. Keep those buffers private and transient. Publish a stable, immutable sequence of numeric row IDs only when membership, order or source changes. Use `nui.Table` with `ManualSorting`, numeric keys and app-owned `Selected`, `Active`, `Sort` and `Columns`. Keep these bindings stable through the lifetime of a table. Use `.Table.Rows` for navigation and the native header and cell facilities where appropriate.
3. A mounted row reads the current immutable record by ID and source. Use the existing live index. For saved history, reuse available record lookups or the ordered result plus a verified row index for the mounted row. Keep reactive record subscriptions bounded to mounted cells or rows. A simple implementation follows one accepted batch version in the visible row bindings and compares the current pointer or presentation fields. Publish per-row notifications only if measurement warrants them. Ensure current lookup access never reads a stale borrowed result. A patch with unchanged IDs must not resubmit the full list, clone the selection, or require one observable object per saved entry.
4. Before the next user action reconcile selected IDs, cursor, range anchor, detail, focus intent and popup target against the new order. Do this in the data update path. The native set retains keys that disappear, and app assignments are silent. Preserve an inspected survivor or choose the first remaining selection in display order. Close details when none remain. Leave a closed detail closed. A replacement session clears its predecessor's selection and menus even if numeric IDs match. Release excess selection capacity after a large shrink.
5. On true membership or layout changes update the native model once. Recreate only the table region if column definitions require it. Restore still-valid position, focus and selection. Preserve full-order merging for hidden columns, width preferences, the elastic Path column, the all-hidden case and persisted layout through `SettingsStore`. Preserve the reading position while held, including drag selection and hover. Apply deferred entries at the correct newest edge. Native follow-end handles only one direction.

The one-column probe in the [requirements](migration-requirements.md) observed a complete key scan on every new items slice. Republishing all record pointers after each patch risks full-length allocation and key validation. A complete second row store would also increase retained memory for 100,000-entry histories. Benchmark the ID sequence and visible bindings separately from filtering. If the chosen adapter cannot meet the existing limits, isolate the measured operation in `widgets/table.go` and `capture/table.go` before considering upstream changes. Keep the dependency pins and the limits until a separate decision.

**Actions and disposal**

Use numeric identities without narrowing to platform `int`. Construct action targets from the current source and deterministic row order. Use a fresh source check when invoking a pending action. Keep the existing distinction between a header, a selected row group, a single outside row and empty space. Keep Enter, double click and modifier gestures separate. SSE and console rows open on a single click or keyboard activation and allow reopening the same item.

In `capture/export.go` a nil ID slice requests all entries. A non-nil empty slice must be rejected before a dialog or writer. Never translate an emptied selection to nil. Snapshot target IDs and the saved HAR redaction setting at action time, keep capture generation validation through the chooser, and preserve single-export guards, atomic writers, cancellation and skipped/missing counts. Keep full-record action reads independent of summary views and panel load state. The existing ordering discrepancy is recorded below.

Release hidden caches via the existing `OnReset` and `OnDetailReset` ownership paths as well as unmount hooks. Do not wait for a hidden panel to render. Retain Categories search, filters, valid expansion and scroll intent for the same source only. Keep its 250 ms live refresh throttle and immediate user changes. Maintain separate base and filtered revisions. Limit saved-session list construction to the viewport. `widgets.ProcessIcon` continues to use the bounded cache. Notify visible consumers when a key completes or is invalidated. Reject pre-clear generations and never block a proxy connection.

### 7. Model document editing as explicit transitions

| Trigger | Owner and write | Guard against feedback |
| --- | --- | --- |
| Open, replace or revert | Establish the document identity, draft, clean baseline and editor version before exposing the value | A first watch also runs. Neither initial observation nor an external write represents a user save or send |
| Accepted text, undo or redo | Observe the input value, or `editor.State.Version()` for code. Reconcile changed data through the existing document methods | Native input undo can skip `OnChange`. Avoid resetting an unchanged buffer or following a write back into itself |
| Commit, cancel or switch | Apply the existing field's commit policy, keep uncommitted cell text local and retain the original for Escape | Track a stable row ID through reorder. An obsolete or removed row cannot write into the next row |
| Send, execute or save | Read current committed values, validate and snapshot them synchronously before starting the job | A subsequent edit remains dirty against the returned saved snapshot. Reject late results for a former document or operation |
| Receive response or append | Publish read-only content with its source and operation ID. Append through the existing streaming buffer path | Never generate a user edit or accumulate undo versions of read-only responses |

Use the native editor state per document. Switch `widgets/code_view.go` and `rewrite/form.go` to `editor.View(state)` and `editor.DiffView(diff)`. Call `Refresh()` after changing fields directly, including buffer, theme, font, wrapping, language and read-only flags. Keep large-document plain-text fallback, completion and syntax configuration. Avoid a binding that serializes the complete buffer on unrelated state changes. Keep the same editor mounted for appearance and label changes. Closing or replacing a document releases its obsolete buffers. Revert that intentionally resets an undo stack is distinct from theme or locale refresh.

The HTTP editor and executor have different URL semantics. Resolve the origin of each write explicitly. Reuse existing URL/query encoding, cookie and ordered field helpers in `logic` for requests. Preserve raw segments, row IDs and disabled rows in `BreakpointMessageDraft.SyncTarget` on each relevant edit and before a decision. Do not run reciprocal watches that re-encode a URL on mere display. Keep duplicate names, casing, order, empty values, truncation and unavailable-order indicators. An input method confirmation is consumed before grid Enter or dialog submit.

Keep tab IDs and operation IDs independent of display order. A stream or WebSocket session belongs to its tab while another page is visible. Replacement, Stop and close reject old events. Keep script enablement and bypass local, console output scoped by execution ID, and application-owned cancellation. Shared rule drafts stay keyed by rule ID and revision through reload, reorder and asynchronous save. Preserve the existing editor-only and plugin execution boundaries.

### 8. Bound viewers and defer expensive work

**Hex.** Reuse `inspect/hex.go` and `logic/hexdump.go`. A list of every row index would allocate 128 MiB for a 256 MiB body at 16 bytes per row on a 64-bit machine. Maintain a logical first row and byte offsets in 64-bit arithmetic. Bind the measured viewport and font to `NewHexLayout`. Build the visible interval plus small overscan using a bounded row slice or clipped drawing region. Map scroll gestures and scrollbar travel to logical rows, using a bounded physical scroll range where a huge pixel offset would lose precision. Address the first and last row explicitly and clamp partial rows. Rebase the local coordinate near the visible region. Recompute the first visible byte and pointer mapping on resize. Keep selection anchors as byte offsets on the same source and reset them on replacement. Preserve existing range copy/export and save interlocks.

**Painting and assets.** Read snapshots in `Draw` and request repaint from tracked changes. Observe size in bindings or after layout. Replace next-frame bounds polling in Hex, title bars, overlays, splitters and image preview. Preserve pointer capture, panning, wheel/pinch zoom, cancellation and context menus. Register `golang.org/x/image/webp` explicitly at the desktop image boundary. Verify BMP with production imports because the existing test imports a BMP encoder. Keep the existing AVIF and ICO registrations, ICO bounds checks and SVG validation. Preserve Hex fallback and the original bytes on decode failure.

**History and streams.** Load summary → selected metadata → optional body. Keep one attempted read per stage and identity, with cancellation and retry on explicit reopening. A failed body leaves readable metadata. Keep one previous history detail, disabled except for close, for the original deadline of at most 180 ms. Do not extend the deadline or start a second wait on rapid changes. Release on timeout, failure, invalidation or close even while hidden. Keep initial spinner delay separate. Do not allocate formatted text at or above 512 KiB. Append SSE text and bytes in order, including split UTF-8. Release obsolete image, form, message and editor caches immediately. Preserve binary versus text and available-empty versus missing bodies.

### 9. Integrate the remaining surfaces without changing services

- **API Collections** — model selection and expansion separately. Publish fresh hierarchies with stable IDs. Distinguish a leaf from an empty branch. Allow dragging a request or folder directly from its row in normal mode. A click opens the request or toggles the folder, and crossing the native drag threshold cancels the click. Keep folder and root drop targets, feedback, edge scrolling and move validation in the view. Keep the existing repository and managed files responsible for durability.
- **Rules, plugins and executor** — migrate reorder lists and menus once, with IDs and revision guards. Keep validation against a saved baseline, conflict resolution, unsaved prompts, cancellation of obsolete previews and enabled-state changes distinct from navigation. Preserve plugin trust prompts, help and file access boundaries. Queue decisions are explicit operations on the current pause. Do not repeat them on remount.
- **Settings and updates** — keep serialized settings writes, shortcut registration rollback and exact-certificate operations in service owners. A canceled preview republishes the saved appearance. A successful partial save keeps unapplied sections dirty. Update eligibility, revisions, delta fallback, signed verification, manual release links and quit/restart guards retain their existing owners.
- **Memory** — initialize `nui.NewChartState()` on the owning view. React to accepted sample/locale revisions. Keep ring limits, timestamp ordering and missing-sample gaps. Separate visible-chart updates from the sampling service so changing size, visibility or theme does not start another monitor.

### 10. Preserve the production build path and make the Linux transition visible

Pin published modules, keep `CGO_ENABLED=0`, use the project CLI and keep `linux.webview=false`. The minimum is GTK 4.14. Verify actual Debian and RPM metadata, the local PKGBUILD, and the installer path that runs before replacement. An unused WebKit helper string in a generated installer is not proof of a dependency. Exercise the native-only path. Keep existing Windows installers, macOS disk images, Linux formats, architecture names, signed update archives, manifests and checksum policy. Adding a new macOS package format would require release and website changes with no migration benefit.

The old updater in a writable installation replaces files from a signed archive directly. A check inserted only in the new executable cannot prevent a failed first launch on an older Linux distribution. Put a prerequisite and recovery warning in the first applicable release notes **and** the release workflow text. Include a way to verify the actual runtime version, a recommendation to defer installation when unsupported and a previous-compatible-release recovery path. Do not present a package-manager upgrade as universally available. Suppressing manifests or changing update eligibility for existing clients would change the update contract and requires separate planning.

## Risks / Trade-offs

| Risk | Mitigation and rejection condition |
| --- | --- |
| A green build leaves a static screen | Trigger updates on an idle tester without additional clicks. Reject unexplained untracked reads, static effects, owned writes, stale labels and state that updates only after resizing |
| Regenerated text or a broad dynamic region remounts editors | Keep a stable owner for drafts and buffers. Record mount counts, focus, selection and undo through theme and locale switches |
| Same-key row updates or stale overlays act on another record | Replace changed immutable records, validate source and ID, and test shift selection, eviction, reused IDs and delayed actions |
| New table binding increases memory | Retain existing allocation limits, measure stable versus structural changes and compare identical workload medians. Reject per-patch full membership submission, retained replaced records and unbounded selection growth |
| Hex loses precision or allocates per row | Use logical byte offsets, a bounded local viewport and direct tests at both ends of a synthetic 500 MiB body |
| A late job writes to another window or an inactive editor | Test explicit cancellation, same-key replacement, failures and shutdown with pending work. Verify subscription counts and release of hidden payloads |
| Input composition cancellation loses selected text in affected native fields | Reproduce with supported IMEs, capture original cell/draft text, test undo and explicit cancel. Treat unrecoverable loss as a failing interaction. Document and isolate upstream limitations instead of silently accepting data loss |
| A GTK 3 installation can receive a signed but unusable update | Verify both update paths with disposable fixtures. Communicate the prerequisite before download. Keep a verified compatible installer and manual recovery instructions |

### Existing discrepancies to preserve and report

- [Traffic export](../../specs/traffic-history/spec.md) describes selected HAR output in ID order. `capture/menu.go` enumerates IDs in displayed order and the live and history writers respect supplied IDs. A descending or non-ID sort exposes the distinction. Characterize both paths with the same reversed-ID fixture before migration. Keep the existing handoff unchanged, flag any baseline mismatch in verification and handle a sort-policy or spec correction separately. This change does not authorize silently choosing a new ordering. Source timing attribution remains independent of export order.
- The [task entry point requirement](../../specs/build-and-release/spec.md) lists `task build`. The current Taskfile provides `task package` and `task run` without a separate build task. Use `go build ./...` for compilation and the existing package entry point. Keep the independent discrepancy visible.
- Current contributor instructions assume per-frame validity. Replace that guidance with scoped lifetimes during implementation, preserving main-thread, typed topic, ownership and single-scale rules. The website's explicit GTK 3 wording is intentionally changed by the [Linux](specs/build-and-release/spec.md) and [website](specs/project-website/spec.md) deltas.

## Migration Plan

1. Capture an immutable pre-migration baseline and representative tests. Keep existing uncommitted dependency and skill changes separate from generated edits. Run the CLI preview before applying mechanical changes in a dedicated migration branch or isolated copy during implementation.
2. Convert shared test helpers, theme, locale, state publication and shortcuts first. Port the shared controls needed for package compilation. Verify packages in dependency order. Full application compilation can remain blocked by unported consumers during this phase. Do not merge incomplete ports, skip existing packages or remove failing tests to make an intermediate build green.
3. Demonstrate two workflows in headless fixtures using the actual production adapters. Trace capture → patch → selection → inspection/export, and edit → undo → switch tab → send/save. Check allocation and focus evidence before repeating the pattern elsewhere. Move bounded viewer work before request-editor integration because the editor imports the inspector.
4. Complete the remaining pages, all five window roots and lifecycle handling. Re-run the native verification matrix, compare benchmarks and inspect generated package metadata. Retain public guidance for the current release until the runtime transition is clearly identified. Prepare but do not publish release material.
5. Reconcile the [task list](tasks.md) with the [requirements matrix](migration-requirements.md). Keep unverified platform rows open with a named reason. Archive only after implementation and verification in the later archive workflow.

**Rollback.** Before merging, keep the previous build available and isolate migration commits. Revert the migration as a coherent set including both module pins, generated accessors, test helpers and release guidance. Preserve unrelated local edits. No SQL conversion, traffic rewrite or plugin directory migration is needed. For an incompatible deployed Linux installation, stop the application normally if possible, retain the user data directory and restore a verified prior release appropriate to the installation type. Recheck settings and existing histories before resuming. Signed file replacement alone gives no post-launch rollback.
