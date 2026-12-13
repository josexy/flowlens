# traffic-inspection Specification

## Purpose
Defines how a selected traffic entry is inspected, including its metadata, ordered headers, cookies, bodies, hex data, SSE and WebSocket messages, certificates, timing, and process details.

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
The body viewer SHALL classify bodies as JSON, XML, HTML, JavaScript, CSS, text, image, SVG, or binary and offer the applicable Formatted, Form, Multipart, Image, Raw, SSE, and Hex views. Form SHALL be offered for URL-encoded form bodies and Multipart for multipart form-data bodies; Raw, Formatted, and Form SHALL be offered only for bodies available as text. An unavailable active mode SHALL fall back to an applicable mode, preferring Image for image bodies and Hex for ordinary binary bodies.

#### Scenario: JSON body
- **WHEN** a JSON response is viewed
- **THEN** the Formatted view shows indented JSON with syntax highlighting

#### Scenario: Image body
- **WHEN** an image response in PNG, JPEG, GIF, WebP, or BMP format, or an SVG, is viewed
- **THEN** the Image view shows the picture
- **AND** binary image bodies offer Image and Hex without Raw or Formatted, while textual SVG retains Raw and applicable Formatted access

#### Scenario: Undecodable image
- **WHEN** an image body cannot be decoded
- **THEN** a message is shown and Hex remains available; Raw remains available only when the body is available as text

#### Scenario: HTML body
- **WHEN** an HTML response is viewed
- **THEN** its source is shown with syntax highlighting and is not executed or rendered as a page

#### Scenario: Ordinary binary body
- **WHEN** a binary body without an image, form, or SSE view is opened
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
The Hex view SHALL show offset, hexadecimal, and text columns with byte-based selection, copy, and export, and keep rendering bounded for large bodies.

#### Scenario: Selecting bytes
- **WHEN** the user selects a range in the hexadecimal column
- **THEN** the same bytes are highlighted in the text column and copy uses exactly those bytes

#### Scenario: Very large body
- **WHEN** a body of hundreds of megabytes is shown in Hex view
- **THEN** only the visible region is laid out and scrolling stays responsive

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

### Requirement: Form view actions
Form SHALL offer Copy, which copies the raw body text, and Save. Multipart SHALL offer Save. Save from either view SHALL write the original body bytes.

#### Scenario: Copying a form body
- **WHEN** the user chooses Copy in the Form view of `a=1&b=%20`
- **THEN** the clipboard holds `a=1&b=%20`

#### Scenario: Saving a multipart body
- **WHEN** the user chooses Save in the Multipart view
- **THEN** the saved file is byte-identical to the captured body

### Requirement: Form view lifetime
Parsed fields and parts SHALL belong to the body they were parsed from. Replacing the body, changing the selection, or closing the details SHALL cancel parsing in progress, discard its result, close an open part detail, and release the parsed data and part payloads. Already displayed form rows MAY remain disabled until the shared transition ends.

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

#### Scenario: Incomplete timing
- **WHEN** an exchange failed before completing
- **THEN** unknown timing and size values show `—` and no completion value is invented

#### Scenario: Process details
- **WHEN** process attribution succeeded
- **THEN** process name, PID, app ID, executable path, and lookup status are shown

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
- **WHEN** a 4000 x 3000 image is previewed in a smaller pane
- **THEN** it is shown whole, scaled to fit, at 100%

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
The WebSocket message list, in the detail panel and the WebSocket Client, SHALL show each message as FlowLens 1.0.5 did: a 44 px row inside a bordered box, with a direction arrow, a Send or Receive tag, and the text, or the size of a binary message. Send SHALL be amber and Receive blue, and a tag SHALL draw its text on a 12% tint of its direction's color.

#### Scenario: Received text message in the list
- **WHEN** the stream holds a received text message
- **THEN** its row shows a blue down arrow, a Receive tag, and the text, and no size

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
- **WHEN** the user opens the Hex view of a binary response body
- **THEN** the bytes are shown at once, without a loading state, and match the captured payload byte for byte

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
A live SSE body in the detail panel SHALL grow by the data received, in offset order, without gaps or repeated data. A body first loaded as binary SHALL switch to text when SSE data arrives, as before.

#### Scenario: Streaming SSE response
- **WHEN** an SSE response receives chunks while its entry is shown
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

### Requirement: Demand-driven inspection
Live inspection SHALL load payloads only for visible body-dependent panes. Hidden or obsolete inspection SHALL retire its work and subscriptions. Pending increments SHALL have both byte and count limits, with a coalesced snapshot on loss. Inspection SHALL preserve exact complete action data.

#### Scenario: Leaving a live stream
- **WHEN** the user switches to history during a live stream
- **THEN** hidden detail stops accumulating bytes and returning to the stream refreshes the selected snapshot

#### Scenario: Slow or failed read
- **WHEN** increments would exceed 512 queued updates or 4 MiB of queued payload during a live read
- **THEN** the desktop drops queued increments and requests one follow-up snapshot, with at most one live inspection read in progress

#### Scenario: Missing snapshot
- **WHEN** a live body read fails
- **THEN** the subscription and any waiting increments are released and reopening the body starts a fresh read

#### Scenario: Large inspection
- **WHEN** inspecting a large message, streaming raw response or raster preview
- **THEN** the list can defer message bytes until opened, unchanged response prefixes are reused and leaving the preview releases its decoded pixels

#### Scenario: Deferred data
- **WHEN** the user opens a message from a preview or saves a scaled image
- **THEN** the action uses the original bytes, including binary payloads from older supported histories, and a canceled read cannot reopen an obsolete dialog

#### Scenario: Canceled Hex export
- **WHEN** the user cancels the save dialog
- **THEN** the interface does not materialize a copy of the selected range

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
