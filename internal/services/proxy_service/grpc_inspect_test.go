package proxyservice

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
)

func TestGRPCInspectionFromBodies(t *testing.T) {
	s := newSpillTestService(t)
	req := bytes.Repeat(grpcFrame("a"), 600)
	rsp := append(grpcFrame("x"), grpcFrame("y")...)
	sides := captureRPC(t, s, req, rsp)
	for _, r := range []io.Reader{sides[0], sides[1]} {
		if _, err := io.ReadFull(r, make([]byte, 6)); err != nil {
			t.Fatal(err)
		}
	}
	drainRPC(t, sides)
	flushRPCHistory(t, s)
	bin, idx := savedRPCPaths(t, s)
	requireOnlyHistoryPair(t, bin, idx)
	verify := func(snap *GRPCSnapshot) {
		defer snap.Close()
		if snap.Count != [2]uint64{600, 2} {
			t.Fatal(snap.GRPCInfo)
		}
		page, err := snap.Rows(t.Context(), grpcwire.Request, 0)
		if err != nil || len(page) != GRPCPageSize {
			t.Fatal(len(page), err)
		}
		replies, err := snap.Rows(t.Context(), grpcwire.Response, 0)
		if err != nil || len(replies) != 2 || replies[0].Position != 1 {
			t.Fatal(replies, err)
		}
		late, err := snap.Rows(t.Context(), grpcwire.Request, 599)
		if err != nil || len(late) != 1 || late[0].Position != 600 {
			t.Fatal(late, err)
		}
		for _, f := range []grpcwire.Frame{late[0].Frame, replies[1].Frame, page[0].Frame, replies[0].Frame, late[0].Frame} {
			got, err := snap.ReadFrame(t.Context(), f)
			data := [][]byte{req, rsp}[f.Direction]
			if err != nil || !bytes.Equal(got, data[f.Offset:f.End()]) {
				t.Fatal(err, got, f)
			}
			var exported bytes.Buffer
			if err := snap.WriteFrame(t.Context(), f, &exported); err != nil || !bytes.Equal(exported.Bytes(), got) {
				t.Fatal(err)
			}
		}
		bad := page[0].Frame
		bad.Compressed = true
		if _, err := snap.ReadFrame(t.Context(), bad); err == nil {
			t.Fatal("prefix mismatch")
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := snap.ReadFrame(ctx, page[0].Frame); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		snap.Close()
		if _, err := snap.Rows(t.Context(), grpcwire.Request, 0); err == nil {
			t.Fatal("read after close")
		}
	}
	live, err := s.InspectGRPC(t.Context(), 1, s.GetTrafficExportGeneration())
	if err != nil {
		t.Fatal(err)
	}
	verify(live)
	verify(reopenRPC(t, s))
}

func TestGRPCDirectionalMissingVersusEmpty(t *testing.T) {
	g := &GRPCSnapshot{Entry: &TrafficEntry{Request: &HTTPMessage{HeaderFields: []HTTPHeaderField{{"content-type", "application/grpc"}}}}, source: &grpcPayload{
		side: func(ctx context.Context, d grpcwire.Direction, from uint64, read grpcReadSide) error {
			return read(bytes.NewReader(nil), 0, d == grpcwire.Response)
		}}}
	if err := g.rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if g.Unavailable != [2]bool{false, true} || g.Total() != 0 {
		t.Fatal(g)
	}
}

func TestGRPCLocalHistoryLifetime(t *testing.T) {
	for _, op := range []string{"cache", "discard", "restart", "delete", "clear", "cache-and-history"} {
		t.Run(op, func(t *testing.T) {
			s := newSpillTestService(t)
			drainRPC(t, captureRPC(t, s, grpcFrame(""), grpcFrame("")))
			path, _ := savedRPCPaths(t, s)
			flushRPCHistory(t, s)
			var err error
			switch op {
			case "cache":
				_, err = s.ClearCacheFiles()
			case "discard":
				err = s.RestartCapture(false)
			case "restart":
				err = s.RestartCapture(true)
			case "delete":
				s.DeleteTraffic([]uint64{1})
				err = s.flushHistoryToDisk(true)
			case "clear":
				err = s.ClearTraffic()
			case "cache-and-history":
				s.SetHistoryCleaner(&testHistoryCleaner{})
				_, err = s.ClearCacheAndHistory()
			}
			if err != nil {
				t.Fatal(err)
			}
			_, err = os.Stat(path)
			if (err == nil) != (op == "cache" || op == "restart") {
				t.Fatal(err)
			}
		})
	}
}
