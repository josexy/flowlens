## Context
The live service, main-thread store and mounted viewers each retain a different copy or representation. A bounded service batch alone cannot bound the desktop queue.

## Goals / Non-Goals
Keep cancellation, retained windows, exact bytes, selection, export and legacy history compatibility. Avoid a schema migration.

## Decisions
- Finalize abandoned upload observers in FlowLens. Let the service skip per-record failures while throttling persistent write faults.
- Read a selection only on demand. Use cancelable jobs, discard obsolete results before dispatch, bound concurrent work and resnapshot on overflow. Keep editor actions independent.
- Share immutable history data within a scan. Limit cached index storage. Make large message previews lazy and re-read a single payload through its source.
- Incrementally extend response text, retire decoded images on hide and export Hex ranges off the UI thread. Coalesce background page reclamation after bulk release.

## Risks / Trade-offs
A cold message can require a second sequential decode. Prefer full-fidelity action reads and bounded browsing over caching whole sessions. Avoid reclamation on ordinary navigation. No persisted fields or wire formats change.
