# Proposal

## Why

The table can filter by process or host, and the inspector explains one exchange at a time. A user investigating a burst of requests still has to piece together which apps contacted which hosts and when failures overlapped other activity. The live rows and saved history summaries already contain the data for both views.

## What Changes

- Add independent **Traffic distribution** and **Traffic timeline** toggles to the bottom status bar in Capture and History. Both start off. Remember visibility and divider positions across launches.
- Place the enabled panels below the traffic filters and above the table and details. One panel fills the width. Two share a resizable row, with distribution on the left.
- Show a process-to-host Sankey diagram weighted by entry count. Highlight related flows on hover or focus. Activating a node toggles the corresponding Categories filter.
- Show a stacked bar chart of requests active during each time interval, with the subset that ended abnormally highlighted. Offer all time and the last 10 seconds, 30 seconds, 1 minute or 5 minutes. Disclose entries without usable timing.
- Drag across the timeline to select an interval. Move the selection or adjust either end to filter the table and distribution while keeping the full chart available for comparison.
- Follow the active table's search, tabs and category filters. Label the live window of up to 5,000 rows separately from the full session count. Use all matching rows in an opened history. Stop the work when the panels close.

## Capabilities

### New Capabilities

- `traffic-overview` covers the shared layout, filtered data, distribution, timeline, interactions and lifetime of the panels.

### Modified Capabilities

- `desktop-shell` adds the two traffic-only controls beside the existing status bar actions.
- `application-settings` saves the overview layout alongside the existing traffic layout and protects it during concurrent preference updates.

## Impact

Changes are confined to the native desktop shell, capture workspace, shared logic and settings store, the `setting_service` layout payload, both message catalogs, tests and user documentation. The existing SQLite settings section gains optional fields. No database migration, new chart dependency, proxy interception, HBIN, HAR or export change is required.

The first release excludes scanning spilled live records and tracking socket lifetimes. The existing single-exchange timeline stays in the inspector.

Completion requires correct counts on filtered live and saved data, stable table and detail state through layout changes, recoverable preference writes, and responsive behavior under the existing 5,000-row live and 100,000-row history workloads. Verify both languages and themes at the minimum and a wide window size.
