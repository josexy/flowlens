# Spec Delta

## ADDED Requirements

### Requirement: Consistent gRPC history snapshots
A periodic or final save SHALL bound each side to its captured prefix. Only complete frames contained in that prefix SHALL appear as messages.

#### Scenario: Save while both directions grow
- **WHEN** a periodic save overlaps a partial request, a complete response and subsequent incoming data
- **THEN** the saved snapshot contains only the bytes it acquired and its message counts reflect only complete messages
- **AND** a subsequent save includes later completed messages once without fabricating an ending for the earlier snapshot

#### Scenario: Interrupted replacement
- **WHEN** the application exits during replacement or the history write rolls back
- **THEN** recovery exposes only the committed pair using ordinary HBIN recovery
- **AND** no observation referencing data outside either saved body can be opened

### Requirement: Bounded gRPC history access and cleanup
Browsing SHALL identify native RPCs and available RPC codes without loading bodies, complete trailer arrays, definitions or message lists. Opening the gRPC Body view SHALL read only the selected call with bounded working memory and cancellation. Temporary message pages SHALL be released with the reader.

#### Scenario: Large retained conversation
- **WHEN** a long call moves from live memory to spill storage and is later saved
- **THEN** its per-direction order and exact message bytes remain available through both transitions
- **AND** a user can inspect a late message without retaining the complete decompressed conversation in memory

#### Scenario: Release readers on deletion
- **WHEN** an individual deletion, retention pass or Clear Cache and History successfully removes a history
- **THEN** its temporary readers and pages are released without deleting the Proto Library

### Requirement: Portable gRPC bodies
The `.hbin` and `.hidx` pair SHALL preserve both captured bodies and ordered metadata without message timestamps, interleaving, schema selections, descriptors, or decoded JSON. Opening a saved RPC SHALL rebuild both lists from those bodies.

#### Scenario: Reopen or move a recording
- **WHEN** two requests A and B and two responses X and Y are recorded and the pair is reopened locally or elsewhere
- **THEN** the request pane shows A and B and the response pane shows X and Y, each numbered from one
- **AND** no cross-direction order or message times are inferred, and the current Proto Library supplies any match

#### Scenario: Export a recorded stream
- **WHEN** the user exports traffic to HAR or exports a body
- **THEN** existing byte, ordering, redaction and missing-body rules apply without adding library paths, descriptors or decoded fields
- **AND** a binary Protobuf body is outside existing HAR field redaction
