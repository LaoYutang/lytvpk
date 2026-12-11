package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const workshopMCPResolveRootLimit = 10

type workshopMCPResolveInput struct {
	Items []string `json:"items" jsonschema:"1 至 10 个工坊 ID（用字符串）或 Steam 官方 HTTPS 工坊链接。"`
}

type workshopMCPResolvedDownload struct {
	WorkshopID    string  `json:"workshop_id"`
	WorkshopURL   string  `json:"workshop_url"`
	Title         string  `json:"title,omitempty"`
	FileSizeBytes *uint64 `json:"file_size_bytes,omitempty"`
	Downloadable  bool    `json:"downloadable"`
	MayReplace    bool    `json:"may_replace_existing,omitempty"`
	Reason        string  `json:"reason,omitempty"`
}

type workshopMCPResolvedGroup struct {
	RootID    string                        `json:"root_id"`
	Type      *string                       `json:"type" jsonschema:"经元数据确认的主物品类型。item 表示普通物品，collection 表示合集，无法确认时为 null。"`
	Main      workshopMCPResolvedDownload   `json:"main" jsonschema:"本组的主物品，与 items 的首项对应。"`
	Items     []workshopMCPResolvedDownload `json:"items"`
	Truncated bool                          `json:"truncated,omitempty" jsonschema:"已达到本次解析最多 100 个工坊条目的上限，未列出的项目不能添加。"`
}

type workshopMCPResolveOutput struct {
	ResolveID        string                     `json:"resolve_id,omitempty"`
	ExpiresInSeconds int                        `json:"expires_in_seconds,omitempty"`
	Groups           []workshopMCPResolvedGroup `json:"groups"`
}

// The parser returns the desktop download details plus Steam access metadata.
// Keep the extra fields here so the Wails download contract stays the same.
type workshopMCPParseRow struct {
	WorkshopFileDetails
	ConsumerAppID json.RawMessage `json:"consumer_app_id"`
	Visibility    json.RawMessage `json:"visibility"`
	Banned        json.RawMessage `json:"banned"`
	ItemType      *int            `json:"file_type"`
}

type workshopMCPResolvedRow struct {
	item      workshopMCPResolvedDownload
	details   WorkshopFileDetails
	groupType string
}

func (h *workshopMCPDownloadTools) resolve(ctx context.Context, _ *mcp.CallToolRequest, input workshopMCPResolveInput) (*mcp.CallToolResult, workshopMCPResolveOutput, error) {
	var out workshopMCPResolveOutput
	clientKey := mcpModDownloadClientKey(ctx)
	if clientKey == "" {
		return nil, out, errors.New("PERMISSION_DENIED: MOD 下载权限不可用")
	}
	if len(input.Items) == 0 || len(input.Items) > workshopMCPResolveRootLimit {
		return nil, out, errors.New("INVALID_ARGUMENT: 请提供 1 至 10 个工坊链接或 ID")
	}
	roots := make([]string, 0, len(input.Items))
	seen := make(map[string]bool, len(input.Items))
	for _, raw := range input.Items {
		source := workshopMCPItemInput{WorkshopID: strings.TrimSpace(raw)}
		if strings.Contains(raw, "://") {
			source = workshopMCPItemInput{WorkshopURL: raw}
		}
		id, err := source.canonicalID()
		if err != nil {
			return nil, out, err
		}
		if !seen[id] {
			seen[id] = true
			roots = append(roots, id)
		}
	}

	operation := h.app.captureAPIOperation()
	operation.ctx = ctx
	plan := &workshopMCPDownloadPlan{
		root: h.app.GetRootDirectory(), candidates: make(map[string]workshopMCPDownloadCandidate),
	}
	cache := make(map[string]workshopMCPResolvedRow, len(roots))
	out.Groups = make([]workshopMCPResolvedGroup, 0, len(roots))
	for _, id := range roots {
		group, err := h.resolveGroup(operation, id, seen, cache, plan)
		if err != nil {
			return nil, workshopMCPResolveOutput{}, fmt.Errorf("WORKSHOP_PARSE_FAILED: 工坊 %s: %w", id, err)
		}
		out.Groups = append(out.Groups, group)
	}
	if err := ctx.Err(); err != nil {
		return nil, workshopMCPResolveOutput{}, workshopMCPError(err, false)
	}
	if len(plan.candidates) != 0 {
		out.ResolveID = h.app.mcpDownloadPlans.add(clientKey, "", plan)
		out.ExpiresInSeconds = int(workshopMCPReferenceTTL.Seconds())
	}
	return nil, out, nil
}

func (h *workshopMCPDownloadTools) resolveGroup(operation apiOperation, rootID string, allowed map[string]bool, cache map[string]workshopMCPResolvedRow, plan *workshopMCPDownloadPlan) (workshopMCPResolvedGroup, error) {
	out := workshopMCPResolvedGroup{RootID: rootID}
	group, err := parseWorkshopDetailsGroup(rootID, func(ids []string) ([]WorkshopFileDetails, error) {
		// Reserve space for every input root before considering its children.
		requested := make([]string, 0, min(len(ids), workshopMCPDownloadLimit))
		seen := make(map[string]bool)
		for _, raw := range ids {
			id, valid := workshopMCPCanonicalID(raw)
			if !valid || seen[id] {
				continue
			}
			if !allowed[id] && len(allowed) >= workshopMCPDownloadLimit {
				out.Truncated = true
				continue
			}
			seen[id], allowed[id] = true, true
			requested = append(requested, id)
		}
		return h.fetchResolvedRows(operation, requested, cache)
	})
	if err != nil {
		return out, err
	}
	for _, details := range group.DownloadableItems {
		id := details.PublishedFileId
		if _, exists := plan.candidates[id]; exists {
			continue
		}
		resolved := cache[id]
		resolved.item.MayReplace = plan.root != "" && h.app.workshopDownloadReplacementPossible(plan.root, details)
		cache[id] = resolved
		details.Children = nil
		plan.candidates[id] = workshopMCPDownloadCandidate{details: details, mayReplace: resolved.item.MayReplace}
	}
	main := cache[group.Main.PublishedFileId]
	out.Main = main.item
	if main.groupType != "" {
		out.Type = &main.groupType
	}
	out.Items = make([]workshopMCPResolvedDownload, 0, len(group.Items))
	for _, details := range group.Items {
		out.Items = append(out.Items, cache[details.PublishedFileId].item)
	}
	return out, nil
}

// Only pass requested, validated rows to the same grouping logic as the
// desktop. A placeholder keeps unavailable items visible without their data.
func (h *workshopMCPDownloadTools) fetchResolvedRows(operation apiOperation, ids []string, cache map[string]workshopMCPResolvedRow) ([]WorkshopFileDetails, error) {
	missing := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, exists := cache[id]; !exists {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		rows, err := fetchWorkshopParseRows[workshopMCPParseRow](h.app, operation, workshopPayload(missing))
		if err != nil {
			return nil, err
		}
		byID := make(map[string]workshopMCPParseRow, len(missing))
		for _, id := range missing {
			byID[id] = workshopMCPParseRow{}
		}
		for _, row := range rows {
			if id, valid := workshopMCPCanonicalID(row.PublishedFileId); valid {
				if current, requested := byID[id]; requested && current.PublishedFileId == "" {
					byID[id] = row
				}
			}
		}
		for _, id := range missing {
			if err := operation.ctx.Err(); err != nil {
				return nil, workshopMCPError(err, false)
			}
			cache[id] = h.validateResolvedRow(operation, id, byID[id])
		}
	}
	details := make([]WorkshopFileDetails, 0, len(ids))
	for _, id := range ids {
		details = append(details, cache[id].details)
	}
	return details, nil
}

func (h *workshopMCPDownloadTools) validateResolvedRow(operation apiOperation, id string, row workshopMCPParseRow) workshopMCPResolvedRow {
	resolved := workshopMCPResolvedRow{
		item:    workshopMCPResolvedDownload{WorkshopID: id, WorkshopURL: workshopMCPLinks(id).WorkshopURL},
		details: WorkshopFileDetails{PublishedFileId: id},
	}
	var itemType int
	typeKnown := row.ItemType != nil
	if typeKnown {
		itemType = *row.ItemType
	}
	// /parse marks a collection container with result 0 to keep its cover
	// out of the download list. Verify the collection against /detail.
	collectionContainer := itemType == 2 && row.Result == 0
	if (row.Result != 1 && !collectionContainer) || workshopMCPBanned(row.Banned) ||
		(len(row.Visibility) > 0 && !workshopMCPNumberIs(row.Visibility, 0)) ||
		(len(row.ConsumerAppID) > 0 && !workshopMCPNumberIs(row.ConsumerAppID, workshopMCPAppID)) {
		resolved.item.Reason = "工坊物品不可用，或无法确认属于公开的 L4D2 工坊"
		return resolved
	}

	var detail steamWorkshopDetail
	if collectionContainer || len(row.ConsumerAppID) == 0 || len(row.Visibility) == 0 || (row.ItemType == nil && len(row.Children) > 0) {
		item, err := h.app.fetchWorkshopDetailSourceWithOperation(operation, id, false, false)
		if err != nil {
			resolved.item.Reason = workshopMCPError(err, true).Error()
			return resolved
		}
		gotID, valid := workshopMCPCanonicalID(item.PublishedFileId)
		if !valid || gotID != id || !workshopMCPNumberIs(item.Result, 1) ||
			!workshopMCPNumberIs(item.Visibility, 0) || !workshopMCPNumberIs(item.ConsumerAppID, workshopMCPAppID) ||
			workshopMCPBanned(item.Banned) || (collectionContainer && item.FileType != 2) ||
			(row.ItemType != nil && item.FileType != 0 && item.FileType != itemType) {
			resolved.item.Reason = "工坊物品不可用，或无法确认属于公开的 L4D2 工坊"
			return resolved
		}
		detail = item
		if row.ItemType == nil {
			itemType = detail.FileType
			// /detail decodes file_type as an int. Zero may mean it was omitted.
			typeKnown = itemType != 0
		} else {
			typeKnown = itemType == detail.FileType
		}
	}
	if typeKnown {
		switch itemType {
		case 0:
			resolved.groupType = "item"
		case 2:
			resolved.groupType = "collection"
		}
	}
	resolved.item.Title = workshopMCPText(row.Title, 300)
	if resolved.item.Title == "" {
		resolved.item.Title = workshopMCPText(detail.Title, 300)
	}
	resolved.details.Title = resolved.item.Title
	resolved.details.FileType = itemType
	// The desktop treats both collection members and the required items of
	// ordinary MODs as direct children of the resolved root.
	if itemType == 0 || itemType == 2 {
		resolved.details.Children = row.Children
	}

	switch {
	case itemType == 2:
		resolved.item.Reason = "合集本身不能下载，请选择要下载的子项"
		if len(row.Children) == 0 {
			resolved.item.Reason = "合集没有可列出的子项"
		}
	case itemType != 0:
		resolved.item.Reason = "工坊物品类型不支持下载"
	case !isDownloadableWorkshopDetail(row.WorkshopFileDetails):
		resolved.item.Reason = "Steam 未为此工坊条目提供可下载文件"
	case !isWorkshopMCPDownloadURL(strings.TrimSpace(row.FileUrl)):
		resolved.item.Reason = "此工坊条目的文件地址不受支持"
	case !isWorkshopMCPDownloadFilename(row.WorkshopFileDetails):
		resolved.item.Reason = "此工坊条目的文件名不受支持"
	default:
		details := row.WorkshopFileDetails
		details.PublishedFileId = id
		details.FileUrl = strings.TrimSpace(row.FileUrl)
		details.PreviewUrl = ""
		details.Title = resolved.item.Title
		details.Previews = nil
		resolved.details = details
		resolved.item.Downloadable = true
		resolved.item.FileSizeBytes = workshopMCPUnsigned(row.FileSize)
	}
	return resolved
}
