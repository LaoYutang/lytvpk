package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	mcpTestToken = "test-credential"
	mcpTestList  = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
	mcpTestCall  = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"workshop_probe","arguments":{}}}`
)

func newMCPTestServer(t *testing.T, tool mcp.ToolHandler) (*App, http.Handler) {
	t.Helper()
	running := &mcpRuntime{address: mcpListenAddress(mcpDefaultPort), requests: make(chan struct{}, mcpConcurrentLimit)}
	running.resetAccess()
	t.Cleanup(func() { running.revoke() })
	app := &App{
		configDir:      t.TempDir(),
		mcpSettings:    MCPSettings{Enabled: true},
		mcpTokenDigest: mcpDigest(mcpTestToken),
		mcpRuntime:     running,
	}
	registerWorkshop := (&workshopMCPTools{app: app}).register
	registerDownload := app.registerWorkshopDownloadMCPTools
	registerModRead := app.registerModReadMCPTools
	registerModWrite := app.registerModWriteMCPTools
	if tool != nil {
		registerProbe := func(name string) func(*mcp.Server) {
			return func(s *mcp.Server) {
				s.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}}, tool)
			}
		}
		registerWorkshop = registerProbe("workshop_probe")
		registerDownload = registerProbe(mcpWorkshopGetDownloadStatusTool)
		registerModRead = registerProbe(mcpModListTool)
		registerModWrite = registerProbe(mcpModSetEnabledTool)
	}
	handler := newMCPHandler(registerWorkshop, registerDownload, registerModRead, registerModWrite)
	return app, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		app.serveMCP(w, req, running, handler)
	})
}

func newMCPTestRequest(body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, mcpEndpointURL(mcpListenAddress(mcpDefaultPort)), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", "2025-11-25")
	req.Header.Set("Authorization", "Bearer "+mcpTestToken)
	return req
}

func TestMCPHTTPToolPermissionMatrix(t *testing.T) {
	app, handler := newMCPTestServer(t, nil)
	workshopTools := []string{"workshop_get_images", "workshop_get_item", "workshop_list_filters", "workshop_search"}
	downloadTools := []string{"workshop_enqueue_downloads", "workshop_get_download_status", "workshop_resolve"}
	modReadTools := []string{"mod_list", "mod_list_tags"}
	modWriteTools := []string{"mod_set_enabled", "mod_set_tags", "mod_rename"}
	allTools := slices.Concat(workshopTools, downloadTools, modReadTools, modWriteTools)
	for _, tc := range []struct {
		name        string
		workshop    bool
		modDownload bool
		modRead     bool
		modWrite    bool
	}{
		{name: "default"},
		{name: "workshop only", workshop: true},
		{name: "download only", modDownload: true},
		{name: "both", workshop: true, modDownload: true},
		{name: "download revoked", workshop: true},
		{name: "local MOD read only", modRead: true},
		{name: "local MOD read and write", modRead: true, modWrite: true},
		{name: "all", workshop: true, modDownload: true, modRead: true, modWrite: true},
		{name: "local MOD write requires read", modWrite: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := MCPSettings{
				Enabled:           true,
				WorkshopAccess:    tc.workshop,
				ModDownloadAccess: tc.modDownload,
				ModReadAccess:     tc.modRead,
				ModWriteAccess:    tc.modWrite,
			}
			status, err := app.SetMCPSettings(settings)
			if err != nil {
				t.Fatal(err)
			}
			if status.Settings.ModWriteAccess != (tc.modRead && tc.modWrite) {
				t.Fatalf("unexpected local MOD write setting: %+v", status.Settings)
			}
			var expected []string
			if tc.workshop {
				expected = append(expected, workshopTools...)
			}
			if tc.modDownload {
				expected = append(expected, downloadTools...)
			}
			if tc.modRead {
				expected = append(expected, modReadTools...)
				if tc.modWrite {
					expected = append(expected, modWriteTools...)
				}
			}
			slices.Sort(expected)
			list := httptest.NewRecorder()
			handler.ServeHTTP(list, newMCPTestRequest(mcpTestList))
			var listed struct {
				Result mcp.ListToolsResult
			}
			if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil || list.Code != http.StatusOK {
				t.Fatalf("list returned HTTP %d: %s (%v)", list.Code, list.Body.String(), err)
			}
			var names []string
			for _, tool := range listed.Result.Tools {
				names = append(names, tool.Name)
			}
			slices.Sort(names)
			if !slices.Equal(names, expected) {
				t.Errorf("listed tools = %v, want %v", names, expected)
			}

			// An invalid argument shape exercises lookup and schema validation without running tools.
			for _, name := range allTools {
				request := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":%q,"arguments":42}}`, name)
				call := httptest.NewRecorder()
				handler.ServeHTTP(call, newMCPTestRequest(request))
				unknown := strings.Contains(call.Body.String(), "unknown tool")
				if call.Code != http.StatusOK || unknown == slices.Contains(expected, name) {
					t.Errorf("%s returned HTTP %d: %s", name, call.Code, call.Body.String())
				}
			}
		})
	}
}

func TestMCPModDownloadClientKeyTracksAccess(t *testing.T) {
	var key string
	app, handler := newMCPTestServer(t, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		key = mcpModDownloadClientKey(ctx)
		return &mcp.CallToolResult{}, nil
	})
	apply := func(workshop, download bool) {
		t.Helper()
		if _, err := app.SetMCPSettings(MCPSettings{Enabled: true, WorkshopAccess: workshop, ModDownloadAccess: download}); err != nil {
			t.Fatal(err)
		}
	}
	binding := func(token string) string {
		t.Helper()
		key = ""
		request := newMCPTestRequest(strings.Replace(mcpTestCall, "workshop_probe", mcpWorkshopGetDownloadStatusTool, 1))
		request.Header.Set("Authorization", "Bearer "+token)
		handler.ServeHTTP(httptest.NewRecorder(), request)
		return key
	}
	apply(false, true)
	initial := binding(mcpTestToken)
	if initial == "" || binding(mcpTestToken) != initial {
		t.Fatal("missing or unstable MOD-download reference binding")
	}
	apply(true, true)
	if binding(mcpTestToken) != initial {
		t.Fatal("workshop access toggle changed the MOD-download reference binding")
	}
	apply(true, false)
	if binding(mcpTestToken) != "" {
		t.Fatal("revoked permission supplied a binding")
	}
	apply(true, true)
	granted := binding(mcpTestToken)
	if granted == "" || granted == initial {
		t.Fatal("granting permission again restored its old binding")
	}
	rotatedToken, err := app.RotateMCPToken()
	if err != nil {
		t.Fatal(err)
	}
	rotated := binding(rotatedToken)
	if rotated == "" || rotated == granted || binding(mcpTestToken) != "" {
		t.Fatal("token rotation did not change the MOD-download reference binding")
	}
}

func TestMCPModClientKeysTrackPermissions(t *testing.T) {
	var key string
	app, handler := newMCPTestServer(t, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		switch req.Params.Name {
		case mcpModListTool:
			key = mcpModReadClientKey(ctx)
		case mcpModSetEnabledTool:
			key = mcpModWriteClientKey(ctx)
		}
		return &mcp.CallToolResult{}, nil
	})
	apply := func(read, write bool) {
		t.Helper()
		if _, err := app.SetMCPSettings(MCPSettings{Enabled: true, ModReadAccess: read, ModWriteAccess: write}); err != nil {
			t.Fatal(err)
		}
	}
	binding := func(tool, token string) string {
		t.Helper()
		key = ""
		request := newMCPTestRequest(strings.Replace(mcpTestCall, "workshop_probe", tool, 1))
		request.Header.Set("Authorization", "Bearer "+token)
		handler.ServeHTTP(httptest.NewRecorder(), request)
		return key
	}
	apply(true, false)
	initial := binding(mcpModListTool, mcpTestToken)
	if initial == "" || binding(mcpModSetEnabledTool, mcpTestToken) != "" {
		t.Fatal("read-only permission must supply a binding only to the read tool")
	}
	apply(true, true)
	if binding(mcpModSetEnabledTool, mcpTestToken) != initial {
		t.Fatal("write tool did not receive the same binding as the read tool")
	}
	apply(true, false)
	if binding(mcpModListTool, mcpTestToken) != initial || binding(mcpModSetEnabledTool, mcpTestToken) != "" {
		t.Fatal("revoking write access affected the read binding or retained write access")
	}
	apply(false, true)
	if binding(mcpModListTool, mcpTestToken) != "" || binding(mcpModSetEnabledTool, mcpTestToken) != "" {
		t.Fatal("revoking read access left a local MOD binding active")
	}
	apply(true, true)
	granted := binding(mcpModSetEnabledTool, mcpTestToken)
	if granted == "" || granted == initial || binding(mcpModListTool, mcpTestToken) != granted {
		t.Fatal("granting read access again restored the old binding")
	}
	rotatedToken, err := app.RotateMCPToken()
	if err != nil {
		t.Fatal(err)
	}
	rotated := binding(mcpModListTool, rotatedToken)
	if rotated == "" || rotated == granted || binding(mcpModSetEnabledTool, rotatedToken) != rotated || binding(mcpModListTool, mcpTestToken) != "" {
		t.Fatal("token rotation did not rotate the shared local MOD binding")
	}
}

func TestMCPHTTPAuthorizationAndWorkshopAccess(t *testing.T) {
	app, handler := newMCPTestServer(t, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if mcpWorkshopClientKey(ctx) == "" {
			t.Error("missing client binding in SDK context")
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "probe result"}}}, nil
	})
	for _, tc := range []struct {
		name   string
		mutate func(*http.Request)
		status int
	}{
		{"missing token", func(req *http.Request) { req.Header.Del("Authorization") }, http.StatusUnauthorized},
		{"invalid token", func(req *http.Request) { req.Header.Set("Authorization", "Bearer invalid") }, http.StatusUnauthorized},
		{"browser origin", func(req *http.Request) { req.Header.Set("Origin", "null") }, http.StatusForbidden},
		{"unexpected host", func(req *http.Request) { req.Host = "example.test:19528" }, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := newMCPTestRequest(mcpTestList)
			tc.mutate(req)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tc.status {
				t.Fatalf("got HTTP %d, want %d (%s)", response.Code, tc.status, response.Body.String())
			}
		})
	}

	list := func(wantTool bool) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, newMCPTestRequest(mcpTestList))
		if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "workshop_probe") != wantTool {
			t.Fatalf("wrong tool list with grant=%v, HTTP %d: %s", wantTool, response.Code, response.Body.String())
		}
	}
	call := func(wantResult bool) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, newMCPTestRequest(mcpTestCall))
		if strings.Contains(response.Body.String(), "probe result") != wantResult {
			t.Fatalf("wrong cached tool result with grant=%v, HTTP %d: %s", wantResult, response.Code, response.Body.String())
		}
	}
	list(false)
	if _, err := app.SetMCPSettings(MCPSettings{Enabled: true, WorkshopAccess: true}); err != nil {
		t.Fatal(err)
	}
	list(true)
	call(true)
	if _, err := app.SetMCPSettings(MCPSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	list(false)
	call(false)
}

func TestMCPRevocationCancelsOldProtocolCall(t *testing.T) {
	for _, tc := range []struct {
		name         string
		tool         string
		revoked      mcpPermissions
		expectedCode int
	}{
		{"workshop revoked", "workshop_probe", mcpWorkshopPermission, http.StatusForbidden},
		{"download revoked", mcpWorkshopGetDownloadStatusTool, mcpModDownloadPermission, http.StatusForbidden},
		{"workshop unaffected", "workshop_probe", mcpModDownloadPermission, http.StatusOK},
		{"download unaffected", mcpWorkshopGetDownloadStatusTool, mcpWorkshopPermission, http.StatusOK},
		{"local MOD read revoked", mcpModListTool, mcpModReadPermission, http.StatusForbidden},
		{"local MOD write revoked", mcpModSetEnabledTool, mcpModWritePermission, http.StatusForbidden},
		{"local MOD read revoked during write", mcpModSetEnabledTool, mcpModReadPermission, http.StatusForbidden},
		{"local MOD read unaffected by write revocation", mcpModListTool, mcpModWritePermission, http.StatusOK},
		{"local MOD write unaffected by download revocation", mcpModSetEnabledTool, mcpModDownloadPermission, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := make(chan struct{})
			proceed := make(chan struct{})
			canceled := make(chan struct{}, 1)
			app, handler := newMCPTestServer(t, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				close(started)
				select {
				case <-ctx.Done():
					canceled <- struct{}{}
				case <-proceed:
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "tool result"}}}, nil
			})
			settings := MCPSettings{Enabled: true, WorkshopAccess: true, ModDownloadAccess: true, ModReadAccess: true, ModWriteAccess: true}
			if _, err := app.SetMCPSettings(settings); err != nil {
				t.Fatal(err)
			}
			request := newMCPTestRequest(strings.Replace(mcpTestCall, "workshop_probe", tc.tool, 1))
			request.Header.Set("Mcp-Protocol-Version", "2025-03-26")
			response := httptest.NewRecorder()
			done := make(chan struct{})
			go func() {
				defer close(done)
				handler.ServeHTTP(response, request)
			}()
			wait := func(ch <-chan struct{}, message string) {
				t.Helper()
				select {
				case <-ch:
				case <-time.After(3 * time.Second):
					t.Fatal(message)
				}
			}
			wait(started, "MCP handler did not start")
			settings.WorkshopAccess = tc.revoked != mcpWorkshopPermission
			settings.ModDownloadAccess = tc.revoked != mcpModDownloadPermission
			settings.ModReadAccess = tc.revoked != mcpModReadPermission
			settings.ModWriteAccess = tc.revoked != mcpModWritePermission
			if _, err := app.SetMCPSettings(settings); err != nil {
				t.Fatal(err)
			}
			if tc.expectedCode == http.StatusForbidden {
				wait(canceled, "revocation did not cancel the SDK tool context")
			}
			close(proceed)
			wait(done, "MCP HTTP request did not finish")
			if response.Code != tc.expectedCode || strings.Contains(response.Body.String(), "tool result") != (tc.expectedCode == http.StatusOK) {
				t.Fatalf("got HTTP %d, want %d: %s", response.Code, tc.expectedCode, response.Body.String())
			}
		})
	}
}

func TestMCPSettingsPersistOnlyTokenDigest(t *testing.T) {
	replaceWorkshopIPSelectorForTest(t)
	dir := t.TempDir()
	app := &App{configDir: dir}
	if status := app.GetMCPStatus(); status.Running || status.Settings != (MCPSettings{Port: mcpDefaultPort}) || status.HasToken {
		t.Fatalf("unexpected default status: %+v", status)
	}
	settings := MCPSettings{Port: mcpDefaultPort, ModDownloadAccess: true, ModReadAccess: true, ModWriteAccess: true}
	if _, err := app.SetMCPSettings(settings); err != nil {
		t.Fatal(err)
	}
	token, err := app.RotateMCPToken()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if token == "" || strings.Contains(string(data), token) || !strings.Contains(string(data), mcpDigest(token)) {
		t.Fatal("config must persist a digest without storing the token")
	}
	if app.GetAppConfig().MCPTokenDigest != "" {
		t.Fatal("digest is exposed by the generic config getter")
	}
	reloaded := &App{configDir: dir}
	reloaded.loadConfig()
	if status := reloaded.GetMCPStatus(); status.Settings != settings || !status.HasToken {
		t.Fatalf("unexpected reloaded status: %+v", status)
	}
	replacement, err := reloaded.RotateMCPToken()
	if err != nil {
		t.Fatal(err)
	}
	req := newMCPTestRequest(mcpTestList)
	req.Header.Set("Authorization", "Bearer "+token)
	if authorizedMCPRequest(req, reloaded.mcpTokenDigest) {
		t.Fatal("previous token still works after rotation")
	}
	req.Header.Set("Authorization", "Bearer "+replacement)
	if !authorizedMCPRequest(req, reloaded.mcpTokenDigest) {
		t.Fatal("replacement token does not work")
	}
	if status, err := reloaded.RevokeMCPToken(); err != nil || status.HasToken {
		t.Fatalf("could not revoke token, status=%+v err=%v", status, err)
	}
}

func TestMCPSettingsMigrateMissingPort(t *testing.T) {
	replaceWorkshopIPSelectorForTest(t)
	configDir := t.TempDir()
	configPath := filepath.Join(configDir, "config.json")
	if err := os.WriteFile(configPath, []byte(`{"migrationVersion":8,"mcpSettings":{"enabled":true,"workshopAccess":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	app := &App{configDir: configDir}
	app.loadConfig()
	expected := MCPSettings{Enabled: true, WorkshopAccess: true, Port: mcpDefaultPort}
	if status := app.GetMCPStatus(); status.Running || status.Settings != expected || status.URL != mcpEndpointURL(mcpListenAddress(mcpDefaultPort)) {
		t.Fatalf("legacy config did not receive the default port: %+v", status)
	}
	var config ConfigFile
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &config); err != nil || config.MigrationVersion != configMigrationVersion || config.MCPSettings != expected {
		t.Fatalf("V8 MCP settings not migrated: version=%d settings=%+v err=%v", config.MigrationVersion, config.MCPSettings, err)
	}
}

func TestMCPSettingsMigrateLocalModPermissions(t *testing.T) {
	replaceWorkshopIPSelectorForTest(t)
	configDir := t.TempDir()
	configPath := filepath.Join(configDir, "config.json")
	if err := os.WriteFile(configPath, []byte(`{"migrationVersion":10,"mcpSettings":{"enabled":true,"workshopAccess":true,"modDownloadAccess":true,"port":19533}}`), 0600); err != nil {
		t.Fatal(err)
	}
	app := &App{configDir: configDir}
	app.loadConfig()
	expected := MCPSettings{Enabled: true, WorkshopAccess: true, ModDownloadAccess: true, Port: 19533}
	if status := app.GetMCPStatus(); status.Running || status.Settings != expected {
		t.Fatalf("legacy config did not retain its permissions with local MOD access off: %+v", status)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config ConfigFile
	if err := json.Unmarshal(data, &config); err != nil || config.MigrationVersion != configMigrationVersion || config.MCPSettings != expected {
		t.Fatalf("V10 MCP settings not migrated: version=%d settings=%+v err=%v", config.MigrationVersion, config.MCPSettings, err)
	}
}

func reserveMCPTestPort(t *testing.T, port int) (net.Listener, int) {
	t.Helper()
	listener, err := net.Listen("tcp4", mcpListenAddress(port))
	if err != nil && port == 0 {
		t.Skipf("local TCP listener unavailable: %v", err)
	}
	if err != nil {
		t.Fatalf("MCP port %d was not released: %v", port, err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener, listener.Addr().(*net.TCPAddr).Port
}

func TestMCPListenerRestartsFromSavedSettings(t *testing.T) {
	replaceWorkshopIPSelectorForTest(t)
	occupied, occupiedPort := reserveMCPTestPort(t, 0)
	free, freePort := reserveMCPTestPort(t, 0)

	configDir := t.TempDir()
	app := &App{configDir: configDir}
	t.Cleanup(func() { app.ShutdownMCP(context.Background()) })
	settings := MCPSettings{WorkshopAccess: true, Port: occupiedPort}
	if status, err := app.SetMCPSettings(settings); err != nil || status.Running || status.Settings != settings || status.Error != "" {
		t.Fatalf("disabled listener could not save the occupied port: %+v err=%v", status, err)
	}
	settings.Enabled = true
	if status, err := app.SetMCPSettings(settings); err != nil || status.Running || status.Settings != settings || status.Error == "" {
		t.Fatalf("port collision was not isolated to MCP: %+v err=%v", status, err)
	}
	app.ShutdownMCP(context.Background())

	blocked := &App{configDir: configDir}
	blocked.loadConfig()
	t.Cleanup(func() { blocked.ShutdownMCP(context.Background()) })
	blocked.startMCPFromConfig()
	if status := blocked.GetMCPStatus(); status.Running || status.Settings != settings || status.Error == "" || status.URL != mcpEndpointURL(occupied.Addr().String()) {
		t.Fatalf("saved occupied port did not surface startup failure: %+v", status)
	}
	if err := free.Close(); err != nil {
		t.Fatal(err)
	}
	settings.Port = freePort
	if status, err := blocked.SetMCPSettings(settings); err != nil || !status.Running || status.Settings != settings || status.HasToken || status.Error != "" {
		t.Fatalf("new port did not retry the blocked start: %+v err=%v", status, err)
	}
	token, err := blocked.RotateMCPToken()
	if err != nil {
		t.Fatal(err)
	}
	blocked.ShutdownMCP(context.Background())
	if status := blocked.GetMCPStatus(); status.Running || status.Settings != settings {
		t.Fatalf("shutdown changed the persisted settings: %+v", status)
	}

	restarted := &App{configDir: configDir}
	restarted.loadConfig()
	restarted.startMCPFromConfig()
	t.Cleanup(func() { restarted.ShutdownMCP(context.Background()) })
	status := restarted.GetMCPStatus()
	if !status.Running || status.Settings != settings || !status.HasToken || status.URL != mcpEndpointURL(mcpListenAddress(freePort)) {
		t.Fatalf("MCP listener did not restart with saved settings: %+v", status)
	}
	testMCPRuntimeHost(t, status.URL, token, occupied.Addr().String())
}

func TestMCPPortChangeRollsBackActiveListener(t *testing.T) {
	previousListener, previousPort := reserveMCPTestPort(t, 0)
	nextListener, nextPort := reserveMCPTestPort(t, 0)
	if err := previousListener.Close(); err != nil {
		t.Fatal(err)
	}
	app := &App{configDir: t.TempDir()}
	t.Cleanup(func() { app.ShutdownMCP(context.Background()) })
	settings := MCPSettings{Enabled: true, WorkshopAccess: true, Port: previousPort}
	initial, err := app.SetMCPSettings(settings)
	if err != nil || !initial.Running {
		t.Fatalf("unable to start MCP on old port: %+v err=%v", initial, err)
	}
	token, err := app.RotateMCPToken()
	if err != nil {
		t.Fatal(err)
	}
	active := app.mcpRuntime
	oldScope := active.scope
	oldDigest := app.mcpTokenDigest
	oldConfigPath := app.configPath
	oldData, err := os.ReadFile(oldConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	assertUnchanged := func(status MCPStatus) {
		t.Helper()
		if !status.Running || status.URL != initial.URL || status.Settings != settings || !status.HasToken ||
			app.mcpRuntime != active || oldScope.Err() != nil || app.mcpTokenDigest != oldDigest {
			t.Fatalf("failed port change modified active listener or authorization: %+v", status)
		}
		data, err := os.ReadFile(oldConfigPath)
		if err != nil || !bytes.Equal(oldData, data) {
			t.Fatalf("failed port change modified saved settings: %v", err)
		}
	}

	for _, invalidPort := range []int{-1, 65536} {
		status, err := app.SetMCPSettings(MCPSettings{Enabled: true, Port: invalidPort})
		if err == nil {
			t.Fatalf("accepted invalid port %d", invalidPort)
		}
		assertUnchanged(status)
	}
	status, err := app.SetMCPSettings(MCPSettings{Enabled: true, Port: nextPort})
	if err != nil || !strings.Contains(status.Error, strconv.Itoa(nextPort)) {
		t.Fatalf("missing recoverable conflict status: %+v err=%v", status, err)
	}
	assertUnchanged(status)
	if err := nextListener.Close(); err != nil {
		t.Fatal(err)
	}

	blockedSave := filepath.Join(app.configDir, "cannot-replace-directory")
	if err := os.Mkdir(blockedSave, 0755); err != nil {
		t.Fatal(err)
	}
	app.configPath = blockedSave
	status, err = app.SetMCPSettings(MCPSettings{Enabled: true, Port: nextPort})
	app.configPath = oldConfigPath
	if err == nil {
		t.Fatal("unexpected config save success")
	}
	assertUnchanged(status)
	released, _ := reserveMCPTestPort(t, nextPort)
	if err := released.Close(); err != nil {
		t.Fatal(err)
	}

	settings.Port = nextPort
	status, err = app.SetMCPSettings(settings)
	if err != nil || !status.Running || status.Settings != settings || status.Error != "" ||
		status.URL != mcpEndpointURL(mcpListenAddress(nextPort)) || app.mcpRuntime.handler != active.handler ||
		oldScope.Err() == nil || app.mcpTokenDigest != oldDigest {
		t.Fatalf("successful switch did not preserve access and retire old listener: %+v err=%v", status, err)
	}
	reserveMCPTestPort(t, previousPort)
	testMCPRuntimeHost(t, status.URL, token, mcpListenAddress(previousPort))
}

func testMCPRuntimeHost(t *testing.T, endpoint, token, wrongHost string) {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	for _, check := range []struct {
		host   string
		status int
	}{
		{"", http.StatusOK},
		{wrongHost, http.StatusForbidden},
	} {
		req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(mcpTestList))
		if err != nil {
			t.Fatal(err)
		}
		req.Header = newMCPTestRequest(mcpTestList).Header
		req.Header.Set("Authorization", "Bearer "+token)
		if check.host != "" {
			req.Host = check.host
		}
		resp, err := client.Do(req)
		if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.Errno(10013)) {
			// Restricted Windows test environments may allow listen but deny connects.
			t.Logf("local connection unavailable after verified listener lifecycle: %v", err)
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != check.status || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected response at active listener with Host %q: %s", req.Host, resp.Status)
		}
	}
}
