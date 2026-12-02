# Proposal

## Why

Live rewrite rules apply fixed transformations, but debugging dynamic payloads, authentication flows, and error paths needs an interactive step: pause a matching live request or response, inspect or edit it, and then forward or abort it.

## What Changes

- **Shared URL matcher (`internal/pkg/urlpattern`):** Move the anchored `*` / `\*` wildcard matcher out of `rewrite_service` so rewrite and breakpoint rules share it, with no change to rewrite behavior or captures.
- **Rules and pause broker (`internal/services/breakpoint_service`):** SQLite-backed ordered rules (name, URL pattern, Request/Response phases, master and per-rule switches, revisioned mutations, background loading) and an in-memory broker with a 64-item queue, validation before release, atomic disable-and-drain, and clean shutdown.
- **Proxy integration (`internal/services/proxy_service`):** Request and response breakpoints run after rewrite rules in `httpInterceptor`. They share one effective ordered message, normalize pseudo-headers and framing in the backend, edit status codes within `200–599` with `HEAD`/`204`/`304`/`206` rules, buffer bodies within bounds through `body_spool`, attribute pause time to downstream timing, and keep pause state and execution records on live entries.
- **Rule management (`internal/desktop/breakpoint`, `store`, `shell`, `shortcuts`):** A Breakpoints section after Rewrite Rules (`Primary+7`) with drag reordering, a draft editor, a quit guard for unsaved rules, a status-bar badge, `Paused` traffic rows with a jump-to-executor action, and skip notifications.
- **Executor window (`internal/desktop/breakpointwindow`, `internal/app`):** One secondary window without application shortcuts. It opens on queue `0 → 1`, lists waiting items in a resizable queue, edits query/headers/body for requests and status/headers/body for responses, and offers Execute, Skip Remaining, Abort, Execute All, and Abort All.
- **Shared editable grid (`internal/desktop/widgets`):** The Request Editor and the executor share one key-value grid.
- **Docs and copy:** Bilingual copy, a new `docs/technical/http-breakpoints.md`, and updates to the metrics guide, user guide, README, and AGENTS.md.
- **Follow-ups (2026-12-02):** Numeric status choices and centered body states; captured responses kept when a released stream is stopped; stage-specific errors for EOF before response headers; upstream HTTP/2 setup completed before paused interceptors (`mitmproxy-go` PR #25); pre-read timeouts that degrade instead of dropping the exchange; removal of the Overview execution summary; rule persistence, drafts, list, and quit prompt shared with rewrite rules.

## Non-Goals (V1)

- Traffic other than decrypted live MITM HTTP/HTTPS: Request Editor sends, resends, WebSocket, `CONNECT` and raw TCP tunnels, and passthrough hosts.
- Editing the request method, scheme, authority, or path.
- A `?` single-character wildcard.
- Keyboard shortcuts in the executor window, which would conflict with `requestEditor.send`.
- Persisting execution records: they are memory-only, and the HBIN v3 and HAR formats are unchanged.
- Configurable limits: the 64-item queue and 8 MiB body bound are constants. Requests over 8 MiB skip rather than wait with an unread body, which HTTP/1 cannot watch for disconnects.

## Completion Criteria

- Strict OpenSpec validation passes.
- Unit, integration (HTTP/1, pipelining, HTTP/2), race, UI, render, i18n, and `task verify` checks pass under `CGO_ENABLED=0`.
- Native acceptance on Windows, macOS, and Linux covers window activation, themes, both languages, HTTP/1.1 and HTTP/2 flows, and quit/update guards.

## Capabilities

### New Capabilities

- `breakpoints`: Rule management, ordered matching, the pause queue, the executor window, request and response editing with backend normalization, body and encoding limits, and lifecycle.

### Modified Capabilities

- `desktop-shell`: Sidebar section, status-bar control, executor window, shutdown that aborts pauses before the proxy stops, and quit/update guards for rule drafts and waiting items.
- `traffic-capture`: Paused row state with a jump action, capture-generation isolation, and breakpoints that run while recording is paused.
- `keyboard-shortcuts`: `workbench.breakpoints` (`Primary+7`), keeping `Primary+1`–`Primary+6`.

## Impact

- **Code:** `internal/pkg/{urlpattern,ruleset,database}`, `internal/services/{rewrite_service,breakpoint_service,proxy_service}`, `internal/app`, `internal/desktop/{store,rewrite,ruleview,breakpoint,breakpointwindow,shell,capture,logic,widgets,editor,shortcuts}`, and `locales/`.
- **Transport:** Existing `xhttp` and `mitmproxy-go` APIs (`WithRequestHeaderBlock`, `SetResponseHeaderBlock`, `WithHTTPUpstreamTarget`, `SetHTTPResponseSendObserver`, `AbortHTTPRequestRead`, `ErrDropHTTP`), plus two `mitmproxy-go` fixes recorded in `verification.md`. No HBIN/HAR codec change.
- **Platforms:** Window activation from background traffic needs native checks on each OS. On Windows, spool files are deleted only after active body readers close. The executor uses the shared title-bar and DPI handling.
- **Unaffected:** API Collections, Python plugins, history codecs, settings schema, system shortcuts, memory stats, logging, process attribution, the system proxy, the WebSocket Client, and `_website/`.
