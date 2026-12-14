package protoservice

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/josexy/flowlens/internal/pkg/compresspool"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
)

func load(ctx context.Context, db *sql.DB) ([]Set, error) {
	var sets []Set
	rows, err := db.QueryContext(ctx, `SELECT id,name,enabled,auto_match,source_json,generation,digest,summary_json FROM proto_sets ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	positions := make(map[string]int)
	for rows.Next() {
		var set Set
		var source, summary []byte
		if err := rows.Scan(&set.ID, &set.Name, &set.Enabled, &set.AutoMatch, &source, &set.Generation, &set.Digest, &summary); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(source, &set.Source); err != nil {
			return nil, fmt.Errorf("read protobuf source %s: %w", set.ID, err)
		}
		if set.Source.ReflectionEndpoint == "" && (len(set.Source.Roots) == 0 || len(set.Source.Entries) == 0) {
			set.Problem = ErrUnavailable.Error()
		} else if err := json.Unmarshal(summary, &set.Summary); err != nil {
			set.Problem = err.Error()
			set.Summary = protoschema.Summary{}
		}
		positions[set.ID] = len(sets)
		sets = append(sets, set)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	bindings, err := db.QueryContext(ctx, `SELECT set_id,id,endpoint,scope,enabled FROM proto_bindings ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer bindings.Close()
	for bindings.Next() {
		var setID string
		var b protoschema.Binding
		if err := bindings.Scan(&setID, &b.ID, &b.Endpoint, &b.Scope, &b.Enabled); err != nil {
			return nil, err
		}
		i, ok := positions[setID]
		if !ok {
			return nil, fmt.Errorf("orphan protobuf binding %s", b.ID)
		}
		sets[i].Bindings = append(sets[i].Bindings, b)
	}
	return sets, bindings.Err()
}

func encode(schema *protoschema.Schema) ([]byte, error) {
	var buf bytes.Buffer
	encoder, err := compresspool.AcquireZstdEncoder(&buf)
	if err != nil {
		return nil, err
	}
	defer compresspool.ReleaseZstdEncoder(encoder)
	if _, err = encoder.Write(schema.Data); err != nil {
		return nil, err
	}
	if err = encoder.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Service) save(ctx context.Context, draft Set, schema *protoschema.Schema, remove bool) (Set, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	before := s.current.Load()
	previous, exists := before.find(draft.ID)
	if previous.Generation != draft.Generation || !exists && (schema == nil || remove) {
		return Set{}, ErrConflict
	}
	next := draft.Clone()
	if schema == nil && !remove {
		next.Source = previous.Source
		next.Digest, next.Summary, next.Problem = previous.Digest, previous.Summary, previous.Problem
	}
	next.Generation++
	var data []byte
	if !remove {
		if err := normalize(&next); err != nil {
			return Set{}, err
		}
		if schema != nil {
			var err error
			data, err = encode(schema)
			if err != nil {
				return Set{}, err
			}
		}
	}
	sets := slices.Clone(before.sets)
	i := slices.IndexFunc(sets, func(set Set) bool { return set.ID == next.ID })
	switch {
	case remove:
		sets = slices.Delete(sets, i, i+1)
	case exists:
		sets[i] = next
	default:
		sets = append(sets, next)
	}
	candidate := index(sets)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Set{}, err
	}
	defer tx.Rollback()
	if remove {
		result, err := tx.ExecContext(ctx, "DELETE FROM proto_sets WHERE id=? AND generation=?", previous.ID, previous.Generation)
		if err != nil {
			return Set{}, err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return Set{}, ErrConflict
		}
	} else if err = writeSet(ctx, tx, next, data); err != nil {
		return Set{}, err
	}
	if err = tx.Commit(); err != nil {
		return Set{}, err
	}
	s.current.Store(candidate)
	if remove || next.Digest != previous.Digest {
		s.cacheMu.Lock()
		s.recent = slices.DeleteFunc(s.recent, func(c cached) bool { return c.ref.SetID == next.ID && (remove || c.schema.Digest != next.Digest) })
		s.cacheMu.Unlock()
	}
	return next.Clone(), nil
}

func writeSet(ctx context.Context, tx *sql.Tx, set Set, data []byte) error {
	source, err := json.Marshal(set.Source)
	if err != nil {
		return err
	}
	var summary []byte
	if data != nil {
		summary, err = json.Marshal(set.Summary)
		if err != nil {
			return err
		}
	}
	if set.Generation == 1 {
		_, err = tx.ExecContext(ctx, `INSERT INTO proto_sets(id,name,enabled,auto_match,source_json,generation,digest,summary_json,descriptors)
 VALUES(?,?,?,?,?,?,?,?,?)`, set.ID, set.Name, set.Enabled, set.AutoMatch, string(source), set.Generation, set.Digest, string(summary), data)
		if err != nil {
			return err
		}
	} else {
		// Editing a name or binding must not overwrite the stored definition.
		result, err := tx.ExecContext(ctx, `UPDATE proto_sets SET name=?,enabled=?,auto_match=?,source_json=?,generation=?,
 digest=?,summary_json=COALESCE(CAST(? AS TEXT),summary_json),descriptors=COALESCE(?,descriptors)
 WHERE id=? AND generation=?`, set.Name, set.Enabled, set.AutoMatch, string(source), set.Generation,
			set.Digest, summary, data, set.ID, set.Generation-1)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return ErrConflict
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM proto_bindings WHERE set_id=?", set.ID); err != nil {
		return err
	}
	for _, b := range set.Bindings {
		if _, err = tx.ExecContext(ctx, `INSERT INTO proto_bindings(id,set_id,endpoint,scope,enabled)
   VALUES(?,?,?,?,?)`, b.ID, set.ID, b.Endpoint, b.Scope, b.Enabled); err != nil {
			return err
		}
	}
	return nil
}
