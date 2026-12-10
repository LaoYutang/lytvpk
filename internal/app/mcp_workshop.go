package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"vpk-manager/internal/network"
	"vpk-manager/internal/platform/protocol"
)

const (
	workshopMCPAppID            = 550
	workshopMCPUpstreamPageSize = 50
	workshopMCPDefaultPageSize  = 10
	workshopMCPMaxPageSize      = 20
	workshopMCPMaxTags          = 8
	workshopMCPReferenceTTL     = 10 * time.Minute
	workshopMCPReferenceLimit   = 128
	workshopMCPTagCaution       = "工坊作者可能漏标或误标；应结合详情和截图核对，若只有标签线索则标为待核实。"
	workshopMCPLinkHelp         = "给玩家发送 Mod 详情时，默认使用 workshop_url（Steam 工坊 HTTPS 地址）作为可点击的详情链接。玩家需要在管理器中打开时，可另附可复制的 open_in_lytvpk_url（lytvpk://workshop/{id}）。lytvpk://parse/{id1},{id2} 将选定 ID 交给玩家在管理器中确认解析。"
)

type workshopMCPFilterTag struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type workshopMCPFilterCategory struct {
	ID           string                 `json:"id"`
	Label        string                 `json:"label"`
	EnglishLabel string                 `json:"english_label"`
	Tags         []workshopMCPFilterTag `json:"tags"`
}

type workshopMCPSort struct {
	Value           string `json:"value"`
	Label           string `json:"label"`
	RequiresKeyword bool   `json:"requires_keyword"`
}

var workshopMCPSorts = []workshopMCPSort{
	{"relevance", "相关度", true},
	{"trend", "近期热门", false},
	{"recent", "最新发布", false},
	{"top", "Steam 票选", false},
	{"subs", "累计独立订阅数", false},
}

type workshopMCPFiltersInput struct {
	Category string `json:"category,omitempty" jsonschema:"可选分类 ID。省略时返回全部分类。"`
}

type workshopMCPFiltersOutput struct {
	AppID      int                         `json:"app_id"`
	Categories []workshopMCPFilterCategory `json:"categories"`
	Sorts      []workshopMCPSort           `json:"sorts"`
	TagMatch   string                      `json:"tag_match"`
	TagNote    string                      `json:"tag_note"`
}

type workshopMCPItemInput struct {
	WorkshopID  string `json:"workshop_id,omitempty" jsonschema:"以字符串传入一个 Steam 工坊 ID，与 workshop_url 二选一。"`
	WorkshopURL string `json:"workshop_url,omitempty" jsonschema:"Steam 官方的工坊物品链接，与 workshop_id 二选一。"`
}

type workshopMCPDetailInput struct {
	workshopMCPItemInput
	IncludeGallery bool `json:"include_gallery,omitempty" jsonschema:"是否附带图库链接和图片 ID；默认 false。"`
}

type workshopMCPItemLinks struct {
	WorkshopID       string `json:"workshop_id"`
	WorkshopURL      string `json:"workshop_url" jsonschema:"给玩家发送 Mod 详情时默认使用的可点击 Steam 工坊 HTTPS 地址。"`
	OpenInLytVPKURL  string `json:"open_in_lytvpk_url" jsonschema:"在 LytVPK 中打开详情的地址，可按玩家需要以可复制的文本附上。"`
	ParseInLytVPKURL string `json:"parse_in_lytvpk_url" jsonschema:"将工坊 ID 交给玩家在 LytVPK 中确认解析的链接。"`
}

type workshopMCPSearchItem struct {
	workshopMCPItemLinks
	Title         string   `json:"title"`
	Tags          []string `json:"tags"`
	CoverURL      string   `json:"cover_url,omitempty"`
	Views         *int     `json:"views,omitempty"`
	Subscriptions *int     `json:"subscriptions,omitempty"`
	Favorites     *int     `json:"favorites,omitempty"`
}

type workshopMCPSearchInput struct {
	Keyword  string   `json:"keyword,omitempty" jsonschema:"搜索标题等公开元数据。最多 512 个 UTF-8 字节。无词时可浏览热门。"`
	Tags     []string `json:"tags,omitempty" jsonschema:"最多 8 个已支持的 Steam 标签值或其中文显示名，全部匹配。先经 workshop_list_filters 查值。"`
	Sort     string   `json:"sort,omitempty" jsonschema:"relevance、trend、recent、top、subs。有关键词时默认 relevance，否则默认 trend。"`
	PageSize *int     `json:"page_size,omitempty" jsonschema:"每次返回 1 至 20 条，默认 10。"`
	Cursor   string   `json:"cursor,omitempty" jsonschema:"下一页的游标。提供时省略首次查询参数。"`
}

type workshopMCPSearchQuery struct {
	Keyword string   `json:"keyword"`
	Tags    []string `json:"tags"`
	Sort    string   `json:"sort"`
}

type workshopMCPSearchOutput struct {
	TagNote       string                  `json:"tag_note"`
	AppliedQuery  workshopMCPSearchQuery  `json:"applied_query"`
	Items         []workshopMCPSearchItem `json:"items"`
	TotalEstimate int                     `json:"total_estimate"`
	NextCursor    string                  `json:"next_cursor,omitempty"`
}

type workshopMCPDetail struct {
	Gallery *workshopMCPImagesOutput `json:"gallery,omitempty"`
	workshopMCPItemLinks
	Title           string   `json:"title"`
	CreatorID       string   `json:"creator_id,omitempty"`
	DescriptionText string   `json:"description_text"`
	Tags            []string `json:"tags"`
	PublishedAt     string   `json:"published_at,omitempty"`
	UpdatedAt       string   `json:"updated_at,omitempty"`
	FileSizeBytes   *uint64  `json:"file_size_bytes,omitempty"`
	Views           *uint64  `json:"views,omitempty"`
	Subscriptions   *uint64  `json:"subscriptions,omitempty"`
	Favorites       *uint64  `json:"favorites,omitempty"`
	CoverURL        string   `json:"cover_url,omitempty"`
}

type workshopMCPSearchPage struct {
	opts   WorkshopQueryOptions
	limit  int
	offset int
	source *SteamMsgResponse
}

type workshopMCPReference[T any] struct {
	value   T
	client  string
	line    string
	expires time.Time
}

type workshopMCPReferences[T any] struct {
	mu      sync.Mutex
	entries map[string]workshopMCPReference[T]
}

func (r *workshopMCPReferences[T]) add(client, line string, value T) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries == nil {
		r.entries = make(map[string]workshopMCPReference[T])
	}
	now := time.Now()
	var oldest string
	for key, entry := range r.entries {
		if !entry.expires.After(now) {
			delete(r.entries, key)
		} else if oldest == "" || entry.expires.Before(r.entries[oldest].expires) {
			oldest = key
		}
	}
	if len(r.entries) >= workshopMCPReferenceLimit {
		delete(r.entries, oldest)
	}
	key := rand.Text()
	r.entries[key] = workshopMCPReference[T]{value, client, line, now.Add(workshopMCPReferenceTTL)}
	return key
}

func (r *workshopMCPReferences[T]) get(key, client, line string) (T, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[key]
	if ok && !entry.expires.After(time.Now()) {
		delete(r.entries, key)
		ok = false
	}
	if ok && entry.client == client && entry.line == line {
		return entry.value, true
	}
	var zero T
	return zero, false
}

type workshopMCPTools struct {
	app        *App
	search     workshopMCPReferences[workshopMCPSearchPage]
	images     workshopMCPReferences[workshopMCPGallery]
	imagePages workshopMCPReferences[workshopMCPImagePage]
}

func (a *App) registerWorkshopMCPTools(s *mcp.Server) {
	h := &workshopMCPTools{app: a}
	open := true
	closed := false
	annotations := mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &open}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "workshop_list_filters",
		Description: "列出 L4D2 Steam 创意工坊的标签值、分类及排序。分类名只用于分组，实际筛选使用返回的标签值。" + workshopMCPTagCaution + workshopMCPLinkHelp,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed},
	}, h.listFilters)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "workshop_search",
		Description: "搜索公开 L4D2 创意工坊 Mod。多标签全部匹配，使用 workshop_list_filters 的标签值。返回的 next_cursor 可续页。" + workshopMCPTagCaution + workshopMCPLinkHelp,
		Annotations: &annotations,
	}, h.searchMods)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "workshop_get_item",
		Description: "按 ID 或官方链接读取公开 L4D2 工坊 Mod 详情。作者描述是工坊用户内容。include_gallery 可附带图库链接。" + workshopMCPLinkHelp,
		Annotations: &annotations,
	}, h.getItem)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "workshop_get_images",
		Description: "读取公开 L4D2 工坊 Mod 的预览图。先取链接及 image_id，需要查看时按 image_id 请求 thumbnails 单次最多三张。" + workshopMCPLinkHelp,
		Annotations: &annotations,
	}, h.getImages)
}

func (h *workshopMCPTools) listFilters(_ context.Context, _ *mcp.CallToolRequest, input workshopMCPFiltersInput) (*mcp.CallToolResult, workshopMCPFiltersOutput, error) {
	categories := workshopMCPFilterCategories
	if input.Category != "" {
		categories = nil
		for _, category := range workshopMCPFilterCategories {
			if category.ID == input.Category {
				categories = []workshopMCPFilterCategory{category}
				break
			}
		}
		if categories == nil {
			return nil, workshopMCPFiltersOutput{}, fmt.Errorf("INVALID_ARGUMENT: 未知的分类 ID")
		}
	}
	return nil, workshopMCPFiltersOutput{
		AppID:      workshopMCPAppID,
		Categories: categories,
		Sorts:      workshopMCPSorts,
		TagMatch:   "all",
		TagNote:    workshopMCPTagCaution,
	}, nil
}

func (h *workshopMCPTools) operation(ctx context.Context) apiOperation {
	op := h.app.captureAPIOperation()
	op.ctx = ctx
	return op
}

func (h *workshopMCPTools) searchMods(ctx context.Context, _ *mcp.CallToolRequest, input workshopMCPSearchInput) (*mcp.CallToolResult, workshopMCPSearchOutput, error) {
	op := h.operation(ctx)
	client := mcpWorkshopClientKey(ctx)
	var page workshopMCPSearchPage
	if input.Cursor != "" {
		if input.Keyword != "" || len(input.Tags) > 0 || input.Sort != "" || input.PageSize != nil {
			return nil, workshopMCPSearchOutput{}, fmt.Errorf("INVALID_ARGUMENT: 使用 cursor 时请省略查询参数")
		}
		var ok bool
		page, ok = h.search.get(input.Cursor, client, op.cachePrefix())
		if !ok {
			return nil, workshopMCPSearchOutput{}, fmt.Errorf("CURSOR_EXPIRED: 请重新发起搜索")
		}
	} else {
		var err error
		page, err = newWorkshopMCPSearchPage(input)
		if err != nil {
			return nil, workshopMCPSearchOutput{}, err
		}
	}
	out := workshopMCPSearchOutput{
		TagNote:      workshopMCPTagCaution,
		AppliedQuery: workshopMCPSearchQuery{page.opts.SearchText, page.opts.Tags, page.opts.Sort},
		Items:        make([]workshopMCPSearchItem, 0, page.limit),
	}
	// Ordinarily one MCP page intersects at most two Steam pages. Bound
	// additional requests when upstream pages have incompatible entries.
	for scanned := 0; scanned < 2; scanned++ {
		if err := ctx.Err(); err != nil {
			return nil, workshopMCPSearchOutput{}, workshopMCPError(err, false)
		}
		if page.source == nil {
			source, err := h.app.fetchWorkshopListRawWithOperation(op, page.opts)
			if err != nil {
				return nil, workshopMCPSearchOutput{}, workshopMCPError(err, false)
			}
			page.source = source
		}
		out.TotalEstimate = page.source.Response.Total
		rows := page.source.Response.PublishedFileDetails
		for page.offset < len(rows) && len(out.Items) < page.limit {
			row := rows[page.offset]
			page.offset++
			id, ok := workshopMCPCanonicalID(row.PublishedFileId)
			if !ok || row.FileType != 0 {
				continue
			}
			cover, _ := network.WorkshopMCPImageSource(row.PreviewUrl)
			out.Items = append(out.Items, workshopMCPSearchItem{
				workshopMCPItemLinks: workshopMCPLinks(id),
				Title:                workshopMCPText(row.Title, 300), Tags: workshopMCPTags(row.Tags),
				CoverURL: cover, Views: row.Views, Subscriptions: row.Subscriptions, Favorites: row.Favorited,
			})
		}
		if page.offset < len(rows) {
			out.NextCursor = h.search.add(client, op.cachePrefix(), page)
			return nil, out, nil
		}
		if len(rows) == 0 || (out.TotalEstimate > 0 && page.opts.Page*workshopMCPUpstreamPageSize >= out.TotalEstimate) ||
			(out.TotalEstimate == 0 && len(rows) < workshopMCPUpstreamPageSize) {
			return nil, out, nil
		}
		page.opts.Page++
		page.offset = 0
		page.source = nil
		if len(out.Items) >= page.limit {
			break
		}
	}
	out.NextCursor = h.search.add(client, op.cachePrefix(), page)
	return nil, out, nil
}

func newWorkshopMCPSearchPage(input workshopMCPSearchInput) (workshopMCPSearchPage, error) {
	keyword := strings.TrimSpace(input.Keyword)
	if len(keyword) > 512 || !utf8.ValidString(keyword) || strings.ContainsFunc(keyword, unicode.IsControl) {
		return workshopMCPSearchPage{}, fmt.Errorf("INVALID_ARGUMENT: 搜索词包含控制字符或超出 512 字节")
	}
	if len(input.Tags) > workshopMCPMaxTags {
		return workshopMCPSearchPage{}, fmt.Errorf("INVALID_ARGUMENT: 标签最多 %d 个", workshopMCPMaxTags)
	}
	selected := make(map[string]bool, len(input.Tags))
	for _, inputTag := range input.Tags {
		value := workshopMCPTagValue(strings.TrimSpace(inputTag))
		if value == "" {
			return workshopMCPSearchPage{}, fmt.Errorf("INVALID_ARGUMENT: 请用 workshop_list_filters 查询支持的标签值")
		}
		selected[value] = true
	}
	tags := make([]string, 0, len(selected))
	for _, category := range workshopMCPFilterCategories {
		for _, tag := range category.Tags {
			if selected[tag.Value] {
				tags = append(tags, tag.Value)
			}
		}
	}
	sort := input.Sort
	if sort == "" {
		sort = "trend"
		if keyword != "" {
			sort = "relevance"
		}
	}
	validSort := false
	for _, candidate := range workshopMCPSorts {
		if candidate.Value == sort && (!candidate.RequiresKeyword || keyword != "") {
			validSort = true
			break
		}
	}
	if !validSort {
		return workshopMCPSearchPage{}, fmt.Errorf("INVALID_ARGUMENT: 排序无效，相关度排序需要关键词")
	}
	limit := workshopMCPDefaultPageSize
	if input.PageSize != nil {
		limit = *input.PageSize
	}
	if limit < 1 || limit > workshopMCPMaxPageSize {
		return workshopMCPSearchPage{}, fmt.Errorf("INVALID_ARGUMENT: page_size 应为 1 至 %d", workshopMCPMaxPageSize)
	}
	return workshopMCPSearchPage{
		opts:  WorkshopQueryOptions{Page: 1, SearchText: keyword, Sort: sort, Tags: tags, FileType: "0"},
		limit: limit,
	}, nil
}

func workshopMCPTagValue(search string) string {
	for _, category := range workshopMCPFilterCategories {
		for _, tag := range category.Tags {
			if strings.EqualFold(search, tag.Value) || strings.EqualFold(search, tag.Label) {
				return tag.Value
			}
		}
	}
	return ""
}

func (h *workshopMCPTools) getItem(ctx context.Context, _ *mcp.CallToolRequest, input workshopMCPDetailInput) (*mcp.CallToolResult, workshopMCPDetail, error) {
	id, err := input.canonicalID()
	if err != nil {
		return nil, workshopMCPDetail{}, err
	}
	op := h.operation(ctx)
	item, err := h.publicItem(op, id, false)
	if err != nil {
		return nil, workshopMCPDetail{}, err
	}
	cover, _ := network.WorkshopMCPImageSource(item.PreviewUrl)
	out := workshopMCPDetail{
		workshopMCPItemLinks: workshopMCPLinks(id),
		Title:                workshopMCPText(item.Title, 300), CreatorID: item.Creator,
		DescriptionText: workshopMCPText(item.Description, 8000),
		Tags:            workshopMCPTags(item.Tags),
		PublishedAt:     workshopMCPTime(item.TimeCreated), UpdatedAt: workshopMCPTime(item.TimeUpdated),
		FileSizeBytes: workshopMCPUnsigned(item.FileSize), Views: workshopMCPUnsigned(item.Views),
		Subscriptions: workshopMCPUnsigned(item.Subscriptions), Favorites: workshopMCPUnsigned(item.Favorited),
		CoverURL: cover,
	}
	if input.IncludeGallery {
		_, gallery, err := h.imagesWithOperation(ctx, op, workshopMCPImagesInput{workshopMCPItemInput: workshopMCPItemInput{WorkshopID: id}})
		if err != nil {
			return nil, workshopMCPDetail{}, err
		}
		out.Gallery = &gallery
	}
	return nil, out, nil
}

func (h *workshopMCPTools) publicItem(op apiOperation, id string, withPreviews bool) (steamWorkshopDetail, error) {
	if err := op.ctx.Err(); err != nil {
		return steamWorkshopDetail{}, workshopMCPError(err, true)
	}
	item, err := h.app.fetchWorkshopDetailSourceWithOperation(op, id, false, withPreviews)
	if err != nil {
		return steamWorkshopDetail{}, workshopMCPError(err, true)
	}
	gotID, validID := workshopMCPCanonicalID(item.PublishedFileId)
	if !validID || gotID != id || !workshopMCPNumberIs(item.Result, 1) ||
		!workshopMCPNumberIs(item.Visibility, 0) || !workshopMCPNumberIs(item.ConsumerAppID, workshopMCPAppID) ||
		workshopMCPBanned(item.Banned) || item.FileType != 0 || len(item.ChildItems) != 0 {
		return steamWorkshopDetail{}, fmt.Errorf("ITEM_UNAVAILABLE: 无法确认该物品是公开 L4D2 工坊 Mod")
	}
	return item, nil
}

func (input workshopMCPItemInput) canonicalID() (string, error) {
	id := strings.TrimSpace(input.WorkshopID)
	link := strings.TrimSpace(input.WorkshopURL)
	if (id == "") == (link == "") {
		return "", fmt.Errorf("INVALID_ARGUMENT: 请提供 workshop_id 或 workshop_url")
	}
	if link != "" {
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" ||
			!strings.EqualFold(u.Hostname(), "steamcommunity.com") {
			return "", fmt.Errorf("INVALID_ARGUMENT: 请提供 HTTPS Steam 官方工坊物品链接")
		}
		id, err = protocol.ParseWorkshopID(link)
		if err != nil {
			return "", fmt.Errorf("INVALID_ARGUMENT: 无法识别工坊物品链接")
		}
	}
	value, ok := workshopMCPCanonicalID(id)
	if !ok {
		return "", fmt.Errorf("INVALID_ARGUMENT: 工坊 ID 无效")
	}
	return value, nil
}

func workshopMCPCanonicalID(id string) (string, bool) {
	if len(id) > 20 || !protocol.IsValidWorkshopID(id) {
		return "", false
	}
	return strings.TrimLeft(id, "0"), true
}

func workshopMCPLinks(id string) workshopMCPItemLinks {
	return workshopMCPItemLinks{
		WorkshopID:       id,
		WorkshopURL:      "https://steamcommunity.com/sharedfiles/filedetails/?id=" + id,
		OpenInLytVPKURL:  "lytvpk://workshop/" + id,
		ParseInLytVPKURL: "lytvpk://parse/" + id,
	}
}

func workshopMCPTags(tags []struct {
	Tag string `json:"tag"`
}) []string {
	values := make([]string, 0, len(tags))
	seen := make(map[string]bool, len(tags))
	for _, tag := range tags {
		value := strings.TrimSpace(workshopMCPText(tag.Tag, 80))
		if value != "" && !seen[value] {
			seen[value] = true
			values = append(values, value)
		}
	}
	return values
}

func workshopMCPText(value string, limit int) string {
	value = strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, value)
	for i := range value {
		if limit == 0 {
			return value[:i]
		}
		limit--
	}
	return value
}

func workshopMCPUnsigned(field any) *uint64 {
	var value string
	switch v := field.(type) {
	case string:
		value = v
	case float64:
		value = strconv.FormatFloat(v, 'f', -1, 64)
	case json.RawMessage:
		value = string(v)
		if strings.HasPrefix(value, "\"") && json.Unmarshal(v, &value) != nil {
			return nil
		}
	}
	if len(value) == 0 || strings.ContainsFunc(value, func(r rune) bool { return r < '0' || r > '9' }) {
		return nil
	}
	n, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

func workshopMCPNumberIs(field any, expected uint64) bool {
	value := workshopMCPUnsigned(field)
	return value != nil && *value == expected
}

func workshopMCPTime(field any) string {
	value := workshopMCPUnsigned(field)
	if value == nil || *value == 0 || *value > 253402300799 {
		return ""
	}
	return time.Unix(int64(*value), 0).UTC().Format(time.RFC3339)
}

func workshopMCPBanned(field json.RawMessage) bool {
	switch string(field) {
	case "", "0", "false", "\"0\"", "\"false\"":
		return false
	default:
		return true
	}
}

func workshopMCPError(err error, item bool) error {
	var status *workshopHTTPError
	if errors.As(err, &status) {
		if status.status == http.StatusTooManyRequests {
			if n, parseErr := strconv.Atoi(strings.TrimSpace(status.retryAfter)); parseErr == nil && n > 0 {
				return fmt.Errorf("RATE_LIMITED: 至少等待 %d 秒后重试", min(n, 3600))
			}
			return fmt.Errorf("RATE_LIMITED: 工坊请求过于频繁，请稍后重试")
		}
		if item && (status.status == http.StatusNotFound || status.status == http.StatusForbidden) {
			return fmt.Errorf("ITEM_UNAVAILABLE: 工坊物品不可用")
		}
	}
	switch {
	case item && errors.Is(err, errWorkshopItemNotFound):
		return fmt.Errorf("ITEM_UNAVAILABLE: 工坊物品不可用")
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("CANCELLED: 请求已取消")
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("UPSTREAM_TIMEOUT: 工坊请求超时")
	default:
		return fmt.Errorf("UPSTREAM_UNAVAILABLE: 工坊暂时不可用")
	}
}
