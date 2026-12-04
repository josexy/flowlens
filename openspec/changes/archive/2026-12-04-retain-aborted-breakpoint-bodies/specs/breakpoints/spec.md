## ADDED Requirements

### Requirement: Retained bodies after breakpoint abort
Abort and Abort All SHALL retain eligible complete body snapshots of waiting, recorded exchanges for live inspection, history, and exports. Retention SHALL use the current effective message, preserve abort failures and transport metrics, respect capture lifetime and body limits, and never read additional network data.

#### Scenario: Aborting a buffered request or response
- **WHEN** a waiting request or response with a fully buffered body within the 8 MiB encoded and decoded limits is aborted
- **THEN** its complete decoded body remains available after breakpoint resources close, including empty and binary bodies, in live inspection, spilled capture, saved history, and exports
- **AND** the other phase's captured body, the abort error, and observed transport metrics are preserved without fabricated completion or sent-byte counts

#### Scenario: Only committed edits are retained
- **WHEN** an exchange has earlier rewrite or executed breakpoint edits and the user aborts at a later breakpoint with unexecuted draft edits
- **THEN** the retained body and message headers describe the effective message received by that later breakpoint, excluding its unexecuted draft

#### Scenario: Encodings and unavailable snapshots
- **WHEN** a body was completely decoded within limits or has an unsupported encoding with a complete bounded encoded payload
- **THEN** retention stores the decoded bytes in the first case and the original encoded bytes as binary in the second
- **WHEN** the body is streaming, oversized, incompletely pre-read, or cannot be completely decoded using a supported encoding
- **THEN** its body remains unavailable, without extending pre-reading or turning a prefix into a complete body

#### Scenario: Capture admission and lifetime
- **WHEN** recording was paused on admission, or the traffic entry was deleted, cleared, or belongs to an earlier capture generation before retention publishes
- **THEN** abort retention creates no traffic or body record and cannot resurrect discarded data

#### Scenario: Preparation cancellation and shutdown
- **WHEN** cancellation or an abort interrupts preparation before Waiting, or a client disconnect or proxy stop cancels the exchange
- **THEN** existing cancellation and temporary-file cleanup complete without trying to retain incomplete data
- **WHEN** shutdown aborts an already-waiting eligible exchange
- **THEN** bounded local retention completes before its owner is released and final history saving occurs

#### Scenario: Retention failure and batch cleanup
- **WHEN** opening or copying a snapshot fails, or Abort All resolves multiple waiting exchanges
- **THEN** every exchange still aborts, failed copies are not published as complete bodies, and temporary readers and files are released on all platforms including Windows
- **AND** successful copies use bounded buffers and the existing capture cache threshold rather than loading all bodies into new byte arrays
