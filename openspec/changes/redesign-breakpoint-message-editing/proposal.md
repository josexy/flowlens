# Proposal

## Why

The Breakpoints Executor edits bodies in place as UTF-8 text and falls back to a read-only Text/Hex viewer for everything else. A user who pauses a binary response can look at it but cannot replace it. The request line cannot change the method or path, and the status selector lists all 400 codes from 200 to 599, most of them unassigned. Breakpoint editing should work like the HTTP Request Editor: choose a body type, edit the request line, and pick from status codes that actually exist.

## What Changes

- **Body types:** request and response bodies get a body type selector (**None**, **Text**, **File**) modeled on the HTTP Request Editor. None sends a zero-length body. Text replaces the body with typed UTF-8 text. File replaces it with a local file chosen by dialog or drag-and-drop, limited to 8 MiB, treated as decoded content and encoded with the final `Content-Encoding`. The initial type reflects the paused body: None when empty, Text when it can be edited as text, and File (the original body, shown as size, `Content-Type`, and reason) when it is buffered but not text.
- **Binary bodies become replaceable:** buffered bodies that are binary, invalid UTF-8, have a non-UTF-8 charset, or use an undecodable encoding are no longer read-only. They forward unchanged by default and can be replaced with None, Text, or File. Streaming, oversized, and timed-out bodies stay locked, because their bytes are not buffered.
- **BREAKING (UI):** the Text/Hex sub-tabs and the hex viewer are removed from the executor. Binary original bytes are no longer copied into the interface.
- **Request method:** the request line gets a method selector with `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, `TRACE`, plus the paused method if it is not in that list. Changing to or from `HEAD` is not allowed, because it changes how the response is framed for the client. The backend regenerates `:method` and the HTTP/1 request line.
- **Request path and query:** the request line shows the scheme and host as fixed text, followed by an editable path-and-query field that stays in sync with the Query tab. The host cannot be changed and routing is unchanged. Untouched and typed query segments keep their raw encoding, and an edited path keeps its typed percent-encoding.
- **Status codes:** the status selector lists only registered status codes from 200 to 599 (58 codes, numeric only), plus the paused code if it is not registered. The backend accepts only those codes as new values.
- **Revert and change markers** cover the method, path, body type, and chosen file in addition to the existing query, header, status, and text edits.
- The traffic table and detail views show the edited method, as they already do for an edited URL.

### Non-goals

- Form-data, URL-encoded, JSON, or XML body types, and automatic `Content-Type` changes when the body type changes. Headers stay under the user's control.
- Replacing streaming, oversized, or timed-out bodies, or raising the 8 MiB limit.
- Editing the scheme, host, or port, or changing upstream routing. The `Host` header stays editable as before and still does not route.
- Free-text custom methods, or `CONNECT`.
- Changes to rule matching, the pause queue, timing, abort semantics, HAR, or HBIN.

### Completion criteria

- The executor offers None, Text, and File for eligible bodies. Replacements reach the wire with the correct `Content-Length` and `Content-Encoding`, and validation errors keep the item paused.
- Method, path, and query edits reach the wire over HTTP/1.1 and HTTP/2. The host and routing are unchanged, and changes to or from HEAD are rejected.
- The status selector shows only registered codes, plus a non-standard original code.
- No hex view remains in the executor. Proxy, store, and executor tests, render checks in light and dark themes and both languages, docs, and `openspec validate --strict` pass.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `breakpoints`: the request line can edit the method and the path with query (host fixed). Bodies are replaced by type (None/Text/File) and binary buffered bodies become replaceable. The hex view is removed. Status choices are limited to registered codes. Revert covers the new fields, and status, encoding, and body-state rules are restated for typed replacements.

## Impact

- **Owners:** `internal/services/breakpoint_service` (decision model, shared method and status lists); `internal/services/proxy_service` (`breakpoint_validation.go`, `breakpoint_body.go`, `breakpoint.go`: validation, file reading, encoding, method/path application, traffic-entry method); `internal/desktop/store` (draft model, target and query sync, body type, revert); `internal/desktop/logic` (pure path/query target helpers); `internal/desktop/widgets` (method selector, URL text ranges, file drop control moved out of the editor for shared use); `internal/desktop/editor` (switches to the shared widgets with no behavior change); `internal/desktop/breakpointwindow` (request line, body pane, hex removal); `internal/app/breakpoint_window.go` (file picker and resolver wiring instead of hex-save wiring).
- **Protocols:** HTTP/1.1 request line and HTTP/2 `:method`/`:path` are regenerated from the edited request. Framing (`Content-Length`, removed `Transfer-Encoding` and trailers), validators, digests, and range headers follow the existing body-change rules. Routing targets set by rewrites are kept.
- **Persistence:** none. Drafts and chosen file paths stay in memory. Breakpoint metadata stays out of HBIN and HAR. The captured method/URL reflect edits, as URL edits already do.
- **Platforms:** file dialogs and drag-and-drop use MyGo on Windows, macOS, and Linux. Only regular files are accepted, which avoids blocking on FIFOs and devices. Edited spool files are deleted on every outcome, including on Windows.
- **Docs and copy:** `docs/technical/http-breakpoints.md`, `docs/user-guide.md` (Breakpoints), and `locales/{en,zh-Hans}.json` with `task i18n:generate`.
- **Unaffected:** rule persistence and matching, rewrite rules, Python plugins, process attribution, settings, shortcuts (the executor still binds none), updates, history formats, and the website.
