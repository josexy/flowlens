# Tasks

## 1. Verify transport boundaries

- [x] 1.1 Verify upstream events and a single terminal send callback for HTTP/1.1 and HTTP/2, including pre-read, bodyless, and canceled responses.
- [x] 1.2 Test virtual time, fractional credit, bounded bursts, independent directions and scopes, and shared capacity across connections and revisions.
- [x] 1.3 Reproduce a stalled HTTP/2 upload and verify the local `mitmproxy-go` receive windows. Check sibling progress, reset, connection reuse, and queue cleanup.
- [x] 1.4 Document [rate accounting and fairness](../../../../docs/technical/network-conditions.md).

## 2. Store and publish policy

- [x] 2.1 Test SQLite creation, upgrade, disabled defaults, reopen, unsupported rows, and rollback.
- [x] 2.2 Validate presets, units, bounds, methods, URL patterns, rule order, fallback, and atomic saves with revision checks.
- [x] 2.3 Wire readiness, notifications, and shutdown. Test failed loads, cancellation, failed writes, concurrent commits, rapid Off/On, and restart.

## 3. Shape live traffic

- [x] 3.1 Match before edits. Test one jitter sample and both delays after Rewrite and Breakpoints.
- [x] 3.2 Pace encoded bodies, including replays and pre-read prefixes. Check short reads, EOF, gzip, trailers, SSE, and NDJSON.
- [x] 3.3 Exercise both modes with direct and proxied clients, HTTP/1 pipelining, excluded protocols, paused recording, clear, and capture restart.
- [x] 3.4 Interrupt delays, queued grants, and blocked reads. Verify Off leaves breakpoints and network operations alone.
- [x] 3.5 Measure [endpoint throughput and fairness](acceptance.md#loopback-throughput) for both directions, both connection layouts, and all five flow counts. Verify idle redistribution and first service within one rotation.

## 4. Preserve capture contracts

- [x] 4.1 Separate upstream, simulation, and downstream outcomes across retries, rewrites, pauses, early responses, and cancellation.
- [x] 4.2 Test snapshot bounds, event coalescing, stale generations, eviction, pinned viewers, and terminal cleanup.
- [x] 4.3 Verify spill, HBIN v1–v3, unknown versions, history, HAR timing and redaction, and unchanged exports. Document [measurement boundaries](../../../../docs/technical/traffic-metrics-and-har.md#network-conditions-observation-boundaries).

## 5. Integrate the desktop

- [x] 5.1 Serialize writes in the shared store. Keep edits across competing changes and reject stale results.
- [x] 5.2 Verify gauge activation, keyboard and pointer menus, and compact status before opening the editor.
- [x] 5.3 Test Global and By Rules, validation, search, reorder, deletion, Apply, Revert, focus, and draft retention.
- [x] 5.4 Guard close, quit, and update restart during edits and pending writes. Restore the same nonmodal window.
- [x] 5.5 Keep Timeline immediately above Size and preserve HTTP totals in both inspectors.
- [x] 5.6 Generate both locales and update the README and [user guide](../../../../docs/user-guide.md#network-conditions).

## 6. Verify integration

- [x] 6.1 Run database, policy, proxy, history, desktop, and application tests in the [local workspace](../../../../docs/technical/building.md#local-go-workspace).
- [x] 6.2 Run `task test:race -- ./internal/services/network_condition_service ./internal/services/proxy_service ./internal/desktop/store` separately from throughput tests.
- [x] 6.3 Run UI vet and catalog checks. Inspect light and dark renders at narrow and normal widths in both languages.
- [x] 6.4 Exercise the native window, global preset, rule, mid-transfer Off, and guarded quit. Record [results and limitations](acceptance.md).
- [x] 6.5 Check links and deltas, then run `openspec validate add-network-conditions --strict --no-interactive` and `git diff --check`.
