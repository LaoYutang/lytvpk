package app

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type coverScenario struct {
	app                          *App
	details                      WorkshopFileDetails
	vpkGate, coverGate           chan struct{}
	vpkReads, coverReads         atomic.Int32
	failFirstVPK, failFirstCover bool
	data                         []byte
}

func newCoverScenario(t *testing.T) *coverScenario {
	t.Helper()
	isolatePersistentDownloadTasks(t)
	s := &coverScenario{app: newPersistentDownloadTestApp(t.TempDir(), t.TempDir()), vpkGate: make(chan struct{}), coverGate: make(chan struct{}), data: coverIOPNG(t, 160, 120)}
	sample := filepath.Join(t.TempDir(), "sample.vpk")
	writeTestVPK(t, sample, map[string][]byte{"sample.txt": pauseTestPayload()})
	payload, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt := s.vpkReads.Add(1)
		if s.failFirstVPK && attempt == 1 {
			select {
			case <-s.vpkGate:
			case <-r.Context().Done():
				return
			}
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", `"fixture-1"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload[:16384])
		w.(http.Flusher).Flush()
		select {
		case <-s.vpkGate:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write(payload[16384:])
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { s.shutdown(t) })
	s.details = WorkshopFileDetails{PublishedFileId: "987654321", Filename: "map.vpk", FileSize: strconv.Itoa(len(payload)), FileUrl: server.URL, PreviewUrl: coverIOSource}
	s.app.coverTransport = workshopRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != coverIOSource {
			t.Errorf("unexpected source %q", r.URL)
		}
		attempt := s.coverReads.Add(1)
		select {
		case <-s.coverGate:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		if s.failFirstCover && attempt == 1 {
			return coverIOResponse(strings.NewReader("broken image"), -1), nil
		}
		return coverIOResponse(bytes.NewReader(s.data), -1), nil
	})
	return s
}

func (s *coverScenario) shutdown(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.app.pauseDownloadsForExit(ctx); err != nil {
		t.Fatal(err)
	}
}

func (s *coverScenario) start() string { return s.app.StartDownloadTask(s.details, false) }
func waitCoverStatus(t *testing.T, id, status, vpk string) DownloadTask {
	t.Helper()
	got := waitPauseTestTask(t, id, func(d DownloadTask) bool {
		return (vpk == "" || d.Status == vpk) && (d.CoverStatus == status || d.CoverStatus == "failed")
	})
	if got.CoverStatus != status {
		t.Fatalf("cover: %s (%s), VPK: %s (%s)", got.CoverStatus, got.CoverError, got.Status, got.Error)
	}
	return got
}

func TestCoverStagedToPublishedSameCard(t *testing.T) {
	s := newCoverScenario(t)
	id := s.start()
	waitPauseTestTask(t, id, func(d DownloadTask) bool { return d.DownloadedSize > 0 && s.coverReads.Load() == 1 })
	if src, err := s.app.GetDownloadCover(id); err != nil || src != "" {
		t.Fatal("exposed unverified artwork", err)
	}
	close(s.coverGate)
	ready := waitCoverStatus(t, id, "ready", "downloading")
	path, err := s.app.stagedCoverPath(&ready)
	if err != nil || !strings.HasPrefix(path, s.app.configDir) {
		t.Fatalf("bad staging location %q %v", path, err)
	}
	before, err := s.app.GetDownloadCover(id)
	if err != nil || !strings.HasPrefix(before, "data:image/png;base64,") {
		t.Fatal("no staged image", err)
	}
	if ready.CoverTotalSize != 0 || ready.CoverDownloadedSize != int64(len(s.data)) {
		t.Fatal("unknown total changed")
	}
	target := filepath.Join(s.app.rootDir, "987654321.png")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("published before installation")
	}
	close(s.vpkGate)
	done := waitCoverStatus(t, id, "completed", "completed")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("staging not cleaned")
	}
	if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, s.data) {
		t.Fatal("invalid final image", err)
	}
	after, err := s.app.GetDownloadCover(id)
	if err != nil || before != after || done.CoverRevision <= ready.CoverRevision || s.coverReads.Load() != 1 {
		t.Fatal("card lost local image on publication", err)
	}
}

func TestCoverLateAndRetryOnly(t *testing.T) {
	s := newCoverScenario(t)
	s.failFirstCover = true
	close(s.vpkGate)
	id := s.start()
	installed := waitCoverStatus(t, id, "downloading", "completed")
	if installed.Progress != 100 || installed.FilePath == "" || installed.CoverAvailable {
		t.Fatal("VPK waited for cover")
	}
	s.app.ClearCompletedTasks()
	if len(s.app.GetDownloadTasks()) != 1 {
		t.Fatal("cleared active cover")
	}
	close(s.coverGate)
	failed := waitCoverStatus(t, id, "failed", "completed")
	if failed.CoverError == "" || failed.Error != "" {
		t.Fatal("cover failure leaked into VPK")
	}
	if err := s.app.RetryDownloadCover(id); err != nil {
		t.Fatal(err)
	}
	done := waitCoverStatus(t, id, "completed", "completed")
	if s.vpkReads.Load() != 1 || s.coverReads.Load() != 2 || done.FilePath != installed.FilePath {
		t.Fatal("downloaded VPK twice")
	}
}

func TestCoverPublishCollisionAndRetryAfterMove(t *testing.T) {
	s := newCoverScenario(t)
	close(s.vpkGate)
	id := s.start()
	done := waitCoverStatus(t, id, "downloading", "completed")
	next, err := s.app.RenameVPKFile(done.FilePath, "renamed.vpk")
	if err != nil {
		t.Fatal(err)
	}
	conflict := sidecarPath(next, ".png")
	if err := os.WriteFile(conflict, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	close(s.coverGate)
	failed := waitCoverStatus(t, id, "failed", "completed")
	if failed.FilePath != next || !failed.CoverAvailable || failed.CoverHasPrevious {
		t.Fatal("wrong publication path/status", failed)
	}
	if data, err := os.ReadFile(conflict); err != nil || string(data) != "unrelated" {
		t.Fatal("overwrote unrelated image")
	}
	before, err := s.app.GetDownloadCover(id)
	if err != nil || before == "" {
		t.Fatal("lost validated local stage", err)
	}
	if err := os.Remove(conflict); err != nil {
		t.Fatal(err)
	}
	if err := s.app.RetryDownloadCover(id); err != nil {
		t.Fatal(err)
	}
	waitCoverStatus(t, id, "completed", "completed")
	after, err := s.app.GetDownloadCover(id)
	if err != nil || after != before || s.coverReads.Load() != 1 || s.vpkReads.Load() != 1 {
		t.Fatal("republishing re-downloaded or lost bytes", err)
	}
	if data, err := os.ReadFile(conflict); err != nil || !bytes.Equal(data, s.data) {
		t.Fatal("wrong final image", err)
	}
}

func TestCoverVPKRetryReusesStagingAfterRestart(t *testing.T) {
	s := newCoverScenario(t)
	s.failFirstVPK = true
	close(s.coverGate)
	id := s.start()
	waitCoverStatus(t, id, "ready", "downloading")
	close(s.vpkGate)
	waitCoverStatus(t, id, "ready", "failed")
	s.shutdown(t)
	app := restartPersistentDownloadTestApp(t, s.app.rootDir, s.app.configDir)
	app.coverTransport = s.app.coverTransport
	s.app = app
	before, err := s.app.GetDownloadCover(id)
	if err != nil || before == "" {
		t.Fatal("stage not restored", err)
	}
	if err := s.app.RetryDownloadTask(id); err != nil {
		t.Fatal(err)
	}
	waitCoverStatus(t, id, "completed", "completed")
	if s.coverReads.Load() != 1 || s.vpkReads.Load() != 2 {
		t.Fatal("did not reuse prior artwork")
	}
}

func TestCoverPauseCancelAndClear(t *testing.T) {
	s := newCoverScenario(t)
	id := s.start()
	waitPauseTestTask(t, id, func(d DownloadTask) bool { return d.DownloadedSize > 0 && s.coverReads.Load() == 1 })
	if err := s.app.PauseDownloadTask(id); err != nil {
		t.Fatal(err)
	}
	waitCoverStatus(t, id, "paused", "paused")
	if err := s.app.ResumeDownloadTask(id); err != nil {
		t.Fatal(err)
	}
	waitPauseTestTask(t, id, func(d DownloadTask) bool { return s.coverReads.Load() == 2 })
	close(s.coverGate)
	ready := waitCoverStatus(t, id, "ready", "downloading")
	path, err := s.app.stagedCoverPath(&ready)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.app.CancelDownloadTask(id); err != nil {
		t.Fatal(err)
	}
	waitCoverStatus(t, id, "cancelled", "cancelled")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("cancel did not remove staging")
	}
	s.app.ClearCompletedTasks()
	if len(s.app.GetDownloadTasks()) != 0 {
		t.Fatal("cancelled task not cleared")
	}
}

func TestCoverCancelOnlyAndNoSource(t *testing.T) {
	s := newCoverScenario(t)
	close(s.vpkGate)
	id := s.start()
	waitPauseTestTask(t, id, func(d DownloadTask) bool { return d.Status == "completed" && s.coverReads.Load() == 1 })
	if err := s.app.CancelDownloadCover(id); err != nil {
		t.Fatal(err)
	}
	done := waitCoverStatus(t, id, "cancelled", "completed")
	if _, err := os.Stat(done.FilePath); err != nil {
		t.Fatal(err)
	}
	s.details.PublishedFileId = "112233445"
	s.details.PreviewUrl = ""
	other := waitCoverStatus(t, s.start(), "", "completed")
	if other.CoverError != "" || s.coverReads.Load() != 1 || s.vpkReads.Load() != 2 {
		t.Fatal("unexpected retry with no source")
	}
}

func TestCoverClearFailedVPKRemovesOnlyItsStage(t *testing.T) {
	s := newCoverScenario(t)
	s.failFirstVPK = true
	id := s.start()
	close(s.coverGate)
	ready := waitCoverStatus(t, id, "ready", "downloading")
	path, err := s.app.stagedCoverPath(&ready)
	if err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(filepath.Dir(path), "unrelated.png")
	if err := os.WriteFile(unrelated, s.data, 0600); err != nil {
		t.Fatal(err)
	}
	close(s.vpkGate)
	waitCoverStatus(t, id, "ready", "failed")
	s.app.ClearCompletedTasks()
	if _, err := os.Stat(path); !os.IsNotExist(err) || len(s.app.GetDownloadTasks()) != 0 {
		t.Fatal("stage or failed task was retained")
	}
	if data, err := os.ReadFile(unrelated); err != nil || !bytes.Equal(data, s.data) {
		t.Fatal("another file was removed")
	}
}

func TestCoverDuplicateAdmissionAndOriginalDirectory(t *testing.T) {
	s := newCoverScenario(t)
	id := s.start()
	waitCoverStatus(t, id, "downloading", "downloading")
	if s.start() != id {
		t.Fatal("created a second active card")
	}
	close(s.vpkGate)
	installed := waitCoverStatus(t, id, "downloading", "completed")
	if s.start() != id {
		t.Fatal("duplicated an installed VPK while its cover was active")
	}
	other := t.TempDir()
	s.app.mu.Lock()
	s.app.rootDir = other
	s.app.mu.Unlock()
	close(s.coverGate)
	waitCoverStatus(t, id, "completed", "completed")
	if got, err := os.ReadFile(sidecarPath(installed.FilePath, ".png")); err != nil || !bytes.Equal(got, s.data) {
		t.Fatal("failed to follow original target", err)
	}
	if entries, err := os.ReadDir(other); err != nil || len(entries) != 0 || s.vpkReads.Load() != 1 || s.coverReads.Load() != 1 {
		t.Fatal("wrote to current directory or duplicated transfer")
	}
}

func TestCoverRetryAfterStageWasLost(t *testing.T) {
	s := newCoverScenario(t)
	id := s.start()
	close(s.coverGate)
	ready := waitCoverStatus(t, id, "ready", "downloading")
	path, err := s.app.stagedCoverPath(&ready)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	close(s.vpkGate)
	failed := waitCoverStatus(t, id, "failed", "completed")
	if failed.CoverAvailable || failed.coverFiles.Staged != "" {
		t.Fatal("kept missing preview")
	}
	if err := s.app.RetryDownloadCover(id); err != nil {
		t.Fatal(err)
	}
	waitCoverStatus(t, id, "completed", "completed")
	if s.coverReads.Load() != 2 || s.vpkReads.Load() != 1 {
		t.Fatal("wrong requests after a stale stage")
	}
}

func TestCoverRestartRefusesReusedInstalledName(t *testing.T) {
	s := newCoverScenario(t)
	close(s.vpkGate)
	id := s.start()
	installed := waitCoverStatus(t, id, "downloading", "completed")
	if installed.coverFiles.Installed.FileID == "" {
		t.Skip("this filesystem does not provide persistent file ids")
	}
	path := installed.FilePath
	s.shutdown(t)
	old, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path, path+".saved"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, bytes.Repeat([]byte("x"), int(old.Size())), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	app := restartPersistentDownloadTestApp(t, s.app.rootDir, s.app.configDir)
	app.coverTransport = s.app.coverTransport
	s.app = app
	close(s.coverGate)
	if err := app.RetryDownloadCover(id); err != errCoverTargetChanged {
		t.Fatalf("reused pathname accepted on restart: %v", err)
	}
	if _, err := os.Stat(sidecarPath(path, ".png")); !os.IsNotExist(err) {
		t.Fatal("saved a cover beside another VPK")
	}
}

func TestCoverMoveConflictingSidecarAndPreviewRevision(t *testing.T) {
	s := newCoverScenario(t)
	close(s.vpkGate)
	close(s.coverGate)
	id := s.start()
	done := waitCoverStatus(t, id, "completed", "completed")
	conflict := filepath.Join(s.app.rootDir, "occupied.png")
	if err := os.WriteFile(conflict, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.app.RenameVPKFile(done.FilePath, "occupied.vpk"); err == nil {
		t.Fatal("ignored conflicting sidecar")
	}
	if data, err := os.ReadFile(conflict); err != nil || string(data) != "keep" {
		t.Fatal("overwrote unrelated sidecar")
	}
	previous, err := s.app.GetDownloadCover(id)
	if err != nil || previous == "" {
		t.Fatal("lost current cover", err)
	}
	if _, err = s.app.RenameVPKFile(done.FilePath, "safe.vpk"); err != nil {
		t.Fatal(err)
	}
	moved := waitCoverStatus(t, id, "completed", "completed")
	if moved.CoverRevision <= done.CoverRevision || moved.CoverSequence <= done.CoverSequence {
		t.Fatal("did not invalidate in-flight reads of the old path")
	}
	if next, err := s.app.GetDownloadCover(id); err != nil || next != previous {
		t.Fatal("lost preview on move", err)
	}
}
