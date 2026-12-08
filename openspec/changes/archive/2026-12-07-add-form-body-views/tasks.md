# Tasks

## 1. Mode Selection and Form Decoding

- [x] 1.1 Add `BodyTabForm` and `BodyTabMultipart` to `logic.BodyTabs` (order Formatted, Form, Multipart, Image, Raw, SSE, Hex) and give newly available Form/Multipart priority in `logic.NextBodyTab`. Extend `internal/desktop/logic/body_test.go` for these cases:
  - Form offered for URL-encoded text with a charset parameter, and not offered when binary.
  - Multipart offered whether binary or not.
  - The display order.
  - Default selection when newly available.
  - A chosen Raw kept across two form bodies.
  - Image/SSE priority unchanged.

  Verify with `CGO_ENABLED=0 go test ./internal/desktop/logic`.
- [x] 1.2 Factor `DecodeQuery` into a shared `formFields` iterator and add `ParseFormBody(ctx, body, limit)` with `Omitted` and periodic cancellation checks. Add tests for every *Form body view* scenario (login form, duplicate fields, malformed escape and bare name, URL-encoded response text, separators only), plus 12,000 fields with a 10,000 limit and a canceled context. Confirm the existing Query tests are unchanged. Verify with `CGO_ENABLED=0 go test ./internal/desktop/logic`.
- [x] 1.3 Add `logic.PreviewPrefix(text, maxBytes)` (rune-safe, ellipsis included in the bound) and make `TrafficCellPreview` call it. Add tests for ASCII, CJK, and emoji boundaries, and confirm the existing `TrafficCellPreview` tests still pass. Verify with `CGO_ENABLED=0 go test ./internal/desktop/logic`.

## 2. Multipart Parsing and Part Rules

- [x] 2.1 Add `internal/desktop/logic/form_body.go` with `ParseMultipartForm(ctx, contentType, body, limit)` per design Decision 3. Tests in `form_body_test.go` must cover:
  - CRLF and LF line breaks, a quoted boundary, preamble and epilogue, and transport padding.
  - Missing boundary and body without a delimiter (unreadable).
  - Missing close delimiter (truncated, final partial part listed).
  - Header block without a blank line, and a header line without `:` (malformed, earlier parts kept).
  - A header block over 16 KiB.
  - Ordered duplicate part headers with their casing.
  - RFC 2231 `filename*`, the lenient `Content-Disposition` fallback, and unnamed parts.
  - Duplicate names, empty values, and the `Binary` flag.
  - The 10,000-part limit with `Omitted`, and a canceled context.
  - Values that share the body's memory (compare `unsafe.StringData` of the value and the body at `Start`).

  Verify with `CGO_ENABLED=0 go test ./internal/desktop/logic`.
- [x] 2.2 Add the part rules:
  - `MultipartPartKind` and `ImageTypeForFileName` (design Decision 4).
  - `MultipartPartFilename`, built on a sanitizing/extension helper factored out of `InferBodyFilename` without URL `?`/`#` cutting.

  Add tests for every *Multipart value kinds* and *Multipart part file names* scenario: `photo.JPG` with an octet-stream type, `archive.zip`, `notes.txt`, an empty file input, `C:\fakepath\me.png`, a binary part with no file name giving `multipart-part.bin`, a `#` in a file name, and an SVG upload. Confirm the existing `InferBodyFilename` tests are unchanged. Verify with `CGO_ENABLED=0 go test ./internal/desktop/logic`.

## 3. Field Table

- [x] 3.1 Add `FieldGridOptions.ValueOpen` with `FieldGridOpen{Icon, Label, Run}`, and bound each cell's shaped label to `logic.PreviewPrefix(text, 1024)` while the editor keeps the full text (design Decision 5).
  - Add `internal/desktop/widgets/field_grid_test.go` cases:
    - a click on an openable value runs `Run`, opens no editor, and shows the pointer cursor;
    - the name cell of that row still opens the editor;
    - rows without `ValueOpen` behave as before;
    - a label is bounded while the editor shows the full value.
  - Measure opening the read-only editor on a 64 KiB single-line value and record the result. If it is not responsive, lower the inline limit and update *Form view limits* in the spec before continuing.
    - Result (headless tester, Linux arm64, Pango): an unbroken 64 KiB token took 10.5 s to open (4 KiB 57 ms, 8 KiB 192 ms, 16 KiB 0.7 s, 32 KiB 2.7 s); text with spaces and CJK text stayed linear and fast. The inline limit is lowered to 8 KiB in the spec, design, and tasks, and `TestFieldGridEditorOpensLongSingleLine` measures that size.

  Verify with `CGO_ENABLED=0 go test ./internal/desktop/widgets ./internal/desktop/inspect` (header, query, and cookie tables) and `task vet:ui`.

## 4. Image Preview Reuse

- [x] 4.1 Refactor `inspect/image.go` to take an `imageSource` (identity, body, content type, svg, `*widgets.PointMenu`, `save`, `saving`) instead of `*BodyViewer`, and build it in `BodyViewer`. Disable the context-menu Save while `saving`, and include it in the menu's revisions.
  - Keep every existing image test passing.
  - Add a test that the Save item is disabled during a body save and enabled after it.

  Verify with `CGO_ENABLED=0 go test ./internal/desktop/inspect` and `task vet:ui`.

## 5. Form and Multipart Panes

- [x] 5.1 Add `inspect/form.go` (`formView`, design Decision 6) and wire it into `BodyViewer`:
  - tab labels;
  - Form Copy of the raw body, Save of the raw body for both modes, no Wrap;
  - lazy parsing with the shared 256 KiB async threshold and a sequence check;
  - cached rows, file labels, the "Unnamed" and placeholder text, and 8 KiB text shortening;
  - notices and empty states;
  - reset in `set` and cancellation in `release`.

  Extend the inspect tests for:
  - each *Body viewing modes* form scenario through `BodyViewer.Build`;
  - Multipart rows for text, image, binary, text-file (trailing file name), and empty-file parts;
  - every *Incomplete and unreadable multipart bodies* and *Form view limits* scenario;
  - a large body parsed in the background, and a superseded or replaced body whose late result is never applied;
  - Copy and Save writing the raw body;
  - the same views in the Request Editor response viewer (`internal/desktop/editor`).
  - Also extend `assertPanelPayloadsReleased` to require that parsed fields, rows, and part payloads are released.

  Verify with `CGO_ENABLED=0 go test ./internal/desktop/inspect ./internal/desktop/editor ./internal/desktop/store ./internal/desktop/capture` and `task vet:ui`.
- [x] 5.2 Add the copy keys listed in design Decision 9 to `locales/en.json` and `locales/zh-Hans.json` with matching keys and placeholders (accessor arguments in alphabetical placeholder order), then run `task i18n:generate`. Verify with `task i18n:check` and `CGO_ENABLED=0 go test ./locales/...`.

## 6. Part Detail Dialog and User Docs

- [x] 6.1 Add `inspect/part.go` (`partDetail`, design Decision 8). It holds:
  - a `widgets.DetailDialog` whose header shows the name, file name, type, size, and Image/Hex pill tabs for image parts;
  - Save only;
  - a shared `saving` flag for Save, the image menu Save, and Hex Export;
  - a new hex id on each opening;
  - release on close and on `formView` reset.

  Add tests for:
  - every *Multipart part detail* scenario (Ctrl+wheel zoom in the dialog, context-menu items, binary showing Hex only, corrupt image showing the message and Hex);
  - the *Detail dialog actions* multipart scenario (busy Save, menu Save, and Export);
  - the dialog sizes from *Message detail dialogs*;
  - the suggested file names and byte-identical saved data;
  - *Form view lifetime* (a selection change closes the dialog and releases the image, hex source, and value).

  Verify with `CGO_ENABLED=0 go test ./internal/desktop/inspect ./internal/desktop/widgets` and `task vet:ui`.
- [x] 6.2 Extend `TestRenderBodyModes` (or add a sibling `TestRender…`) to render, in light and dark themes and in both languages:
  - Form;
  - Multipart with each value kind and a notice;
  - the part dialog on Image and on Hex.

  Run `FLOWLENS_RENDER_DIR=<dir> CGO_ENABLED=0 go test ./internal/desktop/inspect -run TestRender -count=1` and inspect the images. Check `nui.Theme.Border` grid and dialog borders, muted icons and labels, the trailing file name, notice placement, and the dialog header layout. Record the directory and findings.
    - Result: `TestRenderFormBodyModes` wrote 16 renders to the session scratchpad (`renders/`, Linux arm64 headless tester). Grid and dialog borders follow the theme border in light and dark and match the header tables; image/file icons, the trailing `notes.txt`, and the size are muted; the truncation notice sits below the grid; the dialog header shows the name badge, file name, type badge, size, Image/Hex tabs, and Save, with the image unframed inside the bordered content area. The zh-Hans renders lay out without overflow, but this environment has no CJK font, so Chinese glyphs (including the panel's existing labels) render blank; Chinese copy needs a visual check on a desktop (task 7.2).
- [x] 6.3 Update the *Body views* section of `docs/user-guide.md`:
  - when Form and Multipart appear and that they are selected by default;
  - the value kinds, and which open the part detail;
  - the image and hex part views and saving parts;
  - incomplete-body notices and the 10,000-row and 8 KiB limits.

  Check the content against the specs, check the links, and review the diff.

## 7. Integration Verification

- [x] 7.1 Run the affected suites and record the results:
  - `CGO_ENABLED=0 go test ./internal/desktop/logic ./internal/desktop/widgets ./internal/desktop/inspect ./internal/desktop/editor ./internal/desktop/store ./internal/desktop/capture ./locales/...`
  - `task vet:ui`
  - `task i18n:check`
  - `task verify`
  - Result (Linux arm64, 2026-12-07): the listed `go test` packages pass; `task vet:ui` and `task i18n:check` (1271 messages in en, zh-Hans) pass; `task verify` exits 0 (gofmt clean, golangci-lint 0 issues, UI vet, catalog check, and `go test ./...` with no failures).
- [ ] 7.2 Runtime acceptance in the app. This needs a display; otherwise leave the task open and give the reason. Through the proxy, with a local fixture server and client, capture:
  - a URL-encoded login POST;
  - a URL-encoded token response;
  - a multipart upload with a text field, a PNG, an octet-stream `photo.JPG`, a zip, a `.txt` file, and an empty file input;
  - a multipart body cut before its closing boundary;
  - a ~300 MB multipart upload.

  Confirm, in live capture, after saving to history, and for the same responses in the HTTP Request Editor:
  - the default tabs;
  - the row values and cursors;
  - image zoom, panning, and the context menu in the dialog;
  - Hex and Save for binary parts, with saved files byte-identical to the uploaded files;
  - the `.txt` file opening in the part detail with its whole text, Wrap, and Copy;
  - the notices;
  - responsiveness during the large parse;
  - closing on selection change.

  Check light and dark themes and both languages. Record the platform and evidence.
  - Open: this session ran on Linux arm64 without a display (`DISPLAY` and `WAYLAND_DISPLAY` unset, no X11 sockets) or CJK fonts, so the app could not be run. The headless render checks (task 6.2) and the inspect/editor tests cover these flows in the tester; acceptance through the proxy on a desktop remains to be done.
- [ ] 7.3 Run `openspec validate add-form-body-views --strict --no-interactive`, then compare the implementation, specs, design, user guide, and acceptance evidence. Note remaining risks, such as the inline-limit measurement result and platform coverage.
  - Partial result: `openspec validate add-form-body-views --strict --no-interactive` passes. Implementation, specs, design, and user guide agree, after the inline limit moved from 64 KiB to 8 KiB (task 3.1) and the design was updated to the implemented signatures (`MultipartPartKind(part)`, `MultipartPartFilename(part)`, parsers returning `ctx` errors, the image source's `framed` flag). Left open until task 7.2 supplies acceptance evidence.
  - Remaining risks: the 8 KiB limit was measured only with Pango on Linux arm64 (other platforms' text engines may differ); header, trailer, and cookie cells still open their editor on unbounded values, which is slow for long unbroken tokens (existing behavior, out of scope); background parsing was tested with bodies of about 0.5 MiB, not 300 MB; Chinese copy was not checked visually; *Compact field tables* says rows are 40 px tall while `FieldGridRowHeight` is 32 (an existing discrepancy this change does not touch).

## 8. File Labels and Text File Details

Follow-up to review on PR #49: the grid shows file parts by their file only, and text files open the part detail. These tasks supersede the trailing file name of 5.1 and the type in file labels.

- [x] 8.1 Add `MultipartTextFile` to `logic.MultipartPartKind` (a text part with a nonempty file name). Extend `form_body_test.go` for every *Multipart value kinds* scenario, including `notes.txt` as a text file part, an empty named file, and an empty file input staying a text part. Verify with `CGO_ENABLED=0 go test ./internal/desktop/logic`.
- [x] 8.2 Update the Multipart rows and the part detail (design Decisions 5, 6, and 8):
  - image and binary labels `<file name> · <size>` without the type; text file labels the file name alone, with a `FileText` icon and `ValueOpen`; no `ValueTrailing`;
  - a Text view for text file parts (read-only code view, language from the part's type), Text/Hex tabs with Text selected, Wrap and Copy actions, and Save unavailable for an empty part;
  - the code view's text released on close and on `formView` reset;
  - the Text tab and Copy tooltip copy in `locales/{en,zh-Hans}.json`, then `task i18n:generate`.

  Extend the inspect and editor tests for every changed *Multipart value display*, *Multipart part detail*, *Multipart part views*, and *Multipart text file actions* scenario: labels without types, a text file opening the detail with its whole 20 KiB text and no shortening notice, Copy of the whole file, Wrap, Save suggesting `notes.txt` with byte-identical data, a text field still opening the cell editor, and release of the text view. Verify with `CGO_ENABLED=0 go test ./internal/desktop/inspect ./internal/desktop/editor ./internal/desktop/store ./internal/desktop/capture ./locales/...`, `task vet:ui`, and `task i18n:check`.
- [x] 8.3 Update `TestRenderFormBodyModes` to render the new labels and the part detail on a text file, in light and dark themes and both languages, and inspect the images. Update the *Forms* bullets of `docs/user-guide.md` (multipart values and part details), then check the content against the specs and review the diff.
  - Result: `TestRenderFormBodyModes` wrote 20 renders (Linux arm64 headless tester). The grid shows `notes.txt` with a muted `FileText` icon and no text, and image and binary values as `me.png · 81 B` and `No file name · 3 B`, without types, in light and dark. The text file's dialog shows the name badge, `notes.txt`, the `text/plain` badge, the size, Text/Hex tabs, and Wrap, Copy, and Save, with the text unframed in the content area. Chinese glyphs render blank here, as in 6.2.
- [x] 8.5 Follow-up review: show image and binary file parts by their file name alone, as text files are, with the size only in the part detail's header. Update the row labels, the inspect tests (labels without size, size in the detail), the spec, design, and proposal, and the user guide, then rerun the renders, `task verify`, and strict validation.
  - Result (Linux arm64, Go 1.27.4): the 20 renders show `me.png`, `photo.JPG`, `archive.zip`, `notes.txt`, and `No file name` with their icons only, in light and dark; `task verify` exits 0 (golangci-lint 0 issues, no test failures), and the change passes strict validation.
- [x] 8.4 Run `task verify` and `openspec validate add-form-body-views --strict --no-interactive`, and record the results.
  - Result (Linux arm64, Go 1.27.4): `task verify` exits 0 (gofmt clean, golangci-lint 0 issues, UI vet, 1273 messages in en, zh-Hans, and `go test ./...` with no failures), and the change passes strict validation.

## Workflow follow-up

- Archive the change after acceptance, synchronizing the `traffic-inspection` and `interaction-conventions` deltas, then run `openspec validate --specs --strict --no-interactive`.
