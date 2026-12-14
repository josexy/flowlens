package proxyservice

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/josexy/flowlens/internal/pkg/fs"
)

func TestGRPCJournalOpenHandleRetry(t *testing.T) {
	j := newGRPCJournal(t.TempDir())
	if _, err := j.write([]byte("test")); err != nil {
		t.Fatal(err)
	}
	path := j.file.Name()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	g := grpcCapture{journal: j}
	g.reset()
	f.Close()
	g.reset()
	if _, err := os.Stat(path); !os.IsNotExist(err) || len(g.pendingRemoval) > 0 {
		t.Fatal(err, g.pendingRemoval)
	}
}

func TestGRPCHistoryLockedIndexRetry(t *testing.T) {
	s := newSpillTestService(t)
	drainRPC(t, captureRPC(t, s, grpcFrame("send"), bytes.Repeat(grpcFrame("reply"), 300)))
	flushRPCHistory(t, s)
	snap := reopenRPC(t, s)
	base, err := fs.GetBaseStorageDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := clearUnusedGRPCCaches(base); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(base, grpcReaderCache, "*", "index.pages"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	snap.Close()
	f.Close()
	if err := clearUnusedGRPCCaches(base); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(files[0])); !os.IsNotExist(err) {
		t.Fatal("closed reader left a stale journal", err)
	}
}
