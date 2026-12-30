package app

import (
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	rt "runtime"
	"sync"
	"time"

	"vpk-manager/internal/network"
	"vpk-manager/internal/parser"

	"github.com/go-resty/resty/v2"
	"github.com/panjf2000/ants/v2"
)

// VPKFile 类型别名,用于Wails绑定
type VPKFile = parser.VPKFile

// IPOption 类型别名,用于Wails绑定
type IPOption = network.IPOption

// ServerInfo 服务器信息
type ServerInfo struct {
	Name       string `json:"name"`
	Map        string `json:"map"`
	Players    int    `json:"players"`
	MaxPlayers int    `json:"max_players"`
	GameDir    string `json:"gamedir"`
	Mode       string `json:"mode"`
}

// ProgressInfo 加载进度信息
type ProgressInfo struct {
	Current int    `json:"current"`
	Total   int    `json:"total"`
	Message string `json:"message"`
}

// ErrorInfo 错误信息
type ErrorInfo struct {
	Type          string `json:"type"`
	Message       string `json:"message"`
	File          string `json:"file"`
	ArchiveFormat string `json:"archiveFormat,omitempty"`
}

// VPKFileCache 缓存的VPK文件信息
type VPKFileCache struct {
	File            VPKFile
	ModTime         time.Time
	Size            int64
	ImageModTime    time.Time // 外部图片修改时间
	MetaModTime     time.Time // meta文件修改时间
	MetaSize        int64
	MetaWorkshopID  string          // 原始 meta 身份；与文件名/URL 后备身份分开缓存
	workshopUnbound bool            // 用户主动解绑时不再从文件名或 addonURL 回填
	updateTarget    ModUpdateTarget // 未应用开关和忽略偏好前的待更新版本
	CachedAt        time.Time
	mcpIdentity     string
}

// App struct
type App struct {
	ctx                    context.Context
	vpkCache               sync.Map // map[string]*VPKFileCache, key是文件路径
	mu                     sync.RWMutex
	vpkScanMu              sync.Mutex // 扫描与根目录切换必须串行，先于 mu 获取
	vpkEdits               vpkEditSessions
	configWriteMu          sync.Mutex
	downloadPersistMu      sync.Mutex
	downloadPersistTimer   *time.Timer
	downloadExitMu         sync.Mutex
	downloadExitRequested  bool
	exitMu                 sync.Mutex
	exitInProgress         bool
	rootDir                string
	coverTransport         http.RoundTripper
	updateTransport        http.RoundTripper
	pendingUpdate          updatePackage // mu 保护，下载地址与官方摘要必须一起读取
	goroutinePool          *ants.Pool
	conflictCheckMu        sync.Mutex
	modelStatsScanMu       sync.Mutex
	modelStatsScanRunning  bool
	modelStatsScanID       string
	modelStatsScanRoot     string
	modelStatsScanProgress ProgressInfo
	forceClose             bool
	restyClient            *resty.Client
	proxyServer            *network.ImageProxyServer
	singletonMgr           *SingletonManager // 单例管理器
	serverStorageMu        sync.Mutex
	workshopHistoryMu      sync.Mutex
	microsoftRetryAt       time.Time // mu 保护，微软限流时阻止后续段落继续发送
	modUpdateStoreMu       sync.Mutex
	modUpdateCheck         *modUpdateRun // mu 保护当前目录、线路和开关下共享的检测
	snapshotMu             sync.Mutex
	pendingRestorePlan     *snapshotPendingRestorePlan
	mcpMu                  sync.Mutex
	mcpRuntime             *mcpRuntime
	mcpDownloadPlans       workshopMCPReferences[*workshopMCPDownloadPlan]
	mcpError               string
	mcpShuttingDown        bool

	// 配置项
	modRotationConfig              RotationConfig
	workshopPreferredIP            bool
	workshopDNSConfig              WorkshopDNSConfig
	workshopProxyConfig            network.WorkshopProxyConfig
	workshopNetwork                *workshopNetworkClients
	apiLine                        network.APILine
	apiGeneration                  uint64
	workshopFixedIP                string
	workshopIPOperator             string
	maxConcurrentDownloads         int
	workshopMetaEnabled            bool
	workshopUpdateCheckEnabled     bool
	workshopBrowserTarget          string
	workshopTranslateProvider      string
	workshopTranslateCustomBaseURL string
	workshopTranslateCustomAPIKey  string
	workshopTranslateCustomModelId string
	migrationVersion               int
	defaultDirectory               string
	savedDirectories               []SavedDirectory
	lastActiveDirectory            string
	displayMode                    string
	serverDisplayMode              string
	sortType                       string
	sortOrder                      string
	filterLayoutMode               string
	boxSelectionEnabled            bool
	ctrlClickSelectionEnabled      bool
	theme                          string
	ignoredVersion                 string
	lastUpdateCheckTime            string
	windowState                    WindowState
	configDir                      string
	configPath                     string
	serversPath                    string
	workshopWatchLaterPath         string
	problemScanPath                string
	workshopHistoryPath            string
	snapshotDirectory              string
	mcpSettings                    MCPSettings
	mcpTokenDigest                 string
}

// ConfigFile 定义配置文件结构
type ConfigFile struct {
	APILine                        string                      `json:"apiLine"`
	WorkshopProxy                  network.WorkshopProxyConfig `json:"workshopProxy"`
	WorkshopDNS                    *WorkshopDNSConfig          `json:"workshopDNS,omitempty"`
	ModRotationConfig              RotationConfig              `json:"modRotationConfig"`
	WorkshopPreferredIP            *bool                       `json:"workshopPreferredIP,omitempty"`
	WorkshopFixedIP                *string                     `json:"workshopFixedIP,omitempty"`
	WorkshopIPOperator             string                      `json:"workshopIPOperator,omitempty"`
	MaxConcurrentDownloads         int                         `json:"maxConcurrentDownloads"`
	WorkshopMetaEnabled            *bool                       `json:"workshopMetaEnabled,omitempty"`
	WorkshopUpdateCheckEnabled     *bool                       `json:"workshopUpdateCheckEnabled,omitempty"`
	WorkshopBrowserTarget          *string                     `json:"workshopBrowserTarget,omitempty"`
	WorkshopTranslateProvider      *string                     `json:"workshopTranslateProvider,omitempty"`
	WorkshopTranslateCustomBaseURL string                      `json:"workshopTranslateCustomBaseURL,omitempty"`
	WorkshopTranslateCustomAPIKey  string                      `json:"workshopTranslateCustomAPIKey,omitempty"`
	WorkshopTranslateCustomModelId string                      `json:"workshopTranslateCustomModelId,omitempty"`
	DefaultDirectory               string                      `json:"defaultDirectory"`
	SavedDirectories               []SavedDirectory            `json:"savedDirectories"`
	LastActiveDirectory            string                      `json:"lastActiveDirectory"`
	DisplayMode                    string                      `json:"displayMode"`
	ServerDisplayMode              string                      `json:"serverDisplayMode"`
	SortType                       string                      `json:"sortType"`
	SortOrder                      string                      `json:"sortOrder"`
	FilterLayoutMode               string                      `json:"filterLayoutMode"`
	BoxSelectionEnabled            *bool                       `json:"boxSelectionEnabled,omitempty"`
	CtrlClickSelectionEnabled      *bool                       `json:"ctrlClickSelectionEnabled,omitempty"`
	Theme                          string                      `json:"theme"`
	IgnoredVersion                 string                      `json:"ignoredVersion"`
	LastUpdateCheckTime            string                      `json:"lastUpdateCheckTime"`
	WindowState                    *WindowState                `json:"windowState,omitempty"`
	SnapshotDirectory              string                      `json:"snapshotDirectory,omitempty"`
	MCPSettings                    MCPSettings                 `json:"mcpSettings,omitempty"`
	MCPTokenDigest                 string                      `json:"mcpTokenDigest,omitempty"`
	// v2: localStorage migrated; v3: workshop DNS; v4: sorting; v5: API line.
	// v6: server view; v7: preferred Workshop IP operator; v8: MCP settings.
	// v9: configurable local MCP port.
	// v10: independent MCP MOD download permission.
	// v12: simultaneous download task limit.
	MigrationVersion int `json:"migrationVersion"`
}

// WindowState 记录上次退出时的窗口尺寸与最大化状态，尺寸为 Wails 逻辑像素（96 DPI 基准）
type WindowState struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised,omitempty"`
}

// RotationConfig Mod轮换配置
type RotationConfig struct {
	EnableCharacters bool `json:"enableCharacters"`
	EnableWeapons    bool `json:"enableWeapons"`
}

type SavedDirectory struct {
	Path     string `json:"path"`
	LastUsed string `json:"lastUsed"`
}

type ServerStorage struct {
	Servers       []SavedServer  `json:"servers"`
	RecentServers []RecentServer `json:"recentServers"`
}

type SavedServer struct {
	ID                     string `json:"id,omitempty"`
	Name                   string `json:"name"`
	Address                string `json:"address"`
	Weight                 int    `json:"weight"`
	PanelURL               string `json:"panelUrl,omitempty"`
	PanelPassword          string `json:"panelPassword,omitempty"`
	PanelPasswordEncrypted string `json:"panelPasswordEncrypted,omitempty"`
	PanelPasswordSet       bool   `json:"panelPasswordSet,omitempty"`
	ClearPanelPassword     bool   `json:"clearPanelPassword,omitempty"`
}

type RecentServer struct {
	Name            string `json:"name"`
	Address         string `json:"address"`
	LastConnectedAt int64  `json:"lastConnectedAt"`
}

type WorkshopWatchLaterStorage struct {
	Items []WorkshopWatchLaterItem `json:"items"`
}

type WorkshopWatchLaterItem struct {
	PublishedFileID string `json:"publishedfileid"`
	Title           string `json:"title"`
	PreviewURL      string `json:"preview_url"`
	Views           int    `json:"views"`
	Subscriptions   int    `json:"subscriptions"`
	Favorited       int    `json:"favorited"`
	FileType        int    `json:"file_type"`
	AddedAt         string `json:"addedAt"`
}

type LocalStorageMigrationPayload struct {
	Config              string `json:"config"`
	Theme               string `json:"theme"`
	LastUpdateCheckTime string `json:"lastUpdateCheckTime"`
	Servers             string `json:"servers"`
	RecentServers       string `json:"recentServers"`
	WatchLaterItems     string `json:"watchLaterItems"`
}

// NewApp creates a new App application struct
func NewApp() *App {
	cores := rt.GOMAXPROCS(0)
	// 确保至少有 4 个并发，提升体验
	if cores < 4 {
		cores = 4
	}
	log.Printf("应用启动，CPU核心数: %d, 协程池大小: %d", rt.GOMAXPROCS(0), cores)

	pool, _ := ants.NewPool(cores) // 创建协程池

	// 初始化 Resty 客户端（强制 IPv4，避免伪 IPv6 导致连接失败）
	ipv4Dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	ipv4Transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return ipv4Dialer.DialContext(ctx, "tcp4", addr)
		},
	}
	client := resty.New()
	client.SetTimeout(2 * time.Second)
	client.SetTransport(ipv4Transport)

	// 启动本地图片代理
	proxy := network.NewImageProxyServer(network.GlobalIPSelector)
	proxy.Start()

	// 确定配置文件路径
	configDir, _ := os.UserConfigDir()
	appConfigDir := filepath.Join(configDir, "LytVPK")
	os.MkdirAll(appConfigDir, 0755)
	configPath := filepath.Join(appConfigDir, "config.json")
	serversPath := filepath.Join(appConfigDir, "servers.json")
	workshopWatchLaterPath := filepath.Join(appConfigDir, "workshop_watch_later.json")
	problemScanPath := filepath.Join(appConfigDir, "problem_mod_scan.json")
	workshopHistoryPath := filepath.Join(appConfigDir, "workshop_history.json")

	app := &App{
		goroutinePool:             pool,
		restyClient:               client,
		proxyServer:               proxy,
		configDir:                 appConfigDir,
		configPath:                configPath,
		serversPath:               serversPath,
		workshopWatchLaterPath:    workshopWatchLaterPath,
		problemScanPath:           problemScanPath,
		workshopHistoryPath:       workshopHistoryPath,
		workshopPreferredIP:       true, // 默认开启优选IP
		maxConcurrentDownloads:    defaultMaxConcurrentDownloads,
		workshopDNSConfig:         defaultWorkshopDNSConfig(),
		apiLine:                   network.APILinePrimary,
		workshopMetaEnabled:       true,     // 默认开启工坊meta信息存储
		workshopBrowserTarget:     "mirror", // 默认使用镜像站
		workshopTranslateProvider: workshopTranslateProviderMicrosoft,
		displayMode:               "list",
		serverDisplayMode:         "list",
		sortType:                  "name",
		sortOrder:                 "asc",
		filterLayoutMode:          "compact",
		boxSelectionEnabled:       true,
		ctrlClickSelectionEnabled: true,
		savedDirectories:          []SavedDirectory{},
	}

	// 加载配置
	app.loadConfig()
	if err := app.loadDownloadTasks(); err != nil {
		log.Printf("读取下载任务记录失败: %v", err)
	}

	return app
}
