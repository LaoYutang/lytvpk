package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/blang/semver"
)

const (
	githubOrigin    = "https://github.com"
	releasePage     = githubOrigin + "/" + GithubRepo + "/releases"
	releaseAPI      = "https://api.github.com/repos/" + GithubRepo + "/releases"
	releaseListAPI  = releaseAPI + "?per_page=10"
	maxReleaseBytes = 2 << 20

	sourceGitHub = "github"
	sourceMirror = "mirror"
	sourceWeb    = "web"
)

// 只有前四个下载源支持 releases API。网页跳转回退仍尝试全部镜像。
var releaseAPIMirrors = []string{
	"https://gh-proxy.com/",
	"https://gh.acmsz.top/",
	"https://hk.gh-proxy.com/",
	"https://v4.gh-proxy.org/",
}

var MirrorList = append(releaseAPIMirrors, "https://ghproxy.net/", "https://ghproxy.io/")

type UpdateInfo struct {
	HasUpdate         bool   `json:"has_update"`
	LatestVer         string `json:"latest_ver"`
	CurrentVer        string `json:"current_ver"`
	ReleaseNote       string `json:"release_note"`
	DownloadURL       string `json:"download_url"`
	MetadataSource    string `json:"metadata_source"`
	HasOfficialDigest bool   `json:"has_official_digest"`
	Error             string `json:"error,omitempty"`
}

// 忽略 browser_download_url。下载地址只由仓库、合法 tag 和固定的 Windows 包名构成。
type githubRelease struct {
	TagName string `json:"tag_name"`
	Body    string `json:"body"`
	Assets  []struct {
		Name   string `json:"name"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

type updatePackage struct {
	tag, name string
	digest    string // 仅来自直连 GitHub API 的 SHA-256 十六进制值
}

func (p updatePackage) url() string {
	if p.name == "" {
		return ""
	}
	return releasePage + "/download/" + p.tag + "/" + p.name
}

// tag 会进入 URL 路径，只允许带可选 v 前缀的完整 semver。
func parseReleaseTag(tag string) (semver.Version, error) {
	return semver.Parse(strings.TrimPrefix(tag, "v"))
}

func (r githubRelease) windowsPackage(official bool) (updatePackage, error) {
	p := updatePackage{tag: r.TagName}
	filename := "LytVPK-MOD-Manager_" + p.tag + "_windows_amd64.zip"
	if !official {
		p.name = filename
		return p, nil
	}

	// 官方元数据可兼容旧版命名，优先使用当前发布流程的包名。
	for _, name := range []string{filename, "lytvpk_" + p.tag + "_windows_amd64.zip"} {
		for _, asset := range r.Assets {
			if asset.Name != name {
				continue
			}
			p.name = name
			if asset.Digest != "" {
				digest, ok := strings.CutPrefix(asset.Digest, "sha256:")
				if _, err := hex.DecodeString(digest); !ok || len(digest) != sha256.Size*2 || err != nil {
					return updatePackage{}, errors.New("GitHub 发布包的 SHA-256 摘要无效")
				}
				p.digest = strings.ToLower(digest)
			}
			return p, nil
		}
	}
	return p, nil
}

var errReleaseNotFound = errors.New("GitHub 上未找到对应版本")

func (a *App) getReleaseJSON(target string, dst any) error {
	client := http.Client{
		Transport: a.updateTransport,
		Timeout:   4 * time.Second,
		// 直连请求不能被重定向到其他站点后仍被视为可信官方元数据。
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "vpk-manager-updater")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return errReleaseNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxReleaseBytes {
		return errors.New("版本信息过大")
	}
	return json.Unmarshal(data, dst)
}

// 按 semver 选择最高版本。日志仍保留 API 顺序，包含全部高于当前版本的有效发布。
func latestRelease(releases []githubRelease, current semver.Version) (githubRelease, semver.Version, bool) {
	var best githubRelease
	var latest semver.Version
	var notes strings.Builder
	for _, r := range releases {
		v, err := parseReleaseTag(r.TagName)
		if err != nil {
			continue
		}
		if best.TagName == "" || v.GT(latest) {
			best, latest = r, v
		}
		if v.GT(current) {
			fmt.Fprintf(&notes, "【%s】\n%s\n\n", r.TagName, r.Body)
		}
	}
	best.Body = notes.String()
	return best, latest, best.TagName != ""
}

func (a *App) fetchLatestTagFromMirror(mirror string) (string, error) {
	var tag string
	client := http.Client{
		Transport: a.updateTransport,
		Timeout:   2 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			u := req.URL
			if len(via) >= 5 || u.User != nil || u.Scheme != "https" || (u.Host != via[0].URL.Host && u.Host != "github.com") {
				return errors.New("无效的发布页跳转")
			}
			// 镜像可能保留前缀或直接跳到 GitHub。拿到 tag 后无需再访问可能被阻断的详情页。
			path := strings.TrimPrefix(u.EscapedPath(), "/"+githubOrigin)
			if value, ok := strings.CutPrefix(path, "/"+GithubRepo+"/releases/tag/"); ok {
				tag = value
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	resp, err := client.Get(mirror + releasePage + "/latest")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if tag == "" {
		return "", errors.New("发布页未跳转到版本标签")
	}
	return tag, nil
}

// CheckUpdate 是自动检查和手动检查共用的入口。最多尝试 5 个 API 源和 6 个网页源。
func (a *App) CheckUpdate() UpdateInfo {
	info, pkg := a.checkUpdate()
	a.mu.Lock()
	// 同一包再次经镜像发现时，保留之前已获取的官方摘要。
	if pkg.name != "" && pkg.url() == a.pendingUpdate.url() && pkg.digest == "" {
		pkg.digest = a.pendingUpdate.digest
	}
	a.pendingUpdate = pkg
	a.mu.Unlock()
	info.HasOfficialDigest = pkg.digest != ""
	info.DownloadURL = pkg.url()
	return info
}

func (a *App) checkUpdate() (UpdateInfo, updatePackage) {
	info := UpdateInfo{CurrentVer: AppVersion}
	current, err := semver.ParseTolerant(AppVersion)
	if err != nil {
		info.Error = "当前版本号格式错误: " + err.Error()
		return info, updatePackage{}
	}

	var release githubRelease
	var latest semver.Version
	for _, prefix := range append([]string{""}, releaseAPIMirrors...) {
		var releases []githubRelease
		if err := a.getReleaseJSON(prefix+releaseListAPI, &releases); err != nil {
			continue
		}
		var ok bool
		release, latest, ok = latestRelease(releases, current)
		if ok {
			info.MetadataSource = sourceGitHub
			if prefix != "" {
				info.MetadataSource = sourceMirror
			}
			break
		}
	}

	if info.MetadataSource == "" {
		for _, mirror := range MirrorList {
			tag, err := a.fetchLatestTagFromMirror(mirror)
			if err != nil {
				continue
			}
			v, err := parseReleaseTag(tag)
			if err != nil {
				continue
			}
			release = githubRelease{TagName: tag, Body: "由于网络原因，无法获取详细更新日志。"}
			latest, info.MetadataSource = v, sourceWeb
			break
		}
	}
	if info.MetadataSource == "" {
		info.Error = "检查更新失败，所有源均不可用"
		return info, updatePackage{}
	}

	info.LatestVer = latest.String()
	if !latest.GT(current) {
		return info, updatePackage{}
	}
	pkg, err := release.windowsPackage(info.MetadataSource == sourceGitHub)
	if err != nil {
		info.Error = err.Error()
		return info, updatePackage{}
	}
	info.HasUpdate, info.ReleaseNote = true, release.Body
	return info, pkg
}
