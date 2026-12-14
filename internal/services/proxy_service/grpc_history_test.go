package proxyservice

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/josexy/flowlens/internal/pkg/fs"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
)

func flushRPCHistory(t *testing.T, s *ProxyService) {
	t.Helper()
	if err := s.flushHistoryToDisk(true); err != nil {
		t.Fatal(err)
	}
}

func savedRPCPaths(t *testing.T, s *ProxyService) (string, string) {
	t.Helper()
	dir, err := getHistoryStoragePath()
	if err != nil {
		t.Fatal(err)
	}
	key := s.CurrentHistoryKey()
	return filepath.Join(dir, fs.GetHBinFileName(key)), filepath.Join(dir, fs.GetHIdxFileName(key))
}

func reopenRPC(t *testing.T, s *ProxyService) *GRPCSnapshot {
	t.Helper()
	_, idx := savedRPCPaths(t, s)
	return openSavedRPC(t, filepath.Dir(idx), s.CurrentHistoryKey())
}

func openSavedRPC(t *testing.T, dir, key string) *GRPCSnapshot {
	t.Helper()
	offsets := readTestFile(t, filepath.Join(dir, fs.GetHIdxFileName(key)))
	if len(offsets) < 20 {
		t.Fatalf("short history index: %d bytes", len(offsets))
	}
	head, body := binary.BigEndian.Uint32(offsets[12:]), binary.BigEndian.Uint32(offsets[16:])
	snap, err := OpenGRPCHistory(t.Context(), dir, key, 1, head, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(snap.Close)
	return snap
}

func requireOnlyHistoryPair(t *testing.T, bin, idx string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(bin))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Name() != filepath.Base(bin) || entries[1].Name() != filepath.Base(idx) {
		t.Fatalf("history directory contains %v, want only %s and %s", entries, filepath.Base(bin), filepath.Base(idx))
	}
}

func TestGRPCHistoryGoldenPairAndSpill(t *testing.T) {
	s := newSpillTestService(t)
	sides := captureRPC(t, s, bytes.Repeat(grpcFrame("abc"), 300), grpcFrame("reply"))
	drainRPC(t, sides)
	bin, idx := savedRPCPaths(t, s)
	// The ordinary v3 writer is the byte oracle for an identical capture.
	tracks := s.grpcCapture.calls
	s.grpcCapture.calls = nil
	flushRPCHistory(t, s)
	requireOnlyHistoryPair(t, bin, idx)
	data, index := readTestFile(t, bin), readTestFile(t, idx)
	s.grpcCapture.calls = tracks
	flushRPCHistory(t, s)
	assertTestFileEquals(t, bin, data)
	assertTestFileEquals(t, idx, index)
	check := func() {
		requireOnlyHistoryPair(t, bin, idx)
		snap := reopenRPC(t, s)
		defer snap.Close()
		if snap.Count != [2]uint64{300, 1} || snap.Match.Ref.SetID != "" {
			t.Fatal(snap.GRPCInfo)
		}
	}
	check()
	addSettledEntries(t, s, captureMemoryWindow+1)
	spillAll(s)
	flushRPCHistory(t, s)
	check()
}

func TestGRPCPairRollback(t *testing.T) {
	s := newSpillTestService(t)
	sides := captureRPC(t, s, bytes.Repeat(grpcFrame("abc"), 8), grpcFrame("reply"))
	bin, idx := savedRPCPaths(t, s)
	advance := func() {
		if _, err := io.ReadFull(sides[0], make([]byte, 8)); err != nil {
			t.Fatal(err)
		}
	}
	advance()
	flushRPCHistory(t, s)
	oldBin, oldIdx := readTestFile(t, bin), readTestFile(t, idx)
	advance()
	fail := errors.New("injected")
	for _, stage := range []string{"before-commit", "backup", "install"} {
		s.historyFlushStageHook = func(now string) error {
			if now == stage {
				return fail
			}
			return nil
		}
		fired := false
		s.renameHistoryFile = func(src, dst string) error {
			if !fired && ((stage == "backup" && dst == idx+".bak") || (stage == "install" && dst == idx && strings.Contains(src, ".tmp-"))) {
				fired = true
				return fail
			}
			return os.Rename(src, dst)
		}
		if err := s.flushHistoryToDisk(true); err == nil {
			t.Fatal(stage)
		}
		assertTestFileEquals(t, bin, oldBin)
		assertTestFileEquals(t, idx, oldIdx)
		snap := reopenRPC(t, s)
		if snap.Total() != 1 {
			t.Fatal(stage, snap.GRPCInfo)
		}
		snap.Close()
	}
	s.renameHistoryFile = nil
	s.historyFlushStageHook = nil
	flushRPCHistory(t, s)
	requireOnlyHistoryPair(t, bin, idx)
	if snap := reopenRPC(t, s); snap.Total() != 2 {
		t.Fatal("retry did not include the next complete message", snap.GRPCInfo)
	}
}

func TestGRPCFreezeDuringPeriodicSave(t *testing.T) {
	s := newSpillTestService(t)
	frame := grpcFrame("hello")
	data := bytes.Repeat(frame, 900)
	readers := captureRPC(t, s, data, data)
	e, _ := s.trafficEntries.Get(1)
	partial := func(r io.Reader, n int) {
		if _, err := io.ReadFull(r, make([]byte, n)); err != nil {
			t.Fatal(err)
		}
	}
	partial(readers[0], 4)
	partial(readers[1], 10)
	cut := s.grpcCapture.snapshot(1)
	if cut.Total() != 1 || cut.Pending[0].Prefix != 4 || cut.Ended[0] {
		t.Fatal(cut)
	}
	flushRPCHistory(t, s)
	saved := reopenRPC(t, s)
	if saved.Count != cut.Count || saved.Pending[0].Prefix != 4 || saved.Bytes != cut.Bytes {
		t.Fatal("reconstructed an incomplete request as a message", saved.GRPCInfo)
	}
	saved.Close()
	partial(readers[0], 6)
	partial(readers[1], 10)
	if !s.historyDirty.Load() {
		t.Fatal("new bytes failed to dirty history")
	}
	verify := func(cut *GRPCSnapshot) {
		v, err := s.getTrafficBodyViewInner(1)
		if err != nil {
			t.Fatal(err)
		}
		defer v.closeReqBodyReaderSafely()
		defer v.closeRspBodyReaderSafely()
		cut.freeze(e, &v)
		if cut.Degraded {
			t.Fatal(cut)
		}
		for i, r := range []io.Reader{v.RequestBodyReader, v.ResponseBodyReader} {
			b, err := io.ReadAll(r)
			if err != nil || !bytes.Equal(b, data[:cut.Bytes[i]]) || cut.Count[i] != uint64(len(b)/10) {
				t.Fatal(i, len(b), cut.Bytes, err)
			}
		}
		for d, count := range cut.Count {
			var next uint64
			for start := uint64(0); start < count; start += grpcPageRows {
				rows, err := cut.Rows(t.Context(), grpcwire.Direction(d), start)
				if err != nil || len(rows) == 0 {
					t.Fatal(err)
				}
				for _, f := range rows {
					if f.Offset != next || f.End() > cut.Bytes[d] {
						t.Fatal(f, cut.Bytes)
					}
					next = f.End()
				}
			}
		}
	}
	verify(cut)
	if next := s.grpcCapture.snapshot(1); next.Count != [2]uint64{1, 2} {
		t.Fatal(next)
	}
	var wg sync.WaitGroup
	steps := make(chan struct{}, 2)
	for _, r := range readers {
		wg.Go(func() {
			for range steps {
				buf := make([]byte, 101)
				if _, err := r.Read(buf); err != nil && err != io.EOF {
					t.Error(err)
					return
				}
			}
			if _, err := io.Copy(io.Discard, r); err != nil {
				t.Error(err)
			}
			r.Close()
		})
	}
	for range 10 {
		for range 9 {
			steps <- struct{}{}
		}
		snap := s.grpcCapture.snapshot(1)
		steps <- struct{}{}
		flushRPCHistory(t, s)
		verify(snap)
	}
	close(steps)
	wg.Wait()
	final := s.grpcCapture.snapshot(1)
	if final.Total() != 1800 || !final.Ended[0] || !final.Ended[1] {
		t.Fatal(final)
	}
	verify(final)
	v := trafficBodyViewInner{RequestBodyReader: io.NopCloser(bytes.NewReader(data)), RequestBodySize: int64(len(data)), ResponseBodyUnavailable: true}
	final.freeze(e, &v)
	if !final.Degraded || !final.Unavailable[grpcwire.Response] || v.RequestBodySize != int64(len(data)) {
		t.Fatal(v)
	}
}
