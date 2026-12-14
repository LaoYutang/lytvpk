import { getAPILineSnapshot, isCurrentAPILine } from "../../core/api-line.js";
import { isEmbeddedPageOpen } from "../../core/ui-shell.js";
import {
  configureFormModal,
  openServerFormModal,
  setupFormModalListeners as setupFormListeners,
} from "./form-modal.js";
import {
  configureDetailsModal,
  openServerDetailsModal,
  setupDetailsModalListeners as setupDetailsListeners,
} from "./details-modal.js";
import {
  configurePanelModal,
  setupPanelModalListeners as setupPanelListeners,
} from "./panel-modal.js";
import { normalizePanelUrl } from "./panel-url.js";
import { normalizeServerAddress } from "./address.js";
import { createServerItem, createEmptyServerItem, renderServerQueryState } from "./server-item.js";
import { configureServerViewMode, getServerDisplayMode } from "./view-mode.js";
import { serverKey } from "./server-key.js";
import { setupServerSortMenu } from "./sort-menu.js";
import { setupServerBatch } from "./batch-add.js";
import {
  setServerSort,
  resetServerOrder,
  finishServerRefresh,
  flushServerOrder,
  setupServerOrderListeners,
} from "./server-sort.js";
import {
  configureDirectConnect,
  setupDirectConnectListeners,
} from "./direct-connect.js";

export { setServerSort };

let showError;
let showNotification;
let showConfirmModal;
let switchAppPage;
let FetchServerInfo;
let FetchPlayerList;
let ConnectToServer;
let ExportServersToFile;
let GetMapName;
let GetServerStorage;
let SaveServerStorage;
let AddFavoriteServers;
let BrowserOpenURL;
let ClipboardGetText;
let ClipboardSetText;
let FetchPanelServerStatus;
let RestartPanelServer;
let FetchPanelMapList;
let FetchPanelMapFiles;
let FetchPanelMapIssues;
let ClearPanelMaps;
let DeletePanelMapFile;
let ChangePanelMap;
let FetchPanelMapHotReloadStatus;
let HotReloadPanelMaps;
let ChangePanelDifficulty;
let SendPanelRconCommand;
let SelectPanelMapUploadFiles;
let StartPanelMapUpload;
let GetPanelMapUploadTasks;
let RetryPanelMapUpload;
let CancelPanelMapUpload;
let ClearCompletedPanelMapUploads;

export function configureServers(deps) {
  configureServerViewMode(deps);
  ({
    showError,
    showNotification,
    showConfirmModal,
    switchAppPage,
    FetchServerInfo,
    FetchPlayerList,
    ConnectToServer,
    ExportServersToFile,
    GetMapName,
    GetServerStorage,
    SaveServerStorage,
    AddFavoriteServers,
    BrowserOpenURL,
    ClipboardGetText,
    ClipboardSetText,
    FetchPanelServerStatus,
    RestartPanelServer,
    FetchPanelMapList,
    FetchPanelMapFiles,
    FetchPanelMapIssues,
    ClearPanelMaps,
    DeletePanelMapFile,
    ChangePanelMap,
    FetchPanelMapHotReloadStatus,
    HotReloadPanelMaps,
    ChangePanelDifficulty,
    SendPanelRconCommand,
    SelectPanelMapUploadFiles,
    StartPanelMapUpload,
    GetPanelMapUploadTasks,
    RetryPanelMapUpload,
    CancelPanelMapUpload,
    ClearCompletedPanelMapUploads,
  } = deps);

  configureFormModal({
    showError,
    showNotification,
    getServers,
    saveServers,
    initServerStorage,
    renderServers,
    renderLaunchServerMenu,
  });

  configureDirectConnect({
    showError,
    connectServer,
    ClipboardGetText,
  });

  configureDetailsModal({
    showError,
    FetchServerInfo,
    FetchPlayerList,
    resolveMapName,
    escapeHtml,
    formatDuration,
    getServers,
    SERVER_ICONS,
  });

  configurePanelModal({
    showError,
    showNotification,
    showConfirmModal,
    openSteamPlayerLookup: deps.openSteamPlayerLookup,
    FetchPanelServerStatus,
    RestartPanelServer,
    FetchPanelMapList,
    FetchPanelMapFiles,
    FetchPanelMapIssues,
    ClearPanelMaps,
    DeletePanelMapFile,
    ChangePanelMap,
    FetchPanelMapHotReloadStatus,
    HotReloadPanelMaps,
    ChangePanelDifficulty,
    SendPanelRconCommand,
    SelectPanelMapUploadFiles,
    StartPanelMapUpload,
    GetPanelMapUploadTasks,
    RetryPanelMapUpload,
    CancelPanelMapUpload,
    ClearCompletedPanelMapUploads,
    BrowserOpenURL,
    resolveMapName,
    escapeHtml,
    escapeAttr,
    getIPHost,
    getServers,
    SERVER_ICONS,
    PANEL_MODE_LABELS,
    OFFICIAL_CAMPAIGNS,
  });
}

const RECENT_SERVER_LIMIT = 2;
let serverStorage = {
  servers: [],
  recentServers: [],
};
const pendingServerWrites = new Set();
let pendingBatch = null;

export const SERVER_ICONS = {
  play: `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polygon points="5 3 19 12 5 21 5 3"></polygon></svg>`,
  refresh: `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36"></path><path d="M21 3v6h-6"></path></svg>`,
  more: `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="1"></circle><circle cx="12" cy="5" r="1"></circle><circle cx="12" cy="19" r="1"></circle></svg>`,
  server: `<svg class="badge-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="4" width="18" height="6" rx="2"></rect><rect x="3" y="14" width="18" height="6" rx="2"></rect><path d="M7 7h.01"></path><path d="M7 17h.01"></path></svg>`,
  mode: `<svg class="badge-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="2" y="6" width="20" height="12" rx="2"></rect><path d="M6 12h4"></path><path d="M8 10v4"></path><path d="M15 11h.01"></path><path d="M18 13h.01"></path></svg>`,
  map: `<svg class="badge-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 18l-6 3V6l6-3 6 3 6-3v15l-6 3z"></path><path d="M9 3v15"></path><path d="M15 6v15"></path></svg>`,
  users: `<svg class="badge-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"></path><circle cx="9" cy="7" r="4"></circle><path d="M22 21v-2a4 4 0 0 0-3-3.87"></path><path d="M16 3.13a4 4 0 0 1 0 7.75"></path></svg>`,
  panel: `<svg class="badge-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="4" width="18" height="14" rx="2"></rect><path d="M8 20h8"></path><path d="M12 18v2"></path><path d="M7 8h.01"></path><path d="M10 8h7"></path><path d="M7 12h4"></path><path d="M14 12h3"></path></svg>`,
};

export const PANEL_MODE_LABELS = {
  coop: "合作",
  realism: "写实",
  versus: "对抗",
  survival: "生还",
  scavenge: "清道夫",
  mutation: "突变",
  mutations: "突变",
};

export const OFFICIAL_CAMPAIGNS = [
  {
    title: "死亡中心",
    chapters: [
      { code: "c1m1_hotel", title: "旅馆" },
      { code: "c1m2_streets", title: "街道" },
      { code: "c1m3_mall", title: "购物中心" },
      { code: "c1m4_atrium", title: "中庭" },
    ],
  },
  {
    title: "黑色狂欢节",
    chapters: [
      { code: "c2m1_highway", title: "公路" },
      { code: "c2m2_fairgrounds", title: "游乐场" },
      { code: "c2m3_coaster", title: "过山车" },
      { code: "c2m4_barns", title: "谷仓" },
      { code: "c2m5_concert", title: "音乐会" },
    ],
  },
  {
    title: "沼泽激战",
    chapters: [
      { code: "c3m1_plankcountry", title: "乡村" },
      { code: "c3m2_swamp", title: "沼泽" },
      { code: "c3m3_shantytown", title: "贫民窟" },
      { code: "c3m4_plantation", title: "种植园" },
    ],
  },
  {
    title: "暴风骤雨",
    chapters: [
      { code: "c4m1_milltown_a", title: "密尔城" },
      { code: "c4m2_sugarmill_a", title: "糖厂" },
      { code: "c4m3_sugarmill_b", title: "逃离工厂" },
      { code: "c4m4_milltown_b", title: "返回小镇" },
      { code: "c4m5_milltown_escape", title: "逃离小镇" },
    ],
  },
  {
    title: "教区",
    chapters: [
      { code: "c5m1_waterfront", title: "河岸" },
      { code: "c5m2_park", title: "公园" },
      { code: "c5m3_cemetery", title: "墓地" },
      { code: "c5m4_quarter", title: "特区" },
      { code: "c5m5_bridge", title: "桥" },
    ],
  },
  {
    title: "短暂时刻",
    chapters: [
      { code: "c6m1_riverbank", title: "河岸" },
      { code: "c6m2_bedlam", title: "地下通道" },
      { code: "c6m3_port", title: "港口" },
    ],
  },
  {
    title: "牺牲",
    chapters: [
      { code: "c7m1_docks", title: "码头" },
      { code: "c7m2_barge", title: "船舶" },
      { code: "c7m3_port", title: "港口" },
    ],
  },
  {
    title: "毫不留情",
    chapters: [
      { code: "c8m1_apartment", title: "公寓" },
      { code: "c8m2_subway", title: "地铁" },
      { code: "c8m3_sewers", title: "下水道" },
      { code: "c8m4_interior", title: "医院" },
      { code: "c8m5_rooftop", title: "屋顶" },
    ],
  },
  {
    title: "坠机险途",
    chapters: [
      { code: "c9m1_alleys", title: "小巷" },
      { code: "c9m2_lots", title: "卡车站" },
    ],
  },
  {
    title: "死亡丧钟",
    chapters: [
      { code: "c10m1_caves", title: "收费公路" },
      { code: "c10m2_drainage", title: "排水沟" },
      { code: "c10m3_ranchhouse", title: "教堂" },
      { code: "c10m4_mainstreet", title: "小镇" },
      { code: "c10m5_houseboat", title: "船屋" },
    ],
  },
  {
    title: "死亡机场",
    chapters: [
      { code: "c11m1_greenhouse", title: "温室" },
      { code: "c11m2_offices", title: "办公室" },
      { code: "c11m3_garage", title: "车库" },
      { code: "c11m4_terminal", title: "航站楼" },
      { code: "c11m5_runway", title: "跑道" },
    ],
  },
  {
    title: "血腥收获",
    chapters: [
      { code: "c12m1_hilltop", title: "森林" },
      { code: "c12m2_traintunnel", title: "隧道" },
      { code: "c12m3_bridge", title: "桥" },
      { code: "c12m4_barn", title: "火车站" },
      { code: "c12m5_cornfield", title: "农舍" },
    ],
  },
  {
    title: "刺骨寒溪",
    chapters: [
      { code: "c13m1_alpinecreek", title: "阿尔卑斯溪" },
      { code: "c13m2_southpinestream", title: "南松溪" },
      { code: "c13m3_memorialbridge", title: "纪念桥" },
      { code: "c13m4_cutthroatcreek", title: "割喉溪" },
    ],
  },
  {
    title: "临死一搏",
    chapters: [
      { code: "c14m1_junkyard", title: "垃圾场" },
      { code: "c14m2_lighthouse", title: "灯塔" },
    ],
  },
];

export async function initServerStorage() {
  try {
    const storage = await GetServerStorage();
    serverStorage = normalizeServerStorage(storage);
  } catch (e) {
    console.error("读取服务器配置失败:", e);
    serverStorage = { servers: [], recentServers: [] };
  }
}

export function getServers() {
  return [...serverStorage.servers].sort((a, b) => (b.weight || 0) - (a.weight || 0));
}

function saveServers(servers) {
  serverStorage = normalizeServerStorage({
    ...serverStorage,
    servers,
  });
  return persistServerStorage();
}

function normalizeAddress(address) {
  const value = String(address || "").trim();
  if (!value) return "";
  try {
    return normalizeServerAddress(value);
  } catch {
    return value;
  }
}

function getRawRecentServers() {
  const seen = new Set();
  return serverStorage.recentServers
    .map((server) => ({
      name: String(server?.name || "").trim(),
      address: normalizeAddress(server?.address),
      lastConnectedAt: Number(server?.lastConnectedAt) || 0,
    }))
    .filter((server) => {
      if (!server.address || seen.has(server.address)) return false;
      seen.add(server.address);
      return true;
    });
}

function saveRawRecentServers(servers) {
  serverStorage = normalizeServerStorage({
    ...serverStorage,
    recentServers: servers.slice(0, RECENT_SERVER_LIMIT),
  });
  persistServerStorage();
}

function persistServerStorage() {
  const promise = SaveServerStorage?.(serverStorage) || Promise.resolve();
  pendingServerWrites.add(promise);
  promise.catch((e) => {
    console.error("保存服务器配置失败:", e);
    showError?.("保存服务器配置失败: " + e);
  }).finally(() => pendingServerWrites.delete(promise));
  return promise;
}

// 旧入口会写入整份收藏。等已发出的保存完成，迟到的导入和连接回调则在追加后再取快照。
async function appendServerBatch(servers) {
  const append = () => AddFavoriteServers(servers);
  pendingBatch = pendingServerWrites.size
    ? Promise.allSettled(pendingServerWrites).then(append)
    : append();
  try {
    const result = await pendingBatch;
    if (result.added) serverStorage = normalizeServerStorage(result.storage);
    return result.added;
  } finally {
    pendingBatch = null;
  }
}

function normalizeServerStorage(storage = {}) {
  return {
    servers: Array.isArray(storage.servers)
      ? storage.servers
          .map((server) => ({
            id: String(server?.id || "").trim(),
            name: String(server?.name || "").trim(),
            address: normalizeAddress(server?.address),
            weight: Number(server?.weight) || 0,
            panelUrl: normalizePanelUrl(server?.panelUrl),
            panelPasswordSet: Boolean(
              server?.panelPasswordSet || server?.panelPassword
            ),
            ...(server?.panelPassword
              ? { panelPassword: String(server.panelPassword) }
              : {}),
            ...(server?.clearPanelPassword
              ? { clearPanelPassword: true }
              : {}),
          }))
          .filter((server) => server.name && server.address)
      : [],
    recentServers: Array.isArray(storage.recentServers)
      ? storage.recentServers
          .map((server) => ({
            name: String(server?.name || "").trim(),
            address: normalizeAddress(server?.address),
            lastConnectedAt: Number(server?.lastConnectedAt) || 0,
          }))
          .filter((server) => server.address)
      : [],
  };
}

export function getRecentServers() {
  const savedServers = getServers();
  const savedByAddress = new Map(
    savedServers.map((server) => [normalizeAddress(server.address), server])
  );

  return getRawRecentServers()
    .map((recent) => {
      const saved = savedByAddress.get(recent.address);
      if (!saved) return null;

      return {
        name: saved.name || recent.name || recent.address,
        address: saved.address,
        lastConnectedAt: recent.lastConnectedAt,
      };
    })
    .filter(Boolean)
    .sort((a, b) => b.lastConnectedAt - a.lastConnectedAt)
    .slice(0, RECENT_SERVER_LIMIT);
}

function recordRecentServer(address) {
  const normalizedAddress = normalizeAddress(address);
  if (!normalizedAddress) return;

  const saved = getServers().find(
    (server) => normalizeAddress(server.address) === normalizedAddress
  );
  // 未收藏的地址不会出现在最近列表中，记录只会挤掉有效的最近条目
  if (!saved) return;

  const nextServer = {
    name: saved.name,
    address: saved.address,
    lastConnectedAt: Date.now(),
  };
  const nextRecent = [
    nextServer,
    ...getRawRecentServers().filter(
      (server) => normalizeAddress(server.address) !== normalizedAddress
    ),
  ];

  saveRawRecentServers(nextRecent);
  renderLaunchServerMenu();
}

export async function resolveMapName(mapCode) {
  if (!mapCode) return mapCode;
  const line = getAPILineSnapshot();
  try {
    if (typeof GetMapName === "function") {
      const name = await GetMapName(mapCode);
      if (!isCurrentAPILine(line)) return mapCode;
      if (name && name.length > 0) {
        return name;
      }
    }
  } catch (e) {
    console.error("Failed to resolve map name via backend", e);
  }
  return mapCode;
}

let serverRows = [];
const serverInfoRequests = new Map();

export async function fetchServerInfo(address, key) {
  const row = serverRows.find((entry) =>
    key ? entry.key === key : entry.address === address
  );
  if (row) await queryServerRow(row);
}

async function queryServerRow(row) {
  const { item, address } = row;
  const request = {};
  serverInfoRequests.set(item, request);
  const isCurrentRequest = () => item.isConnected && serverInfoRequests.get(item) === request;

  try {
    renderServerQueryState(item, { status: "loading" }, SERVER_ICONS);
    const info = await FetchServerInfo(address);
    if (!isCurrentRequest()) return;
    if (!info || !Number.isInteger(info.players) || info.players < 0 ||
        !Number.isInteger(info.max_players) || info.max_players < 0) {
      throw new Error("服务器人数信息无效");
    }
    item.dataset.serverQueryName = String(info.name || "");
    row.nextPlayers = info.players;
    renderServerQueryState(item, { status: "success", info }, SERVER_ICONS, resolveMapName);
    applyServerSearch();
  } catch (err) {
    if (isCurrentRequest()) {
      console.error("获取服务器信息失败:", err);
      row.nextPlayers = -1;
      renderServerQueryState(item, { status: "error" }, SERVER_ICONS);
    }
  } finally {
    // 同一条目的新请求取代旧请求，迟到的结果不能结束当前轮次。
    if (serverInfoRequests.get(item) === request) {
      serverInfoRequests.delete(item);
      if (serverInfoRequests.size === 0) finishServerRefresh();
    }
  }
}

export function formatDuration(seconds) {
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = Math.floor(seconds % 60);

  if (h > 0) {
    return `${h}:${m.toString().padStart(2, "0")}:${s
      .toString()
      .padStart(2, "0")}`;
  }
  return `${m}:${s.toString().padStart(2, "0")}`;
}

export function escapeHtml(text) {
  const div = document.createElement("div");
  div.textContent = text == null ? "" : String(text);
  return div.innerHTML;
}

export function escapeAttr(text) {
  return escapeHtml(text).replace(/"/g, "&quot;").replace(/'/g, "&#39;");
}

function getIPHost(ip) {
  if (!ip) return "";
  return String(ip).split(":")[0];
}

export function openServerModal() {
  switchAppPage("servers");
}

export function closeServerModal() {
  switchAppPage("mods");
}

export async function handleProtocolFavoriteServer(data) {
  if (!data?.serverName || !data?.serverAddress) return;

  await initServerStorage();
  openServerModal();

  if (data.added) {
    showNotification("服务器已添加到收藏", "success");
  } else {
    showNotification("该服务器已在收藏中", "info");
  }
}

export function applyServerDisplayMode() {
  const mode = getServerDisplayMode();
  document.getElementById("server-list")?.classList.toggle("server-list-card", mode === "card");
  document.querySelectorAll("li.server-item").forEach((item) => {
    item.tabIndex = mode === "card" ? 0 : -1;
  });
}

export function applyServerSearch() {
  const query = (document.getElementById("server-search-input")?.value || "").trim().toLocaleLowerCase();
  const items = document.querySelectorAll("li.server-item");
  let matches = 0;
  items.forEach((item) => {
    const savedName = item.querySelector(".server-name").textContent;
    const names = [savedName, item.dataset.serverQueryName || ""];
    const visible = names.some((name) => name.toLocaleLowerCase().includes(query));
    item.classList.toggle("hidden", !visible);
    if (visible) matches++;
  });
  document.getElementById("server-search-empty")?.classList.toggle("hidden", !items.length || matches > 0);
}

export function renderServers() {
  const servers = getServers();
  const list = document.getElementById("server-list");
  serverInfoRequests.clear();
  list.replaceChildren();
  document.getElementById("global-dropdown")?.classList.add("hidden");

  serverRows = servers.map((server, index) => {
    const item = createServerListItem(server, index);
    list.appendChild(item);
    return {
      item,
      key: serverKey(server),
      address: server.address,
      name: server.name,
      // 查询失败和未知都排在确认在线的 0 人之后。
      players: -1,
      nextPlayers: -1,
    };
  });
  resetServerOrder(serverRows);
  applyServerDisplayMode();
  if (servers.length === 0) {
    list.appendChild(createEmptyServerItem(SERVER_ICONS));
    applyServerSearch();
    return;
  }

  const empty = document.createElement("li");
  empty.id = "server-search-empty";
  empty.className = "server-empty-state hidden";
  const title = document.createElement("div");
  title.className = "server-empty-title";
  title.textContent = "没有匹配的服务器";
  const description = document.createElement("div");
  description.className = "server-empty-text";
  description.textContent = "试试其他名称，或清空搜索。";
  empty.append(title, description);
  list.appendChild(empty);
  applyServerSearch();
  return Promise.allSettled(serverRows.map(queryServerRow));
}

function createServerListItem(server, index) {
  const li = createServerItem(server, index, SERVER_ICONS);
  const key = serverKey(server);
  const currentServer = () => getServers().find((entry) => serverKey(entry) === key);

  const openDetails = (e) => {
    if (e.target.closest("button")) return;
    openServerDetailsModal(key);
  };
  li.addEventListener("click", (e) => {
    if (getServerDisplayMode() === "card") openDetails(e);
  });
  li.addEventListener("dblclick", (e) => {
    if (getServerDisplayMode() === "list") openDetails(e);
  });
  li.addEventListener("keydown", (e) => {
    if (e.target === li && getServerDisplayMode() === "card" && ["Enter", " "].includes(e.key)) {
      e.preventDefault();
      openDetails(e);
    }
  });

  const connectBtn = li.querySelector(".connect-server-btn");
  if (connectBtn) {
    connectBtn.addEventListener("click", () => {
      const current = currentServer();
      if (current) connectServer(current.address);
    });
  }

  li.querySelector(".copy-server-address-btn").addEventListener("click", async (event) => {
    event.stopPropagation();
    try {
      const current = currentServer();
      if (!current) return;
      await ClipboardSetText(current.address);
      showNotification("服务器地址已复制", "success");
    } catch (error) {
      showError("复制服务器地址失败: " + error);
    }
  });
  li.querySelector(".server-panel-link")?.addEventListener("click", (event) => {
    event.stopPropagation();
    openServerDetailsModal(key);
  });

  const refreshBtn = li.querySelector(".refresh-server-btn");
  if (refreshBtn) {
    refreshBtn.addEventListener("click", (e) => {
      const target = e.target.closest(".refresh-server-btn");
      const icon = target.querySelector("svg");
      if (icon) icon.classList.add("spinning");
      target.disabled = true;

      fetchServerInfo(server.address, key).finally(() => {
        if (icon) icon.classList.remove("spinning");
        target.disabled = false;
      });
    });
  }

  const moreBtn = li.querySelector(".server-more-btn");
  if (moreBtn) {
    moreBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      if (!currentServer()) return;
      const dropdown = document.getElementById("global-dropdown");

      if (
        !dropdown.classList.contains("hidden") &&
        dropdown.dataset.serverKey === key
      ) {
        dropdown.classList.add("hidden");
        flushServerOrder();
        return;
      }

      const rect = moreBtn.getBoundingClientRect();
      dropdown.style.top = `${rect.bottom + 5}px`;
      dropdown.style.left = `${rect.right - 100}px`;

      dropdown.dataset.serverKey = key;
      dropdown.classList.remove("hidden");
    });
  }

  return li;
}

function setupServerRefresh() {
  const button = document.getElementById("refresh-all-servers-btn");
  if (!button) return;

  button.addEventListener("click", refreshAllServers);
  document.addEventListener("keydown", (event) => {
    if (event.key !== "F5" || event.defaultPrevented ||
        event.ctrlKey || event.altKey || event.shiftKey || event.metaKey) return;
    if (!isEmbeddedPageOpen("servers") || document.hidden || button.closest(".hidden")) return;
    if (document.querySelector(".modal:not(.hidden), dialog[open]") ||
        document.getElementById("image-preview-modal")?.style.display === "flex") return;

    // 长按和刷新期间也要阻止 WebView 重载，按钮的禁用状态负责拦截重复刷新。
    event.preventDefault();
    if (!event.repeat) button.click();
  });
}

export function refreshAllServers() {
  const btn = document.getElementById("refresh-all-servers-btn");
  if (btn) {
    const icon = btn.querySelector(".icon-svg");
    if (icon) icon.classList.add("spinning");
    btn.disabled = true;
  }

  return Promise.allSettled(serverRows.map(queryServerRow)).finally(() => {
    if (btn) {
      const icon = btn.querySelector(".icon-svg");
      if (icon) icon.classList.remove("spinning");
      btn.disabled = false;
    }
  });
}

function deleteServer(server) {
  const key = serverKey(server);
  showConfirmModal(
    "删除服务器",
    `确定要删除服务器 "${server.name}" 吗？`,
    async () => {
      const currentServers = getServers();
      const idx = currentServers.findIndex((entry) => serverKey(entry) === key);
      if (idx < 0) {
        showError("删除失败：服务器已不存在");
        return false;
      }
      currentServers.splice(idx, 1);
      try {
        await saveServers(currentServers);
      } catch {
        await initServerStorage();
        return false;
      }
      renderServers();
      renderLaunchServerMenu();
      showNotification("服务器已删除", "success");
    }
  );
}

function connectServer(address, options = {}) {
  const server = getServers().find(
    (item) => normalizeAddress(item.address) === normalizeAddress(address)
  );

  ConnectToServer(address)
    .then(async () => {
      if (pendingBatch) await Promise.allSettled([pendingBatch]);
      recordRecentServer(address);
      if (options.notify && typeof showNotification === "function") {
        showNotification(`正在连接 ${server?.name || address}...`, "success");
      }
    })
    .catch((err) => {
      console.error("连接服务器失败:", err);
      showError("连接服务器失败: " + err);
    });
}

function exportServersToClipboard() {
  const servers = getExportableServers();
  const json = JSON.stringify(servers, null, 2);
  navigator.clipboard
    .writeText(json)
    .then(() => {
      showNotification("服务器配置已复制到剪贴板", "success");
    })
    .catch((err) => {
      console.error("复制失败:", err);
      showError("复制失败: " + err);
    });
}

function exportServersToFile() {
  const servers = getExportableServers();
  const json = JSON.stringify(servers, null, 2);

  ExportServersToFile(json)
    .then((path) => {
      if (path) {
        showNotification("服务器配置已导出", "success");
      }
    })
    .catch((err) => {
      console.error("导出失败:", err);
      showError("导出失败: " + err);
    });
}

async function importServersFromClipboard() {
  try {
    const text = await navigator.clipboard.readText();
    if (!text) {
      showError("剪贴板为空");
      return;
    }
    importServers(text);
  } catch (err) {
    console.error("读取剪贴板失败:", err);
    showError("无法读取剪贴板: " + err);
  }
}

async function importServers(jsonStr) {
  if (pendingBatch) await Promise.allSettled([pendingBatch]);
  try {
    const newServers = JSON.parse(jsonStr);
    if (!Array.isArray(newServers)) {
      throw new Error("数据格式错误: 必须是服务器数组");
    }

    const currentServers = getServers();
    let addedCount = 0;

    newServers.forEach((server) => {
      if (server.name && server.address) {
        let address;
        try {
          address = normalizeServerAddress(server.address);
        } catch {
          return;
        }
        const existingIndex = currentServers.findIndex(
          (s) => normalizeAddress(s.address) === address
        );

        if (existingIndex === -1) {
          currentServers.push({
            name: server.name,
            address,
            weight: server.weight || 0,
            panelUrl: normalizePanelUrl(server.panelUrl),
          });
          addedCount++;
        }
      }
    });

    if (addedCount > 0) {
      saveServers(currentServers);
      renderServers();
      renderLaunchServerMenu();
      showNotification(`成功导入 ${addedCount} 个新服务器`, "success");
    } else {
      showNotification("没有发现新的服务器配置", "info");
    }
  } catch (e) {
    console.error("导入失败:", e);
    showError("导入失败: " + e.message);
  }
}

function getExportableServers() {
  return getServers().map((server) => ({
    name: server.name,
    address: server.address,
    weight: server.weight || 0,
    ...(server.panelUrl ? { panelUrl: server.panelUrl } : {}),
  }));
}

export function setupLaunchServerMenu() {
  const popover = document.getElementById("launch-server-popover");
  const wrapper = document.querySelector(".sidebar-launch-wrapper");
  if (!popover || popover.dataset.bound === "true") return;

  popover.dataset.bound = "true";
  renderLaunchServerMenu();

  wrapper?.addEventListener("pointerenter", renderLaunchServerMenu);
  popover.addEventListener("click", (event) => {
    const option = event.target.closest(".launch-server-option");
    if (!option) return;

    event.preventDefault();
    event.stopPropagation();
    connectServer(option.dataset.address, { notify: true });
  });
}

function renderLaunchServerMenu() {
  const popover = document.getElementById("launch-server-popover");
  if (!popover) return;

  const recentServers = getRecentServers().slice().reverse();
  const content =
    recentServers.length > 0
      ? recentServers
          .map(
            (server) => `
              <button
                class="launch-server-option"
                type="button"
                role="menuitem"
                data-address="${escapeAttr(server.address)}"
              >
                <span class="launch-server-icon" aria-hidden="true">${SERVER_ICONS.server}</span>
                <span class="launch-server-name">${escapeHtml(server.name)}</span>
              </button>
            `
          )
          .join("")
      : `
          <div class="launch-server-empty" role="status">
            <span>暂无最近</span>
          </div>
        `;

  popover.innerHTML = `
    <div class="launch-server-list">${content}</div>
  `;
}

export function setupServerModalListeners() {
  setupFormListeners();
  setupServerBatch(appendServerBatch, (added, skipped) => {
    renderServers();
    renderLaunchServerMenu();
    const suffix = skipped ? `，跳过 ${skipped} 行重复地址` : "";
    showNotification(`已添加 ${added} 台服务器${suffix}`, "success");
  });
  setupDetailsListeners();
  setupPanelListeners();
  setupDirectConnectListeners();
  setupServerOrderListeners();
  setupServerSortMenu(setServerSort, flushServerOrder);

  const search = document.getElementById("server-search-input");
  const searchServers = () => {
    document.getElementById("global-dropdown")?.classList.add("hidden");
    applyServerSearch();
    flushServerOrder();
  };
  search?.addEventListener("input", searchServers);
  search?.addEventListener("search", searchServers);

  window.addEventListener("server-display-mode-changed", applyServerDisplayMode);
  applyServerDisplayMode();

  // 数据导入导出
  document
    .getElementById("export-clipboard-btn")
    .addEventListener("click", exportServersToClipboard);
  document
    .getElementById("export-file-btn")
    .addEventListener("click", exportServersToFile);
  document
    .getElementById("import-clipboard-btn")
    .addEventListener("click", importServersFromClipboard);

  const fileInput = document.getElementById("import-file-input");
  document
    .getElementById("import-file-btn")
    .addEventListener("click", () => fileInput.click());
  fileInput.addEventListener("change", (e) => {
    const file = e.target.files[0];
    if (!file) return;

    const reader = new FileReader();
    reader.onload = (event) => {
      importServers(event.target.result);
      fileInput.value = "";
    };
    reader.onerror = () => showError("读取文件失败");
    reader.readAsText(file);
  });

  setupServerActionMenu();
  setupServerRefresh();

  window.addEventListener("click", (event) => {
    if (event.target === document.getElementById("server-modal")) closeServerModal();
  });
}

export function setupServerActionMenu() {
  // 菜单展开后可能发生刷新或收藏变动，执行时重新按标识找回目标。
  const dropdown = document.getElementById("global-dropdown");
  const closeDropdown = () => {
    dropdown.classList.add("hidden");
    flushServerOrder();
  };
  for (const [action, run] of [
    ["edit", openServerFormModal],
    ["delete", deleteServer],
    ["details", (server) => openServerDetailsModal(serverKey(server))],
  ]) {
    document.getElementById(`global-${action}-server-btn`).addEventListener("click", () => {
      const server = getServers().find((entry) => serverKey(entry) === dropdown.dataset.serverKey);
      closeDropdown();
      if (server) run(server);
      else showError("服务器已不存在");
    });
  }

  window.addEventListener("click", (event) => {
    if (
      !event.target.closest(".server-more-btn") &&
      !event.target.closest("#global-dropdown")
    ) {
      closeDropdown();
    }
  });

  // 滚动时关闭下拉菜单
  window.addEventListener("scroll", closeDropdown, true);
}
