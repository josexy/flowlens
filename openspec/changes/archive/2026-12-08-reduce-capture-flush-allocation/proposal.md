# Proposal

## Why

Every periodic save of a long capture, and every move of finished entries to disk, produces a burst of short-lived allocations. Go's heap then climbs toward its collection goal (about twice the live heap) and the process returns those pages slowly, so memory jumps at each save. Measured at `2579cc7` with 60,000 captured exchanges (2 KiB responses, 55,000 of them on disk):

| Operation | Allocated | Collections | Peak heap growth |
| --- | --- | --- | --- |
| One periodic save | 1,741 MiB | ~50 | +58–64 MiB on a 23 MiB live heap |
| Moving 55,000 entries to disk | 3,823 MiB | 36 | +274 MiB |
| One save with a 128 KiB threshold and 5,000 finished 64 KiB bodies in memory | 319 MiB | 1 | +300 MiB on a 321 MiB live heap |

Almost all of it comes from a few avoidable sites:
- A fresh 32 KiB copy buffer for every on-disk entry in each save, because the save's file writer offers no `ReadFrom`.
- A new 64 KiB write buffer for every entry moved to disk.
- A full copy of every finished in-memory body each time it is saved.

The memory spikes scale with session length and the body-cache threshold, and the settings page accepts thresholds up to 1 TiB.

## What Changes

- Copy on-disk entries into a save without a copy buffer per entry, by reading directly into the save's existing write buffer.
- Reuse one write buffer in the capture spill store for every entry it appends, instead of allocating one per entry.
- Share the bytes of a finished in-memory body with its readers instead of copying them. Bodies still being received keep copying, so a reader still sees a stable snapshot.
- Write each history index record of an on-disk entry as one 16-byte write into the index buffer, without allocating.
- Skip unlinking cache files for an entry and kind for which the body cache never started a file. Cleanup still removes every file that was created.
- Add allocation regression tests for saves and spills, and record measured before/after evidence.
- Update the HBIN and memory documentation where it describes copying and save behavior.

### Scope and non-goals

The work stays inside the proxy service's capture persistence (`capture_spill.go`, `capture_spiller.go`, `captured_body.go`, the history save in `proxy_service.go`) and `internal/pkg/body_cache`.

This change does not:
- change the HBIN v3 format, index layout, saved bytes, entry order, the two-file save transaction, or crash recovery;
- change the 5,000-entry window, the spill batch size, the save interval and backoff, or the body-cache threshold and its range;
- make saves incremental. Each save still rewrites and syncs the whole session, which costs disk I/O and recompresses in-memory entries. That would change the save transaction contract and needs its own change;
- change the per-save list of entry references (about 32 bytes per entry while a save runs), which is shared with capture-wide exports;
- change GC tuning (`GOGC`, memory limits), zstd encoder settings, or codec pools.

### Completion criteria

- With the measurement fixture used above, one save of 60,000 entries (55,000 on disk) allocates under 1 KiB per on-disk entry instead of about 32 KiB.
- Moving entries to disk no longer allocates a buffer of the write-buffer size per entry.
- A save with 5,000 finished 64 KiB in-memory bodies allocates no copy of those bodies.
- Allocation regression tests enforce these bounds.
- Saved histories, spilled entries, exports, and entry actions produce the same contents as before.
- Bodies still being received are still read as stable snapshots.
- No cached files of moved, deleted, or cleared entries remain.
- The scoped tests, the capture soak test, and strict OpenSpec validation pass.
- Native process-memory observations around a periodic save are recorded, or left open with the reason they are unavailable.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `traffic-capture`: add a requirement that saving the capture and moving finished entries to disk do not allocate per-entry copy or write buffers or copies of finished bodies, while preserving saved contents, snapshot reads of bodies still being received, and complete cleanup.

## Impact

- **Code:**
  - `internal/services/proxy_service/capture_spill.go`: `segmentWriter`, `captureSpillStore.Append`, `CopyRaw`.
  - `internal/services/proxy_service/captured_body.go`: `capturedBody.Reader`.
  - `internal/services/proxy_service/proxy_service.go`: `writeHistoryEntry`.
  - `internal/pkg/body_cache/body_cache.go`: file tracking for `Writer`, `Write`, `AppendFile`, `DeleteKind`.
- **Tests:**
  - New allocation tests in `internal/services/proxy_service` and `internal/pkg/body_cache`.
  - Existing spill, save, body, and export tests stay unchanged and must pass.
- **Docs:** `docs/technical/traffic-metrics-and-har.md` (copying and periodic-save notes); `docs/technical/memory-diagnostics.md` if its retention table needs a note.
- **Compatibility:** No storage, protocol, settings, or UI changes. Histories written before and after the change are interchangeable.
- **Release notes:** 2.0.3 is tagged, so a release-note line belongs to the next version's `CHANGELOG.md` section when that release is prepared.
