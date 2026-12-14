# Spec Delta

## ADDED Requirements

### Requirement: Typed gRPC drafts
The gRPC tab SHALL support endpoint, TLS verification, proxy, deadline, compression, per-message limits, definition set, and method selection. It SHALL validate ProtoJSON against the declared input and support templates, repeated metadata, and Base64 `-bin` values. HTTP fingerprints, wire ordering, breakpoints, and Python hooks SHALL be unavailable.

#### Scenario: Validate against the declared input
- **WHEN** the user supplies an unknown field, conflicting oneof alternatives, invalid binary metadata or an unresolved type
- **THEN** the tab identifies the problem, keeps the draft and sends no RPC message

#### Scenario: The selected definition was deleted
- **WHEN** the user deletes the selected definition or opens a draft referencing a deleted definition
- **THEN** the definition and method selectors show their initial prompts without a warning or an entry for the deleted definition
- **AND** the draft stays intact and a new invocation requires the user to choose a definition with a valid method

#### Scenario: Select a local proxy
- **WHEN** the user explicitly selects the running MITM proxy for a cleartext or TLS connection
- **THEN** the call uses that configured path, including for a loopback target
- **AND** a failed required proxy or failed TLS verification is reported without fallback to a direct or unverified connection

#### Scenario: Read an RPC result
- **WHEN** an invocation completes or fails
- **THEN** the tab shows the available initial and trailing metadata, received messages and final RPC result or transport diagnostic
- **AND** no global or tab-local Python hook runs for that invocation

### Requirement: Invoke all RPC shapes
The selected method SHALL determine permitted request and response counts. Unary and server-streaming calls SHALL send one request on Invoke. Client-streaming and bidirectional calls SHALL start without sending input and allow repeated Send actions until End sending. Cancel SHALL terminate the whole operation. Headers, status and complete replies SHALL remain available after termination.

#### Scenario: Unary or server streaming
- **WHEN** a single-input method is invoked
- **THEN** the request is sent once and a server stream displays each complete response before the stream ends
- **AND** the user cannot send a second message on that call

#### Scenario: Repeat a unary call
- **WHEN** the user invokes a unary method again
- **THEN** the call starts immediately and the previous result stays visible with its actions disabled for up to 180 ms
- **AND** a fast reply replaces the status, counts and message list together without an intermediate empty or loading view
- **AND** if the call is still running at the deadline, the tab shows its progress and the Cancel action

#### Scenario: Client finishes sending
- **WHEN** two input messages have been sent on a client stream and the user ends sending
- **THEN** no more input is accepted and the tab remains able to receive the server result and final status

#### Scenario: Simultaneous communication
- **WHEN** a bidirectional call receives a response before its next request
- **THEN** the response appears while sending is still enabled and the user can send another message
- **AND** an empty input stream can also end without an implicit empty message

#### Scenario: Deadline or cancellation
- **WHEN** the deadline expires, the server terminates early or the user cancels an active call
- **THEN** pending sends are released, the call becomes terminal once, and existing complete responses remain visible without an inferred successful status

#### Scenario: Review submitted requests separately from replies
- **WHEN** the user sends one or more messages from a gRPC editor
- **THEN** the request side keeps the editable draft and provides the submitted messages of that invocation separately
- **AND** the response side lists and counts only received replies, including zero when the call ends without a reply
- **AND** starting a new invocation clears both previous lists without copying their messages into the draft

### Requirement: Open one captured request as a gRPC draft
A complete supported captured request message SHALL offer an explicit action to create a gRPC draft from the selected definition, endpoint, method, input and eligible metadata. This SHALL leave the original HTTP Edit and byte-oriented actions independent. An incomplete, unavailable or ambiguous input SHALL require resolution before creating a typed draft. Opening a draft SHALL send nothing.

#### Scenario: Choose one request in a conversation
- **WHEN** the user opens the second of three client messages as a gRPC draft
- **THEN** only that input appears in the editor, and the other messages, transport headers and original send timing are not replayed

#### Scenario: Original data includes fields outside the schema
- **WHEN** the selected message contains unknown fields that a JSON draft would omit
- **THEN** the UI identifies the loss and requires explicit confirmation before conversion, while the original remains available

### Requirement: Edit a gRPC draft during a call
The gRPC editor SHALL keep the draft and pane navigation available while a call starts and runs. Each tab SHALL allow one active invocation. That invocation SHALL retain its endpoint, connection options, metadata, definition and method until it ends.

#### Scenario: Prepare the next request
- **WHEN** a user invokes a unary or server-streaming method
- **THEN** the user can immediately change the endpoint, definition, method, request message, metadata and settings and switch panes
- **AND** the button and shortcut prevent a second invocation while the call runs
- **AND** completion leaves the edited draft ready for the next invocation

#### Scenario: Edit the draft while sending on a stream
- **WHEN** the user changes the endpoint, definition or method during a client or bidirectional stream
- **THEN** the editor identifies the active target and method
- **AND** Send submits the current ProtoJSON to the original stream using its input type, and End sending and Cancel still control that stream

#### Scenario: Discover services while a call runs
- **WHEN** the user requests discovery during a call
- **THEN** discovery uses the draft and has its own cancellation action
- **AND** a discovery error or cancellation leaves the call and its status intact
- **AND** editing the draft or leaving the tab cancels discovery and discards late results while the call continues

## MODIFIED Requirements

### Requirement: Workspace tabs
The workspace SHALL open HTTP, WebSocket, and gRPC editors in tabs that can be reordered by dragging and closed individually or as Close Others, Close Right, and Close All.

#### Scenario: Closing a tab with unsaved changes
- **WHEN** the user closes a tab with unsaved changes
- **THEN** FlowLens asks for confirmation, and Force Close skips the confirmation

#### Scenario: Reordering tabs
- **WHEN** the user drags a tab to a new position
- **THEN** the tab order changes and the active tab stays active

#### Scenario: Unsaved marker
- **WHEN** a tab's content differs from its saved state
- **THEN** the tab shows an unsaved indicator

#### Scenario: Concurrent gRPC tabs
- **WHEN** the user reorders two active gRPC tabs and closes one
- **THEN** only that tab's call is canceled and the remaining tab keeps its draft and conversation
