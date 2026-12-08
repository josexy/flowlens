package logic

import (
	"slices"
	"strings"
	"testing"
)

func TestClassifyBody(t *testing.T) {
	for _, test := range []struct {
		contentType string
		binary      bool
		want        BodyCategory
	}{
		{"application/json; charset=utf-8", false, BodyJSON}, {"application/problem+json", false, BodyJSON},
		{"image/svg+xml", false, BodySVG}, {"image/png", true, BodyImage}, {"application/xml", false, BodyXML},
		{"TEXT/HTML", false, BodyHTML}, {"application/javascript", false, BodyJS}, {"text/css", false, BodyCSS},
		{"text/plain", false, BodyText}, {"application/octet-stream", true, BodyBinary}, {"", false, BodyText},
		{"", true, BodyBinary},
	} {
		if got := ClassifyBody(test.contentType, test.binary); got != test.want {
			t.Errorf("%q: %s", test.contentType, got)
		}
	}
}

func TestBodyTabs(t *testing.T) {
	check := func(contentType string, binary bool, body string, sse bool, want ...BodyTab) {
		t.Helper()
		if got := BodyTabs(contentType, binary, body, sse); !slices.Equal(got, want) {
			t.Fatalf("%q: %v", contentType, got)
		}
	}
	check("application/json", false, "{}", false, BodyTabFormatted, BodyTabRaw, BodyTabHex)
	check("image/png", true, "\x89PNG", false, BodyTabImage, BodyTabHex)
	check("application/octet-stream", true, "\x00\xff", false, BodyTabHex)
	check("text/plain", true, "caf\xe9", false, BodyTabHex)
	check("application/json", true, "\xff", false, BodyTabHex)
	check("application/octet-stream", false, "readable text", false, BodyTabRaw, BodyTabHex)
	check("image/png", false, "readable text", false, BodyTabImage, BodyTabRaw, BodyTabHex)
	check("image/svg+xml", false, "<svg/>", false, BodyTabFormatted, BodyTabImage, BodyTabRaw, BodyTabHex)
	check("text/event-stream", false, "", true, BodyTabRaw, BodyTabSSE, BodyTabHex)
	check("text/event-stream", false, "", false, BodyTabRaw, BodyTabHex)
	check("text/event-stream", true, "\xff", true, BodyTabSSE, BodyTabHex)
	check("text/plain", false, "", false, BodyTabRaw, BodyTabHex)
	check("application/json", false, strings.Repeat("x", LargeTextThreshold-1), false, BodyTabFormatted, BodyTabRaw, BodyTabHex)
	check("application/json", false, strings.Repeat("x", LargeTextThreshold), false, BodyTabRaw, BodyTabHex)
}

func TestFormBodyTabs(t *testing.T) {
	check := func(contentType string, binary bool, want ...BodyTab) {
		t.Helper()
		if got := BodyTabs(contentType, binary, "a=1", true); !slices.Equal(got, want) {
			t.Fatalf("%q binary=%v: %v, want %v", contentType, binary, got, want)
		}
	}
	check("application/x-www-form-urlencoded; charset=utf-8", false, BodyTabForm, BodyTabRaw, BodyTabHex)
	check("Application/X-WWW-Form-Urlencoded", false, BodyTabForm, BodyTabRaw, BodyTabHex)
	check("application/x-www-form-urlencoded", true, BodyTabHex)
	check("multipart/form-data; boundary=x", true, BodyTabMultipart, BodyTabHex)
	check("multipart/form-data; boundary=x", false, BodyTabMultipart, BodyTabRaw, BodyTabHex)
	check("multipart/mixed; boundary=x", true, BodyTabHex)
	// The display order puts every mode in its place, even ones form bodies
	// never combine in practice.
	order := []BodyTab{BodyTabFormatted, BodyTabForm, BodyTabMultipart, BodyTabImage, BodyTabRaw, BodyTabSSE, BodyTabHex}
	for _, tabs := range [][]BodyTab{
		BodyTabs("application/x-www-form-urlencoded", false, "a=1", true),
		BodyTabs("multipart/form-data", false, "x", true),
		BodyTabs("image/svg+xml", false, "<svg/>", true),
		BodyTabs("text/event-stream", false, "", true),
	} {
		last := -1
		for _, tab := range tabs {
			index := slices.Index(order, tab)
			if index <= last {
				t.Fatalf("%v out of display order", tabs)
			}
			last = index
		}
	}
}

func TestNextBodyTabForForms(t *testing.T) {
	form := BodyTabs("application/x-www-form-urlencoded", false, "a=1", false)
	multipart := BodyTabs("multipart/form-data; boundary=x", true, "x", false)
	text := []BodyTab{BodyTabRaw, BodyTabHex}
	if got := NextBodyTab(BodyTabRaw, form, text); got != BodyTabForm {
		t.Fatalf("form default %v", got)
	}
	if got := NextBodyTab(BodyTabRaw, form, nil); got != BodyTabForm {
		t.Fatalf("first form default %v", got)
	}
	if got := NextBodyTab(BodyTabHex, multipart, text); got != BodyTabMultipart {
		t.Fatalf("multipart default %v", got)
	}
	// A view chosen for one form body stays for the next.
	if got := NextBodyTab(BodyTabRaw, form, form); got != BodyTabRaw {
		t.Fatalf("chosen Raw replaced by %v", got)
	}
	if got := NextBodyTab(BodyTabHex, multipart, multipart); got != BodyTabHex {
		t.Fatalf("chosen Hex replaced by %v", got)
	}
	// Leaving a form body falls back to an applicable view.
	if got := NextBodyTab(BodyTabForm, text, form); got != BodyTabRaw {
		t.Fatalf("fallback %v", got)
	}
	if got := NextBodyTab(BodyTabMultipart, []BodyTab{BodyTabImage, BodyTabHex}, multipart); got != BodyTabImage {
		t.Fatalf("image after multipart %v", got)
	}
	// Image and SSE keep their priority.
	if got := NextBodyTab(BodyTabForm, []BodyTab{BodyTabRaw, BodyTabSSE, BodyTabHex}, form); got != BodyTabSSE {
		t.Fatalf("SSE after form %v", got)
	}
}

func TestNextBodyTab(t *testing.T) {
	sse := []BodyTab{BodyTabRaw, BodyTabSSE, BodyTabHex}
	raw := []BodyTab{BodyTabRaw, BodyTabHex}
	if NextBodyTab(BodyTabRaw, sse, nil) != BodyTabSSE {
		t.Fatal("default to SSE")
	}
	if NextBodyTab(BodyTabRaw, sse, sse) != BodyTabRaw {
		t.Fatal("manual choice")
	}
	if NextBodyTab(BodyTabSSE, raw, sse) != BodyTabRaw {
		t.Fatal("fallback")
	}
	image := []BodyTab{BodyTabImage, BodyTabHex}
	if NextBodyTab(BodyTabRaw, image, raw) != BodyTabImage {
		t.Fatal("image default")
	}
	if NextBodyTab(BodyTabRaw, image, image) != BodyTabImage {
		t.Fatal("stale Raw choice must fall back to the image")
	}
	if NextBodyTab(BodyTabRaw, []BodyTab{BodyTabHex}, raw) != BodyTabHex {
		t.Fatal("binary must fall back to Hex")
	}
	if NextBodyTab(BodyTabHex, raw, []BodyTab{BodyTabHex}) != BodyTabHex {
		t.Fatal("returning to text must preserve an applicable choice")
	}
}

func TestFormatBody(t *testing.T) {
	if got := FormatBody(`{"b":1,"a":[2]}`, BodyJSON); got != "{\n  \"b\": 1,\n  \"a\": [\n    2\n  ]\n}" {
		t.Fatal(got)
	}
	if got := FormatBody("not json", BodyJSON); got != "not json" {
		t.Fatal(got)
	}
	if got := FormatBody("<a/>", BodyXML); got != "<a/>" {
		t.Fatal(got)
	}
}

func TestImageHelpers(t *testing.T) {
	if ClampImageScale(9) != ImageScaleMax || ClampImageScale(0.01) != ImageScaleMin || ClampImageScale(1.234) != 1.23 {
		t.Fatal("clamp")
	}
	for contentType, want := range map[string]string{"image/png; x=1": "PNG", "image/x-custom+zip": "X-CUSTOM", "text/plain": ""} {
		if got := ImageFormatLabel(contentType); got != want {
			t.Errorf("%q: %q", contentType, got)
		}
	}
}

func TestInferBodyFilename(t *testing.T) {
	for _, test := range []struct {
		path, contentType string
		category          BodyCategory
		want              string
	}{
		{"/a/report.json?x=1#h", "application/json", BodyJSON, "report.json"},
		{"/a/report", "application/json", BodyJSON, "report.json"},
		{"/a/data.txt", "application/json", BodyJSON, "data.json"},
		{"/", "image/png", BodyImage, "body.png"},
		{"/favicon", "image/x-icon", BodyImage, "favicon.ico"},
		{"/", "image/vnd.microsoft.icon", BodyImage, "body.ico"},
		{"/favicon.ico", "image/x-icon", BodyImage, "favicon.ico"},
		{"/a<b>:c.", "text/plain", BodyText, "a-b--c.txt"},
		{"/x.bin", "application/unknown", BodyBinary, "x.bin"},
		{"", "application/octet-stream", BodyBinary, "body.bin"},
		{"/page.htm", "text/html", BodyHTML, "page.htm"},
	} {
		if got := InferBodyFilename(test.path, test.contentType, test.category, "body"); got != test.want {
			t.Errorf("%q: %q", test.path, got)
		}
	}
}
