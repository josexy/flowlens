# Design

## Context

See `proposal.md` for scope. Live MITM exchanges pass through `ProxyService.httpInterceptor` using `xhttp` and `mitmproxy-go/v2`; the dependency pins are recorded in `verification.md`. Live rewrite rules already provide revisioned SQLite rules with background readiness, `body_spool` buffering up to 8 MiB, ordered header-block overrides, a downstream response-send observer, and `ErrDropHTTP` aborts.

These transport and runtime constraints shape the design:

1. **HTTP/1 cannot see a disconnect behind an unread body.** `mitmproxy-go` watches the client socket only after the request body reaches EOF, so pausing with an unread body tail could pin a queue slot forever.
2. **`bodyspool.Store.Read` holds its lock while reading.** Closing the store from a timeout callback would deadlock, and `AbortHTTPRequestRead` invalidates an HTTP/1 connection, which then requires `ErrDropHTTP`.
3. **Header-block overrides are layouts, not values.** Wire-block accessors always report the original blocks, so sequential transforms must carry an explicit effective message.
4. **There is one response-send observer.** Setting it replaces the previous callback, and entry holds settle at body completion or at that observer.
5. **Topics publish synchronously; views run on the main thread.** Secondary windows register with `Runtime.Dispatcher`, honor `CanQuit` on close, and join the application quit guards.

## Goals and Non-Goals

**Goals:** Reuse the rewrite wildcard syntax without regressions; a linearized, deadlock-free broker across pause, resolve, body reads, drain, cancellation, proxy stop, and shutdown; cleanup of spool files and streams on every path, including Windows reader leases; protocol-correct HTTP/1, pipelining, and HTTP/2 without leaking transport details into the UI; bounded memory for up to 64 pauses.

**Non-Goals:** See `proposal.md`. `xhttp` is unchanged; two focused `mitmproxy-go` fixes were approved on 2026-12-01 and 2026-12-02.

## Decisions

### 1. Shared URL matcher

Move the rewrite matcher, including its exact capture API, to `internal/pkg/urlpattern`. Rewrite target expansion depends on original-case captures and numbering, so converting patterns to `regexp` or a boolean matcher was rejected. Patterns stay within 1–16,384 UTF-8 bytes.

### 2. Breakpoint service

`internal/services/breakpoint_service` imports neither the proxy, `mitmproxy-go`, nor desktop packages, and defines its own detached DTOs.

- **Rules:** `breakpoint_state` (`id=1`, `enabled`, `revision`) and `breakpoint_rules` are created with `CREATE TABLE IF NOT EXISTS`. `internal/pkg/ruleset`, shared with rewrite rules, owns loading, readiness, and revisioned mutations: they validate and compile, commit against the expected revision, publish an immutable snapshot, and emit `Changed`. The breakpoint kind adds its columns, comparison, compile step, and a publish hook that sets the broker's admission gate. Rules load in the background after synchronous database consumers; `ProxyService.Start` waits on `WaitReady`.
- **Broker:** Items move `preparing → pending → validating → resolved | canceled | aborted`. `Reserve` checks shutdown, the master switch, and capacity before any body is read. `Resolve` validates outside the lock against a detached copy; a failed validation returns the item to `pending`, and a stale one disposes of its prepared result. Every change bumps a queue revision that is published outside the lock, and UI stores ignore older revisions. `DisableAndResolveAll` flips admission and drains every item, including preparing ones, at one linearization point. `Shutdown` runs before proxy shutdown, aborts every item, and waits for body readers and validators, never forwarding unapproved requests.

### 3. Bodies and contexts

- **Waiting signal:** `Pause` reports whether the item actually reached Waiting and only then runs its callback, so an item drained during preparation never publishes Paused or starts wait timing.
- **Contexts:** The exchange context covers the whole exchange. Pre-reading uses one of 4 slots, and the slot wait and the read each have a 10-second deadline. The pause has no timeout and ends on a decision, disconnect, proxy stop, drain, or shutdown.
- **Timeouts degrade:** While a deadline is set, each network read runs in its own goroutine, so an expired deadline ends the spool read and releases its lock without closing the body. The read prefix and any read in flight are stitched back; requests skip with `request body timed out`, and responses pause headers-only.
- **Interruption:** Only canceling the exchange or reservation aborts the network read (`AbortHTTPRequestRead` or `resp.Body.Close`). The callback is joined before the spool store closes, and an aborted HTTP/1 request read returns `ErrDropHTTP`.
- **Size policy:** Requests over 8 MiB skip, with the read prefix stitched back, so every paused request has its body fully read and HTTP/1 disconnect detection works. Responses over 8 MiB and streaming responses pause headers-only. Encoded and decoded bodies are each capped at 8 MiB to guard against compression bombs.
- **Encodings:** Multi-value `Content-Encoding` decodes in reverse and re-encodes in order. Text needs UTF-8 without NUL bytes and compatible charsets. Changing the encoding without editing text re-encodes the body, or fails validation if that is impossible.
- **Ownership:** The exchange's body owner holds the stream and spool store. The broker reads only through a leased `BodyReader`; on forwarding, the store moves to the forwarding reader, and on abort or shutdown the owner waits for leases before closing it, which keeps Windows from deleting open files.

### 4. Effective message and timing

- One exchange-scoped effective message carries ordered fields, truncation flags, the hidden pseudo-header layout and HPACK sensitivity, URL, status, and body owner through anti-cache/compression → rewrite → each breakpoint. Wire blocks are never re-read, and a rewrite routing target survives later query edits.
- Validation lives in `proxy_service`: header syntax, no user pseudo-headers, no HTTP/2 connection headers, a strict `Host`, and the 64 KiB HTTP/1 head limit. Status edits follow the table in the spec (`200–599`, unchanged codes preserved, `204`/`304` drop the body, `206` edits require `200`). A changed body clears `GetBody`, framing, trailers, validators, digests, and range headers.
- Response timing is resolved once after the whole response chain: a changed or actually paused response uses downstream send timing, and otherwise the deferred upstream timing is replayed. Request pauses never fabricate transport timestamps. Entry holds last until terminal transfer or failure.
- Stopping a started streaming response publishes canceled metrics and keeps the captured response; Abort, unsent failures, deadlines, and truncation keep their errors. EOF before usable response headers is annotated with that stage without changing `errors.Is` identity or recording the proxy's `502` as an origin status.
- `Pending` has its own `PauseID` and an optional capture-generation reference, so late updates after clearing or restarting capture are ignored. `TrafficEntry` gains memory-only `BreakpointState` and `BreakpointExecutions` (latest 64, reasons cut at 512 runes), with live-event size accounting and deep clones.

### 5. Desktop

- **Stores:** Rewrite and breakpoint rules share the generic `store.RuleStore` for drafts, revisions, and reordering; `BreakpointStore` adds only **Disable & Execute All**. `BreakpointQueueStore` reconciles by queue revision and keeps per-item drafts, with stable query row IDs, and loads only the selected body.
- **Memory:** Deselecting an unedited item drops its body. The code view is recreated on selection, restore, or body-eligibility changes so undo history does not leak, and highlighting is off for large bodies.
- **Rule view:** Sidebar section after Rewrite Rules (`Primary+7`), master switch with **Disable & Execute All**, drag reordering, and a broad-pattern warning. The rule list, page frame, delete dialog, and quit prompt come from `internal/desktop/ruleview`, shared with rewrite rules, so one application guard type serves both rule views.
- **Executor window:** Modeled on the settings window. It has no shortcut dispatcher, opens and focuses on `0 → 1` only, runs its timer only while visible with items, prompts on close, and adds a quit guard for waiting items. Its status selector is numeric, and body-only states are centered.
- **Main window:** `Paused` row badges, an Open breakpoint action, a status-bar badge, and skip toasts. Overview does not show execution records.

## Risks and Trade-offs

- **Paused first request on HTTP/2:** An origin may close a TLS connection that never received the HTTP/2 preface. `mitmproxy-go` PR #25 completes connection setup before the interceptor runs, without sending request content early.
- **HTTP/1 `Connection: close` disconnects:** The pipeline waited for its writer without watching the client. `mitmproxy-go` PR #23 adds a close watcher that cancels the session on FIN/RST.
- **A broad rule with the system proxy on can stall all traffic:** The queue cap with pass-through, the status-bar warning, the master switch check in `Reserve`, **Disable & Execute All**, and the broad-pattern warning mitigate this.
- **HTTP/1 head-of-line blocking:** Abort closes the connection, and later pipelined items wait; the UI explains this, while HTTP/2 isolates streams.
- **Window focus differs by OS:** Focus is requested only on `0 → 1`, alongside a persistent status-bar badge; native checks remain open (Task 6.2).
- **Large bodies:** The 8 MiB cap, asynchronous reads, editor recreation, and plain-text mode for large documents keep the editor responsive.

## Migration

The new tables are created idempotently and start disabled; no schema version or data migration is needed, and older builds ignore them. Reverting the feature leaves settings, HBIN histories, rewrite rules, API Collections, and plugins untouched.
