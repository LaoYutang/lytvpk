package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/panjf2000/ants/v2"
)

func TestDownloadBatchPauseRechecksRisk(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	app := newPersistentDownloadTestApp(t.TempDir(), t.TempDir())
	partial := filepath.Join(app.rootDir, "partial")
	if err := os.WriteFile(partial, []byte("unreported bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// The first transfer has written bytes ahead of its progress event.
	// The second still has a saved ETag but no response from its resumed GET.
	known := &DownloadTask{ID: "1-1", Status: "downloading", transfer: &downloadTransferState{mode: "single", tempPath: partial}}
	unknown := &DownloadTask{ID: "1-2", Status: "downloading", transfer: &downloadTransferState{mode: "single", validator: `"old"`}}
	selecting := &DownloadTask{ID: "1-3", Status: "selecting_ip", cancelFunc: cancel}
	queued := &DownloadTask{ID: "1-4"}
	done := &DownloadTask{ID: "1-5", Status: "finalizing"}
	for _, task := range []*DownloadTask{known, unknown, selecting, queued, done} {
		taskManager.tasks[task.ID] = task
	}
	taskManager.enqueueLocked(queued)
	ids := []string{queued.ID, selecting.ID, known.ID, unknown.ID, known.ID, done.ID}
	checkUnchanged := func() {
		t.Helper()
		assertDownloadWaiting(t, queued.ID)
		if ctx.Err() != nil || selecting.Status != "selecting_ip" || known.Status != "downloading" || unknown.Status != "downloading" {
			t.Fatal("confirmation request interrupted a download")
		}
		if data, err := os.ReadFile(partial); err != nil || string(data) != "unreported bytes" {
			t.Fatalf("unconfirmed pause changed the partial file: data=%q err=%v", data, err)
		}
	}
	first, err := app.PauseDownloadTasks(ids, "")
	if err != nil || first.Applied != 0 || first.Known != 1 || first.Unknown != 1 || first.Confirmation == "" {
		t.Fatalf("initial risk = %+v, err=%v", first, err)
	}
	checkUnchanged()

	// Unverified bytes have arrived while the confirmation dialog was open.
	unknown.transfer = &downloadTransferState{mode: "single"}
	unknown.DownloadedSize = 42
	second, err := app.PauseDownloadTasks(ids, first.Confirmation)
	if err != nil || second.Applied != 0 || second.Known != 2 || second.Unknown != 0 || second.Confirmation == "" || second.Confirmation == first.Confirmation {
		t.Fatalf("stale confirmation accepted or wrong risk = %+v, err=%v", second, err)
	}
	checkUnchanged()
	result, err := app.PauseDownloadTasks(ids, second.Confirmation)
	if err != nil || result.Applied != 4 || result.Skipped != 1 || len(result.Failures) != 0 || result.Confirmation != "" {
		t.Fatalf("confirmed pause = %+v, err=%v", result, err)
	}
	if ctx.Err() == nil || selecting.Status != "pausing" || known.Status != "pausing" || unknown.Status != "pausing" ||
		queued.Status != "paused" || queued.queued != nil || done.Status != "finalizing" {
		t.Fatal("confirmed pause missed an eligible task or interrupted finalization")
	}
}

func TestDownloadBatchPauseRiskFollowsTransferHTTP(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	app := newPersistentDownloadTestApp(t.TempDir(), t.TempDir())
	app.maxConcurrentDownloads = 1
	payload := noETagLargePayload()
	first := newNoETagWholeSource(t, payload)
	second := newNoETagWholeSource(t, payload)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := app.pauseDownloadsForExit(ctx); err != nil {
			t.Error(err)
		}
	})
	ids := []string{
		app.StartDownloadTask(WorkshopFileDetails{PublishedFileId: "900005", Filename: "mod.vpk", FileUrl: first.url}, false),
		app.StartDownloadTask(WorkshopFileDetails{PublishedFileId: "900006", Filename: "mod.vpk", FileUrl: second.url}, false),
	}
	waitPauseTestTask(t, ids[0], func(task DownloadTask) bool { return task.DownloadedSize > 0 })
	initial, err := app.PauseDownloadTasks(ids, "")
	if err != nil || initial.Known != 1 || initial.Confirmation == "" || initial.Applied != 0 {
		t.Fatalf("initial risk = %+v, err=%v", initial, err)
	}
	assertDownloadWaiting(t, ids[1])
	// The first request completes and the queued task takes its slot while
	// the dialog is open. The risk count is unchanged, but consent is stale.
	first.resumeFirst()
	assertPauseTestCompletedFile(t, app, ids[0], payload)
	waitPauseTestTask(t, ids[1], func(task DownloadTask) bool { return task.DownloadedSize > 0 })
	updated, err := app.PauseDownloadTasks(ids, initial.Confirmation)
	if err != nil || updated.Applied != 0 || updated.Known != 1 || updated.Confirmation == "" || updated.Confirmation == initial.Confirmation {
		t.Fatalf("confirmation reused for another transfer: %+v err=%v", updated, err)
	}
	result, err := app.PauseDownloadTasks(ids, updated.Confirmation)
	if err != nil || result.Applied != 1 || result.Skipped != 1 || result.Confirmation != "" {
		t.Fatalf("confirmed pause = %+v, err=%v", result, err)
	}
	waitPauseTestTask(t, ids[1], func(task DownloadTask) bool { return task.Status == "paused" })
	assertNoETagPausedReset(t, app.rootDir, ids[1])

	// Even a weaker warning on the same ID requires fresh consent after
	// another action has already restarted that download.
	second.holdSecond.Store(true)
	if err := app.ResumeDownloadTask(ids[1]); err != nil {
		t.Fatal(err)
	}
	waitPauseTestSignal(t, second.secondSent, "new attempt awaiting bytes")
	replayed, err := app.PauseDownloadTasks(ids, updated.Confirmation)
	if err != nil || replayed.Applied != 0 || replayed.Unknown != 1 || replayed.Confirmation == "" {
		t.Fatalf("old consent applied to a new attempt: %+v err=%v", replayed, err)
	}
	second.releaseSecond()
	assertPauseTestCompletedFile(t, app, ids[1], payload)
	if pauseTestSnapshot(t, ids[0]).Status != "completed" || first.fullGets.Load() != 1 {
		t.Fatal("previously completed transfer was disturbed")
	}
}

func assertDownloadBatchQueue(t *testing.T, want ...string) {
	t.Helper()
	taskManager.mu.RLock()
	defer taskManager.mu.RUnlock()
	var got []string
	for e := taskManager.waiting.Front(); e != nil; e = e.Next() {
		got = append(got, e.Value.(*DownloadTask).ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("FIFO = %v, want %v", got, want)
	}
}

func TestDownloadBatchPauseAndConcurrentResumeHTTP(t *testing.T) {
	blockedRoot := t.TempDir()
	app, ids, servers := startDownloadQueue(t, 4)
	if err := app.PauseDownloadTask(ids[2]); err != nil {
		t.Fatal(err)
	}
	// The fourth desktop task and a new MCP submission are outside the click
	// snapshot. Force the MCP worker to fail locally before any CDN request.
	root := app.GetRootDirectory()
	if err := os.WriteFile(filepath.Join(blockedRoot, "temp"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.SetRootDirectory(blockedRoot); err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(t.Context(), mcpAccessKey{}, &mcpRequestAccess{
		ctx: t.Context(), modDownloadScope: t.Context(), granted: mcpModDownloadPermission, modDownloadClientKey: "test",
	})
	mcp, created, err := app.enqueueMCPWorkshopDownload(ctx, WorkshopFileDetails{
		Result: 1, PublishedFileId: "900004", Filename: "mod.vpk", FileUrl: "https://cdn.steamusercontent.com/ugc/test",
	}, blockedRoot, false)
	if err != nil || !created {
		t.Fatalf("MCP submission: created=%v err=%v", created, err)
	}
	if err := app.SetRootDirectory(root); err != nil {
		t.Fatal(err)
	}
	waitPauseTestRequest(t, servers[0].requests)
	result, err := app.PauseDownloadTasks(ids[:3], "")
	if err != nil || result.Applied != 2 || result.Skipped != 1 || result.Confirmation != "" || len(result.Failures) != 0 {
		t.Fatalf("pause = %+v, err=%v", result, err)
	}
	waitPauseTestSignal(t, servers[3].firstChunkSent, "desktop task outside the snapshot")
	for i, id := range ids[:3] {
		if task := pauseTestSnapshot(t, id); task.Status != "paused" || task.queued != nil || task.cancelFunc != nil {
			t.Fatalf("task %d still active: %s", i, task.Status)
		}
		if i > 0 && servers[i].getCount.Load() != 0 {
			t.Fatalf("paused task %d was dispatched during batch pause", i)
		}
	}
	assertDownloadBatchQueue(t, mcp)

	// Race two clicks against each other with a full slot and a nonempty queue.
	results := make(chan DownloadBatchResult, 2)
	submit := func() {
		result, err := app.ResumeDownloadTasks([]string{ids[2], ids[1], ids[0], ids[1]})
		if err != nil || len(result.Failures) != 0 {
			t.Errorf("resume = %+v, err=%v", result, err)
		}
		results <- result
	}
	if err := ants.Submit(submit); err != nil {
		t.Fatal(err)
	}
	submit()
	if first, second := <-results, <-results; first.Applied+second.Applied != 3 {
		t.Fatalf("duplicate resume: %+v, %+v", first, second)
	}
	assertDownloadBatchQueue(t, mcp, ids[0], ids[1], ids[2])
	if task := pauseTestSnapshot(t, ids[0]); task.DownloadedSize == 0 || task.transfer == nil || task.transfer.responseConfirmed {
		t.Fatal("resume discarded the partial file or trusted a stale ETag")
	}
	if err := app.CancelDownloadTask(ids[3]); err != nil {
		t.Fatal(err)
	}
	request := waitPauseTestRequest(t, servers[0].requests)
	if request.rangeHeader != "bytes=16384-" || request.ifRange != `"pause-test-v1"` {
		t.Fatalf("unsafe batch resume: %+v", request)
	}
	assertPauseTestCompletedFile(t, app, ids[0], pauseTestPayload())
	waitPauseTestSignal(t, servers[1].firstChunkSent, "next resumed task")
	assertDownloadWaiting(t, ids[2])
	if pauseTestSnapshot(t, mcp).Status != "failed" || servers[0].getCount.Load() != 2 || servers[2].getCount.Load() != 0 {
		t.Fatal("batch bypassed the existing queue or the one-worker limit")
	}
}

func TestDownloadBatchRetryOrderAndRestart(t *testing.T) {
	app, ids, _ := startDownloadQueue(t, 2)
	const earlier, later = "2026-01-01 00:00:00", "2026-01-01 00:00:01"
	otherRoot := t.TempDir()
	for _, task := range []*DownloadTask{
		{ID: "100-10", CreatedAt: earlier, Status: "failed", rootDir: app.rootDir},
		{ID: "100-9", CreatedAt: earlier, Status: "failed", rootDir: app.rootDir},
		{ID: "90-1", CreatedAt: later, Status: "failed", rootDir: app.rootDir},
		{ID: "100-8", CreatedAt: earlier, Status: "failed", rootDir: otherRoot, Error: "original failure"},
		{ID: "100-7", CreatedAt: earlier, Status: "cancelled", rootDir: app.rootDir},
	} {
		addPauseConfirmationTask(t, task)
	}
	result, err := app.RetryFailedDownloadTasks([]string{"90-1", "100-10", "100-8", "100-9", "100-7", "100-9", ids[0]})
	if err != nil || result.Applied != 3 || result.Skipped != 2 || len(result.Failures) != 1 || result.Failures[0].ID != "100-8" || result.Failures[0].Error == "" {
		t.Fatalf("retry = %+v, err=%v", result, err)
	}
	assertDownloadBatchQueue(t, ids[1], "100-9", "100-10", "90-1")
	if failed := pauseTestSnapshot(t, "100-8"); failed.Status != "failed" || failed.rootDir != otherRoot || failed.Error != "original failure" {
		t.Fatalf("failed retry overwrote original task: %+v", failed)
	}
	if pauseTestSnapshot(t, "100-7").Status != "cancelled" {
		t.Fatal("batch retry revived a cancelled task")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := app.pauseDownloadsForExit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := app.PauseDownloadTasks(ids, ""); err == nil {
		t.Fatal("accepted batch pause during exit")
	}
	if _, err := app.ResumeDownloadTasks(ids); err == nil {
		t.Fatal("accepted batch resume during exit")
	}
	if _, err := app.RetryFailedDownloadTasks([]string{"100-8"}); err == nil {
		t.Fatal("accepted batch retry during exit")
	}
	restartPersistentDownloadTestApp(t, app.rootDir, app.configDir)
	for _, id := range []string{ids[0], ids[1], "100-9", "100-10", "90-1"} {
		if task := pauseTestSnapshot(t, id); task.Status != "paused" || task.queued != nil || task.cancelFunc != nil {
			t.Fatalf("task %s restarted automatically: %+v", id, task)
		}
	}
}

func TestDownloadBatchFailedSave(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	app := newPersistentDownloadTestApp(t.TempDir(), filepath.Join(t.TempDir(), "blocked"))
	if err := os.WriteFile(app.configDir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	queued := &DownloadTask{ID: "1-1", rootDir: app.rootDir}
	failed := &DownloadTask{ID: "1-2", rootDir: app.rootDir, Status: "failed", Error: "original failure"}
	taskManager.tasks[queued.ID], taskManager.tasks[failed.ID] = queued, failed
	taskManager.enqueueLocked(queued)
	if _, err := app.PauseDownloadTasks([]string{queued.ID}, ""); err == nil || queued.Status != "paused" {
		t.Fatalf("pause failed to report a storage error or left a task runnable: status=%s err=%v", queued.Status, err)
	}
	resume, err := app.ResumeDownloadTasks([]string{queued.ID})
	if err != nil || resume.Applied != 0 || len(resume.Failures) != 1 || resume.Failures[0].ID != queued.ID || resume.Failures[0].Error == "" {
		t.Fatalf("resume after storage failure = %+v, err=%v", resume, err)
	}
	retry, err := app.RetryFailedDownloadTasks([]string{failed.ID})
	if err != nil || retry.Applied != 0 || len(retry.Failures) != 1 || retry.Failures[0].ID != failed.ID || retry.Failures[0].Error == "" {
		t.Fatalf("retry after storage failure = %+v, err=%v", retry, err)
	}
	if queued.Status != "paused" || failed.Status != "failed" || failed.Error != "original failure" || taskManager.running != 0 || taskManager.waiting.Len() != 0 {
		t.Fatal("unsaved restart was published")
	}
}
