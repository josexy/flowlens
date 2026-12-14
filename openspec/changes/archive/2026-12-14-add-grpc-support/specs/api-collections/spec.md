# Spec Delta

## ADDED Requirements

### Requirement: Saved gRPC request
API Collections SHALL support saving, copying, moving, updating, deleting and reopening gRPC requests. A saved draft SHALL retain the endpoint, connection options, timeout, limits, compression, all user metadata rows (including disabled rows), definition set ID, full method path, and editable input. It SHALL exclude connection state, stream events, captured replies and automatically acquired credentials.

#### Scenario: Reopen a saved bidirectional request
- **WHEN** the user opens a saved gRPC draft after an application restart
- **THEN** the same method, definition set, metadata including repeated values, input and connection options appear without sending a message or initiating discovery
- **AND** neither the old connection nor its message history returns

#### Scenario: Missing definition
- **WHEN** the saved definition or method cannot be resolved
- **THEN** the draft remains readable and editable and Invoke stays disabled until the user selects a valid replacement and validates the input
- **AND** replacing the definition changes the saved item only on Save

#### Scenario: Existing database and interrupted upgrade
- **WHEN** a user upgrades a database containing nested folders and saved HTTP and WebSocket requests
- **THEN** identities, order, ownership, request settings and managed files survive the upgrade
- **AND** a failed upgrade leaves the previous data intact and can be retried

## MODIFIED Requirements

### Requirement: Request round trip
HTTP and WebSocket drafts SHALL preserve the URL, query, ordered headers, proxy, timeout, TLS verification, and TLS profile. HTTP drafts SHALL also retain the protocol, redirect limit, HTTP/2 fingerprint, body, and current-request script source. WebSocket drafts SHALL retain the message type and text or file.

#### Scenario: Reopening a saved request
- **WHEN** the user opens a saved HTTP or WebSocket request
- **THEN** all saved fields are restored and HTTP script switches default to off

#### Scenario: Older saved request
- **WHEN** a request saved before a setting existed is opened
- **THEN** that setting uses its default value

### Requirement: Collection tree row presentation
Collection rows SHALL be rounded, with a hover background and vertical spacing based on theme density. Icons SHALL scale with the interface font (20 DIP by default). Folders SHALL show a folder icon, a pill with their child count, and, when they have children, an end-aligned chevron that rotates when open. Requests SHALL show the HTTP method, `WS` or `gRPC` in semibold in the method's color before the name (14 DIP by default). Hovering a name SHALL show the full name in a tooltip to its right.

#### Scenario: Compact rows at a smaller font size
- **WHEN** the user reduces the interface font size with a folder expanded
- **THEN** request rows shrink with their icons while folder rows retain room for the 20-DIP child-count pill

#### Scenario: Folder with children
- **WHEN** a folder holds three requests
- **THEN** its row shows a folder icon, the name, a pill reading 3, and an end-aligned chevron

#### Scenario: Truncated name
- **WHEN** a request name is wider than the sidebar
- **THEN** the name is cut with an ellipsis, and hovering shows the full name

#### Scenario: Distinguish a gRPC draft
- **WHEN** a folder contains HTTP, WebSocket and gRPC requests
- **THEN** the gRPC row displays a gRPC label and opens the dedicated client
