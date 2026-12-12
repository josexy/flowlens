package inspect

import (
	"bytes"
	"image"
	"image/png"
	"slices"
	"strconv"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

const testBoundary = "XyZ"

// formPart is a part of a test multipart body.
type formPart struct {
	disposition, contentType, value string
}

func multipartBody(parts ...formPart) string {
	var body strings.Builder
	for _, part := range parts {
		body.WriteString("--" + testBoundary + "\r\n")
		if part.disposition != "" {
			body.WriteString("Content-Disposition: form-data; " + part.disposition + "\r\n")
		}
		if part.contentType != "" {
			body.WriteString("Content-Type: " + part.contentType + "\r\n")
		}
		body.WriteString("\r\n" + part.value + "\r\n")
	}
	body.WriteString("--" + testBoundary + "--\r\n")
	return body.String()
}

const multipartType = "multipart/form-data; boundary=" + testBoundary

func pngBytes(t testing.TB) string {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewGray(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	return data.String()
}

// uploadParts are a browser upload's parts: a text field, a PNG, an image
// declared only by its file name, a zip, a text file, and an empty file
// input.
func uploadParts(t testing.TB) []formPart {
	return []formPart{
		{disposition: `name="title"`, value: "Hello"},
		{disposition: `name="avatar"; filename="me.png"`, contentType: "image/png", value: pngBytes(t)},
		{disposition: `name="photo"; filename="photo.JPG"`, contentType: "application/octet-stream", value: "\xff\xd8\xff\xe0 not really a jpeg"},
		{disposition: `name="archive"; filename="archive.zip"`, contentType: "application/zip", value: "PK\x03\x04\x00\xff"},
		{disposition: `name="notes"; filename="notes.txt"`, contentType: "text/plain", value: "line one\nline two"},
		{disposition: `name="empty"; filename=""`, contentType: "application/octet-stream"},
	}
}

func requestBodyFixture(t testing.TB, contentType, body string, binary bool) *fixture {
	entry := httpEntry()
	entry.Method = "POST"
	entry.Request.HeaderFields = []logic.HeaderField{{Name: "Content-Type", Value: contentType}}
	f := newFixture(t, entry, &proxyservice.TrafficBodyView{RequestBody: body, RequestBodyBinary: binary})
	f.panel.requestTab = tabRequestBody
	f.data.publish()
	f.settle()
	return f
}

func (f *fixture) bodyTabs(viewer *BodyViewer) []logic.BodyTab {
	f.t.Helper()
	return slices.Clone(viewer.tabs)
}

func TestFormBodyOpensInForm(t *testing.T) {
	f := requestBodyFixture(t, "application/x-www-form-urlencoded; charset=utf-8", "user=alice&password=p%40ss+word&remember=", false)
	viewer := f.panel.requestBody
	if got := f.bodyTabs(viewer); !slices.Equal(got, []logic.BodyTab{logic.BodyTabForm, logic.BodyTabRaw, logic.BodyTabHex}) || viewer.Active() != logic.BodyTabForm {
		t.Fatalf("tabs %v, active %v", got, viewer.Active())
	}
	for _, text := range []string{locales.DetailForm(), "user", "alice", "password", "p@ss word", "remember"} {
		f.has(text)
	}
	alice, _ := f.tester.Find("alice")
	word, _ := f.tester.Find("p@ss word")
	if word.Y <= alice.Y {
		t.Fatal("fields out of order")
	}
	// Copy gives the raw body; Save writes it.
	f.click(locales.DetailCopyBody())
	if got := f.tester.Clipboard(); got != "user=alice&password=p%40ss+word&remember=" {
		t.Fatalf("copied %q", got)
	}
	f.click(locales.DetailSaveBody())
	if len(f.saved) != 1 || f.saved[0].Body != "user=alice&password=p%40ss+word&remember=" {
		t.Fatalf("saved %+v", f.saved)
	}
	if _, ok := f.tester.AccessNamed(locales.DetailWrapBody()); ok {
		t.Fatal("Form offers Wrap")
	}
}

func TestFormBodyResponseAndEmptyFields(t *testing.T) {
	f := bodyFixture(t, "application/x-www-form-urlencoded", "access_token=abc&token_type=bearer", false)
	if f.panel.responseBody.Active() != logic.BodyTabForm {
		t.Fatal(f.panel.responseBody.Active())
	}
	f.has("access_token")
	f.has("bearer")
	f.data.body = &proxyservice.TrafficBodyView{ResponseBody: "&&"}
	f.data.publish()
	f.settle()
	f.has(locales.DetailFormEmpty())
	if got := f.bodyTabs(f.panel.responseBody); !slices.Equal(got, []logic.BodyTab{logic.BodyTabForm, logic.BodyTabRaw, logic.BodyTabHex}) {
		t.Fatalf("tabs %v", got)
	}
}

func TestFormBodyNotAvailableAsText(t *testing.T) {
	f := bodyFixture(t, "application/x-www-form-urlencoded", "a=\xff", true)
	viewer := f.panel.responseBody
	if got := f.bodyTabs(viewer); !slices.Equal(got, []logic.BodyTab{logic.BodyTabHex}) || viewer.Active() != logic.BodyTabHex {
		t.Fatalf("tabs %v, active %v", got, viewer.Active())
	}
	f.lacks(locales.DetailForm())
}

func TestFormChoiceIsKeptAcrossFormEntries(t *testing.T) {
	f := requestBodyFixture(t, "application/x-www-form-urlencoded", "a=1", false)
	f.panel.requestBody.choice.Set(string(logic.BodyTabRaw))
	f.settle()
	entry := httpEntry()
	entry.ID, entry.Method = 2, "POST"
	entry.Request.HeaderFields = []logic.HeaderField{{Name: "Content-Type", Value: "application/x-www-form-urlencoded"}}
	f.data.entry, f.data.body = entry, &proxyservice.TrafficBodyView{RequestBody: "b=2"}
	f.data.publish()
	f.settle()
	if f.panel.requestBody.Active() != logic.BodyTabRaw || f.panel.requestBody.raw.Text() != "b=2" {
		t.Fatalf("active %v", f.panel.requestBody.Active())
	}
}

func TestMultipartBodyRows(t *testing.T) {
	parts := uploadParts(t)
	body := multipartBody(parts...)
	for _, binary := range []bool{true, false} {
		f := requestBodyFixture(t, multipartType, body, binary)
		viewer := f.panel.requestBody
		want := []logic.BodyTab{logic.BodyTabMultipart, logic.BodyTabHex}
		if !binary {
			want = []logic.BodyTab{logic.BodyTabMultipart, logic.BodyTabRaw, logic.BodyTabHex}
		}
		if got := f.bodyTabs(viewer); !slices.Equal(got, want) || viewer.Active() != logic.BodyTabMultipart {
			t.Fatalf("binary %v: tabs %v, active %v", binary, got, viewer.Active())
		}
		// File parts show their file name alone, without type or size; text
		// fields show their text.
		var values []string
		for _, row := range viewer.form.rows {
			values = append(values, row.Value)
		}
		wantValues := []string{
			"Hello",
			"me.png",
			"photo.JPG",
			"archive.zip",
			"notes.txt",
			"",
		}
		if !slices.Equal(values, wantValues) {
			t.Fatalf("values %q, want %q", values, wantValues)
		}
		for _, text := range wantValues[:5] {
			f.has(text)
		}
		f.lacks("application/octet-stream")
		f.lacks(logic.FormatFileSize(int64(len(parts[1].value))))
		f.lacks("line one")
		kinds := viewer.form.kinds
		if !slices.Equal(kinds, []logic.MultipartValueKind{logic.MultipartText, logic.MultipartImage, logic.MultipartImage, logic.MultipartBinary, logic.MultipartTextFile, logic.MultipartText}) {
			t.Fatalf("kinds %v", kinds)
		}
		for _, name := range []string{"avatar", "photo", "archive", "notes"} {
			if _, ok := f.tester.AccessNamed(locales.DetailOpenPart(name)); !ok {
				t.Fatalf("%s opens no part detail", name)
			}
		}
		for _, name := range []string{"title", "empty"} {
			if _, ok := f.tester.AccessNamed(locales.DetailOpenPart(name)); ok {
				t.Fatalf("text part %s opens a part detail", name)
			}
		}
		f.lacks(locales.DetailCopyBody())
		f.click(locales.DetailSaveBody())
		if len(f.saved) != 1 || f.saved[0].Body != body {
			t.Fatal("Save did not write the original body")
		}
	}
}

func TestMultipartValueCursorsAndEditor(t *testing.T) {
	f := requestBodyFixture(t, multipartType, multipartBody(uploadParts(t)...), true)
	avatar, _ := f.tester.AccessNamed(locales.DetailOpenPart("avatar"))
	f.tester.MoveTo(ui.Point{X: avatar.Bounds.X + avatar.Bounds.W/2, Y: avatar.Bounds.Y + avatar.Bounds.H/2})
	f.settle()
	if f.tester.Cursor() != s.CursorPointer {
		t.Fatalf("cursor %v over an image value", f.tester.Cursor())
	}
	notes, _ := f.tester.AccessNamed(locales.DetailOpenPart("notes"))
	f.tester.MoveTo(ui.Point{X: notes.Bounds.X + notes.Bounds.W/2, Y: notes.Bounds.Y + notes.Bounds.H/2})
	f.settle()
	if f.tester.Cursor() != s.CursorPointer {
		t.Fatalf("cursor %v over a text file value", f.tester.Cursor())
	}
	// A text field opens in the cell editor, not in a part detail.
	hello, _ := f.tester.Find("Hello")
	f.tester.ClickAt(ui.Point{X: hello.X + 4, Y: hello.Y + hello.H/2})
	f.settle()
	if _, ok := f.tester.AccessNamed("cell-editor"); !ok || f.panel.requestBody.form.detail.open.Peek() {
		t.Fatal("a text field value did not open the cell editor")
	}
}

func TestMultipartUnnamedAndPlaceholders(t *testing.T) {
	body := multipartBody(
		formPart{disposition: "", value: "orphan"},
		formPart{disposition: `name="blob"`, value: "\x00\xff\x01"},
	)
	f := requestBodyFixture(t, multipartType, body, true)
	f.has(locales.DetailFormUnnamed())
	f.has("orphan")
	if rows := f.panel.requestBody.form.rows; rows[1].Value != locales.DetailMultipartNoFileName() {
		t.Fatalf("blob value %q", rows[1].Value)
	}
	f.click(locales.DetailOpenPart("blob"))
	if !f.panel.requestBody.form.detail.open.Peek() {
		t.Fatal("binary part without a file name did not open")
	}
}

func TestMultipartQuotedBoundary(t *testing.T) {
	body := "--a b\r\nContent-Disposition: form-data; name=\"q\"\r\n\r\nquoted\r\n--a b--\r\n"
	f := requestBodyFixture(t, `multipart/form-data; boundary="a b"`, body, true)
	f.has("quoted")
}

func TestMultipartIncompleteBodies(t *testing.T) {
	complete := multipartBody(formPart{disposition: `name="a"`, value: "1"}, formPart{disposition: `name="b"`, value: "2"})
	prefix := strings.TrimSuffix(complete, "--"+testBoundary+"--\r\n")
	for _, test := range []struct {
		name, contentType, body string
		rows                    []string
		notice                  string
		unreadable              bool
	}{
		{name: "missing closing boundary", contentType: multipartType, body: prefix + "--" + testBoundary + "\r\nContent-Disposition: form-data; name=\"file\"\r\n\r\npartial", rows: []string{"a=1", "b=2", "file=partial"}, notice: locales.DetailMultipartTruncated()},
		{name: "malformed part", contentType: multipartType, body: prefix + "--" + testBoundary + "\r\nContent-Disposition: form-data; name=\"c\"\r\n--" + testBoundary + "--\r\n", rows: []string{"a=1", "b=2"}, notice: locales.DetailMultipartMalformed()},
		{name: "missing boundary", contentType: "multipart/form-data", body: complete, unreadable: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := bodyFixture(t, test.contentType, test.body, true)
			var rows []string
			for _, row := range f.panel.responseBody.form.rows {
				rows = append(rows, row.Key+"="+row.Value)
			}
			if !slices.Equal(rows, test.rows) {
				t.Fatalf("rows %q, want %q", rows, test.rows)
			}
			if test.notice != "" {
				f.has(test.notice)
			}
			if test.unreadable {
				f.has(locales.DetailMultipartUnreadable())
			}
			f.click(locales.DetailHex())
			if f.panel.responseBody.hex.body != test.body {
				t.Fatal("Hex lost the body")
			}
			f.click(locales.DetailSaveBody())
			if len(f.saved) != 1 || f.saved[0].Body != test.body {
				t.Fatal("Save lost the body")
			}
		})
	}
}

func TestFormViewLimits(t *testing.T) {
	t.Run("many fields", func(t *testing.T) {
		items := make([]string, 12000)
		for index := range items {
			items[index] = "f" + strconv.Itoa(index) + "=v"
		}
		f := bodyFixture(t, "application/x-www-form-urlencoded", strings.Join(items, "&"), false)
		if rows := f.panel.responseBody.form.result.rows; len(rows) != 10000 || rows[9999].Key != "f9999" {
			t.Fatalf("%d rows", len(rows))
		}
		f.has(locales.DetailFormRowsOmitted("10000"))
	})
	t.Run("long text value", func(t *testing.T) {
		long := strings.Repeat("a", 1<<20)
		f := bodyFixture(t, "application/x-www-form-urlencoded", "big="+long+"&next=1", false)
		rows := f.panel.responseBody.form.result.rows
		if len(rows) != 2 || len(rows[0].Value) > formInlineBytes || !strings.HasSuffix(rows[0].Value, "…") || !strings.HasPrefix(long, strings.TrimSuffix(rows[0].Value, "…")) {
			t.Fatalf("shortened value of %d bytes", len(rows[0].Value))
		}
		f.has(locales.DetailFormValuesShortened())
		f.click(locales.DetailSaveBody())
		if len(f.saved) != 1 || f.saved[0].Body != "big="+long+"&next=1" {
			t.Fatal("Save did not write the complete body")
		}
	})
	t.Run("long multipart text", func(t *testing.T) {
		body := multipartBody(formPart{disposition: `name="text"`, value: strings.Repeat("界", 10000)})
		f := bodyFixture(t, multipartType, body, true)
		rows := f.panel.responseBody.form.rows
		if len(rows) != 1 || len(rows[0].Value) > formInlineBytes || !strings.HasSuffix(rows[0].Value, "…") {
			t.Fatalf("multipart rows %d", len(rows))
		}
		f.has(locales.DetailFormValuesShortened())
	})
}

func TestLargeMultipartParsesInTheBackground(t *testing.T) {
	file := strings.Repeat("\x00\xff", asyncParseThreshold)
	body := multipartBody(formPart{disposition: `name="upload"; filename="big.bin"`, contentType: "application/octet-stream", value: file})
	f := bodyFixture(t, "text/plain", "small", false)
	viewer := f.panel.responseBody
	entry := httpEntry()
	entry.ID = 2
	entry.Response.HeaderFields = []logic.HeaderField{{Name: "Content-Type", Value: multipartType}}
	f.data.entry, f.data.body = entry, &proxyservice.TrafficBodyView{ResponseBody: body, ResponseBodyBinary: true}
	f.data.publish()
	f.tester.Frame()
	if !viewer.form.parsing || viewer.form.result != nil {
		t.Fatal("a large body was parsed on the main thread")
	}
	if _, ok := f.tester.AccessByRole(ui.RoleProgress, ""); !ok {
		t.Fatal("no loading indicator while parsing")
	}
	f.settle()
	if viewer.form.parsing || len(viewer.form.rows) != 1 {
		t.Fatal("the background result was not applied")
	}
	f.has("big.bin")
	f.click(locales.DetailOpenPart("upload"))
	f.has(logic.FormatFileSize(int64(len(file))))
}

func TestReplacedBodyDiscardsLateFormResult(t *testing.T) {
	large := multipartBody(formPart{disposition: `name="upload"`, contentType: "application/octet-stream", value: strings.Repeat("\x00\xff", asyncParseThreshold)})
	for _, action := range []string{"replace", "release", "supersede"} {
		t.Run(action, func(t *testing.T) {
			f := newFixture(t, &logic.TrafficEntry{ID: 1, Type: "http"}, nil)
			viewer := f.panel.responseBody
			content := BodyContent{Identity: 1, ContentType: multipartType, Binary: true, Body: large}
			viewer.set(content)
			viewer.form.ensure(content, logic.BodyTabMultipart)
			if !viewer.form.parsing {
				t.Fatal("not parsing in the background")
			}
			f.rt.Jobs.Wait() // The result is posted but has not reached the main thread.
			switch action {
			case "replace":
				viewer.set(BodyContent{Identity: 2, ContentType: "text/plain", Body: "next"})
			case "release":
				f.panel.Release()
			case "supersede":
				next := content
				next.Body = large[:len(large)-2]
				viewer.form.ensure(next, logic.BodyTabMultipart)
				f.rt.Jobs.Wait()
			}
			f.window.Drain()
			form := viewer.form
			switch action {
			case "supersede":
				if form.result == nil || form.key.body != content.Body[:len(content.Body)-2] {
					t.Fatal("the superseding result was not applied")
				}
			case "release":
				// The released viewer is dropped as a whole.
				if form.result != nil {
					t.Fatal("a discarded parse was applied")
				}
			default:
				if form.result != nil || form.parsing || form.key.body != "" {
					t.Fatal("a discarded parse was applied")
				}
			}
			if action == "release" && (f.panel.responseBody.form.result != nil || f.panel.responseBody.form.key.body != "") {
				t.Fatal("the replacement panel received the result")
			}
		})
	}
}
