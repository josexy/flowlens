# Live HTTP Breakpoints

This document specifies matching semantics, queue and editing contracts, body limits, timing attribution, and lifecycle behavior for live HTTP breakpoints. For step-by-step usage, see [Breakpoints in the User Guide](../user-guide.md#breakpoints).

## Scope and Matching

Breakpoints apply **only to decrypted live HTTP/HTTPS proxy traffic**. Request Editor sends, resends, WebSocket upgrades and frames, `CONNECT` tunnels, raw TCP tunnels, and passthrough hosts bypass breakpoints. Pausing capture recording does not disable breakpoints; unrecorded pauses operate without a traffic-table entry.

| Owner | Responsibility |
| --- | --- |
| `internal/pkg/urlpattern` | Shared anchored URL wildcard matcher used by rewrite and breakpoint rules |
| `internal/services/breakpoint_service` | Rule persistence, validation, immutable snapshots, and the pause broker |
| `internal/services/proxy_service` | Effective message handoff, validation/normalization, body buffering, and metrics |
| `internal/app` | Startup ordering, executor window controller, quit guards, and shutdown order |
| `internal/desktop/{breakpoint,breakpointwindow,store}` | Rule drafts, queue state, rule editor, and executor window |

- **Single upfront match:** Each exchange snapshots enabled rules once against the original client URL using the shared anchored wildcard matcher (`*` matches any text, `\*` matches literal `*`, `?` is literal; scheme/authority ignore case, path/query preserve case and raw encoding; 1–16,384 UTF-8 bytes). Rewritten or edited URLs never trigger rematching.
- **Execution order:** Request rewrites run before request breakpoints; response rewrites run before response breakpoints. Within each phase, matching rules run top to bottom and pass committed edits to the next rule.
- **Master switch stop:** Disabling the master switch prevents later pauses, including later rules or phases of exchanges already in flight. **Disable & Execute All** persists the disabled state and atomically drains admitted reservations with unmodified `Execute` decisions.

## Persistence and Startup

SQLite stores the master switch and revision counter in `breakpoint_state` and ordered rules in `breakpoint_rules`. New databases and newly created rules start disabled. Rules require a nonblank name (up to 256 UTF-8 bytes), a valid pattern, and at least one enabled phase (`Request` or `Response`).

- Mutations validate, compile, commit under an expected revision, publish an immutable snapshot, and emit a change event.
- Unsupported persisted rules stay visible with their reason and cannot execute.
- Startup loads rules once in the background after synchronous database consumers. Proxy startup waits for readiness; a load failure blocks editing and prevents capture from starting.

## Pause Queue and Lifecycle

- **Capacity:** The broker reserves a slot before body buffering and allows at most **64** active items (preparing, waiting, or validating). When full, new matching exchanges forward without buffering, record `skipped: queue full`, and notify the main window.
- **No auto-forward timeout:** Waiting items stay paused until the user acts, the client disconnects, the proxy stops, or FlowLens shuts down.
- **HTTP/2 connection setup:** The proxy completes the upstream HTTP/2 connection preface before entering a request interceptor, so a paused first request does not leave a TLS-only connection waiting for its preface. This sends no request headers or body before Execute. If the initialized connection becomes idle and closes during the pause, the transport opens a fresh connection when needed.
- **Validation and retry:** Decisions validate synchronously against detached message state before modifying the live message. Invalid edits keep the item paused with the error shown; cancellation or bulk actions override an in-flight validator and dispose of its temporary resources.
- **Bulk actions:** **Execute All** and **Abort All** apply unmodified decisions to currently admitted items.
- **Preparing versus waiting:** A reservation drained or canceled during body preparation never publishes a paused traffic state or counts as a paused response. Only a transition into Waiting starts pause timing and publishes the live state.
- **Cancellation and shutdown:** Client disconnect and proxy stop cancel waiting items and release temporary files. Application shutdown aborts active breakpoints **before** proxy shutdown and waits for readers, validators, and owners to drain without forwarding unapproved requests.
- **Session isolation:** Pause IDs are independent of traffic IDs. Clearing traffic or restarting capture leaves waiting items actionable while ignoring stale-generation traffic updates.

## Editing and Transport Normalization

The proxy carries an effective ordered message through anti-cache/compression options, rewrite rules, and sequential breakpoints—preserving duplicates, casing, empty values, order/truncation flags, internal pseudo-header layout, and HPACK sensitivity rather than re-reading initial wire blocks. Rewrite routing targets survive query edits.

- **Hidden pseudo-headers:** The executor hides `:` pseudo-headers and has no controls for method, scheme, routing authority, or path.
- **Query parameters:** Each row has a stable ID. Unchanged rows retain exact original raw segments (percent-encoding, duplicates, bare flags, empty segments); edited rows encode individually. Newly added rows with both key and value blank are omitted; original empty segments and empty keys remain byte-for-byte unchanged.
- **Header validation:** Backend validation enforces valid ordinary header names and values, rejects user-supplied pseudo-headers and HTTP/2 connection-specific headers, validates `Host` as a single request authority, keeps framing transport-owned unless the body changes or a status transition drops it, and bounds HTTP/1 heads to `64 KiB`.
- **Response status codes:** New status codes must be `200–599` (interim `1xx` is rejected). Unchanged original codes—including unlisted three-digit codes—and unchanged `HEAD`/`304` representational headers are preserved. Switching to `204` or `304` drops the body and framing, and permits removing or changing `Content-Length`, `Transfer-Encoding`, or `Trailer` in the same decision. Switching from `204`/`304` to a body-bearing status on a non-`HEAD` request enables a new body starting empty, validated against the final `Content-Type`; the old bodyless response's type does not restrict new text. Editing a `206` body requires switching status to `200` (removing `Content-Range`).
- **Abort semantics:** Abort returns `mitmproxy.ErrDropHTTP` with no substitute response. HTTP/1 closes the connection (which can affect pipelined siblings, and later pipelined requests may wait behind an earlier pause); HTTP/2 resets only the selected stream.

## Body Limits and Encodings

| Resource | Limit |
| --- | --- |
| Encoded input and decoded payload | `8 MiB` each |
| Edited UTF-8 text and re-encoded output | `8 MiB` each |
| Concurrent pre-reads | `4` |
| Pre-read deadline (including slot wait) | `10` seconds |
| Disk spooling threshold | Above `4 MiB` (`body_spool`) |
| Live execution records per exchange | Latest `64` (reasons truncated to `512` runes) |

- **Oversized requests:** Requests exceeding `8 MiB` (known or discovered during reading) skip the request breakpoint; any consumed prefix is stitched back onto the live stream so all bytes forward, recording `skipped: request body too large` and showing a notification.
- **Oversized and streaming responses:** Known oversized responses and `text/event-stream`, `ndjson`, or `json-seq` responses pause headers-only. Unknown-length responses buffer up to `8 MiB + 1`; if exceeded, a stitched prefix retains the upstream stream and pauses headers-only.
- **Stopping a released stream:** Client cancellation after Execute preserves captured status, headers and available body bytes, using a canceled downstream metric without an error-only view. Explicit Abort while paused, deadline errors, and upstream truncation still report failures. EOF before complete upstream response headers reports that stage and follows the proxy's normal 502 path; it does not create a response pause or record 502 as an origin response.
- **Encodings and text eligibility:** Supported encodings are `gzip`, `deflate`, `br`, `zstd`, and `snappy`. Multiple `Content-Encoding` values decode in reverse order and re-encode in field order. Changing `Content-Encoding` without a text edit re-encodes the decoded body, or fails validation if the body is read-only/unavailable or the encoding is unsupported. Body edits require finite UTF-8 text without NUL bytes and compatible original/final `Content-Type` charsets (only the final type is checked for a new body after a bodyless status); read-only buffered bytes remain viewable in Hex. Changing or re-encoding a body clears `req.GetBody`, trailers, validators, digests, and range headers and writes the new `Content-Length`.
- **Cleanup:** Pre-read interruption stops network reads and joins the cancellation callback before closing spool stores (aborted HTTP/1 request reads terminate the exchange). Spool cleanup waits for active body-reader leases before deleting files on all platforms, including Windows.

## Timing, Inspection, and Desktop Behavior

- **Timing:** Request timestamps remain actual upstream transport timestamps after release; pause duration is recorded on live execution entries. Any paused response—even when executed unchanged—uses downstream send timing so completion is never fabricated while paused and wait time appears in total duration and HAR `wait`. See [Traffic Metrics and HAR](traffic-metrics-and-har.md).
- **Retention:** `Paused` row state and internal execution records are memory-only; spilled entries and HBIN histories omit them, and HBIN v3/HAR formats are unchanged. Overview does not display execution records or their wait times.
- **Desktop:** Breakpoints appears after Rewrite Rules in the sidebar (`Primary+7`, preserving `Primary+1`–`Primary+6`). The executor window registers no application shortcuts, opens and focuses only when the queue goes `0 → 1`, runs its 1-second elapsed timer only while visible with waiting items, prompts on close (Execute All / Abort All / Hide / Cancel), and participates with rule drafts in quit/update guards.

## Executor Layout and Drafts

- **Resizable panes:** The queue starts at 290 DIP and can be dragged between 220 and 420 DIP. Left-aligned rows show an upward request arrow or downward response arrow, URL, rule position, and elapsed wait. A selected row has a tinted background and left accent; the fixed footer shows the paused count, capacity warning, and Execute All / Abort All controls.
- **Request/response line:** A tinted method badge (request) or numeric-only Status Code selector (response) precedes a selectable, highlighted URL. A compact Rewritten badge identifies URL changes. Execute, Skip Remaining, and Abort sit beside the URL; Skip Remaining executes the current draft and skips later matching rules in this phase. Only current validation/queue errors add an alert below this line.
- **Body-only states:** Bodyless, loading, and unbuffered read-only explanations are centered in the body pane. Streaming copy follows the UI language. Buffered read-only bodies retain Text/Hex previews with a padded warning above them.
- **Stage-specific tabs:** Requests have Query parameters (count), Request headers (count), and Request body; responses have Response headers (count), Response body, and a read-only Original request summary (method, original/final URLs, protocol, rule position). Nonempty bodies have a dot marker; Text and Hex remain available. Query/header pane toolbars offer Add row, Clear rows, and Restore this tab.
- **Status footer and restore:** The footer identifies the paused rule and protocol. On HTTP/1, an Info tooltip explains pipeline waiting and Abort connection impact. Restore changes restores the selected pause's original query rows, ordered headers, status, and body, clears body-edited/error state, and recreates the code editor without its previous undo history; it is disabled for a clean draft. Restoring a tab affects only that tab. Status changes that alter body eligibility also recreate the editor immediately, including a previously read-only 204/304 becoming an editable 200.
- **Rule management:** Pause icons identify breakpoint controls. Clear the search filter and drag saved rules to change execution order. The editor contains the name, URL pattern, and request/response phases; broad patterns such as `http://*`, `https://*`, `http://*/*`, `https://*/*`, and `*://*` show the system-proxy warning.

## Verification

Run the breakpoint checks in [AGENTS.md](../../AGENTS.md#verification), `task vet:ui`, bilingual light/dark render tests, and `task verify` (`CGO_ENABLED=0`). Native window focus, system-proxy capture, and quit/update flows require manual verification on Windows, macOS, and Linux.
