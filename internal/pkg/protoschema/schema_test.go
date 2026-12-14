package protoschema

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

func put(t *testing.T, root, name, data string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOfflineClosure(t *testing.T) {
	root := t.TempDir()
	put(t, root, "chat.proto", `syntax="proto3"; package demo;
 import "model/base.proto";
 service Chat { rpc Watch(stream Input) returns (stream Output); }
 message Output { Input data=1; }`)
	put(t, root, "model/base.proto", `syntax="proto2"; package demo;
 import "google/protobuf/timestamp.proto";
 message Input { required string text=1; optional google.protobuf.Timestamp time=2; }`)
	put(t, root, "unused.proto", "invalid")
	list, err := Discover(t.Context(), root)
	if err != nil || !slices.Equal(list, []string{"chat.proto", "model/base.proto", "unused.proto"}) {
		t.Fatalf("files %v %v", list, err)
	}
	t.Setenv("PATH", "")
	s, err := Compile(t.Context(), []string{root}, []string{"chat.proto"})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Summary.Files) != 3 || len(s.Summary.Methods) != 1 || s.Summary.Methods[0] != (Method{"/demo.Chat/Watch", "demo.Input", "demo.Output", true, true}) {
		t.Fatal(s.Summary)
	}
	if _, err := protoregistry.GlobalTypes.FindMessageByName("demo.Input"); err == nil {
		t.Fatal("user type leaked globally")
	}
	if err := os.Rename(filepath.Join(root, "model"), filepath.Join(root, "moved")); err != nil {
		t.Fatal(err)
	}
	restored, err := Load(t.Context(), s.Data)
	if err != nil || restored.Digest != s.Digest {
		t.Fatalf("reopen: %v", err)
	}
	m, err := restored.Method("/demo.Chat/Watch")
	if err != nil || m.Input().Fields().ByName("time").Message().FullName() != "google.protobuf.Timestamp" {
		t.Fatal(m, err)
	}
	if _, err := restored.Method("/demo.Chat/watch"); err == nil {
		t.Fatal("case insensitive lookup")
	}
	if _, err := restored.Types.FindMessageByName("demo.Input"); err != nil {
		t.Fatal(err)
	}
	var set descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(s.Data, &set); err != nil {
		t.Fatal(err)
	}
	set.File = slices.DeleteFunc(set.File, func(f *descriptorpb.FileDescriptorProto) bool { return strings.HasPrefix(f.GetName(), "google/") })
	slices.Reverse(set.File)
	raw, err := proto.Marshal(&set)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Load(t.Context(), raw)
	if err != nil || again.Digest != s.Digest {
		t.Fatalf("standard imports or stable ordering: %v", err)
	}
}

func TestSourceValidation(t *testing.T) {
	ctx := t.Context()
	root, other := t.TempDir(), t.TempDir()
	put(t, root, "a.proto", `syntax="proto3"; message A{}`)
	put(t, root, "b.proto", `syntax="proto3"; message A{}`)
	put(t, other, "a.proto", `syntax="proto3"; message B{}`)
	put(t, root, "cycle.proto", `syntax="proto3"; import "loop.proto";`)
	put(t, root, "loop.proto", `syntax="proto3"; import "cycle.proto";`)
	put(t, root, "missing.proto", `syntax="proto3"; import "unknown.proto";`)
	put(t, root, "escape.proto", `syntax="proto3"; import "../secret.proto";`)
	put(t, root, "syntax.proto", "syntax = \"proto3\";\nmessage {\n")
	put(t, root, "directory/empty", "")
	for _, tc := range []struct{ files, code string }{
		{"a.proto b.proto", "A"}, {"missing.proto", "missing.proto imports unknown.proto"}, {"cycle.proto", "cycle"},
		{"escape.proto", "unsafe"}, {"syntax.proto", "syntax.proto:2:"}, {"directory", "regular file"},
		{"C:/other", "unsafe"}, {"/absolute", "unsafe"}, {`..\escape`, "unsafe"},
	} {
		t.Run(tc.files, func(t *testing.T) {
			if _, err := Compile(ctx, []string{root}, strings.Fields(tc.files)); err == nil || !strings.Contains(err.Error(), tc.code) {
				t.Fatalf("expected %q got %v", tc.code, err)
			}
		})
	}
	if _, err := Compile(ctx, []string{root, other}, []string{"a.proto"}); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatal(err)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Compile(cancelCtx, []string{root}, []string{"a.proto"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := Load(ctx, []byte{0xff}); err == nil {
		t.Fatal("bad set accepted")
	}
	if _, err := Compile(ctx, []string{root}, make([]string, MaxFiles+1)); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatal(err)
	}
	err := checkGraph(ctx, []string{"a"}, func(name string) ([]string, error) { return []string{name + "a"}, nil })
	if err == nil || !strings.Contains(err.Error(), "depth") {
		t.Fatal(err)
	}
	big := put(t, root, "large.proto", "")
	if err := os.Truncate(big, MaxBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(ctx, []string{root}, []string{"large.proto"}); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatal(err)
	}
}

func TestUnsafeLink(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	put(t, other, "a.proto", `syntax="proto3"; message A{}`)
	link := filepath.Join(root, "outside")
	if err := os.Symlink(other, link); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		// Junction creation does not require the symbolic link privilege.
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			"New-Item -ItemType Junction -Path $env:PROTO_LINK -Target $env:PROTO_TARGET -ErrorAction Stop")
		cmd.Env = append(os.Environ(), "PROTO_LINK="+link, "PROTO_TARGET="+other)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("create test junction: %s: %v", out, err)
		}
	}
	if _, err := Compile(t.Context(), []string{root}, []string{"outside/a.proto"}); err == nil {
		t.Fatal("escaped source root")
	}
}

func TestDescriptorErrors(t *testing.T) {
	fd := &descriptorpb.FileDescriptorProto{Name: proto.String("same.proto"), Dependency: []string{"missing.proto"}}
	for i, set := range [][]*descriptorpb.FileDescriptorProto{{fd}, {fd, {Name: fd.Name}}} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			if _, err := link(t.Context(), set); err == nil {
				t.Fatal("invalid descriptors accepted")
			}
		})
	}
}

func TestNormalizeEndpoint(t *testing.T) {
	for src, want := range map[string]string{
		"HTTPS://Chat.Example./": "https://chat.example:443", "http://chat.example": "http://chat.example:80",
		"http://[2001:db8::0001]:0051": "http://[2001:db8::1]:51", "https://bücher.de": "https://xn--bcher-kva.de:443",
	} {
		if got, err := Endpoint(src); err != nil || got != want {
			t.Errorf("%s got %s, %v", src, got, err)
		}
	}
	for _, src := range []string{"host:443", "https://user@example", "http://host:0", "http://a:70000", "https://a/b", "https://a?b", "https://[name]", "http://2001:db8::1"} {
		if got, err := Endpoint(src); err == nil {
			t.Errorf("%s got %s", src, got)
		}
	}
}

func TestBindingRanks(t *testing.T) {
	const host = "https://a:443"
	const path = "/test.Chat/Watch"
	methods := []Method{{Path: path}, {Path: "/test.Chat/Get"}, {Path: "/test.Other/A"}}
	scope := func(id, kind string) Target {
		return Target{Ref: Ref{SetID: id}, Methods: methods, Binding: Binding{Endpoint: host, Scope: kind, ID: id, Enabled: true}}
	}
	global := scope("global", "")
	global.Unbound = true
	targets := []Target{global, scope("default", ""), scope("service", "test.Chat"), scope("method", path)}
	catalog := NewCatalog(targets)
	for _, tc := range []struct {
		host, path, id string
		state          MatchState
	}{
		{"https://A", path, "method", Matched}, {host, "/test.Chat/Get", "service", Matched},
		{host, "/test.Other/A", "default", Matched}, {"http://a:443", path, "global", Matched},
		{"https://a:8443", path, "global", Matched}, {host, "/test.Chat/watch", "service", Unavailable},
		{host, "/test.Other/Missing", "default", Unavailable}, {"", "/test.Chat/Get", "", Unmatched},
		{host, "/prefix/test.Chat/Watch", "", Unmatched}, {"https://b", "/test.Chat/watch", "", Unmatched},
	} {
		if m := catalog.Resolve(tc.host, tc.path); m.State != tc.state || m.Ref.SetID != tc.id {
			t.Errorf("%+v got %+v", tc, m)
		}
	}
	targets = append(targets, scope("method", path))
	if NewCatalog(targets).Resolve(host, path).State != Matched {
		t.Fatal("duplicate should collapse")
	}
	targets = append(targets, scope("other", path))
	c := NewCatalog(targets)
	if got := c.Resolve(host, path); got.State != Ambiguous || len(c.Candidates(host, path)) != 2 {
		t.Fatal(got)
	}
	targets[len(targets)-1].Binding.Enabled = false
	if got := NewCatalog(targets).Resolve(host, path); got.Ref.SetID != "method" {
		t.Fatal(got)
	}
	missing := scope("missing", path)
	missing.Methods = nil
	if got := NewCatalog([]Target{global, missing}).Resolve(host, path); got.State != Unavailable {
		t.Fatal(got)
	}
}

func TestProtoViews(t *testing.T) {
	root := t.TempDir()
	put(t, root, "demo.proto", `syntax="proto3";package test;import "google/protobuf/any.proto";
 message Item{optional int64 id=1;oneof choice{string note=2;bytes raw=3;}}
 message Input{map<string,Item> data=1; Item item=2; google.protobuf.Any extra=3;repeated int32 large=4; Input next=5;}`)
	s, err := Compile(t.Context(), []string{root}, []string{"demo.proto"})
	if err != nil {
		t.Fatal(err)
	}
	json := `{"data":{"k":{"id":"9007199254740993","raw":"/w=="}},"item":{"id":0,"note":"hello"},"extra":{"@type":"type.googleapis.com/test.Item","note":"ok"}}`
	msg, err := s.ParseJSON("test.Input", []byte(json))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := proto.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := s.Decode(t.Context(), "test.Input", raw)
	if err != nil || decoded.Unknown {
		t.Fatal(decoded, err)
	}
	for _, part := range []string{`"9007199254740993"`, `"/w=="`, `"0"`, `"@type"`} {
		if !strings.Contains(decoded.JSON, part) {
			t.Fatal(decoded.JSON)
		}
	}
	if _, err = s.ParseJSON("test.Input", []byte(`{"item":{"unrecognized":1}}`)); err == nil {
		t.Fatal("ignored JSON field")
	}
	if _, err = s.ParseJSON("test.Item", []byte(`{"note":"a","raw":"Yg=="}`)); err == nil {
		t.Fatal("two oneof values")
	}
	field := func(n protowire.Number, data []byte) []byte {
		return protowire.AppendBytes(protowire.AppendTag(nil, n, 2), data)
	}
	unknown := []byte{0x60, 1}
	a := append(field(1, []byte("type.googleapis.com/test.Item")), field(2, unknown)...)
	for _, raw := range [][]byte{field(3, a), field(2, unknown), field(1, field(2, unknown))} {
		d, err := s.Decode(t.Context(), "test.Input", raw)
		if err != nil || !d.Unknown {
			t.Fatal(d, err)
		}
	}
	if _, err = s.Decode(t.Context(), "test.Input", field(3, field(1, []byte("https://example.test/missing")))); err == nil {
		t.Fatal("unresolved Any")
	}
	if _, err = s.Decode(t.Context(), "test.Input", field(4, bytes.Repeat([]byte{1}, MaxNodes+1))); !errors.Is(err, ErrExpansion) {
		t.Fatal(err)
	}
	if _, err = s.Decode(t.Context(), "test.Item", field(3, make([]byte, MaxJSON))); !errors.Is(err, ErrExpansion) {
		t.Fatal(err)
	}
	nested := []byte{}
	for range MaxDepth + 1 {
		nested = field(5, nested)
	}
	if _, err = s.Decode(t.Context(), "test.Input", nested); !errors.Is(err, ErrExpansion) {
		t.Fatal(err)
	}
	if _, err = s.Decode(t.Context(), "test.Input", field(2, []byte("wrong schema"))); err == nil {
		t.Fatal("malformed child accepted")
	}
}
