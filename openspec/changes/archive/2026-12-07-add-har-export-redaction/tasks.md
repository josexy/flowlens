# Tasks

## 1. Export Setting Model and Persistence

- [x] 1.1 Add `ExportConfig{RedactHAR}` and `Settings.ExportConfig` to `internal/services/setting_service` (type, `Clone`, `setupDefaultSettingsLocked` default off, repository section `export` in the constant list, `isKnownSettingsSection`, `decodeSettingSection`, and `saveSettingsTx`). Add tests for: default off with no row; save/load round trip; clone isolation; `UpdatePreservingShortcuts` keeping the saved value; and an `export` row surviving a save that omits it (the downgrade case). Verify with `go test ./internal/pkg/database ./internal/services/setting_service`.
- [x] 1.2 Add `SectionExport` to `internal/desktop/store/settings.go` (`editableSections`, `sectionField`, section merge, `NormalizeSettings`, `ResetDraftToDefaults`) and `SettingsStore.RedactHARExports()`, which reads `Current` only. Add store tests for dirty tracking, merge with a concurrent outside update, reset to off, and a draft-only change not affecting `RedactHARExports()`. Verify with `go test ./internal/desktop/store`.

## 2. HAR Writer Redaction

- [x] 2.1 Add `HARWriteOptions{Redact}` to `NewHARFileWriter`, `WriteHAR`, and `WriteHARFile` in `internal/services/proxy_service/har_export.go`, updating every caller and test to pass `HARWriteOptions{}`. Write the log-level `comment` and `_redacted: true` marker only when redacting, and set `HARWriteResult.Redacted`. Add a test that a writer with zero options produces bytes identical to the pre-change output for the existing HAR fixtures in `har_export_test.go`/`har_standard_test.go`. Verify with `go test ./internal/services/proxy_service -run 'HAR' -count=1`.
- [x] 2.2 Add `internal/services/proxy_service/har_redact.go` with name matching, header/cookie rules, the raw-string URL rule, error-text URLs, and omission of local details (`fillHARApp` path; `fillHARConnection` client address, family, and port). Wire it into `makeHAREntry`, `makeHARRequest`, and `makeHARResponse` behind the option. Cover every scenario in the spec's Sensitive name matching, HAR header and cookie redaction, HAR URL redaction, and HAR local detail removal requirements, plus `url`/`queryString` agreement, relative `Location`, `:path`, fragment pairs, unparsable URLs left byte-identical, and the source `TrafficEntry` not being mutated. Verify with `go test ./internal/services/proxy_service -run 'HAR' -count=1`.
- [x] 2.3 Add body redaction. Redact form param values (including multipart file parts dropping `_encoding`). Generalize `inspectHARFormBody` into a bounded `inspectHARBody`. Add the validated-JSON byte scanner and use it for request raw bodies and response content with JSON media types. Tests must cover:
  - spec scenarios: login form, token response, a nested matched value keeping its spacing
  - escaped and Unicode keys, arrays, `null`/`""` copied, numbers/booleans replaced
  - output passing `json.Valid`
  - left unchanged: 4 MiB + 1 JSON, malformed JSON, Base64 and binary bodies, forms that fall back to raw text
  - empty vs missing bodies and the missing-body count
  - spilled-entry bodies
  - `content.size`, `compression`, `bodySize`, `headersSize`, and timings equal to an unredacted export

  Verify with `go test ./internal/services/proxy_service -count=1`.
- [x] 2.4 Document redacted HAR export in `docs/technical/traffic-metrics-and-har.md`: the name list and matching, the header/URL/body/local-detail rules, the 4 MiB JSON bound and unchanged bodies, preserved metrics, the marker, and import treating `[REDACTED]` literally. Check the content and links against the implementation and specs.

## 3. Export Request Plumbing

- [x] 3.1 Add `Redact` to `proxyservice.HARExportRequest` and `historyservice.HARExportRequest` and pass it to `NewHARFileWriter` in `ProxyService.ExportHAR` and `HistoryService.ExportHAR`. Add service tests showing that a capture export (in-memory and spilled entries) and a saved-history export (all and selected IDs) are redacted when `Redact` is true, unchanged when false, and report `Redacted` accordingly. Verify with `go test ./internal/services/proxy_service ./internal/services/history_service`.

## 4. Desktop Setting, Export Flow, Copy, and User Docs

- [x] 4.1 Add `RedactHAR func() bool` to `capture.Exporter`, wire it in `capture.New` to `data.Settings.RedactHARExports`, read it in `Export` on the main thread before `runtime.Run`, and pass it into both HAR requests. Use `HarExportSuccessRedacted` in `finish` when `outcome.har.Redacted`. Add tests in `internal/desktop/capture` showing:
  - the flag is read when the export starts, and a value changed during the job is not used
  - the flag reaches both the capture and history requests
  - the redacted notification has the same warning/success rule
  - CSV and file exports never receive the flag

  Verify with `go test ./internal/desktop/capture`.
- [x] 4.2 Add the Storage page **Export** section with the switch and hint in `internal/desktop/settings/pages.go`. Add `en` and `zh-Hans` keys with matching placeholders for the section title, switch label, hint, and redacted success message, then run `task i18n:generate`. Extend the settings tests for the switch editing the draft and Reset to defaults. Verify with `go test ./locales/... ./internal/services/setting_service ./internal/desktop/settings ./internal/desktop/theme` and `task vet:ui`.
- [x] 4.3 Inspect the Storage page render in light and dark themes and in both languages with `FLOWLENS_RENDER_DIR=<dir> go test ./internal/desktop/settings -run TestRender -count=1`. Confirm the section order, switch alignment, hint wrapping, and `nui.Theme.Border` section borders.
- [x] 4.4 Update the user-facing contract text so it no longer says HAR exports are never redacted:
  - `AGENTS.md` (the export contract bullet)
  - `README.md` and `README.zh-CN.md` (privacy bullets)
  - `docs/user-guide.md` (HAR export and privacy warning: how to turn redaction on, what it covers, and that other export formats stay unredacted)

  Check the content, links, and diff.

## 5. Integration Verification

- [x] 5.1 Run the affected suites with `CGO_ENABLED=0`: `go test ./internal/pkg/database ./internal/services/setting_service ./internal/services/proxy_service ./internal/services/history_service ./internal/desktop/store ./internal/desktop/capture ./internal/desktop/logic ./internal/desktop/settings ./internal/desktop/theme ./locales/...` and `task vet:ui`. Record the results.
  - 2026-12-07, Linux 6.12 arm64 (Debian 13), go1.27.4: all ten packages `ok`; `task vet:ui` exit 0. `task verify` (fmt, golangci-lint, `vet:ui`, i18n check, `go test ./...`) also passed: 47 packages `ok`, no failures.
  - 2026-12-07, Windows amd64, go1.27.4: after fixing scheme-relative user info and apostrophes in error URLs, `CGO_ENABLED=0 go test ./internal/services/proxy_service -run HAR -count=1` and `task verify` passed (formatting, lint with 0 issues, UI vet, catalogs, and all Go packages). The first verify attempt overlapped a MyGo build and lost its temporary `.syso`; the standalone rerun after packaging passed. Added raw-URL, quoted/unquoted error-text, and full-writer regression tests.
- [x] 5.2 Runtime acceptance in the app (needs a display; otherwise leave open with the reason). Capture or import traffic with `Authorization`, cookies, an OAuth `Location` redirect, a login form, and a JSON token response. Export HAR from the capture and from a saved history with the switch off, then on after Save. Confirm:
  - the off file matches the previous behavior
  - the on file follows the spec and carries the marker
  - the notification states the redaction
  - an unsaved switch change has no effect
  - the setting persists across restart
  - CSV/Request exports stay unredacted
  - importing the redacted HAR shows `[REDACTED]`

  Record the platform and evidence.
  - 2026-12-07, Windows amd64: passed with the native app built by `CGO_ENABLED=0 go tool mygo build -o .mygo/har-review -skip-installer -skip-dmg`, an isolated `APPDATA` profile, and synthetic local traffic only. System proxy and CA trust were not enabled.
  - Captured two POST exchanges through the desktop-started proxy and a loopback fixture server: authorization, cookies, sensitive query values, a login form, a JSON request, a JSON response, and a scheme-relative OAuth redirect. Imported a separate four-entry HAR fixture containing the apostrophe error-URL regression into history.
  - Native menus and save dialogs produced `capture-off.har`, `capture-draft.har`, `capture-on.har`, `history-off.har`, and `history-on.har`. The off/draft capture files are byte-identical (SHA-256 `37245e250dbb7fde10f0f0825208588b79a11268ac22997f910a68f0d1dd486e`). The on capture removes all 13 synthetic secret values; the on history removes both reviewed URL leaks, including the later password parameter in `_error`. Both on files carry the marker; all compared sizes, timings, timestamps, states, and entry counts stay unchanged, and local address/process-path extensions are omitted.
  - Native notifications: capture `2 exported, 0 skipped, 0 missing` remains a success; history `4 exported, 0 skipped, 1 missing` remains a warning. Both on notifications state that sensitive values were redacted.
  - With redaction saved on, `capture-on.csv` retains the captured table fields and `request-on.http` retains the original authorization, cookies, query, and form values. CSV has no query/header/body columns; its ordinary schema is unchanged.
  - Re-imported `capture-on.har` through the native dialog: two entries, no failed imports or unavailable bodies. The inspector shows literal `Bearer [REDACTED]`, `sid=[REDACTED]`, and JSON token/nested-password values of `[REDACTED]`.
  - Saved settings, exited through normal app shutdown, and relaunched with the same isolated profile. The Storage switch remains on with Save disabled, and the SQLite `export` row remains `{"redactHar":true}`. Local evidence is retained under `%TEMP%\flowlens-har-acceptance-20261207` (HAR/CSV/HTTP outputs, fixture server, verification script, and `restart-setting.png`).
- [x] 5.3 Run `openspec validate add-har-export-redaction --strict --no-interactive`, then compare the implementation, specs, docs, and acceptance evidence, and note any remaining risks.
  - Valid, including the scheme-relative user-info and apostrophe error-URL scenarios added after review. Windows native acceptance is complete. Remaining limits: name-only matching misses secrets under unlisted names, in URL paths, in non-JSON or fallback-form bodies, and in JSON over 4 MiB (documented); redacted bodies no longer match their `Content-Length` header and `bodySize`, so tools that replay a redacted HAR byte-for-byte may need to recompute framing. Native macOS/Linux acceptance was not repeated in this follow-up.

## Completion

- All 14 tasks completed; archived as `2026-12-07-add-har-export-redaction` after Windows native acceptance.
- Synchronized `traffic-history` and `application-settings`, preserving unrelated requirements and scenarios. `openspec validate --specs --strict --no-interactive`: 19 specs passed, 0 failed.
