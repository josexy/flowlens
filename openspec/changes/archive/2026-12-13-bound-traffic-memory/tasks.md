## 1. Implementation
- [x] 1.1 Settle canceled uploads, isolate spill failures and avoid unobserved stream copies.
- [x] 1.2 Bound desktop reads and pending increments, release initialization state and suspend hidden detail.
- [x] 1.3 Defer large message data, append response Raw and bound image and Hex memory.
- [x] 1.4 Compact history state and schedule bulk memory reclamation.

## 2. Verification
- [x] 2.1 Run package, race and UI checks plus focused load, cancellation and memory probes.
- [x] 2.2 Update references, compare results with requirements and run `openspec validate bound-traffic-memory --strict --no-interactive`.

## Acceptance evidence

Windows amd64, Go 1.27.4. Commands passed with the repository's native desktop build tags.

- `task verify` covered formatting, Go lint, UI lifecycle vetting, localization and all Go packages.
- `go test -race -p=3 -count=1 -timeout=480s ./internal/desktop/capture ./internal/services/proxy_service ./internal/desktop/runtime ./internal/desktop/store ./internal/services/history_service ./internal/desktop/inspect` passed. The timer can start work while another goroutine waits for the worker count to reach zero. Both operations use the jobs mutex.
- `FLOWLENS_SOAK=1 go test -count=1 -run '^TestCaptureSoak$' ./internal/services/proxy_service` left 5,020 of 200,020 entries in memory, including 20 open connections. After shutdown the goroutine count returned to its baseline of two.
- With `FLOWLENS_RENDER_DIR` set, `go test -count=1 -run '^TestRender(BodyModes|FormBodyModes|WebSocketMessageMenuHover|HistoryRetainedTransition|HistoryLoadingTransitions|DetailPanesKeepTheirShareInEveryPaint)$' ./internal/desktop/capture ./internal/desktop/inspect` passed. Checked light and dark image previews.
- Separate loopback and synthetic-data diagnostics showed zero leaked upload decoders after eight cancellations, zero queued chunks after a failed first read and a 5,001-entry window with one unreadable spool. Restoring the file returned the window to 5,000. Five history cycles released all sampled row and body references. One thousand more metadata and body reads left the handle count unchanged.
- Native GPU memory and other operating systems were outside the Windows tester run. Visible streams and open history summaries retain the data needed for inspection and search.
