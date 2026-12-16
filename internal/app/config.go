package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"vpk-manager/internal/network"
	"vpk-manager/internal/serveraddress"
)

const (
	configMigrationVersion        = 13
	localStorageMigrationVersion  = 2
	defaultMaxConcurrentDownloads = 3
)

func normalizedMaxConcurrentDownloads(limit int) int {
	if limit < 1 || limit > 8 {
		return defaultMaxConcurrentDownloads
	}
	return limit
}

// Decode this preference separately so a mistyped limit cannot discard the
// rest of an otherwise valid config file or Wails payload.
func (config *ConfigFile) UnmarshalJSON(data []byte) error {
	type fields ConfigFile
	input := struct {
		*fields
		MaxConcurrentDownloads json.RawMessage `json:"maxConcurrentDownloads"`
		WorkshopProxy          json.RawMessage `json:"workshopProxy"`
	}{fields: (*fields)(config)}
	if err := json.Unmarshal(data, &input); err != nil {
		return err
	}
	var limit int
	if err := json.Unmarshal(input.MaxConcurrentDownloads, &limit); err != nil {
		limit = defaultMaxConcurrentDownloads
	}
	config.MaxConcurrentDownloads = normalizedMaxConcurrentDownloads(limit)
	// Treat a damaged proxy field separately from other preferences. Keep
	// malformed active settings blocked until the user repairs or disables them.
	if len(input.WorkshopProxy) > 0 {
		var proxy network.WorkshopProxyConfig
		if err := json.Unmarshal(input.WorkshopProxy, &proxy); err != nil {
			proxy = network.WorkshopProxyConfig{Enabled: true}
		}
		config.WorkshopProxy = proxy
	}
	return nil
}

type legacyFrontendConfig struct {
	DefaultDirectory          *string          `json:"defaultDirectory"`
	SavedDirectories          []SavedDirectory `json:"savedDirectories"`
	LastActiveDirectory       *string          `json:"lastActiveDirectory"`
	DisplayMode               *string          `json:"displayMode"`
	FilterLayoutMode          *string          `json:"filterLayoutMode"`
	BoxSelectionEnabled       *bool            `json:"boxSelectionEnabled"`
	CtrlClickSelectionEnabled *bool            `json:"ctrlClickSelectionEnabled"`
	WorkshopPreferredIP       *bool            `json:"workshopPreferredIP"`
	ModRotationConfig         *RotationConfig  `json:"modRotationConfig"`
	ModRotationEnabled        *bool            `json:"modRotationEnabled"`
	IgnoredVersion            *string          `json:"ignoredVersion"`
}

func (a *App) ensureConfigPaths() {
	if a.configDir == "" && a.configPath != "" {
		a.configDir = filepath.Dir(a.configPath)
	}
	if a.configDir == "" {
		return
	}
	if a.configPath == "" {
		a.configPath = filepath.Join(a.configDir, "config.json")
	}
	if a.serversPath == "" {
		a.serversPath = filepath.Join(a.configDir, "servers.json")
	}
	if a.workshopWatchLaterPath == "" {
		a.workshopWatchLaterPath = filepath.Join(a.configDir, "workshop_watch_later.json")
	}
	if a.problemScanPath == "" {
		a.problemScanPath = filepath.Join(a.configDir, "problem_mod_scan.json")
	}
	if a.workshopHistoryPath == "" {
		a.workshopHistoryPath = filepath.Join(a.configDir, "workshop_history.json")
	}
}

func (a *App) loadConfig() {
	defer func() {
		a.mu.RLock()
		defer a.mu.RUnlock()
		network.GlobalIPSelector.SetAPILine(a.apiLineLocked())
		a.applyWorkshopProxyLocked()
		network.GlobalIPSelector.ApplySettings(a.workshopPreferredIP, a.workshopFixedIP, a.workshopIPOperator)
	}()
	a.ensureConfigPaths()
	if _, err := os.Stat(a.configPath); os.IsNotExist(err) {
		return
	}

	data, err := os.ReadFile(a.configPath)
	if err != nil {
		log.Printf("读取配置文件失败: %v", err)
		return
	}

	var config ConfigFile
	if err := json.Unmarshal(data, &config); err != nil {
		log.Printf("解析配置文件失败: %v", err)
		return
	}

	a.mu.Lock()
	line, lineErr := network.NormalizeAPILine(config.APILine)
	if lineErr != nil {
		log.Printf("读取 API 线路配置失败，使用主线路")
		line = network.APILinePrimary
	}
	a.apiLine = line
	a.modRotationConfig = config.ModRotationConfig
	if config.WorkshopDNS != nil {
		if dnsConfig, err := normalizeWorkshopDNSConfig(*config.WorkshopDNS); err == nil {
			a.workshopDNSConfig = dnsConfig
		} else {
			log.Printf("读取工坊 DNS 配置失败，使用默认设置: %v", err)
			a.workshopDNSConfig = defaultWorkshopDNSConfig()
		}
	}
	if config.WorkshopPreferredIP != nil {
		a.workshopPreferredIP = *config.WorkshopPreferredIP
	}
	if config.WorkshopFixedIP != nil {
		a.workshopFixedIP = *config.WorkshopFixedIP
	}
	a.workshopIPOperator, _ = normalizeWorkshopIPOperator(config.WorkshopIPOperator)
	a.maxConcurrentDownloads = config.MaxConcurrentDownloads
	if config.WorkshopMetaEnabled != nil {
		a.workshopMetaEnabled = *config.WorkshopMetaEnabled
	}
	if config.WorkshopUpdateCheckEnabled != nil {
		a.workshopUpdateCheckEnabled = *config.WorkshopUpdateCheckEnabled
	}
	if config.WorkshopBrowserTarget != nil {
		a.workshopBrowserTarget = *config.WorkshopBrowserTarget
	}
	if config.WorkshopTranslateProvider != nil {
		if provider, err := normalizeWorkshopTranslateProvider(*config.WorkshopTranslateProvider); err == nil {
			a.workshopTranslateProvider = provider
		}
	}
	a.workshopTranslateCustomBaseURL = config.WorkshopTranslateCustomBaseURL
	a.workshopTranslateCustomAPIKey = config.WorkshopTranslateCustomAPIKey
	a.workshopTranslateCustomModelId = config.WorkshopTranslateCustomModelId
	a.defaultDirectory = config.DefaultDirectory
	a.savedDirectories = cloneSavedDirectories(config.SavedDirectories)
	a.lastActiveDirectory = config.LastActiveDirectory
	if config.DisplayMode != "" {
		a.displayMode = config.DisplayMode
	}
	a.serverDisplayMode = normalizeServerDisplayMode(config.ServerDisplayMode)
	a.sortType, a.sortOrder = normalizeFileSort(config.SortType, config.SortOrder)
	if config.FilterLayoutMode != "" {
		a.filterLayoutMode = config.FilterLayoutMode
	}
	if config.BoxSelectionEnabled != nil {
		a.boxSelectionEnabled = *config.BoxSelectionEnabled
	}
	if config.CtrlClickSelectionEnabled != nil {
		a.ctrlClickSelectionEnabled = *config.CtrlClickSelectionEnabled
	}
	a.theme = config.Theme
	a.ignoredVersion = config.IgnoredVersion
	a.lastUpdateCheckTime = config.LastUpdateCheckTime
	a.snapshotDirectory = strings.TrimSpace(config.SnapshotDirectory)
	// New MCP permissions use false when missing from older settings.
	a.mcpSettings = config.MCPSettings.normalized()
	proxy, err := a.validateWorkshopProxyLocked(config.WorkshopProxy)
	if err != nil {
		proxy = network.WorkshopProxyConfig{Enabled: config.WorkshopProxy.Enabled, Type: "http"}
		log.Print("工坊代理设置无效，请在网络设置中重新配置")
	}
	a.workshopProxyConfig = proxy
	a.mcpTokenDigest = normalizeMCPTokenDigest(config.MCPTokenDigest)
	if config.WindowState != nil && config.WindowState.Width > 0 && config.WindowState.Height > 0 {
		a.windowState = *config.WindowState
	}
	a.migrationVersion = config.MigrationVersion
	upgradeConfig := a.migrationVersion >= localStorageMigrationVersion && a.migrationVersion < configMigrationVersion
	if upgradeConfig {
		a.migrationVersion = configMigrationVersion
	}
	a.mu.Unlock()
	if upgradeConfig {
		a.saveConfig()
	}

	log.Printf("已加载配置: 优选IP=%v, 固定IP=%s, 轮换=%v, 迁移版本=%d, meta存储=%v, 浏览器目标=%s", a.workshopPreferredIP, a.workshopFixedIP, a.modRotationConfig, a.migrationVersion, a.workshopMetaEnabled, a.workshopBrowserTarget)
}

func (a *App) saveConfig() {
	if err := a.writeConfigFile(a.snapshotConfig()); err != nil {
		log.Printf("写入配置文件失败: %v", err)
	}
}

func (a *App) snapshotConfig() ConfigFile {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.snapshotConfigLocked()
}

// snapshotConfigLocked requires the caller to hold a.mu.
func (a *App) snapshotConfigLocked() ConfigFile {
	dnsConfig := a.workshopDNSConfig
	if dnsConfig.Mode == "" {
		dnsConfig.Mode = "dnspod"
	}

	preferredIP := a.workshopPreferredIP
	fixedIP := a.workshopFixedIP
	metaEnabled := a.workshopMetaEnabled
	updateCheckEnabled := a.workshopUpdateCheckEnabled
	browserTarget := a.workshopBrowserTarget
	translateProvider := a.workshopTranslateProvider
	if translateProvider == "" {
		translateProvider = workshopTranslateProviderMicrosoft
	}
	boxSelectionEnabled := a.boxSelectionEnabled
	ctrlClickSelectionEnabled := a.ctrlClickSelectionEnabled
	sortType, sortOrder := normalizeFileSort(a.sortType, a.sortOrder)
	var windowState *WindowState
	if a.windowState.Width > 0 && a.windowState.Height > 0 {
		state := a.windowState
		windowState = &state
	}

	return ConfigFile{
		APILine:                        string(a.apiLineLocked()),
		WorkshopProxy:                  a.workshopProxyLocked(),
		WorkshopDNS:                    &dnsConfig,
		ModRotationConfig:              a.modRotationConfig,
		WorkshopPreferredIP:            &preferredIP,
		WorkshopFixedIP:                &fixedIP,
		WorkshopIPOperator:             a.workshopIPOperator,
		MaxConcurrentDownloads:         normalizedMaxConcurrentDownloads(a.maxConcurrentDownloads),
		WorkshopMetaEnabled:            &metaEnabled,
		WorkshopUpdateCheckEnabled:     &updateCheckEnabled,
		WorkshopBrowserTarget:          &browserTarget,
		WorkshopTranslateProvider:      &translateProvider,
		WorkshopTranslateCustomBaseURL: a.workshopTranslateCustomBaseURL,
		WorkshopTranslateCustomAPIKey:  a.workshopTranslateCustomAPIKey,
		WorkshopTranslateCustomModelId: a.workshopTranslateCustomModelId,
		DefaultDirectory:               a.defaultDirectory,
		SavedDirectories:               cloneSavedDirectories(a.savedDirectories),
		LastActiveDirectory:            a.lastActiveDirectory,
		DisplayMode:                    defaultString(a.displayMode, "list"),
		ServerDisplayMode:              normalizeServerDisplayMode(a.serverDisplayMode),
		SortType:                       sortType,
		SortOrder:                      sortOrder,
		FilterLayoutMode:               defaultString(a.filterLayoutMode, "compact"),
		BoxSelectionEnabled:            &boxSelectionEnabled,
		CtrlClickSelectionEnabled:      &ctrlClickSelectionEnabled,
		Theme:                          a.theme,
		IgnoredVersion:                 a.ignoredVersion,
		LastUpdateCheckTime:            a.lastUpdateCheckTime,
		WindowState:                    windowState,
		SnapshotDirectory:              a.snapshotDirectory,
		MCPSettings:                    a.mcpSettings.normalized(),
		MCPTokenDigest:                 a.mcpTokenDigest,
		MigrationVersion:               a.migrationVersion,
	}
}

func (a *App) writeConfigFile(config ConfigFile) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	// A snapshot may predate a network or download setting change. Retain the active values.
	a.mu.RLock()
	dnsConfig := a.workshopDNSConfig
	if dnsConfig.Mode == "" {
		dnsConfig.Mode = "dnspod"
	}
	config.WorkshopDNS = &dnsConfig
	config.APILine = string(a.apiLineLocked())
	config.WorkshopProxy = a.workshopProxyLocked()
	preferredIP, fixedIP := a.workshopPreferredIP, a.workshopFixedIP
	config.WorkshopPreferredIP = &preferredIP
	config.WorkshopFixedIP = &fixedIP
	config.WorkshopIPOperator = a.workshopIPOperator
	config.MaxConcurrentDownloads = normalizedMaxConcurrentDownloads(a.maxConcurrentDownloads)
	config.MCPSettings = a.mcpSettings.normalized()
	config.MCPTokenDigest = a.mcpTokenDigest
	if config.MigrationVersion < a.migrationVersion {
		config.MigrationVersion = a.migrationVersion
	}
	a.mu.RUnlock()
	return a.writeConfigFileLocked(config)
}

// writeConfigFileLocked requires the caller to hold configWriteMu.
func (a *App) writeConfigFileLocked(config ConfigFile) error {
	a.ensureConfigPaths()
	if a.configDir != "" {
		if err := os.MkdirAll(a.configDir, 0755); err != nil {
			return err
		}
	}

	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(a.configPath), ".config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), a.configPath)
}

func (a *App) GetConfigMigrationVersion() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.migrationVersion
}

func (a *App) GetAppConfig() ConfigFile {
	config := a.snapshotConfig()
	config.MCPTokenDigest = ""
	return config
}

func (a *App) SaveAppConfig(config ConfigFile) error {
	a.configWriteMu.Lock()
	a.mu.Lock()
	a.defaultDirectory = config.DefaultDirectory
	a.savedDirectories = cloneSavedDirectories(config.SavedDirectories)
	a.lastActiveDirectory = config.LastActiveDirectory
	a.displayMode = defaultString(config.DisplayMode, "list")
	a.serverDisplayMode = normalizeServerDisplayMode(config.ServerDisplayMode)
	a.sortType, a.sortOrder = normalizeFileSort(config.SortType, config.SortOrder)
	a.filterLayoutMode = defaultString(config.FilterLayoutMode, "compact")
	if config.BoxSelectionEnabled != nil {
		a.boxSelectionEnabled = *config.BoxSelectionEnabled
	}
	if config.CtrlClickSelectionEnabled != nil {
		a.ctrlClickSelectionEnabled = *config.CtrlClickSelectionEnabled
	}
	a.theme = config.Theme
	a.ignoredVersion = config.IgnoredVersion
	a.lastUpdateCheckTime = config.LastUpdateCheckTime
	a.snapshotDirectory = strings.TrimSpace(config.SnapshotDirectory)
	if config.WorkshopTranslateProvider != nil {
		provider, err := normalizeWorkshopTranslateProvider(*config.WorkshopTranslateProvider)
		if err != nil {
			a.mu.Unlock()
			a.configWriteMu.Unlock()
			return err
		}
		a.workshopTranslateProvider = provider
	}
	a.workshopTranslateCustomBaseURL = config.WorkshopTranslateCustomBaseURL
	a.workshopTranslateCustomModelId = config.WorkshopTranslateCustomModelId
	if config.MigrationVersion > a.migrationVersion {
		a.migrationVersion = config.MigrationVersion
	}
	// Publish the new limit only after the write succeeds. Scheduling acquires
	// the download locks and must run outside both configuration locks.
	snapshot := a.snapshotConfigLocked()
	previous := snapshot.MaxConcurrentDownloads
	a.mu.Unlock()

	snapshot.MaxConcurrentDownloads = normalizedMaxConcurrentDownloads(config.MaxConcurrentDownloads)
	err := a.writeConfigFileLocked(snapshot)
	if err == nil && snapshot.MaxConcurrentDownloads != previous {
		a.mu.Lock()
		a.maxConcurrentDownloads = snapshot.MaxConcurrentDownloads
		a.mu.Unlock()
	}
	a.configWriteMu.Unlock()

	if err == nil && snapshot.MaxConcurrentDownloads > previous {
		a.scheduleDownloads()
	}
	return err
}

func normalizeServerDisplayMode(mode string) string {
	if mode == "card" {
		return "card"
	}
	return "list"
}

func normalizeFileSort(sortType, sortOrder string) (string, string) {
	switch sortType {
	case "name", "date", "loadOrder":
	default:
		sortType = "name"
	}
	if sortOrder != "asc" && sortOrder != "desc" {
		sortOrder = "asc"
		if sortType == "date" {
			sortOrder = "desc"
		}
	}
	return sortType, sortOrder
}

func (a *App) MigrateLocalStorageConfig(payload LocalStorageMigrationPayload) error {
	a.ensureConfigPaths()
	a.mu.RLock()
	alreadyMigrated := a.migrationVersion >= localStorageMigrationVersion
	a.mu.RUnlock()
	if alreadyMigrated {
		return nil
	}

	configExists, err := migrationTargetExists(a.configPath)
	if err != nil {
		return err
	}
	serversExists, err := migrationTargetExists(a.serversPath)
	if err != nil {
		return err
	}
	watchLaterExists, err := migrationTargetExists(a.workshopWatchLaterPath)
	if err != nil {
		return err
	}

	var legacyConfig legacyFrontendConfig
	if !configExists && payload.Config != "" {
		if err := json.Unmarshal([]byte(payload.Config), &legacyConfig); err != nil {
			return err
		}
	} else if configExists && (payload.Config != "" || payload.Theme != "" || payload.LastUpdateCheckTime != "") {
		log.Printf("检测到配置文件已存在，跳过旧配置迁移: %s", a.configPath)
	}

	if !serversExists && (payload.Servers != "" || payload.RecentServers != "") {
		serverStorage, err := parseLegacyServerStorage(payload.Servers, payload.RecentServers)
		if err != nil {
			return err
		}
		if err := a.SaveServerStorage(serverStorage); err != nil {
			return err
		}
	} else if serversExists && (payload.Servers != "" || payload.RecentServers != "") {
		log.Printf("检测到服务器配置文件已存在，跳过旧服务器配置迁移: %s", a.serversPath)
	}
	if !watchLaterExists && payload.WatchLaterItems != "" {
		watchLaterStorage, err := parseLegacyWatchLaterStorage(payload.WatchLaterItems)
		if err != nil {
			return err
		}
		if err := a.SaveWorkshopWatchLaterStorage(watchLaterStorage); err != nil {
			return err
		}
	} else if watchLaterExists && payload.WatchLaterItems != "" {
		log.Printf("检测到稍后再看配置文件已存在，跳过旧稍后再看迁移: %s", a.workshopWatchLaterPath)
	}

	a.mu.Lock()
	if !configExists {
		if legacyConfig.DefaultDirectory != nil {
			a.defaultDirectory = *legacyConfig.DefaultDirectory
		}
		if legacyConfig.SavedDirectories != nil {
			a.savedDirectories = cloneSavedDirectories(legacyConfig.SavedDirectories)
		}
		if legacyConfig.LastActiveDirectory != nil {
			a.lastActiveDirectory = *legacyConfig.LastActiveDirectory
		}
		if legacyConfig.DisplayMode != nil && *legacyConfig.DisplayMode != "" {
			a.displayMode = *legacyConfig.DisplayMode
		}
		if legacyConfig.FilterLayoutMode != nil && *legacyConfig.FilterLayoutMode != "" {
			a.filterLayoutMode = *legacyConfig.FilterLayoutMode
		}
		if legacyConfig.BoxSelectionEnabled != nil {
			a.boxSelectionEnabled = *legacyConfig.BoxSelectionEnabled
		}
		if legacyConfig.CtrlClickSelectionEnabled != nil {
			a.ctrlClickSelectionEnabled = *legacyConfig.CtrlClickSelectionEnabled
		}
		if legacyConfig.WorkshopPreferredIP != nil {
			a.workshopPreferredIP = *legacyConfig.WorkshopPreferredIP
			network.GlobalIPSelector.ApplySettings(a.workshopPreferredIP, a.workshopFixedIP, a.workshopIPOperator)
		}
		if legacyConfig.ModRotationConfig != nil {
			a.modRotationConfig = *legacyConfig.ModRotationConfig
		} else if legacyConfig.ModRotationEnabled != nil {
			a.modRotationConfig = RotationConfig{
				EnableCharacters: *legacyConfig.ModRotationEnabled,
				EnableWeapons:    *legacyConfig.ModRotationEnabled,
			}
		}
		if legacyConfig.IgnoredVersion != nil {
			a.ignoredVersion = *legacyConfig.IgnoredVersion
		}
		if payload.Theme != "" {
			a.theme = payload.Theme
		}
		if payload.LastUpdateCheckTime != "" {
			a.lastUpdateCheckTime = payload.LastUpdateCheckTime
		}
	}
	a.migrationVersion = configMigrationVersion
	a.mu.Unlock()

	if err := a.writeConfigFile(a.snapshotConfig()); err != nil {
		return err
	}

	return nil
}

func migrationTargetExists(path string) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (a *App) GetServerStorage() ServerStorage {
	a.serverStorageMu.Lock()
	defer a.serverStorageMu.Unlock()
	return a.getServerStorage()
}

func (a *App) getServerStorage() ServerStorage {
	a.ensureConfigPaths()
	var storage ServerStorage
	if err := readJSONFile(a.serversPath, &storage); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("读取服务器配置失败，已使用空配置: %v", err)
		}
		return ServerStorage{Servers: []SavedServer{}, RecentServers: []RecentServer{}}
	}
	storage.Servers = cloneSavedServersForFrontend(storage.Servers)
	storage.RecentServers = cloneRecentServers(storage.RecentServers)
	return storage
}

func (a *App) SaveServerStorage(storage ServerStorage) error {
	a.serverStorageMu.Lock()
	defer a.serverStorageMu.Unlock()
	return a.saveServerStorage(storage)
}

func (a *App) saveServerStorage(storage ServerStorage) error {
	a.ensureConfigPaths()
	var existing ServerStorage
	if err := readJSONFile(a.serversPath, &existing); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("读取现有服务器配置失败，将覆盖保存: %v", err)
	}
	servers, err := prepareSavedServersForStorage(storage.Servers, existing.Servers)
	if err != nil {
		return err
	}
	storage.Servers = servers
	storage.RecentServers = cloneRecentServers(storage.RecentServers)
	return writeJSONFile(a.configDir, a.serversPath, storage)
}

func (a *App) GetWorkshopWatchLaterStorage() WorkshopWatchLaterStorage {
	a.ensureConfigPaths()
	var storage WorkshopWatchLaterStorage
	if err := readJSONFile(a.workshopWatchLaterPath, &storage); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("读取稍后再看配置失败，已使用空配置: %v", err)
		}
		return WorkshopWatchLaterStorage{Items: []WorkshopWatchLaterItem{}}
	}
	storage.Items = cloneWatchLaterItems(storage.Items)
	return storage
}

func (a *App) SaveWorkshopWatchLaterStorage(storage WorkshopWatchLaterStorage) error {
	a.ensureConfigPaths()
	storage.Items = cloneWatchLaterItems(storage.Items)
	return writeJSONFile(a.configDir, a.workshopWatchLaterPath, storage)
}

// startup is called when the app starts. The context is saved
// so we can call the runtime methods

func (a *App) SetWorkshopPreferredIP(enabled bool) {
	if err := a.saveWorkshopIPSettings(func(settings WorkshopIPSettings) WorkshopIPSettings {
		settings.Enabled = enabled
		return settings
	}, workshopIPSelectionOnEnable, network.GlobalIPSelector); err != nil {
		log.Printf("保存优选 IP 设置失败: %v", err)
	}
}

// GetWorkshopPreferredIP 获取当前是否开启优选IP
func (a *App) GetWorkshopPreferredIP() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.workshopPreferredIP
}

// SetWorkshopMetaEnabled 开启/关闭工坊meta信息存储
func (a *App) SetWorkshopMetaEnabled(enabled bool) {
	a.vpkScanMu.Lock()
	defer a.vpkScanMu.Unlock()
	a.mu.Lock()
	a.workshopMetaEnabled = enabled
	a.modUpdateCheck = nil
	if !enabled {
		a.workshopUpdateCheckEnabled = false
	}
	a.mu.Unlock()

	// 保存配置
	a.saveConfig()

	// 清空缓存，确保下次扫描应用新规则
	a.mu.Lock()
	a.vpkCache.Clear()
	a.mu.Unlock()
}

// GetWorkshopMetaEnabled 获取当前是否开启工坊meta信息存储
func (a *App) GetWorkshopMetaEnabled() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.workshopMetaEnabled
}

// IsSelectingIP 检查是否正在优选IP
func (a *App) IsSelectingIP() bool {
	return network.GlobalIPSelector.IsSelecting()
}

// GetCurrentBestIP 获取当前优选IP
func (a *App) GetCurrentBestIP() string {
	return network.GlobalIPSelector.GetCachedBestIP()
}

// GetCurrentBestIPOption 获取当前优选IP及分类
func (a *App) GetCurrentBestIPOption() IPOption {
	return network.GlobalIPSelector.GetCachedBestIPOption()
}

// GetWorkshopIPOptions 获取可手动选择的工坊IP列表
func (a *App) GetWorkshopIPOptions() []IPOption {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		ctx = context.Background()
	}
	// Only an explicit candidate-list read retries a previous failed load.
	// Background IP selection continues to reuse its existing candidates.
	network.GlobalIPSelector.InvalidateFailedIPOptions()
	options, _ := network.GetSteamCDNIPOptionsContext(ctx)
	return options
}

// SetWorkshopFixedIP 设置工坊固定IP（留空则使用自动优选）
func (a *App) SetWorkshopFixedIP(ip string) {
	if err := a.saveWorkshopIPSettings(func(settings WorkshopIPSettings) WorkshopIPSettings {
		settings.FixedIP = ip
		return settings
	}, workshopIPSelectionNone, network.GlobalIPSelector); err != nil {
		log.Printf("保存固定 IP 设置失败: %v", err)
	}
}

// GetWorkshopFixedIP 获取当前设置的固定IP
func (a *App) GetWorkshopFixedIP() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.workshopFixedIP
}

// SetWorkshopBrowserTarget 设置浏览器跳转目标
func (a *App) SetWorkshopBrowserTarget(target string) {
	a.mu.Lock()
	a.workshopBrowserTarget = target
	a.mu.Unlock()
	a.saveConfig()
}

// GetWorkshopBrowserTarget 获取浏览器跳转目标
func (a *App) GetWorkshopBrowserTarget() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.workshopBrowserTarget
}

// SetWorkshopUpdateCheckEnabled 开启/关闭工坊Mod更新检测
func (a *App) SetWorkshopUpdateCheckEnabled(enabled bool) {
	a.mu.Lock()
	enabled = enabled && a.workshopMetaEnabled
	changed := enabled != a.workshopUpdateCheckEnabled
	a.workshopUpdateCheckEnabled = enabled
	if changed {
		a.modUpdateCheck = nil
		a.refreshModUpdateFlagsLocked()
	}
	a.mu.Unlock()

	// 保存配置
	a.saveConfig()

	// 如果开启，立即触发一次检测
	if enabled && changed {
		a.startModUpdateCheck()
	}
}

// GetWorkshopUpdateCheckEnabled 获取当前是否开启工坊Mod更新检测
func (a *App) GetWorkshopUpdateCheckEnabled() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.workshopUpdateCheckEnabled
}

func parseLegacyServerStorage(serversJSON string, recentServersJSON string) (ServerStorage, error) {
	storage := ServerStorage{Servers: []SavedServer{}, RecentServers: []RecentServer{}}
	if serversJSON != "" {
		if err := json.Unmarshal([]byte(serversJSON), &storage.Servers); err != nil {
			return storage, err
		}
	}
	if recentServersJSON != "" {
		if err := json.Unmarshal([]byte(recentServersJSON), &storage.RecentServers); err != nil {
			return storage, err
		}
	}
	storage.Servers = cloneSavedServers(storage.Servers)
	storage.RecentServers = cloneRecentServers(storage.RecentServers)
	return storage, nil
}

func parseLegacyWatchLaterStorage(itemsJSON string) (WorkshopWatchLaterStorage, error) {
	storage := WorkshopWatchLaterStorage{Items: []WorkshopWatchLaterItem{}}
	if itemsJSON == "" {
		return storage, nil
	}
	if err := json.Unmarshal([]byte(itemsJSON), &storage.Items); err != nil {
		return storage, err
	}
	storage.Items = cloneWatchLaterItems(storage.Items)
	return storage, nil
}

func readJSONFile(path string, dest interface{}) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dest)
}

func writeJSONFile(dir string, path string, value interface{}) error {
	if dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func cloneSavedDirectories(dirs []SavedDirectory) []SavedDirectory {
	if dirs == nil {
		return []SavedDirectory{}
	}
	next := make([]SavedDirectory, len(dirs))
	copy(next, dirs)
	return next
}

func cloneSavedServers(servers []SavedServer) []SavedServer {
	if servers == nil {
		return []SavedServer{}
	}
	next := make([]SavedServer, len(servers))
	copy(next, servers)
	return next
}

func cloneSavedServersForFrontend(servers []SavedServer) []SavedServer {
	next := cloneSavedServers(servers)
	for i := range next {
		next[i].ID = strings.TrimSpace(next[i].ID)
		if next[i].ID == "" {
			next[i].ID = newServerID()
		}
		next[i].Name = strings.TrimSpace(next[i].Name)
		next[i].Address = strings.TrimSpace(next[i].Address)
		if normalizedAddress, err := serveraddress.Normalize(next[i].Address); err == nil {
			next[i].Address = normalizedAddress
		}
		next[i].PanelURL = strings.TrimSpace(next[i].PanelURL)
		next[i].PanelPasswordSet = next[i].PanelPasswordEncrypted != ""
		next[i].PanelPassword = ""
		next[i].PanelPasswordEncrypted = ""
		next[i].ClearPanelPassword = false
	}
	return next
}

func prepareSavedServersForStorage(incoming []SavedServer, existing []SavedServer) ([]SavedServer, error) {
	existingByID := make(map[string]SavedServer)
	existingByAddress := make(map[string]SavedServer)
	for _, server := range existing {
		if server.ID != "" {
			existingByID[server.ID] = server
		}
		if server.Address != "" {
			existingByAddress[normalizeStoredAddress(server.Address)] = server
		}
	}

	next := cloneSavedServers(incoming)
	for i := range next {
		server := &next[i]
		server.ID = strings.TrimSpace(server.ID)
		if server.ID == "" {
			server.ID = newServerID()
		}
		server.Name = strings.TrimSpace(server.Name)
		normalizedAddress, err := serveraddress.Normalize(server.Address)
		if err != nil {
			return nil, err
		}
		server.Address = normalizedAddress
		server.PanelURL = strings.TrimSpace(server.PanelURL)

		existingServer, ok := existingByID[server.ID]
		if !ok {
			existingServer = existingByAddress[normalizeStoredAddress(server.Address)]
		}

		encryptedPassword := existingServer.PanelPasswordEncrypted
		if server.ClearPanelPassword || server.PanelURL == "" {
			encryptedPassword = ""
		}
		if strings.TrimSpace(server.PanelPassword) != "" {
			encrypted, err := protectSecret(strings.TrimSpace(server.PanelPassword))
			if err != nil {
				return nil, err
			}
			encryptedPassword = encrypted
		}

		server.PanelPassword = ""
		server.PanelPasswordEncrypted = encryptedPassword
		server.PanelPasswordSet = false
		server.ClearPanelPassword = false
	}
	return next, nil
}

func normalizeStoredAddress(address string) string {
	if normalizedAddress, err := serveraddress.Normalize(address); err == nil {
		return strings.ToLower(normalizedAddress)
	}
	return strings.ToLower(strings.TrimSpace(address))
}

func newServerID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err == nil {
		return "srv_" + hex.EncodeToString(b[:])
	}
	return "srv_" + hex.EncodeToString([]byte(strconv.FormatInt(time.Now().UnixNano(), 10)))
}

func cloneRecentServers(servers []RecentServer) []RecentServer {
	if servers == nil {
		return []RecentServer{}
	}
	next := make([]RecentServer, len(servers))
	copy(next, servers)
	for i := range next {
		if normalizedAddress, err := serveraddress.Normalize(next[i].Address); err == nil {
			next[i].Address = normalizedAddress
		}
	}
	return next
}

func cloneWatchLaterItems(items []WorkshopWatchLaterItem) []WorkshopWatchLaterItem {
	if items == nil {
		return []WorkshopWatchLaterItem{}
	}
	next := make([]WorkshopWatchLaterItem, len(items))
	copy(next, items)
	return next
}

func defaultString(value string, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
