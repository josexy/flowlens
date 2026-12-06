# Design

## Context

See `proposal.md` for motivation and `specs/` for observable behavior contracts.

Saved histories are stored under `<base-dir>/histories/` as UUID-named file pairs (`<key>.hbin` + `<key>.hidx`). Inside `.hbin`, `history_alias` is encoded as a variable-length string near the start of the header, and every entry in `.hidx` stores 32-bit absolute byte offsets (`header_offset`, `body_offset`) into `.hbin`. Because of this layout, changing the alias byte length inside `.hbin` shifts every subsequent record and requires streaming a full copy of `.hbin` (up to 4 GiB) plus rewriting every offset in `.hidx`.

FlowLens already opens a single-connection SQLite database (`flowlens.db`, managed by `internal/pkg/database`) before starting services. `ProxyService.ClearCacheAndHistory()` delegates saved-history removal to `HistoryService` via `SetHistoryCleaner`, making `HistoryService` the single owner of saved-history lifecycle operations.

In the desktop UI, `internal/desktop/capture` already has a modal (`aliasDialog` in `dialogs.go`) for naming the live capture session, `HistoryStore` owns the saved-history metadata list (`Metadata` + `ListVersion`), and `WorkspaceStore` owns the single open History workspace tab (`logic.HistoryTabKey`).

## Goals / Non-Goals

**Goals:**
- Provide O(1) persistent renaming for saved histories of any size without touching `.hbin`/`.hidx` files or invalidating `HistoryService`'s LRU offset cache.
- Preserve clear-to-default semantics even when the underlying `.hbin` header originally stored a capture alias or HAR filename.
- Keep SQLite alias overrides consistent across delete, Clear All, Clear Cache and History, startup retention cleanup, and clean directory refreshes.
- Reuse existing `nui` modal and `runtime.Run` job patterns to keep UI state updates main-thread-only, stale-result-safe, and consistent across live capture and saved histories.

**Non-Goals:**
- Rewriting `.hbin`/`.hidx` files or bumping the HBIN format version.
- Renaming internal Go struct fields or service methods on `ProxyService` (`CaptureAlias`, `HistoryMetadata.Alias`, `UpdateHistoryAlias`).
- Supporting cross-machine portability of renamed labels when copying `.hbin`/`.hidx` files without `flowlens.db`.

## Decisions

### 1. Persist overrides in SQLite (`history_aliases`) instead of rewriting HBIN files

Add a `history_aliases` table in `internal/pkg/database/schema.go`:

```sql
CREATE TABLE IF NOT EXISTS history_aliases (
    history_key TEXT PRIMARY KEY,
    alias       TEXT NOT NULL,
    updated_at  INTEGER NOT NULL
);
```

- **Override semantics**: Presence of a row for `history_key` overrides the alias read from `.hbin`. Storing `alias = ""` explicitly represents a cleared name so the UI falls back to the creation date instead of showing an embedded capture alias or HAR filename. Absence of a row falls back to the `.hbin` header's `Alias`.
- **Single-query overlay**: `HistoryService.ListHistoryKeys()` loads all overrides in one `SELECT history_key, alias FROM history_aliases` query and applies them in memory while building `[]*proxyservice.HistoryMetadata`, avoiding N+1 queries even with 1,000+ saved histories.
- **Alternatives considered**:
  - *Rewrite `.hbin` + `.hidx` atomically via `writeAndCommitHistoryFilePair`*: Self-contained files, but requires copying up to 4 GiB on rename, risks 32-bit offset overflow near 4 GiB, holds `storageMu.Lock()` during large file I/O, and requires format-version-preserving header encoding for v1/v2/v3. Rejected due to large-history latency and I/O risk.
  - *Per-history sidecar file (`<key>.hmeta`)*: Avoids `.hbin` copy, but adds one extra file open/stat per history on list scan and complicates managed-file recovery and cleanup. Rejected in favor of the existing SQLite database.

### 2. Service ownership, DB injection, and locking (`internal/services/history_service`)

- **DB wiring**: Add a `db *sql.DB` field to `HistoryService`. Provide `NewWithDB(db *sql.DB, settingService, proxyService)` (or update `New` and keep `db == nil` safe for unit tests that do not exercise SQLite overrides), and wire `db` in `internal/app/app.go`. When `db == nil`, reads ignore overrides and `RenameHistory` returns an explicit storage-unavailable error.
- **Validation**: `RenameHistory(ctx, key, alias)`:
  - Validates `validateHistoryPathKey(key)` (compatible with both UUID keys and legacy non-UUID history keys).
  - Trims whitespace and rejects `utf8.RuneCountInString(normalized) > 120` (matching the UI's `maxAliasLength = 120`).
  - Checks `ctx.Err()` before and during DB work.
- **Locking & concurrency**:
  - `RenameHistory` acquires `s.storageMu.Lock()` around active-key check (`s.proxyService.CurrentHistoryKey() == key`), existence check (`s.histories[key]`), reading `.hbin` metadata (`loadHistoryMetadata`), and executing the SQLite `UPSERT`.
  - Holding `storageMu.Lock()` for this microsecond-level operation serializes renames against `DeleteHistory`, `ClearHistories`, `deleteExpiredHistories`, and `ListHistoryKeys`, preventing a rename from recreating an alias row for a history being deleted concurrently.
  - Because `.hbin`/`.hidx` files are never modified, `s.indexes` does not need eviction and concurrent or subsequent `GetHistoryDetail`, `GetHistoryBody`, `ExportHAR`, and `ExportTraffic` calls continue unaffected once the short lock releases.
- **Cleanup across all removal paths**:
  - `DeleteHistory(key)`: Delete the `history_aliases` row only after disk file removal succeeds and `s.forgetHistoryLocked(key)` runs.
  - `ClearHistories()`: Track the keys whose disk files were successfully deleted and remove only those keys from `history_aliases`, preserving rows for any history whose deletion failed or whose unsupported version was skipped.
  - `deleteExpiredHistories()`: After each expired history is deleted from disk and forgotten, delete its `history_aliases` row. Because `runStartupMaintenance()` runs under `maintenanceWG` and `HistoryService.Shutdown()` waits for `maintenanceWG` before `db.Close()`, shutdown ordering remains safe.
  - `refreshHistoriesStorageLocked()`: Only when `os.ReadDir` succeeds and `!recoveryFailed`, collect every key that still has any `.hbin`/`.hidx` (or `.bak`) file on disk plus the active capture key, and prune `history_aliases` rows not in that set. This cleans up externally deleted histories while never stripping overrides for active captures or unsupported-version files that stay on disk.

### 3. Desktop store threading, cancellation, and stale-result rejection (`internal/desktop/store`)

- **`HistoryBackend` & `HistoryStore`**:
  - Extend `HistoryBackend` with `RenameHistory(ctx context.Context, key, alias string) (*proxyservice.HistoryMetadata, error)`.
  - Add `HistoryStore.Rename(key, alias string, done func(*proxyservice.HistoryMetadata, error))` using `runtime.Run(s.rt.Jobs, jobHistoryRename, ...)` so SQLite/file I/O runs off the main thread and completion applies strictly on the main thread.
  - On success, cancel any in-flight `jobHistoryList` (matching `HistoryStore.Delete`) and reset `s.Loading = false` so an older directory scan started before the rename cannot overwrite the updated alias. Replace the matching `key` entry in a cloned `s.Metadata` slice (only if still present, so a concurrently deleted history is not resurrected) and increment `s.ListVersion`.
  - On error, leave `s.Metadata` untouched and deliver the error to `done`.
- **`WorkspaceStore`**:
  - Add `UpdateHistoryTabTitle(key, title string)` to update `tab.Title` when `logic.HistoryTabKey` is open for `key`.
  - Additionally, in `Workspace.pruneHistoryTab()` (which already runs whenever `History.ListVersion` advances), synchronize the open history tab's title from `History.MetadataFor(tab.HistoryKey)` so list refreshes also keep the tab title accurate.

### 4. Unified Rename UI, focus, and localization (`internal/desktop/capture`, `locales/`)

- **Context menus**:
  - In `historyMenuItems` (`internal/desktop/capture/history.go`), add `{ID: "rename", Label: locales.HistoryRename(), Icon: lucide.Pencil(), Disabled: w.clearingHistory, OnSelect: ...}` between Export and Delete. Pass `w.clearingHistory` into `widgets.ContextMenu` dependency arguments so menu state refreshes when Clear All toggles.
  - In `captureMenuItems` (`internal/desktop/capture/workspace.go`), update the live capture rename item to use `locales.CaptureRename()` (`"Rename"` / `"重命名"`) and `lucide.Pencil()` instead of `lucide.Tag()`.
- **Shared modal (`aliasDialog` in `internal/desktop/capture/dialogs.go`)**:
  - Extend `aliasDialog` with `historyKey string` (empty = live capture, non-empty = saved history key). Binding to `historyKey` guarantees that background list updates while the modal is open never redirect the rename to a different row.
  - Modal title and input label both use `Rename` (`重命名`); placeholder reflects the target (`Enter a name (leave empty to reset)` for live capture; `Enter a name (leave empty to use date)` for saved history).
  - Input uses `widgets.AutoFocus()` and `MaxLength: maxAliasLength` (120), submits on Enter, dismisses on Esc/Cancel when not saving, and disables input, buttons, and modal close while `d.saving` is true. On error, `d.open` remains true and `Notifier.Error` reports the failure.
  - Standard `nui.ModalWithOptions`, `nui.Input`, and `nui.Button` components inherit light and dark theme tokens automatically; no custom colors or new keyboard shortcuts are introduced (modal calls `w.Dispatcher.NoteModal()` so global shortcuts stay suppressed while typing).
- **Automatic downstream propagation**:
  - `categoryDataset()` (`internal/desktop/capture/category.go`) reads `history.MetadataFor(key)` every frame and formats `historyLabel(metadata)`, so the Categories source header updates automatically.
  - `HistoryTable.HistoryAlias` (`internal/desktop/capture/workspace.go`) and `historyMenuItems` export handlers read `metadata.Alias` dynamically, so selection and full-history export filename hints update automatically.
- **Localization**:
  - Update `locales/{en,zh-Hans}.json` for both live capture rename copy and saved history rename copy, keeping matching keys and `{error}` placeholders, then run `task i18n:generate`.

## Risks / Trade-offs

- **[Risk] Copying `.hbin`+`.hidx` files without `flowlens.db` loses renamed labels** → Mitigation: Acceptable trade-off documented in `docs/technical/traffic-metrics-and-har.md`; `.hbin` files remain intact and readable with their original embedded alias/date.
- **[Risk] SQLite single connection contention during startup maintenance** → Mitigation: `history_aliases` queries are small indexed/full-tiny-table operations executed in `runStartupMaintenance()` after synchronous DB consumers register, and `Shutdown()` waits for `maintenanceWG` before closing `db`.
- **[Risk] Orphan cleanup accidentally removing overrides during an interrupted history flush or for unknown HBIN versions** → Mitigation: Orphan pruning runs only when `os.ReadDir` succeeds and `!recoveryFailed`, and retains every key present in any `.hbin`/`.hidx`/`.bak` filename on disk as well as `proxyService.CurrentHistoryKey()`.
- **[Risk] Existing unit tests constructing `historyservice.New(setting, proxy)` without SQLite** → Mitigation: Keep `db == nil` handled cleanly (or provide `NewWithDB`) so unrelated tests keep working while new rename/cleanup tests pass a real temporary SQLite DB via `database.OpenAt`.

## Migration Plan

- `database.OpenAt` executes `createCurrentSchema` on startup using `CREATE TABLE IF NOT EXISTS history_aliases (...)`. Existing `flowlens.db` files migrate automatically with zero downtime and no data rewrite.
- Rollback requires no file conversion: older builds ignore the extra `history_aliases` table and continue reading untouched `.hbin`/`.hidx` files.
