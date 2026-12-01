# Tasks

## 1. Persistence

- [x] 1.1 Add independent update settings, defaults, cloning, serialized timestamps, and stale-save protection; verify with CGO_ENABLED=0 go test ./internal/services/setting_service.

## 2. Scheduling and integration

- [x] 2.1 Implement silent checks, promotion, successful-check callbacks, scheduler, live configuration, and shutdown with deterministic tests; verify with CGO_ENABLED=0 go test ./internal/services/app_service ./internal/app.
- [x] 2.2 Wire configuration and settings-store merging, dirty tracking, reset, and save callbacks; verify with CGO_ENABLED=0 go test ./internal/desktop/store ./internal/app.

## 3. Interface and documentation

- [x] 3.1 Add General update controls and a status-bar update icon with a notification dot and version tooltip, matching locales and concise user documentation; run task i18n:generate and CGO_ENABLED=0 go test ./internal/desktop/settings ./internal/desktop/shell, including light/dark render inspection.

## 4. Acceptance

- [x] 4.1 Run task vet:ui, targeted tests across all touched packages, task verify, and openspec validate add-periodic-update-check --strict --no-interactive; compare implemented behavior, specs, and evidence and record platform limitations.

## Acceptance evidence

Verified on Windows amd64 with `CGO_ENABLED=0`:

- `task i18n:generate` regenerated `locales/catalog_gen.go`.
- `task vet:ui` passed with no findings.
- `go test ./internal/services/setting_service ./internal/services/app_service ./internal/app ./internal/desktop/store ./internal/desktop/settings ./internal/desktop/shell ./internal/desktop/update` passed.
- `task verify` passed formatting, `golangci-lint`, UI vetting, locale catalog checks, and all Go packages.
- `task test:race -- ./internal/services/app_service` passed.
- Light/dark update-icon and notification-dot renders and English/Chinese Settings renders passed and were visually verified.
- `openspec validate --specs --strict --no-interactive` passed all 18 specifications.
- `git diff --check` passed.

Shared logic and headless UI tests ran locally; native macOS/Linux window interaction and live network installation were not executed.
