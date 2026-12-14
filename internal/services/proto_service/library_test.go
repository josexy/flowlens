package protoservice

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
)

const chat = `syntax="proto3"; package demo; service Chat { rpc Watch(Input) returns (stream Output); } message Input {} message Output { `
const path = "/demo.Chat/Watch"

func openTest(t *testing.T, dbPath string) *Service {
	t.Helper()
	db, err := database.OpenAt(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := New(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func source(t *testing.T, dir, content string) Set {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "api.proto"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return NewSet("Demo", Source{Roots: []string{dir}, Entries: []string{"api.proto"}})
}

func commit(t *testing.T, s *Service, draft Set) Set {
	t.Helper()
	p, err := s.Preview(t.Context(), draft, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Commit(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestLibraryReplaceInPlace(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "storage.db")
	s := openTest(t, dbPath)
	dir := t.TempDir()
	draft := source(t, dir, chat+"string name=1;}")
	draft.Bindings = []protoschema.Binding{{Enabled: true, Endpoint: "https://Host"}}
	v1 := commit(t, s, draft)
	if v1.Generation != 1 || v1.Digest == "" {
		t.Fatal(v1)
	}
	same := commit(t, s, v1)
	if same.Ref() != v1.Ref() || same.Digest != v1.Digest {
		t.Fatal("identical content changed the definition")
	}
	if _, err := s.Update(ctx, v1); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	before := s.Catalog()
	match := before.Resolve("https://host", path)
	if match.State != protoschema.Matched || match.Ref != same.Ref() {
		t.Fatal(match)
	}
	source(t, dir, "syntax = broken;")
	if _, err := s.Preview(ctx, same, nil); err == nil || s.Catalog() != before {
		t.Fatal("bad refresh changed state")
	}
	source(t, dir, chat+"int32 name=2;}")
	p, err := s.Preview(ctx, same, nil)
	if err != nil || len(p.Changes()) != 1 {
		t.Fatal(p, err)
	}
	source(t, dir, "invalid")
	// Force a real transaction failure after updating the definition.
	if _, err := s.db.Exec(`CREATE TRIGGER inject BEFORE DELETE ON proto_bindings BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(ctx, p); err == nil || s.Catalog() != before {
		t.Fatal("failed transaction leaked into snapshot")
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTest(t, dbPath)
	if s.Sets()[0].Digest != same.Digest {
		t.Fatal("rollback lost original definition")
	}
	if _, err := s.db.Exec("DROP TRIGGER inject"); err != nil {
		t.Fatal(err)
	}
	source(t, dir, chat+"int32 name=2;}")
	preview, err := s.Preview(ctx, same, nil)
	if err != nil {
		t.Fatal(err)
	}
	source(t, dir, "changed after preview")
	old, err := s.Schema(ctx, same.Ref())
	if err != nil {
		t.Fatal(err)
	}
	v2, err := s.Commit(ctx, preview)
	if err != nil || v2.Digest == same.Digest || v2.Ref() != same.Ref() {
		t.Fatal(err)
	}
	if _, err := s.Commit(ctx, preview); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if before.Resolve("https://host", path) != match || s.Catalog().Resolve("https://host", path).Ref != v2.Ref() {
		t.Fatal("refresh changed the set link")
	}
	fresh, err := s.Schema(ctx, match.Ref)
	if err != nil || fresh.Digest != v2.Digest || old.Digest != same.Digest {
		t.Fatal("cache or in-flight schema changed unexpectedly", err)
	}
	if err := os.Rename(filepath.Join(dir, "api.proto"), filepath.Join(dir, "moved")); err != nil {
		t.Fatal(err)
	}
	s.db.Close()
	s = openTest(t, dbPath)
	current, err := s.Schema(ctx, match.Ref)
	if err != nil {
		t.Fatal(err)
	}
	md, err := current.Method(path)
	if err != nil || md.Output().Fields().Get(0).Number() != 2 {
		t.Fatal(md, err)
	}
	v2.Enabled = false
	off, err := s.Update(ctx, v2)
	if err != nil || s.Catalog().Resolve("https://host", path).State != protoschema.Unmatched {
		t.Fatal(err)
	}
	// A metadata-only update must preserve the definition even on a cold read.
	s.db.Close()
	s = openTest(t, dbPath)
	if _, err := s.SchemaForCall(ctx, match.Ref); !errors.Is(err, ErrUnavailable) {
		t.Fatal("disabled definition was available for a new call", err)
	}
	acquired, err := s.Schema(ctx, match.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, off.ID, off.Generation); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Schema(ctx, match.Ref); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := acquired.Method(path); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"proto_sets", "proto_bindings"} {
		var count int
		if err := s.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatal(table, err, count)
		}
	}
}

func TestLibraryReopensReflectedDefinition(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "library.db")
	s := openTest(t, dbPath)
	src := source(t, t.TempDir(), chat+"string text=1;}").Source
	local, err := protoschema.Compile(ctx, src.Roots, src.Entries)
	if err != nil {
		t.Fatal(err)
	}
	draft := NewSet("Chat", Source{ReflectionEndpoint: "https://chat.test"})
	preview, err := s.Preview(ctx, draft, local.Data)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.Commit(ctx, preview)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Bindings) != 1 || saved.Source.ReflectionEndpoint != "https://chat.test:443" {
		t.Fatal("missing reflection source or endpoint binding", saved)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTest(t, dbPath)
	set := s.Sets()[0]
	if set.Source.ReflectionEndpoint != saved.Source.ReflectionEndpoint || len(set.Source.Entries) != 0 || len(set.Source.Roots) != 0 {
		t.Fatal("unexpected reflection source", set.Source)
	}
	set.Name = "Renamed"
	if _, err := s.Update(ctx, set); err != nil {
		t.Fatal(err)
	}
	m := s.Catalog().Resolve("https://chat.test", path)
	if m.State != protoschema.Matched || m.Ref != saved.Ref() || m.BindingID != saved.Bindings[0].ID {
		t.Fatal("lost endpoint binding", m)
	}
	if schema, err := s.Schema(ctx, m.Ref); err != nil || schema.Digest != saved.Digest {
		t.Fatal("lost stored schema", err)
	}
}

func TestLibraryRejectsMissingSource(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "library.db"))
	draft := source(t, t.TempDir(), chat+"}")
	valid := commit(t, s, draft)
	unbound := commit(t, s, NewSet("Unbound", draft.Source))
	scoped := NewSet("Scoped", draft.Source)
	scoped.Bindings = []protoschema.Binding{{Enabled: true, Endpoint: "https://chat.test"}}
	bound := commit(t, s, scoped)
	if _, err := s.db.Exec(`UPDATE proto_sets SET source_json='{}' WHERE id IN (?, ?)`, unbound.ID, bound.ID); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	if m := reopened.Catalog().Resolve("https://other.test", path); m.State != protoschema.Matched || m.Ref != valid.Ref() {
		t.Fatal("invalid source interfered with automatic matching", m)
	}
	if m := reopened.Catalog().Resolve("https://chat.test", path); m.State != protoschema.Unavailable || m.Ref != bound.Ref() {
		t.Fatal("unavailable endpoint binding must prevent fallback", m)
	}
	if _, err := reopened.Schema(ctx, unbound.Ref()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing source: %v", err)
	}
}

func TestLibraryIsolation(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "db"))
	a := commit(t, s, source(t, t.TempDir(), chat+"string name=1;}"))
	b := commit(t, s, source(t, t.TempDir(), chat+"int32 code=1;}"))
	if m := s.Catalog().Resolve("https://host", path); m.State != protoschema.Ambiguous {
		t.Fatal(m)
	}
	b.Bindings = []protoschema.Binding{{Endpoint: "http://host:50051", Enabled: false}}
	if _, err := s.Update(ctx, b); err != nil {
		t.Fatal(err)
	}
	if m := s.Catalog().Resolve("https://host", path); m.Ref.SetID != a.ID {
		t.Fatal(m)
	}
	msgOnly := commit(t, s, source(t, t.TempDir(), `syntax="proto3"; package demo; message Input {}`))
	if len(msgOnly.Summary.Methods) != 0 {
		t.Fatal(msgOnly)
	}
	altered := s.Sets()
	altered[0].Summary.Methods[0].Path = "mutated"
	if s.Sets()[0].Summary.Methods[0].Path != path {
		t.Fatal("shared mutable snapshot")
	}
	p, err := s.Preview(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.expires = time.Time{}
	if _, err := s.Commit(ctx, p); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}
