package proxyservice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/josexy/flowlens/internal/pkg/protoschema"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	reflection "google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

// DiscoverGRPC is an explicit one-shot operation. Only descriptor bytes can
// leave this call. Authorization and route settings are never library sources.
func (s *ProxyService) DiscoverGRPC(ctx context.Context, cfg GRPCDraft) ([]byte, error) {
	md, err := grpcMetadata(cfg.Metadata)
	if err != nil {
		return nil, err
	}
	deadline := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if deadline <= 0 {
		deadline = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(ctx, md), deadline)
	defer cancel()
	if err := s.grpcClients.register(ctx, cancel); err != nil {
		return nil, err
	}
	defer s.grpcClients.finish(ctx)
	conn, err := s.grpcConnection(cfg, nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	data, err := readReflection(ctx, conn, reflection.ServerReflection_ServerReflectionInfo_FullMethodName)
	// The alpha service has the same request and reply wire format. Only a
	// missing v1 RPC allows retrying with its earlier fully qualified path.
	if status.Code(err) == codes.Unimplemented && ctx.Err() == nil {
		data, err = readReflection(ctx, conn, "/grpc.reflection.v1alpha.ServerReflection/ServerReflectionInfo")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return data, err
}

type reflectionReader struct {
	stream         grpc.ClientStream
	files          map[string]*descriptorpb.FileDescriptorProto
	order          []string
	bytes, records int
}

func (r *reflectionReader) query(q *reflection.ServerReflectionRequest) (*reflection.ServerReflectionResponse, error) {
	if err := r.stream.SendMsg(q); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	var reply reflection.ServerReflectionResponse
	if err := r.stream.RecvMsg(&reply); err != nil {
		return nil, err
	}
	r.bytes += proto.Size(&reply)
	if r.bytes > protoschema.MaxBytes {
		return nil, errors.New("gRPC reflection exceeds cumulative 32 MiB limit")
	}
	if problem := reply.GetErrorResponse(); problem != nil {
		if problem.ErrorCode == 0 {
			return nil, errors.New("invalid reflection error")
		}
		return nil, status.Error(codes.Code(problem.ErrorCode), problem.ErrorMessage)
	}
	return &reply, nil
}

func (r *reflectionReader) collect(req *reflection.ServerReflectionRequest) error {
	reply, err := r.query(req)
	if err != nil {
		return err
	}
	files := reply.GetFileDescriptorResponse()
	if files == nil {
		return errors.New("missing descriptor response")
	}
	for _, raw := range files.FileDescriptorProto {
		r.records++
		if r.records > protoschema.MaxFiles {
			return errors.New("gRPC reflection file limit exceeded")
		}
		f := new(descriptorpb.FileDescriptorProto)
		if err := (proto.UnmarshalOptions{Resolver: new(protoregistry.Types), RecursionLimit: 128}).Unmarshal(raw, f); err != nil {
			return err
		}
		path := f.GetName()
		if path == "" {
			return errors.New("reflection returned an unnamed file")
		}
		if prev := r.files[path]; prev != nil {
			if !proto.Equal(prev, f) {
				return fmt.Errorf("conflicting reflection descriptors for %s", path)
			}
			continue
		}
		r.files[path] = f
		r.order = append(r.order, path)
	}
	return nil
}

func readReflection(ctx context.Context, conn *grpc.ClientConn, method string) ([]byte, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, method, grpc.MaxCallRecvMsgSize(protoschema.MaxBytes))
	if err != nil {
		return nil, err
	}
	defer stream.CloseSend()
	r := &reflectionReader{stream: stream, files: make(map[string]*descriptorpb.FileDescriptorProto)}
	response, err := r.query(&reflection.ServerReflectionRequest{MessageRequest: &reflection.ServerReflectionRequest_ListServices{ListServices: ""}})
	if err != nil {
		return nil, err
	}
	services := response.GetListServicesResponse().GetService()
	if len(services) == 0 || len(services) > protoschema.MaxFiles {
		return nil, fmt.Errorf("invalid reflection service count %d", len(services))
	}
	wanted := make(map[string]bool)
	for _, svc := range services {
		name := svc.GetName()
		if name == "" || strings.HasPrefix(name, "grpc.reflection.") || wanted[name] {
			continue
		}
		wanted[name] = true
		if err := r.collect(&reflection.ServerReflectionRequest{MessageRequest: &reflection.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: name}}); err != nil {
			return nil, err
		}
	}
	var descriptors descriptorpb.FileDescriptorSet
	for i := 0; i < len(r.order); i++ {
		fd := r.files[r.order[i]]
		descriptors.File = append(descriptors.File, fd)
		for _, path := range fd.Dependency {
			if _, ok := r.files[path]; ok {
				continue
			}
			if err := r.collect(&reflection.ServerReflectionRequest{MessageRequest: &reflection.ServerReflectionRequest_FileByFilename{FileByFilename: path}}); err != nil {
				return nil, fmt.Errorf("reflection import %q: %w", path, err)
			}
			if r.files[path] == nil {
				return nil, fmt.Errorf("reflection did not supply %q", path)
			}
		}
	}
	raw, err := proto.Marshal(&descriptors)
	if err != nil {
		return nil, err
	}
	schema, err := protoschema.Load(ctx, raw)
	if err != nil {
		return nil, err
	}
	for name := range wanted {
		if _, err := schema.Files.FindDescriptorByName(protoreflect.FullName(name)); err != nil {
			return nil, fmt.Errorf("missing reflected service %s", name)
		}
	}
	return schema.Data, nil
}
