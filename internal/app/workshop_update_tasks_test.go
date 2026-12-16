package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vpk-manager/internal/network"
)

const updateQueueFixtureID = "78901234"

func newUpdateQueueFixture(t *testing.T, parser workshopRoundTripFunc) *App {
	t.Helper()
	isolatePersistentDownloadTasks(t)
	a, op := newAPIRequestTestOperation(t, network.APILinePrimary)
	a.rootDir = filepath.Join(t.TempDir(), "addons")
	a.workshopUpdateCheckEnabled = true
	setAPIRequestTestTransport(op, parser)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.pauseDownloadsForExit(ctx); err != nil {
			t.Error(err)
		}
	})
	return a
}

func addUpdateQueueCopy(t *testing.T, a *App, rel string) ModUpdateTarget {
	t.Helper()
	path := filepath.Join(a.rootDir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old copy"), 0600); err != nil {
		t.Fatal(err)
	}
	meta := WorkshopMeta{WorkshopID: updateQueueFixtureID, DownloadedAt: time.Unix(1600000000, 0).UTC().Format(time.RFC3339), TimeUpdated: time.Unix(1700000000, 0).UTC().Format(time.RFC3339)}
	if err := writeWorkshopMeta(path, meta); err != nil {
		t.Fatal(err)
	}
	target := pendingModUpdate(path, &meta)
	a.vpkCache.Store(path, &VPKFileCache{File: VPKFile{WorkshopID: meta.WorkshopID, Path: path}, updateTarget: target})
	return target
}

func updateQueueRow(req *http.Request, link string, size int, stamp int64) *http.Response {
	return workshopJSONResponse(req, fmt.Sprintf(`[{"publishedfileid":"%s","result":1,"filename":"remote.vpk","file_url":%q,"file_size":"%d","time_updated":%d,"title":"Sample","children":[{"publishedfileid":"23456789"}]}]`, updateQueueFixtureID, link, size, stamp))
}

func waitUpdateResult(t *testing.T, a *App, id string, status string) DownloadTask {
	t.Helper()
	task := waitPauseTestTask(t, id, func(task DownloadTask) bool { return task.Status == "completed" || task.Status == "failed" })
	// Wait for the terminal snapshot and the independent history write.
	a.downloadPersistMu.Lock()
	a.downloadPersistMu.Unlock()
	if task.Status != status || task.FinishedAt == "" {
		t.Fatalf("unexpected update result: %+v", task)
	}
	return task
}

func TestModUpdateQueueInstallsExactCopy(t *testing.T) {
	for _, test := range []struct {
		name   string
		size   int
		ranges bool
	}{
		{"single", 128, false},
		{"chunked", 5*1024*1024 + 1234, true},
		{"rangeFallback", 5*1024*1024 + 1234, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload := bytes.Repeat([]byte("x"), test.size)
			var rangedRequests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if test.ranges {
					w.Header().Set("ETag", `"updated-vpk"`)
				}
				if r.Header.Get("Range") != "" {
					rangedRequests.Add(1)
				}
				http.ServeContent(w, r, "remote.vpk", time.Time{}, bytes.NewReader(payload))
			}))
			defer server.Close()
			var parses atomic.Int32
			a := newUpdateQueueFixture(t, func(req *http.Request) (*http.Response, error) {
				parses.Add(1)
				var ids []string
				if err := json.NewDecoder(req.Body).Decode(&ids); err != nil || len(ids) != 1 || ids[0] != updateQueueFixtureID {
					t.Errorf("wrong update IDs: %v, %v", ids, err)
				}
				return updateQueueRow(req, server.URL, len(payload), 1700000000), nil
			})
			target := addUpdateQueueCopy(t, a, filepath.Join("disabled", "nested", "_[tag]renamed.vpk"))
			other := addUpdateQueueCopy(t, a, updateQueueFixtureID+".vpk")
			order := filepath.Join(filepath.Dir(a.rootDir), "addonlist.txt")
			if err := os.WriteFile(order, []byte("original order"), 0600); err != nil {
				t.Fatal(err)
			}

			results := a.EnqueueModUpdates([]ModUpdateTarget{target, target})
			if len(results) != 2 || results[0].TaskID == "" || results[0].TaskID != results[1].TaskID || parses.Load() != 1 {
				t.Fatalf("duplicate submission: %+v, calls %d", results, parses.Load())
			}
			task := waitUpdateResult(t, a, results[0].TaskID, "completed")
			if task.UpdateAttempt != 1 || task.FilePath != target.Path || task.Filename != filepath.Base(target.Path) {
				t.Fatalf("wrong installed task: %+v", task)
			}
			for path, want := range map[string][]byte{target.Path: payload, other.Path: []byte("old copy"), order: []byte("original order")} {
				if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, want) {
					t.Fatalf("unexpected content at %s, err=%v", path, err)
				}
			}
			meta, err := LoadWorkshopMeta(target.Path)
			if err != nil || meta == nil || meta.InstalledTimeUpdated != target.Version || pendingModUpdate(target.Path, meta).Path != "" {
				t.Fatalf("updated metadata: %+v, err=%v", meta, err)
			}
			if test.ranges && rangedRequests.Load() < 3 {
				t.Fatal("chunked download did not run")
			}
			a.ClearCompletedTasks()
			snapshot, err := a.GetModUpdateSnapshot()
			if err != nil || len(a.GetDownloadTasks()) != 0 || len(snapshot.History) != 1 || snapshot.History[0].TaskID != task.ID {
				t.Fatalf("lost history after task cleanup: %+v err=%v", snapshot, err)
			}
		})
	}
}

func TestModUpdateQueueConflictAndPersistence(t *testing.T) {
	var requests atomic.Int32
	a := newUpdateQueueFixture(t, func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		return updateQueueRow(r, "https://example.invalid/mod", 10, 1700000000), nil
	})
	first := addUpdateQueueCopy(t, a, "first.vpk")
	second := addUpdateQueueCopy(t, a, filepath.Join("workshop", "second.vpk"))
	// Reserve the only slot without opening a connection.
	a.maxConcurrentDownloads = 1
	taskManager.running = 1
	ordinary := newDownloadTask(WorkshopFileDetails{PublishedFileId: updateQueueFixtureID, Filename: "mod.vpk"}, a.rootDir, false)
	ordinary.Status = "paused"
	taskManager.tasks[ordinary.ID] = ordinary
	if blocked := a.EnqueueModUpdates([]ModUpdateTarget{first}); blocked[0].TaskID != "" || blocked[0].Error == "" || requests.Load() != 0 {
		t.Fatalf("existing desktop download did not block update: %+v", blocked)
	}
	delete(taskManager.tasks, ordinary.ID)
	results := a.EnqueueModUpdates([]ModUpdateTarget{first, second})
	if requests.Load() != 1 || results[0].TaskID == "" || results[1].TaskID == "" || results[0].TaskID == results[1].TaskID {
		t.Fatalf("copies did not get independent tasks: %+v", results)
	}
	if duplicate := a.EnqueueModUpdates([]ModUpdateTarget{first}); duplicate[0].TaskID != results[0].TaskID || requests.Load() != 1 {
		t.Fatalf("duplicate did not reuse active task: %+v", duplicate)
	}
	detail := WorkshopFileDetails{PublishedFileId: updateQueueFixtureID, Filename: "mod.vpk"}
	if a.StartDownloadTask(detail, false) == "" || len(a.GetDownloadTasks()) != 2 {
		t.Fatal("desktop download overlapped an update")
	}
	mcp := newDownloadTask(detail, a.rootDir, false)
	mcp.policy = mcpWorkshopAllowReplace
	if id, created, err := a.admitMCPWorkshopDownload(t.Context(), mcp); err != nil || created || id == "" {
		t.Fatalf("MCP did not observe update: id=%q created=%v err=%v", id, created, err)
	}
	if err := a.loadDownloadTasks(); err != nil {
		t.Fatal(err)
	}
	for i, target := range []ModUpdateTarget{first, second} {
		task := pauseTestSnapshot(t, results[i].TaskID)
		if task.Status != "paused" || task.UpdateAttempt != 1 || task.UpdateTarget == nil || *task.UpdateTarget != target {
			t.Fatalf("restart lost update identity: %+v", task)
		}
	}
	taskManager.running = 1
	if err := a.ResumeDownloadTask(results[0].TaskID); err != nil {
		t.Fatal(err)
	}
	if task := pauseTestSnapshot(t, results[0].TaskID); task.UpdateAttempt != 1 || task.Status != "pending" || requests.Load() != 1 {
		t.Fatalf("resume created a new attempt: %+v", task)
	}
}

func TestModUpdateQueueConcurrentAdmissionsAndPartialFailure(t *testing.T) {
	a := newUpdateQueueFixture(t, func(req *http.Request) (*http.Response, error) {
		return updateQueueRow(req, "https://example.invalid/mod", 10, 1700000000), nil
	})
	target := addUpdateQueueCopy(t, a, "one.vpk")
	invalid := addUpdateQueueCopy(t, a, "deleted.vpk")
	if err := os.Remove(invalid.Path); err != nil {
		t.Fatal(err)
	}
	a.maxConcurrentDownloads = 1
	taskManager.running = 1
	var workers sync.WaitGroup
	results := make(chan []ModUpdateSubmission, 4)
	for range cap(results) {
		workers.Go(func() {
			results <- a.EnqueueModUpdates([]ModUpdateTarget{invalid, target})
		})
	}
	workers.Wait()
	close(results)
	tasks := a.GetDownloadTasks()
	if len(tasks) != 1 {
		t.Fatalf("concurrent clicks created %d tasks", len(tasks))
	}
	for rows := range results {
		if len(rows) != 2 || rows[0].Error == "" || rows[1].TaskID != tasks[0].ID {
			t.Fatalf("unexpected admission results: %+v", rows)
		}
	}
}

func TestModUpdateQueueRejectsChangedTargetAndKeepsNewerVersion(t *testing.T) {
	a := newUpdateQueueFixture(t, func(req *http.Request) (*http.Response, error) {
		t.Fatal("local installation should not call the parser")
		return nil, nil
	})
	target := addUpdateQueueCopy(t, a, "original.vpk")
	task := &DownloadTask{WorkshopID: target.WorkshopID, rootDir: a.rootDir, UpdateAttempt: 1, UpdateTarget: &target}
	download := filepath.Join(a.rootDir, "ready")
	if err := os.WriteFile(download, []byte("new content"), 0600); err != nil {
		t.Fatal(err)
	}
	// A run remains bound to its old root after a switch even if another
	// installation with the same filename and workshop ID is now visible.
	a.rootDir = t.TempDir()
	other := addUpdateQueueCopy(t, a, "original.vpk")
	meta, err := LoadWorkshopMeta(target.Path)
	if err != nil {
		t.Fatal(err)
	}
	meta.DownloadedAt = time.Now().Format(time.RFC3339)
	if err := writeWorkshopMeta(target.Path, *meta); err != nil {
		t.Fatal(err)
	}
	if err := a.installModUpdate(task, download); err == nil {
		t.Fatal("replacement ignored new installation identity")
	}
	meta.DownloadedAt = target.DownloadedAt
	meta.TimeUpdated = time.Unix(1800000000, 0).UTC().Format(time.RFC3339)
	if err := writeWorkshopMeta(target.Path, *meta); err != nil {
		t.Fatal(err)
	}
	if err := a.installModUpdate(task, download); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(other.Path); err != nil || string(data) != "old copy" {
		t.Fatalf("new root was changed: %q, %v", data, err)
	}
	updated, err := LoadWorkshopMeta(target.Path)
	if err != nil || updated.InstalledTimeUpdated != target.Version || pendingModUpdate(target.Path, updated).Version != meta.TimeUpdated {
		t.Fatalf("newer update lost during download: %+v, %v", updated, err)
	}
}

func TestModUpdateQueueRefreshesURLOnRetry(t *testing.T) {
	var parses, fresh atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fresh.Add(1)
		_, _ = w.Write([]byte("fresh"))
	}))
	defer server.Close()
	a := newUpdateQueueFixture(t, func(r *http.Request) (*http.Response, error) {
		url := server.URL + "/fresh"
		if parses.Add(1) == 1 {
			url = server.URL + "/old"
		}
		return updateQueueRow(r, url, 5, 1700000000), nil
	})
	target := addUpdateQueueCopy(t, a, "retry.vpk")
	id := a.EnqueueModUpdates([]ModUpdateTarget{target})[0].TaskID
	waitUpdateResult(t, a, id, "failed")
	if meta, _ := LoadWorkshopMeta(target.Path); meta.DownloadedAt != target.DownloadedAt {
		t.Fatal("failed transfer advanced local version")
	}
	results := a.EnqueueModUpdates([]ModUpdateTarget{target})
	if results[0].TaskID != id {
		t.Fatalf("retry did not reuse task %+v", results)
	}
	task := waitUpdateResult(t, a, id, "completed")
	if task.UpdateAttempt != 2 || !strings.HasSuffix(task.FileUrl, "/fresh") || fresh.Load() != 1 {
		t.Fatalf("retry reused stale URL: %+v", task)
	}
	if err := a.loadDownloadTasks(); err != nil {
		t.Fatal(err)
	}
	snapshot, err := a.GetModUpdateSnapshot()
	if err != nil || len(snapshot.History) != 2 || snapshot.History[0].Status != "completed" || snapshot.History[1].Status != "failed" {
		t.Fatalf("attempt history after restart: %+v err=%v", snapshot, err)
	}
}

func TestModUpdateQueueVersionChangeAndMalformedRestore(t *testing.T) {
	var requests atomic.Int32
	a := newUpdateQueueFixture(t, func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		if r.Method == "POST" {
			return updateQueueRow(r, "https://example.invalid/mod", 10, 0), nil
		}
		return workshopJSONResponse(r, `{"response":{"publishedfiledetails":[{"publishedfileid":"78901234","result":1,"time_updated":1800000000}]}}`), nil
	})
	target := addUpdateQueueCopy(t, a, "mod.vpk")
	results := a.EnqueueModUpdates([]ModUpdateTarget{target})
	if requests.Load() != 2 || len(a.GetDownloadTasks()) != 0 || !strings.Contains(results[0].Error, "更新版本已变化") {
		t.Fatalf("unverified version admitted: %+v", results)
	}
	meta, err := LoadWorkshopMeta(target.Path)
	if err != nil || pendingModUpdate(target.Path, meta).Version != time.Unix(1800000000, 0).UTC().Format(time.RFC3339) {
		t.Fatalf("new version not reflected: %+v err=%v", meta, err)
	}
	task := DownloadTask{WorkshopID: updateQueueFixtureID, ID: "10-1", Status: "pending", UpdateAttempt: 1}
	if err := a.writeDownloadTaskStore([]persistedDownloadTask{{Task: task, RootDir: a.rootDir}}); err != nil {
		t.Fatal(err)
	}
	if err := a.loadDownloadTasks(); err != nil {
		t.Fatal(err)
	}
	if failed := pauseTestSnapshot(t, task.ID); failed.Status != "failed" || failed.UpdateTarget == nil || a.RetryDownloadTask(task.ID) == nil {
		t.Fatalf("invalid update fell back to an ordinary task: %+v", failed)
	}
}

func TestModUpdateQueueWindowsFileInUse(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows file sharing semantics")
	}
	for _, sidecar := range []bool{false, true} {
		t.Run(fmt.Sprintf("sidecar-%t", sidecar), func(t *testing.T) {
			var transfers atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				transfers.Add(1)
				_, _ = w.Write([]byte("new"))
			}))
			defer server.Close()
			a := newUpdateQueueFixture(t, func(req *http.Request) (*http.Response, error) {
				return updateQueueRow(req, server.URL, 3, 1700000000), nil
			})
			target := addUpdateQueueCopy(t, a, "occupied.vpk")
			path := target.Path
			if sidecar {
				path = GetMetaFilePath(path)
			}
			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			id := a.EnqueueModUpdates([]ModUpdateTarget{target})[0].TaskID
			failed := waitUpdateResult(t, a, id, "failed")
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			want := "old copy"
			if sidecar {
				want = "new"
			}
			if data, err := os.ReadFile(target.Path); err != nil || string(data) != want || (failed.pendingMeta != nil) != sidecar {
				t.Fatalf("incorrect failure: task=%+v data=%s err=%v", failed, data, err)
			}
			if sidecar {
				a.ClearCompletedTasks()
				if err := a.loadDownloadTasks(); err != nil {
					t.Fatal(err)
				}
			}
			result, err := a.RetryFailedDownloadTasks([]string{id})
			if err != nil || result.Applied != 1 {
				t.Fatalf("retry = %+v err=%v", result, err)
			}
			task := waitUpdateResult(t, a, id, "completed")
			if task.UpdateAttempt != 2 || (sidecar && transfers.Load() != 1) {
				t.Fatalf("unexpected repeat: task=%+v transfers=%d", task, transfers.Load())
			}
		})
	}
}
