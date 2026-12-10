package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	handler := newMCPHandler(func(s *mcp.Server) {
		s.AddTool(&mcp.Tool{Name: "workshop_probe", InputSchema: map[string]any{"type": "object"}}, tool)
	})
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
	started := make(chan struct{})
	canceled := make(chan struct{})
	app, handler := newMCPTestServer(t, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "late result"}}}, nil
	})
	if _, err := app.SetMCPSettings(MCPSettings{Enabled: true, WorkshopAccess: true}); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(response, newMCPTestRequest(mcpTestCall))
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
	if _, err := app.SetMCPSettings(MCPSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	wait(canceled, "revocation did not cancel the SDK tool context")
	wait(done, "revocation did not release the HTTP request")
	if response.Code != http.StatusForbidden || strings.Contains(response.Body.String(), "late result") {
		t.Fatalf("late result was not suppressed, HTTP %d: %s", response.Code, response.Body.String())
	}
}

func TestMCPSettingsPersistOnlyTokenDigest(t *testing.T) {
	replaceWorkshopIPSelectorForTest(t)
	dir := t.TempDir()
	app := &App{configDir: dir}
	if status := app.GetMCPStatus(); status.Running || status.Settings.Enabled || status.Settings.WorkshopAccess || status.HasToken || status.Settings.Port != mcpDefaultPort {
		t.Fatalf("unexpected default status: %+v", status)
	}
	if _, err := app.SetMCPSettings(MCPSettings{WorkshopAccess: true}); err != nil {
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
	if status := reloaded.GetMCPStatus(); !status.Settings.WorkshopAccess || !status.HasToken || status.Settings.Enabled {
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
	if err := json.Unmarshal(data, &config); err != nil || config.MigrationVersion != 9 || config.MCPSettings != expected {
		t.Fatalf("V8 MCP settings not migrated: version=%d settings=%+v err=%v", config.MigrationVersion, config.MCPSettings, err)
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
