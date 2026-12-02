# Implementation evidence

Date: 2026-12-01. Platform: Windows/amd64 (PowerShell), Go 1.27.4.
Ordinary checks use `CGO_ENABLED=0`; race checks explicitly use `CGO_ENABLED=1`.

## Final status and archive decision

At the original archive, 21/22 tasks were complete. With the six completed 2026-12-02 follow-up tasks, 27/28 tasks are complete. Task 6.2 remains partially verified, not checked off. The follow-up tasks and evidence are retained in this same change at the user's request.
The user authorized archiving with documented native-platform limitations and
subsequently asked to skip the remaining Computer Use work and submit the PR.
All five delta specs have been compared and synchronized with the main specs;
unrelated requirements and scenarios were preserved. Archive destination:
`openspec/changes/archive/2026-12-01-add-http-breakpoints/`.

## Published dependency and standalone checks

The HTTP/1 disconnect fix is commit `d009ce529f6f` in
[mitmproxy-go PR #23](https://github.com/josexy/mitmproxy-go/pull/23). Its Test CI
passed. The initial standalone validation pinned `v2.0.5-0.20261201125442-d009ce529f6f` in `go.mod`/`go.sum`, with no repository workspace or local replace directive required. The 2026-12-02 merged-dependency evidence below records the subsequent HTTP/2 fix and current pin.

With `GOWORK=off`, the final FlowLens checks passed:

- `CGO_ENABLED=0 task verify`: formatting, golangci-lint (0 issues), UI lifecycle,
  bilingual catalogs (1232 messages), and every Go test package.
- `CGO_ENABLED=0 go test ./internal/services/proxy_service -count=1 -timeout=120s`
- `CGO_ENABLED=0 go test ./internal/services/proxy_service -run
  TestBreakpointHTTP1ClientDisconnectReleasesQueue -count=3 -timeout=60s`
- `CGO_ENABLED=1 go test -race ./internal/services/breakpoint_service
  ./internal/services/proxy_service -run
  'TestBroker|TestDisableAndResolveAll|TestBreakpoint' -count=1 -timeout=120s`
- `go mod verify`, `go mod tidy -diff`, and `git diff --check`
- `openspec validate add-http-breakpoints --strict --no-interactive` and
  `openspec validate --specs --strict --no-interactive` (19 specifications).

The two De Morgan staticcheck suggestions were applied without changing boolean
semantics, and the existing Overview file's line endings were normalized by
gofmt. All staged changes were reviewed for breakpoint scope.

## Windows Computer Use acceptance

A fresh Windows build ran with an isolated APPDATA profile and a loopback echo
server. This build used the local transport source now published as `d009ce5`.
Native interaction through Computer Use verified:

- Creation, save, master enable, and per-rule enable for request/response phases.
- First matching HTTP/1 request opens the executor. Request query `name=before`
  was changed to `name=after`, `X-Acceptance` to `edited-in-native-ui`, and JSON
  body to `{"value":"edited"}`. The upstream echo response contained all edits
  and recalculated Content-Length 18.
- Response status changed from 200 to 201 and body to
  `{"accepted":true,"source":"native-breakpoint"}`. curl received `201 Created`,
  Content-Length 46, and exactly that body.
- The drained queue shows the centered borderless empty state.
- Closing with waiting work shows the right-aligned choices. Hide & Wait keeps
  the pending item, the status badge reopens it, and Cancel keeps it waiting.
- HTTP/1 Abort drains the item and curl reports empty reply (exit 52).
- Chinese light and English dark rule/executor views were inspected natively.

Computer Use stopped before browser acceptance because its safety check could
not verify whether the current Chrome URL was allowed. No browser input was
performed after the stop. The temporary managed system proxy was restored to
the saved pre-test registry snapshot and equality was verified; the isolated
FlowLens process and loopback server were stopped. No CA trust was installed.

## Remaining acceptance limits

Task 6.2 is intentionally left open. macOS/Linux native UI, the complete Windows
protocol/body edge-case matrix, browser capture via managed system proxy,
no-focus-steal behavior on later arrivals, and native quit/update guards remain
unverified. The local Windows curl lacks HTTP/2 support. Integration/unit tests
cover HTTP/2, body limits/encodings, disconnects, and lifecycle guards, but do not
replace those native acceptance runs. CI results likewise do not establish
interactive platform acceptance.

The following sections retain earlier implementation and render evidence.

## Earlier verification using a local workspace

The sibling transport checkout is `E:\Codes\Golang\src\mitmproxy-go`, based on
`52cd2c4` with the local fix. Earlier FlowLens verification used this temporary workspace:

```powershell
$env:GOWORK = Join-Path $env:TEMP 'flowlens-breakpoints.go.work'
$env:CGO_ENABLED = '0'
task verify
```

The workspace contains `E:\Codes\Golang\src\flowlens` and
`E:\Codes\Golang\src\mitmproxy-go`. `go list -m` confirmed that the transport
resolves to the sibling checkout. No repository `go.work`, dependency `replace`,
or change to the transport's existing workspace was added. Those earlier passing results used the local workspace. The final standalone
verification above uses the published pseudo-version instead.

## Passing FlowLens checks

- `task verify`: passed formatting, golangci-lint (0 issues), `task vet:ui`,
  `task i18n:check` (1269 messages in English and Simplified Chinese), and all
  `go test ./...` packages. This includes capture, history, request editor,
  rewrite, Python plugin, settings, app lifecycle, and breakpoint packages.
- Feature suites were also run with `-count=1`: URL matcher/rewrite, database,
  broker/service, proxy, history/logic, stores, widgets/editor, breakpoint views,
  executor, shell/shortcuts/capture/inspection, and application lifecycle.
- `go test ./internal/services/proxy_service -run
  'TestBreakpointsFollowRewrite|TestBreakpointHTTP1PreReadTimeout' -count=1
  -timeout=40s`: passed. Real HTTP/1 and TLS HTTP/2 flows carry rewrite output
  through sequential request pauses and response edits; the slow HTTP/1 upload
  hits the 10-second pre-read deadline and releases queue, slots, and spool files.
- `CGO_ENABLED=1 go test -race ./internal/services/breakpoint_service
  ./internal/services/proxy_service -run
  'TestBroker|TestDisableAndResolveAll|TestBreakpoint' -count=1 -timeout=120s`:
  passed. This is a targeted FlowLens race run, not a whole-application race run.
- `openspec validate add-http-breakpoints --strict --no-interactive`: passed.
- `task i18n:generate`: generated typed accessors; the final native build confirmed
  they were up to date.
- `git diff --check`: passed. Relative links in the changed documentation resolve.

The proxy regression set covers FIN/RST with keep-alive and `Connection: close`,
HTTP/1 pipelined Abort versus HTTP/2 sibling-stream isolation, proxy Stop,
recording pause, clear/restart generation isolation, detached validation, raw
query preservation, HEAD/304/nonstandard status no-ops, bodyless status transitions,
206 consistency, oversized request skip records/notifications, streaming response
headers-only pauses, encoding chains, bounded bodies, and spool cleanup. Broker
checks cover capacity, stale resolution, retries, validators, reader leases,
atomic disable/drain, and shutdown without depending on proxy Stop.

## Render and build evidence

`FLOWLENS_RENDER_DIR=%TEMP%\flowlens-breakpoints-renders` with
`CGO_ENABLED=0 go test ./internal/desktop/... -run TestRender -count=1 -timeout=180s`
passed. Rule and executor snapshots cover English/Simplified Chinese and light/dark
themes. Inspected snapshots include English light rules, Chinese dark rules,
Chinese dark executor headers, and English light executor body. Layout, text,
controls, warning visibility, borders, and editor content were reviewed.

`go tool mygo build -o %TEMP%/flowlens-breakpoints-native -skip-installer
-skip-dmg` passed for Windows/amd64. The test executable started with an isolated
`APPDATA=%TEMP%\flowlens-breakpoints-native\profile`; startup logs showed services
initialized. Computer Use was stopped before native interaction acceptance. The
isolated test process was terminated after validating its PID and executable path.
No certificate trust installation or managed system proxy action was performed.
Build/startup evidence does not complete task 6.2. macOS/Linux native environments
were not available in this Windows session.

## Rule management simplification follow-up

On 2026-12-01, removed the rule-row up/down buttons and URL match-test section
at the user's request. Drag reordering, rule drafts, save validation, and broad
pattern warnings remain. Removed preview-only form state, cancellation jobs,
host wiring, service API, and both unused arrow labels. The former preview
matching assertions now exercise the compiled execution snapshot. The rewrite
page's independent match tester and shared copy remain in use.

The following checks passed on Windows/amd64 with `CGO_ENABLED=0` and the
existing published dependency pin (no temporary `GOWORK` for this follow-up):

- `go test ./internal/desktop/breakpoint ./internal/desktop/breakpointwindow
  ./internal/desktop/store ./internal/desktop/widgets
  ./internal/services/breakpoint_service ./internal/pkg/urlpattern
  ./internal/app ./internal/desktop/rewrite -count=1 -timeout=120s`
- `task i18n:generate` and `task vet:ui i18n:check`
- `openspec validate add-http-breakpoints --strict --no-interactive`
- `git diff --check`

The test run used `FLOWLENS_RENDER_DIR=%TEMP%\flowlens-breakpoint-simplify-renders`.
Inspected all four rule-management PNGs (English/Chinese, light/dark): both
removed areas are absent, with no residual card or controls. User-guide,
technical-doc, proposal, design, task, and delta-spec descriptions agree.
This focused UI follow-up does not rerun the transport suite or native runtime
acceptance, and does not resolve the broader change's existing archive blockers.

## Executor dialog alignment follow-up (2026-12-01)

The executor close/quit modal footer now right-aligns its existing button group,
matching the rule and settings dialogs. Button order and callbacks are unchanged.
`CGO_ENABLED=0 go test ./internal/desktop/breakpointwindow -count=1 -timeout=120s`,
`task vet:ui`, strict change validation, and `git diff --check` passed.
The existing render suite now includes both prompts in English/Chinese and both
themes under `%TEMP%\flowlens-breakpoint-dialog-renders`. Inspected Chinese light
and English dark close prompts plus English light and Chinese dark quit prompts;
buttons fit and align to the footer's right padding. No native interaction run
was performed for this layout-only follow-up.

## Executor empty-state alignment follow-up (2026-12-01)

The empty-queue message now uses the shared borderless `widgets.EmptyState`,
centered horizontally and vertically in the right pane. The existing executor
render suite covers the transition from a populated queue to empty.
`CGO_ENABLED=0 go test ./internal/desktop/breakpointwindow -count=1 -timeout=120s`,
strict change validation, and `git diff --check` passed. The first `task vet:ui`
encountered a missing generated `mygo_windows_amd64.syso`; a standalone rerun
passed without source changes. Inspected all four English/Chinese light/dark
empty-state PNGs under `%TEMP%\flowlens-breakpoint-empty-renders`; the message
is centered without the former full-width card. Native interaction was not run.

## Transport regression and fix

The original pinned v2.0.4 reproduced
`TestBreakpointHTTP1ClientDisconnectReleasesQueue` failures for `Connection: close`
with both FIN and RST, including three repeat runs. Ordinary keep-alive cases
passed. The default HTTP/1 pipeline depth is 8. After the close-request body is
consumed, `serveHTTP1Pipeline` formerly called `waitWriter()` without a downstream
close watcher. A paused interceptor kept the response writer waiting, so client
closure did not cancel the request context and remove its pause.

The approved local fix watches the now exclusively owned reader while awaiting
the final response, drains trailing bytes without buffering, cancels on downstream
FIN/RST, and terminates/joins that reader before releasing session resources.
Regression tests cover request and response pauses, FIN/RST, serial/pipelined
HTTP/1, plain proxy/SOCKS5 paths, trailing bytes, and normal response delivery.

Standalone checks in the transport repository with `GOWORK=off` passed:

- `CGO_ENABLED=0 go test ./... -count=1 -timeout=120s`
- `CGO_ENABLED=1 go test -race ./... -count=1 -timeout=120s`
- `go vet ./...`
- `go mod verify`
- `go mod tidy -diff`
- `git diff --check`

The original FlowLens FIN/RST regression passed three consecutive runs against
this fix, and is included in the subsequent full and race checks above. Publishing
and pinning were initially deferred; the final follow-up above supersedes that
limitation with the published dependency commit and standalone verification.

## Executor inspection and stream reliability follow-up (2026-12-02)

Platform: Windows, 2026-12-02. Ordinary checks used `CGO_ENABLED=0`.

### Findings

- Before the fix, `TestBreakpointRequestEditorSSEDisconnectPreservesResponse` reproduced an error-only capture on response/both breakpoint paths for HTTP/1.1 and HTTP/2. The ordinary/request-only paths retained their responses. After the fix all eight cases pass, including edited query/headers and preservation of received SSE bytes after disconnect.
- The downstream observer was assigning TrafficError to normal client cancellation. Its canceled metrics now publish without replacing a started stream with an error-only view. Deadline, truncation, unsent response and ordinary response cases retain errors; existing explicit Abort tests remain passing.
- Logs matching the reported 18:31:48 failure show upstream HTTP/2 closing before response headers, followed by a proxy-generated 502. A local truncated status-line test verifies this failure path, its stage-specific diagnostic, and the absence of an invented origin status or response pause.
- A temporary diagnostic test sent six requests to the reported echo endpoint via the same local upstream proxy: direct/captured/breakpoint-edited traffic, each with HTTP/1.1 and HTTP/2. All returned 200 SSE. The diagnostic test was removed; CI has no public-network dependency. This does not establish why the earlier upstream connection closed, and no retry/downgrade or blanket EOF suppression was added.

### Checks

- `task i18n:generate` — passed; bilingual accessor generated.
- `go test ./internal/services/proxy_service -run 'TestBreakpoint(RequestEditorSSE|Upstream)|TestRewrittenStreamCancellation' -count=1` — passed after the final received-body assertion.
- `go test ./internal/desktop/breakpointwindow -count=1` — passed.
- `FLOWLENS_RENDER_DIR=<temporary directory> go test ./internal/desktop/breakpointwindow -run TestRenderBreakpointExecutor -count=1` — passed; inspected numeric dropdown, streaming/bodyless/loading/oversized states and buffered Hex warning in English/Chinese and light/dark themes. Existing rule-management loading/empty states were already centered.
- `task verify` — passed: formatting, lint (0 issues), `task vet:ui`, i18n check, and all Go packages, including proxy/breakpoint/history/capture/editor/store/app tests.
- `openspec validate --specs --strict --no-interactive` — all 19 capabilities passed after syncing the two added breakpoint requirements; existing specification text was verified unchanged.

### Remaining limitations

The initial immediate-release probes did not reproduce the upstream failure. The follow-up below reproduces it with a delayed request breakpoint and identifies the connection-setup gap. Existing saved error records are unchanged. macOS/Linux native windows were not exercised; this change contains no platform-specific UI code or window-lifecycle changes.

### Follow-up: delayed request breakpoint

On the same day, paused requests were tested before and after editing Query (`aaa=bbb`) and an ordinary header (`vvv: vvvv`). Independent processes used temporary databases, certificates, listeners, and the same local upstream proxy. The production application settings were not modified.

| Protocol | Request pause | Edit | Original dependency | Patched dependency |
| --- | --- | --- | --- | --- |
| HTTP/1.1 | 10 s | Query + header | 200 SSE | Not needed for the HTTP/2-specific change |
| HTTP/2 | 3 s | Query + header | 200 SSE | Covered by longer pauses |
| HTTP/2 | 7 s | Query + header | 502 immediately after Execute | Covered by longer pauses |
| HTTP/2 | 10 s | Query + header | 502 immediately after Execute | 200 SSE |
| HTTP/2 | 10 s | None | 502 immediately after Execute | 200 SSE |
| HTTP/2 | 30 s | Query + header | 502 immediately after Execute | 200 SSE |
| HTTP/2 | 65 s | Query + header | Not repeated | 200 SSE, including idle-connection replacement |
| HTTP/2, local origin | 11 s | Query + header | 502 after the local server's preface timeout | 200 SSE |

The root cause is in `mitmproxy-go`: the upstream TLS connection is established to mirror the downstream ClientHello/ALPN, but its HTTP/2 client connection was created only at `Invoke`. During a request breakpoint, the origin therefore waits for the HTTP/2 preface and may close the connection. Executing later consumes that dead initial TLS connection. Depending on how closure is surfaced, this appears as `unexpected EOF`, a Windows connection-aborted error, or `http2: client conn could not be established`, followed by the proxy's 502. Editing the query/headers is not necessary to trigger it. The observed 3/7-second boundary belongs to this endpoint and is not a universal timeout.

After explicit cross-repository authorization, the fix was applied to `E:/Codes/Golang/src/mitmproxy-go`. It initializes TLS HTTP/2 connection setup before the interceptor without sending request HEADERS/DATA. `TestTLSHTTP2PrefaceBeforePausedInterceptor` uses a local server with a one-second preface deadline: it fails against the original implementation, passes after the fix, verifies no request arrives before Execute, and verifies final query/header edits at the origin.

Initial integration used an ignored local `go.work` selecting the sibling checkout. The subsequent requested PR/merge workflow replaced that temporary setup with the merged dependency revision, as recorded below.

Dependency checks in standalone mode (`GOWORK=off`): `CGO_ENABLED=0 go test ./...` and `go vet ./...` passed. Targeted `CGO_ENABLED=1 go test -race . -run 'TestTLSHTTP2PrefaceBeforePausedInterceptor|TestSingleConnTransport.*HTTP2|TestTLSHTTP2Fingerprint' -count=1` passed. FlowLens proxy/breakpoint/rewrite/recording/request-editor integration tests passed against the patched dependency. The public-endpoint probe remains outside the repository and is loaded only with a temporary Go overlay, so normal tests have no public-network dependency.

After applying the fix to the sibling checkout, FlowLens's complete `task verify` passed again with that local workspace selected (lint: 0 issues; UI vet, catalog check and all Go packages passed). Actual-checkout live probes at 10 and 65 seconds both returned 200 SSE with final query/header edits. The dependency's `go mod verify`, `go mod tidy -diff`, targeted regression/race rerun, and both repositories' `git diff --check` also passed.

### Merged dependency integration

- [mitmproxy-go PR #25](https://github.com/josexy/mitmproxy-go/pull/25) was squash-merged as `ca39bd20eb2ae8c0cd490e860062bc638c5f7825` on 2026-12-02 after its Linux CI passed. The merged main commit's CI also passed.
- Before publication, standalone `CGO_ENABLED=1 go test -race ./...`, `CGO_ENABLED=0 go vet ./...`, module verification/tidy checks, and formatting/diff checks passed.
- The PR's local and remote `codex/fix-http2-preface-before-interceptor` branches were deleted after verifying the merged tree matched the reviewed branch. The dependency checkout is clean on `main`.
- FlowLens now requires `github.com/josexy/mitmproxy-go/v2 v2.0.5-0.20261202112248-ca39bd20eb2a` in `go.mod`, with matching `go.sum` entries. The temporary `go.work` and `go.work.sum` were removed; module resolution uses the downloaded, checksum-verified dependency with no local replacement.
- With `GOWORK=off`, full `task verify`, `go mod verify`, `go mod tidy -diff`, and `git diff --check` passed against that downloaded dependency. No other module versions changed.
- A final public-endpoint HTTP/2 SSE probe against the downloaded dependency paused for 10 seconds, edited query/header fields, and returned 200 SSE about 315 ms after Execute with no capture error. The probe used only a temporary test overlay, not a dependency-source override.
- Before updating FlowLens PR #39, `GOWORK=off CGO_ENABLED=1 go test -race ./internal/services/proxy_service -run 'TestBreakpointRequestEditorSSEDisconnectPreservesResponse|TestBreakpointUpstreamTruncatedHeadersReturnBadGateway|TestRewrittenStreamCancellationKeepsResponseButRetainsFailures' -count=1` passed against the downloaded merged dependency. Module integrity/tidy, strict main-spec validation and diff checks passed again.

### OpenSpec consolidation

At the user's request, the executor/stream refinements were incorporated into this existing change's proposal, design, tasks, breakpoint delta and verification record, and the duplicate change directory was removed. Both added requirement blocks match the main breakpoint specification exactly; the merged delta has 12 unique requirements. `openspec validate --specs --strict --no-interactive` passed all 19 specifications, and artifact consistency plus `git diff --check` passed. Original Task 6.2 remains unchecked. This consolidation changes documentation only; the application fixes, merged dependency and prior verification evidence are retained.
