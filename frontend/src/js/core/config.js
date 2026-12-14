import { normalizeAPILine, setAPILineState } from "./api-line.js";
import { setWorkshopProxyState } from "./workshop-connection.js";
import {
  GetAppConfig,
  GetConfigMigrationVersion,
  MigrateLocalStorageConfig,
  SaveAppConfig,
} from "../../../wailsjs/go/app/App";

const LEGACY_STORAGE_KEYS = {
  config: "vpk-manager-config",
  theme: "theme",
  lastUpdateCheckTime: "lastUpdateCheckTime",
  servers: "vpk-manager-servers",
  recentServers: "vpk-manager-recent-servers",
  watchLaterItems: "workshop-watch-later-items",
};

export const DOWNLOAD_LIMITS = [1, 2, 3, 4, 5, 6, 7, 8];

const DEFAULT_CONFIG = {
  apiLine: "primary",
  maxConcurrentDownloads: 3,
  modRotationConfig: {
    enableCharacters: false,
    enableWeapons: false,
  },
  workshopPreferredIP: true,
  workshopProxy: { enabled: false, type: "http", host: "", port: 0 },
  workshopDNS: { mode: "dnspod", customAddress: "" },
  workshopFixedIP: "",
  workshopIPOperator: "",
  workshopMetaEnabled: true,
  workshopUpdateCheckEnabled: false,
  workshopBrowserTarget: "mirror",
  workshopTranslateProvider: "microsoft",
  defaultDirectory: "",
  savedDirectories: [],
  lastActiveDirectory: "",
  displayMode: "list",
  serverDisplayMode: "list",
  sortType: "name",
  sortOrder: "asc",
  filterLayoutMode: "compact",
  boxSelectionEnabled: true,
  ctrlClickSelectionEnabled: true,
  theme: "",
  ignoredVersion: "",
  lastUpdateCheckTime: "",
  snapshotDirectory: "",
  migrationVersion: 0,
};

// 最大保存目录数量
export const MAX_DIRECTORIES = 10;

let configCache = cloneConfig(DEFAULT_CONFIG);

export async function migrateLegacyLocalStorageIfNeeded() {
  const migrationVersion = await GetConfigMigrationVersion();
  if (Number(migrationVersion) >= 2) {
    return false;
  }

  const payload = {
    config: localStorage.getItem(LEGACY_STORAGE_KEYS.config) || "",
    theme: localStorage.getItem(LEGACY_STORAGE_KEYS.theme) || "",
    lastUpdateCheckTime:
      localStorage.getItem(LEGACY_STORAGE_KEYS.lastUpdateCheckTime) || "",
    servers: localStorage.getItem(LEGACY_STORAGE_KEYS.servers) || "",
    recentServers:
      localStorage.getItem(LEGACY_STORAGE_KEYS.recentServers) || "",
    watchLaterItems:
      localStorage.getItem(LEGACY_STORAGE_KEYS.watchLaterItems) || "",
  };

  await MigrateLocalStorageConfig(payload);

  Object.values(LEGACY_STORAGE_KEYS).forEach((key) => {
    localStorage.removeItem(key);
  });

  return true;
}

export async function initConfig() {
  const config = await GetAppConfig();
  configCache = normalizeConfig(config);
  setWorkshopProxyState(configCache.workshopProxy);
  setAPILineState(configCache.apiLine);
  return getConfig();
}

// 获取配置。运行时读取内存缓存，启动时由 initConfig 从后端配置文件填充。
export function getConfig() {
  return cloneConfig(configCache);
}

// 保存配置到后端 config.json，同时立即更新本地缓存。
export function saveConfig(config) {
  configCache = normalizeConfig({
    ...configCache,
    ...config,
    // Network cards publish their confirmed values through updateConfigCache.
    // An older general-preference snapshot must not restore any network value.
    apiLine: configCache.apiLine,
    workshopProxy: configCache.workshopProxy,
    workshopDNS: configCache.workshopDNS,
    workshopPreferredIP: configCache.workshopPreferredIP,
    workshopFixedIP: configCache.workshopFixedIP,
    workshopIPOperator: configCache.workshopIPOperator,
    maxConcurrentDownloads: configCache.maxConcurrentDownloads,
    // Server view changes use their own setter; old preference snapshots cannot undo them.
    serverDisplayMode: configCache.serverDisplayMode,
  });
  const savePromise = SaveAppConfig(configCache);
  savePromise.catch((error) => {
    console.error("保存配置失败:", error);
  });
  return savePromise;
}

export function updateConfigCache(patch) {
  configCache = normalizeConfig({
    ...configCache,
    ...patch,
  });
  setWorkshopProxyState(configCache.workshopProxy);
  setAPILineState(configCache.apiLine);
  return getConfig();
}

function normalizeConfig(config = {}) {
  const next = {
    ...DEFAULT_CONFIG,
    ...config,
  };
  next.apiLine = normalizeAPILine(next.apiLine);
  if (!DOWNLOAD_LIMITS.includes(next.maxConcurrentDownloads)) {
    next.maxConcurrentDownloads = DEFAULT_CONFIG.maxConcurrentDownloads;
  }

  next.modRotationConfig = {
    ...DEFAULT_CONFIG.modRotationConfig,
    ...(config.modRotationConfig || {}),
  };
  next.workshopDNS = {
    ...DEFAULT_CONFIG.workshopDNS,
    ...(config.workshopDNS || {}),
  };
  next.workshopProxy = {
    ...DEFAULT_CONFIG.workshopProxy,
    ...(config.workshopProxy || {}),
  };
  next.savedDirectories = Array.isArray(config.savedDirectories)
    ? config.savedDirectories
    : [];
  next.displayMode = next.displayMode || DEFAULT_CONFIG.displayMode;
  next.serverDisplayMode = next.serverDisplayMode === "card" ? "card" : "list";
  next.sortType = ["name", "date", "loadOrder"].includes(next.sortType)
    ? next.sortType
    : DEFAULT_CONFIG.sortType;
  next.sortOrder = ["asc", "desc"].includes(next.sortOrder)
    ? next.sortOrder
    : next.sortType === "date" ? "desc" : "asc";
  next.filterLayoutMode =
    next.filterLayoutMode || DEFAULT_CONFIG.filterLayoutMode;
  next.workshopBrowserTarget =
    next.workshopBrowserTarget || DEFAULT_CONFIG.workshopBrowserTarget;
  next.workshopTranslateProvider =
    next.workshopTranslateProvider === "yandex" || next.workshopTranslateProvider === "custom"
      ? next.workshopTranslateProvider
      : DEFAULT_CONFIG.workshopTranslateProvider;
  next.migrationVersion = Number(next.migrationVersion) || 0;

  return cloneConfig(next);
}

function cloneConfig(config) {
  return JSON.parse(JSON.stringify(config));
}
