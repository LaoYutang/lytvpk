// Toast 通知系统
import { OpenFileLocation } from "../../../wailsjs/go/app/App.js";

const archiveFormats = new Set(["ZIP", "7z", "RAR"]);

let errorQueue = [];
let errorTimer = null;

export function handleError(errorInfo) {
  console.error("应用错误:", errorInfo);
  errorQueue.push(errorInfo);

  if (errorTimer) {
    clearTimeout(errorTimer);
  }

  // 300ms 防抖，聚合短时间内的错误
  errorTimer = setTimeout(processErrorQueue, 300);
}

export function processErrorQueue() {
  if (errorQueue.length === 0) return;

  const errors = [...errorQueue];
  errorQueue = []; // 清空队列

  const firstError = errors[0];
  const type = firstError.type === "VPK解析" ? "解析错误" : firstError.type;
  const message = document.createDocumentFragment();
  const title = document.createElement("strong");
  title.textContent = errors.length === 1 ? type : `${type} (共${errors.length}个文件)`;
  message.append(title, document.createElement("br"));

  if (errors.length === 1) {
    if (firstError.file) {
      appendErrorFileName(message, firstError.file);
    }
    appendErrorDetail(message, firstError);
    showError(message, 5000);
    return;
  }

  const rows = document.createElement("div");
  const maxShow = 3;
  for (const [index, error] of errors.entries()) {
    // 压缩包告警的定位入口也需要显示在合并后的通知中。
    if (index >= maxShow && !isArchiveError(error)) {
      continue;
    }
    const row = document.createElement("div");
    row.className = "toast-error-row";
    appendErrorFileName(row, error.file);
    const detail = document.createElement("span");
    detail.className = "toast-error-detail";
    appendErrorDetail(detail, error);
    row.append(detail);
    rows.append(row);
  }

  if (rows.childElementCount > maxShow) {
    rows.className = "toast-error-scroll";
  }
  message.append(rows);
  const omitted = errors.length - rows.childElementCount;
  if (omitted > 0) {
    const summary = document.createElement("div");
    summary.className = "toast-error-summary";
    summary.textContent = `...以及其他 ${omitted} 个文件`;
    message.append(summary);
  }
  showError(message, 8000);
}

function appendErrorFileName(container, path) {
  const fileName = path ? path.split(/[\\/]/).pop() : "未知文件";
  container.append(`文件名：${fileName}`, document.createElement("br"));
}

function isArchiveError({ type, file, archiveFormat }) {
  return type === "VPK解析" && Boolean(file) && archiveFormats.has(archiveFormat);
}

function appendErrorDetail(container, error) {
  if (!isArchiveError(error)) {
    container.append(`内容：${error.message}`);
    return;
  }

  container.append(`内容：文件后缀为 .vpk，实际是 ${error.archiveFormat} 压缩包。`);
  const action = document.createElement("button");
  action.type = "button";
  action.className = "toast-error-action";
  action.textContent = "点击查看";
  action.title = "在文件夹中选中此文件";
  action.addEventListener("click", async () => {
    try {
      await OpenFileLocation(error.file);
    } catch (openError) {
      console.error("打开文件位置失败:", openError);
      showError("打开文件位置失败，请确认文件仍在原位置。");
    }
  });
  container.append(action);
}

export function showError(message, duration = 3000) {
  createToast(message, "error", duration);
}

export function showNotification(message, type = "info") {
  console.log(`显示通知: ${message} (类型: ${type})`);

  switch (type) {
    case "success":
      showSuccess(message);
      break;
    case "error":
      showError(message);
      break;
    case "info":
    default:
      showInfo(message);
      break;
  }
}

export function showSuccess(message) {
  createToast(message, "success", 3000);
}

export function showInfo(message) {
  createToast(message, "info", 3000);
}

function createToast(message, type = "info", duration = 3000) {
  const container = getToastContainer();
  const toast = document.createElement("div");
  const hasDOMMessage = message instanceof DocumentFragment;
  const normalizedType = ["success", "error", "info"].includes(type) ? type : "info";
  const titleMap = {
    success: "Success",
    error: "Error",
    info: "Notification",
  };

  toast.className = `${normalizedType}-notification app-toast`;
  toast.innerHTML = `
    <div class="toast-icon" aria-hidden="true">${getToastIcon(normalizedType)}</div>
    <div class="toast-body">
      <div class="toast-title">${titleMap[normalizedType]}</div>
      <div class="toast-message">${hasDOMMessage ? "" : message}</div>
    </div>
    <button class="toast-close" type="button" aria-label="Close">&times;</button>
  `;
  if (hasDOMMessage) {
    toast.querySelector(".toast-message").append(message);
  }

  const removeToast = () => {
    if (!toast.parentNode) return;
    toast.classList.add("is-leaving");
    setTimeout(() => toast.remove(), 180);
  };

  toast.querySelector(".toast-close")?.addEventListener("click", removeToast);
  container.appendChild(toast);
  setTimeout(removeToast, duration);
}

function getToastContainer() {
  let container = document.getElementById("toast-container");
  if (!container) {
    container = document.createElement("div");
    container.id = "toast-container";
    container.setAttribute("aria-live", "polite");
    container.setAttribute("aria-atomic", "false");
    document.body.appendChild(container);
  }
  return container;
}

function getToastIcon(type) {
  if (type === "success") {
    return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>`;
  }
  if (type === "error") {
    return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>`;
  }
  return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path d="M12 17v-6"/><path d="M12 7h.01"/></svg>`;
}
