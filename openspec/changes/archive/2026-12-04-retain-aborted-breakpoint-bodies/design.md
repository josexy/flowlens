# Design

## Context

See proposal.md for motivation. `runBreakpoints` owns the phase's `breakpointBodyOwner` until its deferred Close. The broker joins readers/validators before returning a resolution, but cancels the reservation context even on an explicit Abort. Body capture currently starts after breakpoint execution; existing traffic-body readers and HBIN v3 already support a readable body independently of failed/unknown transport metrics.

## Goals / Non-Goals

Retain only locally complete bounded snapshots without changing transport, protocol abort behavior, UI layout, or storage format. Do not retain drafts, extend network reads, make interrupted preparation complete, or recover old histories whose bodies were never saved.

## Decisions

- Add retention in the proxy-owned abort branch only for an actual Waiting pause resolved as Abort without a pause error. This also handles Abort All and quit's abort of waiting items; canceled clients/proxy stops keep their existing cancellation paths.
- Use the owner's already-decoded payload when decoding completed, the known empty payload for NoBody, and the complete raw payload for unsupported encodings. Require buffered/available state and the existing size limits. Supported decoding failures and decoded-over-limit bodies stay unavailable; do not mislabel encoded bytes as decoded content or retry decompression.
- Copy through a fixed-size buffer into a detached `capturedBody` using the configured capture-cache threshold, then attach only a complete snapshot. The reader closes before the breakpoint spool owner. This avoids retaining temporary paths or adding reference counting/ownership transfer to the spool library. Copy failures discard the detached capture and are logged without replacing the abort result.
- Retention runs on the existing interceptor goroutine before exchange failure/settlement. It reads only local memory/files and does not use the canceled reservation context. Hold the capture lifecycle and body-cache read guards during bounded copying, validate capture generation/deletion, and check deletion again when attaching under the side's body lock. Respect the existing entry hold so the spiller cannot move it during retention. Never create an entry for unrecorded traffic.
- Keep the effective message already published by rewrites/earlier executed breakpoints. No draft is applied. Publish the terminal failure only after retention, so live details refresh and history dirtiness includes the body. Do not invoke transport completion callbacks or derive wire metrics from snapshot size.
- Reuse all body-view, spill, HBIN, HAR and raw export consumers. No public model/version field is added. Existing binary classification handles unsupported encodings and invalid UTF-8.
- Raw Body/message export previously required completed transport metrics before checking payload availability. Permit terminal failed/canceled states in both service eligibility and desktop menu logic, then use the writer's existing payload-availability check. This also permits already-captured partial bodies of other failed exchanges; pending traffic remains ineligible, and no metrics are changed to make a body exportable.

## Risks / Trade-offs

- Local disk work delays an abort slightly: copy at most 8 MiB, stream through the existing cache, and never wait for the network. Keep cancellation/cleanup ordering and batch behavior under regression tests.
- Delete/clear races can orphan a cached body: validate before copying and under publication locks, clean only the retained phase on failure, and reuse deleted-entry orphan cleanup when needed.
- A supported decoding failure has complete encoded bytes but no complete inspection payload: leave it unavailable rather than introduce new representation semantics.
- Disk cache write failures retain the existing bounded memory fallback; spool-read failures publish no partial replacement. Tests cover these failures and Windows file removal.

## Migration Plan

Existing and new HBIN v1-v3 readers remain compatible. New histories contain ordinary body records for newly aborted eligible exchanges. Reverting the implementation stops future retention without changing readability of already-saved bodies.
