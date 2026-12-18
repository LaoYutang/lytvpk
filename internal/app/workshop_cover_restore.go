package app

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Restore only trusted, complete local files. Never resume network traffic on
// startup. VPK resume reuses a verified staging file, even after VPK failure.
func (a *App) restoreTaskCover(t *DownloadTask) {
	t.PreviewUrl = strings.TrimSpace(t.PreviewUrl)
	t.CoverAvailable = false
	t.CoverHasPrevious = false
	t.CoverRevision++
	t.CoverSequence++
	if t.Status == "cancelled" || t.CoverStatus == "cancelled" || t.CoverStatus == "completed" {
		t.coverFiles.Staged = ""
	}
	if dir, err := a.coverStagingDir(t.ID, false); err == nil {
		if entries, err := os.ReadDir(dir); err == nil {
			for _, entry := range entries {
				if entry.Name() != t.coverFiles.Staged && coverTempName.MatchString(entry.Name()) && entry.Type().IsRegular() {
					if err := removeCoverTemp(filepath.Join(dir, entry.Name())); err != nil {
						log.Printf("清理中断封面失败: %v", err)
					}
				}
			}
		}
	}
	if t.Status == "completed" && coverVPKInRoot(t.rootDir, t.FilePath) {
		if t.coverFiles.Installed.Ext == "" {
			// Legacy history can display a sidecar, but cannot authorize a replacement.
			t.rememberLocalCover(t.FilePath)
			t.CoverHasPrevious = false
			return
		}
		if t.coverFiles.Installed.matches(t.rootDir, t.FilePath) {
			t.coverFiles.Installed = stampCoverFile(t.FilePath)
		}
	}
	if path, _ := a.visibleCoverPath(t); t.coverFiles.Image.Ext != "" && path != "" {
		t.CoverAvailable = true
		t.CoverHasPrevious = t.CoverStatus != "completed"
		t.coverFiles.Image = stampCoverFile(path)
	}
	if t.coverFiles.Staged != "" {
		path, err := a.stagedCoverPath(t)
		if err == nil && validateStagedCover(path) == nil && stampCoverFile(path).Size == t.CoverDownloadedSize {
			t.CoverAvailable = true
			if t.Status == "completed" {
				t.CoverStatus, t.CoverError = "failed", "封面尚未发布，重试可使用已下载的封面"
			} else {
				t.CoverStatus = "ready"
			}
			return
		}
		if err == nil {
			_ = removeCoverTemp(path)
		}
		t.coverFiles.Staged = ""
	}
	if t.PreviewUrl == "" || !isVPKDownloadTaskPath(t.Filename) {
		t.CoverStatus = ""
		return
	}
	switch t.CoverStatus {
	case "completed", "failed", "cancelled":
		return
	case "":
		if t.Status == "completed" {
			return
		}
	}
	t.CoverDownloadedSize, t.CoverTotalSize = 0, 0
	if t.Status == "completed" {
		t.CoverStatus, t.CoverError = "failed", "封面下载已中断，请重试"
	} else if t.Status == "cancelled" {
		t.CoverStatus = "cancelled"
	} else {
		t.CoverStatus = "paused"
	}
}
