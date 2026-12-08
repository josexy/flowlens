package logic

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
	"unsafe"
)

func TestParseFormBody(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       []QueryParameterField
	}{
		{"login form", "user=alice&password=p%40ss+word&remember=", []QueryParameterField{{"user", "alice"}, {"password", "p@ss word"}, {"remember", ""}}},
		{"duplicate fields", "tag=a&Tag=b&tag=c", []QueryParameterField{{"tag", "a"}, {"Tag", "b"}, {"tag", "c"}}},
		{"malformed escape and bare name", "discount=100%&flag", []QueryParameterField{{"discount", "100%"}, {"flag", ""}}},
		{"token response", "access_token=abc&token_type=bearer", []QueryParameterField{{"access_token", "abc"}, {"token_type", "bearer"}}},
		{"invalid UTF-8", "name=%FF", []QueryParameterField{{"name", "�"}}},
		{"separators only", "&&", nil},
		{"empty", "", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ParseFormBody(context.Background(), test.body, 10000)
			if err != nil || got.Omitted || !reflect.DeepEqual(got.Fields, test.want) {
				t.Fatalf("got %+v, %v; want %+v", got, err, test.want)
			}
			// The Query tab decodes the same text alike.
			if query := DecodeQuery(test.body); !reflect.DeepEqual(query, test.want) {
				t.Fatalf("Query decodes %+v", query)
			}
		})
	}
}

func TestParseFormBodyLimit(t *testing.T) {
	items := make([]string, 12000)
	for index := range items {
		items[index] = "f" + strconv.Itoa(index) + "=v"
	}
	body := strings.Join(items, "&")
	got, err := ParseFormBody(context.Background(), body, 10000)
	if err != nil || len(got.Fields) != 10000 || !got.Omitted || got.Fields[9999].Name != "f9999" {
		t.Fatalf("got %d fields, omitted %v, %v", len(got.Fields), got.Omitted, err)
	}
	exact, err := ParseFormBody(context.Background(), strings.Join(items[:10000], "&")+"&&", 10000)
	if err != nil || len(exact.Fields) != 10000 || exact.Omitted {
		t.Fatalf("exactly the limit: %d fields, omitted %v, %v", len(exact.Fields), exact.Omitted, err)
	}
}

func TestParseFormBodyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := ParseFormBody(ctx, strings.Repeat("a=1&", 5000), 10000); err == nil || len(got.Fields) != 0 {
		t.Fatalf("canceled parse returned %d fields, %v", len(got.Fields), err)
	}
}

func parseMultipart(t *testing.T, contentType, body string) MultipartForm {
	t.Helper()
	form, err := ParseMultipartForm(context.Background(), contentType, body, 10000)
	if err != nil {
		t.Fatal(err)
	}
	return form
}

type partWant struct {
	name, value string
}

func checkParts(t *testing.T, body string, form MultipartForm, want ...partWant) {
	t.Helper()
	if len(form.Parts) != len(want) {
		t.Fatalf("%d parts, want %d: %+v", len(form.Parts), len(want), form.Parts)
	}
	for index, part := range form.Parts {
		if part.Name != want[index].name || part.Value(body) != want[index].value {
			t.Fatalf("part %d = %q: %q, want %q: %q", index, part.Name, part.Value(body), want[index].name, want[index].value)
		}
	}
}

func TestParseMultipartFormLineBreaks(t *testing.T) {
	crlf := "preamble\r\n--b\r\nContent-Disposition: form-data; name=\"title\"\r\n\r\nHello\r\n" +
		"--b\r\nContent-Disposition: form-data; name=\"avatar\"; filename=\"me.png\"\r\nContent-Type: image/png\r\n\r\n\x89PNG\r\n\x00\r\n" +
		"--b--\r\nepilogue\r\n--b\r\nContent-Disposition: form-data; name=\"ignored\"\r\n\r\nx\r\n"
	lf := strings.ReplaceAll(crlf, "\r\n", "\n")
	for name, body := range map[string]string{"CRLF": crlf, "LF": lf} {
		t.Run(name, func(t *testing.T) {
			form := parseMultipart(t, "multipart/form-data; boundary=b", body)
			if form.Problem != MultipartComplete || form.Omitted {
				t.Fatalf("problem %q", form.Problem)
			}
			value := "\x89PNG\r\n\x00"
			if name == "LF" {
				value = "\x89PNG\n\x00"
			}
			checkParts(t, body, form, partWant{"title", "Hello"}, partWant{"avatar", value})
			avatar := form.Parts[1]
			if !avatar.HasFileName || avatar.FileName != "me.png" || avatar.ContentType != "image/png" || !avatar.Binary || form.Parts[0].Binary {
				t.Fatalf("avatar %+v", avatar)
			}
		})
	}
}

func TestParseMultipartFormBoundaries(t *testing.T) {
	quoted := "--a b\r\nContent-Disposition: form-data; name=\"q\"\r\n\r\n1\r\n--a b--\r\n"
	checkParts(t, quoted, parseMultipart(t, `multipart/form-data; boundary="a b"`, quoted), partWant{"q", "1"})
	// Transport padding after a delimiter, and a delimiter-like line inside
	// a value that is not one.
	padded := "--b \t\r\nContent-Disposition: form-data; name=\"x\"\r\n\r\nline\r\n--bx\r\n--b\t\r\nContent-Disposition: form-data; name=\"y\"\r\n\r\n2\r\n--b-- \r\n"
	checkParts(t, padded, parseMultipart(t, "multipart/form-data; boundary=b", padded), partWant{"x", "line\r\n--bx"}, partWant{"y", "2"})
	// A delimiter that does not start a line is part of the value.
	inline := "--b\r\nContent-Disposition: form-data; name=\"x\"\r\n\r\na--b\r\n--b--"
	checkParts(t, inline, parseMultipart(t, "multipart/form-data; boundary=b", inline), partWant{"x", "a--b"})
}

func TestParseMultipartFormUnreadable(t *testing.T) {
	body := "--b\r\nContent-Disposition: form-data; name=\"x\"\r\n\r\n1\r\n--b--\r\n"
	for _, contentType := range []string{"multipart/form-data", "multipart/form-data; boundary=", "multipart/form-data; boundary=other", "multipart/form-data; boundary=b; boundary=c"} {
		if form := parseMultipart(t, contentType, body); form.Problem != MultipartUnreadable || len(form.Parts) != 0 {
			t.Errorf("%q: %+v", contentType, form)
		}
	}
	if form := parseMultipart(t, "multipart/form-data; boundary=b", "no delimiter here"); form.Problem != MultipartUnreadable {
		t.Fatalf("no delimiter: %+v", form)
	}
}

func TestParseMultipartFormTruncated(t *testing.T) {
	body := "--b\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n1\r\n--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"big.bin\"\r\n\r\npartial data"
	form := parseMultipart(t, "multipart/form-data; boundary=b", body)
	if form.Problem != MultipartTruncated {
		t.Fatalf("problem %q", form.Problem)
	}
	checkParts(t, body, form, partWant{"a", "1"}, partWant{"file", "partial data"})
	// Cut inside the headers of the last part: it is listed without a value.
	cut := "--b\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n1\r\n--b\r\nContent-Disposition: form-data; name=\"c\"\r\nContent-Ty"
	form = parseMultipart(t, "multipart/form-data; boundary=b", cut)
	if form.Problem != MultipartTruncated {
		t.Fatalf("cut headers: %q", form.Problem)
	}
	checkParts(t, cut, form, partWant{"a", "1"}, partWant{"c", ""})
	// Cut right after a delimiter: nothing more to list.
	after := "--b\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n1\r\n--b\r\n"
	form = parseMultipart(t, "multipart/form-data; boundary=b", after)
	if form.Problem != MultipartTruncated {
		t.Fatalf("cut after delimiter: %q", form.Problem)
	}
	checkParts(t, after, form, partWant{"a", "1"})
}

func TestParseMultipartFormMalformed(t *testing.T) {
	first := "--b\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n1\r\n--b\r\nContent-Disposition: form-data; name=\"b\"\r\n\r\n2\r\n"
	for name, third := range map[string]string{
		"no blank line": "--b\r\nContent-Disposition: form-data; name=\"c\"\r\n--b--\r\n",
		"no colon":      "--b\r\nContent-Disposition: form-data; name=\"c\"\r\nnot a header\r\n\r\n3\r\n--b--\r\n",
		"over 16 KiB":   "--b\r\nX-Long: " + strings.Repeat("x", 16*1024) + "\r\n\r\n3\r\n--b--\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			body := first + third
			form := parseMultipart(t, "multipart/form-data; boundary=b", body)
			if form.Problem != MultipartMalformed {
				t.Fatalf("problem %q", form.Problem)
			}
			checkParts(t, body, form, partWant{"a", "1"}, partWant{"b", "2"})
		})
	}
	// A header block just within the limit is read.
	header := "X-Long: " + strings.Repeat("x", 16*1024-len("X-Long: \r\n\r\n"))
	body := "--b\r\n" + header + "\r\n\r\nv\r\n--b--"
	form := parseMultipart(t, "multipart/form-data; boundary=b", body)
	if form.Problem != MultipartComplete || len(form.Parts) != 1 || form.Parts[0].Value(body) != "v" {
		t.Fatalf("16 KiB header block: %q, %d parts", form.Problem, len(form.Parts))
	}
}

func TestParseMultipartFormPartHeaders(t *testing.T) {
	body := "--b\r\ncontent-disposition: form-data; name=\"doc\"\r\nX-Tag: one\r\nx-tag: two\r\nCONTENT-TYPE:text/plain\r\n\r\nhi\r\n--b--"
	form := parseMultipart(t, "multipart/form-data; boundary=b", body)
	want := []HeaderField{{Name: "content-disposition", Value: "form-data; name=\"doc\""}, {Name: "X-Tag", Value: "one"}, {Name: "x-tag", Value: "two"}, {Name: "CONTENT-TYPE", Value: "text/plain"}}
	if len(form.Parts) != 1 || !reflect.DeepEqual(form.Parts[0].Headers, want) || form.Parts[0].ContentType != "text/plain" || form.Parts[0].Name != "doc" {
		t.Fatalf("%+v", form.Parts)
	}
}

func TestParseMultipartFormNames(t *testing.T) {
	body := "--b\r\nContent-Disposition: form-data; name=\"report\"; filename*=UTF-8''%E6%8A%A5%E5%91%8A.txt\r\n\r\nr\r\n" +
		"--b\r\nContent-Disposition: form-data; name=\"broken\"; filename=\"a b.png\"; bad param\r\n\r\nl\r\n" +
		"--b\r\nContent-Disposition: form-data\r\n\r\nu\r\n" +
		"--b\r\n\r\nno headers\r\n" +
		"--b\r\nContent-Disposition: form-data; name=\"dup\"\r\n\r\n\r\n" +
		"--b\r\nContent-Disposition: form-data; name=\"dup\"\r\n\r\n2\r\n" +
		"--b\r\nContent-Disposition: form-data; name=\"empty\"; filename=\"\"\r\nContent-Type: application/octet-stream\r\n\r\n\r\n--b--"
	form := parseMultipart(t, "multipart/form-data; boundary=b", body)
	if form.Problem != MultipartComplete {
		t.Fatalf("problem %q", form.Problem)
	}
	checkParts(t, body, form, partWant{"report", "r"}, partWant{"broken", "l"}, partWant{"", "u"}, partWant{"", "no headers"}, partWant{"dup", ""}, partWant{"dup", "2"}, partWant{"empty", ""})
	parts := form.Parts
	if parts[0].FileName != "报告.txt" || !parts[0].HasFileName {
		t.Fatalf("RFC 2231 file name %+v", parts[0])
	}
	if !parts[1].HasName || parts[1].FileName != "a b.png" {
		t.Fatalf("lenient fallback %+v", parts[1])
	}
	if parts[2].HasName || parts[3].HasName || parts[3].Headers != nil {
		t.Fatalf("unnamed parts %+v %+v", parts[2], parts[3])
	}
	if !parts[6].HasFileName || parts[6].FileName != "" || parts[6].Size() != 0 || parts[6].Binary {
		t.Fatalf("empty file input %+v", parts[6])
	}
}

func TestParseMultipartFormLimitAndCancel(t *testing.T) {
	var body strings.Builder
	for index := range 10001 {
		body.WriteString("--b\r\nContent-Disposition: form-data; name=\"f" + strconv.Itoa(index) + "\"\r\n\r\nv\r\n")
	}
	body.WriteString("--b--\r\n")
	form, err := ParseMultipartForm(context.Background(), "multipart/form-data; boundary=b", body.String(), 10000)
	if err != nil || len(form.Parts) != 10000 || !form.Omitted || form.Problem != MultipartComplete || form.Parts[9999].Name != "f9999" {
		t.Fatalf("%d parts, omitted %v, problem %q, %v", len(form.Parts), form.Omitted, form.Problem, err)
	}
	exact, err := ParseMultipartForm(context.Background(), "multipart/form-data; boundary=b", body.String(), 10001)
	if err != nil || len(exact.Parts) != 10001 || exact.Omitted {
		t.Fatalf("exactly the limit: %d parts, omitted %v", len(exact.Parts), exact.Omitted)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if form, err := ParseMultipartForm(ctx, "multipart/form-data; boundary=b", body.String(), 10000); err == nil || len(form.Parts) != 0 {
		t.Fatalf("canceled parse: %d parts, %v", len(form.Parts), err)
	}
}

func TestParseMultipartFormValuesShareTheBody(t *testing.T) {
	body := "--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"x.bin\"\r\n\r\n" + strings.Repeat("\x00\xff", 1<<16) + "\r\n--b--"
	form := parseMultipart(t, "multipart/form-data; boundary=b", body)
	part := form.Parts[0]
	value := part.Value(body)
	if len(value) != 1<<17 || unsafe.StringData(value) != unsafe.StringData(body[part.Start:]) {
		t.Fatal("the value is not a substring of the body")
	}
	if uintptr(unsafe.Pointer(unsafe.StringData(value)))-uintptr(unsafe.Pointer(unsafe.StringData(body))) != uintptr(part.Start) {
		t.Fatal("the value does not start at its offset in the body")
	}
}

func TestMultipartPartKindsAndFilenames(t *testing.T) {
	part := func(fileName, contentType, value string) MultipartPart {
		return MultipartPart{FileName: fileName, HasFileName: fileName != "", ContentType: contentType, Start: 0, End: len(value), Binary: !utf8.ValidString(value)}
	}
	png := "\x89PNG\r\n\x1a\n\x00"
	for _, test := range []struct {
		name     string
		part     MultipartPart
		kind     MultipartValueKind
		partType string
		filename string
	}{
		{"image by file name", part("photo.JPG", "application/octet-stream", "\xff\xd8\xff"), MultipartImage, "image/jpeg", "photo.JPG"},
		{"image without type", part("pic.webp", "", "RIFF\x00"), MultipartImage, "image/webp", "pic.webp"},
		{"declared image", part("me.png", "image/png", png), MultipartImage, "image/png", "me.png"},
		{"browser path", part(`C:\fakepath\me.png`, "image/png", png), MultipartImage, "image/png", "me.png"},
		{"unix path", part("/home/u/me.png", "image/png", png), MultipartImage, "image/png", "me.png"},
		{"svg upload", part("logo.svg", "image/svg+xml", "<svg/>"), MultipartImage, "image/svg+xml", "logo.svg"},
		{"svg by file name", part("logo.SVG", "", "<svg/>"), MultipartImage, "image/svg+xml", "logo.SVG"},
		{"binary upload", part("archive.zip", "application/zip", "PK\x03\x04\xff"), MultipartBinary, "application/zip", "archive.zip"},
		{"text file", part("notes.txt", "text/plain", "hello"), MultipartTextFile, "text/plain", "notes.txt"},
		{"text file without type", part("data.csv", "", "a,b"), MultipartTextFile, "", "data.csv"},
		{"text field", part("", "", "hello"), MultipartText, "", "multipart-part.bin"},
		{"declared type wins", part("photo.png", "text/plain", "hello"), MultipartTextFile, "text/plain", "photo.png"},
		{"empty file input", part("", "application/octet-stream", ""), MultipartText, "application/octet-stream", "multipart-part.bin"},
		{"empty named file", part("empty.txt", "text/plain", ""), MultipartTextFile, "text/plain", "empty.txt"},
		{"empty image", part("me.png", "image/png", ""), MultipartTextFile, "image/png", "me.png"},
		{"binary without file name", part("", "application/octet-stream", "\x00\xff"), MultipartBinary, "application/octet-stream", "multipart-part.bin"},
		{"binary without type", part("", "", "\x00\xff"), MultipartBinary, "", "multipart-part.bin"},
		{"image without file name", part("", "image/png", png), MultipartImage, "image/png", "multipart-part.png"},
		{"hash in file name", part("a#b?.png", "image/png", png), MultipartImage, "image/png", "a#b-.png"},
		{"unsafe file name", part("..", "application/octet-stream", "\xff"), MultipartBinary, "application/octet-stream", "multipart-part.bin"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := MultipartPartKind(test.part); got != test.kind {
				t.Errorf("kind %q, want %q", got, test.kind)
			}
			if got := MultipartPartType(test.part); got != test.partType {
				t.Errorf("type %q, want %q", got, test.partType)
			}
			if got := MultipartPartFilename(test.part); got != test.filename {
				t.Errorf("file name %q, want %q", got, test.filename)
			}
		})
	}
	for name, want := range map[string]string{"a.PNG": "image/png", "b.jpeg": "image/jpeg", "c.gif": "image/gif", "d.avif": "image/avif", "e.bmp": "image/bmp", "f.ico": "image/x-icon", "g.txt": "", "png": "", `x\y.png`: "image/png"} {
		if got := ImageTypeForFileName(name); got != want {
			t.Errorf("ImageTypeForFileName(%q) = %q, want %q", name, got, want)
		}
	}
}
