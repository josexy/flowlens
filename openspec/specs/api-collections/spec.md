# api-collections Specification

## Purpose
Defines how API Collections organize, save, and reopen HTTP, WebSocket, and gRPC drafts.

## Requirements

### Requirement: Collection tree
The API Collections section SHALL show folders and saved requests in a tree that can be refreshed and expanded or collapsed entirely, and opening a saved request SHALL open it in a workspace tab.

#### Scenario: Empty collection
- **WHEN** no requests have been saved
- **THEN** an empty state is shown

#### Scenario: Load failure
- **WHEN** the collection cannot be loaded
- **THEN** an error message is shown and no partial tree is presented as complete

#### Scenario: Switching to a saved request tab
- **WHEN** a linked request tab becomes active by click, shortcut or closing another tab
- **THEN** the collection tree reveals and selects the request by its saved ID
- **AND** switching to a tab without a linked request leaves the selection unchanged

### Requirement: Tree management
The user SHALL be able to create folders and child folders, rename items, copy requests, move items by dragging or to the root, and delete items after confirmation.

#### Scenario: Copying a saved request
- **WHEN** the user copies a saved request
- **THEN** the tree selects the copy and the workspace activates a new tab linked to it
- **AND** the copy uses the saved request while any unsaved edits stay in the original tab

#### Scenario: Navigating during a copy
- **WHEN** the user selects another node or switches tabs before the copy finishes
- **THEN** the copy appears in the tree without changing the user's new selection or active tab

#### Scenario: Deleting a folder
- **WHEN** the user confirms deleting a folder
- **THEN** the folder and everything inside it are removed

#### Scenario: Moving a folder into itself
- **WHEN** the user drags a folder into one of its own descendants
- **THEN** the move is rejected and the tree is unchanged

#### Scenario: Multi-select delete
- **WHEN** the user enables multi-select, selects several items, and confirms delete
- **THEN** the selected items are removed in one operation

### Requirement: Saving requests
Editor tabs SHALL be savable into a chosen folder from the tab context menu, and saving a tab linked to a collection entry SHALL update that entry.

#### Scenario: Saving a new request
- **WHEN** the user saves an unsaved tab with a name and destination folder
- **THEN** the request appears in the tree and the tab becomes linked to it

#### Scenario: Browsing save destinations
- **WHEN** the user opens the save dialog
- **THEN** the tree shows only folders, reveals the last chosen folder if it still exists, and shows a trailing chevron only for folders with subfolders
- **AND** clicking a folder chooses it and toggles its subfolders, while clicking its chevron changes only expansion
- **AND** moving keyboard focus leaves the destination unchanged until the user presses Enter or Space

#### Scenario: Saving a linked tab
- **WHEN** the user presses Save on a linked tab with changes
- **THEN** the existing entry is updated without a save dialog

#### Scenario: No folders exist
- **WHEN** the user saves a request and a folder is required
- **THEN** the user is asked to create a folder first

### Requirement: Request round trip
HTTP and WebSocket drafts SHALL preserve the URL, query, ordered headers, proxy, timeout, TLS verification, and TLS profile. HTTP drafts SHALL also retain the protocol, redirect limit, HTTP/2 fingerprint, body, and current-request script source. WebSocket drafts SHALL retain the message type and text or file.

#### Scenario: Reopening a saved request
- **WHEN** the user opens a saved HTTP or WebSocket request
- **THEN** all saved fields are restored and HTTP script switches default to off

#### Scenario: Older saved request
- **WHEN** a request saved before a setting existed is opened
- **THEN** that setting uses its default value

### Requirement: Managed body files
Bodies saved with a collection entry SHALL be stored in managed files that stay consistent with the database.

#### Scenario: Failed save
- **WHEN** saving a request fails after its body file was written
- **THEN** the database is unchanged and the unreferenced file is removed

#### Scenario: Deleting a request
- **WHEN** a saved request with a managed body file is deleted
- **THEN** its managed file is removed and files of other requests remain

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

### Requirement: Collection row dragging and feedback
In normal mode, users SHALL be able to drag a folder or request directly from its row without a separate handle. Multi-select mode SHALL disable dragging. While dragging, the source row SHALL be dimmed to half opacity. A valid target folder SHALL show a primary tint and ring. Move to Root SHALL appear as a dashed drop zone at the top of the tree.

#### Scenario: Clicking a request
- **WHEN** the user presses and releases on a request name without crossing the drag threshold
- **THEN** the request opens and no drag begins

#### Scenario: Dragging a node
- **WHEN** the user drags a node by its name or icon onto a valid folder
- **THEN** the node moves once without activating the source row

#### Scenario: Canceling a drag
- **WHEN** the user cancels a drag or releases outside a valid target
- **THEN** the node stays in its original folder and the source row does not activate

#### Scenario: Moving to the root
- **WHEN** the user drags a nested folder onto the Move to Root zone
- **THEN** the zone is highlighted, and releasing moves the folder to the top level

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
