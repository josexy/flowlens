# Proposal

## Why

Saved traffic histories currently expose only Export and Delete in their context menu, so users cannot rename a session after capture or HAR import—even when comparing multiple sessions recorded on the same day. Meanwhile, live capture calls the equivalent action "Set Alias", creating inconsistent terminology across the Capture sidebar and API Collections.

## What Changes

- Add a **Rename** action to the saved history context menu in the Capture sidebar so users can rename any saved history dynamically without reopening or modifying its `.hbin`/`.hidx` files.
- Persist saved history name overrides in SQLite (`history_aliases` table) rather than rewriting `.hbin`/`.hidx` files, providing constant-time renames for large histories while preserving HBIN v1–v3 files unchanged.
- Allow clearing a saved history's name (saving an empty/whitespace-only input) to revert its displayed label to its creation date, even when the underlying `.hbin` file originally stored a capture alias or HAR filename.
- Synchronize renamed history titles across the History sidebar list, the open History workspace tab, the Categories source label, and default export filenames, and clean up SQLite alias rows whenever histories are deleted, cleared, expired, or removed from disk.
- Unify live capture's sidebar context menu action and modal copy from **Set Alias** (`lucide.Tag`) to **Rename** (`lucide.Pencil`) while keeping existing backend field names (`CaptureAlias`, `HistoryMetadata.Alias`, `UpdateHistoryAlias`) and clear-to-default semantics intact.

## Capabilities

### New Capabilities

- None.

### Modified Capabilities

- `traffic-history`: Add saved history renaming via the sidebar context menu, SQLite alias override persistence with cleanup on deletion/expiration/clear/refresh, empty-name fallback to creation date, and live UI synchronization across sidebar, tab, categories, and export filenames.
- `traffic-capture`: Unify the live capture session context menu rename action and dialog terminology from "Set Alias" to "Rename" while preserving clear-to-default behavior.

## Impact

- **Database & Services**:
  - `internal/pkg/database/schema.go` (`history_aliases` table)
  - `internal/services/history_service` (SQLite-backed `RenameHistory`, overlay in `ListHistoryKeys`, cleanup in `DeleteHistory`, `ClearHistories`, `deleteExpiredHistories`, and `refreshHistoriesStorageLocked`)
  - `internal/app/app.go` (pass `*sql.DB` when constructing `HistoryService`)
- **Desktop State & UI**:
  - `internal/desktop/store/history.go` (`HistoryBackend.RenameHistory`, `HistoryStore.Rename`)
  - `internal/desktop/store/workspace.go` (`WorkspaceStore.UpdateHistoryTabTitle`)
  - `internal/desktop/capture/{history,dialogs,workspace}.go` (history context menu item, unified rename modal for live capture and saved history, tab title sync, `lucide.Pencil` icon)
- **Localization & Documentation**:
  - `locales/{en,zh-Hans}.json` and generated `locales/` accessors (`task i18n:generate`)
  - `docs/user-guide.md` and `docs/technical/traffic-metrics-and-har.md`
- **Non-Goals**:
  - Modifying `.hbin`/`.hidx` binary files or introducing a new HBIN format version.
  - Renaming internal Go/JSON fields (`CaptureAlias`, `HistoryMetadata.Alias`) or adding a global keyboard shortcut for history rename.
- **Completion Criteria**:
  - Users can rename or clear the name of any saved history (HBIN v1, v2, or v3) via right-click / keyboard context menu, changes persist across restarts, and the underlying `.hbin`/`.hidx` bytes remain untouched.
  - Renaming updates the History list, active History tab title, Categories source label, and suggested export filenames immediately without losing selection, scroll position, or in-memory entries.
  - Deleting, clearing, expiring, or externally removing a history removes its `history_aliases` row without disturbing surviving or unsupported-version histories.
  - Live capture and saved history both present consistent **Rename** copy in English and Simplified Chinese, and all affected Go, UI vet, and OpenSpec strict validation checks pass.
