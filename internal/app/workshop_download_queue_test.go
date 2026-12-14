package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func setDownloadTestLimit(t *testing.T, app *App, limit int) {
	t.Helper()
	config := app.GetAppConfig()
	config.MaxConcurrentDownloads = limit
	if err := app.SaveAppConfig(config); err != nil {
		t.Fatal(err)
	}
}

// The first response from each endpoint stays open until its request is
// cancelled. No timing window is required to distinguish queued from running.
func startDownloadQueue(t *testing.T, count int) (*App, []string, []*pauseTestServer) {
	t.Helper()
	isolatePersistentDownloadTasks(t)
	app := newPersistentDownloadTestApp(t.TempDir(), t.TempDir())
	setDownloadTestLimit(t, app, 1)
	payload := pauseTestPayload()
	ids := make([]string, count)
	servers := make([]*pauseTestServer, count)
	for i := range count {
		servers[i] = newPauseTestServer(t, payload, "range")
		ids[i] = app.StartDownloadTask(WorkshopFileDetails{
			PublishedFileId: strconv.Itoa(900000 + i), Filename: "mod.vpk",
			FileUrl: servers[i].url, FileSize: strconv.Itoa(len(payload)),
		}, false)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := app.pauseDownloadsForExit(ctx); err != nil {
			t.Error(err)
		}
	})
	waitPauseTestTask(t, ids[0], func(task DownloadTask) bool { return task.DownloadedSize > 0 })
	return app, ids, servers
}

func assertDownloadWaiting(t *testing.T, id string) {
	t.Helper()
	task := pauseTestSnapshot(t, id)
	if task.Status != "pending" || task.queued == nil || task.cancelFunc != nil {
		t.Fatalf("expected %s waiting without a worker, got %s", id, task.Status)
	}
}

func TestDownloadQueueLimitChangesAndRequeueOrder(t *testing.T) {
	app, ids, servers := startDownloadQueue(t, 6)
	for _, id := range ids[1:] {
		assertDownloadWaiting(t, id)
	}
	// These two attempts must lose their old queue positions.
	if err := app.PauseDownloadTask(ids[1]); err != nil || pauseTestSnapshot(t, ids[1]).Status != "paused" {
		t.Fatalf("pause waiting task: %v", err)
	}
	if err := app.CancelDownloadTask(ids[2]); err != nil || pauseTestSnapshot(t, ids[2]).Status != "cancelled" {
		t.Fatalf("cancel waiting task: %v", err)
	}
	if err := app.ResumeDownloadTask(ids[1]); err != nil {
		t.Fatal(err)
	}
	if err := app.RetryDownloadTask(ids[2]); err != nil {
		t.Fatal(err)
	}
	if app.ResumeDownloadTask(ids[1]) == nil || app.RetryDownloadTask(ids[2]) == nil {
		t.Fatal("accepted a duplicate queue entry")
	}
	setDownloadTestLimit(t, app, 3)
	for _, i := range []int{3, 4} {
		waitPauseTestTask(t, ids[i], func(task DownloadTask) bool { return task.DownloadedSize > 0 })
	}
	setDownloadTestLimit(t, app, 1)
	for _, i := range []int{0, 3, 4} {
		if got := pauseTestSnapshot(t, ids[i]).Status; got != "downloading" {
			t.Fatalf("limit decrease interrupted %d: %s", i, got)
		}
	}
	for _, i := range []int{0, 3} {
		if err := app.CancelDownloadTask(ids[i]); err != nil {
			t.Fatal(err)
		}
		waitPauseTestTask(t, ids[i], func(task DownloadTask) bool { return task.Status == "cancelled" })
		app.scheduleDownloads()
		for _, waiting := range []int{5, 1, 2} {
			assertDownloadWaiting(t, ids[waiting])
		}
	}
	for _, pair := range [][2]int{{4, 5}, {5, 1}, {1, 2}} {
		if err := app.CancelDownloadTask(ids[pair[0]]); err != nil {
			t.Fatal(err)
		}
		waitPauseTestSignal(t, servers[pair[1]].firstChunkSent, "next FIFO transfer")
	}
	for i, server := range servers {
		if got := server.getCount.Load(); got != 1 {
			t.Fatalf("task %d made %d GETs, want exactly one", i, got)
		}
	}
}

func TestDownloadQueueExitAndRestart(t *testing.T) {
	app, ids, servers := startDownloadQueue(t, 4)
	if err := app.PauseDownloadTask(ids[0]); err != nil {
		t.Fatal(err)
	}
	waitPauseTestSignal(t, servers[1].firstChunkSent, "second download")
	if err := app.ResumeDownloadTask(ids[0]); err != nil {
		t.Fatal(err)
	}
	assertDownloadWaiting(t, ids[0])
	saved := pauseTestSnapshot(t, ids[0])
	if saved.transfer == nil || saved.DownloadedSize == 0 {
		t.Fatal("requeued transfer lost its checkpoint")
	}
	if err := app.CancelDownloadTask(ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(saved.transfer.tempPath); !os.IsNotExist(err) {
		t.Fatalf("cancelled queued partial still exists: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := app.pauseDownloadsForExit(ctx); err != nil {
		t.Fatal(err)
	}
	setDownloadTestLimit(t, app, 8)
	if app.ResumeDownloadTask(ids[2]) == nil || app.RetryDownloadTask(ids[0]) == nil {
		t.Fatal("exit did not close admission")
	}
	for _, id := range ids[1:] {
		if got := pauseTestSnapshot(t, id).Status; got != "paused" {
			t.Fatalf("exit left %s in %s", id, got)
		}
	}
	restored := restartPersistentDownloadTestApp(t, app.rootDir, app.configDir)
	setDownloadTestLimit(t, restored, 8)
	for _, id := range ids[1:] {
		if task := pauseTestSnapshot(t, id); task.Status != "paused" || task.queued != nil || task.cancelFunc != nil {
			t.Fatalf("restored task %s restarted without explicit resume", id)
		}
	}
	if servers[2].getCount.Load() != 0 || servers[3].getCount.Load() != 0 {
		t.Fatal("a waiting task made a request during exit or restart")
	}
	if err := restored.ResumeDownloadTask(ids[2]); err != nil {
		t.Fatal(err)
	}
	waitPauseTestSignal(t, servers[2].firstChunkSent, "explicit resume")
	if err := restored.pauseDownloadsForExit(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadQueueWorkerRejectionAndFailedSave(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	app := newPersistentDownloadTestApp(t.TempDir(), t.TempDir())
	app.maxConcurrentDownloads = 1
	for i := range 2 {
		task := newDownloadTask(WorkshopFileDetails{PublishedFileId: strconv.Itoa(800000 + i)}, app.rootDir, false)
		if _, created, err := app.admitMCPWorkshopDownload(t.Context(), task); err != nil || !created {
			t.Fatalf("admission: created=%v err=%v", created, err)
		}
	}
	var submissions int
	app.dispatchDownloads(func(func()) error {
		submissions++
		return errors.New("pool closed")
	})
	if submissions != 2 || taskManager.running != 0 || taskManager.waiting.Len() != 0 {
		t.Fatal("failed submission leaked a slot or blocked the next attempt")
	}
	app.configDir = filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(app.configDir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, task := range app.GetDownloadTasks() {
		if task.Status != "failed" || app.RetryDownloadTask(task.ID) == nil {
			t.Fatal("rejected worker did not fail or retry ignored a failed save")
		}
	}
	id := app.StartDownloadTask(WorkshopFileDetails{PublishedFileId: "999999"}, false)
	if pauseTestSnapshot(t, id).Status != "failed" || taskManager.running != 0 || taskManager.waiting.Len() != 0 {
		t.Fatal("failed save became runnable")
	}
}
