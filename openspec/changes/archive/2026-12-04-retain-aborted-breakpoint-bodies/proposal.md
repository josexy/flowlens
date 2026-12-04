# Proposal

## Why

Aborting a breakpoint discards its already-buffered body, preventing inspection of the message that was stopped. Retain eligible completed body snapshots so live details and saved histories remain useful for diagnosis.

## What Changes

- Retain the effective body on Abort and Abort All after a breakpoint reaches Waiting, for an admitted and still-current traffic entry.
- Preserve complete bounded decoded payloads, binary payloads, known empty bodies, and raw payloads with unsupported encodings using existing capture semantics. Incomplete, oversized, streaming, or failed-to-decode supported encodings remain unavailable.
- Preserve abort errors, real transport metrics, capture admission/generation rules, and spool cleanup. Never read more network data to retain a body.
- Verify live inspection, history/spill round trips, exports, and cancellation/deletion boundaries.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `breakpoints`: Retain eligible body snapshots when aborting a waiting exchange.
- `traffic-inspection`: Show retained aborted bodies and distinguish them from unavailable bodies.
- `traffic-history`: Permit Body/message exports for terminal exchanges with readable captured bodies, including aborted snapshots; skip missing payloads.

## Impact

Changes are owned by `internal/services/proxy_service`, with regression coverage and affected technical/user documentation. Existing HBIN v3 body records and HAR/traffic export paths are reused; no format migration, dependency, or UI layout change is required. Completion requires exact payload/availability preservation, bounded cleanup, unchanged protocol abort behavior and metrics, and passing affected application tests and OpenSpec validation.
