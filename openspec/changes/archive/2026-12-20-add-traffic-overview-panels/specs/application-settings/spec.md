# Spec Delta

## ADDED Requirements

### Requirement: Saved traffic overview layout
Capture and History SHALL share the two overview visibility choices, preferred row height and distribution share. Each successful change SHALL survive restart. Missing preferences SHALL default to both panels off, a 200 DIP row and equal shares. Invalid dimensions SHALL fall back independently, preserving valid preferences and existing traffic layouts. A failed save SHALL leave the last committed preferences intact and report the error.

#### Scenario: Upgrade with existing layout
- **WHEN** FlowLens opens settings that contain a horizontal detail layout and custom dividers but no overview preferences
- **THEN** the table and details retain their geometry and neither overview panel is open
- **AND** opening both panels uses the default geometry within the available space

#### Scenario: Remember layout without saving traffic
- **WHEN** the user saves a 240 DIP row and 60% distribution share, closes the timeline and restarts
- **THEN** distribution alone occupies the row in both Capture and History
- **AND** reopening the timeline restores the 60% share when it fits, without restoring any prior session's chart data or filters

#### Scenario: Constrained window
- **WHEN** the available space temporarily shrinks below the preferred dimensions and then grows again
- **THEN** the overview fits the smaller window and restores the saved preference without treating a window resize as a user divider change

#### Scenario: Write failure
- **WHEN** saving a toggle or divider change fails without a subsequent edit
- **THEN** the controls and panels return to the last saved layout with a localized failure notice
- **AND** the table, details and unrelated Settings drafts remain usable and retrying is possible

## MODIFIED Requirements

### Requirement: Concurrent preference preservation
Saving settings SHALL NOT overwrite shortcut, Python runtime, traffic table, traffic detail or traffic overview preferences that were updated elsewhere after the Settings window opened.

#### Scenario: Layout changed while Settings is open
- **WHEN** the user changes the traffic detail layout in the main window and then saves Settings
- **THEN** the newer detail layout is retained

#### Scenario: Overlapping traffic layout changes
- **WHEN** the user changes overview visibility, drags a divider, changes detail orientation and saves an older Settings draft
- **THEN** each latest successfully saved choice survives in the running window and after restart
- **AND** a late save result cannot undo a newer edit or discard unrelated layout values
