package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const workshopMCPDownloadLimit = 100

type workshopMCPDownloadCandidate struct {
	details    WorkshopFileDetails
	mayReplace bool
	taskID     string
}

type workshopMCPDownloadPlan struct {
	mu         sync.Mutex
	root       string
	candidates map[string]workshopMCPDownloadCandidate
}

type workshopMCPDownloadTools struct {
	app *App
}

type workshopMCPEnqueueInput struct {
	ResolveID          string   `json:"resolve_id" jsonschema:"本次 workshop_resolve 返回的解析 ID。"`
	WorkshopIDs        []string `json:"workshop_ids" jsonschema:"用户已在当前 AI 对话确认下载的具体工坊 ID。只提交本次解析中选中的可下载项。"`
	ReplaceWorkshopIDs []string `json:"replace_workshop_ids,omitempty" jsonschema:"所选条目中用户已明确同意可能替换已有 MOD 的工坊 ID。必须先提示对应条目，再等用户确认。"`
}

type workshopMCPEnqueueResult struct {
	WorkshopID string `json:"workshop_id"`
	TaskID     string `json:"task_id,omitempty"`
	Status     string `json:"status" jsonschema:"created（已保存新任务）、already_enqueued（已有任务）或 failed（入队失败）。"`
	Reason     string `json:"reason,omitempty"`
}

type workshopMCPEnqueueOutput struct {
	Items []workshopMCPEnqueueResult `json:"items"`
}

type workshopMCPDownloadStatusInput struct {
	TaskIDs []string `json:"task_ids" jsonschema:"要查询的一个或多个下载任务 ID，最多 100 个。使用下载队列的任务 ID。"`
}

type workshopMCPDownloadStatus struct {
	TaskID          string `json:"task_id"`
	WorkshopID      string `json:"workshop_id,omitempty"`
	Title           string `json:"title,omitempty"`
	Status          string `json:"status"`
	Progress        int    `json:"progress"`
	DownloadedBytes int64  `json:"downloaded_bytes"`
	TotalBytes      int64  `json:"total_bytes"`
	Speed           string `json:"speed,omitempty"`
	FailureReason   string `json:"failure_reason,omitempty" jsonschema:"从下载任务错误归类出的可读原因，省略本地路径、完整地址和凭据。"`
}

type workshopMCPDownloadStatusOutput struct {
	Tasks []workshopMCPDownloadStatus `json:"tasks"`
}

func (a *App) registerWorkshopDownloadMCPTools(server *mcp.Server) {
	h := &workshopMCPDownloadTools{app: a}
	openWorld := true
	localOnly := false
	mcp.AddTool(server, &mcp.Tool{
		Name:        mcpWorkshopResolveTool,
		Description: "解析公开的 L4D2 工坊 ID 或 Steam 链接，每组返回主物品和直接子物品，包括合集子项和普通 MOD 的必需物品。列出可下载项和不可下载原因。解析不会创建任务。向用户展示标题、ID、大小和可能替换的已有 MOD，等用户在当前对话确认选定项后才可入队。工坊标题由作者提供。",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &openWorld},
	}, h.resolve)
	mcp.AddTool(server, &mcp.Tool{
		Name:        mcpWorkshopEnqueueDownloadsTool,
		Description: "将用户在当前 AI 对话中明确确认的具体条目加入 LytVPK 下载队列。调用前必须等用户确认当前解析结果中的选定项，有可能替换已有 MOD 时先说明涉及哪些条目，并等用户明确同意替换。没有确认时请先询问用户。只提交已确认的工坊 ID，使用本批解析 ID。",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &openWorld, IdempotentHint: true, OpenWorldHint: &openWorld},
	}, h.enqueue)
	mcp.AddTool(server, &mcp.Tool{
		Name:        mcpWorkshopGetDownloadStatusTool,
		Description: "按任务 ID 查询 LytVPK 下载队列中的任务状态、进度、字节数、速度和失败原因。任务 ID 来自入队结果或现有下载队列。",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &localOnly},
	}, h.status)
}

func (h *workshopMCPDownloadTools) enqueue(ctx context.Context, _ *mcp.CallToolRequest, input workshopMCPEnqueueInput) (*mcp.CallToolResult, workshopMCPEnqueueOutput, error) {
	var out workshopMCPEnqueueOutput
	clientKey := mcpModDownloadClientKey(ctx)
	if clientKey == "" {
		return nil, out, errors.New("PERMISSION_DENIED: MOD 下载权限不可用")
	}
	if input.ResolveID == "" || len(input.WorkshopIDs) == 0 || len(input.WorkshopIDs) > workshopMCPDownloadLimit || len(input.ReplaceWorkshopIDs) > len(input.WorkshopIDs) {
		return nil, out, errors.New("INVALID_ARGUMENT: 请提供解析 ID 和 1 至 100 个已确认的工坊 ID")
	}
	plan, ok := h.app.mcpDownloadPlans.get(input.ResolveID, clientKey, "")
	if !ok {
		return nil, out, errors.New("RESOLVE_EXPIRED: 请重新解析并确认选中的项目")
	}
	plan.mu.Lock()
	defer plan.mu.Unlock()

	ids, replacements, err := plan.selected(input)
	if err != nil {
		return nil, out, err
	}
	out.Items = make([]workshopMCPEnqueueResult, 0, len(ids))
	for _, id := range ids {
		entry := plan.candidates[id]
		if entry.taskID != "" {
			out.Items = append(out.Items, workshopMCPEnqueueResult{WorkshopID: id, TaskID: entry.taskID, Status: "already_enqueued"})
			continue
		}
		taskID, created, err := h.app.enqueueMCPWorkshopDownload(ctx, entry.details, plan.root, replacements[id])
		if err != nil {
			out.Items = append(out.Items, workshopMCPEnqueueResult{WorkshopID: id, Status: "failed", Reason: workshopMCPEnqueueError(err)})
			continue
		}
		entry.taskID = taskID
		plan.candidates[id] = entry
		status := "already_enqueued"
		if created {
			status = "created"
		}
		out.Items = append(out.Items, workshopMCPEnqueueResult{WorkshopID: id, TaskID: taskID, Status: status})
	}
	return nil, out, nil
}

func (p *workshopMCPDownloadPlan) selected(input workshopMCPEnqueueInput) ([]string, map[string]bool, error) {
	ids := make([]string, 0, len(input.WorkshopIDs))
	selected := make(map[string]bool, len(input.WorkshopIDs))
	for _, rawID := range input.WorkshopIDs {
		id, valid := workshopMCPCanonicalID(rawID)
		if _, available := p.candidates[id]; !valid || !available {
			return nil, nil, errors.New("INVALID_SELECTION: 只能添加本次解析中可下载且已确认的工坊项目")
		}
		if !selected[id] {
			selected[id] = true
			ids = append(ids, id)
		}
	}
	replacements := make(map[string]bool, len(input.ReplaceWorkshopIDs))
	for _, rawID := range input.ReplaceWorkshopIDs {
		id, valid := workshopMCPCanonicalID(rawID)
		if !valid || !selected[id] || !p.candidates[id].mayReplace {
			return nil, nil, errors.New("INVALID_SELECTION: 替换确认仅适用于本批选中且标记可能替换的项目")
		}
		replacements[id] = true
	}
	for _, id := range ids {
		entry := p.candidates[id]
		if entry.taskID == "" && entry.mayReplace && !replacements[id] {
			return nil, nil, fmt.Errorf("REPLACEMENT_CONFIRMATION_REQUIRED: 工坊 %s 可能替换已有 MOD，请先提示用户并等待明确确认", id)
		}
	}
	return ids, replacements, nil
}

func workshopMCPEnqueueError(err error) string {
	switch {
	case errors.Is(err, errMCPWorkshopDownloadRootChanged):
		return "下载目录不可用或已变化。请检查管理器设置，重新解析并确认后再试。"
	case errors.Is(err, errMCPWorkshopReplacementConfirmation):
		return "目标已有 MOD。请重新解析，告知用户可能替换的项目并等待明确确认。"
	case errors.Is(err, errMCPWorkshopDownloadSave):
		return "下载任务保存失败，请检查管理器能否写入任务记录。"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "请求已取消或超时，请检查已返回的任务后重试。"
	default:
		return "管理器无法添加下载任务，请在下载页查看或稍后重试。"
	}
}

func (h *workshopMCPDownloadTools) status(ctx context.Context, _ *mcp.CallToolRequest, input workshopMCPDownloadStatusInput) (*mcp.CallToolResult, workshopMCPDownloadStatusOutput, error) {
	var out workshopMCPDownloadStatusOutput
	if mcpModDownloadClientKey(ctx) == "" {
		return nil, out, errors.New("PERMISSION_DENIED: MOD 下载权限不可用")
	}
	if len(input.TaskIDs) == 0 || len(input.TaskIDs) > workshopMCPDownloadLimit {
		return nil, out, errors.New("INVALID_ARGUMENT: 请提供 1 至 100 个任务 ID")
	}
	ids := make([]string, 0, len(input.TaskIDs))
	requested := make(map[string]*DownloadTask, len(input.TaskIDs))
	for _, rawID := range input.TaskIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || len(id) > 128 || strings.ContainsFunc(id, func(r rune) bool {
			return (r < '0' || r > '9') && r != '-'
		}) {
			return nil, out, errors.New("INVALID_ARGUMENT: 下载任务 ID 格式无效")
		}
		if _, exists := requested[id]; !exists {
			requested[id] = nil
			ids = append(ids, id)
		}
	}
	for _, task := range h.app.GetDownloadTasks() {
		if _, exists := requested[task.ID]; exists {
			requested[task.ID] = task
		}
	}
	out.Tasks = make([]workshopMCPDownloadStatus, 0, len(ids))
	for _, id := range ids {
		task := requested[id]
		if task == nil {
			out.Tasks = append(out.Tasks, workshopMCPDownloadStatus{TaskID: id, Status: "not_found"})
			continue
		}
		out.Tasks = append(out.Tasks, workshopMCPDownloadStatus{
			TaskID: id, WorkshopID: task.WorkshopID, Title: workshopMCPText(task.Title, 300),
			Status: task.Status, Progress: task.Progress, DownloadedBytes: task.DownloadedSize,
			TotalBytes: task.TotalSize, Speed: task.Speed, FailureReason: workshopMCPDownloadFailure(task),
		})
	}
	return nil, out, nil
}

// Worker errors may contain local paths and signed CDN URLs. Report actionable
// classes here and leave the full error in the desktop task list.
func workshopMCPDownloadFailure(task *DownloadTask) string {
	if task.Status == "cancelled" {
		return "下载已取消"
	}
	if task.Status != "failed" && task.Status != "failing" {
		return ""
	}
	cause := workshopMCPDownloadErrorCause(strings.TrimSpace(task.Error))
	switch cause {
	case io.ErrUnexpectedEOF.Error():
		return "工坊下载响应提前结束，文件未传完（unexpected EOF）"
	case io.EOF.Error():
		return "工坊下载连接提前结束（EOF）"
	case "incomplete chunked download":
		return "工坊文件分块下载未完成"
	case context.DeadlineExceeded.Error(), "context deadline exceeded (Client.Timeout exceeded while awaiting headers)",
		"context deadline exceeded (Client.Timeout or context cancellation while reading body)",
		"net/http: timeout awaiting response headers", "net/http: TLS handshake timeout", "i/o timeout":
		return "连接工坊下载服务器超时"
	case "Root directory not set":
		return "未设置下载目录"
	case "Download URL is empty":
		return "工坊文件缺少下载地址"
	case errMCPWorkshopDownloadURL.Error():
		return "工坊文件的下载地址不受支持"
	case errMCPWorkshopReplacementConfirmation.Error():
		return "目标已有 MOD，需要重新解析并确认可能的替换"
	case "上次下载异常中断":
		return "上次下载异常中断"
	case "安装结果未确认":
		return "安装结果未确认"
	case "无法识别保存的下载任务状态":
		return "无法识别保存的下载任务状态"
	}
	for _, prefix := range []string{"HTTP status: ", "range probe HTTP status: ", "unexpected status: "} {
		if value, ok := strings.CutPrefix(cause, prefix); ok && len(value) == 3 {
			if status, err := strconv.Atoi(value); err == nil && status >= 100 && status <= 599 {
				return fmt.Sprintf("工坊下载服务器返回 HTTP %d", status)
			}
		}
	}
	switch {
	case strings.HasPrefix(cause, errDownloadProxy.Error()+"，"):
		return "工坊下载代理请求失败，请检查代理设置"
	case strings.HasPrefix(cause, "无法保存下载任务记录:"):
		return "无法保存下载任务记录"
	case strings.HasPrefix(cause, "Failed to create temp dir:"):
		return "无法创建下载暂存目录"
	case strings.HasPrefix(cause, "Rename failed:"):
		return "无法将下载文件移到目标位置"
	case strings.HasPrefix(cause, "download size mismatch: expected "),
		strings.HasPrefix(cause, "block ") && strings.Contains(cause, " size mismatch: expected "),
		cause == "final size mismatch for chunked download":
		return "下载文件大小校验失败"
	case (strings.HasPrefix(cause, "dial tcp") || strings.HasPrefix(cause, "read tcp") || strings.HasPrefix(cause, "write tcp")) &&
		strings.HasSuffix(cause, ": i/o timeout"):
		return "连接工坊下载服务器超时"
	default:
		return "下载未完成，详细错误可在 LytVPK 下载任务中查看"
	}
}

// net/http wraps a failure as Get "<URL>": <cause> or Head "<URL>": <cause>.
// Match on the cause so tokens inside a signed URL cannot drive classification.
func workshopMCPDownloadErrorCause(message string) string {
	op, rest, _ := strings.Cut(message, " ")
	if (op != "Get" && op != "Head") || !strings.HasPrefix(rest, "\"") {
		return message
	}
	quotedURL, err := strconv.QuotedPrefix(rest)
	if err != nil {
		return message
	}
	if cause, ok := strings.CutPrefix(rest[len(quotedURL):], ": "); ok {
		return cause
	}
	return message
}

func isWorkshopMCPDownloadURL(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || u.Path == "" || u.Path == "/" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.HasSuffix(host, ".steamusercontent.com") || strings.HasSuffix(host, ".steamcontent.com") || host == "steamuserimages-a.akamaihd.net"
}
