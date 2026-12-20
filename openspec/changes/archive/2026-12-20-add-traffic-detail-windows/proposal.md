# Proposal

## Why

Selecting another row replaces the current inspector. Users need to compare exchanges and keep watching a stream while browsing other records.

## What Changes

- Add View in new window beside View for single live and history rows.
- Deduplicate windows by source and record, allow concurrent inspectors and isolate their tabs, layout, work and subscriptions.
- Keep live windows current through navigation and table eviction. Release removed sources and close all readers on shutdown.

## Capabilities

### New Capabilities

### Modified Capabilities

- `traffic-capture` provides the single-row action.
- `traffic-inspection` defines independent window content, concurrent streaming and source lifetime.

## Impact

Changes affect the desktop inspector, stores, window wiring, proxy live update selection, translations and documentation. No new dependencies, file formats or persisted settings are needed. Acceptance includes concurrent streams, same-record reuse, navigation, late events and resource release.
