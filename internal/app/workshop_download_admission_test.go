package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestWorkshopDownloadAdmissionDeduplicatesAndPersists(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	root := t.TempDir()
	app := newPersistentDownloadTestApp(root, t.TempDir())
	details := WorkshopFileDetails{PublishedFileId: "1234567890", Filename: "mod.vpk"}
	type result struct {
		id      string
		created bool
		err     error
	}
	results := make(chan result, 8)
	var submissions sync.WaitGroup
	for range cap(results) {
		submissions.Go(func() {
			task := newDownloadTask(details, root, false, nil)
			task.policy = mcpWorkshopNoReplace
			id, created, err := app.admitMCPWorkshopDownload(context.Background(), task)
			results <- result{id, created, err}
		})
	}
	submissions.Wait()
	close(results)

	var id string
	var creations int
	for submission := range results {
		if submission.err != nil || submission.id == "" {
			t.Fatalf("submit download = %+v", submission)
		}
		if id != "" && id != submission.id {
			t.Fatalf("dedupe returned task %s and %s", id, submission.id)
		}
		id = submission.id
		if submission.created {
			creations++
		}
	}
	if creations != 1 {
		t.Fatalf("created %d tasks, want one", creations)
	}
	records, err := app.readDownloadTaskStore()
	if err != nil || len(records) != 1 || records[0].Task.ID != id || records[0].Policy != mcpWorkshopNoReplace {
		t.Fatalf("persisted task = %+v, error = %v", records, err)
	}

	taskManager.mu.Lock()
	taskManager.tasks[id].Status = "paused"
	taskManager.mu.Unlock()
	if desktopID := app.StartDownloadTask(details, false); desktopID != id {
		t.Fatalf("desktop returned %q for existing MCP task %q", desktopID, id)
	}
}

func TestWorkshopDownloadAdmissionRejectsFailedSaveAndChangedRoot(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	root := t.TempDir()
	configPath := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(configPath, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	app := newPersistentDownloadTestApp(root, configPath)
	details := WorkshopFileDetails{PublishedFileId: "1234567890", Filename: "mod.vpk"}
	task := newDownloadTask(details, root, false, nil)
	task.policy = mcpWorkshopNoReplace
	if id, created, err := app.admitMCPWorkshopDownload(context.Background(), task); !errors.Is(err, errMCPWorkshopDownloadSave) || created || id != "" {
		t.Fatalf("submit with blocked storage: id=%q created=%v err=%v", id, created, err)
	}
	if tasks := app.GetDownloadTasks(); len(tasks) != 0 {
		t.Fatalf("failed save published tasks: %+v", tasks)
	}

	app.configDir = t.TempDir()
	task.rootDir = t.TempDir()
	if id, created, err := app.admitMCPWorkshopDownload(context.Background(), task); !errors.Is(err, errMCPWorkshopDownloadRootChanged) || created || id != "" {
		t.Fatalf("submit for stale root: id=%q created=%v err=%v", id, created, err)
	}
	task.rootDir = root
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if id, created, err := app.admitMCPWorkshopDownload(ctx, task); !errors.Is(err, context.Canceled) || created || id != "" {
		t.Fatalf("submit with cancelled context: id=%q created=%v err=%v", id, created, err)
	}
	if records, err := app.readDownloadTaskStore(); err != nil || len(records) != 0 {
		t.Fatalf("rejected requests saved tasks: %+v, error %v", records, err)
	}
}

func TestWorkshopDownloadAdmissionRequiresReplacementConsent(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	root := t.TempDir()
	app := newPersistentDownloadTestApp(root, t.TempDir())
	details := WorkshopFileDetails{PublishedFileId: "1234567890", Filename: "mod.vpk"}
	task := newDownloadTask(details, root, false, nil)
	task.policy = mcpWorkshopNoReplace
	target := filepath.Join(root, task.Filename)
	if err := os.WriteFile(target, []byte("installed"), 0600); err != nil {
		t.Fatal(err)
	}
	if !app.workshopDownloadReplacementPossible(root, details) {
		t.Fatal("existing target was not reported as a replacement")
	}
	if id, created, err := app.admitMCPWorkshopDownload(context.Background(), task); !errors.Is(err, errMCPWorkshopReplacementConfirmation) || created || id != "" {
		t.Fatalf("submit before replacement confirmation: id=%q created=%v err=%v", id, created, err)
	}

	task.policy = mcpWorkshopAllowReplace
	if id, created, err := app.admitMCPWorkshopDownload(context.Background(), task); id != task.ID || !created || err != nil {
		t.Fatalf("submit with replacement confirmation: id=%q created=%v err=%v", id, created, err)
	}
	tempPath := filepath.Join(root, "incoming")
	if err := os.WriteFile(tempPath, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.installDownloadedWorkshopFile(task, root, tempPath, target); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "new" {
		t.Fatalf("installed content = %q, error = %v", data, err)
	}
}

func TestWorkshopDownloadAdmissionRestoresNoReplacePolicy(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	root, config := t.TempDir(), t.TempDir()
	app := newPersistentDownloadTestApp(root, config)
	details := WorkshopFileDetails{PublishedFileId: "1234567890", Filename: "mod.vpk"}
	task := newDownloadTask(details, root, false, nil)
	task.policy = mcpWorkshopNoReplace
	id, created, err := app.admitMCPWorkshopDownload(context.Background(), task)
	if err != nil || !created {
		t.Fatalf("submit new download: id=%q created=%v err=%v", id, created, err)
	}
	app = restartPersistentDownloadTestApp(t, root, config)
	restored := pauseTestSnapshot(t, id)
	if restored.Status != "paused" || restored.policy != mcpWorkshopNoReplace {
		t.Fatalf("restored task = %+v", restored)
	}
	target := filepath.Join(root, restored.Filename)
	incoming := filepath.Join(root, "incoming")
	if err := os.WriteFile(target, []byte("added after enqueue"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(incoming, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.installDownloadedWorkshopFile(&restored, root, incoming, target); !errors.Is(err, errMCPWorkshopReplacementConfirmation) {
		t.Fatalf("install with a newly existing file: %v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "added after enqueue" {
		t.Fatalf("existing content = %q, error = %v", data, err)
	}
	newPath := filepath.Join(root, "free.vpk")
	if err := app.installDownloadedWorkshopFile(&restored, root, incoming, newPath); err != nil {
		t.Fatalf("install at a free target: %v", err)
	}
	if data, err := os.ReadFile(newPath); err != nil || string(data) != "new" {
		t.Fatalf("new content = %q, error = %v", data, err)
	}
}

func TestWorkshopDownloadClientRejectsUnapprovedMCPRedirect(t *testing.T) {
	client := newWorkshopDownloadClient(nil, 0, true)
	request, err := http.NewRequest(http.MethodGet, "http://127.0.0.1/private", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.CheckRedirect(request, nil); !errors.Is(err, errMCPWorkshopDownloadURL) {
		t.Fatalf("unsafe redirect returned %v", err)
	}
	if client := newWorkshopDownloadClient(nil, 0, false); client.CheckRedirect != nil {
		t.Fatal("desktop redirect behavior changed")
	}
}
