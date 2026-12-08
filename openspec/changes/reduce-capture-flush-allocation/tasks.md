# Tasks

## 1. Baseline

- [x] 1.1 On unmodified code, copy the investigation probe (`TestZZFlushMemoryProbe`) into `internal/services/proxy_service` without committing it. Record allocated bytes, collections, peak heap, and duration for these runs, then remove the probe file and verify `git status` shows no probe:
  - spill and two saves with `CGO_ENABLED=0 FLOWLENS_FLUSH_PROBE=1 PROBE_EXCHANGES=60000 go test ./internal/services/proxy_service -run TestZZFlushMemoryProbe -count=1 -v`;
  - the same with `PROBE_EXCHANGES=6000 PROBE_BODY=65536 PROBE_THRESHOLD=131072`.

  Baseline at `2579cc7`, Linux 6.12 arm64, Go 1.27.4, 4 CPUs. Probe removed afterwards; `git status` lists only this change directory.

  | Run | Step | Duration | Allocated | Objects | GCs | Peak heap growth |
  | --- | --- | --- | --- | --- | --- | --- |
  | 60,000 × 2 KiB | Spill 55,000 | 3.815 s | 3,830.1 MiB | 4,267,729 | 35 | +290.5 MiB (live 217.8 MiB) |
  | | Save #1 | 628 ms | 1,743.7 MiB | 316,190 | 49 | +66.2 MiB (live 22.7 MiB) |
  | | Save #2 | 636 ms | 1,743.8 MiB | 316,426 | 49 | +54.4 MiB (live 22.7 MiB) |
  | 6,000 × 64 KiB, 128 KiB threshold | Spill 1,000 | 753 ms | 133.5 MiB | 74,936 | 0 | +133.5 MiB (live 385.3 MiB) |
  | | Save #1 | 3.271 s | 355.4 MiB | 157,529 | 1 | +311.0 MiB (live 321.3 MiB) |
  | | Save #2 | 3.292 s | 353.0 MiB | 157,949 | 1 | +308.8 MiB (live 321.3 MiB) |

## 2. Allocation-free save copy

- [x] 2.1 Implement `segmentWriter.ReadFrom` through the buffer's `AvailableBuffer` (design decision 1). Add `capture_spill_test.go` cases, and verify they pass:
  - short reads and exact `pos`;
  - data returned together with `io.EOF`;
  - reader errors and a sticky writer error;
  - allocation per `CopyRaw` into a `segmentWriter` under 512 B.

  `TestSegmentWriterReadFrom` (short reads, data with EOF, reader error, sticky seek error, flush error) and `TestCaptureSpillStoreRawCopyAllocatesNoBuffer` pass: 48 B per `CopyRaw`.
- [x] 2.2 Write each spilled entry's history index record as one 16-byte write on a `*bufio.Writer` (design decision 4). Verify that `TestCaptureSpillStoreRawCopyDecodesAtRebasedOffsets` and the history round-trip tests pass unchanged.

  Unchanged `TestCaptureSpillStoreRawCopyDecodesAtRebasedOffsets`, `TestPartlySpilledCaptureSavesEveryEntry`, the `TestHistoryFlush*` and `TestHistoryCodec*` tests, and `./internal/services/history_service` pass.

- [x] 2.3 Add a save allocation test: save a session, spill more settled entries, save again, and require the marginal allocation per added on-disk entry to stay under 1 KiB. Verify it fails on the code from 1.1 (about 32 KiB per entry) and passes now.

  `TestSaveAllocationPerSpilledEntryIsConstant` adds 2,000 spilled entries with the 5,000-entry window unchanged: 80 B per added entry in 10 of 10 runs, and 32,864 B per entry (fails) on `2579cc7` in a temporary worktree. `measureSave` pins one P and pauses collection after emptying the pools, because a pooled zstd encoder (about 2.3 MB) otherwise made single saves differ by one encoder.

- [x] 2.4 Update the "Periodic and terminal saves" bullet in `docs/technical/traffic-metrics-and-har.md`: raw copies of on-disk entries use no per-entry buffer. Verify the text matches the code.

  The bullet now says spilled entries are copied straight into the save's write buffer with no per-entry copy buffer, matching `CopyRaw` → `io.Copy` → `segmentWriter.ReadFrom`.


## 3. Reused spill write buffer

- [x] 3.1 Give `captureSpillStore` one `writeBuf` guarded by `writeMu`. `Append` resets it at the start of every call, and `Reset`/`Close` release it (design decision 2). Verify `go build ./internal/services/proxy_service`. `CGO_ENABLED=0 go build ./internal/services/proxy_service` succeeds.
- [x] 3.2 Add tests and verify they pass:
  - after an `Append` whose body reader fails partway, the segment holds no partial entry and the next `Append` decodes byte for byte;
  - allocation per moved entry stays under 16 KiB with 2 KiB bodies, and grows by under 1 KiB from 2 KiB to 8 KiB bodies.

  `TestCaptureSpillStoreFailedAppendLeavesNothingBehind` passes for a failure while the header is still buffered and one after compressed blocks reached the file; it fails when `Append` skips `Reset`. `TestSpillAllocationPerEntryDoesNotGrowWithItsBodies` passes after 4.1: 6,281 B per moved entry with 2 KiB bodies and 6,291 B with 8 KiB bodies (73,879 B and 80,034 B on `2579cc7`, which fails). Before 4.1 it measured 8,345 B and 14,499 B, the difference being the body copy.

## 4. Shared finished bodies

- [x] 4.1 Make `capturedBody.Reader` share the bytes of a closed memory body. Keep copying while the body is open, remove the unused `Memory()` accessor, and document the immutability invariant (design decision 3). Verify `go vet ./internal/services/proxy_service`.

  `go vet` passes. Removing `Memory()` changed the existing assertions in `body_test.go` and `body_cache_integration_test.go` from `.Memory()` to the `.memory` field, which those tests already read beside `.writer`; their logic is unchanged. The `readBodyOfSize` comment now says capture readers can share capture buffers instead of calling them mutable.
- [x] 4.2 Add tests and verify they pass:
  - a closed body still reads completely after `Abort`;
  - a reader taken while a body arrives is unaffected by later writes;
  - `Write` after `Close` leaves a shared reader unchanged;
  - with a 131072-byte threshold, saving 5000 closed 64 KiB in-memory bodies allocates under 10% of their total size, and the saved bodies match byte for byte, with empty and unavailable bodies kept distinct.

  `TestCapturedBodyReadersKeepTheirBytes` (arriving reader across the threshold, arriving reader then `Abort`, closed body after `Abort`, `Write` after `Close`) and `TestSaveSharesFinishedInMemoryBodies` pass. The save allocated 5,510,808 B, 1.7% of 5,000 × 64 KiB (101.7% on `2579cc7`, which fails), and every saved body matches, with the empty and the unavailable body distinct.
- [x] 4.3 Revise "Live capture readers still copy mutable capture data" in `docs/technical/traffic-metrics-and-har.md`: bodies still arriving are copied, and finished in-memory bodies are shared read-only. Check `docs/technical/memory-diagnostics.md` for affected statements and update them, or record that none exist.

  The passage now says a body still arriving is copied per read, and a finished in-memory body is shared read-only, written by saves and spills without a copy, and still copied into body views. `memory-diagnostics.md` has no affected statement: its live-capture retention row and its notes on action loading and borrowed filter results do not describe body copies or save allocation, and a shared body lives only as long as a read holds it, as its copy did before.

## 5. Body cache file tracking

- [x] 5.1 Record started files per kind in the high bits of `BodyCache.cached`, set under `c.mu` before `Writer`, `Write`, and `AppendFile` create files. `DeleteKind` reads and clears both bits and unlinks only if either was set; `Has` stays unchanged (design decision 5).

  `DeleteKind` leaves the map untouched for a kind with neither bit, so it allocates nothing. Production uses only the three defined kinds, and session directories are fresh UUIDs, so no file predates its bit. Creation and deletion are serialized as the design assumes: `spoolWebSocketPayload` holds `wsMsgs.lock` across its `liveState` check and `AppendFile`, and `releaseTrafficWsMsgs` clears `liveState` under that lock before `DeleteKind`; request and response writers are created and aborted under the body locks.
- [x] 5.2 Add `internal/pkg/body_cache` tests and verify they pass together with the existing Delete, Preserve, Abort, and AppendFile tests:
  - deleting a never-started ID allocates nothing;
  - `Delete` removes an in-progress writer's temporary file, a preserved temporary file, a `Write` file, and an append file;
  - a writer finalized after `Delete` is removed by the next `Delete`;
  - `Has` is unaffected by the started bits.

  `TestDeleteOfANeverStartedEntryAllocatesNothing` (0 allocations; 39 on `2579cc7`, which fails), `TestDeleteRemovesEveryStartedFile` (in-progress writer, preserved writer, written file, append file, with another entry's file kept; the in-progress case skips on Windows, which cannot unlink a file its writer holds open), `TestWriterFinalizedAfterDeleteIsRemovedByTheNextDelete`, and `TestHasIgnoresFilesNotFinalized` pass with all existing tests. Removing the started bit from `Writer` or `AppendFile`, or ignoring the finalized bit in `DeleteKind`, fails them. `Write`'s started bit only matters when `os.WriteFile` fails partway and leaves a temporary file; that needs fault injection and has no test.

- [x] 5.3 Fix the review regression where a failed cache unlink loses its retry marker. Keep `Has` false after deletion, retain started bits for failed temporary or final removal, and preserve other kinds and concurrent file tracking. Add portable removal-failure tests and open-reader/append-handle tests that exercise Windows sharing violations. Verify the new tests fail before the fix, then run the scoped package tests, targeted race checks, allocation regressions, and strict OpenSpec validation. Update design decision 5 and the cleanup scenarios.

  Review fix validated on Windows amd64, Go 1.27.4. Before the fix, all five subcases of `TestDeleteRetriesAfterRemoveFailure` and `TestDeleteRetriesAfterOpenHandleCloses` fail on `7bf19f7`; after the fix they pass. Portable nonempty-directory fixtures cover temporary and final unlink failures, repeated failure, clearing `Has`, and preserving another kind. Open committed/preserved readers and a WebSocket append handle reproduce Windows sharing violations without skips. Failed removals restore only the started bit with OR; no marker is cleared after filesystem I/O, so concurrent creation/finalization state is preserved. The existing never-started deletion test still reports zero allocations.

  Commands run (PowerShell environment variables):

  ```powershell
  $env:CGO_ENABLED = '0'
  go test ./internal/pkg/body_cache -run '^TestDeleteRetriesAfter' -count=1 -v
  go test ./internal/pkg/body_cache -run '^(TestDelete|TestWriterFinalizedAfterDelete|TestHas)' -count=1 -v
  go test ./internal/services/proxy_service ./internal/services/history_service ./internal/desktop/capture ./internal/desktop/logic ./internal/pkg/body_cache -count=1
  golangci-lint run ./internal/pkg/body_cache/...
  $env:CGO_ENABLED = '1'
  go test -race ./internal/pkg/body_cache ./internal/services/proxy_service -run '^(Test(Delete|Writer|AppendFile|Has|SpillingRemovesTheEntryCacheFiles|ClearTrafficRemovesWebSocketPayloadFiles))' -count=1
  openspec validate reduce-capture-flush-allocation --strict --no-interactive
  git diff --check
  ```

  The first command records the expected pre-fix failure; the subsequent targeted run and all five scoped packages pass, including the save/spill allocation regressions. Targeted race checks pass, lint reports zero issues, and strict OpenSpec and diff checks pass. Design decision 5, the cleanup scenario, and the technical reference now describe retry tracking. Native process-memory acceptance in 6.4 remains open; it was not part of this cleanup fix.

## 6. Integration and acceptance

- [x] 6.1 Run the scoped checks and record their results:
  - `CGO_ENABLED=0 go test ./internal/services/proxy_service ./internal/services/history_service ./internal/desktop/capture ./internal/desktop/logic ./internal/pkg/body_cache -count=1`;
  - `CGO_ENABLED=0 FLOWLENS_SOAK=1 go test ./internal/services/proxy_service -run TestCaptureSoak -count=1 -v`, which must pass with live heap growth inside its existing bound.

  All five packages pass (`proxy_service` 47.4 s, `history_service` 0.6 s, `desktop/capture` 119.7 s, `desktop/logic` 0.4 s, `body_cache` 0.02 s). The soak passes: 200,000 exchanges and 20 WebSocket connections in 6.9 s, 5,020 entries in memory and 195,000 spilled, live heap 15.1 MiB at 50,000 and 17.3 MiB at 200,000 entries (+2.2 MiB against the 24 MiB bound), goroutines back to the baseline of 2.
- [x] 6.2 Run `task verify` and record the result. It passes (exit 0, 2 min 44 s): `fmt:check`, `golangci-lint` config and run, `mygo vet`, `i18n:check`, and `go test ./...` with 47 packages ok and none failing. Rerun after the 6.6 test additions: passes again (exit 0, 47 packages, 0 lint issues).
- [x] 6.3 Repeat both probe runs from 1.1 on the implementation (probe not committed) and record before/after values. Verify they meet the completion criteria in `proposal.md`.

  Same machine and probe as 1.1; probe removed afterwards and absent from `git status`.

  | Run | Step | Duration | Allocated | Objects | GCs | Peak heap growth |
  | --- | --- | --- | --- | --- | --- | --- |
  | 60,000 × 2 KiB | Spill 55,000 | 3.815 → 1.716 s | 3,830.1 → 58.3 MiB | 4,267,729 → 1,732,124 | 35 → 0 | +290.5 → +58.2 MiB |
  | | Save #1 | 628 → 223 ms | 1,743.7 → 11.8 MiB | 316,190 → 194,530 | 49 → 0 | +66.2 → +11.8 MiB |
  | | Save #2 | 636 → 228 ms | 1,743.8 → 9.7 MiB | 316,426 → 195,936 | 49 → 0 | +54.4 → +9.7 MiB |
  | 6,000 × 64 KiB, 128 KiB threshold | Spill 1,000 | 753 → 608 ms | 133.5 → 3.3 MiB | 74,936 → 30,398 | 0 → 0 | +133.5 → +3.3 MiB |
  | | Save #1 | 3.271 → 3.039 s | 355.4 → 8.9 MiB | 157,529 → 144,335 | 1 → 0 | +311.0 → +8.9 MiB |
  | | Save #2 | 3.292 → 3.054 s | 353.0 → 8.9 MiB | 157,949 → 143,789 | 1 → 0 | +308.8 → +8.9 MiB |

  Completion criteria: the whole 60,000-entry save allocates 9.7–11.8 MiB, under 225 B per on-disk entry even if all of it is charged to them (the marginal cost in 2.3 is 80 B), against 32 KiB before. Moving an entry allocates about 1.1 KiB instead of about 71 KiB, so no write buffer per entry. The save with 5,000 finished 64 KiB bodies allocates 8.9 MiB, under 3% of their 312.5 MiB. Peak held memory did not grow in any save. The probe printed "+17592186044415.9 MiB" for save #1 of the second run: an unsigned underflow when held memory fell 0.1 MiB below its starting value.

- [ ] 6.4 Native runtime check. Run the app with `FLOWLENS_PPROF_ADDR=127.0.0.1:6060`, capture enough traffic for entries to move to disk, and compare process memory and the Memory page across at least two periodic saves against a build of `2579cc7`, following `docs/technical/memory-diagnostics.md`. Record the platform and results, or leave this open with the reason it could not be run.

  Open: not run. This session is a headless Linux 6.12 arm64 terminal (`XDG_SESSION_TYPE=tty`, no `DISPLAY` or `WAYLAND_DISPLAY`, no Xvfb), so the native window and its Memory page cannot be shown or driven. Run it on a desktop with this build and a `2579cc7` build.
- [x] 6.5 Run `openspec validate reduce-capture-flush-allocation --strict --no-interactive` and verify it passes. It passes: "Change 'reduce-capture-flush-allocation' is valid" (exit 0).
- [x] 6.6 Compare the implementation, the delta spec scenarios, the design decisions, and the recorded evidence. Record any gap or remaining risk in this file before marking complete.

  Design decisions 1–5 are implemented as written, and on-disk bytes are unchanged (`TestCaptureSpillStoreFailedAppendLeavesNothingBehind` compares a spilled entry with its direct encoding byte for byte; the round-trip and HBIN tests pass unchanged).

  | Spec scenario | Evidence |
  | --- | --- |
  | Session with many entries on disk | `TestSaveAllocationPerSpilledEntryIsConstant` (80 B per entry); `TestPartlySpilledCaptureSavesEveryEntry` (contents and ID order) |
  | Finished bodies held in memory | `TestSaveSharesFinishedInMemoryBodies` (1.7%, bytes, empty versus unavailable); probe 8.9 MiB against 355 MiB |
  | Save fails partway | Existing `TestHistoryFlush*Failure*` tests. Each save still builds its own temporary files, `segmentWriter`, and index buffer, so nothing carries into the next save |
  | Sustained traffic beyond the window | `TestSpillAllocationPerEntryDoesNotGrowWithItsBodies`; `TestSpilledEntryActionsMatchTheEntryBeforeSpilling`; soak |
  | Writing an entry to disk fails | `TestCaptureSpillStoreFailedAppendLeavesNothingBehind`; keeping the entry in memory is the unchanged `spillCaptureBatch` failure path |
  | Body still arriving | `TestCapturedBodyReadersKeepTheirBytes`; `TestSaveDuringALargeDownloadStreamsTheBody` |
  | Entry removed during a read | `TestCapturedBodyReadersKeepTheirBytes` (closed body read after `Abort`) |
  | Moving an entry with cached files | Added `TestSpillingRemovesTheEntryCacheFiles`; it fails when `AppendFile` skips its started bit |
  | Deleting an entry with a body still arriving | `TestDeleteRemovesEveryStartedFile` (in-progress writer); existing `TestDeleteBetweenCaptureCheckAndAttachLeavesNoCaptureState` |
  | Entry without cached files | `TestDeleteOfANeverStartedEntryAllocatesNothing`; another entry's file is kept in `TestDeleteRemovesEveryStartedFile` |
  | Retrying a failed cached-file removal | `TestDeleteRetriesAfterRemoveFailure`; `TestDeleteRetriesAfterOpenHandleCloses` on Windows (5.3) |

  Gaps and remaining risks:
  - 6.4, the native process-memory check, is still open (see its note).
  - "The body's memory is released once no read uses it" follows from the reader holding the only reference after removal; no test observes the collection.
  - No service-level test injects a spill write failure; the store-level test covers the reused buffer.
  - The allocation bounds are measured with one P and collection paused, so codec pools behave the same in every run. The unpinned probe gives the production-like numbers.
  - Under the race detector, the three allocation tests that go through codec pools skip, because the race runtime drops pooled objects at random. Run on their own under `-race` they measured 467 KB per moved entry and 848% of body size before the skip was added. `CGO_ENABLED=1 go test -race ./internal/services/proxy_service ./internal/pkg/body_cache` reports no data race. Its only failure, `TestHBINSummaryAllocationDoesNotScaleWithSkippedPayload`, also fails at `2579cc7`, so `task test:race` was already failing for `proxy_service` before this change. `design.md` now describes the pinned measurement and the race skip.
  - `Write`'s started bit has no test (see 5.2).


## Workflow follow-up

- Add a release-note line to the next version's `CHANGELOG.md` section when that release is prepared.
- Archive the change after review, sync the `traffic-capture` delta, and run `openspec validate --specs --strict --no-interactive`.
