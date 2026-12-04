# Verification

Windows amd64, Go 1.27.4, `CGO_ENABLED=0`, 2026-12-04.

- Passed: `go test ./internal/services/proxy_service ./internal/services/breakpoint_service ./internal/desktop/store ./internal/desktop/breakpointwindow ./internal/services/history_service ./internal/desktop/capture ./internal/desktop/logic`.
- Coverage: ordered normalization and metadata; real HTTP/1.1 and HTTP/2 request/response framing; late stream trailers and replacement cleanup; body/status/encoding boundaries; validation retry, cancellation, spool ownership, sequential breakpoints, and capture lifetime.
- Passed: `task i18n:generate`, `task vet:ui`, and executor `TestRender` with `FLOWLENS_RENDER_DIR` set. English/Chinese and light/dark renders were inspected.
- Passed before archive: `openspec validate normalize-breakpoint-framing-headers --strict --no-interactive`. After synchronization, all 19 specs passed `openspec validate --specs --strict --no-interactive`. `git diff --check` and edited guide file links also passed.

The user subsequently removed the header-pane hint. Its locale keys and dedicated render assertions were removed, current documentation was updated, and executor tests, light/dark renders, UI vet, and breakpoint spec validation passed again. The archived proposal/design describe the original plan.

Follow-up simplification consolidated transmission fixtures, replaced the duplicate broker harness with direct preparation checks, and reused the executor retry test. The four affected package suites and final body-focused tests passed; all 19 main specs and guide links validated. Production behavior is unchanged.

macOS/Linux native-window checks and optional race tests were not run.
