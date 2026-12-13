# Memory Diagnostics

Use the diagnostic server to distinguish retained Go objects, reusable heap pages, and native process memory.

## Profiling a Running Instance

Set `FLOWLENS_PPROF_ADDR` to a literal loopback IP and port. The server is disabled by default and closes with the application.

```powershell
# Windows
$env:FLOWLENS_PPROF_ADDR = "127.0.0.1:6060"
& "$env:LOCALAPPDATA\Programs\FlowLens\FlowLens.exe"
```

```sh
# macOS
FLOWLENS_PPROF_ADDR=127.0.0.1:6060 /Applications/FlowLens.app/Contents/MacOS/FlowLens

# Linux
FLOWLENS_PPROF_ADDR=127.0.0.1:6060 flowlens
```

| Endpoint | Purpose |
| --- | --- |
| `/debug/pprof/` | Go heap, allocation, goroutine, CPU, and trace profiles |
| `POST /debug/flowlens/collect` | Force collection, wait for cleanups, return free pages to the OS, and report memory at each stage |

Use `curl.exe` instead of `curl` in Windows PowerShell.

```sh
# Measure what collection can reclaim.
curl -X POST http://127.0.0.1:6060/debug/flowlens/collect

# Capture a heap profile after GC; repeat after the workload as after.pprof.
curl -o before.pprof 'http://127.0.0.1:6060/debug/pprof/heap?gc=1'
go tool pprof -sample_index=inuse_space -top -base before.pprof after.pprof

# Inspect goroutines identified as leaked by the runtime.
curl 'http://127.0.0.1:6060/debug/pprof/goroutineleak?debug=1'
```

Measure natural recovery in a separate run at 0, 30, 120, and 300 seconds after the workload. Save `/debug/pprof/heap` without `gc=1` and do not call the collect endpoint. Record Process, object memory, and Held alongside each profile; diagnostic requests also allocate memory.

Keep the binary revision, data, window size, DPI, theme, columns, selected body, capture state, and accessibility-client activity matched between runs.

### Interpreting the Collect Report

| Field | Meaning |
| --- | --- |
| Process | OS process memory, including allocations outside Go |
| Heap in use | Go heap objects, including garbage awaiting collection |
| Kept for reuse | Free heap pages and unused space within heap spans |
| Held | Go memory not returned to the OS: objects, reusable heap, stacks, and overhead |

Falling object memory after collection indicates reclaimable garbage. If it stays high across repeated matched cycles, inspect profiles for retained objects. High **Kept for reuse** can reflect capacity or fragmentation; a persistent Process/Held gap calls for native profiling. Neither establishes a leak on its own.

Heap profiles can lag by two GC cycles. Use runtime counters for recovery curves and profiles for allocation-site attribution.

## Why Memory Stays High While Idle

Little allocation can delay GC, pools and cleanups can survive additional cycles, and Go returns free pages gradually. Partly occupied spans and renderer caches may remain after payloads are released. Some UI caches need subsequent frames to trim.

When discarding at least 4,096 rows or closing an inspection with at least 8 MiB of HTTP body data, the desktop schedules a background check after one second. If Go still holds at least 32 MiB of heap objects, free pages and unused span space combined, it calls `debug.FreeOSMemory`. The check runs at most once every 30 seconds and coalesces repeated releases. Ordinary row changes do not request it. A natural recovery run includes this application behavior.

## What FlowLens Keeps on Purpose

| State | Retention and release |
| --- | --- |
| Live capture | Newest 5,000 entries plus older in-progress exchanges and records waiting for a spill retry. Bodies above the configured threshold (10 KiB by default) spill to disk. Clear or restart releases the live window. |
| Open history | Table/filter metadata for all rows. Closing or replacing the history releases it; switching workbench pages keeps it open. |
| Selected body and editor response | Live capture keeps one disabled view during arrow navigation and for up to 180 ms of replacement loading after the 120 ms pause. History counts the navigation delay toward its 180 ms limit. Further selections do not extend a running loading deadline. Formatted text is unavailable at or above 512 KiB. |
| History indexes | Up to four recent indexes with an estimated 16 MiB budget. The newest survives even if it alone exceeds the budget. Contiguous IDs share one starting ID and store just two offsets per row. |
| Codec pools | Reusable zstd/Brotli buffers. zstd uses a 1 MiB encoder window and rejects decoder windows above 8 MiB. |
| MyGo resources | Text layouts, element states, frame arenas, atlases, and drawing buffers. Native memory is separate from Go heap measurements. |

History scans skip unused headers, trailers, certificates, and TLS fields. A scan shares repeated short strings and equal adjacent metadata among immutable summaries. The lookup table is discarded when the scan ends. Export, resend, Copy as cURL, and Edit Request load full records when needed.

Live and history details request bodies when Raw, Body or WebSocket is visible. Leaving live capture detaches the subscription and releases the body. A live selection allows one active body read and at most 512 queued updates or 4 MiB of queued data. Overflow discards the batch and requests a fresh snapshot. A failed read detaches the stream. Cancellation drops completed results even while the UI thread is busy. A visible SSE body still grows with the stream, and Raw appends new bytes while the response headers and existing prefix match.

The WebSocket list keeps previews of spooled messages and large HBIN messages. Opening a message reads its full payload on demand. HBIN can require sequential decompression up to that message. Hex selection export waits for a destination and passes the selected byte range of the original string to the background writer.

Raster previews use a single decoder slot and scale large images to a 2,048-pixel longest side. Some codecs still allocate temporary full-size pixels. Leaving a preview releases its bitmap, with one exception for switching workspace tabs. The HTTP editor can keep two recent inactive previews per workspace, each a scaled raster or an SVG from at most 256 KiB of source. Eviction, response replacement and tab closure release the cached preview immediately. Unfinished decodes are canceled.

## Application-Owned UI Resources

- **App icon:** `widgets.AppIcon` shares one bitmap decoded at 256 pixels; title bars and Software Update draw it at 18 and 48 DIPs. GPU textures are per window.
- **Traffic table** — `capture.Table` sorts a borrowed result, then publishes a new immutable sequence of numeric IDs with their positions only for a new order or membership. `widgets.Table` lends MyGo the app's active ID, selected set, column layout and sort signals through `nui.Table`. The native list keeps missing selection keys until FlowLens prunes them. A bulk shrink replaces the set contents and releases old map capacity.
- **Cells** — Mounted cells of a row share a single signal pointing at the record for its ID and position. Their final cleanup removes that row's signal. Replacing the record with the same ID updates the visible values without submitting the list again. The process icon cache holds at most 256 bitmaps, with subscriptions scoped to mounted consumers.
- **Labels** — Traffic cells shape at most 256 UTF-8 bytes including the ellipsis, without splitting runes. Search, sort, copy, inspection and export use the full value.
- **Choices and menus** — Inputs own their selected values separately from the available choices. A context menu computes its items only while open. Dropdowns may prepare choices while closed. Unmounting releases the anchor. A source replacement dismisses row actions, and deferred commands recheck the source and records before use.
- **Viewer memory** — Hex uses the measured content box before the first paint and keeps only the original bytes, visible rows and bounded overscan. A large logical offset does not require a per-row ID array. Compatible text panes stay mounted while a new document replaces the old buffer and selection. Hidden panes drop obsolete data on replacement.

### Live and Snapshot Policies

Live capture uses `logic.TrafficLive`: the filter caches per-entry matches and reuses its buffers, and the sorter caches comparison values by ID. History uses `logic.TrafficSnapshot`:

- A successful `ListHistoryEntries` hands its result array to the store, which compacts nil entries in place. Duplicate IDs fail the load and keep the previous history. Published records are immutable, so test backends return clones of their fixtures.
- Filtering borrows the source when no search, tab, or category filter applies and owns a result buffer only for the filters in use. A category change reuses the current search result. Buffers are compacted when their capacity exceeds `max(64, 4 * length)` and released when empty or on release.
- `Version` changes with every snapshot result, even when IDs and lengths match. `BaseVersion` changes only with the source or search/tab, so category facets can follow data outside the selected subset.
- Sorting keeps only the ordered pointers. Sort keys, including lowercase copies of long text, are temporary, so text sorts still have a transient peak.

Every filter and sort result is borrowed until the next refresh or release. Background actions and deletion must copy what they keep.

## Sidebar Cache Lifetimes

- **Categories** — Facets follow the source, `BaseVersion`, selected hosts and processes, and locale. The structure tree follows `Version`. Category search filters the prepared items. Live data changes are coalesced over 250 ms. User edits refresh immediately. The three groups use one outer scroll range, with each native list or tree laying out a bounded viewport.
- **Hiding Categories** — Leaving the page or collapsing the sidebar releases the derived rows, summaries, tree, menus and pending refresh. The same source keeps search, filters, expansion and scroll position. Reopening prunes invalid expansion keys. A temporary table filter preserves expansion. Closing or replacing the source clears the previous source's navigation even while hidden.
- **Saved sessions** — The history store owns immutable metadata. The sidebar creates visible rows plus overscan. The keyboard cursor uses the session key independently of which history is installed. A new metadata revision, scrolling away or hiding the sidebar dismisses the menu.

The MyGo window can retain style capacity after releasing records. `TestHistoryMemoryCyclesSettleAfterCollection` reports the first remount separately, then checks four more 100,000-record cycles with two forced collections per heap sample. It checks weak references to discarded records from every cycle. Compare the steady growth with the 2 MiB bound, and profile the first remount independently if it changes.

## Table and Sidebar Benchmarks

Run allocation benchmarks separately from profiling. In PowerShell, set `$env:CGO_ENABLED = "0"` and `$env:FLOWLENS_TABLE_HEAP_DIR` instead of the inline variables.

```sh
export CGO_ENABLED=0
go test ./internal/desktop/capture -run '^$' -bench '^BenchmarkTraffic(TableStorage|TableStress|TableLive|TableLongPathScroll|TableViewport)$' -benchmem -benchtime=20x -count=3
go test ./internal/desktop/capture -run '^$' -bench '^Benchmark(HistorySidebar|CategorySidebar)$' -benchmem -benchtime=20x -count=3

# Heap profile of one warmed workload, written to FLOWLENS_TABLE_HEAP_DIR.
FLOWLENS_TABLE_HEAP_DIR=/tmp/flowlens-profiles go test ./internal/desktop/capture -run '^$' -bench '^BenchmarkTrafficTableStress$/^Rows50000$/^Idle$' -benchtime=1x -memprofilerate=1 -count=1
go tool pprof -sample_index=inuse_space -top /tmp/flowlens-profiles/BenchmarkTrafficTableStress-Rows50000-Idle.pprof
```

| Benchmark | Measures |
| --- | --- |
| `TableStorage` | Filtering, sorting, row identity and selection storage after two GCs with the source records kept alive. Includes selection clear and shrinking to two rows before native table mount. |
| `TableStress` | Warmed UI heap above prepared table storage. The mutable `Patch1` case uses the live policy. |
| `TableLive` | Live updates with selection, sorting, and churn. |
| `TableLongPathScroll` | Newly visible rows with 64-byte to 64-KiB paths. |
| `TableViewport` | Mounted rows, new cells per frame and UI heap at 1160 DIP wide, three heights and 5k/50k/100k rows. The tester reports cumulative nodes made and binding evaluations before timing. |
| `HistorySidebar` | UI for 100 and 1000 sessions at 240 × 714 DIP, excluding metadata. |
| `CategorySidebar` | Derived data and UI for 100k rows, with and without search changes, excluding records. |

A warmed idle frame can create zero rows or cells. Use `mounted-rows` to measure the retained viewport, and `TestVisibleCellBuildsDoNotGrowWithTotalRows` to verify the displayed status changes under repeated patches. The optional `BenchmarkTrafficSetRows` alternates two row positions to measure structural updates including native key validation. Its workload changed in MyGo 1.0.

Compare medians of matched runs. `B/op` is cumulative allocation, not retained or peak memory. Table bookkeeping, selection, UI heap, and source records are separate measurements; do not add whole-process profiles to them. Process-memory claims need real HBIN files and native idle/recovery runs; native acceptance for this work is still open in the [archived change's tasks](../../openspec/changes/archive/2026-11-27-reduce-history-table-retained-memory/tasks.md).
