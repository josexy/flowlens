# Spec Delta

## ADDED Requirements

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
- **AND** a single complete message on the non-streaming side can be viewed inline

#### Scenario: Unknown or conflicting definitions
- **WHEN** no unique definition exists for a Protobuf payload
- **THEN** a single unresolved message offers an action to configure Proto definitions and access to the original frame in Hex without inferring names or semantics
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

## MODIFIED Requirements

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
