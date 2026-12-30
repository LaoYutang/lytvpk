package app

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type updateRoundTripFunc func(*http.Request) (*http.Response, error)

func (f updateRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type updateCheckReply struct {
	url      string
	status   int
	body     string
	location string
	err      error
}

// Exercise the Wails entry point with an exact, finite sequence of HTTP requests.
func checkUpdateOffline(t *testing.T, version string, replies ...updateCheckReply) UpdateInfo {
	t.Helper()
	return mockUpdateApp(t, version, replies...).CheckUpdate()
}

func mockUpdateApp(t *testing.T, version string, replies ...updateCheckReply) *App {
	t.Helper()
	original := AppVersion
	AppVersion = version
	t.Cleanup(func() { AppVersion = original })
	app := &App{updateTransport: updateRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if len(replies) == 0 {
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
		}
		reply := replies[0]
		replies = replies[1:]
		if req.Method != http.MethodGet || req.URL.String() != reply.url {
			t.Fatalf("got %s %s, want GET %s", req.Method, req.URL, reply.url)
		}
		if _, ok := req.Context().Deadline(); !ok {
			t.Errorf("missing request deadline for %s", req.URL)
		}
		if reply.err != nil {
			return nil, reply.err
		}
		if reply.status == 0 {
			reply.status = http.StatusOK
		}
		resp := &http.Response{
			Request:    req,
			StatusCode: reply.status,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(reply.body)),
		}
		if reply.location != "" {
			resp.Header.Set("Location", reply.location)
		}
		return resp, nil
	})}
	t.Cleanup(func() {
		if len(replies) != 0 && !t.Failed() {
			t.Errorf("missing request to %s", replies[0].url)
		}
	})
	return app
}

const (
	checkAPIURL = "https://api.github.com/repos/LaoYutang/lytvpk/releases?per_page=10"
	checkWebURL = "https://github.com/LaoYutang/lytvpk/releases/latest"
)

func failedUpdateAPIs() []updateCheckReply {
	return []updateCheckReply{
		{url: checkAPIURL, err: context.DeadlineExceeded},
		{url: "https://gh-proxy.com/" + checkAPIURL, body: "<html>unavailable</html>"},
		{url: "https://gh.acmsz.top/" + checkAPIURL, body: "[]"},
		{url: "https://hk.gh-proxy.com/" + checkAPIURL, body: `[{"tag_name":"nightly"},{"tag_name":"v9.0.0/other"}]`},
		{url: "https://v4.gh-proxy.org/" + checkAPIURL, status: http.StatusForbidden},
	}
}

func TestCheckUpdateAPIOrderAndReleaseNotes(t *testing.T) {
	const releases = `[
		{"tag_name":"v2.9.8","body":"first"},
		{"tag_name":"v2.9.7","body":"current"},
		{"tag_name":"v2.10.0","body":"second\nmore"},
		{"tag_name":"v99.0.0?url=other","body":"invalid"},
		{"tag_name":"2.10.0-rc.1","body":"preview"},
		{"tag_name":"v2.8.0","body":"old"}
	]`
	const notes = "【v2.9.8】\nfirst\n\n【v2.10.0】\nsecond\nmore\n\n【2.10.0-rc.1】\npreview\n\n"
	for i, endpoint := range failedUpdateAPIs() {
		t.Run(endpoint.url, func(t *testing.T) {
			replies := failedUpdateAPIs()[:i+1]
			replies[i] = updateCheckReply{url: endpoint.url, body: releases}
			info := checkUpdateOffline(t, "2.9.7", replies...)
			source := "github"
			if i > 0 {
				source = "mirror"
			}
			if info.Error != "" || !info.HasUpdate || info.MetadataSource != source || info.CurrentVer != "2.9.7" || info.LatestVer != "2.10.0" {
				t.Fatalf("unexpected update: %+v", info)
			}
			if info.ReleaseNote != notes {
				t.Fatalf("release notes = %q, want %q", info.ReleaseNote, notes)
			}
		})
	}
}

func TestCheckUpdateStopsOnValidVersionEvenWithoutUpdate(t *testing.T) {
	for _, current := range []string{"2.10.0", "v2.11.0"} {
		t.Run(current, func(t *testing.T) {
			info := checkUpdateOffline(t, current, updateCheckReply{url: checkAPIURL, body: `[{"tag_name":"v2.10.0"}]`})
			if info.Error != "" || info.HasUpdate || info.LatestVer != "2.10.0" || info.DownloadURL != "" || info.ReleaseNote != "" {
				t.Fatalf("unexpected result: %+v", info)
			}
		})
	}
}

func TestCheckUpdateInvalidDirectResponse(t *testing.T) {
	for name, direct := range map[string]updateCheckReply{
		"http error":       {status: http.StatusForbidden, body: `[{"tag_name":"v3.0.0"}]`},
		"malformed":        {body: `[{"tag_name":"v3.0.0"}`},
		"trailing garbage": {body: `[{"tag_name":"v3.0.0"}]bad`},
		"oversize":         {body: `[{"tag_name":"v3.0.0"}]` + strings.Repeat(" ", 2<<20)},
		"empty body":       {},
		"empty list":       {body: "[]"},
		"no valid version": {body: `[{"tag_name":"nightly"},{"tag_name":"v3.0.0#extra"}]`},
	} {
		t.Run(name, func(t *testing.T) {
			direct.url = checkAPIURL
			mirror := updateCheckReply{url: "https://gh-proxy.com/" + checkAPIURL, body: `[{"tag_name":"v2.15.5"}]`}
			info := checkUpdateOffline(t, "2.15.5", direct, mirror)
			if info.Error != "" || info.HasUpdate || info.MetadataSource != "mirror" || info.LatestVer != "2.15.5" {
				t.Fatalf("expected a valid mirror response without an update: %+v", info)
			}
		})
	}
}

func TestCheckUpdateWebFallback(t *testing.T) {
	const tagURL = "https://github.com/LaoYutang/lytvpk/releases/tag/v2.15.5"
	replies := append(failedUpdateAPIs(),
		updateCheckReply{url: "https://gh-proxy.com/" + checkWebURL, body: "<html>no redirect</html>"},
		updateCheckReply{url: "https://gh.acmsz.top/" + checkWebURL, status: http.StatusFound, location: tagURL},
	)
	info := checkUpdateOffline(t, "2.15.4", replies...)
	if info.Error != "" || !info.HasUpdate || info.MetadataSource != "web" || info.LatestVer != "2.15.5" || info.HasOfficialDigest || info.ReleaseNote == "" || info.DownloadURL != testReleaseURL {
		t.Fatalf("unexpected web fallback: %+v", info)
	}
}

func TestCheckUpdateWebRejectsInvalidTagsAndSupportsPrefixedRedirect(t *testing.T) {
	const tagBase = "https://github.com/LaoYutang/lytvpk/releases/tag/"
	replies := append(failedUpdateAPIs(),
		updateCheckReply{url: "https://gh-proxy.com/" + checkWebURL, status: 302, location: "https://other.invalid/LaoYutang/lytvpk/releases/tag/v9.0.0"},
		updateCheckReply{url: "https://gh.acmsz.top/" + checkWebURL, status: 302, location: tagBase + "v9.0.0%2fother"},
		updateCheckReply{url: "https://hk.gh-proxy.com/" + checkWebURL, status: 302, location: tagBase + "v9.0.0/other"},
		updateCheckReply{url: "https://v4.gh-proxy.org/" + checkWebURL, status: 302, location: tagBase + "v9.0"},
		updateCheckReply{url: "https://ghproxy.net/" + checkWebURL, status: 302, location: tagBase + "v09.0.0"},
		updateCheckReply{url: "https://ghproxy.io/" + checkWebURL, status: 302, location: "https://ghproxy.io/" + tagBase + "v2.15.5"},
	)
	info := checkUpdateOffline(t, "2.15.4", replies...)
	if !info.HasUpdate || info.MetadataSource != "web" || info.DownloadURL != testReleaseURL {
		t.Fatalf("unexpected web fallback: %+v", info)
	}
}

func TestCheckUpdateAllSourcesUnavailable(t *testing.T) {
	replies := failedUpdateAPIs()
	for _, prefix := range []string{
		"https://gh-proxy.com/", "https://gh.acmsz.top/", "https://hk.gh-proxy.com/",
		"https://v4.gh-proxy.org/", "https://ghproxy.net/", "https://ghproxy.io/",
	} {
		replies = append(replies, updateCheckReply{url: prefix + checkWebURL, status: http.StatusForbidden})
	}
	info := checkUpdateOffline(t, "2.15.4", replies...)
	if info.Error == "" || info.HasUpdate || info.DownloadURL != "" {
		t.Fatalf("expected an error without an update: %+v", info)
	}
}
