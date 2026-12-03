# Live HTTP Breakpoints

This document specifies matching, the pause queue, editing contracts, body limits, timing, and lifecycle for live HTTP breakpoints. For step-by-step usage, see [Breakpoints in the User Guide](../user-guide.md#breakpoints).

## Scope and Ownership

Breakpoints apply **only to decrypted live HTTP/HTTPS proxy traffic**. Request Editor sends, resends, WebSocket upgrades and frames, `CONNECT` tunnels, raw TCP tunnels, and passthrough hosts bypass them. Breakpoints still run while capture recording is paused; those pauses have no traffic-table entry.

| Owner | Responsibility |
| --- | --- |
| `internal/pkg/urlpattern` | Anchored URL wildcard matcher shared with rewrite rules |
| `internal/services/breakpoint_service` | Rule fields, validation, and the pause broker |
| `internal/pkg/ruleset` | Persistence, background loading, and immutable rule snapshots, shared with rewrite rules |
| `internal/services/proxy_service` | Message handoff, validation and normalization, body buffering, and metrics |
| `internal/app` | Startup order, executor window, quit guards, and shutdown |
| `internal/desktop/{breakpoint,breakpointwindow,ruleview,store}` | Rule form, queue state, and executor window; the rule list, drafts, and quit prompt shared with rewrite rules |

## Matching and Order

- **Single upfront match:** Enabled rules are matched once against the original HTTP method and client URL; rewritten or edited URLs are never rematched. Supported methods match rewrite rules (`ALL`, `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS`, `TRACE`), and `CONNECT` and WebSocket upgrades never match even for `ALL`. The pattern syntax is the rewrite rules' syntax: `*` matches any text, `\*` matches a literal `*`, and `?` is literal. Scheme and authority ignore case; path and query keep case and raw encoding. Patterns are 1–16,384 UTF-8 bytes.
- **Order:** Request rewrites run before request breakpoints, and response rewrites before response breakpoints. Within a phase, matching rules run top to bottom, and each receives the previous rule's committed edits.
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

Each breakpoint edits the effective message left by the anti-cache and anti-compression options, rewrite rules, and earlier breakpoints. Field order, duplicates, casing, empty values, truncation flags, the internal pseudo-header layout, and HPACK sensitivity carry through, and rewrite routing targets survive query edits.

- **Pseudo-headers:** Hidden in the executor. Method, scheme, routing authority, and path cannot be edited.
- **Query:** Rows have stable IDs. Unchanged rows keep their exact raw segment (encoding, duplicates, bare flags, empty segments); edited rows are re-encoded individually. A newly added row with a blank key and value is dropped.
- **Headers:** The backend validates names and values, rejects pseudo-headers and HTTP/2 connection-specific headers, requires `Host` to be one request authority, and limits HTTP/1 heads to `64 KiB`. `Content-Length`, `Transfer-Encoding`, and `Trailer` stay transport-owned unless the body changes or the status becomes bodyless.
- **Status codes:** A new code must be `200–599`. An unchanged original code, including an unlisted three-digit one, and the representation headers of an unchanged `HEAD` or `304` response are kept as is. Switching to `204` or `304` drops the body and framing headers. Switching from `204`/`304` to a body-bearing status on a non-`HEAD` request starts an empty body that is validated against the final `Content-Type`. Editing a `206` body requires changing the status to `200`, which removes `Content-Range`.
- **Abort:** Returns `mitmproxy.ErrDropHTTP` without a substitute response. HTTP/1 closes the connection, which can affect pipelined requests; later pipelined requests also wait behind an earlier pause. HTTP/2 resets only that stream.

## Body Limits and Encodings

| Resource | Limit |
| --- | --- |
| Encoded and decoded body | `8 MiB` each |
| Edited text and re-encoded output | `8 MiB` each |
| Concurrent pre-reads | `4` |
| Wait for a pre-read slot | `10` seconds |
| Pre-read | `10` seconds |
| Disk spooling | Above `4 MiB` (`body_spool`) |
| Execution records per exchange | Latest `64`; reasons cut at `512` runes |

- **Oversized requests:** A request over `8 MiB`, whether declared or found while reading, skips the request breakpoint. The bytes already read are stitched back onto the live stream so the whole body forwards. FlowLens records `skipped: request body too large` and shows a notification.
- **Pre-read timeouts:** If the slot wait or the read times out, reading stops without closing the body, and the bytes already read, including a read still in progress, are stitched back. A request skips with `skipped: request body timed out` and a notification; a response pauses headers-only. A timeout never drops the exchange.
- **Oversized and streaming responses:** Responses over `8 MiB` and `text/event-stream`, `ndjson`, or `json-seq` responses pause headers-only. Unknown-length bodies are read up to `8 MiB + 1` bytes; beyond that, the read prefix is stitched back and the response pauses headers-only.
- **Encodings:** Supported encodings are `gzip`, `deflate`, `br`, `zstd`, and `snappy`. Multiple `Content-Encoding` values decode in reverse order and re-encode in field order. Changing `Content-Encoding` without editing the text re-encodes the body, and fails if the body is read-only or the encoding is unsupported. On a bodyless response (`HEAD`, `204`, `304`), `Content-Encoding` is an ordinary header.
- **Text eligibility:** Edits need valid UTF-8 without NUL bytes and compatible original and final `Content-Type` charsets; a new body after a bodyless status checks only the final type. Other buffered bodies are read-only and viewable in Hex. A changed or re-encoded body clears `req.GetBody`, trailers, validators, digests, and range headers, and sets a new `Content-Length`.
- **Cleanup:** Abort, client disconnect, proxy stop, or quitting during a pre-read interrupts the network read and joins its callback before spool stores close; an aborted HTTP/1 request read ends the exchange. Spool files are deleted once active body readers close, on every platform including Windows.

## Timing and Retention

- **Timing and released streams:** Paused requests keep their real upstream transport timestamps; paused responses use downstream send timing and never report completion while paused. Stopping a released streaming response preserves captured headers and bytes as canceled without error, whereas Abort, deadlines, and truncation remain errors. See [Traffic Metrics and HAR](traffic-metrics-and-har.md) for the exact timing and stream rules.
- **EOF before headers:** Upstream EOF before complete response headers is reported with that stage and gets the proxy's `502`; it creates no response pause and is not recorded as an origin status.
- **Retention:** The `Paused` row state and execution records (rule, outcome, reason, wait time) are memory-only; spilled entries and HBIN histories omit them, and the HBIN v3 and HAR formats are unchanged.

## Desktop

- **Rules:** Breakpoints follows Rewrite Rules in the sidebar (`Primary+7`). With the search filter cleared, saved rules reorder by drag. Broad patterns (`*`, `*://*`, `*://*/*`, `http://*`, `https://*`, `http://*/*`, `https://*/*`) show a system-proxy warning.
- **Executor window:** Opens and takes focus only when the queue goes from 0 to 1. It registers no application shortcuts, runs its 1-second elapsed timer only while visible with waiting items, and asks on close (Execute All / Abort All / Cancel). Waiting items and unsaved rule drafts both take part in quit and update prompts.
- **Layout:** The queue starts at 290 DIP and resizes between 220 and 420 DIP. Each row shows the direction, URL, rule position, and elapsed wait; the count and bulk actions sit in a fixed footer. The editor's top line holds the method badge or a numeric status selector, the highlighted URL, a Rewritten badge when a rewrite changed the URL, and Execute / Skip Remaining / Abort. Skip Remaining executes the draft and skips later rules in this phase.
- **Tabs:** Requests have Query parameters, Request headers, and Request body. Responses have Response headers, Response body, and Original request (method, original and final URL, protocol, rule position). Counts and a dot mark nonempty content, and the query and header toolbars add, clear, or revert rows.
- **Body pane:** Bodyless, loading, and unavailable bodies show a centered message; streaming and standard read-only reasons follow the interface language. Buffered read-only bodies keep their Text and Hex views under a warning.
- **Revert:** **Revert changes** returns query rows, headers, status, and body to the paused snapshot, clears the error, and recreates the editor without undo history; it is disabled for a clean draft. **Revert tab** affects only that tab. A status change that alters body eligibility also recreates the editor.
- **Footer:** Shows the paused rule and protocol; on HTTP/1, an info tooltip explains pipeline waiting and the effect of Abort.

## Verification

Run the HTTP breakpoints checks in [AGENTS.md](../../AGENTS.md#verification), `task vet:ui`, the executor and rule render tests, and `task verify`. Native window focus, system-proxy capture, and quit/update flows need manual checks on Windows, macOS, and Linux.
