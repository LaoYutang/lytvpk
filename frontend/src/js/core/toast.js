// Toast 通知系统
import { OpenFileLocation } from "../../../wailsjs/go/app/App.js";

const archiveFormats = new Set(["ZIP", "7z", "RAR"]);
const toastVariants = new Map([
  ["success", { title: "成功", icon: '<path d="m5 12 4 4L19 6"/>' }],
  [
    "warning",
    {
      title: "告警",
      icon:
        '<path d="M10.3 4.5 2.5 18a1.4 1.4 0 0 0 1.2 2h16.6a1.4 1.4 0 0 0 1.2-2L13.7 4.5a2 2 0 0 0-3.4 0Z"/>' +
        '<path d="M12 9v4m0 3h.01"/>',
    },
  ],
  ["error", { title: "错误", icon: '<path d="M12 5v8m0 5h.01"/>' }],
  ["info", { title: "信息", icon: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-8h.01"/>' }],
]);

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
  const isBatch = errors.length > 1;
  const message = document.createDocumentFragment();
  const title = document.createDocumentFragment();
  const heading = document.createElement("span");
  heading.textContent = type;
  title.append(heading);
  if (isBatch) {
    const count = document.createElement("span");
    count.className = "toast-error-count";
    count.textContent = `共 ${errors.length} 个文件`;
    title.append(count);
  }

  const rows = document.createElement("div");
  rows.className = "toast-error-rows";
  const maxShow = 3;
  for (const [index, error] of errors.entries()) {
    // 压缩包告警的定位入口也需要显示在合并后的通知中。
    if (index >= maxShow && !isArchiveError(error)) {
      continue;
    }
    const row = document.createElement("div");
    row.className = "toast-error-row";
    if (isBatch || error.file) {
      appendErrorFileName(row, error.file);
    }
    const detail = document.createElement("div");
    detail.className = "toast-error-detail";
    appendErrorDetail(detail, error);
    row.append(detail);
    rows.append(row);
  }

  message.append(rows);
  const omitted = errors.length - rows.childElementCount;
  if (omitted > 0) {
    const summary = document.createElement("div");
    summary.className = "toast-error-summary";
    summary.textContent = `...以及其他 ${omitted} 个文件`;
    message.append(summary);
  }
  createToast(message, "error", isBatch ? 8000 : 5000, title);
}

function appendErrorFileName(container, path) {
  const fileName = path ? path.split(/[\\/]/).pop() : "未知文件";
  const file = document.createElement("div");
  file.className = "toast-error-file";
  const label = document.createElement("span");
  label.textContent = "文件名：";
  file.append(label, fileName);
  container.append(file);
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
  createToast(message, type);
}

export function showSuccess(message) {
  createToast(message, "success", 3000);
}

export function showInfo(message) {
  createToast(message, "info", 3000);
}

function createToast(message, type = "info", duration = 3000, title) {
  const container = getToastContainer();
  const toast = document.createElement("div");
  const hasDOMMessage = message instanceof DocumentFragment;
  const normalizedType = toastVariants.has(type) ? type : "info";
  const variant = toastVariants.get(normalizedType);

  toast.className = `${normalizedType}-notification app-toast`;
  toast.innerHTML = `
    <div class="toast-icon" aria-hidden="true">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.25" stroke-linecap="round" stroke-linejoin="round">${variant.icon}</svg>
    </div>
    <div class="toast-body">
      <div class="toast-title">${variant.title}</div>
      <div class="toast-message">${hasDOMMessage ? "" : message}</div>
    </div>
    <button class="toast-close" type="button" aria-label="关闭提示">&times;</button>
  `;
  if (hasDOMMessage) {
    toast.querySelector(".toast-message").append(message);
  }
  if (title) {
    toast.classList.add("app-toast--detailed");
    toast.querySelector(".toast-title").replaceChildren(title);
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
