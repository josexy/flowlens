package proxyservice

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
)

// Run separately to keep the ordinary headless and race suites lightweight.
func TestGRPCMillionMessages(t *testing.T) {
	if os.Getenv("FLOWLENS_GRPC_STRESS") == "" {
		t.Skip("set FLOWLENS_GRPC_STRESS to measure long RPCs")
	}
	s := newSpillTestService(t)
	const each = 500000
	const large = 18 << 20
	request := bytes.Repeat(grpcFrame(""), each)
	response := make([]byte, each*5+5+large)
	binary.BigEndian.PutUint32(response[each*5+1:], large)
	_, _ = rand.NewChaCha8([32]byte{7}).Read(response[each*5+5:])
	want := sha256.Sum256(response[each*5:])
	readers := captureRPC(t, s, request, response)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	for range each / 500 {
		for _, r := range readers {
			if _, err := io.CopyN(io.Discard, r, 2500); err != nil {
				t.Fatal(err)
			}
		}
	}
	drainRPC(t, readers)
	snap := s.grpcCapture.snapshot(1)
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(readers)
	if snap == nil || snap.Total() != 1000001 || snap.Degraded {
		t.Fatalf("million-message capture: %+v", snap)
	}
	t.Logf("capture %s, heap delta %d B", time.Since(start), int64(after.HeapAlloc)-int64(before.HeapAlloc))
	start = time.Now()
	flushRPCHistory(t, s)
	bin, idx := savedRPCPaths(t, s)
	requireOnlyHistoryPair(t, bin, idx)
	for _, path := range []string{bin, idx} {
		stat, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s %d B", filepath.Ext(path), stat.Size())
	}
	t.Logf("save %s", time.Since(start))
	s.grpcCapture.reset()
	start = time.Now()
	saved := reopenRPC(t, s)
	t.Logf("verified reopen %s", time.Since(start))
	if saved.Count != snap.Count || saved.Bytes != snap.Bytes || saved.Match.Ref.SetID != "" {
		t.Fatal("message boundaries changed", saved.GRPCInfo)
	}
	readLast := func(g *GRPCSnapshot) {
		start := time.Now()
		rows, err := g.Rows(t.Context(), grpcwire.Response, each)
		if err != nil || len(rows) != 1 {
			t.Fatal(err)
		}
		if _, err := g.ReadFrame(t.Context(), rows[0].Frame); !errors.Is(err, grpcwire.ErrTooLarge) {
			t.Fatal(err)
		}
		h := sha256.New()
		if err := g.WriteFrame(t.Context(), rows[0].Frame, h); err != nil || !bytes.Equal(want[:], h.Sum(nil)) {
			t.Fatal("late export", err)
		}
		t.Logf("first late access including export %s", time.Since(start))
	}
	readLast(saved)
	saved.Close()
	isolated := t.TempDir()
	for _, path := range []string{bin, idx} {
		src, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		dst, err := os.Create(filepath.Join(isolated, filepath.Base(path)))
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(dst, src)
		dst.Close()
		src.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	start = time.Now()
	moved := openSavedRPC(t, isolated, s.CurrentHistoryKey())
	t.Logf("reconstruct %s", time.Since(start))
	if moved.Match.Ref.SetID != "" || moved.Count != saved.Count {
		t.Fatal(moved)
	}
	readLast(moved)
}
