package settingservice

import (
	"testing"
	"time"
)

func TestUpdateConfigDefaultsAndIntervals(t *testing.T) {
	for _, value := range []UpdateCheckInterval{"", "invalid", "1h", "6h", "12h", "24h", "168h"} {
		t.Run(string(value), func(t *testing.T) {
			configureTestSettingsPath(t)
			svc := newPersistentTestSettingService(t)
			cfg, err := GetUpdateConfig(svc)
			if err != nil || cfg != (UpdateConfig{CheckInterval: UpdateCheckIntervalDaily}) {
				t.Fatalf("defaults = %+v, %v", cfg, err)
			}
			if _, err := svc.repository.db.Exec(`INSERT INTO app_settings(section,payload_version,payload_json,updated_at) VALUES ('update',1,?,0)`, `{"autoCheckEnabled":true,"checkInterval":"`+string(value)+`","lastCheckedAt":123}`); err != nil {
				t.Fatal(err)
			}
			if err := svc.Load(); err != nil {
				t.Fatal(err)
			}
			cfg, err = GetUpdateConfig(svc)
			want := value
			if value == "" || value == "invalid" || value == "1h" {
				want = UpdateCheckIntervalDaily
			}
			if err != nil || cfg.CheckInterval != want || !cfg.AutoCheckEnabled || cfg.LastCheckedAt != 123 {
				t.Fatalf("loaded = %+v, %v", cfg, err)
			}
			duration, _ := time.ParseDuration(string(want))
			if value.Duration() != duration {
				t.Fatal("incorrect interval duration")
			}
			if err := svc.Save(); err != nil {
				t.Fatal(err)
			}
			reloaded, err := GetUpdateConfig(New(svc.repository.db))
			if err != nil || reloaded != cfg {
				t.Fatalf("round trip = %+v, %v", reloaded, err)
			}
		})
	}
}

func TestSaveUpdateLastCheckedAtPreservesStaleSettings(t *testing.T) {
	configureTestSettingsPath(t)
	svc := newPersistentTestSettingService(t)
	stale, err := svc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveUpdateLastCheckedAt(1800000000); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := svc.repository.db.QueryRow(`SELECT COUNT(*) FROM app_settings`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("narrow save sections = %d, %v", count, err)
	}
	stale.UpdateConfig.AutoCheckEnabled = true
	stale.UpdateConfig.CheckInterval = UpdateCheckIntervalWeekly
	if err := svc.UpdatePreservingShortcuts(stale); err != nil {
		t.Fatal(err)
	}
	// A timestamp write must not publish preferences staged for a full save.
	if err := svc.SaveUpdateLastCheckedAt(1800000001); err != nil {
		t.Fatal(err)
	}
	stored, err := GetUpdateConfig(New(svc.repository.db))
	if err != nil || stored.AutoCheckEnabled || stored.CheckInterval != UpdateCheckIntervalDaily || stored.LastCheckedAt != 1800000001 {
		t.Fatalf("narrow save persisted draft: %+v, %v", stored, err)
	}
	if err := svc.Save(); err != nil {
		t.Fatal(err)
	}
	for _, service := range []*SettingService{svc, New(svc.repository.db)} {
		got, err := GetUpdateConfig(service)
		if err != nil || got != (UpdateConfig{true, UpdateCheckIntervalWeekly, 1800000001}) {
			t.Fatalf("save = %+v, %v", got, err)
		}
	}
}

func TestUpdateSettingsFailedWritesPreserveSavedValues(t *testing.T) {
	configureTestSettingsPath(t)
	svc := newPersistentTestSettingService(t)
	if err := svc.SaveUpdateLastCheckedAt(123); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.repository.db.Exec(`CREATE TRIGGER reject_update BEFORE UPDATE ON app_settings WHEN NEW.section = 'update' BEGIN SELECT RAISE(ABORT, 'test failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveUpdateLastCheckedAt(456); err == nil {
		t.Fatal("failed write accepted")
	}
	stale, _ := svc.Snapshot()
	stale.UpdateConfig.AutoCheckEnabled = true
	stale.UpdateConfig.CheckInterval = UpdateCheckInterval6Hours
	if err := svc.UpdatePreservingShortcuts(stale); err != nil {
		t.Fatal(err)
	}
	if err := svc.Save(); err == nil {
		t.Fatal("failed save accepted")
	}
	got, err := GetUpdateConfig(svc)
	if err != nil || got != (UpdateConfig{false, UpdateCheckIntervalDaily, 123}) {
		t.Fatalf("failed save changed memory: %+v, %v", got, err)
	}
	if _, err := GetUpdateConfig(nil); err == nil {
		t.Fatal("nil service accepted")
	}
}
