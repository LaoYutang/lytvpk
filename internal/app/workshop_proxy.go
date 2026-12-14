package app

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"time"

	"vpk-manager/internal/network"
)

func (a *App) workshopProxyLocked() network.WorkshopProxyConfig {
	proxy := a.workshopProxyConfig
	if proxy.Type == "" {
		proxy.Type = "http"
	}
	return proxy
}

func (a *App) GetWorkshopProxyConfig() network.WorkshopProxyConfig {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.workshopProxyLocked()
}

func (a *App) validateWorkshopProxyLocked(proxy network.WorkshopProxyConfig) (network.WorkshopProxyConfig, error) {
	proxy, err := proxy.Normalize()
	if err != nil {
		return network.WorkshopProxyConfig{}, err
	}
	ip, _ := netip.ParseAddr(proxy.Host)
	if proxy.Enabled && (ip.IsLoopback() || proxy.Host == "localhost" || strings.HasSuffix(proxy.Host, ".localhost")) {
		if proxy.Port == SingletonPort || (a.mcpSettings.Enabled && proxy.Port == a.mcpSettings.normalized().Port) ||
			(a.proxyServer != nil && a.proxyServer.IsLocalPort(proxy.Port)) {
			return network.WorkshopProxyConfig{}, errors.New("代理端口不能指向工具箱自身的本地服务")
		}
	}
	return proxy, nil
}

func (a *App) applyWorkshopProxyLocked() {
	network.GlobalIPSelector.SetProxyActive(a.workshopProxyConfig.Enabled)
	if a.proxyServer != nil {
		a.proxyServer.SetWorkshopProxyConfig(a.workshopProxyConfig)
	}
}

// Save first. Existing HTTP operations own their client and queued downloads
// will capture the new route when a worker becomes available.
func (a *App) SetWorkshopProxyConfig(config network.WorkshopProxyConfig) error {
	a.configWriteMu.Lock()
	a.mu.Lock()
	proxy, err := a.validateWorkshopProxyLocked(config)
	if err == nil {
		snapshot := a.snapshotConfigLocked()
		snapshot.WorkshopProxy = proxy
		snapshot.MigrationVersion = max(snapshot.MigrationVersion, configMigrationVersion)
		if a.writeConfigFileLocked(snapshot) != nil {
			err = errors.New("保存工坊代理设置失败，当前设置未更改")
		} else {
			a.migrationVersion = snapshot.MigrationVersion
		}
	}
	if err != nil || proxy == a.workshopProxyConfig {
		a.mu.Unlock()
		a.configWriteMu.Unlock()
		return err
	}
	resume := a.workshopProxyConfig.Enabled && !proxy.Enabled
	previous := a.workshopNetwork
	a.workshopProxyConfig = proxy
	a.workshopNetwork = nil
	a.apiGeneration++
	clearWorkshopAPICache()
	a.applyWorkshopProxyLocked()
	a.mu.Unlock()
	a.configWriteMu.Unlock()

	if previous != nil {
		previous.transport.CloseIdleConnections()
	}
	if resume {
		a.startWorkshopIPSelection()
	}
	return nil
}

// TestWorkshopProxy always uses the draft, never the live clients or caches.
func (a *App) TestWorkshopProxy(config network.WorkshopProxyConfig) (string, error) {
	config.Enabled = true
	a.mu.RLock()
	proxy, err := a.validateWorkshopProxyLocked(config)
	ctx := a.ctx
	a.mu.RUnlock()
	if err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := network.CheckWorkshopProxy(ctx, proxy); err != nil {
		return "", err
	}
	return "工坊主线路和 Steam CDN 连接成功", nil
}
