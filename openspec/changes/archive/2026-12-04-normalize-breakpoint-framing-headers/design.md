# Design

## Context

See [proposal.md](proposal.md) for the problem and [the breakpoint delta](specs/breakpoints/spec.md) for acceptance behavior.

`BreakpointMessageDraft.Decision` submits only enabled nonblank header rows. `effectiveHTTPMessage.validate` in `breakpoint_validation.go` currently validates them, builds an ordered replacement, and rejects differences in the three framing fields before deciding whether `Content-Encoding` requires re-encoding. This causes deletion to fail and can also reject edits that the later body path could normalize.

Body replacements already use `rewrittenBodyFields`, and `effectiveHTTPMessage.apply` updates `ContentLength`, clears `TransferEncoding` and `Trailer`, and clears request `GetBody`. Bodyless status transitions have separate existing handling. `rewriteResult.block()` retains HPACK sensitivity; capture and subsequent pauses use the resulting effective message. These existing owners remain authoritative.

The technical reference currently describes transport ownership as a restriction on edits, and the request-header scenario rejects all HTTP/2 connection-specific draft fields. This change deliberately narrows that rejection for managed `Transfer-Encoding`; it does not allow that field onto an HTTP/2 connection. The executor's `validHeaderName` currently flags it and needs matching feedback.

## Goals / Non-Goals

**Goals:**

- Normalize at the backend decision boundary, covering direct broker callers as well as the desktop executor.
- Preserve unchanged streams, original framing, actual trailers, and ordered metadata without reading additional body bytes.
- Make framing changes and their internal transport state commit together through the existing prepared-decision lifecycle.

**Non-Goals:**

- No new transport implementation, raw/malformed-request mode, public API, or storage fields.
- No automatic management of `Content-Type`, `Content-Encoding`, `Host`, or `TE` beyond their existing rules. `TE` and `Transfer-Encoding` are different fields.
- No selective preservation or recomputation of application trailers after body replacement. The established cleanup policy remains; changing it would need a separate behavioral design.

## Decisions

### 1. Normalize managed fields inside proxy validation

Keep a small case-insensitive classifier and ordered normalization helper in the proxy service's breakpoint code. Names must still satisfy ordinary header-name syntax; do not trim invalid names into valid ones. Keep `Decision` and `PreparedDecision` interfaces unchanged.

The validation sequence becomes:

1. Validate method, path, query, status, and the syntax of every submitted header, including managed fields. CR/LF injection and pseudo-headers remain errors.
2. Apply protocol and authority restrictions to submitted unmanaged fields. Managed values such as a nonnumeric length or `Transfer-Encoding: chunked` on HTTP/2 are discarded as draft framing input, not evaluated as outgoing framing.
3. Merge the edited unmanaged fields with authoritative framing from the current effective message. The baseline includes earlier committed rewrites/breakpoints, never the original client snapshot if it has been superseded.
4. Evaluate the final ordinary headers, body replacement/re-encoding, and status transitions using the existing paths. These paths supersede preserved framing when they actually change the entity.
5. Validate final framing/layout and head size, derive effective change flags, and return a detached prepared decision. Apply it only if broker resolution still owns the pause.

This preserves early rejection of invalid ordinary headers before opening replacement files. It also removes the old managed-field equality rejection before re-encoding. The final message, including its outgoing protocol restrictions, is still validated.

**Alternatives considered:** Disabling UI controls cannot protect direct backend callers. Merely removing the rejection can leave ordered headers inconsistent with `ContentLength`, `TransferEncoding`, and `Trailer`. Rebuilding every message from buffered size would break streams and representation lengths.

### 2. Preserve unchanged framing as ordered data

Discard all submitted occurrences of the three managed names and restore their original effective occurrences, including their absence. Do not deduplicate, sort, canonicalize, or convert ordered fields to a map for normalization.

Use the original ordinary-header layout as a skeleton: retain managed slots, fill other slots in order from the submitted unmanaged sequence, omit unfilled ordinary slots, and append any extra unmanaged fields after the skeleton. Leave the existing internal pseudo-header handling intact. This provides deterministic placement, preserves the relative order of submitted ordinary fields, and reproduces the exact original layout when only managed rows were changed. Retain sensitivity through `rewriteResult.block()` and keep truncation/order-availability flags.

With no actual body change, leave `ContentLength`, `TransferEncoding`, the body reader, and actual trailer storage untouched. Preserve unknown length as unknown; neither buffered prefixes nor decoded body sizes are authoritative replacements. A decision that only changes ignored rows should produce no effective message change.

**Alternative considered:** Appending all restored fields at the end is simpler but would change header order on the original reported action. Converting an unchanged chunked message to a known-length message would also unnecessarily change trailer delivery.

### 3. Reuse the existing entity and status normalization

After the merge, existing body paths decide whether the body truly changes:

| Case | Result |
| --- | --- |
| Unchanged body and framing semantics | Preserve effective framing and actual trailers, including unknown-length streams |
| Text/File replacement or supported re-encoding | Use encoded replacement size and the existing `rewrittenBodyFields` cleanup |
| None replacing a nonempty body | Send an unencoded empty body with length zero under the existing contract |
| Original HEAD/304 with unchanged status/body | Preserve representation length or its absence |
| Transition to 204/304 | Remove body and framing using the existing bodyless transition |
| Non-HEAD transition from 204/304 to a body-bearing status | Start empty unless a valid replacement is supplied |

For replacements, continue clearing old trailer declarations and actual trailer values together, plus the existing validators/digests/range metadata. This is an existing conservative application policy: not every application trailer necessarily becomes invalid, but preserving selected fields safely is outside this change. Edits limited to the three managed fields never invoke that cleanup; a `Content-Encoding` edit that re-encodes the body still does.

For HTTP/1.1, choosing fixed-length framing means not also transmitting `Transfer-Encoding`; for HTTP/2, no `Transfer-Encoding` is transmitted. Trailer delivery remains protocol-specific when preserving an unchanged stream. References: [RFC 9112 section 6.2](https://www.rfc-editor.org/rfc/rfc9112.html#section-6.2), [RFC 9113 section 8.2.2](https://www.rfc-editor.org/rfc/rfc9113.html#section-8.2.2), and [RFC 9110 section 8.6](https://www.rfc-editor.org/rfc/rfc9110.html#section-8.6).

**Alternative considered:** Keeping an arbitrary user length or trailer declaration would make the backend accept metadata it cannot fulfill. Selectively retaining unrelated trailers after replacement would expand the existing protocol contract and requires decisions this change does not need.

### 4. Keep submission, lifetime, and capture ownership intact

The store continues submitting its draft without restoring managed rows itself. `runtime.Run` and the broker keep their current background work, main-thread completion, cancellation, and stale-result guards. Normalization is local to detached preparation; it adds no worker, I/O, persistent state, or cached UI elements. Existing body spools remain responsible for reader ownership and cleanup on errors, cancellation, abort, and shutdown.

Calculate `changed` from normalized effective fields, not the discarded draft. Subsequent breakpoint snapshots and existing capture updates receive that effective result. Do not manufacture body sizes, completion times, or new capture entries; transport events remain authoritative. Existing history/HAR consumers need no schema changes.

### 5. Align executor feedback without changing the editing model

Keep add, edit, toggle, delete, clear, and restore behavior in the current table. Remove only the HTTP/2 draft-name rejection of managed `Transfer-Encoding` in `validHeaderName`; retain syntax checks and rejection of `Connection`, `Keep-Alive`, `Proxy-Connection`, and `Upgrade` there. Backend tests establish that the draft acceptance never permits forbidden wire output.

Add a single wrapping, muted hint in the header pane using existing MyGo/nui text sizing and theme conventions. Proposed copy:

- English: `Content-Length, Transfer-Encoding, and Trailer are handled automatically when sending.`
- Simplified Chinese: `Content-Length、Transfer-Encoding 和 Trailer 在发送时自动处理。`

Use matching locale keys with no placeholders and regenerate accessors. The hint appears in both phases and both themes, adds no focus target or overlay, and does not change body-loading, busy, error, or restore behavior. Reuse the executor render suite to check narrow layouts and both locales. Do not add a success toast or silently rewrite the draft while the user edits.

**Alternative considered:** A read-only row redesign introduces new control states without improving backend correctness. Omitting all explanation would leave users expecting a disabled managed row to be absent on the wire.

## Risks / Trade-offs

- Ignored edits can surprise users -> Provide the short hint and document that effective capture/later pauses reflect the transmitted result.
- Trailer loss on unchanged streams -> Never set body-change flags for ignored edits; verify actual HTTP/1.1 and HTTP/2 trailer delivery, including a stream whose tail arrives only after Execute.
- Header order or sensitivity regression -> Use ordered slices and existing layout metadata; test managed-only changes, interleaved fields, duplicate ordinary fields, and mixed ordinary edits.
- Hidden broad validation relaxation -> Keep raw syntax checks and the existing unmanaged-field restrictions; verify CR/LF, pseudo-headers, invalid Host, and HTTP/2 Connection/TE errors still leave the pause retryable.
- Partial commit or leaked replacement spool -> Retain detached validation and broker cancellation ownership; reuse atomicity and spool-cleanup coverage.
- Old trailer values are discarded on replacement -> Explicitly retain and document the current behavior rather than introducing a new selective-trailer policy implicitly.

## Migration Plan

No data migration or dependency upgrade is required. Land backend normalization, the aligned hint/feedback, documentation, and regression coverage together. Use existing proxy integration fixtures to verify what is sent on both protocols, then validate the change before implementation completion. Rollback reverts this change and restores the previous managed-header rejection; stored traffic and rules remain readable. Archive only after implementation and its checks have completed.
