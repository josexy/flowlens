## MODIFIED Requirements

### Requirement: Form view limits
Parsing a large form body SHALL NOT block the interface. While parsing, the view SHALL show the loading indicator subject to the shared detail loading delay and retention rules. A Form or Multipart view SHALL list at most 10,000 rows and note when more were omitted. Text values longer than 8 KiB SHALL be shown and opened shortened with an ellipsis, with a notice that long values are shortened. Save SHALL still write the complete body.

#### Scenario: Large upload
- **WHEN** a 300 MB multipart request with one file part is opened in Multipart
- **THEN** the interface stays responsive while it is parsed, and then the part is listed, and its detail shows its size

#### Scenario: Many fields
- **WHEN** a URL-encoded body has 12,000 fields
- **THEN** the first 10,000 are listed and a notice states that the rest are not shown

#### Scenario: Long text value
- **WHEN** a form field's value is 1 MB of text
- **THEN** its cell and read-only editor show a shortened value ending in an ellipsis, and a notice states that long values are shortened

### Requirement: Form view lifetime
Parsed fields and parts SHALL belong to the body they were parsed from. Replacing the body, changing the selection, or closing the details SHALL cancel parsing in progress, discard its result, close an open part detail, and release the parsed data and part payloads. Already displayed form rows MAY remain disabled until the shared transition ends.

#### Scenario: Selecting another entry while parsing
- **WHEN** the user selects another entry while a large multipart body is being parsed
- **THEN** the earlier parse result is never shown for the new entry

#### Scenario: Selection changes with a part detail open
- **WHEN** a part detail is open and the selected entry changes
- **THEN** the part detail closes and its image, text, or bytes are released

### Requirement: Inspection cache release
Inspection SHALL release obsolete payloads and viewer caches on replacement, removal or close. Live capture MAY keep one disabled view during keyboard navigation until inspection resumes or the table unmounts. Both tables MAY keep one disabled view during a bounded loading transition. Clearing or restarting capture SHALL also release hidden derived lists. Late results SHALL NOT restore discarded caches. Reopening details SHALL load the selected record normally and preserve viewing preferences.

#### Scenario: Clearing after inspecting a large response
- **WHEN** the user clears or restarts a capture after inspecting a large response
- **THEN** its body, Raw, formatted, Hex, image, SSE, and WebSocket viewer data and derived lists are released without requiring another frame of that view

#### Scenario: Closing or changing details
- **WHEN** the user closes details, selects another entry, or deletes the selected entry in capture or history
- **THEN** caches of the previous detail are released, except during keyboard navigation or the bounded loading transition. Closing keeps row selection, and reopening shows the selected record
- **AND** closing, deselecting, deleting the selected entry, or replacing the history releases any retained transition immediately, without requiring another frame

#### Scenario: Obsolete background result
- **WHEN** an image or SSE parsing result arrives after its detail was discarded
- **THEN** it cannot restore the discarded viewer data

#### Scenario: Replacing a body or closing a message dialog
- **WHEN** a body is replaced or an SSE or WebSocket message dialog closes
- **THEN** obsolete derived body or dialog payload caches are released while the current body and message list remain available

#### Scenario: Hidden transition expires
- **WHEN** a history transition remains pending for 180 ms while its panel is not rendering
- **THEN** its retained record and viewer caches are released on the main thread without waiting for another panel frame

### Requirement: Stable detail loading transitions
Both tables SHALL retain at most one previous view for up to 180 ms, from the first row change in history or start of live loading after any keyboard delay. Tabs and content SHALL be disabled without dimming, with close available. Ready panes SHALL replace it immediately. Slow loads SHALL release it and show progress in stable panes. Retained data SHALL stay separate from the selection and its actions. Summaries SHALL NOT serve as complete details.

#### Scenario: Fast history selection
- **WHEN** a history detail and any body needed by its active panes finish loading before 180 ms
- **THEN** the old view is replaced in one step without an intermediate blank pane, changed tab counts, missing response chips, or spinner

#### Scenario: Slow history selection
- **WHEN** the selected detail remains pending after 180 ms
- **THEN** the previous view is released, loading indicators appear inside stable panes, pending metadata tabs are noninteractive, and close still works

#### Scenario: Waiting for a body
- **WHEN** Raw, Body, or WebSocket requires an unfinished payload read
- **THEN** the previous view may remain only until the transition deadline; afterwards available new metadata remains visible with loading feedback and incomplete Raw copying disabled
- **AND** Overview and Headers do not request or wait for bodies

#### Scenario: Changing or closing a pending selection
- **WHEN** the user selects another record or closes details before the loading deadline
- **THEN** obsolete reads and deadlines cannot publish stale data or indicators
- **AND** further row changes do not extend the retained view's deadline, and closing immediately releases records and body caches

#### Scenario: Retained content actions
- **WHEN** a previous view is retained during a row change
- **THEN** its tabs, selection/copy, save, dialogs, and other content actions are disabled for pointer and keyboard input, while close remains usable

#### Scenario: Failed replacement
- **WHEN** replacement metadata or its required body fails to load
- **THEN** the retained view is released and existing error handling applies; a body failure leaves the new complete metadata available

#### Scenario: First selection
- **WHEN** details open without a previous displayed record
- **THEN** the existing stable pending layout is shown, its spinner waits 180 ms, and ready content is displayed immediately

#### Scenario: Live payload replacement
- **WHEN** a user moves to another live record while Raw, Body or WebSocket is visible
- **THEN** the previous subscription stops immediately and a fast replacement shows the complete new pane without an intermediate header-only document, blank body or empty message list
- **AND** a slow replacement releases the old view by the original loading deadline, even after further row changes

#### Scenario: Waiting for the visible representation
- **WHEN** a new body requires asynchronous image decoding, form parsing or initial SSE parsing in a visible pane
- **THEN** the loading transition includes that work, showing the result or error directly if ready within the deadline
- **AND** a slow operation has continuous loading feedback until ready, with no intermediate empty SSE table

## ADDED Requirements

### Requirement: Stable viewer geometry
The shared Hex viewer SHALL use the actual available dimensions on the first painted frame and after resizing. Code views SHALL reserve gutter space for at least six digits. Read-only Raw text SHALL preserve its text origin across both plain text thresholds.

#### Scenario: Opening Hex
- **WHEN** Hex opens in a traffic detail, request editor, message or attachment dialog
- **THEN** the visible rows and columns fit the current area immediately and unchanged dimensions produce the same layout on the next frame

#### Scenario: Appending events
- **WHEN** Raw text grows from 999 to 1,000 lines or crosses the large text threshold
- **THEN** unchanged visible text stays at the same horizontal position

### Requirement: HTTP workspace preview reuse
HTTP request tabs SHALL reuse completed previews across workspace tab switches. A workspace SHALL keep at most two inactive previews, each a raster with a longest side of at most 2,048 pixels or an SVG with at most 256 KiB of source. Replacing a response or closing a tab SHALL discard its preview.

#### Scenario: Returning to an image
- **WHEN** the user switches between two HTTP tabs with previously displayed images that fit the budget
- **THEN** returning displays the current image immediately without another decoding job

#### Scenario: Invalidation
- **WHEN** an inactive tab receives a new response or closes
- **THEN** the old preview is released without waiting for another frame of that tab
