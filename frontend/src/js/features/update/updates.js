import { showInfo } from "../../core/toast.js";

let getConfig;
let saveConfig;
let EventsOn;
let CheckUpdate;
let GetMirrorsInitial;
let TestMirrorsLatency;
let DoUpdate;
let RestartApplication;
let pendingCheck = null;
let activeUpdate = null;

export function configureUpdates(deps) {
  ({ getConfig, saveConfig, EventsOn, CheckUpdate, GetMirrorsInitial, TestMirrorsLatency, DoUpdate, RestartApplication } = deps);
}

const updateNoteCategories = [
  { key: "feat", title: "新功能", badge: "feat" },
  { key: "refactor", title: "修改", badge: "refactor" },
  { key: "fix", title: "问题修复", badge: "fix" },
];

const otherUpdateNoteCategory = {
  key: "other",
  title: "其他",
  badge: "other",
};

function parseReleaseNotes(rawNote) {
  const groups = {
    feat: [],
    refactor: [],
    fix: [],
    other: [],
  };
  let currentVersion = "";
  const lines = (rawNote || "").split(/\r?\n/);

  lines.forEach((line) => {
    const trimmed = line.trim();
    if (!trimmed) return;

    const versionMatch = trimmed.match(/^[【\[](.+?)[】\]]$/);
    if (versionMatch) {
      currentVersion = versionMatch[1].trim();
      return;
    }

    const listItemMatch = trimmed.match(/^[-*]\s+(.+)$/);
    const content = listItemMatch ? listItemMatch[1].trim() : trimmed;
    const typeMatch = content.match(
      /^(feat|refactor|fix)(?:\([^)]+\))?\s*:?\s*(.*)$/i
    );

    if (!typeMatch) {
      groups.other.push({ text: content, version: currentVersion });
      return;
    }

    const type = typeMatch[1].toLowerCase();
    const text = typeMatch[2].trim() || content;
    groups[type].push({ text, version: currentVersion });
  });

  return groups;
}

function renderReleaseNoteCategory(container, category, items) {
  const section = document.createElement("section");
  section.className = `update-note-category ${category.key}`;

  const header = document.createElement("div");
  header.className = "update-note-category-header";

  const badge = document.createElement("span");
  badge.className = `update-note-type-badge ${category.badge}`;
  badge.textContent = category.badge;

  const title = document.createElement("span");
  title.className = "update-note-category-title";
  title.textContent = category.title;

  const count = document.createElement("span");
  count.className = "update-note-category-count";
  count.textContent = `${items.length} 项`;

  header.append(badge, title, count);

  const list = document.createElement("ul");
  list.className = "update-note-list";

  items.forEach((item) => {
    const listItem = document.createElement("li");
    listItem.className = "update-note-item";

    const text = document.createElement("span");
    text.className = "update-note-text";
    text.textContent = item.text;

    listItem.appendChild(text);

    if (item.version) {
      const version = document.createElement("span");
      version.className = "update-note-version";
      version.textContent = item.version;
      listItem.appendChild(version);
    }

    list.appendChild(listItem);
  });

  section.append(header, list);
  container.appendChild(section);
}

function renderReleaseNotes(container, rawNote, view) {
  container.replaceChildren();
  container.classList.remove("is-category-view", "is-version-view");

  if (view === "version") {
    container.classList.add("is-version-view");
    container.textContent = rawNote || "暂无更新日志";
    return;
  }

  container.classList.add("is-category-view");
  const groups = parseReleaseNotes(rawNote);
  let hasItems = false;

  updateNoteCategories.forEach((category) => {
    const items = groups[category.key];
    if (!items.length) return;
    hasItems = true;
    renderReleaseNoteCategory(container, category, items);
  });

  if (groups.other.length) {
    hasItems = true;
    renderReleaseNoteCategory(container, otherUpdateNoteCategory, groups.other);
  }

  if (!hasItems) {
    const empty = document.createElement("div");
    empty.className = "update-note-empty";
    empty.textContent = "暂无可分类的更新内容";
    container.appendChild(empty);
  }
}

function setReleaseNotesView(container, buttons, rawNote, view) {
  buttons.forEach((button) => {
    const isActive = button.dataset.updateNotesView === view;
    button.classList.toggle("active", isActive);
    button.setAttribute("aria-selected", isActive ? "true" : "false");
  });
  renderReleaseNotes(container, rawNote, view);
}

// 启动、关于页和设置页共享检查。弹窗关闭前保留对应版本，避免覆盖后端待下载的包。
export function getUpdateInfo(check = CheckUpdate) {
  if (activeUpdate) return Promise.resolve(activeUpdate.info);
  if (!pendingCheck) {
    pendingCheck = Promise.resolve(check()).finally(() => { pendingCheck = null; });
  }
  return pendingCheck;
}

export async function checkAndInstallUpdate() {
  try {
    const info = await getUpdateInfo();

    // 更新关于页面的版本显示
    const verDisplay = document.getElementById("current-version-display");
    if (verDisplay) {
      verDisplay.textContent = `v${info.current_ver}`;
    }

    if (info.error) {
      console.error("检查更新出错:", info.error);
      return;
    }

    if (info.has_update) {
      // 检查是否已忽略此版本
      const config = getConfig();
      if (config.ignoredVersion === info.latest_ver) {
        console.log("已忽略版本:", info.latest_ver);
        return;
      }
      await showUpdateModal(info);
    } else {
      console.log("当前已是最新版本");
    }
  } catch (e) {
    console.error(e);
  }
}

export function formatNoUpdateMessage(info) {
  const source = info.metadata_source === "mirror"
    ? "（镜像查询）"
    : info.metadata_source === "web" ? "（网页查询）" : "";
  return `当前已是最新版本 v${info.current_ver || info.latest_ver}${source}`;
}

// 手动检查更新 (按钮触发)
export async function manualCheckUpdate() {
  const btn = document.getElementById("check-update-btn");
  const msgDiv = document.getElementById("update-status-msg");
  const verDisplay = document.getElementById("current-version-display");

  if (!btn) return;

  btn.disabled = true;
  btn.textContent = "检查中...";
  msgDiv.classList.add("hidden");
  msgDiv.className = "update-msg hidden"; // reset classes

  try {
    const info = await getUpdateInfo();

    if (verDisplay) {
      verDisplay.textContent = `v${info.current_ver}`;
    }

    if (info.error) {
      msgDiv.textContent = "检查失败: " + info.error;
      msgDiv.classList.add("error");
      msgDiv.classList.remove("hidden");
    } else if (info.has_update) {
      const version = document.createElement("strong");
      version.textContent = `v${info.latest_ver}`;
      msgDiv.replaceChildren("发现新版本 ", version);
      msgDiv.classList.add("success");
      msgDiv.classList.remove("hidden");

      await showUpdateModal(info);
    } else {
      msgDiv.textContent = formatNoUpdateMessage(info);
      msgDiv.classList.add("success");
      msgDiv.classList.remove("hidden");
    }
  } catch (e) {
    msgDiv.textContent = "发生错误: " + e;
    msgDiv.classList.add("error");
    msgDiv.classList.remove("hidden");
  } finally {
    btn.disabled = false;
    btn.textContent = "检查更新";
  }
}

// 显示更新弹窗
export async function showUpdateModal(info) {
  if (activeUpdate) {
    // 再次检查时恢复原进度，不重复测速或下载。
    if (activeUpdate.downloading) {
      document.getElementById("update-modal").classList.remove("hidden");
    }
    return;
  }
  activeUpdate = { info, downloading: false };
  try {
    await initializeUpdateModal(activeUpdate);
  } catch (error) {
    activeUpdate = null;
    throw error;
  }
}

async function initializeUpdateModal(update) {
  const { info } = update;
  const modal = document.getElementById("update-modal");
  const newVer = document.getElementById("new-version-number");
  const curVer = document.getElementById("current-version-number");
  const notes = document.getElementById("release-notes-content");
  const noteViewButtons = modal.querySelectorAll("[data-update-notes-view]");

  // Custom Dropdown Elements
  const mirrorSelectContainer = document.getElementById(
    "mirror-select-container"
  );
  const mirrorSelectedDisplay = document.getElementById(
    "mirror-selected-display"
  );
  const mirrorOptionsList = document.getElementById("mirror-options-list");
  const mirrorSelectValue = document.getElementById("mirror-select-value");
  const refreshBtn = document.getElementById("refresh-mirrors-btn");

  const customInput = document.getElementById("custom-mirror-input");
  const confirmBtn = document.getElementById("confirm-update-btn");
  const cancelBtn = document.getElementById("cancel-update-btn");
  const closeBtn = document.getElementById("close-update-modal-btn");
  const progressContainer = document.getElementById(
    "update-progress-container"
  );
  const progressFill = document.getElementById("update-progress-fill");
  const progressText = document.getElementById("update-progress-text");
  const modalFooter = document.getElementById("update-modal-footer");
  const ignoreBtn = document.getElementById("ignore-update-btn");

  newVer.textContent = info.latest_ver;
  curVer.textContent = info.current_ver;
  const sourceInfo = document.getElementById("update-source-info");
  const source = info.metadata_source === "mirror"
    ? "版本和日志来自第三方镜像。"
    : info.metadata_source === "web"
      ? "版本号来自发布页跳转。"
      : "版本信息来自 GitHub。";
  sourceInfo.classList.toggle("unverified", !info.has_official_digest);
  sourceInfo.textContent = source + (info.has_official_digest
    ? "安装前将按官方 SHA-256 校验更新包。"
    : "暂无官方 SHA-256，若重试失败将跳过校验。请使用可信下载源。");

  const releaseNote = info.release_note || "暂无更新日志";
  setReleaseNotesView(notes, noteViewButtons, releaseNote, "category");

  noteViewButtons.forEach((button) => {
    button.onclick = () => {
      setReleaseNotesView(
        notes,
        noteViewButtons,
        releaseNote,
        button.dataset.updateNotesView || "category"
      );
    };
  });

  // Move dropdown to body to avoid overflow/z-index issues
  document.body.appendChild(mirrorOptionsList);

  // Toggle dropdown
  const toggleDropdown = (e) => {
    e.stopPropagation(); // Prevent document click
    if (e.target.closest(".selected-option")) {
      if (mirrorOptionsList.classList.contains("hidden")) {
        // Opening - Calculate fixed position
        const rect = mirrorSelectContainer.getBoundingClientRect();
        // 列表为 fixed 定位，需限制高度并选择展开方向，否则靠近视口底部时后几项被裁掉
        const spaceBelow = window.innerHeight - rect.bottom - 8;
        const spaceAbove = rect.top - 8;
        const openUpward = spaceBelow < 180 && spaceAbove > spaceBelow;
        const available = Math.max(120, Math.min(250, openUpward ? spaceAbove : spaceBelow));

        mirrorOptionsList.style.left = rect.left + "px";
        mirrorOptionsList.style.width = rect.width + "px";
        mirrorOptionsList.style.maxHeight = available + "px";
        if (openUpward) {
          mirrorOptionsList.style.top = "auto";
          mirrorOptionsList.style.bottom = window.innerHeight - rect.top + 4 + "px";
        } else {
          mirrorOptionsList.style.bottom = "auto";
          mirrorOptionsList.style.top = rect.bottom + 4 + "px";
        }
        mirrorOptionsList.classList.remove("hidden");
      } else {
        mirrorOptionsList.classList.add("hidden");
      }
    }
  };

  // Use addEventListener instead of onclick assignment
  mirrorSelectContainer.addEventListener("click", toggleDropdown);

  // Close when clicking outside
  const clickOutsideHandler = (e) => {
    // Check if the click is outside the dropdown list AND the container
    if (
      !mirrorSelectContainer.contains(e.target) &&
      !mirrorOptionsList.contains(e.target)
    ) {
      mirrorOptionsList.classList.add("hidden");
    }
  };

  // Close on scroll or resize
  const closeDropdown = (e) => {
    // scroll 事件在捕获阶段会先经过 window，若不排除列表自身，列表内滚动会立刻把它自己关掉
    if (e && e.target instanceof Node && mirrorOptionsList.contains(e.target)) {
      return;
    }
    mirrorOptionsList.classList.add("hidden");
  };

  document.addEventListener("click", clickOutsideHandler);
  window.addEventListener("resize", closeDropdown);
  // Capture scroll events to handle scrolling in modal or any parent
  window.addEventListener("scroll", closeDropdown, true);

  let cancelLatencyListener = null;
  let userInteracted = false;
  let currentBestLatency = Infinity;

  const setSelected = (url, option) => {
    mirrorSelectValue.value = url;
    const content = option.cloneNode(true);
    content.className = "selected-content";
    const arrow = document.createElement("span");
    arrow.className = "select-arrow";
    arrow.textContent = "▼";
    mirrorSelectedDisplay.replaceChildren(content, arrow);
    customInput.classList.toggle("hidden", url !== "custom");
  };

  const addOption = (url, label, testLatency) => {
    const option = document.createElement("div");
    option.className = "custom-option";
    const name = document.createElement("span");
    name.className = "mirror-url";
    name.title = label;
    name.textContent = label;
    option.appendChild(name);
    if (testLatency) {
      const tag = document.createElement("span");
      tag.className = "latency-tag unknown";
      tag.textContent = "测试中";
      option.appendChild(tag);
    }
    option.onclick = () => {
      userInteracted = true;
      setSelected(url, option);
      mirrorOptionsList.classList.add("hidden");
    };
    mirrorOptionsList.appendChild(option);
    return option;
  };

  let mirrors;
  try {
    mirrors = await GetMirrorsInitial();
  } catch (e) {
    console.error("Failed to load mirrors:", e);
  }

  // 按后端给出的顺序创建一次。测速只更新标签和当前选择。
  mirrorOptionsList.replaceChildren();
  const options = new Map();
  for (const { url } of mirrors || []) {
    options.set(url, addOption(url, url || "GitHub 直连", true));
  }
  setSelected("", options.get("") || addOption("", "GitHub 直连", false));
  addOption("custom", "自定义镜像源...", false);

  if (options.size) {
    cancelLatencyListener = EventsOn("mirror_latency_result", ({ url, latency }) => {
      const option = options.get(url);
      if (!option) return;

      const tag = option.querySelector(".latency-tag");
      const status = latency < 0 || latency >= 500
        ? "bad"
        : latency < 200 ? "good" : "medium";
      tag.className = `latency-tag ${status}`;
      tag.textContent = latency < 0 ? "超时" : `${latency}ms`;

      const fastest = !userInteracted && latency >= 0 && latency < currentBestLatency;
      if (fastest) currentBestLatency = latency;
      if (fastest || mirrorSelectValue.value === url) setSelected(url, option);
    });

    // 先监听再测速，首次预热以减少回源耗时的影响。
    TestMirrorsLatency(true);
  }

  // Refresh Handler
  const refreshHandler = () => {
    userInteracted = false;
    currentBestLatency = Infinity;

    const tags = mirrorOptionsList.querySelectorAll(".latency-tag");
    tags.forEach((tag) => {
      tag.className = "latency-tag unknown";
      tag.textContent = "测试中";
    });

    const displayTag = mirrorSelectedDisplay.querySelector(".latency-tag");
    if (displayTag) {
      displayTag.className = "latency-tag unknown";
      displayTag.textContent = "测试中";
    }

    // 目标已被首次检测预热过，单次测量即可
    TestMirrorsLatency(false);
  };

  if (refreshBtn) {
    refreshBtn.addEventListener("click", refreshHandler);
  }

  // 重置状态
  customInput.value = "";
  progressContainer.classList.add("hidden");
  modalFooter.classList.remove("hidden");
  confirmBtn.disabled = false;
  confirmBtn.textContent = "立即更新";

  let backgroundNotified = false;

  // 清理函数
  const cleanup = () => {
    document.removeEventListener("click", clickOutsideHandler);
    mirrorSelectContainer.removeEventListener("click", toggleDropdown);
    window.removeEventListener("resize", closeDropdown);
    window.removeEventListener("scroll", closeDropdown, true);

    if (refreshBtn) {
      refreshBtn.removeEventListener("click", refreshHandler);
    }

    if (cancelLatencyListener) {
      cancelLatencyListener();
      cancelLatencyListener = null;
    }

    // Put mirrorOptionsList back to container to avoid DOM detaching issues on next open
    if (document.body.contains(mirrorOptionsList)) {
      mirrorSelectContainer.appendChild(mirrorOptionsList);
    }
    mirrorOptionsList.classList.add("hidden");

    modal.classList.add("hidden");
    activeUpdate = null;
  };

  // 不再提醒
  ignoreBtn.onclick = () => {
    const config = getConfig();
    config.ignoredVersion = info.latest_ver;
    saveConfig(config);
    console.log("已设置忽略版本:", info.latest_ver);
    cleanup();
  };

  // 确认更新
  confirmBtn.onclick = async () => {
    if (update.downloading || modal.classList.contains("hidden")) return;
    let mirror = mirrorSelectValue.value;
    if (mirror === "custom") {
      mirror = customInput.value.trim();
      if (!mirror) {
        showMessageModal("提示", "请输入自定义镜像地址");
        return;
      }
    }

    // 切换到进度条模式
    update.downloading = true;
    backgroundNotified = false;
    confirmBtn.disabled = true;
    modalFooter.classList.add("hidden");
    progressContainer.classList.remove("hidden");
    progressFill.style.width = "0%";
    progressText.textContent = "0%";

    let cancelProgress;
    try {
      cancelProgress = EventsOn("update_progress", (percent) => {
        progressFill.style.width = percent + "%";
        progressText.textContent = percent + "%";
      });
      await performUpdate(mirror);
    } finally {
      update.downloading = false;
      cancelProgress?.();
      confirmBtn.disabled = false;
      modalFooter.classList.remove("hidden");
      progressContainer.classList.add("hidden");
      if (modal.classList.contains("hidden")) cleanup();
    }
  };

  // 关闭弹窗
  cancelBtn.onclick = cleanup;
  closeBtn.onclick = () => {
    if (!update.downloading) return cleanup();
    // 隐藏时保留任务和进度监听，下载结束后再清理。
    closeDropdown();
    modal.classList.add("hidden");
    if (!backgroundNotified) {
      backgroundNotified = true;
      showInfo("更新后台下载中");
    }
  };

  modal.classList.remove("hidden");
  modal.querySelector(".modal-body").scrollTop = 0;
  notes.scrollTop = 0;
}

// 显示通用消息弹窗
export function showMessageModal(title, message, onConfirm) {
  const modal = document.getElementById("message-modal");
  const titleEl = document.getElementById("message-modal-title");
  const contentEl = document.getElementById("message-modal-content");
  const confirmBtn = document.getElementById("message-modal-confirm-btn");
  const closeBtn = document.getElementById("close-message-modal-btn");

  titleEl.textContent = title;
  contentEl.textContent = message;

  const closeModal = () => {
    modal.classList.add("hidden");
    if (onConfirm) onConfirm();
  };

  confirmBtn.onclick = closeModal;
  closeBtn.onclick = () => modal.classList.add("hidden"); // 关闭按钮不触发回调

  modal.classList.remove("hidden");
}

// 执行更新逻辑
export async function performUpdate(mirrorUrl) {
  // 显示全局加载提示
  const btn = document.getElementById("refresh-btn");
  if (btn) btn.textContent = "正在更新...";

  // 也可以在关于页面显示状态
  const updateBtn = document.getElementById("check-update-btn");
  if (updateBtn) {
    updateBtn.disabled = true;
    updateBtn.textContent = "正在下载...";
  }

  // 调用后端 DoUpdate，传入镜像地址
  let result;
  try {
    result = await DoUpdate(mirrorUrl || "");
  } catch (error) {
    result = `更新请求失败，${error?.message || error}`;
  }

  if (result === "success") {
    // 清除忽略版本设置，以便下次更新提醒
    const config = getConfig();
    config.ignoredVersion = "";
    saveConfig(config);

    showMessageModal("更新成功", "程序将自动重启以应用更新。", async () => {
      try {
        // 尝试调用重启方法
        if (typeof RestartApplication === "function") {
          await RestartApplication();
        } else {
          // 兼容旧版本或未生成绑定的情况
          window.runtime.Quit();
        }
      } catch (e) {
        console.error("重启失败:", e);
        window.runtime.Quit();
      }
    });
  } else {
    showMessageModal("更新失败", result);
    if (btn) btn.textContent = "刷新";
    if (updateBtn) {
      updateBtn.disabled = false;
      updateBtn.textContent = "检查更新";
    }
  }
}
