package app

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"vpk-manager/internal/network"
)

func TestWorkshopImageProxyRewritesOnlyPresentedURLs(t *testing.T) {
	const source = "https://images.steamusercontent.com/ugc/1234/0123456789012345678901234567890123456789/"
	app, operation := newAPIRequestTestOperation(t, network.APILinePrimary)
	app.workshopProxyConfig = network.WorkshopProxyConfig{Enabled: true, Type: "http", Host: "proxy.invalid", Port: 8123}
	app.proxyServer = network.NewImageProxyServer(nil)
	app.proxyServer.SetWorkshopProxyConfig(app.workshopProxyConfig)
	detail := WorkshopItemDetail{
		PreviewUrl:    source,
		Previews:      []WorkshopPreviewImage{{PreviewUrl: source}},
		ChildItems:    []WorkshopPreviewItem{{PreviewUrl: source, ThumbnailURL: "https://outside.invalid/"}},
		RequiredItems: []WorkshopPreviewItem{{PreviewUrl: source}},
	}
	if app.GetWorkshopImageBaseURL() != "" || app.processWorkshopDetailImages(detail).PreviewUrl != "" {
		t.Fatal("unavailable image listener exposed a remote URL")
	}
	// As in TestWorkshopListAdaptiveThumbnails, only the URL adapter needs
	// a loopback port. All workshop operations use an in-memory transport.
	if err := app.proxyServer.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.proxyServer.Close()
	base := app.GetWorkshopImageBaseURL()
	want := base + url.QueryEscape(source)
	if !strings.HasPrefix(base, "http://127.0.0.1:") {
		t.Fatal("missing local image prefix")
	}
	got := app.processWorkshopDetailImages(detail)
	if got.PreviewUrl != want || got.Previews[0].PreviewUrl != want || got.ChildItems[0].PreviewUrl != want ||
		got.RequiredItems[0].PreviewUrl != want || got.ChildItems[0].ThumbnailURL != "" {
		t.Fatal("one or more detail images bypassed the proxy")
	}
	if detail.Previews[0].PreviewUrl != source || detail.ChildItems[0].PreviewUrl != source || detail.RequiredItems[0].PreviewUrl != source {
		t.Fatal("presentation rewrote the raw metadata")
	}
	setAPIRequestTestTransport(operation, workshopRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return workshopJSONResponse(r, `{"response":{"publishedfiledetails":[{"preview_url":"`+source+`","preview_file_size":8388609}]}}`), nil
	}))
	for _, prefer := range []bool{false, true} {
		app.workshopPreferredIP = prefer
		list, err := app.fetchWorkshopListWithOperation(operation, WorkshopQueryOptions{Page: 1})
		if err != nil || len(list.Items) != 1 || list.Items[0].PreviewUrl != want {
			t.Fatal("proxy mode did not route list image", err)
		}
		u, err := url.Parse(list.Items[0].ThumbnailURL)
		if err != nil || u.Path != "/thumbnail" || u.Query().Get("preferred") != "" || u.Query().Get("url") != source {
			t.Fatal("limited thumbnail was bypassed or pinned")
		}
	}
}
