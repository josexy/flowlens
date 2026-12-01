# Spec Delta

## MODIFIED Requirements

### Requirement: Pause recording independently of forwarding
Pausing recording SHALL stop admission of new captured exchanges without stopping or reconfiguring the proxy, changing system proxy settings, or interrupting client forwarding. Existing records SHALL remain readable, savable, and exportable. Resuming SHALL admit new exchanges in the same capture session without recovering traffic skipped during the pause.

#### Scenario: HTTP and HTTPS during a pause
- **WHEN** new HTTP or HTTPS requests use the paused proxy, including requests on an existing keep-alive connection
- **THEN** requests and responses are forwarded using the existing TLS, upstream, rewrite, breakpoint, and live-option settings without creating traffic records, captured bodies, capture metrics, or record attribution

#### Scenario: New WebSocket or TCP connection during a pause
- **WHEN** a new WebSocket or raw TCP tunnel is admitted while paused
- **THEN** traffic continues to forward without a capture record, and resuming does not start recording that already-admitted connection

#### Scenario: Exchanges admitted before pausing
- **WHEN** recording is paused with already-captured HTTP requests, SSE responses, or WebSocket connections in progress
- **THEN** those exchanges continue forwarding and recording through completion with their original metrics and body semantics

#### Scenario: Concurrent pause and admission
- **WHEN** pause or resume overlaps admission of a new exchange
- **THEN** that exchange receives exactly one admission decision and cannot appear later as a partial or resurrected record

## ADDED Requirements

### Requirement: Paused breakpoint traffic state
Live captured exchanges paused at a breakpoint SHALL display a paused status in the traffic table, clear that state when resumed or terminated, remain isolated by capture generation, and offer a row action to focus the corresponding item in the Breakpoints Executor window.

#### Scenario: Live row shows and clears paused state
- **WHEN** a recorded exchange pauses at a request or response breakpoint and is later executed
- **THEN** the traffic table row shows a Paused indicator while waiting, clears it upon resume, and keeps its hold until final transfer completion or failure

#### Scenario: Focusing a paused row opens the executor
- **WHEN** the user activates the jump-to-breakpoint action on a paused traffic row
- **THEN** the Breakpoints Executor window is shown, focused, and selects that exchange's waiting item

#### Scenario: Capture clear or restart isolates entry IDs
- **WHEN** the user clears traffic or restarts capture while an exchange from the previous generation is paused
- **THEN** the paused exchange remains actionable in the Breakpoints Executor without mutating or matching any reused traffic ID in the new capture generation
