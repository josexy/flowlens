# Design

## Context

History already holds one inert view through metadata and payload reads. Live capture releases it when navigation resumes. Both can publish before decoding or parsing finishes. MyGo reports element size after paint.

## Decisions

- The stores own selection, cancellation, live subscriptions and the deadline. The panel resolves incoming tabs separately from displayed tabs. Keep the old panes inert and closable while preparing just the required content. Reuse the existing jobs, decoder slot and parser limits. Accept results on the main thread only for the current input. Dispose of obsolete work on replacement, unmount or close.
- Preserve compatible mounted panes and replace their documents. Release hidden payloads and reset selection on a different record. Separate the normal handoff from forced disposal on timeout or close.
- Use MyGo placement for Hex geometry, with the existing bounded visible rows, byte hit testing and scrolling. Reserve space for line numbers and the fold strip across streaming size changes.
- Bound HTTP preview reuse at the workspace level. Invalidate on response replacement or tab close. Keep original bytes for actions and keep capture, history and part previews scoped to their mounts.

## Risks and verification

Use MyGo tester frames with distinct data to detect stale results and identical data to detect visual changes. Check disabled actions, timeout, hidden owners, light and dark appearance, and existing editor and memory tests.
