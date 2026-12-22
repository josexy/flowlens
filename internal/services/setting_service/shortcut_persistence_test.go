package settingservice

import (
	"bytes"
	"context"
	"reflect"
	"testing"
)

func TestPartialSavePreservesOtherSettingsSections(t *testing.T) {
	for _, section := range []string{settingsSectionShortcuts, settingsSectionTrafficTable} {
		t.Run(section, func(t *testing.T) {
			service := newLoadedTestSettings(t)
			settings, err := service.Get()
			if err != nil {
				t.Fatal(err)
			}
			settings.CommonConfig.ThemeMode = "dark"
			settings.ProxyConfig.Port = 9123
			settings.WindowConfig.Width = 1234
			settings.CacheConfig.MaxWsMessages = 4321
			settings.HistoryRetentionConfig.Enabled = true
			settings.ProcessAttributionConfig.Enabled = false
			others := []string{
				settingsSectionCommon, settingsSectionProxy, settingsSectionWindow,
				settingsSectionCache, settingsSectionHistoryRetention, settingsSectionProcessAttribution,
			}
			if section == settingsSectionShortcuts {
				settings.TrafficTableConfig.HiddenColumns = []string{"process"}
				others = append(others, settingsSectionTrafficTable)
			} else {
				others = append(others, settingsSectionShortcuts)
			}
			if err := service.Save(); err != nil {
				t.Fatal(err)
			}
			before := readSettingSectionPayloads(t, service.repository, others)
			if section == settingsSectionShortcuts {
				input := &ShortcutConfig{Overrides: map[string]ShortcutOverride{
					"app.showMainWindow": {
						Scope:   ShortcutScopeGlobal,
						Binding: &ShortcutBinding{Modifiers: []ShortcutModifier{ShortcutModifierPrimary, ShortcutModifierPrimary}, Key: "A"},
					},
				}}
				if err := service.SaveShortcutConfig(input); err != nil {
					t.Fatal(err)
				}
				input.Overrides["app.showMainWindow"].Binding.Key = "z"
				stored, err := service.GetShortcutConfig()
				if err != nil {
					t.Fatal(err)
				}
				binding := stored.Overrides["app.showMainWindow"].Binding
				if binding.Key != "a" || !reflect.DeepEqual(binding.Modifiers, []ShortcutModifier{ShortcutModifierPrimary}) {
					t.Fatalf("shortcut config was not sanitized/cloned: %+v", binding)
				}
			} else if err := service.SaveTrafficTableConfig(&TrafficTableConfig{HiddenColumns: []string{"process", "destination"}}); err != nil {
				t.Fatal(err)
			}
			after := readSettingSectionPayloads(t, service.repository, others)
			for _, other := range others {
				if !bytes.Equal(before[other], after[other]) {
					t.Errorf("saving %s changed %s", section, other)
				}
			}
		})
	}
}

func TestUpdatePreservingShortcutsRetainsBackendLatestConfig(t *testing.T) {
	service := newLoadedTestSettings(t)
	latest := &ShortcutConfig{Overrides: map[string]ShortcutOverride{
		"capture.toggleProxy": {
			Scope:   ShortcutScopeGlobal,
			Binding: &ShortcutBinding{Modifiers: []ShortcutModifier{ShortcutModifierControl}, Key: "p"},
		},
	}}
	if err := service.SaveShortcutConfig(latest); err != nil {
		t.Fatalf("SaveShortcutConfig: %v", err)
	}

	stale := &Settings{
		CommonConfig: &CommonConfig{ThemeMode: "dark", Language: "en"},
		Shortcuts: &ShortcutConfig{Overrides: map[string]ShortcutOverride{
			"app.showMainWindow": {Scope: ShortcutScopeGlobal, Binding: &ShortcutBinding{Modifiers: []ShortcutModifier{ShortcutModifierAlt}, Key: "s"}},
		}},
	}
	if err := service.UpdatePreservingShortcuts(stale); err != nil {
		t.Fatalf("UpdatePreservingShortcuts: %v", err)
	}
	current, err := service.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if current.CommonConfig.ThemeMode != "dark" {
		t.Fatalf("ordinary section was not updated: %+v", current.CommonConfig)
	}
	if !reflect.DeepEqual(current.Shortcuts, NormalizeShortcutConfig(latest)) {
		t.Fatalf("latest shortcuts were overwritten: got=%+v want=%+v", current.Shortcuts, latest)
	}
}

func TestUpdatePreservingShortcutsPersistsProcessAttribution(t *testing.T) {
	service := newLoadedTestSettings(t)

	stale, err := service.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	stale.ProcessAttributionConfig.Enabled = false
	if err := service.UpdatePreservingShortcuts(stale); err != nil {
		t.Fatalf("UpdatePreservingShortcuts: %v", err)
	}
	if err := service.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded := New(service.repository.db)
	config, err := GetProcessAttributionConfig(reloaded)
	if err != nil {
		t.Fatalf("GetProcessAttributionConfig: %v", err)
	}
	if config.Enabled {
		t.Fatal("expected ordinary settings save to persist disabled process attribution")
	}
}

func TestUpdatePreservingShortcutsPersistsTrafficTableConfig(t *testing.T) {
	service := newLoadedTestSettings(t)

	stale, err := service.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	stale.TrafficTableConfig.HiddenColumns = []string{"process", "destination"}
	if err := service.UpdatePreservingShortcuts(stale); err != nil {
		t.Fatalf("UpdatePreservingShortcuts: %v", err)
	}
	if err := service.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded := New(service.repository.db)
	settings, err := reloaded.Get()
	if err != nil {
		t.Fatalf("Get reloaded settings: %v", err)
	}
	want := []string{"process", "destination"}
	if !reflect.DeepEqual(settings.TrafficTableConfig.HiddenColumns, want) {
		t.Fatalf("hidden columns = %#v, want %#v", settings.TrafficTableConfig.HiddenColumns, want)
	}
}

func TestShortcutOnlySavePreservesProcessAttribution(t *testing.T) {
	service := newLoadedTestSettings(t)
	settings, err := service.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	settings.ProcessAttributionConfig.Enabled = false
	if err := service.Save(); err != nil {
		t.Fatalf("Save baseline: %v", err)
	}

	if err := service.SaveShortcutConfig(&ShortcutConfig{Overrides: map[string]ShortcutOverride{
		"capture.toggleProxy": {
			Scope:   ShortcutScopeGlobal,
			Binding: &ShortcutBinding{Modifiers: []ShortcutModifier{ShortcutModifierControl}, Key: "p"},
		},
	}}); err != nil {
		t.Fatalf("SaveShortcutConfig: %v", err)
	}

	reloaded := New(service.repository.db)
	config, err := GetProcessAttributionConfig(reloaded)
	if err != nil {
		t.Fatalf("GetProcessAttributionConfig: %v", err)
	}
	if config.Enabled {
		t.Fatal("expected shortcut-only save to preserve disabled process attribution")
	}
}

func TestNormalizeShortcutConfigPreservesLiteralSpaceKey(t *testing.T) {
	config := &ShortcutConfig{Overrides: map[string]ShortcutOverride{
		"app.showMainWindow": {
			Scope:   ShortcutScopeGlobal,
			Binding: &ShortcutBinding{Modifiers: []ShortcutModifier{ShortcutModifierControl}, Key: " "},
		},
	}}
	normalized := NormalizeShortcutConfig(config)
	if got := normalized.Overrides["app.showMainWindow"].Binding; got == nil || got.Key != " " {
		t.Fatalf("literal KeyboardEvent.key space was not preserved: %+v", got)
	}
}

func readSettingSectionPayloads(t *testing.T, repository *settingRepository, sections []string) map[string][]byte {
	t.Helper()
	result := make(map[string][]byte, len(sections))
	for _, section := range sections {
		var payload []byte
		if err := repository.db.QueryRowContext(context.Background(), `SELECT payload_json FROM app_settings WHERE section = ?`, section).Scan(&payload); err != nil {
			t.Fatalf("read section %q: %v", section, err)
		}
		result[section] = append([]byte(nil), payload...)
	}
	return result
}
