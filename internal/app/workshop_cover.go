package app

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/panjf2000/ants/v2"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"vpk-manager/internal/network"
)

// Cover progress never contributes to Status, Speed, the VPK byte counters or
// its queue reservation. Revision changes only when a new local image is visible.
type CoverProgress struct {
	CoverStatus         string `json:"cover_status"`
	CoverDownloadedSize int64  `json:"cover_downloaded_size"`
	CoverTotalSize      int64  `json:"cover_total_size"`
	CoverError          string `json:"cover_error"`
	CoverHasPrevious    bool   `json:"cover_has_previous"`
	CoverAvailable      bool   `json:"cover_available"`
	CoverRevision       uint64 `json:"cover_revision"`
	CoverSequence       uint64 `json:"cover_sequence"`
}

type coverJob struct {
	task   *DownloadTask
	ctx    context.Context
	cancel context.CancelFunc
	queued *list.Element
	proxy  network.WorkshopProxyConfig
	source string
}

// Called with taskManager.mu held. Cover-only notifications cannot re-enter
// the VPK completion, file refresh or tab-selection flows.
func (a *App) notifyCoverLocked(t *DownloadTask) {
	t.CoverSequence++
	if a.ctx != nil && a.ctx.Value("events") != nil {
		runtime.EventsEmit(a.ctx, "task_cover_updated", struct {
			ID string `json:"id"`
			CoverProgress
		}{t.ID, t.CoverProgress})
	}
}

func (a *App) startTaskCover(t *DownloadTask, proxy network.WorkshopProxyConfig) {
	taskManager.mu.Lock()
	defer taskManager.mu.Unlock()
	if taskManager.tasks[t.ID] != t || t.Status != "downloading" || t.CoverStatus != "pending" || t.coverJob != nil {
		return
	}
	a.queueCoverLocked(t, proxy)
}

// A task's cover may outlive its VPK worker, so its parent is the application,
// not the transfer context that finishDownloadRun always cancels.
func (a *App) queueCoverLocked(t *DownloadTask, proxy network.WorkshopProxyConfig) {
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	job := &coverJob{task: t, ctx: ctx, cancel: cancel, proxy: proxy, source: t.PreviewUrl}
	t.coverJob = job
	t.CoverStatus, t.CoverError = "pending", ""
	if t.coverFiles.Staged != "" {
		t.CoverStatus = "ready"
	} else {
		t.CoverDownloadedSize, t.CoverTotalSize = 0, 0
	}
	job.queued = taskManager.coverWaiting.PushBack(job)
	a.notifyCoverLocked(t)
	a.dispatchCoversLocked()
}

// No worker per waiting card. Downloads and validated-file publications share
// the bound. None of the VPK workers wait for this pool or perform image I/O.
func (a *App) dispatchCoversLocked() {
	const maxCoverWorkers = 3
	for taskManager.coverRunning < maxCoverWorkers && taskManager.coverWaiting.Len() > 0 {
		job := taskManager.coverWaiting.Remove(taskManager.coverWaiting.Front()).(*coverJob)
		job.queued = nil
		taskManager.coverRunning++
		if err := ants.Submit(func() { a.runCover(job) }); err != nil {
			taskManager.coverRunning--
			job.cancel()
			job.task.coverJob = nil
			job.task.CoverStatus, job.task.CoverError = "failed", "无法启动封面下载"
			a.notifyCoverLocked(job.task)
		}
	}
}

func (a *App) runCover(job *coverJob) {
	t := job.task
	defer func() {
		job.cancel()
		if err := a.persistDownloadTasksNow(); err != nil {
			log.Printf("保存封面任务失败: %v", err)
		}
		taskManager.mu.Lock()
		taskManager.coverRunning--
		a.dispatchCoversLocked()
		taskManager.mu.Unlock()
	}()
	taskManager.mu.Lock()
	if t.coverJob != job {
		taskManager.mu.Unlock()
		return
	}
	staged := t.coverFiles.Staged
	if staged == "" {
		t.CoverStatus = "downloading"
		a.notifyCoverLocked(t)
	}
	taskManager.mu.Unlock()

	var err error
	if staged == "" {
		var temp string
		temp, err = a.downloadCover(job)
		if err == nil {
			defer func() {
				if temp != "" {
					removeCoverTemp(temp)
				}
			}()
			taskManager.mu.Lock()
			if t.coverJob != job {
				taskManager.mu.Unlock()
				return
			}
			t.coverFiles.Staged = filepath.Base(temp)
			temp = ""
			t.CoverStatus = "ready"
			if t.coverFiles.Image.Ext == "" {
				t.CoverAvailable = true
				t.CoverRevision++
			}
			a.notifyCoverLocked(t)
			if t.Status != "completed" {
				t.coverJob = nil
				taskManager.mu.Unlock()
				return
			}
			taskManager.mu.Unlock()
		}
	}
	if err == nil {
		err = a.publishCover(job)
	}
	if err != nil {
		taskManager.mu.Lock()
		if t.coverJob == job {
			t.coverJob = nil
			if t.coverFiles.Staged != "" && (errors.Is(err, errCoverInvalid) || errors.Is(err, errCoverDimensions) || errors.Is(err, errCoverTooLarge)) {
				if dropErr := a.discardStagedCover(t); dropErr != nil {
					log.Printf("清理失效的暂存封面失败: %v", dropErr)
				}
				t.CoverAvailable = t.coverFiles.Image.Ext != ""
				t.CoverRevision++
			}
			if t.Status == "pausing" || t.Status == "paused" {
				t.CoverStatus, t.CoverError = "paused", ""
			} else {
				t.CoverStatus, t.CoverError = "failed", err.Error()
			}
			a.notifyCoverLocked(t)
		}
		taskManager.mu.Unlock()
	}
}

// Use the proxy reserved for this attempt. A persisted VPK preference must not
// override the current Workshop image setting on a cover-only retry.
func (a *App) newCoverClient(proxy network.WorkshopProxyConfig) (workshopTransferClient, error) {
	transport, err := network.NewWorkshopImageTransport(proxy, network.GlobalIPSelector, a.GetWorkshopPreferredIP())
	if err != nil {
		return workshopTransferClient{}, fmt.Errorf("%w，%w", errDownloadProxy, err)
	}
	return workshopTransferClient{Client: &http.Client{Transport: transport}, proxied: proxy.Enabled}, nil
}

func (a *App) downloadCover(job *coverJob) (path string, err error) {
	dir, err := a.coverStagingDir(job.task.ID, true)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			taskManager.mu.Lock()
			if job.task.coverJob == job || job.task.coverJob == nil {
				_ = os.Remove(dir)
			} // only an empty, unused staging directory
			taskManager.mu.Unlock()
		}
	}()
	client, err := a.newCoverClient(job.proxy)
	if err != nil {
		return "", err
	}
	if a.coverTransport != nil {
		client.Transport = a.coverTransport
	}
	defer client.CloseIdleConnections()
	return client.fetchCover(job.ctx, job.source, dir, func(downloaded, total int64) {
		taskManager.mu.Lock()
		defer taskManager.mu.Unlock()
		if job.task.coverJob == job {
			job.task.CoverDownloadedSize, job.task.CoverTotalSize = downloaded, total
			a.notifyCoverLocked(job.task)
		}
	})
}

func (a *App) stopCoverLocked(t *DownloadTask, status string) {
	if j := t.coverJob; j != nil {
		if j.queued != nil {
			taskManager.coverWaiting.Remove(j.queued)
			j.queued = nil
		}
		j.cancel()
		t.coverJob = nil // invalidate late callbacks, including from a prior retry
	} else if t.CoverStatus != "pending" && !(status == "cancelled" && t.CoverStatus != "") {
		return
	}
	if status == "cancelled" {
		if err := a.discardStagedCover(t); err != nil {
			log.Printf("清理封面暂存失败: %v", err)
		}
		t.CoverAvailable = t.coverFiles.Image.Ext != ""
		t.CoverRevision++
	}
	t.CoverStatus, t.CoverError = status, ""
	t.CoverDownloadedSize, t.CoverTotalSize = 0, 0
	a.notifyCoverLocked(t)
}

func (a *App) RetryDownloadCover(id string) error {
	a.downloadExitMu.Lock()
	defer a.downloadExitMu.Unlock()
	if a.downloadExitRequested {
		return errors.New("程序正在退出")
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	taskManager.mu.Lock()
	defer taskManager.mu.Unlock()
	t := taskManager.tasks[id]
	if t == nil || t.coverJob != nil || t.PreviewUrl == "" ||
		(t.Status != "completed" && t.Status != "downloading" && t.Status != "selecting_ip") ||
		(t.CoverStatus != "failed" && !(t.Status == "completed" && t.CoverStatus == "cancelled")) {
		return errors.New("当前任务无法重试封面")
	}
	if !sameDownloadTaskPath(t.rootDir, a.rootDir) {
		return errors.New("请先切换到任务原来的下载目录")
	}
	if t.Status == "completed" && !t.coverFiles.Installed.matches(t.rootDir, t.FilePath) {
		return errCoverTargetChanged
	}
	a.queueCoverLocked(t, a.workshopProxyLocked())
	return nil
}

func (a *App) CancelDownloadCover(id string) error {
	taskManager.mu.Lock()
	t := taskManager.tasks[id]
	if t == nil || t.Status != "completed" || t.coverJob == nil {
		taskManager.mu.Unlock()
		return errors.New("当前没有可取消的封面下载")
	}
	a.stopCoverLocked(t, "cancelled")
	taskManager.mu.Unlock()
	return a.persistDownloadTasksNow()
}

// Wails accepts a task ID only. Resolve the verified local file on the Go
// side; no client-selected paths, HTTP URLs or online cache lookups.
func (a *App) GetDownloadCover(id string) (string, error) {
	taskManager.mu.RLock()
	t := taskManager.tasks[id]
	if t == nil || !t.CoverAvailable {
		taskManager.mu.RUnlock()
		return "", nil
	}
	snapshot := *t
	taskManager.mu.RUnlock()
	path, err := a.visibleCoverPath(&snapshot)
	if err != nil || path == "" {
		return "", err
	}
	data, err := coverDataURL(path)
	taskManager.mu.RLock()
	defer taskManager.mu.RUnlock()
	if taskManager.tasks[id] != t || t.CoverRevision != snapshot.CoverRevision {
		return "", nil
	}
	return data, err
}
