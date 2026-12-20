# traffic-overview Specification

## Purpose

Help users trace requests from processes to hosts and see when activity and failures overlap in a live capture or an opened history.

## Requirements

### Requirement: Resizable overview row
Capture and History SHALL place the enabled panels between the filter bar and the full table and detail area. One panel SHALL use the full width. With both enabled, distribution SHALL start on the left and timeline on the right with equal shares. Users SHALL be able to resize the row height and the two shares and close either panel from its header.

#### Scenario: Open, resize and close
- **WHEN** the user opens both panels, adjusts both dividers and closes distribution
- **THEN** the timeline fills the same row without a central divider
- **AND** reopening distribution restores the chosen split and closing both returns all the space to the table and details

#### Scenario: Preserve work in the table
- **WHEN** the user shows, hides or resizes panels with selected rows, an open detail and a held reading position
- **THEN** the same selection, active row, sort, reading position and detail contents survive in either detail orientation
- **AND** a closed detail stays closed and held arrivals remain queued

#### Scenario: Small window and large text
- **WHEN** both panels are open at 1024 × 768 with an expanded sidebar or enlarged interface text
- **THEN** labels and ticks adapt to available space, both close controls and the range selector remain operable, and the table remains usable
- **AND** the panels stay side by side with readable counts and accessible full labels in either theme and language

### Requirement: Filtered traffic scope
Both panels SHALL follow the active table's search, type or status tab, host and process filters across the retained live window or opened history. Only the table and distribution SHALL also apply a selected time interval. Scrolling, sorting and row selection SHALL NOT narrow either panel. Each panel SHALL identify its scope and matching count. The status bar SHALL retain its session total and row selection count.

#### Scenario: Live window with held arrivals
- **WHEN** a capture has 8,000 records, 200 of the 5,000 retained rows match and more arrivals are waiting outside the displayed window
- **THEN** the panels identify 200 matches in the live window and the status total counts the full session
- **AND** the panels include queued rows only when accepted into the table and drop evicted rows

#### Scenario: Large history
- **WHEN** 12,000 entries match a filter across 100,000 rows in an opened history
- **THEN** all 12,000 contribute to the overview input using only loaded row summaries, even when only a few rows are on screen

#### Scenario: Empty source or filter
- **WHEN** the source is cleared or no rows match
- **THEN** the panels show zero matches and the appropriate empty state without old links, bars or tooltips
- **AND** removing the filter or receiving matching data repopulates the open panels

### Requirement: Process and host distribution
Each matching entry SHALL contribute one unit to one process, one host and their connecting ribbon. Grouping SHALL follow Categories identity rules, with an explicit fallback for unavailable identities. Display counts on both sides, size the ribbons by count and color them by destination. Limit the visible groups to the available space and combine overflow into an Other group on each side without losing contributions.

#### Scenario: Count conservation
- **WHEN** six entries go from app A to host X, two from A to Y and four from B to Y
- **THEN** the diagram shows 12 entries, process counts 8 and 4, host counts 6 and 6, and ribbon counts 6, 2 and 4
- **AND** sorting the table does not reorder tied groups or change their counts

#### Scenario: Attribution arrives later
- **WHEN** a live entry without an identified process later receives a resolved identity
- **THEN** its contribution moves from Unidentified to that process and the corresponding host keeps its count if both revisions match
- **AND** remote or unavailable processes stay represented without starting another lookup

#### Scenario: Many distinct destinations and processes
- **WHEN** neither side can fit all groups
- **THEN** the most frequent groups and aggregated remainders fit the panel and each side still totals the matching count
- **AND** entries grouped into Other on both sides contribute only once to their shared ribbon

### Requirement: Explore a distribution
Hovering or focusing a node SHALL highlight its related flows and show the full label, count and share of matching entries. Hovering a ribbon SHALL identify both ends, the pair count and its share. Activating a filterable node SHALL toggle the corresponding Categories selection for the active source. Synthetic Other groups and missing hosts SHALL never apply a filter.

#### Scenario: Follow a host to a process
- **WHEN** the user activates a host and then a process using the pointer or keyboard
- **THEN** the table, both panels and Categories reflect the existing within-group and across-group filter rules
- **AND** activating a selected node again removes that selection while keeping unrelated filters and sidebar navigation intact

#### Scenario: Inspect without changing the table
- **WHEN** the user inspects a ribbon accounting for 3 of 12 entries
- **THEN** the endpoints are highlighted with a count of 3 and a 25% share, and the table filters and row selection stay unchanged

### Requirement: Activity by time interval
The timeline SHALL count each exchange once in every bucket its measured request interval overlaps. Positive intervals and buckets use inclusive starts and exclusive ends in Unix microseconds. A measured zero-duration exchange SHALL count once in the bucket containing its timestamp. Hover or keyboard focus SHALL expose the local time bounds, total activity and abnormal subset for a bucket.

#### Scenario: Overlap and exact boundaries
- **WHEN** the chart has one-second buckets and requests span [0, 3), [1, 2) and [2, 2) seconds relative to the first boundary
- **THEN** the three bucket totals are 1, 2 and 2
- **AND** the three distinct matching entries are still counted only once each in distribution

#### Scenario: One instant
- **WHEN** all measured exchanges start and end at the same instant
- **THEN** they appear together in a single inspectable bucket without altering their recorded durations

### Requirement: Observed and provisional timing
The timeline SHALL use request start and response end. Only an in-progress live HTTP exchange with an observed start may provisionally extend to the current time. WebSockets SHALL contribute only measured handshakes. Entries without a usable interval SHALL stay in distribution and be counted separately as unavailable on the timeline, including the number known to be abnormal. Unknown values SHALL remain unknown.

#### Scenario: Live stream and saved snapshot
- **WHEN** an SSE response is in progress with a known start
- **THEN** the live chart advances while the exchange remains open, even when recording new requests is paused
- **AND** a saved snapshot lacking the end does not grow with the clock and contributes to the unavailable count

#### Scenario: Missing or inconsistent timings
- **WHEN** the only matches are a TCP tunnel without end metrics, a failed exchange with unknown end and an imported row whose end precedes its start
- **THEN** the timeline reports no usable intervals, three unavailable entries and the known failure without drawing invented bars
- **AND** the distribution still accounts for all three

#### Scenario: WebSocket remains connected
- **WHEN** frames continue after a measured WebSocket handshake
- **THEN** the connection contributes once over the handshake interval and later frames do not extend the bar

### Requirement: Abnormal activity within the total
The chart SHALL stack other activity in blue and abnormal activity in red. Abnormal outcomes include transport failures, HTTP 4xx or 5xx and valid nonzero final native gRPC codes. A request meeting multiple conditions SHALL still count once. Pending or unknown results and cancellation alone SHALL NOT imply failure. A confirmed abnormal outcome SHALL color that request's contribution across its interval.

#### Scenario: RPC error over HTTP success
- **WHEN** ten requests overlap a bucket, one finishes with HTTP 200 and gRPC code 7, and another has both HTTP 503 and a transport failure
- **THEN** the bucket shows eight other and two abnormal contributions, totaling ten

#### Scenario: Outcome becomes known
- **WHEN** a pending call in the live window finishes with a nonzero gRPC code
- **THEN** its previously provisional contribution is replaced by its measured interval in the abnormal series
- **AND** an invalid or missing RPC result alone never creates an abnormal contribution

### Requirement: Timeline range
The timeline SHALL offer All time by default and the last 10 seconds, 30 seconds, 1 minute and 5 minutes. A recent range SHALL end at the live clock for capture and at the latest usable end among matching rows for history. The preset SHALL set the chart extent and clear any drag selection without itself filtering rows. The chart SHALL distinguish a range without activity from missing timing data.

#### Scenario: Recent history range
- **WHEN** the last measured activity in an old history ends at 15:00:00 and the user chooses 30 seconds
- **THEN** the chart covers 14:59:30 through 15:00:00 of that recording, including the overlapping portion of requests started earlier
- **AND** the table, distribution and selection remain unchanged

#### Scenario: Quiet capture
- **WHEN** all measured live traffic falls outside the selected recent range
- **THEN** the timeline reports no activity in that range and All time brings the measured traffic back

### Requirement: Interactive time selection
Dragging horizontally in either direction across the timeline SHALL preview a shaded interval with two visible handles. On release, the table and distribution SHALL show matching requests overlapping the selected interval. The timeline SHALL retain its full preset range and population. Users SHALL be able to move the band, adjust either edge and clear it without changing the other filters.

#### Scenario: Inspect a burst
- **WHEN** the user drags backwards from a later time to an earlier time
- **THEN** the preview follows the pointer without changing the table until release
- **AND** the committed interval includes requests already active at its start and point observations inside it, excludes requests ending at its start or starting at its end, and excludes missing timings
- **AND** the full timeline remains available even when the interval contains no matches

#### Scenario: Adjust, cancel and clear
- **WHEN** the user drags a handle or moves the band
- **THEN** both bounds stay ordered within the plot and moving preserves the duration
- **AND** canceling a drag keeps the prior selection, while the clear control or closing the timeline removes just the time filter

#### Scenario: Changing sources and live data
- **WHEN** new requests arrive during a drag or the chart is resized
- **THEN** the gesture uses its original time axis and the resulting selection stays anchored to timestamps
- **AND** replacing the source or restarting capture discards its selection and rejects any obsolete gesture

### Requirement: Current results and bounded work
The overview SHALL refresh live activity in batches, process large histories without blocking table interaction and use only the current source and filters. A closed panel SHALL release its derived data and stop its work. Minimizing or hiding the main window SHALL suspend overview calculations and refreshes while preserving capture and the user's panel state. Closing, switching, resetting or shutting down SHALL prevent obsolete results and actions from affecting the next view.

#### Scenario: Minimize or hide the window
- **WHEN** the user minimizes the main window or hides it in the tray
- **THEN** the overview cancels live timers and pending history work, and incoming traffic does not trigger panel calculations
- **AND** restoring the window refreshes each open panel once from current data with the same layout, preset and committed time selection
- **AND** losing focus while visible leaves chart updates active

#### Scenario: History replacement and load failure
- **WHEN** history B is loading over A
- **THEN** A's results cannot be mistaken for or applied to B and distribution actions are unavailable during replacement
- **AND** failure restores A while success shows only B, even if both sessions reused the same entry IDs

#### Scenario: Stale calculation or pointer target
- **WHEN** an old calculation or node activation arrives after a filter change, capture restart or source replacement
- **THEN** it cannot publish old counts, alter current filters or resurrect a dismissed tooltip

#### Scenario: Return from a request editor
- **WHEN** the user switches from an opened history to a request editor and returns with unchanged data, filters and layout
- **THEN** the first frame shows the same chart, time axis and selection without an intermediate loading state or layout shift
- **AND** the inactive tab performs no aggregation and a changed source or filter cannot reuse stale results

#### Scenario: Hide and restore
- **WHEN** the last panel closes or the user leaves the traffic workspace while an update is pending
- **THEN** overview refreshes stop, obsolete work is canceled and retained row references are released
- **AND** returning with an enabled panel shows current matches without requiring a new capture event
