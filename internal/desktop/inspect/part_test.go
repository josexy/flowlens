package inspect

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/menutest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

func uploadFixture(t *testing.T) (*fixture, *partDetail, []formPart) {
	t.Helper()
	parts := uploadParts(t)
	f := requestBodyFixture(t, multipartType, multipartBody(parts...), true)
	f.tester.Resize(1600, 1000)
	f.settle()
	return f, f.panel.requestBody.form.detail, parts
}

func (f *fixture) openPart(name string) {
	f.t.Helper()
	f.click(locales.DetailOpenPart(name))
	f.tester.Advance(time.Second)
	f.settle()
}

func TestPartDetailShowsAnImagePart(t *testing.T) {
	f, detail, parts := uploadFixture(t)
	f.openPart("avatar")
	if !detail.open.Peek() || detail.tab != partTabImage || detail.image.image.bitmap == nil {
		t.Fatalf("open %v, tab %q", detail.open.Peek(), detail.tab)
	}
	for _, text := range []string{locales.DetailMultipartPart(), "avatar", "me.png", "image/png", logic.FormatFileSize(int64(len(parts[1].value))), locales.DetailPreview(), locales.DetailHex(), "PNG | 40 x 30"} {
		f.has(text)
	}
	// Only Save is offered.
	if _, ok := f.tester.AccessNamed(locales.DetailSavePart()); !ok {
		t.Fatal("no Save")
	}
	for _, label := range []string{locales.DetailWrapBody(), locales.DetailCopyBody(), locales.DetailCopyPartText()} {
		if _, ok := f.tester.AccessNamed(label); ok {
			t.Fatalf("the part detail offers %q", label)
		}
	}
	// The dialog is 960 wide with a 700 tall content area.
	dialog, ok := f.tester.AccessByRole(ui.RoleDialog, "")
	if !ok || dialog.Bounds.W != 960 {
		t.Fatalf("dialog %+v", dialog.Bounds)
	}
	area, picture := f.imageRects()
	if area.H < 640 || area.H > 700 || area.W < 900 || picture.W != 40 || picture.H != 30 {
		t.Fatalf("image area %+v, picture %+v", area, picture)
	}
	// Ctrl+wheel zooms one step.
	x, y := area.X+area.W/2, area.Y+area.H/2
	f.tester.MoveTo(ui.Point{X: x, Y: y})
	f.tester.Wheel(ui.Point{X: x, Y: y}, 0, -100, false, ui.Ctrl)
	f.settle()
	if detail.image.scale != 1+logic.ImageScaleStep {
		t.Fatalf("scale %v after one Ctrl+wheel notch", detail.image.scale)
	}
	// The context menu zooms, resets, and saves the part.
	f.tester.RightClickAt(ui.Point{X: x, Y: y})
	f.settle()
	for _, label := range []string{locales.DetailImageZoomIn(), locales.DetailImageZoomOut(), locales.DetailImageReset(), locales.CommonSave()} {
		if item, ok := menutest.Item(f.tester, label); !ok || item.Disabled {
			t.Fatalf("menu item %q: %+v, %v", label, item, ok)
		}
	}
	if err := menutest.Choose(f.tester, f.settle, locales.CommonSave()); err != nil {
		t.Fatal(err)
	}
	if len(f.saved) != 1 || f.saved[0].Body != parts[1].value || !slices.Equal(f.pickedNames(), []string{"me.png"}) {
		t.Fatalf("saved %d, suggested %q", len(f.saved), f.pickedNames())
	}
	// Hex shows the same bytes.
	f.click(locales.DetailHex())
	if detail.tab != partTabHex || detail.hex.body != parts[1].value {
		t.Fatal("Hex does not show the part's bytes")
	}
}

func TestPartDetailShowsABinaryPart(t *testing.T) {
	f, detail, parts := uploadFixture(t)
	f.openPart("archive")
	if detail.tab != partTabHex || detail.hex.body != parts[3].value || !detail.hex.binary {
		t.Fatal("binary part is not in Hex")
	}
	f.has("50 4B 03 04 00 FF")
	f.lacks(locales.DetailPreview())
	// Select bytes, copy them, and export them.
	detail.hex.anchor, detail.hex.focus, detail.hex.hasChoice = 0, 1, true
	f.settle()
	row, _ := f.tester.Find("50 4B 03 04 00 FF")
	f.tester.RightClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	f.settle()
	if err := menutest.Choose(f.tester, f.settle, locales.DetailHexCopyHex()); err != nil {
		t.Fatal(err)
	}
	if f.tester.Clipboard() != "50 4B" {
		t.Fatalf("copied %q", f.tester.Clipboard())
	}
	f.tester.RightClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	f.settle()
	if err := menutest.Choose(f.tester, f.settle, locales.DetailHexExport()); err != nil {
		t.Fatal(err)
	}
	f.click(locales.DetailSavePart())
	if names := f.pickedNames(); !slices.Equal(names, []string{"multipart-selection.bin", "archive.zip"}) {
		t.Fatalf("suggested %q", names)
	}
	if len(f.saved) != 2 || f.saved[0].Body != "PK" || f.saved[1].Body != parts[3].value {
		t.Fatalf("saved %+v", f.saved)
	}
}

func TestPartDetailOfACorruptImage(t *testing.T) {
	f, detail, parts := uploadFixture(t)
	f.openPart("photo")
	if detail.tab != partTabImage || !detail.image.failed {
		t.Fatal("corrupt image did not fail to decode")
	}
	f.has(locales.DetailImagePreviewFailed())
	f.click(locales.DetailHex())
	if detail.hex.body != parts[2].value {
		t.Fatal("Hex lost the corrupt image's bytes")
	}
	f.click(locales.DetailSavePart())
	if names := f.pickedNames(); !slices.Equal(names, []string{"photo.JPG"}) || f.saved[0].Body != parts[2].value {
		t.Fatalf("suggested %q", names)
	}
}

func TestPartDetailShowsATextFile(t *testing.T) {
	text := strings.Repeat("a line of the uploaded notes\n", 20*1024/29+1)
	body := multipartBody(
		formPart{disposition: `name="notes"; filename="notes.txt"`, contentType: "text/plain", value: text},
		formPart{disposition: `name="blank"; filename="empty.txt"`, contentType: "text/plain"},
	)
	f := requestBodyFixture(t, multipartType, body, true)
	f.tester.Resize(1600, 1000)
	f.settle()
	f.lacks(locales.DetailFormValuesShortened())
	f.openPart("notes")
	detail := f.panel.requestBody.form.detail
	if detail.tab != partTabText || detail.text.Text() != text {
		t.Fatalf("tab %q, text of %d bytes, want %d", detail.tab, len(detail.text.Text()), len(text))
	}
	for _, label := range []string{locales.DetailPartText(), locales.DetailHex(), "notes.txt", "text/plain", logic.FormatFileSize(int64(len(text)))} {
		f.has(label)
	}
	for _, label := range []string{locales.DetailWrapBody(), locales.DetailCopyPartText(), locales.DetailSavePart()} {
		if info, ok := f.tester.AccessNamed(label); !ok || info.Disabled {
			t.Fatalf("%q missing or disabled", label)
		}
	}
	f.click(locales.DetailWrapBody())
	if !detail.wrap.On() {
		t.Fatal("Wrap did not turn on")
	}
	f.click(locales.DetailCopyPartText())
	if f.tester.Clipboard() != text {
		t.Fatalf("copied %d bytes, want the whole %d", len(f.tester.Clipboard()), len(text))
	}
	f.click(locales.DetailSavePart())
	if names := f.pickedNames(); !slices.Equal(names, []string{"notes.txt"}) || len(f.saved) != 1 || f.saved[0].Body != text {
		t.Fatalf("suggested %q", names)
	}
	f.click(locales.DetailHex())
	if detail.tab != partTabHex || detail.hex.body != text || detail.hex.binary {
		t.Fatal("Hex does not show the text file's bytes")
	}
	f.tester.Key(0, ui.KeyEscape)
	f.tester.Advance(time.Second)
	f.settle()
	if detail.open.Peek() || detail.textReady || detail.text.Text() != "" || detail.hex.source != nil {
		t.Fatal("closing the text file kept its text")
	}
	// Wrap is off again on the next opening, and an empty file has nothing
	// to save.
	f.openPart("blank")
	if detail.wrap.On() || detail.tab != partTabText {
		t.Fatal("the next opening kept Wrap on")
	}
	if info, ok := f.tester.AccessNamed(locales.DetailSavePart()); !ok || !info.Disabled {
		t.Fatalf("Save of an empty file: %+v", info)
	}
}

func TestPartDetailWithoutFileName(t *testing.T) {
	body := multipartBody(formPart{disposition: `name="blob"`, contentType: "application/octet-stream", value: "\x00\xff"})
	f := requestBodyFixture(t, multipartType, body, true)
	f.openPart("blob")
	f.click(locales.DetailSavePart())
	if names := f.pickedNames(); !slices.Equal(names, []string{"multipart-part.bin"}) || f.saved[0].Body != "\x00\xff" {
		t.Fatalf("suggested %q", names)
	}
}

func TestPartDetailActionsWaitForItsSave(t *testing.T) {
	f, detail, _ := uploadFixture(t)
	f.openPart("avatar")
	// A Save of the part is in progress.
	detail.saving.Set(true)
	f.settle()
	if info, ok := f.tester.AccessNamed(locales.DetailSavePart()); !ok || !info.Disabled {
		t.Fatalf("Save during a save: %+v", info)
	}
	area, _ := f.imageRects()
	f.tester.RightClickAt(ui.Point{X: area.X + area.W/2, Y: area.Y + area.H/2})
	f.settle()
	if item, ok := menutest.Item(f.tester, locales.CommonSave()); !ok || !item.Disabled {
		t.Fatalf("menu Save during a save: %+v", item)
	}
	menutest.Close(f.tester, f.settle)
	f.click(locales.DetailHex())
	detail.hex.anchor, detail.hex.focus, detail.hex.hasChoice = 0, 1, true
	f.settle()
	row, ok := f.tester.Find("00000")
	if !ok {
		t.Fatalf("no hex row: tab %q, texts %v", detail.tab, f.tester.Texts())
	}
	f.tester.RightClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	f.settle()
	if item, ok := menutest.Item(f.tester, locales.DetailHexExport()); !ok || !item.Disabled {
		t.Fatalf("Export during a save: %+v", item)
	}
	menutest.Close(f.tester, f.settle)
	detail.saving.Set(false)
	f.settle()
	if info, _ := f.tester.AccessNamed(locales.DetailSavePart()); info.Disabled {
		t.Fatal("Save stays disabled after the save")
	}
}

func TestPartDetailClosesWhenTheSelectionChanges(t *testing.T) {
	f, detail, _ := uploadFixture(t)
	f.openPart("avatar")
	if detail.image.image.bitmap == nil {
		t.Fatal("no decoded image")
	}
	entry := httpEntry()
	entry.ID = 2
	entry.Request.HeaderFields = []logic.HeaderField{{Name: "Content-Type", Value: "text/plain"}}
	f.data.entry, f.data.body = entry, &proxyservice.TrafficBodyView{RequestBody: "next"}
	f.data.publish()
	f.settle()
	if detail.open.Peek() || detail.value != "" || detail.image.body != "" || detail.image.image.bitmap != nil || detail.hex.source != nil {
		t.Fatal("the part detail outlived its entry")
	}
	f.lacks(locales.DetailMultipartPart())
	// Closing the dialog releases the part too.
	f.data.entry, f.data.body = httpEntry(), &proxyservice.TrafficBodyView{RequestBody: multipartBody(uploadParts(t)...), RequestBodyBinary: true}
	f.data.entry.Request.HeaderFields = []logic.HeaderField{{Name: "Content-Type", Value: multipartType}}
	f.data.publish()
	f.settle()
	f.openPart("archive")
	if detail.hex.source == nil {
		t.Fatal("no hex source")
	}
	f.tester.Key(0, ui.KeyEscape)
	f.tester.Advance(time.Second)
	f.settle()
	if detail.open.Peek() || detail.value != "" || detail.hex.source != nil {
		t.Fatal("closing the part detail kept its bytes")
	}
}

func TestRenderFormBodyModes(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dark=%v", language, dark), func(t *testing.T) {
				f := requestBodyFixture(t, "application/x-www-form-urlencoded; charset=utf-8", "user=alice&password=p%40ss+word&remember=&tag=a&Tag=b", false)
				i18n.SetLocaleFunc(func() string { return language })
				f.tester.SetLocale(language)
				f.tester.Resize(1200, 760)
				f.setDark(dark)
				rendertest.SettleTheme(f.tester)
				f.settle()
				f.has(locales.DetailForm())
				rendertest.Shoot(t, f.tester, fmt.Sprintf("form-body-%s-dark-%v", language, dark))

				// Every value kind, and the notice of a body cut before its
				// closing boundary.
				parts := append(uploadParts(t), formPart{disposition: `name="blob"`, value: "\x00\xff\x01"})
				body := strings.TrimSuffix(multipartBody(parts...), "--"+testBoundary+"--\r\n") +
					"--" + testBoundary + "\r\nContent-Disposition: form-data; name=\"comment\"\r\n\r\ncut short"
				entry := httpEntry()
				entry.ID, entry.Method = 2, "POST"
				entry.Request.HeaderFields = []logic.HeaderField{{Name: "Content-Type", Value: multipartType}}
				f.data.entry, f.data.body = entry, &proxyservice.TrafficBodyView{RequestBody: body, RequestBodyBinary: true}
				f.data.publish()
				f.settle()
				f.has(locales.DetailMultipartTruncated())
				f.has(locales.DetailMultipartNoFileName())
				rendertest.Shoot(t, f.tester, fmt.Sprintf("multipart-body-%s-dark-%v", language, dark))

				f.openPart("avatar")
				f.has(locales.DetailMultipartPart())
				rendertest.Shoot(t, f.tester, fmt.Sprintf("multipart-part-image-%s-dark-%v", language, dark))
				f.click(locales.DetailHex())
				detail := f.panel.requestBody.form.detail
				// Close the dialog with the PNG signature highlighted.
				offset, ok := f.tester.Find("00000")
				if !ok {
					t.Fatal("missing first hex row")
				}
				char := offset.W / 5
				layout := logic.NewHexLayout(detail.hex.width, char, detail.hex.source.Len(), hexGutter)
				x, y := offset.X+layout.HexStart+char, offset.Y+offset.H/2
				f.tester.Drag(ui.Point{X: x, Y: y}, ui.Point{X: x + 7*3*char, Y: y})
				f.settle()
				if start, end, selected := detail.hex.SelectionRange(); !selected || start != 0 || end != 8 {
					t.Fatalf("expected PNG signature, got [%d, %d)", start, end)
				}
				rendertest.Shoot(t, f.tester, fmt.Sprintf("multipart-part-hex-%s-dark-%v", language, dark))
				f.tester.Key(0, ui.KeyEscape)
				f.tester.Advance(time.Second)
				f.settle()
				f.openPart("notes")
				if detail.tab != partTabText {
					t.Fatal("the text file did not open on Text")
				}
				rendertest.Shoot(t, f.tester, fmt.Sprintf("multipart-part-text-%s-dark-%v", language, dark))
			})
		}
	}
}
