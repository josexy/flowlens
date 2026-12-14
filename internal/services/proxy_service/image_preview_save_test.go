package proxyservice

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveBodyToFile(t *testing.T) {
	t.Parallel()
	binary := make([]byte, 256)
	for i := range binary {
		binary[i] = byte(i)
	}
	for _, tc := range []struct {
		name, contentType, path, wantPath, body string
	}{
		{"binary", "application/octet-stream", "payload", "payload.bin", string(binary)},
		{"existing extension", "application/octet-stream", "body.bin", "body.bin", "\x00A\xff"},
		{"text", "text/plain", "note", "note.txt", "plain text body"},
		{"whitespace", "text/plain", "spaces.txt", "spaces.txt", "   \n\t  "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			err := (&ProxyService{}).SaveBodyToFile(SaveBodyToFileRequest{
				Path: filepath.Join(dir, tc.path), ContentType: tc.contentType, Body: tc.body,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := readTestFile(t, filepath.Join(dir, tc.wantPath)); string(got) != tc.body {
				t.Fatalf("saved %q, want %q", got, tc.body)
			}
		})
	}
}

func TestSaveBodyToFileRejectsMissingInput(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "body.bin")
	svc := &ProxyService{}
	if err := svc.SaveBodyToFile(SaveBodyToFileRequest{Path: path, ContentType: "application/octet-stream"}); err == nil {
		t.Fatal("empty body accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("empty body created a file: %v", err)
	}
	if err := svc.SaveBodyToFile(SaveBodyToFileRequest{Path: "  ", Body: "content"}); err == nil {
		t.Fatal("blank path accepted")
	}
}

func TestNormalizeBodyToFileSavePathAppendsDefaultExtensionWhenMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, tc := range []struct {
		contentType, path, want string
	}{
		{"application/json", "payload-json", "payload-json.json"},
		{"application/xml", "payload-xml", "payload-xml.xml"},
		{"text/html", "payload-html", "payload-html.html"},
		{"text/plain", "payload-text", "payload-text.txt"},
		{"image/png", "preview", "preview.png"},
		{"image/png", "preview.jpeg", "preview.jpeg"},
		{"application/octet-stream", "payload", "payload.bin"},
		{"application/pdf", "document", "document.bin"},
	} {
		got := normalizeBodyToFileSavePath(tc.contentType, filepath.Join(dir, tc.path))
		if want := filepath.Join(dir, tc.want); got != want {
			t.Errorf("%s: got %q, want %q", tc.contentType, got, want)
		}
	}
}
