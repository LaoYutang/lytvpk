package app

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vpk-manager/internal/network"
)

func addModUpdateCopy(t *testing.T, a *App, rel string) string {
	t.Helper()
	path := filepath.Join(a.rootDir, rel)
	writeLocalScanVPK(t, path, "")
	meta := WorkshopMeta{
		WorkshopID: "123456", DownloadedAt: "2023-01-01T00:00:00Z", TimeUpdated: "2024-01-01T08:00:00+08:00",
	}
	if err := writeWorkshopMeta(path, meta); err != nil {
		t.Fatal(err)
	}
	return path
}

func readUpdateSnapshot(t *testing.T, a *App, count int) ModUpdateSnapshot {
	t.Helper()
	s, err := a.GetModUpdateSnapshot()
	if err != nil || len(s.Items) != count || s.Root != a.rootDir {
		t.Fatalf("expected %d items, snapshot=%+v err=%v", count, s, err)
	}
	return s
}

func TestModUpdateCopyPreferenceAndScanCache(t *testing.T) {
	a := newConfigTestApp(t)
	a.rootDir, a.workshopUpdateCheckEnabled = t.TempDir(), true
	path := addModUpdateCopy(t, a, "_hidden.vpk")
	addModUpdateCopy(t, a, "disabled/nested/second.vpk")
	writeLocalScanVPK(t, filepath.Join(a.rootDir, "workshop", "123456.vpk"), "")
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	target := readUpdateSnapshot(t, a, 2).Items[0].ModUpdateTarget
	if target.Path != path || target.Version != "2024-01-01T00:00:00Z" {
		t.Fatalf("wrong target %+v", target)
	}
	if err := a.SetModUpdateIgnored(target, true); err != nil {
		t.Fatal(err)
	}
	if a.validateModUpdateTarget(target) == nil {
		t.Fatal("ignored update was eligible")
	}
	// Open a fresh App against the same test store and exercise scan cache hits.
	reopened := &App{rootDir: a.rootDir, configDir: a.configDir, workshopMetaEnabled: true, workshopUpdateCheckEnabled: true}
	for range 2 {
		if err := reopened.ScanVPKFiles(); err != nil {
			t.Fatal(err)
		}
		s := readUpdateSnapshot(t, reopened, 2)
		if !s.Items[0].Ignored || s.Items[1].Ignored || s.Items[1].Location != "disabled" {
			t.Fatalf("preference leaked between copies: %+v", s.Items)
		}
		for _, file := range reopened.GetVPKFiles() {
			if file.HasUpdate != (file.Location == "disabled") {
				t.Fatalf("inconsistent badge for %+v", file)
			}
		}
	}
	if err := reopened.SetModUpdateIgnored(target, false); err != nil {
		t.Fatal(err)
	}
	if err := reopened.validateModUpdateTarget(target); err != nil {
		t.Fatal(err)
	}
	reopened.SetWorkshopUpdateCheckEnabled(false)
	readUpdateSnapshot(t, reopened, 0)
	for _, file := range reopened.GetVPKFiles() {
		if file.HasUpdate {
			t.Fatal("disabling did not clear the cached badge")
		}
	}
	if reopened.validateModUpdateTarget(target) == nil || reopened.validateModUpdateRetry(target) != nil {
		t.Fatal("disabled checks must stop new admissions but allow existing tasks to retry")
	}
}

func TestModUpdateMovingIgnoredCopy(t *testing.T) {
	a := newConfigTestApp(t)
	a.rootDir, a.workshopUpdateCheckEnabled = t.TempDir(), true
	path := addModUpdateCopy(t, a, "workshop/123456.vpk")
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	old := readUpdateSnapshot(t, a, 1).Items[0].ModUpdateTarget
	if err := a.SetModUpdateIgnored(old, true); err != nil {
		t.Fatal(err)
	}
	if result, err := a.MoveWorkshopFilesToAddons([]string{path}); err != nil || result.WarningCount != 0 || !result.Items[0].MetaSaved {
		t.Fatalf("move: %+v %v", result, err)
	}
	renamed, err := a.RenameVPKFile(filepath.Join(a.rootDir, "123456.vpk"), "renamed.vpk")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ToggleVPKFile(renamed); err != nil {
		t.Fatal(err)
	}
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	now := readUpdateSnapshot(t, a, 1).Items[0]
	if !now.Ignored || now.Location != "disabled" || now.Filename != "renamed.vpk" || now.DownloadedAt != old.DownloadedAt {
		t.Fatal(now)
	}
	if a.SetModUpdateIgnored(old, false) == nil {
		t.Fatal("stale path was accepted")
	}
}

func TestModUpdateSnapshotOrdinaryDownloadBlocks(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	a := newConfigTestApp(t)
	a.rootDir, a.workshopUpdateCheckEnabled = t.TempDir(), true
	addModUpdateCopy(t, a, "copy.vpk")
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	target := readUpdateSnapshot(t, a, 1).Items[0].ModUpdateTarget
	root, otherRoot := a.rootDir, t.TempDir()
	for _, tc := range []struct {
		root, id, name, status string
		update, blocked        bool
	}{
		{root, "000123456", "different.vpk", "pending", false, true},
		{root, "654321", "COPY.VPK", "paused", false, true},
		{root, "654321", "different.vpk", "downloading", false, false},
		{otherRoot, "123456", "copy.vpk", "downloading", false, false},
		{root, "123456", "copy.vpk", "completed", false, false},
		{root, "123456", "copy.vpk", "downloading", true, false},
	} {
		task := &DownloadTask{ID: "1-1", WorkshopID: tc.id, Filename: tc.name, rootDir: tc.root, Status: tc.status}
		if tc.update {
			task.UpdateTarget = &target
		}
		taskManager.mu.Lock()
		taskManager.tasks[task.ID] = task
		taskManager.mu.Unlock()
		item := readUpdateSnapshot(t, a, 1).Items[0]
		id, same := activeModUpdateConflict(target, root)
		if (item.BlockedReason != "") != tc.blocked || tc.blocked != (id != "" && !same) {
			t.Fatalf("snapshot and admission disagree: %+v, item=%+v conflict=%s same=%v", tc, item, id, same)
		}
	}
}

func TestModUpdateCheckRefreshesIgnoredVersions(t *testing.T) {
	a, op := newAPIRequestTestOperation(t, network.APILinePrimary)
	a.rootDir, a.workshopUpdateCheckEnabled = t.TempDir(), true
	path := addModUpdateCopy(t, a, "copy.vpk")
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	t1 := readUpdateSnapshot(t, a, 1).Items[0].ModUpdateTarget
	if err := a.SetModUpdateIgnored(t1, true); err != nil {
		t.Fatal(err)
	}
	revision := int64(1704067200)
	code := 1
	requests := 0
	setAPIRequestTestTransport(op, workshopRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		return workshopJSONResponse(r, fmt.Sprintf(`{"items":[{"publishedfileid":"123456","result":%d,"time_updated":%d}]}`, code, revision)), nil
	}))
	if got := a.CheckModUpdates(); got.EligibleCount != 1 || got.TotalUpdates != 1 || got.NewDetected != 0 || got.Root != a.rootDir {
		t.Fatal(got)
	}
	revision++
	a.CheckModUpdates()
	if requests != 1 || !readUpdateSnapshot(t, a, 1).Items[0].Ignored {
		t.Fatal("scheduled recheck discarded the cached version")
	}
	a.CheckModUpdatesNow()
	t2 := readUpdateSnapshot(t, a, 1).Items[0]
	if requests != 2 || t2.Ignored || t2.Version != "2024-01-01T00:00:01Z" || !a.GetVPKFiles()[0].HasUpdate {
		t.Fatalf("newer version did not restore reminder: %+v", t2)
	}
	if a.SetModUpdateIgnored(t1, true) == nil {
		t.Fatal("old ignore request suppressed a later version")
	}
	revision--
	a.CheckModUpdatesNow()
	if got := readUpdateSnapshot(t, a, 1).Items[0].Version; got != t2.Version {
		t.Fatalf("older response regressed known version: %s", got)
	}
	code = 9
	if got := a.CheckModUpdatesNow(); got.UnavailableCount != 1 || got.TotalUpdates != 0 {
		t.Fatal(got)
	}
	readUpdateSnapshot(t, a, 0)
	code = 1
	revision++
	a.CheckModUpdates()
	readUpdateSnapshot(t, a, 1)
	meta, err := LoadWorkshopMeta(path)
	if err != nil || meta.DownloadedAt != t1.DownloadedAt {
		t.Fatalf("check changed installation: %+v %v", meta, err)
	}
}

func TestModUpdateKnownInstallationAndLateResults(t *testing.T) {
	a, op := newAPIRequestTestOperation(t, network.APILinePrimary)
	a.rootDir, a.workshopUpdateCheckEnabled = t.TempDir(), true
	path := addModUpdateCopy(t, a, "copy.vpk")
	meta, _ := LoadWorkshopMeta(path)
	meta.DownloadedAt, meta.InstalledTimeUpdated = "2025-01-01T00:00:00Z", meta.TimeUpdated
	if err := writeWorkshopMeta(path, *meta); err != nil {
		t.Fatal(err)
	}
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	readUpdateSnapshot(t, a, 0)
	version := int64(1704067201)
	other := t.TempDir()
	setAPIRequestTestTransport(op, workshopRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if version > 1704067201 {
			if err := a.SetRootDirectory(other); err != nil {
				return nil, err
			}
		}
		return workshopJSONResponse(r, fmt.Sprintf(`{"items":[{"publishedfileid":"123456","result":1,"time_updated":%d}]}`, version)), nil
	}))
	a.CheckModUpdatesNow()
	seen := readUpdateSnapshot(t, a, 1).Items[0]
	version++
	a.CheckModUpdatesNow()
	readUpdateSnapshot(t, a, 0)
	meta, _ = LoadWorkshopMeta(path)
	if meta.TimeUpdated != seen.Version || a.validateModUpdateRetry(seen.ModUpdateTarget) == nil {
		t.Fatal("late response escaped the old directory")
	}
}

func TestModUpdateHistoryByAttemptAndRoot(t *testing.T) {
	a := newConfigTestApp(t)
	a.rootDir = t.TempDir()
	task := DownloadTask{
		ID: "1-1", rootDir: a.rootDir, Status: "failed", UpdateAttempt: 1, Title: "test",
		Error: "VPK 替换失败 https://private.invalid/?token=secret", FinishedAt: "2025-01-01T00:00:00Z",
		UpdateTarget: &ModUpdateTarget{Path: filepath.Join(a.rootDir, "copy.vpk"), WorkshopID: "123456"},
	}
	for _, status := range []string{"paused", "cancelled", "failed", "failed", "completed"} {
		task.Status = status
		if status == "completed" {
			task.UpdateAttempt++
			task.FinishedAt = "2025-01-01T00:00:01Z"
		}
		if err := a.recordModUpdateResult(task); err != nil {
			t.Fatal(err)
		}
	}
	history := readUpdateSnapshot(t, a, 0).History
	if len(history) != 2 || history[0].Status != "completed" || history[1].Error != "VPK 替换失败" {
		t.Fatal(history)
	}
	if err := a.SetRootDirectory(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if len(readUpdateSnapshot(t, a, 0).History) != 0 {
		t.Fatal("history leaked into another directory")
	}

	// Seed the limit in one write, then insert and replay out-of-order events.
	s, _ := a.readModUpdateStore()
	for i := 2; i < modUpdateHistoryLimit; i++ {
		s.History = append(s.History, ModUpdateRecord{TaskID: fmt.Sprint(i), FinishedAt: time.Unix(1600000000-int64(i), 0).UTC().Format(time.RFC3339)})
	}
	if err := a.saveModUpdateStoreLocked(s); err != nil {
		t.Fatal(err)
	}
	task.ID = "2-2"
	if err := a.recordModUpdateResult(task); err != nil {
		t.Fatal(err)
	}
	task.ID, task.FinishedAt = "3-3", "2000-01-01T00:00:00Z"
	if err := a.recordModUpdateResult(task); err != nil {
		t.Fatal(err)
	}
	s, err := a.readModUpdateStore()
	if err != nil || len(s.History) != modUpdateHistoryLimit || s.History[0].TaskID != "2-2" || s.History[len(s.History)-1].TaskID == task.ID {
		t.Fatalf("history retention: %d %v", len(s.History), err)
	}
	path := filepath.Join(a.configDir, "mod_updates.json")
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "secret") {
		t.Fatalf("saved private error: %v", err)
	}
	if err := os.WriteFile(path, []byte("{bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.GetModUpdateSnapshot(); err == nil || a.recordModUpdateResult(task) == nil {
		t.Fatal("damaged history was silently replaced")
	}
}
