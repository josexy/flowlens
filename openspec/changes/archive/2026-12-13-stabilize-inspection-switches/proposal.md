# Proposal

## Why

Frame-by-frame testing shows partial Raw documents, empty body and message panes, extra waits for derived data and a Hex layout based on guessed dimensions. Streaming text can also move when its gutter changes.

## What Changes

- Coordinate live and history row replacements through the visible panes' readiness and one bounded wait.
- Lay out Hex at the measured size before paint. Stabilize line numbers and folding space in the shared code viewer.
- Reuse recent HTTP image previews within a bounded budget across workspace tab switches.

## Capabilities

### Modified Capabilities

- `traffic-inspection` covers presentation, payload lifetime and switching in the shared viewers.

## Impact

Desktop stores, inspection views, HTTP response previews and CodeView are affected. Success means no transient partial content on fast switches, correct first-frame geometry and preserved cancellation, lazy loading and release behavior. No protocol or storage changes.
