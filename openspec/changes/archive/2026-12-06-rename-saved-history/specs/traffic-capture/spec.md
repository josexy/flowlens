# Spec Delta

## MODIFIED Requirements

### Requirement: Capture session management
The capture workspace SHALL let the user clear traffic, rename the active capture session, and restart capture with Save and Restart or Discard and Restart when records exist.

The Capture workspace tab's context menu SHALL place Save first, followed by a separator before the close actions. Save SHALL invoke the existing Save and Restart operation directly and SHALL be disabled when the session is empty or a capture restart is in progress.

#### Scenario: Restart with records
- **WHEN** the user restarts capture while the session has records
- **THEN** FlowLens asks whether to save or discard them before starting a new session

#### Scenario: Save from the Capture tab
- **WHEN** the user chooses Save from the Capture workspace tab's context menu
- **THEN** FlowLens saves the current session to History and starts a new capture session without asking whether to discard it
- **AND** a failed save reports the existing restart error and preserves the current session

#### Scenario: Renaming the active capture session
- **WHEN** the user chooses Rename from the live capture item's context menu, enters a new name, and saves
- **THEN** the live capture item displays the trimmed name and carries it into the saved history when persisted
- **AND** saving an empty or whitespace-only name clears the custom name and restores the default Capture label
