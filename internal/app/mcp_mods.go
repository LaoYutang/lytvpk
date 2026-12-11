package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"vpk-manager/internal/parser"
	"vpk-manager/internal/platform/protocol"
)

const (
	modMCPDefaultPageSize = 20
	modMCPMaxPageSize     = 50
	modMCPBatchLimit      = 50
)

type modMCPListInput struct {
	ModID         string   `json:"mod_id,omitempty" jsonschema:"填写 mod_list 返回的库内 ID，读取单个 MOD 的缓存详情。使用时省略其他参数。"`
	Query         string   `json:"query,omitempty" jsonschema:"按标题、文件名或标签搜索。"`
	PrimaryTag    string   `json:"primary_tag,omitempty"`
	SecondaryTags []string `json:"secondary_tags,omitempty" jsonschema:"任一二级标签匹配。"`
	Location      string   `json:"location,omitempty" jsonschema:"root（addons 根目录）、disabled 或 workshop。"`
	Enabled       *bool    `json:"enabled,omitempty" jsonschema:"按管理器中的启用状态筛选。"`
	IncludeHidden bool     `json:"include_hidden,omitempty" jsonschema:"是否包含以 _ 开头的隐藏项；默认 false。"`
	WorkshopID    string   `json:"workshop_id,omitempty" jsonschema:"按 Steam 工坊 ID 筛选；同一工坊 ID 可对应多个本地文件。"`
	Page          int      `json:"page,omitempty" jsonschema:"页码，从 1 开始。"`
	PageSize      int      `json:"page_size,omitempty" jsonschema:"每页 1 至 50 条，默认 20。"`
}

type modMCPListOutput struct {
	Items    []modMCPItem `json:"items"`
	Total    int          `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
	NextPage int          `json:"next_page,omitempty"`
}

type modMCPItem struct {
	ModID         string         `json:"mod_id"`
	Filename      string         `json:"filename"`
	Title         string         `json:"title"`
	PrimaryTag    string         `json:"primary_tag"`
	SecondaryTags []string       `json:"secondary_tags"`
	Location      string         `json:"location"`
	Enabled       bool           `json:"enabled"`
	WorkshopID    string         `json:"workshop_id,omitempty"`
	SizeBytes     int64          `json:"size_bytes"`
	Details       *modMCPDetails `json:"details,omitempty"`
}

type modMCPDetails struct {
	Author       string                        `json:"author,omitempty"`
	Version      string                        `json:"version,omitempty"`
	Description  string                        `json:"description,omitempty"`
	Campaign     string                        `json:"campaign,omitempty"`
	Chapters     map[string]parser.ChapterInfo `json:"chapters,omitempty"`
	Mode         string                        `json:"mode,omitempty"`
	LastModified string                        `json:"last_modified,omitempty"`
	HasUpdate    bool                          `json:"has_update"`
}

type modMCPListTagsInput struct {
	PrimaryTag string `json:"primary_tag,omitempty" jsonschema:"可选。只提取此一级分类下的二级标签。"`
}

type modMCPListTagsOutput struct {
	PrimaryTags   []string `json:"primary_tags"`
	SecondaryTags []string `json:"secondary_tags"`
}

func (a *App) registerModReadMCPTools(server *mcp.Server) {
	localOnly := false
	annotations := mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &localOnly}
	mcp.AddTool(server, &mcp.Tool{
		Name:        mcpModListTool,
		Description: "搜索和分页读取 LytVPK 当前 MOD 库的缓存，默认返回摘要。用 mod_id 查询单个本地 MOD 的缓存详情。不会访问网络或扫描目录。workshop 目录内的条目只读。标题和描述来自 MOD 内容或工坊作者。",
		Annotations: &annotations,
	}, a.listMCPMods)
	mcp.AddTool(server, &mcp.Tool{
		Name:        mcpModListTagsTool,
		Description: "列出现有 MOD 管理器的一级分类和当前缓存中的二级标签。",
		Annotations: &annotations,
	}, a.listMCPModTags)
}

func (a *App) listMCPMods(ctx context.Context, _ *mcp.CallToolRequest, input modMCPListInput) (*mcp.CallToolResult, modMCPListOutput, error) {
	var out modMCPListOutput
	key := mcpModReadClientKey(ctx)
	if key == "" {
		return nil, out, errors.New("PERMISSION_DENIED: 查看本地 MOD 权限不可用")
	}
	if input.Page < 0 || input.PageSize < 0 || input.PageSize > modMCPMaxPageSize {
		return nil, out, errors.New("INVALID_ARGUMENT: page 从 1 开始，page_size 为 1 至 50")
	}
	switch input.Location {
	case "", "root", "disabled", "workshop":
	default:
		return nil, out, errors.New("INVALID_ARGUMENT: location 必须为 root、disabled 或 workshop")
	}
	if input.WorkshopID != "" && !protocol.IsValidWorkshopID(input.WorkshopID) {
		return nil, out, errors.New("INVALID_ARGUMENT: workshop_id 必须是有效的 Steam 工坊 ID")
	}
	if input.ModID != "" && (input.Query != "" || input.PrimaryTag != "" || len(input.SecondaryTags) != 0 ||
		input.Location != "" || input.Enabled != nil || input.IncludeHidden || input.WorkshopID != "" ||
		input.Page != 0 || input.PageSize != 0) {
		return nil, out, errors.New("INVALID_ARGUMENT: 使用 mod_id 时请省略其他参数")
	}

	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.rootDir == "" {
		return nil, out, errors.New("MOD_DIRECTORY_NOT_SET: 请先在管理器中选择 MOD 目录")
	}
	if input.ModID != "" {
		cache := a.mcpModEntriesLocked(key, []string{input.ModID})[input.ModID]
		if cache == nil {
			return nil, out, errors.New("MOD_NOT_FOUND: 请重新查询当前 MOD 库")
		}
		item := mcpModSummary(input.ModID, cache.File)
		item.Details = &modMCPDetails{
			Author: cache.File.Author, Version: cache.File.Version, Description: cache.File.Desc,
			Campaign: cache.File.Campaign, Chapters: cache.File.Chapters, Mode: cache.File.Mode,
			LastModified: cache.File.LastModified, HasUpdate: cache.File.HasUpdate,
		}
		out = modMCPListOutput{Items: []modMCPItem{item}, Total: 1, Page: 1, PageSize: 1}
		return nil, out, nil
	}

	matches := a.searchVPKFilesLocked(strings.TrimSpace(input.Query), input.PrimaryTag, input.SecondaryTags)
	files := matches[:0]
	for _, file := range matches {
		if !input.IncludeHidden && strings.HasPrefix(file.Name, "_") ||
			input.Location != "" && file.Location != input.Location ||
			input.Enabled != nil && file.Enabled != *input.Enabled ||
			input.WorkshopID != "" && file.WorkshopID != input.WorkshopID {
			continue
		}
		if cached, ok := a.vpkCache.Load(file.Path); ok && cached.(*VPKFileCache).mcpIdentity != "" {
			files = append(files, file)
		}
	}
	sort.Slice(files, func(i, j int) bool {
		left, right := strings.ToLower(files[i].Name), strings.ToLower(files[j].Name)
		if left != right {
			return left < right
		}
		return files[i].Path < files[j].Path
	})

	out.Page = max(1, input.Page)
	out.PageSize = input.PageSize
	if out.PageSize == 0 {
		out.PageSize = modMCPDefaultPageSize
	}
	out.Items = []modMCPItem{}
	out.Total = len(files)
	if out.Page-1 > out.Total/out.PageSize {
		return nil, out, nil
	}
	start := (out.Page - 1) * out.PageSize
	end := start + min(out.Total-start, out.PageSize)
	for _, file := range files[start:end] {
		cached, _ := a.vpkCache.Load(file.Path)
		id := mcpLocalModID(key, cached.(*VPKFileCache).mcpIdentity)
		out.Items = append(out.Items, mcpModSummary(id, file))
	}
	if end < out.Total {
		out.NextPage = out.Page + 1
	}
	return nil, out, nil
}

func (a *App) listMCPModTags(ctx context.Context, _ *mcp.CallToolRequest, input modMCPListTagsInput) (*mcp.CallToolResult, modMCPListTagsOutput, error) {
	if mcpModReadClientKey(ctx) == "" {
		return nil, modMCPListTagsOutput{}, errors.New("PERMISSION_DENIED: 查看本地 MOD 权限不可用")
	}
	tags := a.GetSecondaryTags(input.PrimaryTag)
	sort.Strings(tags)
	return nil, modMCPListTagsOutput{PrimaryTags: a.GetPrimaryTags(), SecondaryTags: tags}, nil
}

func mcpModSummary(id string, file VPKFile) modMCPItem {
	return modMCPItem{
		ModID: id, Filename: filepath.Base(file.Name), Title: file.Title, PrimaryTag: file.PrimaryTag,
		SecondaryTags: append([]string{}, file.SecondaryTags...), Location: file.Location,
		Enabled: file.Enabled, WorkshopID: file.WorkshopID, SizeBytes: file.Size,
	}
}

func mcpLocalModID(key, identity string) string {
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write([]byte(identity))
	return hex.EncodeToString(mac.Sum(nil))
}

// Caller holds a.mu, so entries still belong to the current library.
func (a *App) mcpModEntriesLocked(key string, ids []string) map[string]*VPKFileCache {
	entries := make(map[string]*VPKFileCache, len(ids))
	for _, id := range ids {
		entries[id] = nil
	}
	a.vpkCache.Range(func(_, value any) bool {
		cache := value.(*VPKFileCache)
		if cache.mcpIdentity != "" {
			id := mcpLocalModID(key, cache.mcpIdentity)
			if _, requested := entries[id]; requested {
				entries[id] = cache
			}
		}
		return true
	})
	return entries
}
