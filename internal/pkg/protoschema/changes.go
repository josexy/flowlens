package protoschema

import (
	"fmt"
	"slices"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func signatures(s *Schema) map[string]string {
	values := make(map[string]string)
	for _, m := range s.Summary.Methods {
		values[m.Path] = fmt.Sprintf("%s → %s (stream %t/%t)", m.Input, m.Output, m.ClientStreaming, m.ServerStreaming)
	}
	for _, name := range s.Summary.Messages {
		typ, err := s.Types.FindMessageByName(protoreflect.FullName(name))
		if err != nil {
			continue
		}
		fields := typ.Descriptor().Fields()
		for i := 0; i < fields.Len(); i++ {
			f := fields.Get(i)
			kind := f.Kind().String()
			if f.Message() != nil {
				kind = string(f.Message().FullName())
			}
			if f.Enum() != nil {
				kind = string(f.Enum().FullName())
			}
			values[string(f.FullName())] = fmt.Sprintf("#%d %s %s", f.Number(), f.Cardinality(), kind)
		}
	}
	return values
}

// Changes lists method and field differences for the import preview.
func Changes(before, after *Schema) []string {
	old, next := signatures(before), signatures(after)
	var out []string
	for name, v := range old {
		if n, ok := next[name]; !ok {
			out = append(out, "- "+name+" "+v)
		} else if n != v {
			out = append(out, name+" "+v+" → "+n)
		}
	}
	for name, v := range next {
		if _, ok := old[name]; !ok {
			out = append(out, "+ "+name+" "+v)
		}
	}
	slices.Sort(out)
	return out
}
