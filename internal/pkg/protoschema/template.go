package protoschema

import (
	"slices"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// Template builds an editable example using the method's input descriptors.
func (s *Schema) Template(path string) (string, error) {
	method, err := s.Method(path)
	if err != nil {
		return "", err
	}
	msg := dynamicpb.NewMessage(method.Input())
	var builder templateBuilder
	if err := builder.fill(msg, nil); err != nil {
		return "", err
	}
	opts := protojson.MarshalOptions{Resolver: s.Types, EmitDefaultValues: true, Indent: "  "}
	data, err := opts.Marshal(msg)
	if err != nil {
		return "", err
	}
	if len(data) > MaxJSON {
		return "", ErrExpansion
	}
	return string(data), nil
}

type templateBuilder struct {
	fields, minBytes int
}

func (b *templateBuilder) fill(msg protoreflect.Message, path []protoreflect.FullName) error {
	md := msg.Descriptor()
	fields := md.Fields()
	b.fields += fields.Len()
	if len(path) >= MaxDepth || b.fields > MaxNodes {
		return ErrExpansion
	}
	// An empty mask encodes as "". A list containing an empty path is invalid.
	if md.FullName() == "google.protobuf.FieldMask" {
		return nil
	}
	// Keep one shallow example on a cycle. Sibling fields of the same type
	// still expand independently, and required children must remain present.
	leaf := slices.Contains(path, md.FullName())
	path = append(path, md.FullName())
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if fd.HasOptionalKeyword() {
			continue
		}
		if group := fd.ContainingOneof(); group != nil && group.Fields().Get(0) != fd {
			continue
		}
		elem := fd
		if fd.IsMap() {
			elem = fd.MapValue()
		}
		stop := leaf && elem.Message() != nil && fd.Cardinality() != protoreflect.Required
		// EmitDefaultValues retains empty collections even at a leaf.
		if !stop || fd.IsList() || fd.IsMap() {
			b.minBytes += len(fd.JSONName())
		}
		if b.minBytes > MaxJSON {
			return ErrExpansion
		}
		if stop {
			continue
		}
		value := templateField(msg, fd)
		// Shared descriptors can repeat large names and defaults many times.
		// Bound these before marshaling, then check the formatted size above.
		switch v := value.Interface().(type) {
		case protoreflect.Message:
			if err := b.fill(v, path); err != nil {
				return err
			}
		case string:
			b.minBytes += len(v)
		case []byte:
			b.minBytes += len(v)
		case protoreflect.EnumNumber:
			if item := elem.Enum().Values().ByNumber(v); item != nil {
				b.minBytes += len(item.Name())
			}
		}
		if b.minBytes > MaxJSON {
			return ErrExpansion
		}
	}
	return nil
}

func templateField(msg protoreflect.Message, fd protoreflect.FieldDescriptor) protoreflect.Value {
	switch {
	case fd.IsMap():
		key := fd.MapKey().Default()
		if fd.MapKey().Kind() == protoreflect.StringKind {
			key = protoreflect.ValueOfString("key")
		}
		entries := msg.Mutable(fd).Map()
		value := entries.NewValue()
		entries.Set(key.MapKey(), value)
		return value
	case fd.IsList():
		list := msg.Mutable(fd).List()
		value := list.NewElement()
		list.Append(value)
		return value
	default:
		value := msg.NewField(fd)
		msg.Set(fd, value)
		return value
	}
}
