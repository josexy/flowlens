# traffic-capture Specification

## Purpose
Defines the capture workspace: controlling the proxy from the toolbar and viewing, filtering, and acting on live traffic in the traffic table.

## Requirements

### Requirement: Proxy control
The capture toolbar SHALL start and stop the proxy and show whether it is running and on which address. A compact split control SHALL fit its localized labels and keep a stable width across states: Start Proxy when stopped, Pause while recording, and Resume while paused. When running, its dropdown SHALL offer Stop Proxy. Recording state SHALL be expressed by the split control, without an extra label beside proxy status; pending operations SHALL disable conflicting actions.

#### Scenario: Starting the proxy
- **WHEN** the user starts the proxy with a valid configuration
- **THEN** the toolbar shows the running state and listening address, and recording is enabled

#### Scenario: Start failure
- **WHEN** the proxy cannot start, such as when the port is in use
- **THEN** the error is shown and the toolbar stays in the stopped state

#### Scenario: Stop from the split menu
- **WHEN** the user chooses Stop Proxy while recording is active or paused
- **THEN** the proxy stops and the control returns to Start Proxy without clearing existing traffic

#### Scenario: Accessible split control
- **WHEN** the user operates the control by keyboard in either theme and interface language
- **THEN** its primary action and dropdown are separately focusable, clearly named, and perform the same operations as pointer activation

### Requirement: Quick proxy settings
The toolbar SHALL let the user change proxy mode, listening host, port, upstream proxy disabling, HTTP/2 disabling, anti-cache, anti-compression, TLS verification skipping, and domain include and exclude filters.

#### Scenario: Invalid port
- **WHEN** the user enters a port outside 1 to 65535
- **THEN** the value is rejected with a message and the saved port is unchanged

#### Scenario: Domain filters
- **WHEN** the user saves domain filters
- **THEN** the toolbar shows the active filter count and new traffic follows the filters

### Requirement: DNS cache control
The toolbar SHALL let the user enable the shared DNS cache, set a duration from 1 to 3600 seconds, apply it, and clear it.

#### Scenario: Invalid duration
- **WHEN** the user enters a duration outside 1 to 3600
- **THEN** the value is rejected and the applied configuration is unchanged

#### Scenario: Clearing the cache
- **WHEN** the user clears the DNS cache
- **THEN** cached records are removed without interrupting existing connections

### Requirement: Managed system proxy control
On Windows and macOS the toolbar SHALL toggle the system proxy to the active listener, and on Linux the control SHALL NOT be shown.

#### Scenario: Unsupported mode on Windows
- **WHEN** the proxy mode is SOCKS5 on Windows
- **THEN** the system proxy control is disabled with an explanation

#### Scenario: Listener on all interfaces
- **WHEN** the listener host is `ALL`
- **THEN** the system proxy points to `127.0.0.1`

### Requirement: Live traffic table
The traffic table SHALL show new entries as they are captured and update existing rows as their exchanges progress, retaining at most the newest 5000 entries.

#### Scenario: Entries arrive
- **WHEN** traffic is captured while the table shows the latest entries
- **THEN** new rows appear in ID order

#### Scenario: Exceeding the retained limit
- **WHEN** more than 5000 entries have been captured
- **THEN** the lowest IDs are removed and evicted entries do not reappear from late events

### Requirement: Reading without losing position
While the user reads away from the newest entries, the table SHALL hold its displayed rows and report how many new requests are waiting.

#### Scenario: Scrolled away during capture
- **WHEN** the user has scrolled away from the newest edge and new traffic arrives
- **THEN** the visible rows stay in place and a Show new requests control displays the count

#### Scenario: Showing new requests
- **WHEN** the user activates Show new requests
- **THEN** the queued entries are applied in ID order and the table returns to the newest edge

#### Scenario: Patches while holding
- **WHEN** rows on screen receive status or timing updates while new entries are held
- **THEN** the visible rows update in place

### Requirement: Traffic filtering
The table SHALL filter by a search query over URL, target, port, source, and path, and by type tabs All, HTTP, HTTPS, WebSocket, SSE, gRPC, TCP, HTTP1, HTTP2, JSON, XML, Text, HTML, JS, Image, Media, and Binary.

#### Scenario: Search query
- **WHEN** the user types a search query
- **THEN** only matching rows are shown and the status bar total still counts all entries in the session

#### Scenario: Type tab with live traffic
- **WHEN** the JSON tab is active and a non-JSON response completes
- **THEN** that entry is not shown

#### Scenario: Filtering by RPC from a saved capture
- **WHEN** the user selects gRPC on a saved session and searches for a method path
- **THEN** matching native RPCs appear using row metadata without reading payloads or requiring an installed definition

### Requirement: Table columns
The table SHALL offer ID, Process, Method, Host, Path, Status, Type, Duration, Size, Server IP, and Protocol columns, which the user can sort, resize, reorder, and hide, with these preferences persisted.

#### Scenario: Persisted layout
- **WHEN** the user reorders, resizes, or hides columns and restarts FlowLens
- **THEN** the table opens with the saved column layout

#### Scenario: Incomplete values while sorting
- **WHEN** the table is sorted by duration or size and some exchanges are incomplete
- **THEN** rows without values stay last in either sort direction

#### Scenario: Sort cycle
- **WHEN** the user clicks a sortable column header repeatedly
- **THEN** the sort cycles through ascending, descending, and unsorted

### Requirement: Rendering at capacity
Scrolling the traffic table SHALL stay responsive at the retained entry limit, including while traffic is arriving. In capture and history, visual row construction SHALL be limited to the viewport and bounded overscan. Increasing source size SHALL NOT require constructing every row during a redraw. Data refresh, filtering, and sorting SHALL preserve their complete results and are distinct from viewport construction.

#### Scenario: Scrolling a full table
- **WHEN** the table holds 5000 entries and traffic is arriving
- **THEN** only rows in view and bounded overscan are built, and visual construction follows the visible rows and columns rather than the total entry count
- **AND** incoming updates, reading-position retention, and Show new requests continue to follow their existing contracts

#### Scenario: Large history with the same viewport
- **WHEN** the user views histories containing 5000, 50000, and 100000 entries with the same row content, columns, and viewport dimensions
- **THEN** settled redraws construct comparable numbers of cells without capping the available history rows
- **AND** all rows remain available to search, full-value sorting, native selection, and actions

#### Scenario: A selected record is updated in place
- **WHEN** an existing row receives a new revision under the same identity without changing displayed order
- **THEN** its displayed values and applicable details update while selection, focus, and the reading position remain correct
- **AND** a closed detail panel remains closed

#### Scenario: Sorting or filtering changes displayed order
- **WHEN** a filter or sort changes the visible membership or order while multiple rows are selected
- **THEN** surviving entries remain selected by identity, removed entries leave the selection, and range gestures use the resulting order
- **AND** inspection follows the existing remaining-selection rule and row actions use complete original records

#### Scenario: Enlarged or rearranged table
- **WHEN** the user changes text size or viewport dimensions, horizontally scrolls, or resizes, reorders, or hides columns
- **THEN** visible cells retain complete row backgrounds and markers, correct header and context-menu targeting, and native keyboard and accessibility behavior
- **AND** this behavior is preserved in both themes and interface languages, including an empty table or a table with no visible data columns

### Requirement: Row actions
The row context menu SHALL offer View, Copy as cURL, Copy (Target, URL, Domain, Path, Server IP, Client IP, Server Address, Client Address, Row), Export, Edit, Resend, Resend N Times, Highlight (Red, Orange, Yellow, Green, Blue, Purple, Clear), and Delete.

#### Scenario: Resend N times
- **WHEN** the user resends an entry N times with N from 1 to 1000
- **THEN** N requests are sent and appear according to the chosen proxy option

#### Scenario: Edit limit
- **WHEN** the user chooses Edit with more than 50 entries selected
- **THEN** a message states the limit and no tabs are opened

#### Scenario: Unavailable request body
- **WHEN** an entry's request body is unavailable and the user chooses Edit, Resend, or Copy as cURL
- **THEN** the action states that the body is unavailable and does not send incomplete data

#### Scenario: Deleting multiple entries
- **WHEN** the user deletes multiple selected entries and confirms
- **THEN** the entries are removed and the result is reported

### Requirement: Process column
The Process column SHALL show the application icon and name when available, updating as attribution completes, and a placeholder otherwise.

#### Scenario: Metadata before the icon
- **WHEN** the process name is known but its icon has not loaded
- **THEN** the name is shown with a placeholder icon and the icon appears once loaded

#### Scenario: Remote client
- **WHEN** a connection comes from a remote client
- **THEN** the row is marked remote and no local process lookup is shown

### Requirement: Capture session management
The capture workspace SHALL let the user clear traffic, rename the active capture session, and restart capture with Save and Restart or Discard and Restart when records exist.

The Capture workspace tab's context menu SHALL place Save first, followed by a separator before the close actions. Save SHALL invoke the existing Save and Restart operation directly and SHALL be disabled when the session is empty or a capture restart is in progress.

#### Scenario: Restart with records
- **WHEN** the user restarts capture while the session has records
- **THEN** FlowLens asks whether to save or discard them before starting a new session

#### Scenario: Save from the Capture tab
- **WHEN** the user chooses Save from the Capture workspace tab's context menu
- **THEN** FlowLens saves the current session to History and starts a new capture session without asking whether to discard it
- **AND** a failed save reports the existing restart error and preserves the current session

#### Scenario: Saved capture appears in History
- **WHEN** Save or Save and Restart completes successfully
- **THEN** the History list refreshes automatically to include the saved session without a manual refresh
- **AND** the live capture stays selected

#### Scenario: Renaming the active capture session
- **WHEN** the user chooses Rename from the live capture item's context menu, enters a new name, and saves
- **THEN** the live capture item displays the trimmed name and carries it into the saved history when persisted
- **AND** saving an empty or whitespace-only name clears the custom name and restores the default Capture label

### Requirement: Traffic table header style
The traffic table header SHALL have a 32 px band on the elevated background with semibold column titles and no vertical dividers. A hovered title SHALL get a hover background. The sorted column SHALL show an up or down arrow in the accent color. A resize handle SHALL appear in the accent color only while hovered.

#### Scenario: Sorted column
- **WHEN** the user sorts by ID descending
- **THEN** the ID title shows a down arrow in the accent color, and no divider lines separate the titles

### Requirement: Full method and status badges
Method and status badges SHALL show their full text within the traffic-cell preview limit, such as `OPTIONS` or `CONNECT`, at the default column widths. They SHALL use the 1.0.5 tones: each method's color on a 13% tint over the panel background, and the success, info, warning, error, and default status tones.

#### Scenario: Long method name
- **WHEN** an OPTIONS request is shown with default column widths
- **THEN** its badge reads `OPTIONS` with no ellipsis

### Requirement: Bounded traffic cell previews
Capture and history tables SHALL render text values using previews of at most 256 UTF-8 bytes, including a trailing ellipsis when shortened, without splitting a valid UTF-8 rune. Filtering, sorting, inspection, copying, and exports SHALL use original complete values. Empty and unknown-value presentations SHALL remain unchanged.

#### Scenario: Long path enters the viewport
- **WHEN** a row with a path longer than 256 bytes enters view in capture or history
- **THEN** the table shows a bounded prefix ending in an ellipsis in either theme and interface language
- **AND** the original path remains available through Copy Path and inspection

#### Scenario: Unicode boundary
- **WHEN** shortening a valid Unicode cell value would cut through a multibyte rune
- **THEN** the preview ends at the previous rune boundary before the ellipsis

#### Scenario: Suffix distinguishes records
- **WHEN** two full paths share their preview prefix but have different suffixes
- **THEN** searching, sorting, copying, and exporting distinguish the complete paths

### Requirement: Inspected and highlighted row markers
The row shown in the detail panel SHALL have a 3 px accent bar at its start and a 1 px accent outline. A highlighted row that is not selected SHALL have its highlight color as a background tint, a 3 px start bar, and a 1 px outline. The tint and outline SHALL be stronger in the dark theme.

#### Scenario: Inspecting a highlighted row
- **WHEN** the user opens a highlighted row in the detail panel
- **THEN** the row shows the selection tint with the accent bar and outline in place of the highlight marker

#### Scenario: Adjacent marked rows
- **WHEN** two adjacent rows have outlines in the displayed order
- **THEN** they share a single 1 px divider, with the inspected row's accent taking precedence
- **AND** each start bar sits flush against the table's leading edge

### Requirement: Aligned numeric columns
Duration and size cells SHALL use tabular numerals, so values line up across rows.

#### Scenario: Comparing durations
- **WHEN** rows show durations of 11 ms and 496 ms
- **THEN** digits of equal place value line up vertically

### Requirement: Selection export file name
Exporting selected rows SHALL use the base name `<alias>-selection` when the table shows a saved history that has an alias, and `flowlens-selection-<count>` otherwise. The format's usual suffix and extension SHALL follow the base name, as for other exports.

#### Scenario: History with an alias
- **WHEN** the table shows a saved history aliased "login-flow" and the user exports three selected rows as HAR
- **THEN** the save dialog suggests `login-flow-selection.har`

#### Scenario: Live capture
- **WHEN** the table shows live capture and the user exports three selected rows as CSV
- **THEN** the save dialog suggests `flowlens-selection-3-csv.csv`

### Requirement: Native row selection
Traffic tables SHALL use conventional native single, additive, range, drag, and keyboard selection. Selecting rows SHALL NOT itself open a closed detail panel. Selection SHALL track entry identity through table changes, exclude removed entries, and report its current count. An interrupted pointer gesture SHALL NOT leave selection or keyboard navigation stuck. Opening another saved session SHALL clear its previous selection, focus, and details.

#### Scenario: Click selects without opening details
- **WHEN** the detail panel is closed and the user clicks a row
- **THEN** that row alone is selected and focused, and the panel stays closed

#### Scenario: Click while details are open
- **WHEN** the detail panel is open and the user clicks another row
- **THEN** that row alone is selected and the panel shows it

#### Scenario: Clicking the only selected row
- **WHEN** exactly one row is selected and the user clicks it without a modifier
- **THEN** it remains selected and the detail panel's visibility does not change

#### Scenario: Additive selection
- **WHEN** row 2 is selected and the user Ctrl-clicks row 5 on Windows/Linux or Cmd-clicks it on macOS
- **THEN** rows 2 and 5 are selected, row 5 is focused, and a closed panel stays closed

#### Scenario: Removing a selected row
- **WHEN** rows 2 and 5 are selected and the user applies the additive modifier to row 5 again
- **THEN** row 5 leaves the selection and row 2 remains available for detail inspection

#### Scenario: Removing the last selected row
- **WHEN** the user removes the last selected row with the additive modifier
- **THEN** the count becomes zero and no entry remains displayed in the detail panel

#### Scenario: Shift selects a range
- **WHEN** row 2 is the selection anchor and the user Shift-clicks row 5
- **THEN** the inclusive range from row 2 through row 5 in current table order is selected

#### Scenario: Drag replaces the selection
- **WHEN** the user drags from row 4 to row 6 without modifiers
- **THEN** rows 4 through 6 are selected according to the native drag gesture and detail visibility does not change

#### Scenario: Quick drag
- **WHEN** a press and movement across several rows occur before the next drawn frame
- **THEN** the selection extends to the latest drag position and does not revert to the earlier selection

#### Scenario: Release outside the table
- **WHEN** a pointer gesture ends outside the table and the user returns to keyboard navigation
- **THEN** the next keyboard selection change succeeds without a delayed pointer action reverting it

#### Scenario: Window loses focus during a press
- **WHEN** the window loses focus during a press and the user subsequently returns to the table
- **THEN** keyboard movement and Select All continue to operate

#### Scenario: Drag selection near the edge
- **WHEN** the user drags a selection to the table's edge
- **THEN** the table scrolls and extends the selection

#### Scenario: Keyboard selection
- **WHEN** the table has focus and the user presses Down, Shift+Down, or the platform Select All binding
- **THEN** native row movement, range extension, or Select All occurs and a closed detail panel stays closed

#### Scenario: Selected entry evicted
- **WHEN** a selected entry leaves the retained traffic set
- **THEN** it leaves the selection and the displayed selection count updates

#### Scenario: Focused entry removed
- **WHEN** the inspected entry is filtered out, deleted, evicted, or deselected while other selected rows remain
- **THEN** inspection moves to the first remaining selected row in table order; if none remain, details close

#### Scenario: Sorting preserves identity
- **WHEN** the user sorts the table with selected rows
- **THEN** those entry IDs remain selected and a subsequent range gesture uses the displayed order

#### Scenario: Opening another saved session
- **WHEN** the user switches from a selected saved session to another session
- **THEN** no row from the previous session remains selected or focused and its details are closed

#### Scenario: Context menu on a selected group
- **WHEN** the user opens a row context menu within a multiple selection
- **THEN** applicable bulk actions retain that selection; header context menus continue to target columns

### Requirement: Bounded capture memory
With a writable cache, capture SHALL move settled entries older than the newest 5000 to disk and spool WebSocket payloads above the body-cache threshold. Active entries and entries awaiting a write or retry MAY remain in memory. If the session cache is unavailable, capture SHALL retain entries in memory.

#### Scenario: Long capture
- **WHEN** all 200000 entries have settled and the pending writes have succeeded
- **THEN** entries older than the newest 5000 hold no headers, bodies, WebSocket messages, or process details in memory

#### Scenario: Status total
- **WHEN** older entries have moved to disk
- **THEN** the status bar total still counts every entry in the session

#### Scenario: Long-running exchange
- **WHEN** a WebSocket connection or streaming response opened early stays open while thousands of newer entries arrive
- **THEN** it stays in memory and keeps receiving updates until it finishes

#### Scenario: Exchanges finish after traffic stops
- **WHEN** exchanges older than the newest 5000 entries finish and no new entries arrive
- **THEN** their data moves to disk automatically, including when only one such entry remains, and their details remain readable

#### Scenario: Acting on an older entry
- **WHEN** the table holds its window while reading and the user opens, copies as cURL, resends, edits, exports, or deletes an entry that is no longer among the newest 5000
- **THEN** the action behaves as it does for the newest entries, with the same headers, bodies, and messages

#### Scenario: Exporting the whole capture
- **WHEN** the user exports all captured entries of a session that has entries on disk
- **THEN** every entry of the session is written in ID order, as for a session held entirely in memory

#### Scenario: Large WebSocket messages
- **WHEN** an open WebSocket connection receives 1000 messages of 8 MiB each with a writable cache and the default threshold
- **THEN** the payloads are stored on disk, and opening or saving a message retrieves its original bytes even after the entry moves to a spill segment

### Requirement: Periodic capture saving
The current capture SHALL be saved to its history periodically and at shutdown. A save SHALL NOT read whole bodies still being received into memory. When a save takes long, the next periodic save SHALL wait at least five times that save's duration, and never less than 60 seconds.

#### Scenario: Large download in progress
- **WHEN** a periodic save runs while a 2 GiB response is still being received
- **THEN** the received part is saved without being held in memory, and the response keeps streaming to the client

#### Scenario: Slow save
- **WHEN** a periodic save of a large session takes 30 seconds
- **THEN** the next periodic save starts no sooner than 150 seconds later

#### Scenario: Session with entries on disk
- **WHEN** a session whose older entries are on disk is saved
- **THEN** the saved history contains every entry of the session in ID order

### Requirement: Capture storage release
On-disk data of a capture session SHALL be removed once it is no longer needed: when entries are deleted, when the capture is cleared, when capture restarts after Save or Discard, after a successful save at shutdown, and at startup for sessions left by earlier runs. Saved histories and process icons SHALL NOT be affected.

#### Scenario: Restarting capture
- **WHEN** the user chooses Save and Restart and the save succeeds
- **THEN** the previous session's cached bodies and on-disk entries are removed and its saved history remains

#### Scenario: Previous run ended abnormally
- **WHEN** FlowLens starts after a crash left an earlier session's cached bodies on disk
- **THEN** that data is removed while saved histories and cached process icons remain

#### Scenario: Deleting entries while bodies arrive
- **WHEN** the user deletes entries whose request or response bodies start arriving at the same moment
- **THEN** no body data of the deleted entries remains in memory or on disk

#### Scenario: Failed save at shutdown
- **WHEN** the final save at shutdown fails
- **THEN** the session's cached data is kept on disk until the next startup

### Requirement: Capture save allocation
A save of the current capture SHALL copy entries already on disk without allocating a buffer for each entry or memory proportional to their encoded size, and SHALL write finished bodies held in memory without copying them. This applies to periodic, shutdown, restart, and cache-cleanup saves. The saved history SHALL keep its existing contents, ID order, and HBIN v3 format.

#### Scenario: Session with many entries on disk
- **WHEN** a periodic save runs for a session whose older entries are on disk
- **THEN** each additional on-disk entry adds less than 1 KiB to the memory the save allocates
- **AND** the saved history contains every entry in ID order with the same headers, bodies, WebSocket messages, and metrics as the session

#### Scenario: Finished bodies held in memory
- **WHEN** the body cache threshold is raised so that 5000 finished 64 KiB response bodies are held in memory and the capture is saved
- **THEN** the save does not allocate copies of those bodies
- **AND** the saved bodies are byte for byte the captured ones, with empty and unavailable bodies kept distinct

#### Scenario: Save fails partway
- **WHEN** writing a save fails after some entries were copied
- **THEN** the previously saved history is kept as before
- **AND** the next save writes a complete history containing no data left over from the failed attempt

### Requirement: Spill write allocation
Moving a finished entry to disk SHALL NOT allocate a new write buffer for that entry or a copy of its finished in-memory bodies. An entry on disk SHALL read back with the same contents it had in memory.

#### Scenario: Sustained traffic beyond the window
- **WHEN** thousands of finished entries move to disk while new traffic keeps arriving
- **THEN** the memory allocated for each moved entry does not include a write buffer or a copy of its bodies, and does not grow with its body size
- **AND** details, actions, and exports of each moved entry match the entry before it moved

#### Scenario: Writing an entry to disk fails
- **WHEN** writing an entry to disk fails
- **THEN** the entry stays in memory and readable, no partial copy of it can be read from disk
- **AND** the next entry written to disk contains no data left over from the failed write

### Requirement: Stable captured body reads
A read of a body still being received SHALL return a stable snapshot of the bytes received so far. A read of a finished body SHALL return its complete bytes, even when its entry is deleted, cleared, or moved to disk during the read.

#### Scenario: Body still arriving
- **WHEN** a save, detail view, or export reads a body below the threshold while more bytes are still arriving
- **THEN** it returns the bytes received when the read started, and bytes that arrive later do not change them

#### Scenario: Entry removed during a read
- **WHEN** a finished body held in memory is being read and its entry is deleted, cleared, or moved to disk meanwhile
- **THEN** the read returns the complete body
- **AND** the body's memory is released once no read uses it

### Requirement: Complete cached data removal
When an entry moves to disk, is deleted, or is cleared, every cached body and WebSocket message file created for it SHALL be removed, whether complete, partially written, or kept after a write failure. Removing an entry SHALL NOT affect other entries' cached files.

#### Scenario: Moving an entry with cached files
- **WHEN** an entry whose response body and WebSocket messages were cached on disk moves to disk
- **THEN** none of its cached body or message files remain, and its details still show those bodies and messages

#### Scenario: Deleting an entry with a body still arriving
- **WHEN** an entry is deleted while its body is partially written to the cache
- **THEN** no partial body file of that entry remains

#### Scenario: Entry without cached files
- **WHEN** an entry whose bodies stayed in memory moves to disk or is deleted
- **THEN** removal completes without error, and cached files of other entries remain

#### Scenario: Retrying a failed cached-file removal
- **WHEN** removing a temporary or finalized cache file fails, including because a reader or WebSocket append handle is still open on Windows
- **THEN** the cache retains enough tracking to retry removal without reporting the deleted body as finalized
- **AND** after the blocking condition ends, a subsequent cleanup attempt removes the remaining file without affecting other cached kinds or entries

### Requirement: Capture never stalls forwarding
Decoding a captured body for display SHALL NOT delay or block forwarding the original bytes between client and server, whatever the body contains.

#### Scenario: Bytes after the compressed stream
- **WHEN** a `deflate` response carries bytes after the end of its compressed stream
- **THEN** the client receives the complete response, the entry completes, and no background work remains for it

#### Scenario: Corrupt compressed body
- **WHEN** a `gzip` response has an invalid checksum
- **THEN** the client receives the original bytes and the entry completes with the bytes that could be decoded

### Requirement: Pause recording independently of forwarding
Pausing recording SHALL stop admission of new captured exchanges without stopping or reconfiguring the proxy, changing system proxy settings, or interrupting client forwarding. Existing records SHALL remain readable, savable, and exportable. Resuming SHALL admit new exchanges in the same capture session without recovering traffic skipped during the pause.

#### Scenario: HTTP and HTTPS during a pause
- **WHEN** new HTTP or HTTPS requests use the paused proxy, including requests on an existing keep-alive connection
- **THEN** requests and responses are forwarded using the existing TLS, upstream, rewrite, breakpoint, and live-option settings without creating traffic records, captured bodies, capture metrics, or record attribution

#### Scenario: New WebSocket or TCP connection during a pause
- **WHEN** a new WebSocket or raw TCP tunnel is admitted while paused
- **THEN** traffic continues to forward without a capture record, and resuming does not start recording that already-admitted connection

#### Scenario: Exchanges admitted before pausing
- **WHEN** recording is paused with already-captured HTTP requests, SSE responses, or WebSocket connections in progress
- **THEN** those exchanges continue forwarding and recording through completion with their original metrics and body semantics

#### Scenario: Concurrent pause and admission
- **WHEN** pause or resume overlaps admission of a new exchange
- **THEN** that exchange receives exactly one admission decision and cannot appear later as a partial or resurrected record

### Requirement: Recording pause lifecycle
Recording pause SHALL be transient. Explicitly starting a stopped proxy SHALL enable recording. A configuration-driven listener restart SHALL preserve its previous recording state before accepting traffic. Clearing or restarting the capture session SHALL preserve the recording state. Pause and resume SHALL be unavailable when the proxy is stopped, and failed operations SHALL report the authoritative state.

#### Scenario: Internal restart while paused
- **WHEN** a configuration change restarts a paused proxy
- **THEN** its new listener starts paused with no interval in which new exchanges are recorded

#### Scenario: New capture while paused
- **WHEN** the user clears traffic or restarts the capture session while paused
- **THEN** the normal cleanup and late-callback protections apply and recording remains paused

#### Scenario: Explicit stop and start
- **WHEN** the user stops a paused proxy and explicitly starts it again
- **THEN** recording is enabled

#### Scenario: Application restart
- **WHEN** FlowLens starts again after a previous run was paused
- **THEN** the pause is not restored from settings or history

### Requirement: Paused breakpoint traffic state
Live captured exchanges paused at a breakpoint SHALL display a paused status in the traffic table, clear that state when resumed or terminated, remain isolated by capture generation, and offer a row action to focus the corresponding item in the Breakpoints Executor window.

#### Scenario: Live row shows and clears paused state
- **WHEN** a recorded exchange pauses at a request or response breakpoint and is later executed
- **THEN** the traffic table row shows a Paused indicator while waiting, clears it upon resume, and keeps its hold until final transfer completion or failure

#### Scenario: Focusing a paused row opens the executor
- **WHEN** the user activates the jump-to-breakpoint action on a paused traffic row
- **THEN** the Breakpoints Executor window is shown, focused, and selects that exchange's waiting item

#### Scenario: Capture clear or restart isolates entry IDs
- **WHEN** the user clears traffic or restarts capture while an exchange from the previous generation is paused
- **THEN** the paused exchange remains actionable in the Breakpoints Executor without mutating or matching any reused traffic ID in the new capture generation

### Requirement: Quick rewrite and breakpoint toggles
The capture toolbar SHALL provide quick icon buttons for Rewrite Rules and Breakpoints in the quick-settings bar. Both controls SHALL reflect saved rule state immediately after the main window opens without requiring the user to visit their sidebar sections first. Primary activation SHALL toggle each feature's master switch, and disabling Breakpoints while exchanges are waiting SHALL atomically disable breakpoints and execute all waiting exchanges.

#### Scenario: Toggling rewrite rules master switch
- **WHEN** the user activates the Rewrite Rules toolbar button while saved rules are ready
- **THEN** the rewrite master switch toggles and persists immediately, and the button state and tooltip update to match

#### Scenario: Disabling breakpoints with waiting exchanges
- **WHEN** breakpoints are enabled, one or more exchanges are paused in the breakpoint queue, and the user activates the Breakpoints toolbar button
- **THEN** breakpoints are atomically disabled and every waiting exchange is executed unchanged, rather than remaining paused in the queue

#### Scenario: Disabling breakpoints without waiting exchanges
- **WHEN** breakpoints are enabled, no exchanges are paused, and the user activates the Breakpoints toolbar button
- **THEN** the breakpoint master switch turns off and persists immediately

#### Scenario: Visual state and enabled counts
- **WHEN** the user views or hovers the Rewrite Rules or Breakpoints toolbar button in either theme and interface language
- **THEN** the control distinguishes master-off from master-on, and its concise tooltip reports the master state and the enabled-versus-total saved rule count (including when the master switch is on with zero enabled rules)

#### Scenario: Rules unavailable or mutation pending
- **WHEN** rules have not finished loading, failed to load, or a rule mutation is already in progress
- **THEN** activating the toolbar button does not issue a conflicting write, and any persistence failure reports an error while keeping the authoritative saved state

### Requirement: Quick rule selection menus
Right-clicking or pressing the context-menu key (`Menu` or `Shift+F10`) on the Rewrite Rules or Breakpoints toolbar button SHALL open a bounded scrollable menu containing the master switch, every saved rule in execution order as a stay-open checkbox item, and a navigation action to open the corresponding sidebar section.

#### Scenario: Toggling multiple saved rules without closing the menu
- **WHEN** the user opens the Rewrite Rules or Breakpoints toolbar menu and toggles two saved rule checkboxes in sequence
- **THEN** each change persists immediately, the menu remains open between toggles, and the toolbar and sidebar views reflect the updated states

#### Scenario: Toggling rules while the master switch is off
- **WHEN** the master switch is off and the user opens the toolbar context menu
- **THEN** the master toggle item appears unchecked, the menu still allows checking or unchecking available saved rules, and the master switch stays off until the user enables it

#### Scenario: Unavailable rules and unsaved drafts
- **WHEN** the ruleset contains a saved rule with an unavailable reason and an unsaved new draft
- **THEN** the unavailable saved rule appears in the menu in order as disabled, and the unsaved draft is omitted from the menu

#### Scenario: Empty ruleset still opens menu
- **WHEN** no saved rules exist and the user opens the Rewrite Rules or Breakpoints toolbar context menu
- **THEN** the menu opens with a disabled empty-state message and the navigation action to open the corresponding sidebar section

#### Scenario: Breakpoints menu while exchanges are waiting
- **WHEN** one or more exchanges are waiting in the breakpoint queue and the user opens the Breakpoints toolbar context menu
- **THEN** disabling breakpoints from the menu atomically disables breakpoints and executes all waiting exchanges

#### Scenario: Navigating to the management section
- **WHEN** the user selects the navigation item at the bottom of the Rewrite Rules or Breakpoints toolbar menu
- **THEN** the menu closes and FlowLens switches to the corresponding Rewrite Rules or Breakpoints sidebar section

#### Scenario: Staying open during rule persistence
- **WHEN** the user toggles a rule checkbox inside the toolbar context menu while the write completes asynchronously
- **THEN** the menu remains open without dimming items or moving focus, ignores conflicting clicks while busy, and updates the checkbox to the authoritative persisted state on completion or failure

### Requirement: Network Conditions toolbar entry
The capture toolbar SHALL place a Network Conditions gauge immediately after Breakpoints. Primary activation SHALL open or focus its dedicated window and preserve the current tab, sidebar, selection and recording state. A pointer or keyboard context menu SHALL offer Off, 3G, Slow 4G, 4G, By Rules and access to full configuration.

#### Scenario: Open from the toolbar
- **WHEN** the user clicks or keyboard-activates the gauge while simulation is on or off
- **THEN** the configuration window opens or comes forward without toggling simulation or switching pages, and no new primary sidebar section is needed

#### Scenario: Select a quick profile
- **WHEN** the user opens the menu by right-click, Menu or Shift+F10 and chooses a global preset
- **THEN** one successful action selects that preset, switches to Global and enables simulation without changing saved rules
- **AND** By Rules selects and enables the saved rule configuration, and Off disables simulation while retaining the saved configuration

#### Scenario: No available rules
- **WHEN** no saved rule is both enabled and available
- **THEN** the menu indicates that By Rules has no active rules and provides access to the configuration window without falling back to Global

#### Scenario: Action cannot commit
- **WHEN** configuration is loading, unavailable or being saved
- **THEN** quick changes cannot issue conflicting writes and the user can see the reason
- **AND** a failed action reports the error and keeps the previous authoritative selection in every open window

### Requirement: Visible simulation state
The toolbar SHALL reflect the applied configuration even before the configuration window has been opened. While enabled it SHALL highlight the gauge and show a compact warning label beside the proxy status identifying the global profile or the number of enabled available rules. The status SHALL distinguish an enabled configuration on a stopped proxy from an active proxy.

#### Scenario: Pause recording or switch tabs
- **WHEN** simulation is active and the user pauses recording or views a history or editor tab
- **THEN** the toolbar still indicates the applied proxy policy without implying it affects saved records or direct sends
- **AND** disabling simulation clears the warning and active styling without changing proxy or recording state

#### Scenario: Accessible state at narrow widths
- **WHEN** the user hovers or focuses the control in either language or theme
- **THEN** the accessible name and tooltip identify the feature and state, including global rates, latency and jitter or the enabled rule count
- **AND** the compact status and proxy controls remain usable without relying on color alone or obscuring recording actions

### Requirement: Independent transport and simulation observations
A recorded shaped exchange SHALL retain its observed upstream request start, write end, first response byte and body end separately from its downstream send and actual simulation waits. Timestamps SHALL use Unix microseconds and unknown values SHALL remain `-1`. Simulation SHALL preserve the existing primary timing and size attribution for the table, timelines, histories and exports.

#### Scenario: Ordinary limited response
- **WHEN** the upstream body ends before the final downstream send
- **THEN** primary response metrics retain upstream observations, downstream completion stays unknown until its own event, and the live record stays available for that event
- **AND** forwarding waits cannot overwrite connection measurements or manufacture completion, sizes or peer acknowledgements

#### Scenario: Rewritten or paused response
- **WHEN** a shaped response is modified by Rewrite or actually paused at a response breakpoint, even if released unedited
- **THEN** primary response metrics use the existing downstream send result, the raw upstream observations remain available separately and pre-reading cannot complete the primary response
- **AND** a request pause retains upstream request metrics, while a response rule with no edit or actual pause preserves ordinary attribution

#### Scenario: Retry or early response
- **WHEN** the transport retries a limited upload or receives response bytes before upload completion
- **THEN** the first request start is preserved, superseded attempt end times, response observations and body counts cannot leak into the final attempt, and overlapping phases retain their observed order
- **AND** no synthetic wait is subtracted from the upstream timestamps or added to a derived total

#### Scenario: Partial transfer or stale observation
- **WHEN** an ordinary response fails, a released stream is canceled or a downstream send ends before delivery completes
- **THEN** upstream and downstream outcomes retain their respective evidence, with existing distinctions between cancellation, timeout, abort and truncation
- **AND** late updates after deletion, clear or capture restart cannot restore a discarded entry or attach to a reused ID

#### Scenario: Save or export
- **WHEN** a shaped exchange is spilled, saved, reopened or exported
- **THEN** the existing primary metrics, body availability, field ordering and redaction behavior remain intact
- **AND** no additional simulation detail or rule identity enters spill records, HBIN, HAR or other exports, and exchanges with simulation off retain their prior behavior

### Requirement: Capture resources under cancellation and storage faults
A failed or canceled upload SHALL release its capture producer and decoder even if forwarding never reads the body. A source read failure during encoding SHALL delay only the affected entry. A destination write failure SHALL pause the writer and preserve unwritten entries.

#### Scenario: Cancellation before upload
- **WHEN** proxy shutdown cancels a queued compressed upload
- **THEN** its decoder exits and the upload no longer prevents the entry from settling

#### Scenario: Missing message cache
- **WHEN** the spill writer cannot read a cached WebSocket payload during encoding
- **THEN** it logs the failure, continues with readable entries, and retries the failed entry after five seconds
- **AND** recovery preserves ID order

#### Scenario: Unavailable destination
- **WHEN** the spill store cannot write another record
- **THEN** the writer logs the failure and retries with exponential backoff from 1 to 30 seconds
- **AND** shutdown interrupts the wait

### Requirement: Native gRPC identification
FlowLens SHALL identify an HTTP/2 POST as native gRPC from the parsed request media type `application/grpc` or `application/grpc+<subtype>`. Each RPC SHALL retain its HTTP(S) entry identity, transport protocol, ordered fields, flags, metrics and byte exports. The captured request endpoint and path SHALL determine a single schema decision shared by both directions.

#### Scenario: Request arrives before any response
- **WHEN** the proxy receives a qualifying request with media type parameters while recording
- **THEN** a single entry is visible under gRPC and its applicable existing protocol filters without waiting for the response, a message or a schema
- **AND** other streams on the same connection have independent entries

#### Scenario: Distinguish other protocols and codecs
- **WHEN** a request carries gRPC-Web, gRPC-Web-Text, ordinary Protobuf or an unrelated media type
- **THEN** it does not enter the native gRPC filter
- **AND** a native custom subtype such as `application/grpc+json` is classified as gRPC with its codec shown and is never interpreted as binary Protobuf

### Requirement: Directional message observation
Each admitted gRPC exchange SHALL track each body independently across arbitrary read boundaries. Each completed message SHALL have a one-based position within its direction. FlowLens SHALL NOT record message timestamps or a combined observation sequence. These observations SHALL remain independent of the visible inspector, decoding, forwarding and transport metrics.

#### Scenario: Split header and adjacent messages
- **WHEN** the first five-byte prefix spans several reads and the last read completes the first payload and contains another complete zero-length message
- **THEN** two messages appear once with correct offsets and lengths and the second is distinct from an absent body

#### Scenario: Concurrent observations
- **WHEN** a response finishes between two request messages while their complete bodies are still arriving
- **THEN** the requests occupy positions one and two, and the response occupies position one on its own side
- **AND** a message shared across reads is counted only when its last byte has been observed

#### Scenario: Recording paused or restarted
- **WHEN** recording pauses with a call in progress
- **THEN** the admitted call continues recording and a new call creates no entry or message pages while forwarding continues
- **AND** deletion, clearing or restarting cannot let a late observation update a replacement entry with the same ID

#### Scenario: Capture cannot build the index
- **WHEN** a malformed frame, an exhausted indexing queue or a local index write failure prevents complete observation
- **THEN** forwarding and the existing body capture continue independently and the inspector can rebuild pages from the captured bytes or disclose unavailable data

### Requirement: RPC result alongside HTTP status
FlowLens SHALL distinguish an open RPC, a final gRPC code, an absent or invalid final status, and a transport failure or cancellation. It SHALL read final status from trailers or an initial trailers-only response. The original HTTP status, raw fields, message bytes and transport metrics SHALL remain independently accessible.

#### Scenario: Immediate denial
- **WHEN** HTTP 200 carries `grpc-status: 7` and a message in its only header block
- **THEN** the result shows PERMISSION_DENIED with the available explanation and zero messages without a success indication

#### Scenario: Stream ends after useful data
- **WHEN** two complete replies precede a final `grpc-status: 13`
- **THEN** both replies remain readable and the final result shows INTERNAL with HTTP 200 still available if observed

#### Scenario: No trustworthy final status
- **WHEN** the transport ends without an available, unambiguous final status
- **THEN** the captured RPC status stays unknown with any transport error or cancellation still visible, even for HTTP 200

### Requirement: Row actions retain their source and scope
A pending row action SHALL stay bound to the original live capture or saved session and the intended row identities. Before starting the action, FlowLens SHALL reject an obsolete source or target. An empty or invalidated selection SHALL NOT become a whole-source action. Explicit whole-source exports SHALL remain available through their own controls.

#### Scenario: Same IDs in a different source
- **WHEN** a row menu is opened on one history and a different history containing the same numeric IDs replaces it
- **THEN** an old menu action cannot inspect, resend, edit, delete or export records from the replacement history
- **AND** the new history starts with no inherited row selection, active row or open detail

#### Scenario: Last selected row leaves the result
- **WHEN** filtering, eviction, deletion or reset removes the last selected row before a selected-row export is invoked
- **THEN** the displayed selected count becomes zero and the previous selected-row action cannot start a writer or prompt for a destination
- **AND** an explicit whole-source export retains its usual scope

#### Scenario: Selection shrinks
- **WHEN** one selected row leaves a multi-selection while its menu is open
- **THEN** the selection count, active record, inspection and available actions reflect only surviving rows
- **AND** a stale action for the earlier group is dismissed or disabled until a valid target is presented

#### Scenario: Patch under the same identity
- **WHEN** a selected exchange receives a newer revision that changes action availability without changing its position
- **THEN** the row and its actions use the latest applicable state, including whether a body is still unavailable
- **AND** its selection and reading position survive and a closed detail remains closed

#### Scenario: Source changes after export starts
- **WHEN** a live selected-row export is awaiting a destination and the capture is cleared or restarted
- **THEN** the export cannot resolve the original IDs against the replacement capture
- **AND** cancellation or rejection leaves any existing destination intact

### Requirement: Open a traffic row in a new window
The row menu in live capture and history SHALL offer View in new window immediately after View. Only a single valid record can open a window. The action SHALL leave the main inspector's visibility and ordinary View, Enter and double-click behavior intact.

#### Scenario: Open a row with the keyboard or pointer
- **WHEN** the user opens the context menu on a single row and chooses View in new window
- **THEN** the window shows that record and the user can continue navigating the main table

#### Scenario: Ambiguous or obsolete target
- **WHEN** multiple rows are selected or the source or target becomes obsolete
- **THEN** the action is disabled or dismissed and cannot open a replacement record
