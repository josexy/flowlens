# Proposal

## Why

Moving through traffic with the arrow keys currently replaces the open panes and starts a read for every row. Large payloads make the discarded work expensive, and intermediate views flash by.

## What Changes

- Keep native selection, scrolling, counts and row actions immediate in live capture and history.
- Wait 120 ms after the last Up or Down selection change before inspecting the new row. Keep the panel stable and prevent interaction with outdated content.
- Preserve immediate pointer selection, explicit opening and closing, and cleanup on source changes.

## Capabilities

### Modified Capabilities

- `traffic-inspection` gains timing and cancellation rules for keyboard navigation.

## Impact

The desktop table, detail stores and viewer coordinate the delay. The test for success is a burst with one final inspection and no reads for intermediate rows. Capture, storage formats and service APIs stay unchanged.
