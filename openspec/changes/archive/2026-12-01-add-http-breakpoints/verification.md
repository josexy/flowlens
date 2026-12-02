# Verification

Ordinary checks use `CGO_ENABLED=0`; race checks use `CGO_ENABLED=1`. Go 1.27.4.

## Status

31 of 32 tasks are complete. Task 6.2 (native acceptance) is partially verified on Windows only and stays open. The user approved archiving with this limitation on 2026-12-01 and asked to proceed to the PR. The 2026-12-02 follow-ups were added to this change at the user's request. The four remaining delta specs match the main specs.

## Dependencies

| Fix | `mitmproxy-go` | Evidence |
| --- | --- | --- |
| HTTP/1 `Connection: close` requests did not cancel on client FIN/RST while paused | [PR #23](https://github.com/josexy/mitmproxy-go/pull/23), `d009ce5` | `TestBreakpointHTTP1ClientDisconnectReleasesQueue` failed on v2.0.4 and passes three runs in a row with the fix. Transport tests, race tests, vet, and module checks passed. |
| Origins closed a TLS connection that never received the HTTP/2 preface during a request pause, giving a `502` after Execute | [PR #25](https://github.com/josexy/mitmproxy-go/pull/25), `ca39bd2` | `TestTLSHTTP2PrefaceBeforePausedInterceptor` (one-second preface deadline) fails before and passes after the fix, sends nothing before Execute, and keeps final edits. Live HTTP/2 SSE pauses of 10, 30, and 65 seconds returned `200`. |

FlowLens pins `github.com/josexy/mitmproxy-go/v2 v2.0.5-0.20261202112248-ca39bd20eb2a` with no `go.work` or `replace`. `go mod verify` and `go mod tidy -diff` passed with `GOWORK=off`. The pin is a pseudo-version; a release tag is still pending.

## Native Acceptance (Windows, 2026-12-01)

A Windows build with an isolated profile and a loopback echo server verified, through Computer Use:

- Rule creation, save, and enabling for both phases.
- An HTTP/1 request edit (query, header, JSON body) reached the origin with a recalculated `Content-Length`.
- A response edit from `200` to `201` with a new body reached curl intact.
- The empty queue state, the close prompt (Hide keeps the item, the status badge reopens it, Cancel keeps it waiting), and HTTP/1 Abort (curl exit 52).
- Chinese light and English dark rule and executor views.

Browser acceptance stopped when Computer Use could not verify the browser URL. The managed system proxy was restored to its saved snapshot, and no CA was installed. Not verified: macOS and Linux, the full Windows protocol and body matrix (the local curl lacks HTTP/2), browser capture through the system proxy, focus on later arrivals, and native quit/update guards. Automated tests cover HTTP/2, body limits, encodings, disconnects, and lifecycle guards, but they do not replace native runs.

## Follow-up Findings (2026-12-02)

- **Released SSE:** Stopping a released SSE stream used to replace the capture with an error on HTTP/1.1 and HTTP/2. `TestBreakpointRequestEditorSSEDisconnectPreservesResponse` (8 cases) and `TestRewrittenStreamCancellationKeepsResponseButRetainsFailures` cover the fix and the cases that must stay errors.
- **EOF before headers:** A reported `502` was the proxy's response to an upstream HTTP/2 connection that closed before response headers. `TestBreakpointUpstreamTruncatedHeadersReturnBadGateway` checks the stage-specific error, the proxy `502`, no origin status, and no response pause. Delayed request pauses of 7 seconds or more reproduced the failure, which the PR #25 fix resolves. No retry, protocol downgrade, or blanket EOF suppression was added.
- **Pre-read timeouts:** These used to drop the exchange, and the slot wait counted against the read deadline. Each now has its own 10-second limit, and expiry stitches the read prefix back. `TestBreakpointPreReadTimeoutDegrades` and `TestBreakpointHTTP1PreReadTimeoutSkipsAndForwards` cover requests, responses, the slot wait, cancellation, and complete forwarding.
- **Bodyless `Content-Encoding`:** Editing it on `HEAD`/`204`/`304` failed as a read-only body. `TestBreakpointBodylessResponseEditsContentEncoding` failed before the fix.
- **Specs and duplication:** Overview's execution summary was removed while the `traffic-inspection` spec still required it; that requirement and its delta are gone. The breakpoint quit guard, rule service loading and persistence, draft store, and rule view were near-copies of the rewrite code. One shared guard, `internal/pkg/ruleset`, `store.RuleStore`, and `internal/desktop/ruleview` replace them. All 18 rewrite and breakpoint renders (both languages and themes, delete dialogs, drag) are byte-identical before and after.

## Checks (2026-12-02, Linux/arm64)

- `go test ./internal/pkg/urlpattern ./internal/pkg/ruleset ./internal/services/rewrite_service ./internal/desktop/rewrite ./internal/services/breakpoint_service ./internal/services/proxy_service ./internal/desktop/breakpoint ./internal/desktop/breakpointwindow ./internal/desktop/store ./internal/app -count=1`
- `go test -race ./internal/services/proxy_service -run 'Breakpoint|RewrittenStream' -count=2` and `go test -race ./internal/desktop/store -run Breakpoint -count=2`
- `task verify`: formatting, lint, `task vet:ui`, the i18n check, and every Go package
- `openspec validate --specs --strict --no-interactive` (19 specifications) and `git diff --check`

Earlier Windows runs also passed `task verify`, the render suite in both languages and themes (inspected), and the transport repository's race tests.
