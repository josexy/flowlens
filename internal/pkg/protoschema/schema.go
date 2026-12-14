// Package protoschema compiles private, reproducible Protobuf definitions.
package protoschema

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bufbuild/protocompile"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

const (
	MaxFiles = 1024
	MaxBytes = 32 << 20
	MaxDepth = 64
)

type Method struct {
	Path, Input, Output              string
	ClientStreaming, ServerStreaming bool
}

type Summary struct {
	Files, Packages, Messages []string
	Methods                   []Method
}

type Schema struct {
	Summary Summary
	Data    []byte
	Digest  string
	Files   *protoregistry.Files
	Types   *dynamicpb.Types
}

func (s *Schema) Method(path string) (protoreflect.MethodDescriptor, error) {
	service, name, ok := ParseMethod(path)
	if !ok {
		return nil, fmt.Errorf("invalid method path %q", path)
	}
	d, err := s.Files.FindDescriptorByName(service)
	if err == nil {
		if svc, ok := d.(protoreflect.ServiceDescriptor); ok {
			if m := svc.Methods().ByName(name); m != nil {
				return m, nil
			}
		}
	}
	return nil, fmt.Errorf("method %s not found", path)
}

func ParseMethod(path string) (protoreflect.FullName, protoreflect.Name, bool) {
	svc, m, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	service, method := protoreflect.FullName(svc), protoreflect.Name(m)
	return service, method, ok && strings.HasPrefix(path, "/") && service.IsValid() && method.IsValid()
}

func (s *Summary) addMessages(msgs protoreflect.MessageDescriptors) {
	for i := 0; i < msgs.Len(); i++ {
		msg := msgs.Get(i)
		if !msg.IsMapEntry() {
			s.Messages = append(s.Messages, string(msg.FullName()))
			s.addMessages(msg.Messages())
		}
	}
}

func summarize(files *protoregistry.Files) Summary {
	var summary Summary
	files.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		summary.Files = append(summary.Files, fd.Path())
		summary.Packages = append(summary.Packages, string(fd.Package()))
		summary.addMessages(fd.Messages())
		for i := 0; i < fd.Services().Len(); i++ {
			s := fd.Services().Get(i)
			for j := 0; j < s.Methods().Len(); j++ {
				m := s.Methods().Get(j)
				summary.Methods = append(summary.Methods, Method{
					Path: "/" + string(s.FullName()) + "/" + string(m.Name()), Input: string(m.Input().FullName()), Output: string(m.Output().FullName()), ClientStreaming: m.IsStreamingClient(), ServerStreaming: m.IsStreamingServer(),
				})
			}
		}
		return true
	})
	slices.Sort(summary.Files)
	slices.Sort(summary.Packages)
	summary.Packages = slices.Compact(summary.Packages)
	slices.Sort(summary.Messages)
	slices.SortFunc(summary.Methods, func(a, b Method) int { return strings.Compare(a.Path, b.Path) })
	return summary
}

var standard = protocompile.WithStandardImports(protocompile.ResolverFunc(func(string) (protocompile.SearchResult, error) {
	return protocompile.SearchResult{}, protoregistry.NotFound
}))

// checkGraph also accounts for the longest path to a shared dependency.
func checkGraph(ctx context.Context, entries []string, resolve func(string) ([]string, error)) error {
	if len(entries) == 0 {
		return errors.New("no protobuf files selected")
	}
	if len(entries) > MaxFiles {
		return fmt.Errorf("protobuf file limit %d exceeded", MaxFiles)
	}
	depth := make(map[string]int)
	var visit func(string, int) (int, error)
	visit = func(name string, level int) (int, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if level > MaxDepth {
			return 0, fmt.Errorf("import depth exceeds %d at %s", MaxDepth, name)
		}
		if d, ok := depth[name]; ok {
			if d == 0 {
				return 0, fmt.Errorf("import cycle at %s", name)
			}
			if d+level-1 > MaxDepth {
				return 0, fmt.Errorf("import depth exceeds %d at %s", MaxDepth, name)
			}
			return d, nil
		}
		if len(depth) >= MaxFiles {
			return 0, fmt.Errorf("protobuf file limit %d exceeded", MaxFiles)
		}
		if err := validName(name); err != nil {
			return 0, err
		}
		depth[name] = 0
		deps, err := resolve(name)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", name, err)
		}
		longest := 1
		for _, dep := range deps {
			n, err := visit(dep, level+1)
			if err != nil {
				return 0, fmt.Errorf("%s imports %w", name, err)
			}
			longest = max(longest, n+1)
		}
		depth[name] = longest
		return longest, nil
	}
	for _, name := range entries {
		if _, err := visit(name, 1); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// Load links a binary FileDescriptorSet in isolation. Never resolve missing
// application dependencies against types linked into the FlowLens binary.
func Load(ctx context.Context, raw []byte) (*Schema, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(raw) > MaxBytes {
		return nil, fmt.Errorf("descriptor set exceeds %d bytes", MaxBytes)
	}
	// A tiny repeated empty record still allocates a whole descriptor.
	// Bound the record count before the protobuf runtime allocates it.
	count := 0
	for rest := raw; len(rest) > 0; {
		number, _, n := protowire.ConsumeField(rest)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		if number == 1 {
			count++
			if count > MaxFiles {
				return nil, fmt.Errorf("protobuf file limit %d exceeded", MaxFiles)
			}
		}
		rest = rest[n:]
	}
	var set descriptorpb.FileDescriptorSet
	opts := proto.UnmarshalOptions{RecursionLimit: 128, Resolver: new(protoregistry.Types)}
	if err := opts.Unmarshal(raw, &set); err != nil {
		return nil, fmt.Errorf("decode descriptor set: %w", err)
	}
	return link(ctx, set.File)
}

func link(ctx context.Context, input []*descriptorpb.FileDescriptorProto) (*Schema, error) {
	files := make(map[string]*descriptorpb.FileDescriptorProto)
	var names []string
	for _, fd := range input {
		if fd == nil {
			return nil, errors.New("nil file descriptor")
		}
		name := fd.GetName()
		if prev := files[name]; prev != nil {
			if !proto.Equal(prev, fd) {
				return nil, fmt.Errorf("conflicting file %s", name)
			}
			continue
		}
		files[name] = fd
		names = append(names, name)
	}
	err := checkGraph(ctx, names, func(name string) ([]string, error) {
		fd := files[name]
		if fd == nil {
			r, err := standard.FindFileByPath(name)
			if err != nil || r.Desc == nil {
				return nil, errors.New("missing descriptor")
			}
			fd = protodesc.ToFileDescriptorProto(r.Desc)
			files[name] = fd
		}
		return fd.Dependency, nil
	})
	if err != nil {
		return nil, err
	}
	var set descriptorpb.FileDescriptorSet
	for _, fd := range files {
		fd.SourceCodeInfo = nil
		set.File = append(set.File, fd)
	}
	slices.SortFunc(set.File, func(a, b *descriptorpb.FileDescriptorProto) int { return strings.Compare(a.GetName(), b.GetName()) })
	if proto.Size(&set) > MaxBytes {
		return nil, fmt.Errorf("descriptor set exceeds %d bytes", MaxBytes)
	}
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(&set)
	if err != nil {
		return nil, err
	}
	registry, err := protodesc.NewFiles(&set)
	if err != nil {
		return nil, fmt.Errorf("link descriptor set: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	hash := sha256.New()
	hash.Write([]byte("flowlens-descriptors-v1\x00"))
	hash.Write(data)
	return &Schema{Summary: summarize(registry), Data: data, Digest: hex.EncodeToString(hash.Sum(nil)), Files: registry, Types: dynamicpb.NewTypes(registry)}, nil
}
