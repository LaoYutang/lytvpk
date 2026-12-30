package app

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type MirrorWithLatency struct {
	URL     string `json:"url"`
	Latency int64  `json:"latency"` // 毫秒，-1 表示超时或错误
}

func (a *App) cachedUpdate() updatePackage {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.pendingUpdate
}

func (a *App) GetMirrors() []string {
	return slices.Clone(MirrorList)
}

func (a *App) GetMirrorsInitial() []MirrorWithLatency {
	results := []MirrorWithLatency{{URL: ""}} // GitHub 直连
	for _, m := range MirrorList {
		results = append(results, MirrorWithLatency{URL: m})
	}
	return results
}

// 测速和实际下载使用同一个包地址。保留用户手动指定的 HTTP(S) 镜像前缀。
func updateDownloadURL(mirror, officialURL string) (string, error) {
	if mirror == "" {
		return officialURL, nil
	}
	u, err := url.Parse(mirror)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", errors.New("无效的自定义镜像地址")
	}
	return strings.TrimSuffix(mirror, "/") + "/" + officialURL, nil
}

// 仅允许选定来源、对应的 GitHub 原始地址及 GitHub 发布资产存储站点。
func (a *App) updateDownloadClient(officialURL string, timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: a.updateTransport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			u, origin := req.URL, via[0].URL
			if len(via) < 5 && u.User == nil {
				if u.Scheme == origin.Scheme && u.Host == origin.Host && u.Host != "github.com" {
					return nil
				}
				if u.Scheme == "https" {
					switch u.Host {
					case "github.com":
						if githubOrigin+u.EscapedPath() == officialURL {
							return nil
						}
					case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
						return nil
					}
				}
			}
			return errors.New("更新包跳转地址不受信任")
		},
	}
}

// 首次测速预热后再计时，避免镜像回源耗时影响默认选择。
func (a *App) checkLatency(mirror, officialURL string, warmup bool) int64 {
	target, err := updateDownloadURL(mirror, officialURL)
	if err != nil {
		return -1
	}
	if target == "" {
		target = githubOrigin
	}
	client := a.updateDownloadClient(officialURL, 3*time.Second)
	if warmup {
		probeLatency(client, target)
	}
	return probeLatency(client, target)
}

func probeLatency(client *http.Client, target string) int64 {
	start := time.Now()
	for _, method := range []string{http.MethodHead, http.MethodGet} {
		req, err := http.NewRequest(method, target, nil)
		if err != nil {
			return -1
		}
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return time.Since(start).Milliseconds()
			}
		}
	}
	return -1
}

func (a *App) TestMirrorsLatency(warmup bool) {
	officialURL := a.cachedUpdate().url()
	for _, item := range a.GetMirrorsInitial() {
		a.submitProbe(func() {
			item.Latency = a.checkLatency(item.URL, officialURL, warmup)
			wailsRuntime.EventsEmit(a.ctx, "mirror_latency_result", item)
		})
	}
}

func (a *App) submitProbe(task func()) {
	if a.goroutinePool != nil && a.goroutinePool.Submit(task) == nil {
		return
	}
	task()
}

// 兼容旧调用方。按固定下标填入测速结果，完成顺序不改变列表顺序。
func (a *App) GetMirrorsWithLatency() []MirrorWithLatency {
	results := a.GetMirrorsInitial()
	officialURL := a.cachedUpdate().url()
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		a.submitProbe(func() {
			defer wg.Done()
			results[i].Latency = a.checkLatency(results[i].URL, officialURL, false)
		})
	}
	wg.Wait()
	return results
}

// 没有摘要时，用户确认后仅向 GitHub 直连补查一次该 tag。
// 网络不可达时保留手动下载流程，官方明确否认版本或包名时则停止。
func (a *App) resolveUpdatePackage(p updatePackage) (updatePackage, error) {
	if p.digest != "" {
		return p, nil
	}
	var release githubRelease
	err := a.getReleaseJSON(releaseAPI+"/tags/"+p.tag, &release)
	if errors.Is(err, errReleaseNotFound) {
		return updatePackage{}, err
	}
	if err != nil {
		return p, nil
	}
	if release.TagName != p.tag {
		return updatePackage{}, errors.New("官方发布版本不匹配")
	}
	verified, err := release.windowsPackage(true)
	if err != nil {
		return updatePackage{}, err
	}
	if verified.name == "" {
		return updatePackage{}, errors.New("未找到适合当前系统的官方更新包")
	}
	if verified.digest != "" {
		a.mu.Lock()
		if a.pendingUpdate == p {
			a.pendingUpdate = verified
		}
		a.mu.Unlock()
	}
	return verified, nil
}

// DoUpdate 仅在用户确认后下载并安装。
func (a *App) DoUpdate(mirror string) string {
	pkg := a.cachedUpdate()
	if pkg.tag == "" {
		info := a.CheckUpdate()
		if info.Error != "" {
			return "更新检测失败: " + info.Error
		}
		if !info.HasUpdate {
			return "当前已是最新版本"
		}
		pkg = a.cachedUpdate()
	}
	if pkg.name == "" {
		return "未找到适合当前系统的更新包"
	}
	pkg, err := a.resolveUpdatePackage(pkg)
	if err != nil {
		return "更新检测失败: " + err.Error()
	}
	exe, err := os.Executable()
	if err != nil {
		return "无法获取程序路径"
	}
	tmpFile, err := os.CreateTemp("", "update-*.zip")
	if err != nil {
		return "创建临时文件失败: " + err.Error()
	}
	tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	if err := a.downloadWithProgress(mirror, pkg, tmpFile.Name()); err != nil {
		return "下载失败: " + err.Error()
	}
	if err := installUpdate(tmpFile.Name(), exe); err != nil {
		return "安装更新失败: " + err.Error()
	}
	return "success"
}

func (a *App) downloadWithProgress(mirror string, pkg updatePackage, destPath string) error {
	target, err := updateDownloadURL(mirror, pkg.url())
	if err != nil {
		return err
	}
	resp, err := a.updateDownloadClient(pkg.url(), 5*time.Minute).Get(target)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	counter := &WriteCounter{Ctx: a.ctx}
	if resp.ContentLength > 0 {
		counter.Total = uint64(resp.ContentLength)
	}
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(out, hash, counter), resp.Body)
	if err := out.Close(); err != nil {
		return err
	}
	if copyErr != nil {
		return copyErr
	}
	if pkg.digest != "" && hex.EncodeToString(hash.Sum(nil)) != pkg.digest {
		return errors.New("更新包 SHA-256 与 GitHub 官方摘要不符，已停止安装")
	}
	return nil
}

type WriteCounter struct {
	Total   uint64
	Current uint64
	Ctx     context.Context
}

func (wc *WriteCounter) Write(p []byte) (int, error) {
	n := len(p)
	wc.Current += uint64(n)
	if wc.Total > 0 && wc.Ctx != nil {
		percent := float64(wc.Current) / float64(wc.Total) * 100
		wailsRuntime.EventsEmit(wc.Ctx, "update_progress", int(percent))
	}
	return n, nil
}

// installUpdate 解压 zip 并替换当前 exe
func installUpdate(zipPath, currentExe string) error {
	// 1. 解压 zip
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	// 寻找 exe 文件
	var file *zip.File
	for _, f := range r.File {
		if strings.HasSuffix(f.Name, ".exe") {
			file = f
			break
		}
	}
	if file == nil {
		return fmt.Errorf("zip 中未找到 exe 文件")
	}

	// 2. 解压出新文件
	newExePath := currentExe + ".new"
	outFile, err := os.Create(newExePath)
	if err != nil {
		return err
	}

	rc, err := file.Open()
	if err != nil {
		outFile.Close()
		return err
	}

	_, err = io.Copy(outFile, rc)
	rc.Close()
	outFile.Close()
	if err != nil {
		return err
	}

	// 3. 替换逻辑 (Windows)
	oldExePath := currentExe + ".old"

	// 如果存在旧的 .old，先删除
	os.Remove(oldExePath)

	// 重命名当前 exe -> .old
	if err := os.Rename(currentExe, oldExePath); err != nil {
		return fmt.Errorf("备份旧文件失败: %w", err)
	}

	// 重命名新 exe -> 当前 exe
	if err := os.Rename(newExePath, currentExe); err != nil {
		// 尝试回滚
		os.Rename(oldExePath, currentExe)
		return fmt.Errorf("替换文件失败: %w", err)
	}

	return nil
}
