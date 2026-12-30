package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	testReleaseName = "LytVPK-MOD-Manager_v2.15.5_windows_amd64.zip"
	testReleaseBase = "https://github.com/LaoYutang/lytvpk/releases/download/v2.15.5/"
	testReleaseURL  = testReleaseBase + testReleaseName
	testTagAPI      = "https://api.github.com/repos/LaoYutang/lytvpk/releases/tags/v2.15.5"
)

func testUpdateRelease(name, digest string) string {
	return fmt.Sprintf(`{"tag_name":"v2.15.5","assets":[{"name":%q,"browser_download_url":"https://other.invalid/unrelated.zip","digest":%q}]}`, name, digest)
}

func TestUpdateMirrorOrderAndDownloads(t *testing.T) {
	prefixes := []string{
		"", "https://gh-proxy.com/", "https://gh.acmsz.top/", "https://hk.gh-proxy.com/",
		"https://v4.gh-proxy.org/", "https://ghproxy.net/", "https://ghproxy.io/",
	}
	// Only inert test bytes are written. Never pass a real archive to the installer.
	const data = "offline update check"
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data)))
	release := testUpdateRelease(testReleaseName, digest)
	replies := []updateCheckReply{{url: checkAPIURL, body: "[" + release + "]"}}
	for _, prefix := range prefixes {
		replies = append(replies, updateCheckReply{url: prefix + testReleaseURL, body: data})
	}
	replies = append(replies, updateCheckReply{url: "https://custom.invalid/path/" + testReleaseURL, body: data})
	a := mockUpdateApp(t, "2.15.4", replies...)
	info := a.CheckUpdate()
	if !info.HasUpdate || !info.HasOfficialDigest || info.DownloadURL != testReleaseURL {
		t.Fatalf("unexpected official update: %+v", info)
	}
	if !slices.Equal(a.GetMirrors(), prefixes[1:]) {
		t.Fatalf("mirror order: %v", a.GetMirrors())
	}
	initial := a.GetMirrorsInitial()
	if len(initial) != len(prefixes) {
		t.Fatalf("unexpected mirrors: %v", initial)
	}
	dest := filepath.Join(t.TempDir(), "offline.zip")
	for i, item := range initial {
		if item.URL != prefixes[i] || item.Latency != 0 {
			t.Fatalf("wrong initial option %d: %+v", i, item)
		}
		if err := a.downloadWithProgress(item.URL, a.cachedUpdate(), dest); err != nil {
			t.Fatalf("download via %q: %v", item.URL, err)
		}
	}
	if err := a.downloadWithProgress("https://custom.invalid/path", a.cachedUpdate(), dest); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(dest); err != nil || string(b) != data {
		t.Fatalf("downloaded data %q, error %v", b, err)
	}
}

func TestUpdateProbesKeepOrder(t *testing.T) {
	a := &App{
		pendingUpdate: updatePackage{tag: "v2.15.5", name: testReleaseName},
		updateTransport: updateRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			if !strings.HasSuffix(req.URL.String(), testReleaseURL) {
				t.Fatalf("unexpected probe %v", req.URL)
			}
			if req.URL.Host == "github.com" {
				return nil, context.DeadlineExceeded
			}
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		}),
	}
	got, want := a.GetMirrorsWithLatency(), a.GetMirrorsInitial()
	if len(got) != len(want) {
		t.Fatalf("unexpected probe results: %+v", got)
	}
	for i, item := range got {
		if item.URL != want[i].URL || (item.Latency < 0) != (i == 0) {
			t.Fatalf("probe order or latency: %+v", got)
		}
	}
}

func TestUpdateOnlyOfficialPackageNames(t *testing.T) {
	for _, name := range []string{
		"other.zip", "other_windows_amd64.zip", "LytVPK-MOD-Manager_v2.15.4_windows_amd64.zip",
		"../" + testReleaseName, "LytVPK-MOD-Manager_v2.15.5_linux_amd64.zip",
	} {
		a := mockUpdateApp(t, "2.15.4", updateCheckReply{url: checkAPIURL, body: "[" + testUpdateRelease(name, "") + "]"})
		if info := a.CheckUpdate(); !info.HasUpdate || info.DownloadURL != "" || info.HasOfficialDigest {
			t.Fatalf("unexpected selection for %q: %+v", name, info)
		}
		if msg := a.DoUpdate(""); !strings.Contains(msg, "未找到") {
			t.Fatalf("expected missing package, got %q", msg)
		}
	}
	const legacy = "lytvpk_v2.15.5_windows_amd64.zip"
	info := checkUpdateOffline(t, "2.15.4", updateCheckReply{url: checkAPIURL, body: "[" + testUpdateRelease(legacy, "") + "]"})
	if info.DownloadURL != testReleaseBase+legacy {
		t.Fatalf("legacy package: %+v", info)
	}
}

func TestUpdateMirrorMetadataCannotChooseURLOrDigest(t *testing.T) {
	const data = "simulated download"
	mirrorRelease := testUpdateRelease(testReleaseName, fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data))))
	officialRelease := testUpdateRelease(testReleaseName, "sha256:"+strings.Repeat("1", 64))
	a := mockUpdateApp(t, "2.15.4",
		updateCheckReply{url: checkAPIURL, status: http.StatusFound, location: "https://other.invalid/api"},
		updateCheckReply{url: "https://gh-proxy.com/" + checkAPIURL, body: "[" + mirrorRelease + "]"},
		updateCheckReply{url: testTagAPI, body: officialRelease},
		updateCheckReply{url: "https://ghproxy.io/" + testReleaseURL, body: data},
	)
	info := a.CheckUpdate()
	if info.MetadataSource != "mirror" || info.DownloadURL != testReleaseURL || info.HasOfficialDigest {
		t.Fatalf("unexpected mirror result: %+v", info)
	}
	// Drive the Wails action only with non-ZIP bytes and a deliberately incorrect digest.
	if msg := a.DoUpdate("https://ghproxy.io/"); !strings.Contains(msg, "SHA-256") {
		t.Fatalf("digest mismatch was not caught before installation: %q", msg)
	}
	if a.cachedUpdate().digest != strings.Repeat("1", 64) {
		t.Fatal("official digest was not retained for retry")
	}
}

func TestUpdateDigestCacheBoundToExactPackage(t *testing.T) {
	release := testUpdateRelease(testReleaseName, "sha256:"+strings.Repeat("a", 64))
	a := mockUpdateApp(t, "2.15.4",
		updateCheckReply{url: checkAPIURL, body: "[" + release + "]"},
		updateCheckReply{url: checkAPIURL, status: 403},
		updateCheckReply{url: "https://gh-proxy.com/" + checkAPIURL, body: `[{"tag_name":"v2.15.5"}]`},
		updateCheckReply{url: checkAPIURL, status: 403},
		updateCheckReply{url: "https://gh-proxy.com/" + checkAPIURL, body: `[{"tag_name":"v2.15.6"}]`},
		updateCheckReply{url: checkAPIURL, body: `[{"tag_name":"v2.15.4"}]`},
	)
	if !a.CheckUpdate().HasOfficialDigest || !a.CheckUpdate().HasOfficialDigest {
		t.Fatal("lost official digest for the same release")
	}
	if info := a.CheckUpdate(); !info.HasUpdate || info.HasOfficialDigest || !strings.Contains(info.DownloadURL, "/v2.15.6/") {
		t.Fatalf("digest reused for another release: %+v", info)
	}
	if info := a.CheckUpdate(); info.HasUpdate || a.cachedUpdate().url() != "" {
		t.Fatalf("stale update: %+v", info)
	}
}

func TestUpdateOfficialMetadataOnConfirmation(t *testing.T) {
	for _, reply := range []updateCheckReply{
		{url: testTagAPI, status: http.StatusNotFound},
		{url: testTagAPI, body: `{"tag_name":"v2.15.6"}`},
		{url: testTagAPI, body: testUpdateRelease("other.zip", "")},
		{url: testTagAPI, body: testUpdateRelease(testReleaseName, "sha256:invalid")},
	} {
		a := mockUpdateApp(t, "2.15.4", reply)
		p := updatePackage{tag: "v2.15.5", name: testReleaseName}
		if _, err := a.resolveUpdatePackage(p); err == nil {
			t.Fatalf("unexpectedly accepted %+v", reply)
		}
	}
	a := mockUpdateApp(t, "2.15.4", updateCheckReply{url: testTagAPI, err: context.DeadlineExceeded})
	p := updatePackage{tag: "v2.15.5", name: testReleaseName}
	if got, err := a.resolveUpdatePackage(p); err != nil || got != p {
		t.Fatalf("offline manual update lost its fixed URL: %v %v", got, err)
	}
}

func TestUpdateRejectsUntrustedRedirects(t *testing.T) {
	for _, target := range []string{
		"https://other.invalid/unknown.zip", "http://release-assets.githubusercontent.com/file",
		"https://github.com/another/project/releases/download/v2.15.5/" + testReleaseName,
	} {
		a := mockUpdateApp(t, "2.15.4", updateCheckReply{url: testReleaseURL, status: 302, location: target})
		p := updatePackage{tag: "v2.15.5", name: testReleaseName}
		err := a.downloadWithProgress("", p, filepath.Join(t.TempDir(), "unused"))
		if err == nil || !strings.Contains(err.Error(), "不受信任") {
			t.Fatalf("unexpected redirect result %s: %v", target, err)
		}
	}
}

func TestUpdateDownloadFollowsGitHubAssetRedirect(t *testing.T) {
	const asset = "https://release-assets.githubusercontent.com/github-production-release-asset/example?signature=placeholder"
	const mirror = "https://ghproxy.net/"
	a := mockUpdateApp(t, "2.15.4",
		updateCheckReply{url: mirror + testReleaseURL, status: 302, location: testReleaseURL},
		updateCheckReply{url: testReleaseURL, status: 302, location: asset},
		updateCheckReply{url: asset, body: "offline test"},
	)
	p := updatePackage{tag: "v2.15.5", name: testReleaseName}
	if err := a.downloadWithProgress(mirror, p, filepath.Join(t.TempDir(), "download")); err != nil {
		t.Fatal(err)
	}
}
