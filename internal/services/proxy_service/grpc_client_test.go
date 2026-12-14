package proxyservice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const rpcDemoSchema = `syntax="proto3";package demo;
 message Text {string value=1;}
 service Chat {
 rpc Echo(Text)returns(Text);
 rpc Watch(Text)returns(stream Text);
 rpc Upload(stream Text)returns(Text);
 rpc Talk(stream Text)returns(stream Text);
 }`

func rpcLibrary(t *testing.T, s *ProxyService) (*protoservice.Service, protoservice.Set) {
	t.Helper()
	dir := t.TempDir()
	db, err := database.OpenAt(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	lib, err := protoservice.New(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	s.SetProtoCatalog(lib)
	if err := os.WriteFile(filepath.Join(dir, "chat.proto"), []byte(rpcDemoSchema), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := lib.Preview(t.Context(), protoservice.NewSet("Chat", protoservice.Source{Roots: []string{dir}, Entries: []string{"chat.proto"}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := lib.Commit(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	return lib, saved
}

type demoRPC struct{ calls atomic.Int32 }

func (f *demoRPC) setup(g *grpc.Server) {
	g.RegisterService(&grpc.ServiceDesc{ServiceName: "demo.Chat", HandlerType: (*interface{})(nil),
		Methods: []grpc.MethodDesc{{MethodName: "Echo", Handler: func(_ any, ctx context.Context, decode func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
			f.calls.Add(1)
			in := &wrapperspb.StringValue{}
			if err := decode(in); err != nil {
				return nil, err
			}
			if in.Value == "deny" {
				return nil, status.Error(codes.PermissionDenied, "denied + user")
			}
			if in.Value == "pause" {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			if in.Value == "large" {
				return wrapperspb.String(strings.Repeat("x", 2<<20)), nil
			}
			if in.Value == "metadata" {
				if !slices.Equal(metadata.ValueFromIncomingContext(ctx, "x-tag"), []string{"one", "two"}) || !slices.Equal(metadata.ValueFromIncomingContext(ctx, "token-bin"), []string{"\x00\xff"}) {
					return nil, status.Error(codes.InvalidArgument, "metadata mismatch")
				}
			}
			grpc.SetHeader(ctx, metadata.Pairs("x-result", "yes"))
			grpc.SetTrailer(ctx, metadata.Pairs("x-end", "done"))
			return wrapperspb.String("echo " + in.Value), nil
		}}},
		Streams: []grpc.StreamDesc{
			{StreamName: "Watch", ServerStreams: true, Handler: func(_ any, stream grpc.ServerStream) error {
				var input wrapperspb.StringValue
				if err := stream.RecvMsg(&input); err != nil {
					return err
				}
				for _, v := range []string{"one", "two"} {
					if err := stream.SendMsg(wrapperspb.String(v)); err != nil {
						return err
					}
				}
				stream.SetTrailer(metadata.Pairs("x-end", "done"))
				if input.Value == "late" {
					return status.Error(codes.Internal, "late")
				}
				return nil
			}},
			{StreamName: "Upload", ClientStreams: true, Handler: func(_ any, stream grpc.ServerStream) error {
				var values []string
				for {
					var input wrapperspb.StringValue
					if err := stream.RecvMsg(&input); errors.Is(err, io.EOF) {
						return stream.SendMsg(wrapperspb.String(strings.Join(values, ",")))
					} else if err != nil {
						return err
					}
					values = append(values, input.Value)
				}
			}},
			{StreamName: "Talk", ClientStreams: true, ServerStreams: true, Handler: func(_ any, stream grpc.ServerStream) error {
				for {
					var input wrapperspb.StringValue
					if err := stream.RecvMsg(&input); errors.Is(err, io.EOF) {
						return nil
					} else if err != nil {
						return err
					}
					if input.Value == "stop" {
						return status.Error(codes.Aborted, "early")
					}
					if err := stream.SendMsg(wrapperspb.String("reply " + input.Value)); err != nil {
						return err
					}
				}
			}},
		}}, f)
}

func rpcTestDraft(target string, set protoservice.Set, method, value string) GRPCDraft {
	cfg := NewGRPCDraft()
	cfg.Endpoint = target
	cfg.Schema = set.Ref()
	cfg.Method = "/demo.Chat/" + method
	cfg.JSON = fmt.Sprintf(`{"value":%q}`, value)
	cfg.TimeoutMS = 6000
	return cfg
}
func waitRPC(t *testing.T, c *GRPCCall, predicate func(GRPCState) bool) {
	t.Helper()
	until := time.Now().Add(8 * time.Second)
	for {
		v := c.State()
		if predicate(v) {
			return
		}
		if v.Terminal || time.Now().After(until) {
			t.Fatalf("unexpected gRPC state %+v", v)
		}
		time.Sleep(time.Millisecond)
	}
}
func startCall(t *testing.T, s *ProxyService, cfg GRPCDraft) *GRPCCall {
	t.Helper()
	c := s.NewGRPCCall(t.Name(), cfg, nil)
	t.Cleanup(c.Close)
	if err := c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return c
}
func waitCode(t *testing.T, c *GRPCCall, want codes.Code) {
	t.Helper()
	select {
	case <-c.Done():
		v := c.State()
		if !v.Terminal || !v.Code.Present || v.Code.Value != uint32(want) {
			t.Fatalf("expected %v, got %+v", want, v)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("gRPC workers not released")
	}
}
func sendInput(t *testing.T, c *GRPCCall, text string) {
	t.Helper()
	waitRPC(t, c, GRPCState.CanSend)
	if err := c.Send(t.Context(), fmt.Sprintf(`{"value":%q}`, text)); err != nil {
		t.Fatal(err)
	}
}

func TestGRPCShapes(t *testing.T) {
	s := newSpillTestService(t)
	_, set := rpcLibrary(t, s)
	target, _ := startRPCServer(t, false, new(demoRPC).setup)
	for _, method := range []string{"Echo", "Watch", "Upload", "Talk"} {
		t.Run(method, func(t *testing.T) {
			cfg := rpcTestDraft(target, set, method, "metadata")
			cfg.Metadata = []GRPCMetadata{{true, "x-tag", "one"}, {false, "x-tag", "off"}, {true, "x-tag", "two"}, {true, "token-bin", "AP8="}}
			cfg.Compression = "gzip"
			c := startCall(t, s, cfg)
			want := [2]uint64{1, 1}
			if method == "Watch" {
				want[1] = 2
			}
			if method == "Upload" || method == "Talk" {
				want[0] = 2
				sendInput(t, c, "a")
				if method == "Talk" {
					waitRPC(t, c, func(v GRPCState) bool { return v.Sequence == 2 && v.CanSend() })
					want[1] = 2
				}
				sendInput(t, c, "b")
				waitRPC(t, c, GRPCState.CanSend)
				if err := c.EndSending(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			waitCode(t, c, codes.OK)
			if method == "Echo" && (!slices.Contains(c.State().Header, GRPCMetadata{true, "x-result", "yes"}) || !slices.Contains(c.State().Trailer, GRPCMetadata{true, "x-end", "done"})) {
				t.Fatal(c.State())
			}
			snap, err := c.Snapshot(t.Context())
			if err != nil || snap.Count != want {
				t.Fatal(err, snap)
			}
			defer snap.Close()
			rows, err := snap.Rows(t.Context(), grpcwire.Response, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				data, err := snap.ReadFrame(t.Context(), row.Frame)
				if err != nil {
					t.Fatal(err)
				}
				d, err := c.schema.Decode(t.Context(), "demo.Text", data[5:])
				if err != nil || method == "Upload" && !strings.Contains(d.JSON, "a,b") {
					t.Fatal(d, err)
				}
			}
			if c.State().CanSend() || c.Send(t.Context(), "{}") == nil {
				t.Fatal("terminal send")
			}
		})
	}
	if len(s.GetTraffic()) != 0 {
		t.Fatal("direct request auto-captured")
	}
}
func TestGRPCDefinitionEnabled(t *testing.T) {
	s := newSpillTestService(t)
	lib, set := rpcLibrary(t, s)
	target, _ := startRPCServer(t, false, new(demoRPC).setup)
	set.AutoMatch = false
	set.Bindings = []protoschema.Binding{{Enabled: true, Endpoint: "https://capture.example.test"}}
	save := func(enabled bool) {
		t.Helper()
		set.Enabled = enabled
		saved, err := lib.Update(t.Context(), set)
		if err != nil {
			t.Fatal(err)
		}
		set = saved
	}
	save(true)
	stream := startCall(t, s, rpcTestDraft(target, set, "Upload", ""))
	waitRPC(t, stream, GRPCState.CanSend)
	cfg := rpcTestDraft(target, set, "Echo", "one")
	save(false)
	blocked := s.NewGRPCCall(t.Name(), cfg, nil)
	t.Cleanup(blocked.Close)
	if err := blocked.Start(t.Context()); !errors.Is(err, protoservice.ErrUnavailable) {
		t.Fatal("disabled definition allowed a new call with a cached schema", err)
	}
	sendInput(t, stream, "after disable")
	waitRPC(t, stream, GRPCState.CanSend)
	if err := stream.EndSending(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitCode(t, stream, codes.OK)
	save(true)
	waitCode(t, startCall(t, s, cfg), codes.OK)
}

func TestGRPCValidationAndTerminal(t *testing.T) {
	s := newSpillTestService(t)
	_, set := rpcLibrary(t, s)
	fixture := new(demoRPC)
	endpoint, _ := startRPCServer(t, false, fixture.setup)
	for _, change := range []func(*GRPCDraft){
		func(d *GRPCDraft) { d.JSON = `{"extra":1}` },
		func(d *GRPCDraft) { d.Metadata = []GRPCMetadata{{true, "grpc-status", "0"}} },
		func(d *GRPCDraft) { d.Metadata = []GRPCMetadata{{true, "x-bin", "!"}} },
		func(d *GRPCDraft) { d.Metadata = []GRPCMetadata{{true, "x", "\n"}} },
		func(d *GRPCDraft) { d.Method = "/demo.Chat/unknown" },
		func(d *GRPCDraft) { d.SendLimitMiB = 1; d.JSON = `{"value":"` + strings.Repeat("x", 1<<20) + `"}` },
	} {
		cfg := rpcTestDraft(endpoint, set, "Echo", "a")
		change(&cfg)
		c := s.NewGRPCCall("bad", cfg, nil)
		if err := c.Start(t.Context()); err == nil {
			t.Fatal("accepted invalid draft")
		}
		c.Close()
	}
	if fixture.calls.Load() != 0 {
		t.Fatal("sent invalid draft")
	}
	c := startCall(t, s, rpcTestDraft(endpoint, set, "Upload", "no implicit input"))
	waitRPC(t, c, GRPCState.CanSend)
	if err := c.EndSending(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitCode(t, c, codes.OK)
	if c.State().Sequence != 1 {
		t.Fatal(c.State())
	}
	cfg := rpcTestDraft(endpoint, set, "Echo", "large")
	cfg.ReceiveLimitMiB = 1
	waitCode(t, startCall(t, s, cfg), codes.ResourceExhausted)
	cfg = rpcTestDraft(endpoint, set, "Echo", "pause")
	cfg.TimeoutMS = 50
	waitCode(t, startCall(t, s, cfg), codes.DeadlineExceeded)
	c = startCall(t, s, rpcTestDraft(endpoint, set, "Talk", ""))
	sendInput(t, c, "stop")
	waitCode(t, c, codes.Aborted)
	c = startCall(t, s, rpcTestDraft(endpoint, set, "Talk", ""))
	waitRPC(t, c, GRPCState.CanSend)
	var wg sync.WaitGroup
	wg.Go(func() { _ = c.Send(t.Context(), `{"value":"hello"}`) })
	wg.Go(c.Cancel)
	wg.Wait()
	waitCode(t, c, codes.Canceled)
	dir := c.log.dir
	c.Close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
