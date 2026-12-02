# Proposal

## Why

During live MITM traffic capture, users currently have no interactive way to pause matching HTTP/HTTPS requests or responses on the wire, inspect or edit their parameters, headers, status code, or body, and decide whether to forward or abort each exchange. Live rewrite rules handle static transformations, but debugging dynamic payloads, auth flows, and error-handling paths requires an interactive breakpoint workflow with ordered rule matching and a dedicated queue-driven executor window.

## What Changes

- **Shared URL wildcard matcher (`internal/pkg/urlpattern`)**: Extract the anchored `*` / `\*` wildcard matcher from `internal/services/rewrite_service` (preserving case-insensitive scheme/authority matching, case-sensitive path/query matching, and exact wildcard capture slices) so `rewrite_service` and `breakpoint_service` share one implementation with zero behavior change to rewrite rules.
- **Breakpoint rules & pause broker (`internal/services/breakpoint_service`)**: Add SQLite-backed ordered breakpoint rules (name, URL pattern, Request/Response phase checkboxes, master and per-rule switches, revisioned mutations, background startup readiness) and an in-memory pause queue broker with a linearized item state machine, bounded capacity (64 paused exchanges), synchronous lock-free validation before release, atomic disable-and-drain, and clean shutdown.
- **Proxy interceptor integration (`internal/services/proxy_service`)**: Integrate request- and response-phase breakpoints into `httpInterceptor` after live rewrite rules on each side, unifying exchange cancellation, effective ordered header/body/URL state propagation across anti-cache/anti-compression → rewrite → sequential breakpoints, backend-owned pseudo-header normalization, response status code editing (`200–599` with `HEAD`/`204`/`304`/`206` safety rules), bounded `body_spool` buffering with clear ownership, timing attribution (allowing breakpoint wait duration in downstream/HAR metrics), and live `TrafficEntry` pause state and execution records.
- **Breakpoints management UI (`internal/desktop/breakpoint`, `internal/desktop/store`, `internal/desktop/shell`, `internal/desktop/shortcuts`)**: Add the Breakpoints section to the primary sidebar (after Rewrite Rules, shortcut `Primary+7`), a rule list with drag reordering, draft editor for name, URL pattern, and request/response phases, unsaved-draft quit guard, status bar paused-count badge, traffic table paused state and jump-to-executor action, and Overview display of live breakpoint execution records (plus non-blocking skip toast).
- **Breakpoints Executor window (`internal/desktop/breakpointwindow`, `internal/app`)**: Add a single dedicated secondary window (modeled after `settingsWindowController` for close interception, `Runtime.Dispatcher` registration, and quit/update guards, without registering application shortcuts) that auto-opens on queue `0 → 1`, lists concurrent paused exchanges in a resizable left queue with a fixed bulk footer, edits Query/Headers/Body (request) or Status Code/Headers/Body (response) on the right with stage-specific counted tabs, an Original request response tab, compact top-line actions, one-click draft restoration, and HTTP/2 pseudo-headers stripped from the UI, and supports `Execute`, `Skip Remaining`, `Abort`, `Execute All`, and `Abort All`.
- **Shared editable key-value grid (`internal/desktop/widgets`)**: Extract the editable rows presentation from `internal/desktop/editor` so Request Editor and Breakpoints Executor reuse one grid component while preserving raw query segment fidelity via a breakpoint-specific row model.
- **Documentation and localization**: Add bilingual copy (`locales/en.json`, `locales/zh-Hans.json` + `task i18n:generate`), add `docs/technical/http-breakpoints.md`, update `docs/technical/traffic-metrics-and-har.md`, `docs/user-guide.md`, `README.md`, and `AGENTS.md`.
- **Executor inspection and stream reliability follow-up (2026-12-02)**: Show numeric-only response status choices, center body-only states with localized streaming copy, preserve captured responses on normal stream cancellation, and retain stage-specific diagnostics for real upstream EOF failures. Initialize upstream HTTP/2 connection setup before paused interceptors in `mitmproxy-go`, without forwarding request content early, and pin the merged dependency revision after standalone verification. Keep these refinements and their evidence in this existing change.

### Non-Goals (V1)

- Breakpoints apply **only** to decrypted live MITM HTTP/HTTPS proxy exchanges. Request Editor sends, Resend, WebSocket upgrades/frames, `CONNECT` tunnels, raw TCP tunnels, and passthrough (non-decrypted) hosts are out of scope.
- Request breakpoints do not support editing the HTTP method, scheme, host/authority, or URL path (only query parameters, ordinary headers, and body).
- URL patterns do not introduce a `?` single-character wildcard; they reuse rewrite's `*` / `\*` wildcard syntax.
- The Breakpoints Executor window registers no keyboard shortcuts (avoiding conflicts with `requestEditor.send` on `Primary+Enter`).
- Breakpoint execution records are memory-only (like `RewriteExecutions`); HBIN v3 and HAR formats are unchanged, and spilled entries do not persist breakpoint summaries.
- Queue capacity (64) and body buffering limits (8 MiB) are fixed constants in V1 rather than user settings. Requests whose body exceeds 8 MiB are skipped rather than held indefinitely (avoiding HTTP/1 unconsumed-body disconnect blindness).

### Completion Criteria

- All OpenSpec delta specs validate strictly (`openspec validate add-http-breakpoints --strict --no-interactive`).
- Unit, integration, transport (HTTP/1, HTTP/1 pipelining, HTTP/2), concurrency/race-free state machine, UI, `task vet:ui`, render (`FLOWLENS_RENDER_DIR`), i18n generation, and full `task verify` checks pass under `CGO_ENABLED=0`.
- Native manual acceptance on Windows, macOS, and Linux verifies window focus/activation on auto-pop, light/dark themes, both UI languages, HTTP/1.1 & HTTP/2 `curl` and browser flows, and graceful quit/update guards.

## Capabilities

### New Capabilities
- `breakpoints`: Live HTTP/HTTPS breakpoint rule management, ordered top-to-bottom URL matching, bounded pause queue broker, interactive Breakpoints Executor window, request/response editing (query, ordinary headers, status code, text body) with backend normalization, body/encoding limits, and lifecycle/shutdown behavior.

### Modified Capabilities
- `desktop-shell`: Add Breakpoints to the primary workbench sidebar, add the paused-breakpoint status bar control, add the single Breakpoints Executor secondary window, extend graceful shutdown to release/abort paused exchanges before proxy shutdown, and extend quit/update guards to protect both unsaved breakpoint-rule drafts and waiting paused exchanges.
- `traffic-capture`: Show live paused state on traffic rows with jump-to-executor action, preserve capture-generation isolation across clear/delete/restart, and ensure breakpoints continue running when capture recording is paused.
- `traffic-inspection`: Display live in-memory breakpoint execution records (executed, aborted, skipped with reason) in the Overview panel while keeping spilled and saved-history entries clear about memory-only retention.
- `keyboard-shortcuts`: Add `workbench.breakpoints` (`Primary+7`) to the default workbench section bindings while preserving `Primary+1` through `Primary+6` and keeping the Breakpoints Executor window free of application shortcuts.

## Impact

- **Affected owners**:
  - `internal/pkg/urlpattern` (new shared matcher) and `internal/pkg/database` (new `breakpoint_state` and `breakpoint_rules` tables via `CREATE TABLE IF NOT EXISTS`, backward-compatible with older builds).
  - `internal/services/rewrite_service` (delegates URL pattern matching to `internal/pkg/urlpattern`, zero behavior change).
  - `internal/services/breakpoint_service` (new service owning rule persistence, immutable snapshots, and pause broker).
  - `internal/services/proxy_service` (unified `httpInterceptor` lifecycle across rewrite + breakpoints, effective message handoff, body buffering/spool ownership, metrics/capture patches).
  - `internal/app` (service wiring, startup registration order after synchronous DB consumers, `breakpointWindowController`, dual quit guards, shutdown order).
  - `internal/desktop/{store,breakpoint,breakpointwindow,shell,capture,inspect,logic,widgets,editor,shortcuts}` and `locales/{en,zh-Hans}.json`.
  - `docs/technical/http-breakpoints.md` (new), `docs/technical/traffic-metrics-and-har.md`, `docs/user-guide.md`, `README.md`, `AGENTS.md`.
- **Protocols & transport**: Uses existing `github.com/josexy/xhttp` and `github.com/josexy/mitmproxy-go/v2` APIs (`WithRequestHeaderBlock`, `SetResponseHeaderBlock`, `WithHTTPUpstreamTarget`, `WithHTTPRequestSendHeaderObserver`, `SetHTTPResponseSendObserver`, `AbortHTTPRequestRead`, `ErrDropHTTP`) without adding external dependencies or changing HBIN/HAR codecs.
- **Platform behavior (Windows / macOS / Linux)**:
  - Auto-opening and focusing the Breakpoints Executor window from background traffic varies by OS window activation policies and requires native verification on all three platforms.
  - Temporary `body_spool` reads on Windows must avoid deleting open files before active `ReadBody` readers close (enforced via reader lease tracking before `Store.Close()`).
  - Custom title bar vs. system title bar and Windows DPI text scaling (`theme.Begin`) apply identically to the Breakpoints Executor secondary window.
- **Unaffected areas**: `api_collection_service`, `python_plugin_service`, `history_service` (HBIN/HAR codecs unchanged), `setting_service` (no new persisted settings schema), `shortcut_service` (no new global/system shortcuts), `mem_stats_service`, `logging_service`, `process_attribution`, `systemproxy`, WebSocket Client, and `_website/`.
