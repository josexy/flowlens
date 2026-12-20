# Tasks

Use the [design](design.md) and the [overview](specs/traffic-overview/spec.md), [shell](specs/desktop-shell/spec.md) and [settings](specs/application-settings/spec.md) scenarios together. For direct Go checks, use the [project flags](../../../../docs/technical/building.md#direct-go-and-mygo-commands). In PowerShell with no pre-existing flags, set the following once.

```powershell
$env:CGO_ENABLED = "0"
$env:GOFLAGS = "-tags=mygo_nowebview"
```

## 1. Persist the layout

- [x] 1.1 Extend the existing traffic detail payload, clone and sanitizer in `setting_service`. Add round-trip tests for legacy settings, independent invalid dimensions, preserved named splits and failed writes. Run `go test ./internal/pkg/database ./internal/services/setting_service`.
- [x] 1.2 Update `SettingsStore` to preview complete layout edits, serialize saves, coalesce divider changes and reconcile success or failure. Test overlapping edits, stale Settings and quick proxy completions, reload and undisturbed drafts with `go test ./internal/desktop/store ./internal/desktop/settings`.
- [x] 1.3 Document the saved choices and upgrade defaults in the traffic table section of `docs/user-guide.md`. Check them against fresh and legacy configuration tests.

## 2. Define the calculations

- [x] 2.1 Build process and host counts with the existing category keys in `internal/desktop/logic`. Test the 12-entry example, tied counts, duplicate labels, unavailable processes, missing hosts, real names matching synthetic labels and overflow on both ends. Assert that both marginals and all ribbons sum to the matching count.
- [x] 2.2 Derive measured, live provisional and unavailable intervals and classify outcomes from row metadata. Test HTTP failures, 200/7, missing RPC status, cancellation, SSE, handshake-only WebSockets, raw TCP and incomplete history with immutable inputs.
- [x] 2.3 Implement clipped time buckets and distinct coverage counts. Compare against a direct overlap count for each range, exact boundaries, points, equal timestamps, very short ranges, quiet periods and long requests. Run `go test ./internal/desktop/logic`.
- [x] 2.4 Add the overview timing and outcome rules to `docs/technical/traffic-metrics-and-har.md`. Check its worked example against the bucket tests and preserve the single-exchange and export semantics.

## 3. Integrate the status bar and overview row

- [x] 3.1 Add both controls before Environment, share the traffic visibility predicate and the preference setters, and route keyboard dismissal back to the initiating control. Test the four states, editor and non-traffic tabs, sidebar changes, breakpoint and update indicators, counter placement and save errors in `internal/desktop/shell`.
- [x] 3.2 Mount the shared overview below both filter bars and above the existing table/detail areas. Test independent hiding, height and share restoration, viewport clamping, HAR drop and filter shortcuts. Assert stable table and detail mounts, selection, scrolling and held arrivals in both orientations.
- [x] 3.3 Add matching English and Simplified Chinese names, tooltips, ranges, counts, breakdowns, empty states and failure messages. Run `task i18n:generate` and `task i18n:check`. Verify the guide's toggle and divider instructions with `go test ./internal/desktop/shell ./internal/desktop/capture`.

## 4. Bind the filtered data and own its lifetime

- [x] 4.1 Observe source and filter revisions for enabled panels. Use the tester clock to verify 250 ms live batching, final refresh, late process and status updates, held arrivals, eviction and clock-only changes. Assert that sorting, selection and idle repaints do not rescan unchanged data.
- [x] 4.2 Aggregate history summaries through `runtime.Run` from a safe snapshot. Test successful and failed replacement, repeated IDs, filter and range changes during work, close, reset and shutdown. Assert no detail, payload or spill reads and no stale actions or results.
- [x] 4.3 Extend capture release tests and benchmarks for hidden, single and dual panels. Verify discarded rows become collectible and no timer or aggregation remains when hidden. Document the working storage and benchmark cases in `docs/technical/memory-diagnostics.md`. Run `go test ./internal/desktop/capture ./internal/desktop/store ./internal/desktop/runtime`.

## 5. Render and interact with the panels

- [x] 5.1 Draw bounded process-to-host ribbons with shared geometry for paint and hit testing. Use keyed labels and the existing process icon widget. Test resizing, stable colors, late or missing icons, node and ribbon hover, keyboard focus, percentages and inactive synthetic groups.
- [x] 5.2 Connect node activation to the active Categories filters. Verify matching results in both panels and the table, deselection, held or replaced sources and sidebar independence. Add the host-then-process example to `docs/user-guide.md` and check it against the interaction test.
- [x] 5.3 Render the stacked chart, selector and localized time readout. Test all five ranges, recent history anchoring, live advance, pending-to-final updates, missing timing, keyboard inspection and focus across refreshes. Verify bucket inspection and presets leave search, tabs and categories intact and document how to read the stacks and unavailable counts.
- [x] 5.4 Add `TestRenderTrafficOverview` cases to the capture and shell fixtures. Exercise minimum and wide sizes, large text, both themes and both languages, including live preview changes. Close testers and check untracked reads, static effects and owned writes. Run `go test ./internal/desktop/capture ./internal/desktop/shell ./internal/desktop/theme`.

- [x] 5.5 Add a per-source time filter after the timeline input. Test interval boundaries, missing and live timings, existing filters, revision isolation and reset in `go test ./internal/desktop/logic ./internal/desktop/store`.
- [x] 5.6 Add a draggable time band, handles, preview, cancellation and clear action. Test reverse drags, movement, resizing, live updates, history replacement and table/distribution linkage while keeping the timeline stable. Verify both themes and languages, update the user guide and timing reference and run `go test ./internal/desktop/capture`.

## 6. Verify the integrated change

- [x] 6.1 Run `task vet:ui`, `task i18n:check` and `go test ./internal/pkg/database ./internal/services/setting_service ./internal/desktop/settings ./internal/desktop/theme ./internal/desktop/logic ./internal/desktop/store ./internal/desktop/runtime ./internal/desktop/capture ./internal/desktop/shell ./internal/app`. Compare failures with the baseline and record any remaining limits.
- [x] 6.2 In PowerShell set `$env:FLOWLENS_RENDER_DIR = Join-Path $env:TEMP "flowlens-overview-renders"` and run `go test ./internal/desktop/capture ./internal/desktop/shell -run TestRenderTrafficOverview -count=1`. Inspect the rendered states for clipping, focus visibility, scale and layout stability. Restore the previous environment value.
- [x] 6.3 Run `go test ./internal/desktop/capture -run '^$' -bench '^(BenchmarkTrafficOverview|BenchmarkTrafficTableLive|BenchmarkTrafficTableStress)$' -benchmem -count=3`. Compare against the existing table baseline at 5,000 live and 100,000 saved rows. Check bounded marks, idle work, churn, allocations and release after closing the history.
- [ ] 6.4 Launch with `task run` and check real pointer and keyboard behavior, tab switching, resizing, a live stream, saved history, theme and language changes, and layout restoration after restart. Record the platform, checks performed and any unavailable native checks.
- [x] 6.5 Run `openspec validate add-traffic-overview-panels --strict --no-interactive` and `git diff --check`. Check documentation links and compare the implementation and acceptance evidence against all three delta specs before marking the change complete.

## Verification record

Tested on Windows amd64 with the project flags above. The package checks in 6.1, the widgets, inspector and editor suites, UI vet and both locale catalogs passed.

- **Traffic overview** — The MyGo tester covered independent toggles, table and detail continuity, history replacement, refresh batching and release. In the 12-entry drag fixture the table and distribution each showed five matches while the timeline retained all 12. Reverse selection, movement, either edge, empty matches, focus loss, live arrivals, a resize during a drag and a capture reset passed. Light and dark renders at 1024 and 1700 DIP covered both languages and enlarged text at the smaller width.
- **Workspace tab return** — The MyGo tester compared the timeline before leaving with the first three frames after returning from an HTTP editor. Both capture and history retained pixel-identical plots with a custom height, divider position and time selection. Separate checks covered a filter change while away, closing a panel from another tab and releasing the saved history.
- **Window visibility** — MyGo tester checks covered a visible window without focus, hidden arrivals, clock ticks, a quick restore, cancellation of queued history results and preservation of a time selection. Temporary counters recorded zero calculations during 100 hidden arrivals and one calculation per open panel on restore.
- **Desktop shell** — The status bar tests covered the four visibility states, tab and sidebar changes, Tab navigation, keyboard activation, dismissal focus and save errors. The focused toggle, total, row selection, breakpoint warning and update indicator were visible together at 1024 DIP.
- **Application settings** — Legacy defaults, invalid dimensions, saved visibility, height and share, reload, overlapping edits, draft isolation and failure rollback passed in the service and store tests.

### Performance

Medians of three runs on an Intel Core i9-14900HX. The table benchmarks compare the earlier baseline with the changed build. Both idle workloads retained zero allocations per operation.

| Table workload | Baseline | With change |
| --- | ---: | ---: |
| 5,000 live rows, idle | 3.97 µs | 4.67 µs |
| 5,000 live rows, patch 100 | 328 µs | 334 µs |
| 5,000 live rows, churn 1,000 | 5.26 ms | 6.37 ms |
| 100,000 rows, idle | 5.34 µs | 5.74 µs |
| 100,000 rows, patch one | 692 µs | 749 µs |

The overview benchmark measures one live patch and refresh, or a history search change including worker completion. The history fixture has one distinct host per entry. Totals include the table and temporary allocations.

| Workload | Hidden | Distribution | Timeline | Both | Bytes allocated with both |
| --- | ---: | ---: | ---: | ---: | ---: |
| 5,000 live rows | 0.11 ms | 1.29 ms | 0.36 ms | 1.50 ms | 684,660 |
| 100,000 history rows | 4.47 ms | 40.15 ms | 11.32 ms | 37.52 ms | 17,256,880 |

Frame latency needs separate measurement. Distribution keeps at most eight nodes per side and 64 links. The timeline keeps at most 160 buckets. The repeated history close test verified that old rows and drawing data become collectible.

### Review fixes and benchmark comparison

The pre-fix workspace and the revised panels were measured on the same Windows amd64 i9-14900HX with Go 1.27.4. The [benchmark commands](../../../../docs/technical/memory-diagnostics.md#table-and-sidebar-benchmarks) run 20 iterations per sample. Each number below is the median of five samples. Allocated bytes include the table and temporary work.

| Workload | Before → after, ms/op | Before → after, B/op | Before → after, allocations/op |
| --- | ---: | ---: | ---: |
| Live 5,000, distribution | 1.096 → 0.745 | 626,175 → 276,983 | 10,348 → 353 |
| Live 5,000, timeline | 0.291 → 0.269 | 120,047 → 43,397 | 555 → 279 |
| Live 5,000, both | 1.201 → 0.846 | 685,030 → 295,865 | 10,634 → 447 |
| History 100,000, distribution | 28.514 → 18.967 | 15,667,356 → 5,163,992 | 250,772 → 549 |
| History 100,000, timeline | 7.750 → 6.760 | 5,569,240 → 1,245,728 | 50,555 → 265 |
| History 100,000, both | 27.789 → 20.008 | 16,528,869 → 5,986,873 | 251,131 → 723 |
| Select 80,000 of 100,000, Categories hidden | 8.225 → 16.564 | 3,799,051 → 3,654,630 | 15,823 → 15,822 |
| Same selection, Structure collapsed | 52.534 → 19.384 | 46,581,328 → 3,475,653 | 898,341 → 15,825 |
| Same selection, Structure open, host branches closed | 52.943 → 19.744 | 46,581,348 → 4,234,994 | 898,342 → 16,923 |

The live workload updates one 2xx status to another, exercising reuse of unchanged drawings. The history search still matches all rows. A separate test checks that changes to abnormal counts, icons and timings refresh the relevant drawing.

The last three workloads slowed during consecutive runs. With Categories hidden a second consecutive run measured 18.88 ms. In a separate comparison, fresh test processes alternated the original selection path and the revised path for five pairs of 20 iterations. The medians with Categories hidden were 9.50 → 8.19 ms, with Structure collapsed 54.10 → 7.44 ms, and with Structure open 52.42 → 8.19 ms. The follow-up below isolates the timing variation.

The full headless checks and targeted race tests passed. The MyGo tester covered resize coalescing, selection rollback and cleanup, tiny ribbons, single points, unequal buckets, hover and keyboard inspection. A simulated quit checked both queued and in-flight divider saves. The native acceptance items below remain separate.

### Consecutive selection runs

On the same Windows machine, one 1,600-selection run moved from performance cores to efficiency cores about eight seconds in. The 20-operation batches on either side took about 7.6 and 18.8 ms per operation. Changing only the test process's allowed core class every 100 operations reproduced the slowdown and reversed it five times in a single mounted window. Several slow batches had no collections. The application and ordinary benchmarks keep the system scheduler's defaults.

Separately, a completed test cleanup retained the closed tester and one history through the rest of its benchmark group. Dropping that reference after closing the tester reduced the median live heap at the start of rounds 2–12 from 104.8 to 3.8 MiB. After cleanup all 12 revised rounds had three goroutines and 265 process handles. The retained history did not grow with each round.

The following comparison starts from the reviewed code above. Both builds ran the complete overview and selection suite in the same order, five rounds of 20 operations per case, with the same core class for both sides. Values are medians. The table averages include the first selection, which builds the time bounds.

| 80,000 of 100,000 history rows | Performance cores, ms/op | Efficiency cores, ms/op | Performance cores, B/op |
| --- | ---: | ---: | ---: |
| Categories hidden | 8.92 → 4.78 | 19.15 → 9.01 | 3,654,508 → 2,977,018 |
| Structure collapsed | 9.89 → 4.77 | 20.12 → 9.19 | 3,475,607 → 2,798,470 |
| Structure open | 9.90 → 5.23 | 19.48 → 11.73 | 4,234,969 → 3,556,947 |

In 11 single-operation runs on performance cores with Categories hidden, the first selection took 9.40 → 9.13 ms. During 1,400 updates in one window on those cores, collections fell from 34 to 26 and total GC pauses from 5.16 to 3.45 ms. These fixtures use consecutive intervals. The benefit of block skipping depends on how intervals overlap in a recording.

### Native acceptance

On Windows amd64, ran `task run` with an isolated profile and a saved history of 240 synthetic exchanges. Used the mouse and arrow keys to switch between All, HTTP, HTTPS, WebSocket, SSE, 5xx and 2xx in restored and maximized windows. Both panels updated without a visible flash or displaced time labels. A temporary Go build overlay logged no loading state between populated filters. After the empty SSE filter the first chart layout was 139 DIP high in the restored window and 159 DIP in the maximized window.

Restarted with an ordinary `task run` build. Both panels reopened. Switching from HTTP to WebSocket with a time selection showed eight matches in the distribution and table while the timeline retained all 28 requests. Clearing the selection restored all 28. Both test processes exited normally. Live capture, appearance and language changes, and restoring custom divider positions after restart remain open under 6.4.
