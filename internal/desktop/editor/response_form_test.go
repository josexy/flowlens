package editor

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/locales"
)

// The Request Editor's response viewer shows form bodies as the detail
// panel does, through the shared body viewer.
func TestResponseFormViews(t *testing.T) {
	f := newFake(t)
	tab := f.newHTTP()
	state := tab.HTTP
	response := func(contentType, body string, binary bool) *logic.HTTPResponseView {
		return &logic.HTTPResponseView{StatusCode: 200, Body: body, BodyBinary: binary, Headers: []logic.EditableRow{{Key: "Content-Type", Value: contentType, Enabled: true}}}
	}
	state.ActiveResponseTab = logic.ResponseTabBody
	state.Response = response("application/x-www-form-urlencoded", "access_token=abc&token_type=bearer", false)
	f.publish()
	f.settle()
	for _, text := range []string{locales.DetailForm(), "access_token", "abc", "token_type", "bearer"} {
		if !f.tester.HasText(text) {
			t.Fatalf("missing %q in %v", text, f.tester.Texts())
		}
	}
	image := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	body := "--b\r\nContent-Disposition: form-data; name=\"title\"\r\n\r\nHello\r\n" +
		"--b\r\nContent-Disposition: form-data; name=\"avatar\"; filename=\"C:\\fakepath\\me.png\"\r\nContent-Type: image/png\r\n\r\n" + image + "\r\n" +
		"--b\r\nContent-Disposition: form-data; name=\"notes\"; filename=\"notes.txt\"\r\nContent-Type: text/plain\r\n\r\nfirst line\nsecond line\r\n--b--\r\n"
	state.Response = response("multipart/form-data; boundary=b", body, true)
	f.publish()
	f.settle()
	for _, text := range []string{locales.DetailMultipart(), "title", "Hello", "notes.txt"} {
		if !f.tester.HasText(text) {
			t.Fatalf("missing %q in %v", text, f.tester.Texts())
		}
	}
	f.click(locales.DetailOpenPart("avatar"))
	if !f.tester.HasText(locales.DetailMultipartPart()) {
		t.Fatalf("no part detail in %v", f.tester.Texts())
	}
	f.click(locales.DetailSavePart())
	if saved := f.savedBodies(); len(saved) != 1 || saved[0] != image {
		t.Fatalf("saved %q", saved)
	}
	if names := f.pickedNames(); !slices.Equal(names, []string{"me.png"}) {
		t.Fatalf("suggested %q", names)
	}
	f.tester.Key(0, ui.KeyEscape)
	f.tester.Advance(time.Second)
	f.settle()
	// A text file opens with its whole text, which Copy copies.
	f.click(locales.DetailOpenPart("notes"))
	if !f.tester.HasText(locales.DetailPartText()) {
		t.Fatalf("no Text view in %v", f.tester.Texts())
	}
	f.click(locales.DetailCopyPartText())
	if got := f.tester.Clipboard(); got != "first line\nsecond line" {
		t.Fatalf("copied %q", got)
	}
}
