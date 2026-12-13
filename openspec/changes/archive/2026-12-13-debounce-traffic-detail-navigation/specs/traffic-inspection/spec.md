# Spec Delta

## ADDED Requirements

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

## MODIFIED Requirements

### Requirement: Inspection cache release
Inspection SHALL release obsolete payloads and viewer caches on replacement, removal or close. Live capture MAY keep one disabled view during keyboard navigation until inspection resumes or the table unmounts. History MAY keep one disabled view for up to 180 ms. Clearing or restarting capture SHALL also release hidden derived lists. Late results SHALL NOT restore discarded caches. Reopening details SHALL load the selected record normally and preserve viewing preferences.

#### Scenario: Clearing after inspecting a large response
- **WHEN** the user clears or restarts a capture after inspecting a large response
- **THEN** its body, Raw, formatted, Hex, image, SSE, and WebSocket viewer data and derived lists are released without requiring another frame of that view

#### Scenario: Closing or changing details
- **WHEN** the user closes details, selects another entry, or deletes the selected entry in capture or history
- **THEN** caches of the previous detail are released, except during keyboard navigation or the bounded history transition. Closing keeps row selection, and reopening shows the selected record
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
