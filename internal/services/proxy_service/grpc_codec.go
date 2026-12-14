package proxyservice

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"google.golang.org/grpc/mem"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// Store a single encoded message for transport and stats. Only the local log
// uses the prefix. grpc-go still owns wire framing, compression and limits.
type grpcMessage struct{ frame []byte }

// Bound simultaneous ProtoJSON expansion across tabs. Release the dynamic
// message before queueing, waiting for flow control or receiving a reply.
var grpcInputSlots = make(chan struct{}, 2)

func (c *GRPCCall) prepare(ctx context.Context, body string) (*grpcMessage, error) {
	if len(body) > 128<<20 {
		return nil, errors.New("gRPC JSON exceeds 128 MiB")
	}
	select {
	case grpcInputSlots <- struct{}{}:
		defer func() { <-grpcInputSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.ctx.Done():
		return nil, c.ctx.Err()
	}
	c.mu.Lock()
	schema, method := c.schema, c.method
	c.mu.Unlock()
	if err := c.ctx.Err(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	msg, err := schema.ParseJSON(string(method.Input().FullName()), []byte(body))
	if err != nil {
		return nil, err
	}
	if err = c.ctx.Err(); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	size := proto.Size(msg)
	if size > c.cfg.SendLimitMiB<<20 {
		return nil, fmt.Errorf("gRPC input exceeds %d MiB", c.cfg.SendLimitMiB)
	}
	frame, err := proto.MarshalOptions{Deterministic: true}.MarshalAppend(make([]byte, grpcwire.PrefixSize, size+grpcwire.PrefixSize), msg)
	if err != nil {
		return nil, err
	}
	binary.BigEndian.PutUint32(frame[1:], uint32(size))
	return &grpcMessage{frame}, nil
}

// This per-call codec uses the default application/grpc content type. It is
// never registered globally and does not participate in server reflection.
type grpcProtoCodec struct {
	output protoreflect.MessageDescriptor
}

func (grpcProtoCodec) Name() string { return "" }
func (grpcProtoCodec) Marshal(v any) (mem.BufferSlice, error) {
	return mem.BufferSlice{mem.SliceBuffer(v.(*grpcMessage).frame[grpcwire.PrefixSize:])}, nil
}
func (codec grpcProtoCodec) Unmarshal(data mem.BufferSlice, v any) error {
	// grpc-go owns the input buffers. Keep one copy of the original Protobuf
	// bytes, including unknown fields, for lazy decoding after the call ends.
	frame := make([]byte, grpcwire.PrefixSize+data.Len())
	n := data.CopyTo(frame[grpcwire.PrefixSize:])
	binary.BigEndian.PutUint32(frame[1:], uint32(n))
	target := validationMessage{dynamicpb.NewMessage(codec.output)}
	if err := (proto.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(frame[grpcwire.PrefixSize:], target); err != nil {
		return err
	}
	v.(*grpcMessage).frame = frame
	return nil
}

// Keep Protobuf's normal validation (including malformed packed values,
// UTF-8 and required fields), but avoid a dynamicpb value per repeated
// scalar. The conversation reader decodes fields only within preview limits.
type validationMessage struct{ protoreflect.Message }

func (m validationMessage) ProtoReflect() protoreflect.Message { return m }
func (m validationMessage) Mutable(fd protoreflect.FieldDescriptor) protoreflect.Value {
	v := m.Message.Mutable(fd)
	switch {
	case fd.IsList() && fd.Message() == nil:
		return protoreflect.ValueOfList(validationScalars{v.List()})
	case !fd.IsList() && !fd.IsMap() && fd.Message() != nil:
		return protoreflect.ValueOfMessage(validationMessage{v.Message()})
	default:
		return v
	}
}

type validationScalars struct{ protoreflect.List }

func (validationScalars) Append(protoreflect.Value) {}
