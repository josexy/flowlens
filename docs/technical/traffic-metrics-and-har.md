# Traffic Metrics and HAR

This reference specifies how FlowLens measures timings and sizes, maps traffic to HAR 1.2, persists sessions in HBIN, enforces recording admission, and bounds capture memory. For UI import/export workflows, see the [User Guide](../user-guide.md#history-and-har).

## Timing Sources

FlowLens captures request-attempt start, request-write end, response first-byte, and response body-end timestamps at the upstream transport boundary. Responses modified by live rewrite rules—or paused at a live breakpoint, even without edits—record downstream send events instead. Live traffic and HBIN histories store all timestamps as Unix microseconds together with each exchange's terminal state.

- **Breakpoint pauses:** A paused response stays incomplete until release; its downstream send timestamps then include the pause in total duration and HAR `wait`. Paused requests keep their real upstream transport timestamps. Breakpoint state and execution records are memory-only and never reach spilled entries, HBIN, or HAR; see [Live HTTP Breakpoints](http-breakpoints.md).
- **Released streams:** When the client stops a streaming response (`text/event-stream`, `ndjson`, `json-seq`) after sending has started, the captured response stays, with a canceled downstream state and no traffic error. Timestamps are the observed send events and an unknown body size stays `-1`. Timeouts, EOF or truncation, and breakpoint Abort keep their errors.
- **Request phase:** The first upstream transport invocation starts the interval. The upstream writer's `WroteRequest` event ends a successful send. Client arrival and body capture callbacks supply neither boundary. Acquiring a connection during the attempt and waiting for more input during a streaming upload can extend this interval.
- **Live updates** record request-write completion and the first response byte independently. Within one pending interface batch, a newer timing snapshot for the same request replaces the earlier one at the newer event's position if it covers every earlier section and preserves rule state and timing source. This happens before applying the 512-event and 4 MiB limits. Other events for that request, a capture reset, or a flush end the group. A write that finishes in an earlier batch still shows the wait before the first byte arrives. History and HAR retain the original measurements.
- **Retries:** Retrying preserves the first invocation's start and clears the previous write end and response times. The request interval includes retry overhead.
- **Unknown values:** Failed, canceled, pending, and incomplete exchanges keep `-1` rather than fabricating completion timings.
- **Connection phases:** DNS, TCP connect, and TLS handshake durations come from `mitmproxy-go` connection metadata. They belong to the underlying connection, are shared by every request reusing that connection, and are **not** added to an exchange's Total Duration.
- **DNS cache hits:** A shared DNS cache hit records a DNS duration of `0`. Initial lookups, expired entries, and coalesced in-flight queries keep their measured durations; cache-lookup overhead remains inside the connection setup interval.
- **Clock alignment on Windows:** Connection setup and upstream HTTP exchange timestamps share a high-resolution monotonic clock. The downstream writer uses the system clock, so closely spaced timestamps can appear out of order. Check causality at the callbacks.

### Network Conditions observation boundaries

[Network Conditions](network-conditions.md) keeps the selected profile, rule, jitter offset, actual waits, and both sides of the exchange in a live snapshot. These details stay out of Overview, spill files, HBIN, HAR, and other exports. The table, timeline, history, and HAR use the same primary metrics as other traffic.

| Observation | Timing and size |
| --- | --- |
| Upstream | Keep transport events and encoded counts even if a later send fails. Retries retain the first start and replace superseded attempt endpoints and counts. |
| Simulation | Measure delay and bandwidth waits separately per direction, including interrupted waits. Backpressure can extend upstream writes or delay EOF. Adding or subtracting waits would double-count overlaps. |
| Downstream | One terminal callback reports the first write, end, bytes, and outcome. HTTP/1.1 counts written entity bytes. HTTP/2 counts bytes accepted by the writer and checks the final flush. Neither confirms client receipt. |

For an ordinary shaped response, capture processes each chunk before its download wait. The primary completion update follows the final cache write and keeps the upstream end timestamp. Canceling the wait for the last chunk leaves the captured bytes available. Closing an unread stream leaves its size unknown (`-1`). A confirmed empty body has size zero.

For example, if a six-byte response is read before a breakpoint and replaced with 15 bytes, the live upstream count stays six. The primary response uses the downstream send of 15 bytes. A response released unchanged after a pause also uses downstream timing. An unsent response has no write start (`-1`).

### Overview timeline

The upstream connection and HTTP exchange use separate scales. Setup may precede or overlap the first upstream attempt. Its bar spans the first measured phase through the last, with gray for intervals between phases. It requires a completed TCP connect, a completed handshake for TLS, and complete, ordered observations for the phases present. Direct IP connections can omit DNS. Partial or overlapping measurements keep their individual values without a combined setup bar.

FlowLens infers reuse from the unfiltered capture or history. It matches the local connection addresses and establishment time together with the upstream TCP start and end timestamps. The earliest upstream request in each match shows setup in color, with the smaller entry ID breaking ties. Later requests show **Reused** and the original setup phases in shades of gray. A lighter shade marks intervals between phases. The HTTP colors and total stay unchanged. A redial has a different TCP interval. Neither a zero DNS duration nor setup preceding the request establishes reuse by itself. With no earlier matching observation, the timeline shows available phases even if the connection predates capture.

The HTTP bar spans request start to response end. Adjacent phases share pixel boundaries. Concurrent upload and response intervals share the same horizontal space and contribute only once to the total.

Tooltips use the same pixel boundaries as the summary bars. They display local timestamps and durations at microsecond precision, including the time from the start of each group's measured axis to a later phase. The compact row values continue to round durations of at least one millisecond. A live wait begins at the observed upstream write completion. Its end and duration stay unknown until the first response byte arrives.

### Traffic timeline across requests

The optional **Traffic timeline** above the table uses filtered row metadata. A bar counts exchanges active at any point in its time interval. Each request contributes once to every bucket it overlaps, from measured request start up to but excluding response end. A measured point contributes once. For example, requests spanning [0, 3) and [1, 2) seconds plus a point at 2 seconds produce totals of 1, 2 and 2 across three one-second buckets. If the second request failed, the middle bar contains one other and one abnormal request.

Transport failures, HTTP 400–599 and valid final nonzero native gRPC codes mark an exchange abnormal across its interval. Multiple causes count once. Cancellation alone and absent RPC status do not establish failure. A deadline or incomplete transfer reported as EOF takes precedence over a simultaneous cancellation. For older canceled records, the timeline also recognizes a preserved deadline or EOF error, including a wrapped cause at the end of the message.

The chart extends an in-progress live HTTP request to the refresh time for display only. WebSocket timing covers the handshake. Missing or inverted intervals, including unfinished saved streams and raw TCP tunnels, count separately as unavailable. The chart never writes measurements back to the record. A single point displays its own timestamp. Pointer inspection follows the time beneath the cursor across refreshes, while keyboard inspection follows the selected time.

The chart always uses search, tab and category matches before time selection. A drag previews against the axis at pointer press. Release applies a half-open interval in absolute Unix microseconds to the table and distribution. A request counts once if it overlaps, including a request already active at the left edge. Points at the right edge and unavailable intervals are excluded. The same entry can contribute to multiple bars.

## Header and Body Sizes

- **Header size (`metrics.headerSize`):** Computed once as the UTF-8 byte length of the complete head rendered in the **Raw** panel: the start line plus `CRLF`, each displayed header line plus `CRLF`, and the trailing blank `CRLF`. Detail views, traffic totals, HAR `headersSize`, and HBIN all consume this value directly.
  - **HTTP/2:** Uses synthesized start lines (such as `GET /path HTTP/2.0` and `HTTP/2.0 200`). Pseudo-headers mirror the **Raw** panel: `:authority` maps to `host`, `:scheme` is omitted, and `:method`, `:path`, and `:status` move into the start line. This is a logical text size that excludes TCP/TLS framing, HPACK compression, and HTTP/2 frame overhead.
  - **HTTP/1:** Uses origin-form paths, authority-form targets for `CONNECT`, and `*` for `OPTIONS`.
  - **Unknown sentinel:** Missing metrics, truncated headers, or an unavailable start line produce `-1`. Normalized fallback headers without raw wire order can still produce a known size.
- **Body size (`BodySize`):** Counts entity bytes after transport encoding, matching the bytes actually sent or received on the wire.

Captured bodies are decoded for inspection while the original encoded bytes are forwarded unchanged. If a `gzip` or `zstd` checksum fails, capture keeps the bytes decoded before the error, including the final decoded `zstd` block, and drains the remaining encoded stream. HTTP Request Editor sends and body rewrite rules still report decoding failures.

Live inspection, HBIN history, and exports distinguish a missing capture from an empty body using the same rule: a readable captured payload is available (including empty or partial captures); without one, only a completed message with an observed body size of `0` is known to be empty. Aborting a waiting breakpoint retains its complete eligible pre-read body in the capture cache before deleting the temporary breakpoint buffer; see [Live HTTP Breakpoints](http-breakpoints.md#body-limits-and-encodings). The snapshot does not imply successful transmission and never supplies transport byte counts or completion timestamps. Bodies without an eligible retained snapshot remain unavailable in live traffic and history.

Body and message file exports accept terminal completed, failed, or canceled messages with readable captured payloads, including retained breakpoint bodies and partial captures. Pending messages remain ineligible. Missing payloads are skipped and counted when the writer reads them; export eligibility does not fabricate successful transport metrics.

## HAR Export

HAR exports stream to a temporary file in the destination directory and atomically rename into place upon completion. Entries whose cached body is missing still export without a body and increment the skipped/unavailable body count in the result.

### Timings

- Timestamps retain microsecond precision; elapsed durations export as fractional milliseconds.
- Each completed DNS, TCP connect, and TLS phase is attributed **once**, to the earliest request in the source capture or history carrying that connection's metadata—regardless of row selection or export order. Exporting only a later request on a reused connection leaves its connection phases at `-1`.
- When connection setup precedes the HTTP exchange (as with HTTPS `CONNECT`), `startedDateTime` shifts to setup start and `time` includes setup.
- `blocked` captures setup and forwarding gaps prior to the exchange. Only the portion of a connection phase overlapping the request interval is subtracted from `send`.
- HAR `connect` includes TLS (`ssl`), so `ssl` is not double-counted when summing `time`. For complete, non-overlapping exchanges, `time` equals the sum of known `blocked`, `dns`, `connect`, `send`, `wait`, and `receive` values. Remaining preparation and retry overhead stays in `send` (noted in `timings.comment`).
- Unavailable or incomplete phases stay `-1`. A failed HTTP send does not clear an already-completed connection phase.
- Overlapping upload and response phases cannot be represented as a serial waterfall, so `wait` and `time` remain `-1`.
- `_connectionTimings` preserves original connection timestamps; other FlowLens extension fields preserve original request/response timestamps and terminal states.

### Request Bodies

- **Structured forms:** Complete URL-encoded and multipart bodies up to `4 MiB` and `1,000` parameters export as `postData.params`, preserving parameter order, duplicates, empty values, filenames, and part content types. Binary multipart values use Base64 with a per-parameter `_encoding` extension. Per the HAR spec, structured forms omit `postData.text`, and multipart boundaries are represented structurally rather than as raw text.
- **Raw fallback:** Larger forms, incomplete or malformed bodies, and unsupported form encodings export as raw `postData.text`; binary raw bodies add `_encoding: "base64"`. HAR readers that ignore `_encoding` cannot reconstruct those binary payloads.

### Redaction

The **Redact HAR Exports** setting (**Settings > Storage > Export**) is off by default. When it is on, capture and saved-history HAR exports redact every exported entry. Each export reads the saved value once, when it starts. CSV, Request, Response, Headers, Body, and Request + Response exports are never redacted.

- **Names:** One fixed list, compared case-insensitively after removing `-`, `_`, and `.`. A name matches when it equals `auth`, `pwd`, `otp`, `session`, `csrf`, `xsrf`, `jwt`, `assertion`, `codeverifier`, or `cookie`, or ends with `authorization`, `token`, `secret`, `password`, `passwd`, `passcode`, `apikey`, `privatekey`, `signature`, `credential`, or `sessionid`. URL query, fragment, and form parameters also match `code`, `key`, and `sig`. For example, `access_token` and `X-Amz-Security-Token` match, while `token_type`, `Sec-WebSocket-Key`, and `Access-Control-Allow-Credentials` do not.
- **Headers:** Matching header values become `[REDACTED]`. `Authorization`-style values keep their scheme word, as in `Bearer [REDACTED]`. `Cookie` and `Set-Cookie` keep cookie names and `Set-Cookie` attributes and replace only cookie values, so the `cookies` arrays agree with the headers. Header names, casing, order, duplicates, and empty values are unchanged.
- **URLs:** User info becomes `%5BREDACTED%5D`. Matching query and fragment parameters with non-empty values get the value `%5BREDACTED%5D`. This applies to `request.url`, `queryString`, the HTTP/2 and HTTP/3 `:path` header, `Location` and `redirectURL`, `Referer`, `Content-Location`, and URLs inside `_error`. The rewrite works on the raw text, so encoding, order, duplicates, and URLs that do not parse stay byte-identical apart from the replaced values. `queryString` is derived from the redacted URL.
- **Bodies:** Structured form parameters (see [Request Bodies](#request-bodies)) with matching names get the value `[REDACTED]`; a redacted binary file part also loses `_encoding`. Request and response bodies with a JSON media type (`application/json`, `text/json`, or a `+json` suffix) are rewritten when they are valid UTF-8 JSON of at most `4 MiB`: every non-null, non-empty scalar under a matching key, including inside nested objects and arrays, becomes `"[REDACTED]"`, and all other bytes, including formatting, are kept. JSON keys do not match `code`, `key`, or `sig`. Larger, malformed, Base64, binary, and other bodies, and forms that fall back to raw text, are exported unchanged.
- **Limits:** Matching uses names only. Secrets in URL paths, under unlisted names, or in other body formats, including binary Protobuf messages, remain visible.
- **Local details:** `_app.path`, `_clientAddress`, `_clientAddressFamily`, and `_clientPort` are omitted. The process name, ID, and PID, the server address, and connection IDs remain.
- **Metrics:** `headersSize`, `bodySize`, `content.size`, `compression`, `timings`, timestamps, and states keep the values an unredacted export writes, including `-1`. `content.size` therefore describes the captured body, not the redacted text. Empty and missing bodies stay distinct, and the missing-body count is unchanged.
- **Marker:** A redacted file's `log` carries `"comment": "Sensitive values were redacted by FlowLens."` and `"_redacted": true`, and the export notification says that sensitive values were redacted. With the setting off, the output is identical to builds without it.
- **Memory:** Redaction buffers each inspected JSON body up to `4 MiB` plus its rewrite. HAR exports run one at a time, which bounds the total.

## HAR Import

- **Headers:** Header arrays preserve order, duplicates, casing, and empty values, with wire order marked unavailable.
- **Bodies:** Text and Base64 bodies are supported; decoded payloads are not decompressed again. URL-encoded `postData.params` can reconstruct a request body, whereas multipart parameters without raw text cannot reproduce original wire bytes and are marked unavailable. Missing bodies stay distinct from genuinely empty bodies.
- **Timings:** Valid FlowLens timestamp and state extensions take precedence. Standard HAR timings convert from milliseconds to microseconds while preserving total duration and known stages; pre-send waiting and connection costs join the request interval without double-counting TLS. Missing, inconsistent, or failed timings remain unknown (`-1`).
- **Sizes:** Header size is recomputed using FlowLens's **Raw** panel convention. Body sizes are taken from HAR `bodySize` rather than decoded text length.
- **Redacted files:** `[REDACTED]` values are imported as literal text. Import neither flags nor rejects redacted files.
- **Unsupported fields:** Pages, cache entries, standalone cookie attributes, WebSocket frames, and unknown extensions are dropped. Re-exporting an imported history therefore does not reproduce every original field, and `blocked` may merge into `send`.
- **Storage mapping:** Imported entries map directly into standard traffic fields with no special source label and without changing the HBIN format version.

## HBIN History Format

| Version | Read / Write | Notes |
| --- | --- | --- |
| **v3** | Read and write | Stores binary WebSocket messages as raw bytes instead of Base64 |
| **v2** | Read only | Added upstream connection timestamps; binary WebSocket payloads decoded from Base64 on read |
| **v1** | Read only | Connection timings display as unavailable (`—`); binary WebSocket payloads decoded from Base64 on read |

Earlier development-only layouts are unsupported, and files with unknown versions are skipped without being deleted. Body records use `zstd` frames written with a `1 MiB` window. Frames with windows up to `8 MiB`, including those written by older builds, are readable; a frame that declares a larger window is rejected rather than allocated.

Saved history display names are overridden in `flowlens.db` by the `history_aliases` table, keyed by the history key. Renaming never rewrites `.hbin` or `.hidx` bytes or invalidates cached entry offsets. A present row with an empty name explicitly clears an embedded capture name or imported HAR filename; without a row, the embedded name is used. Overrides are removed only after successful disk deletion during individual deletion, Clear All, Clear Cache and History, or retention cleanup. A clean directory refresh also removes orphan overrides while preserving active captures and keys with any remaining history data, index, or backup file, including unsupported versions; recovery or directory-read failures prevent orphan pruning. Copying history files without `flowlens.db` carries only their original embedded names, not these overrides.

### History Reads

The [history service](../../internal/services/history_service/history_service.go) separates browsing, inspection, and full-record actions for HBIN v1–v3.

| Operation | Data read |
| --- | --- |
| `ListHistoryEntries` | Row summaries for display, filtering, sorting, categories, and action availability. Summaries are never written back to HBIN. |
| `GetHistoryEntry` | Complete metadata, including ordered headers, trailers, TLS details, and certificates. |
| `InspectHistoryBody` | Request and response bodies plus [WebSocket previews](#websocket-payloads) on first demand from **Raw**, **Body**, or **WebSocket**. |
| [`InspectGRPC`](../../internal/services/history_service/grpc.go) | [Paged messages](#grpc-history-and-message-paging) for one native RPC. The caller closes the snapshot. |
| `GetHistoryBody` | Both HTTP bodies and all WebSocket payloads. |
| `GetHistoryDetail` | Complete metadata and original payloads. If body decoding fails, the result still includes the metadata. |

Summaries keep protocols, metrics, addresses, process data, connection timings, TCP ALPN, and message presence, truncation, and order flags. Each message keeps the first case-insensitive `Content-Type` match with its original casing and value, even when empty. Bounded reads validate counts, flags, and truncation while skipping certificates, unused TLS fields, and other headers and trailers except for the gRPC status below.

For native gRPC, summaries parse a single `grpc-status` from trailers or a trailers-only response. Values over ten bytes, duplicate codes, conflicting sources, and truncated fields invalidate the result. The scan keeps the parsed code and flags without retaining the status field. The [status column](../user-guide.md#grpc) combines HTTP and RPC codes. Sorting, HTTP filters, and transport completion still use HTTP semantics.

Each scan shares up to 4,096 distinct strings of at most 256 bytes and reuses identical metadata across adjacent rows. The string lookup table expires with the scan. Contiguous IDs need only a starting ID and two 32-bit offsets per row in the [cached index](memory-diagnostics.md#what-flowlens-keeps-on-purpose). Gaps require an ID lookup table. The on-disk index still stores each ID.

Changing rows or closing the panel cancels [detail reads](memory-diagnostics.md#detail-loading) and discards late results. Reopening details retries a failed read. **Copy raw HTTP message** requires an available payload. Copy as cURL, editing, resend, and export read their inputs independently of the panel.

Decoded HBIN bodies pass directly into immutable views and survive decoder reuse. A live view copies a snapshot of the bytes received so far. Saves and spills can share a finished in-memory body read-only.

### Saving a Capture

- **Schedule** — The first periodic check runs after 60 seconds. After each save, the next check waits `max(60s, 5 × saveDuration)`. Shutdown, restart, and cache cleanup trigger immediate saves.
- **Writes** — The writer encodes in-memory entries, copies spilled records directly into its write buffer, and indexes their new offsets. It streams in-progress cache files up to the bytes already received. Temporary files replace the history pair atomically.
- **Size limit** — HBIN v3 uses 32-bit offsets. A save exceeding 4 GiB of encoded data fails and is logged. The session cache remains exportable until the session ends.

### gRPC History and Message Paging

HBIN stores the captured bodies, including five-byte frame prefixes and per-message compression. Each direction numbers complete messages from one. A zero-length message still has a prefix. Missing bodies, empty bodies, and incomplete frames remain distinct. The history pair contains no message timestamps, cross-direction sequence, or schema selection.

| Stage | Behavior |
| --- | --- |
| Live capture | Each direction keeps one partial page and the completion signal for its latest write. A single worker drains up to 4 MiB of queued pages in order. Each direction's file contains contiguous pages of 256 offsets, lengths, compression flags, a direction, and a checksum. A window reads at most two pages. A failed index can be rebuilt from captured bytes. |
| Spill and deletion | Spilling preserves the live match and full pages. The session journal stores metadata and partial pages together. Deletion removes the call's full pages and retires its record before the space can be reused. Removing the last call closes the journal. Clearing a capture detaches the old index from streams that continue forwarding. |
| Save | Snapshot both byte counts under the call lock, then limit each reader to its captured prefix. Partial frames remain in the body. Later appends mark the next save dirty. |
| Reopen | `InspectGRPC` scans only the selected call with bounded buffers and cancellation. It rebuilds temporary pages and uses the current Proto Library. Closing the reader releases its pages and decoder. When both gRPC panes are hidden, a completed inline document can survive without the reader. Opening message details or exporting the frame reopens the source as needed. |
| Preview and export | A late seek may decode preceding zstd data. Forward reads reuse the decoder. The shared frame cache holds at most 512 frames and 32 MiB. Preview limits each payload to 16 MiB both before and after gzip decompression. Frame export streams the original bytes. |

The gRPC client keeps a separate conversation log outside HBIN. The client encodes submitted messages before queuing them and stores validated, decompressed reply bytes. On completion, error or cancellation it closes the connection, drains the index writer, closes writable files and drops unsent input. The open tab retains the original definition, metadata, status and logged messages. Reads reopen spooled files on demand. Repeating a call or closing its tab invalidates the old result immediately and schedules file removal. Shutdown waits for pending removals.

## Recording Admission

**Pause Recording** controls capture admission without interrupting proxy forwarding:

- **One-time decision:** Admission is evaluated once when the HTTP interceptor registers a request, the WebSocket interceptor registers a successful handshake, or the raw TCP interceptor sees a new tunnel. HTTP requests on reused connections are admitted independently.
- **Skipped traffic:** Unadmitted exchanges create no traffic entry, cached body, metrics record, or process-attribution subscription, and are never retroactively added when recording resumes. Unrecorded WebSocket frames are still read, forwarded, and released normally.
- **In-flight traffic:** Exchanges admitted before pausing continue recording to completion—including downloads, SSE streams, and every message on existing WebSocket connections—so existing rows and totals can still update while paused.
- **Unchanged proxy behavior:** TLS handling, rewrite rules, breakpoint rules, upstream proxy settings, live request options, and system proxy settings continue operating without dropping connections. Connection-level process lookup stays available for subsequent admitted requests on reused connections.
- **State lifetime:** Pause state is process-local and never saved to settings or history. An explicit **Start Proxy** enables recording; configuration-driven listener restarts preserve pause before accepting connections. **Clear Traffic** and capture-session restarts preserve pause while keeping their standard generation and cleanup rules. Existing entries remain readable, periodically savable, and exportable while paused; HBIN and HAR formats are unchanged.

## Capture Memory

The live table shows up to 5,000 entries. The proxy also keeps older entries while an HTTP exchange, body producer, WebSocket connection, or process lookup is active. If forwarding fails before reading an upload, the interceptor closes the body so its decoder can exit and the entry can settle.

Decoded HTTP bodies move to the session cache above the configured threshold (10 KiB by default). After a write failure, the written prefix stays on disk. Capture buffers the unwritten tail and retries after another MiB arrives. Readers see the prefix and tail in order. If storage remains unavailable, the tail can grow for the lifetime of the stream.

### Spilling Settled Entries

The [background writer](../../internal/services/proxy_service/capture_spiller.go) moves settled entries outside the newest 5,000 to disk in batches of up to 256. New entries wake it above 5,256 in-memory entries. The last producer finishing an exchange wakes it above 5,000, even if traffic has stopped.

Segments in `cache/<session-uuid>/spill-NNNN.hbin` use the HBIN v3 header and a zstd record for both bodies and WebSocket messages. The next entry starts a new segment once the current one reaches 1 GiB. An ID-sorted index uses about 24 bytes per entry. Totals, history saves, exports, and individual actions include spilled entries.

| Storage fault | Behavior |
| --- | --- |
| Session cache unavailable | The proxy keeps all entries in memory. |
| HTTP body unavailable before encoding | The writer marks that side unavailable and preserves the other side. |
| Cached data fails to read during encoding | The writer logs the fault, skips that entry for five seconds, and continues with readable entries. |
| Segment write fails | Unwritten entries stay in memory. The writer logs the fault and retries with exponential backoff from 1 to 30 seconds. Shutdown interrupts the wait. |

Deleting a spilled entry removes its index record and attempts to overwrite its bytes with zeros. Failed cache-file removals remain tracked for retry, including files held open on Windows. Clearing capture drops the session data. See [cache cleanup](../user-guide.md#cache-lifecycle-and-cleanup) for restart, shutdown, and crash recovery.

### WebSocket Payloads

Messages above the same body-cache threshold go to `<id>_ws.body` in the session directory. If the write fails, the message stays in memory.

`InspectTrafficBody` defers reading spooled messages. For spill segments and saved histories, `DecodeTrafficPreview` defers messages whose stored payload exceeds 256 bytes. Deferred text keeps up to 256 bytes at a UTF-8 boundary plus an ellipsis when shortened. Binary rows show the original size.

Opening a row reads its full payload, even if the entry moved to a segment after the preview loaded. HBIN reads decompress up to the selected message and skip the preceding payloads. Full reads and saves use original bytes. Neither previews nor deferred readers are persisted.
