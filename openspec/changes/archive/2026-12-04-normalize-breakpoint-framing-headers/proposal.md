# Proposal

## Why

Disabling or deleting `Content-Length` in the breakpoint executor currently prevents Execute with `Content-Length is managed by the transport`, even though the backend already owns message framing. The backend should normalize these edits so users can edit a paused message without manually maintaining transport metadata.

## What Changes

- Make the proxy service authoritative for the presence and values of `Content-Length`, `Transfer-Encoding`, and `Trailer` in both request and response breakpoint decisions. Syntactically valid additions, changes, duplicate rows, disabling, deletion, and clearing these draft headers no longer fail because they are transport-managed.
- When the body and its framing semantics are unchanged, ignore submitted values for these three names and preserve the effective message's existing framing, including absence of a header, unknown lengths, and actual trailers. Managed-header edits alone must not read, replace, or re-encode the body.
- When the body is replaced, re-encoded, or removed by a status transition, reuse existing normalization: compute the final encoded length where appropriate, synchronize the transport state, and retain the existing body-replacement cleanup policy for old validators and trailers.
- Normalize a submitted `Transfer-Encoding` away on HTTP/2 before protocol-specific validation; retain ordinary header syntax, pseudo-header, `Host`, and other HTTP/2 header restrictions.
- Keep the executor's current editable rows. Align its HTTP/2 name feedback with backend normalization and add a short English/Chinese explanation that these three headers are handled automatically when sending. Later pauses and captured traffic show the effective message rather than ignored draft values.
- Update the breakpoint specification, technical reference, and user guide. Cover request/response behavior on HTTP/1.1 and HTTP/2, streaming and bodyless cases, ordering, retries, and actual transmission with existing test fixtures.

Completion requires successful execution after disabling a captured `Content-Length`, correct lengths after body replacement or re-encoding, preserved streaming/trailer behavior when the body is unchanged, and continued rejection of unrelated invalid edits. Frontend feedback and documentation must describe the same contract.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `breakpoints`: Backend-owned normalization of transport framing headers, compatible handling of unchanged and replaced bodies, and executor feedback for automatically handled headers.

## Impact

- Backend: `internal/services/proxy_service/breakpoint_validation.go`, the application of prepared decisions in `breakpoint.go`, and nearby tests. Reuse `rewrittenBodyFields` and existing body/status paths rather than changing the shared rewrite policy.
- Desktop: `internal/desktop/breakpointwindow/view.go`, its tests, and decision-submission coverage in `internal/desktop/store/breakpoint_test.go`; localized copy in both catalogs and generated accessors.
- Documentation: `docs/technical/http-breakpoints.md` and the Breakpoints section of `docs/user-guide.md`.
- No dependency, database, HBIN, HAR, broker protocol, or persisted rule changes. Request Editor, resend, Python hooks, and rewrite rules retain their existing contracts.
- This change does not add raw framing control, trailer editing, or a new policy for preserving selected trailers after body replacement. Existing cleanup on body replacement is retained; unchanged messages keep their actual trailers.
