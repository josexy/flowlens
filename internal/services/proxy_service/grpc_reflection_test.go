package proxyservice

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/protoschema"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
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
