package app

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"vpk-manager/internal/network"
)

func proxyFixtureApp(t *testing.T) *App {
	t.Helper()
	previous := network.GlobalIPSelector
	network.GlobalIPSelector = &network.IPSelector{}
	clearWorkshopAPICache()
	t.Cleanup(func() { network.GlobalIPSelector = previous; clearWorkshopAPICache() })
	a := newConfigTestApp(t)
	a.loadConfig()
	return a
}

func TestWorkshopProxySwitchAndRestore(t *testing.T) {
	a := proxyFixtureApp(t)
	def := a.GetWorkshopProxyConfig()
	if def.Enabled || def.Type != "http" || def.Host != "" || def.Port != 0 {
		t.Fatalf("unexpected defaults %+v", def)
	}
	if err := a.SetAPILine("backup"); err != nil {
		t.Fatal(err)
	}
	dns := WorkshopDNSConfig{Mode: "custom", CustomAddress: "192.0.2.1"}
	if err := a.SetWorkshopDNSConfig(dns); err != nil {
		t.Fatal(err)
	}
	ip := WorkshopIPSettings{Enabled: true, FixedIP: "192.0.2.2", Operator: "电信"}
	if err := a.SetWorkshopIPSettings(ip); err != nil {
		t.Fatal(err)
	}
	old := a.captureAPIOperation()
	stale := a.GetAppConfig()
	cfg := network.WorkshopProxyConfig{Enabled: true, Type: "socks5", Host: "localhost", Port: 1080}
	if err := a.SetWorkshopProxyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	now := a.captureAPIOperation()
	if now.line != network.APILinePrimary || now.endpoints.ParseURL != network.EndpointsForAPILine(network.APILinePrimary).ParseURL || !now.clients.proxied || now.clients.parser.Transport != now.clients.browser.GetClient().Transport {
		t.Fatal("workshop activity did not use proxied primary")
	}
	if old.clients.proxied || old.clients.transport.Proxy != nil || old.cachePrefix() == now.cachePrefix() {
		t.Fatal("old client or cache changed in place")
	}
	if a.GetAPILine() != "backup" || now.mapLine != network.APILineBackup || now.endpoints.MapBaseURL != old.endpoints.MapBaseURL || now.mapClient.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("other services changed route")
	}
	if a.GetCurrentBestIP() != "" || a.GetCurrentBestIPOption().IP != "" || len(a.GetWorkshopIPOptions()) != 0 || a.ReselectWorkshopIP() == nil {
		t.Fatal("IP selector still active")
	}
	a.cacheWorkshopAPIResult(old, "stale", "bad")
	a.cacheWorkshopAPIResult(now, "fresh", "good")
	_, staleHit := getWorkshopCache("stale")
	fresh, _ := getWorkshopCache("fresh")
	if staleHit || fresh != "good" {
		t.Fatal("wrong route wrote cache")
	}
	if err := a.SaveAppConfig(stale); err != nil {
		t.Fatal(err)
	}
	if err := a.writeConfigFile(stale); err != nil {
		t.Fatal(err)
	}
	restarted := newConfigTestApp(t)
	restarted.configDir, restarted.configPath = a.configDir, a.configPath
	restarted.loadConfig()
	if restarted.GetWorkshopProxyConfig() != cfg || !restarted.captureAPIOperation().clients.proxied || restarted.GetWorkshopIPSettings() != ip || restarted.GetWorkshopDNSConfig() != dns || restarted.GetAPILine() != "backup" {
		t.Fatal("settings lost on restart or stale write")
	}
	cfg.Enabled = false
	if err := restarted.SetWorkshopProxyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	restored := restarted.captureAPIOperation()
	if restored.line != network.APILineBackup || restored.clients.transport.Proxy != nil || restarted.GetCurrentBestIP() != ip.FixedIP || restarted.GetWorkshopIPSettings() != ip || restarted.GetWorkshopDNSConfig() != dns || restarted.GetWorkshopProxyConfig() != cfg {
		t.Fatal("disable did not restore saved network choices")
	}
}

func TestWorkshopProxyDraftAndAPIFailure(t *testing.T) {
	a := proxyFixtureApp(t)
	if err := a.SetAPILine("backup"); err != nil {
		t.Fatal(err)
	}
	previous := a.captureAPIOperation()
	cfgFile, err := os.ReadFile(a.configPath)
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "l4d2-workshop-api.laoyutang.cn:443" {
			t.Errorf("unexpected destination %q", r.Host)
		}
		hits.Add(1)
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer server.Close()
	cfg := network.WorkshopProxyConfig{Type: "http", Host: "127.0.0.1", Port: server.Listener.Addr().(*net.TCPAddr).Port}
	if _, err := a.TestWorkshopProxy(cfg); err == nil || !strings.Contains(err.Error(), "身份验证") {
		t.Fatalf("draft test: %v", err)
	}
	data, err := os.ReadFile(a.configPath)
	if err != nil || string(cfgFile) != string(data) || a.captureAPIOperation().clients != previous.clients || a.GetWorkshopProxyConfig().Enabled {
		t.Fatal("draft affected active route or file")
	}
	cfg.Enabled = true
	if err := a.SetWorkshopProxyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	op := a.captureAPIOperation()
	tests := []func() error{
		func() error {
			_, e := a.FetchWorkshopList(WorkshopQueryOptions{Page: 1, Sort: "trend", SearchText: "sensitive-query"})
			return e
		},
		func() error { _, e := a.FetchWorkshopDetail("123456"); return e },
		func() error { _, e := a.fetchWorkshopDetailsWithOperation(op, "[123456]"); return e },
		func() error { _, e := fetchWorkshopUpdates(op, []string{"123456"}); return e },
	}
	for i, request := range tests {
		if err := request(); err == nil || !strings.Contains(err.Error(), "身份验证") || strings.Contains(err.Error(), "sensitive-query") || strings.Contains(err.Error(), "备用线路") {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if hits.Load() != int32(len(tests)+1) {
		t.Fatalf("unexpected retries or proxy bypass: %d", hits.Load())
	}
	a.configPath = filepath.Join(a.configDir, "blocked")
	if err := os.Mkdir(a.configPath, 0755); err != nil {
		t.Fatal(err)
	}
	cfg.Enabled = false
	if a.SetWorkshopProxyConfig(cfg) == nil || a.captureAPIOperation().clients != op.clients || !a.GetWorkshopProxyConfig().Enabled {
		t.Fatal("failed save changed route")
	}
}

func TestWorkshopProxyRejectsLocalServicesAndCorruptFields(t *testing.T) {
	a := proxyFixtureApp(t)
	a.mcpSettings = MCPSettings{Enabled: true, Port: 12345}
	for _, port := range []int{SingletonPort, 12345} {
		p := network.WorkshopProxyConfig{Enabled: true, Type: "http", Host: "::1", Port: port}
		if a.SetWorkshopProxyConfig(p) == nil {
			t.Fatal("accepted own port")
		}
	}
	for _, field := range []string{`{"enabled":true,"host":"user:secret@proxy","port":1080,"type":"http"}`, `{"enabled":true,"port":"bad"}`} {
		if err := os.WriteFile(a.configPath, []byte(`{"theme":"dark","migrationVersion":12,"workshopProxy":`+field+`}`), 0600); err != nil {
			t.Fatal(err)
		}
		a.loadConfig()
		cfg := a.GetAppConfig()
		raw, _ := json.Marshal(cfg)
		if cfg.Theme != "dark" || !cfg.WorkshopProxy.Enabled || strings.Contains(string(raw), "secret") {
			t.Fatal("malformed proxy reset settings or retained credentials")
		}
		op := a.captureAPIOperation()
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, op.endpoints.ParseURL, nil)
		if _, err := op.clients.transport.Proxy(req); err == nil {
			t.Fatal("bad active config allowed direct requests")
		}
		if err := a.SetWorkshopProxyConfig(network.WorkshopProxyConfig{}); err != nil {
			t.Fatal(err)
		}
	}
}
