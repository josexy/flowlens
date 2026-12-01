# Implementation evidence

Date: 2026-12-01. Platform: Windows/amd64 (PowerShell), Go 1.27.4.
Ordinary checks use `CGO_ENABLED=0`; race checks explicitly use `CGO_ENABLED=1`.

## Final status and archive decision

21/22 tasks are complete. Task 6.2 remains partially verified, not checked off.
The user authorized archiving with documented native-platform limitations and
subsequently asked to skip the remaining Computer Use work and submit the PR.
All five delta specs have been compared and synchronized with the main specs;
unrelated requirements and scenarios were preserved. Archive destination:
`openspec/changes/archive/2026-12-01-add-http-breakpoints/`.

## Published dependency and standalone checks

The HTTP/1 disconnect fix is commit `d009ce529f6f` in
[mitmproxy-go PR #23](https://github.com/josexy/mitmproxy-go/pull/23). Its Test CI
passed. FlowLens pins `v2.0.5-0.20261201125442-d009ce529f6f` in `go.mod`/`go.sum`;
there is no repository workspace or local replace directive required.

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
