# Design

## Context

See proposal.md for motivation. The update controller owns revisions and one active operation; setting_service already imports app_service, so the reverse dependency is forbidden.

## Goals / Non-Goals

Keep check state authoritative, preserve user-visible releases on transient failure, and ensure timers and callbacks finish before service shutdown. Installation, signatures, restart guards, networking transports, and shortcuts retain their existing behavior.

## Decisions

- Store UpdateConfig as an additive SQLite section. Clone and normalize it with other settings; serialize timestamp writes with full saves and publish only after persistence. Preserve the timestamp when merging a stale draft.
- Mark check operations as silent until promoted under the controller mutex. Silent failures retain snapshots; success emits available or clears a superseded release quietly. Starting an installation cancels an in-flight silent check before proceeding. Record successful checks outside the state lock and retain the engine's cached install target on failed checks.
- AppService owns a scheduler with an injectable clock/timer and a wake channel. Reconfiguration cancels timers and recalculates from the latest success; completed scheduled attempts anchor the next full interval even on failure. Disable cancels only silent operations. Shutdown stops scheduling and waits for all controller work, including persistence callbacks.
- Bridge initial preferences and successful timestamps in internal/app. A settings-store callback applies saved preferences from its existing background save job; no UI context or state crosses threads.
- Use nui switch/select controls in General, matching English and Chinese labels, no hints, and existing draft/save behavior. The available status button is 24×24 with a primary-colored download icon, a green top-right notification dot with a background ring, and version-aware accessible label and tooltip. The dot ignores input and is hidden from assistive technology; the button retains keyboard support and existing window activation. Verify both themes with MyGo Tester renders.

## Risks / Trade-offs

- Timer and promotion races → mutex-protected decisions, cancelable operations, deterministic scheduler tests, and revision filtering.
- Database failures → log timestamp failures, preserve the previous persisted value, and retain full-interval retry spacing in the running session.
- Long versions and translated labels → keep the icon button fixed-size and put the version in its label and tooltip, preserving the centered count.

## Migration Plan

No schema migration is required. Older databases receive defaults and older builds ignore the new section. Disabling the preference stops scheduled work; rollback leaves the additive settings section intact.
