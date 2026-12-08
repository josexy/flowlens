# Design

## Context

See proposal.md (Why) for the measurements. Two paths write capture data to disk, and both are owned by `proxy_service`:

- **Spill.** The spiller goroutine (`runCaptureSpiller` → `spillCaptureBatch`) holds `clearDataMu` and `captureLifecycleMu.RLock`.
  - For each settled candidate, it builds a body view (`getTrafficBodyViewInner`) and calls `captureSpillStore.Append`.
  - `Append` is serialized by `writeMu` and is called only from the spiller. It wraps the active segment in a new `segmentWriter`, and each `segmentWriter` allocates its own 64 KiB `bufio.Writer`. It then encodes the entry with `hbinWriteEntry`.
  - `replaceSpilledEntriesLocked` then drops the in-memory entry and calls `BodyCache.Delete`, which unlinks a temporary and a final path for each of three kinds: six `os.Remove` calls per entry.
- **Save.** `flushHistoryToDiskCaptureLocked` (periodic, shutdown, restart, cache cleanup) holds `clearDataMu` and either side of `captureLifecycleMu`, so neither the in-memory set nor the spill store changes during a save.
  - It writes a temporary `.hbin`/`.hidx` pair through one `segmentWriter` and one index `bufio.Writer`.
  - Each spilled entry goes through `CopyRaw` → `io.Copy(segmentWriter, *io.SectionReader)`. Neither side implements `WriterTo` or `ReaderFrom`, so `io.Copy` allocates 32 KiB per entry.
  - Its index record is written with three `binary.Write` calls.
  - In-memory entries are encoded with `encodeTrafficEntry`.
- **Body reads.** `capturedBody.Reader` runs under the `TrafficBodies` side lock (read).
  - `Close` and `Abort` run under the same lock (write).
  - A memory-mode body is returned as a fresh copy (`append([]byte(nil), memory.Bytes()...)`) even after `Close`.
  - Large bodies are read from cache files (`SnapshotReader` while streaming).
- **Body cache.** `BodyCache.mu` guards `cached map[uint64]uint8`. Low bits mark finalized files (`Has`).
  - Files are created only by `Writer` (temporary file, renamed on `Close`), `Write`, and `AppendFile` (WebSocket payloads).
  - None of them records that a file exists before it is finalized, so `DeleteKind` cannot tell whether there is anything to unlink.

## Goals / Non-Goals

**Goals:**
- Make allocation per on-disk entry in a save, and per moved entry in a spill, independent of the encoded size, the body size, and the buffer sizes.
- Keep every byte written to `.hbin`, `.hidx`, and spill segments identical, so no migration or compatibility handling is needed.
- Keep lock order, goroutine ownership, and cancellation unchanged. No new goroutines, pools, or shared mutable state outside existing locks.

**Non-Goals:**
- Reducing the small allocations of encoding in-memory entries (`hbinWriteEntry` header writes). These are bounded by the 5000-entry window.
- Changing the entry-reference list built for a save, which is shared with capture-wide exports.
- Making saves incremental, or reducing their disk I/O.

## Decisions

### 1. `segmentWriter` implements `io.ReaderFrom` through its own buffer

`ReadFrom` loops:
1. Flush if the buffer is full.
2. Read into `buf.AvailableBuffer()[:buf.Available()]`.
3. Commit the bytes read with `buf.Write` on that same slice, the documented `AvailableBuffer` pattern, so nothing is copied twice.
4. Advance `pos`.

It returns on `io.EOF`. Any other error, and the existing sticky `err`, are returned. `CopyRaw` keeps its signature and its short-copy check: `io.Copy` selects `ReadFrom` automatically, so the save's raw copy allocates nothing beyond the `SectionReader`.

Alternatives considered:
- `io.CopyBuffer` with a pooled buffer: still copies through an extra buffer, and adds a pool whose contents are dropped at each collection.
- Delegating to `bufio.Writer.ReadFrom`: when the buffer is empty it falls through to `os.File.ReadFrom`. For a `SectionReader` source, that reaches `genericReadFrom`, which allocates the same 32 KiB buffer.
- Kernel copy (`copy_file_range`): platform-specific, needs file offsets that bypass the pending buffered bytes, and shares the segment handle with concurrent `ReadAt` readers.

### 2. The spill store reuses one write buffer

`captureSpillStore` owns a `writeBuf *bufio.Writer` (64 KiB), guarded by `writeMu` like every other write-side field.
- `Append` creates it lazily, and calls `Reset(segment.file)` at the start of every call. This clears both a sticky error and any unflushed bytes left by a failed append, whose segment bytes `Append` already truncates.
- `Reset` and `Close` set it to `nil` after closing the segments, so the store retains no file reference.
- A constructor variant gives `newSegmentWriter` the buffer. The save keeps creating one buffer per save, which is negligible.

Alternative considered: a `sync.Pool` of writers. There is exactly one serialized writer, and a pool would be emptied by the collections this change avoids.

### 3. Finished in-memory bodies are shared read-only

`capturedBody.Reader` returns `io.NopCloser(bytes.NewReader(memory.Bytes()))` without copying when `closed` is set. Bodies not yet closed keep the copy, which provides the snapshot guarantee for reads during arrival.

Why sharing is safe once a body is closed:
- `Write` returns early when `closed`.
- `fallbackToMemory` runs only from `Write`.
- `Abort` sets `memory = nil` without touching the backing array.
- Nothing outside `captured_body.go` reaches the buffer. The unused `Memory()` accessor is removed so nothing new can.

The array lives as long as any reader holds it, so deleting, clearing, or spilling the entry during a read cannot change what the read returns.

Consumers only read:
- `io.Writer` implementations must not modify or retain `p`.
- `readBodyOfSize` copies non-HBIN readers, so body views never alias capture memory.

`NopCloser` keeps `WriterTo`, so writing a body into the zstd encoder is one `Write` with no buffer.

Alternative considered: reference-counted leases. They are unnecessary, because the bytes are immutable and the garbage collector bounds their lifetime.

### 4. One 16-byte write per history index record

`writeHistoryEntry` takes the index as `*bufio.Writer`. For a spilled entry it:
1. Flushes if fewer than 16 bytes are available.
2. Appends the ID (`uint64`), header offset (`uint32`), and body offset (`uint32`) big-endian to `index.AvailableBuffer()`.
3. Writes them once.

The bytes are identical to the three `binary.Write` calls, which box each value and allocate a temporary slice. In-memory entries keep using `encodeTrafficEntry`.

### 5. The body cache records which files may exist

High bits of the existing `cached` map record a started file for each kind: `startedBit(kind) = kindBit(kind) << 4`. `Has` keeps testing only the low (finalized) bits.
- `Writer`, `Write`, and `AppendFile` set the started bit under `c.mu` before creating any file.
- `DeleteKind` reads and clears both bits under `c.mu`. It builds paths and unlinks the temporary and final files only if either bit was set.
- Both unlinks are attempted. If either fails for a reason other than the file being absent, `DeleteKind` restores the started bit under `c.mu`, so later cleanup retries. It does not restore the finalized bit: `Has` stays false after deletion unless a writer finalizes again.
- A finalization after the started bit was cleared sets a finalized bit again (`markCachedLocked`), so a later delete still unlinks.

Creation and finalization keep the existing ordering around cleanup:
- A creation that set its marker before `DeleteKind` took the lock is included in that deletion attempt. The service's body/message locks and tombstones prevent deleted entries from starting new writers.
- A creation or finalization after that lock is released sets its own marker. Successful removal does not clear markers again after I/O, and failure restores the started bit with OR, preserving any newly recorded state.
- An open reader or append handle can block removal on Windows. Closing it does not finalize a writer, so retryability must come from the retained started bit rather than a later finalized bit.

Deleting entries while their bodies arrive keeps relying on the existing tombstone and `capturedBody.Abort` paths. Removing the session directory at restart, shutdown, and startup remains the backstop.

Alternatives considered:
- Calling `stat` before unlinking: still a syscall and a path per kind.
- Tracking in `capturedBody`: does not cover `AppendFile` or breakpoint retention, and the cache owns its files.
- A separate map: costs more memory than spare bits in the existing entry.

### Data paths after the change

- **Spill:**
  1. Body view: closed memory bodies are shared; cache-backed bodies stream from files.
  2. `hbinWriteEntry` encodes into the zstd encoder through `WriteTo`.
  3. The reused segment buffer writes the segment file.
  4. The entry is replaced in memory.
  5. `BodyCache.Delete` unlinks only files that were started.
- **Save:**
  1. Entry references are listed in ID order.
  2. A spilled entry is copied with `CopyRaw` → `segmentWriter.ReadFrom`, then one 16-byte index write.
  3. An in-memory entry gets its body view (shared, snapshot, or copied while arriving) and is encoded with `encodeTrafficEntry`.
  4. The pair is committed as before.
- **Other readers** of `capturedBody.Reader`: detail views, HAR and traffic export, resend, edit, Copy as cURL. They read through `getTrafficBodyViewInner` or `loadBodyBytesAsReader` and are unaffected apart from no longer receiving a private copy.

### Compatibility, rollback, recovery

On-disk formats and bytes are unchanged, so histories and spill segments written before and after are interchangeable. Rollback is a code revert. The save transaction, backups, and startup recovery are untouched.

### Verification design

- **Store level:**
  - Allocation per `CopyRaw` into a `segmentWriter` stays under 512 B.
  - `ReadFrom` handles short reads, errors, data returned with `io.EOF`, and a sticky error, with exact `pos`.
  - After an `Append` fails partway through a body, the next `Append` decodes correctly.
- **Save:** marginal allocation, meaning the allocation difference between saves of the same session before and after spilling more settled entries, divided by the added on-disk entries, stays under 1 KiB. It is about 32 KiB today.
- **Spill:** allocation per moved entry stays under 16 KiB with 2 KiB bodies (it is over 64 KiB today), and grows by under 1 KiB when the bodies grow from 2 KiB to 8 KiB.
- **Bodies:**
  - Saving 5000 closed 64 KiB in-memory bodies allocates under 10% of their total size.
  - A closed body still reads completely after `Abort`.
  - A reader taken while a body is arriving is unchanged by later writes.
- **Body cache:**
  - Deleting a never-started ID allocates nothing.
  - `Delete` still removes in-progress, preserved, written, and append files.
  - Failed temporary and final unlinks remain retryable without restoring `Has` or changing another kind. Portable removal-failure fixtures cover both paths; open committed/preserved readers and append handles exercise Windows sharing violations.
- **Measurement method:** follow the existing `TotalAlloc` tests. Collect garbage before measuring, keep the spiller goroutine stopped while measuring, and set bounds far from today's values. A pooled zstd encoder costs about 2.3 MB, so codec pools must not differ between runs: collect twice to empty them, pause collection during the run, and pin one P, as `testing.AllocsPerRun` does.

## Risks / Trade-offs

- [Future code mutates a closed body's buffer] → A comment on `capturedBody` states the invariant, the unused `Memory()` accessor is removed, and a test asserts that `Write` after `Close` leaves a shared reader's bytes unchanged.
- [A missed started bit leaves a cache file behind] → The bit is set under the lock before every file creation path, tests cover each path, and session-directory removal remains the backstop.
- [A failed unlink loses its retry marker] → Failed removals restore only the started bit, preserving concurrent state. Tests close blocking Windows handles and verify that the next deletion removes the files.
- [A reused spill buffer carries state across a failed append] → It is reset at the start of every `Append`, and the failure test checks the next entry.
- [Allocation tests are flaky across platforms or under the race detector] → They use marginal measurement, generous bounds (1 KiB against about 32 KiB, 16 KiB against 64 KiB), and run without the spiller goroutine. The race detector's runtime drops pooled objects at random, so tests that bound allocation through codec pools skip under it; allocation tests without pools still run.
- [Process memory still rises during a save because of in-memory encoding and the reference list] → Accepted. Both are bounded by the window or about 32 B per entry and are listed as non-goals. Native observation records the remaining behavior.
