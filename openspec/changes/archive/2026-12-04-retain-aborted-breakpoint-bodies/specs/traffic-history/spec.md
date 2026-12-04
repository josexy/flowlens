## MODIFIED Requirements

### Requirement: Traffic export
Capture and history menus SHALL export entries as CSV and HAR, and row menus SHALL also export Request, Request Headers, Request Body, Response, Response Headers, Response Body, and Request + Response.

#### Scenario: Exporting selected entries as HAR
- **WHEN** the user exports selected entries as HAR
- **THEN** a destination is requested, entries are written in ID order, and the result reports exported, skipped, and missing-body counts

#### Scenario: Interrupted export
- **WHEN** an export fails while writing
- **THEN** any existing file at the destination remains intact

#### Scenario: Format unavailable for the selection
- **WHEN** no selected entry has the metadata or terminal state required for the chosen format, such as a response body on an exchange that failed before receiving response headers
- **THEN** that format is shown as unavailable

#### Scenario: Export scope is stable during capture
- **WHEN** new traffic arrives during an export
- **THEN** only the entries chosen when the export began are written

## ADDED Requirements

### Requirement: Export retained bodies of terminal exchanges
Body and message export SHALL accept completed, failed, and canceled messages with valid message metadata and readable captured payloads, including retained breakpoint snapshots. Payload exports SHALL preserve captured bytes independently of transport success; pending messages SHALL remain ineligible, and missing payloads SHALL be skipped and counted.

#### Scenario: Aborted message has a retained body
- **WHEN** a user exports an aborted request or response whose body was retained
- **THEN** the matching Body/message export is offered and writes the retained content without changing its failure state or fabricating metrics

#### Scenario: Failed message has no readable body
- **WHEN** a terminal message passes the metadata check but its body is missing when export reads it
- **THEN** the writer skips the entry and reports it in the skipped count

#### Scenario: Pending and partial captured messages
- **WHEN** a message is still pending
- **THEN** Body/message export remains unavailable
- **WHEN** a failed or canceled message has readable partial captured bytes
- **THEN** Body/message export writes those captured bytes without claiming successful transport completion
