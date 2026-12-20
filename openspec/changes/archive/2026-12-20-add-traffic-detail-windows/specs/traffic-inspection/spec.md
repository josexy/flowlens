## ADDED Requirements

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
