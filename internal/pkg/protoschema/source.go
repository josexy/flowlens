package protoschema

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bufbuild/protocompile"
	"github.com/bufbuild/protocompile/parser"
	"github.com/bufbuild/protocompile/reporter"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

func validName(name string) error {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(name)) {
		return fmt.Errorf("unsafe protobuf path %q", name)
	}
	return nil
}

// Discover offers entry files separately from their import roots.
func Discover(ctx context.Context, dir string) ([]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var paths []string
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(name, ".proto") {
			if err := validName(name); err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("%q is not a regular file", name)
			}
			if len(paths) >= MaxFiles {
				return fmt.Errorf("protobuf file limit %d exceeded", MaxFiles)
			}
			paths = append(paths, name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(paths)
	return paths, nil
}

func readRegular(ctx context.Context, root *os.Root, name string, limit int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path := filepath.FromSlash(name)
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	if info.Size() > int64(limit) {
		return nil, fmt.Errorf("protobuf input exceeds %d bytes", MaxBytes)
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !actual.Mode().IsRegular() || !os.SameFile(info, actual) {
		return nil, fmt.Errorf("file changed while opening %s", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("protobuf input exceeds %d bytes", MaxBytes)
	}
	return data, ctx.Err()
}

// Read and validate the dependency closure once. Compilation runs only on
// immutable inputs and can never search the process working directory.
func Compile(ctx context.Context, dirs, entries []string) (*Schema, error) {
	if len(dirs) == 0 || len(dirs) > MaxFiles {
		return nil, fmt.Errorf("expected 1 to %d include roots", MaxFiles)
	}
	var roots []*os.Root
	defer func() {
		for _, root := range roots {
			root.Close()
		}
	}()
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			return nil, err
		}
		roots = append(roots, root)
	}
	inputs := make(map[string]protocompile.SearchResult)
	left := MaxBytes
	err := checkGraph(ctx, entries, func(name string) ([]string, error) {
		var src []byte
		found := false
		for _, root := range roots {
			raw, err := readRegular(ctx, root, name, left)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if found && !bytes.Equal(src, raw) {
				return nil, errors.New("conflicting input in include roots")
			}
			src, found = raw, true
		}
		if !found {
			result, err := standard.FindFileByPath(name)
			if err != nil || result.Desc == nil {
				return nil, errors.New("file not found in include roots")
			}
			inputs[name] = result
			return protodesc.ToFileDescriptorProto(result.Desc).Dependency, nil
		}
		left -= len(src)
		handler := reporter.NewHandler(nil)
		ast, err := parser.Parse(name, bytes.NewReader(src), handler)
		if err != nil {
			return nil, err
		}
		parsed, err := parser.ResultFromAST(ast, true, handler)
		if err != nil {
			return nil, err
		}
		inputs[name] = protocompile.SearchResult{ParseResult: parsed}
		return parsed.FileDescriptorProto().Dependency, nil
	})
	if err != nil {
		return nil, err
	}
	compiler := protocompile.Compiler{
		MaxParallelism: 4,
		Resolver: protocompile.WithStandardImports(protocompile.ResolverFunc(func(name string) (protocompile.SearchResult, error) {
			if r, ok := inputs[name]; ok {
				return r, nil
			}
			return protocompile.SearchResult{}, protoregistry.NotFound
		})),
	}
	linked, err := compiler.Compile(ctx, entries...)
	if err != nil {
		return nil, err
	}
	descriptors := make(map[string]*descriptorpb.FileDescriptorProto)
	var add func(protoreflect.FileDescriptor)
	add = func(file protoreflect.FileDescriptor) {
		if _, ok := descriptors[file.Path()]; ok {
			return
		}
		descriptors[file.Path()] = protodesc.ToFileDescriptorProto(file)
		for i := 0; i < file.Imports().Len(); i++ {
			add(file.Imports().Get(i).FileDescriptor)
		}
	}
	for _, file := range linked {
		add(file)
	}
	fds := make([]*descriptorpb.FileDescriptorProto, 0, len(descriptors))
	for _, fd := range descriptors {
		fds = append(fds, fd)
	}
	return link(ctx, fds)
}
