# Design

## Context

See the [proposal](proposal.md#why) and the [overview contract](specs/traffic-overview/spec.md). The live table keeps up to 5,000 rows and can hold arrivals while the user reads. An opened history provides immutable [row summaries](../../../../docs/technical/traffic-metrics-and-har.md#history-reads) for the entire session. The existing inspector timeline describes one exchange. This view compares exchanges on a shared clock.

## Goals / Non-Goals

**Goals**

- Make the panel totals explainable from the current table and keep navigation, selection and detail readers intact.
- Keep redraw cost proportional to visible nodes and time buckets. Perform no chart work with both panels closed.

**Non-Goals**

- No new capture events, payload reads, spill scans, per-message timeline or new shortcut bindings.
- No per-request waterfall, byte weighting or changes to the inspector's timing model.

## Decisions

### 1. Put the overview above the entire table and detail split

The position follows the filter controls in both [live capture](../../../../internal/desktop/capture/workspace.go) and [history](../../../../internal/desktop/capture/history.go). This keeps the filter and search controls in place when a chart opens. A strip inside the table pane would lose much of its width when details move to the right.

```text
+------------------------------------------------------------------------+
| Proxy toolbar                                                          |
| Capture | History | Request ...                                        |
| All  HTTP  HTTPS  WebSocket  SSE  gRPC ...                   Search    |
+-----------------------------------+------------------------------------+
| Traffic distribution          [^] | Traffic timeline  12 [All time] [^]|
|                                   | + Other active     # Abnormal      |
|                                   |                #                   |
| App A  8  ============->  X  6    |          #     +     +             |
|            \\                     |          +     +     +             |
| App B  4  ===---------->  Y  6    |    +     +     +     +     +       |
|                                   |   0s    1s    2s    3s    4s       |
+-----------------------------------+------------------------------------+
| Traffic table and existing detail split                                |
+------------------------------------------------------------------------+
|              Session total / selected      [Flows][Time] [i][...][View]|
+------------------------------------------------------------------------+
```

The diagram abbreviates the status icons. The status bar spans the main window. The overview occupies only the content column. The distribution title shows the source and matching count in a tooltip on hover or keyboard focus. The timeline keeps its count beside the title. Its tooltip reports the source, the number of distinct entries overlapping the range and the number missing timing.

| Distribution | Timeline | What remains above the table |
| --- | --- | --- |
| Off | Off | No overview height, divider or focus target |
| On | Off | Distribution fills the row |
| Off | On | Timeline fills the row |
| On | On | Distribution on the left, timeline on the right, initially 50/50 |

- In [shell](../../../../internal/desktop/shell/statusbar.go), reuse the actual traffic-table visibility predicate behind the detail layout control. Add two 24 DIP icon toggles before Environment, with a persistent pressed style, accessible state and localized show/hide tooltips. Keep the counter centered, including with an update dot or waiting breakpoints. An active editor hides these actions even with Capture selected in the sidebar.
- In `capture.Workspace`, reuse one overview builder in both page branches. Keep the existing table/detail area, its HAR drop target and its live surface lifetime mounted. Use an outer vertical `nui.Splitter` in DIP with a collapsible leading pane, following the hidden divider treatment in [PercentSplitter](../../../../internal/desktop/widgets/splitter.go). Use `widgets.PercentSplitter` with independent hidden panes inside. Scope conditional rendering to the overview and individual panels.
- Start at 200 DIP. Accept preferred heights of 144–360 DIP and distribution shares of 30–70%. Cap the displayed height at half of the area below the filters. Constrain each visible pane to at least the smaller of 280 DIP and half the available width. If space is tight, reduce labels and tick density, move the legend below the header and reduce node slots. Automatic clamping never writes back a preference.
- Route a header chevron and its status action through the same setter. On keyboard dismissal, return focus to the matching mounted toggle through the shell. Let native buttons, the range selector, splitters and chart handle their keys. Keep the existing filter shortcut and table navigation. A layout action must never select, inspect or export a row.

### 2. Share the filtered source before time selection

Use [capture.Source](../../../../internal/desktop/capture/source.go) and its [FilterStore](../../../../internal/desktop/store/filter.go). The timeline reads the intersection of search, tab and category filters. The table and distribution use `Filtered()`, which additionally applies the selected time interval. Keep separate revisions so a drag cannot shrink the timeline or launch a second chart calculation. Categories keeps `Base()` for independent facets. Viewport, sort, highlights and row selection do not change either population.

The [current filter list](../../../../internal/desktop/logic/traffic_filter.go) includes 1xx through 5xx in addition to the types listed in the [capture specification](../../../specs/traffic-capture/spec.md#requirement-traffic-filtering). Keep the existing table behavior. A gRPC 200/7 row still matches 2xx and contributes to the abnormal subset in the chart.

For example, 8,000 records in a capture can yield 200 matches among 5,000 retained rows. The status bar still says 8,000. Distribution accounts for all 200. If 12 lack timing and 80 of the remaining 188 overlap the chosen time range, the timeline can explain all three numbers. A row held outside the window joins only when the table accepts it.

| Owner | Responsibility |
| --- | --- |
| `internal/desktop/logic` | Pure grouping, outcome and interval rules, top groups, bucket counts and stable identifiers |
| `internal/desktop/capture` | Mounted source, refresh scheduling, range choice, geometry, hover, focus and chart presentation |
| `internal/desktop/shell` | Traffic-only actions, layout failure notification and status focus |
| `internal/desktop/store` and `setting_service` | Observable preferences, serialized saves, validation and durable state |

No second list of captured exchanges or chart-specific proxy subscription is needed.

### 3. Draw a two-column Sankey diagram

The pinned Nuxt chart supports stacked bars but has no Sankey layout. Two fixed columns allow a small deterministic layout with MyGo paths. A general graph engine would add a dependency and layout choices that this diagram does not need.

1. Count each filtered row once by `TrafficProcessCategory` and `TrafficCategoryHost` using the [shared grouping rules](../../../../internal/desktop/logic/traffic.go). Keep distinct process keys even when names match. Unidentified includes unavailable and remote identities under the existing category key. A missing host gets a labeled placeholder. Use typed group identities so a real host called “Other” stays filterable.
2. Rank each side by descending count, breaking ties by stable key. Aim for five to eight slots per side, capped at eight and reduced to fit the measured label height. Reserve a slot for Other when needed and retain an explicit unidentified group where space permits. In a second pass, map each endpoint to a displayed group and increment one pair counter. This bounds the diagram at 64 ribbons even for a history with 100,000 distinct hosts.
3. Keep labels in non-overlapping rows. Allocate the colored strips and their adjoining ribbon widths proportionally to counts. Within a strip, order segments by the opposite side's display order. Assign rounding residue to the last segment. Use a stable destination color for the strip and ribbons, with muted colors for synthetic groups.
4. Draw closed cubic curves with `ui.Path.CubeTo` and `Painter.FillPath`. Reuse the same paths for `Path.Contains` in reverse paint order. Rebuild geometry on new aggregates or size changes. Hover only changes emphasis. Use keyed native buttons for selectable labels and `widgets.ProcessIcon` for identified apps. An absent icon uses the existing placeholder.
5. Show count and percentage of all filtered rows for a node or pair. Highlight linked endpoints and dim unrelated paths. Invoke `ToggleHost` or `ToggleProcess` on the current source. Existing selections within a dimension combine by OR, across dimensions by AND. Display selected state and allow a second activation to clear it. Other and missing-host nodes offer information only. Categories remains available to clear selections hidden by a new filter.

For A→X = 6, A→Y = 2 and B→Y = 4, A owns 8 of 12 entries. Hovering A→Y shows 2 of 12 (16.7%). Activating Y leaves six matches across A and B. Activating A then leaves two. Removing A restores the six Y matches.

### 4. Count activity over time, with failures as a subset

Each bar answers “How many distinct requests were active at any point in this interval?” This keeps a long stream visible between bursts. Two sequential requests can share a bar, and a long request can appear in multiple bars. Use the header count for distinct entries across the range.

Follow the existing [transport timing rules](../../../../docs/technical/traffic-metrics-and-har.md#timing-sources). Read Unix microseconds from request metrics start and response metrics end. Keep all input values immutable. Never substitute a capture arrival, error timestamp, request-write end or connection setup duration for a missing boundary.

| Row | Contribution |
| --- | --- |
| Ordered, known start and end | Span from start up to but excluding end. An equal pair is a point observation. |
| Live HTTP, SSE or native gRPC with an observed start and still awaiting or receiving a response | Extend only the drawing to the refresh instant. Replace this provisional end on the next accepted update. |
| WebSocket | Measured handshake only, irrespective of subsequent frames. |
| TCP, missing start, inverted interval, terminal exchange without end, incomplete history or HAR | Include in distribution and the unavailable breakdown. A timed-out request with no end can still be a known failure. |

Treat a missing response as awaiting only for a started live exchange with a pending or completed request and no terminal error. An explicitly pending response can continue after the upload finishes. A failed or canceled exchange never runs indefinitely just because its end is unknown. Pausing admission does not finish existing streams.

Use one abnormal flag per entry. Count an explicit transport failure, a traffic error other than cancellation alone, HTTP 400–599 or a present, valid, final nonzero code from `GRPCResult`. Missing or invalid RPC status supplies no evidence of failure or success. Use the observed outcome to recolor the whole measured interval, including earlier buckets. Unknown outcomes remain in **Other active**. Red never adds a second copy of a request.

| Input relative to the display start | 0–1 s | 1–2 s | 2–3 s |
| --- | ---: | ---: | ---: |
| A, [0, 3), HTTP 200 | 1 | 1 | 1 |
| B, [1, 2), HTTP 200 / gRPC 7 | 0 | 1 | 0 |
| C, measured point at 2 s | 0 | 0 | 1 |
| **Total active** | **1** | **2** | **2** |
| **Of which abnormal** | **0** | **1** | **0** |

#### Range and buckets

- All time spans the earliest usable start to the latest measured or provisional end. A recent window uses the current clock for live data and the latest usable end in the filtered history for saved data. Clip spans to the chosen range before counting. Count out-of-range entries separately from those with unavailable timing. Changing the preset also clears an explicit selection.
- Start each new source at All time. Keep the chosen range with that source while navigating. Discard it on source replacement or application exit. Only a visible recent live range or a visible open exchange needs clock ticks.
- Target one bar per 7 DIP of plot width, up to 160. Use strictly increasing integer boundaries and reduce the count for very short spans. Give a point at the last displayed instant one microsecond of display coverage so it has a bucket, including when every observation has the same timestamp. Preserve its actual zero duration in the data.
- For each clipped positive interval use its first and last covered buckets, indexing the last at end minus one microsecond. Increment at the first and decrement after the last in separate total and abnormal difference arrays. Prefix sums yield the stacks `total - abnormal` and `abnormal` in linear time over entries plus buckets. Test boundaries against a simple overlap count.
- Use `nui.Chart` with `ChartBar`, `ChartStackStandard` and `SetTimeData` at bucket centers. Follow the [memory chart](../../../../internal/desktop/memstats/view.go) pattern for reactive time data. Disable live interpolation and legend toggling. Use blue and red theme shades with labels. The built-in description lists series values. Add a compact readout bound to the selected bucket for local start, end, total and abnormal count. Preserve a focused time across refreshes when it remains in range, since publishing new chart data clears the selected index.

#### Drag across the timeline

Keep the chart and its keyboard readout mounted. Overlay a translucent band and two outlined handles in the active theme. A horizontal drag outside starts a new selection in either direction. Drag the interior to move it or a handle to adjust one end. Clamp at the plot edges. A click without a drag still inspects a bucket. A visible, keyboard-accessible clear action restores the full filtered list.

Use the axis at pointer press for the entire gesture. Keep preview state on the mounted view and publish an absolute half-open interval in Unix microseconds only at release. Use the same overlap rules as the bars, including provisional live requests, point observations and unavailable times. Reconcile row selection and details through ordinary table filtering. A new selection changes neither the timeline input nor the session count.

Each source owns its transient interval. Discard an unfinished gesture on cancellation, unmount or source replacement. Clear the interval on source reset, preset change or explicit panel closure. Preserve it through resizing and navigation to a different tab. Keep the clear control reachable even if the interval contains no matches or is outside the current range.

### 5. Bound refresh work and reject obsolete results

- **Window visibility.** Observe MyGo's `WindowHidden()` before reading traffic and filter revisions. When hidden, cancel timers and history jobs and keep the last drawing mounted. On restore, skip the prior throttle delay and refresh each enabled panel once. Losing focus alone does not pause the panels.
- **Workspace tabs.** Dispose the panel views, subscriptions, timers and jobs when leaving the table. Seed the next mount with the last available area, panel and chart sizes until MyGo finishes measuring. An unchanged open history may reuse one completed summary per panel after validating the full input revision. Drop the summary on panel closure or source reset. Live capture recomputes on return.
- **Live.** Follow the [Categories refresh pattern](../../../../internal/desktop/capture/category.go). Coalesce arrival and clock updates into a single refresh at most every 250 ms with a final scheduled refresh. Process explicit filter, source and visibility changes promptly. A synchronous pass is bounded by 5,000 rows. Measure it under churn. Skip distribution for clock-only changes, skip closed panels entirely and never scan rows during paint.
- **History.** Copy the borrowed slice of immutable summary pointers before the next filter refresh. Use `runtime.Run` for aggregation with cancellation checks during both passes. Release the temporary slice after completion or cancellation. Return compact counts, labels, icon keys and time series only. Coalesce resize changes that affect the group or bucket limit. Ordinary repaints and pointer movement reuse the result.
- **Identity.** Track the mount, source kind, installed history key where applicable, source generation, filtered revision, enabled panels, range and bucket or group capacities. Cancel superseded jobs. Check identity again on the UI thread before publishing and validate the current source, filter and node key before applying a gesture. Reused numeric IDs cannot identify a source.
- **Transitions.** While a replacement history loads, clear interactive targets and show a disabled loading state. A failed load rebuilds from the still-installed history. Empty source, zero matches, no timed entries and a quiet time range have distinct messages. On a failed aggregate, dismiss stale results and offer retry for that source. On unmount, reset or shutdown, cancel timers and jobs, dismiss tooltips, and drop paths, references and chart state. Reopening reads current data immediately.
- **Presentation.** Build each view once. Publish accepted results through main-thread signals, bind getters to presentation changes and explicitly repaint custom drawing from a scoped watch. Workers never read signals, theme or localized text. Localize labels, ranges, empty states, breakdowns, errors and accessibility text in both catalogs. Use active Nuxt border tokens, semantic focus colors and existing text scaling. Check light and dark appearance, Chinese and English and live preview without remounting the table or detail editors.

### 6. Save the layout through the existing traffic preferences

Use the [traffic detail settings section](../../../../internal/services/setting_service/setting_types.go) because it already has a narrow, serialized write path and survives an older Settings draft. A second settings section would duplicate those protections.

| Preference in `traffic_detail` | Default | Validation |
| --- | --- | --- |
| `overview.distribution`, `overview.timeline` | Both false | Independent booleans |
| `overview.height` | 200 DIP | 144–360 DIP |
| `splits["overview:distribution"]` | 50% | 30–70% |

Add an optional typed `overview` object. Update cloning, defaults and sanitization in `setting_service`. Apply the narrower bounds only to the new split. Keep existing layout names and values intact. Do not persist filter contents, selected times, host names, process keys or aggregates.

Today [SettingsStore](../../../../internal/desktop/store/settings.go) constructs new detail configs from just layout and splits, updates the displayed orientation optimistically and ignores delayed split-save errors. The [backend](../../../../internal/services/setting_service/setting_service.go) publishes only after a successful write. Retaining those partial constructors would erase overview preferences.

- Derive each edit from a complete clone of the latest intended config. Keep an immediate display preview separate from the last committed snapshot. Preserve the existing detail orientation toggle guard. Start toggle writes promptly and coalesce divider edits using the existing 400 ms delay.
- Serialize through `SaveTrafficDetailConfig` with one write in flight. Keep newer edits pending, merge them against the last successful config and drain them in order. Commit on success only. On failure drop the failed edit, retain subsequent explicit edits, restore unaffected controls and notify once. Remove obsolete completion callbacks when their owner goes away.
- Retain `UpdatePreservingShortcuts` for ordinary settings writes. Guard both full Settings and quick proxy save completions against replacing a newer committed layout or an active preview with an older snapshot. Keep the existing Settings draft and table preference behavior intact.

## Risks / Trade-offs

- **Live counts differ from the status total** → Identify the live window and filtered count in each panel. The history tab can analyze a full saved session.
- **Late attribution or result changes move targets** → Key nodes by identity, resolve current selection at activation and drop stale hover geometry.
- **High-cardinality histories consume memory** → Use transient frequency maps and bounded pair counts. Profile 100,000 rows and confirm discarded histories become reclaimable.
- **Divider movement can disrupt reading** → Keep table and detail mounts stable. Exercise held arrivals, both detail orientations, sidebar resizing and keyboard focus in native tests.

## Migration Plan

Ship the optional fields in the existing version 1 settings payload. Reading old settings requires no SQL migration or eager rewrite. An older build can read the known fields and may discard overview choices when rewriting the section. Returning to this build then uses defaults for missing preferences. Rollback requires no capture, history or export conversion.
