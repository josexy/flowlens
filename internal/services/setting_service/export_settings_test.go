package settingservice

import (
	"path/filepath"
	"testing"
	"time"

	appdatabase "github.com/josexy/flowlens/internal/pkg/database"
)

func openExportSettingsTestDB(t *testing.T) *SettingService {
	t.Helper()
	db, err := appdatabase.OpenAt(filepath.Join(t.TempDir(), "flowlens.db"))
	if err != nil {
		t.Fatalf("OpenAt: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	service := New(db)
	if err := service.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	return service
}

func TestExportConfigDefaultsOffWithoutRow(t *testing.T) {
	service := openExportSettingsTestDB(t)
	settings, err := service.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if settings.ExportConfig == nil || settings.ExportConfig.RedactHAR {
		t.Fatalf("ExportConfig = %+v, want off", settings.ExportConfig)
	}
	var count int
	if err := service.repository.db.QueryRow(`SELECT COUNT(*) FROM app_settings WHERE section = ?`, settingsSectionExport).Scan(&count); err != nil {
		t.Fatalf("count export rows: %v", err)
	}
	if count != 0 {
		t.Fatalf("export rows after a default load = %d, want 0", count)
	}

	// A backend caller that omits the section also gets the default.
	if err := service.Update(&Settings{}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	settings, _ = service.Get()
	if settings.ExportConfig == nil || settings.ExportConfig.RedactHAR {
		t.Fatalf("ExportConfig after Update = %+v, want off", settings.ExportConfig)
	}
}

func TestExportConfigRoundTripsThroughRepository(t *testing.T) {
	service := openExportSettingsTestDB(t)
	settings, err := service.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	settings.ExportConfig.RedactHAR = true
	if err := service.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	payloads := readSettingSectionPayloads(t, service.repository, []string{settingsSectionExport})
	if got := string(payloads[settingsSectionExport]); got != `{"redactHar":true}` {
		t.Fatalf("export payload = %s", got)
	}

	reloaded := New(service.repository.db)
	settings, err = reloaded.Get()
	if err != nil {
		t.Fatalf("Get after reload: %v", err)
	}
	if !settings.ExportConfig.RedactHAR {
		t.Fatal("RedactHAR did not round-trip")
	}
}

func TestExportConfigCloneIsIndependent(t *testing.T) {
	original := &Settings{ExportConfig: &ExportConfig{RedactHAR: true}}
	clone := original.Clone()
	if clone.ExportConfig == original.ExportConfig || !clone.ExportConfig.RedactHAR {
		t.Fatalf("clone = %+v", clone.ExportConfig)
	}
	clone.ExportConfig.RedactHAR = false
	if !original.ExportConfig.RedactHAR {
		t.Fatal("changing the clone changed the original")
	}
	if (&Settings{}).Clone().ExportConfig != nil {
		t.Fatal("a nil section must stay nil")
	}
}

func TestUpdatePreservingShortcutsPersistsExportConfig(t *testing.T) {
	service := openExportSettingsTestDB(t)
	draft, err := service.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	draft.ExportConfig.RedactHAR = true
	if err := service.UpdatePreservingShortcuts(draft); err != nil {
		t.Fatalf("UpdatePreservingShortcuts: %v", err)
	}
	if err := service.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	current, _ := service.Get()
	if !current.ExportConfig.RedactHAR {
		t.Fatal("UpdatePreservingShortcuts dropped the export section")
	}

	reloaded := New(service.repository.db)
	settings, err := reloaded.Get()
	if err != nil {
		t.Fatalf("Get after reload: %v", err)
	}
	if !settings.ExportConfig.RedactHAR {
		t.Fatal("RedactHAR was not persisted by an ordinary settings save")
	}

	// A draft without the section, from a caller that predates it, falls
	// back to the default instead of failing the save.
	draft, _ = service.Get()
	draft.ExportConfig = nil
	if err := service.UpdatePreservingShortcuts(draft); err != nil {
		t.Fatalf("UpdatePreservingShortcuts without export: %v", err)
	}
	if err := service.Save(); err != nil {
		t.Fatalf("Save without export: %v", err)
	}
}

// An older build upserts only the sections it knows, so the export row this
// build wrote stays in place and loads again after an upgrade.
func TestExportRowSurvivesSaveThatOmitsIt(t *testing.T) {
	service := openExportSettingsTestDB(t)
	settings, _ := service.Get()
	settings.ExportConfig.RedactHAR = true
	if err := service.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	db := service.repository.db
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	for _, section := range []string{
		settingsSectionUpdate, settingsSectionCommon, settingsSectionProxy, settingsSectionWindow,
		settingsSectionCache, settingsSectionHistoryRetention, settingsSectionProcessAttribution,
		settingsSectionTrafficTable, settingsSectionTrafficDetail, settingsSectionPythonPlugins,
		settingsSectionShortcuts,
	} {
		if _, err := tx.Exec(`
			INSERT INTO app_settings(section, payload_version, payload_json, updated_at)
			VALUES (?, 1, '{}', ?)
			ON CONFLICT(section) DO UPDATE SET payload_json = excluded.payload_json, updated_at = excluded.updated_at
		`, section, time.Now().UnixMilli()); err != nil {
			t.Fatalf("upsert %q: %v", section, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	reloaded := New(db)
	settings, err = reloaded.Get()
	if err != nil {
		t.Fatalf("Get after older save: %v", err)
	}
	if !settings.ExportConfig.RedactHAR {
		t.Fatal("the export row did not survive a save that omitted it")
	}

	// This build's own narrow saves leave the row alone as well.
	if err := reloaded.SaveTrafficTableConfig(&TrafficTableConfig{HiddenColumns: []string{"size"}}); err != nil {
		t.Fatalf("SaveTrafficTableConfig: %v", err)
	}
	payloads := readSettingSectionPayloads(t, reloaded.repository, []string{settingsSectionExport})
	if got := string(payloads[settingsSectionExport]); got != `{"redactHar":true}` {
		t.Fatalf("export payload after narrow save = %s", got)
	}
}
