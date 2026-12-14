# traffic-history Specification

## Purpose
Defines how saved traffic is browsed, categorized, imported, and exported, and how existing history files remain usable.

## Requirements

### Requirement: Saved history browsing
The Capture section SHALL list saved histories by alias or creation date, and selecting one SHALL show its traffic in the same table and detail panel as live capture. Saved-session visual construction SHALL be limited to visible rows and bounded overscan, while every listed session remains reachable by scrolling and keyboard navigation.

#### Scenario: Opening a history
- **WHEN** the user selects a saved history
- **THEN** its entries are shown with the same filters, columns, and detail views as live capture

#### Scenario: Refreshing
- **WHEN** the user activates refresh
- **THEN** the list reflects the histories currently on disk

#### Scenario: Many saved sessions
- **WHEN** the Capture sidebar contains 1000 saved histories
- **THEN** it builds only visible session rows and bounded overscan without loading entries or entry indexes for unopened histories
- **AND** pointer and keyboard navigation can reach and activate a session near the end of the list

#### Scenario: Refresh changes row positions
- **WHEN** a refresh, deletion, or import changes session positions while the list is scrolled or focused
- **THEN** the opened session and valid focus target continue to refer to their original session identities
- **AND** index changes alone do not open another session or redirect a pending action

#### Scenario: A menu anchor leaves view
- **WHEN** an open saved-session row menu loses its anchor because that session scrolls out of view or is removed
- **THEN** the menu closes and cannot act on a different row at the same position

#### Scenario: Empty or resized session list
- **WHEN** the list becomes empty, its viewport is resized, or interface text is enlarged
- **THEN** loading and empty states remain usable and all nonempty rows, including the last one, remain reachable with vertically readable text and controls in either theme and language

#### Scenario: Replacement history fails to load
- **WHEN** history A is open and loading history B fails
- **THEN** A remains available with its previous data rather than being replaced with partial B results
- **AND** the existing failure-reporting and loading-indicator behavior is preserved

#### Scenario: Candidate history has duplicate row identities
- **WHEN** a candidate history returns multiple records with the same row identity
- **THEN** loading reports a failure and keeps the previous history available instead of publishing ambiguous selections
- **AND** the saved file is not rewritten

### Requirement: History deletion
The user SHALL be able to delete one history or clear all histories after confirmation.

#### Scenario: Clear all
- **WHEN** the user confirms Clear All
- **THEN** readable saved histories are removed and the list updates in every window

#### Scenario: Unsupported history file
- **WHEN** a history file has an unsupported or unknown version
- **THEN** it is skipped without being deleted

### Requirement: Existing data compatibility
FlowLens SHALL read existing history files, settings, API Collections, and plugins from the existing `FlowLens` data directory without conversion.

#### Scenario: Upgrading from the previous build
- **WHEN** FlowLens starts on a machine with data written by the previous Wails build
- **THEN** existing HBIN v1 and v2 histories, settings, API Collections, rewrite rules, and plugins are available

#### Scenario: New history format
- **WHEN** FlowLens saves a new history, from a capture or from a HAR import
- **THEN** it is written as HBIN v3

#### Scenario: Binary WebSocket message from an older history
- **WHEN** the user opens a binary WebSocket message in a history written as HBIN v1 or v2
- **THEN** its hex view, size, and saved file hold the message's original bytes, exactly as for the same message in a v3 history

#### Scenario: Unknown history version
- **WHEN** the history directory holds a file with a version newer than v3
- **THEN** the file is skipped and is not deleted

#### Scenario: Exporting a v3 history
- **WHEN** the user exports a v3 history as HAR or as traffic files
- **THEN** export is offered and produces the same content it does for a v2 history

### Requirement: Traffic categories
The Categories section SHALL group the current capture or selected history by host and by process with a structure tree, with search, and filter the traffic table by the selected node. Category results SHALL update whenever their source, applicable filters, search, or language changes, including changes outside the currently selected subset. Unchanged redraws SHALL reuse previously derived category results.

#### Scenario: Selecting a host
- **WHEN** the user selects a host node
- **THEN** the table shows only that host's entries and indicates the capture or history source

#### Scenario: Searching categories
- **WHEN** the user searches and nothing matches
- **THEN** an empty state for no matching domains or processes is shown

#### Scenario: Base data changes outside the selected subset
- **WHEN** source data changes the available host or process categories without changing the table's currently selected subset
- **THEN** the category choices reflect the new data after the normal refresh interval
- **AND** existing valid selections remain applied

#### Scenario: Repeated unchanged redraws
- **WHEN** a large history's category sidebar redraws without relevant source, filter, search, or language changes
- **THEN** it reuses the current category summaries and prepared tree/list data while constructing only the controls needed for the viewport

#### Scenario: A table filter temporarily hides structure nodes
- **WHEN** a table search or tab hides expanded structure nodes while Categories is visible, and the filter is then cleared
- **THEN** the nodes return with their previous expansion

#### Scenario: Search or language changes
- **WHEN** the user changes category search or the interface language with active host or process filters
- **THEN** visible labels and matching choices update without discarding selected filters hidden by search
- **AND** returning to an empty search restores the complete applicable category choices

### Requirement: HAR import
The user SHALL be able to import HAR files through a file picker or by dropping `.har` files onto the capture or history traffic table, including its empty state.

#### Scenario: Importing several files
- **WHEN** the user imports three HAR files
- **THEN** they are processed sequentially with progress shown, each successful file becomes a separate history named after it, and the first successful result opens

#### Scenario: Partial failure
- **WHEN** one of several files is invalid
- **THEN** the other files are imported and the result reports imported files and entries, skipped entries, unavailable bodies, and failed files

#### Scenario: Canceled picker
- **WHEN** the user cancels the file picker
- **THEN** nothing happens

#### Scenario: Drop indication
- **WHEN** `.har` files are dragged over the traffic table
- **THEN** the table indicates that dropping imports them

### Requirement: Traffic export
Capture and history menus SHALL export entries as CSV and HAR, and row menus SHALL also export Request, Request Headers, Request Body, Response, Response Headers, Response Body, and Request + Response.

#### Scenario: Exporting selected entries as HAR
- **WHEN** the user exports selected entries as HAR
- **THEN** a destination is requested, entries are written in ID order, and the result reports exported, skipped, and missing-body counts

#### Scenario: Interrupted export
- **WHEN** an export fails while writing
- **THEN** any existing file at the destination remains intact

#### Scenario: Format unavailable for the selection
- **WHEN** no selected entry has the metadata or terminal state required for the chosen format, such as a response body on an exchange that failed before receiving response headers
- **THEN** that format is shown as unavailable

#### Scenario: Export scope is stable during capture
- **WHEN** new traffic arrives during an export
- **THEN** only the entries chosen when the export began are written

### Requirement: Export retained bodies of terminal exchanges
Body and message export SHALL accept completed, failed, and canceled messages with valid message metadata and readable captured payloads, including retained breakpoint snapshots. Payload exports SHALL preserve captured bytes independently of transport success; pending messages SHALL remain ineligible, and missing payloads SHALL be skipped and counted.

#### Scenario: Aborted message has a retained body
- **WHEN** a user exports an aborted request or response whose body was retained
- **THEN** the matching Body/message export is offered and writes the retained content without changing its failure state or fabricating metrics

#### Scenario: Failed message has no readable body
- **WHEN** a terminal message passes the metadata check but its body is missing when export reads it
- **THEN** the writer skips the entry and reports it in the skipped count

#### Scenario: Pending and partial captured messages
- **WHEN** a message is still pending
- **THEN** Body/message export remains unavailable
- **WHEN** a failed or canceled message has readable partial captured bytes
- **THEN** Body/message export writes those captured bytes without claiming successful transport completion

### Requirement: Export safety notice
Exports SHALL NOT redact content automatically, except HAR exports started while the HAR export redaction setting is on. CSV, Request, Request Headers, Request Body, Response, Response Headers, Response Body, and Request + Response exports SHALL always contain captured values unchanged, whatever the setting.

#### Scenario: Sensitive headers
- **WHEN** an entry with an `Authorization` header is exported as HAR while HAR export redaction is off
- **THEN** the exported file contains the header unchanged

#### Scenario: Non-HAR export while redaction is on
- **WHEN** HAR export redaction is on and the user exports an entry with an `Authorization` header as Request Headers, Request + Response, or CSV
- **THEN** the exported file contains the header unchanged

#### Scenario: Unredacted HAR output is unchanged
- **WHEN** HAR export redaction is off
- **THEN** the HAR file has the same content as before this setting existed and carries no redaction marker

### Requirement: HAR export redaction scope
When HAR export redaction is on, HAR export SHALL redact every exported entry for capture and saved history sources, whether all or selected entries are exported. Each export SHALL use the saved setting value at the moment the export starts.

#### Scenario: Exporting a saved history with redaction on
- **WHEN** HAR export redaction is on and the user exports selected entries of a saved history as HAR
- **THEN** the selected entries are redacted exactly as they would be in a capture export

#### Scenario: Setting changes during an export
- **WHEN** an export starts with redaction off and the user saves redaction on before it finishes
- **THEN** that export finishes without redaction, and the next HAR export is redacted

### Requirement: Sensitive name matching
Redaction SHALL use a fixed, built-in name list, compared case-insensitively after removing `-`, `_`, and `.`. A name SHALL match when it equals `auth`, `pwd`, `otp`, `session`, `csrf`, `xsrf`, `jwt`, `assertion`, `codeverifier`, or `cookie`, or ends with `authorization`, `token`, `secret`, `password`, `passwd`, `passcode`, `apikey`, `privatekey`, `signature`, `credential`, or `sessionid`. URL query and form parameters SHALL also match `code`, `key`, and `sig`.

#### Scenario: Matching names
- **WHEN** a redacted HAR contains a header `X-Amz-Security-Token`, a query parameter `access_token`, a form parameter `client_secret`, and a JSON key `apiKey`
- **THEN** all four values are redacted

#### Scenario: Names that do not match
- **WHEN** a redacted HAR contains a header `Sec-WebSocket-Key` or `Access-Control-Allow-Credentials`, a query parameter `state`, or a JSON key `token_type`
- **THEN** those values are unchanged

#### Scenario: Parameter-only names
- **WHEN** a redacted HAR contains a query parameter `code` and a JSON key `code`
- **THEN** the query value is redacted and the JSON value is unchanged

### Requirement: HAR header and cookie redaction
A redacted HAR SHALL replace the values of headers whose names match with `[REDACTED]`, keeping every header field's name, casing, position, and count. `Authorization`-style values SHALL keep a leading scheme word. `Cookie` and `Set-Cookie` SHALL keep cookie names and `Set-Cookie` attributes and replace only cookie values. The HAR `cookies` arrays SHALL match the redacted headers. Empty values SHALL stay empty.

#### Scenario: Bearer token
- **WHEN** a request has `Authorization: Bearer abc.def.ghi`
- **THEN** the redacted HAR header value is `Bearer [REDACTED]`

#### Scenario: Request cookies
- **WHEN** a request has `Cookie: sid=1; theme=dark`
- **THEN** the header value is `sid=[REDACTED]; theme=[REDACTED]` and the request `cookies` array lists `sid` and `theme` with value `[REDACTED]`

#### Scenario: Response cookie attributes
- **WHEN** a response has `Set-Cookie: sid=1; Path=/; Secure; HttpOnly`
- **THEN** the header value is `sid=[REDACTED]; Path=/; Secure; HttpOnly` and the response `cookies` entry keeps its path, secure, and httpOnly values

#### Scenario: Header order and duplicates
- **WHEN** a request has two `X-Api-Key` fields between other headers, one of them empty
- **THEN** both fields keep their positions and casing, the non-empty one reads `[REDACTED]`, and the empty one stays empty

#### Scenario: Header without a match
- **WHEN** a request has `Content-Type: application/json`
- **THEN** its value is unchanged

### Requirement: HAR URL redaction
A redacted HAR SHALL replace URL user info, and the values of query and fragment parameters whose names match, in the request URL, `queryString`, the HTTP/2 and HTTP/3 `:path` request header, `Location` and `redirectURL`, `Referer`, `Content-Location`, and URLs inside error text. Other URL parts, parameter order, duplicates, and empty values SHALL stay unchanged, and `queryString` SHALL agree with the redacted request URL.

#### Scenario: OAuth redirect
- **WHEN** a response has `Location: https://app.example/cb?code=abc&state=xyz`
- **THEN** both `Location` and `redirectURL` carry a redacted `code` value and keep `state=xyz`

#### Scenario: Request URL and query string
- **WHEN** a request URL is `https://api.example/v1?key=secret&q=test`
- **THEN** the HAR `url` redacts the `key` value, keeps `q=test`, and `queryString` lists `key` as `[REDACTED]` and `q` as `test`

#### Scenario: HTTP/2 request path
- **WHEN** an HTTP/2 request has `:path: /v1?access_token=abc&q=test`
- **THEN** the `:path` header value redacts the `access_token` value and keeps `q=test`

#### Scenario: Token in a fragment
- **WHEN** a response has `Location: https://app.example/cb#access_token=abc&state=xyz`
- **THEN** both `Location` and `redirectURL` carry a redacted `access_token` value and keep `state=xyz`

#### Scenario: User info
- **WHEN** a request URL contains `user:pass@` user info
- **THEN** the HAR `url` contains neither the user name nor the password

#### Scenario: Error text
- **WHEN** an exchange failed with an error whose text contains the request URL including `?token=abc`
- **THEN** the HAR `_error` text contains the URL with the `token` value redacted

#### Scenario: Scheme-relative URL user info
- **WHEN** a response has `Location: //user:pass@app.example/cb?code=abc`
- **THEN** both `Location` and `redirectURL` redact the user info and the `code` value

#### Scenario: Apostrophes in error URLs
- **WHEN** an error contains a URL with `?q=O'Reilly&token=abc'def&password=secret`
- **THEN** the HAR `_error` text keeps `q=O'Reilly` and redacts the complete `token` and `password` values, preserving surrounding quotes and error text

### Requirement: HAR body redaction
A redacted HAR SHALL replace the values of matching URL-encoded and multipart form parameters. For JSON request and response bodies up to 4 MiB, it SHALL replace each non-null, non-empty scalar under a matching key, including inside nested objects and arrays, with `"[REDACTED]"`, keeping the other bytes. Other bodies SHALL be exported unchanged, and empty and missing bodies SHALL stay distinct.

#### Scenario: Login form
- **WHEN** a URL-encoded request body is `user=alice&password=hunter2`
- **THEN** `postData.params` lists `user` as `alice` and `password` as `[REDACTED]`

#### Scenario: Token response
- **WHEN** a JSON response body is `{"access_token":"abc","token_type":"Bearer","expires_in":3600}`
- **THEN** the exported text is `{"access_token":"[REDACTED]","token_type":"Bearer","expires_in":3600}`

#### Scenario: Matching key with a nested value
- **WHEN** a JSON body contains `"password": {"old": "a", "new": "b"}`
- **THEN** the exported text contains `"password": {"old": "[REDACTED]", "new": "[REDACTED]"}` with its original spacing

#### Scenario: Bodies outside the supported forms
- **WHEN** a body is binary, Base64-encoded, not JSON or a structured form, malformed JSON, or a JSON body larger than 4 MiB
- **THEN** it is exported unchanged

#### Scenario: Empty and missing bodies
- **WHEN** a redacted export includes an empty body and an entry whose cached body is missing
- **THEN** the empty body stays empty and the missing body is still reported in the missing-body count

### Requirement: HAR local detail removal
A redacted HAR SHALL omit the originating process executable path and the client address, address family, and port extensions. It SHALL keep the process name, process ID, server address, and connection IDs.

#### Scenario: Process attribution present
- **WHEN** an entry with an attributed process and a local client address is exported with redaction on
- **THEN** the `_app` extension keeps its name, ID, and PID, and has no path, and the entry has no client address, family, or port

### Requirement: Redacted HAR metrics
Redaction SHALL NOT change sizes, timings, states, or timestamps. `headersSize`, `bodySize`, `content.size`, `compression`, `timings`, and FlowLens timestamp and state extensions SHALL keep the values an unredacted export would write, including unknown values of `-1`.

#### Scenario: Redacted JSON body sizes
- **WHEN** a JSON response body shrinks or grows after redaction
- **THEN** `content.size`, `compression`, and `bodySize` equal the values of an unredacted export of the same entry

### Requirement: Redacted HAR marking
A redacted HAR SHALL carry a log-level `_redacted: true` extension and a `log.comment` stating that sensitive values were redacted. The export result notification SHALL say so. HAR import SHALL treat redacted values as literal text.

#### Scenario: Export notification
- **WHEN** a redacted HAR export completes
- **THEN** the notification reports the exported, skipped, and missing-body counts and states that sensitive values were redacted

#### Scenario: Importing a redacted HAR
- **WHEN** the user imports a redacted HAR file
- **THEN** the import succeeds and the history shows `[REDACTED]` wherever a value was replaced

### Requirement: Category section headers
Host, Process, and Structure SHALL have full-width headers on the normal sidebar background, with a single divider between groups. At the default text size each header SHALL be 32 px tall. Its end-aligned chevron SHALL point down when collapsed and up when expanded.

#### Scenario: Collapsing a section
- **WHEN** the user clicks the Host header or its chevron
- **THEN** the host list disappears and the Process header immediately follows the divider
- **AND** the other groups keep their expansion state and remain clickable at their displayed positions

### Requirement: Category filter check marks
A selected host or process filter SHALL show an accent check mark at the end of its row, beside its 20 px globe or process icon. Rows SHALL NOT show entry counts.

#### Scenario: Selecting two hosts
- **WHEN** the user selects two hosts in the category tree
- **THEN** both rows show an accent check mark, and the traffic list shows entries for either host

### Requirement: Structure tree rows
Structure folders SHALL show a 20 px folder icon and an end-aligned chevron that rotates when the folder opens. Nested rows SHALL show ancestor guides. Rows SHALL be rounded and SHALL show a hover background.

#### Scenario: Expanding a folder
- **WHEN** the user expands a path segment in the structure tree
- **THEN** its chevron rotates, its icon becomes an open folder, and its children appear below it

### Requirement: History memory release
FlowLens SHALL retain decoded entries and bodies only for the open history. Closing or replacing it SHALL release its details, viewer caches, filters, rows, and categories. The service MAY cache up to four recently used indexes. Listing, refreshing, and startup cleanup SHALL NOT load additional indexes.

#### Scenario: Closing the history tab
- **WHEN** the user closes the history tab of a history with 100000 entries
- **THEN** its entries, details, filter results, table rows, and category tree are released and the capture table is shown

#### Scenario: Many saved histories
- **WHEN** 100 saved histories of 50000 entries each exist and the user starts FlowLens or refreshes the history list
- **THEN** no history's entries or entry index are kept in memory until that history is opened or exported

#### Scenario: Reopening a closed history
- **WHEN** the user opens a history again after closing its tab
- **THEN** it shows the same entries and details as before

#### Scenario: Opening another history
- **WHEN** the user opens a second history while the first is open
- **THEN** the first history's decoded entries, bodies, and viewer data are released, while its compact index may remain in the bounded cache

#### Scenario: Closing after viewing a large body
- **WHEN** the user closes a history after viewing its body, Raw, Hex, SSE, WebSocket, or image details
- **THEN** the hidden detail viewers retain none of those payloads, and pending decoding or parsing results cannot repopulate them

#### Scenario: Accessing more than four saved histories
- **WHEN** opening or exporting another history would cache a fifth entry index
- **THEN** the least recently used index is evicted and the cache contains at most four indexes

### Requirement: Lightweight history browsing
An opened history SHALL retain only the fields needed for its complete table, filters, categories, and action availability. Full headers, trailers, TLS details, certificates, and bodies SHALL be loaded on demand for inspection or actions. All rows SHALL remain searchable and sortable, and HBIN v1-v3 reading, export ordering, and exact stored content SHALL remain unchanged.

#### Scenario: Opening a large history
- **WHEN** a saved history contains many records with large headers or certificates
- **THEN** all rows are available without retaining those full details for every record

#### Scenario: Inspecting and acting on a summarized row
- **WHEN** the user inspects a row, copies cURL, edits its request, resends it, or exports it
- **THEN** the operation uses the complete stored record with duplicate headers, casing, order, trailers, metrics, process information, and body availability preserved

#### Scenario: Replacing or closing an in-progress history read
- **WHEN** the user changes the selected history or detail, closes the history, or shuts down during a read
- **THEN** obsolete reads are canceled and their results cannot restore discarded data

#### Scenario: Detail read fails
- **WHEN** a selected record can no longer be read
- **THEN** no incomplete summary is presented as a complete record or used to construct a request, and the existing error-reporting path reports the failure

### Requirement: Bounded history scan allocation
Opening a history SHALL skip details not needed by its rows without allocations proportional to those fields' encoded payload sizes. The list SHALL preserve its existing fields and actions, and complete stored details SHALL remain available on demand. Selective reading SHALL preserve HBIN v1-v3 compatibility, validation, cancellation, and file contents.

#### Scenario: Large cookies and certificates
- **WHEN** a history contains large Cookie, Set-Cookie, custom header, trailer, certificate, or unused TLS fields
- **THEN** loading its list does not materialize those payloads as strings, byte arrays, or object collections
- **AND** opening a detail or performing an action still reads the complete stored content

#### Scenario: List fields and older histories
- **WHEN** a valid HBIN v1, v2, or v3 history is opened
- **THEN** all existing rows, first Content-Type values, protocols including TCP selected ALPN, flags, metrics, process information, sorting, filtering, and action availability are preserved
- **AND** full reads preserve header order, duplicates, casing, empty versus missing data, and unknown metrics

#### Scenario: Invalid skipped field
- **WHEN** a skipped field is truncated or a header block has an invalid flag or excessive field count
- **THEN** loading reports the existing decoding failure instead of accepting an incomplete record

#### Scenario: Cancellation while skipping
- **WHEN** a history read is canceled during a large skipped field
- **THEN** the read stops through the existing cancellation path and obsolete results cannot repopulate the list

### Requirement: Staged history inspection
History inspection SHALL read complete metadata first. Only Raw, Body, or WebSocket panes SHALL request the body record. Metadata-only views SHALL remain independent of body decoding. When switching rows, the visible panes follow the [detail loading rules](../traffic-inspection/spec.md#requirement-stable-detail-loading-transitions).

#### Scenario: Inspecting headers with a large body
- **WHEN** the user opens a history entry with only Overview and Headers visible
- **THEN** complete metadata is available without loading its body
- **AND** switching between body-dependent panes starts at most one body-record read for the selection

#### Scenario: Body read fails
- **WHEN** body decoding fails after metadata is available
- **THEN** the readable metadata remains visible and the existing error path reports the failure
- **AND** redraws do not repeatedly restart the failed read; closing and reopening permits another attempt

#### Scenario: Superseded read
- **WHEN** the selected record changes, details close, or the history closes during either read stage
- **THEN** obsolete work is canceled and late results cannot repopulate the detail or its viewers

#### Scenario: Full record actions
- **WHEN** the user copies cURL, edits, resends, or exports without viewing a body first
- **THEN** the action still receives the complete stored input independently of the inspection load state

### Requirement: Economical history view working storage
Derived record-processing state for an open history SHALL retain only its current result views and selection. Temporary filter and sort intermediates SHALL become reclaimable after the operation. Clearing filters or sorting, substantially reducing the result, and closing or replacing the history SHALL release working storage no longer needed. Every original row and complete value SHALL remain available to the existing browse and action contracts.

#### Scenario: Large history without active transforms
- **WHEN** the user opens a valid 100000-entry history without filters or sorting
- **THEN** all entries remain available without retaining additional complete copies of row records solely for table binding or live-update processing

#### Scenario: Repeated filter and sort operations
- **WHEN** the user repeatedly applies and clears search, category filters, and sorting on the same history
- **THEN** retained working storage settles to what the current result requires rather than accumulating previous results or temporary comparison values
- **AND** an unsorted result returns to source order without modifying the original history

#### Scenario: Complete-value sorting and unknown values
- **WHEN** records differ only after the displayed preview, contain mixed-case text, or have unknown duration or size
- **THEN** sorting uses complete values, preserves existing text and tie ordering, and places unknown numeric values last in both directions
- **AND** filtering, inspection, copying, and export preserve exact stored content and empty-versus-missing distinctions

#### Scenario: Result shrinks or becomes empty
- **WHEN** a large result shrinks to a few entries or no entries through filtering or view deletion
- **THEN** unnecessary derived storage and obsolete references become reclaimable, removed selections are reconciled, and the empty state remains usable
- **AND** clearing the filter or reopening the history restores rows according to the existing rules without modifying the saved file

#### Scenario: Replacement reuses IDs
- **WHEN** the current result is replaced with different records that reuse IDs or have the same row count
- **THEN** filter, order, category, and displayed values reflect the new records rather than stale cached values
- **AND** opening a different saved session clears its predecessor's selection, focus, and details

#### Scenario: Read completes after cancellation
- **WHEN** an obsolete history load finishes after a different selection, history closure, or shutdown canceled it
- **THEN** it cannot publish rows, rebuild released derived state, or change the active selection

### Requirement: Category view memory lifecycle
Leaving Categories or collapsing its secondary sidebar SHALL release its derived record references, summaries, tree data, and menu state. For the same source, search, filter selections, and valid expansion and navigation choices SHALL survive this release. Reopening SHALL rebuild from current data. Closing or replacing the source SHALL discard its source-specific derived state and choices under the existing reset behavior.

#### Scenario: Hide and reopen the same source
- **WHEN** the user hides Categories with active filters and expanded structure nodes, then returns to the same source
- **THEN** the hidden view releases derived data without clearing the applied filters
- **AND** reopening reconstructs current data once and restores still-valid search, expansion, selection, and scroll intent

#### Scenario: Data changes while Categories is hidden
- **WHEN** rows are replaced or removed while Categories is hidden and the user reopens it
- **THEN** the rebuilt view reflects current rows, discards obsolete navigation targets, and clamps its scroll position
- **AND** no hidden menu or callback can act on the previous source

#### Scenario: Source closes while Categories is hidden
- **WHEN** the history closes or is replaced before Categories is shown again
- **THEN** its derived data cannot be restored by a later redraw, and the next category view uses only the active source

### Requirement: Saved history renaming
The saved history context menu SHALL offer a Rename action that opens a dialog prefilled with the session's current name. Trimmed names up to 120 characters SHALL be accepted, and submitting an empty or whitespace-only name SHALL clear the session's display name back to its creation date. Renaming SHALL update the History sidebar, any open History tab title, the Categories source label, and suggested export filenames immediately without reloading entries or changing list order.

#### Scenario: Renaming an open saved history
- **WHEN** the user chooses Rename from a saved history's context menu, enters `"checkout-debug"`, and saves while that history is open
- **THEN** the History list row, the open History tab title, the Categories source label, and subsequent export filename suggestions immediately show `"checkout-debug"`
- **AND** the opened history's rows, selection, detail view, and scroll position remain intact

#### Scenario: Clearing a saved history name
- **WHEN** a saved history created from a named capture or a HAR import is renamed with an empty or whitespace-only value
- **THEN** the History list row reverts to the session's creation date and the open History tab title reverts to the creation date and time
- **AND** that cleared state persists across list refreshes and application restarts instead of reverting to the original embedded name

#### Scenario: Rename remains bound to session identity
- **WHEN** the Rename dialog is open for history A and a background list refresh reorders or adds other sessions before the user confirms
- **THEN** saving applies the new name to history A rather than to whatever row moved to its previous index

#### Scenario: Rename failure keeps dialog open
- **WHEN** saving a history rename fails because the target session no longer exists or storage returns an error
- **THEN** FlowLens reports the error and keeps the Rename dialog open so the user can retry or cancel
- **AND** while a save is in progress, the dialog disables duplicate submission and dismissal

#### Scenario: Rename while exporting or clearing
- **WHEN** an export is running
- **THEN** renaming a saved history remains available and does not disturb the in-flight export
- **WHEN** Clear All is in progress
- **THEN** Rename is disabled in the saved history context menu

### Requirement: Saved history name persistence and cleanup
Saved history name overrides SHALL persist across restarts without modifying HBIN v1, v2, or v3 files on disk or invalidating cached entry offsets. Renaming a nonexistent history, an invalid key, a name over 120 characters, or the active live capture session SHALL fail. Deleting, clearing, expiring, or externally removing a history SHALL clean up its override without affecting surviving or unsupported-version histories.

#### Scenario: Persistence without modifying HBIN files
- **WHEN** the user renames an HBIN v1, v2, or v3 saved history and restarts FlowLens
- **THEN** the renamed label is still shown after restart
- **AND** the history's `.hbin` and `.hidx` files remain byte-for-byte unchanged and readable for inspection and export

#### Scenario: Rejecting invalid or active-session rename
- **WHEN** a history rename targets the active live capture key, a missing history key, or a trimmed name longer than 120 characters
- **THEN** the operation fails with an error and leaves persisted names unchanged

#### Scenario: Cleanup on delete, clear, and retention
- **WHEN** a renamed history is deleted individually, cleared via Clear All or Clear Cache and History, or removed by startup retention cleanup
- **THEN** its persisted name override is removed once its disk files are deleted
- **AND** if a history's disk deletion fails or a file has an unsupported format version and is skipped, its persisted state is not prematurely discarded

#### Scenario: Orphan override cleanup after external file removal
- **WHEN** a saved history's files are removed outside FlowLens and a clean history refresh runs without recovery errors
- **THEN** the orphaned name override is removed while overrides for existing histories and the active capture key are preserved

### Requirement: Releasing large session storage
The desktop SHALL combine pending heap checks after bulk releases. Ordinary row changes SHALL NOT force collection. When the index cache exceeds an estimated 16 MiB, the history service SHALL evict least recently used indexes first and always keep the most recently used one.

#### Scenario: Close a large session
- **WHEN** closing or replacing a history releases at least 4,096 rows or 8 MiB of selected HTTP bodies
- **THEN** a background check can return unused pages to the operating system without blocking navigation

#### Scenario: Large index
- **WHEN** the most recently used index alone exceeds the budget
- **THEN** it remains cached and all older indexes are evicted

### Requirement: Consistent gRPC history snapshots
A periodic or final save SHALL bound each side to its captured prefix. Only complete frames contained in that prefix SHALL appear as messages.

#### Scenario: Save while both directions grow
- **WHEN** a periodic save overlaps a partial request, a complete response and subsequent incoming data
- **THEN** the saved snapshot contains only the bytes it acquired and its message counts reflect only complete messages
- **AND** a subsequent save includes later completed messages once without fabricating an ending for the earlier snapshot

#### Scenario: Interrupted replacement
- **WHEN** the application exits during replacement or the history write rolls back
- **THEN** recovery exposes only the committed pair using ordinary HBIN recovery
- **AND** no observation referencing data outside either saved body can be opened

### Requirement: Bounded gRPC history access and cleanup
Browsing SHALL identify native RPCs and available RPC codes without loading bodies, complete trailer arrays, definitions or message lists. Opening the gRPC Body view SHALL read only the selected call with bounded working memory and cancellation. Temporary message pages SHALL be released with the reader.

#### Scenario: Large retained conversation
- **WHEN** a long call moves from live memory to spill storage and is later saved
- **THEN** its per-direction order and exact message bytes remain available through both transitions
- **AND** a user can inspect a late message without retaining the complete decompressed conversation in memory

#### Scenario: Release readers on deletion
- **WHEN** an individual deletion, retention pass or Clear Cache and History successfully removes a history
- **THEN** its temporary readers and pages are released without deleting the Proto Library

### Requirement: Portable gRPC bodies
The `.hbin` and `.hidx` pair SHALL preserve both captured bodies and ordered metadata without message timestamps, interleaving, schema selections, descriptors, or decoded JSON. Opening a saved RPC SHALL rebuild both lists from those bodies.

#### Scenario: Reopen or move a recording
- **WHEN** two requests A and B and two responses X and Y are recorded and the pair is reopened locally or elsewhere
- **THEN** the request pane shows A and B and the response pane shows X and Y, each numbered from one
- **AND** no cross-direction order or message times are inferred, and the current Proto Library supplies any match

#### Scenario: Export a recorded stream
- **WHEN** the user exports traffic to HAR or exports a body
- **THEN** existing byte, ordering, redaction and missing-body rules apply without adding library paths, descriptors or decoded fields
- **AND** a binary Protobuf body is outside existing HAR field redaction
