# Design

## Context

See `proposal.md` for motivation and `specs/` for the observable rules.

- **One body viewer, three hosts.** `inspect.BodyViewer` renders request and response bodies in the live capture panel, the saved-history panel (both `inspect.Panel`), and the HTTP Request Editor response (`editor/response.go`). It receives a `BodyContent{Identity, Body, Binary, ContentType, SourcePath}` each frame.
  - `logic.BodyTabs` chooses its modes, and `logic.NextBodyTab` picks the active one: a newly available Image or SSE mode takes priority, otherwise a still-applicable choice is kept.
  - `set()` resets per-body state when the body is replaced, and `release()` cancels its background jobs.
  - `Panel.Release` rebuilds the viewers when the selection closes or changes. `inspect/release_test.go` asserts that no payload survives.
- **Binary flags come from the proxy service.** `shouldShowBodyAsBinary` marks every nonempty `multipart/form-data` body binary, and any body with an unsupported content encoding or invalid UTF-8. URL-encoded bodies are text unless one of those applies. The Request Editor computes its own flag for responses.
- **Existing pieces to reuse:**
  - `logic.DecodeQuery` (the Query tab's decoder).
  - `widgets.FieldGrid` (virtualized compact table with a read-only cell editor; `ValueTrailing` adds a control after a value).
  - `inspect.imagePreview` (background decode, fit/zoom/pan, info bar, `PointMenu`).
  - `inspect.HexView` (bounded hex with selection and export; `Exporting` shares a busy flag).
  - `widgets.DetailDialog` (the WebSocket/SSE detail frame).
  - `saveToFile`, and `logic.InferBodyFilename`, `logic.FormatFileSize`, and `logic.TrafficCellPreview`.
- **The image preview is tied to its viewer.** `imagePreview.ensure/build/menuItems/info` take `*BodyViewer` and read `b.content`, `b.category`, `b.imageMenu`, and `b.saveCurrent`.
- **The HAR parser is not reusable.** `proxy_service/har_post_data.go` has a multipart parser, but it is strict (it rejects anything HAR cannot represent losslessly, returns nothing for a truncated body, and caps at 4 MiB and 1,000 parameters), it copies part values, and it is private to the HAR writer. HAR output must not change.
- **Threading.** Views rebuild every frame on the main thread. `runtime.Run(jobs, key, work, done)` runs `work` on a goroutine and `done` on the main thread. A later `Run` with the same key cancels the earlier job, and `Cancel` discards a result.

## Goals / Non-Goals

**Goals:**
- One implementation of each piece: the same image preview and hex view in the body and the part dialog, and the same form decoding in Query and Form.
- No large copies on the main thread. Part values are substrings of the body string, never copied byte slices.
- No change to the proxy service, persistence, HAR, or existing tables' behavior, other than bounding the labels they shape (Decision 5).

**Non-Goals:**
- Sharing the parser with the HAR writer (Decision 3).
- Streaming or incremental parsing. Non-SSE bodies arrive as whole snapshots, so a body that changes is parsed again.

## Decisions

### 1. Mode selection in `logic`

- Add `BodyTabForm = "form"` and `BodyTabMultipart = "multipart"`.
- `BodyTabs` offers Form when the media type is `application/x-www-form-urlencoded` and the body is not binary. It offers Multipart when the media type is `multipart/form-data`, whatever the binary flag, because the proxy service always sets that flag for multipart. The display order is Formatted, Form, Multipart, Image, Raw, SSE, Hex; form bodies are never formattable or images, so in practice the order is Form, Raw, Hex and Multipart, (Raw), Hex.
- `NextBodyTab` gives a newly available Form or Multipart the same priority as Image and SSE. A view the user chose for the previous form body stays, because the mode is in both the old and the new tab lists.
- `ClassifyBody` is unchanged: a URL-encoded body stays `BodyText` and a captured multipart body `BodyBinary`. Copy, Save, and file-name inference keep working without new categories.
- Matching uses the existing `mediaType` helper (lowercased, parameters removed). Tab choices are not persisted, so there is nothing to migrate.

### 2. URL-encoded parsing reuses the Query decoder

- Factor `DecodeQuery` into an iterator, `formFields(text) iter.Seq[QueryParameterField]`, which splits on `&`, skips empty items, and decodes with `decodeFormComponent`. `DecodeQuery` collects all fields, so the Query tab is unchanged.
- `ParseFormBody(ctx, body, limit) (FormBody, error)` takes at most `limit` fields, reports `Omitted` when more exist, and checks `ctx` every 1,024 fields, returning its error once it is done.
- **Alternative:** `url.ParseQuery`. Rejected: it returns a map, which loses field order and the interleaving of duplicates, and it reports an error for malformed escapes and `;`, which would hide fields the Query tab shows.

### 3. A display parser for multipart in `logic/form_body.go`

`ParseMultipartForm(ctx, contentType, body, limit) (MultipartForm, error)` returns `Parts []MultipartPart`, `Problem` (none, unreadable, truncated, or malformed), and `Omitted`; the error is only `ctx`'s, once it is done.

- **Boundary:** taken with `mime.ParseMediaType`, which unquotes it. A missing or empty boundary, or a body with no delimiter, makes the result `unreadable`.
- **Scanning:** delimiters are found with `strings.Index` for `--boundary` at the body start or after LF.
  - Text before the first delimiter, and after the close delimiter (`--boundary--`), is ignored.
  - Transport padding (spaces and tabs) after a delimiter is skipped, then CRLF or LF.
  - Headers end at the first blank line (CRLF CRLF or LF LF), within 16 KiB. A header block without a blank line, or a line without `:`, makes the result `malformed`, keeping the parts already read.
  - A part's value ends before the CRLF or LF that precedes the next delimiter. Without a next delimiter, the value runs to the end of the body and the result is `truncated`.
- **Part data:** `MultipartPart` holds:
  - its headers as ordered `[]HeaderField` (casing, duplicates, and order kept, following the header rule for HTTP headers);
  - `Name`/`HasName` and `FileName`/`HasFileName`, from `Content-Disposition` via `mime.ParseMediaType`, which also decodes RFC 2231 `filename*`;
  - `ContentType`;
  - `Start`/`End` byte offsets, so `Value(body)` is `body[Start:End]` without copying;
  - `Binary`, which is `!utf8.ValidString(value)`.

  If `Content-Disposition` does not parse, a lenient fallback reads quoted `name` and `filename`. If that also fails, the part is unnamed, not an error.
- **No decoding:** `Content-Transfer-Encoding` and charsets are not decoded, per the proposal's Non-Goals.
- **Cancellation:** `ctx` is checked between parts. One `strings.Index` over hundreds of MB returns in well under a second, which bounds how long a canceled job keeps running.
- **Alternatives:**
  - `mime/multipart.Reader`. Rejected: values are read through copies, offsets are not exposed, an LF-only body or a missing final boundary is an error with no partial result, and part headers become a map.
  - Moving the HAR parser to a shared package. Rejected: its "all or nothing" contract is what keeps HAR lossless, and changing it risks HAR's byte-identical output. Both are small, and their contracts differ.

### 4. Part kinds and image type inference

- `MultipartPartKind(part)` returns `Text`, `TextFile`, `Image`, or `Binary`, following the spec's *Multipart value kinds*: `TextFile` is a text part with a nonempty file name, so an empty file input (no file name) stays `Text`. It needs no body: `part.Binary` was computed while parsing.
- Image detection uses `ClassifyBody(MultipartPartType(part), part.Binary)` ∈ {`BodyImage`, `BodySVG`}. `MultipartPartType` is the declared type, except that when it is empty or `application/octet-stream`, `ImageTypeForFileName` maps the file name's extension (`.png .jpg .jpeg .gif .webp .avif .bmp .ico .svg`, case-insensitive) to its type. The inferred type is what the preview and save use, so an SVG upload takes the SVG decode path.
- Zero-byte parts are never image or binary parts. A zero-byte part with a file name is a `TextFile`, whose dialog shows an empty text with Save unavailable.
- **Alternative:** sniffing magic bytes. Rejected for now: declared types and extensions cover browser and common client uploads, and the rule stays predictable. An unrecognized image still opens as binary in Hex.

### 5. `FieldGrid`: clickable value cells and bounded labels

- `FieldGridOptions.ValueOpen func(row int) *FieldGridOpen`, with `FieldGridOpen{Icon *ui.SVG, Label string, Run func()}`. For a row where it returns a value:
  - the value cell uses `ui.CursorPointer`;
  - it shows `Icon` in `theme.Muted` before the label;
  - it exposes `Label` to assistive technology;
  - a click calls `Run`, and that cell never opens the read-only editor.

  The name cell is unchanged. Existing callers pass nothing, so the header, trailer, query, and cookie tables are unchanged.
- Text file parts open the part detail through `ValueOpen` with a muted `FileText` icon, like image (`Image`) and binary (`File`) parts. The Multipart grid uses no `ValueTrailing`.
- **Bounded labels:** each cell's one-line label is shaped from at most a 1 KiB prefix (`logic.PreviewPrefix(text, 1024)`, which `TrafficCellPreview` reuses with 256). The read-only editor still gets the row's whole text.
  - 1 KiB covers more than any pane is wide, about 340 CJK characters, so header tables look the same.
  - It stops a multi-MB form value from being shaped every frame.

### 6. `inspect/form.go`: the Form and Multipart panes

`formView`, owned by `BodyViewer`, holds:
- the body key (identity, body, content type, mode) and a sequence number;
- `parsing`, the result, and a cached `[]widgets.KeyValue` built once per result;
- a row → part index;
- the part dialog (Decision 8).

**Flow:**
- **Lazy parsing:** `ensure(content, mode)` runs only while Form or Multipart is active, like `prepareText`.
- **Below 256 KiB** (`asyncParseThreshold`, moved from the SSE view to `inspect/body.go` and shared), it parses on the main thread.
- **At 256 KiB or more:**
  - it starts `runtime.Run(jobs, "inspect:form:%p", work, done)`;
  - `work` captures only the immutable body string, content type, and limit;
  - `done` applies the result on the main thread only if the sequence still matches;
  - the pane shows `widgets.Spinner`, as image decoding does.
- **Replacing the body:** `BodyViewer.set` resets `formView` when the body is replaced: it bumps the sequence, cancels the job, drops the result and rows, and closes and releases the dialog. `BodyViewer.release()` also cancels `inspect:form:%p` and the dialog's image job.
- **Changes for the same identity:** a body that changes within the same identity (a snapshot reload) is parsed again. The superseding `Run` cancels the previous job.

**Rows:**
- Text values longer than 8 KiB become an 8 KiB rune-safe prefix plus `…`, and the pane adds a `PaneWarning`. The limit was 64 KiB until task 3.1 measured the cell editor (see Risks).
- Image and binary values become the label `<file name> · <size>`, with a placeholder for a missing file name; text file values are the file name alone. The type is shown only in the part detail's header.
- Unnamed parts show the localized "Unnamed".
- A `Problem` or `Omitted` result adds its notice with `widgets.PaneWarning`. `unreadable` and zero rows show `emptyState`.
- `limit` is 10,000 rows. The list is virtualized, so the cost of rows on screen does not grow with the body.

**Toolbar:**
- Form keeps Copy (the raw body, which is text) and Save.
- Multipart keeps Save only.
- Wrap is not offered; `wrapTarget` returns nil for both modes.
- Save writes the raw body, the default branch of `saveTarget`.

### 7. Decouple `imagePreview` from `BodyViewer`

- `ensure`, `build`, `menuItems`, and `info` take an `imageSource`: identity, body, content type, svg, `*widgets.PointMenu`, `save func()`, `saving bool`, and `framed bool`. The body pane frames the picture with a border; the dialog does not, because its content area has one.
- `BodyViewer` builds its source from its content and category, `&b.imageMenu`, `b.saveCurrent`, and `b.exporting`. The dialog builds its own from the part.
- The job key stays per preview instance (`inspect:image:%p`), so the body preview and a dialog preview never cancel each other.
- **Menu Save while saving:** `saving` now disables the context-menu Save while a save is running, and is part of the menu's revisions. Previously the item stayed enabled and did nothing, so this also aligns the body Image view with the spec's busy-Save rule.
- **Alternative:** a second `BodyViewer` inside the dialog. Rejected: it brings its own toolbar into the content area, which conflicts with the dialog's header-row convention, and it would offer Raw/Fmt for SVG and text, which the dialog must not.

### 8. `inspect/part.go`: the part detail dialog

`partDetail` holds:
- `open`, and a copy of the part's metadata plus its value substring;
- the active tab (`text`, `image`, or `hex`);
- for text file parts, a read-only `widgets.CodeView` whose language follows the part's type (`EditorLanguage(ClassifyBody(type))`), and a `widgets.DetailWrap`;
- its own `imagePreview` and `PointMenu`;
- a `HexView` with `SelectionFilename = "multipart-selection.bin"` and `Exporting = &saving`;
- `saving`.

**Dialog layout:** `widgets.DetailDialog` with:
- **Title:** "Multipart part".
- **Header:** a neutral badge with the field name, the file name in text, a type badge, the size in muted text, and, for image and text file parts, `PillTabs` Image/Hex or Text/Hex (as the SSE dialog's header tabs).
- **Actions:** for text file parts, Wrap (off on each opening) and Copy of the whole text; then Save, disabled while `saving` and for an empty part.
- **Content:** the image preview, the code view (`BuildUnframed`, wrapping with Wrap), or `hex.Build(id, value, part.Binary)`. Each opening gets a new id, so the selection resets. The code view's text is set when a text file opens, as Raw sets a body's text.

**Saving and closing:**
- Save calls `saveToFile` with the part bytes and `logic.MultipartPartFilename(part)`. That helper takes the base name after the last `/` or `\`, then applies the sanitizing and extension half of `InferBodyFilename` (`safeBodyFilename`), factored out so URL `?`/`#` cutting is not applied to file names, with the fallback `multipart-part` and `.bin` when the type names no extension.
- When the dialog closes, or `formView` resets, `partDetail` cancels its image job and drops the value, the decoded image, the code view's text, and the hex source.

### 9. Copy, themes, and focus

- **New locale keys** in `locales/{en,zh-Hans}.json`, all with matching placeholders:
  - the tab labels "Form" and "Multipart", kept in English in both locales like "Fmt" and "Hex";
  - the dialog title, Save tooltip, Text tab label, and Copy tooltip;
  - "Unnamed", and the no-type and no-file-name placeholders;
  - the no-fields and unreadable states;
  - the truncated, malformed, rows-omitted (count placeholder), and long-values notices;
  - the accessible label for opening a part (name placeholder).

  The Image and Hex labels are reused.
- **Theme:** all colors come from the `nui` theme (`Text`, `Muted`, `Border`, `Elevated`), and borders use `nui.Theme.Border`, so light and dark need no special cases. Render checks cover both.
- **Focus:** the dialog is a `nui` modal and takes and returns focus as the SSE and WebSocket dialogs do. Field table cells stay pointer-only (proposal Non-Goals). No shortcuts are added.

## Risks / Trade-offs

- [A long value in the read-only cell editor is slow to lay out] → Task 3.1 measured opening the editor on one-line values (headless tester, Linux arm64, Pango). Text with spaces and CJK text scale linearly (32 KiB: under 0.1 s), but an unbroken token scales quadratically in Pango's line breaking: 4 KiB 57 ms, 8 KiB 192 ms, 16 KiB 0.7 s, 32 KiB 2.7 s, 64 KiB 10.5 s. The inline limit is therefore 8 KiB, and the spec's *Form view limits* says so. Header and cookie tables have no such limit; that existing cost is out of scope.
- [Very large bodies are held twice for a moment] → The body string is shared, and part values are substrings, not copies. Only `[]KeyValue` labels (bounded) and the shortened text prefixes allocate.
- [Huge single parts make cancellation slower] → One `strings.Index` call is the longest uninterruptible step. A superseded result is discarded by `Run` and the sequence check, so it can never be shown.
- [The lenient parser shows content a strict parser would reject] → Problems are reported with notices, the parse never fails silently, and Hex and Save always keep the original bytes.
- [Image types are inferred from file extensions] → A mislabeled file fails to decode and shows the existing "could not be decoded" message with Hex, as a mislabeled response body does.
- [The body Image view's context-menu Save now disables while a save runs] → This is intended. It previously did nothing while busy, and the spec now states the rule.
- [A large text file is laid out on the main thread when its detail opens] → As Raw does for a large body; the code view drops highlighting past its size thresholds, and the grid never shows the file's text inline.
- [Two multipart parsers exist] → They have different contracts (lossless export vs. tolerant display). Each is documented at its definition.
