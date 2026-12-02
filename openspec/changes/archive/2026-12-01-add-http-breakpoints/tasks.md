# Tasks

Commands and results are recorded in `verification.md`.

## 1. Shared URL Matcher

- [x] 1.1 Move the rewrite wildcard matcher, with its exact capture behavior, to `internal/pkg/urlpattern` and have `rewrite_service` delegate to it.

## 2. Schema and Breakpoint Service

- [x] 2.1 Add the `breakpoint_state` and `breakpoint_rules` tables with schema tests.
- [x] 2.2 Implement rule persistence and validation, unsupported-rule preservation, immutable snapshots, revisioned mutations, background loading with `WaitReady`, change events, and shutdown.
- [x] 2.3 Implement the pause broker: item states, capacity reserved before buffering, validation outside the lock with retry, atomic disable-and-drain, queue revisions published outside the lock, leased body reads, and shutdown that does not depend on proxy stop.

## 3. Proxy Integration

- [x] 3.0 Fix HTTP/1 `Connection: close` disconnect cancellation in `mitmproxy-go` (PR #23) and pin the published revision.
- [x] 3.1 Wire the service into the proxy, wait for readiness at start, and add memory-only breakpoint state and execution records with patch, size-accounting, and clone support; leave the HBIN and HAR codecs unchanged.
- [x] 3.2 Run rewrite rules and breakpoints through one exchange-scoped effective message with unified cancellation, timing deferral, and send observers; keep entry holds until the transfer ends.
- [x] 3.3 Implement validation and normalization (headers, `Host`, HTTP/2 connection headers, HTTP/1 head limit, raw query preservation, status transitions), bounded pre-reads with skip and headers-only policies, encoding chains, and spool cleanup; cover HTTP/1, pipelining, and HTTP/2.
- [x] 3.4 Document the contracts in `docs/technical/http-breakpoints.md` and the metrics guide.

## 4. Desktop Stores, Shell, and Copy

- [x] 4.1 Extract the editable key-value grid into `internal/desktop/widgets` and use it in the Request Editor.
- [x] 4.2 Add the rule and queue stores, including stable query row IDs, selected-body loading, body release on deselect, and skip notifications.
- [x] 4.3 Add the sidebar section and `Primary+7`, the status-bar badge, `Paused` rows with a jump action, skip toasts, and bilingual copy. (Task 7.7 later removed the Overview summary added here.)
- [x] 4.4 Implement the rule management view with the master switch, **Disable & Execute All**, drag reordering, the broad-pattern warning, and the unsaved-rule quit guard.

## 5. Executor Window and App Wiring

- [x] 5.1 Implement the executor view: queue with elapsed time, request and response editors, recreated code view, Hex view, and no shortcut dispatcher.
- [x] 5.2 Wire the service, the executor window controller (`0 → 1` auto-open, close prompt, `CanQuit`), both quit guards, and shutdown order (breakpoints before proxy).
- [x] 5.3 Update the user guide, README, and AGENTS.md, and inspect light and dark renders.
- [x] 5.4 Refine the executor layout: resizable queue, compact action line, phase tabs with counts, row toolbars, Original request tab, HTTP/1 tooltip, and Restore changes.
- [x] 5.5 Fix review issues: new bodies after `204`/`304`, bodyless framing edits, the Waiting signal, blank added query rows, the blocked-window quit guard, patch fields, and HTTP/2 header validation.
- [x] 5.6 Render both languages and themes and inspect them.
- [x] 5.7 Remove the rule row arrows and the URL match tester; keep drag reordering, validation, and the broad-pattern warning.

## 6. Final Verification

- [x] 6.1 Pass strict OpenSpec validation, `task vet:ui`, the i18n check, and `task verify`.
- [ ] 6.2 Native acceptance on Windows, macOS, and Linux: HTTP/1.1 and HTTP/2 edits, `HEAD`/`204`/`304`/`206`, encodings, request skips, headers-only responses, Abort, browser capture through the system proxy, window focus, themes, languages, and quit/update guards.

Task 6.2 is partially verified on Windows only. The user approved archiving with this limitation on 2026-12-01; see `verification.md`.

## 7. Follow-ups (2026-12-02)

- [x] 7.1 Show numeric status choices and center body-only states, keeping Text/Hex for buffered read-only bodies.
- [x] 7.2 Keep captured responses when a released stream is stopped, over HTTP/1.1 and HTTP/2, while deadlines, truncation, unsent responses, and Abort stay errors.
- [x] 7.3 Report EOF before response headers with its stage and the proxy's `502`, without inventing an origin status or a response pause.
- [x] 7.4 Complete upstream HTTP/2 setup before paused interceptors in `mitmproxy-go` (PR #25).
- [x] 7.5 Pin `mitmproxy-go/v2 v2.0.5-0.20261202112248-ca39bd20eb2a` without workspace overrides.
- [x] 7.6 Fold the follow-up proposal, design, requirements, and evidence into this change.
- [x] 7.7 Remove the Overview execution summary and its copy, and drop the `traffic-inspection` requirement and delta so the specs match.
- [x] 7.8 Review fixes: pre-read timeouts degrade instead of dropping, one warning per full queue, localized skip reasons, `Content-Encoding` as an ordinary header on bodyless responses, and elapsed time formatted through `internal/desktop/logic`.
- [x] 7.9 Share one quit guard between the rewrite and breakpoint rule views, merge duplicated test files, and condense the breakpoint docs and these records.
- [x] 7.10 Share rule persistence (`internal/pkg/ruleset`), the draft store (`store.RuleStore`), and the rule list, page, and quit prompt (`internal/desktop/ruleview`) between rewrite and breakpoint rules, and move the duplicated loading and persistence tests to `ruleset`.

The 2026-12-02 follow-ups reuse this archived change at the user's request. Four delta specs remain after Task 7.7.
