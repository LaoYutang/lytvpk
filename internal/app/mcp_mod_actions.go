package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"vpk-manager/internal/parser"
)

type modMCPBatchInput struct {
	ModIDs    []string `json:"mod_ids" jsonschema:"本次对话中用户已明确选中的库内 mod_id，最多 50 个。"`
	Confirmed bool     `json:"confirmed" jsonschema:"仅当用户在当前对话明确确认了具体 MOD 和修改内容时传 true。"`
}

type modMCPSetEnabledInput struct {
	modMCPBatchInput
	Enabled bool `json:"enabled" jsonschema:"明确的目标状态，true 启用，false 禁用。"`
}

type modMCPSetTagsInput struct {
	modMCPBatchInput
	PrimaryTag    string   `json:"primary_tag" jsonschema:"新的一级标签。与空的 secondary_tags 一起使用可清除自定义标签。"`
	SecondaryTags []string `json:"secondary_tags" jsonschema:"新的完整二级标签列表。传空数组表示清空二级标签。"`
}

type modMCPRenameInput struct {
	ModID     string `json:"mod_id" jsonschema:"本次对话中用户已明确选中的库内 mod_id。"`
	Filename  string `json:"filename" jsonschema:"本地 VPK 新文件名，可省略 .vpk。只提供文件名，现有自定义标签会保留。"`
	Confirmed bool   `json:"confirmed" jsonschema:"仅当用户在当前对话明确确认了具体 MOD 和新文件名时传 true。"`
}

type modMCPMutationOutput struct {
	Items []modMCPMutationResult `json:"items"`
}

type modMCPMutationResult struct {
	ModID    string   `json:"mod_id,omitempty"`
	Filename string   `json:"filename,omitempty"`
	Enabled  *bool    `json:"enabled,omitempty"`
	Status   string   `json:"status" jsonschema:"changed（已修改）、unchanged（已是目标状态）、failed（失败）。"`
	Reason   string   `json:"reason,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

var (
	errModMCPNameConflict = errors.New("name_conflict")
	errModMCPInvalidName  = errors.New("invalid_filename")
	errModMCPStale        = errors.New("stale_mod")
	errModMCPUnsafePath   = errors.New("unsafe_location")
	errModMCPCanceled     = errors.New("request_canceled")
)

const modMCPConfirmation = " 调用前须在当前对话展示具体 MOD 和拟修改的内容，等待用户明确确认。只提交已确认的库内 ID。"

func (a *App) registerModWriteMCPTools(server *mcp.Server) {
	localOnly, destructive := false, true
	annotations := mcp.ToolAnnotations{DestructiveHint: &destructive, IdempotentHint: true, OpenWorldHint: &localOnly}
	mcp.AddTool(server, &mcp.Tool{
		Name: mcpModSetEnabledTool,
		Description: "将选定的本地 MOD 设为启用或禁用。VPK 在 addons 根目录与 disabled 之间移动。workshop 目录中的条目只读。" +
			modMCPConfirmation,
		Annotations: &annotations,
	}, a.setMCPModsEnabled)
	mcp.AddTool(server, &mcp.Tool{
		Name: mcpModSetTagsTool,
		Description: "替换选定本地 MOD 的自定义标签。清空标签后恢复自动识别。自定义标签会改变 VPK 文件名。" +
			modMCPConfirmation,
		Annotations: &annotations,
	}, a.setMCPModsTags)
	mcp.AddTool(server, &mcp.Tool{
		Name: mcpModRenameTool,
		Description: "用现有重命名逻辑修改本地 VPK 文件名，保留已有自定义标签。不会修改 MOD 内部标题或工坊名称。" +
			modMCPConfirmation,
		Annotations: &annotations,
	}, a.renameMCPMod)
}

type modMCPFileOp func(path string, move func(string, string) error) (string, error)

func (a *App) setMCPModsEnabled(ctx context.Context, _ *mcp.CallToolRequest, input modMCPSetEnabledInput) (*mcp.CallToolResult, modMCPMutationOutput, error) {
	return a.changeMCPMods(ctx, input.ModIDs, input.Confirmed, func(path string, move func(string, string) error) (string, error) {
		destination, err := a.setVPKEnabledLocked(path, &input.Enabled, move)
		if err == nil && destination != path {
			a.updateCompletedDownloadTaskPath(path, destination)
		}
		return destination, err
	})
}

func (a *App) setMCPModsTags(ctx context.Context, _ *mcp.CallToolRequest, input modMCPSetTagsInput) (*mcp.CallToolResult, modMCPMutationOutput, error) {
	if input.SecondaryTags == nil || len(input.SecondaryTags) > 16 {
		return nil, modMCPMutationOutput{}, errors.New("INVALID_ARGUMENT: 请提供 secondary_tags 数组，最多 16 个标签")
	}
	if parser.SanitizeTag(input.PrimaryTag) == "" && len(input.SecondaryTags) != 0 {
		return nil, modMCPMutationOutput{}, errors.New("INVALID_ARGUMENT: 使用二级标签时请指定一级标签")
	}
	return a.changeMCPMods(ctx, input.ModIDs, input.Confirmed, func(path string, move func(string, string) error) (string, error) {
		return a.setVPKTagsLocked(path, input.PrimaryTag, input.SecondaryTags, move)
	})
}

func (a *App) renameMCPMod(ctx context.Context, _ *mcp.CallToolRequest, input modMCPRenameInput) (*mcp.CallToolResult, modMCPMutationOutput, error) {
	filename := strings.TrimSpace(input.Filename)
	_, _, _, hasTags := parser.ParseFilenameTags(filename)
	if !validMCPModFilename(input.Filename) || hasTags || strings.EqualFold(filename, ".vpk") {
		return nil, modMCPMutationOutput{}, errors.New("INVALID_ARGUMENT: 请提供单个 VPK 文件名，标签请通过 mod_set_tags 修改")
	}
	return a.changeMCPMods(ctx, []string{input.ModID}, input.Confirmed, func(path string, move func(string, string) error) (string, error) {
		return a.renameVPKFileLocked(path, filename, move)
	})
}

func (a *App) changeMCPMods(ctx context.Context, ids []string, confirmed bool, op modMCPFileOp) (*mcp.CallToolResult, modMCPMutationOutput, error) {
	var out modMCPMutationOutput
	key := mcpModWriteClientKey(ctx)
	if key == "" {
		return nil, out, errors.New("PERMISSION_DENIED: 修改本地 MOD 权限不可用")
	}
	if !confirmed {
		return nil, out, errors.New("CONFIRMATION_REQUIRED: 请先在对话中确认具体 MOD 和修改内容")
	}
	if len(ids) == 0 || len(ids) > modMCPBatchLimit {
		return nil, out, errors.New("INVALID_ARGUMENT: 请提供 1 至 50 个库内 MOD ID")
	}

	var changed bool
	out, changed, err := a.applyMCPModChanges(ctx, key, ids, op)
	if changed && a.ctx != nil {
		runtime.EventsEmit(a.ctx, "refresh_files", nil)
	}
	return nil, out, err
}

func (a *App) applyMCPModChanges(ctx context.Context, key string, ids []string, op modMCPFileOp) (modMCPMutationOutput, bool, error) {
	a.vpkScanMu.Lock()
	defer a.vpkScanMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()

	out := modMCPMutationOutput{Items: make([]modMCPMutationResult, 0, len(ids))}
	if a.rootDir == "" {
		return out, false, errors.New("MOD_DIRECTORY_NOT_SET: 请先在管理器中选择 MOD 目录")
	}
	if mcpModWriteClientKey(ctx) != key {
		return out, false, errors.New("PERMISSION_DENIED: 修改本地 MOD 权限不可用")
	}
	root, err := openDroppedFolder(a.rootDir)
	if err != nil {
		return out, false, errors.New("MOD_DIRECTORY_UNAVAILABLE: 无法访问当前 MOD 目录")
	}
	defer root.Close()

	entries := a.mcpModEntriesLocked(key, ids)
	results := make(map[string]modMCPMutationResult, len(ids))
	var changed bool
	for _, id := range ids {
		result, done := results[id]
		if !done {
			result = a.applyMCPModChange(ctx, root, id, entries[id], op)
			results[id] = result
			changed = changed || result.Status == "changed"
		}
		out.Items = append(out.Items, result)
	}
	return out, changed, nil
}

func (a *App) applyMCPModChange(ctx context.Context, root *os.Root, id string, cache *VPKFileCache, op modMCPFileOp) modMCPMutationResult {
	if cache == nil {
		return modMCPMutationResult{Status: "failed", Reason: "mod_not_found"}
	}
	file := cache.File
	result := modMCPMutationResult{ModID: id, Filename: filepath.Base(file.Name), Enabled: &file.Enabled, Status: "failed"}
	if ctx.Err() != nil || mcpModWriteClientKey(ctx) == "" {
		result.Reason = errModMCPCanceled.Error()
		return result
	}
	rel, err := filepath.Rel(a.rootDir, file.Path)
	if err != nil || !filepath.IsLocal(rel) || rel == "." || !strings.EqualFold(filepath.Ext(rel), ".vpk") {
		result.Reason = errModMCPUnsafePath.Error()
		return result
	}
	topLevel, _, _ := strings.Cut(rel, string(filepath.Separator))
	if file.Location == "workshop" || strings.EqualFold(topLevel, "workshop") {
		result.Reason = "workshop_read_only"
		return result
	}
	if !mcpModLocalLocation(rel) || !filepath.IsAbs(root.Name()) {
		result.Reason = errModMCPUnsafePath.Error()
		return result
	}
	if err := checkMCPModParent(root, rel, false); err != nil {
		result.Reason = mcpModChangeReason(err)
		return result
	}
	info, err := root.Lstat(rel)
	if err != nil || !info.Mode().IsRegular() || info.Size() != cache.Size || !info.ModTime().Equal(cache.ModTime) {
		result.Reason = errModMCPStale.Error()
		return result
	}

	nextPath, err := op(file.Path, func(src, dst string) error {
		return moveMCPModFile(ctx, root, src, dst, &result.Warnings)
	})
	if err != nil {
		result.Reason = mcpModChangeReason(err)
		return result
	}
	if nextPath == file.Path {
		result.Status = "unchanged"
		return result
	}
	result.Status = "changed"
	result.Filename = filepath.Base(nextPath)
	if updated, ok := a.vpkCache.Load(nextPath); ok {
		current := updated.(*VPKFileCache).File
		result.Enabled = &current.Enabled
	} else {
		result.ModID = ""
		result.Warnings = append(result.Warnings, "mod_cache_unavailable")
	}
	return result
}

// A writable path is a VPK at the root or in the disabled subtree.
func mcpModLocalLocation(rel string) bool {
	first, _, nested := strings.Cut(rel, string(filepath.Separator))
	return filepath.IsLocal(rel) && rel != "." && (!nested || strings.EqualFold(first, "disabled"))
}

func validMCPModFilename(name string) bool {
	return name != "" && filepath.IsLocal(name) && !strings.ContainsAny(name, "<>:\"/\\|?*") &&
		strings.TrimSpace(name) == name && !strings.HasSuffix(name, ".") &&
		strings.IndexFunc(name, unicode.IsControl) == -1 && windowsPathLength(name) <= windowsMaxFilenameLength
}

func checkMCPModParent(root *os.Root, rel string, createDisabled bool) error {
	dir := filepath.Dir(rel)
	if dir == "." {
		return nil
	}
	if err := checkMCPModParent(root, dir, false); err != nil {
		return err
	}
	info, err := root.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) && createDisabled && dir == "disabled" {
		if err := root.Mkdir(dir, 0755); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err = root.Lstat(dir)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || isDroppedLinkMode(info.Mode()) {
		return errModMCPUnsafePath
	}
	return nil
}

func moveMCPModFile(ctx context.Context, root *os.Root, src, dst string, warnings *[]string) error {
	if src == dst {
		return nil
	}
	from, srcErr := filepath.Rel(root.Name(), src)
	to, dstErr := filepath.Rel(root.Name(), dst)
	if srcErr != nil || dstErr != nil || !mcpModLocalLocation(from) || !mcpModLocalLocation(to) {
		return errModMCPUnsafePath
	}
	if !validMCPModFilename(filepath.Base(to)) || validateWindowsRenamePath(dst, filepath.Base(to)) != nil {
		return errModMCPInvalidName
	}
	if err := checkMCPModParent(root, to, true); err != nil {
		return err
	}

	sidecars := make([][2]string, 0, len(vpkSidecarExtensions))
	fromBase := strings.TrimSuffix(from, filepath.Ext(from))
	toBase := strings.TrimSuffix(to, filepath.Ext(to))
	targets := []string{to}
	if fromBase != toBase {
		for _, ext := range vpkSidecarExtensions {
			sideFrom, sideTo := fromBase+ext, toBase+ext
			targets = append(targets, sideTo)
			info, err := root.Lstat(sideFrom)
			switch {
			case errors.Is(err, os.ErrNotExist):
				continue
			case err != nil:
				return err
			case !info.Mode().IsRegular():
				return errModMCPUnsafePath
			}
			sidecars = append(sidecars, [2]string{sideFrom, sideTo})
		}
	}
	for _, target := range targets {
		if _, err := root.Lstat(target); err == nil {
			return errModMCPNameConflict
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if ctx.Err() != nil || mcpModWriteClientKey(ctx) == "" {
		return errModMCPCanceled
	}
	if err := commitMCPModMove(root, from, to); err != nil {
		return err
	}
	// Complete this item's sidecars after the VPK has moved, even if the call is canceled.
	for _, pair := range sidecars {
		if err := commitMCPModMove(root, pair[0], pair[1]); err != nil {
			*warnings = append(*warnings, "sidecar_move_failed")
			break
		}
	}
	return nil
}

func commitMCPModMove(root *os.Root, from, to string) error {
	if goruntime.GOOS == "windows" {
		return commitDropFile(filepath.Join(root.Name(), from), filepath.Join(root.Name(), to))
	}
	if err := root.Link(from, to); err != nil {
		return err
	}
	if err := root.Remove(from); err != nil {
		_ = root.Remove(to)
		return err
	}
	return nil
}

func mcpModChangeReason(err error) string {
	switch {
	case errors.Is(err, errModMCPNameConflict), errors.Is(err, os.ErrExist):
		return errModMCPNameConflict.Error()
	case errors.Is(err, errModMCPInvalidName), errors.Is(err, errModMCPUnsafePath), errors.Is(err, errModMCPCanceled):
		return err.Error()
	case errors.Is(err, os.ErrNotExist):
		return errModMCPStale.Error()
	default:
		return "file_operation_failed"
	}
}
