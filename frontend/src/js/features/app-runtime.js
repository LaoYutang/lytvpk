import {
  initAppShell,
  switchAppPage,
  getCurrentPage,
  refreshActiveIndicator,
} from "../core/ui-shell.js";
import {
  getConfig,
  initConfig,
  migrateLegacyLocalStorageIfNeeded,
  saveConfig,
  updateConfigCache,
} from "../core/config.js";
import { initTheme, setupThemeToggle } from "../core/theme.js";
import { escapeHtml } from "../core/utils.js";
import { renderAboutPage } from "./about/about.js";
import { renderDiagnosticsPage } from "./diagnostics/diagnostics-page.js";
import { openVPKUnpackTool } from "./diagnostics/vpk-unpack.js";
import { openMDMPReportTool } from "./diagnostics/mdmp-report.js";
import { openVPKPackTool } from "./diagnostics/vpk-pack.js";
import { openSnapshotTool } from "./diagnostics/snapshot-tool.js";
import { openSteamPlayerLookup } from "./diagnostics/steam-player-lookup.js";
import {
  importSprayFiles,
  importSprayPaths,
  isSprayImportFile,
  isSprayImportPath,
  openSprayTool,
} from "./spray/spray-tool.js";
import {
  configureDropImport,
  handleDropImportPaths,
  inspectDroppedFolders,
} from "./drop-import.js";
import {
  configureModelStatsScan,
  openModelStatsScanModal,
} from "./diagnostics/model-stats-scan.js";
import { renderSettingsPage } from "./settings/settings-page.js";
import {
  configureServers,
  setupServerModalListeners,
  closeServerModal,
  setupLaunchServerMenu,
  initServerStorage,
  getServers,
  handleProtocolFavoriteServer,
} from "./servers/servers.js";
import {
  updatePanelUploadTaskInList,
  updatePanelUploadProgress,
  handlePanelUploadTasksCleared,
} from "./servers/panel-modal.js";
import {
  configureUpdates,
  checkAndInstallUpdate,
  manualCheckUpdate,
  showUpdateModal,
} from "./update/updates.js";
import {
  configureConflicts,
  showConflictModal,
  hideConflictModal,
  startConflictCheck,
} from "./conflicts/conflicts.js";
import {
  configureSettings,
  showGlobalSettings,
  renderSettingsPageWithDeps,
  invalidateSettingsPageRender,
} from "./settings/settings.js";
import {
  initProblemModScanAutoRestore,
  openProblemModScanIntro,
} from "./settings/problem-mod-scan.js";
import {
  configureWorkshopBrowser,
  browserState,
  openBrowser,
  loadWorkshopList,
  renderWorkshopSidebar,
  handleProtocolParse,
  handleProtocolWorkshop,
  initWatchLaterStorage,
} from "./workshop/workshop-browser.js";
import { showError, showNotification, handleError } from "../core/toast.js";
import { getWorkshopRoute, isCurrentWorkshopRoute, setWorkshopImageBaseURL } from "../core/workshop-connection.js";
import { showWorkshopRequestError } from "./workshop/request-error.js";
import { showWorkshopUpdateResult } from "./update/workshop-check.js";
import { appState, applyConfigToAppState } from "./state.js";
import { renderFileList } from "./file-list/render.js";
import {
  handleSearch,
  performSearch,
  resetFilters,
  renderTagFilters,
  refreshFilesKeepFilter,
} from "./file-list/filters.js";
import { setupSortEvents } from "./file-list/sorting.js";
import {
  selectAll,
  deselectAll,
  enableSelected,
  disableSelected,
  exportZipSelected,
  deleteSelected,
  moveSelected,
  transferSelectedWorkshopFiles,
  batchToggleVisibility,
  disableAllMods,
} from "./file-list/actions.js";
import { setupFileListEventDelegation } from "./file-list/events.js";
import { initBoxSelection } from "./file-list/box-selection.js";
import { showServerSubmenu } from "./file-list/context-menu.js";
import { shareSelectedWorkshopItems } from "./file-list/share.js";
import {
  toggleFile,
  moveFileToAddons,
  deleteFile,
  openFileLocation,
  toggleFileVisibility,
  renameFile,
} from "./file-list/operations.js";
import {
  manualRotate,
  initModRotationState,
  toggleModRotation,
} from "./mods/mod-rotation.js";
import {
  openWorkshopModal,
  openWorkshopParse,
  closeWorkshopModal,
  checkWorkshopUrl,
  downloadWorkshopFile,
  updateDownloadButtonLabel,
  copyCurrentDownloadUrls,
  applyWorkshopGroups,
} from "./downloads/workshop-modal.js";
import { initDownloadsPage, selectDownloadsTab } from "./downloads/downloads-page.js";
import {
  refreshTaskList,
  updateTaskInList,
  updateTaskProgress,
  setupClearCompletedTasks,
} from "./downloads/task-list.js";
import { setupWorkshopHistory } from "./downloads/workshop-history.js";
import { openSetTagsModal, setupTagModalListeners } from "./file-list/tags.js";
import {
  openBatchSetTagsModal,
  setupBatchTagsModalListeners,
} from "./file-list/batch-tags.js";
import { showConfirmModal } from "./modals/confirm.js";
import {
  showExitModal,
  closeExitModal,
  confirmExit,
  showExitSaveError,
} from "./modals/exit.js";
import { showInfoModal, closeInfoModal } from "./modals/info.js";
import { closeModal, showFileDetail } from "./modals/detail.js";
import {
  openLoadOrderEditor,
  setupLoadOrderEditor,
} from "./modals/load-order-editor.js";
import {
  checkInitialDirectory,
  selectDirectory,
  handleUpload,
  launchL4D2,
  initWorkshopState,
  setupPageChangeListeners,
  disableGlobalContextMenu,
  setupInputContextMenu,
} from "./app-init.js";

import {
  HandleFileDrop,
  HandlePlannedFileDrop,
  InspectDroppedFolders,
  FetchServerInfo,
  FetchPlayerList,
  ConnectToServer,
  ExportServersToFile,
  GetMapName,
  CheckUpdate,
  GetMirrorsInitial,
  TestMirrorsLatency,
  GetWorkshopIPSettings,
  SetWorkshopIPSettings,
  ReselectWorkshopIP,
  GetWorkshopDNSConfig,
  GetWorkshopProxyConfig,
  SetWorkshopProxyConfig,
  TestWorkshopProxy,
  GetWorkshopImageBaseURL,
  SetWorkshopDNSConfig,
  GetAPILine,
  SetAPILine,
  GetAPILineStatus,
  GetWorkshopIPOptions,
  GetWorkshopMetaEnabled,
  GetWorkshopUpdateCheckEnabled,
  GetWorkshopBrowserTarget,
  GetWorkshopTranslateProvider,
  GetWorkshopTranslateCustomBaseURL,
  GetWorkshopTranslateCustomModelId,
  HasWorkshopTranslateCustomAPIKey,
  IsSelectingIP,
  GetCurrentBestIP,
  GetCurrentBestIPOption,
  CheckConflicts,
  SetWorkshopMetaEnabled,
  SetWorkshopUpdateCheckEnabled,
  SetWorkshopBrowserTarget,
  SetWorkshopTranslateProvider,
  SetWorkshopTranslateCustomBaseURL,
  SetWorkshopTranslateCustomModelId,
  SetWorkshopTranslateCustomAPIKey,
  DoUpdate,
  RestartApplication,
  FetchWorkshopList,
  FetchWorkshopDetail,
  TranslateWorkshopDescription,
  GetAppVersion,
  CheckModUpdates,
  GetServerStorage,
  SaveServerStorage,
  AddFavoriteServers,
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
  SendPanelRconCommand,
  SelectPanelMapUploadFiles,
  StartPanelMapUpload,
  GetPanelMapUploadTasks,
  RetryPanelMapUpload,
  CancelPanelMapUpload,
  ClearCompletedPanelMapUploads,
  GetWorkshopWatchLaterStorage,
  SaveWorkshopWatchLaterStorage,
  GetProblemModScanSession,
  LookupSteamPlayer,
  SelectDirectory,
  GetSnapshotDirectory,
  SetSnapshotDirectory,
  OpenSnapshotDirectory,
} from "../../../wailsjs/go/app/App";

import {
  EventsOn,
  EventsEmit,
  OnFileDrop,
  BrowserOpenURL,
  ClipboardGetText,
  ClipboardSetText,
  WindowMinimise,
  WindowToggleMaximise,
  Quit,
} from "../../../wailsjs/runtime/runtime";

// 暴露给全局使用，以便在 onclick 中调用
window.BrowserOpenURL = BrowserOpenURL;

const SPRAY_FILE_DROP_FALLBACK_DELAY_MS = 300;
const DOM_SPRAY_DROP_SUPPRESS_MS = 1200;
// 窗口尺寸稳定后再上报后端，避免拖拽过程中频繁触发
const WINDOW_RESIZE_REPORT_DELAY_MS = 400;
const WINDOW_RESIZED_EVENT = "window:resized";

let fileDropGuardsConfigured = false;
let pendingSprayFileDropFallback = null;
let sprayFileDropFallbackToken = 0;
let lastDomSprayFallbackAt = 0;
let lastDomSprayFallbackNames = new Set();
let windowResizeReportTimer = null;

const ChangePanelDifficulty = (serverID, difficulty) => {
  const method = window?.go?.app?.App?.ChangePanelDifficulty;
  if (typeof method !== "function") {
    return Promise.reject(new Error("当前后端不支持修改难度"));
  }
  return method(serverID, difficulty);
};

function showSteamPlayerLookup(initialSteamID) {
  openSteamPlayerLookup({
    lookupPlayer: LookupSteamPlayer,
    copyText: ClipboardSetText,
    openExternal: BrowserOpenURL,
    initialSteamID,
  });
}

configureServers({
  getConfig,
  saveConfig,
  updateConfigCache,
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
  openSteamPlayerLookup: showSteamPlayerLookup,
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
});

configureUpdates({
  getConfig,
  saveConfig,
  EventsOn,
  CheckUpdate,
  GetMirrorsInitial,
  TestMirrorsLatency,
  DoUpdate,
  RestartApplication,
});

configureConflicts({
  showFileDetail,
  refreshFilesKeepFilter,
  EventsOn,
  showError,
  CheckConflicts,
  toggleFile,
  moveFileToAddons,
});

configureModelStatsScan({
  EventsOn,
  showError,
});

configureDropImport({
  EventsOn,
  HandleFileDrop,
  HandlePlannedFileDrop,
  InspectDroppedFolders,
});

configureSettings({
  appState,
  getConfig,
  saveConfig,
  renderFileList,
  renderTagFilters,
  refreshFilesKeepFilter,
  showNotification,
  showError,
  SelectDirectory,
  GetSnapshotDirectory,
  SetSnapshotDirectory,
  OpenSnapshotDirectory,
  renderSettingsPage,
  GetWorkshopIPSettings,
  SetWorkshopIPSettings,
  ReselectWorkshopIP,
  GetWorkshopDNSConfig,
  GetWorkshopProxyConfig,
  SetWorkshopProxyConfig,
  TestWorkshopProxy,
  SetWorkshopDNSConfig,
  GetAPILine,
  SetAPILine,
  GetAPILineStatus,
  GetWorkshopIPOptions,
  GetWorkshopMetaEnabled,
  GetWorkshopUpdateCheckEnabled,
  GetWorkshopBrowserTarget,
  GetWorkshopTranslateProvider,
  GetWorkshopTranslateCustomBaseURL,
  GetWorkshopTranslateCustomModelId,
  HasWorkshopTranslateCustomAPIKey,
  IsSelectingIP,
  GetCurrentBestIP,
  GetCurrentBestIPOption,
  SetWorkshopMetaEnabled,
  SetWorkshopUpdateCheckEnabled,
  SetWorkshopBrowserTarget,
  SetWorkshopTranslateProvider,
  SetWorkshopTranslateCustomBaseURL,
  SetWorkshopTranslateCustomModelId,
  SetWorkshopTranslateCustomAPIKey,
  CheckModUpdates,
  EventsOn,
  switchAppPage,
});

configureWorkshopBrowser({
  switchAppPage,
  showNotification,
  showError,
  BrowserOpenURL,
  ClipboardGetText,
  ClipboardSetText,
  FetchWorkshopList,
  FetchWorkshopDetail,
  TranslateWorkshopDescription,
  GetWorkshopTranslateProvider,
  GetWorkshopBrowserTarget,
  IsSelectingIP,
  closeModal,
  openWorkshopModal,
  openWorkshopParse,
  EventsOn,
  GetWorkshopWatchLaterStorage,
  SaveWorkshopWatchLaterStorage,
});

// 初始化应用
document.addEventListener("DOMContentLoaded", function () {
  initializeApp().catch((error) => {
    console.error("应用初始化失败:", error);
    showError("应用初始化失败: " + error);
  });
});

const UPDATE_CHECK_INTERVAL = 24 * 60 * 60 * 1000; // 24小时

let _updateCheckTimer = null;
let _updateCheckPending = false;

async function runScheduledWorkshopUpdateCheck() {
  const isEnabled = () => {
    const config = getConfig();
    return config.workshopUpdateCheckEnabled === true && config.workshopMetaEnabled === true;
  };
  if (_updateCheckPending || !isEnabled()) return;
  _updateCheckPending = true;
  const snapshot = getWorkshopRoute();
  const line = snapshot.line;
  try {
    const result = await CheckModUpdates();
    if (!isCurrentWorkshopRoute(snapshot) || !isEnabled()) return;
    if (!showWorkshopUpdateResult(result, { line, onRetry: runScheduledWorkshopUpdateCheck, notify: showNotification })) return;
    const nextConfig = getConfig();
    nextConfig.lastUpdateCheckTime = String(Date.now());
    saveConfig(nextConfig);
  } catch (err) {
    if (!isCurrentWorkshopRoute(snapshot) || !isEnabled()) return;
    showWorkshopRequestError({
      title: "更新检查未完成",
      error: err,
      line,
      fallback: "未能取得工坊更新检查结果，请重新检查。",
      retryLabel: "重新检查",
      retryHint: "可以点击“重新检查”再次检查，或在设置中切换线路后重试。",
      onRetry: runScheduledWorkshopUpdateCheck,
    });
  } finally {
    _updateCheckPending = false;
  }
}

async function initUpdateCheck() {
  try {
    const updateCheckEnabled = await GetWorkshopUpdateCheckEnabled();
    appState.workshopUpdateCheckEnabled = updateCheckEnabled;
    if (!updateCheckEnabled) return;

    const config = getConfig();
    const lastCheck = config.lastUpdateCheckTime;
    const now = Date.now();
    if (!lastCheck || now - Number(lastCheck) >= UPDATE_CHECK_INTERVAL) {
      // 延迟30秒后首次检测，避免和IP优选等其他启动任务冲突
      setTimeout(runScheduledWorkshopUpdateCheck, 30000);
    }

    // 每小时检查一次是否超过24小时
    if (_updateCheckTimer) clearInterval(_updateCheckTimer);
    _updateCheckTimer = setInterval(
      async () => {
        const last = getConfig().lastUpdateCheckTime;
        if (!last || Date.now() - Number(last) >= UPDATE_CHECK_INTERVAL) {
          await runScheduledWorkshopUpdateCheck();
        }
      },
      60 * 60 * 1000
    );
  } catch (err) {
    console.warn("更新检测初始化失败:", err);
  }
}

function setupFileDropGuards() {
  if (fileDropGuardsConfigured) return;
  fileDropGuardsConfigured = true;

  window.addEventListener("dragenter", guardFileDragEvent, true);
  window.addEventListener("dragover", guardFileDragEvent, true);
  window.addEventListener("drop", handleGlobalDropEvent, true);
}

function guardFileDragEvent(event) {
  if (!hasExternalFileDragData(event)) return;
  event.preventDefault();
  setDropEffect(event, "copy");
}

function handleGlobalDropEvent(event) {
  const hasExternalFiles = hasExternalFileDragData(event);

  event.preventDefault();
  if (!hasExternalFiles) return;

  setDropEffect(event, "copy");

  const sprayFiles = getDroppedFiles(event).filter(isSprayImportFile);
  if (sprayFiles.length > 0) {
    scheduleSprayFileDropFallback(sprayFiles);
  }
}

function hasExternalFileDragData(event) {
  return getDataTransferTypes(event).includes("Files");
}

function getDataTransferTypes(event) {
  return Array.from(event.dataTransfer?.types || []);
}

function getDroppedFiles(event) {
  const items = Array.from(event.dataTransfer?.items || []);
  if (items.length > 0) {
    return items
      .filter((item) => item.kind === "file" && !item.webkitGetAsEntry?.()?.isDirectory)
      .map((item) => item.getAsFile())
      .filter(Boolean);
  }
  return Array.from(event.dataTransfer?.files || []);
}

function setDropEffect(event, effect) {
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = effect;
  }
}

function scheduleSprayFileDropFallback(files) {
  clearSprayFileDropFallback();

  const token = ++sprayFileDropFallbackToken;
  pendingSprayFileDropFallback = window.setTimeout(async () => {
    if (token !== sprayFileDropFallbackToken) return;

    pendingSprayFileDropFallback = null;
    lastDomSprayFallbackAt = Date.now();
    lastDomSprayFallbackNames = new Set(
      files
        .map((file) => String(file?.name || "").toLowerCase())
        .filter(Boolean)
    );
    await importSprayFiles(files, { refreshFilesKeepFilter });
  }, SPRAY_FILE_DROP_FALLBACK_DELAY_MS);
}

function clearSprayFileDropFallback() {
  if (pendingSprayFileDropFallback !== null) {
    window.clearTimeout(pendingSprayFileDropFallback);
    pendingSprayFileDropFallback = null;
  }
  sprayFileDropFallbackToken++;
}

function consumeRecentDomSprayFallbackForPaths(paths) {
  if (Date.now() - lastDomSprayFallbackAt > DOM_SPRAY_DROP_SUPPRESS_MS) {
    return false;
  }
  if (lastDomSprayFallbackNames.size === 0) return false;

  const allPathsMatched = paths.every((path) =>
    lastDomSprayFallbackNames.has(getPathBasename(path).toLowerCase())
  );
  if (!allPathsMatched) return false;

  lastDomSprayFallbackAt = 0;
  lastDomSprayFallbackNames = new Set();
  return true;
}

function getPathBasename(path) {
  return String(path || "").split(/[\\/]/).pop() || "";
}

async function initializeApp() {
  let migratedLegacyConfig = false;
  try {
    migratedLegacyConfig = await migrateLegacyLocalStorageIfNeeded();
  } catch (error) {
    console.error("旧配置迁移失败，已保留旧浏览器存储数据:", error);
  }

  try {
    setWorkshopImageBaseURL(await GetWorkshopImageBaseURL());
  } catch {
    // 图片服务不可用时清空会话地址，代理模式下不直连。
    setWorkshopImageBaseURL("");
  }
  await initConfig();
  applyConfigToAppState();
  await initServerStorage();
  await initWatchLaterStorage();

  initTheme();
  initAppShell();
  initDownloadsPage();
  setupThemeToggle();
  setupPageChangeListeners();
  setupSettingsAndAboutListeners();
  setupEventListeners();
  setupWailsEvents();
  setupInputContextMenu();
  disableGlobalContextMenu();
  await checkInitialDirectory();
  checkAndInstallUpdate();
  initModRotationState();
  if (migratedLegacyConfig) {
    await initWorkshopState();
  }
  initBoxSelection();
  initUpdateCheck();
  await initProblemModScanAutoRestore();

  if (!window._ipEventsRegistered) {
    EventsOn("ip_selection_start", () => {
      console.log("IP优选开始");
    });

    EventsOn("ip_selection_end", () => {
      console.log("IP优选结束");
      const mainScreen = document.getElementById("main-screen");
      const loadingScreen = document.getElementById("loading-screen");
      if (mainScreen && loadingScreen) {
        loadingScreen.classList.add("hidden");
        mainScreen.classList.remove("hidden");
      }

      const browserModal = document.getElementById("browser-modal");
      if (browserModal && !browserModal.classList.contains("hidden")) {
        browserState.page = 1;
        browserState.data = [];
        loadWorkshopList();
      }
    });
    window._ipEventsRegistered = true;
  }
}

function setupSettingsAndAboutListeners() {
  document.addEventListener("workshop:open-line-settings", async () => {
    await showGlobalSettings();
    if (getCurrentPage() !== "settings") return;
    const form = document.getElementById("settings-api-line-form") || document.getElementById("settings-proxy-form");
    if (!form?.isConnected) return;
    document.querySelector('#settings-page-content .settings-nav-item[data-panel="network"]')?.click();
    form.scrollIntoView({ behavior: "smooth", block: "center" });
    form.setAttribute("tabindex", "-1");
    form.setAttribute("aria-label", "工坊网络设置");
    form.focus({ preventScroll: true });
  });
  document.addEventListener("app:page-change", (event) => {
    const page = event.detail.page;

    if (page !== "settings") invalidateSettingsPageRender();
    if (page === "settings") {
      renderSettingsPageWithDeps();
    } else if (page === "diagnostics") {
      renderDiagnosticsPage({
        GetProblemModScanSession,
        openProblemModScanIntro,
        openModelStatsScanModal,
        showConflictModal,
        openVPKUnpackTool,
        openMDMPReportTool,
        openVPKPackTool,
        openSprayTool,
        openSnapshotTool,
        openSteamPlayerLookup: showSteamPlayerLookup,
        refreshFilesKeepFilter,
      });
    } else if (page === "about") {
      renderAboutPage({
        BrowserOpenURL,
        GetAppVersion,
        CheckUpdate,
        showUpdateModal,
      });
    }
  });
}

// 设置事件监听器
function setupEventListeners() {
  // 窗口控制
  const minBtn = document.getElementById("w-min-btn");
  const maxBtn = document.getElementById("w-max-btn");
  const closeBtn = document.getElementById("w-close-btn");

  if (minBtn) minBtn.addEventListener("click", WindowMinimise);
  if (maxBtn) maxBtn.addEventListener("click", WindowToggleMaximise);
  if (closeBtn) closeBtn.addEventListener("click", Quit);

  // 标题栏双击最大化/还原
  const titleBar = document.querySelector(".title-drag-region");
  if (titleBar) {
    titleBar.addEventListener("dblclick", WindowToggleMaximise);
  }

  // 窗口尺寸变化上报后端：最大化时后端会保留普通尺寸，避免还原尺寸被覆盖
  window.addEventListener("resize", () => {
    if (windowResizeReportTimer !== null) {
      clearTimeout(windowResizeReportTimer);
    }
    windowResizeReportTimer = setTimeout(() => {
      windowResizeReportTimer = null;
      EventsEmit(WINDOW_RESIZED_EVENT);
    }, WINDOW_RESIZE_REPORT_DELAY_MS);
  });

  // 目录选择
  document
    .getElementById("select-directory-btn")
    ?.addEventListener("click", selectDirectory);

  // 刷新按钮
  document
    .getElementById("refresh-btn")
    ?.addEventListener("click", refreshFilesKeepFilter);

  // 搜索框
  document
    .getElementById("search-input")
    ?.addEventListener("input", handleSearch);

  // 显示隐藏文件复选框
  const showHiddenCheckbox = document.getElementById("show-hidden-checkbox");
  if (showHiddenCheckbox) {
    showHiddenCheckbox.checked = appState.showHidden;
    showHiddenCheckbox.addEventListener("change", (e) => {
      appState.showHidden = e.target.checked;
      deselectAll();
      performSearch();
    });
  }

  // 排序功能
  setupSortEvents();
  setupLoadOrderEditor();
  setupFilterDropdownEvents();

  // 批量操作按钮
  setupBatchActionEvents();

  // 文件列表事件委托
  setupFileListEventDelegation();

  // 标签模态框事件
  setupTagModalListeners();
  setupBatchTagsModalListeners();

  // 清除已完成任务
  setupClearCompletedTasks();

  // 解析历史下拉（点击记录直接展示解析时的结果快照）
  setupWorkshopHistory({
    onSelect: (item) => {
      selectDownloadsTab("parse");
      applyWorkshopGroups([item.group]);
    },
  });

  // ESC 键取消所有 mod 选择
  document.addEventListener("keydown", function (e) {
    if (e.key !== "Escape") return;

    // 如果有模态框打开，不处理（让模态框的 ESC 处理优先）
    const visibleModal = document.querySelector(".modal:not(.hidden)");
    if (visibleModal) return;

    // 如果图片预览弹窗打开，不处理
    const imagePreview = document.getElementById("image-preview-modal");
    if (imagePreview && imagePreview.style.display === "flex") return;

    // 如果焦点在输入元素上，不处理
    const activeElement = document.activeElement;
    if (
      activeElement &&
      (activeElement.tagName === "INPUT" ||
        activeElement.tagName === "TEXTAREA" ||
        activeElement.tagName === "SELECT" ||
        activeElement.isContentEditable)
    ) {
      return;
    }

    // 如果右键菜单打开，不处理
    const contextMenu = document.querySelector(".context-menu");
    if (contextMenu) return;

    // 如果当前不在主页面，不处理
    const mainScreen = document.getElementById("main-screen");
    if (!mainScreen || mainScreen.classList.contains("hidden")) return;

    // 取消所有选择
    if (appState.selectedFiles.size > 0) {
      deselectAll();
    }
  });
}

function setupFilterDropdownEvents() {
  document.addEventListener("click", (event) => {
    if (
      !event.target.closest(".multi-select-dropdown, .single-select-dropdown")
    ) {
      document
        .querySelectorAll(".select-menu, .multi-select-menu")
        .forEach((menu) => {
          menu.classList.add("hidden");
        });
    }
  });
}

function setupBatchActionEvents() {
  document
    .getElementById("select-all-btn")
    ?.addEventListener("click", selectAll);
  document
    .getElementById("deselect-all-btn")
    ?.addEventListener("click", deselectAll);
  document
    .getElementById("enable-selected-btn")
    ?.addEventListener("click", enableSelected);
  document
    .getElementById("disable-selected-btn")
    ?.addEventListener("click", disableSelected);

  const closeBatchDisableDropdown = () => {
    const dropdown = document.getElementById("batch-disable-dropdown-content");
    const button = document.getElementById("batch-disable-menu-btn");
    if (dropdown) dropdown.classList.add("hidden");
    button?.setAttribute("aria-expanded", "false");
  };

  const batchDisableMenuBtn = document.getElementById("batch-disable-menu-btn");
  if (batchDisableMenuBtn) {
    batchDisableMenuBtn.addEventListener("click", (e) => {
      e.stopPropagation();

      document.querySelectorAll(".dropdown-content").forEach((d) => {
        if (d.id !== "batch-disable-dropdown-content") {
          d.classList.add("hidden");
          const fileItem = d.closest(".file-item");
          if (fileItem) fileItem.classList.remove("active-dropdown");
        }
      });

      const dropdown = document.getElementById(
        "batch-disable-dropdown-content"
      );
      if (dropdown) {
        const willOpen = dropdown.classList.contains("hidden");
        dropdown.classList.toggle("hidden");
        batchDisableMenuBtn.setAttribute("aria-expanded", String(willOpen));
      }
    });
  }

  document.addEventListener("click", (e) => {
    if (!e.target.closest(".batch-disable-split-container")) {
      closeBatchDisableDropdown();
    }
  });

  // 批量操作下拉菜单
  const batchMoreBtn = document.getElementById("batch-more-btn");
  if (batchMoreBtn) {
    batchMoreBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      closeBatchDisableDropdown();

      document.querySelectorAll(".dropdown-content").forEach((d) => {
        if (d.id !== "batch-dropdown-content") {
          d.classList.add("hidden");
          const fileItem = d.closest(".file-item");
          if (fileItem) fileItem.classList.remove("active-dropdown");
        }
      });

      const batchUploadBtn = document.getElementById("batch-upload-server-btn");
      if (batchUploadBtn) {
        const hasServers = getServers().some(
          (s) => s.panelUrl && s.panelPasswordSet
        );
        batchUploadBtn.style.display = hasServers ? "" : "none";
      }

      const dropdown = document.getElementById("batch-dropdown-content");
      dropdown?.classList.toggle("hidden");
    });
  }

  const closeBatchDropdown = () => {
    const dropdown = document.getElementById("batch-dropdown-content");
    if (dropdown) dropdown.classList.add("hidden");
  };

  const bindBatchDisableAction = (buttonId, primaryTag = "") => {
    const button = document.getElementById(buttonId);
    if (!button) return;

    button.addEventListener("click", () => {
      closeBatchDisableDropdown();
      disableAllMods(primaryTag);
    });
  };

  bindBatchDisableAction("disable-all-mods-btn");
  bindBatchDisableAction("disable-all-character-mods-btn", "人物");
  bindBatchDisableAction("disable-all-weapon-mods-btn", "武器");

  document
    .getElementById("delete-selected-btn")
    ?.addEventListener("click", () => {
      closeBatchDropdown();
      deleteSelected();
    });

  const exportZipSelectedBtn = document.getElementById(
    "export-zip-selected-btn"
  );
  if (exportZipSelectedBtn) {
    exportZipSelectedBtn.addEventListener("click", () => {
      closeBatchDropdown();
      exportZipSelected();
    });
  }

  const batchSetTagsBtn = document.getElementById("batch-set-tags-btn");
  if (batchSetTagsBtn) {
    batchSetTagsBtn.addEventListener("click", () => {
      closeBatchDropdown();
      openBatchSetTagsModal();
    });
  }

  const shareSelectedBtn = document.getElementById("share-selected-btn");
  if (shareSelectedBtn) {
    shareSelectedBtn.addEventListener("click", () => {
      closeBatchDropdown();
      shareSelectedWorkshopItems();
    });
  }

  const moveSelectedBtn = document.getElementById("move-selected-btn");
  if (moveSelectedBtn) {
    moveSelectedBtn.addEventListener("click", () => {
      closeBatchDropdown();
      moveSelected();
    });
  }

  const transferWorkshopSelectedBtn = document.getElementById(
    "transfer-workshop-selected-btn"
  );
  if (transferWorkshopSelectedBtn) {
    transferWorkshopSelectedBtn.addEventListener("click", () => {
      closeBatchDropdown();
      transferSelectedWorkshopFiles();
    });
  }

  const batchUploadServerBtn = document.getElementById(
    "batch-upload-server-btn"
  );
  if (batchUploadServerBtn) {
    batchUploadServerBtn.addEventListener("click", () => {
      const filePaths = Array.from(appState.selectedFiles);
      if (filePaths.length === 0) {
        showNotification("请先选择文件", "info");
        return;
      }
      showServerSubmenu(batchUploadServerBtn, filePaths);
    });
  }

  const hideSelectedBtn = document.getElementById("hide-selected-btn");
  if (hideSelectedBtn) {
    hideSelectedBtn.addEventListener("click", () => {
      closeBatchDropdown();
      batchToggleVisibility(false);
    });
  }

  const unhideSelectedBtn = document.getElementById("unhide-selected-btn");
  if (unhideSelectedBtn) {
    unhideSelectedBtn.addEventListener("click", () => {
      closeBatchDropdown();
      batchToggleVisibility(true);
    });
  }

  // 检查更新按钮
  const checkUpdateBtn = document.getElementById("check-update-btn");
  if (checkUpdateBtn) {
    checkUpdateBtn.addEventListener("click", manualCheckUpdate);
  }

  // 重置筛选按钮
  document
    .getElementById("reset-filter-btn")
    ?.addEventListener("click", resetFilters);

  // 冲突检测弹窗按钮
  document
    .getElementById("close-conflict-modal")
    ?.addEventListener("click", hideConflictModal);
  document
    .getElementById("close-conflict-btn")
    ?.addEventListener("click", hideConflictModal);
  document
    .getElementById("start-conflict-check-btn")
    ?.addEventListener("click", startConflictCheck);

  // Mod随机轮换按钮
  document
    .getElementById("mod-rotation-btn")
    ?.addEventListener("click", toggleModRotation);

  setupServerModalListeners();
  setupLaunchServerMenu();

  // 启动L4D2按钮
  document
    .getElementById("launch-l4d2-btn")
    ?.addEventListener("click", launchL4D2);

  // 关于信息按钮
  document.getElementById("info-btn")?.addEventListener("click", showInfoModal);

  // 处理关于页面的外部链接
  document.querySelectorAll(".info-link").forEach((link) => {
    link.addEventListener("click", (e) => {
      e.preventDefault();
      const url = link.getAttribute("href");
      if (url) {
        BrowserOpenURL(url);
      }
    });
  });

  setupFileDropGuards();

  // 阻止浏览器默认的拖拽行为
  window.addEventListener("dragover", (e) => e.preventDefault());
  window.addEventListener("drop", (e) => e.preventDefault());
  window.addEventListener("dragstart", (e) => {
    if (e.target.tagName === "INPUT" || e.target.tagName === "TEXTAREA") return;
    e.preventDefault();
  });

  // 退出确认模态框事件
  document
    .getElementById("close-exit-modal-btn")
    ?.addEventListener("click", closeExitModal);
  document
    .getElementById("exit-cancel-btn")
    ?.addEventListener("click", closeExitModal);
  document
    .getElementById("exit-confirm-btn")
    ?.addEventListener("click", confirmExit);

  document
    .getElementById("exit-confirm-modal")
    ?.addEventListener("click", function (e) {
      if (e.target === this) {
        closeExitModal();
      }
    });

  // 模态框关闭按钮
  document
    .getElementById("close-modal-header-btn")
    ?.addEventListener("click", closeModal);
  document
    .getElementById("close-info-modal-btn")
    ?.addEventListener("click", closeInfoModal);
  // 创意工坊按钮
  document
    .getElementById("workshop-btn")
    ?.addEventListener("click", openWorkshopModal);

  // 工坊浏览器按钮
  document
    .getElementById("browser-btn")
    ?.addEventListener("click", openBrowser);

  // 上传按钮
  document
    .getElementById("upload-btn")
    ?.addEventListener("click", handleUpload);

  document
    .getElementById("check-workshop-btn")
    ?.addEventListener("click", checkWorkshopUrl);

  // 粘贴按钮事件
  document
    .getElementById("paste-workshop-url-btn")
    ?.addEventListener("click", async function () {
      try {
        const text = await navigator.clipboard.readText();
        document.getElementById("workshop-url").value = text;
        showNotification("已粘贴", "success");
      } catch (err) {
        console.error("粘贴失败:", err);
        showError("粘贴失败，请使用 Ctrl+V");
      }
    });

  document
    .getElementById("paste-download-url-btn")
    ?.addEventListener("click", async function () {
      try {
        const text = await navigator.clipboard.readText();
        const input = document.getElementById("download-url");
        input.value = text;
        input.dispatchEvent(new Event("input"));
        showNotification("已粘贴", "success");
      } catch (err) {
        console.error("粘贴失败:", err);
        showError("粘贴失败，请使用 Ctrl+V");
      }
    });

  document.getElementById("download-url")?.addEventListener("input", (e) => {
    updateDownloadButtonLabel();
    const val = e.target.value;
    const optimizedIpContainer = document.getElementById(
      "optimized-ip-container"
    );
    if (val.includes("cdn.steamusercontent.com")) {
      optimizedIpContainer?.classList.remove("hidden");
    } else {
      optimizedIpContainer?.classList.add("hidden");
      const checkbox = document.getElementById("use-optimized-ip-global");
      if (checkbox) checkbox.checked = false;
    }
  });

  document
    .getElementById("download-workshop-btn")
    ?.addEventListener("click", downloadWorkshopFile);

  // 复制下载链接按钮
  document
    .getElementById("copy-url-btn")
    ?.addEventListener("click", copyCurrentDownloadUrls);

  // 点击模态框外部关闭
  document
    .getElementById("file-detail-modal")
    ?.addEventListener("click", function (e) {
      if (e.target === this) {
        closeModal();
      }
    });

  document
    .getElementById("workshop-modal")
    ?.addEventListener("click", function (e) {
      if (e.target === this) {
        closeWorkshopModal();
      }
    });

  document
    .getElementById("info-modal")
    ?.addEventListener("click", function (e) {
      if (e.target === this) {
        closeInfoModal();
      }
    });

  console.log("事件监听器已设置");
}

function setupWailsEvents() {
  console.log("正在初始化 Wails 事件监听...");

  EventsOn("error", handleError);

  EventsOn("task_updated", (task) => {
    updateTaskInList(task);
  });

  EventsOn("task_progress", (task) => {
    updateTaskProgress(task);
  });

  EventsOn("tasks_cleared", () => {
    refreshTaskList();
  });

  EventsOn("panel_upload_task_updated", (task) => {
    updatePanelUploadTaskInList(task);
  });

  EventsOn("panel_upload_task_progress", (task) => {
    updatePanelUploadProgress(task);
  });

  EventsOn("panel_upload_tasks_cleared", () => {
    handlePanelUploadTasksCleared();
  });

  EventsOn("show_exit_confirmation", (details) => {
    showExitModal(details || {});
  });

  EventsOn("exit_save_failed", (message) => {
    showExitSaveError(message);
  });

  OnFileDrop(async (x, y, paths) => {
    const droppedPaths = Array.from(paths || [], (path) => String(path || "").trim()).filter(Boolean);
    if (droppedPaths.length === 0) return;

    clearSprayFileDropFallback();

    const inspection = await inspectDroppedFolders(droppedPaths);
    if (!inspection) return;
    const isSprayFile = (path) => !inspection.folders.has(path) && isSprayImportPath(path);
    const sprayPaths = droppedPaths.filter(isSprayFile);
    const otherPaths = droppedPaths.filter((path) => !isSprayFile(path));
    if (
      sprayPaths.length > 0 &&
      !consumeRecentDomSprayFallbackForPaths(sprayPaths)
    ) {
      await importSprayPaths(sprayPaths, { refreshFilesKeepFilter });
    }
    if (otherPaths.length > 0) {
      await handleDropImportPaths(otherPaths, { source: "drop", inspection });
    }
  }, false);

  EventsOn("refresh_files", () => {
    refreshFilesKeepFilter();
  });

  EventsOn("show_toast", (data) => {
    if (data.type === "error") {
      showError(data.message);
    } else {
      showNotification(data.message, data.type || "success");
    }
  });

  EventsOn("rotation_log", (msg) => {
    console.log(`[ModRotation] ${msg}`);
  });

  EventsOn("protocol:parse", (data) => {
    console.log("收到协议解析请求:", data);
    if (data && data.workshopId) {
      handleProtocolParse(data.workshopId);
    }
  });

  EventsOn("protocol:workshop", (data) => {
    console.log("收到协议打开工坊请求:", data);
    if (data && data.workshopId) {
      handleProtocolWorkshop(data.workshopId);
    }
  });

  EventsOn("protocol:favorite-server", (data) => {
    handleProtocolFavoriteServer(data);
  });

  EventsOn("protocol:error", (data) => {
    console.error("协议处理错误:", data);
    if (data && data.message) {
      showError(`协议处理失败: ${escapeHtml(data.message)}`);
    }
  });

  // 监听Mod更新检测事件
  EventsOn("mod_update_check_complete", (result, fromSetting) => {
    refreshFilesKeepFilter();
    if (fromSetting && result?.line === getWorkshopRoute().line) {
      showWorkshopUpdateResult(result, { line: result.line, onRetry: runScheduledWorkshopUpdateCheck, notify: showNotification });
    }
  });
}

// 暴露给全局使用，以便在 onclick 中调用
window.showFileDetail = showFileDetail;
window.toggleFile = toggleFile;
window.manualRotate = manualRotate;
window.openFileLocation = openFileLocation;
window.toggleFileVisibility = toggleFileVisibility;
window.moveFileToAddons = moveFileToAddons;
window.deleteFile = deleteFile;
window.renameFile = renameFile;
window.openSetTagsModal = openSetTagsModal;
window.openLoadOrderEditor = openLoadOrderEditor;
window.openWorkshopModal = openWorkshopModal;
window.closeWorkshopModal = closeWorkshopModal;
window.checkWorkshopUrl = checkWorkshopUrl;
window.downloadWorkshopFile = downloadWorkshopFile;
