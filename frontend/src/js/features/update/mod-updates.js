import { createModUpdatesModal } from "./mod-updates-modal.js";
import { buildModUpdateView, canEnqueue, updatePathKey, updateTarget } from "./mod-updates-state.js";
import { createWorkshopChecks } from "./workshop-check.js";
import { appState } from "../state.js";
import { getConfig, saveConfig } from "../../core/config.js";
import { showNotification } from "../../core/toast.js";
import { showConfirmModal } from "../modals/confirm.js";
import { getCurrentPage, switchAppPage } from "../../core/ui-shell.js";
import { refreshFilesKeepFilter, subscribeToFileScans } from "../file-list/filters.js";
import { refreshUpdateBadges } from "../file-list/render.js";
import {
  controlUpdateTransfer, getUpdateTasks, isTransferBusy, refreshTaskList, subscribeToTaskChanges,
} from "../downloads/task-list.js";
import { selectDownloadsTab } from "../downloads/downloads-page.js";
import { handleProtocolWorkshop } from "../workshop/protocol.js";
import { showWorkshopRequestError } from "../workshop/request-error.js";
import { showGlobalSettings } from "../settings/settings.js";

// A single controller lives as long as the app shell. Closing the dialog only
// changes its visibility. Downloads and their subscriptions live independently.
export function createModUpdates() {
  const state = appState.modUpdates;
  let modal;
  let revision = 0;
  let pendingSnapshot;
  let progressFrame;
  let snapshotDirty = false;
  let root;
  const checks = createWorkshopChecks({
    getConfig, saveConfig, directory: () => appState.currentDirectory,
    check: (manual) => manual ? window.go.app.App.CheckModUpdatesNow() : window.go.app.App.CheckModUpdates(),
    refresh: rescan,
    showUpdates(message) {
      state.error = message;
      render();
      modal.open("available");
    },
    notify: showNotification, showError: showWorkshopRequestError,
  });

  function getView() {
    return {
      ...buildModUpdateView(state.snapshot, getUpdateTasks(), state.pending, isTransferBusy),
      enabled: appState.workshopUpdateCheckEnabled,
      loading: state.loading,
      clearing: state.clearing,
      error: state.error,
    };
  }

  function render() {
    const view = getView();
    modal.render(view);
    refreshUpdateBadges(view.available);
    return view;
  }

  function refreshSnapshot() {
    const request = ++revision;
    const directory = updatePathKey(appState.currentDirectory);
    if (directory !== root) {
      if (root !== undefined) checks.invalidate();
      root = directory;
      state.snapshot = null;
      state.error = "";
      state.pending.clear();
    }
    if (!appState.workshopUpdateCheckEnabled || !directory) {
      state.loading = false;
      state.snapshot = null;
      state.error = "";
      return Promise.resolve(render());
    }
    if (!state.snapshot) {
      state.loading = true;
      render();
    }
    pendingSnapshot = load();
    return pendingSnapshot;
    async function load() {
      try {
        const snapshot = await window.go.app.App.GetModUpdateSnapshot();
        if (request !== revision || directory !== updatePathKey(appState.currentDirectory)) return null;
        if (updatePathKey(snapshot?.root) !== directory) {
          throw new Error("MOD 目录已切换，请刷新列表");
        }
        state.snapshot = snapshot;
        state.error = "";
      } catch (err) {
        if (request !== revision) return null;
        state.error = "读取更新列表失败：" + String(err);
      } finally {
        if (request === revision) state.loading = false;
      }
      const view = render();
      if (state.error) return null;
      return view;
    }
  }

  async function rescan() {
    if (!appState.currentDirectory) return null;
    // The scan listener below reads the snapshot after the new directory and
    // file list have been published. Do not race that read with another one.
    const scan = await refreshFilesKeepFilter();
    if (!scan && appState.workshopInstallationStatus !== "ready") return null;
    await pendingSnapshot;
    if (state.error) throw new Error(state.error);
    return getView();
  }

  function settingsChanged(startup = false) {
    const config = getConfig();
    appState.workshopUpdateCheckEnabled = Boolean(config.workshopMetaEnabled && config.workshopUpdateCheckEnabled);
    checks.schedule(startup);
    if (!appState.workshopUpdateCheckEnabled) modal.close();
    else void refreshTaskList();
    void refreshSnapshot();
  }

  function init() {
    modal = createModUpdatesModal({ onAction });
    subscribeToFileScans((status) => {
      if (status === "ready" || status === "error") void refreshSnapshot();
    });
    subscribeToTaskChanges((task, previous) => {
      if (!appState.workshopUpdateCheckEnabled) return;
      if (task && !task.update_target) {
        const active = (status) => !["completed", "failed", "cancelled"].includes(status);
        if (previous && active(task.status) === active(previous.status)) return;
        snapshotDirty = true;
      }
      if (task?.status === "failed" && previous?.status !== "failed") snapshotDirty = true;
      if (task && task.status === previous?.status && task !== previous && !modal.isOpen()) return;
      if (progressFrame != null) return;
      progressFrame = requestAnimationFrame(() => {
        progressFrame = null;
        if (snapshotDirty) {
          snapshotDirty = false;
          void refreshSnapshot();
        }
        render();
      });
    });
    settingsChanged(true);
  }

  function open(path) {
    if (!appState.workshopUpdateCheckEnabled) return;
    modal.open("available", path);
    void refreshTaskList();
    void refreshSnapshot();
  }

  async function showDetail(row) {
    const origin = getCurrentPage();
    modal.suspend();
    await handleProtocolWorkshop(row.workshop_id, {
      async onReturn() {
        if (getCurrentPage() !== "workshop") return;
        if (origin === "settings") {
          await showGlobalSettings();
          if (getCurrentPage() !== origin) return;
          document.querySelector('#settings-page-content [data-panel="workshop"]')?.click();
        } else {
          switchAppPage(origin);
        }
        if (appState.workshopUpdateCheckEnabled) {
          modal.restore();
          void refreshSnapshot();
        }
      },
    });
  }

  async function submit(rows) {
    const targets = rows.map(updateTarget);
    const results = await window.go.app.App.EnqueueModUpdates(targets);
    await refreshTaskList();
    const failures = (results || []).filter((r) => r.error || !r.task_id);
    if (failures.length || results?.length !== targets.length) {
      const first = failures[0]?.error || "部分任务未能加入下载队列";
      const summary = targets.length > 1 ? `${failures.length || targets.length - (results?.length || 0)} 项未入队。` : "";
      throw new Error(summary + first);
    }
  }

  function confirmClearHistory() {
    const directory = state.snapshot?.root;
    if (!modal.isOpen() || !directory || !state.snapshot.history?.length || state.loading || state.clearing) return;
    state.clearing = true;
    render();
    showConfirmModal(
      "清空更新记录",
      "确定清空当前 MOD 目录的所有更新记录吗？清空后无法恢复。下载任务、已忽略的版本和本地文件都会保留。",
      async () => {
        try {
          await window.go.app.App.ClearModUpdateHistory(directory);
        } catch (err) {
          showNotification("清空更新记录失败：" + String(err?.message || err), "error");
          return;
        }
        if (updatePathKey(directory) !== root) return;
        // Read only the update snapshot. No file scan, task list refresh or
        // new Workshop check is needed. A newer attempt may already be done.
        if (state.snapshot) state.snapshot.history = [];
        await refreshSnapshot();
        showNotification("已清空当前目录的更新记录", "success");
      },
      false, "", () => {
        state.clearing = false;
        render();
        if (modal.isOpen()) {
          const clear = document.getElementById("mod-updates-clear");
          (clear.disabled ? document.getElementById("mod-updates-history") : clear).focus({ preventScroll: true });
        }
      },
    );
    document.getElementById("confirm-cancel-btn").focus();
  }

  async function onAction(action, row) {
    if (action === "open") return open();
    if (action === "clear") return confirmClearHistory();
    if (action === "check") return checks.manual(() => modal.isOpen());
    if (action === "downloads") {
      modal.close();
      switchAppPage("downloads");
      selectDownloadsTab("tasks");
      return;
    }
    if (action === "detail") return showDetail(row);
    const view = getView();
    const targets = action === "all" ? view.available.filter(canEnqueue) :
      (action === "restore" ? view.ignored : view.available).filter((current) =>
        current.path === row.path && current.version === row.version &&
        current.workshop_id === row.workshop_id && current.downloaded_at === row.downloaded_at &&
        (current.tracking_started_at || "") === (row.tracking_started_at || "") && !current.busy);
    if (!targets.length || !view.enabled) return;
    if (action === "pause" || action === "resume") {
      if (targets[0].task_id === row.task_id) await controlUpdateTransfer(row.task_id, action);
      return;
    }
    if (!["all", "update", "retry", "ignore", "restore"].includes(action)) return;
    if (action !== "restore" && !targets.every(canEnqueue)) return;
    if (action === "retry" && !targets[0].canRetry) return;
    const keys = targets.map((item) => updatePathKey(item.path));
    const directory = root;
    for (const key of keys) state.pending.add(key);
    state.error = "";
    render();
    try {
      if (action === "ignore" || action === "restore") {
        await window.go.app.App.SetModUpdateIgnored(updateTarget(targets[0]), action === "ignore");
        await rescan();
      } else {
        await submit(targets);
      }
    } catch (err) {
      if (root === directory) await refreshSnapshot();
      if (root === directory) state.error = String(err?.message || err);
    } finally {
      if (root === directory) for (const key of keys) state.pending.delete(key);
      render();
    }
  }

  return { init, open, settingsChanged, checkNow: checks.manual, onCheckComplete: checks.onComplete };
}
