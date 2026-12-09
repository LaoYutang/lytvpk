package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProblemModScanStillExistsConvergesAndRestores(t *testing.T) {
	app := newProblemScanTestApp(t)
	for _, name := range []string{"a.vpk", "b.vpk", "c.vpk", "d.vpk"} {
		addProblemScanTestMod(t, app, name)
	}

	session, err := app.StartProblemModScan()
	if err != nil {
		t.Fatalf("StartProblemModScan failed: %v", err)
	}
	if !session.Active || len(session.CurrentDisabled) != 2 || len(session.CurrentEnabled) != 2 || len(session.AppliedDisabled) != 2 {
		t.Fatalf("unexpected first round: %+v", session)
	}
	assertProblemScanLocation(t, app, "a.vpk", false)
	assertProblemScanLocation(t, app, "b.vpk", false)
	assertProblemScanLocation(t, app, "c.vpk", true)
	assertProblemScanLocation(t, app, "d.vpk", true)

	session, err = app.SubmitProblemModScanResult("still_exists")
	if err != nil {
		t.Fatalf("first submit failed: %v", err)
	}
	if !session.Active || len(session.CurrentCandidates) != 2 || session.CurrentDisabled[0].Name != "c.vpk" || len(session.AppliedDisabled) != 3 {
		t.Fatalf("unexpected second round: %+v", session)
	}
	assertProblemScanLocation(t, app, "a.vpk", false)
	assertProblemScanLocation(t, app, "b.vpk", false)
	assertProblemScanLocation(t, app, "c.vpk", false)
	assertProblemScanLocation(t, app, "d.vpk", true)

	session, err = app.SubmitProblemModScanResult("still_exists")
	if err != nil {
		t.Fatalf("second submit failed: %v", err)
	}
	if session.Active || session.Status != problemScanStatusFound || session.SuspiciousMod == nil || session.SuspiciousMod.Name != "d.vpk" {
		t.Fatalf("expected d.vpk as suspect, got %+v", session)
	}
	for _, name := range []string{"a.vpk", "b.vpk", "c.vpk", "d.vpk"} {
		assertProblemScanLocation(t, app, name, true)
	}
	if _, err := os.Stat(app.problemScanPath); !os.IsNotExist(err) {
		t.Fatalf("expected session file removed, stat err=%v", err)
	}
}

func TestProblemModScanGoneConverges(t *testing.T) {
	app := newProblemScanTestApp(t)
	for _, name := range []string{"a.vpk", "b.vpk", "c.vpk", "d.vpk"} {
		addProblemScanTestMod(t, app, name)
	}

	if _, err := app.StartProblemModScan(); err != nil {
		t.Fatalf("StartProblemModScan failed: %v", err)
	}
	session, err := app.SubmitProblemModScanResult("gone")
	if err != nil {
		t.Fatalf("first submit failed: %v", err)
	}
	if !session.Active || len(session.CurrentCandidates) != 2 || session.CurrentDisabled[0].Name != "a.vpk" {
		t.Fatalf("unexpected second round: %+v", session)
	}
	if len(session.AppliedDisabled) != 3 {
		t.Fatalf("expected three disabled mods in second round, got %+v", session.AppliedDisabled)
	}
	assertProblemScanLocation(t, app, "a.vpk", false)
	assertProblemScanLocation(t, app, "b.vpk", true)
	assertProblemScanLocation(t, app, "c.vpk", false)
	assertProblemScanLocation(t, app, "d.vpk", false)

	session, err = app.SubmitProblemModScanResult("gone")
	if err != nil {
		t.Fatalf("second submit failed: %v", err)
	}
	if session.Active || session.SuspiciousMod == nil || session.SuspiciousMod.Name != "a.vpk" {
		t.Fatalf("expected a.vpk as suspect, got %+v", session)
	}
}

func TestProblemModScanRestoreDoesNotEnablePreviouslyDisabledMods(t *testing.T) {
	app := newProblemScanTestApp(t)
	for _, name := range []string{"a.vpk", "b.vpk"} {
		addProblemScanTestMod(t, app, name)
	}
	disabledPath := filepath.Join(app.rootDir, "disabled", "x.vpk")
	if err := os.MkdirAll(filepath.Dir(disabledPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(disabledPath, []byte("disabled"), 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := app.StartProblemModScan(); err != nil {
		t.Fatalf("StartProblemModScan failed: %v", err)
	}
	if _, err := app.RestoreProblemModScan(); err != nil {
		t.Fatalf("RestoreProblemModScan failed: %v", err)
	}

	assertProblemScanLocation(t, app, "a.vpk", true)
	assertProblemScanLocation(t, app, "b.vpk", true)
	if _, err := os.Stat(disabledPath); err != nil {
		t.Fatalf("previously disabled mod should stay disabled: %v", err)
	}
}

func TestProblemModScanSessionJSONRoundTrip(t *testing.T) {
	app := newProblemScanTestApp(t)
	for _, name := range []string{"a.vpk", "b.vpk"} {
		addProblemScanTestMod(t, app, name)
	}

	started, err := app.StartProblemModScan()
	if err != nil {
		t.Fatalf("StartProblemModScan failed: %v", err)
	}
	loaded := app.GetProblemModScanSession()
	if !loaded.Active || loaded.Round != started.Round || len(loaded.CurrentCandidates) != 2 {
		t.Fatalf("unexpected loaded session: %+v", loaded)
	}
}

func TestProblemModScanFixedModOutcomes(t *testing.T) {
	tests := []struct {
		name        string
		firstGroup  string
		secondGroup string
		alone       string
		wantStatus  string
		wantFinding string
		wantSuspect string
	}{
		{
			name: "individual", firstGroup: "still_exists", alone: "still_exists",
			wantStatus: problemScanStatusFound, wantFinding: problemScanFindingIndividual, wantSuspect: "b.vpk",
		},
		{
			name: "fixed conflict in complementary group", firstGroup: "gone", secondGroup: "still_exists", alone: "gone",
			wantStatus: problemScanStatusFound, wantFinding: problemScanFindingFixedConflict, wantSuspect: "a.vpk",
		},
		{
			name: "neither group reproduces", firstGroup: "gone", secondGroup: "gone",
			wantStatus: problemScanStatusInconclusive,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newProblemScanTestApp(t)
			mods := []string{"a.vpk", "b.vpk", "fixed-a.vpk", "fixed-b.vpk"}
			for _, name := range mods {
				addProblemScanTestMod(t, app, name)
			}

			session, err := app.StartProblemModScanWithFixed([]string{"FIXED-B.vpk", "fixed-a.vpk"})
			if err != nil {
				t.Fatal(err)
			}
			if !session.Active || session.Phase != problemScanPhaseFixedBaseline ||
				len(session.FixedMods) != 2 || len(session.CurrentCandidates) != 2 {
				t.Fatalf("unexpected fixed baseline: %+v", session)
			}
			assertProblemScanLocation(t, app, "a.vpk", false)
			assertProblemScanLocation(t, app, "b.vpk", false)
			assertProblemScanLocation(t, app, "fixed-a.vpk", true)
			assertProblemScanLocation(t, app, "fixed-b.vpk", true)

			session = submitProblemScanTestResult(t, app, "gone")
			if !session.Active || session.Phase != problemScanPhaseGroup || session.Round != 2 {
				t.Fatalf("unexpected first group: %+v", session)
			}
			assertProblemScanLocation(t, app, "a.vpk", false)
			assertProblemScanLocation(t, app, "b.vpk", true)
			assertProblemScanLocation(t, app, "fixed-a.vpk", true)
			assertProblemScanLocation(t, app, "fixed-b.vpk", true)

			session = submitProblemScanTestResult(t, app, tt.firstGroup)
			if tt.secondGroup != "" {
				if !session.Active || session.Phase != problemScanPhaseGroup || session.Round != 3 {
					t.Fatalf("expected to test the complementary group: %+v", session)
				}
				assertProblemScanLocation(t, app, "a.vpk", true)
				assertProblemScanLocation(t, app, "b.vpk", false)
				assertProblemScanLocation(t, app, "fixed-a.vpk", true)
				assertProblemScanLocation(t, app, "fixed-b.vpk", true)
				session = submitProblemScanTestResult(t, app, tt.secondGroup)
			}

			if tt.alone != "" {
				if !session.Active || session.Phase != problemScanPhaseCandidateAlone ||
					len(session.CurrentEnabled) != 1 || session.CurrentEnabled[0].Name != tt.wantSuspect {
					t.Fatalf("expected candidate-alone verification: %+v", session)
				}
				loaded := app.GetProblemModScanSession()
				if loaded.Phase != problemScanPhaseCandidateAlone || len(loaded.FixedMods) != 2 {
					t.Fatalf("candidate-alone phase was not persisted: %+v", loaded)
				}
				for _, name := range mods {
					assertProblemScanLocation(t, app, name, name == tt.wantSuspect)
				}
				session = submitProblemScanTestResult(t, app, tt.alone)
			}

			if session.Active || session.Status != tt.wantStatus || session.Finding != tt.wantFinding || session.Message == "" {
				t.Fatalf("unexpected result: %+v", session)
			}
			if tt.wantSuspect == "" {
				if session.SuspiciousMod != nil {
					t.Fatalf("inconclusive result identified a suspect: %+v", session)
				}
			} else if session.SuspiciousMod == nil || session.SuspiciousMod.Name != tt.wantSuspect {
				t.Fatalf("unexpected suspect: %+v", session)
			}
			for _, name := range mods {
				assertProblemScanLocation(t, app, name, true)
			}
			if app.GetProblemModScanSession().Active {
				t.Fatal("completed scan still active")
			}
		})
	}
}

func TestProblemModScanFixedBaselineStops(t *testing.T) {
	app := newProblemScanTestApp(t)
	addProblemScanTestMod(t, app, "a.vpk")
	addProblemScanTestMod(t, app, "b.vpk")
	if _, err := app.StartProblemModScanWithFixed([]string{"a.vpk"}); err != nil {
		t.Fatal(err)
	}
	session := submitProblemScanTestResult(t, app, "still_exists")
	if session.Active || session.Status != problemScanStatusFixedProblem || session.SuspiciousMod != nil {
		t.Fatalf("expected a fixed-group result without a suspect: %+v", session)
	}
	assertProblemScanLocation(t, app, "a.vpk", true)
	assertProblemScanLocation(t, app, "b.vpk", true)

	if _, err := app.StartProblemModScanWithFixed([]string{"a.vpk", "b.vpk"}); err != nil {
		t.Fatal(err)
	}
	session = submitProblemScanTestResult(t, app, "gone")
	if session.Active || session.Status != problemScanStatusInconclusive || session.SuspiciousMod != nil {
		t.Fatalf("expected to stop after validating all fixed mods: %+v", session)
	}
	assertProblemScanLocation(t, app, "a.vpk", true)
	assertProblemScanLocation(t, app, "b.vpk", true)
}

func TestProblemModScanCancelCandidateAlone(t *testing.T) {
	app := newProblemScanTestApp(t)
	addProblemScanTestMod(t, app, "a.vpk")
	addProblemScanTestMod(t, app, "fixed.vpk")
	disabledPath := filepath.Join(app.rootDir, "disabled", "previously-disabled.vpk")
	if err := os.WriteFile(disabledPath, []byte("already disabled"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.StartProblemModScanWithFixed([]string{"fixed.vpk"}); err != nil {
		t.Fatal(err)
	}

	session := submitProblemScanTestResult(t, app, "gone")
	if !session.Active || session.Phase != problemScanPhaseGroup || len(session.CurrentEnabled) != 2 {
		t.Fatalf("the only candidate should be verified with the fixed group first: %+v", session)
	}
	session = submitProblemScanTestResult(t, app, "still_exists")
	if session.Phase != problemScanPhaseCandidateAlone {
		t.Fatalf("expected candidate-alone verification before cancel: %+v", session)
	}
	assertProblemScanLocation(t, app, "fixed.vpk", false)

	session, err := app.RestoreProblemModScan()
	if err != nil || session.Status != problemScanStatusRestored {
		t.Fatalf("cancel failed: %+v, %v", session, err)
	}
	assertProblemScanLocation(t, app, "a.vpk", true)
	assertProblemScanLocation(t, app, "fixed.vpk", true)
	assertProblemScanLocation(t, app, "previously-disabled.vpk", false)
	if app.GetProblemModScanSession().Active {
		t.Fatal("canceled scan still active")
	}
}

func TestProblemModScanRejectsStaleFixedSelection(t *testing.T) {
	app := newProblemScanTestApp(t)
	addProblemScanTestMod(t, app, "a.vpk")
	addProblemScanTestMod(t, app, "b.vpk")

	if _, err := app.StartProblemModScanWithFixed([]string{"removed.vpk"}); err == nil {
		t.Fatal("expected stale selection to be rejected")
	}
	assertProblemScanLocation(t, app, "a.vpk", true)
	assertProblemScanLocation(t, app, "b.vpk", true)
	if app.GetProblemModScanSession().Active {
		t.Fatal("rejected selection started a scan")
	}
}

func submitProblemScanTestResult(t *testing.T, app *App, result string) ProblemModScanSession {
	t.Helper()
	session, err := app.SubmitProblemModScanResult(result)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func newProblemScanTestApp(t *testing.T) *App {
	t.Helper()
	rootDir := t.TempDir()
	configDir := t.TempDir()
	app := &App{
		rootDir:         rootDir,
		configDir:       configDir,
		configPath:      filepath.Join(configDir, "config.json"),
		serversPath:     filepath.Join(configDir, "servers.json"),
		problemScanPath: filepath.Join(configDir, "problem_mod_scan.json"),
	}
	if err := os.MkdirAll(filepath.Join(rootDir, "disabled"), 0755); err != nil {
		t.Fatal(err)
	}
	return app
}

func addProblemScanTestMod(t *testing.T, app *App, name string) {
	t.Helper()
	path := filepath.Join(app.rootDir, name)
	content := []byte("mod-" + name)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}
	modTime := time.Date(2026, 1, 1, 0, 0, len(name), 0, time.UTC)
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	app.vpkCache.Store(path, &VPKFileCache{
		File: VPKFile{
			Name:         name,
			Path:         path,
			Size:         info.Size(),
			Location:     "root",
			Enabled:      true,
			LastModified: info.ModTime().Format(time.RFC3339),
			Title:        name,
		},
		ModTime: info.ModTime(),
		Size:    info.Size(),
	})
}

func assertProblemScanLocation(t *testing.T, app *App, name string, enabled bool) {
	t.Helper()
	rootPath := filepath.Join(app.rootDir, name)
	disabledPath := filepath.Join(app.rootDir, "disabled", name)
	if enabled {
		if _, err := os.Stat(rootPath); err != nil {
			t.Fatalf("expected %s enabled: %v", name, err)
		}
		if _, err := os.Stat(disabledPath); !os.IsNotExist(err) {
			t.Fatalf("expected %s absent from disabled, err=%v", name, err)
		}
		return
	}
	if _, err := os.Stat(disabledPath); err != nil {
		t.Fatalf("expected %s disabled: %v", name, err)
	}
	if _, err := os.Stat(rootPath); !os.IsNotExist(err) {
		t.Fatalf("expected %s absent from root, err=%v", name, err)
	}
}
