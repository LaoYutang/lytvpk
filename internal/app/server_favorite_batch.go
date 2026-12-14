package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"vpk-manager/internal/serveraddress"
)

// FavoriteServerInput 只接收批量粘贴允许设置的字段。Line 用于定位原文，写入时丢弃。
type FavoriteServerInput struct {
	Line    int    `json:"line"`
	Name    string `json:"name"`
	Address string `json:"address"`
}

type FavoriteServerBatchResult struct {
	Added   int           `json:"added"`
	Storage ServerStorage `json:"storage"`
}

// AddFavoriteServers 先校验整批，再在收藏锁内读取最新配置并一次性追加。
func (a *App) AddFavoriteServers(servers []FavoriteServerInput) (FavoriteServerBatchResult, error) {
	candidates := make([]SavedServer, 0, len(servers))
	for i, input := range servers {
		server, err := normalizeFavoriteServerInput(input)
		if err != nil {
			line := input.Line
			if line <= 0 {
				line = i + 1
			}
			return FavoriteServerBatchResult{}, fmt.Errorf("第 %d 行：%w", line, err)
		}
		candidates = append(candidates, server)
	}
	return a.appendFavoriteServers(candidates, writeFavoriteServerBatch)
}

var (
	batchDomainLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	batchDomainTLD   = regexp.MustCompile(`^[a-zA-Z]{2,63}$`)
	batchIPv6Zone    = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)
)

func normalizeFavoriteServerInput(input FavoriteServerInput) (SavedServer, error) {
	address, err := serveraddress.Normalize(input.Address)
	if err != nil {
		return SavedServer{}, err
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil || !validBatchHost(host) {
		return SavedServer{}, errors.New("请输入有效的 IP 地址或域名")
	}
	name := strings.TrimSpace(input.Name)
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return SavedServer{}, errors.New("服务器名称不能包含控制字符")
	}
	return SavedServer{Name: name, Address: address}, nil
}

// 批量粘贴需要排除普通单词和形似 IPv4 的无效地址，保留单个添加原有的主机名规则。
func validBatchHost(host string) bool {
	if strings.Contains(host, ":") {
		// serveraddress.Normalize 已验证 IPv6 地址本身。
		_, zone, hasZone := strings.Cut(host, "%")
		return !hasZone || batchIPv6Zone.MatchString(zone)
	}
	if strings.EqualFold(host, "localhost") || net.ParseIP(host) != nil {
		return true
	}
	labels := strings.Split(host, ".")
	if len(host) > 253 || len(labels) < 2 || !batchDomainTLD.MatchString(labels[len(labels)-1]) {
		return false
	}
	for _, label := range labels[:len(labels)-1] {
		if !batchDomainLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func (a *App) appendFavoriteServers(candidates []SavedServer, save func(string, ServerStorage) error) (FavoriteServerBatchResult, error) {
	a.serverStorageMu.Lock()
	defer a.serverStorageMu.Unlock()
	a.ensureConfigPaths()

	// 不能用读取失败时返回空列表的 getServerStorage，否则可能覆盖损坏的收藏。
	var storage ServerStorage
	if err := readJSONFile(a.serversPath, &storage); errors.Is(err, os.ErrNotExist) {
		storage = ServerStorage{Servers: []SavedServer{}, RecentServers: []RecentServer{}}
	} else if err != nil {
		return FavoriteServerBatchResult{}, fmt.Errorf("读取服务器收藏失败: %w", err)
	} else if storage.Servers == nil {
		return FavoriteServerBatchResult{}, errors.New("读取服务器收藏失败: 缺少服务器列表")
	}

	seen := make(map[string]bool, len(storage.Servers)+len(candidates))
	for _, server := range storage.Servers {
		seen[normalizeStoredAddress(server.Address)] = true
	}
	start := len(storage.Servers)
	for _, server := range candidates {
		key := normalizeStoredAddress(server.Address)
		if seen[key] {
			continue
		}
		seen[key] = true
		server.ID = newServerID()
		storage.Servers = append(storage.Servers, server)
	}
	added := len(storage.Servers) - start
	if added > 0 {
		assignFavoriteServerNames(storage.Servers, start)
		if err := save(a.serversPath, storage); err != nil {
			return FavoriteServerBatchResult{}, fmt.Errorf("保存服务器收藏失败: %w", err)
		}
	}

	storage.Servers = cloneSavedServersForFrontend(storage.Servers)
	storage.RecentServers = cloneRecentServers(storage.RecentServers)
	return FavoriteServerBatchResult{Added: added, Storage: storage}, nil
}

// 去重后先预留全部显式名称，再按输入顺序只给本次新增的未命名服务器编号。
func assignFavoriteServerNames(servers []SavedServer, start int) {
	used := make(map[string]bool, len(servers))
	for _, server := range servers {
		used[strings.TrimSpace(server.Name)] = true
	}
	next := 1
	for i := start; i < len(servers); i++ {
		if servers[i].Name != "" {
			continue
		}
		for {
			name := fmt.Sprintf("服务器%d", next)
			next++
			if !used[name] {
				servers[i].Name = name
				break
			}
		}
	}
}

func writeFavoriteServerBatch(path string, storage ServerStorage) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".servers-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	encoder := json.NewEncoder(tmp)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(storage); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
