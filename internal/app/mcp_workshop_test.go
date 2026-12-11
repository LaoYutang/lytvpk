package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"vpk-manager/internal/network"
	"vpk-manager/internal/platform/protocol"
)

const workshopMCPFixtureCover = "https://images.steamusercontent.com/ugc/18103302877366585120/5D1BCA74A0217F17C21743CA242B53278868D0D9/"
const workshopMCPFixturePreview = "https://cdn.steamusercontent.com/ugc/1852675168601248369/F20C8BCDE3535FB6415810D1B0A3BD7B404E4346/"

func TestMCPWorkshopSearchPagesReuseUpstreamAndPreserveRows(t *testing.T) {
	app, operation := newAPIRequestTestOperation(t, network.APILinePrimary)
	type requestContextKey struct{}
	ctx := context.WithValue(context.Background(), requestContextKey{}, true)
	calls := 0
	setAPIRequestTestTransport(operation, func(r *http.Request) (*http.Response, error) {
		calls++
		query := r.URL.Query()
		page, _ := strconv.Atoi(query.Get("page"))
		if r.Context().Value(requestContextKey{}) != true || query.Get("filetype") != "0" ||
			query.Get("tags") != "Campaigns,Co-op" || query.Get("sort") != "subs" || query.Get("q") != "一起玩" {
			t.Fatalf("unexpected Workshop query or request context: %v", query)
		}
		rows := make([]map[string]any, 0)
		for i := (page - 1) * 50; i < min(page*50, 56); i++ {
			rows = append(rows, map[string]any{
				"publishedfileid": strconv.Itoa(100000 + i), "title": fmt.Sprintf("Fixture %d", i),
				"views": 0, "preview_url": workshopMCPFixtureCover,
			})
		}
		body, err := json.Marshal(map[string]any{"response": map[string]any{"publishedfiledetails": rows, "total": 56}})
		if err != nil {
			t.Fatal(err)
		}
		return workshopJSONResponse(r, string(body)), nil
	})
	h := &workshopMCPTools{app: app}
	limit := 20
	input := workshopMCPSearchInput{Keyword: " 一起玩 ", Sort: "subs", Tags: []string{"合作", "战役", "Co-op"}, PageSize: &limit}
	var seen int
	for range 3 {
		_, out, err := h.searchMods(ctx, nil, input)
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Items) == 0 || out.TotalEstimate != 56 || out.AppliedQuery.Keyword != "一起玩" || !strings.Contains(out.TagNote, "待核实") {
			t.Fatalf("unexpected search page: %+v", out)
		}
		for _, item := range out.Items {
			want := strconv.Itoa(100000 + seen)
			if item.WorkshopID != want || item.Views == nil || *item.Views != 0 || item.Subscriptions != nil || item.CoverURL != workshopMCPFixtureCover {
				t.Fatalf("unexpected search item: %+v, id want %s", item, want)
			}
			action, err := protocol.ParseProtocolURL(item.ParseInLytVPKURL)
			if err != nil || action.WorkshopID != want {
				t.Fatalf("parse link rejected: %+v %v", action, err)
			}
			seen++
		}
		input = workshopMCPSearchInput{Cursor: out.NextCursor}
	}
	if input.Cursor != "" || seen != 56 || calls != 2 {
		t.Fatalf("cursor/no skips: next=%q, items=%d, upstream calls=%d", input.Cursor, seen, calls)
	}
	if _, _, err := h.searchMods(ctx, nil, workshopMCPSearchInput{Tags: []string{"模式 & 战役"}}); err == nil || !strings.HasPrefix(err.Error(), "INVALID_ARGUMENT:") {
		t.Fatalf("category accepted as tag: %v", err)
	}
}

func TestMCPWorkshopRejectsUnverifiedDetail(t *testing.T) {
	app, operation := newAPIRequestTestOperation(t, network.APILinePrimary)
	setAPIRequestTestTransport(operation, func(r *http.Request) (*http.Response, error) {
		id := r.URL.Query().Get("id")
		fields := map[string]any{
			"publishedfileid": id, "title": "Fixture description", "result": 1, "consumer_app_id": 550,
			"visibility": 0, "banned": false, "preview_url": workshopMCPFixtureCover, "subscriptions": "0",
			"file_url": "https://fixture.invalid/private-download",
		}
		switch id {
		case "100001":
			fields["visibility"] = 1
		case "100002":
			delete(fields, "visibility")
		case "100003":
			fields["consumer_app_id"] = 570
		case "100004":
			fields["result"] = 9
		case "100005":
			fields["publishedfileid"] = "300001"
		case "100006":
			fields["banned"] = true
		case "100007":
			fields["file_type"] = 2
		}
		body, _ := json.Marshal(map[string]any{"response": map[string]any{"publishedfiledetails": []any{fields}}})
		return workshopJSONResponse(r, string(body)), nil
	})
	h := &workshopMCPTools{app: app}
	ctx := context.Background()
	for i := 1; i <= 7; i++ {
		_, out, err := h.getItem(ctx, nil, workshopMCPDetailInput{workshopMCPItemInput: workshopMCPItemInput{WorkshopID: strconv.Itoa(100000 + i)}})
		if err == nil || !strings.HasPrefix(err.Error(), "ITEM_UNAVAILABLE:") || out.Title != "" {
			t.Fatalf("unverified detail: %+v, %v", out, err)
		}
	}
	_, out, err := h.getItem(ctx, nil, workshopMCPDetailInput{workshopMCPItemInput: workshopMCPItemInput{
		WorkshopURL: "https://steamcommunity.com/sharedfiles/filedetails/?id=100008",
	}})
	if err != nil || out.CoverURL != workshopMCPFixtureCover || out.Subscriptions == nil || *out.Subscriptions != 0 ||
		out.Views != nil || out.OpenInLytVPKURL != "lytvpk://workshop/100008" || out.Gallery != nil {
		t.Fatalf("public detail: %+v, %v", out, err)
	}
	bytes, err := json.Marshal(out)
	if err != nil || strings.Contains(string(bytes), "private-download") {
		t.Fatalf("download URL exposure: %s, %v", bytes, err)
	}
}

func TestMCPWorkshopExposesStructuredContracts(t *testing.T) {
	app, operation := newAPIRequestTestOperation(t, network.APILinePrimary)
	setAPIRequestTestTransport(operation, func(r *http.Request) (*http.Response, error) {
		wantID := r.URL.Query().Get("id")
		if wantID != "100010" {
			t.Fatalf("unexpected ID: %q", wantID)
		}
		previews := ""
		if r.URL.Query().Get("with_previews") == "1" {
			previews = fmt.Sprintf(`,"previews":[{"preview_type":0,"preview_url":%q},{"preview_type":0,"preview_url":%q},{"preview_type":1,"preview_url":%q},{"preview_type":0,"preview_url":"https://example.invalid/test.png"}]`, workshopMCPFixturePreview, workshopMCPFixtureCover, "https://cdn.steamusercontent.com/ugc/1234567890/1234567890123456789012345678901234567890/")
		}
		body := fmt.Sprintf(`{"response":{"publishedfiledetails":[{"result":1,"visibility":0,"consumer_app_id":550,"publishedfileid":%q,"preview_url":%q,"title":"Fixture"%s}]}}`, wantID, workshopMCPFixtureCover, previews)
		return workshopJSONResponse(r, body), nil
	})
	ctx := context.Background()
	s := mcp.NewServer(&mcp.Implementation{Name: "workshop-fixture", Version: "1"}, nil)
	(&workshopMCPTools{app: app}).register(s)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server, err := s.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "fixture-client", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 4 {
		t.Fatalf("tools=%+v err=%v", tools, err)
	}
	for _, tool := range tools.Tools {
		for _, guidance := range []string{
			"默认使用 workshop_url（Steam 工坊 HTTPS 地址）作为可点击的详情链接",
			"可另附可复制的 open_in_lytvpk_url（lytvpk://workshop/{id}）",
			"lytvpk://parse/{id1},{id2} 将选定 ID 交给玩家在管理器中确认解析",
		} {
			if !strings.Contains(tool.Description, guidance) {
				t.Errorf("%s description missing %q", tool.Name, guidance)
			}
		}
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "workshop_get_item", Arguments: map[string]any{"workshop_id": "100010", "include_gallery": true}})
	if err != nil || res.IsError {
		t.Fatalf("detail tool failed: %+v, %v", res, err)
	}
	payload, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out workshopMCPDetail
	if err := json.Unmarshal(payload, &out); err != nil {
		t.Fatal(err)
	}
	if out.WorkshopID != "100010" || out.Gallery == nil || out.Gallery.GalleryStatus != "available" || len(out.Gallery.Images) != 2 ||
		out.Gallery.Images[0].Role != "cover" || out.Gallery.Images[1].SourceURL != workshopMCPFixturePreview {
		t.Fatalf("unexpected result structure: %s", payload)
	}
	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "workshop_get_images", Arguments: map[string]any{
		"workshop_id": "100010", "delivery": "thumbnails", "image_ids": []string{out.Gallery.Images[1].ImageID},
	}})
	if err != nil || res.IsError {
		t.Fatalf("image tool selected reference failed: %+v, %v", res, err)
	}
	payload, err = json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var gallery workshopMCPImagesOutput
	if err := json.Unmarshal(payload, &gallery); err != nil || len(gallery.Images) != 1 ||
		gallery.Images[0].Status != "link_only" || gallery.Images[0].SourceURL != workshopMCPFixturePreview {
		t.Fatalf("unexpected fallback image structure: %s, %v", payload, err)
	}
}
