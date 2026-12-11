package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/panjf2000/ants/v2"
)

const (
	mcpLoopbackHost     = "127.0.0.1"
	mcpDefaultPort      = 19528
	mcpEndpointPath     = "/mcp"
	mcpReadTimeout      = 10 * time.Second
	mcpRequestTimeout   = 35 * time.Second
	mcpRequestBodyLimit = 32 << 10
	mcpResponseLimit    = 3 << 20
	mcpConcurrentLimit  = 8

	mcpWorkshopResolveTool           = "workshop_resolve"
	mcpWorkshopEnqueueDownloadsTool  = "workshop_enqueue_downloads"
	mcpWorkshopGetDownloadStatusTool = "workshop_get_download_status"
	mcpModListTool                   = "mod_list"
	mcpModListTagsTool               = "mod_list_tags"
	mcpModSetEnabledTool             = "mod_set_enabled"
	mcpModSetTagsTool                = "mod_set_tags"
	mcpModRenameTool                 = "mod_rename"
)

type MCPSettings struct {
	Enabled           bool `json:"enabled"`
	WorkshopAccess    bool `json:"workshopAccess"`
	ModDownloadAccess bool `json:"modDownloadAccess"`
	ModReadAccess     bool `json:"modReadAccess"`
	ModWriteAccess    bool `json:"modWriteAccess"`
	Port              int  `json:"port"`
}

func (settings MCPSettings) normalized() MCPSettings {
	if settings.Port < 1 || settings.Port > 65535 {
		settings.Port = mcpDefaultPort
	}
	// A write uses a reference issued through the read permission.
	settings.ModWriteAccess = settings.ModWriteAccess && settings.ModReadAccess
	return settings
}

func mcpListenAddress(port int) string {
	return net.JoinHostPort(mcpLoopbackHost, strconv.Itoa(port))
}

func mcpEndpointURL(address string) string {
	return "http://" + address + mcpEndpointPath
}

type MCPStatus struct {
	Settings MCPSettings `json:"settings"`
	Running  bool        `json:"running"`
	URL      string      `json:"url"`
	HasToken bool        `json:"hasToken"`
	Error    string      `json:"error,omitempty"`
}

type mcpRuntime struct {
	server                *http.Server
	listener              net.Listener
	address               string
	handler               http.Handler
	requests              chan struct{}
	scope                 context.Context
	revoke                context.CancelFunc
	workshopScope         mcpPermissionScope
	modDownloadScope      mcpPermissionScope
	modDownloadGeneration string
	modReadScope          mcpPermissionScope
	modReadGeneration     string
	modWriteScope         mcpPermissionScope
}

type mcpPermissionScope struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func (scope *mcpPermissionScope) reset(parent context.Context) {
	if scope.cancel != nil {
		scope.cancel()
	}
	scope.ctx, scope.cancel = context.WithCancel(parent)
}

func (server *mcpRuntime) resetAccess() {
	if server.revoke != nil {
		server.revoke()
	}
	server.scope, server.revoke = context.WithCancel(context.Background())
	server.workshopScope.reset(server.scope)
	server.resetModDownloadAccess()
	server.resetModReadAccess()
	server.modWriteScope.reset(server.scope)
}

func (server *mcpRuntime) resetModDownloadAccess() {
	server.modDownloadScope.reset(server.scope)
	server.modDownloadGeneration = rand.Text()
}

func (server *mcpRuntime) resetModReadAccess() {
	server.modReadScope.reset(server.scope)
	server.modReadGeneration = rand.Text()
}

func (server *mcpRuntime) close() {
	server.revoke()
	_ = server.server.Close()
	_ = server.listener.Close()
}

type mcpAccessKey struct{}

type mcpPermissions uint32

const (
	mcpWorkshopPermission mcpPermissions = 1 << iota
	mcpModDownloadPermission
	mcpModReadPermission
	mcpModWritePermission
	mcpAllPermissions = mcpWorkshopPermission | mcpModDownloadPermission | mcpModReadPermission | mcpModWritePermission
)

type mcpRequestAccess struct {
	ctx                  context.Context
	scope                context.Context
	workshopScope        context.Context
	modDownloadScope     context.Context
	modReadScope         context.Context
	modWriteScope        context.Context
	workshopClientKey    string
	modDownloadClientKey string
	modClientKey         string
	granted              mcpPermissions
	usedPermissions      atomic.Uint32
}

func (access *mcpRequestAccess) permissionChanged() bool {
	used := mcpPermissions(access.usedPermissions.Load())
	return (used&mcpWorkshopPermission != 0 && access.workshopScope.Err() != nil) ||
		(used&mcpModDownloadPermission != 0 && access.modDownloadScope.Err() != nil) ||
		(used&mcpModReadPermission != 0 && access.modReadScope.Err() != nil) ||
		(used&mcpModWritePermission != 0 && access.modWriteScope.Err() != nil)
}

func mcpWorkshopClientKey(ctx context.Context) string {
	access, ok := ctx.Value(mcpAccessKey{}).(*mcpRequestAccess)
	if !ok {
		return ""
	}
	return access.workshopClientKey
}

func mcpModDownloadClientKey(ctx context.Context) string {
	access, ok := ctx.Value(mcpAccessKey{}).(*mcpRequestAccess)
	if !ok || access.granted&mcpModDownloadPermission == 0 || access.modDownloadScope.Err() != nil ||
		access.ctx.Err() != nil || ctx.Err() != nil {
		return ""
	}
	return access.modDownloadClientKey
}

func mcpModReadClientKey(ctx context.Context) string {
	return mcpModClientKey(ctx, false)
}

func mcpModWriteClientKey(ctx context.Context) string {
	return mcpModClientKey(ctx, true)
}

func mcpModClientKey(ctx context.Context, write bool) string {
	access, ok := ctx.Value(mcpAccessKey{}).(*mcpRequestAccess)
	if !ok || access.granted&mcpModReadPermission == 0 || access.modReadScope.Err() != nil ||
		access.ctx.Err() != nil || ctx.Err() != nil {
		return ""
	}
	if write && (access.granted&mcpModWritePermission == 0 || access.modWriteScope.Err() != nil) {
		return ""
	}
	return access.modClientKey
}

func (a *App) GetMCPStatus() MCPStatus {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	return a.mcpStatusLocked()
}

func (a *App) mcpStatusLocked() MCPStatus {
	a.mu.RLock()
	defer a.mu.RUnlock()
	settings := a.mcpSettings.normalized()
	address := mcpListenAddress(settings.Port)
	if a.mcpRuntime != nil {
		address = a.mcpRuntime.address
	}
	return MCPStatus{
		Settings: settings,
		Running:  a.mcpRuntime != nil,
		URL:      mcpEndpointURL(address),
		HasToken: a.mcpTokenDigest != "",
		Error:    a.mcpError,
	}
}

func (a *App) SetMCPSettings(settings MCPSettings) (MCPStatus, error) {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	if settings.Port < 0 || settings.Port > 65535 {
		return a.mcpStatusLocked(), errors.New("MCP 端口必须是 1 到 65535 之间的整数")
	}
	settings = settings.normalized()

	previous := a.mcpSettings.normalized()
	active := a.mcpRuntime
	var replacement *mcpRuntime
	var startErr error
	if settings.Enabled && !a.mcpShuttingDown && (active == nil || mcpListenAddress(settings.Port) != active.address) {
		replacement, startErr = a.openMCPLocked(settings.Port)
		if startErr != nil && active != nil {
			a.mcpError = startErr.Error()
			return a.mcpStatusLocked(), nil
		}
	}
	if settings != a.mcpSettings {
		if err := a.saveMCPConfigLocked(settings, a.mcpTokenDigest); err != nil {
			if replacement != nil {
				replacement.close()
			}
			return a.mcpStatusLocked(), err
		}
	}
	switch {
	case !settings.Enabled:
		a.stopMCPLocked()
		a.mcpError = ""
	case startErr != nil:
		a.mcpError = startErr.Error()
	case replacement != nil:
		a.mcpRuntime = replacement
		a.mcpError = ""
		if active != nil {
			active.close()
		}
	case active != nil:
		a.mcpError = ""
		if settings.WorkshopAccess != previous.WorkshopAccess {
			active.workshopScope.reset(active.scope)
		}
		if settings.ModDownloadAccess != previous.ModDownloadAccess {
			active.resetModDownloadAccess()
		}
		if settings.ModReadAccess != previous.ModReadAccess {
			active.resetModReadAccess()
		}
		if settings.ModWriteAccess != previous.ModWriteAccess {
			active.modWriteScope.reset(active.scope)
		}
	}
	return a.mcpStatusLocked(), nil
}

func (a *App) RotateMCPToken() (string, error) {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()

	token := rand.Text()
	if err := a.saveMCPConfigLocked(a.mcpSettings, mcpDigest(token)); err != nil {
		return "", err
	}
	if a.mcpRuntime != nil {
		a.mcpRuntime.resetAccess()
	}
	return token, nil
}

func (a *App) RevokeMCPToken() (MCPStatus, error) {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()

	if err := a.saveMCPConfigLocked(a.mcpSettings, ""); err != nil {
		return a.mcpStatusLocked(), err
	}
	if a.mcpRuntime != nil {
		a.mcpRuntime.resetAccess()
	}
	return a.mcpStatusLocked(), nil
}

// Call with mcpMu held so persisted credentials and runtime access change together.
func (a *App) saveMCPConfigLocked(settings MCPSettings, digest string) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()

	settings = settings.normalized()
	snapshot := a.snapshotConfigLocked()
	snapshot.MCPSettings = settings
	snapshot.MCPTokenDigest = digest
	if err := a.writeConfigFileLocked(snapshot); err != nil {
		return errors.New("保存 MCP 设置失败，请重试")
	}
	a.mcpSettings = settings
	a.mcpTokenDigest = digest
	return nil
}

func mcpDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func normalizeMCPTokenDigest(digest string) string {
	data, err := hex.DecodeString(digest)
	if err != nil || len(data) != sha256.Size {
		return ""
	}
	return hex.EncodeToString(data)
}

func (a *App) startMCPFromConfig() {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	if a.mcpSettings.Enabled && a.mcpRuntime == nil && !a.mcpShuttingDown {
		runtime, err := a.openMCPLocked(a.mcpSettings.normalized().Port)
		if err != nil {
			a.mcpError = err.Error()
			return
		}
		a.mcpRuntime = runtime
		a.mcpError = ""
	}
}

func (a *App) ShutdownMCP(_ context.Context) {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	a.mcpShuttingDown = true
	a.stopMCPLocked()
}

// Requests are admitted only after the caller publishes the returned runtime.
func (a *App) openMCPLocked(port int) (*mcpRuntime, error) {
	listener, err := net.Listen("tcp4", mcpListenAddress(port))
	if err != nil {
		return nil, fmt.Errorf("无法监听 MCP 端口 %d，请检查该端口是否被占用或受系统限制。", port)
	}

	runtime := &mcpRuntime{
		listener: listener,
		address:  listener.Addr().String(),
		requests: make(chan struct{}, mcpConcurrentLimit),
	}
	runtime.resetAccess()
	if active := a.mcpRuntime; active != nil {
		runtime.handler = active.handler
	}
	if runtime.handler == nil {
		// Workshop cursors and image references are shared by both views that expose them.
		workshop := &workshopMCPTools{app: a}
		runtime.handler = newMCPHandler(workshop.register, a.registerWorkshopDownloadMCPTools, a.registerModReadMCPTools, a.registerModWriteMCPTools)
	}
	runtime.server = &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a.serveMCP(w, r, runtime, runtime.handler)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       mcpReadTimeout,
		WriteTimeout:      mcpReadTimeout + mcpRequestTimeout,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
	if err := ants.Submit(func() {
		err := runtime.server.Serve(listener)
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return
		}
		a.mcpMu.Lock()
		defer a.mcpMu.Unlock()
		if a.mcpRuntime == runtime {
			a.stopMCPLocked()
			a.mcpError = "MCP 服务已停止，请重新启用后重试。"
		}
	}); err != nil {
		runtime.close()
		return nil, errors.New("启动 MCP 服务失败，请重试。")
	}
	return runtime, nil
}

func (a *App) stopMCPLocked() {
	runtime := a.mcpRuntime
	if runtime == nil {
		return
	}
	a.mcpRuntime = nil
	runtime.close()
}

func newMCPHandler(registerWorkshop, registerModDownload, registerModRead, registerModWrite func(*mcp.Server)) http.Handler {
	options := &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	}
	impl := &mcp.Implementation{Name: "lytvpk", Title: "LytVPK", Version: AppVersion}
	toolGroups := []struct {
		permission mcpPermissions
		register   func(*mcp.Server)
	}{
		{mcpWorkshopPermission, registerWorkshop},
		{mcpModDownloadPermission, registerModDownload},
		{mcpModReadPermission, registerModRead},
		{mcpModWritePermission, registerModWrite},
	}
	servers := make(map[mcpPermissions]*mcp.Server)
	for permissions := mcpPermissions(0); permissions <= mcpAllPermissions; permissions++ {
		if permissions&mcpModWritePermission != 0 && permissions&mcpModReadPermission == 0 {
			continue
		}
		server := mcp.NewServer(impl, options)
		for _, group := range toolGroups {
			if permissions&group.permission != 0 {
				group.register(server)
			}
		}
		server.AddReceivingMiddleware(mcpRequestCancellation)
		servers[permissions] = server
	}
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		access, ok := r.Context().Value(mcpAccessKey{}).(*mcpRequestAccess)
		if !ok {
			return servers[0]
		}
		return servers[access.granted]
	}, &mcp.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		MaxRequestBodyBytes:          mcpRequestBodyLimit,
		PropagateRequestCancellation: true,
	})
}

func mcpMethodPermissions(method string, req mcp.Request) mcpPermissions {
	if method == "tools/list" {
		return mcpAllPermissions
	}
	if call, ok := req.(*mcp.CallToolRequest); ok && call.Params != nil {
		switch call.Params.Name {
		case mcpWorkshopResolveTool, mcpWorkshopEnqueueDownloadsTool, mcpWorkshopGetDownloadStatusTool:
			return mcpModDownloadPermission
		case mcpModListTool, mcpModListTagsTool:
			return mcpModReadPermission
		case mcpModSetEnabledTool, mcpModSetTagsTool, mcpModRenameTool:
			return mcpModReadPermission | mcpModWritePermission
		default:
			return mcpWorkshopPermission
		}
	}
	return 0
}

// Older MCP protocol versions detach the SDK handler from the HTTP request's
// cancellation. Restore it while preserving the SDK's request context values.
func mcpRequestCancellation(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		access, ok := ctx.Value(mcpAccessKey{}).(*mcpRequestAccess)
		if !ok {
			return nil, errors.New("MCP request authorization is missing")
		}
		if err := access.ctx.Err(); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(access.ctx, cancel)
		defer stop()
		permissions := mcpMethodPermissions(method, req)
		access.usedPermissions.Or(uint32(permissions))
		if access.scope.Err() != nil || access.permissionChanged() {
			return nil, context.Canceled
		}
		if permissions&mcpWorkshopPermission != 0 {
			stop := context.AfterFunc(access.workshopScope, cancel)
			defer stop()
		}
		if permissions&mcpModDownloadPermission != 0 {
			stop := context.AfterFunc(access.modDownloadScope, cancel)
			defer stop()
		}
		if permissions&mcpModReadPermission != 0 {
			stop := context.AfterFunc(access.modReadScope, cancel)
			defer stop()
		}
		if permissions&mcpModWritePermission != 0 {
			stop := context.AfterFunc(access.modWriteScope, cancel)
			defer stop()
		}
		result, err := next(ctx, method, req)
		if denied := access.ctx.Err(); denied != nil {
			return nil, denied
		}
		if access.scope.Err() != nil || access.permissionChanged() {
			return nil, context.Canceled
		}
		return result, err
	}
}

func (a *App) serveMCP(w http.ResponseWriter, r *http.Request, runtime *mcpRuntime, handler http.Handler) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Host != runtime.address || len(r.Header.Values("Origin")) != 0 {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if r.URL.Path != mcpEndpointPath || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		http.NotFound(w, r)
		return
	}

	a.mcpMu.Lock()
	if a.mcpRuntime != runtime {
		a.mcpMu.Unlock()
		http.Error(w, "Service unavailable", http.StatusServiceUnavailable)
		return
	}
	if !authorizedMCPRequest(r, a.mcpTokenDigest) {
		a.mcpMu.Unlock()
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	access := &mcpRequestAccess{
		scope:             runtime.scope,
		workshopScope:     runtime.workshopScope.ctx,
		modDownloadScope:  runtime.modDownloadScope.ctx,
		modReadScope:      runtime.modReadScope.ctx,
		modWriteScope:     runtime.modWriteScope.ctx,
		workshopClientKey: mcpDigest("lytvpk-workshop-client:" + a.mcpTokenDigest),
	}
	if a.mcpSettings.WorkshopAccess {
		access.granted |= mcpWorkshopPermission
	}
	if a.mcpSettings.ModDownloadAccess {
		access.granted |= mcpModDownloadPermission
		access.modDownloadClientKey = mcpDigest("lytvpk-mod-download-client:" + a.mcpTokenDigest + ":" + runtime.modDownloadGeneration)
	}
	if a.mcpSettings.ModReadAccess {
		access.granted |= mcpModReadPermission
		access.modClientKey = mcpDigest("lytvpk-mod-client:" + a.mcpTokenDigest + ":" + runtime.modReadGeneration)
		if a.mcpSettings.ModWriteAccess {
			access.granted |= mcpModWritePermission
		}
	}
	a.mcpMu.Unlock()

	select {
	case runtime.requests <- struct{}{}:
		defer func() { <-runtime.requests }()
	default:
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Too many requests", http.StatusTooManyRequests)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), mcpRequestTimeout)
	defer cancel()
	stop := context.AfterFunc(access.scope, cancel)
	defer stop()
	access.ctx = ctx
	req := r.Clone(context.WithValue(ctx, mcpAccessKey{}, access))
	req.Header.Del("Authorization")

	response := &mcpResponse{header: make(http.Header)}
	handler.ServeHTTP(response, req)
	switch {
	case access.scope.Err() != nil || access.permissionChanged():
		http.Error(w, "MCP access changed", http.StatusForbidden)
	case r.Context().Err() != nil:
		return
	case ctx.Err() != nil:
		http.Error(w, "MCP request timed out", http.StatusGatewayTimeout)
	case response.overflow:
		http.Error(w, "MCP response too large", http.StatusBadGateway)
	default:
		response.send(w)
	}
}

func authorizedMCPRequest(r *http.Request, digest string) bool {
	headers := r.Header.Values("Authorization")
	if digest == "" || len(headers) != 1 {
		return false
	}
	scheme, token, ok := strings.Cut(headers[0], " ")
	return ok && strings.EqualFold(scheme, "Bearer") && token != "" &&
		subtle.ConstantTimeCompare([]byte(mcpDigest(token)), []byte(digest)) == 1
}

// Buffer one bounded result so a request invalidated during execution cannot
// send tool data after the permission or the token changes.
type mcpResponse struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	overflow bool
}

func (r *mcpResponse) Header() http.Header { return r.header }

func (r *mcpResponse) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *mcpResponse) Write(data []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	if r.overflow || len(data) > mcpResponseLimit-r.body.Len() {
		r.overflow = true
		return 0, errors.New("MCP response exceeded limit")
	}
	return r.body.Write(data)
}

func (r *mcpResponse) send(w http.ResponseWriter) {
	for key, values := range r.header {
		w.Header()[key] = values
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.status != 0 {
		w.WriteHeader(r.status)
	}
	if r.body.Len() > 0 {
		_, _ = w.Write(r.body.Bytes())
	}
}
