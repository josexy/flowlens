package proxyservice

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	hp "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	v1 "google.golang.org/grpc/reflection/grpc_reflection_v1"
	alpha "google.golang.org/grpc/reflection/grpc_reflection_v1alpha"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestGRPCThroughFlowLens(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	lib, first := rpcLibrary(t, s)
	startRecordingTestProxy(t, s)
	t.Cleanup(func() { s.grpcCapture.reset() })
	for _, secure := range []bool{false, true} {
		target, _ := startRPCServer(t, secure, new(demoRPC).setup)
		set := first
		if secure {
			p, err := lib.Preview(t.Context(), protoservice.NewSet("Other environment", first.Source), nil)
			if err != nil {
				t.Fatal(err)
			}
			set, err = lib.Commit(t.Context(), p)
			if err != nil {
				t.Fatal(err)
			}
		}
		set.Bindings = []protoschema.Binding{{Endpoint: target, Enabled: true}}
		saved, err := lib.Update(t.Context(), set)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			method, text string
			status       codes.Code
			counts       [2]uint64
		}{
			{"Echo", "hello", codes.OK, [2]uint64{1, 1}}, {"Watch", "late", codes.Internal, [2]uint64{1, 2}},
			{"Echo", "deny", codes.PermissionDenied, [2]uint64{1, 0}}, {"Upload", "", codes.OK, [2]uint64{2, 1}}, {"Talk", "", codes.OK, [2]uint64{2, 2}},
		} {
			t.Run(fmt.Sprintf("tls-%v-%s-%d", secure, tc.method, tc.status), func(t *testing.T) {
				cfg := rpcTestDraft(target, saved, tc.method, tc.text)
				cfg.ProxyMode = SendRequestProxyModeMITM
				cfg.SkipVerifyTLS = secure
				before := len(s.GetTraffic())
				c := startCall(t, s, cfg)
				if tc.method == "Upload" || tc.method == "Talk" {
					sendInput(t, c, "A")
					if tc.method == "Talk" {
						waitRPC(t, c, func(v GRPCState) bool { return v.Sequence >= 2 })
						data := rpcDemoSchema + fmt.Sprintf(" message Extra%v{}", secure)
						if err := os.WriteFile(filepath.Join(saved.Source.Roots[0], "chat.proto"), []byte(data), 0600); err != nil {
							t.Fatal(err)
						}
						p, err := lib.Preview(t.Context(), saved, nil)
						if err != nil {
							t.Fatal(err)
						}
						updated, err := lib.Commit(t.Context(), p)
						if err != nil || updated.Ref() != cfg.Schema || updated.Digest == saved.Digest {
							t.Fatal(err)
						}
					}
					sendInput(t, c, "B")
					waitRPC(t, c, GRPCState.CanSend)
					if err := c.EndSending(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				waitCode(t, c, tc.status)
				var e *TrafficEntry
				until := time.Now().Add(2 * time.Second)
				for time.Now().Before(until) {
					list := s.GetTraffic()
					if len(list) > before {
						e = list[len(list)-1]
						if _, open := GRPCResult(e); !open {
							break
						}
					}
					time.Sleep(time.Millisecond)
				}
				if !IsGRPC(e) {
					t.Fatalf("not captured: %+v", e)
				}
				snap, err := s.InspectGRPC(t.Context(), e.ID, s.GetTrafficExportGeneration())
				if err != nil {
					t.Fatal(err)
				}
				defer snap.Close()
				code, pending := GRPCResult(e)
				t.Logf("%s id=%d status=%s counts=%v match=%s reason=%s", target, e.ID, code.Label(), snap.Count, snap.Match.Ref.SetID, snap.Match.Reason)
				if pending || !code.Present || code.Invalid || code.Value != uint32(tc.status) || snap.Count != tc.counts || snap.Match.Ref != cfg.Schema {
					t.Fatalf("status=%+v snapshot=%+v response=%+v", code, snap.GRPCInfo, e.Response)
				}
				client, err := c.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				if client.ClientSchema == nil || client.ClientSchema.Digest != saved.Digest {
					t.Fatal("client log lost the schema used by the invocation")
				}
				for d, count := range snap.Count {
					rows, err := snap.Rows(t.Context(), grpcwire.Direction(d), 0)
					if err != nil || uint64(len(rows)) != count {
						t.Fatal(d, count, err)
					}
					for _, r := range rows {
						remote, err := snap.ReadFrame(t.Context(), r.Frame)
						if err != nil {
							t.Fatal(err)
						}
						local, err := client.Rows(t.Context(), r.Direction, r.Position-1)
						if err != nil || len(local) == 0 {
							t.Fatal(err)
						}
						data, err := client.ReadFrame(t.Context(), local[0].Frame)
						if err != nil || !bytes.Equal(data, remote) {
							t.Fatal(data, remote, err)
						}
					}
				}
				if tc.method == "Watch" && firstHeaderFieldValue(e.Response.TrailerFields, "x-end") != "done" {
					t.Fatal(e.Response.TrailerFields)
				}
			})
		}
	}
}

func TestGRPCThroughFlowLensMissingStatus(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	_, set := rpcLibrary(t, s)
	startRecordingTestProxy(t, s)
	t.Cleanup(s.grpcCapture.reset)
	for _, secure := range []bool{false, true} {
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/grpc")
			w.WriteHeader(200)
			_, _ = w.Write(grpcFrame("\x0a\x02ok"))
		}))
		server.Config.Protocols = new(http.Protocols)
		if secure {
			server.EnableHTTP2 = true
			server.Config.Protocols.SetHTTP2(true)
			server.StartTLS()
		} else {
			server.Config.Protocols.SetUnencryptedHTTP2(true)
			server.Start()
		}
		cfg := rpcTestDraft(server.URL, set, "Echo", "value")
		cfg.ProxyMode = SendRequestProxyModeMITM
		cfg.SkipVerifyTLS = secure
		c := startCall(t, s, cfg)
		waitRPC(t, c, func(v GRPCState) bool { return v.Terminal })
		server.Close()
		list := s.GetTraffic()
		if len(list) == 0 {
			t.Fatal("no capture")
		}
		entry := list[len(list)-1]
		code, open := GRPCResult(entry)
		if !IsGRPC(entry) || entry.StatusCode != 200 || code.Present || open || c.State().Code.Value == 0 {
			t.Fatalf("secure=%v status=%+v open=%v client=%+v entry=%+v", secure, code, open, c.State(), entry)
		}
	}
}

func startRPCServer(t *testing.T, secure bool, setup func(*grpc.Server)) (string, *x509.CertPool) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	scheme := "http://"
	pool := x509.NewCertPool()
	var opts []grpc.ServerOption
	if secure {
		scheme = "https://"
		cert := newTestLeafTLSCertificate(t)
		pool.AddCert(cert.Leaf)
		opts = append(opts, grpc.Creds(credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{cert}})))
	}
	server := grpc.NewServer(opts...)
	setup(server)
	t.Cleanup(func() { server.Stop(); ln.Close() })
	go func() { _ = server.Serve(ln) }()
	return scheme + ln.Addr().String(), pool
}

func TestGRPCNetworkPaths(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	var connects atomic.Int32
	tunnel := connectTunnelHandler(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		connects.Add(1)
		tunnel.ServeHTTP(w, req)
	}))
	defer server.Close()
	socks := startTestSOCKS5Proxy(t)
	original := os.Getenv("HTTPS_PROXY")
	for _, secure := range []bool{false, true} {
		endpoint, pool := startRPCServer(t, secure, func(g *grpc.Server) { hp.RegisterHealthServer(g, health.NewServer()) })
		cfg := NewGRPCDraft()
		cfg.Endpoint = endpoint
		run := func(ctx context.Context, roots *x509.CertPool) error {
			conn, err := s.grpcConnection(cfg, roots)
			if err != nil {
				return err
			}
			defer conn.Close()
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			_, err = hp.NewHealthClient(conn).Check(ctx, &hp.HealthCheckRequest{})
			return err
		}
		if secure {
			if err := run(t.Context(), x509.NewCertPool()); err == nil || !strings.Contains(err.Error(), "certificate") {
				t.Fatalf("untrusted root: %v", err)
			}
		}
		if err := run(t.Context(), pool); err != nil {
			t.Fatal(endpoint, err)
		}
		cfg.ProxyMode = SendRequestProxyModeCustom
		for _, p := range []string{server.URL, socks} {
			cfg.CustomProxy = p
			if err := run(t.Context(), pool); err != nil {
				t.Fatal(p, err)
			}
		}
		cfg.CustomProxy = "http://127.0.0.1:0"
		if err := run(t.Context(), pool); err == nil {
			t.Fatal("bypassed required proxy")
		}
		cfg.ProxyMode = SendRequestProxyModeMITM
		if err := run(t.Context(), pool); err == nil {
			t.Fatal("ignored stopped MITM")
		}
		s.mu.Lock()
		s.running = true
		s.address = strings.TrimPrefix(socks, "socks5://")
		s.startProxyConfig = &settingservice.ProxyConfig{Mode: settingservice.ProxyModeSOCKS5}
		s.mu.Unlock()
		if err := run(t.Context(), pool); err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
		expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		cfg.ProxyMode = SendRequestProxyModeNone
		if err := run(expired, pool); err == nil {
			t.Fatal("deadline ignored")
		}
		cancel()
	}
	if connects.Load() != 2 || original != os.Getenv("HTTPS_PROXY") {
		t.Fatal(connects.Load())
	}
}

type splitDiscovery struct {
	v1.UnimplementedServerReflectionServer
	ready chan struct{}
	once  sync.Once
}

func (s *splitDiscovery) ServerReflectionInfo(stream v1.ServerReflection_ServerReflectionInfoServer) error {
	values := metadata.ValueFromIncomingContext(stream.Context(), "authorization")
	if len(values) != 1 {
		return status.Error(codes.PermissionDenied, "no authorization")
	}
	if values[0] == "wait" {
		s.once.Do(func() { close(s.ready) })
		<-stream.Context().Done()
		return stream.Context().Err()
	}
	desc := &descriptorpb.FileDescriptorProto{Syntax: proto.String("proto3"), Package: proto.String("chat")}
	for {
		req, err := stream.Recv()
		if err != nil {
			return err
		}
		reply := &v1.ServerReflectionResponse{OriginalRequest: req}
		if _, ok := req.MessageRequest.(*v1.ServerReflectionRequest_ListServices); ok {
			reply.MessageResponse = &v1.ServerReflectionResponse_ListServicesResponse{ListServicesResponse: &v1.ListServiceResponse{Service: []*v1.ServiceResponse{{Name: "chat.Chat"}}}}
		} else {
			if req.GetFileContainingSymbol() != "" {
				desc.Name = proto.String("chat.proto")
				desc.Dependency = []string{"types.proto"}
				desc.Service = []*descriptorpb.ServiceDescriptorProto{{Name: proto.String("Chat"), Method: []*descriptorpb.MethodDescriptorProto{{Name: proto.String("Talk"), InputType: proto.String(".chat.Body"), OutputType: proto.String(".chat.Body")}}}}
			} else if req.GetFileByFilename() == "types.proto" {
				desc.Name = proto.String("types.proto")
				desc.Dependency = nil
				desc.Service = nil
				desc.MessageType = []*descriptorpb.DescriptorProto{{Name: proto.String("Body")}}
			} else {
				return status.Error(codes.NotFound, "missing")
			}
			raw, _ := proto.Marshal(desc)
			reply.MessageResponse = &v1.ServerReflectionResponse_FileDescriptorResponse{FileDescriptorResponse: &v1.FileDescriptorResponse{FileDescriptorProto: [][]byte{raw}}}
		}
		if err := stream.Send(reply); err != nil {
			return err
		}
	}
}

func TestGRPCDiscover(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	cfg := NewGRPCDraft()
	for _, legacy := range []bool{false, true} {
		cfg.Endpoint, _ = startRPCServer(t, false, func(g *grpc.Server) {
			hp.RegisterHealthServer(g, health.NewServer())
			if legacy {
				alpha.RegisterServerReflectionServer(g, reflection.NewServer(reflection.ServerOptions{Services: g}))
			} else {
				reflection.RegisterV1(g)
			}
		})
		data, err := s.DiscoverGRPC(t.Context(), cfg)
		if err != nil {
			t.Fatal(legacy, err)
		}
		schema, err := protoschema.Load(t.Context(), data)
		if err != nil || len(schema.Summary.Methods) == 0 {
			t.Fatal(err)
		}
	}
	split := &splitDiscovery{ready: make(chan struct{})}
	cfg.Endpoint, _ = startRPCServer(t, false, func(g *grpc.Server) { v1.RegisterServerReflectionServer(g, split) })
	if _, err := s.DiscoverGRPC(t.Context(), cfg); status.Code(err) != codes.PermissionDenied {
		t.Fatal(err)
	}
	cfg.Metadata = []GRPCMetadata{{true, "authorization", "secret-credential"}}
	data, err := s.DiscoverGRPC(t.Context(), cfg)
	if err != nil || bytes.Contains(data, []byte("secret-credential")) {
		t.Fatal(err)
	}
	schema, err := protoschema.Load(t.Context(), data)
	if err != nil || len(schema.Summary.Files) != 2 {
		t.Fatal(err)
	}
	cfg.Metadata[0].Value = "wait"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan error, 1)
	go func() { _, err := s.DiscoverGRPC(ctx, cfg); finished <- err }()
	select {
	case <-split.ready:
	case <-time.After(4 * time.Second):
		t.Fatal("reflection stalled")
	}
	cancel()
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestGRPCQuitDuringSaveDiscoveryAndDuplex(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	_, set := rpcLibrary(t, s)
	startRecordingTestProxy(t, s)
	split := &splitDiscovery{ready: make(chan struct{})}
	target, _ := startRPCServer(t, false, func(server *grpc.Server) {
		new(demoRPC).setup(server)
		v1.RegisterServerReflectionServer(server, split)
	})
	draft := rpcTestDraft(target, set, "Talk", "")
	draft.ProxyMode = SendRequestProxyModeMITM
	draft.TimeoutMS = 0
	call := startCall(t, s, draft)
	sendInput(t, call, strings.Repeat("z", 30000))
	waitRPC(t, call, func(v GRPCState) bool { return v.Sequence == 2 && v.CanSend() })
	if call.log.files[0] == nil || call.log.files[1] == nil {
		t.Fatal("client did not spool both directions")
	}
	draft.Metadata = []GRPCMetadata{{true, "authorization", "wait"}}
	draft.ProxyMode = SendRequestProxyModeNone
	reflectionDone := make(chan error, 1)
	go func() { _, err := s.DiscoverGRPC(t.Context(), draft); reflectionDone <- err }()
	select {
	case <-split.ready:
	case <-time.After(4 * time.Second):
		t.Fatal("discovery did not start")
	}
	saving, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	s.historyFlushStageHook = func(stage string) error {
		if stage == historyFlushStageBeforeCommit {
			once.Do(func() { close(saving); <-release })
		}
		return nil
	}
	saved, stopped := make(chan error, 1), make(chan error, 1)
	go func() { saved <- s.flushHistoryToDisk(true) }()
	select {
	case <-saving:
	case <-time.After(4 * time.Second):
		close(release)
		t.Fatal("save stalled")
	}
	sendInput(t, call, "last")
	// Send acceptance alone does not imply the proxy observed the frame.
	// Receiving its echo proves both new frames crossed the proxy.
	waitRPC(t, call, func(v GRPCState) bool { return v.Sequence == 4 })
	go func() { stopped <- s.Shutdown() }()
	select {
	case <-call.Done():
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("call not released")
	}
	close(release)
	waitCode(t, call, codes.Canceled)
	if err := <-reflectionDone; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(call.log.dir); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := s.DiscoverGRPC(t.Context(), draft); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(s.grpcClients.active) != 0 || s.grpcCapture.journal != nil {
		t.Fatal("retained operations")
	}
	snap := reopenRPC(t, s)
	if snap.Match.Ref.SetID != "" || snap.Count != [2]uint64{2, 2} {
		t.Fatalf("final message counts %+v", snap.GRPCInfo)
	}
}
