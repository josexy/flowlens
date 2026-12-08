package logic

import (
	"context"
	"mime"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MultipartProblem tells why a multipart body could not be read completely.
type MultipartProblem string

// Multipart problems.
const (
	MultipartComplete MultipartProblem = ""
	// MultipartUnreadable: no usable boundary, or no delimiter in the body.
	MultipartUnreadable MultipartProblem = "unreadable"
	// MultipartTruncated: the body ends before its close delimiter.
	MultipartTruncated MultipartProblem = "truncated"
	// MultipartMalformed: reading stopped at a part whose headers are not
	// readable.
	MultipartMalformed MultipartProblem = "malformed"
)

// multipartHeaderLimit bounds a part's header block, its blank line included.
const multipartHeaderLimit = 16 * 1024

// MultipartPart is one part of a multipart body. Its value is the byte range
// Start:End of the body, so reading it never copies the body.
type MultipartPart struct {
	// Headers keep their order, casing, and duplicates.
	Headers     []HeaderField
	Name        string
	HasName     bool
	FileName    string
	HasFileName bool
	// ContentType is the part's declared type, "" when it has none.
	ContentType string
	Start, End  int
	// Binary marks a value that is not valid UTF-8.
	Binary bool
}

// Value returns the part's bytes in body, the body it was parsed from.
func (p MultipartPart) Value(body string) string { return body[p.Start:p.End] }

// Size is the number of bytes of the part's value.
func (p MultipartPart) Size() int { return p.End - p.Start }

// MultipartForm is what could be read of a multipart form body.
type MultipartForm struct {
	Parts   []MultipartPart
	Problem MultipartProblem
	// Omitted tells that the body has parts past the limit.
	Omitted bool
}

// ParseMultipartForm reads at most limit parts of a multipart/form-data body
// for display. It is lenient where a strict parser would reject the body:
// it accepts CRLF and LF line breaks, ignores the preamble and epilogue, and
// keeps the parts read before a problem, which Problem then names. Values
// are not decoded. It stops with ctx's error once ctx is done.
//
// The HAR writer has its own, strict parser: HAR output must stay lossless,
// while this one shows whatever a captured body holds.
func ParseMultipartForm(ctx context.Context, contentType, body string, limit int) (MultipartForm, error) {
	_, params, err := mime.ParseMediaType(contentType)
	boundary := params["boundary"]
	if err != nil || boundary == "" {
		return MultipartForm{Problem: MultipartUnreadable}, nil
	}
	scanner := multipartScanner{body: body, delimiter: "--" + boundary}
	_, start, closed, found := scanner.find(0)
	if !found {
		return MultipartForm{Problem: MultipartUnreadable}, nil
	}
	var form MultipartForm
	for !closed {
		if err := ctx.Err(); err != nil {
			return MultipartForm{}, err
		}
		if start >= len(body) {
			// The body ends right after a delimiter.
			form.Problem = MultipartTruncated
			break
		}
		if len(form.Parts) == limit {
			form.Omitted = true
			break
		}
		part, contentStart, problem := scanner.headers(start)
		if problem == MultipartMalformed {
			form.Problem = problem
			break
		}
		if problem == MultipartTruncated {
			if len(part.Headers) > 0 {
				part.Start, part.End = len(body), len(body)
				form.Parts = append(form.Parts, part)
			}
			form.Problem = problem
			break
		}
		part.Start = contentStart
		var end int
		end, start, closed, found = scanner.value(contentStart)
		part.End = end
		part.Binary = !utf8.ValidString(body[part.Start:part.End])
		form.Parts = append(form.Parts, part)
		if !found {
			form.Problem = MultipartTruncated
			break
		}
	}
	return form, nil
}

type multipartScanner struct {
	body, delimiter string
}

// find returns the index of the first delimiter at or after from that
// starts a line and is followed by "--", or by transport padding and a
// line break or the end of the body, and where the text after it starts.
func (s multipartScanner) find(from int) (index, after int, closed, found bool) {
	body := s.body
	for from <= len(body) {
		offset := strings.Index(body[from:], s.delimiter)
		if offset < 0 {
			return 0, 0, false, false
		}
		index = from + offset
		from = index + 1
		if index > 0 && body[index-1] != '\n' {
			continue
		}
		rest := index + len(s.delimiter)
		if strings.HasPrefix(body[rest:], "--") {
			return index, len(body), true, true
		}
		for rest < len(body) && (body[rest] == ' ' || body[rest] == '\t') {
			rest++
		}
		switch {
		case rest == len(body):
			return index, rest, false, true
		case body[rest] == '\n':
			return index, rest + 1, false, true
		case body[rest] == '\r' && rest+1 < len(body) && body[rest+1] == '\n':
			return index, rest + 2, false, true
		case body[rest] == '\r' && rest+1 == len(body):
			return index, len(body), false, true
		}
	}
	return 0, 0, false, false
}

// value finds the end of the value starting at start: the line break before
// the next delimiter, or the end of the body when there is none.
func (s multipartScanner) value(start int) (end, next int, closed, found bool) {
	index, next, closed, found := s.find(start)
	if !found {
		return len(s.body), len(s.body), false, false
	}
	end = index
	if end > start && s.body[end-1] == '\n' {
		end--
		if end > start && s.body[end-1] == '\r' {
			end--
		}
	}
	return end, next, closed, true
}

// headers reads a part's header block starting at start, up to and
// including its blank line, and returns where the value starts.
func (s multipartScanner) headers(start int) (part MultipartPart, contentStart int, problem MultipartProblem) {
	body := s.body
	limit := min(len(body), start+multipartHeaderLimit)
	position := start
	for {
		newline := strings.IndexByte(body[position:limit], '\n')
		if newline < 0 {
			if limit < len(body) {
				return part, 0, MultipartMalformed
			}
			describePart(&part)
			return part, 0, MultipartTruncated
		}
		line := strings.TrimSuffix(body[position:position+newline], "\r")
		position += newline + 1
		if line == "" {
			describePart(&part)
			return part, position, MultipartComplete
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			return part, 0, MultipartMalformed
		}
		part.Headers = append(part.Headers, HeaderField{Name: strings.TrimRight(name, " \t"), Value: strings.TrimSpace(value)})
	}
}

var (
	quotedNameParameter     = regexp.MustCompile(`(?i)(?:^|;)\s*name\s*=\s*"([^"]*)"`)
	quotedFileNameParameter = regexp.MustCompile(`(?i)(?:^|;)\s*filename\s*=\s*"([^"]*)"`)
)

// describePart reads a part's field name, file name, and type from its
// headers. A Content-Disposition that does not parse falls back to its
// quoted name and filename; without them the part is unnamed.
func describePart(part *MultipartPart) {
	if disposition, ok := FirstHeaderValue(part.Headers, "Content-Disposition"); ok {
		if _, params, err := mime.ParseMediaType(disposition); err == nil {
			part.Name, part.HasName = params["name"]
			part.FileName, part.HasFileName = params["filename"]
		} else {
			if match := quotedNameParameter.FindStringSubmatch(disposition); match != nil {
				part.Name, part.HasName = match[1], true
			}
			if match := quotedFileNameParameter.FindStringSubmatch(disposition); match != nil {
				part.FileName, part.HasFileName = match[1], true
			}
		}
	}
	if contentType, ok := FirstHeaderValue(part.Headers, "Content-Type"); ok {
		part.ContentType = contentType
	}
}

// MultipartValueKind is how a part's value is shown.
type MultipartValueKind string

// Multipart value kinds.
const (
	// MultipartText values show as text and open in the cell editor.
	MultipartText MultipartValueKind = "text"
	// MultipartTextFile values are text with a file name: they show the
	// file and open a part detail with the text.
	MultipartTextFile MultipartValueKind = "text-file"
	// MultipartImage values open a part detail with an image preview.
	MultipartImage MultipartValueKind = "image"
	// MultipartBinary values open a part detail with their bytes.
	MultipartBinary MultipartValueKind = "binary"
)

var imageTypesByExtension = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif", ".bmp": "image/bmp", ".ico": "image/x-icon",
	".svg": "image/svg+xml",
}

// fileBaseName returns name after its last "/" or "\", as browsers that
// sent a whole path wrote it.
func fileBaseName(name string) string {
	return name[strings.LastIndexAny(name, `/\`)+1:]
}

// ImageTypeForFileName returns the image type a file name's extension names,
// ignoring case, or "" for another extension.
func ImageTypeForFileName(name string) string {
	base := fileBaseName(name)
	dot := strings.LastIndexByte(base, '.')
	if dot < 0 {
		return ""
	}
	return imageTypesByExtension[strings.ToLower(base[dot:])]
}

// MultipartPartType returns the type a part's value is shown and saved as:
// its declared type, or for a missing or generic one, the image type its
// file name names, if any.
func MultipartPartType(part MultipartPart) string {
	if media := mediaType(part.ContentType); media != "" && media != "application/octet-stream" {
		return part.ContentType
	}
	if inferred := ImageTypeForFileName(part.FileName); inferred != "" {
		return inferred
	}
	return part.ContentType
}

// MultipartPartKind returns how a part's value is shown. A nonempty part is
// an image part when its type, declared or inferred from its file name, is
// an image type, and otherwise a binary part when its bytes are not UTF-8.
// Every other part is a text file part when it has a file name, and a text
// part when it has none, as an empty file input.
func MultipartPartKind(part MultipartPart) MultipartValueKind {
	if part.Size() > 0 {
		switch category := ClassifyBody(MultipartPartType(part), part.Binary); {
		case category == BodyImage || category == BodySVG:
			return MultipartImage
		case part.Binary:
			return MultipartBinary
		}
	}
	if part.FileName != "" {
		return MultipartTextFile
	}
	return MultipartText
}

// MultipartPartFilename suggests a file name for saving a part: the base
// name of its file name, made safe for the file system, or multipart-part,
// with an extension that matches its type, or .bin.
func MultipartPartFilename(part MultipartPart) string {
	return safeBodyFilename(fileBaseName(part.FileName), MultipartPartType(part), BodyBinary, "multipart-part")
}
