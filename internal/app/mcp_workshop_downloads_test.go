package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestMCPWorkshopDownloadsResolveEnqueueAndStatus(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	app, handler := newMCPTestServer(t, nil)
	app.mcpSettings.ModDownloadAccess = true
	app.rootDir = t.TempDir()
	// Let the real worker report a deterministic failure before any CDN call.
	if err := os.WriteFile(filepath.Join(app.rootDir, "temp"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.rootDir, "100301.vpk"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	operation := app.captureAPIOperation()
	const privateDownload = "https://cdn.steamusercontent.com/ugc/fixture?signature=keep-in-app"
	const noMercy = "2662098705"
	const sharedContent = "2639315963"
	rows := map[string]string{
		noMercy:       fmt.Sprintf(`"title":"No Mercy: Legacy Edition","filename":"no-mercy.vpk","file_size":"140680827","file_url":%q,"file_type":0,"children":[{"publishedfileid":%q}]`, privateDownload, sharedContent),
		sharedContent: fmt.Sprintf(`"title":"Left 4 Dead: Legacy Series - Shared Content","filename":"shared.vpk","file_size":"25753006","file_url":%q,"file_type":0`, privateDownload),
		"100100":      fmt.Sprintf(`"title":"First collection","file_type":2,"children":[{"publishedfileid":%q},{"publishedfileid":"100202"},{"publishedfileid":"100300"}]`, noMercy),
		"100202":      `"title":"Unavailable MOD","file_type":0`,
		"100300":      `"title":"Second collection","file_type":2,"children":[{"publishedfileid":"100100"},{"publishedfileid":"100301"},{"publishedfileid":"100401"},{"publishedfileid":"100402"},{"publishedfileid":"100403"}]`,
		"100301":      fmt.Sprintf(`"title":"Existing MOD","filename":"existing.vpk","file_size":"256","file_url":%q,"file_type":0`, privateDownload),
		"100401":      `"title":"Other host","filename":"other.vpk","file_url":"https://example.invalid/file.vpk","file_type":0`,
		"100402":      fmt.Sprintf(`"title":"Other game","filename":"other-game.vpk","file_url":%q,"file_type":0`, privateDownload),
		"100403":      fmt.Sprintf(`"title":"Private MOD","filename":"private.vpk","file_url":%q,"file_type":0`, privateDownload),
	}
	setAPIRequestTestTransport(operation, func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/parse") {
			t.Errorf("unexpected Workshop request %s %s", r.Method, r.URL)
			return nil, fmt.Errorf("unexpected fixture request")
		}
		var ids []string
		if err := json.NewDecoder(r.Body).Decode(&ids); err != nil {
			return nil, err
		}
		var response []string
		for _, id := range ids {
			if fields := rows[id]; fields != "" {
				appID := 550
				if id == "100402" {
					appID = 570
				}
				visibility := 0
				if id == "100403" {
					visibility = 1
				}
				response = append(response, fmt.Sprintf(`{"publishedfileid":%q,"result":1,"visibility":%d,"consumer_app_id":%d,%s}`, id, visibility, appID, fields))
			}
		}
		if slices.Contains(ids, "100301") {
			response = append(response, fmt.Sprintf(`{"publishedfileid":"100777","result":1,"visibility":0,"consumer_app_id":550,"file_type":0,"filename":"unexpected.vpk","file_url":%q}`, privateDownload))
		}
		return workshopJSONResponse(r, "["+strings.Join(response, ",")+"]"), nil
	})

	var resolved workshopMCPResolveOutput
	payload := downloadMCPFixtureCall(t, handler, mcpWorkshopResolveTool, workshopMCPResolveInput{
		Items: []string{"https://steamcommunity.com/sharedfiles/filedetails/?id=" + noMercy, "100100", "100300"},
	}, &resolved, "")
	if resolved.ResolveID == "" || len(resolved.Groups) != 3 || len(app.GetDownloadTasks()) != 0 ||
		strings.Contains(payload, "keep-in-app") {
		t.Fatalf("unexpected resolve response: %s", payload)
	}
	expectedGroups := [][]string{
		{noMercy, sharedContent},
		{"100100", noMercy, "100202", "100300"},
		{"100300", "100100", "100301", "100401", "100402", "100403"},
	}
	for index, group := range resolved.Groups {
		ids := make([]string, 0, len(group.Items))
		for _, item := range group.Items {
			ids = append(ids, item.WorkshopID)
			switch item.WorkshopID {
			case noMercy, sharedContent:
				if !item.Downloadable || item.MayReplace || item.FileSizeBytes == nil {
					t.Fatalf("unexpected No Mercy item: %+v", item)
				}
			case "100301":
				if !item.Downloadable || !item.MayReplace {
					t.Fatalf("replacement item: %+v", item)
				}
			default:
				if item.Downloadable || item.Reason == "" {
					t.Fatalf("unavailable item: %+v", item)
				}
			}
		}
		expected := expectedGroups[index]
		expectedType := "collection"
		if index == 0 {
			expectedType = "item"
		}
		if group.RootID != expected[0] || group.Main.WorkshopID != expected[0] ||
			group.Type == nil || *group.Type != expectedType ||
			group.Truncated || !slices.Equal(ids, expected) {
			t.Fatalf("group %d doesn't match manual grouping: %+v, expected IDs %v", index, group, expected)
		}
	}
	noMercyGroup := resolved.Groups[0]
	if *noMercyGroup.Items[0].FileSizeBytes != 140680827 || *noMercyGroup.Items[1].FileSizeBytes != 25753006 ||
		noMercyGroup.Main.Title != "No Mercy: Legacy Edition" ||
		noMercyGroup.Items[1].Title != "Left 4 Dead: Legacy Series - Shared Content" {
		t.Fatalf("unexpected No Mercy and required content: %+v", noMercyGroup)
	}

	input := workshopMCPEnqueueInput{ResolveID: resolved.ResolveID}
	for _, id := range []string{"100401", "100402", "100403", "100777", "100999"} {
		input.WorkshopIDs = []string{noMercy, id}
		downloadMCPFixtureCall(t, handler, mcpWorkshopEnqueueDownloadsTool, input, nil, "INVALID_SELECTION")
	}
	input.WorkshopIDs = []string{noMercy, "100301"}
	downloadMCPFixtureCall(t, handler, mcpWorkshopEnqueueDownloadsTool, input, nil, "REPLACEMENT_CONFIRMATION_REQUIRED")
	if len(app.GetDownloadTasks()) != 0 {
		t.Fatal("invalid selection or unconfirmed replacement created a task")
	}

	var created, repeated workshopMCPEnqueueOutput
	input.WorkshopIDs = []string{noMercy, "0" + noMercy}
	downloadMCPFixtureCall(t, handler, mcpWorkshopEnqueueDownloadsTool, input, &created, "")
	if len(created.Items) != 1 || created.Items[0].WorkshopID != noMercy ||
		created.Items[0].Status != "created" || created.Items[0].TaskID == "" {
		t.Fatalf("unexpected enqueue result: %+v", created)
	}
	taskID := created.Items[0].TaskID
	waitPauseTestTask(t, taskID, func(task DownloadTask) bool { return task.Status == "failed" })
	onlyPersistedDownload(t, app, taskID)
	downloadMCPFixtureCall(t, handler, mcpWorkshopEnqueueDownloadsTool, input, &repeated, "")
	if len(repeated.Items) != 1 || repeated.Items[0].Status != "already_enqueued" || repeated.Items[0].TaskID != taskID ||
		len(app.GetDownloadTasks()) != 1 {
		t.Fatalf("repeat created another task: %+v", repeated)
	}

	var status workshopMCPDownloadStatusOutput
	payload = downloadMCPFixtureCall(t, handler, mcpWorkshopGetDownloadStatusTool, workshopMCPDownloadStatusInput{
		TaskIDs: []string{taskID, "100999-1"},
	}, &status, "")
	if len(status.Tasks) != 2 || status.Tasks[0].Status != "failed" || status.Tasks[0].TotalBytes != 140680827 ||
		status.Tasks[0].FailureReason != "无法创建下载暂存目录" || status.Tasks[1].Status != "not_found" ||
		strings.Contains(payload, "keep-in-app") || strings.Contains(payload, "file_path") {
		t.Fatalf("unexpected status response: %s", payload)
	}
}

func TestMCPWorkshopDownloadStatusReportsSafeFailureReasons(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	app, handler := newMCPTestServer(t, nil)
	app.mcpSettings.ModDownloadAccess = true
	const earlyEnd = "工坊下载响应提前结束，文件未传完（unexpected EOF）"
	const genericFailure = "下载未完成，详细错误可在 LytVPK 下载任务中查看"
	const signedURL = `https://fixture-user:fixture-password@cdn.steamusercontent.com/ugc/private-file?timeout=fixture-signature&note=": EOF"`
	const privatePath = `C:\private-mods\private-folder\part3.vpk`
	part3 := DownloadTask{
		ID: "1000000000-3", WorkshopID: "128426961", Status: "failed", Progress: 17,
		DownloadedSize: 17 * 1024, TotalSize: 100 * 1024, Error: io.ErrUnexpectedEOF.Error(),
		FileUrl: signedURL, FilePath: privatePath,
	}
	if err := app.writeDownloadTaskStore([]persistedDownloadTask{{Task: part3}}); err != nil {
		t.Fatal(err)
	}
	if err := app.loadDownloadTasks(); err != nil {
		t.Fatal(err)
	}
	fixtures := []struct {
		task DownloadTask
		want string
	}{
		{part3, earlyEnd},
		{
			DownloadTask{ID: "2001", Status: "failing", Error: (&url.Error{Op: "Get", URL: signedURL, Err: io.ErrUnexpectedEOF}).Error()},
			earlyEnd,
		},
		{
			DownloadTask{ID: "2002", Status: "failed", Error: (&url.Error{
				Op: "Get", URL: signedURL, Err: fmt.Errorf("unclassified error at %s (credential: fixture-credential)", privatePath),
			}).Error()},
			genericFailure,
		},
		{DownloadTask{ID: "2003", Status: "downloading", Error: io.ErrUnexpectedEOF.Error()}, ""},
		{
			DownloadTask{ID: "2004", Status: "failed", Error: (&url.Error{
				Op: "Head", URL: signedURL, Err: fmt.Errorf("net/http: timeout awaiting response headers"),
			}).Error()},
			"连接工坊下载服务器超时",
		},
		{DownloadTask{ID: "2005", Status: "failed", Error: "unexpected status: 503"}, "工坊下载服务器返回 HTTP 503"},
		{DownloadTask{ID: "2006", Status: "failed", Error: io.EOF.Error()}, "工坊下载连接提前结束（EOF）"},
	}
	taskManager.mu.Lock()
	for _, fixture := range fixtures[1:] {
		taskManager.tasks[fixture.task.ID] = &fixture.task
	}
	taskManager.mu.Unlock()
	input := workshopMCPDownloadStatusInput{TaskIDs: make([]string, 0, len(fixtures))}
	for _, fixture := range fixtures {
		input.TaskIDs = append(input.TaskIDs, fixture.task.ID)
	}

	var status workshopMCPDownloadStatusOutput
	payload := downloadMCPFixtureCall(t, handler, mcpWorkshopGetDownloadStatusTool, input, &status, "")
	if len(status.Tasks) != len(fixtures) {
		t.Fatalf("received %d tasks, want %d", len(status.Tasks), len(fixtures))
	}
	for i, fixture := range fixtures {
		got := status.Tasks[i]
		if got.TaskID != fixture.task.ID || got.Status != fixture.task.Status || got.FailureReason != fixture.want {
			t.Errorf("task %s: received status %q with reason %q, want status %q with reason %q", fixture.task.ID, got.Status, got.FailureReason, fixture.task.Status, fixture.want)
		}
	}
	if got := status.Tasks[0]; got.WorkshopID != part3.WorkshopID || got.Progress != 17 || got.DownloadedBytes != part3.DownloadedSize || got.TotalBytes != part3.TotalSize {
		t.Errorf("incorrect persisted Part 3 status: %+v", got)
	}
	for _, secret := range []string{"cdn.steamusercontent.com", "timeout=", "fixture-signature", "fixture-user", "fixture-password", "private-folder", "fixture-credential", mcpTestToken} {
		if strings.Contains(payload, secret) {
			t.Error("MCP status response included sensitive fixture data")
		}
	}
}

func TestMCPWorkshopResolveConfirmsResultZeroCollectionRoots(t *testing.T) {
	for _, tc := range []struct {
		rootID   string
		children []string
	}{
		{"3560901999", []string{"3560883926", "3560886114", "3560886975", "3560888138", "3560889923", "3561257025"}},
		{"128428201", []string{"128424524", "128425775", "128426961"}},
	} {
		t.Run(tc.rootID, func(t *testing.T) {
			isolatePersistentDownloadTasks(t)
			clearWorkshopDetailTestCache()
			t.Cleanup(clearWorkshopDetailTestCache)
			app, handler := newMCPTestServer(t, nil)
			app.mcpSettings.ModDownloadAccess = true
			var calls []string
			setAPIRequestTestTransport(app.captureAPIOperation(), func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/detail") {
					if r.URL.Query().Get("id") != tc.rootID {
						t.Fatalf("queried unexpected collection detail: %s", r.URL)
					}
					calls = append(calls, "detail")
					body := fmt.Sprintf(`{"response":{"publishedfiledetails":[{"publishedfileid":%q,"result":1,"file_type":2,"visibility":0,"consumer_app_id":550,"banned":0,"child_items":[{"publishedfileid":"900100"}]}]}}`, tc.rootID)
					return workshopJSONResponse(r, body), nil
				}
				if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/parse") {
					t.Fatalf("unexpected Workshop request %s %s", r.Method, r.URL)
				}
				var ids []string
				if err := json.NewDecoder(r.Body).Decode(&ids); err != nil {
					return nil, err
				}
				if slices.Equal(ids, []string{tc.rootID}) {
					calls = append(calls, "root")
					children := make([]WorkshopChild, 0, len(tc.children))
					for _, id := range tc.children {
						children = append(children, WorkshopChild{PublishedFileId: id})
					}
					body, err := json.Marshal(children)
					if err != nil {
						return nil, err
					}
					return workshopJSONResponse(r, fmt.Sprintf(`[{"publishedfileid":%q,"title":"Fixture collection","result":0,"file_type":2,"children":%s}]`, tc.rootID, body)), nil
				}
				if !slices.Equal(ids, tc.children) {
					t.Fatalf("queried unexpected collection children: %v", ids)
				}
				calls = append(calls, "children")
				rows := make([]string, 0, len(ids))
				for _, id := range ids {
					rows = append(rows, fmt.Sprintf(`{"publishedfileid":%q,"result":1,"file_type":0,"visibility":0,"consumer_app_id":550,"banned":0,"filename":"fixture.vpk","file_url":"https://cdn.steamusercontent.com/ugc/fixture"}`, id))
				}
				return workshopJSONResponse(r, "["+strings.Join(rows, ",")+"]"), nil
			})

			var resolved workshopMCPResolveOutput
			downloadMCPFixtureCall(t, handler, mcpWorkshopResolveTool, workshopMCPResolveInput{Items: []string{tc.rootID}}, &resolved, "")
			if !slices.Equal(calls, []string{"root", "detail", "children"}) {
				t.Fatalf("collection was not confirmed before expanding children: %v", calls)
			}
			if resolved.ResolveID == "" || len(resolved.Groups) != 1 {
				t.Fatalf("expected one collection group: %+v", resolved)
			}
			group := resolved.Groups[0]
			if group.RootID != tc.rootID || group.Type == nil || *group.Type != "collection" ||
				group.Main.WorkshopID != tc.rootID || group.Main.WorkshopURL != workshopMCPLinks(tc.rootID).WorkshopURL ||
				group.Main.Downloadable || group.Main.Reason == "" || len(group.Items) != len(tc.children)+1 ||
				group.Items[0].WorkshopID != tc.rootID || group.Items[0].Downloadable {
				t.Fatalf("unexpected collection group: %+v", group)
			}
			for index, item := range group.Items[1:] {
				if item.WorkshopID != tc.children[index] || !item.Downloadable {
					t.Fatalf("unexpected collection child: %+v", item)
				}
			}

			downloadMCPFixtureCall(t, handler, mcpWorkshopEnqueueDownloadsTool, workshopMCPEnqueueInput{
				ResolveID: resolved.ResolveID, WorkshopIDs: []string{tc.rootID},
			}, nil, "INVALID_SELECTION")
			if len(app.GetDownloadTasks()) != 0 {
				t.Fatal("collection resolution or root selection created a download task")
			}
		})
	}
}

func TestMCPWorkshopResolveRejectsUnconfirmedResultZeroRoots(t *testing.T) {
	for _, tc := range []struct {
		name, parseType, detailKey string
		detailValue                any
	}{
		{name: "identity mismatch", parseType: `,"file_type":2`, detailKey: "publishedfileid", detailValue: "900100"},
		{name: "type mismatch", parseType: `,"file_type":2`, detailKey: "file_type", detailValue: 0},
		{name: "invalid result", parseType: `,"file_type":2`, detailKey: "result", detailValue: 0},
		{name: "private", parseType: `,"file_type":2`, detailKey: "visibility", detailValue: 1},
		{name: "other app", parseType: `,"file_type":2`, detailKey: "consumer_app_id", detailValue: 570},
		{name: "banned", parseType: `,"file_type":2`, detailKey: "banned", detailValue: 1},
		{name: "regular item", parseType: `,"file_type":0`},
		{name: "missing type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolatePersistentDownloadTasks(t)
			clearWorkshopDetailTestCache()
			t.Cleanup(clearWorkshopDetailTestCache)
			app, handler := newMCPTestServer(t, nil)
			app.mcpSettings.ModDownloadAccess = true
			const rootID = "910000"
			var detailCalls int
			setAPIRequestTestTransport(app.captureAPIOperation(), func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/detail") {
					detailCalls++
					fields := map[string]any{
						"publishedfileid": rootID, "result": 1, "file_type": 2,
						"visibility": 0, "consumer_app_id": 550, "banned": 0,
					}
					fields[tc.detailKey] = tc.detailValue
					body, err := json.Marshal(fields)
					if err != nil {
						return nil, err
					}
					return workshopJSONResponse(r, fmt.Sprintf(`{"response":{"publishedfiledetails":[%s]}}`, body)), nil
				}
				if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/parse") {
					t.Fatalf("unexpected Workshop request %s %s", r.Method, r.URL)
				}
				var ids []string
				if err := json.NewDecoder(r.Body).Decode(&ids); err != nil {
					return nil, err
				}
				if !slices.Equal(ids, []string{rootID}) {
					t.Fatalf("expanded children of an unverified root: %v", ids)
				}
				body := fmt.Sprintf(`[{"publishedfileid":%q,"result":0,"children":[{"publishedfileid":"910001"}]%s}]`, rootID, tc.parseType)
				return workshopJSONResponse(r, body), nil
			})

			var resolved workshopMCPResolveOutput
			payload := downloadMCPFixtureCall(t, handler, mcpWorkshopResolveTool, workshopMCPResolveInput{Items: []string{rootID}}, &resolved, "")
			wantDetailCalls := 0
			if tc.detailKey != "" {
				wantDetailCalls = 1
			}
			if detailCalls != wantDetailCalls || resolved.ResolveID != "" || len(resolved.Groups) != 1 ||
				resolved.Groups[0].Type != nil || !strings.Contains(payload, `"type":null`) ||
				resolved.Groups[0].Main.Downloadable || resolved.Groups[0].Main.Reason == "" ||
				len(resolved.Groups[0].Items) != 1 || len(app.GetDownloadTasks()) != 0 {
				t.Fatalf("unverified root was accepted or lost its unknown type: calls=%d response=%s", detailCalls, payload)
			}
		})
	}
}

func TestMCPWorkshopResolveBoundsCollectionFetchesAndRetainsOtherRoots(t *testing.T) {
	isolatePersistentDownloadTasks(t)
	app, handler := newMCPTestServer(t, nil)
	app.mcpSettings.ModDownloadAccess = true
	operation := app.captureAPIOperation()
	const collectionID, standaloneID = "110001", "110002"
	children := []WorkshopChild{{PublishedFileId: "bad-child"}}
	for offset := range workshopMCPDownloadLimit + 3 {
		children = append(children, WorkshopChild{PublishedFileId: strconv.Itoa(200000 + offset)})
	}
	children = append(children, children[1])
	fetched := make(map[string]bool)
	setAPIRequestTestTransport(operation, func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/parse") {
			t.Errorf("unexpected Workshop request %s %s", r.Method, r.URL)
			return nil, fmt.Errorf("unexpected fixture request")
		}
		var ids []string
		if err := json.NewDecoder(r.Body).Decode(&ids); err != nil {
			return nil, err
		}
		type parseRow struct {
			WorkshopFileDetails
			ConsumerAppID int `json:"consumer_app_id"`
			Visibility    int `json:"visibility"`
		}
		response := make([]parseRow, 0, len(ids))
		for _, id := range ids {
			fetched[id] = true
			row := parseRow{WorkshopFileDetails: WorkshopFileDetails{PublishedFileId: id, Result: 1}, ConsumerAppID: 550}
			if id == collectionID {
				row.FileType, row.Children = 2, children
			}
			response = append(response, row)
		}
		body, err := json.Marshal(response)
		if err != nil {
			return nil, err
		}
		return workshopJSONResponse(r, string(body)), nil
	})

	var resolved workshopMCPResolveOutput
	downloadMCPFixtureCall(t, handler, mcpWorkshopResolveTool, workshopMCPResolveInput{
		Items: []string{collectionID, standaloneID},
	}, &resolved, "")
	if len(fetched) != workshopMCPDownloadLimit || fetched["bad-child"] {
		t.Fatalf("unexpected collection fetches: %d unique IDs, malformed child fetched: %v", len(fetched), fetched["bad-child"])
	}
	if len(resolved.Groups) != 2 || resolved.Groups[0].RootID != collectionID || !resolved.Groups[0].Truncated ||
		len(resolved.Groups[0].Items) != workshopMCPDownloadLimit-1 || resolved.Groups[1].RootID != standaloneID ||
		len(resolved.Groups[1].Items) != 1 || resolved.Groups[1].Truncated {
		t.Fatalf("collection budget affected group shape or excluded the other root: %+v", resolved.Groups)
	}
	if resolved.ResolveID != "" || len(app.GetDownloadTasks()) != 0 {
		t.Fatal("items without files must not produce a plan or start downloads")
	}
}

func downloadMCPFixtureCall(t *testing.T, handler http.Handler, tool string, arguments, output any, wantError string) string {
	t.Helper()
	args, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}
	request := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, args)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, newMCPTestRequest(request))
	raw := recorder.Body.String()
	var reply struct {
		Result struct {
			IsError           bool            `json:"isError"`
			StructuredContent json.RawMessage `json:"structuredContent"`
		}
		Error json.RawMessage
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil || recorder.Code != http.StatusOK {
		t.Fatalf("%s returned HTTP %d: %s (%v)", tool, recorder.Code, raw, err)
	}
	if wantError != "" {
		if !reply.Result.IsError || !strings.Contains(raw, wantError) {
			t.Fatalf("%s wanted %s, got %s", tool, wantError, raw)
		}
		return raw
	}
	if reply.Result.IsError || len(reply.Error) != 0 {
		t.Fatalf("%s failed: %s", tool, raw)
	}
	if err := json.Unmarshal(reply.Result.StructuredContent, output); err != nil {
		t.Fatalf("%s unexpected payload: %s: %v", tool, raw, err)
	}
	return raw
}
