# Design

## Context

See `proposal.md` for motivation and scope. FlowLens routes live MITM HTTP/HTTPS exchanges through `ProxyService.httpInterceptor` (`internal/services/proxy_service/proxy_service.go`) using `github.com/josexy/xhttp` and `github.com/josexy/mitmproxy-go/v2` (originally v2.0.4; the current transport pin is recorded in `verification.md`). Live rewrite rules (`internal/services/rewrite_service`, `internal/services/proxy_service/rewrite*.go`) already implement SQLite-backed revisioned rule storage, background readiness (`WaitReady`), `body_spool`-backed 8 MiB text buffering, ordered header-block overrides (`WithRequestHeaderBlock` / `SetResponseHeaderBlock`), downstream response-send observation (`SetHTTPResponseSendObserver`), and `ErrDropHTTP` exchange aborting.

Several verified transport and runtime constraints shape the breakpoint design:

1. **HTTP/1 unconsumed-body disconnect blindness**: In `mitmproxy-go`, `http1Session` waits for `hijackedRequestBodyDone` (EOF on the original request body) before peeking the client socket for EOF/reset. Pausing indefinitely with an unread HTTP/1 request body tail (>8 MiB) cannot detect client disconnects and can permanently pin queue capacity.
2. **Non-interruptible `body_spool.Store.Read` locking**: `bodyspool.Store.Read` holds `Store.mu` across blocking `reader.Read` calls and only polls `ctx` between reads; calling `Store.Close()` from a timeout callback deadlocks on `Store.mu`. Furthermore, `mitmproxy.AbortHTTPRequestRead` on HTTP/1 invalidates the connection and requires returning `ErrDropHTTP`.
3. **Header-block overrides are layouts, not value stores**: `WithRequestHeaderBlock` and `SetResponseHeaderBlock` control field ordering/casing while `req.Header` / `resp.Header` supply values, and `RequestWireHeaderBlocks` / `ResponseWireHeaderBlocks` always report the original received blocks. Sequential transforms (anti-cache/anti-compression → rewrite → breakpoint 1 → breakpoint 2) must carry an explicit effective message state instead of re-reading wire blocks.
4. **Single response-send observer & deferred timing**: `mitmproxy.SetHTTPResponseSendObserver` replaces any earlier callback, and `captureExchange` releases entry holds via `settle()` either at body completion or at the downstream send observer when `awaitDownstreamSend` is set.
5. **Synchronous event topics & main-thread UI**: `serviceruntime.Topic.Publish` runs subscribers synchronously on the publisher's goroutine; MyGo views rebuild on the main thread and secondary windows must register with `Runtime.Dispatcher` for cross-window invalidation, intercept `OnClose` with `lifecycle.coordinator.CanQuit`, and integrate with `appLifecycle.guards`.

## Goals / Non-Goals

**Goals:**
- Reuse `rewrite_service`'s exact URL wildcard syntax (`*` and `\*`) with zero regression to rewrite rules or their capture-group semantics.
- Guarantee a linearized, deadlock-free Broker state machine across concurrent `Pause`, `Resolve`, `ReadBody`, `DisableAndResolveAll`, client cancellation, proxy stop, and app shutdown.
- Guarantee strict ownership and timely cleanup of `body_spool` directories, temporary files (including Windows reader-lease safety), upstream/downstream streams, and `TrafficEntry` holds on every exit path.
- Keep HTTP/1, HTTP/1 pipelining, and HTTP/2 framing, pseudo-headers, status-code/body invariants, and ordered headers protocol-correct without leaking transport details into the UI.
- Keep desktop memory bounded across up to 64 paused exchanges and reuse shared MyGo/`nui` widgets across light/dark themes and English/Chinese locales.

**Non-Goals:**
- Introducing a `?` wildcard, keyboard shortcuts inside the Breakpoints Executor window, request method/host/path editing, or HBIN/HAR persistence of breakpoint execution summaries (see `proposal.md`).
- Altering `xhttp` dependencies. Focused `mitmproxy-go` disconnect and HTTP/2 connection-setup fixes with dependency updates are in scope following the user's approvals on 2026-12-01 and 2026-12-02.

## Decisions

### 1. Shared URL Pattern Matcher (`internal/pkg/urlpattern`)

- **Decision**: Extract `compilePattern` and `urlMatcher` from `internal/services/rewrite_service/matcher.go` into `internal/pkg/urlpattern`, preserving the complete `FindStringSubmatch` capture API (empty captures, `\*` escapes, literal `?`, case-insensitive scheme/authority via `foldEnd`, case-sensitive path/query, no merging of adjacent `*`).
- **Rationale**: `rewrite_service` target expansion (`${1}`, `${2}`) depends on exact original-case capture slices and capture numbering. Extracting the exact implementation avoids behavior drift while keeping `breakpoint_service` and `rewrite_service` decoupled.
- **Note on complexity**: Authority scanning checks `equalAt` per offset within the authority prefix (worst-case `O(len(authority) * len(literal))`), while path/query literal search uses `strings.Index`. Patterns remain bounded to 1–16,384 UTF-8 bytes.
- **Alternative rejected**: Converting `*` patterns to Go `regexp` or introducing a boolean-only matcher — rejected because case-folding across authority/path boundaries is error-prone and boolean matching cannot serve `rewrite_service`.

### 2. Service Ownership & Persistence (`internal/services/breakpoint_service`)

- **Decision**: Create `internal/services/breakpoint_service` with no imports of `proxy_service`, `mitmproxy-go`, or `internal/desktop/*`. It owns:
  1. **Rule repository & snapshots**: SQLite tables `breakpoint_state` (`id=1`, `enabled`, `revision`) and `breakpoint_rules` (`id`, `name`, `enabled`, `sort_order`, `url_pattern`, `break_request`, `break_response`, `created_at`, `updated_at`) added to `internal/pkg/database/schema.go` via `CREATE TABLE IF NOT EXISTS`. Mutations follow `validate & compile → SQLite transaction checking expected revision → publish immutable Snapshot → emit Events.Changed`. Startup loads asynchronously via `ServiceStartup` (registered in `internal/app/app.go` after synchronous DB consumers), exposes `WaitReady(ctx)` (awaited by `ProxyService.Start()` alongside `rewriteService.WaitReady`), and cancels/joins cleanly on `Shutdown()`.
  2. **Pause queue Broker**: Manages up to `MaxPausedExchanges = 64` active slots with an explicit admission gate and linearized item state machine.
- **Data types**: `breakpoint_service` defines its own detached DTOs (`HeaderField`, `QueryParam{RowID, Key, Value, RawSegment, HasEquals}`, `BodyInfo{Editable, Availability, Truncated, Reason, ContentType, ContentEncoding, Size}`, `Pending`, `Decision`, `BreakpointExecution`) so `proxy_service` converts at the boundary with zero circular imports.

### 3. Linearized Broker State Machine, Admission, and Locking

- **Item states**: `preparing` (slot reserved before body buffering) → `pending` (visible to UI, awaiting decision) → `validating` (running `ValidateFunc` off-lock) → terminal (`resolved` | `canceled` | `aborted`).
- **Admission before buffering**: `Reserve(ctx, phase)` atomically checks (a) broker not shutting down, (b) master breakpoint switch still enabled, and (c) active slots < 64 **before** reading the body. If full, it returns `ErrQueueFull` immediately without buffering 8 MiB; if disabled, it skips immediately.
- **Atomic `DisableAndResolveAll(action)`**: Under the broker mutex, atomically flips the admission gate/master pause guard, snapshots all `preparing` and `pending` items (canceling `preparing` reservations so an in-flight pre-read cannot later publish into a drained queue), and commits terminal decisions once per item.
- **Lock-free validation & retry**:
  - `Resolve(pauseID, decision)` transitions `pending → validating` under the mutex, reads the immutable item snapshot, releases the mutex, and invokes the proxy-supplied `ValidateFunc(ctx, decision)` to produce an immutable `PreparedDecision` (validated headers, normalized query/status, re-encoded body spool).
  - Real `http.Request` / `http.Response` objects are **never** mutated during `ValidateFunc`.
  - On validation error, `Resolve` re-acquires the mutex: if the item is still `validating` and not canceled/shut down, it transitions back to `pending` and returns the error to the UI so the user can correct and retry. If canceled/shut down while validating, the `PreparedDecision`'s temporary spool is closed immediately and `ErrStale` is returned.
  - On validation success, `Resolve` re-acquires the mutex, verifies the item is still `validating` and not canceled/shut down, commits `resolved` at a single point, delivers the `PreparedDecision` over a buffered-1 channel, and releases the mutex before publishing `Events.Pending`.
- **Event publication & ordering**: Every queue mutation increments a monotonic `QueueRevision`. `List()` returns `(QueueRevision, []Pending)` with deep-cloned slices. `Events.Pending` carries `QueueRevision` and is always published **outside** the broker mutex (because `serviceruntime.Topic` invokes subscribers synchronously). UI stores ignore events with `revision <= lastSeenRevision`.
- **Shutdown**: `breakpoint.Shutdown()` runs in `prepareShutdown` **before** `proxy.Shutdown()`. It closes admission, transitions all `preparing`/`pending`/`validating` items to `aborted`, cancels their wait channels without depending on `proxy.Stop()`, and waits outside the lock for active `ReadBody` reader leases and validation work to drain. It never silently forwards unapproved paused requests on shutdown.

### 4. Body Ownership, Buffering Limits, and Context Separation

- **Actual waiting signal**: Reservation.Pause returns an actuallyPaused boolean and invokes its synchronous onWaiting callback outside the broker lock only after transitioning from Preparing to Waiting. A reservation drained during preparation skips both; the proxy publishes Paused and starts wait timing only in that callback.

- **Three distinct contexts**:
  1. `exchangeCtx`: The `mitmproxy` interceptor request context (canceled on client disconnect, `proxy.Stop()`, or `proxy.Shutdown()`).
  2. `prereadCtx`: Derived from `exchangeCtx` with a 10-second deadline (covering both concurrency-slot wait across `breakpointBodySlots` [4] and bounded body reading), used **only** during pre-read. Before entering `Pause`, the `context.AfterFunc` cancellation hook is stopped; if `stop()` returns `false`, the code waits for the callback to finish before proceeding so it can never close a handed-off body later.
  3. `pauseCtx`: Derived from `exchangeCtx` (no automatic forwarding timeout), canceled by client disconnect, `proxy.Stop()`, `DisableAndResolveAll`, or `breakpoint.Shutdown()`.
- **Pre-read interruption without `Store.mu` deadlock**: If `prereadCtx` expires, the hook aborts network reading (`AbortHTTPRequestRead` for requests / `resp.Body.Close()` for responses) and waits for the read goroutine to exit before closing `bodyspool.Store`. On HTTP/1, an aborted request read always returns `ErrDropHTTP` and never falls back to forwarding a damaged stream.
- **Request >8 MiB policy (closing HTTP/1 disconnect blindness)**:
  - Requests with `Content-Length > 8 MiB` or whose body exceeds `8 MiB` during pre-read are **not paused** in V1. The already-read prefix (if any) is stitched back onto the original `req.Body` via a composite `ReadCloser` (`stitchedBody` closing prefix reader, original body, and spool store in order), the request forwards unchanged, `BreakpointExecutions` records `outcome: "skipped", reason: "request body too large"`, and a non-blocking skip notification event is emitted for the main window toast.
  - Because every paused request has its original body fully consumed before `Pause`, `mitmproxy-go`'s HTTP/1 disconnect watcher is active for paused requests.
- **Response >8 MiB / streaming policy**:
  - Known `Content-Length > 8 MiB`, SSE (`text/event-stream`), `ndjson`, and `json-seq` responses skip body buffering and pause headers-only (`Availability: too_large` / `streaming`, `Editable: false`).
  - Unknown-length (`Content-Length == -1`, e.g., HTTP/1 chunked or HTTP/2) responses buffer up to `8 MiB + 1` bytes. If exceeded, the buffered prefix is stitched back onto the live upstream `resp.Body` via `stitchedBody` (closing all owned resources on `Close` or `Abort`) and pauses headers-only (`Availability: too_large`, `Editable: false`).
- **Double 8 MiB bound & encoding/charset rules**:
  - Both encoded input and decoded output are capped at 8 MiB (guarding against compression bombs). If compressed bytes ≤ 8 MiB but decompressed bytes > 8 MiB, the original encoded payload is preserved intact and the body becomes read-only (`Availability: too_large`, `Editable: false`).
  - Multi-value `Content-Encoding` headers are combined in wire order across all occurrences, decoded in reverse order, and re-encoded in forward order (supporting `gzip`, `deflate`, `br`, `zstd`, `snappy`).
  - Text editability requires: (a) original and final `Content-Type` allow text/structured text (not streaming or binary) and declare no non-UTF-8/non-ASCII charset (e.g., `iso-8859-1` stays read-only), (b) decoded bytes are valid UTF-8 with no NUL bytes, and (c) both unencoded edited `BodyText` and re-encoded output are ≤ 8 MiB.
  - If the user edits `Content-Encoding` without editing `BodyText`: when the body is decodable/re-encodable, re-encode under the new encoding (or emit decoded bytes if removed); when the body is unavailable/read-only or the new encoding is unsupported, reject in `ValidateFunc`.
- **Spool & reader-lease ownership (Windows-safe)**:
  - The exchange's `breakpointBodyOwner` owns the original stream, raw/decoded payloads, and `bodyspool.Store`.
  - The Broker receives a `BodyReader` handle backed by a `sync.WaitGroup` / atomic lease counter. `ReadBody(ctx, pauseID)` acquires a lease, opens the payload, reads respecting `ctx`, and releases the lease. On handoff to forwarding, ownership of the active `Store` transfers to the forwarding `ReadCloser` (`spoolBody`); on abort/cancel/shutdown, the owner waits for active `ReadBody` leases to return before calling `Store.Close()`, preventing Windows open-handle deletion failures and use-after-delete races.

### 5. Unified `httpInterceptor` Lifecycle & Effective Message Handoff

- **Decision**: Introduce an exchange-scoped `effectiveHTTPMessage` state in `internal/services/proxy_service` initialized once per phase from the initial prepared request (`anti-cache`/`anti-comp`) or upstream response, and updated sequentially by Rewrite rules and each Breakpoint rule.
- **Message propagation**:
  - Carries ordered `[]HTTPHeaderField`, `headersTruncated`, `orderUnavailable`, preserved internal pseudo-header layout/sensitivity metadata (hidden from the breakpoint UI), URL/Host, status code, and body owner.
  - Each rule sees the effective message produced by the preceding rule. Never re-read `RequestWireHeaderBlocks` / `ResponseWireHeaderBlocks` after initial capture.
  - Preserve any `mitmproxy.WithHTTPUpstreamTarget` established by a preceding Rewrite redirect when a subsequent breakpoint edits query parameters; if a breakpoint edits query without an existing redirect, update `req.URL.RawQuery` and refresh `:path` and `WithRequestHeaderBlock` while retaining original host/routing.
- **Backend header & status normalization**:
  - Request and response header validation lives in `proxy_service` (never importing `internal/desktop/logic`): checks `httpguts.ValidHeaderFieldName`, `httpguts.ValidHeaderFieldValue`, forbids user-supplied `:` pseudo-headers, rejects HTTP/2 connection-specific headers (`connection`, `keep-alive`, `proxy-connection`, `transfer-encoding`, `upgrade`) when applicable, enforces strict `Host` authority syntax (matching `rewrite_service/matcher.go`), and validates HTTP/1 exact response header size against `mitmproxy`'s 64 KiB head buffer limit.
  - Response status code transition table:
    - Unchanged original status (including `HEAD`, `304`, or non-standard 3-digit codes like `600`) preserves its exact original representation (`HEAD` retains its representational `Content-Length` while captured `BodySize` stays `0`; `304` retains validators).
    - Newly selected status codes must be in `200–599` (rejecting `1xx`).
    - Changing to `204` or `304` closes/drops any entity body (`resp.Body = http.NoBody`, `resp.ContentLength = 0`, strips framing headers).
    - Changing from `204`/`304` (on non-`HEAD` requests) to a body-bearing status (e.g., `200`) makes the body editable starting from empty and computes `Content-Length` if edited.
    - Editing the body of a `206 Partial Content` response requires either changing the status to `200` (stripping `Content-Range`) or rejecting inconsistent partial-content metadata.
  - Whenever a body is modified or re-encoded, clear `req.GetBody = nil`, `TransferEncoding = nil`, `Trailer = nil`, and strip framing/validator/digest/range headers (`Content-Length`, `Transfer-Encoding`, `Trailer`, `Content-MD5`, `Digest`, `Content-Digest`, `Repr-Digest`, `ETag`, `Content-Range`, `Accept-Ranges`) before setting the new `Content-Length`.
- **Unified timing & hold settlement**:
  - Replace the single rewrite flag in `httpInterceptor` with explicit exchange booleans: `matchedResponseTransform`, `responseActuallyPaused`, `responseChanged`, `responseBodyChanged` (accumulated across rewrite + all breakpoints, never cleared by a later no-op), and `awaitDownstreamSend`.
  - Defer upstream response timing whenever `hasResponseRewrite || hasResponseBreakpoint`. Resolve timing **once**, after the entire response transform chain finishes: if `responseChanged || responseActuallyPaused`, use `downstream` response timing via the single `SetHTTPResponseSendObserver` (recording breakpoint wait time in total duration / HAR `wait`); otherwise replay deferred upstream timing.
  - Request pauses happen before `invoker.Invoke(req)`: `Request.Metrics.StartedAtMicros` continues to come from the actual upstream transport attempt (never fabricated); HAR `blocked` / UI pause metadata reflect pre-send waiting without falsifying transport timestamps.
  - Entry holds (`entry.lifecycle.hold()`) remain active across pausing until terminal failure, bodyless completion, body EOF, or downstream send completion — never released early at `Resolve`.
  - A confirmed client cancellation after a released streaming response starts publishes canceled downstream metrics while retaining its captured status, headers and available body bytes. Keep unknown values and transport-observed timestamps; explicit breakpoint Abort, unsent failures, deadline errors and EOF/truncation retain their diagnostics even when cancellation also occurs. Existing synchronization and capture-generation guards remain authoritative.
  - EOF before a usable upstream response is annotated with the response-header stage while preserving `errors.Is` identity. The proxy's 502 handling remains authoritative; do not record a generated 502 as an origin response, add blanket retries, or downgrade protocols.
- **Capture-generation association & live patches**:
  - `Pending` carries an independent monotonic `PauseID` plus optional `TrafficRef{CaptureGeneration uint64, TrafficID uint64}` (`nil` when recording was paused).
  - Clearing/deleting/restarting capture increments `captureGeneration` and resets `nextID`: in-flight paused exchanges keep running in the executor (unbound from the cleared table) and their late patches are rejected by generation checks rather than mutating a reused ID in the new session.
  - `TrafficEntry` gains memory-only `BreakpointState string` (`""` / `"request"` / `"response"`) and `BreakpointExecutions []BreakpointExecution` (capped at 64 entries per exchange, reason truncated to 512 runes, copy-on-write on append).
  - `TrafficEntryPatch.BreakpointState` is `*string` so resuming explicitly clears `"request"`/`"response"` back to `""` in `internal/desktop/logic/traffic_patch.go`.
  - Update `live_events.go` size accounting and `process_attribution.go` deep-clone paths. HBIN v3 and HAR formats remain untouched; spilled entries lose memory-only `BreakpointExecutions`, which is documented and clearly handled in the Overview UI.

### 6. Desktop Architecture & UI Conventions

- **Executor review refinements**: Use a 290 DIP queue with a draggable 220–420 DIP divider, two strictly left-aligned rows per item, and fixed count/bulk-action footer. The right pane has one compact method/status + highlighted URL + Execute/Skip Remaining/Abort line, stage-specific counted tabs and body dots, PaneTitle row toolbars, an Original request response tab, and a fixed status footer with HTTP/1 Info tooltip and Restore changes. Original snapshots own reset values; an added-row flag distinguishes blank new queries from original empty segments. Recreate CodeView on selection, restore revision, or body-eligibility changes; 204/304 → body-bearing status permits text even if the original MIME type was read-only. New bodies validate only final Content-Type; bodyless transitions permit framing edits before stripping framing.
- **Management review refinements**: Use CirclePause icons, use drag reordering without arrow controls and omit the URL match tester, and warn on broad http/https scheme patterns as well as wildcard schemes.

- **Stores (`internal/desktop/store/breakpoint.go`)**:
  - `BreakpointStore`: Mirrors `RewriteStore` for rule drafts, revision reconciliation, dirty tracking, and drag reordering.
  - `BreakpointQueueStore`: Main-thread state subscribed to `breakpoint.Events.Pending` (disposed on shutdown) and reconciled by `QueueRevision`. Tracks selected `PauseID`, per-item drafts (`QueryRows` with stable `RowID` + `RawSegment`, ordinary `HeaderRows`, `StatusCode`, `BodyText`), validation errors, and an active body load job (`runtime.Run` with `ctx`-aware `ReadBody`).
  - **Memory safety**: Selecting an item loads its body asynchronously via `runtime.Run`; deselecting an unedited item drops its loaded body bytes immediately. When switching `PauseID` in the executor window, recreate/replace the `widgets.CodeView` instance (instead of reusing `SetText` / `Buffer.Reset` which retains prior undo buffer history), and disable expensive syntax highlighting on large editable bodies (matching the 512K-char / 128K-line threshold).
- **Shared editable grid (`internal/desktop/widgets`)**:
  - Extract the editable table rendering from `internal/desktop/editor/rows.go` (`editableRows`) into a shared `widgets` helper accepting row adapters and a pluggable header-name validation callback (allowing Request Editor and Breakpoints Executor to share styling, resizing, and accessibility while Breakpoints Executor uses its own `RowID`-backed query model and separate request/response header validators).
- **Rules management surface (`internal/desktop/breakpoint`)**:
  - New `WorkspaceBreakpoints` section in `internal/desktop/shell/sidebar.go` immediately after `WorkspaceRewriteRules`, bound to `shortcuts.WorkbenchBreakpoints` (`Primary+7`, keeping `Primary+1` through `Primary+6` intact).
  - Includes master switch (plus "Disable & Execute All" escape action when paused items exist), per-rule switches, `REQ`/`RES` tags, `widgets.ReorderList`, draft form (Name, URL pattern with `*://api.example.com/*` placeholder, Request/Response checkboxes requiring at least one), and an unsaved-draft quit guard wired into `appLifecycle.guards`.
- **Breakpoints Executor window (`internal/desktop/breakpointwindow` + `internal/app/breakpoint_window.go`)**:
  - **Empty queue**: Show the existing borderless empty-state message centered horizontally and vertically in the right editor pane, using `widgets.EmptyState`.
  - Modeled after `settingsWindowController` (NOT `updateWindowController`): registers with `Runtime.Dispatcher` for cross-window invalidation, calls `theme.Begin` at window root (Windows DPI scaling once), uses `secondaryFrame` for custom vs. system title bar, intercepts `OnClose` respecting `lifecycle.coordinator.CanQuit()`, and provides a queue-non-empty `quitGuard` wired into `appLifecycle.guards`.
  - **No keyboard shortcut dispatcher**: The executor window does not mount a `shortcuts.Dispatcher` or register in-app commands, eliminating any conflict with `requestEditor.send`.
  - **Auto-open & focus**: Opens and focuses when queue count transitions `0 → 1`; later arrivals append silently without stealing focus. Reopening from the status bar badge or a paused traffic row brings the window forward and selects the requested `PauseID`.
  - **Elapsed timer**: Starts a 1-second ticker only while the executor window is visible and the queue is non-empty; stops immediately when the queue empties or the window closes/hides.
  - **Close & quit prompts**: Closing the executor window with waiting items prompts with **Execute All**, **Abort All**, **Hide (Keep Waiting)**, or **Cancel** (exact behavior covered in `breakpoints` spec). Application quit/update prompts warn whenever waiting paused exchanges or dirty rule drafts exist. Both executor prompts right-align their footer button group, matching other application dialogs.
  - **Response Status Code control**: Compact `nui.Select` with numeric-only labels for all `200–599` status codes plus the original status code (if non-standard or unlisted) as a preserved no-op option; switching to `204`/`304` disables the body editor with a centered explanation.
  - **Body-only states**: Center bodyless, loading, and unavailable streaming/oversized-body messages in the body pane. Use the shared nui-based `widgets.EmptyState` and localized streaming copy; buffered read-only bodies retain Text/Hex views with a padded warning. Main-thread state, focus, shortcuts, and window lifecycle are unchanged.
  - **Overview & toast**: `internal/desktop/inspect/overview.go` renders in-memory `BreakpointExecutions` (phase, rule name, outcome, reason); `internal/desktop/capture` shows a `Paused` status badge on waiting rows and offers a context-menu action to focus the executor item; skipped breakpoints emit a non-blocking main-window toast.
  - **Themes & locales**: Uses `nui.Theme.Border` for layout/pane borders and semantic colors for badges/errors; verified in light and dark themes and both `locales/en.json` and `locales/zh-Hans.json` (`task i18n:generate`).

## Risks / Trade-offs

- **Approved HTTP/2 transport follow-up (2026-12-02)**: The initial upstream TLS connection can expire while an interceptor pauses before `Invoke` because the origin is still waiting for the HTTP/2 preface. Initialize the TLS HTTP/2 connection using the captured connection fingerprint before entering the interceptor, send no request HEADERS/DATA until `Invoke`, and use the existing connection lifecycle to replace connections that become idle and close. Preserve final query/header edits and current retry rules. This is implemented in `mitmproxy-go` PR #25 and pinned as `v2.0.5-0.20261202112248-ca39bd20eb2a`; temporary workspace replacement is removed. Regression evidence includes a local preface deadline, cancellation/error boundaries, and live pauses up to 65 seconds. No schema, HBIN/HAR, or body ownership migration is needed.

- **Approved transport prerequisite (2026-12-01)**: The default HTTP/1 pipeline in `mitmproxy-go v2.0.4` waits for its writer after a fully consumed `Connection: close` request without monitoring downstream disconnects. Add a connection-close watcher on that terminal read path, cancel the session on FIN/RST, and join the watcher before releasing reader ownership. Verify request and response interception, pipelining, normal response delivery, and cleanup in the transport repository, then pin the verified revision in FlowLens. Local workspace verification may precede publication; it does not replace a reproducible dependency pin.

- **[Risk] Wildcard `*` rule with system proxy active can stall machine-wide traffic** → Mitigation: 64-item queue cap with automatic pass-through + status bar warning, master switch check inside `Reserve`, atomic "Disable & Execute All" escape action, and UI warning when saving broad patterns such as `*` or `*://*/*`.
- **[Risk] HTTP/1 pipeline head-of-line blocking and connection-wide Abort** → Mitigation: Document and surface in UI that HTTP/1 `Abort` (`ErrDropHTTP`) closes the client connection (affecting other pipelined requests on that connection) and executing a later pipelined item may wait for an earlier paused item, whereas HTTP/2 isolates individual streams.
- **[Risk] OS-specific background window focus restrictions (Windows/macOS/Linux)** → Mitigation: Only request focus on `0 → 1`, pair with a persistent status-bar paused badge in the main window, and verify native activation behavior on all three OSes.
- **[Risk] Spilled live entries lose memory-only `BreakpointExecutions`** → Mitigation: Matches `RewriteExecutions` retention; HBIN v3 stays unchanged and Overview clearly reflects that breakpoint records apply only to in-memory live entries.
- **[Risk] Large editable bodies hurting editor responsiveness** → Mitigation: Bounded 8 MiB text cap, asynchronous `ReadBody`, buffer recreation on item switch, and disabling syntax highlighting/folding above the existing large-document threshold.

## Migration Plan

- **Database**: `breakpoint_state` and `breakpoint_rules` are created idempotently in `internal/pkg/database/schema.go` with `CREATE TABLE IF NOT EXISTS` and `INSERT OR IGNORE INTO breakpoint_state(id, enabled, revision) VALUES(1, 0, 0)`. No schema version bump or data migration is required; older builds safely ignore the new tables, and new databases start with breakpoints disabled.
- **Rollback**: Reverting the feature leaves existing settings, histories (HBIN v3), rewrite rules, API collections, and Python plugins untouched.
