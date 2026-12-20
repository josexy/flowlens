# Tasks

## 1. Data ownership

- [x] 1.1 Support multiple live consumers and single-record recovery. Test shared and independent subscriptions, resets and spilled reads in proxy_service.
- [x] 1.2 Reuse live and history inspection with per-owner jobs and explicit invalidation. Test concurrent streams, inactive tables, deletion, history replacement and cleanup in store. Document memory behavior.

## 2. Desktop

- [x] 2.1 Add guarded row actions, independent inspectors, localized summary and layout, secondary windows and shutdown cleanup. Run `task i18n:generate`, test menu targeting, reuse, tab defaults and layout, inspect both themes with MyGo testers and update the user guide.

## 3. Acceptance

- [x] 3.1 Run `task vet:ui` and `go test -tags=mygo_nowebview ./internal/services/proxy_service ./internal/services/history_service ./internal/desktop/store ./internal/desktop/logic ./internal/desktop/capture ./internal/desktop/inspect ./internal/desktop/shell ./internal/app` with CGO_ENABLED=0. Check independent windows, navigation and close at runtime, compare behavior with specs and run `openspec validate add-traffic-detail-windows --strict --no-interactive`.

## Acceptance evidence

Windows amd64, Go 1.27.4, MyGo 1.0.0-beta.14.

- The targeted packages and `task verify` passed, including formatting, lint, MyGo vet, both catalogs and the full headless suite.
- With CGO_ENABLED=1, `go test -race -tags=mygo_nowebview ./internal/services/proxy_service ./internal/desktop/store ./internal/desktop/capture ./internal/desktop/inspect -run 'Test(Pinned|ConcurrentDetail|LiveTrafficSubscription|CapturedSSE|GRPCBurst|TrafficLiveUpdate|SpilledEntry|HighFrequencyLive|DetailWindow|RenderTrafficDetailWindow)' -count=1` passed.
- MyGo testers covered the two menu entry points, stale and multiple selection, two live views alongside an overlapping history ID, initial tabs, response arrival, full address copy and local layout. Inspected light and dark renders at 1120×760 and 760×520 with FLOWLENS_RENDER_DIR set.
- An isolated Windows test using a temporary Go overlay opened two native MyGo windows with simulated SSE and WebSocket events. It verified staggered placement, restore and reuse, independent updates while the table was inactive, closing one viewer, reset, reusing an ID and closing the remaining windows. The store tests also covered gRPC progress, dropped events, eviction and stale reads.
- Reviewed both deltas against the implemented behavior. Strict change validation and `git diff --check` passed. Native macOS and Linux and external network traffic were outside this Windows smoke test.
