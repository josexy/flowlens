# traffic-inspection Specification

## Purpose
Defines how a selected traffic entry is inspected, including its metadata, ordered headers, cookies, bodies, hex data, SSE, gRPC and WebSocket messages, certificates, timing, and process details.

## Requirements

### Requirement: Detail layout
The detail panel SHALL support horizontal and vertical layouts with an adjustable split, both persisted.

#### Scenario: Restoring the layout
- **WHEN** the user switches to vertical layout, adjusts the split, and restarts FlowLens
- **THEN** the panel opens with the saved layout and split

### Requirement: Faithful header display
Headers and trailers SHALL be shown in wire order, retaining duplicates, casing, and empty values.

#### Scenario: Duplicate headers
- **WHEN** a response has two `Set-Cookie` headers with different casing
- **THEN** both are shown in their original order and casing

#### Scenario: Wire order unavailable
- **WHEN** raw header order was not recorded for an entry
- **THEN** the available fields are shown in their stored order without a wire-order warning
- **AND** the underlying order-unavailable metadata is retained

#### Scenario: Truncated headers
- **WHEN** a header block was truncated during capture
- **THEN** the panel shows the available header fields without a header-truncation warning
- **AND** the underlying truncation metadata is retained for metrics, persistence, and export

### Requirement: Body viewing modes
The body viewer SHALL classify bodies as JSON, XML, HTML, JavaScript, CSS, text, image, SVG, or binary and offer applicable Formatted, Form, Multipart, Image, Raw, SSE, gRPC, and Hex views. It SHALL offer Form for URL-encoded forms and Multipart for multipart form-data. Raw, Formatted, and Form SHALL require bodies available as text. If the active mode becomes unavailable, the viewer SHALL select an applicable mode, preferring Image for images and Hex for ordinary binary bodies.

#### Scenario: JSON body
- **WHEN** the user selects Formatted for a JSON response within the formatting and highlighting limits
- **THEN** the Formatted view shows indented JSON with syntax highlighting

#### Scenario: Image body
- **WHEN** an image response in PNG, JPEG, GIF, WebP, or BMP format, or an SVG, is viewed
- **THEN** the Image view shows the picture
- **AND** binary image bodies offer Image and Hex without Raw or Formatted, while textual SVG retains Raw and applicable Formatted access

#### Scenario: Undecodable image
- **WHEN** an image body cannot be decoded
- **THEN** a message is shown and Hex remains available; Raw remains available only when the body is available as text

#### Scenario: HTML body
- **WHEN** the user views an HTML response
- **THEN** the viewer displays the source without executing it or rendering a page, with highlighting in Formatted within the text limits

#### Scenario: Ordinary binary body
- **WHEN** a binary body without an image, form, SSE, or gRPC view is opened
- **THEN** only Hex is offered and selected, with saving still available for nonempty content

#### Scenario: URL-encoded form body
- **WHEN** a request or response body of type `application/x-www-form-urlencoded; charset=utf-8` that is available as text is viewed
- **THEN** Form, Raw, and Hex are offered in that order and Form is selected

#### Scenario: URL-encoded body not available as text
- **WHEN** a body declares `application/x-www-form-urlencoded` but is not available as text, such as one with an unsupported content encoding
- **THEN** Form is not offered and only Hex is offered

#### Scenario: Multipart form body
- **WHEN** a request or response body of type `multipart/form-data` is viewed
- **THEN** Multipart and Hex are offered, with Raw also offered when the body is available as text, and Multipart is selected

#### Scenario: Keeping a chosen view across form entries
- **WHEN** the user selects Raw for a URL-encoded body and then selects another entry with a URL-encoded body
- **THEN** Raw stays selected

#### Scenario: Switching from text to binary
- **WHEN** Raw or Formatted is selected and the viewer receives a binary body
- **THEN** the unavailable text modes disappear and the viewer selects an applicable mode without rendering a binary placeholder in a text editor

#### Scenario: Returning to text
- **WHEN** a binary body is replaced by text, including a live SSE snapshot becoming text
- **THEN** Raw becomes available again, applicable Formatted access returns, and a still-applicable selected mode is retained unless a newly available Form, Multipart, Image, or SSE view takes priority

#### Scenario: Text availability differs from the declared type
- **WHEN** a body is marked unavailable as text despite declaring a text or structured-text content type
- **THEN** Raw and Formatted are hidden; a body available as text retains Raw even if its declared type normally describes binary content

#### Scenario: Native gRPC body
- **WHEN** an applicable request or response body contains native gRPC framing
- **THEN** the body toolbar shows gRPC immediately before Hex, with gRPC selected initially
- **AND** each pane can independently switch to Hex to inspect and save all bytes for that direction
- **AND** the outer framed bytes stay binary even if they happen to be valid UTF-8

### Requirement: Complete text viewing
Text bodies and Raw HTTP views SHALL show all available content without pagination, with search, selection, copy, and save covering the full text and word wrap toggleable.

#### Scenario: Searching a long body
- **WHEN** the user searches a body larger than the visible area
- **THEN** matches throughout the full content are found

#### Scenario: Very large text
- **WHEN** a document has at least 512K characters or a line of at least 128K characters
- **THEN** it is shown as plain text without syntax highlighting or bracket matching

### Requirement: Missing and empty bodies are distinct
The viewer SHALL distinguish an empty body from a body that is unavailable, including retained snapshots from aborted breakpoints.

#### Scenario: Unavailable body
- **WHEN** a body's stored payload is missing
- **THEN** the viewer states that the body is unavailable and does not show it as empty

#### Scenario: Breakpoint abort with a retained body
- **WHEN** an aborted request or response breakpoint retained a complete eligible body snapshot
- **THEN** live inspection and saved history show its exact retained content in the applicable text or binary views, or an empty body for a retained zero-byte snapshot
- **AND** the exchange continues to show its abort error

#### Scenario: Breakpoint abort before body capture
- **WHEN** a request or response breakpoint is aborted without a complete eligible retained snapshot for that phase
- **THEN** both live inspection and the saved history show that body as unavailable
- **AND** any body already captured for the other phase remains available

#### Scenario: Completed empty body
- **WHEN** a message completes with an observed body size of zero and no captured payload
- **THEN** both live inspection and the saved history show an empty body rather than an unavailable body

### Requirement: Hex view
The Hex view SHALL show offset, hexadecimal, and text columns with byte-based selection, copy, and export, and keep rendering bounded for large bodies. Additional navigation and layout storage SHALL remain bounded by the visible region and limited working buffers as the body grows. Reflow SHALL preserve selection by byte offset within the same body.

#### Scenario: Selecting bytes
- **WHEN** the user selects a range in the hexadecimal column
- **THEN** the same bytes are highlighted in the text column and copy uses exactly those bytes

#### Scenario: Very large body
- **WHEN** a body of hundreds of megabytes is shown in Hex view
- **THEN** only the visible region is laid out and scrolling stays responsive

#### Scenario: Navigate to the end of a large body
- **WHEN** a user opens a 500 MiB body in Hex, scrolls to the last partial row at a width where one exists, and returns to the start
- **THEN** offsets and displayed bytes match the source at both ends without allocating a navigation entry for every row or copying the complete body for display
- **AND** the amount of row construction stays bounded by the viewport and limited overscan

#### Scenario: Reflow while selecting
- **WHEN** the user selects bytes across two or more rows and a window resize, divider movement or font change alters the number of bytes per row
- **THEN** the selected byte offsets and highlights still agree in the hexadecimal and text columns
- **AND** copying or exporting the same range produces the same result as before reflow

#### Scenario: Replace a body during an interaction
- **WHEN** a different body replaces the selected body while a Hex selection or context menu is active
- **THEN** the previous selection and menu can no longer act on either payload
- **AND** the new body starts with valid offsets and no inherited selection, even when the two bodies have the same length

### Requirement: Form body view
The Form view SHALL list a URL-encoded body's fields as name/value rows in body order, keeping duplicates, casing, and empty values. Fields SHALL be split on `&`, skipping empty items, and decoded as the Query tab decodes query parameters: `+` as a space, valid percent escapes decoded, malformed escapes kept as written, and invalid UTF-8 shown as replacement characters. An item without `=` SHALL have an empty value.

#### Scenario: Login form
- **WHEN** the request body is `user=alice&password=p%40ss+word&remember=`
- **THEN** the Form view lists `user` = `alice`, `password` = `p@ss word`, and `remember` with an empty value, in that order

#### Scenario: Duplicate fields
- **WHEN** the body is `tag=a&Tag=b&tag=c`
- **THEN** three rows are listed in that order with their original casing

#### Scenario: Malformed escape and bare name
- **WHEN** the body is `discount=100%&flag`
- **THEN** `discount` has the value `100%` and `flag` has an empty value

#### Scenario: URL-encoded response
- **WHEN** a token endpoint responds with an `application/x-www-form-urlencoded` body `access_token=abc&token_type=bearer`
- **THEN** the response Body tab opens in Form and lists both fields

#### Scenario: No fields
- **WHEN** a nonempty URL-encoded body contains only separators, such as `&&`
- **THEN** the Form view shows that there are no form fields, and Raw and Hex remain available

### Requirement: Multipart body view
The Multipart view SHALL list a multipart form-data body's parts as rows in body order, using the boundary from the body's content type. Each row's name SHALL be the part's form field name from its `Content-Disposition`, or "Unnamed" when it has none. Duplicate names and empty values SHALL be kept. Text before the first boundary and after the closing boundary SHALL be ignored, and both CRLF and LF line breaks SHALL be accepted.

#### Scenario: Text fields and a file
- **WHEN** a request body holds a `title` part with `Hello`, then an `avatar` part with file name `me.png`, type `image/png`, and 24,576 bytes
- **THEN** the Multipart view lists `title` = `Hello`, then `avatar` with a file value showing `me.png`, without its type or size

#### Scenario: Quoted boundary
- **WHEN** the content type is `multipart/form-data; boundary="a b"` and the body uses `--a b` delimiters
- **THEN** its parts are listed

#### Scenario: Part without a name
- **WHEN** a part's `Content-Disposition` has no `name` parameter
- **THEN** its row name shows "Unnamed"

### Requirement: Multipart value kinds
A part SHALL be an image part when it is nonempty and its declared type is an image type, or its type is missing or `application/octet-stream` and its file name has a known image extension. A nonempty part that is not an image part and whose bytes are not valid UTF-8 SHALL be a binary part. Every other part with a file name SHALL be a text file part, and every other part without one a text part, including empty parts.

#### Scenario: Image declared by file name
- **WHEN** a part has type `application/octet-stream` and file name `photo.JPG`
- **THEN** it is an image part

#### Scenario: Binary upload
- **WHEN** a part has file name `archive.zip`, type `application/zip`, and bytes that are not valid UTF-8
- **THEN** it is a binary part

#### Scenario: Text file upload
- **WHEN** a part has file name `notes.txt`, type `text/plain`, and valid UTF-8 bytes
- **THEN** it is a text file part

#### Scenario: Empty file input
- **WHEN** a browser sends a part with an empty file name, type `application/octet-stream`, and no bytes
- **THEN** it is a text part with an empty value

### Requirement: Multipart value display
Image, binary, and text file part values SHALL show an image or file icon and the file name, or a placeholder when it has none. These values SHALL NOT show the part's type or size, and SHALL show a pointer cursor. Clicking one SHALL open its part detail. Text part values SHALL show their text like any other field and open the read-only cell editor.

#### Scenario: Hovering an image value
- **WHEN** the pointer rests on an image part's value
- **THEN** the pointer cursor is shown

#### Scenario: Text file value
- **WHEN** the user clicks the value of the text file part `notes.txt`
- **THEN** the value shows only a file icon and `notes.txt`, the part detail opens with the file's text, and no read-only editor opens

#### Scenario: Binary part without a file name
- **WHEN** a part named `blob` has no file name and its bytes are not valid UTF-8
- **THEN** its value shows a file icon and a placeholder for the file name, without its type or size, and clicking it opens the part detail, which shows its size

#### Scenario: Text field value
- **WHEN** the user clicks the value of the text part `title`
- **THEN** a read-only editor opens over the cell with `Hello`, and no part detail opens

### Requirement: Incomplete and unreadable multipart bodies
When a multipart body cannot be read completely, the Multipart view SHALL list the parts read before the problem and state why the list is incomplete. When no part can be read, it SHALL state that the body could not be read. In both cases Hex and Save SHALL remain available, and Raw where the body is available as text.

#### Scenario: Missing closing boundary
- **WHEN** a captured multipart body ends before its closing boundary
- **THEN** the complete parts and the final partial part are listed, and a notice states that the body ends before the closing boundary and the last part is incomplete

#### Scenario: Malformed part
- **WHEN** the third part of a body has no blank line ending its headers
- **THEN** the first two parts are listed and a notice states that reading stopped at a malformed part

#### Scenario: Missing boundary parameter
- **WHEN** the content type is `multipart/form-data` without a boundary
- **THEN** the Multipart view states that the body could not be read, and Hex and Save remain available

### Requirement: Form view limits
Forms of at least 256 KiB SHALL parse in the background. During row changes the panel SHALL use the [shared loading delay](#requirement-stable-detail-loading-transitions). Form and Multipart SHALL list up to 10,000 rows and report any omissions. Text field values over 8 KiB SHALL end in an ellipsis in both the list and the read-only editor, with a truncation notice. Save SHALL write the complete body.

#### Scenario: Large upload
- **WHEN** a 300 MB multipart request with one file part is opened in Multipart
- **THEN** the interface stays responsive while it is parsed, and then the part is listed, and its detail shows its size

#### Scenario: Many fields
- **WHEN** a URL-encoded body has 12,000 fields
- **THEN** the first 10,000 are listed and a notice states that the rest are not shown

#### Scenario: Long text value
- **WHEN** a form field's value is 1 MB of text
- **THEN** its cell and read-only editor show a shortened value ending in an ellipsis, and a notice states that long values are shortened

### Requirement: Form view actions
Form SHALL offer Copy, which copies the raw body text, and Save. Multipart SHALL offer Save. Save from either view SHALL write the original body bytes.

#### Scenario: Copying a form body
- **WHEN** the user chooses Copy in the Form view of `a=1&b=%20`
- **THEN** the clipboard holds `a=1&b=%20`

#### Scenario: Saving a multipart body
- **WHEN** the user chooses Save in the Multipart view
- **THEN** the saved file is byte-identical to the captured body

### Requirement: Form view lifetime
Replacing a body, changing rows, or closing details SHALL cancel parsing, discard late results, close the part dialog, and release obsolete fields and part payloads. Previously displayed rows MAY remain disabled until the row transition ends.

#### Scenario: Selecting another entry while parsing
- **WHEN** the user selects another entry while a large multipart body is being parsed
- **THEN** the earlier parse result is never shown for the new entry

#### Scenario: Selection changes with a part detail open
- **WHEN** a part detail is open and the selected entry changes
- **THEN** the part detail closes and its image, text, or bytes are released

### Requirement: Multipart part detail
The part detail SHALL show the part's field name, file name, declared type, and size in its header. An image part SHALL offer Image and Hex views with Image selected, a text file part Text and Hex views with Text selected, and a binary part Hex.

#### Scenario: Binary part
- **WHEN** the user opens a binary part
- **THEN** the dialog shows its bytes in a hex view with selection, copy, and export

#### Scenario: Text file part
- **WHEN** the user opens the text file part `notes.txt`
- **THEN** the Text view is selected, and the Hex view shows the file's bytes

### Requirement: Multipart part views
A part detail's Image view SHALL behave as the body Image view, including fitting, Ctrl+wheel zoom, panning, its info bar, and its context menu, and an undecodable image SHALL show a message, with Hex available. Its Text view SHALL show the whole file as read-only text, without the inline length limit.

#### Scenario: Zooming an uploaded image
- **WHEN** the user opens a PNG part, holds Ctrl, and scrolls up over the image
- **THEN** the image zooms in one step, and right-clicking it offers zoom in, zoom out, reset, and save

#### Scenario: Corrupt image upload
- **WHEN** the user opens an image part whose bytes cannot be decoded
- **THEN** the Image view states that the image could not be decoded, and the Hex view shows its bytes

#### Scenario: Reading an uploaded text file
- **WHEN** the user opens a text file part that holds 20 KiB of text
- **THEN** the Text view shows the whole file, unshortened

### Requirement: Multipart part file names
Saving a part SHALL write exactly the part's bytes and suggest the base name of its file name, made safe for the file system. A part without a usable file name SHALL suggest `multipart-part` with an extension inferred from its type, or `.bin`. Exporting a hex selection from the part detail SHALL suggest `multipart-selection.bin`.

#### Scenario: Saving an uploaded image
- **WHEN** the user saves the part with file name `C:\fakepath\me.png` and type `image/png`
- **THEN** the save dialog suggests `me.png` and the file holds exactly the part's bytes

#### Scenario: Saving a part without a file name
- **WHEN** the user saves a binary part of type `application/octet-stream` without a file name
- **THEN** the save dialog suggests `multipart-part.bin`

### Requirement: SSE message view
Responses of type `text/event-stream` SHALL open the SSE tab by default and list complete events in order with event type, effective ID, and a short data preview.

#### Scenario: Following new messages
- **WHEN** messages arrive while the list is at the latest message
- **THEN** the list follows new messages

#### Scenario: Pausing follow
- **WHEN** the user scrolls up
- **THEN** following pauses until the user activates Jump to latest message

#### Scenario: Message detail
- **WHEN** the user opens a message
- **THEN** its full data and original event block are shown, and small valid JSON also offers a formatted view

#### Scenario: Incomplete final event
- **WHEN** the final event has no terminating blank line
- **THEN** it is not counted as a message and a notice states that it is incomplete

#### Scenario: Encoded body
- **WHEN** an SSE body cannot be parsed because it is encoded binary data
- **THEN** the view explains this and the Hex view and save remain available

### Requirement: WebSocket message view
The WebSocket tab SHALL list sent and received messages in order and open a message's full content in a detail view.

#### Scenario: Message limit reached
- **WHEN** an entry's retained message limit is reached
- **THEN** the view states that some messages were truncated

### Requirement: Overview details
The Overview SHALL show connection metadata, timing, TLS and server certificate details, and process details, and SHALL display unknown numeric values as `—`.

#### Scenario: Inspecting an exchange with timing metrics
- **WHEN** the user opens Overview for a live or saved exchange with message metrics
- **THEN** a collapsible Timeline immediately above Size shows request, waiting, response, and HTTP total durations on a shared time axis without reading a body or requiring a separate Timing section
- **AND** for a complete serial exchange the three phases meet without gaps in the total bar at any display scale, with connection setup never added separately

#### Scenario: Inspecting precise timeline measurements
- **WHEN** a user hovers over a timeline row or focuses it with the keyboard
- **THEN** its tooltip shows measured local start and end times and the duration to microsecond precision, leaving unknown values as `—`
- **AND** hovering over a colored or gray segment of a summary bar shows its phase, overlap, or interval between phases using the displayed boundaries
- **AND** hovering over a phase in either its individual row or its summary enlarges both matching segments vertically, leaving time boundaries and row positions fixed and restoring both heights on exit
- **AND** a gray gap highlights only itself, and the phase tooltip stays outside the linked rows
- **AND** the setup summary tooltip lists the durations of gaps even when too small to draw and explains gray as a gap only when a gap is visible between colored phases
- **AND** an open phase tooltip follows incoming measurements for that exchange

#### Scenario: Inspecting upstream connection setup
- **WHEN** a live or saved exchange has upstream connection measurements and no earlier recorded use of that connection
- **THEN** the timeline shows DNS, TCP, and applicable TLS durations in color on a separate connection scale without an extra scale label
- **AND** the setup bar spans complete ordered phases, distinguishing intervening time without assigning it to DNS, TCP, or TLS
- **AND** missing or unfinished observations stay unknown and a measured zero DNS duration remains zero

#### Scenario: Inspecting a reused upstream connection
- **WHEN** multiple exchanges share a local connection identity and the same completed upstream TCP interval
- **THEN** the earliest measured upstream request shows setup in color, breaking ties by entry ID independently of table filtering, ordering, or arrival order
- **AND** subsequent exchanges show Reused and keep the original phase and setup durations visible with gray bars, distinct gaps, tooltips, and linked highlighting
- **AND** reuse leaves the colors and duration of the HTTP exchange unchanged
- **AND** a new TCP interval on the same local connection is evaluated separately

#### Scenario: Waiting for an upstream reply
- **WHEN** the proxy has finished writing an ordinary live request upstream and has yet to receive a response byte
- **THEN** the timeline shows the request duration from the first upstream attempt through the write completion, and marks Waiting in progress
- **AND** the upstream first byte ends Waiting even if the full response headers have yet to arrive

#### Scenario: Response overlaps an upload
- **WHEN** the response starts before the request finishes and both intervals are known
- **THEN** the timeline identifies their overlap in place of waiting, shows both directions during that interval, and keeps HTTP total measured from request start to response end

#### Scenario: Incomplete timing
- **WHEN** an exchange failed before completing
- **THEN** unknown timing and size values show `—` and no completion value is invented

#### Scenario: Process details
- **WHEN** process attribution succeeded
- **THEN** process name, PID, app ID, executable path, and lookup status are shown

### Requirement: Standard Overview during network simulation
The main inspector and independent detail windows SHALL keep Timeline immediately above Size for simulated exchanges. Overview SHALL omit the Network Conditions section and use the existing primary timing and size measurements.

#### Scenario: Simulation observations arrive while Overview is open
- **WHEN** a live exchange receives a simulation update
- **THEN** Timeline and Size retain their positions and no simulation details appear between them
- **AND** the HTTP total uses the existing timestamps without adding or subtracting measured simulation waits

#### Scenario: Inspect a simulated exchange independently
- **WHEN** the user opens a matching exchange in a separate detail window
- **THEN** the window shows the same Timeline and Size layout and primary metrics as the main inspector

### Requirement: Raw TCP tunnel details
Raw TCP entries SHALL show tunnel target, source type, observation time, and any outer CONNECT protocol and headers.

#### Scenario: Tunnel through HTTP CONNECT
- **WHEN** a raw TCP entry originated from HTTP CONNECT
- **THEN** the source type and CONNECT headers are shown

### Requirement: Cookie display
Cookie tabs SHALL list parsed cookies and their attributes and provide the raw header text.

#### Scenario: Response cookie attributes
- **WHEN** a response sets a cookie with attributes
- **THEN** the user can view each attribute and the raw `Set-Cookie` header

### Requirement: Full-width detail tab strips
The request and response tab strips SHALL span the full width of their pane. The active tab SHALL show a primary underline, and a bottom border SHALL run under the whole strip. Trailing response chips SHALL stay right-aligned in the same row.

#### Scenario: Few tabs in a wide pane
- **WHEN** the request pane is wider than its tabs
- **THEN** the strip's bottom border reaches both edges of the pane

### Requirement: Compact field tables
Header, trailer, query, cookie, form field, and multipart part tables in the detail panel SHALL use one-line rows 40 px tall in a bordered grid, with row hover and a name column the user can resize. A long value SHALL be cut to one line. Clicking a cell SHALL open a read-only editor over it that grows to show the whole value, can be selected and copied, and closes when focus leaves. A multipart file value that opens a part detail SHALL do so instead.

#### Scenario: Reading a long header value
- **WHEN** the user clicks the value of a long `user-agent` header
- **THEN** a read-only editor opens over the cell showing the full value, and the row heights of the table do not change

#### Scenario: Resizing the name column
- **WHEN** the user drags the boundary between the name and value columns
- **THEN** the name column width changes within limits for that table, and every row follows

#### Scenario: Clicking a multipart image value
- **WHEN** the user clicks the value of an image part in the Multipart view
- **THEN** the part detail opens and no read-only editor opens over the cell

#### Scenario: Clicking the name of a multipart file part
- **WHEN** the user clicks the name of an image, binary, or text file part
- **THEN** a read-only editor opens over the name cell, as for any other field

### Requirement: Localized TLS and certificate details
TLS and certificate rows SHALL use localized labels: ALPN, Cipher Suite, Supported TLS Versions, Supported ALPNs, Supported Cipher Suites, SHA1 Fingerprint, and SHA256 Fingerprint. List-valued rows SHALL show one item per line.

#### Scenario: Chinese interface
- **WHEN** the interface language is Chinese and an HTTPS entry is inspected
- **THEN** every TLS and certificate label is shown in Chinese

#### Scenario: Supported cipher suites
- **WHEN** the client offered several cipher suites
- **THEN** each suite appears on its own line

### Requirement: Response cookie attributes
Response cookies SHALL appear in the compact field table, with an attributes button on each value showing the attribute count. Its popover SHALL show the cookie name and count and a name/value grid of attributes. An attribute with an empty value SHALL show "Empty value". A flag attribute without `=` SHALL show a check mark. A cookie without attributes SHALL show "No attributes". A Raw Set-Cookie section SHALL show the header text with a copy button.

#### Scenario: Flag and empty attributes
- **WHEN** a cookie has `Secure` and `Domain=`
- **THEN** the popover shows a check mark for Secure and "Empty value" for Domain

#### Scenario: Raw header
- **WHEN** the user opens a cookie's attributes
- **THEN** the popover shows the original Set-Cookie line and copies it on request

### Requirement: Image preview zoom and pan
At 100% an image SHALL fit inside the pane without upscaling. Ctrl+wheel SHALL zoom in steps. When the image is zoomed beyond 100%, dragging SHALL pan it with a grab cursor. A bar above the image SHALL show the scale percentage, the format, the dimensions and size, and the "Ctrl + wheel to zoom" hint. The context menu SHALL keep zoom in, zoom out, reset, and save.

#### Scenario: Large image
- **WHEN** a 4000 × 3000 raster image opens in a smaller pane
- **THEN** the whole image fits at 100% and the preview's longest side is at most 2,048 pixels
- **AND** the info bar reports 4000 × 3000 and the original file size, and Save writes the original bytes

#### Scenario: Zoom and pan
- **WHEN** the user holds Ctrl and scrolls up, then drags the image
- **THEN** the scale increases by one step and the image moves with the pointer

### Requirement: Code viewer scroll limit
Read-only body, raw, and console viewers SHALL stop scrolling at the last line, and SHALL NOT draw whitespace markers.

#### Scenario: Scrolling to the end
- **WHEN** the user scrolls to the bottom of a response body
- **THEN** the last line rests at the bottom of the viewer

### Requirement: SSE message list
The SSE view SHALL list messages in a bordered table with a header of ID, Event type, and Data preview, as FlowLens 1.0.5 did, in 44 px rows that show the message's effective ID or `—`, its event type, and the first line of its data or `(empty)`. A click on a row, or Enter on the row the arrow keys moved to, SHALL open its detail; rows SHALL NOT show as selected. Once parsing ends, an incomplete last event SHALL be noted under the list.

#### Scenario: Message before any ID
- **WHEN** the first message of a stream has no ID and the second has ID `7`
- **THEN** the first row's ID cell shows `—` and the second's shows `7`

#### Scenario: Opening a message from the keyboard
- **WHEN** the list has the keyboard focus and the user presses Down, then Enter
- **THEN** the detail of the next message opens

#### Scenario: Incomplete last event
- **WHEN** the body ends with an incomplete event
- **THEN** a note under the list says so

### Requirement: WebSocket message rows
The detail panel and WebSocket Client SHALL show 44 px rows inside a bordered list. Each row SHALL show a direction arrow, a Send or Receive tag, and a text preview or binary payload size. Send SHALL be amber and Receive blue, with a 12% tint of the direction color behind the tag.

#### Scenario: Received text message in the list
- **WHEN** the stream holds a received text message
- **THEN** its row shows a blue down arrow, a Receive tag, and a text preview without a size

### Requirement: SSE message detail content
The SSE message detail SHALL show the message's sequence number and event type as badges and its effective ID, then the Data, Formatted, and Raw Event views. The Formatted view SHALL highlight JSON.

#### Scenario: Opening a message
- **WHEN** the user opens SSE message 4 of event type `update` with ID `abc`
- **THEN** the dialog shows a `#4` badge, an `update` badge, and `ID: abc`

#### Scenario: Message without an ID
- **WHEN** the opened message has no effective ID
- **THEN** the dialog shows `ID: —`

### Requirement: SSE message file names
Saving an SSE message SHALL suggest `sse-message.txt` from the Data view, `sse-message.json` from the Formatted view, and `sse-event.txt` from the Raw Event view.

#### Scenario: Saving the raw event
- **WHEN** the Raw Event view is shown and the user chooses Save
- **THEN** the save dialog suggests `sse-event.txt`

### Requirement: WebSocket message detail content
The WebSocket message detail SHALL show a direction badge (Send in the warning color, Receive in the info color), a Text or Binary File badge, and the message size. Text messages SHALL show their text, and binary messages a hex view.

#### Scenario: Received text message
- **WHEN** the user opens a received text message of 12 bytes
- **THEN** the dialog shows an info Receive badge, a Text badge, and the size, with the text below

#### Scenario: Sent binary message
- **WHEN** the user opens a sent binary message
- **THEN** the dialog shows a warning Send badge and a Binary File badge, with a hex view below

### Requirement: WebSocket message file names
Saving a WebSocket message SHALL suggest `websocket-message.txt` for a text message and `websocket-message.bin` for a binary message. Exporting a hex selection from the dialog SHALL suggest `websocket-selection.bin`.

#### Scenario: Exporting a hex selection
- **WHEN** the user selects bytes in a binary message's hex view and chooses Export
- **THEN** the save dialog suggests `websocket-selection.bin`

### Requirement: Empty WebSocket message stream
A WebSocket message stream with no messages to show, in the detail panel or the WebSocket Client, SHALL say "No messages".

#### Scenario: Direction filter hides every message
- **WHEN** the stream holds only received messages and the filter shows Send only
- **THEN** the stream shows the "No messages" empty state

#### Scenario: No body loaded
- **WHEN** the detail panel shows a WebSocket entry whose body is not loading and was not loaded
- **THEN** the WebSocket tab shows the stream's toolbar and "No messages"

### Requirement: Explicit traffic detail panel
The panel SHALL show the focused entry with applicable request tabs Overview, Raw, Headers, Query, Cookies, Body and response tabs Raw, Headers, Cookies, Trailers, Body. Enter or Show SHALL open details. An unmodified row double-click SHALL toggle details in capture and history. Selection alone SHALL NOT open a closed panel. A visible, keyboard-operable close action SHALL hide details without clearing selection and return focus to the originating table.

#### Scenario: Failed exchange
- **WHEN** the selected exchange failed before a response arrived
- **THEN** the response side shows the error tab

#### Scenario: WebSocket entry
- **WHEN** the selected entry is a WebSocket exchange
- **THEN** a WebSocket tab lists its messages

#### Scenario: Live entry
- **WHEN** the selected entry receives new response data
- **THEN** the panel updates without losing the active applicable tab

#### Scenario: Opening from the keyboard
- **WHEN** a traffic table has focus and the user presses Enter with a valid selected focus row
- **THEN** the panel opens for that row, including when other rows are selected; pressing Enter again keeps it open

#### Scenario: Enter while editing text
- **WHEN** an input, editor, or modal owns keyboard focus
- **THEN** its Enter behavior does not open traffic details behind it

#### Scenario: Additive click does not toggle details
- **WHEN** the user Ctrl-clicks on Windows/Linux or Cmd-clicks on macOS to change selection
- **THEN** the modifier changes selection without acting as a panel visibility toggle; an empty selection still closes details

#### Scenario: View item
- **WHEN** one row is selected and the user chooses View from its context menu
- **THEN** the panel opens for that row; View remains unavailable for multiple selection

#### Scenario: Closing explicitly
- **WHEN** the user activates the panel's close action
- **THEN** the panel hides, selected entry IDs and count remain intact, and focus returns to its table

#### Scenario: Selecting after close
- **WHEN** the panel was explicitly closed and the user selects another row
- **THEN** it stays closed until an explicit open action

#### Scenario: Opening another row
- **WHEN** details are open and the user selects a different row or opens its details
- **THEN** the panel shows the current focus row without retaining a late body result from the previous entry

#### Scenario: Empty selection
- **WHEN** all selected rows are removed from selection or leave the visible source
- **THEN** no stale entry remains displayed and the panel closes

#### Scenario: Native double-click opens details
- **WHEN** details are closed and the user double-clicks a traffic row without modifiers
- **THEN** details open for that row in capture or history; rapid repeated modifier clicks only change selection

#### Scenario: Native double-click hides details
- **WHEN** details are open and the user double-clicks a traffic row without modifiers
- **THEN** details hide, the clicked row stays selected, and focus remains in the table

#### Scenario: Reopening with a double-click
- **WHEN** details were hidden by double-click and the user double-clicks a traffic row again without modifiers
- **THEN** details open and load the selected row normally

### Requirement: Keyboard navigation with details open
In live capture and history, Up and Down movement, including Shift range changes, SHALL update selection, count, scrolling and row action targets immediately. An open detail panel SHALL wait 120 ms after the last change of inspection target before loading it. A closed panel SHALL stay closed.

#### Scenario: Browsing several rows
- **WHEN** successive Up or Down movements change the target less than 120 ms apart
- **THEN** intermediate rows start no inspection reads or live subscriptions and the panel skips their contents
- **AND** the final row uses its latest data, with history bodies still loaded on demand

#### Scenario: Previous content is visible
- **WHEN** keyboard navigation postpones inspection
- **THEN** the previous content and tabs are disabled without dimming, and close remains available
- **AND** the 180 ms history retention deadline still runs from the first row change

#### Scenario: Explicit interaction during the delay
- **WHEN** the user clicks a row, presses Enter or chooses View before the delay expires
- **THEN** the chosen row is inspected immediately and the earlier delayed change cannot replace it
- **AND** unmodified double-click still toggles the panel

#### Scenario: Invalidated target
- **WHEN** details close, the target leaves the selection, the source changes or the table unmounts during the delay
- **THEN** the obsolete timer cannot load that row or reopen the panel, even when a new source reuses its ID

### Requirement: Byte-exact body viewing
The body viewer SHALL show, copy, and save a captured or historical body as its exact stored bytes. As before, a body SHALL be treated as binary when it has a binary or multipart content type, an unsupported content encoding, or invalid UTF-8: its body Raw and Formatted views are unavailable, and its Hex view and saved file hold its bytes.

#### Scenario: Binary body in Hex view
- **WHEN** the user opens Hex for a loaded binary response
- **THEN** Hex shows the exact captured bytes immediately without a second loading step

#### Scenario: Saving a binary body
- **WHEN** the user saves a binary request or response body
- **THEN** the written file is identical to the captured payload

#### Scenario: Image preview
- **WHEN** an image response is shown in the Image view
- **THEN** the picture is decoded from the body's bytes, and its displayed size is the byte count of the body

#### Scenario: Body with invalid UTF-8
- **WHEN** a `text/plain` body contains bytes that are not valid UTF-8
- **THEN** its body Raw view is hidden, and Hex opens with the original bytes, not replacement characters

### Requirement: Live body growth
A live SSE body SHALL grow in offset order without gaps or repeated data while a payload pane is visible. A body first loaded as binary SHALL switch to text when SSE data arrives.

#### Scenario: Streaming SSE response
- **WHEN** an SSE response receives chunks while Raw or Body is visible
- **THEN** the body and the SSE list extend with each chunk in order, and the Hex view shows the bytes received so far

#### Scenario: Out-of-order delivery
- **WHEN** a live chunk arrives whose offset is past the end of the body shown
- **THEN** the panel reloads the body snapshot instead of showing a body with a gap

#### Scenario: Long-running stream
- **WHEN** an SSE response shown in the detail panel has already received 50 MiB and another chunk arrives
- **THEN** both the retained body and the displayed text append the new data without rebuilding or copying the already displayed body on each update, and read-only streaming updates do not accumulate undo history

#### Scenario: Text and line-ending boundaries
- **WHEN** SSE chunks cross UTF-8 or CRLF boundaries
- **THEN** the text and SSE views show the same characters and line breaks as a complete snapshot, and Hex retains the exact received bytes

#### Scenario: Replacing the stream snapshot
- **WHEN** the selected entry, body encoding, or previously displayed stream content changes
- **THEN** the viewers replace their previous content and subsequent chunks extend the replacement without retaining or appending the previous stream

### Requirement: Byte-exact WebSocket messages
Binary WebSocket messages, in captured traffic and in WebSocket Client, SHALL be shown, sized, and saved as their exact payload bytes.

#### Scenario: Opening a binary message
- **WHEN** the user opens a received binary WebSocket message
- **THEN** its hex view shows the payload bytes and its size badge shows their count

#### Scenario: Saving a binary message
- **WHEN** the user saves a binary WebSocket message
- **THEN** `websocket-message.bin` is written with the payload bytes

#### Scenario: Exporting a hex selection
- **WHEN** the user exports a selected range from a binary message's hex view
- **THEN** the file holds exactly the selected bytes

### Requirement: Base64 only in requested outputs
Base64 SHALL appear only where the user asks for an output format that needs it. Hex "Copy as Base64" SHALL copy the standard Base64 of the selected bytes. "Copy as cURL" SHALL render a binary request body as a `base64 -d` pipeline with `--data-binary @-`.

#### Scenario: Copying a selection as Base64
- **WHEN** the user selects bytes in Hex view and chooses Copy as Base64
- **THEN** the clipboard holds the padded standard Base64 encoding of exactly those bytes

#### Scenario: Copying a binary request as cURL
- **WHEN** the user copies an entry with a binary request body as cURL
- **THEN** the command pipes the Base64 of the body through `base64 -d` into `curl ... --data-binary @-`, and running it sends the original bytes

#### Scenario: Copying a text request as cURL
- **WHEN** the user copies an entry with a text request body as cURL
- **THEN** the command passes the body with `--data-raw` and contains no Base64

### Requirement: Inspection cache release
Inspection SHALL release obsolete payloads and viewer caches on replacement, removal, or close, subject to the [row transition deadline](#requirement-stable-detail-loading-transitions). Clearing or restarting capture SHALL also release hidden derived lists. Late results SHALL NOT restore discarded data. Reopening details SHALL preserve viewing preferences.

#### Scenario: Clearing after inspecting a large response
- **WHEN** the user clears or restarts a capture after inspecting a large response
- **THEN** its body, Raw, formatted, Hex, image, SSE, and WebSocket viewer data and derived lists are released without requiring another frame of that view

#### Scenario: Closing or changing details
- **WHEN** the user closes details, clears the selection, deletes the selected entry, or replaces the history
- **THEN** any retained view is released immediately without another frame
- **AND** closing the panel keeps the row selected so reopening shows the same record

#### Scenario: Obsolete background result
- **WHEN** an image or SSE parsing result arrives after its detail was discarded
- **THEN** it cannot restore the discarded viewer data

#### Scenario: Replacing a body or closing a message dialog
- **WHEN** a body is replaced or an SSE or WebSocket message dialog closes
- **THEN** obsolete derived body or dialog payload caches are released while the current body and message list remain available

#### Scenario: Hidden transition expires
- **WHEN** a live or history transition reaches its deadline while the panel is not rendering
- **THEN** its retained record and viewer caches are released on the main thread without waiting for another panel frame

### Requirement: ICO image preview
The shared body viewer SHALL preview ICO image responses using a stored image representation, including PNG and DIB representations and their transparency, without external programs or cgo. Hex and saving SHALL continue to use the exact original ICO bytes.

#### Scenario: ICO response
- **WHEN** a valid ICO body is viewed with `image/x-icon` or `image/vnd.microsoft.icon` as its content type
- **THEN** Image shows the decoded icon, its dimensions, and the original body size; binary Raw and Fmt remain hidden

#### Scenario: Multiple stored sizes
- **WHEN** an ICO body contains multiple image representations
- **THEN** Image previews one stored representation and reports that representation's dimensions

#### Scenario: Transparent icon
- **WHEN** an ICO contains PNG alpha, DIB alpha, or a DIB transparency mask
- **THEN** the preview retains the supported representation's transparent pixels in both light and dark themes

#### Scenario: Invalid ICO
- **WHEN** an ICO has an empty or truncated directory, an invalid image range, an undecodable payload, or selected image dimensions outside 1 through 256 pixels per side
- **THEN** Image shows the existing decoding-failure notice, while Hex and saving preserve the original nonempty body

#### Scenario: Replacing or closing an icon preview
- **WHEN** the selected body changes or its view closes while ICO decoding runs
- **THEN** the existing job cancellation and stale-result checks prevent the old icon from replacing the new view

### Requirement: Bounded response text retention
Read-only viewers SHALL release obsolete complete text versions when their content is replaced, including when the viewer is hidden. Request-editor response replacement SHALL invalidate derived viewers of the previous response. Incremental SSE updates SHALL preserve the current stream without accumulating undo history.

#### Scenario: Repeated responses in one editor
- **WHEN** a request tab displays many distinct large responses and then a small response
- **THEN** its viewers retain only the current response's text and derived state, without requiring the tab to close or another frame of a hidden viewer

#### Scenario: Response replaced while another tab is visible
- **WHEN** a previous response body was viewed and a new response arrives while Headers is selected
- **THEN** the previous body's derived viewers are released and selecting Body shows the new response

### Requirement: On-demand text body views
The body viewer SHALL materialize Raw and Formatted text only when needed. Bodies at or above the existing 512 KiB formatted-view threshold SHALL NOT allocate formatted content. Viewing, copying, saving, and switching modes SHALL preserve their existing output, including binary bytes and empty versus unavailable bodies.

#### Scenario: Large JSON displayed as Raw or Hex
- **WHEN** a JSON body of at least 512 KiB is inspected
- **THEN** no formatted text is generated, and Raw, Hex, copy, and save retain their existing behavior

#### Scenario: Switching modes on a small JSON body
- **WHEN** the user switches between Raw and Formatted and copies or saves the result
- **THEN** each mode provides its expected content and retains word-wrap preferences

#### Scenario: SSE grows before Raw is opened
- **WHEN** an SSE stream grows while SSE or Hex is visible and Raw is opened later
- **THEN** Raw shows the complete current stream and subsequent chunks append without rebuilding the preceding text

### Requirement: Stable detail loading transitions
Both tables SHALL retain at most one previous view while preparing the visible panes. History SHALL start the 180 ms deadline on the first row change. Live capture MAY retain the view during keyboard navigation and SHALL start the deadline when loading resumes. Further selections SHALL NOT extend a running deadline. The panel SHALL switch both panes together as soon as they are ready. A retained view or summary SHALL NOT supply data for the new selection's actions.

#### Scenario: Fast history selection
- **WHEN** the visible history panes are ready before the deadline
- **THEN** the old view is replaced in one step without an intermediate blank pane, changed tab counts, missing response chips, or spinner

#### Scenario: Slow history selection
- **WHEN** the selected detail remains pending after 180 ms
- **THEN** the previous view is released, loading indicators appear inside stable panes, pending metadata tabs are noninteractive, and close still works

#### Scenario: Waiting for a body
- **WHEN** Raw, Body, or WebSocket requires an unfinished payload read
- **THEN** after the deadline the panel shows available metadata and loading feedback with Raw copying disabled
- **AND** Overview and Headers alone do not request a body

#### Scenario: Changing or closing a pending selection
- **WHEN** the user selects another record or closes details before the loading deadline
- **THEN** obsolete reads and deadlines cannot publish stale data or indicators
- **AND** further row changes do not extend the retained view's deadline, and closing immediately releases records and body caches

#### Scenario: Retained content actions
- **WHEN** a previous view is retained during a row change
- **THEN** its tabs and content stay visible without dimming, pointer and keyboard actions are disabled, and close remains usable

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

#### Scenario: Preparing a visible preview
- **WHEN** a new body requires asynchronous image decoding, form parsing or initial SSE parsing in a visible pane
- **THEN** the loading transition includes that work, showing the result or error directly if ready within the deadline
- **AND** a slow operation has continuous loading feedback until ready, with no intermediate empty SSE table

### Requirement: Demand-driven inspection
Live inspection SHALL request a body only while Raw, Body, or WebSocket is visible. When demand ends, it SHALL cancel obsolete reads, detach the subscription, and release the active body. Actions SHALL use the original payloads independently of preview state.

#### Scenario: Leaving a live stream
- **WHEN** the user switches to history during a live stream
- **THEN** hidden detail stops accumulating bytes and returning to the stream refreshes the selected snapshot

#### Scenario: Live queue overflow
- **WHEN** an update would exceed 512 queued updates or 4 MiB of queued data
- **THEN** the desktop discards the batch and requests one fresh snapshot, with at most one live inspection read in progress

#### Scenario: Missing snapshot
- **WHEN** a live body read fails
- **THEN** the subscription and queued updates are released and reopening the body starts a fresh read

#### Scenario: Leaving an image preview
- **WHEN** the user leaves an image preview in live capture or history
- **THEN** the viewer releases the bitmap once any retained row transition ends

#### Scenario: Opening a deferred WebSocket message
- **WHEN** the user opens a message whose row contains only a preview or byte count
- **THEN** the dialog reads the complete original payload, including binary messages from HBIN v1 and v2
- **AND** cancellation prevents a late result from reopening the dialog

#### Scenario: Canceled Hex export
- **WHEN** the user cancels the save dialog
- **THEN** the interface does not materialize a copy of the selected range

### Requirement: Stable viewer geometry
Hex SHALL use the measured pane size on the first paint and after resizing. Code views SHALL reserve at least six line-number digits. Read-only Raw text SHALL stay horizontally aligned when crossing either the document or line length limit.

#### Scenario: Opening Hex
- **WHEN** Hex opens in a traffic detail, request editor, message or attachment dialog
- **THEN** the visible rows and columns fit the current area immediately and unchanged dimensions produce the same layout on the next frame

#### Scenario: Appending events
- **WHEN** Raw text grows from 999 to 1,000 lines or reaches 524,288 UTF-16 code units overall or 131,072 on one line
- **THEN** unchanged visible text stays at the same horizontal position

### Requirement: HTTP workspace preview reuse
HTTP request tabs SHALL reuse completed previews across workspace tab switches. A workspace SHALL keep at most two inactive previews, each a raster with a longest side of at most 2,048 pixels or an SVG with at most 256 KiB of source. Replacing a response or closing a tab SHALL discard its preview.

#### Scenario: Returning to an image
- **WHEN** the user switches between two HTTP tabs with previously displayed images that fit the budget
- **THEN** returning displays the current image immediately without another decoding job

#### Scenario: Invalidation
- **WHEN** an inactive tab receives a new response or closes
- **THEN** the old preview is released without waiting for another frame of that tab

### Requirement: RPC schema and message detail
The gRPC Body view SHALL identify the method path, streaming shape, definition, match reason, and input or output type when known. Captured message details SHALL show the original frame in Hex. Decodable messages SHALL offer Fields and, when available, ProtoJSON in the configured code font. Library saves SHALL trigger rematching without changing the selection or recorded bytes.

#### Scenario: A matching method is available
- **WHEN** the user inspects an RPC with different input and output types
- **THEN** the request shows fields of its input type and the response shows fields of its output type using the same definition
- **AND** the UI distinguishes a single observed message from a method declared unary
- **AND** both body panes and message details derive their types automatically from the matched method

#### Scenario: Browse unary calls without opening message details
- **WHEN** the user opens the request and response Body tabs of a captured or saved unary call with a matching definition and complete messages
- **THEN** each gRPC pane shows its own formatted read-only ProtoJSON directly, with wrap, copy and a keyboard-accessible action to open message details
- **AND** the response carries the RPC status and each pane can switch to Hex independently
- **AND** changing the row, view or definition prevents late decoding results from supplying content or actions for another message

#### Scenario: Return to a decoded body
- **WHEN** the user returns from Hex, Raw, or another detail tab to an inline preview of the same message and definition in either pane
- **THEN** that pane immediately restores its decoded document, selection and wrap setting
- **AND** releasing the full HTTP body leaves an active gRPC pane on the other side subscribed
- **AND** method, type and matching information remain available from the toolbar without a separate inline message type label

#### Scenario: Read a selected message
- **WHEN** a user focuses a message row in a capture, a saved call or the gRPC client
- **THEN** each list has a theme border and selected text remains readable in light and dark themes

#### Scenario: Streaming direction
- **WHEN** a direction is declared streaming or contains multiple complete messages
- **THEN** that direction keeps a paged message list and decodes individual messages on activation
- **AND** the body toolbar omits the direction, message count and type summary, with method, type and matching information available on the gRPC tab
- **AND** when another page is available, the toolbar shows the message range between previous and next arrows immediately before the right-side actions, with no separate pagination row below the list
- **AND** hovering over that range reveals the total and any messages after the current page
- **AND** a single complete message on the non-streaming side can be viewed inline

#### Scenario: Unknown or conflicting definitions
- **WHEN** no unique definition exists for a Protobuf payload
- **THEN** a single unresolved message offers an action to configure Proto definitions, and the toolbar's Message details action opens the original frame in Hex without inferring names or semantics
- **AND** the user can import a definition or resolve a conflict with bindings in the Proto Library

#### Scenario: Resolve a stream after capture
- **WHEN** a saved library change provides a unique compatible new match for an open message list
- **THEN** both directions update automatically without moving the current page or scroll position
- **AND** open and subsequent message details use the method type for the selected direction

#### Scenario: JSON cannot express the whole message
- **WHEN** unknown fields or an unresolved embedded type prevent a faithful JSON representation
- **THEN** the inspector discloses the limitation and keeps the underlying bytes available without contacting a type URL

#### Scenario: Whole body and selected message
- **WHEN** the user saves the entire Body or saves the selected original gRPC frame
- **THEN** the first output contains the exact stored side and the second contains only the five-byte prefix and the declared payload as captured
- **AND** a decoded JSON copy is separately labeled

### Requirement: Streaming conversation
Each pane SHALL show only its own direction. Message rows SHALL expose the position within that direction, payload size, and compression. Lists and details SHALL omit timestamps, missing-time notices, and cross-direction sequence numbers. Opening a row SHALL inspect only that message. The client SHALL share navigation and distinguish local sends from replies.

#### Scenario: Inspect both directions side by side
- **WHEN** a user opens a captured or saved RPC in the request and response body panes
- **THEN** each pane lists only its own messages with positions independent of the other pane
- **AND** navigating, scrolling or receiving new data in one pane leaves the other pane's position unchanged
- **AND** selecting another call or switching between gRPC and Hex keeps each pane tied to its direction

#### Scenario: Return to a streaming list
- **WHEN** the user switches tabs and returns to a message list for the same selected call or client invocation
- **THEN** each direction restores its own page, scroll offset and selected message without reopening the message dialog
- **AND** a pane following the latest messages continues following, while a pane showing earlier messages keeps its position as messages arrive
- **AND** selecting a different call or starting another invocation clears both positions and selections

#### Scenario: One request triggers many replies
- **WHEN** a stream receives two replies to the first request and the client sends another request
- **THEN** the request pane shows both inputs and the response pane shows both replies, in order within each direction
- **AND** the user can open a row with the keyboard, return to the same position and jump to the newest message

#### Scenario: Reading earlier messages
- **WHEN** messages arrive while the user has scrolled away from the end
- **THEN** the viewport and inspected message stay fixed and the UI indicates new arrivals until the user resumes following

#### Scenario: A large stream stays open
- **WHEN** a call contains many messages and the user opens a late one
- **THEN** only visible rows and bounded overscan are rendered, with full payload decoding on demand
- **AND** changing the entry, definition or visible mode cancels obsolete work and prevents stale content or actions

### Requirement: Incomplete and unsupported messages
Inspection SHALL distinguish an empty message, no messages, unavailable body, pending prefix or payload, terminal partial data and malformed framing. Compressed messages SHALL use their own direction's declared encoding and flag. A failure isolated to one delimited message SHALL leave later boundaries usable.

#### Scenario: Incomplete final payload
- **WHEN** a prefix declares 100 bytes, 20 arrive and then the stream is canceled
- **THEN** the in-progress indicator becomes an incomplete notice with the observed size and the missing bytes are never synthesized
- **AND** earlier complete messages remain accessible and the fragment cannot be sent as a complete message

#### Scenario: Mixed compression
- **WHEN** compressed and uncompressed messages share a direction declaring gzip
- **THEN** only flagged messages are decompressed individually and the inspector distinguishes encoded from decoded size

#### Scenario: Decode refused
- **WHEN** a codec or compressor is unavailable, a payload exceeds the decoding limit or decompression fails
- **THEN** the affected row reports the reason and permits original-byte access, with no silent schema change or partial JSON presented as complete

### Requirement: Independent traffic detail windows
Each source and record pair SHALL have at most one nonmodal detail window. Different records MAY have windows open together. Each window SHALL own its tabs, viewer state, orientation and divider. It SHALL support the same applicable inspectors as the main panel, show the target with a copy action and retain unknown metrics as unknown.

#### Scenario: Compare records
- **WHEN** a user opens two rows, changes layout and tabs in one and reopens the other
- **THEN** the latter window is restored and focused with its reading position intact and neither the main panel nor the other window changes layout

#### Scenario: Initial content
- **WHEN** the main panel already displays the requested record
- **THEN** the new window starts on its applicable tabs and subsequent changes are independent
- **AND** otherwise ordinary HTTP starts on Overview and response headers, failures show errors, identified streams open their relevant message views and TCP shows tunnel information

### Requirement: Concurrent live inspection
Visible windows SHALL keep following their records through table selection, filtering, eviction and changes to the main page. Live body demand SHALL be independent per viewer, preserve bounded queue recovery, order, empty and missing payload states and release only that viewer's work on close.

#### Scenario: Concurrent streams
- **WHEN** SSE, WebSocket or gRPC updates arrive for multiple windows while the user browses elsewhere
- **THEN** each window receives its own current data and retains its reading position according to the stream's follow rules
- **AND** closing a viewer of the same record leaves remaining viewers subscribed

#### Scenario: Record leaves the table
- **WHEN** a viewed record leaves the newest 5000 rows
- **THEN** that record stays inspectable, including on-demand body reads, without returning to the list

### Requirement: Detail window invalidation
Deleting a record, clearing or restarting its capture, closing or replacing its opened history or quitting SHALL cancel associated inspection, release its data and prevent late results or reused IDs from restoring it.

#### Scenario: New capture with familiar IDs
- **WHEN** an old window outlives the source and the new capture uses the same numeric ID
- **THEN** the old window shows an unavailable notice and opening the new record creates an independent inspector

#### Scenario: Read in progress
- **WHEN** a history closes during a body or metadata read
- **THEN** its detail windows release the old record and ignore late results while other sources remain usable
