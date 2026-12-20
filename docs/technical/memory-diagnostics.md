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

An idle application may allocate too little to trigger GC. Go returns free pages gradually, and pools or partially occupied spans can survive several collections. Some renderer caches shrink only on later frames.

Natural recovery includes the desktop's [background heap check](../../internal/desktop/runtime/heap.go).

- **Trigger** — Discarding at least 4,096 rows, or releasing a selected request and response totaling at least 8 MiB when resetting a session, closing details, or leaving live capture. Ordinary row changes do not trigger a check.
- **Timing** — The first check runs after one second. Repeated requests share one pending check, with at least 30 seconds between checks.
- **Threshold** — The worker calls `debug.FreeOSMemory` when heap objects, free pages, and unused span space total at least 32 MiB.

## What FlowLens Keeps on Purpose

| State | Retention and release |
| --- | --- |
| Live capture | The service targets the newest 5,000 entries. Active exchanges, pending writes, and [cache failures](traffic-metrics-and-har.md#capture-memory) can increase this count. Stopping the proxy keeps the session. |
| Open history | All [row summaries](traffic-metrics-and-har.md#history-reads) stay searchable until the history closes or is replaced. Switching pages keeps it open. |
| History indexes | Up to four indexes, evicted least recently used first. The most recent stays cached even if it alone exceeds the estimated 16 MiB budget. |
| HTTP Request Editor | Each workspace can keep two completed image previews from inactive request tabs. Replacing a response, closing its tab, or evicting the preview releases it. |
| Codec pools | Reusable zstd/Brotli buffers. zstd uses a 1 MiB encoder window and rejects decoder windows above 8 MiB. |
| MyGo resources | Text layouts, element states, frame arenas, atlases, and drawing buffers. Native memory is separate from Go heap measurements. |

### Detail Loading

Up and Down defer reads until 120 ms after the last row change. A click or explicit activation skips the delay. Only visible **Raw**, **Body**, or **WebSocket** panes request payloads.

| Source | When the 180 ms deadline starts | When the body is released |
| --- | --- | --- |
| Live capture | When inspection resumes after any keyboard delay. The old subscription stops as soon as the row changes. | When no visible pane needs it or the user leaves live capture. Returning requests a fresh snapshot. |
| Saved history | On the first row change, including the keyboard delay. | The selected body stays available across pane changes until the selection changes or details close. |

One previous view can stay disabled until both panes finish loading, including image decoding and initial form or SSE parsing. Further row changes share the deadline. Timeout, closure, or a failed read releases the old view without waiting for a frame. Slow reads and preview preparation share a loading indicator. On first open it waits 180 ms.

Each live inspector allows one active snapshot read. Its queue holds at most 512 updates and 4 MiB of chunk, message, and error data. Exceeding either limit discards the batch and requests one fresh snapshot. A failed read stops that subscription. Cancellation also releases completed results awaiting main-thread delivery.

Each separate detail window holds one record and its own active previews. Two viewers of one stream share event publication and maintain independent cursors. Switching the main page releases the embedded live preview while separate windows keep receiving updates. A record outside the latest 5,000 remains readable through the session cache. Closing a viewer releases its demand. Deleting a record, resetting its capture or closing its history releases every associated viewer.

These limits apply to pending updates. A visible SSE stream still grows with incoming data. **Raw** appends only the new bytes while the headers and existing body prefix match.

## Application-Owned UI Resources

- **App icon** — `widgets.AppIcon` shares one bitmap decoded at 256 pixels. Title bars and Software Update draw it at 18 and 48 DIPs. GPU textures are per window.
- **Traffic table** — `capture.Table` sorts a borrowed result, then publishes a new immutable sequence of numeric IDs with their positions only for a new order or membership. `widgets.Table` lends MyGo the app's active ID, selected set, column layout and sort signals through `nui.Table`. The native list keeps missing selection keys until FlowLens prunes them. A bulk shrink replaces the set contents and releases old map capacity.
- **Cells** — Mounted cells of a row share a single signal pointing at the record for its ID and position. Their final cleanup removes that row's signal. Replacing the record with the same ID updates the visible values without submitting the list again. The process icon cache holds at most 256 bitmaps, with subscriptions scoped to mounted consumers.
- **Labels** — Traffic cells shape at most 256 UTF-8 bytes including the ellipsis, without splitting runes. Search, sort, copy, inspection and export use the full value.
- **Choices and menus** — Inputs own their selected values separately from the available choices. A context menu computes its items only while open. Dropdowns may prepare choices while closed. Unmounting releases the anchor. A source replacement dismisses row actions, and deferred commands recheck the source and records before use.
- **Text** — Compatible panes reuse the mounted editor. Changing records replaces its buffer and selection, even for identical text. Hidden panes release obsolete data. **Fmt** requires a body under 512 KiB. Read-only syntax highlighting stops at 524,288 UTF-16 code units overall or 131,072 on one line.
- **Hex** — The first paint uses the measured pane size. Only visible rows and limited overscan add storage to the source bytes. Export slices the original string after the user chooses a destination.
- **Images** — One decoder runs at a time. Raster previews fit within 2,048 × 2,048 pixels, though some codecs allocate full-size scratch buffers. Leaving a preview cancels unfinished work. Only HTTP workspace tab switches can retain completed previews. Cached SVG sources are limited to 256 KiB each.
- **gRPC** — [Message paging](traffic-metrics-and-har.md#grpc-history-and-message-paging) keeps one unfinished page and one write completion signal per direction. A completed client tab keeps its messages and original definition available without a connection, writer goroutine or open writer handles. Close the tab or repeat the call to release the result. Hiding both message panes releases the history reader and decoder once any explicit read finishes.
- **WebSocket** — [Deferred messages](traffic-metrics-and-har.md#websocket-payloads) keep a text preview or binary size until the user opens them. Reading one message from HBIN may require decompressing the preceding data again.

### Live and Snapshot Policies

The [Overview timeline](traffic-metrics-and-har.md#overview-timeline) tracks the earliest request per observed upstream connection using metadata only. When the live index exceeds twice the row cap, it retains only connections represented in the current window. The history loader builds the index during validation and retains only connections shared by multiple rows until the history closes or is replaced.

Live capture uses `logic.TrafficLive`: the filter caches per-entry matches and reuses its buffers, and the sorter caches comparison values by ID. History uses `logic.TrafficSnapshot`:

- A successful `ListHistoryEntries` hands its result array to the store, which compacts nil entries in place. Duplicate IDs fail the load and keep the previous history. Published records are immutable, so test backends return clones of their fixtures.
- Filtering borrows the source when no search, tab, category or time filter applies. A category change reuses the current search result. A contiguous time selection over a large history borrows the matching range. Disjoint matches use a buffer that appends consecutive rows in runs. Owned filter buffers are compacted when their capacity exceeds `max(64, 4 * length)` and released when empty or on release.
- `Version` changes with every snapshot result, even when IDs and lengths match. `BaseVersion` changes only with the source or search/tab, so category facets can follow data outside the selected subset.
- Sorting keeps only the ordered pointers. Sort keys, including lowercase copies of long text, are temporary, so text sorts still have a transient peak.

Every filter and sort result is borrowed until the next refresh or release. Background actions and deletion must copy what they keep.

## Sidebar Cache Lifetimes

- **Categories** — Facets follow the source, `BaseVersion`, selected hosts and processes, and locale. The structure tree follows `Version`. Category search filters the prepared items. Live data changes are coalesced over 250 ms. User edits refresh immediately. The three groups use one outer scroll range, with each native list or tree laying out a bounded viewport.
- **Structure** — Collapsing this group cancels pending work and drops the tree. In histories with more than 5,000 matching rows a cancelable worker builds the host list and the paths needed for expanded branches and the active leaf. A new selection supersedes the previous calculation. The job borrows immutable summaries through a private copy of the pointer slice.
- **Hiding Categories** — Leaving the page or collapsing the sidebar releases the derived rows, summaries, tree, menus and pending refresh. The same source keeps search, filters, expansion and scroll position. Reopening prunes invalid expansion keys. A temporary table filter preserves expansion. Closing or replacing the source clears the previous source's navigation even while hidden.
- **Saved sessions** — The history store owns immutable metadata. The sidebar creates visible rows plus overscan. The keyboard cursor uses the session key independently of which history is installed. A new metadata revision, scrolling away or hiding the sidebar dismisses the menu.

The MyGo window can retain style capacity after releasing records. `TestHistoryMemoryCyclesSettleAfterCollection` reports the first remount separately, then checks four more 100,000-record cycles with two forced collections per heap sample. It checks weak references to discarded records from every cycle. Compare the steady growth with the 2 MiB bound, and profile the first remount independently if it changes.

## Table and Sidebar Benchmarks

Run allocation benchmarks separately from profiling. For PowerShell or existing Go flags, use the [direct build settings](building.md#direct-go-and-mygo-commands) and set `$env:FLOWLENS_TABLE_HEAP_DIR` to a local directory for the heap profile.

```sh
export CGO_ENABLED=0 GOFLAGS=-tags=mygo_nowebview
go test ./internal/desktop/capture -run '^$' -bench '^BenchmarkTraffic(TableStorage|TableStress|TableLive|TableLongPathScroll|TableViewport)$' -benchmem -benchtime=20x -count=3
go test ./internal/desktop/capture -run '^$' -bench '^Benchmark(HistorySidebar|CategorySidebar)$' -benchmem -benchtime=20x -count=3
go test ./internal/desktop/capture -run '^$' -bench '^Benchmark(TrafficOverview|TimelineSelection)$' -benchmem -benchtime=20x -count=5

# Keep one window open for the whole run. Use 1x to measure the first selection.
go test ./internal/desktop/capture -run '^$' -bench '^BenchmarkTimelineSelection$/^Rows100000$/^Table$' -benchmem -benchtime=3000x -count=1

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
| `TrafficOverview` | Compare hidden, distribution, timeline and both panels during a live update at 5,000 rows or a filter change over 100,000 history summaries. |
| `TimelineSelection` | Alternate two 80,000-row selections across 100,000 history rows with Categories hidden, Structure collapsed or Structure open. `ui-us/op` measures the selection edit through its first frame. Total time includes pending jobs and result delivery. |

The timeline uses search, tab and category matches. A drag preview changes only the overlay. On release, the table and distribution share the selected rows. Live arrivals, clock ticks and resizing share a 250 ms refresh interval. History resize events coalesce over 100 ms even while a previous calculation is pending. A history job temporarily owns a slice of immutable row pointers.

For more than 5,000 immutable timeline rows, the first selection records the earliest and latest starts and ends for each group of 128 rows. These bounds take about 25 KiB per 100,000 rows and hold no record references. Later selections can accept or skip whole groups. Partial matches and groups with missing times still get an exact check where needed. Unordered or highly overlapping data can require a full scan. Ordinary filters and source changes invalidate the bounds. Clearing the selection or closing the history releases them.

An unsorted, contiguous selection above 5,000 rows covering at least half of the timeline can also borrow the matching part of the table's immutable ID array at the same revision. A smaller or disjoint result uses its own IDs. Sorting disables reuse.

For repeated benchmarks, compare a single long run with multiple fresh windows in one process. `TestClosedTesterReleasesHistoryBetweenRounds` checks that completed cleanup callbacks release the window's rows and chart. On hybrid CPUs, record which core class runs each batch or restrict only the test process to one class for matched comparisons. A scheduling change can double elapsed time even during a batch with zero collections. See the [Windows measurements](../../openspec/changes/archive/2026-12-20-add-traffic-overview-panels/tasks.md#consecutive-selection-runs).

Distribution counts process identities by their existing components and formats a filter key per group. It drops the frequency maps after reducing them to at most eight nodes per side and 64 links. Visible labels use the table's 256-byte preview limit. Tooltips and filters retain the full values. The timeline keeps up to 160 buckets. A live patch that leaves the displayed data unchanged can reuse the ribbon geometry or chart series while still advancing the source revision. Closing a panel cancels its job and timer and releases the drawing data. No chart reads payloads or spilled entries.

While MyGo reports the main window hidden, the overview keeps the last drawing mounted, cancels refresh timers and history jobs, and stops observing traffic and filter revisions for aggregation. Restoring the window triggers one refresh per open panel using current matches. Updates received while hidden do not queue individual chart rebuilds.

Switching to a request tab removes the chart views and their subscriptions. The table keeps the previous layout measurements for the first frame on return. An open history also keeps one compact summary per enabled panel, without references to rows or UI elements. Reuse requires the same session, data and filter revisions, time range and grouping limit. Closing a panel releases its summary. Closing or replacing the history releases both. Live capture always calculates from current rows on return.

A warmed idle frame can create zero rows or cells. Use `mounted-rows` to measure the retained viewport, and `TestVisibleCellBuildsDoNotGrowWithTotalRows` to verify the displayed status changes under repeated patches. The optional `BenchmarkTrafficSetRows` alternates two row positions to measure structural updates including native key validation. Its workload changed in MyGo 1.0.

Compare medians of matched runs. `B/op` is cumulative allocation, not retained or peak memory. Table bookkeeping, selection, UI heap, and source records are separate measurements; do not add whole-process profiles to them. Process-memory claims need real HBIN files and native idle/recovery runs; native acceptance for this work is still open in the [archived change's tasks](../../openspec/changes/archive/2026-11-27-reduce-history-table-retained-memory/tasks.md).
