# Spec Delta

## MODIFIED Requirements

### Requirement: Body viewing modes
The body viewer SHALL classify bodies as JSON, XML, HTML, JavaScript, CSS, text, image, SVG, or binary and offer the applicable Formatted, Form, Multipart, Image, Raw, SSE, and Hex views. Form SHALL be offered for URL-encoded form bodies available as text, and Multipart for multipart form-data bodies. Raw and Formatted SHALL be offered only for bodies available as text. An unavailable active mode SHALL fall back to an applicable mode, preferring Image for image bodies and Hex for ordinary binary bodies.

#### Scenario: JSON body
- **WHEN** a JSON response is viewed
- **THEN** the Formatted view shows indented JSON with syntax highlighting

#### Scenario: Image body
- **WHEN** an image response in PNG, JPEG, GIF, WebP, or BMP format, or an SVG, is viewed
- **THEN** the Image view shows the picture
- **AND** binary image bodies offer Image and Hex without Raw or Formatted, while textual SVG retains Raw and applicable Formatted access

#### Scenario: Undecodable image
- **WHEN** an image body cannot be decoded
- **THEN** a message is shown and Hex remains available; Raw remains available only when the body is available as text

#### Scenario: HTML body
- **WHEN** an HTML response is viewed
- **THEN** its source is shown with syntax highlighting and is not executed or rendered as a page

#### Scenario: Ordinary binary body
- **WHEN** a binary body without an image, form, or SSE view is opened
- **THEN** only Hex is offered and selected, with saving still available for nonempty content

#### Scenario: URL-encoded form body
- **WHEN** a request or response body of type `application/x-www-form-urlencoded; charset=utf-8` that is available as text is viewed
- **THEN** Form, Raw, and Hex are offered in that order and Form is selected

#### Scenario: URL-encoded body not available as text
- **WHEN** a body declares `application/x-www-form-urlencoded` but is not available as text, such as one with an unsupported content encoding
- **THEN** Form is not offered and only Hex is offered

#### Scenario: Multipart form body
- **WHEN** a request or response body of type `multipart/form-data` is viewed
- **THEN** Multipart and Hex are offered, with Raw also offered when the body is available as text, and Multipart is selected

#### Scenario: Keeping a chosen view across form entries
- **WHEN** the user selects Raw for a URL-encoded body and then selects another entry with a URL-encoded body
- **THEN** Raw stays selected

#### Scenario: Switching from text to binary
- **WHEN** Raw or Formatted is selected and the viewer receives a binary body
- **THEN** the unavailable text modes disappear and the viewer selects an applicable mode without rendering a binary placeholder in a text editor

#### Scenario: Returning to text
- **WHEN** a binary body is replaced by text, including a live SSE snapshot becoming text
- **THEN** Raw becomes available again, applicable Formatted access returns, and a still-applicable selected mode is retained unless a newly available Form, Multipart, Image, or SSE view takes priority

#### Scenario: Text availability differs from the declared type
- **WHEN** a body is marked unavailable as text despite declaring a text or structured-text content type
- **THEN** Raw and Formatted are hidden; a body available as text retains Raw even if its declared type normally describes binary content

### Requirement: Compact field tables
Header, trailer, query, cookie, form field, and multipart part tables in the detail panel SHALL use one-line rows 40 px tall in a bordered grid, with row hover and a name column the user can resize. A long value SHALL be cut to one line. Clicking a cell SHALL open a read-only editor over it that grows to show the whole value, can be selected and copied, and closes when focus leaves. A multipart file value that opens a part detail SHALL do so instead.

#### Scenario: Reading a long header value
- **WHEN** the user clicks the value of a long `user-agent` header
- **THEN** a read-only editor opens over the cell showing the full value, and the row heights of the table do not change

#### Scenario: Resizing the name column
- **WHEN** the user drags the boundary between the name and value columns
- **THEN** the name column width changes within limits for that table, and every row follows

#### Scenario: Clicking a multipart image value
- **WHEN** the user clicks the value of an image part in the Multipart view
- **THEN** the part detail opens and no read-only editor opens over the cell

#### Scenario: Clicking the name of a multipart file part
- **WHEN** the user clicks the name of an image, binary, or text file part
- **THEN** a read-only editor opens over the name cell, as for any other field

## ADDED Requirements

### Requirement: Form body view
The Form view SHALL list a URL-encoded body's fields as name/value rows in body order, keeping duplicates, casing, and empty values. Fields SHALL be split on `&`, skipping empty items, and decoded as the Query tab decodes query parameters: `+` as a space, valid percent escapes decoded, malformed escapes kept as written, and invalid UTF-8 shown as replacement characters. An item without `=` SHALL have an empty value.

#### Scenario: Login form
- **WHEN** the request body is `user=alice&password=p%40ss+word&remember=`
- **THEN** the Form view lists `user` = `alice`, `password` = `p@ss word`, and `remember` with an empty value, in that order

#### Scenario: Duplicate fields
- **WHEN** the body is `tag=a&Tag=b&tag=c`
- **THEN** three rows are listed in that order with their original casing

#### Scenario: Malformed escape and bare name
- **WHEN** the body is `discount=100%&flag`
- **THEN** `discount` has the value `100%` and `flag` has an empty value

#### Scenario: URL-encoded response
- **WHEN** a token endpoint responds with an `application/x-www-form-urlencoded` body `access_token=abc&token_type=bearer`
- **THEN** the response Body tab opens in Form and lists both fields

#### Scenario: No fields
- **WHEN** a nonempty URL-encoded body contains only separators, such as `&&`
- **THEN** the Form view shows that there are no form fields, and Raw and Hex remain available

### Requirement: Multipart body view
The Multipart view SHALL list a multipart form-data body's parts as rows in body order, using the boundary from the body's content type. Each row's name SHALL be the part's form field name from its `Content-Disposition`, or "Unnamed" when it has none. Duplicate names and empty values SHALL be kept. Text before the first boundary and after the closing boundary SHALL be ignored, and both CRLF and LF line breaks SHALL be accepted.

#### Scenario: Text fields and a file
- **WHEN** a request body holds a `title` part with `Hello`, then an `avatar` part with file name `me.png`, type `image/png`, and 24,576 bytes
- **THEN** the Multipart view lists `title` = `Hello`, then `avatar` with a file value showing `me.png` and its size, without `image/png`

#### Scenario: Quoted boundary
- **WHEN** the content type is `multipart/form-data; boundary="a b"` and the body uses `--a b` delimiters
- **THEN** its parts are listed

#### Scenario: Part without a name
- **WHEN** a part's `Content-Disposition` has no `name` parameter
- **THEN** its row name shows "Unnamed"

### Requirement: Multipart value kinds
A part SHALL be an image part when it is nonempty and its declared type is an image type, or its type is missing or `application/octet-stream` and its file name has a known image extension. A nonempty part that is not an image part and whose bytes are not valid UTF-8 SHALL be a binary part. Every other part with a file name SHALL be a text file part, and every other part without one a text part, including empty parts.

#### Scenario: Image declared by file name
- **WHEN** a part has type `application/octet-stream` and file name `photo.JPG`
- **THEN** it is an image part

#### Scenario: Binary upload
- **WHEN** a part has file name `archive.zip`, type `application/zip`, and bytes that are not valid UTF-8
- **THEN** it is a binary part

#### Scenario: Text file upload
- **WHEN** a part has file name `notes.txt`, type `text/plain`, and valid UTF-8 bytes
- **THEN** it is a text file part

#### Scenario: Empty file input
- **WHEN** a browser sends a part with an empty file name, type `application/octet-stream`, and no bytes
- **THEN** it is a text part with an empty value

### Requirement: Multipart value display
Image, binary, and text file part values SHALL show an image or file icon and the file name, or a placeholder when it has none; image and binary values SHALL also show the size. These values SHALL NOT show the part's type, and SHALL show a pointer cursor. Clicking one SHALL open its part detail. Text part values SHALL show their text like any other field and open the read-only cell editor.

#### Scenario: Hovering an image value
- **WHEN** the pointer rests on an image part's value
- **THEN** the pointer cursor is shown

#### Scenario: Text file value
- **WHEN** the user clicks the value of the text file part `notes.txt`
- **THEN** the value shows only a file icon and `notes.txt`, the part detail opens with the file's text, and no read-only editor opens

#### Scenario: Binary part without a file name
- **WHEN** a part named `blob` has no file name and its bytes are not valid UTF-8
- **THEN** its value shows a file icon, a placeholder for the file name, and its size, without its type, and clicking it opens the part detail

#### Scenario: Text field value
- **WHEN** the user clicks the value of the text part `title`
- **THEN** a read-only editor opens over the cell with `Hello`, and no part detail opens

### Requirement: Incomplete and unreadable multipart bodies
When a multipart body cannot be read completely, the Multipart view SHALL list the parts read before the problem and state why the list is incomplete. When no part can be read, it SHALL state that the body could not be read. In both cases Hex and Save SHALL remain available, and Raw where the body is available as text.

#### Scenario: Missing closing boundary
- **WHEN** a captured multipart body ends before its closing boundary
- **THEN** the complete parts and the final partial part are listed, and a notice states that the body ends before the closing boundary and the last part is incomplete

#### Scenario: Malformed part
- **WHEN** the third part of a body has no blank line ending its headers
- **THEN** the first two parts are listed and a notice states that reading stopped at a malformed part

#### Scenario: Missing boundary parameter
- **WHEN** the content type is `multipart/form-data` without a boundary
- **THEN** the Multipart view states that the body could not be read, and Hex and Save remain available

### Requirement: Form view limits
Parsing a large form body SHALL NOT block the interface. While parsing, the view SHALL show the loading indicator. A Form or Multipart view SHALL list at most 10,000 rows and note when more were omitted. Text values longer than 8 KiB SHALL be shown and opened shortened with an ellipsis, with a notice that long values are shortened. Save SHALL still write the complete body.

#### Scenario: Large upload
- **WHEN** a 300 MB multipart request with one file part is opened in Multipart
- **THEN** the interface stays responsive while it is parsed, and then the part is listed with its size

#### Scenario: Many fields
- **WHEN** a URL-encoded body has 12,000 fields
- **THEN** the first 10,000 are listed and a notice states that the rest are not shown

#### Scenario: Long text value
- **WHEN** a form field's value is 1 MB of text
- **THEN** its cell and read-only editor show a shortened value ending in an ellipsis, and a notice states that long values are shortened

### Requirement: Form view actions
Form SHALL offer Copy, which copies the raw body text, and Save. Multipart SHALL offer Save. Save from either view SHALL write the original body bytes.

#### Scenario: Copying a form body
- **WHEN** the user chooses Copy in the Form view of `a=1&b=%20`
- **THEN** the clipboard holds `a=1&b=%20`

#### Scenario: Saving a multipart body
- **WHEN** the user chooses Save in the Multipart view
- **THEN** the saved file is byte-identical to the captured body

### Requirement: Form view lifetime
Parsed fields and parts SHALL belong to the body they were parsed from. Replacing the body, changing the selection, or closing the details SHALL cancel parsing in progress, discard its result, close an open part detail, and release the parsed data and part payloads.

#### Scenario: Selecting another entry while parsing
- **WHEN** the user selects another entry while a large multipart body is being parsed
- **THEN** the earlier parse result is never shown for the new entry

#### Scenario: Selection changes with a part detail open
- **WHEN** a part detail is open and the selected entry changes
- **THEN** the part detail closes and its image, text, or bytes are released

### Requirement: Multipart part detail
The part detail SHALL show the part's field name, file name, declared type, and size in its header. An image part SHALL offer Image and Hex views with Image selected, a text file part Text and Hex views with Text selected, and a binary part Hex.

#### Scenario: Binary part
- **WHEN** the user opens a binary part
- **THEN** the dialog shows its bytes in a hex view with selection, copy, and export

#### Scenario: Text file part
- **WHEN** the user opens the text file part `notes.txt`
- **THEN** the Text view is selected, and the Hex view shows the file's bytes

### Requirement: Multipart part views
A part detail's Image view SHALL behave as the body Image view, including fitting, Ctrl+wheel zoom, panning, its info bar, and its context menu, and an undecodable image SHALL show a message, with Hex available. Its Text view SHALL show the whole file as read-only text, without the inline length limit.

#### Scenario: Zooming an uploaded image
- **WHEN** the user opens a PNG part, holds Ctrl, and scrolls up over the image
- **THEN** the image zooms in one step, and right-clicking it offers zoom in, zoom out, reset, and save

#### Scenario: Corrupt image upload
- **WHEN** the user opens an image part whose bytes cannot be decoded
- **THEN** the Image view states that the image could not be decoded, and the Hex view shows its bytes

#### Scenario: Reading an uploaded text file
- **WHEN** the user opens a text file part that holds 20 KiB of text
- **THEN** the Text view shows the whole file, unshortened

### Requirement: Multipart part file names
Saving a part SHALL write exactly the part's bytes and suggest the base name of its file name, made safe for the file system. A part without a usable file name SHALL suggest `multipart-part` with an extension inferred from its type, or `.bin`. Exporting a hex selection from the part detail SHALL suggest `multipart-selection.bin`.

#### Scenario: Saving an uploaded image
- **WHEN** the user saves the part with file name `C:\fakepath\me.png` and type `image/png`
- **THEN** the save dialog suggests `me.png` and the file holds exactly the part's bytes

#### Scenario: Saving a part without a file name
- **WHEN** the user saves a binary part of type `application/octet-stream` without a file name
- **THEN** the save dialog suggests `multipart-part.bin`
