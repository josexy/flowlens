# Tasks

## 1. SQLite Schema and History Service Persistence

- [x] 1.1 Add the `history_aliases` table (`history_key TEXT PRIMARY KEY`, `alias TEXT NOT NULL`, `updated_at INTEGER NOT NULL`) to `internal/pkg/database/schema.go`, add schema creation and existing-database migration assertions in `internal/pkg/database/database_test.go`, and verify with `go test ./internal/pkg/database`.
- [x] 1.2 Wire `*sql.DB` into `HistoryService` (supporting `db == nil` gracefully for non-SQLite unit tests) and pass `db` from `internal/app/app.go`; verify `go test ./internal/app ./internal/services/history_service` compiles and passes existing tests.
- [x] 1.3 Implement `HistoryService.RenameHistory(ctx, key, alias)` (trim, 120-rune limit, path-key check, active-capture rejection, existence check, SQLite UPSERT under `storageMu.Lock()`) and single-query overlay in `ListHistoryKeys()`; add unit tests in `internal/services/history_service/` verifying HBIN v1/v2/v3 byte-for-byte preservation, explicit empty-name override over embedded/HAR aliases, restart persistence, and invalid/active/oversized rejections, then run `go test ./internal/services/history_service`.
- [x] 1.4 Implement `history_aliases` cleanup in `DeleteHistory`, `ClearHistories` (only for keys whose disk deletion succeeded), `deleteExpiredHistories`, and clean `refreshHistoriesStorageLocked` (orphan pruning skipped on `recoveryFailed` and preserving active/on-disk/unsupported-version keys); add tests covering each removal path and partial-failure preservation, update `docs/technical/traffic-metrics-and-har.md` to document SQLite alias overrides, and verify with `go test ./internal/services/history_service ./internal/services/proxy_service`.

## 2. Desktop Store State and Tab Synchronization

- [x] 2.1 Extend `store.HistoryBackend` with `RenameHistory` and implement `HistoryStore.Rename(key, alias, done)` using `runtime.Run` (`jobHistoryRename`), cancelling stale `jobHistoryList` on success, updating `Metadata` in place without resurrecting deleted keys, and advancing `ListVersion`; add store unit tests in `internal/desktop/store/history_test.go` and verify with `go test ./internal/desktop/store`.
- [x] 2.2 Add `WorkspaceStore.UpdateHistoryTabTitle(key, title)` in `internal/desktop/store/workspace.go` and synchronize open history tab titles on `ListVersion` changes in `Workspace.pruneHistoryTab()` (`internal/desktop/capture/workspace.go`); add unit tests in `internal/desktop/store/workspace_test.go` and verify with `go test ./internal/desktop/store`.

## 3. Localization, Unified Rename UI, and User Docs

- [x] 3.1 Update `locales/en.json` and `locales/zh-Hans.json` to unify live capture rename copy and add saved history rename copy (`Rename` / `重命名`, placeholders, cleared/saved/failed messages with matching `{error}` placeholders), regenerate accessors with `task i18n:generate`, and verify `go test ./locales/...`.
- [x] 3.2 Add the **Rename** menu item (`lucide.Pencil()`, disabled while `clearingHistory`) to `historyMenuItems` in `internal/desktop/capture/history.go`, update live capture's `captureMenuItems` in `internal/desktop/capture/workspace.go` to use `Rename` and `lucide.Pencil()`, and extend `aliasDialog` in `internal/desktop/capture/dialogs.go` to target either live capture or a saved history bound by `historyKey` with autofocus, Enter submit, saving guards, error retention, and tab-title sync; update `docs/user-guide.md` for renaming saved histories and active capture sessions.
- [x] 3.3 Update existing `"Set Alias"` assertions in `internal/desktop/capture/capture_test.go` and add UI interaction tests in `internal/desktop/capture/` covering saved history rename, empty-name fallback to date, list/tab/Categories/export-filename propagation, identity binding across list refreshes, failure keeping dialog open, Clear All disabling Rename, and rename during active export; verify with `go test ./internal/desktop/capture` and `task vet:ui`.

## 4. Integration Verification and Validation

- [x] 4.1 Run the full affected Go test suite with `CGO_ENABLED=0`: `go test ./internal/pkg/database ./internal/services/proxy_service ./internal/services/history_service ./internal/desktop/store ./internal/desktop/capture ./internal/desktop/logic ./internal/app` and `task vet:ui`, confirming all checks pass.
- [x] 4.2 Perform runtime visual/UI verification in both light and dark themes and both languages (for example with `FLOWLENS_RENDER_DIR` and `go test ./internal/desktop/capture -run TestRender -count=1`, plus manual smoke check if display is available) confirming Rename menus, modal layout, focus, and tab/Categories title updates behave as specified.

  Verified on Windows (`CGO_ENABLED=0`): headless `ui.Tester` render tests passed in both languages and themes (menus, Rename modals, and Categories views visually inspected), and the user confirmed manual local desktop smoke testing passed.

- [x] 4.3 Run `openspec validate rename-saved-history --strict --no-interactive` and perform a final comparison of implementation, specs, documentation, and acceptance evidence.

## Workflow follow-up

- Archive the `rename-saved-history` change after implementation and verification are complete.
- Run `openspec validate --specs --strict --no-interactive` after archiving.
