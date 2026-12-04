# Tasks

## 1. Retention and acceptance

- [x] 1.1 Implement bounded proxy-owned retention of eligible waiting-abort snapshots with capture lifetime guards, complete-copy publication, and safe cleanup; add focused payload/encoding/failure/race tests and update technical/user documentation. Verify with `CGO_ENABLED=0 go test ./internal/services/proxy_service -run 'TestBreakpoint.*(Retain|Abort|BodyAvailability)' -count=1`.
- [x] 1.2 Extend end-to-end request/response Abort and Abort All regression coverage for live/history/spill/export preservation, committed edits, metrics, and capture admission/lifetime; verify using the same focused test command and existing breakpoint lifecycle tests. Also verify terminal body-export eligibility and missing-body handling in proxy and desktop logic tests.

## 2. Integration verification

- [x] 2.1 Run `CGO_ENABLED=0 go test ./...`, `task vet:ui`, `openspec validate retain-aborted-breakpoint-bodies --strict --no-interactive`, and `git diff --check`; compare code, delta scenarios, docs, and test evidence and record platform/results/remaining limits here.

## Workflow follow-up

- Synchronize delta specs and archive after implementation/verification as required by AGENTS.md; validate all synchronized specs with `openspec validate --specs --strict --no-interactive`.

## Acceptance evidence

- Platform: Windows amd64, 2026-12-04. All commands below passed.
- Focused regression: `CGO_ENABLED=0 go test ./internal/services/proxy_service ./internal/desktop/logic -run 'TestBreakpoint.*(Retain|Abort|BodyAvailability)|TestBreakpointRecordingPauseGenerationAndStop|Test.*Export' -count=1`.
- Full application suite: `CGO_ENABLED=0 go test ./...`.
- UI lifecycle: `task vet:ui`.
- Race regression (MinGW GCC): `CGO_ENABLED=1 go test -race ./internal/services/proxy_service -run 'TestBreakpoint.*(Retain|Abort|BodyAvailability)|TestBreakpointRecordingPauseGenerationAndStop' -count=1`.
- Spec/diff checks: `openspec validate retain-aborted-breakpoint-bodies --strict --no-interactive`, `git diff --check`, and changed Go files clean under `gofmt -l`.
- Acceptance: real proxy request/response Abort and Abort All; HTTP/2 sibling stream and HTTP/1 pipeline behavior; empty/text/binary/encoded-chain/unsupported/damaged/oversized/spooled bodies; exact HBIN/HAR/raw export payloads and unknown transport metrics; committed edits versus unexecuted drafts; admission, deletion, clear and generation changes; copy/cache failures and Windows spool cleanup. Existing lifecycle tests cover interrupted preparation, disconnect and shutdown.
- Final contract review: retained snapshots use existing readers/codecs and no HBIN version changes; terminal failure/cancellation exports now depend on body availability; streaming and incomplete/undecodable supported bodies remain unavailable. Documentation and deltas agree with these boundaries.
- Limits: no manual native GUI exercise or macOS/Linux runtime run; no UI layout changes. Old histories with missing bodies cannot be recovered.
