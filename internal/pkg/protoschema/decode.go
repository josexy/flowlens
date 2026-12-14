package protoschema

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	MaxNodes = 8192
	MaxJSON  = 4 << 20
)

var ErrExpansion = errors.New("protobuf preview exceeds the field, depth or output limit")
var decodeSlots = make(chan struct{}, 2)

type Decoded struct {
	Message protoreflect.Message
	JSON    string
	Unknown bool
}

// Validate counts before dynamicpb expands packed data. Charge nested Any
// values against the same budget and resolve them exclusively in this schema.
type decodeBudget struct {
	ctx             context.Context
	schema          *Schema
	nodes, estimate int
	unknown         bool
}

func (b *decodeBudget) charge(cost int) error {
	b.nodes++
	b.estimate += cost
	if b.nodes > MaxNodes || b.estimate > MaxJSON {
		return ErrExpansion
	}
	return b.ctx.Err()
}

func (b *decodeBudget) check(md protoreflect.MessageDescriptor, data []byte, depth int) error {
	if depth >= MaxDepth {
		return ErrExpansion
	}
	var url string
	var value []byte
	anyMessage := md.FullName() == "google.protobuf.Any"
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return protowire.ParseError(n)
		}
		data = data[n:]
		n = protowire.ConsumeFieldValue(num, typ, data)
		if n < 0 {
			return protowire.ParseError(n)
		}
		field := md.Fields().ByNumber(num)
		if field == nil && md.ExtensionRanges().Has(num) {
			if ext, err := b.schema.Types.FindExtensionByNumber(md.FullName(), num); err == nil {
				field = ext.TypeDescriptor()
			}
		}
		cost := 32 + depth*2
		if field != nil {
			cost += len(field.JSONName())
		} else {
			b.unknown = true
		}
		if err := b.charge(cost); err != nil {
			return err
		}
		if field != nil && typ == protowire.BytesType {
			raw, _ := protowire.ConsumeBytes(data)
			switch {
			case anyMessage && num == 1:
				if len(raw) > 4096 {
					return ErrExpansion
				}
				url = string(raw)
			case anyMessage && num == 2:
				value = raw
			case field.Message() != nil:
				if err := b.check(field.Message(), raw, depth+1); err != nil {
					return err
				}
			case field.Kind() == protoreflect.StringKind:
				// Reserve the worst-case JSON escape cost without allocating a copy.
				size := len(raw)
				for _, c := range raw {
					if c < 32 || c == '"' || c == '\\' {
						size += 5
					}
				}
				if err := b.charge(size); err != nil {
					return err
				}
			case field.Kind() == protoreflect.BytesKind:
				if err := b.charge(4 * ((len(raw) + 2) / 3)); err != nil {
					return err
				}
			case field.IsList():
				if err := b.packed(field.Kind(), raw, cost); err != nil {
					return err
				}
			}
		} else if typ == protowire.StartGroupType && field != nil && field.Message() != nil {
			raw, _ := protowire.ConsumeGroup(num, data)
			if err := b.check(field.Message(), raw, depth+1); err != nil {
				return err
			}
		}
		data = data[n:]
	}
	if anyMessage && (url != "" || len(value) > 0) {
		mt, err := b.schema.Types.FindMessageByURL(url)
		if err != nil {
			return fmt.Errorf("unresolved Any %q: %w", url, err)
		}
		return b.check(mt.Descriptor(), value, depth+1)
	}
	return nil
}

func (b *decodeBudget) packed(kind protoreflect.Kind, raw []byte, cost int) error {
	for len(raw) > 0 {
		if err := b.charge(cost); err != nil {
			return err
		}
		n := 0
		switch kind {
		case protoreflect.Fixed32Kind, protoreflect.Sfixed32Kind, protoreflect.FloatKind:
			n = 4
		case protoreflect.Fixed64Kind, protoreflect.Sfixed64Kind, protoreflect.DoubleKind:
			n = 8
		default:
			_, n = protowire.ConsumeVarint(raw)
		}
		if n < 1 || n > len(raw) {
			return errors.New("malformed packed field")
		}
		raw = raw[n:]
	}
	return nil
}

func (s *Schema) Decode(ctx context.Context, name string, payload []byte) (Decoded, error) {
	select {
	case decodeSlots <- struct{}{}:
		defer func() { <-decodeSlots }()
	case <-ctx.Done():
		return Decoded{}, ctx.Err()
	}
	mt, err := s.Types.FindMessageByName(protoreflect.FullName(name))
	if err != nil {
		return Decoded{}, err
	}
	budget := decodeBudget{schema: s, ctx: ctx}
	if err = budget.check(mt.Descriptor(), payload, 0); err != nil {
		return Decoded{}, err
	}
	msg := mt.New()
	if err = (proto.UnmarshalOptions{Resolver: s.Types, RecursionLimit: MaxDepth}).Unmarshal(payload, msg.Interface()); err != nil {
		return Decoded{}, err
	}
	d := Decoded{Message: msg, Unknown: budget.unknown || hasUnknown(msg)}
	data, err := (protojson.MarshalOptions{Resolver: s.Types, Indent: "  "}).Marshal(msg.Interface())
	if err != nil {
		return d, err
	}
	if len(data) > MaxJSON {
		return d, ErrExpansion
	}
	d.JSON = string(data)
	return d, ctx.Err()
}

func hasUnknown(m protoreflect.Message) bool {
	unknown := len(m.GetUnknown()) != 0
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case f.IsMap():
			if f.MapValue().Message() != nil {
				v.Map().Range(func(_ protoreflect.MapKey, item protoreflect.Value) bool {
					unknown = unknown || hasUnknown(item.Message())
					return !unknown
				})
			}
		case f.Message() == nil:
		case f.IsList():
			l := v.List()
			for i := 0; i < l.Len() && !unknown; i++ {
				unknown = hasUnknown(l.Get(i).Message())
			}
		default:
			unknown = unknown || hasUnknown(v.Message())
		}
		return !unknown
	})
	return unknown
}

// ParseJSON rejects unrecognized keys, including those nested inside Any.
func (s *Schema) ParseJSON(name string, body []byte) (proto.Message, error) {
	mt, err := s.Types.FindMessageByName(protoreflect.FullName(name))
	if err != nil {
		return nil, err
	}
	msg := mt.New().Interface()
	if err = (protojson.UnmarshalOptions{Resolver: s.Types, RecursionLimit: MaxDepth}).Unmarshal(body, msg); err != nil {
		return nil, err
	}
	return msg, nil
}

// Template includes default scalar values, empty maps and lists. Optional
// presence and oneof alternatives remain unset until the user chooses them.
func (s *Schema) Template(path string) (string, error) {
	m, err := s.Method(path)
	if err != nil {
		return "", err
	}
	mt, err := s.Types.FindMessageByName(m.Input().FullName())
	if err != nil {
		return "", err
	}
	if m.Input().Fields().Len() > MaxNodes {
		return "", ErrExpansion
	}
	b, err := (protojson.MarshalOptions{Resolver: s.Types, EmitDefaultValues: true, AllowPartial: true, Indent: "  "}).Marshal(mt.New().Interface())
	if len(b) > MaxJSON {
		return "", ErrExpansion
	}
	return string(b), err
}
