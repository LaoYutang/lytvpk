package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDownloadQueueMixedSourcesHTTP(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	root, blockedRoot := t.TempDir(), t.TempDir()
	app := newPersistentDownloadTestApp(root, t.TempDir()) // No configuration: three slots.
	// A real MCP admission needs a CDN URL. Fail its worker locally at MkdirAll,
	// before any HEAD or GET, and verify that failure releases its slot.
	if err := os.WriteFile(filepath.Join(blockedRoot, "temp"), nil, 0600); err != nil {
		t.Fatal(err)
	}

	requests := make(chan string, 8)
	finishFirst := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"stable"`)
		w.Header().Set("Content-Length", "2")
		_, _ = w.Write([]byte("a"))
		w.(http.Flusher).Flush()
		requests <- r.Method + " " + r.URL.Path
		if r.URL.Path == "/100101" {
			select {
			case <-finishFirst:
				_, _ = w.Write([]byte("b"))
			case <-r.Context().Done():
			}
			return
		}
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := app.pauseDownloadsForExit(ctx); err != nil {
			t.Error(err)
		}
	})

	start := func(id string) string {
		return app.StartDownloadTask(WorkshopFileDetails{
			PublishedFileId: id, Filename: "mod.vpk", FileUrl: server.URL + "/" + id, FileSize: "2",
		}, false)
	}
	waitGET := func(id string) {
		t.Helper()
		want := "GET /" + pauseTestSnapshot(t, id).WorkshopID
		select {
		case got := <-requests:
			if got != want {
				t.Fatalf("next request = %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			task := pauseTestSnapshot(t, id)
			t.Fatalf("timed out waiting for %s: status=%s error=%s", want, task.Status, task.Error)
		}
		waitPauseTestTask(t, id, func(task DownloadTask) bool { return task.DownloadedSize == 1 })
	}
	assertQueued := func(ids ...string) {
		t.Helper()
		for _, id := range ids {
			task := pauseTestSnapshot(t, id)
			if task.Status != "pending" || task.cancelFunc != nil || task.transfer != nil {
				t.Fatalf("task %s started ahead of its turn: status=%s", id, task.Status)
			}
		}
		select {
		case got := <-requests:
			t.Fatalf("unexpected request while all slots were busy: %s", got)
		default:
		}
	}

	first := start("100101")
	waitGET(first)
	second := start("100102")
	waitGET(second)
	third := start("100103")
	waitGET(third)

	if err := app.SetRootDirectory(blockedRoot); err != nil {
		t.Fatal(err)
	}
	request, cancel := context.WithCancel(t.Context())
	ctx := context.WithValue(request, mcpAccessKey{}, &mcpRequestAccess{
		ctx: request, modDownloadScope: t.Context(), granted: mcpModDownloadPermission, modDownloadClientKey: "test",
	})
	fourth, created, err := app.enqueueMCPWorkshopDownload(ctx, WorkshopFileDetails{
		Result: 1, PublishedFileId: "100104", Filename: "mod.vpk", FileUrl: "https://cdn.steamusercontent.com/ugc/test",
	}, blockedRoot, false)
	cancel() // The MCP request ends as soon as admission returns.
	if err != nil || !created {
		t.Fatalf("MCP enqueue: created=%v err=%v", created, err)
	}
	assertQueued(fourth)
	records, err := app.readDownloadTaskStore()
	if err != nil || len(records) != 4 {
		t.Fatalf("saved tasks = %d, err=%v", len(records), err)
	}
	if !slices.ContainsFunc(records, func(record persistedDownloadTask) bool {
		return record.Task.ID == fourth && record.Task.Status == "pending" && record.Policy == mcpWorkshopNoReplace && record.Transfer == nil
	}) {
		t.Fatal("MCP task missing from the saved queue or already transferring")
	}

	if err := app.SetRootDirectory(root); err != nil {
		t.Fatal(err)
	}
	fifth, sixth, seventh := start("100105"), start("100106"), start("100107")
	assertQueued(fourth, fifth, sixth, seventh)
	close(finishFirst)
	waitGET(fifth)
	if task := pauseTestSnapshot(t, first); task.Status != "completed" {
		t.Fatalf("first task status = %s", task.Status)
	}
	if task := pauseTestSnapshot(t, fourth); task.Status != "failed" || !strings.HasPrefix(task.Error, "Failed to create temp dir:") {
		t.Fatalf("MCP worker did not run before fifth task: status=%s error=%s", task.Status, task.Error)
	}
	assertQueued(sixth, seventh)
	if err := app.CancelDownloadTask(second); err != nil {
		t.Fatal(err)
	}
	waitGET(sixth)
	assertQueued(seventh)
	if err := app.PauseDownloadTask(third); err != nil {
		t.Fatal(err)
	}
	waitGET(seventh)
	if pauseTestSnapshot(t, second).Status != "cancelled" || pauseTestSnapshot(t, third).Status != "paused" {
		t.Fatal("replacement transfers started before cancellation and pause settled")
	}
}
