package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"vpk-manager/internal/network"
)

var downloadTaskSequence atomic.Uint64

func (a *App) StartDownloadTask(details WorkshopFileDetails, useOptimizedIP bool) string {
	task := newDownloadTask(details, a.GetRootDirectory(), useOptimizedIP)

	var failure string
	a.downloadExitMu.Lock()
	if a.downloadExitRequested {
		failure = "程序正在退出，无法开始新下载"
	} else if existing := activeWorkshopDownloadID(task, true); existing != "" {
		a.downloadExitMu.Unlock()
		return existing
	} else {
		a.downloadPersistMu.Lock()
		if err := a.saveNewDownloadLocked(context.Background(), task); err != nil {
			failure = "无法保存下载任务记录: " + err.Error()
		}
		a.downloadPersistMu.Unlock()
	}
	if failure != "" {
		task.Status = "failed"
		task.Error = failure
		taskManager.mu.Lock()
		taskManager.tasks[task.ID] = task
		taskManager.mu.Unlock()
		a.downloadExitMu.Unlock()
		a.emitDownloadTaskEvent("task_updated", task)
		return task.ID
	}
	a.downloadExitMu.Unlock()

	a.notifyDownloadTask("task_updated", task)
	a.scheduleDownloads()
	return task.ID
}

func workshopDownloadFilename(details WorkshopFileDetails) string {
	filename := cleanFilename(details.Filename)
	if strings.HasPrefix(details.PublishedFileId, "direct-") {
		return filename
	}
	return details.PublishedFileId + filepath.Ext(filename)
}

func newDownloadTask(details WorkshopFileDetails, rootDir string, useOptimizedIP bool) *DownloadTask {
	filename := workshopDownloadFilename(details)
	title := details.Title
	if strings.HasPrefix(details.PublishedFileId, "direct-") {
		title = filename
	}

	return &DownloadTask{
		ID:             fmt.Sprintf("%d-%d", time.Now().UnixNano(), downloadTaskSequence.Add(1)),
		WorkshopID:     details.PublishedFileId,
		Title:          title,
		Filename:       filename,
		PreviewUrl:     details.PreviewUrl,
		FileUrl:        details.FileUrl,
		Description:    details.Description,
		UseOptimizedIP: useOptimizedIP,
		Status:         "pending",
		TotalSize:      parseFileSize(details.FileSize),
		CreatedAt:      time.Now().Format("2006-01-02 15:04:05"),
		rootDir:        rootDir,
	}
}

func (a *App) processDownloadTask(ctx context.Context, task *DownloadTask, downloadUrl string, proxy network.WorkshopProxyConfig) {
	completed := false
	defer func() {
		if a.finishDownloadRun(task, completed) {
			a.scheduleDownloads()
		}
	}()
	downloadRoot := task.rootDir
	if downloadRoot == "" {
		downloadRoot = a.GetRootDirectory()
	}
	updateStatus := func(status string, err string) {
		taskManager.mu.Lock()
		if task.Status != "pausing" && task.Status != "cancelling" && ctx.Err() == nil {
			if status == "downloading" && task.Status == "finalizing" {
				task.Notice = err
			} else {
				if status == "failed" {
					task.Status = "failing"
				} else {
					task.Status = status
				}
				task.Error = err
			}
		}
		taskManager.mu.Unlock()
		a.emitDownloadTaskEvent("task_updated", task)
	}
	failTransfer := func(err error) {
		// A bad proxy on resume says nothing about the saved file version.
		// Failed tasks discard their temp files, so keep a verified checkpoint paused.
		if errors.Is(err, errDownloadProxy) {
			taskManager.mu.Lock()
			if ctx.Err() == nil && task.Status == "downloading" && task.transfer != nil &&
				task.transfer.validator != "" && task.DownloadedSize > 0 {
				task.Status = "pausing"
				task.Notice = err.Error() + "，已保留下载进度"
				taskManager.mu.Unlock()
				return
			}
			taskManager.mu.Unlock()
		}
		updateStatus("failed", err.Error())
	}

	if ctx.Err() != nil {
		return
	}
	updateStatus("downloading", "")

	if downloadRoot == "" {
		updateStatus("failed", "Root directory not set")
		return
	}
	if task.pendingMeta != nil {
		// A previous attempt already installed the file. Retry only its metadata.
		if !a.beginDownloadFinalizing(ctx, task) {
			return
		}
		if err := a.installModUpdate(task, ""); err != nil {
			updateStatus("failed", err.Error())
			return
		}
		completed = true
		return
	}

	if downloadUrl == "" {
		updateStatus("failed", "Download URL is empty")
		return
	}
	if task.policy != "" && !isWorkshopMCPDownloadURL(downloadUrl) {
		updateStatus("failed", errMCPWorkshopDownloadURL.Error())
		return
	}

	// A persisted task may still request a cached or fixed IP. Never run the
	// selector or redirect the proxy's own connection to a CDN address.
	var bestIP string
	if !proxy.Enabled && a.GetWorkshopPreferredIP() {
		taskManager.mu.Lock()
		task.UseOptimizedIP = true
		taskManager.mu.Unlock()
	}

	if !proxy.Enabled && task.UseOptimizedIP {
		updateStatus("selecting_ip", "")
		// 使用 proxy.go 相同的优选IP获取逻辑
		bestIP = network.GlobalIPSelector.GetCachedBestIP()
		// 如果缓存没有，则重新获取
		if bestIP == "" {
			bestIP = network.GlobalIPSelector.GetBestIP(downloadUrl)
		}
		updateStatus("downloading", "")
	}
	if ctx.Err() != nil {
		return
	}

	client, err := newWorkshopTransferClient(proxy, bestIP, downloadUrl, task.policy != "")
	if err != nil {
		failTransfer(err)
		return
	}
	defer client.CloseIdleConnections()

	finishUpdate := func(tempPath string) {
		if err := a.installModUpdate(task, tempPath); err != nil {
			updateStatus("failed", err.Error())
			return
		}
		client.downloadPreviewImage(task, task.UpdateTarget.Path)
		completed = true
	}

	// Ensure temp directory exists
	tempDir := filepath.Join(downloadRoot, "temp")
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		updateStatus("failed", "Failed to create temp dir: "+err.Error())
		return
	}

	// First, try to get file size via HEAD request for chunked download decision
	totalSize := task.TotalSize
	if totalSize == 0 {
		totalSize, err = client.getFileSize(ctx, downloadUrl)
		if err != nil {
			failTransfer(err)
			return
		}
		if totalSize > 0 {
			taskManager.mu.Lock()
			task.TotalSize = totalSize
			taskManager.mu.Unlock()
			a.emitDownloadTaskEvent("task_updated", task)
		}
	}
	if ctx.Err() != nil {
		return
	}

	// Calculate optimal thread count based on file size (max 8 threads)
	threadCount := network.CalculateThreadCount(totalSize, 8)

	// Use chunked download if multiple threads are needed
	taskManager.mu.RLock()
	resumeSingle := task.transfer != nil && task.transfer.mode == "single"
	taskManager.mu.RUnlock()
	if !resumeSingle && threadCount > 1 && totalSize > 0 {
		fmt.Printf("[Download] Using %d-thread download for %s (Size: %.2f MB)\n",
			threadCount, task.Filename, float64(totalSize)/1024/1024)

		finalPath, err := a.processChunkedDownload(ctx, task, downloadUrl, client, totalSize, threadCount, tempDir)
		if err != nil {
			// Parallel chunks need a strong file identity. If unavailable,
			// start a fresh single-connection transfer.
			if errors.Is(err, errChunkResumeProbeNotConfirmed) {
				// One probe cannot establish that the old complete blocks are
				// obsolete. Keep them paused for a later explicit retry.
				taskManager.mu.Lock()
				if ctx.Err() == nil && task.Status != "pausing" && task.Status != "cancelling" {
					task.Status = "pausing"
					task.Notice = "服务器暂未确认已有分块的版本，已保留进度；稍后可再试继续"
					if errors.Is(err, errDownloadProxy) {
						task.Notice = "工坊代理请求失败，已保留进度，请检查代理后继续"
					}
				}
				taskManager.mu.Unlock()
				return
			} else if errors.Is(err, errRangeNotSupported) {
				if errors.Is(err, errRangeMissingStrongETag) {
					fmt.Printf("[Download] Range response has no strong ETag; downloading from zero with a single connection\n")
				} else {
					fmt.Printf("[Download] Parallel byte-range download unavailable; using a single connection\n")
				}
				// Continue to single-thread download below
			} else if ctx.Err() != nil {
				return
			} else {
				failTransfer(err)
				return
			}
		} else {
			// Chunked download succeeded
			if !a.beginDownloadFinalizing(ctx, task) {
				return
			}
			if task.UpdateTarget != nil {
				finishUpdate(finalPath)
				return
			}
			targetPath := filepath.Join(downloadRoot, filepath.Base(task.Filename))

			// For direct downloads, use timestamp for uniqueness
			if strings.HasPrefix(task.WorkshopID, "direct-") {
				ext := filepath.Ext(task.Filename)
				ms := time.Now().UnixNano() / int64(time.Millisecond)
				newFilename := fmt.Sprintf("%d%s", ms, ext)
				taskManager.mu.Lock()
				task.Filename = newFilename
				taskManager.mu.Unlock()
				targetPath = filepath.Join(downloadRoot, newFilename)
				a.emitDownloadTaskEvent("task_updated", task)
			}

			if err := a.installDownloadedWorkshopFile(task, downloadRoot, finalPath, targetPath); err != nil {
				updateStatus("failed", workshopDownloadInstallError(err))
				return
			}
			taskManager.mu.Lock()
			task.transfer = nil
			taskManager.mu.Unlock()

			// Download preview image
			client.downloadPreviewImage(task, targetPath)

			// Auto extract for archives
			a.handleArchiveExtraction(task, targetPath, downloadRoot, updateStatus)

			targetPath = a.finishWorkshopDownloadInstall(task, targetPath, downloadRoot)
			setDownloadTaskFilePath(task, targetPath)

			completed = true
			return
		}
	}

	// Single-thread download (also used when the server rejects byte ranges).
	tempPath, cd, err := a.downloadSingle(ctx, task, downloadUrl, client, tempDir)
	if err != nil {
		if ctx.Err() == nil {
			failTransfer(err)
		}
		return
	}
	if !a.beginDownloadFinalizing(ctx, task) {
		return
	}
	if task.UpdateTarget != nil {
		finishUpdate(tempPath)
		return
	}
	targetPath := filepath.Join(downloadRoot, filepath.Base(task.Filename))

	// Prefer the filename supplied by the server for direct downloads.
	if cd != "" {
		if _, params, mimeErr := mime.ParseMediaType(cd); mimeErr == nil {
			if filename := cleanFilename(params["filename"]); filename != "" {
				if !strings.HasPrefix(task.WorkshopID, "direct-") {
					filename = fmt.Sprintf("%s%s", task.WorkshopID, filepath.Ext(filename))
				}
				if strings.HasPrefix(task.WorkshopID, "direct-") || strings.HasPrefix(task.Filename, "unknown") {
					taskManager.mu.Lock()
					task.Filename = filename
					if strings.HasPrefix(task.WorkshopID, "direct-") {
						task.Title = filename
					}
					taskManager.mu.Unlock()
					targetPath = filepath.Join(downloadRoot, filename)
					a.emitDownloadTaskEvent("task_updated", task)
				}
			}
		}
	}
	if task.Filename == "unknown.vpk" || task.Filename == "" {
		newFilename := fmt.Sprintf("unknown_%d.vpk", time.Now().Unix())
		taskManager.mu.Lock()
		task.Filename = newFilename
		taskManager.mu.Unlock()
		targetPath = filepath.Join(downloadRoot, newFilename)
		a.emitDownloadTaskEvent("task_updated", task)
	}

	// For direct downloads, ALWAYS use timestamp to ensure uniqueness
	if strings.HasPrefix(task.WorkshopID, "direct-") {
		// Use timestamp with ms
		ext := filepath.Ext(task.Filename)
		ms := time.Now().UnixNano() / int64(time.Millisecond)
		newFilename := fmt.Sprintf("%d%s", ms, ext)

		taskManager.mu.Lock()
		task.Filename = newFilename
		// task.Title = newFilename // Keep original title for readability
		taskManager.mu.Unlock()

		targetPath = filepath.Join(downloadRoot, newFilename)
		a.emitDownloadTaskEvent("task_updated", task)
	}

	// Rename to final
	if err := a.installDownloadedWorkshopFile(task, downloadRoot, tempPath, targetPath); err != nil {
		updateStatus("failed", workshopDownloadInstallError(err))
		return
	}
	taskManager.mu.Lock()
	task.transfer = nil
	taskManager.mu.Unlock()

	// 尝试下载预览图作为同名文件
	client.downloadPreviewImage(task, targetPath)
	targetPath = a.finishWorkshopDownloadInstall(task, targetPath, downloadRoot)

	ext := strings.ToLower(filepath.Ext(targetPath))
	if strings.HasPrefix(task.WorkshopID, "direct-") && (ext == ".zip" || ext == ".rar" || ext == ".7z") {
		updateStatus("downloading", "正在解压...")
		err := a.ExtractVPKFromArchive(targetPath, downloadRoot)
		if err != nil {
			// 解压失败不影响下载成功的状态，但记录错误
			fmt.Printf("解压压缩包失败: %v\n", err)
		} else {
			// 解压成功，删除压缩文件
			if err := os.Remove(targetPath); err != nil {
				fmt.Printf("删除压缩文件失败: %v\n", err)
			} else {
				fmt.Printf("已删除压缩文件: %s\n", targetPath)
			}
		}
	}

	setDownloadTaskFilePath(task, targetPath)
	completed = true
}

func (a *App) finishWorkshopDownloadInstall(task *DownloadTask, targetPath, downloadRoot string) string {
	if a.GetWorkshopMetaEnabled() {
		details := WorkshopFileDetails{
			PublishedFileId: task.WorkshopID,
			Title:           task.Title,
			PreviewUrl:      task.PreviewUrl,
			FileUrl:         task.FileUrl,
			Description:     task.Description,
		}
		saveWorkshopMeta(targetPath, details, task.policy != mcpWorkshopNoReplace)
	}
	if task.policy == mcpWorkshopNoReplace {
		return targetPath
	}
	return a.replaceExistingMod(targetPath, task.WorkshopID, downloadRoot)
}

func (a *App) findExistingWorkshopModLocked(newFilePath, workshopID, downloadRoot string) (oldFilePath, oldLocation string) {
	if !a.workshopMetaEnabled || workshopID == "" || strings.HasPrefix(workshopID, "direct-") {
		return "", ""
	}

	// Keep automatic replacement limited to the original meta-backed scope.
	a.vpkCache.Range(func(key, value interface{}) bool {
		cache := value.(*VPKFileCache)
		if cache.MetaWorkshopID != workshopID {
			return true
		}
		rel, err := filepath.Rel(downloadRoot, cache.File.Path)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && cache.File.WorkshopID == workshopID && cache.File.Path != newFilePath {
			oldFilePath = cache.File.Path
			oldLocation = cache.File.Location
			return false
		}
		return true
	})
	return oldFilePath, oldLocation
}

// replaceExistingMod 下载完成后，查找同workshopId的旧mod并替换
// 将新文件移动到旧mod所在目录，删才旧文件及其关联文件
func (a *App) replaceExistingMod(newFilePath string, workshopID string, downloadRoot string) string {
	a.mu.RLock()
	oldFilePath, oldLocation := a.findExistingWorkshopModLocked(newFilePath, workshopID, downloadRoot)
	a.mu.RUnlock()

	if oldFilePath == "" {
		return newFilePath
	}

	log.Printf("发玏同ID旧Mod: %s (位置: %s)，准勇替换", oldFilePath, oldLocation)

	// 标换旧mod位置确定目录
	var targetDir string
	switch oldLocation {
	case "disabled":
		targetDir = filepath.Join(downloadRoot, "disabled")
	case "workshop":
		targetDir = filepath.Join(downloadRoot, "workshop")
	default:
		targetDir = downloadRoot
	}

	// 删才旧文件及其关联文件（.meta, 预览图）
	oldBase := strings.TrimSuffix(oldFilePath, filepath.Ext(oldFilePath))
	for _, ext := range []string{filepath.Ext(oldFilePath), ".meta", ".jpg", ".png", ".jpeg", ".gif"} {
		if ext == "" {
			continue
		}
		associatePath := oldBase + ext
		if err := os.Remove(associatePath); err != nil && !os.IsNotExist(err) {
			log.Printf("删才旧关联文件失败: %s, %v", associatePath, err)
		}
	}

	// 移动新文件到目录目录
	newFilename := filepath.Base(newFilePath)
	targetPath := filepath.Join(targetDir, newFilename)

	// 如果目录目录与旧mod目录目录目录，无需移动
	if filepath.Dir(newFilePath) == targetDir {
		log.Printf("新文件圂目录目录: %s", targetPath)
		return targetPath
	}

	if err := os.Rename(newFilePath, targetPath); err != nil {
		log.Printf("移动新文件到目彗目录失败: %s -> %s, %v", newFilePath, targetPath, err)
		return newFilePath
	}

	// 同旦移动新文件的关联文件（.meta, 预览图）
	newBase := strings.TrimSuffix(newFilePath, filepath.Ext(newFilePath))
	targetBase := strings.TrimSuffix(targetPath, filepath.Ext(targetPath))
	for _, ext := range []string{".meta", ".jpg", ".png", ".jpeg", ".gif"} {
		srcPath := newBase + ext
		dstPath := targetBase + ext
		if _, err := os.Stat(srcPath); err == nil {
			if err := os.Rename(srcPath, dstPath); err != nil {
				log.Printf("移动关聚文件失败: %s -> %s, %v", srcPath, dstPath, err)
			}
		}
	}

	log.Printf("已替捩旧Mod，新文件位罎: %s", targetPath)
	return targetPath
}
