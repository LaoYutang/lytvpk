import { showError, showNotification } from "../../core/toast.js";
import { showConfirmModal } from "../modals/confirm.js";
import { appState } from "../state.js";
import { appendInstalledBadge, normalizeWorkshopID, updateInstalledBadge } from "../workshop/installed.js";
import { refreshFilesKeepFilter } from "../file-list/filters.js";
import { renameFile } from "../file-list/operations.js";
import { openSetTagsModal } from "../file-list/tags.js";
import {
  GetDownloadTasks,
  CancelDownloadTask,
  RetryDownloadTask,
  ClearCompletedTasks,
} from "../../../../wailsjs/go/app/App";
import { createTaskListStore } from "./task-list-state.js";
import { createTaskCover } from "./task-cover.js";
import {
  animateTaskGroupChange, batchPauseMessage, batchResultMessage, bindTaskGroups,
  taskBatchAction, taskGroup, taskGroupEmptyMessage, updateTaskGroups,
} from "./task-groups.js";

// These APIs are supplied by the latest backend; keep generated bindings intact.
const pauseDownloadTask = (taskID) => window.go.app.App.PauseDownloadTask(taskID);
const confirmPauseDownloadTask = (taskID) => window.go.app.App.ConfirmPauseDownloadTask(taskID);
const resumeDownloadTask = (taskID) => window.go.app.App.ResumeDownloadTask(taskID);
const pauseConfirmationRequired = "DOWNLOAD_PAUSE_CONFIRMATION_REQUIRED";
const pendingTaskActions = new Set();
let selectedGroup = "active";
let batchPending = false;
const stoppedProgressStatuses = new Set(["pending", "pausing", "paused", "cancelling", "failing", "cancelled", "finalizing", "completed", "failed"]);
const taskStore = createTaskListStore();
const rowRecords = new WeakMap();
const movementAnimations = new WeakMap();
const taskListeners = new Set();
const taskChangeListeners = new Set();
let publishedTaskIds = "";
let renderFrame = null;

export function setupTaskEvents(EventsOn) {
  EventsOn("task_updated", updateTaskInList);
  EventsOn("task_progress", updateTaskProgress);
  EventsOn("task_cover_updated", updateTaskCover);
  EventsOn("tasks_cleared", refreshTaskList);
}

export function setupTaskGroups() {
  selectedGroup = "active";
  bindTaskGroups((group) => {
    if (selectedGroup === group) return;
    const previous = selectedGroup;
    selectedGroup = group;
    const container = document.getElementById("download-tasks-list");
    for (const row of container.children) movementAnimations.get(row)?.cancel();
    renderFilteredTasks(container, taskStore.values());
    container.scrollTop = 0;
    animateTaskGroupChange(previous, group);
  }, runBatchAction, createTaskIcon);
}

function getTaskIds() {
  return taskStore.values().map((task) => task.id);
}

export function subscribeToDownloadTasks(listener) {
  taskListeners.add(listener);
  listener(getTaskIds());
  return () => taskListeners.delete(listener);
}

// The navigation count only tracks IDs. Update rows also need progress,
// retry and pause changes even while the downloads page is hidden.
export function subscribeToTaskChanges(listener) {
  taskChangeListeners.add(listener);
  return () => taskChangeListeners.delete(listener);
}

export function getUpdateTasks() {
  // The task list is oldest-first. Prefer the latest attempt for each copy.
  return taskStore.values().filter((task) => task.update_target).reverse();
}

function notifyTaskChange(task, previous) {
  if (task && !task.update_target && task.status === previous?.status) return;
  for (const listener of taskChangeListeners) listener(task, previous);
}

function publishTaskIds() {
  const ids = getTaskIds();
  const key = ids.join(",");
  if (key === publishedTaskIds) return;
  publishedTaskIds = key;
  taskListeners.forEach((listener) => listener(ids));
}

export function refreshTaskList() {
  if (!document.getElementById("download-tasks-list")) return Promise.resolve();
  const token = taskStore.beginRefresh();
  return Promise.resolve().then(() => GetDownloadTasks()).then((tasks) => {
    // The snapshot can arrive just ahead of its corresponding completion event.
    // Only rescan for transitions of known tasks, not the initial history.
    const previous = (tasks || []).map((task) => taskStore.get(task?.id)).filter(Boolean);
    if (taskStore.applySnapshot(tasks, token)) {
      publishTaskIds();
      flushTaskRender();
      notifyTaskChange();
      if (previous.some((prior) => filesChanged(prior, taskStore.get(prior.id)))) refreshFilesKeepFilter();
    }
  }).catch((err) => {
    console.error("Failed to refresh tasks:", err);
  });
}

function queueTaskRender() {
  if (renderFrame != null) return;
  renderFrame = requestAnimationFrame(() => {
    renderFrame = null;
    renderTaskList();
  });
}

function flushTaskRender() {
  if (renderFrame != null) cancelAnimationFrame(renderFrame);
  renderFrame = null;
  renderTaskList();
}

function renderTaskList() {
  const container = document.getElementById("download-tasks-list");
  if (!container) return;
  const oldPositions = captureVisibleTaskPositions(container);
  const tasks = taskStore.values();
  const activeIds = new Set(tasks.map((task) => `task-${task.id}`));
  for (const child of Array.from(container.children)) {
    if (!activeIds.has(child.id) && !child.classList.contains("empty-tasks")) {
      rowRecords.get(child)?.cover.dispose();
      child.remove();
    }
  }
  let previous = null;
  for (const task of tasks) {
    let row = document.getElementById(`task-${task.id}`);
    if (!row || row.parentElement !== container) row = createTaskElement(task);
    else if (rowRecords.get(row)?.task !== task) patchTaskElement(row, task);
    const next = previous ? previous.nextElementSibling : container.firstElementChild;
    if (next !== row) container.insertBefore(row, next);
    previous = row;
  }
  renderFilteredTasks(container, tasks);
  animateMovedTasks(oldPositions);
}

function renderFilteredTasks(container, tasks) {
  const count = updateTaskGroups(tasks, selectedGroup, batchPending || pendingTaskActions.size > 0);
  for (const row of container.children) {
    if (rowRecords.has(row)) row.hidden = selectedGroup !== "all" && taskGroup(row.dataset.status) !== selectedGroup;
  }
  let empty = container.querySelector(".empty-tasks");
  if (count > 0) {
    empty?.remove();
    return;
  }
  if (!empty) {
    empty = createNode("div", "empty-tasks");
    const icon = createNode("div", "empty-tasks-icon");
    icon.appendChild(createTaskIcon("download"));
    empty.append(icon, createNode("p"));
    container.appendChild(empty);
  }
  empty.lastElementChild.textContent = taskGroupEmptyMessage(selectedGroup);
}

function prefersReducedMotion() {
  return window.matchMedia?.("(prefers-reduced-motion: reduce)").matches || false;
}

function captureVisibleTaskPositions(container) {
  const positions = new Map();
  if (prefersReducedMotion() || !container.getBoundingClientRect().height) return positions;
  // Late arrivals should not move individual cards while the whole panel is sliding.
  if (document.getElementById("downloads-panel-tasks")?.getAnimations?.().length) return positions;
  const viewportHeight = window.innerHeight || document.documentElement.clientHeight;
  for (const row of container.children) {
    if (!row.classList.contains("task-item")) continue;
    const rect = row.getBoundingClientRect();
    if (rect.height && rect.bottom > 0 && rect.top < viewportHeight) {
      positions.set(row, row.offsetTop);
      if (positions.size >= 24) break;
    }
  }
  return positions;
}

function animateMovedTasks(positions) {
  for (const [row, before] of positions) {
    if (!row.isConnected || row.hidden) continue;
    const distance = before - row.offsetTop;
    if (!distance || typeof row.animate !== "function") continue;
    movementAnimations.get(row)?.cancel();
    const animation = row.animate([
      { transform: `translateY(${distance}px)` },
      { transform: "translateY(0)" },
    ], { duration: 300, easing: "cubic-bezier(0, 0, 0.2, 1)" });
    movementAnimations.set(row, animation);
    animation.finished.catch(() => {}).finally(() => {
      if (movementAnimations.get(row) === animation) movementAnimations.delete(row);
    });
  }
}

function createNode(tag, className = "", style = "") {
  const node = document.createElement(tag);
  node.className = className;
  if (style) node.style.cssText = style;
  return node;
}

export function createTaskIcon(kind) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  const attributes = { viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", "stroke-width": "2", "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true" };
  for (const [key, value] of Object.entries(attributes)) svg.setAttribute(key, value);
  const paths = {
    copy: ["M9 9h13v13H9z", "M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"],
    cancel: ["M18 6 6 18M6 6l12 12"],
    retry: ["M23 4v6h-6M1 20v-6h6", "M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15"],
    pause: ["M8 5v14M16 5v14"],
    resume: ["m8 5 12 7-12 7z"],
    download: ["M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4", "m7 10 5 5 5-5M12 15V3"],
    image: ["M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z", "M10 8.5a1.5 1.5 0 1 1-3 0 1.5 1.5 0 1 1 3 0", "m21 15-5-5L5 21"],
    completed: ["M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0", "m8 12 2.7 2.7L16 9.4"],
    warning: ["M10.3 4.5 2.5 18A2 2 0 0 0 4.2 21h15.6a2 2 0 0 0 1.7-3L13.7 4.5a2 2 0 0 0-3.4 0Z", "M12 9v4m0 3h.01"],
  };
  for (const pathData of paths[kind]) {
    const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute("d", pathData);
    svg.appendChild(path);
  }
  return svg;
}

function createActionButton(kind, title, classes) {
  const button = createNode("button", `task-action-btn ${classes}`);
  button.type = "button";
  button.title = title;
  button.setAttribute("aria-label", title);
  button.appendChild(createTaskIcon(kind));
  return button;
}

export function createTaskElement(task) {
  const row = createNode("div", "task-item");
  row.id = `task-${task.id}`;
  const cover = createTaskCover(task.id, { createTaskIcon, formatBytes, showError });
  const content = createNode("div", "task-content");
  const heading = createNode("div", "", "display: flex; justify-content: space-between; gap: 8px; margin-bottom: 5px;");
  const title = createNode("span", "task-title", "font-weight: bold; font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis;");
  const controls = createNode("div", "", "display: flex; align-items: center; gap: 5px; flex-shrink: 0;");
  const status = createNode("span", "task-status", "font-size: 12px;");
  const copy = createActionButton("copy", "复制下载链接", "copy-link-btn");
  const pause = createActionButton("pause", "暂停下载", "pause-task-btn");
  const resume = createActionButton("resume", "继续下载", "resume-task-btn");
  const cancel = createActionButton("cancel", "取消下载", "cancel-btn cancel-task-btn");
  const retry = createActionButton("retry", "重试下载", "retry-btn retry-task-btn");
  controls.append(status, copy, pause, resume, cancel, retry);
  heading.append(title, controls);
  const filename = createNode("div", "task-filename", "font-size: 12px; color: var(--text-secondary); margin-bottom: 5px; overflow-wrap: anywhere;");
  const bar = createNode("div", "progress-bar", "width: 100%; height: 6px; background-color: var(--border-light); border-radius: 3px; overflow: hidden;");
  const fill = createNode("div", "progress-fill", "height: 100%; transition: width 0.3s;");
  bar.appendChild(fill);
  const progress = createNode("div", "", "display: flex; justify-content: space-between; font-size: 11px; color: var(--text-tertiary); margin-top: 2px;");
  const size = createNode("span", "task-size");
  const percent = createNode("span", "task-percent");
  progress.append(size, percent);
  const error = createNode("div", "task-error", "color: #f44336; font-size: 11px; margin-top: 2px; overflow-wrap: anywhere;");
  const notice = createNode("div", "task-notice", "color: var(--text-secondary); font-size: 11px; margin-top: 2px; overflow-wrap: anywhere;");
  content.append(heading, filename, bar, progress, notice, error);
  const footer = createNode("div", "task-footer");
  footer.appendChild(cover.info);
  row.append(cover.preview, content, footer);
  const record = { task, cover, footer, title, controls, status, copy, pause, resume, cancel, retry, filename, fill, size, percent, notice, error, completedActions: null, installedBadge: null };
  rowRecords.set(row, record);
  copy.addEventListener("click", (event) => {
    event.stopPropagation();
    copyTaskLink(record.task.file_url);
  });
  for (const [button, action] of [[pause, "pause"], [resume, "resume"]]) {
    button.addEventListener("click", async (event) => {
      event.stopPropagation();
      await runTransferAction(record.task, action);
    });
  }
  cancel.addEventListener("click", (event) => {
    event.stopPropagation();
    if (isTaskBusy(record)) return;
    showConfirmModal("取消下载", "确定要取消这个下载任务吗？", async () => {
      if (isTaskBusy(record)) return;
      setTaskPending(record, true);
      try {
        await CancelDownloadTask(record.task.id);
        showNotification("已请求取消下载", "info");
      } catch (err) {
        showError("取消失败: " + err);
      } finally {
        setTaskPending(record, false);
      }
    });
  });
  retry.addEventListener("click", async (event) => {
    event.stopPropagation();
    if (isTaskBusy(record)) return;
    setTaskPending(record, true);
    try {
      await RetryDownloadTask(record.task.id);
      showNotification("任务已重试", "success");
    } catch (err) {
      showError("重试失败: " + err);
    } finally {
      setTaskPending(record, false);
    }
  });
  patchTaskElement(row, task);
  return row;
}

function patchTaskElement(row, task) {
  const record = rowRecords.get(row);
  if (!record) return;
  if (record.task.status !== task.status) record.actionError = "";
  record.task = task;
  const workshopId = normalizeWorkshopID(task.workshop_id);
  if ((record.installedBadge?.dataset.installedWorkshopId || "") !== workshopId) {
    record.installedBadge?.remove();
    record.installedBadge = appendInstalledBadge(record.controls, task);
    if (record.installedBadge) record.controls.insertBefore(record.installedBadge, record.status);
  }
  if (record.installedBadge) updateInstalledBadge(record.installedBadge);
  row.dataset.status = task.status;
  const colors = { pending: "#ff9800", selecting_ip: "#9c27b0", downloading: "#2196f3", pausing: "#ff9800", cancelling: "#ff9800", failing: "#ff9800", paused: "#ff9800", finalizing: "#2196f3", completed: "#4caf50", failed: "#f44336", cancelled: "#888" };
  const labels = { pending: "排队中", selecting_ip: "优选线路中...", downloading: "下载中", pausing: "正在暂停...", cancelling: "正在取消...", failing: "正在结束...", paused: "已暂停", finalizing: "正在完成...", completed: "已完成", failed: "失败", cancelled: "已取消" };
  record.title.textContent = task.title || "";
  record.title.title = task.title || "";
  record.filename.textContent = task.update_target ? `MOD 更新 · ${task.file_path || task.update_target.path}` : task.filename || "";
  if (task.update_target && task.status === "finalizing") labels.finalizing = "正在替换";
  record.vpkLabel = labels[task.status] || task.status || "";
  record.status.style.color = colors[task.status] || "#666";
  record.fill.style.backgroundColor = colors[task.status] || "#ccc";
  record.pause.hidden = !["downloading", "pending", "selecting_ip", "pausing"].includes(task.status);
  record.resume.hidden = task.status !== "paused";
  record.cancel.hidden = !["downloading", "pending", "selecting_ip", "pausing", "paused"].includes(task.status);
  record.retry.hidden = !["failed", "cancelled"].includes(task.status);
  patchTaskActions(record);
  record.pause.title = task.status === "pausing" ? "正在暂停" : "暂停下载";
  record.pause.setAttribute("aria-label", record.pause.title);
  record.notice.textContent = task.notice || "";
  record.notice.hidden = !task.notice;
  const showCompletedActions = task.status === "completed" && Boolean(getCompletedTaskFilePathCandidate(task));
  if (showCompletedActions && !record.completedActions) {
    record.completedActions = createCompletedTaskActions(() => record.task);
    record.footer.appendChild(record.completedActions);
  }
  if (record.completedActions) {
    record.completedActions.hidden = !showCompletedActions;
    record.completedActions.style.display = showCompletedActions ? "" : "none";
  }
  patchTaskCover(record, task);
  patchTaskProgress(record, task);
}

function isTaskBusy(record) {
  return batchPending || pendingTaskActions.has(record.task.id);
}

function patchTaskActions(record) {
  for (const button of [record.pause, record.resume, record.cancel, record.retry]) {
    button.style.display = button.hidden ? "none" : "";
    button.disabled = isTaskBusy(record) || (button === record.pause && record.task.status === "pausing");
  }
  record.error.textContent = [record.task.error, record.actionError].filter(Boolean).join(" · ");
  record.error.hidden = !record.error.textContent;
}

function setTaskPending(record, pending, task = record.task) {
  if (pending) {
    pendingTaskActions.add(task.id);
    if (record) record.actionError = "";
  } else {
    pendingTaskActions.delete(task.id);
  }
  if (record) patchTaskActions(record);
  updateTaskGroups(taskStore.values(), selectedGroup, batchPending || pendingTaskActions.size > 0);
  notifyTaskChange(task, task);
}

export function isTransferBusy(id) {
  return batchPending || pendingTaskActions.has(id);
}

export async function controlUpdateTransfer(id, action) {
  const task = taskStore.get(id);
  if (!task?.update_target || isTransferBusy(id)) return;
  if (action === "resume" ? task.status !== "paused" :
    action !== "pause" || !["pending", "selecting_ip", "downloading"].includes(task.status)) return;
  await runTransferAction(task, action);
}

async function runTransferAction(task, action) {
  const id = task.id;
  if (isTransferBusy(id)) return;
  // The task can be controlled before the downloads page has rendered its row.
  const markPending = (pending) => setTaskPending(
    rowRecords.get(document.getElementById(`task-${id}`)), pending, task,
  );
  markPending(true);
  const paused = action === "pause";
  let confirmationOpen = false;
  try {
    if (paused) {
      try {
        await pauseDownloadTask(id);
      } catch (err) {
        const reason = String(err);
        if (!reason.includes(pauseConfirmationRequired)) throw err;
        const message = reason.includes(`${pauseConfirmationRequired}_KNOWN`)
          ? "服务器未提供可靠的文件标识，暂停将清空已下载进度，继续时需重新下载。确定暂停吗？"
          : "当前尚未确认服务器是否提供可靠的文件标识。暂停可能清空已下载进度，继续时可能需要重新下载。确定暂停吗？";
        showConfirmModal("确认暂停下载", message, async () => {
          try {
            await confirmPauseDownloadTask(id);
          } catch (confirmErr) {
            showError(`暂停下载失败: ${confirmErr}`);
          }
        }, false, "", () => {
          markPending(false);
          void refreshTaskList();
        });
        confirmationOpen = true;
      }
    } else {
      await resumeDownloadTask(id);
    }
  } catch (err) {
    showError(`${paused ? "暂停" : "继续"}下载失败: ${err}`);
  } finally {
    if (!confirmationOpen) {
      markPending(false);
      await refreshTaskList();
    }
  }
}

function confirmBatchPause(risk) {
  return new Promise((resolve) => {
    let accepted = false;
    showConfirmModal("确认全部暂停", batchPauseMessage(risk), () => {
      accepted = true;
    }, false, "", () => resolve(accepted));
    document.getElementById("confirm-cancel-btn")?.focus();
  });
}

async function requestBatch(action, ids) {
  const api = window.go.app.App;
  if (action === "resume") return api.ResumeDownloadTasks(ids);
  if (action === "retry") return api.RetryFailedDownloadTasks(ids);
  let result = await api.PauseDownloadTasks(ids, "");
  // A stronger risk can require fresh consent. Never include later arrivals.
  while (result.confirmation) {
    if (!await confirmBatchPause(result)) return null;
    result = await api.PauseDownloadTasks(ids, result.confirmation);
  }
  return result;
}

function setBatchPending(pending, ids) {
  batchPending = pending;
  const container = document.getElementById("download-tasks-list");
  for (const row of container.children) {
    const record = rowRecords.get(row);
    if (!record) continue;
    if (ids?.has(record.task.id)) record.actionError = "";
    patchTaskActions(record);
  }
  updateTaskGroups(taskStore.values(), selectedGroup, pending);
  notifyTaskChange();
}

async function runBatchAction(action) {
  if (batchPending || pendingTaskActions.size) return;
  const ids = taskStore.values()
    .filter((task) => taskGroup(task.status) === selectedGroup && taskBatchAction(task.status) === action)
    .map((task) => task.id);
  if (!ids.length) return;
  setBatchPending(true, new Set(ids));
  try {
    const result = await requestBatch(action, ids);
    if (!result) return;
    for (const failure of result.failures || []) {
      const record = rowRecords.get(document.getElementById(`task-${failure.id}`));
      if (record) record.actionError = failure.error;
    }
    const partial = result.skipped || result.failures?.length;
    showNotification(batchResultMessage(action, result), partial ? "warning" : "success");
    await refreshTaskList();
  } catch (err) {
    const detail = document.createDocumentFragment();
    detail.textContent = `批量操作失败，部分任务可能已更新。请核对任务状态。 ${err}`;
    showError(detail);
    await refreshTaskList();
  } finally {
    setBatchPending(false);
  }
}

function patchTaskCover(record, task) {
  record.status.textContent = (task.cover_status ? "VPK " : "") + record.vpkLabel;
  record.cover.update(task);
  record.footer.hidden = record.cover.info.hidden && (!record.completedActions || record.completedActions.hidden);
}

function patchTaskProgress(record, task) {
  const progress = Math.max(0, Math.min(100, Number(task.progress) || 0));
  record.fill.style.width = `${progress}%`;
  record.percent.textContent = `${progress}%`;
  record.size.textContent = `${formatBytes(task.downloaded_size)} / ${formatBytes(task.total_size)} ${task.speed ? `(${task.speed})` : ""}`;
}

async function copyTaskLink(url) {
  if (!url) {
    showError("无效的下载链接");
    return;
  }
  try {
    await navigator.clipboard.writeText(url);
    showNotification("下载链接已复制", "success");
  } catch {
    const input = createNode("textarea");
    input.value = url;
    document.body.appendChild(input);
    input.select();
    const copied = document.execCommand("copy");
    input.remove();
    if (copied) showNotification("下载链接已复制", "success");
    else showError("复制失败");
  }
}

function createCompletedTaskActions(getTask) {
  const actions = document.createElement("div");
  actions.className = "task-completed-actions";

  const renameBtn = createCompletedTaskButton("重命名", "task-rename-shortcut-btn");
  renameBtn.addEventListener("click", async (e) => {
    e.preventDefault();
    e.stopPropagation();
    await openCompletedTaskFile(getTask(), renameFile);
  });

  const tagsBtn = createCompletedTaskButton("设置标签", "task-tags-shortcut-btn");
  tagsBtn.addEventListener("click", async (e) => {
    e.preventDefault();
    e.stopPropagation();
    await openCompletedTaskFile(getTask(), openSetTagsModal);
  });

  actions.appendChild(renameBtn);
  actions.appendChild(tagsBtn);
  return actions;
}

function createCompletedTaskButton(label, extraClass) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = `task-completed-action-btn ${extraClass}`;
  button.textContent = label;
  return button;
}

async function openCompletedTaskFile(task, action) {
  const filePath = await resolveCompletedTaskFilePath(task);
  if (!filePath) {
    showError("无法定位已下载的 VPK 文件，请刷新 Mod 列表后重试");
    return;
  }

  action(filePath);
}

async function resolveCompletedTaskFilePath(task) {
  let file = findDownloadedTaskFile(task);
  if (file?.path) {
    return file.path;
  }

  if (!getTaskVPKPath(task)) {
    return "";
  }

  await refreshFilesKeepFilter();
  file = findDownloadedTaskFile(task);
  return file?.path || "";
}

function getCompletedTaskFilePathCandidate(task) {
  const file = findDownloadedTaskFile(task);
  if (file?.path) {
    return file.path;
  }

  return getTaskVPKPath(task);
}

function getTaskVPKPath(task) {
  const filePath = String(task.file_path || "").trim();
  if (!filePath || !filePath.toLowerCase().endsWith(".vpk")) {
    return "";
  }
  return filePath;
}

function findDownloadedTaskFile(task) {
  const files = getKnownVPKFiles();
  const taskPath = normalizePathForCompare(getTaskVPKPath(task));
  if (taskPath) {
    const file = files.find((item) => normalizePathForCompare(item.path) === taskPath);
    if (file) return file;
  }

  // Never apply a rename/tag operation to a different copy of the same ID.
  if (task.update_target) return null;
  const workshopId = String(task.workshop_id || "").trim();
  if (workshopId && !workshopId.startsWith("direct-")) {
    const matches = files.filter((item) => String(item.workshopId || "") === workshopId);
    if (matches.length === 1) {
      return matches[0];
    }
  }

  const filename = String(task.filename || "").trim().toLowerCase();
  if (filename.endsWith(".vpk")) {
    const matches = files.filter((item) => String(item.name || "").toLowerCase() === filename);
    if (matches.length === 1) {
      return matches[0];
    }
  }

  return null;
}

function getKnownVPKFiles() {
  const filesByPath = new Map();
  [...(appState.allVpkFiles || []), ...(appState.vpkFiles || [])].forEach((file) => {
    if (file?.path && !filesByPath.has(file.path)) {
      filesByPath.set(file.path, file);
    }
  });
  return Array.from(filesByPath.values());
}

function normalizePathForCompare(filePath) {
  return String(filePath || "").replace(/\//g, "\\").toLowerCase();
}

export function updateTaskInList(task) {
  const previous = taskStore.get(task?.id);
  const merged = taskStore.upsert({ ...task, notice: task?.notice || "" });
  if (!merged) return;
  if (!previous) publishTaskIds();
  const row = document.getElementById(`task-${merged.id}`);
  if (row) patchTaskElement(row, merged);
  if (!row || previous?.status !== merged.status) queueTaskRender();
  notifyTaskChange(merged, previous);
  if (filesChanged(previous, merged)) refreshFilesKeepFilter();
}

function filesChanged(previous, task) {
  if (task?.status !== "completed") return false;
  if (previous?.status !== "completed") return true;
  return task.cover_status === "completed" && task.cover_available && previous.cover_status !== "completed";
}

// Cover-only events never change VPK state, the selected group or counters.
export function updateTaskCover(update) {
  const previous = taskStore.get(update?.id);
  const task = taskStore.updateCover(update);
  if (!task) return;
  if (filesChanged(previous, task)) refreshFilesKeepFilter();
  const record = rowRecords.get(document.getElementById(`task-${task.id}`));
  if (!record) return;
  record.task = task;
  patchTaskCover(record, task);
}

export function updateTaskProgress(task) {
  const previous = taskStore.get(task?.id);
  if (previous && stoppedProgressStatuses.has(previous.status)) return;
  const merged = taskStore.upsert(task);
  if (!merged) return;
  if (filesChanged(previous, merged)) refreshFilesKeepFilter();
  notifyTaskChange(merged, previous);
  if (!previous) publishTaskIds();
  const row = document.getElementById(`task-${merged.id}`);
  const record = row && rowRecords.get(row);
  if (record && previous?.status !== merged.status) {
    patchTaskElement(row, merged);
    queueTaskRender();
  } else if (record) {
    if (record.task.cover_sequence !== merged.cover_sequence) patchTaskCover(record, merged);
    record.task = merged;
    patchTaskProgress(record, merged);
  } else queueTaskRender();
}

export function setupClearCompletedTasks() {
  const btn = document.getElementById("clear-completed-tasks-btn");
  if (btn) {
    btn.addEventListener("click", async () => {
      await ClearCompletedTasks();
    });
  }
}

export function formatBytes(bytes, decimals = 2) {
  bytes = Math.max(0, Number(bytes) || 0);
  if (bytes === 0) return "0 Bytes";
  const k = 1024;
  const dm = decimals < 0 ? 0 : decimals;
  const sizes = ["Bytes", "KB", "MB", "GB", "TB", "PB", "EB", "ZB", "YB"];
  const i = Math.max(0, Math.min(sizes.length - 1, Math.floor(Math.log(bytes) / Math.log(k))));
  return parseFloat((bytes / Math.pow(k, i)).toFixed(dm)) + " " + sizes[i];
}
