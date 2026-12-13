## ADDED Requirements

### Requirement: Demand-driven inspection
Live inspection SHALL load payloads only for visible body-dependent panes. Hidden or obsolete inspection SHALL retire its work and subscriptions. Pending increments SHALL have both byte and count limits, with a coalesced snapshot on loss. Inspection SHALL preserve exact complete action data.

#### Scenario: Leaving a live stream
- **WHEN** the user switches to history during a live stream
- **THEN** hidden detail stops accumulating bytes and returning to the stream refreshes the selected snapshot

#### Scenario: Slow or failed read
- **WHEN** increments would exceed 512 queued updates or 4 MiB of queued payload during a live read
- **THEN** the desktop drops queued increments and requests one follow-up snapshot, with at most one live inspection read in progress

#### Scenario: Missing snapshot
- **WHEN** a live body read fails
- **THEN** the subscription and any waiting increments are released and reopening the body starts a fresh read

#### Scenario: Large inspection
- **WHEN** inspecting a large message, streaming raw response or raster preview
- **THEN** the list can defer message bytes until opened, unchanged response prefixes are reused and leaving the preview releases its decoded pixels

#### Scenario: Deferred data
- **WHEN** the user opens a message from a preview or saves a scaled image
- **THEN** the action uses the original bytes, including binary payloads from older supported histories, and a canceled read cannot reopen an obsolete dialog

#### Scenario: Canceled Hex export
- **WHEN** the user cancels the save dialog
- **THEN** the interface does not materialize a copy of the selected range
