package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const modUpdateHistoryLimit = 200

type ModUpdateRecord struct {
	ModUpdateTarget
	Root       string `json:"root"`
	Title      string `json:"title"`
	Filename   string `json:"filename"`
	Location   string `json:"location"`
	TaskID     string `json:"task_id"`
	Attempt    int    `json:"attempt"`
	Status     string `json:"status"`
	Error      string `json:"error"`
	FinishedAt string `json:"finished_at"`
}

type modUpdateStore struct {
	Version int                        `json:"version"`
	Ignored map[string]ModUpdateTarget `json:"ignored"`
	History []ModUpdateRecord          `json:"history"`
	// Recovery, retry and task cleanup may replay a finished attempt. Only
	// remember its ID and attempt number, never a copy of the cleared record.
	ClearedAttempts map[string]int `json:"cleared_attempts,omitempty"`
}

func modUpdatePathKey(path string) string {
	return strings.ToLower(filepath.Clean(path))
}

func (s modUpdateStore) ignored(target ModUpdateTarget) bool {
	entry, ok := s.Ignored[modUpdatePathKey(target.Path)]
	return ok && sameModUpdateTarget(entry, target)
}

// modUpdateStoreMu covers the whole read/modify/write. A malformed or newer
// store must never be silently replaced with an empty personal history.
func (a *App) loadModUpdateStoreLocked() (modUpdateStore, error) {
	s := modUpdateStore{Version: 1, Ignored: make(map[string]ModUpdateTarget)}
	if a.configDir == "" {
		return s, nil
	}
	var data modUpdateStore
	err := readJSONFile(filepath.Join(a.configDir, "mod_updates.json"), &data)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("读取 MOD 更新记录失败: %w", err)
	}
	if data.Version != 1 {
		return s, fmt.Errorf("无法识别 MOD 更新记录版本 %d", data.Version)
	}
	if data.Ignored == nil {
		data.Ignored = s.Ignored
	}
	return data, nil
}

func (a *App) readModUpdateStore() (modUpdateStore, error) {
	a.modUpdateStoreMu.Lock()
	defer a.modUpdateStoreMu.Unlock()
	return a.loadModUpdateStoreLocked()
}

func (a *App) saveModUpdateStoreLocked(s modUpdateStore) error {
	if a.configDir == "" {
		return errors.New("未设置 MOD 更新记录目录")
	}
	if err := os.MkdirAll(a.configDir, 0700); err != nil {
		return err
	}
	return replaceModJSONFile(filepath.Join(a.configDir, "mod_updates.json"), s)
}

// Write next to the destination so a short write or an interrupted save
// cannot truncate the last usable metadata or update history.
func replaceModJSONFile(path string, data any) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mod-update-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	encoder := json.NewEncoder(tmp)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Transport errors can include signed URLs, proxy addresses or credentials.
// Only persist a local category, leaving the detailed message on the task.
func modUpdateFailureReason(message string) string {
	for _, reason := range []string{
		"文件已替换，工坊信息保存失败", "更新目标已变化", "更新版本已变化",
		"安装结果未确认", "上次下载异常中断", "无法启动下载任务", "VPK 替换失败",
	} {
		if strings.Contains(message, reason) {
			return reason
		}
	}
	return "下载失败，请查看下载任务"
}

// ClearModUpdateHistory clears only the directory displayed at confirmation.
// Use the same ordering as queue admission and completion so a task finishing
// after the clear cannot be mistaken for a previously recorded result.
func (a *App) ClearModUpdateHistory(root string) error {
	a.downloadPersistMu.Lock()
	defer a.downloadPersistMu.Unlock()
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.rootDir == "" || !sameDownloadTaskPath(a.rootDir, root) {
		return errors.New("MOD 目录已切换，请重新打开更新记录")
	}

	a.modUpdateStoreMu.Lock()
	defer a.modUpdateStoreMu.Unlock()
	s, err := a.loadModUpdateStoreLocked()
	if err != nil {
		return err
	}
	cleared := make(map[string]int)
	before := len(s.History)
	s.History = slices.DeleteFunc(s.History, func(entry ModUpdateRecord) bool {
		if !sameDownloadTaskPath(entry.Root, root) {
			return false
		}
		cleared[entry.TaskID] = max(cleared[entry.TaskID], entry.Attempt)
		return true
	})
	if len(s.History) == before {
		return nil
	}

	// Finished tasks older than the history limit must not fill the newly
	// empty slots either. Drop old markers once neither queue can replay them.
	remember := func(task *DownloadTask, dir string) {
		if task.UpdateTarget == nil {
			return
		}
		last := s.ClearedAttempts[task.ID]
		if sameDownloadTaskPath(dir, root) && (task.Status == "completed" || task.Status == "failed") {
			last = max(last, task.UpdateAttempt)
		}
		if last > 0 {
			cleared[task.ID] = max(cleared[task.ID], last)
		}
	}
	for _, task := range a.GetDownloadTasks() {
		remember(task, task.rootDir)
	}
	if saved, err := a.readDownloadTaskStore(); err == nil {
		for i := range saved {
			remember(&saved[i].Task, saved[i].RootDir)
		}
	} else {
		// An unreadable checkpoint is not evidence that a task was removed.
		for id, attempt := range s.ClearedAttempts {
			cleared[id] = max(cleared[id], attempt)
		}
	}
	s.ClearedAttempts = cleared
	return a.saveModUpdateStoreLocked(s)
}

func (a *App) recordModUpdateResult(task DownloadTask) error {
	if task.UpdateTarget == nil || (task.Status != "completed" && task.Status != "failed") {
		return nil
	}
	ended, err := time.Parse(time.RFC3339, task.FinishedAt)
	if err != nil || task.ID == "" || task.rootDir == "" {
		return errors.New("更新任务缺少有效的完成信息")
	}
	target := *task.UpdateTarget
	entry := ModUpdateRecord{
		ModUpdateTarget: target, Root: task.rootDir, Title: task.Title,
		Filename: filepath.Base(target.Path), Location: getLocationFromRoot(task.rootDir, target.Path),
		TaskID: task.ID, Attempt: task.UpdateAttempt, Status: task.Status, FinishedAt: task.FinishedAt,
	}
	if task.Status == "failed" {
		entry.Error = modUpdateFailureReason(task.Error)
	}

	a.modUpdateStoreMu.Lock()
	defer a.modUpdateStoreMu.Unlock()
	s, err := a.loadModUpdateStoreLocked()
	if err != nil {
		return err
	}
	if cleared, ok := s.ClearedAttempts[task.ID]; ok && task.UpdateAttempt <= cleared {
		return nil
	}
	index := len(s.History)
	for i, past := range s.History {
		if past.TaskID == task.ID && past.Attempt == task.UpdateAttempt {
			return nil
		}
		when, _ := time.Parse(time.RFC3339, past.FinishedAt)
		if i < index && !ended.Before(when) {
			index = i
		}
	}
	if index >= modUpdateHistoryLimit {
		return nil
	}
	s.History = slices.Insert(s.History, index, entry)
	s.History = s.History[:min(len(s.History), modUpdateHistoryLimit)]
	if task.Status == "completed" && s.ignored(target) {
		delete(s.Ignored, modUpdatePathKey(target.Path))
	}
	return a.saveModUpdateStoreLocked(s)
}

// Only move a preference along with an identified local copy. Never infer
// a move from a scan that happens to find the same ID under a different name.
func (a *App) moveModUpdateIgnore(src, dst string) {
	if a.configDir == "" || sameDownloadTaskPath(src, dst) {
		return
	}
	a.modUpdateStoreMu.Lock()
	defer a.modUpdateStoreMu.Unlock()
	s, err := a.loadModUpdateStoreLocked()
	if err != nil {
		log.Printf("读取 MOD 忽略记录失败: %v", err)
		return
	}
	oldKey := modUpdatePathKey(src)
	ignored, ok := s.Ignored[oldKey]
	if !ok {
		return
	}
	meta, err := LoadWorkshopMeta(dst)
	if err != nil || meta == nil || normalizeModUpdateID(meta.WorkshopID) != ignored.WorkshopID ||
		meta.DownloadedAt != ignored.DownloadedAt || meta.TrackingStartedAt != ignored.TrackingStartedAt {
		return
	}
	delete(s.Ignored, oldKey)
	ignored.Path = dst
	s.Ignored[modUpdatePathKey(dst)] = ignored
	if err := a.saveModUpdateStoreLocked(s); err != nil {
		log.Printf("迁移 MOD 忽略记录失败: %v", err)
	}
}
