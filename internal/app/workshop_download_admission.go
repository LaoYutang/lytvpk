package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vpk-manager/internal/platform/protocol"
)

type workshopDownloadPolicy string

const (
	mcpWorkshopAllowReplace workshopDownloadPolicy = "mcp_allow_replace"
	mcpWorkshopNoReplace    workshopDownloadPolicy = "mcp_no_replace"
)

var (
	errMCPWorkshopDownloadRootChanged     = errors.New("当前下载目录已变更或不可用，请重新解析")
	errMCPWorkshopReplacementConfirmation = errors.New("此下载可能替换已有 Mod，请先征得用户确认")
	errMCPWorkshopDownloadSave            = errors.New("无法保存下载任务记录")
	errMCPWorkshopDownloadURL             = errors.New("工坊下载地址不受支持")
)

func (a *App) enqueueMCPWorkshopDownload(ctx context.Context, details WorkshopFileDetails, expectedRoot string, replaceConfirmed bool) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if !protocol.IsValidWorkshopID(details.PublishedFileId) || details.FileType == 2 ||
		!isDownloadableWorkshopDetail(details) || !isWorkshopMCPDownloadURL(details.FileUrl) {
		return "", false, errMCPWorkshopDownloadURL
	}
	if !isWorkshopMCPDownloadFilename(details) {
		return "", false, errors.New("工坊文件名不受支持")
	}
	task := newDownloadTask(details, expectedRoot, false)
	task.policy = mcpWorkshopNoReplace
	if replaceConfirmed {
		task.policy = mcpWorkshopAllowReplace
	}

	a.mcpMu.Lock()
	if mcpModDownloadClientKey(ctx) == "" {
		a.mcpMu.Unlock()
		return "", false, errors.New("MOD 下载权限已失效")
	}
	id, created, err := a.admitMCPWorkshopDownload(ctx, task)
	a.mcpMu.Unlock()
	if !created {
		return id, false, err
	}

	a.notifyDownloadTask("task_updated", task)
	a.scheduleDownloads()
	return id, true, nil
}

// The desktop admission gate excludes a simultaneous StartDownloadTask. The
// persistence lock excludes other writers until the new record is published.
func (a *App) admitMCPWorkshopDownload(ctx context.Context, task *DownloadTask) (string, bool, error) {
	a.downloadExitMu.Lock()
	defer a.downloadExitMu.Unlock()
	a.downloadPersistMu.Lock()
	defer a.downloadPersistMu.Unlock()

	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if a.downloadExitRequested {
		return "", false, errors.New("程序正在退出，无法开始新下载")
	}

	a.mu.RLock()
	defer a.mu.RUnlock()
	if !sameDownloadTaskPath(a.rootDir, task.rootDir) {
		return "", false, errMCPWorkshopDownloadRootChanged
	}
	root, available := validPersistedDownloadRoot(a.rootDir)
	if !available {
		return "", false, errMCPWorkshopDownloadRootChanged
	}
	task.rootDir = root
	if id := activeWorkshopDownloadID(task, false); id != "" {
		return id, false, nil
	}
	if task.policy == mcpWorkshopNoReplace && a.workshopDownloadPathWouldReplaceLocked(root, task.WorkshopID, filepath.Join(root, task.Filename)) {
		return "", false, errMCPWorkshopReplacementConfirmation
	}
	if a.downloadTaskStorePath() == "" {
		return "", false, errMCPWorkshopDownloadSave
	}

	if err := a.saveNewDownloadLocked(ctx, task); err != nil {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		log.Printf("保存 MCP 下载任务失败: %v", err)
		return "", false, fmt.Errorf("%w: %v", errMCPWorkshopDownloadSave, err)
	}
	return task.ID, true, nil
}

// The caller holds downloadExitMu and downloadPersistMu. Do not expose the
// candidate to another entry point or a dispatcher until its write succeeds.
func (a *App) saveNewDownloadLocked(ctx context.Context, task *DownloadTask) error {
	if isVPKDownloadTaskPath(task.Filename) {
		if task.PreviewUrl != "" {
			task.CoverStatus = "pending"
		}
		if task.UpdateTarget != nil {
			task.rememberLocalCover(task.UpdateTarget.Path)
		} else if !task.CoverAvailable {
			task.rememberLocalCover(filepath.Join(task.rootDir, filepath.Base(task.Filename)))
		}
	}
	records := append(a.snapshotDownloadTasks(), persistedDownloadTask{
		Task: *task, RootDir: task.rootDir, Policy: task.policy, Cover: task.coverFiles,
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.writeDownloadTaskStore(records); err != nil {
		return err
	}
	taskManager.mu.Lock()
	taskManager.tasks[task.ID] = task
	taskManager.enqueueLocked(task)
	taskManager.mu.Unlock()
	return nil
}

func activeWorkshopDownloadID(request *DownloadTask, desktop bool) string {
	id := normalizeModUpdateID(request.WorkshopID)
	if request.rootDir == "" || id == "" {
		return ""
	}
	taskManager.mu.RLock()
	defer taskManager.mu.RUnlock()

	var existing string
	for _, task := range taskManager.tasks {
		if (!isActiveWorkshopDownload(task.Status) && task.coverJob == nil) || !sameDownloadTaskPath(task.rootDir, request.rootDir) {
			continue
		}
		// Keep the desktop's ordinary admission policy while protecting an
		// update of a renamed copy even if the incoming ID is different.
		if task.UpdateTarget != nil {
			if !conflictsWithUpdate(*task.UpdateTarget, task.rootDir, request) {
				continue
			}
		} else if normalizeModUpdateID(task.WorkshopID) != id || (desktop && task.policy == "" && task.PreviewUrl == "" && request.PreviewUrl == "") {
			continue
		}
		if existing == "" || task.ID < existing {
			existing = task.ID
		}
	}
	return existing
}

func isWorkshopMCPDownloadFilename(details WorkshopFileDetails) bool {
	filename := workshopDownloadFilename(details)
	return filepath.IsLocal(filename) && filename == strings.TrimRight(filename, " .") &&
		!strings.ContainsAny(filename, "<>:\"/\\|?*")
}

func (a *App) workshopDownloadReplacementPossible(root string, details WorkshopFileDetails) bool {
	if root == "" {
		return false
	}

	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.workshopDownloadPathWouldReplaceLocked(root, details.PublishedFileId, filepath.Join(root, workshopDownloadFilename(details)))
}

func (a *App) workshopDownloadPathWouldReplaceLocked(root, id, targetPath string) bool {
	if oldPath, _ := a.findExistingWorkshopModLocked(targetPath, id, root); oldPath != "" {
		return true
	}
	base := strings.TrimSuffix(targetPath, filepath.Ext(targetPath))
	for _, path := range []string{targetPath, GetMetaFilePath(targetPath), base + ".jpg", base + ".png", base + ".jpeg", base + ".gif"} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return true
		}
	}
	return false
}

func (a *App) installDownloadedWorkshopFile(task *DownloadTask, root, tempPath, targetPath string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.installDownloadedWorkshopFileLocked(task, root, tempPath, targetPath)
}

func (a *App) installDownloadedWorkshopFileLocked(task *DownloadTask, root, tempPath, targetPath string) error {
	// Pin the incoming file identity before any other download can reuse
	// the same final pathname. Renaming it does not change its file ID.
	if isVPKDownloadTaskPath(targetPath) {
		stamp := stampCoverFile(tempPath)
		if stamp.info != nil {
			stamp.Ext = ".vpk"
		}
		taskManager.mu.Lock()
		task.coverFiles.Installed = stamp
		taskManager.mu.Unlock()
	}
	if task.policy != mcpWorkshopNoReplace {
		return os.Rename(tempPath, targetPath)
	}

	replaces := a.workshopDownloadPathWouldReplaceLocked(root, task.WorkshopID, targetPath)
	if replaces {
		return errMCPWorkshopReplacementConfirmation
	}

	// The existing import primitive installs atomically only if the name is
	// still free. This also covers a file appearing after the check above.
	if err := commitDropFile(tempPath, targetPath); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errMCPWorkshopReplacementConfirmation
		}
		return err
	}
	// Windows moves the original. Other platforms link it into place.
	if err := os.Remove(tempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("清理已安装下载的暂存文件失败: %v", err)
	}
	return nil
}

func openWorkshopDownloadSidecar(path string, replace bool) (*os.File, error) {
	if replace {
		return os.Create(path)
	}
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
}

func workshopDownloadInstallError(err error) string {
	if errors.Is(err, errMCPWorkshopReplacementConfirmation) {
		return errMCPWorkshopReplacementConfirmation.Error()
	}
	return "Rename failed: " + err.Error()
}

func newWorkshopDownloadClient(transport http.RoundTripper, timeout time.Duration, restricted bool) *http.Client {
	client := &http.Client{Transport: transport, Timeout: timeout}
	if restricted {
		client.CheckRedirect = func(request *http.Request, previous []*http.Request) error {
			if len(previous) >= 10 || !isWorkshopMCPDownloadURL(request.URL.String()) {
				return errMCPWorkshopDownloadURL
			}
			return nil
		}
	}
	return client
}
