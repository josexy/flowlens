package proxyservice

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/josexy/flowlens/internal/pkg/fs"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// Completed calls must be readable after their transport and writers exit.
// Exercise a page boundary, a partial page and both spooled directions.
func TestGRPCFinishedConversation(t *testing.T) {
	for _, code := range []codes.Code{codes.OK, codes.Internal, codes.Canceled} {
		t.Run(code.String(), func(t *testing.T) {
			s := newSpillTestService(t)
			_, set := rpcLibrary(t, s)
			endpoint, _ := startRPCServer(t, false, func(server *grpc.Server) {
				server.RegisterService(&grpc.ServiceDesc{ServiceName: "demo.Chat", HandlerType: (*interface{})(nil), Streams: []grpc.StreamDesc{{
					StreamName: "Watch", ServerStreams: true, Handler: func(_ any, stream grpc.ServerStream) error {
						var in wrapperspb.StringValue
						if err := stream.RecvMsg(&in); err != nil {
							return err
						}
						if err := stream.SendHeader(metadata.Pairs("x-initial", "yes")); err != nil {
							return err
						}
						for i := range 2*GRPCPageSize + 1 {
							if err := stream.SendMsg(wrapperspb.String(strings.Repeat("x", 64+i))); err != nil {
								return err
							}
						}
						if code == codes.Canceled {
							<-stream.Context().Done()
							return stream.Context().Err()
						}
						stream.SetTrailer(metadata.Pairs("x-end", "done"))
						return status.Error(code, "final")
					},
				}}}, s)
			})
			d := rpcTestDraft(endpoint, set, "Watch", strings.Repeat("s", 32000))
			c := startCall(t, s, d)
			var active *GRPCSnapshot
			if code == codes.Canceled {
				waitRPC(t, c, func(v GRPCState) bool { return v.Sequence == 2*GRPCPageSize+2 })
				var err error
				active, err = c.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer active.Close()
				c.Cancel()
			}
			waitCode(t, c, code)
			if len(c.State().Header) == 0 || code != codes.Canceled && len(c.State().Trailer) == 0 {
				t.Fatal("lost call metadata")
			}
			j := c.log.track.journal
			select {
			case <-j.done:
			default:
				t.Fatal("page writer survived terminal call")
			}
			if c.log.files != [2]*os.File{} || j.file != nil || j.pending != nil || j.writers != [2]*os.File{} {
				t.Fatal("terminal call retained writers or queue")
			}
			if c.cfg.JSON != "" || len(c.cfg.Metadata) != 0 || c.input != nil {
				t.Fatal("terminal call retained input")
			}
			if active != nil {
				rows, err := active.Rows(t.Context(), grpcwire.Response, GRPCPageSize)
				if err != nil || len(rows) != GRPCPageSize {
					t.Fatal("pre-completion snapshot lost its pages", err)
				}
				if _, err := active.ReadFrame(t.Context(), rows[0].Frame); err != nil {
					t.Fatal("pre-completion snapshot lost its file", err)
				}
			}
			for pass := range 2 {
				if pass == 1 {
					s.SetHistoryCleaner(&testHistoryCleaner{})
					if _, err := s.ClearCacheAndHistory(); err != nil {
						t.Fatal(err)
					}
				}
				size, err := s.GetLocalDataSize()
				if err != nil || size.CacheBytes < 32000 {
					t.Fatal("missing client cache from storage usage", size, err)
				}
				snap, err := c.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if snap.Count != [2]uint64{1, 2*GRPCPageSize + 1} || snap.ClientSchema == nil {
					t.Fatal(snap.GRPCInfo)
				}
				for _, side := range []grpcwire.Direction{grpcwire.Response, grpcwire.Request} {
					for _, at := range []uint64{snap.Count[side] - 1, 0, min(GRPCPageSize-1, snap.Count[side]-1)} {
						rows, err := snap.Rows(t.Context(), side, at)
						if err != nil || len(rows) != int(min(GRPCPageSize, snap.Count[side]-at)) {
							t.Fatalf("page %d/%d: %v", side, at, err)
						}
						for _, row := range []GRPCRow{rows[0], rows[len(rows)-1]} {
							raw, err := snap.ReadFrame(t.Context(), row.Frame)
							if err != nil {
								t.Fatal(err)
							}
							msg, err := snap.ClientSchema.Decode(t.Context(), "demo.Text", raw[5:])
							if err != nil {
								t.Fatal(err)
							}
							want := strings.Repeat("x", 63+int(row.Position))
							if side == grpcwire.Request {
								want = strings.Repeat("s", 32000)
							}
							if !strings.Contains(msg.JSON, want) {
								t.Fatal("lost message", side, row.Position)
							}
						}
					}
				}
				snap.Close()
			}
			dir := c.log.dir
			c.Close()
			if c.schema != nil || c.method != nil {
				t.Fatal("retired call retained linked schema")
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatal("retired log retained", err)
			}
		})
	}
}

func TestGRPCClearOpenStream(t *testing.T) {
	s := newSpillTestService(t)
	raw := bytes.Repeat(grpcFrame("a"), GRPCPageSize*4+3)
	readers := captureRPC(t, s, grpcFrame(""), raw)
	if _, err := io.CopyN(io.Discard, readers[1], int64(len(raw)-6)); err != nil {
		t.Fatal(err)
	}
	track := s.grpcCapture.calls[1]
	if err := s.ClearTraffic(); err != nil {
		t.Fatal(err)
	}
	if !track.retired || track.journal != nil || track.tail[1] != nil {
		t.Fatal("still forwarding with old recording attached")
	}
	if rest, err := io.ReadAll(readers[1]); err != nil || !bytes.Equal(rest, grpcFrame("a")) {
		t.Fatal("changed forwarding", err)
	}
}

type panickingGRPCLibrary struct{ testCatalog }

func (*panickingGRPCLibrary) SchemaForCall(context.Context, protoschema.Ref) (*protoschema.Schema, error) {
	panic("provider failed")
}

func TestGRPCStartFailureCleanup(t *testing.T) {
	s := newSpillTestService(t)
	s.SetProtoCatalog(&panickingGRPCLibrary{})
	c := s.NewGRPCCall("fault", NewGRPCDraft(), nil)
	func() {
		defer func() {
			if got := recover(); got != "provider failed" {
				t.Fatal("did not exercise the startup panic", got)
			}
		}()
		_ = c.Start(t.Context())
	}()
	c.Close()
	if !c.State().Terminal || len(s.grpcClients.active) != 0 || len(s.grpcClients.calls) != 0 {
		t.Fatal("unbalanced operation after panic")
	}
	s.grpcClients.shutdown()
	other := s.NewGRPCCall("early", NewGRPCDraft(), nil)
	other.Close()
	if err := other.Start(t.Context()); err == nil {
		t.Fatal("started closed operation")
	}
	waitCode(t, other, codes.Canceled)
}

func TestGRPCUnusedInputReleased(t *testing.T) {
	s := newSpillTestService(t)
	c := s.NewGRPCCall("canceled", NewGRPCDraft(), nil)
	c.started = true
	c.input <- grpcInput{msg: &grpcMessage{frame: make([]byte, 1024)}}
	c.finish(context.Canceled)
	if len(c.input) != 0 {
		t.Fatal("queued message held past termination")
	}
	c.Close()
}

func TestGRPCClientCleanupDoesNotWaitForDisk(t *testing.T) {
	s := newSpillTestService(t)
	_, set := rpcLibrary(t, s)
	target, _ := startRPCServer(t, false, new(demoRPC).setup)
	c := startCall(t, s, rpcTestDraft(target, set, "Echo", "large"))
	waitCode(t, c, codes.OK)
	dir := c.log.dir
	c.log.mu.Lock()
	closed := make(chan struct{})
	go func() { c.CloseAsync(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(time.Second):
		c.log.mu.Unlock()
		t.Fatal("UI waited for log reader")
	}
	c.log.mu.Unlock()
	if _, err := c.Snapshot(t.Context()); err == nil {
		t.Fatal("accepted disposed snapshot")
	}
	s.grpcClients.shutdown()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("shutdown did not drain cleanup", err)
	}
}

func TestGRPCDeleteInterleavedStreams(t *testing.T) {
	s := newSpillTestService(t)
	a, b := grpcFrame("a"), grpcFrame("bb")
	const count = 3*GRPCPageSize + 1
	first := captureRPC(t, s, bytes.Repeat(a, count), bytes.Repeat(b, count))
	second := captureRPC(t, s, bytes.Repeat(b, count), bytes.Repeat(a, count))
	pages := []*grpcTrack{s.grpcCapture.calls[1], s.grpcCapture.calls[2]}
	j := s.grpcCapture.journal
	for range 3 {
		for i, stream := range [][2]io.ReadCloser{first, second} {
			for d, r := range stream {
				frame := a
				if d != i {
					frame = b
				}
				if _, err := io.CopyN(io.Discard, r, int64(len(frame)*GRPCPageSize)); err != nil {
					t.Fatal(err)
				}
				<-pages[i].last[d].done
			}
		}
	}
	drainRPC(t, first)
	drainRPC(t, second)
	old, other := pages[0].snapshot(), pages[1].snapshot()
	files := pages[0].last
	s.DeleteTraffic([]uint64{1})
	for d, p := range files {
		if _, err := os.Stat(j.pagePath(p.file)); !os.IsNotExist(err) {
			t.Fatal("removed stream still owns pages", err)
		}
		if _, err := old.Rows(t.Context(), grpcwire.Direction(d), 0); err == nil {
			t.Fatal("removed page accessible")
		}
		for _, start := range []uint64{0, GRPCPageSize - 1, 2*GRPCPageSize + 1} {
			rows, err := other.Rows(t.Context(), grpcwire.Direction(d), start)
			if err != nil || len(rows) != GRPCPageSize || rows[0].Length != uint32(2-d) {
				t.Fatal("corrupt surviving stream", d, start, err)
			}
		}
	}
	s.DeleteTraffic([]uint64{2})
	if _, err := os.Stat(j.dir); !os.IsNotExist(err) || s.grpcCapture.journal != nil {
		t.Fatal("empty journal retained", err)
	}
}

func TestGRPCOrphanCacheCleanup(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{grpcClientCache, grpcReaderCache} {
		root := filepath.Join(base, name)
		live := filepath.Join(root, uuid.NewString())
		if err := openGRPCCacheDir(live); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { releaseGRPCCacheDir(live) })
		stale := filepath.Join(root, uuid.NewString())
		other := filepath.Join(root, "unrelated")
		for _, path := range []string{stale, other} {
			if err := fs.EnsurePrivateDir(path); err != nil {
				t.Fatal(err)
			}
		}
		if err := clearUnusedGRPCCaches(base); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(stale); !os.IsNotExist(err) {
			t.Fatal("orphaned directory", err)
		}
		for _, path := range []string{other, live} {
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestGRPCSpillSpaceReuse(t *testing.T) {
	j := newGRPCJournal(t.TempDir())
	t.Cleanup(func() { j.close() })
	store := func() grpcSeal {
		t.Helper()
		c := &grpcTrack{journal: j}
		c.info.Framed[0] = true
		c.observe(grpcwire.Request, 0, grpcFrame("text"))
		seal, err := c.seal(c.snapshot())
		if err != nil {
			t.Fatal(err)
		}
		return seal
	}
	first, middle, last := store(), store(), store()
	old := middle.snapshot(j)
	end := j.position
	middle.erase(j)
	next := store()
	if j.position != end || next.record.start != middle.record.start {
		t.Fatal("did not reuse deleted record")
	}
	if _, err := old.Rows(t.Context(), grpcwire.Request, 0); err == nil {
		t.Fatal("deleted snapshot read a new record")
	}
	for _, sealed := range []grpcSeal{first, next, last} {
		if rows, err := sealed.snapshot(j).Rows(t.Context(), grpcwire.Request, 0); err != nil || len(rows) != 1 {
			t.Fatal("lost surviving record", err)
		}
	}
	first.erase(j)
	next.erase(j)
	last.erase(j)
	if info, err := j.file.Stat(); err != nil || info.Size() != 0 || j.position != 0 || len(j.free) != 0 {
		t.Fatal("unused records not truncated", err)
	}
}
