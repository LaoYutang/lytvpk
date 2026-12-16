package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type ModUpdateSubmission struct {
	Path   string `json:"path"`
	TaskID string `json:"task_id"`
	Error  string `json:"error"`
}

var errUpdateDownloadConflict = errors.New("该 MOD 已有下载任务，请在下载任务中查看")

func isActiveWorkshopDownload(status string) bool {
	switch status {
	case "pending", "selecting_ip", "downloading", "pausing", "paused", "cancelling", "failing", "finalizing":
		return true
	}
	return false
}

// Ordinary downloads may replace any copy of their ID. Only two exact,
// explicitly targeted updates can safely share an ID within the same root.
func conflictsWithUpdate(target ModUpdateTarget, root string, other *DownloadTask) bool {
	if !sameDownloadTaskPath(root, other.rootDir) {
		return false
	}
	if other.UpdateTarget != nil {
		return sameDownloadTaskPath(target.Path, other.UpdateTarget.Path)
	}
	id, path := ordinaryModUpdateKeys(root, other.WorkshopID, other.Filename)
	return id == target.WorkshopID || modUpdatePathKey(target.Path) == path
}

func activeModUpdateConflict(target ModUpdateTarget, root string) (string, bool) {
	taskManager.mu.RLock()
	defer taskManager.mu.RUnlock()
	for _, other := range taskManager.tasks {
		if isActiveWorkshopDownload(other.Status) && conflictsWithUpdate(target, root, other) {
			return other.ID, other.UpdateTarget != nil && sameModUpdateTarget(*other.UpdateTarget, target)
		}
	}
	return "", false
}

func failedModUpdate(target ModUpdateTarget, root string) DownloadTask {
	taskManager.mu.RLock()
	defer taskManager.mu.RUnlock()
	var last DownloadTask
	for _, task := range taskManager.tasks {
		if task.Status == "failed" && task.UpdateTarget != nil && sameDownloadTaskPath(task.rootDir, root) &&
			sameModUpdateTarget(*task.UpdateTarget, target) && (last.ID == "" || task.FinishedAt > last.FinishedAt) {
			last = *task
		}
	}
	return last
}

// The parser may omit the workshop timestamp. Keep its extra field internal
// and fall back to the matching lightweight detail, never to child items.
type updateParseRow struct {
	WorkshopFileDetails
	TimeUpdated any `json:"time_updated"`
}

type modUpdateSource struct {
	detail  WorkshopFileDetails
	version time.Time
	err     error
}

func (a *App) resolveModUpdateSources(ids []string) map[string]modUpdateSource {
	sources := make(map[string]modUpdateSource)
	if len(ids) == 0 {
		return sources
	}
	operation := a.captureAPIOperation()
	ctx, cancel := context.WithTimeout(operation.ctx, workshopParseOperationTimeout)
	defer cancel()
	operation.ctx = ctx
	slices.Sort(ids)
	for batch := range slices.Chunk(slices.Compact(ids), workshopParseBatchSize) {
		rows, err := fetchWorkshopParseRows[updateParseRow](a, operation, workshopPayload(batch))
		if err != nil {
			for _, id := range batch {
				sources[id] = modUpdateSource{err: err}
			}
			continue
		}
		byID := make(map[string]updateParseRow)
		for _, row := range rows {
			id := normalizeModUpdateID(row.PublishedFileId)
			if _, duplicate := byID[id]; duplicate {
				row.Result = 0
			}
			byID[id] = row
		}
		for _, id := range batch {
			sources[id] = a.modUpdateSourceForRow(operation, id, byID[id])
		}
	}
	return sources
}

func (a *App) modUpdateSourceForRow(operation apiOperation, id string, row updateParseRow) modUpdateSource {
	detail := row.WorkshopFileDetails
	detail.FileUrl = strings.TrimSpace(detail.FileUrl)
	u, err := url.Parse(detail.FileUrl)
	if !isDownloadableWorkshopDetail(detail) || detail.FileType != 0 || !isVPKDownloadTaskPath(cleanFilename(detail.Filename)) ||
		err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return modUpdateSource{err: errors.New("工坊未返回可下载的 VPK 文件")}
	}
	detail.PublishedFileId = id
	updated, valid := updateCheckTimeUpdated(row.TimeUpdated)
	if !valid {
		source, err := a.fetchWorkshopDetailSourceWithOperation(operation, id, true, false)
		if err != nil {
			return modUpdateSource{err: err}
		}
		var result int
		updated, valid = updateCheckTimeUpdated(source.TimeUpdated)
		if !valid || normalizeModUpdateID(source.PublishedFileId) != id || source.FileType != 0 ||
			json.Unmarshal(source.Result, &result) != nil || result != 1 {
			return modUpdateSource{err: errors.New("无法确认工坊文件版本，请重新检测")}
		}
	}
	return modUpdateSource{detail: detail, version: updated}
}

func (source modUpdateSource) checkVersion(target ModUpdateTarget) error {
	if source.err != nil {
		return source.err
	}
	if source.version.IsZero() || source.detail.PublishedFileId != target.WorkshopID {
		return errors.New("无法确认工坊文件版本，请重新检测")
	}
	if source.version.UTC().Format(time.RFC3339) != target.Version {
		err := editWorkshopMeta(target.Path, func(meta *WorkshopMeta) bool {
			known, _ := time.Parse(time.RFC3339, meta.TimeUpdated)
			if !source.version.After(known) || !sameModUpdateTarget(pendingModUpdate(target.Path, meta), target) {
				return false
			}
			meta.TimeUpdated = source.version.UTC().Format(time.RFC3339)
			return true
		})
		if err != nil {
			return fmt.Errorf("更新版本已变化，工坊信息保存失败：%w", err)
		}
		return errors.New("更新版本已变化，请刷新更新列表后重试")
	}
	return nil
}

// Resolve only unique IDs outside all queue locks. Admission below repeats
// validation after I/O and serializes with desktop, MCP, retry and exit.
func (a *App) EnqueueModUpdates(targets []ModUpdateTarget) []ModUpdateSubmission {
	results := make([]ModUpdateSubmission, len(targets))
	root := a.GetRootDirectory()
	var ids []string
	failed := make([]DownloadTask, len(targets))
	for i, target := range targets {
		results[i].Path = target.Path
		if id, same := activeModUpdateConflict(target, root); id != "" {
			if same {
				results[i].TaskID = id
			} else {
				results[i].Error = errUpdateDownloadConflict.Error()
			}
			continue
		}
		failed[i] = failedModUpdate(target, root)
		if failed[i].pendingMeta != nil {
			continue
		}
		if err := a.validateModUpdateTarget(target); err != nil {
			results[i].Error = err.Error()
			continue
		}
		ids = append(ids, target.WorkshopID)
	}
	sources := a.resolveModUpdateSources(ids)
	created := false
	for i, target := range targets {
		if results[i].Error != "" || results[i].TaskID != "" {
			continue
		}
		task, id, err := a.admitModUpdate(root, target, failed[i], sources[target.WorkshopID])
		if err != nil {
			results[i].Error = err.Error()
			continue
		}
		results[i].TaskID = id
		if task != nil {
			a.notifyDownloadTask("task_updated", task)
			created = true
		}
	}
	if created {
		a.scheduleDownloads()
	}
	return results
}

func (a *App) admitModUpdate(root string, target ModUpdateTarget, previous DownloadTask, source modUpdateSource) (*DownloadTask, string, error) {
	a.downloadExitMu.Lock()
	defer a.downloadExitMu.Unlock()
	if a.downloadExitRequested {
		return nil, "", errors.New("程序正在退出，无法开始新下载")
	}
	if id, same := activeModUpdateConflict(target, root); id != "" {
		if same {
			return nil, id, nil
		}
		return nil, "", errUpdateDownloadConflict
	}
	if previous.ID != "" {
		var result DownloadBatchResult
		resolved := map[string]modUpdateRestart{previous.ID: {attempt: previous.UpdateAttempt, source: source}}
		changed := a.prepareDownloadRestarts([]string{previous.ID}, retryFailed, &result, resolved)
		if len(result.Failures) > 0 {
			return nil, "", errors.New(result.Failures[0].Error)
		}
		if len(changed) == 0 {
			return nil, "", errModUpdateStale
		}
		return changed[0], previous.ID, nil
	}
	// Another submission may already have failed while we were resolving the
	// URL. A stale double-click is not consent to retry that new failure.
	if current := failedModUpdate(target, root); current.ID != "" {
		return nil, current.ID, nil
	}
	a.downloadPersistMu.Lock()
	defer a.downloadPersistMu.Unlock()
	a.mu.RLock()
	defer a.mu.RUnlock()
	if !sameDownloadTaskPath(root, a.rootDir) {
		return nil, "", errModUpdateStale
	}
	if err := a.validateModUpdateLocked(target, false); err != nil {
		return nil, "", err
	}
	if err := source.checkVersion(target); err != nil {
		return nil, "", err
	}
	task := newDownloadTask(source.detail, root, a.workshopPreferredIP)
	task.UpdateTarget, task.UpdateAttempt = &target, 1
	task.Filename = filepath.Base(target.Path)
	if task.Title == "" {
		task.Title = task.Filename
	}
	if a.downloadTaskStorePath() == "" {
		return nil, "", errors.New("无法保存下载任务记录")
	}
	if err := a.saveNewDownloadLocked(context.Background(), task); err != nil {
		return nil, "", fmt.Errorf("无法保存下载任务记录：%w", err)
	}
	return task, task.ID, nil
}

type modUpdateRestart struct {
	attempt int
	source  modUpdateSource
}

// A failed transfer may have an expired URL. Acquire fresh URLs before
// reserving the queue lock, but do not discard validators on a normal resume.
func (a *App) resolveModUpdateRestarts(ids []string, mode downloadRestartMode) map[string]modUpdateRestart {
	if mode == resumePaused {
		return nil
	}
	taskManager.mu.RLock()
	var tasks []DownloadTask
	for _, id := range ids {
		task := taskManager.tasks[id]
		if task != nil && task.UpdateTarget != nil && mode.eligible(task.Status) {
			tasks = append(tasks, *task)
		}
	}
	taskManager.mu.RUnlock()
	var workshopIDs []string
	for _, task := range tasks {
		if task.pendingMeta == nil && validUpdateTask(&task) && a.validateModUpdateRetry(*task.UpdateTarget) == nil {
			workshopIDs = append(workshopIDs, task.WorkshopID)
		}
	}
	sources := a.resolveModUpdateSources(workshopIDs)
	updates := make(map[string]modUpdateRestart, len(tasks))
	for _, task := range tasks {
		updates[task.ID] = modUpdateRestart{attempt: task.UpdateAttempt, source: sources[task.WorkshopID]}
	}
	return updates
}

// Caller holds the exit gate, download persistence lock and a.mu for reading.
// Include previously accepted rows of this batch, not yet visible in the FIFO.
func (a *App) checkUpdateRestartLocked(next *DownloadTask, mode downloadRestartMode, resolved modUpdateRestart, ready []*DownloadTask) error {
	taskManager.mu.RLock()
	overlap := func(other *DownloadTask) bool {
		if next.UpdateTarget != nil {
			return conflictsWithUpdate(*next.UpdateTarget, next.rootDir, other)
		}
		return other.UpdateTarget != nil && conflictsWithUpdate(*other.UpdateTarget, other.rootDir, next)
	}
	for _, other := range taskManager.tasks {
		if next.ID != other.ID && isActiveWorkshopDownload(other.Status) && overlap(other) {
			taskManager.mu.RUnlock()
			return errUpdateDownloadConflict
		}
	}
	taskManager.mu.RUnlock()
	if slices.ContainsFunc(ready, overlap) {
		return errUpdateDownloadConflict
	}
	if next.UpdateTarget == nil {
		return nil
	}
	if !validUpdateTask(next) {
		return errors.New("更新任务目标无效，请重新检测")
	}
	if mode == resumePaused {
		return nil
	}
	if next.UpdateAttempt != resolved.attempt {
		return errModUpdateStale
	}
	if !sameDownloadTaskPath(a.rootDir, next.rootDir) {
		return errors.New("请先切换到任务原来的下载目录再重试")
	}
	if err := a.validateModUpdateLocked(*next.UpdateTarget, true); err != nil {
		return err
	}
	if next.pendingMeta == nil {
		if err := resolved.source.checkVersion(*next.UpdateTarget); err != nil {
			return err
		}
		detail := resolved.source.detail
		next.FileUrl, next.PreviewUrl, next.TotalSize = detail.FileUrl, detail.PreviewUrl, parseFileSize(detail.FileSize)
		if detail.Title != "" {
			next.Title = detail.Title
		}
		next.Description = detail.Description
	}
	// Persist the previous result before reusing this task's history slot.
	if err := a.recordModUpdateResult(*next); err != nil {
		return fmt.Errorf("保存上次更新记录失败：%w", err)
	}
	next.UpdateAttempt++
	next.FinishedAt = ""
	return nil
}
