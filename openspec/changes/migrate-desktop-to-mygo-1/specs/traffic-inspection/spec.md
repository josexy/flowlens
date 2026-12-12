# Spec Delta

## MODIFIED Requirements

### Requirement: Hex view
The Hex view SHALL show offset, hexadecimal, and text columns with byte-based selection, copy, and export, and keep rendering bounded for large bodies. Additional navigation and layout storage SHALL remain bounded by the visible region and limited working buffers as the body grows. Reflow SHALL preserve selection by byte offset within the same body.

#### Scenario: Selecting bytes
- **WHEN** the user selects a range in the hexadecimal column
- **THEN** the same bytes are highlighted in the text column and copy uses exactly those bytes

#### Scenario: Very large body
- **WHEN** a body of hundreds of megabytes is shown in Hex view
- **THEN** only the visible region is laid out and scrolling stays responsive

#### Scenario: Navigate to the end of a large body
- **WHEN** a user opens a 500 MiB body in Hex, scrolls to the last partial row at a width where one exists, and returns to the start
- **THEN** offsets and displayed bytes match the source at both ends without allocating a navigation entry for every row or copying the complete body for display
- **AND** the amount of row construction stays bounded by the viewport and limited overscan

#### Scenario: Reflow while selecting
- **WHEN** the user selects bytes across two or more rows and a window resize, divider movement or font change alters the number of bytes per row
- **THEN** the selected byte offsets and highlights still agree in the hexadecimal and text columns
- **AND** copying or exporting the same range produces the same result as before reflow

#### Scenario: Replace a body during an interaction
- **WHEN** a different body replaces the selected body while a Hex selection or context menu is active
- **THEN** the previous selection and menu can no longer act on either payload
- **AND** the new body starts with valid offsets and no inherited selection, even when the two bodies have the same length
