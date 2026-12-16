package app

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func newClearHistoryApp(t *testing.T, configDir string) *App {
	t.Helper()
	a := newPersistentDownloadTestApp(t.TempDir(), configDir)
	a.workshopMetaEnabled, a.workshopUpdateCheckEnabled = true, true
	return a
}

// No workers or network requests. Seed the same task and result snapshots
// used by startup recovery, including valid local copies for failed retries.
func addClearHistoryTask(t *testing.T, a *App, id, status string) *DownloadTask {
	t.Helper()
	target := addUpdateQueueCopy(t, a, id+".vpk")
	task := &DownloadTask{
		ID: id, Status: status, WorkshopID: target.WorkshopID, rootDir: a.rootDir,
		UpdateTarget: &target, UpdateAttempt: 1, Filename: filepath.Base(target.Path),
	}
	if status == "completed" || status == "failed" {
		task.FinishedAt = time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
		if err := a.recordModUpdateResult(*task); err != nil {
			t.Fatal(err)
		}
	} else {
		task.DownloadedSize, task.TotalSize, task.Progress = 64, 100, 64
	}
	taskManager.tasks[id] = task
	return task
}

func TestClearModUpdateHistoryScopedAndDurable(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	a := newClearHistoryApp(t, t.TempDir())
	other := newClearHistoryApp(t, a.configDir)
	ignored := addUpdateQueueCopy(t, a, "ignored.vpk")
	if err := a.SetModUpdateIgnored(ignored, true); err != nil {
		t.Fatal(err)
	}
	addClearHistoryTask(t, a, "100-1", "completed")
	addClearHistoryTask(t, a, "100-2", "failed")
	kept := addClearHistoryTask(t, other, "100-3", "completed")
	if err := a.persistDownloadTasksNow(); err != nil {
		t.Fatal(err)
	}

	before, err := a.GetModUpdateSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	queue, err := os.ReadFile(a.downloadTaskStorePath())
	if err != nil {
		t.Fatal(err)
	}
	check := func(app *App) {
		t.Helper()
		state, err := app.readModUpdateStore()
		if err != nil || !state.ignored(ignored) || len(state.History) != 1 ||
			state.History[0].Root != other.rootDir || state.History[0].TaskID != kept.ID {
			t.Fatalf("cleared unrelated state or replayed a cleared result: %+v, err=%v", state, err)
		}
	}
	for range 2 {
		if err := a.ClearModUpdateHistory(a.rootDir); err != nil {
			t.Fatal(err)
		}
		check(a)
	}
	if len(a.GetDownloadTasks()) != 3 {
		t.Fatal("clearing history removed download tasks")
	}
	after, err := a.GetModUpdateSnapshot()
	if err != nil || !slices.Equal(before.Items, after.Items) {
		t.Fatalf("clearing history changed the update candidates: %+v, err=%v", after.Items, err)
	}
	if data, err := os.ReadFile(a.downloadTaskStorePath()); err != nil || !bytes.Equal(queue, data) {
		t.Fatal("clearing history rewrote the queue checkpoint")
	}
	// A fresh App rules out relying on a session-only deletion marker.
	restarted := restartPersistentDownloadTestApp(t, a.rootDir, a.configDir)
	check(restarted)
	if len(restarted.GetDownloadTasks()) != 3 {
		t.Fatal("clearing history discarded persisted queue records")
	}
	restarted.ClearCompletedTasks()
	check(restarted)
	if len(restarted.GetDownloadTasks()) != 0 {
		t.Fatal("normal cleanup retained finished tasks after history was cleared")
	}
	check(restartPersistentDownloadTestApp(t, a.rootDir, a.configDir))
}

func TestClearModUpdateHistoryKeepsActiveTasksAndLaterAttempts(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	a := newClearHistoryApp(t, t.TempDir())
	retry := addClearHistoryTask(t, a, "200-1", "failed")
	running := addClearHistoryTask(t, a, "200-2", "downloading")
	paused := addClearHistoryTask(t, a, "200-3", "paused")
	if err := a.persistDownloadTasksNow(); err != nil {
		t.Fatal(err)
	}
	if err := a.ClearModUpdateHistory(a.rootDir); err != nil {
		t.Fatal(err)
	}
	for id, status := range map[string]string{running.ID: "downloading", paused.ID: "paused"} {
		task := pauseTestSnapshot(t, id)
		if task.Status != status || task.Progress != 64 || task.DownloadedSize != 64 || task.UpdateAttempt != 1 {
			t.Fatalf("clearing history disturbed a live task: %+v", task)
		}
	}
	// A retry reuses the ID. An already-running transfer keeps its original
	// attempt number. Both finish after the clear and must remain visible.
	retry.UpdateAttempt++
	for _, task := range []*DownloadTask{retry, running} {
		task.Status = "completed"
		task.FinishedAt = time.Now().UTC().Add(time.Second).Format(time.RFC3339Nano)
		if err := a.recordModUpdateResult(*task); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.persistDownloadTasksNow(); err != nil {
		t.Fatal(err)
	}
	restarted := restartPersistentDownloadTestApp(t, a.rootDir, a.configDir)
	snapshot, err := restarted.GetModUpdateSnapshot()
	if err != nil || len(snapshot.History) != 2 {
		t.Fatalf("expected two results after clearing: %+v, err=%v", snapshot.History, err)
	}
	want := map[string]int{retry.ID: 2, running.ID: 1}
	for _, row := range snapshot.History {
		if row.Status != "completed" || row.Attempt != want[row.TaskID] {
			t.Fatalf("unexpected result after clearing: %+v", row)
		}
		delete(want, row.TaskID)
	}
	if len(want) != 0 {
		t.Fatalf("missing later attempts: %v", want)
	}
}

func TestClearModUpdateHistoryRejectsStaleRootAndDamagedStore(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	a := newClearHistoryApp(t, t.TempDir())
	addClearHistoryTask(t, a, "300-1", "failed")
	path := filepath.Join(a.configDir, "mod_updates.json")
	checkRejected := func(root string) {
		t.Helper()
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.ClearModUpdateHistory(root); err == nil {
			t.Fatal("expected clear to be rejected")
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("failed clear changed existing data: %q, err=%v", after, err)
		}
	}
	checkRejected(t.TempDir())
	if runtime.GOOS == "windows" {
		held, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer held.Close()
		checkRejected(a.rootDir)
		if err := held.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, data := range []string{`{"version":1,"history":[`, `{"version":999,"history":[]}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		checkRejected(a.rootDir)
	}
}
