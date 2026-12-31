import { appState } from "../state.js";
import { showError, showNotification } from "../../core/toast.js";
import { performSearch, refreshFilesKeepFilter } from "../file-list/filters.js";
import { RotateCategory, SaveModLibrary } from "../../../../wailsjs/go/app/App";

export function node(type, className, ...children) {
  const el = document.createElement(type);
  el.className = className;
  el.append(...children);
  return el;
}
export const line = (...parts) => node("div", "library-line", ...parts);
export const hint = (text) => node("p", "library-hint", text);
export function select(label, entries, value) {
  const s = node("select", "filter-select");
  s.setAttribute("aria-label", label);
  for (const [key, text] of entries) s.add(new Option(text, key));
  s.value = value;
  return s;
}
export function input(label, value = "") {
  const el = node("input", "library-input");
  el.placeholder = label;
  el.value = value;
  el.setAttribute("aria-label", label);
  return el;
}

let dialog;
export function close() {
  dialog?.close();
}
export function button(label, action, style = "outline") {
  const b = node("button", "btn btn-small btn-" + style, label);
  b.type = "button";
  b.addEventListener("click", async (e) => {
    e.stopPropagation();
    if (b.disabled) return;
    b.disabled = true;
    try {
      await action();
    } catch (error) {
      if (dialog?.open)
        dialog.querySelector('[role="alert"]').textContent = String(error);
      else showError(String(error));
    } finally {
      b.disabled = false;
    }
  });
  return b;
}
export function modal(
  title,
  items,
  actions = [button("完成", close)],
  extraClass = ""
) {
  if (!dialog) {
    dialog = node("dialog", "library-dialog");
    document.body.append(dialog);
    dialog.setAttribute("aria-labelledby", "library-title");
    dialog.addEventListener("keydown", (e) => e.stopPropagation());
    dialog.addEventListener("click", (e) => {
      if (e.target === dialog) close();
    });
  }
  dialog.className = "library-dialog modal-content " + extraClass;
  const h = node("h3", "", title);
  h.id = "library-title";
  const alert = node("div", "library-error");
  alert.setAttribute("role", "alert");
  const exit = button("", close);
  exit.className = "close-btn";
  exit.setAttribute("aria-label", "关闭");
  dialog.replaceChildren(
    node("header", "modal-header", h, exit),
    node("section", "modal-body", ...items),
    alert,
    node("footer", "modal-footer", ...actions)
  );
  if (!dialog.open) dialog.showModal();
  return dialog;
}
export function toggle(input) {
  return node(
    "label",
    "rotation-switch",
    input,
    node("span", "rotation-slider round")
  );
}
export function library() {
  if (!appState.modLibrary?.root || appState.isLoading)
    throw new Error("请先选择 addons 目录并等待扫描完成");
  return appState.modLibrary;
}
export function openLibrary(action) {
  try {
    action(library());
  } catch (error) {
    showError(String(error));
  }
}

export async function persist(source, change) {
  if (source !== library()) throw new Error("列表已刷新，请重新打开窗口。");
  const next = structuredClone(source);
  change(next);
  const saved = await SaveModLibrary(next);
  if (source !== appState.modLibrary)
    throw new Error("目录状态已改变，请刷新后检查。");
  appState.modLibrary = saved;
  if (
    appState.categoryFilter &&
    !saved.categories.some((c) => c.id === appState.categoryFilter)
  )
    appState.categoryFilter = "none";
  await performSearch();
  return saved;
}

export async function runRotation(lib, category, mode, pack = "", back) {
  if (lib !== library()) throw new Error("目录已变更，请重新打开轮换设置。");
  let result;
  try {
    result = await RotateCategory(lib.root, lib.revision, category, mode, pack);
  } finally {
    await refreshFilesKeepFilter();
  }
  modal(
    "轮换结果",
    (result?.length ? result : ["没有需要切换的文件"]).map((t) =>
      node("div", "library-item", t)
    ),
    [...(back ? [button("返回", back)] : []), button("完成", close, "primary")]
  );
}

export function selectedLocal() {
  return appState.allVpkFiles.filter(
    (f) => appState.selectedFiles.has(f.path) && f.location !== "workshop"
  );
}
export function done(message) {
  close();
  showNotification(message, "success");
}
