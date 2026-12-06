package historyservice

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/fs"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
)

func openAliasDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := database.OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func seedHistoryAlias(t *testing.T, db *sql.DB, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if _, err := db.Exec(`INSERT INTO history_aliases VALUES(?, 'saved name', 1)`, key); err != nil {
			t.Fatal(err)
		}
	}
}

func assertHistoryAlias(t *testing.T, db *sql.DB, key, want string, present bool) {
	t.Helper()
	var alias string
	err := db.QueryRow(`SELECT alias FROM history_aliases WHERE history_key=?`, key).Scan(&alias)
	if !present && errors.Is(err, sql.ErrNoRows) {
		return
	}
	if !present || err != nil || alias != want {
		t.Fatalf("alias %s = %q, %v; want %q, present=%t", key, alias, err, want, present)
	}
}

func TestRenameHistoryPersistenceAndImmutability(t *testing.T) {
	dir := setupHistoryTestStorage(t)
	dbPath := filepath.Join(t.TempDir(), "history.db")
	db := openAliasDatabase(t, dbPath)
	before := make(map[string][]byte)
	for _, version := range []uint16{1, 2, 3} {
		key := fmt.Sprintf("legacy-v%d", version)
		writeHistoryWithVersion(t, dir, key, version)
		for _, suffix := range []string{fs.HBIN_SUFFIX, fs.HIDX_SUFFIX} {
			path := filepath.Join(dir, key+suffix)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			before[path] = data
		}
	}

	svc := NewWithDB(db, nil, nil)
	if list, err := svc.ListHistoryKeys(); err != nil || len(list) != 3 {
		t.Fatalf("initial list = %d, %v", len(list), err)
	}
	for _, version := range []uint16{1, 2, 3} {
		key := fmt.Sprintf("legacy-v%d", version)
		index, err := svc.historyIndex(key)
		if err != nil {
			t.Fatal(err)
		}
		detail, err := svc.GetHistoryDetail(context.Background(), key, 9001)
		if err != nil {
			t.Fatal(err)
		}
		md, err := svc.RenameHistory(context.Background(), key, fmt.Sprintf(" \t排查 v%d\n ", version))
		if err != nil || md.Alias != fmt.Sprintf("排查 v%d", version) || md.FormatVersion != version {
			t.Fatalf("rename v%d = %+v, %v", version, md, err)
		}
		if cached, err := svc.historyIndex(key); err != nil || cached != index {
			t.Fatalf("rename evicted cached index for %s: %v", key, err)
		}
		if after, err := svc.GetHistoryDetail(context.Background(), key, 9001); err != nil || !reflect.DeepEqual(after, detail) {
			t.Fatalf("detail changed after rename for %s: %v", key, err)
		}
	}

	// Verify persistence across DB restart and explicit empty-name override.
	if err := svc.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openAliasDatabase(t, dbPath)
	svc = NewWithDB(db, nil, nil)
	list, err := svc.ListHistoryKeys()
	if err != nil || len(list) != 3 {
		t.Fatalf("restarted list = %+v, %v", list, err)
	}
	gotAliases := make(map[string]string, len(list))
	for _, md := range list {
		gotAliases[md.Key] = md.Alias
	}
	for _, version := range []uint16{1, 2, 3} {
		key := fmt.Sprintf("legacy-v%d", version)
		if gotAliases[key] != fmt.Sprintf("排查 v%d", version) {
			t.Fatalf("restarted alias %s = %q", key, gotAliases[key])
		}
	}
	if _, err := svc.RenameHistory(context.Background(), "legacy-v3", " \t\n "); err != nil {
		t.Fatal(err)
	}
	assertHistoryAlias(t, db, "legacy-v3", "", true)
	if _, err := svc.ExportHAR(HARExportRequest{Key: "legacy-v3", Path: filepath.Join(t.TempDir(), "out.har")}); err != nil {
		t.Fatal(err)
	}

	// Clearing a HAR-imported history also stays empty instead of reverting to filename.
	harPath := filepath.Join(t.TempDir(), "browser.har")
	if err := os.WriteFile(harPath, []byte(historyImportFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	imported, err := svc.ImportHAR(context.Background(), HARImportRequest{Path: harPath})
	if err != nil || imported.Metadata.Alias != "browser" {
		t.Fatalf("import = %+v, %v", imported, err)
	}
	if _, err := svc.RenameHistory(context.Background(), imported.Metadata.Key, ""); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewWithDB(db, nil, nil).ListHistoryKeys()
	if err != nil {
		t.Fatal(err)
	}
	for _, md := range reloaded {
		if (md.Key == "legacy-v3" || md.Key == imported.Metadata.Key) && md.Alias != "" {
			t.Fatalf("cleared alias reverted for %s: %q", md.Key, md.Alias)
		}
	}

	for path, original := range before {
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, original) {
			t.Fatalf("rename modified %s: %v", path, err)
		}
	}
}

func TestRenameHistoryValidation(t *testing.T) {
	dir := setupHistoryTestStorage(t)
	db := openAliasDatabase(t, filepath.Join(t.TempDir(), "history.db"))
	writeHistoryWithVersion(t, dir, knownHistoryKey, 3)
	proxy := &rotatingHistoryProxy{currentKey: "active"}
	svc := NewWithDB(db, nil, proxy)
	if err := svc.refreshHistories(); err != nil {
		t.Fatal(err)
	}

	valid := strings.Repeat("界", 120)
	if _, err := svc.RenameHistory(context.Background(), knownHistoryKey, " "+valid+" "); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", ".", "..", "../escape", `..\escape`, filepath.Join(dir, knownHistoryKey), "missing", "active"} {
		if _, err := svc.RenameHistory(context.Background(), key, "bad"); err == nil {
			t.Fatalf("accepted invalid/missing/active key %q", key)
		}
	}
	proxy.currentKey = knownHistoryKey
	if _, err := svc.RenameHistory(context.Background(), knownHistoryKey, "bad"); err == nil {
		t.Fatal("accepted indexed active history")
	}
	proxy.currentKey = "active"
	if _, err := svc.RenameHistory(context.Background(), knownHistoryKey, valid+"界"); err == nil {
		t.Fatal("accepted oversized name")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.RenameHistory(ctx, knownHistoryKey, "bad"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled err = %v", err)
	}
	if _, err := New(nil, nil).RenameHistory(context.Background(), knownHistoryKey, "bad"); err == nil {
		t.Fatal("accepted rename without database")
	}
	if err := os.Remove(filepath.Join(dir, fs.GetHBinFileName(knownHistoryKey))); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RenameHistory(context.Background(), knownHistoryKey, "bad"); err == nil {
		t.Fatal("renamed externally removed history")
	}
	assertHistoryAlias(t, db, knownHistoryKey, valid, true)
}

func TestHistoryAliasCleanupOnRemoval(t *testing.T) {
	for _, operation := range []string{"delete", "clear", "retention"} {
		for _, failDisk := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fail=%t", operation, failDisk), func(t *testing.T) {
				dir := setupHistoryTestStorage(t)
				db := openAliasDatabase(t, filepath.Join(t.TempDir(), "history.db"))
				expired := time.Now().Add(-48 * time.Hour).UnixMilli()
				writeTestHistoryPair(t, dir, knownHistoryKey, expired)
				writeTestHistoryPair(t, dir, unknownHistoryKey, expired)
				writeHistoryWithVersion(t, dir, "future", 99)
				seedHistoryAlias(t, db, knownHistoryKey, unknownHistoryKey, "future")

				svc := NewWithDB(db, nil, nil)
				if err := svc.refreshHistories(); err != nil {
					t.Fatal(err)
				}
				if failDisk {
					path := filepath.Join(dir, fs.GetHIdxFileName(knownHistoryKey))
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					if err := os.MkdirAll(filepath.Join(path, "blocked"), 0o700); err != nil {
						t.Fatal(err)
					}
				}

				var err error
				switch operation {
				case "delete":
					err = svc.DeleteHistory(knownHistoryKey)
				case "clear":
					err = svc.ClearHistories()
				case "retention":
					_, err = svc.deleteExpiredHistories(time.Now(), settingservice.HistoryRetentionConfig{
						Enabled: true, Value: 1, Unit: settingservice.HistoryRetentionUnitDay,
					})
				}
				if failDisk && err == nil {
					t.Fatal("hid partial deletion failure")
				}
				if !failDisk && operation != "retention" && err != nil {
					t.Fatal(err)
				}
				assertHistoryAlias(t, db, knownHistoryKey, "saved name", failDisk)
				assertHistoryAlias(t, db, unknownHistoryKey, "saved name", operation == "delete")
				assertHistoryAlias(t, db, "future", "saved name", true)
			})
		}
	}

	t.Run("clear-cache-and-history", func(t *testing.T) {
		dir := setupHistoryTestStorage(t)
		db := openAliasDatabase(t, filepath.Join(t.TempDir(), "history.db"))
		proxy := proxyservice.New(settingservice.New(nil))
		svc := NewWithDB(db, nil, proxy)
		proxy.SetHistoryCleaner(svc)
		writeHistoryWithVersion(t, dir, knownHistoryKey, 3)
		writeHistoryWithVersion(t, dir, "future", 99)
		seedHistoryAlias(t, db, knownHistoryKey, "future")

		result, err := proxy.ClearCacheAndHistory()
		if err != nil || !result.HistoryCleared {
			t.Fatalf("clear = %+v, %v", result, err)
		}
		assertHistoryAlias(t, db, knownHistoryKey, "", false)
		assertHistoryAlias(t, db, "future", "saved name", true)
	})
}

func TestHistoryAliasRefreshPrunesOrphans(t *testing.T) {
	dir := setupHistoryTestStorage(t)
	db := openAliasDatabase(t, filepath.Join(t.TempDir(), "history.db"))
	writeHistoryWithVersion(t, dir, "future", 99)
	writeHistoryWithVersion(t, dir, "saved", 3)
	seedHistoryAlias(t, db, "future", "saved", "orphan", "active", "backup-only")
	if err := os.WriteFile(filepath.Join(dir, "backup-only.hbin.bak"), []byte("backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := NewWithDB(db, nil, &rotatingHistoryProxy{currentKey: "active"})

	// Recovery failure prevents orphan pruning.
	blocked := filepath.Join(dir, "blocked.hbin")
	if err := os.MkdirAll(filepath.Join(blocked, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"blocked.hbin.bak", "blocked.hidx.bak"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("backup"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.refreshHistories(); err == nil {
		t.Fatal("expected recovery failure")
	}
	assertHistoryAlias(t, db, "orphan", "saved name", true)

	if err := os.RemoveAll(blocked); err != nil {
		t.Fatal(err)
	}
	if err := svc.refreshHistories(); err != nil {
		t.Fatal(err)
	}
	assertHistoryAlias(t, db, "orphan", "", false)
	for _, key := range []string{"future", "saved", "active", "backup-only"} {
		assertHistoryAlias(t, db, key, "saved name", true)
	}

	// External deletion is pruned on the next clean refresh.
	for _, suffix := range []string{fs.HBIN_SUFFIX, fs.HIDX_SUFFIX} {
		if err := os.Remove(filepath.Join(dir, "saved"+suffix)); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.refreshHistories(); err != nil {
		t.Fatal(err)
	}
	assertHistoryAlias(t, db, "saved", "", false)

	// Unreadable directory does not prune remaining overrides.
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.refreshHistories(); err == nil {
		t.Fatal("expected directory failure")
	}
	assertHistoryAlias(t, db, "future", "saved name", true)
}
