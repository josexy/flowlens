## MODIFIED Requirements

### Requirement: Missing and empty bodies are distinct
The viewer SHALL distinguish an empty body from a body that is unavailable, including retained snapshots from aborted breakpoints.

#### Scenario: Unavailable body
- **WHEN** a body's stored payload is missing
- **THEN** the viewer states that the body is unavailable and does not show it as empty

#### Scenario: Breakpoint abort with a retained body
- **WHEN** an aborted request or response breakpoint retained a complete eligible body snapshot
- **THEN** live inspection and saved history show its exact retained content in the applicable text or binary views, or an empty body for a retained zero-byte snapshot
- **AND** the exchange continues to show its abort error

#### Scenario: Breakpoint abort before body capture
- **WHEN** a request or response breakpoint is aborted without a complete eligible retained snapshot for that phase
- **THEN** both live inspection and the saved history show that body as unavailable
- **AND** any body already captured for the other phase remains available

#### Scenario: Completed empty body
- **WHEN** a message completes with an observed body size of zero and no captured payload
- **THEN** both live inspection and the saved history show an empty body rather than an unavailable body
