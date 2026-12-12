# Spec Delta

## ADDED Requirements

### Requirement: Row actions retain their source and scope
A pending row action SHALL stay bound to the original live capture or saved session and the intended row identities. Before starting the action, FlowLens SHALL reject an obsolete source or target. An empty or invalidated selection SHALL NOT become a whole-source action. Explicit whole-source exports SHALL remain available through their own controls.

#### Scenario: Same IDs in a different source
- **WHEN** a row menu is opened on one history and a different history containing the same numeric IDs replaces it
- **THEN** an old menu action cannot inspect, resend, edit, delete or export records from the replacement history
- **AND** the new history starts with no inherited row selection, active row or open detail

#### Scenario: Last selected row leaves the result
- **WHEN** filtering, eviction, deletion or reset removes the last selected row before a selected-row export is invoked
- **THEN** the displayed selected count becomes zero and the previous selected-row action cannot start a writer or prompt for a destination
- **AND** an explicit whole-source export retains its usual scope

#### Scenario: Selection shrinks
- **WHEN** one selected row leaves a multi-selection while its menu is open
- **THEN** the selection count, active record, inspection and available actions reflect only surviving rows
- **AND** a stale action for the earlier group is dismissed or disabled until a valid target is presented

#### Scenario: Patch under the same identity
- **WHEN** a selected exchange receives a newer revision that changes action availability without changing its position
- **THEN** the row and its actions use the latest applicable state, including whether a body is still unavailable
- **AND** its selection and reading position survive and a closed detail remains closed

#### Scenario: Source changes after export starts
- **WHEN** a live selected-row export is awaiting a destination and the capture is cleared or restarted
- **THEN** the export cannot resolve the original IDs against the replacement capture
- **AND** cancellation or rejection leaves any existing destination intact
