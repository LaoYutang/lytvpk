const labels = {
  pending: "封面排队中",
  downloading: "封面下载中",
  ready: "封面已下载",
  completed: "封面已下载",
  paused: "封面已暂停",
  cancelled: "封面已取消",
  failed: "封面下载失败",
};

function node(tag, className) {
  const element = document.createElement(tag);
  element.className = className;
  return element;
}

// The task card only reads validated local files. A Workshop preview is neither
// evidence that the file was saved nor a fallback if the local read fails.
function createLocalPreview(id, placeholder) {
  const element = node("div", "task-preview");
  element.appendChild(placeholder);
  let revision = null;
  let observer;
  let generation = 0;

  function dispose() {
    generation++;
    observer?.disconnect();
    observer = null;
  }

  function update(task) {
    const next = task.cover_available ? task.cover_revision ?? 0 : null;
    if (revision === next) return;
    dispose();
    revision = next;
    if (next === null) {
      element.replaceChildren(placeholder);
      return;
    }

    const request = generation;
    async function load() {
      if (request !== generation) return;
      observer?.disconnect();
      observer = null;
      try {
        const src = await window.go.app.App.GetDownloadCover(id);
        if (request !== generation || !src?.startsWith("data:image/png;base64,")) return;
        const image = document.createElement("img");
        image.alt = "";
        image.src = src;
        await image.decode?.();
        if (request === generation) element.replaceChildren(image);
      } catch {
        // Keep the last decoded image or placeholder during file moves.
      }
    }
    if (typeof IntersectionObserver === "undefined") {
      void load();
    } else {
      observer = new IntersectionObserver((entries) => {
        if (entries.some((entry) => entry.isIntersecting)) void load();
      });
      observer.observe(element);
    }
  }

  return { element, update, dispose };
}

function coverBytes(downloaded, total, formatBytes) {
  const received = formatBytes(downloaded, 1);
  if (!total) return `已下载 ${received}`;
  const size = formatBytes(total, 1);
  const [amount, unit] = received.split(" ");
  return `${size.endsWith(" " + unit) ? amount : received} / ${size}`;
}

export function createTaskCover(id, { createTaskIcon, formatBytes, showError }) {
  const preview = createLocalPreview(id, createTaskIcon("image"));
  const info = node("div", "task-cover-info");
  const indicator = node("span", "task-cover-indicator");
  indicator.setAttribute("aria-hidden", "true");
  const label = node("span", "task-cover-label");
  const size = node("span", "task-cover-size");
  const retry = node("button", "task-completed-action-btn retry-cover-btn");
  retry.type = "button";
  retry.textContent = "重试封面";
  retry.prepend(createTaskIcon("retry"));
  const cancel = node("button", "task-action-btn cancel-btn cancel-cover-btn");
  cancel.type = "button";
  cancel.title = "取消封面下载";
  cancel.setAttribute("aria-label", cancel.title);
  cancel.appendChild(createTaskIcon("cancel"));
  info.append(indicator, label, size, retry, cancel);

  for (const button of [retry, cancel]) {
    button.addEventListener("click", async (event) => {
      event.stopPropagation();
      if (button.hidden || button.disabled) return;
      button.disabled = true;
      try {
        if (button === retry) await window.go.app.App.RetryDownloadCover(id);
        else await window.go.app.App.CancelDownloadCover(id);
      } catch (err) {
        showError(`${button === retry ? "重试" : "取消"}封面下载失败：${err}`);
      } finally {
        button.disabled = false;
      }
    });
  }

  function update(task) {
    preview.update(task);
    const status = task.cover_status;
    info.hidden = !status;
    if (!status) return;
    const total = Math.max(0, Number(task.cover_total_size) || 0);
    const downloaded = Math.max(0, Number(task.cover_downloaded_size) || 0);
    const complete = status === "completed" || status === "ready";
    const active = status === "downloading" || status === "pending";
    const failed = status === "failed";
    const keepingOld = failed && task.cover_has_previous;
    const keepingStaged = failed && !keepingOld && task.cover_available;
    const installed = task.status === "completed";
    info.dataset.status = status;
    label.textContent = keepingOld ? "封面更新失败" : keepingStaged ? "封面保存失败" : labels[status] || status;
    info.title = failed ? task.cover_error || "" : "";
    size.textContent = keepingOld ? "已保留旧封面" : keepingStaged ? "已保留暂存图"
      : complete || status === "downloading" || downloaded > 0 ? coverBytes(downloaded, total, formatBytes) : "";
    size.hidden = !size.textContent;
    const canRetry = failed && (installed || task.status === "downloading" || task.status === "selecting_ip");
    retry.hidden = !canRetry && !(status === "cancelled" && installed);
    cancel.hidden = !installed || !active;
    const icon = complete ? "completed" : failed ? "warning" : status === "paused" ? "pause"
      : status === "cancelled" ? "cancel" : "";
    if (indicator.dataset.icon !== icon) {
      indicator.dataset.icon = icon;
      indicator.replaceChildren(...(icon ? [createTaskIcon(icon)] : []));
    }
    const known = status === "downloading" && total > 0;
    indicator.classList.toggle("task-cover-ring", active);
    indicator.classList.toggle("is-indeterminate", active && !known);
    indicator.style.background = known
      ? `conic-gradient(#2196f3 ${Math.min(100, downloaded / total * 100)}%, var(--bg-hover) 0)` : "";
  }

  return { preview: preview.element, info, update, dispose: preview.dispose };
}
