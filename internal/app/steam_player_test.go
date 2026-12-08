package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"vpk-manager/internal/network"

	"github.com/go-resty/resty/v2"
)

const steamPlayerFixtureID = "76561202255233021"

func TestNormalizeSteamPlayerID(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{steamPlayerFixtureID, steamPlayerFixtureID},
		{" STEAM_0:1:2147483646 ", steamPlayerFixtureID},
		{"steam_1:1:2147483646", steamPlayerFixtureID},
		{"[U:1:4294967293]", steamPlayerFixtureID},
		{"u:1:4294967293", steamPlayerFixtureID},
		{"STEAM_1:1:0", "76561197960265729"},
		{"[U:1:4294967295]", "76561202255233023"},
		{"STEAM_0:1:2147483647", "76561202255233023"},
		{"76561202255233023", "76561202255233023"},
		{"", ""},
		{"76561197960265728", ""},
		{"76561202255233024", ""},
		{"076561202255233021", ""},
		{"18446744073709551616", ""},
		{"[U:1:4294967296]", ""},
		{"U:1:0", ""},
		{"[U:1:1", ""},
		{"U:1:1]", ""},
		{"[G:1:1]", ""},
		{"[U:2:1]", ""},
		{"STEAM_2:1:0", ""},
		{"STEAM_1:0:0", ""},
		{"STEAM_1:2:42", ""},
		{"STEAM_1:0:2147483648", ""},
		{"STEAM_1:1:1:1", ""},
		{"U:1:+42", ""},
		{"https://steamcommunity.com/profiles/" + steamPlayerFixtureID, ""},
	}
	for _, tc := range tests {
		if got := normalizeSteamPlayerID(tc.input); got != tc.want {
			t.Errorf("normalizeSteamPlayerID(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestSteamPlayerLookupFollowsAPILine(t *testing.T) {
	const (
		primaryURL = "https://l4d2-workshop-api.laoyutang.cn/v1/steam/player?steamid64=" + steamPlayerFixtureID
		backupURL  = "https://lytvpk-backup.laoyutang.cn/v1/steam/player?steamid64=" + steamPlayerFixtureID
		timeout    = 12 * time.Second
	)

	preserveAPILineForTest(t)
	app := newConfigTestApp(t)
	var (
		calls       int
		lastRequest *http.Request
		redirectTo  string
	)
	baseClient := &http.Client{
		Timeout: 2 * time.Second,
		Transport: workshopRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			lastRequest = req
			resp := workshopJSONResponse(req, `{"status":"ok","player":{"steamid64":"`+steamPlayerFixtureID+`"}}`)
			if redirectTo != "" {
				resp.StatusCode = http.StatusTemporaryRedirect
				resp.Header.Set("Location", redirectTo)
			}
			return resp, nil
		}),
	}
	app.restyClient = resty.NewWithClient(baseClient)

	for _, tc := range []struct {
		name       string
		changeTo   network.APILine
		url        string
		redirectTo string
		wantStatus string
	}{
		{"default primary", "", primaryURL, "", "ok"},
		{"switch to backup", network.APILineBackup, backupURL, "", "ok"},
		{"backup redirects to primary", "", backupURL, primaryURL, "upstream_failure"},
		{"switch back to primary", network.APILinePrimary, primaryURL, "", "ok"},
		{"primary redirects to backup", "", primaryURL, backupURL, "upstream_failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.changeTo != "" {
				if err := app.SetAPILine(string(tc.changeTo)); err != nil {
					t.Fatal(err)
				}
			}
			redirectTo = tc.redirectTo
			priorCalls := calls
			started := time.Now()
			result := app.LookupSteamPlayer("[U:1:4294967293]")
			if calls != priorCalls+1 || result.Status != tc.wantStatus {
				t.Fatalf("expected one request with status %q: calls=%d result=%+v", tc.wantStatus, calls-priorCalls, result)
			}
			if lastRequest.Method != http.MethodGet || lastRequest.URL.String() != tc.url || lastRequest.Header.Get("Accept") != "application/json" {
				t.Fatalf("unexpected request: %s %s Accept=%q", lastRequest.Method, lastRequest.URL, lastRequest.Header.Get("Accept"))
			}
			deadline, ok := lastRequest.Context().Deadline()
			if !ok || deadline.Before(started.Add(timeout)) || deadline.After(time.Now().Add(timeout)) {
				t.Fatalf("unexpected deadline for selected line: %v (present=%v)", deadline, ok)
			}
		})
	}

	priorCalls := calls
	result := app.LookupSteamPlayer("invalid")
	if calls != priorCalls || result.Status != "invalid_steamid64" {
		t.Fatalf("invalid ID must fail locally: calls=%d result=%+v", calls-priorCalls, result)
	}
	if baseClient.Timeout != 2*time.Second || baseClient.CheckRedirect != nil {
		t.Fatal("player lookup changed the shared client")
	}
}

func TestSteamPlayerLookupKeepsPartialResultsAndZeroes(t *testing.T) {
	fixture := `{
	  "status":"game_stats_unavailable",
	  "player":{"steamid64":"` + steamPlayerFixtureID + `","nickname":"Fixture","avatar_url":"https://avatars.steamstatic.com/example.jpg"},
	  "game":{"playtime_seconds":0,"overview":{"games_played":0},"weapons":{"rifle_ak47":{"kills":0,"accuracy_percent":43.25,"headshot_rate_percent":0}}}
	}`
	app := &App{restyClient: resty.NewWithClient(&http.Client{
		Transport: workshopRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			return workshopJSONResponse(req, fixture), nil
		}),
	})}
	result := app.LookupSteamPlayer(steamPlayerFixtureID)
	if result.Status != "game_stats_unavailable" || result.Player == nil || result.Player.Nickname != "Fixture" ||
		result.Game == nil || result.Game.PlaytimeSeconds == nil || *result.Game.PlaytimeSeconds != 0 {
		t.Fatalf("lost public profile or partial game data: %+v", result)
	}
	if count, ok := result.Game.Overview["games_played"]; !ok || count != 0 {
		t.Fatalf("lost a known zero in overview: %+v", result.Game)
	}
	weapon, ok := result.Game.Weapons["rifle_ak47"]
	if !ok || weapon.Kills == nil || *weapon.Kills != 0 {
		t.Fatalf("lost a known zero in weapon stats: %+v", result.Game)
	}
	if weapon.Shots != nil {
		t.Fatal("missing shots should remain missing")
	}
	if weapon.AccuracyPercent == nil || *weapon.AccuracyPercent != 43.25 ||
		weapon.HeadshotRatePercent == nil || *weapon.HeadshotRatePercent != 0 {
		t.Fatalf("lost an explicit weapon percentage: %+v", weapon)
	}
}

func TestSteamPlayerLookupReturnsSafeStatusMessages(t *testing.T) {
	const sentinel = "private.invalid/original-response"
	tests := []struct {
		name       string
		code       int
		wireStatus string
		retry      string
		wantStatus string
		wantRetry  int
		wantPlayer bool
	}{
		{"ok", 200, "ok", "", "ok", 0, true},
		{"bad input", 400, "invalid_steamid64", "", "invalid_steamid64", 0, false},
		{"private", 403, "profile_private", "", "profile_private", 0, false},
		{"not found", 404, "player_not_found", "", "player_not_found", 0, false},
		{"unexpected 404", 404, "", "", "upstream_failure", 0, false},
		{"upstream limited", 429, "upstream_rate_limited", "17", "upstream_rate_limited", 17, true},
		{"relay limited", 429, "", sentinel, "upstream_rate_limited", 0, false},
		{"upstream failed with profile", 502, "upstream_failure", "", "upstream_failure", 0, true},
		{"service unavailable", 503, "service_unavailable", "5000", "service_unavailable", 3600, false},
		{"gateway timeout", 504, "", "", "request_timeout", 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := &App{restyClient: resty.NewWithClient(&http.Client{
				Transport: workshopRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					resp := workshopJSONResponse(req, `{"status":"`+tc.wireStatus+`","error":"`+sentinel+
						`","message":"`+sentinel+`","player":{"steamid64":"`+steamPlayerFixtureID+`"}}`)
					resp.StatusCode = tc.code
					resp.Header.Set("Retry-After", tc.retry)
					return resp, nil
				}),
			})}
			got := app.LookupSteamPlayer(steamPlayerFixtureID)
			if got.Status != tc.wantStatus || got.RetryAfterSeconds != tc.wantRetry || (got.Player != nil) != tc.wantPlayer {
				t.Fatalf("unexpected lookup result: %+v", got)
			}
			data, err := json.Marshal(got)
			if err != nil || (tc.code != 200 && got.Message == "") || strings.Contains(string(data), sentinel) {
				t.Fatalf("unsafe lookup response: %s, %v", data, err)
			}
		})
	}

	for _, tc := range []struct {
		err        error
		wantStatus string
	}{
		{errors.New(sentinel), "network_error"},
		{context.DeadlineExceeded, "request_timeout"},
	} {
		calls := 0
		app := &App{restyClient: resty.NewWithClient(&http.Client{
			Transport: workshopRoundTripFunc(func(*http.Request) (*http.Response, error) {
				calls++
				return nil, tc.err
			}),
		})}
		got := app.LookupSteamPlayer(steamPlayerFixtureID)
		if calls != 1 || got.Status != tc.wantStatus || strings.Contains(got.Message, sentinel) {
			t.Fatalf("unexpected transport failure: calls=%d result=%+v", calls, got)
		}
	}
}

func TestSteamPlayerLookupRejectsMismatchedProfile(t *testing.T) {
	app := &App{restyClient: resty.NewWithClient(&http.Client{
		Transport: workshopRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			return workshopJSONResponse(req, `{"status":"ok","player":{"steamid64":"76561202255233022"}}`), nil
		}),
	})}
	if got := app.LookupSteamPlayer(steamPlayerFixtureID); got.Status != "upstream_failure" || got.Player != nil {
		t.Fatalf("attached another player's profile: %+v", got)
	}
}
