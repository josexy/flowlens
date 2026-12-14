# breakpoints Specification

## Purpose

Defines live HTTP and HTTPS breakpoint rule management, ordered wildcard matching, bounded pause queue execution, interactive request and response editing, body limits, and shutdown lifecycle for proxied MITM traffic.

## Requirements

### Requirement: Breakpoint rule management
The Breakpoints section SHALL list saved rules in execution order with a master switch and per-rule switches, and SHALL let the user create, name, delete, and reorder rules by dragging.

#### Scenario: New breakpoint rule defaults
- **WHEN** the user creates a new breakpoint rule
- **THEN** the rule starts disabled with HTTP method `ALL` and requires a non-empty name, a supported HTTP method (`ALL`, `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS`, or `TRACE`), a valid URL pattern, and at least one of Request or Response enabled before saving

#### Scenario: Existing rules migrate with method ALL
- **WHEN** FlowLens opens an existing SQLite database whose `breakpoint_rules` table predates the `method` column
- **THEN** FlowLens adds the `method` column with default `ALL` and preserves all existing breakpoint rules without data loss

#### Scenario: Toggles and reordering persist immediately
- **WHEN** the user toggles the master switch, toggles a rule switch, or reorders rules
- **THEN** the change is committed immediately under revision checking and applies to subsequent requests

#### Scenario: Startup loading failure blocks proxy start
- **WHEN** breakpoint rules fail to load at startup
- **THEN** the error is shown, rule editing is blocked, and the proxy does not start

#### Scenario: Unsupported persisted rule
- **WHEN** a saved breakpoint rule cannot be compiled or decoded (including an unsupported HTTP method or URL pattern)
- **THEN** it remains visible with its unavailable reason, cannot execute, and is not silently deleted when other rules change

### Requirement: Breakpoint rule editing and drafts
Breakpoint rule edits SHALL remain drafts until saved, support reverting to saved values, retain drafts when switching rules, and detect external revision conflicts. The editor SHALL contain the name, an HTTP method selector to the left of the URL pattern field, and Request/Response phase controls, and the rule list SHALL show each rule's method badge and match method in sidebar search.

#### Scenario: Switching rules preserves drafts
- **WHEN** the user edits one rule (including changing its HTTP method) and selects another rule
- **THEN** the first rule's draft is retained and marked unsaved

#### Scenario: Deleting a dirty rule
- **WHEN** the user deletes a rule with unsaved edits
- **THEN** FlowLens offers only Cancel and Delete; Cancel keeps the draft, and Delete permanently removes the rule and its draft without saving

#### Scenario: Broad wildcard warning
- **WHEN** the user edits a rule whose pattern matches broad traffic such as `*`, `*://*/*`, `*://*`, `http://*`, `https://*`, `http://*/*`, or `https://*/*`
- **THEN** the editor shows a warning that broad patterns can stall system-proxy traffic

### Requirement: Scope and ordered single-match evaluation
Breakpoints SHALL apply only to decrypted live HTTP and HTTPS proxy exchanges outside native gRPC and SHALL match enabled rules once against the original client HTTP method and original client URL in top-to-bottom order.

#### Scenario: Out-of-scope traffic bypasses breakpoints
- **WHEN** traffic comes from the HTTP Request Editor, Resend, the gRPC client, native gRPC exchanges, WebSocket upgrades or frames, `CONNECT` tunnels, raw TCP tunnels, or non-decrypted passthrough hosts
- **THEN** no breakpoint rule matches or pauses that traffic (even when a rule uses method `ALL`)

#### Scenario: Method filtering matches ALL or exact HTTP method
- **WHEN** an enabled breakpoint rule specifies a concrete HTTP method such as `POST` and another specifies `ALL`
- **THEN** a `GET` request matching the URL pattern matches only the `ALL` rule, while a `POST` request matches both in top-to-bottom order

#### Scenario: Multiple matching rules execute in order
- **WHEN** an exchange matches two enabled request-phase rules in top-to-bottom order
- **THEN** FlowLens pauses for rule 1 (`1/2`) first, passes any committed edits as the effective message to rule 2 (`2/2`), and never rematches rules against rewritten or edited URLs

#### Scenario: Breakpoints run after live rewrite rules
- **WHEN** both rewrite rules and breakpoint rules match the same exchange
- **THEN** request rewrite rules run before request breakpoints, response rewrite rules run before response breakpoints, and breakpoints display the effective post-rewrite message with an indicator if rewrite changed the URL

#### Scenario: Disabling master switch stops later pauses
- **WHEN** the user disables the breakpoint master switch while an exchange is already in flight
- **THEN** subsequent unentered rules or phases for that exchange do not pause, and FlowLens offers an action to disable breakpoints and execute all waiting items atomically

#### Scenario: A broad breakpoint matches the RPC URL
- **WHEN** an original native gRPC request arrives under an enabled catch-all breakpoint
- **THEN** neither direction reserves a pause slot, pre-reads a body, displays a paused state or records a breakpoint execution
- **AND** ordinary eligible HTTP calls continue to use the same rules

### Requirement: Bounded pause queue and capacity handling
FlowLens SHALL hold at most 64 concurrently paused exchanges in the breakpoint queue and SHALL reserve capacity before buffering message bodies.

#### Scenario: Queue capacity exceeded
- **WHEN** a matching exchange arrives while 64 exchanges are already paused or reserving a slot
- **THEN** the new exchange forwards without buffering for breakpoints, records a `skipped` execution with reason `queue full`, and surfaces one warning in the main window until the queue drains below capacity

#### Scenario: Client disconnect cancels a paused exchange
- **WHEN** the client disconnects while an exchange is waiting in the breakpoint queue
- **THEN** the paused item is canceled, removed from the queue, and its temporary resources are released

#### Scenario: Preparing reservation drained before Waiting
- **WHEN** Disable & Execute All drains an admitted reservation while its body is still being prepared
- **THEN** the message forwards unchanged without publishing Paused, without reporting an actual pause, and without selecting downstream timing solely for that preparation

#### Scenario: Stopping the proxy releases paused exchanges
- **WHEN** the user stops or restarts the proxy while exchanges are paused
- **THEN** all waiting exchanges are canceled, removed from the queue, and their temporary resources are released

### Requirement: Breakpoints Executor window
When the first paused exchange enters an empty queue, FlowLens SHALL automatically open and focus a dedicated Breakpoints Executor window showing all waiting items on the left and the selected item's editor and actions on the right.

#### Scenario: Auto-open without stealing focus on later arrivals
- **WHEN** the queue transitions from 0 to 1 waiting item and then a second matching exchange arrives
- **THEN** the executor window opens and focuses on the first arrival, and the second arrival appends to the left list without stealing focus

#### Scenario: Independent actions per item and bulk actions
- **WHEN** multiple exchanges are waiting in the executor window
- **THEN** the user can select any item to Execute, Skip Remaining (executes edits and skips later rules in the current phase), or Abort, or use Execute All / Abort All (applying unmodified decisions to all waiting items)

#### Scenario: Closing the executor window while items wait
- **WHEN** the user closes the executor window while one or more exchanges are paused
- **THEN** FlowLens prompts to Execute All, Abort All, or Cancel, and during application shutdown the window closes without blocking exit

#### Scenario: Elapsed waiting time updates only while active
- **WHEN** the executor window is visible with waiting items
- **THEN** each item shows its elapsed waiting time without an automatic forwarding timeout, and the timer stops once the queue empties or the window hides

#### Scenario: No keyboard shortcuts in executor window
- **WHEN** focus is inside the Breakpoints Executor window
- **THEN** no application keyboard shortcuts are dispatched by that window

#### Scenario: Compact resizable executor
- **WHEN** a user inspects a paused exchange
- **THEN** a draggable divider separates a left-aligned queue (initial width about 290 DIP, minimum 220 DIP) with fixed count/bulk-action footer from the editor
- **AND** for a request, the editor's single top line shows a method selector, the fixed scheme and host, an editable path-and-query field, an optional Rewritten badge, and Execute / Skip Remaining / Abort actions
- **AND** for a response, the top line shows a status selector, a highlighted selectable URL, an optional Rewritten badge, and the same actions
- **AND** request tabs are Query parameters, Request headers, Request body, while response tabs are Response headers, Response body, Original request; row counts and nonempty body markers describe the current draft
- **AND** query/header pane toolbars offer add, clear, and tab revert actions, the body pane toolbar offers the body type selector, and the bottom bar shows rule/protocol status and the HTTP/1 connection-impact tooltip

#### Scenario: Revert selected pause edits
- **WHEN** a user chooses Revert changes after editing a pause
- **THEN** the method, path, query rows, ordered headers, status code, body type, text, and chosen file return to the original pause snapshot, the validation error clears, and the editor is recreated without old undo state
- **AND** Revert changes is disabled when the draft has no changes; Revert tab affects only its query or header tab

### Requirement: Request breakpoint inspection and editing
In a request-phase breakpoint, the executor SHALL display the request without HTTP/2 pseudo-headers and SHALL let the user edit the method, the path and query (keeping the scheme and host fixed), ordinary headers, and the body by type before backend normalization.

#### Scenario: Untouched query parameters preserve raw encoding
- **WHEN** the user edits one query parameter and leaves another parameter (including percent-encoding, bare flags without `=`, duplicates, or empty values) unchanged
- **THEN** the edited parameter updates while untouched query segments retain their exact original raw encoding and order

#### Scenario: New blank query row does not change URL
- **WHEN** a user adds an empty query row and executes without filling its key or value
- **THEN** that new row is omitted, while original empty segments, bare flags, empty keys, raw encoding, and order remain unchanged

#### Scenario: Path-and-query field and query rows stay in sync
- **WHEN** the user edits the path-and-query field or the Query tab rows
- **THEN** the other view updates to match, and the scheme and host are shown but cannot be edited

#### Scenario: Typed raw encoding is preserved
- **WHEN** the user types a path or query segment with specific percent-encoding in the path-and-query field
- **THEN** it is forwarded exactly as typed, unless it is not valid raw request-target text, while a row edited in the Query tab is re-encoded individually

#### Scenario: Literal path characters mixed with percent-encoding
- **WHEN** the user types a path containing both literal non-ASCII characters and valid escapes, such as `/café/a%2Fb/%7e`
- **THEN** only the literal characters needing encoding are escaped, producing `/caf%C3%A9/a%2Fb/%7e` while preserving the encoded slash, the casing of existing escapes, and characters valid in a path such as `(`, `)`, `'`, `!`, and `*`

#### Scenario: Path-only edits preserve query rows
- **WHEN** the user changes only the path of a target with existing query rows
- **THEN** the query rows retain their order, IDs, enabled states, and edits without being reconstructed, and any pending row edits are reflected in the updated target

#### Scenario: Invalid path is rejected
- **WHEN** an edited path is empty, does not start with `/`, or contains whitespace, control characters, `#`, or invalid percent-encoding
- **THEN** validation fails, the item stays paused with the error displayed and the underlying request untouched, and the user can fix and retry

#### Scenario: Path and query edits keep host and routing
- **WHEN** the user edits the path or query of a request, including one whose upstream target was changed by a rewrite rule
- **THEN** the request is sent to the same upstream target with the same `Host` or `:authority`, and breakpoint and rewrite rules are not rematched against the edited URL

#### Scenario: Changing the request method
- **WHEN** the user selects another method from `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, or `TRACE` and executes
- **THEN** the request forwards with that method in the HTTP/1 request line or HTTP/2 `:method`, the traffic entry shows the edited method, later rules and the response phase see the edited method, and rules are not rematched

#### Scenario: Non-standard paused method
- **WHEN** a paused request uses a method outside the selector's list
- **THEN** that method is also offered and can be kept, and any other method value, including `CONNECT` or an invalid token, is rejected by validation

#### Scenario: HEAD cannot be switched
- **WHEN** a paused request uses `HEAD`, or a decision changes a non-`HEAD` request to `HEAD`
- **THEN** the selector keeps `HEAD` fixed for a `HEAD` request and does not offer it for other methods, and validation rejects any change to or from `HEAD` so the item stays paused

#### Scenario: TRACE carries no body
- **WHEN** a decision changes the method to `TRACE` or replaces the body of a `TRACE` request and leaves it with a nonempty body
- **THEN** validation fails and the item stays paused until the user selects None or another method

#### Scenario: Request headers validated and normalized by backend
- **WHEN** the user submits invalid header syntax, a `:` pseudo-header, an unmanaged HTTP/2 connection-specific header such as `Connection` on HTTP/2, or an invalid `Host` value
- **THEN** validation fails synchronously, the item remains paused with the error displayed and the underlying request untouched, and the user can fix and retry
- **AND** syntactically valid draft `Content-Length`, `Transfer-Encoding`, and `Trailer` fields are normalized by the backend rather than rejected for their requested framing values or presence

#### Scenario: Valid request edits take effect on the wire
- **WHEN** the user modifies the method, path, query parameters, ordinary headers, and body and chooses Execute
- **THEN** the backend recalculates framing and pseudo-headers (`:method`, `:path`, `Host`, `Content-Length`), strips stale body validators and trailers when the body changes, clears `GetBody`, and forwards the modified request

### Requirement: Response breakpoint inspection and editing
In a response-phase breakpoint, the executor SHALL display a read-only request summary, hide `:status`, provide a Status Code selector, and let the user edit ordinary response headers and the body by type before backend normalization.

#### Scenario: Modifying response status code
- **WHEN** the user selects a new registered status code in the range `200–599`
- **THEN** the response status code and status text update and the backend regenerates HTTP/2 `:status` and HTTP/1 status line framing

#### Scenario: Disallowing interim 1xx status overrides
- **WHEN** an invalid, `1xx`, or unregistered status code other than the original is submitted as an edit
- **THEN** validation rejects it and keeps the response paused without modifying the message

#### Scenario: Preserving unchanged HEAD, 304, and non-standard status responses
- **WHEN** the user executes a `HEAD`, `304`, or non-standard 3-digit status response without modifying its status code or body
- **THEN** the original status code, headers, and representational `Content-Length` (such as on `HEAD`) are preserved unchanged

#### Scenario: Switching between body-bearing and bodyless status codes
- **WHEN** the user changes a `200` response to `204` or `304` (or changes a `204`/`304` response on a non-`HEAD` request to `200`)
- **THEN** switching to `204`/`304` locks the body type selector and drops the entity body and framing headers on Execute, while switching to `200` starts with body type None and lets the user choose Text or File, with `Content-Length` computed on Execute

#### Scenario: New body ignores bodyless response's old Content-Type
- **WHEN** a non-HEAD 304 response declares image/png and the user changes it to 200 with application/json and a Text body
- **THEN** the editor permits text entry immediately and backend validation accepts the new body using the final Content-Type

#### Scenario: Bodyless transition permits framing header removal
- **WHEN** a user changes 200 to 204 while deleting Content-Length or editing other transport framing headers
- **THEN** the decision succeeds and the transport removes the body and framing headers

#### Scenario: Editing a 206 Partial Content response body
- **WHEN** the user replaces the body of a `206 Partial Content` response with None, Text, or File without updating status or range consistency
- **THEN** FlowLens rejects inconsistent partial-content metadata unless the status is changed to `200` (stripping `Content-Range`)

### Requirement: Typed body replacement
For each request or response body whose bytes are buffered and whose method or status permits a body, the executor SHALL offer the body types None, Text, and File. The paused body SHALL forward unchanged until the user changes the body type, edits the text, or chooses a file.

#### Scenario: Initial body type reflects the paused body
- **WHEN** a paused body is empty, can be edited as text, or is buffered but cannot be edited as text
- **THEN** the body type starts as None, as Text containing the original text, or as File showing the original body's size and `Content-Type`, respectively

#### Scenario: Unchanged draft forwards original bytes
- **WHEN** the user executes without changing the body type, the text, the chosen file, or `Content-Encoding`
- **THEN** the original body forwards byte for byte without being decoded or re-encoded

#### Scenario: None sends a zero-length body
- **WHEN** the user selects None on a nonempty body that permits content and executes
- **THEN** the message forwards with a zero-length body and `Content-Length: 0` and without encoding the empty body. Stale validators, digests, range headers, and trailers are removed, and `Content-Type` and `Content-Encoding` stay as the user left them

#### Scenario: Text replaces the whole body
- **WHEN** the user selects Text, enters UTF-8 text without NUL bytes of at most 8 MiB, and executes
- **THEN** the body is replaced by that text, encoded with the final `Content-Encoding`, and given a new `Content-Length`. Selecting Text for a body that started as None or File opens an empty editor

#### Scenario: Text requires a text-compatible final Content-Type
- **WHEN** a Text body is executed while the final `Content-Type` is binary, streaming, or declares a non-UTF-8 charset
- **THEN** validation fails and the item stays paused with the error until the user changes `Content-Type` or chooses another body type, whatever the original body's `Content-Type` was

#### Scenario: Switching types keeps the draft
- **WHEN** the user switches among None, Text, and File
- **THEN** the typed text and the chosen file are kept until Revert changes or the item resolves, and Execute applies only the selected type

#### Scenario: Body type changes leave headers alone
- **WHEN** the user changes the body type or chooses a file
- **THEN** no header is added or changed in the draft, and only the transport framing headers are recomputed on Execute

### Requirement: File body replacement
Choosing File SHALL replace the body with the bytes of one regular local file, chosen with a file dialog or by drag-and-drop. The bytes SHALL be read when Execute is validated, treated as decoded content, and limited to 8 MiB both before and after encoding.

#### Scenario: Choosing or dropping a file
- **WHEN** the user chooses a file in the dialog or drops one or more files on the File pane
- **THEN** the first file is resolved in the background and the pane shows its name, path, and size, and clearing it returns the pane to the original body summary or to its empty drop area

#### Scenario: Oversized file is refused
- **WHEN** the chosen file is larger than 8 MiB at selection, at Execute, or after encoding with the final `Content-Encoding`
- **THEN** FlowLens reports the limit, the file is not applied, and on Execute the item stays paused with the error

#### Scenario: Missing, unreadable, or non-regular file
- **WHEN** at Execute the chosen path is missing, a directory, a device, a FIFO, a socket, or unreadable
- **THEN** validation fails without blocking, the item stays paused with the error, and no partial body is forwarded

#### Scenario: File content is encoded like text
- **WHEN** a message declares `Content-Encoding: gzip` and the user executes a File body
- **THEN** the file bytes are gzip-encoded and `Content-Length` matches the encoded size, and a file's own type or extension never changes `Content-Type`

#### Scenario: File read at Execute
- **WHEN** the chosen file changes after it was chosen and before Execute
- **THEN** the bytes read during validation are forwarded and the limit applies to them, and FlowLens never modifies or deletes the chosen file

#### Scenario: Stale file results are discarded
- **WHEN** the user selects another item, reverts the draft, clears or replaces the choice, or the item resolves while a file dialog or file resolution is still pending
- **THEN** the late result is discarded and does not change any draft

#### Scenario: Temporary copies are cleaned up
- **WHEN** validation of a File body is canceled or superseded, or the item is aborted, canceled by client disconnect, or released by proxy stop or quit
- **THEN** every temporary copy of the file bytes is deleted once its readers close, on Windows, macOS, and Linux, and the chosen path is discarded with the draft without being persisted

### Requirement: Body buffering, encoding, and replacement eligibility
Body buffering for breakpoints SHALL enforce an 8 MiB bound on both encoded and decoded payloads. It SHALL keep bodies whose bytes are not buffered locked, let buffered bodies be replaced, preserve encoding consistency, and clean up temporary spool files on every outcome.

#### Scenario: Oversized request body skips request breakpoint
- **WHEN** a request matching a request breakpoint has `Content-Length > 8 MiB` or exceeds 8 MiB while pre-reading
- **THEN** the already-read prefix is stitched back onto the live request stream, the request forwards without pausing, the entry records `skipped` with reason `request body too large`, and a non-blocking toast notifies the user

#### Scenario: Oversized or streaming response pauses headers only
- **WHEN** a matching response has `Content-Length > 8 MiB`, exceeds 8 MiB while reading a chunked/HTTP/2 body, or has a streaming content type (`text/event-stream`, `ndjson`, `json-seq`)
- **THEN** the response pauses with headers and status code editable and its body type selector locked, and its body forwards unchanged (stitching any read prefix back onto the upstream body)

#### Scenario: Buffered non-text body is replaceable
- **WHEN** a buffered body is binary, invalid UTF-8, contains NUL bytes, declares a non-UTF-8/non-ASCII charset or a binary or streaming `Content-Type`, or uses an unsupported or undecodable `Content-Encoding`
- **THEN** it starts as body type File showing its size and `Content-Type`, forwards unchanged unless replaced, is not copied into the interface, and can be replaced with None, Text, or File while headers remain editable

#### Scenario: Content-Encoding consistency and multi-encoding chains
- **WHEN** a message carries one or more supported encodings (`gzip`, `deflate`, `br`, `zstd`, `snappy`) and the user replaces the body with Text or File or changes `Content-Encoding` without replacing the body
- **THEN** FlowLens encodes the replacement, or the original payload decoded in reverse header order, in forward order under the final `Content-Encoding`, enforcing the 8 MiB cap before and after encoding
- **AND** it rejects an unsupported final `Content-Encoding` for a Text or File body, and an encoding change on a body that was not buffered or could not be decoded
- **AND** a None body is sent with zero length and no encoding, and a bodyless response (`HEAD`, `204`, `304`) treats `Content-Encoding` as an ordinary header

#### Scenario: Pre-read timeout degrades the breakpoint
- **WHEN** waiting for a pre-read slot or reading a matching body exceeds its 10-second deadline
- **THEN** the exchange is not dropped: the read prefix is stitched back onto the live stream, a request forwards without pausing and records `skipped` with reason `request body timed out` with a non-blocking toast, and a response pauses headers-only with its body type selector locked

#### Scenario: Interrupted pre-read and spool cleanup
- **WHEN** a preparing or paused exchange is aborted, canceled, or shut down while a body read is in progress
- **THEN** network reads are interrupted cleanly without deadlocking spool locks, HTTP/1 aborted request reads terminate with `ErrDropHTTP`, and temporary spool files are deleted once active readers release

### Requirement: Abort behavior and protocol semantics
Aborting a paused exchange SHALL terminate it with `ErrDropHTTP`, mark the traffic entry failed with the breakpoint rule name, and surface protocol-specific connection impact.

#### Scenario: Aborting an HTTP/1 exchange
- **WHEN** the user aborts a paused HTTP/1 request or response
- **THEN** the exchange drops without sending a substitute response, the HTTP/1 connection closes (and the UI notes that HTTP/1 Abort may affect other requests on the same connection), and the traffic entry records the abort failure

#### Scenario: Aborting an HTTP/2 exchange
- **WHEN** the user aborts a paused HTTP/2 stream
- **THEN** only the affected stream is reset while sibling HTTP/2 streams on the same connection continue unaffected

### Requirement: Retained bodies after breakpoint abort
Abort and Abort All SHALL retain eligible complete body snapshots of waiting, recorded exchanges for live inspection, history, and exports. Retention SHALL use the current effective message, preserve abort failures and transport metrics, respect capture lifetime and body limits, and never read additional network data.

#### Scenario: Aborting a buffered request or response
- **WHEN** a waiting request or response with a fully buffered body within the 8 MiB encoded and decoded limits is aborted
- **THEN** its complete decoded body remains available after breakpoint resources close, including empty and binary bodies, in live inspection, spilled capture, saved history, and exports
- **AND** the other phase's captured body, the abort error, and observed transport metrics are preserved without fabricated completion or sent-byte counts

#### Scenario: Only committed edits are retained
- **WHEN** an exchange has earlier rewrite or executed breakpoint edits and the user aborts at a later breakpoint with unexecuted draft edits
- **THEN** the retained body and message headers describe the effective message received by that later breakpoint, excluding its unexecuted draft

#### Scenario: Encodings and unavailable snapshots
- **WHEN** a body was completely decoded within limits or has an unsupported encoding with a complete bounded encoded payload
- **THEN** retention stores the decoded bytes in the first case and the original encoded bytes as binary in the second
- **WHEN** the body is streaming, oversized, incompletely pre-read, or cannot be completely decoded using a supported encoding
- **THEN** its body remains unavailable, without extending pre-reading or turning a prefix into a complete body

#### Scenario: Capture admission and lifetime
- **WHEN** recording was paused on admission, or the traffic entry was deleted, cleared, or belongs to an earlier capture generation before retention publishes
- **THEN** abort retention creates no traffic or body record and cannot resurrect discarded data

#### Scenario: Preparation cancellation and shutdown
- **WHEN** cancellation or an abort interrupts preparation before Waiting, or a client disconnect or proxy stop cancels the exchange
- **THEN** existing cancellation and temporary-file cleanup complete without trying to retain incomplete data
- **WHEN** shutdown aborts an already-waiting eligible exchange
- **THEN** bounded local retention completes before its owner is released and final history saving occurs

#### Scenario: Retention failure and batch cleanup
- **WHEN** opening or copying a snapshot fails, or Abort All resolves multiple waiting exchanges
- **THEN** every exchange still aborts, failed copies are not published as complete bodies, and temporary readers and files are released on all platforms including Windows
- **AND** successful copies use bounded buffers and the existing capture cache threshold rather than loading all bodies into new byte arrays

### Requirement: Breakpoint timing attribution
Breakpoint wait duration SHALL be allowed to appear in downstream response timing and HAR metrics without fabricating completion timestamps while an exchange is paused.

#### Scenario: Paused response uses downstream timing even without edits
- **WHEN** a response pauses at a breakpoint and is executed (with or without edits)
- **THEN** the entry does not report response completion while paused, and final response timestamps come from the downstream send observer after release

#### Scenario: Paused request keeps upstream transport timestamps
- **WHEN** a request pauses at a breakpoint before upstream invocation
- **THEN** request send timestamps reflect the actual upstream transport attempt after release rather than fabricated timestamps during the pause

### Requirement: Registered status choices and body pane states
The executor SHALL display status choices as numeric registered codes only and center unavailable, bodyless, loading, and None body messages in the body pane. Body explanations SHALL use the current interface language. The executor SHALL NOT offer a hex view of message bodies.

#### Scenario: Numeric response status choices
- **WHEN** the user opens the response status selector
- **THEN** the selected value and choices contain numeric codes without reason phrases, limited to registered codes in `200–599` (unassigned codes such as `209` or `306` are not listed), plus the original code when it is not registered

#### Scenario: Streaming or oversized body has no preview
- **WHEN** the selected body's bytes are unavailable because it is streaming, exceeds the buffering limit, or its pre-read timed out
- **THEN** a centered explanation replaces the body preview, the body type selector is locked, and otherwise permitted method, path, query, status, or header edits stay enabled

#### Scenario: Loading and bodyless messages
- **WHEN** a selected body is loading, its method/status disallows a body, or body type None is selected
- **THEN** its explanation is centered in the body pane

#### Scenario: No hex view
- **WHEN** the user inspects any paused request or response body
- **THEN** no Text/Hex sub-tabs or hex dump appear: Text bodies use the text editor, and buffered non-text bodies use the File summary without loading their bytes into the interface

### Requirement: Cancellation after streaming response release
Stopping a streamed response after executing a breakpoint SHALL preserve its captured status, headers, and available bytes without replacing the response with a capture error. Downstream timing SHALL remain canceled and preserve unknown values. Explicit breakpoint Abort, timeouts, and upstream truncation SHALL retain error reporting.

#### Scenario: Stop released SSE over either protocol
- **WHEN** an HTTP/1.1 or HTTP/2 SSE response is released from a response breakpoint and the client subsequently disconnects
- **THEN** the captured response remains inspectable and the downstream send records cancellation without an error-only view

#### Scenario: Upstream closes before complete response headers
- **WHEN** an executed request encounters EOF before a usable upstream response
- **THEN** the capture retains the transport failure with its upstream response-header stage, the proxy returns 502, and no response breakpoint is published

#### Scenario: Truncation or timeout is not a normal stop
- **WHEN** a released streaming response ends with unexpected EOF or a deadline error
- **THEN** the capture reports the error even if cancellation also occurs, and never fabricates successful completion

### Requirement: Backend-owned breakpoint framing headers
For request and response breakpoints, the backend SHALL control `Content-Length`, `Transfer-Encoding`, and `Trailer`, matching names case-insensitively. Syntactically valid draft edits SHALL be ignored; effective framing SHALL follow the current message, body, protocol, method, and status.

#### Scenario: Managed draft edits
- **WHEN** Execute or Skip Remaining submits added, changed, disabled, deleted, or duplicate managed fields, including empty or nonnumeric lengths
- **THEN** execution succeeds if other edits are valid, including direct backend calls, without forwarding draft framing values or fabricated trailers

#### Scenario: Ordered ordinary edits and managed-only no-ops
- **WHEN** a decision clears all headers or combines managed and ordinary edits
- **THEN** ordinary edits retain submitted order, casing, duplicates, and empty values, while managed fields are restored independently
- **AND** managed-only edits reproduce the original effective layout and absent fields without marking the body changed; pseudo-header layout, sensitivity, truncation, and order-availability metadata are preserved

#### Scenario: Unchanged streams and representation lengths
- **WHEN** managed fields change without a body, encoding, or framing-semantic change
- **THEN** the original reader, bytes, unknown length, and actual trailers remain intact without reading further bytes to compute length
- **AND** HTTP/1.1 chunking and HTTP/2 trailer delivery remain valid, and original HEAD/304 representation lengths or their absence are preserved

#### Scenario: HTTP2 draft framing
- **WHEN** a valid HTTP/2 decision includes `Transfer-Encoding: chunked`
- **THEN** execution succeeds without sending Transfer-Encoding; other HTTP/2 restrictions remain, including TE permitting only `trailers`

#### Scenario: Body replacement or re-encoding
- **WHEN** managed fields are edited alongside Text/File replacement, None, or a supported Content-Encoding change
- **THEN** framing uses the final encoded body size; None replacing a nonempty body sends an unencoded empty body with length zero
- **AND** existing eligibility, size, encoding, and file checks apply, and body changes clear old transfer encoding, trailer declarations and values, validators, digests, and range metadata

#### Scenario: Bodyless status transitions
- **WHEN** managed edits accompany a transition to 204/304 or from 204/304 to a body-bearing status on a non-HEAD request
- **THEN** entering a bodyless status removes body and framing; leaving it starts empty unless a valid replacement is supplied, regardless of draft framing

#### Scenario: Atomic validation and cancellation
- **WHEN** any submitted field has invalid syntax, including CR/LF in managed fields, or another method, path, status, header, or body edit is invalid
- **THEN** the message and trailers remain untouched and the pause can be corrected and retried
- **AND** cancellation, bulk resolution, or shutdown winning over validation prevents commit and releases prepared resources

#### Scenario: Later pauses and capture
- **WHEN** a normalized decision reaches another breakpoint or Capture
- **THEN** it shows the effective headers, while transport observers alone supply timing and sizes; paused messages are not marked complete and stale capture entries are not revived

### Requirement: Executor header validation feedback
The executor SHALL retain existing header-row controls and distinguish accepted managed draft names from invalid names.

#### Scenario: HTTP2 feedback agrees with normalization
- **WHEN** an HTTP/2 draft contains Transfer-Encoding, a pseudo-header, an invalid name, or an unmanaged forbidden name
- **THEN** Transfer-Encoding is accepted while the invalid names retain their existing feedback
