package app

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Applied counts accepted requests. Running workers publish "paused" only
// after their transfers stop. Skipped tasks have already changed state.
type DownloadBatchResult struct {
	Applied      int                    `json:"applied"`
	Skipped      int                    `json:"skipped"`
	Failures     []DownloadBatchFailure `json:"failures"`
	Confirmation string                 `json:"confirmation"`
	Known        int                    `json:"known"`
	Unknown      int                    `json:"unknown"`
}

type DownloadBatchFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

// Resolve the click snapshot exactly once, even if some rows are stale or
// repeated. Selection and state checks run under taskManager.mu.
func (m *TaskManager) batchTasksLocked(ids []string, eligible func(string) bool, result *DownloadBatchResult) []*DownloadTask {
	seen := make(map[string]bool, len(ids))
	var tasks []*DownloadTask
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		task := m.tasks[id]
		if task == nil || !eligible(task.Status) {
			result.Skipped++
			continue
		}
		tasks = append(tasks, task)
	}
	return tasks
}

// Consent travels with the dialog, scoped to the affected attempts. Closing
// the dialog needs no cleanup and cannot leave the scheduler suspended.
type downloadPauseRisk struct {
	Attempt uint64
	Known   bool
}

func (a *App) PauseDownloadTasks(ids []string, confirmation string) (DownloadBatchResult, error) {
	var result DownloadBatchResult
	var accepted map[string]downloadPauseRisk
	if confirmation != "" {
		if err := json.Unmarshal([]byte(confirmation), &accepted); err != nil {
			return result, fmt.Errorf("暂停确认已失效，请重试")
		}
	}

	a.downloadExitMu.Lock()
	if a.downloadExitRequested {
		a.downloadExitMu.Unlock()
		return result, fmt.Errorf("程序正在保存任务并退出，无法暂停下载")
	}
	changed := taskManager.pauseBatch(ids, accepted, &result)
	a.downloadExitMu.Unlock()

	if len(changed) == 0 {
		return result, nil
	}
	for _, task := range changed {
		a.notifyDownloadTask("task_updated", task)
	}
	if err := a.persistDownloadTasksNow(); err != nil {
		return result, fmt.Errorf("已请求暂停，但保存下载任务记录失败: %w", err)
	}
	return result, nil
}

// The dispatch gate excludes new reservations. Recheck every risk and stop
// the entire batch under one lock, before a slot can admit a waiting member.
func (m *TaskManager) pauseBatch(ids []string, accepted map[string]downloadPauseRisk, result *DownloadBatchResult) []*DownloadTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	tasks := m.batchTasksLocked(ids, func(status string) bool {
		return status == "pending" || status == "selecting_ip" || status == "downloading"
	}, result)
	risks := make(map[string]downloadPauseRisk)
	needsConfirmation := false
	for _, task := range tasks {
		code := pauseConfirmationCode(task)
		if code == "" {
			continue
		}
		risk := downloadPauseRisk{Attempt: task.attempt, Known: code == downloadPauseConfirmationKnown}
		risks[task.ID] = risk
		if risk.Known {
			result.Known++
		} else {
			result.Unknown++
		}
		prior, ok := accepted[task.ID]
		if !ok || prior.Attempt != risk.Attempt || (risk.Known && !prior.Known) {
			needsConfirmation = true
		}
	}
	if needsConfirmation {
		// All fields are primitives. No task state has changed.
		token, _ := json.Marshal(risks)
		result.Confirmation = string(token)
		return nil
	}
	for _, task := range tasks {
		m.pauseLocked(task)
	}
	result.Applied = len(tasks)
	return tasks
}

type downloadRestartMode int

const (
	resumePaused downloadRestartMode = iota
	retryFailed
	retrySingle // Only an explicit per-row retry can revive a cancelled task.
)

func (mode downloadRestartMode) eligible(status string) bool {
	if mode == resumePaused {
		return status == "paused"
	}
	return status == "failed" || (mode == retrySingle && status == "cancelled")
}

func (a *App) ResumeDownloadTasks(ids []string) (DownloadBatchResult, error) {
	return a.restartDownloads(ids, resumePaused)
}

func (a *App) RetryFailedDownloadTasks(ids []string) (DownloadBatchResult, error) {
	return a.restartDownloads(ids, retryFailed)
}

func (a *App) restartDownloads(ids []string, mode downloadRestartMode) (DownloadBatchResult, error) {
	var result DownloadBatchResult
	updates := a.resolveModUpdateRestarts(ids, mode)
	a.downloadExitMu.Lock()
	if a.downloadExitRequested {
		a.downloadExitMu.Unlock()
		return result, fmt.Errorf("程序正在保存任务并退出，无法启动下载")
	}
	changed := a.prepareDownloadRestarts(ids, mode, &result, updates)
	a.downloadExitMu.Unlock()

	for _, task := range changed {
		a.notifyDownloadTask("task_updated", task)
	}
	if len(changed) > 0 {
		a.scheduleDownloads()
	}
	return result, nil
}

// The exit gate and persistence lock exclude other admissions, cancellation,
// worker finalization and history cleanup. Save one snapshot for the whole
// batch, then append the successful attempts to the existing FIFO together.
func (a *App) prepareDownloadRestarts(ids []string, mode downloadRestartMode, result *DownloadBatchResult, updates map[string]modUpdateRestart) []*DownloadTask {
	a.downloadPersistMu.Lock()
	defer a.downloadPersistMu.Unlock()
	a.mu.RLock()
	defer a.mu.RUnlock()

	taskManager.mu.RLock()
	tasks := taskManager.batchTasksLocked(ids, mode.eligible, result)
	restarts := make(map[string]*DownloadTask, len(tasks))
	for _, task := range tasks {
		next := *task
		restarts[task.ID] = &next
	}
	taskManager.mu.RUnlock()
	slices.SortFunc(tasks, compareDownloadCreation)
	ready := tasks[:0]
	for _, task := range tasks {
		next := restarts[task.ID]
		err := a.checkUpdateRestartLocked(next, mode, updates[task.ID], ready)
		if err == nil {
			err = prepareDownloadRestart(next, a.rootDir, mode != resumePaused)
		}
		if err != nil {
			delete(restarts, task.ID)
			result.Failures = append(result.Failures, DownloadBatchFailure{ID: task.ID, Error: err.Error()})
			continue
		}
		if next.coverJob == nil && isVPKDownloadTaskPath(next.Filename) && next.CoverStatus != "ready" {
			if next.PreviewUrl == "" {
				next.CoverStatus = ""
			} else if next.CoverStatus != "failed" || next.PreviewUrl != task.PreviewUrl {
				next.CoverStatus = "pending"
				next.CoverError = ""
			}
			next.CoverSequence++
		}
		ready = append(ready, task)
	}
	if len(ready) == 0 {
		return nil
	}
	if err := a.writeDownloadTaskStore(a.snapshotDownloadTasksWith(restarts)); err != nil {
		message := fmt.Sprintf("保存下载任务记录失败: %v", err)
		for _, task := range ready {
			result.Failures = append(result.Failures, DownloadBatchFailure{ID: task.ID, Error: message})
		}
		return nil
	}
	taskManager.mu.Lock()
	for _, task := range ready {
		taskManager.enqueueRestartLocked(task, restarts[task.ID])
	}
	taskManager.mu.Unlock()
	result.Applied = len(ready)
	return ready
}

// Match the list's creation order. IDs are decimal nanoseconds-sequence;
// compare each part by digit count first so 9 sorts before 10.
func compareDownloadCreation(a, b *DownloadTask) int {
	if a.CreatedAt != b.CreatedAt {
		return strings.Compare(a.CreatedAt, b.CreatedAt)
	}
	at, as, _ := strings.Cut(a.ID, "-")
	bt, bs, _ := strings.Cut(b.ID, "-")
	return cmp.Or(cmp.Compare(len(at), len(bt)), strings.Compare(at, bt),
		cmp.Compare(len(as), len(bs)), strings.Compare(as, bs))
}
