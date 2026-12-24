package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// An update refers to a specific installation, not all copies of a Steam ID.
type ModUpdateTarget struct {
	Path              string `json:"path"`
	WorkshopID        string `json:"workshop_id"`
	Version           string `json:"version"`
	DownloadedAt      string `json:"downloaded_at"`
	TrackingStartedAt string `json:"tracking_started_at,omitempty"`
}

type ModUpdateItem struct {
	ModUpdateTarget
	Title         string `json:"title"`
	Filename      string `json:"filename"`
	Location      string `json:"location"`
	Ignored       bool   `json:"ignored"`
	BlockedReason string `json:"blocked_reason,omitempty"`
}

type ModUpdateSnapshot struct {
	Root    string            `json:"root"`
	Items   []ModUpdateItem   `json:"items"`
	History []ModUpdateRecord `json:"history"`
}

func normalizeModUpdateID(id string) string {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || n == 0 {
		return ""
	}
	return strconv.FormatUint(n, 10)
}

func sameModUpdateTarget(a, b ModUpdateTarget) bool {
	return sameDownloadTaskPath(a.Path, b.Path) && a.WorkshopID == b.WorkshopID &&
		a.Version == b.Version && a.DownloadedAt == b.DownloadedAt && a.TrackingStartedAt == b.TrackingStartedAt
}

// Legacy downloads only recorded the local completion date. Once the exact
// installed Steam revision is known, it takes precedence over the local clock.
func modUpdateBaseline(meta *WorkshopMeta) (time.Time, bool) {
	if meta.DownloadedAt == "" && meta.InstalledTimeUpdated == "" && meta.WorkshopID != "" && meta.TrackingStartedAt != "" {
		start, err := time.Parse(time.RFC3339, meta.TrackingStartedAt)
		return start, err == nil && start.Unix() > 0
	}
	installed, err := time.Parse(time.RFC3339, meta.DownloadedAt)
	if err != nil {
		return time.Time{}, false
	}
	if meta.InstalledTimeUpdated != "" {
		installed, err = time.Parse(time.RFC3339, meta.InstalledTimeUpdated)
	}
	return installed, err == nil
}

func pendingModUpdate(path string, meta *WorkshopMeta) ModUpdateTarget {
	if meta == nil || meta.Unavailable {
		return ModUpdateTarget{}
	}
	id := normalizeModUpdateID(meta.WorkshopID)
	installed, valid := modUpdateBaseline(meta)
	remote, err := time.Parse(time.RFC3339, meta.TimeUpdated)
	if id == "" || !valid || err != nil || !remote.After(installed) {
		return ModUpdateTarget{}
	}
	return ModUpdateTarget{
		Path: path, WorkshopID: id, Version: remote.UTC().Format(time.RFC3339), DownloadedAt: meta.DownloadedAt,
		TrackingStartedAt: meta.TrackingStartedAt,
	}
}

// Update flags when publishing a scan (including cache hits), when the
// detection switch changes, and when a check observes a newer version.
func (a *App) refreshModUpdateFlagsLocked() {
	enabled := a.workshopMetaEnabled && a.workshopUpdateCheckEnabled
	var store modUpdateStore
	if enabled {
		store, _ = a.readModUpdateStore()
	}
	a.vpkCache.Range(func(_, value any) bool {
		cache := value.(*VPKFileCache)
		if cache.updateTarget.Version != "" {
			cache.updateTarget.Path = cache.File.Path
		}
		cache.File.HasUpdate = enabled && cache.updateTarget.Version != "" && !store.ignored(cache.updateTarget)
		return true
	})
}

// A normal download can replace either a matching Steam ID or the file
// at its initial destination. Index both once for the entire snapshot.
func ordinaryModUpdateKeys(root, workshopID, filename string) (string, string) {
	return normalizeModUpdateID(workshopID), modUpdatePathKey(filepath.Join(root, filename))
}

func ordinaryModUpdateBlocks(root string) map[string]bool {
	blocked := make(map[string]bool)
	taskManager.mu.RLock()
	defer taskManager.mu.RUnlock()
	for _, task := range taskManager.tasks {
		if task.UpdateTarget != nil || !isActiveWorkshopDownload(task.Status) || !sameDownloadTaskPath(root, task.rootDir) {
			continue
		}
		id, path := ordinaryModUpdateKeys(root, task.WorkshopID, task.Filename)
		blocked[id], blocked[path] = true, true
	}
	return blocked
}

func (a *App) GetModUpdateSnapshot() (ModUpdateSnapshot, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	result := ModUpdateSnapshot{Root: a.rootDir, Items: []ModUpdateItem{}, History: []ModUpdateRecord{}}
	if a.rootDir == "" {
		return result, nil
	}
	store, err := a.readModUpdateStore()
	if err != nil {
		return result, err
	}
	for _, record := range store.History {
		if sameDownloadTaskPath(record.Root, a.rootDir) {
			result.History = append(result.History, record)
		}
	}
	if !a.workshopMetaEnabled || !a.workshopUpdateCheckEnabled {
		return result, nil
	}
	blocked := ordinaryModUpdateBlocks(a.rootDir)
	a.vpkCache.Range(func(_, value any) bool {
		cache := value.(*VPKFileCache)
		file := cache.File
		if file.WorkshopID == "" || (cache.updateTarget.Path == "" && !cache.ModTime.IsZero()) {
			return true
		}
		// The download can complete before a new scan is published. Recheck
		// the candidates against disk so a finished copy cannot be requeued.
		meta, err := LoadWorkshopMeta(file.Path)
		if err != nil || meta == nil || meta.WorkshopID != file.WorkshopID {
			return true
		}
		target := pendingModUpdate(file.Path, meta)
		if target.Path == "" || !modUpdatePathInRoot(a.rootDir, file.Path) {
			return true
		}
		if info, err := os.Stat(file.Path); err != nil || !info.Mode().IsRegular() {
			return true
		}
		item := ModUpdateItem{
			ModUpdateTarget: target, Title: file.Title, Filename: filepath.Base(file.Path),
			Location: getLocationFromRoot(a.rootDir, file.Path), Ignored: store.ignored(target),
		}
		if blocked[target.WorkshopID] || blocked[modUpdatePathKey(target.Path)] {
			item.BlockedReason = errUpdateDownloadConflict.Error()
		}
		result.Items = append(result.Items, item)
		return true
	})
	slices.SortFunc(result.Items, func(x, y ModUpdateItem) int {
		return strings.Compare(x.Path, y.Path)
	})
	return result, nil
}

func modUpdatePathInRoot(root, path string) bool {
	if root == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.EqualFold(filepath.Ext(path), ".vpk") {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	first, _, nested := strings.Cut(rel, string(filepath.Separator))
	return !nested || strings.EqualFold(first, "workshop") || strings.EqualFold(first, "disabled")
}

var errModUpdateStale = errors.New("更新目标已变化，请刷新更新列表")

// Called under a.mu. Failed tasks can be retried after a restart, even before
// the first scan or after the user disabled detection.
func (a *App) checkModUpdateTargetLocked(target ModUpdateTarget, retry bool) error {
	if !modUpdatePathInRoot(a.rootDir, target.Path) {
		return errModUpdateStale
	}
	info, err := os.Lstat(target.Path)
	if err != nil || !info.Mode().IsRegular() {
		return errModUpdateStale
	}
	if !retry {
		if !a.workshopMetaEnabled || !a.workshopUpdateCheckEnabled {
			return errors.New("请先启用工坊信息与更新检测")
		}
		value, ok := a.vpkCache.Load(target.Path)
		if !ok {
			return errModUpdateStale
		}
		cache := value.(*VPKFileCache)
		if normalizeModUpdateID(cache.File.WorkshopID) != target.WorkshopID ||
			(!cache.ModTime.IsZero() && (!info.ModTime().Equal(cache.ModTime) || info.Size() != cache.Size)) {
			return errModUpdateStale
		}
	}
	meta, err := LoadWorkshopMeta(target.Path)
	if err != nil || !sameModUpdateTarget(pendingModUpdate(target.Path, meta), target) {
		return errModUpdateStale
	}
	return nil
}

func (a *App) validateModUpdateTarget(target ModUpdateTarget) error {
	return a.validateModUpdate(target, false)
}

func (a *App) validateModUpdateRetry(target ModUpdateTarget) error {
	return a.validateModUpdate(target, true)
}

func (a *App) validateModUpdate(target ModUpdateTarget, retry bool) error {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.validateModUpdateLocked(target, retry)
}

func (a *App) validateModUpdateLocked(target ModUpdateTarget, retry bool) error {
	if err := a.checkModUpdateTargetLocked(target, retry); err != nil {
		return err
	}
	store, err := a.readModUpdateStore()
	if err != nil {
		return err
	}
	if store.ignored(target) {
		return errors.New("该版本已忽略，请先恢复提醒")
	}
	return nil
}

func (a *App) SetModUpdateIgnored(target ModUpdateTarget, ignored bool) error {
	// Serialize with download admission. A task being published cannot also
	// become hidden between validation and the durable queue write.
	a.downloadExitMu.Lock()
	defer a.downloadExitMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.checkModUpdateTargetLocked(target, false); err != nil {
		return err
	}
	if id, _ := activeModUpdateConflict(target, a.rootDir); id != "" {
		return errors.New("已有下载任务，请在任务结束后操作")
	}
	a.modUpdateStoreMu.Lock()
	defer a.modUpdateStoreMu.Unlock()
	store, err := a.loadModUpdateStoreLocked()
	if err != nil {
		return err
	}
	if store.ignored(target) == ignored {
		return nil
	}
	key := modUpdatePathKey(target.Path)
	if ignored {
		store.Ignored[key] = target
	} else {
		delete(store.Ignored, key)
	}
	if err := a.saveModUpdateStoreLocked(store); err != nil {
		return err
	}
	if cached, ok := a.vpkCache.Load(target.Path); ok {
		cache := cached.(*VPKFileCache)
		cache.updateTarget = target
		cache.File.HasUpdate = !ignored
	}
	return nil
}
