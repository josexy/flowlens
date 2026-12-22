package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const currentSchemaSQL = `
CREATE TABLE IF NOT EXISTS history_aliases (
    history_key TEXT PRIMARY KEY,
    alias TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS proto_sets (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    auto_match INTEGER NOT NULL CHECK (auto_match IN (0, 1)),
    source_json TEXT NOT NULL,
    generation INTEGER NOT NULL CHECK (generation > 0),
    digest TEXT NOT NULL,
    summary_json TEXT NOT NULL,
    descriptors BLOB NOT NULL
);

CREATE TABLE IF NOT EXISTS proto_bindings (
    id TEXT PRIMARY KEY,
    set_id TEXT NOT NULL REFERENCES proto_sets(id) ON DELETE CASCADE,
    endpoint TEXT NOT NULL,
    scope TEXT NOT NULL,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    UNIQUE(set_id, endpoint, scope)
);

CREATE TABLE IF NOT EXISTS network_condition_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    revision INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS network_condition_rules (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    sort_order INTEGER NOT NULL CHECK (sort_order >= 0),
    method TEXT NOT NULL,
    url_pattern TEXT NOT NULL,
    kind TEXT NOT NULL,
    profile_json TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
INSERT INTO network_condition_rules(id,name,enabled,sort_order,method,url_pattern,kind,profile_json,created_at,updated_at)
    SELECT '@global','',0,0,'ALL','*','global','{"Preset":"3g","DownloadKbps":500,"UploadKbps":500,"LatencyMS":400,"JitterMS":50}',0,0
    WHERE NOT EXISTS (SELECT 1 FROM network_condition_state)
      AND NOT EXISTS (SELECT 1 FROM network_condition_rules);
INSERT OR IGNORE INTO network_condition_state(id, enabled, revision) VALUES(1, 0, 0);

CREATE TABLE IF NOT EXISTS breakpoint_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    revision INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO breakpoint_state(id, enabled, revision) VALUES(1, 0, 0);
CREATE TABLE IF NOT EXISTS breakpoint_rules (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    sort_order INTEGER NOT NULL CHECK (sort_order >= 0),
    method TEXT NOT NULL DEFAULT 'ALL',
    url_pattern TEXT NOT NULL,
    break_request INTEGER NOT NULL CHECK (break_request IN (0, 1)),
    break_response INTEGER NOT NULL CHECK (break_response IN (0, 1)),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS rewrite_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    revision INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO rewrite_state(id, enabled, revision) VALUES(1, 0, 0);
CREATE TABLE IF NOT EXISTS rewrite_rules (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    sort_order INTEGER NOT NULL CHECK (sort_order >= 0),
    method TEXT NOT NULL,
    url_pattern TEXT NOT NULL,
    action_json TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

` + collectionTablesSQL + collectionTriggersSQL + `
CREATE TABLE IF NOT EXISTS app_settings (
    section TEXT PRIMARY KEY,
    payload_version INTEGER NOT NULL,
    payload_json TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS python_plugins (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    sort_order INTEGER NOT NULL CHECK (sort_order >= 0),
    params_json TEXT NOT NULL DEFAULT '{}',
    active_revision TEXT NOT NULL DEFAULT '',
    last_good_revision TEXT NOT NULL DEFAULT '',
    validation_status TEXT NOT NULL DEFAULT 'unavailable'
        CHECK (validation_status IN ('unavailable', 'valid', 'invalid')),
    validation_error TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS python_plugins_sort_idx
    ON python_plugins(sort_order, created_at, id);

CREATE TABLE IF NOT EXISTS python_plugin_rules (
    id TEXT PRIMARY KEY,
    plugin_id TEXT NOT NULL
        REFERENCES python_plugins(id) ON DELETE CASCADE,
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    method TEXT NOT NULL,
    url_pattern TEXT NOT NULL,
    sort_order INTEGER NOT NULL CHECK (sort_order >= 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS python_plugin_rules_plugin_sort_idx
    ON python_plugin_rules(plugin_id, sort_order, created_at, id);
`

const collectionTablesSQL = `
CREATE TABLE IF NOT EXISTS api_nodes (
    id TEXT PRIMARY KEY,
    parent_id TEXT REFERENCES api_nodes(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('folder', 'http', 'websocket', 'grpc')),
    name TEXT NOT NULL,
    normalized_name TEXT NOT NULL,
    sort_order INTEGER NOT NULL CHECK (sort_order >= 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    http_method TEXT NOT NULL DEFAULT '',
    CHECK (parent_id IS NOT NULL OR kind = 'folder')
);

CREATE UNIQUE INDEX IF NOT EXISTS api_nodes_root_name_uq
    ON api_nodes(normalized_name)
    WHERE parent_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS api_nodes_child_name_uq
    ON api_nodes(parent_id, normalized_name)
    WHERE parent_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS api_nodes_parent_idx
    ON api_nodes(parent_id, kind, sort_order);

CREATE TABLE IF NOT EXISTS api_request_payloads (
    node_id TEXT PRIMARY KEY
        REFERENCES api_nodes(id) ON DELETE CASCADE,
    payload_version INTEGER NOT NULL,
    payload_json TEXT NOT NULL
);

`
const collectionTriggersSQL = `
CREATE TRIGGER IF NOT EXISTS api_nodes_parent_folder_insert
BEFORE INSERT ON api_nodes
WHEN NEW.parent_id IS NOT NULL
BEGIN
    SELECT CASE
        WHEN COALESCE(
            (SELECT kind = 'folder' FROM api_nodes WHERE id = NEW.parent_id),
            0
        ) = 0
        THEN RAISE(ABORT, 'api node parent must be a folder')
    END;
END;

CREATE TRIGGER IF NOT EXISTS api_nodes_parent_folder_update
BEFORE UPDATE OF parent_id ON api_nodes
WHEN NEW.parent_id IS NOT NULL
BEGIN
    SELECT CASE
        WHEN COALESCE(
            (SELECT kind = 'folder' FROM api_nodes WHERE id = NEW.parent_id),
            0
        ) = 0
        THEN RAISE(ABORT, 'api node parent must be a folder')
    END;
END;

`

// SQLite requires rebuilding the table to widen a CHECK constraint. Migrate
// both sides of the cascading foreign key in one transaction. Restore the
// folder triggers after the bulk insert so physical row order is immaterial.
func ensureGRPCNodeKind(ctx context.Context, tx *sql.Tx) error {
	var ddl string
	if err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_schema WHERE name='api_nodes' AND type='table'`).Scan(&ddl); err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(ddl), "'grpc'") {
		return nil
	}
	const migration = `
 DROP TRIGGER api_nodes_parent_folder_insert;
 DROP TRIGGER api_nodes_parent_folder_update;
 DROP INDEX api_nodes_root_name_uq;
 DROP INDEX api_nodes_child_name_uq;
 DROP INDEX api_nodes_parent_idx;
 ALTER TABLE api_request_payloads RENAME TO previous_api_payloads;
 ALTER TABLE api_nodes RENAME TO previous_api_nodes;
 ` + collectionTablesSQL + `
 INSERT INTO api_nodes(id,parent_id,kind,name,normalized_name,sort_order,created_at,updated_at,http_method)
 SELECT id,parent_id,kind,name,normalized_name,sort_order,created_at,updated_at,http_method FROM previous_api_nodes;
 INSERT INTO api_request_payloads(node_id,payload_version,payload_json)
 SELECT node_id,payload_version,payload_json FROM previous_api_payloads;
 DROP TABLE previous_api_payloads;
 DROP TABLE previous_api_nodes;
 ` + collectionTriggersSQL
	if _, err := tx.ExecContext(ctx, migration); err != nil {
		return fmt.Errorf("upgrade API collection node kinds: %w", err)
	}
	var broken int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pragma_foreign_key_check WHERE "table" IN ('api_nodes','api_request_payloads')`).Scan(&broken); err != nil {
		return err
	}
	if broken != 0 {
		return fmt.Errorf("API collection upgrade found %d broken references", broken)
	}
	return nil
}

func createCurrentSchema(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin sqlite schema creation: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, currentSchemaSQL); err != nil {
		return fmt.Errorf("create current sqlite schema: %w", err)
	}
	if err := ensureGRPCNodeKind(ctx, tx); err != nil {
		return err
	}
	if err := ensureBreakpointMethodColumn(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit current sqlite schema: %w", err)
	}
	return nil
}

func ensureBreakpointMethodColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(breakpoint_rules)`)
	if err != nil {
		return fmt.Errorf("inspect breakpoint_rules schema: %w", err)
	}
	hasMethod := false
	for rows.Next() {
		var (
			cid        int
			name       string
			colType    string
			notNull    int
			defaultVal sql.NullString
			pk         int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultVal, &pk); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan breakpoint_rules column info: %w", err)
		}
		if name == "method" {
			hasMethod = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate breakpoint_rules schema: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close breakpoint_rules schema rows: %w", err)
	}
	if hasMethod {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE breakpoint_rules ADD COLUMN method TEXT NOT NULL DEFAULT 'ALL'`); err != nil {
		return fmt.Errorf("add breakpoint_rules.method column: %w", err)
	}
	return nil
}
