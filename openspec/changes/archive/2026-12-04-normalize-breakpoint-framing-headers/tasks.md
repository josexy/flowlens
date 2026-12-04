# Tasks

Run commands from the FlowLens repository root. Set `$env:CGO_ENABLED = '0'` before Go checks in PowerShell (or `CGO_ENABLED=0` in a POSIX shell). Reuse existing breakpoint fixtures and add feature-focused cases rather than another proxy test harness.

## 1. Backend normalization and contract documentation

- [x] 1.1 Add the case-insensitive managed-field classification and ordered merge in the proxy service's breakpoint validation code. Add table-driven coverage for removal, addition, changed/empty/nonnumeric values, case variants, duplicates, clear-all, originally absent fields, and interleaved ordinary headers; verify managed-only edits reproduce the original effective layout and ordinary edits retain order, casing, duplicates, and empty values.
- [x] 1.2 Replace the managed-header equality rejection with normalization while preserving raw syntax checks and unmanaged protocol/Host checks. Verify direct request and response decisions accept ignored framing edits on both protocols, including draft HTTP/2 Transfer-Encoding, while CR/LF, pseudo-headers, invalid Host, HTTP/2 Connection, and invalid TE still fail atomically and can be corrected and retried.
- [x] 1.3 Integrate normalization with the existing replacement, re-encoding, status, and apply paths; add cases to the existing body/status tests that combine managed edits with Text/File/None, Content-Encoding changes, original HEAD/304 lengths, transitions to/from bodyless status, and originally empty bodies. Verify encoded lengths, reader ownership, old trailer/validator cleanup, and no body-change flag for ignored edits alone.
- [x] 1.4 Update `docs/technical/http-breakpoints.md` to distinguish ignored draft framing from outgoing protocol validation and to document unchanged-stream preservation versus existing replacement cleanup. Verify its validation order and header/body descriptions agree with the delta and implementation, with no changes to the shared rewrite policy.

## 2. Transmission and lifecycle regression coverage

- [x] 2.1 Extend existing local proxy fixtures in `internal/services/proxy_service/breakpoint_test.go` to execute request and response decisions with managed fields deleted or conflicting, with and without body replacement, over HTTP/1.1 and HTTP/2. Verify received bytes and actual outgoing header blocks, correct final lengths, no Content-Length/Transfer-Encoding conflict on HTTP/1.1, and no Transfer-Encoding on HTTP/2.
- [x] 2.2 Add an unchanged-stream case whose final bytes/trailers become available only after Execute, using the existing streaming fixtures. Verify Execute does not wait for EOF to compute length, original trailers arrive on both protocols, unknown lengths are not changed to zero or prefix size, and replacement cases clear actual old trailers along with their declarations.
- [x] 2.3 Extend the sequential-breakpoint/capture fixture to combine ignored managed edits with ordinary edits. Verify the next pause and captured effective headers contain the normalized result and preserve layout/sensitivity metadata. Run existing stale-generation, atomic-validation, cancellation, and spool-ownership tests to confirm no early commit, leaked replacement, revived entry, or fabricated completion metric.

## 3. Executor feedback, localization, and user guidance

- [x] 3.1 Align `validHeaderName` in the breakpoint executor so a valid draft Transfer-Encoding name is accepted on HTTP/2 while other forbidden names remain flagged. Update `TestExecutorHTTP2HeaderValidation`; extend store/executor coverage to verify disabling, deleting, and clearing managed rows still submits the draft through the existing backend path and that an unrelated validation failure remains retryable.
- [x] 3.2 Add the short automatic-handling hint in both request and response header panes using existing themed text conventions, with matching keys in `locales/en.json` and `locales/zh-Hans.json`. Run `task i18n:generate`; verify generated accessors and exercise existing executor render states in both locales without adding read-only row controls or changing focus/restore behavior.
- [x] 3.3 Update the Breakpoints section of `docs/user-guide.md` to explain that these three rows do not force the final wire headers, body changes determine lengths, and actual results appear in Capture. Verify the example of disabling Content-Length matches the new successful execution behavior and links still resolve.

## 4. Integrated acceptance and completion evidence

- [x] 4.1 Run `go test ./internal/services/proxy_service ./internal/services/breakpoint_service ./internal/desktop/store ./internal/desktop/breakpointwindow ./internal/services/history_service ./internal/desktop/capture ./internal/desktop/logic` with `CGO_ENABLED=0`. Verify all selected suites pass, including the real HTTP/1.1 and HTTP/2 transmission cases; record commands, platform, results, and any unavailable checks.
- [x] 4.2 Run `task vet:ui`, then set `$env:FLOWLENS_RENDER_DIR = Join-Path $env:TEMP 'flowlens-breakpoint-framing-render'` and run `go test ./internal/desktop/breakpointwindow -run TestRender -count=1`. Inspect the affected header-pane renders in light/dark themes and English/Simplified Chinese, including narrow layouts, to verify the hint wraps without clipping or obscuring existing controls.
- [x] 4.3 Run `openspec validate normalize-breakpoint-framing-headers --strict --no-interactive` and `git diff --check`. Compare the final implementation, documentation, and acceptance evidence against every new/modified scenario; record remaining limitations explicitly and do not mark unavailable runtime acceptance as complete.

## Workflow follow-up

- After implementation and verification, archive this change through `openspec-archive-change`, synchronizing the breakpoint delta and validating the resulting main specs.
