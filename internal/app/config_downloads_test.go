package app

import (
	"encoding/json"
	"os"
	"testing"
)

func TestMaxConcurrentDownloadsMigration(t *testing.T) {
	replaceWorkshopIPSelectorForTest(t)
	app := newConfigTestApp(t)
	app.loadConfig()
	if got := app.GetAppConfig().MaxConcurrentDownloads; got != 3 {
		t.Fatalf("fresh configuration limit = %d, want 3", got)
	}

	for _, raw := range []string{"", "null", "0", "-1", "9", "2.5", `"5"`, "true", "{}", "[]", "1e100"} {
		t.Run("value="+raw, func(t *testing.T) {
			app := newConfigTestApp(t)
			body := `{"migrationVersion":11,"theme":"dark"`
			if raw != "" {
				body += `,"maxConcurrentDownloads":` + raw
			}
			if err := os.WriteFile(app.configPath, []byte(body+"}"), 0600); err != nil {
				t.Fatal(err)
			}
			app.loadConfig()
			if got := app.GetAppConfig(); got.MaxConcurrentDownloads != 3 || got.Theme != "dark" {
				t.Fatalf("unexpected fallback: limit=%d theme=%q", got.MaxConcurrentDownloads, got.Theme)
			}
			data, err := os.ReadFile(app.configPath)
			if err != nil {
				t.Fatal(err)
			}
			// Inspect the actual file without the ConfigFile decoder's defaults.
			var stored struct {
				Limit   int    `json:"maxConcurrentDownloads"`
				Theme   string `json:"theme"`
				Version int    `json:"migrationVersion"`
			}
			if err := json.Unmarshal(data, &stored); err != nil || stored.Limit != 3 || stored.Theme != "dark" || stored.Version != configMigrationVersion {
				t.Fatalf("unexpected migration: %+v err=%v", stored, err)
			}
		})
	}
}

func TestMaxConcurrentDownloadsPersistsAcrossRestart(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	replaceWorkshopIPSelectorForTest(t)
	app := newConfigTestApp(t)
	for _, tc := range []struct{ value, want int }{
		{1, 1}, {8, 8}, {0, 3}, {6, 6}, {9, 3},
	} {
		stale := app.snapshotConfig()
		config := app.GetAppConfig()
		config.MaxConcurrentDownloads = tc.value
		if err := app.SaveAppConfig(config); err != nil {
			t.Fatal(err)
		}
		if got := app.GetAppConfig().MaxConcurrentDownloads; got != tc.want {
			t.Fatalf("saved %d: limit = %d, want %d", tc.value, got, tc.want)
		}
		if err := app.writeConfigFile(stale); err != nil {
			t.Fatal(err)
		}
		restarted := &App{configPath: app.configPath}
		restarted.loadConfig()
		if got := restarted.GetAppConfig().MaxConcurrentDownloads; got != tc.want {
			t.Fatalf("saved %d: restored limit = %d, want %d", tc.value, got, tc.want)
		}
	}
}

func TestMaxConcurrentDownloadsFailedSavePreservesActiveLimit(t *testing.T) {
	app := newConfigTestApp(t)
	app.maxConcurrentDownloads = 1
	if err := os.Mkdir(app.configPath, 0755); err != nil {
		t.Fatal(err)
	}
	config := app.GetAppConfig()
	config.MaxConcurrentDownloads = 8
	if err := app.SaveAppConfig(config); err == nil {
		t.Fatal("expected a config write error")
	}
	if got := app.GetAppConfig().MaxConcurrentDownloads; got != 1 {
		t.Fatalf("failed save changed the active limit to %d", got)
	}
}
