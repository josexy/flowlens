# Design

## Context

See `proposal.md` for motivation and `specs/` for the observable rules.

- **One writer, two sources.** Capture export (`proxy_service/har_service.go`, `ProxyService.ExportHAR`) and saved-history export (`history_service/har_service.go`, `HistoryService.ExportHAR`) both stream entries through `NewHARFileWriter` → `WriteEntry` → `writeHARInput` → `makeHAREntry` in `proxy_service/har_export.go`. That writer builds `harRequest`/`harResponse` from copies of the traffic data (`harHeaders` copies the header fields), writes JSON by hand field by field, and streams bodies from `HARBody` readers. `writeHARPostData` (`har_post_data.go`) already buffers forms up to 4 MiB (`harFormMaxBytes`) and replays the prefix when it falls back.
- **Derived fields.** Request `cookies` comes from the `Cookie` fields, response `cookies` from `Set-Cookie`, `queryString` from the URL, and `redirectURL` from `Location`. Redacting the sources first therefore redacts the derived fields with no extra code.
- **One export at a time.** `AcquireHARExport` serializes HAR exports across services, so the memory a single export uses bounds the whole process.
- **Starting an export.** `capture.Exporter.Export` runs on the main thread, then starts `runtime.Run(jobExport, ...)`; the work callback must not touch view state. `store.SettingsStore.Current` is the saved configuration every window follows; `Draft` is the Settings window's private copy.
- **Settings storage.** Settings are one SQLite row per section (`app_settings`). Load skips unknown sections, and save upserts only the sections the build knows.

## Goals / Non-Goals

**Goals:**
- When the setting is off, the redaction code is never reached, so HAR output is byte-for-byte identical to today's.
- One redaction module owned by `proxy_service`, used identically by capture and history exports.
- Redaction never changes metrics, entry counts, missing-body accounting, the atomic temp-file write, or body streaming beyond the existing 4 MiB inspection bound.

**Non-Goals:**
- A general data-loss-prevention engine: no value-pattern detection, no user lists. See the proposal's Non-Goals.
- Reusing redaction in other exporters, copy actions, or logs.

## Decisions

### 1. Setting: a new `export` settings section

- `setting_service`: add `ExportConfig{RedactHAR bool \`json:"redactHar"\`}` and `Settings.ExportConfig \`json:"exportConfig"\``, with `Clone`, a default of `&ExportConfig{}` in `setupDefaultSettingsLocked`, and the repository section `export` (constant, `isKnownSettingsSection`, `decodeSettingSection`, `saveSettingsTx`). `UpdatePreservingShortcuts` takes the section from the saved draft like other editable sections. No schema migration: a missing row means the default (off).
- `desktop/store`: add `SectionExport` to `editableSections`, `sectionField`, the section merge in the save path, `NormalizeSettings` (nil → off), and `ResetDraftToDefaults` (off). Add `SettingsStore.RedactHARExports() bool`, which reads `Current`, never `Draft`, so unsaved changes have no effect.
- `desktop/settings`: an **Export** section on the Storage page between History Retention and Disk Usage. It holds one `nui.Switch` row with a hint saying that only HAR exports are redacted and that body coverage is partial. It uses the existing `v.section` and `row` helpers, so light/dark themes and Windows text scaling follow the theme.
- **Alternatives considered:** adding the field to `CacheConfig` or `HistoryRetentionConfig`. Rejected: neither matches the meaning, and a separate section keeps merge and reset per section. A per-export prompt or menu item (Chrome's model) was rejected because the request asks for a setting.

### 2. Passing the flag: request field, read when the export starts

- `proxyservice.HARExportRequest` and `historyservice.HARExportRequest` gain `Redact bool \`json:"redact,omitempty"\``. Services do not read settings themselves; this keeps them testable and avoids a `proxy_service` → `setting_service` runtime dependency for a per-export choice.
- `Exporter` gains `RedactHAR func() bool`, wired in `capture.New` to `data.Settings.RedactHARExports`. `Exporter.Export` reads it on the main thread **before** `runtime.Run` and captures the boolean in the work closure (`exportHAR(options, redact)`). A save that lands during an export therefore cannot change it. This matches the spec scenario and the existing "export scope is stable" rule.
- `HARWriteResult` gains `Redacted bool \`json:"redacted"\``, set by the writer, so the notification reports what was actually written rather than what was requested.

### 3. Writer options, fixed when the writer is built

- `NewHARFileWriter(path, creatorVersion string, options HARWriteOptions)`, plus `WriteHAR` and `WriteHARFile` with the same parameter, where `HARWriteOptions{Redact bool}`. Existing callers and tests pass `HARWriteOptions{}`. Options are fixed at construction because the log-level marker is written in the document header.
- With `Redact`, `writeHARDocumentHeader` writes `"comment":"Sensitive values were redacted by FlowLens.","_redacted":true` in `log` before `entries`. Without `Redact`, the header bytes are unchanged.
- **Alternative considered:** a variadic `...HARWriteOptions` to avoid touching callers. Rejected as an implicit API; about 15 call sites, almost all tests, are a mechanical update.

### 4. Redaction module: `proxy_service/har_redact.go`

A stateless set of functions called from the existing builders only when `Redact` is set:

- **Name matching:** `harSensitiveName(name string, parameter bool) bool` lowercases the name, removes `-`, `_`, and `.`, then checks the exact set and the suffix set from the spec. `parameter` adds `code`, `key`, and `sig`, which are used only for URL query and form parameters, because in JSON (`{"code":0}`, `{"key":"ui.theme"}`) they are too often non-secret.
- **Headers:** `redactHARHeaders([]harNameValue) []harNameValue` works on the copy `harHeaders` already returns, in place and in order. Rules, first match wins, and empty values are always left alone:
  1. `Cookie`: split on `;` and replace each `name=value` value with `[REDACTED]`, keeping leading whitespace and the name; an item without `=` becomes `[REDACTED]`.
  2. `Set-Cookie`: redact only the first `name=value` pair and keep the attributes verbatim. `[`, `]`, and the letters of `[REDACTED]` are valid cookie-octets, so `ParseSetCookie` still fills `cookies[]` with attributes.
  3. A matched name ending in `authorization`: if the trimmed value contains whitespace, keep the first word and append ` [REDACTED]`; otherwise write `[REDACTED]`.
  4. Other matched names: `[REDACTED]`.
  5. `Location`, `Content-Location`, `Referer`, and the HTTP/2 and HTTP/3 `:path` pseudo-header, which carries the request target: the URL rule.
- **URLs:** `redactHARURL(raw string) string` works on the raw string instead of `url.Parse`/`String()`, so encoding, order, duplicates, and anything unparsable stay byte-identical. For a scheme followed by `://` or a scheme-relative reference starting with `//`, the authority runs to the first `/`, `?`, or `#`; anything before its last `@` becomes `%5BREDACTED%5D`. The query between the first `?` and `#`, and the fragment after `#`, are each split on `&`. A pair whose `QueryUnescape`d name (falling back to the raw name) matches with `parameter=true`, and whose value is non-empty, gets the value `%5BREDACTED%5D`; fragment items without `=` stay unchanged. Fragments matter because OAuth implicit-flow redirects carry tokens there. Relative `Location` values and `:path` go through the same query and fragment rule. `makeHARRequest` uses the redacted URL for both `url` and `harQueryString`, so the two cannot disagree.
- **Error text:** `redactHARText` finds HTTP(S)/WS(S) URLs up to whitespace, double quotes, or angle brackets, allowing apostrophes inside user info and query values. For a single-quoted URL it leaves the last quote and trailing punctuation outside the rewrite, then applies `redactHARURL` to the complete URL. Other error text stays unchanged.
- **Local details:** after `fillHARConnection` and `fillHARApp`, `omitHARLocalDetails` clears the client address, family, and port and `_app.path`, and drops an `_app` left empty. Connection IDs and `_ctime` are still computed from the local addresses, which never appear in the output.
- **Alternative considered:** a post-processing pass over the finished JSON. Rejected: it would buffer whole entries, including bodies, and would have to re-derive cookie and query relationships.

### 5. Bodies

- **Forms:** after `harURLEncodedParams`/`harMultipartParams`, replace `Value` with `[REDACTED]` for matched non-empty names (`parameter=true`). For a multipart file part, also clear `_encoding` and keep `fileName` and `contentType`. Forms that fall back to raw text (over 4 MiB, more than 1,000 params, malformed) stay unchanged.
- **JSON:** the media type (from `Content-Type`: `application/json`, `text/json`, or a `+json` suffix) is checked; body available, not Base64. Generalize `inspectHARFormBody` into `inspectHARBody(body, limit)`, which reads up to 4 MiB + 1 and replays the prefix on fallback. If the whole body fits, is valid UTF-8, and `json.Valid` accepts it, `redactHARJSON` rewrites it; otherwise the body is written unchanged. A fallback replays a body that was read from a reader as a reader again, because the writer chooses text or Base64 differently for in-memory data. Request bodies use this in `writeHARPostData`'s raw path; response bodies use it in `writeHARContentJSON`.
- **`redactHARJSON`:** a single-pass byte scanner over already-validated JSON. It keeps a container stack, an "expecting key" flag, and a redaction depth counter. When an object key (unquoted with `strconv`-compatible JSON unescaping) matches with `parameter=false`, the following value is redacted. A non-empty string, number, `true`, or `false` becomes `"[REDACTED]"`; `null` and `""` are copied. Inside a matched object or array, every such scalar is redacted while keys, structure, and whitespace are copied. All other bytes are copied as-is, so formatting survives. It reuses `writeEscapedHARText` for output.
- **Alternatives considered:**
  - `json.Unmarshal` into `any` and re-marshal: rejected, because it loses key order, number text, and formatting.
  - `json.Decoder.Token` re-encoding: rejected, because it loses whitespace.
  - The experimental `encoding/json/v2`: rejected, because it needs a GOEXPERIMENT.
- **Metrics:** `content.size` and `compression` are computed in `makeHARResponse` from the original `HARBody` before any rewrite; `bodySize`/`headersSize` come from metrics. Nothing in the redaction path touches them. `harBodyExpected`/missing counting runs on the original availability.

### 6. Notification and copy

- `harExportNotice` picks `locales.HarExportSuccessRedacted(exported, missing, skipped)` when the result is `Redacted`, and `finish` keeps the same warning-or-success rule.
- New `locales/{en,zh-Hans}.json` keys: the section title, switch label, hint, and redacted success message, then `task i18n:generate`.

## Risks / Trade-offs

- [Users assume "redacted" means safe to share] → The switch hint, user guide, and README state the body and value-pattern limits. The notification says only "sensitive values were redacted", not "sanitized".
- [Over-redaction hides useful debugging data (`next_page_token`, `session` objects)] → The name list is conservative and documented. With the setting off (the default), nothing changes.
- [JSON scanner bugs corrupt output] → It runs only on input `json.Valid` accepts. Tests assert `json.Valid` on the result and byte equality outside redacted values, including escapes, Unicode keys, nesting, and arrays.
- [Extra memory] → At most one 4 MiB buffer plus its rewrite per body side, and only one HAR export runs at a time. Large bodies stream as today.
- [Downgrade] → Older builds ignore and preserve the `export` row; the setting reappears after upgrading again.

## Migration Plan

No data migration. Missing `export` rows read as off. Rollback is reverting the build; the extra row is harmless.

## Open Questions

- Exact English and Chinese wording of the switch hint and notification; settled during copy review, no spec impact.
