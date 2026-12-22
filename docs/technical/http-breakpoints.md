# Live HTTP Breakpoints

This document specifies matching, the pause queue, editing contracts, body limits, timing, and lifecycle for live HTTP breakpoints. For step-by-step usage, see [Breakpoints in the User Guide](../user-guide.md#breakpoints).

## Scope and Ownership

Breakpoints apply only to decrypted live HTTP/HTTPS proxy traffic. Native gRPC (HTTP/2 `POST` with `application/grpc` or `application/grpc+<subtype>`) bypasses both phases before queue reservation or body reads, even with a catch-all rule. This exemption excludes gRPC-Web.

Direct Request Editor sends and Resend bypass breakpoints. Requests routed through this proxy follow the usual rules. WebSocket upgrades and frames, `CONNECT` itself, raw TCP, and passthrough hosts are excluded. Pausing recording keeps breakpoints active without creating traffic rows.

| Owner | Responsibility |
| --- | --- |
| `internal/pkg/urlpattern` | Anchored URL patterns shared with Rewrite and Network Conditions |
| `internal/services/breakpoint_service` | Rule fields, validation, and the pause broker |
| `internal/pkg/ruleset` | Persistence, background loading, and immutable snapshots shared with Rewrite and Network Conditions |
| `internal/services/proxy_service` | Message handoff, validation and normalization, body buffering, and metrics |
| `internal/app` | Startup order, executor window, quit guards, and shutdown |
| `internal/desktop/{breakpoint,breakpointwindow,ruleview,store}` | Rule form, queue state, and executor window; the rule list, drafts, and quit prompt shared with rewrite rules |

## Matching and Order

- **Single upfront match:** Enabled rules are matched once against the original HTTP method and client URL; rewritten or edited URLs are never rematched. Supported methods match rewrite rules (`ALL`, `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS`, `TRACE`), and `CONNECT` and WebSocket upgrades never match even for `ALL`. The pattern syntax is the rewrite rules' syntax: `*` matches any text, `\*` matches a literal `*`, and `?` is literal. Scheme and authority ignore case; path and query keep case and raw encoding. Patterns are 1–16,384 UTF-8 bytes.
- **Order:** Request rewrites run before request breakpoints, and response rewrites before response breakpoints. Each matching rule receives the previous rule’s edits. [Network Conditions](network-conditions.md#charging-and-scheduling) applies the phase delay after the last breakpoint decision. Turning simulation off leaves pauses in place.
- **Master switch:** Turning it off stops later pauses, including later rules and phases of exchanges already in flight. **Disable & Execute All** saves the off state and releases every admitted item unchanged in one step.

## Persistence and Startup

SQLite stores the master switch and revision in `breakpoint_state` and ordered rules in `breakpoint_rules`. New databases and new rules start disabled with method `ALL` (existing tables predating the `method` column are upgraded in place with default `ALL`). A rule needs a nonblank name of at most 256 UTF-8 bytes, a supported HTTP method, a valid pattern, and at least one phase (`Request` or `Response`).

- Mutations validate, compile, commit against the expected revision, publish an immutable snapshot, and emit a change event.
- A saved rule that cannot be decoded or compiled stays visible with its reason and never executes.
- Rules load once in the background after the synchronous database consumers. Proxy start waits for the load; a load failure blocks rule editing and proxy start.

## Pause Queue and Lifecycle

- **Capacity:** A slot is reserved before any body is buffered, and at most **64** items can be preparing, waiting, or validating. When the queue is full, new matches forward unbuffered and each records `skipped: queue full`. The broker allows one warning per full queue; only releasing a reserved slot resets it. Preparing-to-waiting and validation transitions do not reset the warning, and the interface uses the broker's occupied-slot count rather than the visible waiting list.
- **No timeout:** Waiting items stay paused until the user acts, the client disconnects, the proxy stops, or FlowLens quits.
- **Validation:** A decision is validated against a detached copy before the live message changes. Invalid edits keep the item paused and show the error. Cancellation and bulk actions win over a validation in progress and dispose of its temporary resources.
- **Bulk actions:** **Execute All** and **Abort All** apply unmodified decisions to the items admitted at that moment.
- **Preparing and waiting:** An item drained or canceled while its body is still being read never shows as Paused and does not count as a paused response. Pause timing starts only when the item enters Waiting.
- **Cancellation and shutdown:** Client disconnect and proxy stop cancel waiting items and delete their temporary files. Quitting aborts breakpoints **before** the proxy shuts down and waits for body readers, validators, and owners, so no unapproved request is forwarded.
- **Session isolation:** Pause IDs are independent of traffic IDs. Clearing traffic or restarting capture keeps waiting items actionable and ignores updates for the previous capture generation.
- **HTTP/2 setup:** The proxy completes the upstream HTTP/2 connection preface before the request interceptor runs, so a long request pause does not leave the origin waiting for a preface. No request headers or body are sent before Execute; a connection that closes while idle is replaced when needed.

## Editing and Normalization

Each breakpoint edits the effective message left by the anti-cache and anti-compression options, rewrite rules, and earlier breakpoints. Field order, duplicates, casing, empty values, truncation flags, the internal pseudo-header layout, and HPACK sensitivity carry through. Validation checks method, path, query, status, and draft headers before normalizing framing and applying body changes, then checks outgoing protocol/layout and head size. Failures leave the item paused and the live message untouched.

- **Pseudo-headers:** Hidden in the executor. The backend regenerates `:method` and `:path` (and the HTTP/1 request line) from the edited request, and `:authority` from `Host`. Scheme and routing authority cannot be edited.
- **Method:** A request can change to `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, or `TRACE` (`breakpointservice.EditableMethods`), or keep its paused method even when that method is not in the list. Any other value, including `CONNECT` or an invalid token, is rejected, and so is any change to or from `HEAD`, because it changes response framing for the client. Later rules in the phase and the response phase see the edited method, the traffic entry shows it, and rules are not rematched.
- **Path:** The edited path must be nonempty, start with `/`, and contain no whitespace, control characters, `?`, `#`, or invalid percent-encoding. A valid typed encoding is sent as typed; other characters, such as non-ASCII text, are percent-encoded without changing existing escapes or characters valid in a path, such as sub-delimiters. For example, `/café/a%2Fb/%7e(1)` forwards as `/caf%C3%A9/a%2Fb/%7e(1)`, preserving the encoded slash, escape casing, and parentheses. Scheme, host, port, and routing stay fixed: the request goes to the same upstream target with the same `Host` or `:authority`, including a target a rewrite rule installed, and rules are not rematched against the edited URL.
- **Query:** Rows have stable IDs. Unchanged rows keep their exact raw segment (encoding, duplicates, bare flags, empty segments). A row whose raw segment is valid query text (printable ASCII without `&` or `#`, with well-formed escapes) and decodes to the row's key and value is sent as typed; any other new or edited row is re-encoded individually. `breakpointservice.ParseQuery` and `FormatQuery` implement this for both the executor and the backend. The executor leaves out a newly added row with a blank key and value.
- **Headers:** Every submitted field must have valid syntax, including managed fields; CR/LF and pseudo-headers are rejected. `Host` must be one request authority. HTTP/2 rejects `Connection`, `Keep-Alive`, `Proxy-Connection`, and `Upgrade`; `TE` permits only `trailers`. HTTP/1 heads, measured with the edited method and target, are limited to `64 KiB`.
- **Managed framing:** Both phases ignore syntactically valid draft edits to `Content-Length`, `Transfer-Encoding`, and `Trailer`, case-insensitively, including additions, duplicates, and removal. Original managed slots are retained; remaining slots take ordinary draft fields in order, with extras appended. Managed-only edits preserve the original layout and absent fields. Draft `Transfer-Encoding` is accepted on HTTP/2 but never sent. Later pauses and Capture show the effective headers.
- **Status codes:** A new code must be one of the 58 registered codes in `200–599` (`breakpointservice.EditableStatusCodes`, tested against `xhttp.StatusText`); unassigned codes such as `209` or `306` and `1xx` codes are rejected. An unchanged original code, including an unregistered three-digit one, and the representation headers of an unchanged `HEAD` or `304` response are kept as is. Switching to `204` or `304` drops the body and framing headers. Switching from `204`/`304` to a body-bearing status on a non-`HEAD` request starts with an empty body. Replacing a `206` body requires changing the status to `200`, which removes `Content-Range`.
- **TRACE:** A decision that changes the method to `TRACE` or replaces the body of a `TRACE` request fails when the final body is nonempty. A client's own `TRACE` request that executes without a method or body change forwards as it arrived.
- **Abort:** Returns `mitmproxy.ErrDropHTTP` without a substitute response. HTTP/1 closes the connection, which can affect pipelined requests; later pipelined requests also wait behind an earlier pause. HTTP/2 resets only that stream.

## Body Limits and Encodings

| Resource | Limit |
| --- | --- |
| Encoded and decoded body | `8 MiB` each |
| Text or file replacement, before and after encoding | `8 MiB` each |
| Re-encoded original after a `Content-Encoding` change | `8 MiB` |
| Concurrent pre-reads | `4` |
| Wait for a pre-read slot | `10` seconds |
| Pre-read | `10` seconds |
| Disk spooling | Above `4 MiB` (`body_spool`) |
| Execution records per exchange | Latest `64`; reasons cut at `512` runes |

- **Oversized requests:** A request over `8 MiB`, whether declared or found while reading, skips the request breakpoint. The bytes already read are stitched back onto the live stream so the whole body forwards. FlowLens records `skipped: request body too large` and shows a notification.
- **Pre-read timeouts:** If the slot wait or the read times out, reading stops without closing the body, and the bytes already read, including a read still in progress, are stitched back. A request skips with `skipped: request body timed out` and a notification; a response pauses headers-only. A timeout never drops the exchange.
- **Oversized and streaming responses:** Responses over `8 MiB` and `text/event-stream`, `ndjson`, or `json-seq` responses pause headers-only. Unknown-length bodies are read up to `8 MiB + 1` bytes; beyond that, the read prefix is stitched back and the response pauses headers-only.
- **Locked and replaceable bodies:** Only buffered bodies can be replaced. Oversized, streaming, timed-out, and decoded-over-limit bodies are locked: their bytes forward unchanged, and any body replacement or `Content-Encoding` change is rejected. A buffered body is replaceable whether or not it is text, including binary, invalid UTF-8, non-UTF-8 charsets, and unsupported or undecodable encodings; `BodyInfo.Editable` only says whether the original can be shown as text.
- **Body replacements:** A decision without a body replacement forwards the original bytes unchanged unless `Content-Encoding` changes. **None** sends a zero-length body and runs no encoder; `Content-Type` and `Content-Encoding` stay as the user left them. **Text** replaces the body with UTF-8 text without NUL bytes, and only the final `Content-Type` must allow text (no binary or streaming type, no non-UTF-8 charset); the original type does not matter. **File** reads one regular local file during validation: the path is checked with `stat` before opening, so a directory, device, FIFO, or socket fails without blocking, the open handle must still be the same regular file, and the handle closes before validation returns. An empty path, a missing or unreadable file, or a file over `8 MiB` fails. The file's name or extension never changes `Content-Type`, and FlowLens never modifies or deletes it.
- **Encodings:** Supported encodings are `gzip`, `deflate`, `br`, `zstd`, and `snappy`. Multiple `Content-Encoding` values decode in reverse order and encode in field order. Text and File content is decoded content: it is encoded with the final `Content-Encoding`, so a file that is already compressed is compressed again unless `Content-Encoding` is removed or changed. A Text or File body with an unsupported final encoding fails. Changing `Content-Encoding` without replacing the body re-encodes the original payload, text or binary, when it was decoded within the limit; it fails for a locked, unsupported, or undecodable original. An empty original stays empty without encoding, as does a new body after a bodyless status. On a bodyless response (`HEAD`, `204`, `304`), `Content-Encoding` is an ordinary header.
- **Unchanged framing:** Managed edits alone never read or replace the body. Preserve unknown length (`-1`), original HEAD/304 representation lengths, transfer encoding, and live trailers; buffered prefixes and decoded sizes are not wire lengths.
- **Changed framing:** Replacement or re-encoding sets `Content-Length` to the final encoded size and clears `req.GetBody`, `Transfer-Encoding`, trailer declarations and values, `ETag`, digests, and range headers. None uses length zero without encoding. Status transitions follow the rules above; replacing a bodyless response's body fails.
- **Ownership:** A prepared replacement owns its own spool. Validation errors, a validation that loses to cancellation, a bulk action, or shutdown, and every outcome after Execute close it, and the spool is deleted once its readers close.
- **Cleanup:** Abort, client disconnect, proxy stop, or quitting during a pre-read interrupts the network read and joins its callback before spool stores close; an aborted HTTP/1 request read ends the exchange. Spool files are deleted once active body readers close, on every platform including Windows.
- **Retaining aborted bodies:** Abort and Abort All retain a waiting item's complete eligible body in the normal capture cache before closing its breakpoint spool. This includes known empty bodies, text/binary decoded within the existing limits, and complete raw bytes with unsupported encodings (shown as binary). Streaming, oversized, incompletely pre-read, and failed-to-decode supported encodings stay unavailable. Retention uses the current effective message, including earlier committed rewrites or breakpoint edits, but never the current unexecuted draft. It reads only local snapshots with a fixed-size buffer, never more network bytes, and does not alter abort errors or transport metrics. Live details, spill, history, and exports use the retained bytes. Unrecorded, deleted, cleared, or previous-generation entries are not recreated. Copy failures are logged and do not prevent Abort; incomplete copies are discarded. Quit's abort of already-waiting items completes retention before final history saving, while interrupted preparation and cancellation retain their existing cleanup.

## Timing and Retention

- **Timing and released streams:** Paused requests keep their real upstream transport timestamps; paused responses use downstream send timing and never report completion while paused. Stopping a released streaming response preserves captured headers and bytes as canceled without error, whereas Abort, deadlines, and truncation remain errors. See [Traffic Metrics and HAR](traffic-metrics-and-har.md) for the exact timing and stream rules.
- **EOF before headers:** Upstream EOF before complete response headers is reported with that stage and gets the proxy's `502`; it creates no response pause and is not recorded as an origin status.
- **Retention:** The `Paused` row state and execution records (rule, outcome, reason, wait time) are memory-only; spilled entries and HBIN histories omit them, and the HBIN v3 and HAR formats are unchanged.

## Desktop

- **Rules:** Breakpoints follows Rewrite Rules in the sidebar (`Primary+7`). With the search filter cleared, saved rules reorder by drag. Broad patterns (`*`, `*://*`, `*://*/*`, `http://*`, `https://*`, `http://*/*`, `https://*/*`) show a system-proxy warning.
- **Executor window:** Opens and takes focus only when the queue goes from 0 to 1. It registers no application shortcuts, runs its 1-second elapsed timer only while visible with waiting items, and asks on close (Execute All / Abort All / Cancel). Waiting items and unsaved rule drafts both take part in quit and update prompts.
- **Layout:** The queue starts at 290 DIP and resizes between 220 and 420 DIP. Each row shows the direction, URL, rule position, and elapsed wait; the count and bulk actions sit in a fixed footer. Skip Remaining executes the draft and skips later rules in this phase.
- **Request line:** For a request, the top line holds the shared `widgets.MethodSelect` (the editable methods plus a non-standard paused method; disabled for `HEAD` and while busy), the fixed `scheme://host` as muted selectable text, a path-and-query input with URL colors, a Rewritten badge when a rewrite changed the URL, and Execute / Skip Remaining / Abort. The input has no submit action. `BreakpointMessageDraft.SyncTarget` runs once per frame before the line builds: a typed change is parsed into the path and query rows, and a row change re-renders the field with `breakpointservice.FormatQuery`, so the field shows what will be sent. For a response, the line holds a numeric status selector (registered codes plus a non-standard paused code) and the highlighted URL.
- **Tabs:** Requests have Query, Headers, and Body. Responses have Headers, Body, and Original Request (original and final method when they differ, otherwise one method, original and final URL, protocol, rule position). Counts mark rows; the body tab shows a dot for nonempty text, a chosen file, or a kept original body, and none for None. The query and header toolbars add, clear, or revert rows.
- **Body pane:** A **Data Type** selector offers None, Text, and File, with a word-wrap toggle for Text. It starts at the paused body's type: None for an empty body, Text for a text body, and File, showing the original's size and `Content-Type`, for any other buffered body. Only nonempty text bodies are read into the interface. The selector is locked for bodyless and unbuffered bodies and while busy. Bodyless, locked, loading, and None bodies show a centered message in the interface language. Text uses one code editor that survives type switches. File uses the shared `widgets.FileDropArea`: choosing or dropping (first path) resolves the file in the background, files over `8 MiB` are refused at once, and a result is discarded if the item is deselected, reverted, or resolved, or the choice is cleared or replaced first. There is no Hex view; the traffic detail offers Hex once the exchange is released.
- **Revert:** **Revert changes** returns the method, path, query rows, headers, status, body type, text, and chosen file to the paused snapshot, discards a pending file choice, clears the error, and recreates the text editor without undo history; it is disabled for a clean draft. **Revert tab** affects only that tab. A status change that locks or unlocks the body also recreates the editor.
- **Footer:** Shows the paused rule and protocol; on HTTP/1, an info tooltip explains pipeline waiting and the effect of Abort.

## Verification

Run the HTTP breakpoints checks in [AGENTS.md](../../AGENTS.md#verification), `task vet:ui`, the executor and rule render tests, and `task verify`. Native window focus, system-proxy capture, and quit/update flows need manual checks on Windows, macOS, and Linux.
