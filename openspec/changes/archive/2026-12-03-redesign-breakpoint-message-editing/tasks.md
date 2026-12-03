# Tasks

All Go commands run with `CGO_ENABLED=0` unless noted. "HTTP breakpoints checks" means:
`CGO_ENABLED=0 go test ./internal/pkg/urlpattern ./internal/pkg/ruleset ./internal/services/breakpoint_service ./internal/services/proxy_service ./internal/desktop/breakpoint ./internal/desktop/breakpointwindow ./internal/desktop/store ./internal/app`.

## 1. Decision model and shared lists (`breakpoint_service`)

- [x] 1.1 Replace `Decision.BodyText` with `Body *BodyReplacement{Kind none|text|file, Text, FilePath}`, add `Decision.Method` and `Decision.Path`, add `Pending.Path` and `Pending.OriginalMethod`, and extend `cloneDecision`/`clonePending`. Verify with clone-isolation cases in `broker_test.go` via `CGO_ENABLED=0 go test ./internal/services/breakpoint_service`.
- [x] 1.2 Add `EditableMethods`, the HEAD-change rule, `EditableStatusCodes` (58 registered codes in 200–599), and `IsEditableStatus`. Verify with table tests in `service_test.go`: HEAD is excluded, CONNECT is rejected, and 209, 306, and 1xx are rejected.
- [x] 1.3 Move `breakpointQuery`/`breakpointRawQuery` to `breakpointservice.ParseQuery`/`FormatQuery` and add the verbatim valid-`RawSegment` rule. Verify with tests for untouched raw segments, typed `%`-encoding, invalid raw text that gets re-encoded (space, `#`), duplicates, bare flags, blank added rows, and duplicate or zero row IDs. Keep `proxy_service` compiling with the moved helpers.

## 2. Request line validation and application (`proxy_service`)

- [x] 2.1 Validate method and path in `effectiveHTTPMessage.validate` (Design §3 order), use the new method and request URI in the HTTP/1 head-size check, and regenerate `:method`/`:path` via `rewriteRequestFields`. Verify with `breakpoint_test.go` cases: GET→POST on HTTP/1.1 and HTTP/2, a kept non-standard method, rejection of CONNECT, an invalid token, and to/from HEAD, path errors (empty, no leading `/`, space, `#`, bad `%`), and unchanged request on every rejection.
- [x] 2.2 Apply method, path (`Path`/`RawPath`), and query in `apply`, set `entry.Method` in `installBreakpointMessage`, and fill `Pending.Path`/`OriginalMethod`. Verify that upstream receives the edited method and typed raw path and query, that `Host`/`:authority` and the rewrite-installed upstream target are unchanged, that the traffic entry shows the edited method, and that the response pause sees the edited method. Extend `TestBreakpointsFollowRewriteAndPreserveSequentialEdits`.
- [x] 2.3 Restrict new status codes to `IsEditableStatus` (the original is still accepted), and add a test that `EditableStatusCodes` equals the `xhttp.StatusText` set for 200–599. Verify by extending `TestBreakpointResponseStatusValidation` with 209, 306, and 103.
- [x] 2.4 Update `docs/technical/http-breakpoints.md` "Editing and Normalization" for the method list and HEAD rule, path validation and fixed host/routing, typed raw query segments, registered status codes, and the TRACE body rule. Verify that the doc matches the code paths changed in 2.1–2.3.

## 3. Typed body replacement (`proxy_service`)

- [x] 3.1 Generalize `prepareBreakpointText` into `prepareBreakpointReplacement` (bounded source → encoder chain → bounded buffer → `body_spool`) and implement None (zero length, no encoder), Text (final `Content-Type` check only), and File (regular-file Stat/Open/fstat with `SameFile`, 8 MiB before and after encoding, handle closed before return, empty path rejected). Reject any replacement on unbuffered bodies, a nonempty TRACE body, and a 206 replacement without the status change. Verify with `breakpoint_test.go` cases for each kind, gzip and multi-encoding output size and bytes, oversized file and oversized encoded output, missing path, directory, FIFO (Unix build-constrained), and file changed after choice, plus Text over an `image/png` original with a JSON final type accepted and with an `image/png` final type rejected.
- [x] 3.2 Add `owner.decodedOK` and allow `Content-Encoding` changes without a replacement to re-encode any successfully decoded original, including binary. Reject undecodable or unbuffered originals. Verify by extending the encoding tests and `TestBreakpointBodylessResponseEditsContentEncoding`.
- [x] 3.3 Verify spool ownership: a File preparation superseded by a second Execute, canceled by Abort, canceled by client disconnect, or released by proxy stop deletes its spool and never deletes the chosen file. Extend `TestBreakpointBodyBoundsAndSpoolOwnership` and `TestBreakpointValidationDoesNotMutateRequest`.
- [x] 3.4 Update the "Body Limits and Encodings" section in `docs/technical/http-breakpoints.md` for None/Text/File semantics, file limits and regular-file rule, decoded-content encoding of files, replaceable binary bodies, and locked unbuffered bodies. Verify that the doc's limit table still matches the constants.
- [x] 3.5 Run the HTTP breakpoints checks and `CGO_ENABLED=0 go test ./internal/services/history_service ./internal/desktop/capture ./internal/desktop/logic`, since the captured method and URL feed history/HAR, and verify they pass.

## 4. Draft model and target sync (`internal/desktop/store`)

- [x] 4.1 Add `Method`, `Path`, `Target`, `BodyType`, `initialBodyType`, `BodyFile`, and `fileGuard` to `BreakpointMessageDraft`, remove `BodyData`, compute the initial body type and `BodyLocked()` in `Restore`, and load only `Editable` bodies in `Select`. Verify with `store/breakpoint_test.go` cases: empty → None, text → Text, binary → File (no `ReadBody` call), streaming/oversized → locked, 204→200 → None, 200→204 → locked.
- [x] 4.2 Implement `SyncTarget()` (target ↔ rows) using `breakpointservice.ParseQuery`/`FormatQuery`. Verify with tests for typing a new segment, editing a row, keeping untouched raw segments, duplicates, bare flags, disabled rows kept, a blank added row omitted from the field, and a path-only edit.
- [x] 4.3 Update `Decision`, `HasChanges`, and `Restore` for method, path, body type, text, and file (unchanged type/text and an unchosen original File yield nil `Body`; File without a choice over a non-File original sends an empty path). Verify by extending `TestBreakpointRestoreSnapshotAndBodyEligibility` and `TestBreakpointBlankAddedQueryPreservesOriginalSegments`, then run `CGO_ENABLED=0 go test ./internal/desktop/store`.

## 5. Shared request-line and file widgets (`internal/desktop/widgets`, `internal/desktop/editor`)

- [x] 5.1 Move `requestLineBox`, `methodSelect` (with a methods parameter and disabled state), `urlTextRanges` (plus `TargetTextRanges`), and the visual part of `fileControl` (`FileDropArea`) into `widgets`, and switch the editor to them with no behavior change. Verify with `CGO_ENABLED=0 go test ./internal/desktop/editor ./internal/desktop/store ./internal/desktop/widgets`, existing editor layout tests, and an unchanged Request Editor render in light and dark.

## 6. Executor window UI (`internal/desktop/breakpointwindow`, `internal/app`, `locales`)

- [x] 6.1 Build the request line: `MethodSelect` with `EditableMethods` (fixed for HEAD, disabled while busy), the muted fixed `scheme://host`, a path-and-query `nui.Input` bound to `Target` with `TargetTextRanges` and no submit action, and `SyncTarget()` per frame. Use `EditableStatusCodes` for the response status selector. Verify with `view_test.go` cases for method options (HEAD fixed, non-standard original appended), status options (no 209/306, original non-standard kept), and typing in the field updating the Query tab count.
- [x] 6.2 Rebuild the body pane: Body type select (`none`/`text`/`file`, no empty value, locked when unbuffered, bodyless, or busy), the word-wrap toggle for Text, and centered Locked/Loading/None states. Text uses `CodeView`, kept across type switches and recreated on revert or eligibility change. File uses `FileDropArea` with chosen file or original summary. Remove the Text/Hex sub-tabs, `HexView`, `Inspect`, and `bodyTab`. Verify with updated `TestExecutorStatusTransitionsRebuildBodyEditor`, `TestExecutorRestoreRebuildsEditorAndTabActions`, and `TestExecutorValidationRetryAndBodyIdentity`, plus a test that no hex view or Text/Hex tab exists.
- [x] 6.3 Add `PickFile`/`ResolveFile` to the view with `runtime.Run` jobs and the `fileGuard` stale check (select, revert, clear, and new pick discard late results), reject files over 8 MiB at resolution, and make drops use the first path. Wire `mygo.Dialog.Open` (parent: executor window) and `proxy.ResolveRequestDraftFile` in `internal/app/breakpoint_window.go`, removing the hex-save wiring. Verify with view tests for stale pick results and oversize rejection, and `CGO_ENABLED=0 go test ./internal/app`.
- [x] 6.4 Update the body tab dot (None: none, Text: nonempty, File: chosen or nonempty original) and the Original Request tab (Original/Final method rows when they differ). Verify by extending `TestExecutorTabLabelsMatchDetailStyle`.
- [x] 6.5 Add copy to `locales/en.json` and `locales/zh-Hans.json` with matching keys and placeholders (path-and-query label/placeholder, no-body message, original body summary, file-too-large error, Original/Final method), remove keys that are no longer referenced from both catalogs, and run `task i18n:generate`. Verify with `CGO_ENABLED=0 go test ./locales` and no unused-key failures in `task verify`'s catalog check.
- [x] 6.6 Run `task vet:ui` and `CGO_ENABLED=0 FLOWLENS_RENDER_DIR=/tmp/flowlens-renders go test ./internal/desktop/... -run TestRender -count=1`, then inspect executor renders (request with method/target, response with status, None/Text/File/locked bodies) in light and dark themes and in English and Simplified Chinese. Verify that borders use `nui.Theme.Border` and nothing is clipped.
  - Verified in English on Linux and in Simplified Chinese (and English) on Windows with CJK fonts (request line with method and target, status selector, None/Text/File/chosen-file/locked/loading/bodyless bodies, Original Request). Borders use `nui.Theme.Border` and nothing is clipped.
- [x] 6.7 Update the `docs/technical/http-breakpoints.md` "Desktop" section (request line, body pane, no Hex, revert scope) and the `docs/user-guide.md` Breakpoints section (editing the method/path/query, None/Text/File, binary replacement, 8 MiB file limit, decoded-content encoding, setting `Content-Type` yourself). Verify that the user guide stays task-oriented and links to the technical doc.

## 7. Integration and acceptance

- [x] 7.1 Run the HTTP breakpoints checks, the request editor checks (`CGO_ENABLED=0 go test ./internal/desktop/editor ./internal/desktop/store`), and `task verify`, and record the results and platform.
- [x] 7.2 Run `openspec validate redesign-breakpoint-message-editing --strict --no-interactive` and verify it passes.
- [ ] 7.3 Manual native acceptance on Windows, macOS, and Linux: pause a live HTTPS request and response through the system proxy. Change the method and path/query, replace bodies with None, Text, and a chosen and a dropped file (including a gzip-encoded response), check the wire result in the client and the traffic detail, and confirm temporary spool files are gone after Execute and Abort. Leave this box open with the reason for any platform that is unavailable. Compilation and unit tests are not runtime acceptance.
  - Open on all three platforms: this session has only a headless Linux arm64 shell, with no desktop session or system proxy, and no Windows or macOS host. The end-to-end proxy tests (HTTP/1.1 and HTTP/2 method, path, query, and body edits through a rewrite target, and spool cleanup on Execute, Abort, disconnect, and stop) are not native runtime acceptance.
- [x] 7.4 Compare the implementation against specs/breakpoints/spec.md scenario by scenario and design.md decisions, list acceptance evidence for each, and record remaining risks (FIFO race window, double encoding of pre-compressed files, no binary inspection in the executor).

## Verification record

Platform: Linux 6.12 arm64 (Debian 13), Go 1.27.4, `CGO_ENABLED=0`, 2026-12-02.

- **7.1:** HTTP breakpoints checks plus `./internal/services/history_service ./internal/desktop/capture ./internal/desktop/logic`: pass. `CGO_ENABLED=0 go test ./internal/desktop/editor ./internal/desktop/store ./internal/desktop/widgets`: pass. The 14 Request Editor renders are byte-identical before and after the widget extraction (`cmp`). `task verify`: pass (gofmt, golangci-lint with 0 issues, `mygo vet`, catalog check, and `go test ./...` with 47 packages ok and none failing).
- **7.2:** `openspec validate redesign-breakpoint-message-editing --strict --no-interactive`: valid.

### 7.4 Spec and design comparison

| Requirement / scenario | Evidence |
| --- | --- |
| Typed body replacement: initial type | `TestBreakpointInitialBodyTypes` (empty → None without `ReadBody`, text → Text, binary → File without `ReadBody`, streaming/oversized locked, 204 → None); `TestExecutorBodyTypesAndNoHexView` (File summary: size and `Content-Type`) |
| Unchanged draft forwards original bytes | Store `body()` returns nil for an unchanged type/text or an unchosen original File (`TestBreakpointInitialBodyTypes`, `TestBreakpointRestoreSnapshotAndBodyEligibility`); backend re-encodes only on a `Content-Encoding` change |
| None / Text / Text final `Content-Type` | `TestBreakpointBodyReplacementKinds` (zero length, `Content-Length: 0`, CT/CE kept, validators removed; Text over a binary original accepted with a JSON final type, rejected with `image/png`; invalid UTF-8, NUL rejected) |
| Switching types keeps the draft; headers untouched | `TestExecutorBodyTypesAndNoHexView` (Text → None → Text keeps the editor and text); store decision sends only the selected type; body type never edits header rows |
| File: choose/drop, limits, missing/non-regular, encoding, read at Execute | `TestExecutorBodyTypesAndNoHexView` (first dropped path, clear returns to summary); `TestExecutorFileChoiceDiscardsStaleAndOversizedResults` (8 MiB at selection); `TestBreakpointBodyReplacementKinds` (8 MiB file, 8 MiB after gzip, missing, directory, empty path, gzip/`gzip, br`/zstd bytes, CT unchanged, file changed after choice); `TestBreakpointFileBodyRejectsFIFO` (Unix) |
| Stale file results discarded | `TestExecutorFileChoiceDiscardsStaleAndOversizedResults` (revert, clear, deselect); resolved items fail the `Selected() == d` check |
| Temporary copies cleaned up | `TestBreakpointBodyBoundsAndSpoolOwnership` (superseded, discarded, canceled preparation; Execute, Abort, client disconnect, broker stop through `runBreakpoints`; chosen file intact); `TestBreakpointBodyReplacementKinds` leak check |
| Buffering, encoding, eligibility | Existing oversized/timeout/streaming tests; binary gzip re-encoded to identity and `br`, undecodable/unsupported/unbuffered encoding changes rejected, replacement of an undecodable original allowed, empty original stays empty (`TestBreakpointBodyBoundsAndSpoolOwnership`); 204 → 200 sends an empty, unencoded body (`TestBreakpointBodylessResponseEditsContentEncoding`) |
| Registered status choices, body pane states, no Hex | `TestBreakpointResponseStatusValidation` (209, 306, 103 rejected; drift check against `xhttp.StatusText`); `TestExecutorRequestLineMethodTargetAndStatusChoices`; `TestExecutorStatusTransitionsRebuildBodyEditor`; `TestExecutorBodyTypesAndNoHexView`; renders |
| Executor window: request line, revert | `TestExecutorRequestLineMethodTargetAndStatusChoices` (method select, fixed origin, typing updates `Query(2)`, Enter does not execute, HEAD disabled); `TestExecutorRestoreRebuildsEditorAndTabActions` (method, path, body type, file) |
| Request editing: raw query, blank rows, target sync, typed encoding | `TestQueryParseAndFormat`; `TestBreakpointTargetAndQueryRowsSync`; `TestBreakpointBlankAddedQueryPreservesOriginalSegments` |
| Invalid path, method rules, HEAD, TRACE | `TestBreakpointRequestLineValidation` (HTTP/1.1 and HTTP/2; unchanged request on every rejection; 64 KiB head with the edited target); TRACE cases in `TestBreakpointBodyReplacementKinds` |
| Host and routing kept; method on the wire, traffic entry, response phase | `TestBreakpointsFollowRewriteAndPreserveSequentialEdits` (PUT and `/edited%2Fpath` reach the rewrite target with its `Host` over HTTP/1.1 and HTTP/2; entry method; response pause sees PUT) |
| Response editing: status, 206, bodyless transitions | `TestBreakpointResponseStatusValidation`, `TestBreakpointResponseBodyStatusAndHeaderEdits` |
| Design §7 shared widgets | `widgets.RequestLineBox`, `URLTextRanges`, `TargetTextRanges`, `MethodSelect`, `FileDropArea`, plus `WordWrapButton` (moved so the executor does not copy it); render comparison above |

Interpretations to confirm in review:

- **TRACE:** a decision fails when it changes the method to `TRACE` or replaces a `TRACE` body and the final body is nonempty. A client's own `TRACE` with a body that executes without a method or body change (for example, a header-only edit) forwards as it arrived, so FlowLens never creates such a request and never blocks an otherwise unmodified one.
- **Empty original:** changing `Content-Encoding` on an empty buffered body keeps it empty and unencoded, matching None.
- **Typed query text:** non-ASCII typed segments are percent-encoded, as they are not valid raw request-target text.
- **Blank added rows** survive typing in the path-and-query field and stay after the typed rows.

Remaining risks: a path swapped for a FIFO between `stat` and `open` can still block validation briefly; an already compressed file is compressed again unless the user removes or changes `Content-Encoding`; binary bodies cannot be inspected in the executor (the traffic detail still offers Hex after release); native acceptance (7.3) remains open.

## Archive record

- Archived on 2026-12-03 using the `spec-driven` schema, with the user's explicit approval to synchronize specs and retain the incomplete native acceptance record.
- Synchronized `breakpoints` into `openspec/specs/breakpoints/spec.md`: four requirements added, three modified, and two removed. All delta requirements match the main spec; its title, Purpose, and unrelated requirements remain unchanged.
- The change passed `openspec validate redesign-breakpoint-message-editing --strict --no-interactive` before synchronization. After synchronization, `openspec validate --specs --strict --no-interactive` passed all 19 specs, and `git diff --check` passed.
- Task completion remains 26/27. Task 7.3 remains unchecked: manual native acceptance on Windows, macOS, and Linux is still outstanding. The existing acceptance evidence and limitations above are retained; archiving does not mark that acceptance complete.
