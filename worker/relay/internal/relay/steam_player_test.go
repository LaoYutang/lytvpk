package relay

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const playerTestPath = "/v1/steam/player"

func TestRelaySteamPlayerForwardsBridgeResponses(t *testing.T) {
	tests := []struct {
		name, steamID, body, retryAfter string
		status                          int
	}{
		{"success", "76561197960265729", `{"status":"ok","player":{"steamid64":"76561197960265729"}}`, "", 200},
		{"partial", "76561202255233023", `{"status":"game_stats_unavailable"}`, "", 200},
		{"invalid", "76561197960265729", `{"status":"invalid_steamid64"}`, "", 400},
		{"private", "76561197960265729", `{"status":"profile_private"}`, "", 403},
		{"missing", "76561197960265729", `{"status":"player_not_found"}`, "", 404},
		{"limited", "76561197960265729", `{"status":"upstream_rate_limited"}`, "17", 429},
		{"upstream-failure", "76561197960265729", `{"status":"upstream_failure"}`, "", 502},
		{"service-unavailable", "76561197960265729", `{"status":"service_unavailable"}`, "", 503},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			query := "steamid64=" + tc.steamID
			fixture := newLocalRelayFixture(t, nil, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != playerTestPath || r.URL.RawQuery != query {
					t.Errorf("unexpected Bridge request: %s %s", r.Method, r.URL)
				}
				for _, header := range clientOnlyTestHeaders {
					if r.Header.Get(header) != "" {
						t.Errorf("forwarded client header %s", header)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "public, max-age=600")
				if tc.retryAfter != "" {
					w.Header().Set("Retry-After", tc.retryAfter)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			ingress := httptest.NewServer(fixture.server)
			t.Cleanup(ingress.Close)
			req, err := http.NewRequest(http.MethodGet, ingress.URL+playerTestPath+"?"+query, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, header := range clientOnlyTestHeaders {
				req.Header.Set(header, "client-only")
			}
			req.Header.Set("Connection", "X-Test-Hop")
			response, err := ingress.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != tc.status || string(body) != tc.body {
				t.Fatalf("response = %d %q, want %d %q", response.StatusCode, body, tc.status, tc.body)
			}
			if response.Header.Get("Content-Type") != "application/json" || response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("Retry-After") != tc.retryAfter {
				t.Errorf("unexpected response headers: %v", response.Header)
			}
			if !strings.Contains(response.Header.Get("Access-Control-Expose-Headers"), "Retry-After") {
				t.Error("Retry-After is not exposed to clients")
			}
			fixture.wantHosts(t, testBridgeHost)
		})
	}
}

func TestRelaySteamPlayerDoesNotRetryUnavailableBridge(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
	}{
		{"connection-failure", errors.New("connection refused"), http.StatusBadGateway},
		{"timeout", context.DeadlineExceeded, http.StatusGatewayTimeout},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := newTestRelay(t, nil, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Host != testBridgeHost {
					t.Errorf("unexpected fallback host: %s", r.URL.Host)
				}
				return nil, tc.err
			})
			response := serveRelay(server, relayRequest(http.MethodGet, playerTestPath+"?steamid64=76561197960265729", "", ""))
			if calls != 1 || response.Code != tc.status {
				t.Errorf("upstream calls = %d, response = %d, want 1 call and %d", calls, response.Code, tc.status)
			}
		})
	}
}

func TestRelaySteamPlayerRejectsRequestsBeforeUpstream(t *testing.T) {
	const validQuery = "?steamid64=76561197960265729"
	tests := []struct {
		name, method, target, body string
		status                     int
	}{
		{"missing-id", "GET", playerTestPath, "", 400},
		{"empty-id", "GET", playerTestPath + "?steamid64=", "", 400},
		{"short-id", "GET", playerTestPath + "?steamid64=7656119796026572", "", 400},
		{"non-digit-id", "GET", playerTestPath + "?steamid64=7656119796026574x", "", 400},
		{"low-id", "GET", playerTestPath + "?steamid64=76561197960265728", "", 400},
		{"high-id", "GET", playerTestPath + "?steamid64=76561202255233024", "", 400},
		{"duplicate-id", "GET", playerTestPath + validQuery + "&steamid64=76561197960265729", "", 400},
		{"caller-app-id", "GET", playerTestPath + validQuery + "&appid=550", "", 400},
		{"caller-upstream", "GET", playerTestPath + validQuery + "&url=https%3A%2F%2Fexample.invalid", "", 400},
		{"invalid-query-encoding", "GET", playerTestPath + validQuery + "&extra=%ZZ", "", 400},
		{"encoded-path", "GET", "/v1/steam/%70layer" + validQuery, "", 400},
		{"absolute-target", "GET", "https://example.invalid" + playerTestPath + validQuery, "", 400},
		{"other-path", "GET", "/v1/steam/players" + validQuery, "", 404},
		{"trailing-slash", "GET", playerTestPath + "/" + validQuery, "", 404},
		{"head-method", "HEAD", playerTestPath + validQuery, "", 405},
		{"post-method", "POST", playerTestPath + validQuery, "", 405},
		{"get-with-body", "GET", playerTestPath + validQuery, "unexpected", 400},
	}
	fixture := newLocalRelayFixture(t, nil, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unexpected upstream call", http.StatusInternalServerError)
	})
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			response := serveRelay(fixture.server, relayRequest(tc.method, tc.target, tc.body, ""))
			if response.Code != tc.status || response.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("response = %d %v %q, want status %d and no-store", response.Code, response.Header(), response.Body, tc.status)
			}
			if tc.status == http.StatusMethodNotAllowed && response.Header().Get("Allow") != "GET, OPTIONS" {
				t.Errorf("Allow = %q", response.Header().Get("Allow"))
			}
		})
	}
	request := relayRequest(http.MethodOptions, playerTestPath, "", "")
	request.Header.Set("Access-Control-Request-Method", http.MethodGet)
	response := serveRelay(fixture.server, request)
	if response.Code != http.StatusNoContent || response.Header().Get("Access-Control-Allow-Methods") != "GET, OPTIONS" {
		t.Errorf("preflight = %d %v", response.Code, response.Header())
	}
	fixture.wantHosts(t)
}

func TestRelaySteamPlayerSharesLimiterAndUsesFixedStatsLabel(t *testing.T) {
	tests := []struct {
		name, playerPeer string
		configure        func(*Config)
	}{
		{"per-client", "198.51.100.1:4321", func(config *Config) { config.PerClientBurst = 1 }},
		{"global", "198.51.100.2:1234", func(config *Config) { config.GlobalBurst = 1 }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newLocalRelayFixture(t, tc.configure, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, testListResult)
			})
			fixture.server.now = func() time.Time { return time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC) }
			if response := serveRelay(fixture.server, relayRequest(http.MethodGet, "/list", "", "198.51.100.1:1234")); response.Code != http.StatusOK {
				t.Fatalf("list response = %d %q", response.Code, response.Body)
			}
			response := serveRelay(fixture.server, relayRequest(http.MethodGet, playerTestPath+"?steamid64=76561197960265729", "", tc.playerPeer))
			if response.Code != http.StatusTooManyRequests || response.Header().Get("Retry-After") == "" || response.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("limited player response = %d %v %q", response.Code, response.Header(), response.Body)
			}
			fixture.wantHosts(t, testBridgeHost)
			routes := fixture.server.stats.snapshot().(statsSnapshot).Routes
			if len(routes) != 2 || routes["list"] != 1 || routes["steam_player"] != 1 {
				t.Errorf("route counts = %v", routes)
			}
		})
	}
}
