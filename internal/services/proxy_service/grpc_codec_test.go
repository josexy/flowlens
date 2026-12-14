package proxyservice

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"google.golang.org/grpc/mem"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func packedGRPCSample() []byte {
	wire := protowire.AppendBytes([]byte{0x0a}, bytes.Repeat([]byte{1}, 512<<10))
	// An unknown varint must also survive the validation pass.
	return append(wire, 0x78, 0x07)
}

func TestGRPCPackedResponseStorage(t *testing.T) {
	md := new(descriptorpb.SourceCodeInfo_Location).ProtoReflect().Descriptor()
	wire := packedGRPCSample()
	target := validationMessage{dynamicpb.NewMessage(md)}
	if err := proto.Unmarshal(wire, target); err != nil {
		t.Fatal(err)
	}
	if n := target.Get(md.Fields().ByNumber(1)).List().Len(); n != 0 {
		t.Fatalf("expanded %d packed scalars while validating", n)
	}

	codec := grpcProtoCodec{output: md}
	var msg grpcMessage
	if err := codec.Unmarshal(mem.BufferSlice{mem.SliceBuffer(wire[:2]), mem.SliceBuffer(wire[2:])}, &msg); err != nil {
		t.Fatal(err)
	}
	clear(wire)
	if int(binary.BigEndian.Uint32(msg.frame[1:])) != len(wire) || !bytes.Equal(msg.frame[grpcwire.PrefixSize:], packedGRPCSample()) {
		t.Fatal("response reused transport memory or changed the message")
	}
}

func TestGRPCInvalidResponse(t *testing.T) {
	for _, tc := range []struct {
		message proto.Message
		data    []byte
	}{
		{new(descriptorpb.SourceCodeInfo_Location), []byte{0x0a, 1, 0x80}},
		{new(wrapperspb.StringValue), []byte{0x0a, 1, 0xff}},
		{new(descriptorpb.UninterpretedOption_NamePart), nil},
	} {
		codec := grpcProtoCodec{output: tc.message.ProtoReflect().Descriptor()}
		var msg grpcMessage
		if err := codec.Unmarshal(mem.BufferSlice{mem.SliceBuffer(tc.data)}, &msg); err == nil || msg.frame != nil {
			t.Fatalf("accepted malformed %T", tc.message)
		}
	}
}

func BenchmarkGRPCPackedReceive(b *testing.B) {
	codec := grpcProtoCodec{output: new(descriptorpb.SourceCodeInfo_Location).ProtoReflect().Descriptor()}
	data := mem.BufferSlice{mem.SliceBuffer(packedGRPCSample())}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := codec.Unmarshal(data, new(grpcMessage)); err != nil {
			b.Fatal(err)
		}
	}
}
