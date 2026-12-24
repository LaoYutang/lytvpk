package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Remember a completed rename separately from the transfer checkpoint. If only
// the sidecar failed, retry must never download or rename the VPK a second time.
type pendingUpdateMeta struct {
	Size        int64  `json:"size"`
	Modified    int64  `json:"modified"`
	InstalledAt string `json:"installed_at"`
}

// Persisted tasks cannot use their stored path as an arbitrary installation
// location. Only root files and the two recursively scanned trees are valid.
func validUpdateTask(task *DownloadTask) bool {
	t := task.UpdateTarget
	if t == nil || task.policy != "" || task.UpdateAttempt < 1 || task.WorkshopID == "" ||
		t.WorkshopID != task.WorkshopID || normalizeModUpdateID(t.WorkshopID) != t.WorkshopID ||
		!modUpdatePathInRoot(task.rootDir, t.Path) {
		return false
	}
	version, err := time.Parse(time.RFC3339, t.Version)
	if err != nil || version.Unix() <= 0 {
		return false
	}
	if task.pendingMeta != nil {
		if _, err := time.Parse(time.RFC3339, task.pendingMeta.InstalledAt); err != nil || task.pendingMeta.Size <= 0 {
			return false
		}
	}
	if t.DownloadedAt == "" && t.TrackingStartedAt != "" {
		start, err := time.Parse(time.RFC3339, t.TrackingStartedAt)
		return err == nil && start.Unix() > 0 && version.After(start)
	}
	_, err = time.Parse(time.RFC3339, t.DownloadedAt)
	return err == nil
}

// The download may outlive a change of active directory. Verify the original
// copy and commit under the locks used by file moves and metadata edits.
func (a *App) installModUpdate(task *DownloadTask, tempPath string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	workshopMetaMu.Lock()
	defer workshopMetaMu.Unlock()

	if !validUpdateTask(task) {
		return errModUpdateStale
	}
	target := task.UpdateTarget
	path := target.Path
	root, err := filepath.EvalSymlinks(task.rootDir)
	if err != nil {
		return errModUpdateStale
	}
	rel, _ := filepath.Rel(task.rootDir, path)
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !sameDownloadTaskPath(resolved, filepath.Join(root, rel)) {
		return errModUpdateStale
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errModUpdateStale
	}
	metaInfo, err := os.Lstat(GetMetaFilePath(path))
	if err != nil || !metaInfo.Mode().IsRegular() {
		return errModUpdateStale
	}
	meta, err := readWorkshopMetaFile(path)
	if err != nil || meta == nil || normalizeModUpdateID(meta.WorkshopID) != task.WorkshopID || meta.DownloadedAt != target.DownloadedAt || meta.TrackingStartedAt != target.TrackingStartedAt {
		return errModUpdateStale
	}
	version, _ := time.Parse(time.RFC3339, target.Version)
	if installed, valid := modUpdateBaseline(meta); !valid || !version.After(installed) {
		return errModUpdateStale
	}
	pending := task.pendingMeta
	if pending != nil {
		if pending.Size != info.Size() || pending.Modified != info.ModTime().UnixNano() {
			return errModUpdateStale
		}
	} else {
		incoming, err := os.Lstat(tempPath)
		if err != nil || !incoming.Mode().IsRegular() || incoming.Size() == 0 {
			return errors.New("VPK 替换失败，下载文件不可用")
		}
		if err := a.installDownloadedWorkshopFileLocked(task, task.rootDir, tempPath, path); err != nil {
			return fmt.Errorf("VPK 替换失败：%w", err)
		}
		pending = &pendingUpdateMeta{Size: incoming.Size(), Modified: incoming.ModTime().UnixNano(), InstalledAt: time.Now().UTC().Format(time.RFC3339Nano)}
		taskManager.mu.Lock()
		task.transfer = nil
		task.pendingMeta = pending
		taskManager.mu.Unlock()
	}

	// A later check may already know about a more recent version than this
	// download. Do not silently mark that newer version as installed.
	if known, err := time.Parse(time.RFC3339, meta.TimeUpdated); err != nil || known.Before(version) {
		meta.TimeUpdated = target.Version
	}
	meta.InstalledTimeUpdated = target.Version
	meta.Unavailable = false
	meta.DownloadedAt = pending.InstalledAt
	meta.TrackingStartedAt = ""
	meta.FileURL, meta.PreviewURL = task.FileUrl, task.PreviewUrl
	if meta.Manual == nil || !meta.Manual.Title {
		meta.Title = task.Title
	}
	if meta.Manual == nil || !meta.Manual.Description {
		meta.Description = task.Description
	}
	if err := updateExistingWorkshopMeta(path, *meta); err != nil {
		return fmt.Errorf("文件已替换，工坊信息保存失败：%w", err)
	}
	taskManager.mu.Lock()
	task.pendingMeta = nil
	task.FilePath = path
	taskManager.mu.Unlock()
	return nil
}
