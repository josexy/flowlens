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
Breakpoints SHALL apply only to decrypted live HTTP and HTTPS proxy exchanges and SHALL match enabled rules once against the original client HTTP method and original client URL in top-to-bottom order.

#### Scenario: Out-of-scope traffic bypasses breakpoints
- **WHEN** traffic comes from the HTTP Request Editor, Resend, WebSocket upgrades or frames, `CONNECT` tunnels, raw TCP tunnels, or non-decrypted passthrough hosts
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
- **AND** the editor's single top line shows method or status, a highlighted selectable URL, an optional Rewritten badge, and Execute / Skip Remaining / Abort actions
- **AND** request tabs are Query parameters, Request headers, Request body, while response tabs are Response headers, Response body, Original request; row counts and nonempty body markers describe content
- **AND** query/header pane toolbars offer add, clear, and tab revert actions, and the bottom bar shows rule/protocol status and the HTTP/1 connection-impact tooltip

#### Scenario: Revert selected pause edits
- **WHEN** a user chooses Revert changes after editing a pause
- **THEN** query rows, ordered headers, status code, and body return to the original pause snapshot, the body-edited flag and validation error clear, and the editor is recreated without old undo state
- **AND** Revert changes is disabled when the draft has no changes; Revert tab affects only its query or header tab

### Requirement: Request breakpoint inspection and editing
In a request-phase breakpoint, the executor SHALL display the request without HTTP/2 pseudo-headers and SHALL let the user edit query parameters, ordinary headers, and eligible UTF-8 text bodies before backend normalization.

#### Scenario: Untouched query parameters preserve raw encoding
- **WHEN** the user edits one query parameter and leaves another parameter (including percent-encoding, bare flags without `=`, duplicates, or empty values) unchanged
- **THEN** the edited parameter updates while untouched query segments retain their exact original raw encoding and order

#### Scenario: New blank query row does not change URL
- **WHEN** a user adds an empty query row and executes without filling its key or value
- **THEN** that new row is omitted, while original empty segments, bare flags, empty keys, raw encoding, and order remain unchanged

#### Scenario: Request headers validated and normalized by backend
- **WHEN** the user submits invalid header syntax, a `:` pseudo-header, an HTTP/2 connection-specific header on HTTP/2, or an invalid `Host` value
- **THEN** validation fails synchronously, the item remains paused with the error displayed and the underlying request untouched, and the user can fix and retry

#### Scenario: Valid request edits take effect on the wire
- **WHEN** the user modifies query parameters, ordinary headers, and a UTF-8 request body and chooses Execute
- **THEN** the backend recalculates framing and pseudo-headers (`:path`, `Host`, `Content-Length`), strips stale body validators and trailers, clears `GetBody`, and forwards the modified request

### Requirement: Response breakpoint inspection and editing
In a response-phase breakpoint, the executor SHALL display a read-only request summary, hide `:status`, provide a Status Code selector, and let the user edit ordinary response headers and eligible UTF-8 text bodies before backend normalization.

#### Scenario: Modifying response status code
- **WHEN** the user selects a new status code in the range `200–599`
- **THEN** the response status code and status text update and the backend regenerates HTTP/2 `:status` and HTTP/1 status line framing

#### Scenario: Disallowing interim 1xx status overrides
- **WHEN** an invalid or `1xx` status code is submitted as an edit
- **THEN** validation rejects it and keeps the response paused without modifying the message

#### Scenario: Preserving unchanged HEAD, 304, and non-standard status responses
- **WHEN** the user executes a `HEAD`, `304`, or non-standard 3-digit status response without modifying its status code or body
- **THEN** the original status code, headers, and representational `Content-Length` (such as on `HEAD`) are preserved unchanged

#### Scenario: Switching between body-bearing and bodyless status codes
- **WHEN** the user changes a `200` response to `204` or `304` (or changes a `204`/`304` response on a non-`HEAD` request to `200`)
- **THEN** switching to `204`/`304` disables the body editor and drops the entity body and framing headers on Execute, while switching to `200` enables editing a new body with computed `Content-Length`

#### Scenario: New body ignores bodyless response's old Content-Type
- **WHEN** a non-HEAD 304 response declares image/png and the user changes it to 200 with application/json and a JSON body
- **THEN** the editor permits text entry immediately and backend validation accepts the new body using the final Content-Type

#### Scenario: Bodyless transition permits framing header removal
- **WHEN** a user changes 200 to 204 while deleting Content-Length or editing other transport framing headers
- **THEN** the decision succeeds and the transport removes the body and framing headers

#### Scenario: Editing a 206 Partial Content response body
- **WHEN** the user modifies the body of a `206 Partial Content` response without updating status or range consistency
- **THEN** FlowLens rejects inconsistent partial-content metadata unless the status is changed to `200` (stripping `Content-Range`)

### Requirement: Body buffering limits, encodings, and ownership
Body buffering for breakpoints SHALL enforce an 8 MiB bound on both encoded and decoded payloads, honor streaming and binary restrictions, preserve encoding consistency, and clean up temporary spool files on every outcome.

#### Scenario: Oversized request body skips request breakpoint
- **WHEN** a request matching a request breakpoint has `Content-Length > 8 MiB` or exceeds 8 MiB while pre-reading
- **THEN** the already-read prefix is stitched back onto the live request stream, the request forwards without pausing, the entry records `skipped` with reason `request body too large`, and a non-blocking toast notifies the user

#### Scenario: Oversized or streaming response pauses headers only
- **WHEN** a matching response has `Content-Length > 8 MiB`, exceeds 8 MiB while reading a chunked/HTTP/2 body, or has a streaming content type (`text/event-stream`, `ndjson`, `json-seq`)
- **THEN** the response pauses with headers and status code editable and its body read-only (stitching any read prefix back onto the upstream body)

#### Scenario: Binary, non-UTF-8, or non-UTF-8 charset body is view-only
- **WHEN** a buffered body is binary, invalid UTF-8, contains NUL bytes, or declares a non-UTF-8/non-ASCII charset
- **THEN** the body editor is read-only (with Hex view available for buffered bytes) and headers remain editable

#### Scenario: Content-Encoding consistency and multi-encoding chains
- **WHEN** a message carries one or more supported encodings (`gzip`, `deflate`, `br`, `zstd`, `snappy`) and the user edits the body or changes `Content-Encoding`
- **THEN** FlowLens decodes in reverse header order and re-encodes in forward order under the final `Content-Encoding` (enforcing the 8 MiB cap before and after encoding), and rejects unsupported `Content-Encoding` changes or encoding changes on read-only bodies, while a bodyless response (`HEAD`, `204`, `304`) treats `Content-Encoding` as an ordinary header

#### Scenario: Pre-read timeout degrades the breakpoint
- **WHEN** waiting for a pre-read slot or reading a matching body exceeds its 10-second deadline
- **THEN** the exchange is not dropped: the read prefix is stitched back onto the live stream, a request forwards without pausing and records `skipped` with reason `request body timed out` with a non-blocking toast, and a response pauses headers-only with its body read-only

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

### Requirement: Breakpoint timing attribution
Breakpoint wait duration SHALL be allowed to appear in downstream response timing and HAR metrics without fabricating completion timestamps while an exchange is paused.

#### Scenario: Paused response uses downstream timing even without edits
- **WHEN** a response pauses at a breakpoint and is executed (with or without edits)
- **THEN** the entry does not report response completion while paused, and final response timestamps come from the downstream send observer after release

#### Scenario: Paused request keeps upstream transport timestamps
- **WHEN** a request pauses at a breakpoint before upstream invocation
- **THEN** request send timestamps reflect the actual upstream transport attempt after release rather than fabricated timestamps during the pause

### Requirement: Compact status and centered body states
The executor SHALL display status choices as numeric codes only and center body-only unavailable, bodyless, and loading messages in the body pane. Streaming and standard read-only body explanations SHALL use the current interface language. Buffered read-only bodies SHALL retain their Text and Hex views.

#### Scenario: Numeric response status choices
- **WHEN** the user opens the response status selector
- **THEN** the selected value and choices contain numeric codes without reason phrases, preserving the existing 200–599 edit range and original non-standard code

#### Scenario: Streaming or oversized body has no preview
- **WHEN** the selected body's bytes are unavailable because it is streaming, exceeds the buffering limit, or its pre-read timed out
- **THEN** a centered explanation replaces the body preview without disabling otherwise permitted status or header edits

#### Scenario: Loading and bodyless messages
- **WHEN** a selected body is loading or its method/status disallows a body
- **THEN** its explanation is centered in the body pane

#### Scenario: Buffered read-only body remains inspectable
- **WHEN** the selected body is buffered but not eligible for editing
- **THEN** the read-only explanation accompanies the existing Text and Hex views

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
