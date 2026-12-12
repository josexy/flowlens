# Proposal

## Why

FlowLens builds its native windows anew each frame. MyGo 1.0 retains mounted elements and Nuxt UI Go now binds them to observable state, so updating the two modules alone breaks compilation and leaves ordinary field changes invisible to a mounted window.

## What Changes

- **BREAKING** Migrate the five native window entry points, shared controls and UI tests together from MyGo `v0.11.1` and Nuxt UI Go `6d4e5ef` to `v1.0.0-beta.11` and `29eb3d75e745`. Replace per-frame polling with explicit state publication, events and cleanup scoped to each owner.
- Keep existing drafts and selections usable through background activity, language switches, theme previews and changes to Windows text scaling. Resolve shortcuts and row actions against their current target. Preserve undo, keyboard navigation, modal behavior and the semantics of closing or canceling.
- Bind live capture and history by stable identity. Reconcile disappearing rows explicitly, keep selected actions scoped to their source, bound viewer storage and preserve image formats, streaming and byte-exact inspection.
- **BREAKING** Raise the Linux native runtime minimum from GTK 3 to GTK 4.14. Keep native packages independent of WebKitGTK. Explain the transition to existing users before they install, including the limits of older in-app updaters.
- Refresh generated translations, contributor guidance, usage and packaging documentation, localized download notes and verification fixtures. Accept native variations in presentation within the existing usability requirements.

## Capabilities

### New Capabilities

None. The work extends existing desktop and distribution contracts.

### Modified Capabilities

- `desktop-shell` — propagate changes to idle and restored windows without replaying actions or reusing obsolete window state.
- `appearance` — apply Windows text scaling once across built-in and custom surfaces while preserving editable state.
- `localization` — protect current work and focus when the interface language changes.
- `interaction-conventions` — use current edits after undo and redo, distinguish initialization from user action, and release obsolete overlay targets.
- `keyboard-shortcuts` — prevent duplicate or stale command execution through rebinding, focus changes and window recreation.
- `traffic-capture` — keep pending row actions bound to valid identities and prevent an empty selection becoming a full export.
- `traffic-inspection` — bound Hex navigation storage as well as drawing and preserve byte selection on reflow.
- `build-and-release` — define the new Linux dependency, installer behavior and upgrade guidance.
- `project-website` — update Linux download guidance in both locales.

## Impact

The implementation affects `internal/app`, `internal/desktop`, `locales`, module pins, project guidance and release copy. The baseline inventory contains 171 Go files directly importing UI packages, including 69 test files. The migration tool proposed changing 131 files and left 1,045 review notes. In an isolated Windows amd64 compile-only check, 25 of 57 packages still failed after mechanical migration.

The existing service owners retain networking, event ordering, persistence, exports, trusted plugin execution and update integrity. The proposal changes no stored schema, HBIN format, HTTP semantics, signing key, release asset names or macOS 13.0 baseline. It includes no release or deployment.

Completion requires all windows and workflows in the [migration requirements](migration-requirements.md) to pass functional, lifecycle, rendering, workload and platform checks. Record before/after evidence, resolve migration regressions and identify any outstanding native acceptance separately before archival.
