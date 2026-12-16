import { createTextElement } from "../../core/utils.js";
import { createLocationBadge } from "../file-list/render.js";
import { createTaskIcon, formatBytes } from "../downloads/task-list.js";
import { updatePathKey } from "./mod-updates-state.js";

const tabs = ["available", "history", "ignored"];
const emptyText = { available: "暂无可用更新", history: "暂无更新记录", ignored: "暂无已忽略的 MOD" };
const statusLabels = {
  ready: "工坊更新时间", preparing: "准备中", pending: "排队中", selecting_ip: "优选线路中",
  downloading: "更新中", pausing: "正在暂停", paused: "已暂停", finalizing: "正在替换",
  cancelling: "正在取消", failing: "正在结束", failed: "更新失败", completed: "更新成功",
  cancelled: "已取消", ignored: "已忽略的工坊版本", blocked: "已有下载任务",
};
const taskActions = {
  ready: "update", pending: "pause", selecting_ip: "pause", downloading: "pause",
  pausing: "pause", paused: "resume", ignored: "restore",
};
const actionLabels = { update: "更新", retry: "重试", pause: "暂停", resume: "继续", restore: "恢复提醒" };

function localTime(value, withTime = false) {
  const date = new Date(value);
  if (!value || Number.isNaN(date.getTime())) return "—";
  const year = date.getFullYear(), month = date.getMonth() + 1, day = date.getDate();
  if (!withTime) return `${year} 年 ${month} 月 ${day} 日`;
  const pad = (n) => String(n).padStart(2, "0");
  return `${year}-${pad(month)}-${pad(day)} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function setText(node, text) {
  if (node.textContent !== text) node.textContent = text;
}

function button(className, text, onClick) {
  const node = createTextElement("button", className, text);
  node.type = "button";
  node.addEventListener("click", onClick);
  return node;
}

function createRow(tab, onAction) {
  const history = tab === "history";
  const node = createTextElement("li", "mod-updates-grid", "");
  node.tabIndex = -1;
  const name = createTextElement("div", "mod-updates-name", "");
  const title = createTextElement("strong", "", "");
  const file = createTextElement("div", "mod-updates-file", "");
  const filename = createTextElement("span", "mod-updates-filename", "");
  name.append(title, file);
  node.append(name);
  const finished = document.createElement("time");
  if (history) node.append(finished);

  const state = createTextElement("div", "mod-updates-state", "");
  const line = createTextElement("div", "mod-updates-status", "");
  const label = document.createElement("span");
  const percent = document.createElement("span");
  const bar = document.createElement("progress");
  bar.max = 100;
  const description = createTextElement("div", "mod-updates-description", "");
  const notice = createTextElement("div", "mod-updates-note", "");
  line.append(label, percent);
  state.append(line, bar, description, notice);

  let row, action;
  const detail = button("mod-updates-link", "查看工坊详情", () => onAction("detail", row));
  const actions = createTextElement("div", "mod-updates-actions", "");
  const ignore = button("mod-updates-link mod-updates-ignore", "忽略该版", () => onAction("ignore", row));
  const main = button("btn btn-small", "", () => onAction(action, row));
  actions.append(ignore, main);
  node.append(state, detail, actions);

  function patch(next) {
    const previous = row;
    row = next;
    // 进度事件会带来一份新快照，其他项的 DOM 和焦点保持不动。
    const fields = Object.keys(row);
    if (previous && fields.length === Object.keys(previous).length &&
        fields.every((key) => previous[key] === row[key])) return;
    if (!previous || previous.location !== row.location) {
      file.replaceChildren(createLocationBadge(row.location), filename);
    }
    const displayTitle = row.title || row.filename || row.path;
    setText(title, displayTitle);
    title.title = displayTitle;
    setText(filename, row.filename || row.path);
    filename.title = row.path;
    if (history && (!previous || previous.finished_at !== row.finished_at)) {
      finished.dateTime = row.finished_at;
      finished.textContent = localTime(row.finished_at, true);
    }

    let status = row.status;
    if (tab === "ignored") status = "ignored";
    else if (row.busy && status === "ready") status = "preparing";
    const transfer = ["downloading", "pausing", "paused", "finalizing"].includes(status);
    const version = status === "ready" || status === "ignored";
    if (node.dataset.status !== status || previous?.title !== row.title) {
      node.dataset.status = status;
      label.textContent = statusLabels[status] || status;
      bar.hidden = percent.hidden = !transfer;
      bar.setAttribute("aria-label", `${displayTitle} 更新进度`);
      ignore.hidden = tab !== "available" || !["ready", "failed"].includes(status);
    }
    if (transfer) {
      const progress = status === "finalizing" ? 100 : Math.max(0, Math.min(100, Number(row.progress) || 0));
      bar.value = progress;
      setText(percent, `${progress}%`);
      const speed = status === "downloading" && row.speed ? ` (${row.speed})` : "";
      setText(description, status === "finalizing" ? "正在替换本地 VPK" :
        `${formatBytes(row.downloaded_size)} / ${formatBytes(row.total_size)}${speed}`);
    } else if (version) {
      setText(description, localTime(row.version));
    } else {
      setText(description, row.error || "");
    }
    description.title = version ? localTime(row.version, true) : description.textContent;
    description.hidden = !description.textContent;
    setText(notice, row.notice || "");
    notice.title = notice.textContent;
    notice.hidden = !notice.textContent;

    const nextAction = status === "failed" && row.canRetry ? "retry" : taskActions[status];
    if (!previous || nextAction !== action) {
      action = nextAction;
      main.hidden = !action;
      if (action) {
        const primary = !history && (action === "update" || action === "retry");
        main.className = `btn btn-small ${primary ? "btn-primary" : "btn-secondary"}`;
        main.textContent = actionLabels[action];
        if (action !== "restore") main.prepend(createTaskIcon(action === "update" ? "download" : action));
      }
    }
    main.disabled = !!row.busy || status === "pausing";
    ignore.disabled = !!row.busy;
  }
  return { node, patch };
}

export function createModUpdatesModal({ onAction }) {
  const get = (id) => document.getElementById(`mod-updates-${id}`);
  const modal = get("modal"), trigger = get("btn"), panel = get("panel"), list = get("list");
  const all = get("all"), check = get("check"), empty = get("empty");
  const clear = get("clear");
  const records = new Map();
  let view = { count: 0, loading: true };
  let tab = "available", opener, openerPath, requestedPath, suspended;
  const isOpen = () => !modal.classList.contains("hidden");

  function updateRows() {
    const rows = view[tab] || [];
    const keys = rows.map((row) => tab === "history"
      ? `${row.task_id || row.path}:${row.attempt ?? row.finished_at}`
      : row.path);
    const current = new Set(keys);
    for (const [key, record] of records) {
      if (current.has(key)) continue;
      record.node.remove();
      records.delete(key);
    }
    rows.forEach((row, index) => {
      const key = keys[index];
      let record = records.get(key);
      if (!record) {
        record = createRow(tab, onAction);
        records.set(key, record);
      }
      record.patch(row);
      const atIndex = list.children[index];
      if (atIndex !== record.node) list.insertBefore(record.node, atIndex || null);
    });
    if (requestedPath && !view.loading) {
      const index = rows.findIndex((row) => updatePathKey(row.path) === requestedPath);
      if (index >= 0) {
        requestedPath = null;
        const node = records.get(keys[index]).node;
        node.focus({ preventScroll: true });
        node.scrollIntoView({ block: "center" });
      }
    }
    empty.hidden = rows.length > 0 || !!view.error;
    if (!empty.hidden) setText(empty, view.loading ? "正在加载…" : emptyText[tab]);
  }

  function updatePanel() {
    const focused = modal.contains(document.activeElement);
    setText(get("all-label"), `全部更新 (${view.count})`);
    all.disabled = !view.count;
    clear.disabled = !view.history?.length || !!view.clearing || !!view.loading;
    check.disabled = !!view.loading;
    get("error").hidden = !view.error;
    setText(get("error-text"), view.error || "");
    get("error-text").title = view.error || "";
    updateRows();
    if (focused && document.activeElement === document.body) get(tab).focus({ preventScroll: true });
  }

  function selectTab(next, path) {
    if (next !== tab) {
      records.clear();
      list.replaceChildren();
      list.scrollTop = 0;
      tab = next;
    }
    requestedPath = updatePathKey(path);
    for (const id of tabs) {
      get(id).setAttribute("aria-selected", String(id === tab));
      get(id).tabIndex = id === tab ? 0 : -1;
    }
    panel.dataset.tab = tab;
    panel.setAttribute("aria-labelledby", get(tab).id);
    get("warning").hidden = all.hidden = tab !== "available";
    get("explanation").hidden = tab !== "ignored";
    get("headings").hidden = get("downloads").hidden = clear.hidden = tab !== "history";
    get("hint").hidden = tab === "history";
    get("hint-text").textContent = tab === "ignored"
      ? "恢复提醒后，此版本将重新出现在「可更新 MOD」。"
      : "关闭弹窗不会取消更新，可在「下载任务」查看进度。";
    get(tab).focus({ preventScroll: true });
    updatePanel();
  }

  function handleKeys(event) {
    if (!["Tab", "Escape", "ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
    // 暂停确认、退出确认等窗口覆盖更新列表时，由顶层窗口处理按键。
    if (!modal.contains(document.elementFromPoint(window.innerWidth / 2, window.innerHeight / 2))) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      if (!event.repeat) close();
    } else if (event.key === "Tab") {
      const buttons = [...modal.querySelectorAll("button:enabled")].filter(
        (node) => node.tabIndex >= 0 && node.getClientRects().length
      );
      if (!modal.contains(document.activeElement) || document.activeElement === (event.shiftKey ? buttons[0] : buttons.at(-1))) {
        event.preventDefault();
        (event.shiftKey ? buttons.at(-1) : buttons[0]).focus();
      }
    } else if (document.activeElement === get(tab)) {
      const index = tabs.indexOf(tab);
      const direction = { ArrowRight: index + 1, ArrowLeft: index - 1, Home: 0, End: tabs.length - 1 }[event.key];
      if (direction !== undefined) {
        event.preventDefault();
        selectTab(tabs[(direction + tabs.length) % tabs.length]);
      }
    }
  }

  function show() {
    modal.classList.remove("hidden");
    document.addEventListener("keydown", handleKeys, true);
  }

  function hide() {
    document.removeEventListener("keydown", handleKeys, true);
    modal.classList.add("hidden");
  }

  function open(next = "available", path) {
    if (!isOpen()) {
      opener = document.activeElement;
      openerPath = path;
      list.scrollTop = 0;
      show();
    }
    suspended = null;
    selectTab(next, path);
  }

  function close() {
    if (!isOpen() && !suspended) return;
    hide();
    requestedPath = suspended = null;
    records.clear();
    list.replaceChildren();
    // 重扫会重建文件行，工坊详情返回时设置页也可能已重新渲染。
    let source = opener?.isConnected ? opener : document.getElementById(opener?.id);
    if (!source && openerPath) {
      const files = document.querySelectorAll("#file-list [data-path]");
      source = Array.from(files).find((file) => file.dataset.path === openerPath)
        ?.querySelector(".update-available-tag, .update-btn");
    }
    const manual = document.getElementById("settings-manual-check-btn");
    const fallback = manual?.getClientRects().length ? manual : trigger;
    (source && source !== document.body && source.getClientRects().length ? source : fallback).focus({ preventScroll: true });
    opener = openerPath = null;
  }

  function suspend() {
    if (!isOpen()) return;
    suspended = { scrollTop: list.scrollTop, focus: document.activeElement };
    hide();
  }

  function restore() {
    if (!suspended) return;
    const { scrollTop, focus } = suspended;
    suspended = null;
    show();
    updatePanel();
    list.scrollTop = scrollTop;
    (modal.contains(focus) && !focus.disabled ? focus : get(tab)).focus({ preventScroll: true });
  }

  function render(next) {
    view = next;
    trigger.classList.toggle("hidden", !view.enabled);
    setText(get("count"), view.count ? ` (${view.count})` : "");
    if (!view.enabled) close();
    else if (isOpen()) updatePanel();
  }

  for (const id of tabs) get(id).addEventListener("click", () => selectTab(id));
  for (const id of ["close", "dismiss"]) get(id).addEventListener("click", close);
  trigger.addEventListener("click", () => onAction("open"));
  all.addEventListener("click", () => onAction("all"));
  check.addEventListener("click", () => onAction("check"));
  clear.addEventListener("click", () => onAction("clear"));
  get("downloads").addEventListener("click", () => onAction("downloads"));
  modal.addEventListener("click", (event) => {
    if (event.target === modal) close();
  });
  return { render, open, close, isOpen, suspend, restore };
}
