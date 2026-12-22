package database

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenAtCreatesCurrentSchema(t *testing.T) {
	db := openTestDatabase(t)

	for _, table := range []string{
		"api_nodes", "api_request_payloads", "app_settings",
		"python_plugins", "python_plugin_rules",
		"breakpoint_state", "breakpoint_rules",
		"network_condition_state", "network_condition_rules",
		"history_aliases",
		"proto_sets", "proto_bindings",
	} {
		var name string
		if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name); err != nil {
			t.Fatalf("query table %q: %v", table, err)
		}
	}
	for _, index := range []string{
		"api_nodes_root_name_uq", "api_nodes_child_name_uq", "api_nodes_parent_idx",
		"python_plugins_sort_idx", "python_plugin_rules_plugin_sort_idx",
	} {
		var name string
		if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'index' AND name = ?`, index).Scan(&name); err != nil {
			t.Fatalf("query index %q: %v", index, err)
		}
	}
	for _, trigger := range []string{"api_nodes_parent_folder_insert", "api_nodes_parent_folder_update"} {
		var name string
		if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'trigger' AND name = ?`, trigger).Scan(&name); err != nil {
			t.Fatalf("query trigger %q: %v", trigger, err)
		}
	}
	for _, table := range []string{"schema_migrations", "legacy_imports"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count); err != nil {
			t.Fatalf("query removed table %q: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("removed table %q still exists", table)
		}
	}
}

func TestGRPCCollectionUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flowlens.db")
	db, err := sql.Open("sqlite", databaseDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := strings.Replace(collectionTablesSQL, ", 'grpc'", "", 1)
	if _, err = db.Exec(old + collectionTriggersSQL + `
 INSERT INTO api_nodes VALUES('root',NULL,'folder','Root','root',0,1,2,'');
 INSERT INTO api_nodes VALUES('folder','root','folder','Sub','sub',0,1,2,'');
 INSERT INTO api_nodes VALUES('ws','folder','websocket','WS','ws',9,3,4,'');
 INSERT INTO api_nodes VALUES('http','folder','http','Fetch','fetch',2,5,6,'POST');
 INSERT INTO api_request_payloads VALUES('http',1,'{"bodyFile":"file.bin"}'),('ws',1,'{"url":"ws://test"}');
 CREATE TABLE previous_api_nodes (id TEXT);
 `); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenAt(path); err == nil {
		t.Fatal("expected interrupted migration")
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM api_request_payloads").Scan(&count); err != nil || count != 2 {
		t.Fatal("rollback", count, err)
	}
	if _, err = db.Exec("DROP TABLE previous_api_nodes"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for range 2 {
		current, err := OpenAt(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = current.QueryRow(`SELECT count(*) FROM api_nodes n JOIN api_request_payloads p ON n.id=p.node_id WHERE parent_id='folder' AND ((n.kind='http' AND sort_order=2 AND http_method='POST' AND p.payload_json='{"bodyFile":"file.bin"}') OR (kind='websocket' AND sort_order=9 AND updated_at=4))`).Scan(&count); err != nil || count != 2 {
			t.Fatal(count, err)
		}
		if err = current.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&count); err != nil || count != 0 {
			t.Fatal(count, err)
		}
		current.Close()
	}
	current, err := OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	const insert = `INSERT INTO api_nodes VALUES('rpc','folder','grpc','Chat','chat',10,3,5,'')`
	for _, q := range []string{strings.Replace(insert, "'folder'", "'ws'", 1), strings.Replace(insert, "'chat'", "'ws'", 1)} {
		if _, err = current.Exec(q); err == nil {
			t.Fatal(q)
		}
	}
	if _, err = current.Exec(insert); err != nil {
		t.Fatal(err)
	}
	if _, err = current.Exec("UPDATE api_nodes SET parent_id='rpc' WHERE id='ws'"); err == nil {
		t.Fatal("parent update trigger not restored")
	}
	if _, err = current.Exec("DELETE FROM api_nodes WHERE id='root'"); err != nil {
		t.Fatal(err)
	}
	if err = current.QueryRow("SELECT count(*) FROM api_request_payloads").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}

func TestHistoryAliasesSchemaMigratesExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFileName)
	db, err := OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE history_aliases; UPDATE breakpoint_state SET revision=7`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var revision int
	if err := db.QueryRow(`SELECT revision FROM breakpoint_state`).Scan(&revision); err != nil || revision != 7 {
		t.Fatalf("existing state = %d, %v", revision, err)
	}
	if _, err := db.Exec(`INSERT INTO history_aliases(history_key, alias, updated_at) VALUES('legacy-key', '', 123)`); err != nil {
		t.Fatalf("insert cleared alias: %v", err)
	}
	if err := createCurrentSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var alias string
	if err := db.QueryRow(`SELECT alias FROM history_aliases WHERE history_key='legacy-key'`).Scan(&alias); err != nil || alias != "" {
		t.Fatalf("preserved override = %q, %v", alias, err)
	}
}

func TestNetworkConditionUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE unrelated(x INTEGER); INSERT INTO unrelated VALUES(7)"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for i := range 2 {
		db, err = OpenAt(path)
		if err != nil {
			t.Fatal(err)
		}
		var enabled, rev, count, x int
		if err = db.QueryRow("SELECT enabled, revision, (SELECT COUNT(*) FROM network_condition_rules), (SELECT x FROM unrelated) FROM network_condition_state").Scan(&enabled, &rev, &count, &x); err != nil || enabled != i || rev != i || count != 1 || x != 7 {
			t.Fatal(err, enabled, rev, count, x)
		}
		if _, err = db.Exec("UPDATE network_condition_state SET enabled=1,revision=1"); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
}

func TestBreakpointSchemaDefaultsConstraintsAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFileName)
	db, err := OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	var enabled bool
	var revision int64
	if err := db.QueryRow(`SELECT enabled,revision FROM breakpoint_state WHERE id=1`).Scan(&enabled, &revision); err != nil || enabled || revision != 0 {
		t.Fatalf("new state: %v %d %v", enabled, revision, err)
	}
	for _, statement := range []string{
		`INSERT INTO breakpoint_state(id) VALUES(2)`,
		`UPDATE breakpoint_state SET enabled=2`,
		`INSERT INTO breakpoint_rules VALUES('bad','name',0,-1,'ALL','*',1,0,1,1)`,
		`INSERT INTO breakpoint_rules VALUES('bad','name',0,0,'ALL','*',2,0,1,1)`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Fatalf("accepted %s", statement)
		}
	}
	if _, err := db.Exec(`UPDATE breakpoint_state SET enabled=1,revision=7; INSERT INTO breakpoint_rules VALUES('rule','name',1,0,'POST','*',1,1,12,34)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT enabled,revision FROM breakpoint_state WHERE id=1`).Scan(&enabled, &revision); err != nil || !enabled || revision != 7 {
		t.Fatalf("reopened state: %v %d %v", enabled, revision, err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM breakpoint_rules WHERE id='rule' AND method='POST' AND break_request=1 AND break_response=1 AND created_at=12 AND updated_at=34`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("rule lost on reopen: %d %v", count, err)
	}
}

func TestOpenAtMigratesLegacyBreakpointRulesWithoutMethodColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFileName)
	legacy, err := sql.Open("sqlite", databaseDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(`
		CREATE TABLE breakpoint_state (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
			revision INTEGER NOT NULL DEFAULT 0
		);
		INSERT INTO breakpoint_state(id, enabled, revision) VALUES(1, 1, 3);
		CREATE TABLE breakpoint_rules (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
			sort_order INTEGER NOT NULL CHECK (sort_order >= 0),
			url_pattern TEXT NOT NULL,
			break_request INTEGER NOT NULL CHECK (break_request IN (0, 1)),
			break_response INTEGER NOT NULL CHECK (break_response IN (0, 1)),
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		);
		INSERT INTO breakpoint_rules VALUES('legacy-1','Legacy',1,0,'*://api.example.com/*',1,0,10,20);
	`)
	if err != nil {
		legacy.Close()
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := OpenAt(path)
	if err != nil {
		t.Fatalf("OpenAt legacy db: %v", err)
	}
	defer db.Close()

	var method, pattern string
	if err := db.QueryRow(`SELECT method, url_pattern FROM breakpoint_rules WHERE id='legacy-1'`).Scan(&method, &pattern); err != nil {
		t.Fatalf("query migrated rule: %v", err)
	}
	if method != "ALL" || pattern != "*://api.example.com/*" {
		t.Fatalf("migrated rule = (%q, %q), want (ALL, *://api.example.com/*)", method, pattern)
	}
}

func TestOpenAtPythonPluginSchemaIsIdempotentAndCascadesRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFileName)
	first, err := OpenAt(path)
	if err != nil {
		t.Fatalf("first OpenAt: %v", err)
	}
	if _, err := first.Exec(`
		INSERT INTO python_plugins(
			id, name, description, enabled, sort_order, params_json,
			active_revision, last_good_revision, validation_status,
			validation_error, created_at, updated_at
		) VALUES ('11111111-1111-4111-8111-111111111111', 'Plugin', '', 0, 0, '{}', '', '', 'unavailable', '', 1, 1)
	`); err != nil {
		first.Close()
		t.Fatalf("insert plugin: %v", err)
	}
	if _, err := first.Exec(`
		INSERT INTO python_plugin_rules(
			id, plugin_id, enabled, method, url_pattern, sort_order, created_at, updated_at
		) VALUES (
			'22222222-2222-4222-8222-222222222222',
			'11111111-1111-4111-8111-111111111111', 1, 'GET', 'https://example.com/*', 0, 1, 1
		)
	`); err != nil {
		first.Close()
		t.Fatalf("insert plugin rule: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first database: %v", err)
	}

	second, err := OpenAt(path)
	if err != nil {
		t.Fatalf("second OpenAt: %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })
	if _, err := second.Exec(`DELETE FROM python_plugins WHERE id = '11111111-1111-4111-8111-111111111111'`); err != nil {
		t.Fatalf("delete plugin: %v", err)
	}
	var ruleCount int
	if err := second.QueryRow(`SELECT COUNT(*) FROM python_plugin_rules`).Scan(&ruleCount); err != nil {
		t.Fatalf("count plugin rules: %v", err)
	}
	if ruleCount != 0 {
		t.Fatalf("plugin rule count = %d, want 0 after cascade", ruleCount)
	}
}

func TestOpenAtIsIdempotentAndPreservesCurrentData(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFileName)
	first, err := OpenAt(path)
	if err != nil {
		t.Fatalf("first OpenAt: %v", err)
	}
	if _, err := first.Exec(`
		INSERT INTO api_nodes(
			id, parent_id, kind, name, normalized_name, sort_order,
			created_at, updated_at, http_method
		) VALUES ('folder-1', NULL, 'folder', 'Folder', 'folder', 0, 1, 1, '')
	`); err != nil {
		first.Close()
		t.Fatalf("insert current schema data: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first database: %v", err)
	}

	second, err := OpenAt(path)
	if err != nil {
		t.Fatalf("second OpenAt: %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })

	var name string
	if err := second.QueryRow(`SELECT name FROM api_nodes WHERE id = 'folder-1'`).Scan(&name); err != nil {
		t.Fatalf("query preserved data: %v", err)
	}
	if name != "Folder" {
		t.Fatalf("preserved folder name = %q, want Folder", name)
	}
}

func TestOpenAtEnforcesForeignKeys(t *testing.T) {
	db := openTestDatabase(t)
	_, err := db.Exec(`
		INSERT INTO api_nodes (
			id, parent_id, kind, name, normalized_name, sort_order, created_at, updated_at
		) VALUES ('request-1', 'missing-folder', 'http', 'Request', 'request', 0, 1, 1)
	`)
	if err == nil {
		t.Fatal("expected insert with missing parent to fail")
	}
}

func TestOpenAtRejectsFailedQuickCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFileName)
	if err := os.WriteFile(path, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatalf("write corrupt database: %v", err)
	}
	if db, err := OpenAt(path); err == nil {
		db.Close()
		t.Fatal("expected corrupt database to be rejected")
	}
}

func openTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	db, err := OpenAt(filepath.Join(t.TempDir(), databaseFileName))
	if err != nil {
		t.Fatalf("OpenAt: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatalf("PingContext: %v", err)
	}
	return db
}
