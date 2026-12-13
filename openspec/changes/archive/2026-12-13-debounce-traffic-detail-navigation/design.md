# Design

## Context

The native list owns selection and scrolling. The table synchronizes focus after input and again on data refresh. Today both paths can start inspection. Discarding late reads alone leaves the cost of each read and viewer replacement.

## Goals / Non-Goals

Coalesce inspection while keeping native selection responsive. Preserve existing commands, tab preferences, copy targets, the history transition limit and live stream ordering. No new settings or shortcuts are needed.

## Decisions

- Observe Up and Down at the existing list input observer. The mounted table owns one cancelable MyGo timer on the main thread. Rearm it only for a changed keyboard target, so unrelated patches cannot trigger or starve inspection.
- Publish the selected row immediately. Defer the stores' expensive work and invalidate prior reads. Resume through the usual selection path using the current record. History keeps its separate metadata and body jobs.
- Reuse the panel's disabled previous view and close control. This keeps the panes stable in either theme without drawing or copying intermediate payloads.

## Risks / Trade-offs

- A single arrow move also incurs 120 ms of latency. Explicit activation and pointer selection bypass the wait.
- A source can disappear or reuse an ID. Cancel on teardown, recheck selection before loading and preserve existing job and revision guards.
- Long key repeats can outlast the history transition. Its original deadline still releases the previous view.
