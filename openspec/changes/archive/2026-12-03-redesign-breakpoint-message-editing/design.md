# Design

## Context

See proposal.md for motivation and specs/breakpoints/spec.md for the required behavior. Current state that shapes the approach:

- `breakpointservice.Decision` carries `Headers`, `Query`, `StatusCode`, and `BodyText`, each a pointer where nil means unchanged. `proxy_service` validates a decision against a detached copy (`effectiveHTTPMessage.validate`), returns an immutable `preparedBreakpointDecision` that owns any new body spool, and applies it in `effectiveHTTPMessage.apply`. The broker closes stale or canceled preparations.
- `prepareBreakpointBody` buffers up to 8 MiB into `body_spool`. It marks a body `Editable` only when its type, charset, and UTF-8 checks pass, and otherwise sets a `Reason`. Unbuffered bodies (`too_large`, `streaming`, `timed_out`) forward their live stream.
- `store.BreakpointMessageDraft` holds query rows (`RowID` and `RawSegment` keep untouched raw encoding), header rows, status, `BodyText`, and `BodyData`. `BodyData` is the read-only bytes copied into the UI only for the Text/Hex viewer. `breakpointwindow.View` builds the editor and owns a `CodeView` and an `inspect.HexView`.
- The HTTP Request Editor already has a method select, a URL input with colored ranges, and a file drop control (`internal/desktop/editor/requestline.go` and `rows.go`). They are package-private.
- `mitmproxy.WithHTTPUpstreamTarget` routes by scheme and authority only. Path and query always come from the request, so path edits need no routing change. `req.Clone` keeps any target a rewrite installed in the context.
- `breakpoint_service` must stay free of transport and desktop dependencies.

## Goals / Non-Goals

**Goals:**
- One decision model that `proxy_service` validates and that the store, UI, and backend all read the same way: method, path, query, status, headers, and a typed body replacement.
- Shared lists of methods and registered status codes, so the UI cannot offer what validation rejects.
- Reuse the Request Editor's request-line and file controls instead of building parallel copies.

**Non-Goals:**
- Changing how the Request Editor behaves or looks. Its controls move into `widgets` unchanged.
- Streaming a File body from disk past 8 MiB, or keeping the file open after validation.
- Any persistence, HBIN, or HAR change.

## Decisions

### 1. Decision model (`internal/services/breakpoint_service/queue_models.go`)

```go
type BodyKind string // "none" | "text" | "file"
type BodyReplacement struct {
    Kind     BodyKind
    Text     string // Kind == text
    FilePath string // Kind == file; read during validation
}
type Decision struct {
    Action     Action
    Method     *string           // new; nil = unchanged
    Path       *string           // new; raw escaped path, nil = unchanged
    Headers    *[]HeaderField
    Query      *[]QueryParam
    StatusCode *int
    Body       *BodyReplacement  // replaces BodyText; nil = unchanged
}
```

`Pending` gains `Path` (the effective `URL.EscapedPath()`) and `OriginalMethod` (the client's method), so the store can seed the target field and the Original Request tab can show a method change. `cloneDecision` and `clonePending` copy the new fields.

*Alternative:* a single `Target *string` holding path and query. Rejected because the query rows already carry the raw-segment identity contract, and two sources for the query would need conflict rules.

### 2. Shared lists and query helpers in `breakpoint_service`

- `EditableMethods = GET, POST, PUT, PATCH, DELETE, OPTIONS, TRACE` and `IsHEADChange(from, to)`. HEAD is never offered and never accepted as a change in either direction. A non-standard paused method is accepted only when unchanged.
- `EditableStatusCodes`: a literal list of the 58 registered codes in 200–599, with `IsEditableStatus(code)`. A test in `proxy_service`, which may import `xhttp`, checks that the list equals `{200 ≤ c ≤ 599 : http.StatusText(c) != ""}`, so drift fails the build.
- `ParseQuery(raw) []QueryParam` and `FormatQuery(original, edited []QueryParam) (string, error)` move here from `proxy_service` (`breakpointQuery` and `breakpointRawQuery`). They use only `net/url`. `FormatQuery` gains one rule: a row whose `RawSegment` is valid raw query text (no `&`, `#`, whitespace, control bytes, or bad `%` escapes) and decodes to the row's key, value, and `HasEquals` is emitted verbatim. Any other row is re-encoded with `url.QueryEscape` as today. Original untouched rows still match by `RowID` first. The store uses the same helper to render the URL field, so the field shows exactly what will be sent.

*Alternative:* derive status codes in the UI from `xhttp`. Rejected because the backend must enforce the same set, and `breakpoint_service` cannot import `xhttp`.

### 3. Validation order (`proxy_service/breakpoint_validation.go`)

`validate` runs entirely on the detached copy, in this order. The first failure closes any prepared spool and returns the error. The item stays paused.

1. **Method** (request only): token syntax via `httpguts.ValidHeaderFieldName`, not `CONNECT`, in `EditableMethods` or equal to the paused method, and no change to or from HEAD.
2. **Path** (request only): non-empty, starts with `/`, no whitespace, control bytes, `?`, or `#`, and valid percent-encoding. Set `URL.Path` from `url.PathUnescape`. If the typed path is not already a valid `RawPath`, escape only the bytes a `RawPath` cannot hold, copying each validated `%XX` sequence and every unreserved character, sub-delimiter, `:`, `@`, `/`, `[`, and `]` unchanged. Set `URL.RawPath` to that escaped result only when it differs from the default encoding of `URL.Path`. Thus `/café/a%2Fb/%7e(1)` becomes `/caf%C3%A9/a%2Fb/%7e(1)` without losing the encoded slash, escape casing, or parentheses.
3. **Query** via `breakpointservice.FormatQuery`. **Status** via `IsEditableStatus` or equal to the original.
4. **Headers**: unchanged rules.
5. **Body replacement**: see Decision 4. **TRACE**: a final TRACE with a nonempty final body fails. **206**: any replacement while the final status is 206 fails, as today.
6. **Encoding change without a replacement**: re-encode the original decoded payload. This now requires `owner.decodedOK`, which is set only after a successful decode within the limit, instead of `info.Editable`, so binary bodies can be re-encoded too.
7. **Framing and layout**: `rewriteRequestFields` regenerates `:method` and `:path` from the copy. The HTTP/1 64 KiB head check uses the new method and request URI, and `WithRequestHeaderBlock` validates the layout. `WithHTTPUpstreamTarget` is not called, so routing, including a rewrite's target in the context, is unchanged.

### 4. Body replacement preparation (`proxy_service/breakpoint_body.go`)

`prepareBreakpointText` generalizes to `prepareBreakpointReplacement(ctx, src io.Reader, encoding string)`. The source is limited to 8 MiB + 1 bytes and must stay within 8 MiB. It runs through the existing synchronous encoder chain into the bounded `breakpointEncodedBuffer` (8 MiB, checks `ctx`), and then into a new `body_spool` store owned by a `rewriteSpoolBody`.

- **None**: `http.NoBody`, length 0, `rewrittenBodyFields(…, 0)`. No encoder runs, and `Content-Type` and `Content-Encoding` are untouched.
- **Text**: UTF-8, no NUL, and at most 8 MiB, as today. Only the **final** `Content-Type` is checked with `validateBreakpointTextType`. The check on the original type is dropped, because Text is now a replacement rather than an in-place edit.
- **File**: `os.Stat` must report a regular file, which rejects directories, devices, FIFOs, and sockets before any blocking `open`. Size must be at most 8 MiB. Then `os.Open`, `f.Stat()` with `os.SameFile` and the regular-file check repeated, and reading through `io.LimitReader`. The handle closes before `validate` returns. No `Content-Type` check runs, and the file's name or extension never touches headers. An empty `FilePath` fails with "choose a file".
- **Unbuffered original** (`Availability != "available"`): any `Body` is rejected with the existing reason. The live stream is never closed early.

**Ownership:** the prepared decision owns the spool. The broker's existing contract closes it on cancel, stale validation, or shutdown, and `apply` transfers it to the exchange, where `rewriteSpoolBody.Close` deletes it after readers close. Windows behaves the same because `body_spool` defers deletion until handles close. The chosen file is only read.

### 5. Applying a decision (`proxy_service/breakpoint.go`)

`preparedBreakpointDecision` gains `method`, `path`, and `rawPath`. In `apply` (request phase), `changed` now also covers method and path. The cloned request gets `Method`, `URL.Path`, `URL.RawPath`, and `URL.RawQuery` before `WithRequestHeaderBlock`. `installBreakpointMessage` also sets `entry.Method`. Pending construction fills `Path` and `OriginalMethod`. The response phase already reads `m.req.Method`, so bodyless detection and the next pause see the edited method.

### 6. Draft model and sync (`internal/desktop/store/breakpoint_queue.go`)

All state lives on the main thread. Background work goes through `runtime.Run`.

- **New fields:** `Method`, `Path`, `Target` (the path-and-query text bound to the input), `BodyType` (`none|text|file`), `initialBodyType`, `BodyFile *logic.RequestFileValue`, and `fileGuard uint64`. `BodyData` is removed, and `originalBodyText` stays.
- **Initial body type, set in `Restore`:** none if the body is bodyless or buffered and empty. Text if `Body.Editable`. File (the original) if the body is buffered and not text. Unbuffered bodies are locked, and `BodyLocked()` reports `Bodyless() || Availability != "available"`. A status change from 204/304 to 200 unlocks the body with initial None.
- **Loading:** `Select` calls `ReadBody` only when `InitialBodyType() == BodyText` (nonempty editable text bodies). Empty and non-text bytes never enter the UI, which also removes `BodyData` retention.
- **Target and row sync:** `SyncTarget()` is called once per frame before the request line builds, and compares the last-seen target and row signatures, following the Request Editor's `syncQuery` pattern. When the target changes, split at the first `?` and put the path in `Path`. A path-only change keeps all query rows, their positions, IDs, and edit flags intact. Only a changed query is re-parsed with `breakpointservice.ParseQuery`. Index enabled, non-added rows by `RawSegment` into ordered queues of row IDs; each typed segment consumes the first matching ID or gets a new one. This preserves duplicate order with linear work instead of scanning the table for every segment. Disabled and blank added rows stay after the typed rows. When only the rows change (including alongside a path-only edit), re-render `Target` as `Path + "?" + FormatQuery(...)`, with no `?` when nothing is enabled. A row edited in the table keeps its stale `RawSegment`, and `FormatQuery` re-encodes it because the segment no longer decodes to the row. Compute the row signature once after any query reconstruction.
- **`Decision`:** `Method` and `Path` are set when they differ from the original. `Body` is nil when the body is locked, when the type equals the initial type with unchanged text and no chosen file, or when the initial type is File and no file was chosen. Otherwise it is set to `{Kind, Text}` or `{Kind: file, FilePath}`. File with no choice over a non-File original sends an empty path, so validation reports it in the usual place.
- **`HasChanges` and `Restore`:** cover method, path, body type, text, and file. `Restore` increments `fileGuard` and `BodyRevision`.

### 7. Shared widgets (`internal/desktop/widgets`)

These move out of `internal/desktop/editor`, and the editor calls them with identical output:

- `RequestLineBox` and `MethodSelect(c, theme, method *string, state, methods []string, disabled bool)`. The current method is appended when it is not in `methods`, as today.
- `URLTextRanges(raw, theme)` and `TargetTextRanges(origin, target, theme)`. The second computes ranges on `origin+target` and shifts them by the origin's rune length.
- `FileDropArea(c, theme, key, FileDropOptions{File, Summary, OnChoose, OnDrop, OnClear})`. This is the visual drop zone and file card. Picking, resolving, and stale guards stay in each owner (`editor.pickFile` and the executor view). `widgets` gains an import of `logic`. There is no cycle, because `logic` does not import `widgets`.

### 8. Executor view (`internal/desktop/breakpointwindow/view.go`) and app wiring

- **Request line (request):** `MethodSelect` with `EditableMethods`, disabled for HEAD or busy items. Then the origin `scheme://host` as muted selectable text, which is not focusable for editing, and an `nui.Input` bound to `d.Target` with `TargetTextRanges`. There is no `OnSubmit`, so Enter never executes. The Rewritten badge and actions are unchanged. The response line is unchanged except that `statusOptions` uses `EditableStatusCodes` plus a non-standard original.
- **Body pane:** a `PaneToolbar` with a Body type select. Values are `none`, `text`, and `file`, never an empty string. It reuses the `WorkspaceHttpRequestBodyType*` labels and is disabled when the body is locked or the item is busy. A word-wrap toggle appears for Text. Content states:
  - **Locked:** a centered lock message for unbuffered bodies or a bodyless message. Existing copy.
  - **Loading.**
  - **None:** a centered "sent without a body" message.
  - **Text:** the existing `CodeView`, recreated on `BodyRevision` or eligibility changes and kept across type switches.
  - **File:** `FileDropArea` showing the chosen file, or the original summary (size via `logic.FormatFileSize` and `Content-Type`).
- **Removed:** the Text/Hex sub-tabs, `bodyTab`, `hex`, `Inspect` dependencies, and the `BodyData` paths.
- **Picking files:** `View.PickFile` and `View.ResolveFile` run as `runtime.Run` jobs keyed `breakpoint-window:file`. A result applies only if the same draft is still selected and `fileGuard` is unchanged. Selecting another item, Revert, Clear, a new pick, and resolution all bump or check the guard. Files over 8 MiB are rejected at resolution with a notifier error.
- **Tab dot:** based on the draft. None has no dot. Text shows a dot when the text is nonempty. File shows a dot when a file is chosen or the original has a size.
- **Original Request tab:** shows Original method and Final method rows when they differ, and otherwise one Method row.
- **App wiring:** `internal/app/breakpoint_window.go` drops `Inspect.SaveBody` and `PickSavePath`, and sets `PickFile` to `mygo.Dialog.Open` (capturing the local `window` variable) and `ResolveFile` to `proxy.ResolveRequestDraftFile`.
- **Focus and shortcuts:** the window still registers no application shortcuts. Text inputs and the code editor keep their keys.
- **Themes:** borders use `nui.Theme.Border`, and the drop-zone highlight uses semantic colors. Check light and dark.
- **Copy:** new keys go in both `en` and `zh-Hans`: path-and-query label and placeholder, no-body message, original-body summary title, file-too-large error, and Original/Final method. Keys that become unused, such as the read-only body banner if no longer referenced, are removed from both catalogs. Then run `task i18n:generate`.

## Risks / Trade-offs

- [Method change alters response framing for the client] → To or from HEAD is forbidden in both the UI and validation. Other changes, such as GET to POST, keep response framing valid. A server rejecting the new method is the user's choice.
- [A File body is encoded, so an already-compressed file sent with `Content-Encoding: gzip` gets double-encoded] → This is the documented semantics the user chose: the file is decoded content. The user guide says to remove or adjust `Content-Encoding` to send different bytes.
- [Path swapped for a FIFO between `Stat` and `Open` could block validation] → Stat, open, and fstat with `SameFile` leave only a narrow local race on a path the user chose. The file is a trusted local resource, and cancellation still releases the item once the open returns.
- [Up to 8 MiB in memory per concurrent File/Text validation] → Same bound as today's text path. Validations are per-item and short-lived, and the result spools above 4 MiB.
- [URL field and rows diverge or lose raw encoding] → One shared `ParseQuery`/`FormatQuery` for the store and backend, plus store tests for typing, row edits, duplicates, bare flags, blank rows, and disabled rows.
- [Moving request-line and file widgets regresses the Request Editor] → Pure moves with unchanged signatures in behavior. Run the editor tests and render tests before and after.
- [Binary bodies can no longer be inspected in the executor] → Accepted by the user. The traffic detail view still offers Hex after the exchange resolves.

## Migration Plan

No data migration: drafts are in-memory, and no SQLite, HBIN, or HAR format changes. Implementation order: backend model and validation first (independently testable), then store, widget extraction, view, and docs. Rollback is reverting the change's commits. Old builds never see the new `Decision` fields because they are in-process only.
