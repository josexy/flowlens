# Design

## Context

The panel already accepts a detail source. Current live selection, job names and stream admission belong to one table. History reads load metadata before bodies. Live table recovery covers only the latest 5000 rows.

## Goals / Non-Goals

Preserve the existing protocol viewers and main table behavior. Keep window geometry and layout local. No persistence or transport changes are needed.

## Decisions

- Bind the guarded menu action to an app registry keyed by source lifetime and ID. Focus an existing window for repeat activation. Use a regular secondary MyGo frame so the table remains usable. Give each window its own notifications, parented dialogs, theme scope and independent splitter. Share English and Simplified Chinese labels and the application appearance in both themes.
- Share existing live inspection logic and staged history reads. Dispatch ordered events on the main thread to the matching pinned record even when the table is inactive. Use per-owner runtime jobs for asynchronous reads, discard obsolete results and recover dropped patches from a single authoritative record including spilled entries. Replaying the table snapshot alone loses evicted records.
- Select live payload updates for the union of active readers. Keep one publication per update and the existing queue limits. Share underlying admission when two viewers inspect the same stream. Polling full bodies would multiply storage traffic.
- Explicitly invalidate after deletion or source reset. Stop readers, subscriptions and timers on close and before service shutdown. Separate the registry lifetime from any expired window that remains visible.

## Risks / Trade-offs

- Large concurrent bodies increase memory use. Load only on demand and release unused previews.
- Shared job identifiers or delayed delivery can affect another window. Test simultaneous reads, closing one subscriber and reusing a numeric ID.
- Shrinking a window can hide tabs. Reuse scrollable tab strips, truncate only the displayed address and allow a stacked layout.
