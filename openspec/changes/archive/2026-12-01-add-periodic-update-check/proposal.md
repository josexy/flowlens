# Proposal

## Why

Users currently have to open Software Update and check manually. Optional periodic checks should surface new releases quietly in the status bar.

## What Changes

- Persist independent update preferences: automatic checks off by default, four preset intervals (6h, 12h, 24h, 168h), and the last successful check time.
- Run silent periodic checks with live rescheduling, manual-check promotion, install preemption, and orderly shutdown; never download or install automatically.
- Add General settings controls (without explanatory copy) and a compact status-bar update icon with a notification dot and version tooltip.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `application-updates`: silent scheduled checks, promotion, timestamps, and lifecycle.
- `application-settings`: update preferences and concurrent timestamp preservation.
- `desktop-shell`: available-release icon with a notification dot and accessible version tooltip.

## Impact

Changes belong to `setting_service`, `app_service`, `internal/app`, `desktop/store`, `desktop/settings`, `desktop/shell`, locales, and `docs/user-guide.md`. Windows, macOS, and Linux share the scheduler and native UI; development builds can check while retaining manual installation. SQLite adds an `update` settings section with no schema migration. Capture, HBIN, Python workers, process attribution, shortcuts, CA trust, and update signature verification are unchanged.
