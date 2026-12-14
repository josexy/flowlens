# Tasks

## 1. Definitions and storage

- [x] 1.1 Compile offline sources and explicit reflection results. Validate dependency closure, roots, limits, cancellation, and private type resolution.
- [x] 1.2 Persist one definition per set. Test reopening local and reflected definitions, binding stability, rollback, concurrent edits, and refresh during an invocation.
- [x] 1.3 Implement endpoint and method matching. Exercise scope precedence, ambiguity, disabled sets, missing methods, and unbound fallback.

## 2. Capture and history

- [x] 2.1 Classify native calls before breakpoint admission. Test media subtypes, gRPC-Web exclusion, catch-all rules, HTTP filters, and compact versus full status.
- [x] 2.2 Track complete frames per direction. Test split and malformed prefixes, empty and unavailable bodies, mixed compression, cancellation, queue pressure, pause, deletion, and stale generations.
- [x] 2.3 Bound periodic saves, preserve HBIN bytes through spill and rollback, and rebuild message pages from the saved bodies. Verify reader cleanup and the million-message fixture.

## 3. Client and desktop

- [x] 3.1 Route all four RPC shapes through direct and proxied connections. Test TLS, metadata, gzip, deadlines, partial results, half-close, cancellation, and reflection authorization.
- [x] 3.2 Implement standalone and captured drafts, template insertion, API Collection operations, and the optional New gRPC Request shortcut. Verify missing definitions and unknown-field confirmation.
- [x] 3.3 Share the library and directional message viewer. Exercise automatic rematching, inline previews, original frame export, list selection, keyboard navigation, and theme and locale changes.
- [x] 3.4 Reconcile dropped progress, reject stale operation results, and shut down during an active save, discovery, and bidirectional call.
- [x] 3.5 Keep draft controls and navigation available during calls. Verify the active destination, sends by shortcut, protection of previous results, and the next invocation with edited settings.
- [x] 3.6 Give discovery its own cancellation and error handling. Update the user guide and both languages. Verify that failure, cancellation, edits, and tab switches leave the stream running.

## 4. Acceptance

- [x] 4.1 Run `task verify` and the [integration, race, stress, and render checks](verification.md). Record the platform and limits of runtime verification.
- [x] 4.2 Compare the implementation and acceptance evidence with all nine capability deltas. Run `openspec validate add-grpc-support --strict --no-interactive` before archiving and `openspec validate --specs --strict --no-interactive` after synchronization.
