package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"vpk-manager/internal/network"
)

// WorkshopBrowserService 处理创意工坊浏览相关的逻辑
// 这些方法直接挂载在 *App 上，供前端调用

var primaryWorkshopBaseURL = network.EndpointsForAPILine(network.APILinePrimary).WorkshopBaseURL

// WorkshopQueryOptions 前端传来的搜索参数
type WorkshopQueryOptions struct {
	Page       int      `json:"page"`
	SearchText string   `json:"search_text"`
	Sort       string   `json:"sort"` // relevance, trend, recent, top, subs
	Tags       []string `json:"tags"`
	FileType   string   `json:"filetype"`
}

// WorkshopPreviewItem 列表页专用的精简结构
type WorkshopPreviewItem struct {
	PublishedFileId  string `json:"publishedfileid"`
	Title            string `json:"title"`
	PreviewUrl       string `json:"preview_url"`
	ThumbnailURL     string `json:"thumbnail_url,omitempty"`
	ThumbnailLimited bool   `json:"thumbnail_limited,omitempty"`
	Author           string `json:"creator"` // 注意：Steam 有时返回的是 ID，可能需要二次查询用户名
	FileType         int    `json:"file_type"`
	Views            int    `json:"views"`
	Subscriptions    int    `json:"subscriptions"`
	Favorited        int    `json:"favorited"`
	Tags             []struct {
		Tag string `json:"tag"`
	} `json:"tags"`
}

const workshopListCoverByteThreshold = 8 << 20

type steamWorkshopListItem struct {
	WorkshopPreviewItem
	Views           *int            `json:"views"`
	Subscriptions   *int            `json:"subscriptions"`
	Favorited       *int            `json:"favorited"`
	PreviewFileSize json.RawMessage `json:"preview_file_size"`
}

// Steam can return a decimal string; tolerate integer numbers and malformed or
// absent metadata without rejecting the page. This is the cover, not the MOD file.
func workshopPreviewFileSize(raw json.RawMessage) uint64 {
	value := strings.TrimSpace(string(raw))
	if strings.HasPrefix(value, "\"") {
		if err := json.Unmarshal(raw, &value); err != nil {
			return 0
		}
	}
	size, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0
	}
	return size
}

// SteamMsgResponse 是 Steam API 的顶层包装
type SteamMsgResponse struct {
	Response struct {
		PublishedFileDetails []steamWorkshopListItem `json:"publishedfiledetails"`
		Total                int                     `json:"total"`
	} `json:"response"`
}

// WorkshopListResult 返回给前端的最终结构
type WorkshopListResult struct {
	Items []WorkshopPreviewItem `json:"items"`
	Total int                   `json:"total"`
}

// WorkshopPreviewImage 定义预览图结构
type WorkshopPreviewImage struct {
	PreviewUrl  string `json:"preview_url"`
	PreviewType int    `json:"preview_type"`
}

// WorkshopItemDetail 对应 GetPublishedFileDetails 的单个结果
type WorkshopItemDetail struct {
	PublishedFileId string                 `json:"publishedfileid"`
	Title           string                 `json:"title"`
	Creator         string                 `json:"creator"`
	Description     string                 `json:"description"`
	FileUrl         string                 `json:"file_url"`
	PreviewUrl      string                 `json:"preview_url"`
	Previews        []WorkshopPreviewImage `json:"previews"`
	FileType        int                    `json:"file_type"`
	FileSize        interface{}            `json:"file_size"`
	TimeCreated     interface{}            `json:"time_created"`
	TimeUpdated     interface{}            `json:"time_updated"`
	Subscriptions   interface{}            `json:"subscriptions"`
	Favorited       interface{}            `json:"favorited"`
	Views           interface{}            `json:"views"`
	Tags            []struct {
		Tag string `json:"tag"`
	} `json:"tags"`
	ChildItems []WorkshopPreviewItem `json:"child_items"`
	// RequiredItems 是普通物品的依赖项(必需物品)，仅完整详情(with_previews)时返回
	RequiredItems []WorkshopPreviewItem `json:"required_items"`
}

// Keep the original cover and Steam's authorization metadata out of the
// browser model. A missing cover_url identifies legacy responses.
type steamWorkshopDetail struct {
	WorkshopItemDetail
	CoverURL      json.RawMessage `json:"cover_url"`
	Result        json.RawMessage `json:"result"`
	ConsumerAppID json.RawMessage `json:"consumer_app_id"`
	Visibility    json.RawMessage `json:"visibility"`
	Banned        json.RawMessage `json:"banned"`
}

var errWorkshopItemNotFound = errors.New("item not found")

type workshopHTTPError struct {
	status     int
	retryAfter string
	cause      error
}

func (e *workshopHTTPError) Error() string { return e.cause.Error() }
func (e *workshopHTTPError) Unwrap() error { return e.cause }

func workshopStatusError(operation apiOperation, status int, retryAfter string) error {
	return &workshopHTTPError{status: status, retryAfter: retryAfter, cause: network.NewAPIStatusError(operation.line, status, retryAfter)}
}

type SteamDetailResponse struct {
	Response struct {
		PublishedFileDetails []steamWorkshopDetail `json:"publishedfiledetails"`
	} `json:"response"`
}

// ---------------------------------------------------
// 缓存与单例客户端
// ---------------------------------------------------

type WorkshopCacheItem struct {
	Data      interface{}
	ExpiresAt time.Time
}

var workshopCache sync.Map

func clearWorkshopAPICache() {
	workshopCache.Range(func(key, _ interface{}) bool {
		workshopCache.Delete(key)
		return true
	})
}

func getWorkshopCache(key string) (interface{}, bool) {
	val, ok := workshopCache.Load(key)
	if !ok {
		return nil, false
	}
	item := val.(WorkshopCacheItem)
	if time.Now().After(item.ExpiresAt) {
		workshopCache.Delete(key)
		return nil, false
	}
	return item.Data, true
}

func setWorkshopCache(key string, data interface{}) {
	workshopCache.Store(key, WorkshopCacheItem{
		Data:      data,
		ExpiresAt: time.Now().Add(1 * time.Hour),
	})
}

// A completed request may still belong to the line selected before a switch.
// Hold the read lock through Store so switching can clear every old entry.
func (a *App) cacheWorkshopAPIResult(operation apiOperation, key string, data interface{}) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	// A transport may still deliver a result after a query was superseded.
	if (operation.ctx != nil && operation.ctx.Err() != nil) ||
		a.workshopLineLocked() != operation.line || a.apiGeneration != operation.generation {
		return
	}
	setWorkshopCache(key, data)
}

// FetchWorkshopList 获取创意工坊列表
func (a *App) FetchWorkshopList(opts WorkshopQueryOptions) (WorkshopListResult, error) {
	return a.fetchWorkshopListWithOperation(a.captureAPIOperation(), opts)
}

func (a *App) fetchWorkshopListWithOperation(operation apiOperation, opts WorkshopQueryOptions) (WorkshopListResult, error) {
	rows, err := a.fetchWorkshopListRawWithOperation(operation, opts)
	if err != nil {
		return WorkshopListResult{}, err
	}
	result := WorkshopListResult{Total: rows.Response.Total}
	if rows.Response.PublishedFileDetails != nil {
		result.Items = make([]WorkshopPreviewItem, len(rows.Response.PublishedFileDetails))
	}
	proxyEnabled := a.GetWorkshopProxyConfig().Enabled
	preferredIP := !proxyEnabled && a.GetWorkshopPreferredIP()
	for i, row := range rows.Response.PublishedFileDetails {
		item := row.WorkshopPreviewItem
		if row.Views != nil {
			item.Views = *row.Views
		}
		if row.Subscriptions != nil {
			item.Subscriptions = *row.Subscriptions
		}
		if row.Favorited != nil {
			item.Favorited = *row.Favorited
		}
		item.ThumbnailLimited = workshopPreviewFileSize(row.PreviewFileSize) > workshopListCoverByteThreshold
		item.ThumbnailURL = ""
		if item.ThumbnailLimited && a.proxyServer != nil {
			item.ThumbnailURL = a.proxyServer.WorkshopThumbnailURL(item.PreviewUrl, preferredIP)
		}
		if proxyEnabled || preferredIP {
			item.PreviewUrl = a.processWorkshopImage(item.PreviewUrl, proxyEnabled)
		}
		result.Items[i] = item
	}
	return result, nil
}

func (a *App) fetchWorkshopListRawWithOperation(operation apiOperation, opts WorkshopQueryOptions) (*SteamMsgResponse, error) {
	// 1. 检查缓存
	// 使用 opts 的 JSON 字符串作为 Key
	ctxKeyBytes, _ := json.Marshal(opts)
	cacheKey := operation.cachePrefix() + "list:" + string(ctxKeyBytes)

	if val, ok := getWorkshopCache(cacheKey); ok {
		if res, ok := val.(*SteamMsgResponse); ok {
			fmt.Println("[Workshop] Hit Cache for List")
			return res, nil
		}
	}

	client := operation.clients.browser

	req := client.R().
		SetContext(operation.ctx).
		SetQueryParam("page", strconv.Itoa(opts.Page)).
		SetQueryParam("q", opts.SearchText).
		SetQueryParam("sort", opts.Sort).
		SetResult(&SteamMsgResponse{})

	if len(opts.Tags) > 0 {
		req.SetQueryParam("tags", strings.Join(opts.Tags, ","))
	}
	if opts.FileType != "" {
		req.SetQueryParam("filetype", opts.FileType)
	}

	resp, err := req.Get(operation.endpoints.WorkshopBaseURL + "/list")

	if err != nil {
		return nil, operation.requestError(err)
	}

	if resp.StatusCode() != http.StatusOK {
		return nil, workshopStatusError(operation, resp.StatusCode(), resp.Header().Get("Retry-After"))
	}

	result := resp.Result().(*SteamMsgResponse)

	a.cacheWorkshopAPIResult(operation, cacheKey, result)
	return result, nil
}

// FetchWorkshopDetail 获取单个MOD详情（详情页需要图集，走完整模式）
func (a *App) FetchWorkshopDetail(id string) (WorkshopItemDetail, error) {
	item, err := a.fetchWorkshopDetailRaw(id, false, true)
	if err != nil {
		return WorkshopItemDetail{}, err
	}
	return a.processWorkshopDetailImages(item), nil
}

// fetchWorkshopDetailRaw 获取未经过本地图片代理处理的工坊详情。
// forceRefresh 为 true 时跳过进程内缓存，但请求成功后仍会刷新缓存。
// withPreviews 为 false 时走服务端默认的轻量模式（不查询多图预览，省一次 Steam API 调用），
// 两种模式使用独立缓存键，避免互相覆盖。
func (a *App) fetchWorkshopDetailRaw(id string, forceRefresh bool, withPreviews bool) (WorkshopItemDetail, error) {
	return a.fetchWorkshopDetailRawWithOperation(a.captureAPIOperation(), id, forceRefresh, withPreviews)
}

func (a *App) fetchWorkshopDetailRawWithOperation(operation apiOperation, id string, forceRefresh bool, withPreviews bool) (WorkshopItemDetail, error) {
	source, err := a.fetchWorkshopDetailSourceWithOperation(operation, id, forceRefresh, withPreviews)
	return source.WorkshopItemDetail, err
}

func (a *App) fetchWorkshopDetailSourceWithOperation(operation apiOperation, id string, forceRefresh bool, withPreviews bool) (steamWorkshopDetail, error) {
	cacheKey := operation.cachePrefix() + "detail:raw:" + id
	if withPreviews {
		cacheKey = operation.cachePrefix() + "detail:raw:previews:" + id
	}
	if !forceRefresh {
		if val, ok := getWorkshopCache(cacheKey); ok {
			if res, ok := val.(steamWorkshopDetail); ok {
				fmt.Println("[Workshop] Hit Cache for Detail:", id)
				return res, nil
			}
		}
	}

	client := operation.clients.browser

	req := client.R().
		SetContext(operation.ctx).
		SetQueryParam("id", id).
		SetResult(&SteamDetailResponse{})

	if withPreviews {
		req.SetQueryParam("with_previews", "1")
	}

	resp, err := req.Get(operation.endpoints.WorkshopBaseURL + "/detail")
	if err != nil {
		return steamWorkshopDetail{}, operation.requestError(err)
	}

	if resp.StatusCode() != http.StatusOK {
		return steamWorkshopDetail{}, workshopStatusError(operation, resp.StatusCode(), resp.Header().Get("Retry-After"))
	}

	result := resp.Result().(*SteamDetailResponse)
	if len(result.Response.PublishedFileDetails) == 0 {
		return steamWorkshopDetail{}, errWorkshopItemNotFound
	}

	item := result.Response.PublishedFileDetails[0]

	a.cacheWorkshopAPIResult(operation, cacheKey, item)

	return item, nil
}

func (a *App) processWorkshopDetailImages(item WorkshopItemDetail) WorkshopItemDetail {
	proxyEnabled := a.GetWorkshopProxyConfig().Enabled
	if !proxyEnabled && !a.GetWorkshopPreferredIP() {
		return item
	}

	// 复制切片，避免修改缓存中的原始 URL。
	item.Previews = append([]WorkshopPreviewImage(nil), item.Previews...)
	item.ChildItems = append([]WorkshopPreviewItem(nil), item.ChildItems...)
	item.RequiredItems = append([]WorkshopPreviewItem(nil), item.RequiredItems...)
	item.PreviewUrl = a.processWorkshopImage(item.PreviewUrl, proxyEnabled)
	for i := range item.Previews {
		item.Previews[i].PreviewUrl = a.processWorkshopImage(item.Previews[i].PreviewUrl, proxyEnabled)
	}
	for _, entries := range [][]WorkshopPreviewItem{item.ChildItems, item.RequiredItems} {
		for i := range entries {
			entries[i].PreviewUrl = a.processWorkshopImage(entries[i].PreviewUrl, proxyEnabled)
			entries[i].ThumbnailURL = ""
			entries[i].ThumbnailLimited = false
		}
	}
	return item
}

// GetWorkshopImageBaseURL returns a per-session local prefix for the WebView.
func (a *App) GetWorkshopImageBaseURL() string {
	return a.proxyServer.WorkshopImageBaseURL()
}

func (a *App) processWorkshopImage(source string, proxyEnabled bool) string {
	if a.GetWorkshopImageBaseURL() == "" {
		if proxyEnabled {
			return ""
		}
		return source
	}
	return a.proxyServer.GetProxyUrl(source)
}
