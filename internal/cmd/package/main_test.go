package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopOnlyInstaller(t *testing.T) {
	dir := t.TempDir()
	const original = "if [ -z \"$lib\" ]; then\n\t\t\tgrep -qF libgtk-3.so.0 \"$work/libs\" || return 0\n\t\t\tfail \"$app_name needs GTK 4.14 or later\"\n\t\tfi\n"
	a, b, stale := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "stale")
	sums := filepath.Join(dir, "SHA256SUMS")
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	manifest := func(script string) string {
		return fmt.Sprintf("other  archive.tar.gz\n%x  install.sh\n", sha256.Sum256([]byte(script)))
	}
	write(a, original)
	write(b, original)
	write(stale, "unrelated")
	write(sums, manifest(original))
	if err := prepare(dir, []string{stale}); err == nil {
		t.Fatal("accepted mismatched installer")
	}
	for range 2 {
		if err := prepare(dir, []string{a, b, stale}); err != nil {
			t.Fatal(err)
		}
		script := read(a)
		if script != read(b) || strings.Contains(script, "return 0") || !strings.Contains(script, "GTK 4.14") || read(stale) != "unrelated" || read(sums) != manifest(script) {
			t.Fatal("unexpected script, checksum or stale build change")
		}
	}
	if _, err := desktopInstaller("different GTK policy"); err == nil {
		t.Fatal("unreviewed template change")
	}
}
