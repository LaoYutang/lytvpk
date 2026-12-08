package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"vpk-manager/internal/network"
)

const (
	steamPlayerLookupPath     = "/v1/steam/player"
	steamPlayerMaxResponse    = 128 << 10
	steamIndividualIDBase     = uint64(76561197960265728)
	steamIndividualAccountMax = 1<<32 - 1
)

// SteamPlayerProfile 包含 Steam 公开的基础资料。
type SteamPlayerProfile struct {
	SteamID64 string `json:"steamid64"`
	Nickname  string `json:"nickname,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// SteamPlayerWeaponStats 保留接口直接提供的计数与百分比。
type SteamPlayerWeaponStats struct {
	Shots               *int64   `json:"shots,omitempty"`
	Hits                *int64   `json:"hits,omitempty"`
	Kills               *int64   `json:"kills,omitempty"`
	Headshots           *int64   `json:"headshots,omitempty"`
	Damage              *int64   `json:"damage,omitempty"`
	AccuracyPercent     *float64 `json:"accuracy_percent,omitempty"`
	HeadshotRatePercent *float64 `json:"headshot_rate_percent,omitempty"`
}

// SteamPlayerGameStats 保留接口返回的计数及字段缺省状态。
type SteamPlayerGameStats struct {
	PlaytimeSeconds *int64                            `json:"playtime_seconds,omitempty"`
	Overview        map[string]int64                  `json:"overview,omitempty"`
	Weapons         map[string]SteamPlayerWeaponStats `json:"weapons,omitempty"`
}

// SteamPlayerLookupResult 是玩家查询的资料、统计和可展示状态。
type SteamPlayerLookupResult struct {
	Status            string                `json:"status"`
	Message           string                `json:"message,omitempty"`
	RetryAfterSeconds int                   `json:"retry_after_seconds,omitempty"`
	Player            *SteamPlayerProfile   `json:"player,omitempty"`
	Game              *SteamPlayerGameStats `json:"game,omitempty"`
}

// LookupSteamPlayer 通过 Relay 查询 Steam 公开资料及《求生之路 2》统计。
func (a *App) LookupSteamPlayer(input string) SteamPlayerLookupResult {
	steamID := normalizeSteamPlayerID(input)
	if steamID == "" {
		return invalidSteamPlayerID()
	}

	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	client := *http.DefaultClient
	if a.restyClient != nil {
		client = *a.restyClient.GetClient()
	}
	client.Timeout = network.APIRequestTimeout(network.APILineBackup, 0)
	client.CheckRedirect = stopAPIRedirect

	// 玩家接口固定走 Relay，独立于创意工坊的线路设置。
	baseURL := network.EndpointsForAPILine(network.APILineBackup).WorkshopBaseURL
	query := url.Values{"steamid64": {steamID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+steamPlayerLookupPath+"?"+query.Encode(), nil)
	if err != nil {
		return steamPlayerRequestFailure(err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return steamPlayerRequestFailure(err)
	}
	defer resp.Body.Close()

	return readSteamPlayerResult(resp, steamID)
}

func normalizeSteamPlayerID(input string) string {
	input = strings.ToUpper(strings.TrimSpace(input))
	if len(input) > 32 {
		return ""
	}

	var accountID uint64
	switch {
	case strings.HasPrefix(input, "STEAM_0:"), strings.HasPrefix(input, "STEAM_1:"):
		odd, half, ok := strings.Cut(input[len("STEAM_0:"):], ":")
		if !ok || (odd != "0" && odd != "1") {
			return ""
		}
		value, err := strconv.ParseUint(half, 10, 31)
		if err != nil {
			return ""
		}
		accountID = value*2 + uint64(odd[0]-'0')
	case strings.HasPrefix(input, "U:1:"), strings.HasPrefix(input, "[U:1:"):
		if strings.HasPrefix(input, "[") {
			var ok bool
			input, ok = strings.CutSuffix(input[1:], "]")
			if !ok {
				return ""
			}
		}
		value, err := strconv.ParseUint(input[len("U:1:"):], 10, 32)
		if err != nil {
			return ""
		}
		accountID = value
	default:
		value, err := strconv.ParseUint(input, 10, 64)
		if len(input) != 17 || err != nil || value <= steamIndividualIDBase || value > steamIndividualIDBase+steamIndividualAccountMax {
			return ""
		}
		return input
	}

	if accountID == 0 {
		return ""
	}
	return strconv.FormatUint(steamIndividualIDBase+accountID, 10)
}

func invalidSteamPlayerID() SteamPlayerLookupResult {
	return SteamPlayerLookupResult{
		Status:  "invalid_steamid64",
		Message: "请输入有效的 SteamID64、Steam2 或 Steam3 ID。",
	}
}

func steamPlayerRequestFailure(err error) SteamPlayerLookupResult {
	var networkError net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &networkError) && networkError.Timeout()) {
		return SteamPlayerLookupResult{Status: "request_timeout", Message: "玩家查询超时，请稍后重试。"}
	}
	return SteamPlayerLookupResult{Status: "network_error", Message: "无法连接玩家查询服务，请检查网络后重试。"}
}

func readSteamPlayerResult(resp *http.Response, steamID string) SteamPlayerLookupResult {
	// 仅接收需要的字段。上游错误正文与原始响应头都不返回给界面。
	var payload struct {
		Status string                `json:"status"`
		Player *SteamPlayerProfile   `json:"player"`
		Game   *SteamPlayerGameStats `json:"game"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, steamPlayerMaxResponse+1))
	if err != nil {
		return steamPlayerRequestFailure(err)
	}
	if len(body) > steamPlayerMaxResponse || json.Unmarshal(body, &payload) != nil {
		payload.Status, payload.Player, payload.Game = "", nil, nil
	}

	result := steamPlayerHTTPResult(resp.StatusCode, payload.Status, resp.Header.Get("Retry-After"))
	hasMatchingPlayer := payload.Player != nil && payload.Player.SteamID64 == steamID
	switch result.Status {
	case "ok", "game_stats_unavailable":
		if !hasMatchingPlayer {
			return steamPlayerUpstreamFailure()
		}
	case "upstream_failure", "upstream_rate_limited":
		if payload.Status != result.Status || !hasMatchingPlayer {
			return result
		}
	default:
		return result
	}
	result.Player = payload.Player
	result.Game = payload.Game
	return result
}

func steamPlayerHTTPResult(code int, status, retryAfter string) SteamPlayerLookupResult {
	switch code {
	case http.StatusOK:
		switch status {
		case "ok":
			return SteamPlayerLookupResult{Status: "ok"}
		case "game_stats_unavailable":
			return SteamPlayerLookupResult{Status: status, Message: "部分或全部《求生之路 2》统计暂不可用。"}
		}
	case http.StatusBadRequest:
		if status == "invalid_steamid64" {
			return invalidSteamPlayerID()
		}
	case http.StatusForbidden:
		if status == "profile_private" {
			return SteamPlayerLookupResult{Status: status, Message: "此玩家的 Steam 资料未公开。"}
		}
	case http.StatusNotFound:
		if status == "player_not_found" {
			return SteamPlayerLookupResult{Status: status, Message: "未找到该玩家，请检查 Steam ID。"}
		}
	case http.StatusTooManyRequests:
		result := SteamPlayerLookupResult{Status: "upstream_rate_limited", Message: "玩家查询过于频繁，请稍后重试。"}
		if seconds := steamPlayerRetrySeconds(retryAfter); seconds > 0 {
			result.RetryAfterSeconds = seconds
			result.Message = fmt.Sprintf("玩家查询过于频繁，请至少等待 %d 秒后重试。", seconds)
		}
		return result
	case http.StatusServiceUnavailable:
		return SteamPlayerLookupResult{
			Status:            "service_unavailable",
			Message:           "玩家查询服务暂不可用，请稍后重试。",
			RetryAfterSeconds: steamPlayerRetrySeconds(retryAfter),
		}
	case http.StatusGatewayTimeout:
		return SteamPlayerLookupResult{Status: "request_timeout", Message: "玩家查询超时，请稍后重试。"}
	}
	return steamPlayerUpstreamFailure()
}

func steamPlayerUpstreamFailure() SteamPlayerLookupResult {
	return SteamPlayerLookupResult{Status: "upstream_failure", Message: "暂时无法获取 Steam 玩家信息，请稍后重试。"}
}

func steamPlayerRetrySeconds(value string) int {
	value = strings.TrimSpace(value)
	const maxRetrySeconds = 3600
	if seconds, err := strconv.ParseUint(value, 10, 64); err == nil {
		return int(max(1, min(seconds, maxRetrySeconds)))
	}
	deadline, err := http.ParseTime(value)
	if err != nil {
		return 0
	}
	delay := time.Until(deadline)
	if delay <= 0 {
		return 0
	}
	return int(min((delay-1)/time.Second+1, maxRetrySeconds))
}
