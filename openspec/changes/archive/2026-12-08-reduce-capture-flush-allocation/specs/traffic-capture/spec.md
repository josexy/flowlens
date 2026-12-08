# Spec Delta

## ADDED Requirements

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
