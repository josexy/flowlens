// Package protoservice owns the local Proto Library. Source trees are read
// only for an explicit import or refresh. Every use thereafter is offline.
package protoservice

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/josexy/flowlens/internal/pkg/compresspool"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
)

var (
	ErrConflict    = errors.New("the Proto Library changed, reload before saving")
	ErrUnavailable = errors.New("protobuf definition unavailable")
)

// Source retains only the inputs required to repeat an explicit refresh.
type Source struct {
	Roots, Entries     []string
	ReflectionEndpoint string
}

type Set struct {
	ID, Name           string
	Generation         int64
	Enabled, AutoMatch bool
	Source             Source
	Bindings           []protoschema.Binding
	Digest             string
	Summary            protoschema.Summary
	Problem            string
}

func NewSet(name string, source Source) Set {
	return Set{Name: name, Source: source, Enabled: true, AutoMatch: true}
}

func (s Set) Ref() protoschema.Ref { return protoschema.Ref{SetID: s.ID} }

func (s Set) Clone() Set {
	s.Source.Entries = slices.Clone(s.Source.Entries)
	s.Source.Roots = slices.Clone(s.Source.Roots)
	s.Bindings = slices.Clone(s.Bindings)
	s.Summary.Files = slices.Clone(s.Summary.Files)
	s.Summary.Packages = slices.Clone(s.Summary.Packages)
	s.Summary.Messages = slices.Clone(s.Summary.Messages)
	s.Summary.Methods = slices.Clone(s.Summary.Methods)
	return s
}

type snapshot struct {
	sets    []Set
	catalog *protoschema.Catalog
}

func (s *snapshot) find(id string) (Set, bool) {
	for _, item := range s.sets {
		if item.ID == id {
			return item, true
		}
	}
	return Set{}, false
}

func index(sets []Set) *snapshot {
	var targets []protoschema.Target
	for _, s := range sets {
		if !s.Enabled {
			continue
		}
		if len(s.Bindings) == 0 && s.AutoMatch && s.Problem == "" {
			targets = append(targets, protoschema.Target{Unbound: true, Ref: s.Ref(), Methods: s.Summary.Methods})
		}
		for _, b := range s.Bindings {
			targets = append(targets, protoschema.Target{Ref: s.Ref(), Methods: s.Summary.Methods, Binding: b})
		}
	}
	return &snapshot{sets: sets, catalog: protoschema.NewCatalog(targets)}
}

type Service struct {
	db      *sql.DB
	writeMu sync.Mutex
	current atomic.Pointer[snapshot]
	cacheMu sync.Mutex
	recent  []cached
}

func New(ctx context.Context, db *sql.DB) (*Service, error) {
	sets, err := load(ctx, db)
	if err != nil {
		return nil, err
	}
	s := &Service{db: db}
	s.current.Store(index(sets))
	return s, nil
}

func (s *Service) Sets() []Set {
	items := s.current.Load().sets
	result := make([]Set, len(items))
	for i, v := range items {
		result[i] = v.Clone()
	}
	return result
}

func (s *Service) Catalog() *protoschema.Catalog { return s.current.Load().catalog }

type cached struct {
	ref    protoschema.Ref
	schema *protoschema.Schema
}

func (s *Service) acquire(ref protoschema.Ref, digest string, insert *protoschema.Schema, forCall bool) *protoschema.Schema {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	set, ok := s.current.Load().find(ref.SetID)
	if !ok || set.Digest != digest || set.Problem != "" || forCall && !set.Enabled {
		return nil
	}
	for i, c := range s.recent {
		if c.ref == ref && c.schema.Digest == digest {
			copy(s.recent[1:i+1], s.recent[:i])
			s.recent[0] = c
			return c.schema
		}
	}
	if insert == nil {
		return nil
	}
	s.recent = append([]cached{{ref, insert}}, s.recent...)
	budget := 64 << 20
	for i, c := range s.recent {
		budget -= len(c.schema.Data) * 4
		if i >= 4 || budget < 0 {
			clear(s.recent[i:])
			s.recent = s.recent[:i]
			break
		}
	}
	return insert
}

// Schema keeps disabled definitions readable for inspection and refresh.
func (s *Service) Schema(ctx context.Context, ref protoschema.Ref) (*protoschema.Schema, error) {
	return s.schema(ctx, ref, false)
}

// SchemaForCall checks the enabled state when acquiring a definition for a
// new invocation. A running call keeps its immutable schema across changes.
func (s *Service) SchemaForCall(ctx context.Context, ref protoschema.Ref) (*protoschema.Schema, error) {
	return s.schema(ctx, ref, true)
}

func (s *Service) schema(ctx context.Context, ref protoschema.Ref, forCall bool) (*protoschema.Schema, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	set, ok := s.current.Load().find(ref.SetID)
	if !ok || set.Problem != "" || forCall && !set.Enabled {
		return nil, ErrUnavailable
	}
	if hit := s.acquire(ref, set.Digest, nil, forCall); hit != nil {
		return hit, nil
	}
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT descriptors FROM proto_sets
  WHERE id=? AND digest=? AND length(descriptors)<=?`, ref.SetID, set.Digest, protoschema.MaxBytes+(1<<20)).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	decoder, err := compresspool.AcquireZstdDecoder(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(decoder, protoschema.MaxBytes+1))
	compresspool.ReleaseZstdDecoder(decoder)
	if err != nil {
		return nil, fmt.Errorf("read descriptor set: %w", err)
	}
	schema, err := protoschema.Load(ctx, raw)
	if err != nil {
		return nil, err
	}
	if schema.Digest != set.Digest {
		return nil, fmt.Errorf("%w: descriptor digest mismatch", ErrUnavailable)
	}
	if hit := s.acquire(ref, set.Digest, schema, forCall); hit != nil {
		return hit, nil
	}
	return nil, ErrUnavailable
}

// Preview is a time-limited proposal. Mutable UI state never becomes the
// source for a commit after the user has inspected the preview.
type Preview struct {
	owner    *Service
	expires  time.Time
	proposed Set
	data     []byte // compressed commit payload, without the linked descriptor graph
	changes  []string
}

func (p *Preview) Proposed() Set            { return p.proposed.Clone() }
func (p *Preview) Changes() []string        { return slices.Clone(p.changes) }
func (p *Preview) Remaining() time.Duration { return max(0, time.Until(p.expires)) }

func (s *Service) Preview(ctx context.Context, draft Set, reflected []byte) (*Preview, error) {
	set := draft.Clone()
	previous, exists := s.current.Load().find(set.ID)
	if set.ID != "" {
		if !exists || previous.Generation != set.Generation {
			return nil, ErrConflict
		}
	} else {
		set.ID = uuid.NewString()
		set.Generation = 0
	}
	var schema *protoschema.Schema
	var err error
	src := set.Source
	if src.ReflectionEndpoint != "" {
		endpoint, e := protoschema.Endpoint(src.ReflectionEndpoint)
		if e != nil {
			return nil, e
		}
		set.Source = Source{ReflectionEndpoint: endpoint}
		if set.Generation == 0 && len(set.Bindings) == 0 {
			set.Bindings = []protoschema.Binding{{Endpoint: endpoint, Enabled: true}}
		}
		schema, err = protoschema.Load(ctx, reflected)
	} else {
		schema, err = protoschema.Compile(ctx, src.Roots, src.Entries)
	}
	if err != nil {
		return nil, err
	}
	var changes []string
	if exists && previous.Digest != schema.Digest {
		before, e := s.Schema(ctx, previous.Ref())
		if e != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			changes = append(changes, e.Error())
		} else {
			changes = protoschema.Changes(before, schema)
		}
	}
	set.Digest, set.Summary, set.Problem = schema.Digest, schema.Summary, ""
	if err := normalize(&set); err != nil {
		return nil, err
	}
	for _, binding := range set.Bindings {
		if binding.Scope == "" {
			continue
		}
		if !slices.ContainsFunc(schema.Summary.Methods, func(m protoschema.Method) bool {
			return m.Path == binding.Scope || strings.HasPrefix(m.Path, "/"+binding.Scope+"/")
		}) {
			changes = append(changes, "! "+binding.Endpoint+" "+binding.Scope)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := encode(schema)
	if err != nil {
		return nil, err
	}
	return &Preview{owner: s, expires: time.Now().Add(15 * time.Minute), proposed: set, data: data, changes: changes}, ctx.Err()
}

func normalize(set *Set) error {
	set.Name = strings.TrimSpace(set.Name)
	if set.Name == "" {
		return errors.New("protobuf set name is required")
	}
	if set.Digest == "" {
		return ErrUnavailable
	}
	for i := range set.Bindings {
		b := &set.Bindings[i]
		if b.ID == "" {
			b.ID = uuid.NewString()
		}
		if err := b.Normalize(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Commit(ctx context.Context, p *Preview) (Set, error) {
	if p == nil || p.owner != s || time.Now().After(p.expires) {
		return Set{}, ErrConflict
	}
	return s.save(ctx, p.proposed, p.data, false)
}

// Update changes labels, matching options or bindings without reading sources.
func (s *Service) Update(ctx context.Context, draft Set) (Set, error) {
	return s.save(ctx, draft, nil, false)
}

func (s *Service) Remove(ctx context.Context, id string, generation int64) error {
	_, err := s.save(ctx, Set{ID: id, Generation: generation}, nil, true)
	return err
}

func (s *Service) DraftCount(ctx context.Context, id string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM api_nodes n JOIN api_request_payloads p ON n.id=p.node_id
 WHERE n.kind='grpc' AND json_extract(p.payload_json,'$.schema.setID')=?`, id).Scan(&count)
	return count, err
}
