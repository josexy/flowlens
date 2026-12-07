# Proposal

## Why

HAR files are the usual way to share captured traffic with teammates, vendors, and support desks. Every FlowLens HAR export includes credentials unchanged: authorization headers, cookies, OAuth codes and tokens in URLs, passwords in form posts, and local process paths. The specs, the README, and the user guide currently forbid any redaction, so a user who wants to share a capture has to clean the file by hand or with a separate tool. Chromium-based browsers sanitize HAR exports by default since version 130, so users now expect a built-in option.

## What Changes

- Add a **Redact sensitive data in HAR exports** switch to a new **Export** section on the Settings **Storage** page. It is persisted as a new `export` settings section and defaults to **off**, so current exports and HAR re-import/resend workflows are unchanged.
- When the switch is on, every HAR export (capture or saved history, all or selected entries) reads the saved setting when the export starts and redacts values matched by one fixed, built-in name list:
  - **Headers:** values of `Authorization`-style headers keep their scheme (`Bearer [REDACTED]`). `Cookie` and `Set-Cookie` keep cookie names and `Set-Cookie` attributes and redact cookie values. Other headers whose names match the list are fully redacted. Header order, duplicates, casing, and empty values stay unchanged.
  - **URLs:** user info (`user:password@`) and the values of query and fragment parameters whose names match the list are redacted in `request.url`, `queryString`, the HTTP/2 and HTTP/3 `:path` header, `Location`/`redirectURL`, `Referer`, `Content-Location`, and URLs inside `_error` text.
  - **Bodies:** matching parameters in structured URL-encoded and multipart forms, and the values under matching keys in JSON request and response bodies up to 4 MiB, are redacted. Other bodies are exported unchanged, and the documentation says so.
  - **Local details:** `_app.path` and the `_clientAddress`, `_clientAddressFamily`, and `_clientPort` extensions are omitted.
- Redacted files keep their original sizes and timings (`headersSize`, `bodySize`, `content.size`, `compression`, `timings`). They are marked with a log-level `_redacted: true` extension and a `log.comment`, and the export result notification states that sensitive values were redacted.
- **BREAKING (contract):** the rule "exports are never redacted" becomes "exports are never redacted unless HAR redaction is on". CSV, Request/Response/Headers/Body, and Request + Response exports stay unredacted.

## Capabilities

### New Capabilities

- None.

### Modified Capabilities

- `traffic-history`: Replace the *Export safety notice* requirement so that redaction applies only to HAR exports when the setting is on, and add a *HAR export redaction* requirement that defines what is redacted, what stays unchanged, and how redacted files are marked.
- `application-settings`: Add a *HAR export redaction setting* requirement: the switch on the Storage page, its default, persistence, and when a saved change takes effect.

## Impact

- **Settings:** `internal/services/setting_service` (`ExportConfig` type, clone, defaults, repository section `export`), `internal/desktop/store/settings.go` (section, editing, merge, normalize, reset, accessor), `internal/desktop/settings/pages.go` (Export section on the Storage page).
- **HAR writer:** `internal/services/proxy_service` (new `har_redact.go`; options threaded through `NewHARFileWriter`, `WriteHAR`, `makeHAREntry`, `writeHARPostData`, and the body writers; `HARExportRequest.Redact` and `HARWriteResult.Redacted`), plus `internal/services/history_service/har_service.go` (`HARExportRequest.Redact`).
- **Desktop export:** `internal/desktop/capture/{export,workspace}.go` (reads the setting on the main thread before the background job, shows the result notification).
- **Copy and docs:** `locales/{en,zh-Hans}.json` and generated accessors; `AGENTS.md`, `README.md`, `README.zh-CN.md`, `docs/user-guide.md`, and `docs/technical/traffic-metrics-and-har.md`.
- **Compatibility:** Older builds skip unknown settings sections and only upsert known ones, so the new `export` row survives a downgrade and an upgrade. HBIN, HAR import, and the CSV/traffic-file export formats are unchanged. HAR import treats `[REDACTED]` as literal text.
- **Non-Goals:**
  - User-editable name lists, regular expressions, or per-export prompts.
  - Detecting secrets by value: JWT or other token patterns in unlisted fields, secrets in URL paths, and secrets inside non-JSON, non-form, binary, Base64, oversized, or malformed bodies.
  - Redacting CSV, Request/Response/Headers/Body exports, copy actions, saved histories, or logs.
  - HAR import changes, such as flagging or rejecting redacted files.
- **Completion Criteria:**
  - With the switch off, HAR output is byte-for-byte identical to the current writer for capture and history sources.
  - With the switch on, the listed headers, cookies, URLs, form parameters, JSON keys, and local details are redacted in capture and history exports, structure and sizes are preserved, and the file and the notification show that it was redacted.
  - The setting persists across restarts, defaults to off, survives a settings reset to defaults as off, and takes effect for the next export after Save.
  - Both locales, affected docs, and the AGENTS.md contract are updated. The affected Go tests, `task vet:ui`, render checks, and `openspec validate add-har-export-redaction --strict --no-interactive` pass.
