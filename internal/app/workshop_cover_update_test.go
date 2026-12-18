package app

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// Gate each response independently so the test controls which file arrives
// first without sleeps. Only the parser and remote image transport are faked.
type coverUpdateFixture struct {
	app                    *App
	target                 ModUpdateTarget
	id                     string
	old, next              []byte
	releaseVPK, releaseArt chan struct{}
	vpkGETs, coverGETs     atomic.Int32
}

const coverUpdatePayload = "updated VPK content"

func startCoverUpdate(t *testing.T, brokenFirstImage bool) *coverUpdateFixture {
	t.Helper()
	const preview = "https://images.steamusercontent.com/ugc/123/abc/"
	f := &coverUpdateFixture{
		old: coverIOPNG(t, 12, 8), next: coverIOPNG(t, 24, 16),
		releaseVPK: make(chan struct{}), releaseArt: make(chan struct{}),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			f.vpkGETs.Add(1)
		}
		select {
		case <-f.releaseVPK:
			_, _ = w.Write([]byte(coverUpdatePayload))
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	// The update fixture registers pauseDownloadsForExit before this server
	// closes, and before the process-wide task manager is restored.
	f.app = newUpdateQueueFixture(t, func(req *http.Request) (*http.Response, error) {
		return workshopJSONResponse(req, fmt.Sprintf(`[{"publishedfileid":%q,"result":1,"filename":"mod.vpk","file_url":%q,"file_size":"%d","time_updated":1700000000,"preview_url":%q}]`,
			updateQueueFixtureID, server.URL, len(coverUpdatePayload), preview)), nil
	})
	f.app.coverTransport = workshopRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.String() != preview {
			return nil, fmt.Errorf("unexpected cover request: %s %s", req.Method, req.URL)
		}
		body := f.next
		if f.coverGETs.Add(1) == 1 && brokenFirstImage {
			body = body[:len(body)-8] // no IEND, despite a matching Content-Length
		}
		select {
		case <-f.releaseArt:
			return coverIOResponse(bytes.NewReader(body), int64(len(body))), nil
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	})
	f.target = addUpdateQueueCopy(t, f.app, filepath.Join("disabled", "local.vpk"))
	if err := os.WriteFile(sidecarPath(f.target.Path, ".png"), f.old, 0600); err != nil {
		t.Fatal(err)
	}
	result := f.app.EnqueueModUpdates([]ModUpdateTarget{f.target})
	if len(result) != 1 || result[0].TaskID == "" {
		t.Fatalf("enqueue update: %+v", result)
	}
	f.id = result[0].TaskID
	waitPauseTestTask(t, f.id, func(task DownloadTask) bool {
		return task.Status == "downloading" && task.CoverStatus == "downloading" &&
			f.vpkGETs.Load() == 1 && f.coverGETs.Load() == 1
	})
	return f
}

func (f *coverUpdateFixture) install(t *testing.T) {
	t.Helper()
	close(f.releaseVPK)
	task := waitUpdateResult(t, f.app, f.id, "completed")
	if task.UpdateTarget == nil || *task.UpdateTarget != f.target || task.FilePath != f.target.Path {
		t.Fatalf("unexpected update target: %+v", task)
	}
	if data, err := os.ReadFile(f.target.Path); err != nil || string(data) != coverUpdatePayload {
		t.Fatalf("updated file: %q, %v", data, err)
	}
	meta, err := LoadWorkshopMeta(f.target.Path)
	if err != nil || meta == nil || meta.InstalledTimeUpdated != f.target.Version || meta.PreviewURL != task.PreviewUrl {
		t.Fatalf("updated metadata: %+v, %v", meta, err)
	}
}

func (f *coverUpdateFixture) checkArt(t *testing.T, vpkPath string, expected []byte) {
	t.Helper()
	path := sidecarPath(vpkPath, ".png")
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, expected) {
		t.Fatalf("wrong image on disk at %q, err=%v", path, err)
	}
	want, err := coverDataURL(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.app.GetDownloadCover(f.id); err != nil || got == "" || got != want {
		t.Fatalf("card did not display the saved image at %q, err=%v", path, err)
	}
}

func (f *coverUpdateFixture) waitArt(t *testing.T, status string) DownloadTask {
	t.Helper()
	task := waitPauseTestTask(t, f.id, func(task DownloadTask) bool {
		return task.CoverStatus == status || task.CoverStatus == "failed" || task.CoverStatus == "completed"
	})
	if task.CoverStatus != status || task.Error != "" || task.UpdateAttempt != 1 {
		t.Fatalf("unexpected cover state: %+v", task)
	}
	return task
}

func TestUpdateCoverReadyBeforeVPKKeepsOldImage(t *testing.T) {
	f := startCoverUpdate(t, false)
	close(f.releaseArt)
	staged := f.waitArt(t, "ready")
	if staged.Status != "downloading" || !staged.CoverHasPrevious || !staged.CoverAvailable {
		t.Fatalf("staged cover lost the old image: %+v", staged)
	}
	f.checkArt(t, f.target.Path, f.old)
	f.install(t)
	done := f.waitArt(t, "completed")
	if done.CoverHasPrevious || done.CoverRevision <= staged.CoverRevision || f.coverGETs.Load() != 1 {
		t.Fatalf("staged cover was not published exactly once: %+v", done)
	}
	f.checkArt(t, f.target.Path, f.next)
}

func TestUpdateCoverFailureRetryDoesNotReinstall(t *testing.T) {
	f := startCoverUpdate(t, true)
	f.install(t)
	f.checkArt(t, f.target.Path, f.old)
	close(f.releaseArt)
	failed := f.waitArt(t, "failed")
	if failed.Status != "completed" || failed.CoverError == "" || !failed.CoverHasPrevious {
		t.Fatalf("cover error affected the installed update: %+v", failed)
	}
	f.checkArt(t, f.target.Path, f.old)
	vpk := stampCoverFile(f.target.Path)
	meta := stampCoverFile(GetMetaFilePath(f.target.Path))
	if err := f.app.RetryDownloadCover(f.id); err != nil {
		t.Fatal(err)
	}
	done := f.waitArt(t, "completed")
	if done.Status != "completed" || done.CoverError != "" || done.CoverHasPrevious ||
		f.vpkGETs.Load() != 1 || f.coverGETs.Load() != 2 || len(f.app.GetDownloadTasks()) != 1 ||
		!vpk.equals(stampCoverFile(f.target.Path)) || !meta.equals(stampCoverFile(GetMetaFilePath(f.target.Path))) {
		t.Fatalf("retry changed more than the cover: %+v, VPK GETs=%d cover GETs=%d", done, f.vpkGETs.Load(), f.coverGETs.Load())
	}
	f.checkArt(t, f.target.Path, f.next)
}

func TestLateUpdateCoverFollowsRenameAndLeavesReusedNameAlone(t *testing.T) {
	f := startCoverUpdate(t, false)
	f.install(t)
	moved, err := f.app.RenameVPKFile(f.target.Path, "moved.vpk")
	if err != nil {
		t.Fatal(err)
	}
	f.checkArt(t, moved, f.old)
	other := coverIOPNG(t, 32, 32)
	if err := os.WriteFile(f.target.Path, []byte("another mod"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sidecarPath(f.target.Path, ".png"), other, 0600); err != nil {
		t.Fatal(err)
	}
	close(f.releaseArt)
	if task := f.waitArt(t, "completed"); task.FilePath != moved {
		t.Fatalf("lost moved target: %q", task.FilePath)
	}
	f.checkArt(t, moved, f.next)
	if data, err := os.ReadFile(sidecarPath(f.target.Path, ".png")); err != nil || !bytes.Equal(data, other) {
		t.Fatalf("late cover changed the other mod: %v", err)
	}
}

func TestLateUpdateCoverRejectsDifferentFileWithSameSizeAndTime(t *testing.T) {
	f := startCoverUpdate(t, false)
	f.install(t)
	path := f.target.Path
	original, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an out-of-app move. Keep the original file alive so the OS
	// cannot recycle its file ID for the new occupant of the same path.
	if err := os.Rename(path, filepath.Join(filepath.Dir(path), "other.vpk")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), len(coverUpdatePayload)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, original.ModTime(), original.ModTime()); err != nil {
		t.Fatal(err)
	}
	close(f.releaseArt)
	f.waitArt(t, "failed")
	if err := f.app.RetryDownloadCover(f.id); err == nil {
		t.Fatal("retry accepted a different VPK at the original path")
	}
	if data, err := os.ReadFile(sidecarPath(path, ".png")); err != nil || !bytes.Equal(data, f.old) {
		t.Fatalf("cover was replaced after the target changed: %v", err)
	}
}
