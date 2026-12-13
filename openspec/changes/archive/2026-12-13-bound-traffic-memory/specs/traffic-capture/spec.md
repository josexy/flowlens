## ADDED Requirements

### Requirement: Capture resources under cancellation and storage faults
A failed or canceled upload SHALL release its capture producer and any decoder even if forwarding never reads the body. A per-record cache read fault SHALL allow later settled traffic to spill while keeping the failed record available for retry.

#### Scenario: Cancellation before upload
- **WHEN** proxy shutdown cancels a queued compressed upload
- **THEN** its decoder exits and no body producer prevents the record settling

#### Scenario: Missing message cache
- **WHEN** one WebSocket payload cannot be read
- **THEN** subsequent readable records can leave the memory window and recovery preserves ID order

#### Scenario: Unavailable destination
- **WHEN** the spill store cannot write another record
- **THEN** unwritten entries stay available, the fault is logged and retries back off without delaying shutdown
