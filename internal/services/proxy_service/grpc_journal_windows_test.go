package proxyservice

import (
	"os"
	"testing"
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
