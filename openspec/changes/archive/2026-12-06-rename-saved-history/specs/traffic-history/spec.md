# Spec Delta

## ADDED Requirements

### Requirement: Saved history renaming
The saved history context menu SHALL offer a Rename action that opens a dialog prefilled with the session's current name. Trimmed names up to 120 characters SHALL be accepted, and submitting an empty or whitespace-only name SHALL clear the session's display name back to its creation date. Renaming SHALL update the History sidebar, any open History tab title, the Categories source label, and suggested export filenames immediately without reloading entries or changing list order.

#### Scenario: Renaming an open saved history
- **WHEN** the user chooses Rename from a saved history's context menu, enters `"checkout-debug"`, and saves while that history is open
- **THEN** the History list row, the open History tab title, the Categories source label, and subsequent export filename suggestions immediately show `"checkout-debug"`
- **AND** the opened history's rows, selection, detail view, and scroll position remain intact

#### Scenario: Clearing a saved history name
- **WHEN** a saved history created from a named capture or a HAR import is renamed with an empty or whitespace-only value
- **THEN** the History list row reverts to the session's creation date and the open History tab title reverts to the creation date and time
- **AND** that cleared state persists across list refreshes and application restarts instead of reverting to the original embedded name

#### Scenario: Rename remains bound to session identity
- **WHEN** the Rename dialog is open for history A and a background list refresh reorders or adds other sessions before the user confirms
- **THEN** saving applies the new name to history A rather than to whatever row moved to its previous index

#### Scenario: Rename failure keeps dialog open
- **WHEN** saving a history rename fails because the target session no longer exists or storage returns an error
- **THEN** FlowLens reports the error and keeps the Rename dialog open so the user can retry or cancel
- **AND** while a save is in progress, the dialog disables duplicate submission and dismissal

#### Scenario: Rename while exporting or clearing
- **WHEN** an export is running
- **THEN** renaming a saved history remains available and does not disturb the in-flight export
- **WHEN** Clear All is in progress
- **THEN** Rename is disabled in the saved history context menu

### Requirement: Saved history name persistence and cleanup
Saved history name overrides SHALL persist across restarts without modifying HBIN v1, v2, or v3 files on disk or invalidating cached entry offsets. Renaming a nonexistent history, an invalid key, a name over 120 characters, or the active live capture session SHALL fail. Deleting, clearing, expiring, or externally removing a history SHALL clean up its override without affecting surviving or unsupported-version histories.

#### Scenario: Persistence without modifying HBIN files
- **WHEN** the user renames an HBIN v1, v2, or v3 saved history and restarts FlowLens
- **THEN** the renamed label is still shown after restart
- **AND** the history's `.hbin` and `.hidx` files remain byte-for-byte unchanged and readable for inspection and export

#### Scenario: Rejecting invalid or active-session rename
- **WHEN** a history rename targets the active live capture key, a missing history key, or a trimmed name longer than 120 characters
- **THEN** the operation fails with an error and leaves persisted names unchanged

#### Scenario: Cleanup on delete, clear, and retention
- **WHEN** a renamed history is deleted individually, cleared via Clear All or Clear Cache and History, or removed by startup retention cleanup
- **THEN** its persisted name override is removed once its disk files are deleted
- **AND** if a history's disk deletion fails or a file has an unsupported format version and is skipped, its persisted state is not prematurely discarded

#### Scenario: Orphan override cleanup after external file removal
- **WHEN** a saved history's files are removed outside FlowLens and a clean history refresh runs without recovery errors
- **THEN** the orphaned name override is removed while overrides for existing histories and the active capture key are preserved
