package app

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	errCoverTargetChanged = errors.New("MOD 或原封面已变化，未覆盖同名文件")
	coverTempName         = regexp.MustCompile(`^\.cover-[0-9]+\.(jpg|png|gif)$`)
	coverExts             = []string{".jpg", ".png", ".jpeg", ".gif"}
)

// Persist file identity without accepting arbitrary destination paths.
type coverStamp struct {
	Ext      string `json:"ext"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	FileID   string `json:"file_id,omitempty"`
	info     os.FileInfo
}

type coverCheckpoint struct {
	Staged      string     `json:"staged,omitempty"`
	PreviousVPK string     `json:"previous_vpk,omitempty"`
	Image       coverStamp `json:"image"`
	Installed   coverStamp `json:"installed"`
}

func stampCoverFile(path string) coverStamp {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return coverStamp{}
	}
	// File.Stat retains a stable Windows file ID across subsequent moves.
	f, err := openCoverFile(path)
	if err != nil {
		return coverStamp{}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, fi) {
		return coverStamp{}
	}
	return coverStamp{Ext: strings.ToLower(filepath.Ext(path)), Size: info.Size(), Modified: info.ModTime().UnixNano(), FileID: coverFileID(f), info: info}
}

func (s coverStamp) equals(other coverStamp) bool {
	return s.Ext != "" && s.Ext == other.Ext && s.Size == other.Size && s.Modified == other.Modified &&
		(s.FileID == "" || s.FileID == other.FileID) &&
		(s.info == nil || (other.info != nil && os.SameFile(s.info, other.info)))
}

func coverVPKInRoot(root, path string) bool {
	if !modUpdatePathInRoot(root, path) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	base, err := filepath.EvalSymlinks(root)
	rel, relErr := filepath.Rel(root, path)
	return err == nil && relErr == nil && sameDownloadTaskPath(resolved, filepath.Join(base, rel)) && stampCoverFile(path).Ext == ".vpk"
}

func (s coverStamp) matches(root, path string) bool {
	return coverVPKInRoot(root, path) && s.equals(stampCoverFile(path))
}

func sidecarPath(vpk, ext string) string {
	return strings.TrimSuffix(vpk, filepath.Ext(vpk)) + ext
}

// Renaming a managed VPK must not move its existing cover on top of an
// unrelated file. Call before moving either side, with a.mu held.
func checkTaskCoverMove(src, dst string) error {
	if sameDownloadTaskPath(src, dst) {
		return nil
	}
	taskManager.mu.RLock()
	defer taskManager.mu.RUnlock()
	for _, t := range taskManager.tasks {
		if t.Status != "completed" || !sameDownloadTaskPath(t.FilePath, src) || (!t.CoverAvailable && t.coverJob == nil && t.CoverStatus == "") {
			continue
		}
		for _, ext := range coverExts {
			if _, err := os.Lstat(sidecarPath(dst, ext)); !os.IsNotExist(err) {
				return errCoverTargetChanged
			}
		}
		break
	}
	return nil
}

func (t *DownloadTask) rememberLocalCover(path string) {
	if !coverVPKInRoot(t.rootDir, path) {
		return
	}
	for _, ext := range coverExts {
		if image := stampCoverFile(sidecarPath(path, ext)); image.Ext != "" {
			t.coverFiles.PreviousVPK = path
			t.CoverHasPrevious = true
			t.coverFiles.Image = image
			t.CoverAvailable = true
			t.CoverRevision++
			return
		}
	}
}

func (a *App) coverStagingDir(id string, create bool) (string, error) {
	if !validDownloadTaskID(id) || !filepath.IsAbs(a.configDir) {
		return "", errors.New("封面暂存目录无效")
	}
	dir := a.configDir
	for _, part := range []string{"cover-staging", id} {
		dir = filepath.Join(dir, part)
		if create {
			if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
				return "", err
			}
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("封面暂存目录不可用")
		}
	}
	return dir, nil
}

func (a *App) stagedCoverPath(t *DownloadTask) (string, error) {
	if !coverTempName.MatchString(t.coverFiles.Staged) {
		return "", errCoverInvalid
	}
	dir, err := a.coverStagingDir(t.ID, false)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, t.coverFiles.Staged), nil
}

func (a *App) visibleCoverPath(t *DownloadTask) (string, error) {
	if image := t.coverFiles.Image; image.Ext != "" {
		vpk := t.coverFiles.PreviousVPK
		if t.Status == "completed" {
			vpk = t.FilePath
		}
		if !coverVPKInRoot(t.rootDir, vpk) {
			return "", nil
		}
		for _, ext := range coverExts {
			if ext == image.Ext {
				path := sidecarPath(vpk, ext)
				if image.equals(stampCoverFile(path)) {
					return path, nil
				}
			}
		}
		return "", nil
	}
	if t.coverFiles.Staged != "" {
		return a.stagedCoverPath(t)
	}
	return "", nil
}

func removeCoverTemp(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	// Never recursively remove anything in the staging directory.
	_ = os.Remove(filepath.Dir(path))
	return nil
}

func (a *App) discardStagedCover(t *DownloadTask) error {
	if t.coverFiles.Staged == "" {
		return nil
	}
	path, err := a.stagedCoverPath(t)
	if err == nil {
		err = removeCoverTemp(path)
	}
	if err == nil || os.IsNotExist(err) {
		t.coverFiles.Staged = ""
		return nil
	}
	return err
}

// Copy on the destination volume only after a successful VPK installation.
// The validated staging file remains reusable on publication failure.
func (a *App) prepareCoverCommit(job *coverJob, t *DownloadTask) (string, error) {
	if !t.coverFiles.Installed.matches(t.rootDir, t.FilePath) {
		return "", errCoverTargetChanged
	}
	path, err := a.stagedCoverPath(t)
	if os.IsNotExist(err) {
		return "", errCoverInvalid
	}
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(path); os.IsNotExist(err) || (err == nil && !info.Mode().IsRegular()) {
		return "", errCoverInvalid
	} else if err != nil {
		return "", err
	}
	source, err := openCoverFile(path)
	if err != nil {
		return "", err
	}
	defer source.Close()
	temp, err := os.CreateTemp(filepath.Dir(t.FilePath), ".lytvpk-cover-*.tmp"+filepath.Ext(path))
	if err != nil {
		return "", err
	}
	name := temp.Name()
	keep := false
	defer func() {
		if !keep {
			temp.Close()
			os.Remove(name)
		}
	}()
	n, err := io.Copy(temp, io.LimitReader(source, coverMaxBytes+1))
	if err != nil {
		return "", err
	}
	if n != t.CoverDownloadedSize || n > coverMaxBytes {
		return "", errCoverInvalid
	}
	if err := temp.Sync(); err != nil {
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	if _, err := readCover(job.ctx, name, false); err != nil {
		return "", err
	}
	keep = true
	return name, nil
}

func (a *App) publishCover(job *coverJob) error {
	taskManager.mu.RLock()
	snapshot := *job.task
	taskManager.mu.RUnlock()
	temp, err := a.prepareCoverCommit(job, &snapshot)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	// Serialize only the final identity check and rename with in-app file moves.
	a.mu.Lock()
	defer a.mu.Unlock()
	taskManager.mu.Lock()
	defer taskManager.mu.Unlock()
	t := job.task
	if t.coverJob != job || job.ctx.Err() != nil || t.Status != "completed" || !t.coverFiles.Installed.matches(t.rootDir, t.FilePath) {
		return errCoverTargetChanged
	}
	dest := sidecarPath(t.FilePath, filepath.Ext(temp))
	old := t.coverFiles.Image
	previous := ""
	for _, ext := range coverExts {
		candidate := sidecarPath(t.FilePath, ext)
		if _, statErr := os.Lstat(candidate); os.IsNotExist(statErr) {
			continue
		}
		if t.policy == mcpWorkshopNoReplace || !old.equals(stampCoverFile(candidate)) {
			return errCoverTargetChanged
		}
		previous = candidate
	}
	if previous != "" && sameDownloadTaskPath(previous, dest) {
		err = os.Rename(temp, dest)
	} else {
		err = commitDropFile(temp, dest)
	}
	if err != nil {
		return fmt.Errorf("封面保存失败：%w", err)
	}
	if previous != "" && !sameDownloadTaskPath(previous, dest) && old.equals(stampCoverFile(previous)) {
		// A format change publishes the new file first. Never remove a different
		// user's file or destroy the old cover on a failed replacement.
		if err := os.Remove(previous); err != nil {
			if rollback := os.Remove(dest); rollback != nil {
				log.Printf("回退封面格式变更失败: %v", rollback)
			}
			return fmt.Errorf("无法替换旧封面：%w", err)
		}
	}
	t.coverFiles.Image = stampCoverFile(dest)
	t.coverFiles.PreviousVPK = ""
	t.CoverHasPrevious = false
	t.CoverStatus, t.CoverError = "completed", ""
	t.CoverAvailable = true
	t.CoverRevision++
	t.coverJob = nil
	if err := a.discardStagedCover(t); err != nil {
		log.Printf("清理封面暂存失败: %v", err)
	}
	a.notifyCoverLocked(t)
	return nil
}
