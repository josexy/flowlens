# Proposal

## Why

Form posts are among the most common requests users inspect, but the body viewer shows them only as raw bytes. URL-encoded bodies appear as one percent-encoded line in **Raw**. Multipart bodies are always classified as binary by the proxy service (`shouldShowBodyAsBinary`), so they get **Hex** only, and users have to read field names, file names, and uploaded files out of a hex dump.

## What Changes

- Add two body viewing modes to the shared body viewer, for request and response bodies in live capture, saved history, and the HTTP Request Editor response:
  - **Form** for `application/x-www-form-urlencoded` bodies that are available as text. It lists decoded fields as name/value rows, in order, keeping duplicates and empty values, with the same decoding as the **Query** tab.
  - **Multipart** for `multipart/form-data` bodies. It lists parts as name/value rows, in order.
- When either mode becomes available, it is selected by default, as Image and SSE are today. Raw (for text bodies) and Hex stay available, and Save still writes the original body bytes.
- Multipart values are shown by kind:
  - **Text** fields are shown and opened like any other field.
  - **Text files** show a file icon and their file name, with a pointer cursor. Clicking one opens a part detail dialog with the whole text (Wrap, Copy) and Hex.
  - **Image** parts (declared as an image type, or a generic type with an image file extension) show an icon, the file name, and the size, without the type. Clicking one opens the dialog with the image preview (zoom, pan, Ctrl+wheel, and its context menu) and Hex.
  - **Other binary** parts show the same kind of label. Clicking one opens the dialog with Hex.
  - The dialog saves the part's exact bytes under its file name.
- Bodies that cannot be fully parsed still show what they can: complete parts before an error or a missing closing boundary are listed, with a notice. A body without a usable boundary shows a message, and Hex and Save remain available.
- Large bodies are parsed off the main thread. Field counts and very long inline values are bounded, with a notice.
- The compact field table gains clickable value cells, used by the multipart file labels. Existing header, trailer, query, and cookie tables keep their behavior.

## Capabilities

### New Capabilities

- None.

### Modified Capabilities

- `traffic-inspection`:
  - Extend *Body viewing modes* with Form and Multipart, their default selection, and their fallbacks.
  - Extend *Compact field tables* to cover body fields and clickable value cells.
  - Add requirements for *Form body view*, *Multipart body view*, and *Multipart part detail*.
- `interaction-conventions`: Include the multipart part detail in *Message detail dialogs* and *Detail dialog actions* (size, header layout, Save only, busy Save and Export).

## Impact

- **Desktop logic:** `internal/desktop/logic/body.go` (new body tabs, tab selection, and image-part type inference). New `internal/desktop/logic/form_body.go`, a multipart scanner returning ordered part headers and value offsets into the body.
- **Inspector:** `internal/desktop/inspect/body.go` (tabs, labels, copy and save rules, reset and release). New `inspect/form.go` (Form and Multipart panes, background parsing) and `inspect/part.go` (part detail dialog). `inspect/image.go` is decoupled from `BodyViewer` so the dialog reuses the same preview.
- **Widgets:** `internal/desktop/widgets/field_grid.go` (clickable value cells and bounded cell labels).
- **Consumers:** The capture and history detail panels, and the HTTP Request Editor response viewer, get the new modes through the shared `BodyViewer` with no API change.
- **Copy and docs:** `locales/{en,zh-Hans}.json` and generated accessors, plus `docs/user-guide.md` (Body views).
- **Unchanged:**
  - Proxy capture, body classification flags, HBIN, history storage, and HAR import/export, including the HAR exporter's own form parsing.
  - Multipart bodies imported from HAR stay unavailable, as today.
- **Non-Goals:**
  - Showing every part header, and decoding `Content-Transfer-Encoding` or non-UTF-8 form charsets.
  - Other multipart subtypes (`mixed`, `related`, `byteranges`).
  - Editing forms or resending from these views.
  - Keyboard activation of field table cells, which are pointer-only today.
- **Completion Criteria:**
  - URL-encoded and multipart request and response bodies open in Form or Multipart in live capture, saved history, and the Request Editor response, with the field order, duplicates, and empty values preserved.
  - Image parts open the zoomable preview with its context menu, and binary parts open Hex. Text files open the dialog with their whole text, and text fields open the read-only cell editor. Saving a part writes its exact bytes.
  - Malformed, truncated, oversized, and empty bodies behave as specified. Replacing or closing the selection cancels parsing and releases parsed data and dialog payloads.
  - Both locales and the user guide are updated. The affected Go tests, `task vet:ui`, render checks in light and dark themes, and `openspec validate add-form-body-views --strict --no-interactive` pass.
