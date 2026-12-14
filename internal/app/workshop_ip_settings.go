package app

import (
	"context"
	"errors"
	"log"
	"net/netip"
	"strings"

	"vpk-manager/internal/network"

	"github.com/panjf2000/ants/v2"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// WorkshopIPSettings is persisted and applied as one configuration update.
type WorkshopIPSettings struct {
	Enabled  bool   `json:"enabled"`
	FixedIP  string `json:"fixedIP"`
	Operator string `json:"operator"`
}

type workshopIPSettingsSelector interface {
	ApplySettings(enabled bool, fixedIP, operator string)
	GetBestIP(string) string
}

type workshopIPSelectionPolicy uint8

const (
	workshopIPSelectionNone workshopIPSelectionPolicy = iota
	workshopIPSelectionOnChange
	workshopIPSelectionOnEnable
)

func normalizeWorkshopIPSettings(settings WorkshopIPSettings) (WorkshopIPSettings, error) {
	settings.FixedIP = strings.TrimSpace(settings.FixedIP)
	if settings.FixedIP != "" {
		address, err := netip.ParseAddr(settings.FixedIP)
		if err != nil || address.Zone() != "" {
			return WorkshopIPSettings{}, errors.New("请输入单个有效的 IPv4 或 IPv6 地址")
		}
		settings.FixedIP = address.Unmap().String()
	}
	operator, err := normalizeWorkshopIPOperator(settings.Operator)
	settings.Operator = operator
	return settings, err
}

func normalizeWorkshopIPOperator(operator string) (string, error) {
	switch operator = strings.TrimSpace(operator); operator {
	case "", "电信", "移动", "联通":
		return operator, nil
	default:
		return "", errors.New("请选择电信、移动、联通或不指定运营商")
	}
}

func (a *App) workshopIPSettingsLocked() WorkshopIPSettings {
	return WorkshopIPSettings{Enabled: a.workshopPreferredIP, FixedIP: a.workshopFixedIP, Operator: a.workshopIPOperator}
}

func (a *App) GetWorkshopIPSettings() WorkshopIPSettings {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.workshopIPSettingsLocked()
}

func (a *App) SetWorkshopIPSettings(settings WorkshopIPSettings) error {
	return a.saveWorkshopIPSettings(func(WorkshopIPSettings) WorkshopIPSettings {
		return settings
	}, workshopIPSelectionOnChange, network.GlobalIPSelector)
}

func (a *App) ReselectWorkshopIP() error {
	a.mu.RLock()
	if a.workshopProxyConfig.Enabled {
		a.mu.RUnlock()
		return errors.New("代理模式已暂停优选 IP")
	}
	settings := a.workshopIPSettingsLocked()
	appCtx := a.ctx
	a.mu.RUnlock()
	if !settings.Enabled || settings.FixedIP != "" {
		return errors.New("请先开启自动优选 IP")
	}

	ctx := appCtx
	if ctx == nil {
		ctx = context.Background()
	}
	started := false
	_, err := network.GlobalIPSelector.RetestBestIP(ctx, func() {
		if appCtx != nil && appCtx.Err() == nil {
			started = true
			runtime.EventsEmit(appCtx, "ip_selection_start", nil)
		}
	})
	if started && appCtx.Err() == nil {
		runtime.EventsEmit(appCtx, "ip_selection_end", nil)
	}
	return err
}

// The updater runs under both configuration locks so legacy single-field calls
// cannot restore obsolete settings.
func (a *App) saveWorkshopIPSettings(update func(WorkshopIPSettings) WorkshopIPSettings, policy workshopIPSelectionPolicy, selector workshopIPSettingsSelector) error {
	a.configWriteMu.Lock()
	a.mu.Lock()
	previous := a.workshopIPSettingsLocked()
	settings, err := normalizeWorkshopIPSettings(update(previous))
	if err != nil {
		a.mu.Unlock()
		a.configWriteMu.Unlock()
		return err
	}
	snapshot := a.snapshotConfigLocked()
	snapshot.WorkshopPreferredIP = &settings.Enabled
	snapshot.WorkshopFixedIP = &settings.FixedIP
	snapshot.WorkshopIPOperator = settings.Operator
	if snapshot.MigrationVersion < configMigrationVersion {
		snapshot.MigrationVersion = configMigrationVersion
	}
	if err := a.writeConfigFileLocked(snapshot); err != nil {
		a.mu.Unlock()
		a.configWriteMu.Unlock()
		return errors.New("保存优选 IP 设置失败，请重试")
	}
	a.workshopPreferredIP = settings.Enabled
	a.workshopFixedIP = settings.FixedIP
	a.workshopIPOperator = settings.Operator
	a.migrationVersion = snapshot.MigrationVersion
	if previous != settings {
		selector.ApplySettings(settings.Enabled, settings.FixedIP, settings.Operator)
	}
	a.mu.Unlock()
	a.configWriteMu.Unlock()

	startAuto := settings.Enabled && settings.FixedIP == "" &&
		policy == workshopIPSelectionOnChange && previous != settings
	if policy == workshopIPSelectionOnEnable && settings.Enabled {
		a.startWorkshopIPSelectionWithSelector(selector)
	} else if startAuto {
		a.queueWorkshopIPSelection(settings, selector)
	}
	return nil
}

// startWorkshopIPSelection also serves startup callers. The saved fixed IP has
// already been applied synchronously; background work never reapplies old values.
func (a *App) startWorkshopIPSelection() {
	a.startWorkshopIPSelectionWithSelector(network.GlobalIPSelector)
}

func (a *App) startWorkshopIPSelectionWithSelector(selector workshopIPSettingsSelector) {
	settings := a.GetWorkshopIPSettings()
	if !settings.Enabled || a.GetWorkshopProxyConfig().Enabled {
		return
	}
	if settings.FixedIP == "" {
		a.queueWorkshopIPSelection(settings, selector)
		return
	}
	// Startup has always notified the UI when a saved fixed address is ready.
	// Do not reapply it here: another successful save may already be newer.
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx != nil && ctx.Err() == nil {
		runtime.EventsEmit(ctx, "ip_selection_end", nil)
	}
}

func (a *App) queueWorkshopIPSelection(expected WorkshopIPSettings, selector workshopIPSettingsSelector) {
	a.mu.RLock()
	pool := a.goroutinePool
	ctx := a.ctx
	a.mu.RUnlock()
	if pool == nil || pool.IsClosed() || (ctx != nil && ctx.Err() != nil) {
		return
	}
	// The bounded application pool can be occupied by scanning/import tasks.
	// Its blocking Submit would keep the settings UI waiting after persistence
	// already succeeded. The existing default pool admits this independent
	// background job immediately; GetBestIP retains its selection deduplication.
	if err := ants.Submit(func() {
		a.mu.RLock()
		current := a.workshopIPSettingsLocked()
		ctx := a.ctx
		a.mu.RUnlock()
		if pool.IsClosed() || current != expected || !current.Enabled || current.FixedIP != "" || a.GetWorkshopProxyConfig().Enabled || (ctx != nil && ctx.Err() != nil) {
			return
		}
		if ctx != nil {
			runtime.EventsEmit(ctx, "ip_selection_start", nil)
			defer runtime.EventsEmit(ctx, "ip_selection_end", nil)
		}
		// GetBestIP retains the original cached-result, candidate and speed-test
		// behavior. It reads the selector's current fixed IP before any testing.
		selector.GetBestIP("https://steamuserimages-a.akamaihd.net/ugc/test")
	}); err != nil {
		// Persistence already succeeded. A full/closed worker pool must not be
		// reported as a failed settings save or roll back the saved selection.
		log.Printf("无法启动优选 IP 任务: %v", err)
	}
}
