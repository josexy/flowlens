# Tasks

## 1. Keyboard navigation

- [x] 1.1 Defer inspection in the live and history stores, keep the previous content inert, and verify late-result handling and bounded retention with `go test ./internal/desktop/store ./internal/desktop/inspect`.
  Passed on Windows with CGO_ENABLED=0, including a queued live read, a terminal patch, returning to the same ID and the original history deadline.
- [x] 1.2 Connect the table timer and immediate actions. Document the behavior and verify key bursts, interruption, both themes and cleanup with `go test ./internal/desktop/capture`.
  Passed on Windows with CGO_ENABLED=0. Eight moves triggered one final live body read. A temporary MyGo render probe with reduced motion found no changed pixels in the detail panes across the eight moves in either theme or source. A replacement, close or unmount canceled pending work.

## 2. Integration

- [x] 2.1 Run `task vet:ui`, `openspec validate debounce-traffic-detail-navigation --strict --no-interactive` and `git diff --check`. Compare implementation and evidence with the specification.
  Passed on Windows, including the full task verify suite. The tests cover the timing, selection, inactive content and teardown scenarios. OS-specific key repeat and real traffic performance were not measured.

## Workflow follow-up

- Sync and archive this change, then run `openspec validate --specs --strict --no-interactive`.
