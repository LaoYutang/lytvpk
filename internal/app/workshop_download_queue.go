package app

import (
	"context"
	"log"

	"github.com/panjf2000/ants/v2"

	"vpk-manager/internal/network"
)

// The FIFO is session-only. Only an explicit admission, resume or retry adds
// an entry. A persisted pending task is restored paused, never dispatched.
// Queue membership, reservations and task state all change under the same mu.
func (m *TaskManager) enqueueLocked(task *DownloadTask) {
	task.attempt++
	task.Status = "pending"
	task.queued = m.waiting.PushBack(task)
}

func (m *TaskManager) pauseQueuedLocked(task *DownloadTask) {
	m.waiting.Remove(task.queued)
	task.queued = nil
	task.Status = "paused"
}

func (m *TaskManager) pauseLocked(task *DownloadTask) {
	task.Speed = ""
	if task.coverJob != nil {
		task.coverJob.cancel()
	} else if task.CoverStatus == "pending" {
		task.CoverStatus = "paused"
		task.CoverSequence++
	}
	if task.queued != nil {
		m.pauseQueuedLocked(task)
		return
	}
	task.Status = "pausing"
	if task.cancelFunc != nil {
		task.cancelFunc()
	}
}

// Called under downloadExitMu. Read the limit through reservation so a
// concurrent decrease cannot leave a dispatcher using a stale limit.
func (a *App) reserveDownload() (*DownloadTask, context.Context, network.WorkshopProxyConfig) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	taskManager.mu.Lock()
	defer taskManager.mu.Unlock()
	next := taskManager.waiting.Front()
	if next == nil || taskManager.running >= normalizedMaxConcurrentDownloads(a.maxConcurrentDownloads) {
		return nil, nil, network.WorkshopProxyConfig{}
	}
	task := taskManager.waiting.Remove(next).(*DownloadTask)
	task.queued = nil
	ctx, cancel := context.WithCancel(context.Background())
	task.cancelFunc = cancel
	taskManager.running++
	// One immutable route per attempt, including all ranges, retries and sidecars.
	// A waiting, resumed or retried task gets the current settings at reservation.
	return task, ctx, a.workshopProxyLocked()
}

func (a *App) scheduleDownloads() {
	// Keep the existing download worker pool. Waiting tasks occupy no worker.
	a.dispatchDownloads(ants.Submit)
}

func (a *App) dispatchDownloads(submit func(func()) error) {
	// Serialize submissions with each other, durable admission and shutdown.
	// Workers run independently and release their slot only after cleanup.
	a.downloadExitMu.Lock()
	defer a.downloadExitMu.Unlock()
	for !a.downloadExitRequested {
		task, ctx, proxy := a.reserveDownload()
		if task == nil {
			return
		}
		if err := submit(func() { a.processDownloadTask(ctx, task, task.FileUrl, proxy) }); err != nil {
			log.Printf("启动下载任务失败: %v", err)
			taskManager.mu.Lock()
			if task.Status == "pending" {
				task.Status = "failing"
				task.Error = "无法启动下载任务"
			}
			taskManager.mu.Unlock()
			// Continue this loop instead of re-entering the admission gate.
			a.finishDownloadRun(task, false)
		}
	}
}
