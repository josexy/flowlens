# Traffic Metrics and HAR

This reference specifies how FlowLens measures timings and sizes, maps traffic to HAR 1.2, persists sessions in HBIN, enforces recording admission, and bounds capture memory. For UI import/export workflows, see the [User Guide](../user-guide.md#history-and-har).

## Timing Sources

FlowLens captures request-attempt start, request-write end, response first-byte, and response body-end timestamps at the upstream transport boundary. Responses modified by live rewrite rules—or paused at a live breakpoint, even without edits—record downstream send events instead. Live traffic and HBIN histories store all timestamps as Unix microseconds together with each exchange's terminal state.

- **Breakpoint pauses:** A paused response stays incomplete until release; its downstream send timestamps then include the pause in total duration and HAR `wait`. Paused requests keep their real upstream transport timestamps. Breakpoint state and execution records are memory-only and never reach spilled entries, HBIN, or HAR; see [Live HTTP Breakpoints](http-breakpoints.md).
- **Released streams:** When the client stops a streaming response (`text/event-stream`, `ndjson`, `json-seq`) after sending has started, the captured response stays, with a canceled downstream state and no traffic error. Timestamps are the observed send events and an unknown body size stays `-1`. Timeouts, EOF or truncation, and breakpoint Abort keep their errors.
- **Retries:** A retry replaces the timestamps of the stale attempt.
- **Unknown values:** Failed, canceled, pending, and incomplete exchanges keep `-1` rather than fabricating completion timings.
- **Connection phases:** DNS, TCP connect, and TLS handshake durations come from `mitmproxy-go` connection metadata. They belong to the underlying connection, are shared by every request reusing that connection, and are **not** added to an exchange's Total Duration.
- **DNS cache hits:** A shared DNS cache hit records a DNS duration of `0`. Initial lookups, expired entries, and coalesced in-flight queries keep their measured durations; cache-lookup overhead remains inside the connection setup interval.
- **Clock alignment on Windows:** Connection setup and HTTP exchange timestamps share a single high-resolution monotonic clock.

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
- **Limits:** Matching uses names only. Secrets in URL paths, under unlisted names, or in other body formats are not detected.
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

For inspection, decoded HBIN request and response bytes are owned by their read operation and transferred directly into immutable body views. Reader cleanup and decoder-pool reuse cannot change those views. Live capture readers copy a body still arriving, so each read keeps the bytes received when it started. A finished in-memory body never changes and is shared read-only, so saves and spills write it without a copy; body views still copy it. This does not change empty versus unavailable bodies, binary payloads, or the streaming HAR/traffic export paths.

History browsing retains lightweight rows with message protocols, metrics, first content types, connection addresses, process details, and TCP ALPN needed by existing columns, filters, categories, and action availability. Full ordered headers, trailers, TLS/certificate details, and bodies are reread for inspection and actions. Summary rows are never used as full request/export inputs and are not written back to HBIN. File reads are buffered and cancellation-aware; replacing or closing a selection prevents stale results from repopulating it.

History inspection reads complete metadata first and requests the body record only when Raw, Body, or WebSocket needs it. Headers and certificate details do not wait for body decoding. Complete action reads remain independent of inspection state. Each read stage is cancelable and publishes only for the current selection. A body failure leaves readable metadata available and does not retry on every redraw. Reopening details allows a fresh attempt.

Up and Down defer inspection reads until 120 ms after the last row change. History counts that wait toward its 180 ms transition. Live capture detaches the previous subscription immediately and starts its 180 ms loading deadline when inspection resumes. Further selections do not restart a running deadline.

One previous detail may remain visible, separate from the current selection, with content and tabs disabled without dimming and close still available. The active panes switch together when their metadata, required payload and any initial image decoding, form parsing or SSE parsing are ready. Timeout, read failure, close, deletion or history replacement releases the previous detail even without another panel frame. Slow reads and preparation share a loading indicator. Initial loading indicators wait 180 ms. Raw copy remains disabled until its payload is available.

For HBIN v1-v3 list reads, the shared decoder skips the encoded payloads of nonessential fields instead of decoding and then discarding them: header names/values other than the first case-insensitive Content-Type, all trailers, certificates (including subject/issuer and name arrays), and TLS fields other than selected ALPN for TCP rows. The first Content-Type keeps its original casing and value, including an empty value before a duplicate. Message presence, truncation/order flags, metrics, process data, and connection timings retain their normal semantics. Skipping uses bounded reads rather than seeking past data, preserving count/flag validation, truncation errors, and cancellation without allocations proportional to the skipped payload size. Complete decoding and the stored format are unchanged.

- **Periodic and terminal saves:** Live capture persists to its history pair every `60` seconds while modified, and immediately on shutdown, restart, and cache cleanup. After a periodic save completes, the next save waits `max(60s, 5 × saveDuration)` (for example, a 30-second save schedules the next save 150 seconds later). Each save writes to temporary files and swaps atomically. Spilled entries are copied as raw encoded bytes straight into the save's write buffer, with no per-entry copy buffer, and re-indexed at their new offsets; in-memory entries are encoded during save; bodies still streaming are copied from their cache files up to bytes received so far without loading them into memory.
- **4 GiB limit:** HBIN v3 indexes entries using 32-bit offsets, capping any single history at `4 GiB` of encoded data. A save exceeding that limit fails and is logged, while the session's cached data stays exportable until the session ends.

## Recording Admission

**Pause Recording** controls capture admission without interrupting proxy forwarding:

- **One-time decision:** Admission is evaluated once when the HTTP interceptor registers a request, the WebSocket interceptor registers a successful handshake, or the raw TCP interceptor sees a new tunnel. HTTP requests on reused connections are admitted independently.
- **Skipped traffic:** Unadmitted exchanges create no traffic entry, cached body, metrics record, or process-attribution subscription, and are never retroactively added when recording resumes. Unrecorded WebSocket frames are still read, forwarded, and released normally.
- **In-flight traffic:** Exchanges admitted before pausing continue recording to completion—including downloads, SSE streams, and every message on existing WebSocket connections—so existing rows and totals can still update while paused.
- **Unchanged proxy behavior:** TLS handling, rewrite rules, breakpoint rules, upstream proxy settings, live request options, and system proxy settings continue operating without dropping connections. Connection-level process lookup stays available for subsequent admitted requests on reused connections.
- **State lifetime:** Pause state is process-local and never saved to settings or history. An explicit **Start Proxy** enables recording; configuration-driven listener restarts preserve pause before accepting connections. **Clear Traffic** and capture-session restarts preserve pause while keeping their standard generation and cleanup rules. Existing entries remain readable, periodically savable, and exportable while paused; HBIN and HAR formats are unchanged.

## Capture Memory

A live capture targets a window of the newest `5,000` entries. Older exchanges remain in memory while an HTTP exchange, body producer, WebSocket connection or process lookup is still active. If an upload fails before forwarding starts, the interceptor closes its capture reader so the decoder exits and the producer releases its hold.

Older settled entries spill to disk in batches of up to `256`:

- **Spill trigger:** New entries wake the spiller once in-memory entries exceed `5,000 + 256`; the final producer completing an exchange also wakes the spiller whenever more than `5,000` entries remain, allowing older exchanges to spill after traffic subsides.
- **Transparency:** Status-bar totals, saved histories, capture-wide exports, and per-entry actions (details, resend, edit, copy, export, delete) seamlessly include spilled entries.
- **Location:** Spill segments are stored as `spill-NNNN.hbin` files inside the session body-cache directory (`cache/<session-uuid>/`), rolling to a new segment at `1 GiB`.
- **Encoding:** Spilled entries use the HBIN v3 entry layout (header followed by a `zstd` body record containing both bodies and WebSocket messages) tracked by a ~`24`-byte in-memory index entry. Deleting a spilled entry zeroes its bytes on disk.
- A source read failure during encoding leaves that record in memory for retry in five seconds. Later readable entries can still spill. A destination write failure pauses the spiller with exponential backoff from one to 30 seconds. Both failures are logged.
- WebSocket payloads above the body-cache threshold go to `<id>_ws.body` when the cache is available. The list keeps metadata and up to 256 bytes of text plus an ellipsis. Opening a message resolves its complete bytes even if the entry has since moved to a spill segment. HBIN writers and full action reads use the original data. No preview or reader is persisted.
- **Lifetime:** Deleting an entry removes its cached data; clearing capture removes all session data. Failed cache-file removals remain tracked for subsequent cleanup attempts, including when an open handle prevents deletion on Windows. The entire session body-cache directory is deleted when restarting capture (after Save or Discard), after a clean shutdown save succeeds, and on the next launch following a crash or failed final save. If the body cache directory is unavailable, capture keeps all entries in memory.
