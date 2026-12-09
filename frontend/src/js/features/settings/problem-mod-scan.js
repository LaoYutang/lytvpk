import {
  GetProblemModScanSession,
  LaunchL4D2ForProblemScan,
  RestoreProblemModScan,
  StartProblemModScan,
  StartProblemModScanWithFixed,
  SubmitProblemModScanResult,
  ToggleVPKFile,
} from "../../../../wailsjs/go/app/App";
import { showError, showNotification } from "../../core/toast.js";
import { refreshFilesKeepFilter } from "../file-list/filters.js";
import { appState } from "../state.js";

let activeSession = null;

export async function initProblemModScanAutoRestore() {
  try {
    const session = await GetProblemModScanSession();
    if (session?.active) {
      renderActiveSession(session, { resumed: true });
    }
  } catch (error) {
    console.warn("恢复问题 Mod 查找会话失败:", error);
  }
}

export async function openProblemModScanIntro() {
  try {
    const session = await GetProblemModScanSession();
    if (session?.active) {
      renderActiveSession(session);
      return;
    }
  } catch (error) {
    console.warn("读取问题 Mod 查找会话失败:", error);
  }

  activeSession = null;
  const modal = getModal();
  setModalMode("intro");
  setTitle("问题 Mod 查找");

  getBody().innerHTML = `
    <div class="problem-scan-intro">
      <div class="problem-scan-hero">
        <div class="problem-scan-hero-icon" aria-hidden="true">${boltIcon()}</div>
        <div>
          <h3>用二分法缩小问题 Mod 范围</h3>
          <p>工具会记录当前启用列表，每轮启用对应的测试组，根据你在游戏里的验证结果缩小候选范围。</p>
        </div>
      </div>
      <div class="problem-scan-note-grid">
        <section class="problem-scan-note">
          <span class="problem-scan-note-icon">${checkIcon()}</span>
          <div>
            <h4>适合的情况</h4>
            <p>单个根目录 Mod 导致客户端崩溃、贴图异常、数据混乱或其他可复现问题。</p>
          </div>
        </section>
        <section class="problem-scan-note">
          <span class="problem-scan-note-icon">${folderIcon()}</span>
          <div>
            <h4>参与范围</h4>
            <p>只处理 addons 根目录中当前已启用的 VPK；创意工坊目录和 disabled 目录中的文件不会参与。</p>
          </div>
        </section>
        <section class="problem-scan-note">
          <span class="problem-scan-note-icon">${alertIcon()}</span>
          <div>
            <h4>结果边界</h4>
            <p>多个 Mod 组合冲突、随机复现、服务器脚本或游戏本体问题可能无法准确定位。</p>
          </div>
        </section>
        <section class="problem-scan-note">
          <span class="problem-scan-note-icon">${lockIcon()}</span>
          <div>
            <h4>查找期间</h4>
            <p>开始后弹框不能直接关闭。退出查找模式会先恢复开始前的启用列表，避免误改你的 Mod 状态。</p>
          </div>
        </section>
      </div>
      <div class="problem-scan-warning">
        每轮切换 Mod 前请确认游戏已关闭；切换完成后再启动游戏验证。
      </div>
    </div>
  `;

  getFooter().innerHTML = `
    <button type="button" class="btn btn-secondary" id="problem-scan-intro-cancel">稍后再说</button>
    <button type="button" class="btn btn-primary" id="problem-scan-start">开始查找</button>
  `;

  const { names, entry, button } = createFixedModPicker();
  getBody().querySelector(".problem-scan-warning").before(entry);
  document.getElementById("problem-scan-intro-cancel").addEventListener("click", hideModal);
  document.getElementById("problem-scan-start").addEventListener("click", () => {
    startProblemScan([...names], button);
  });
  modal.classList.remove("hidden");
}

function createFixedModPicker() {
  const mods = appState.allVpkFiles
    .filter((file) => file.enabled && file.location === "root")
    .sort((a, b) => displayName(a).localeCompare(displayName(b), "zh-CN", { numeric: true }));
  const names = new Set();
  const entry = scanElement("div", "problem-scan-fixed-entry");
  const copy = scanElement("div", "problem-scan-fixed-entry-copy");
  copy.append(
    scanElement("strong", "", "固定启用 Mod"),
    scanElement("p", "", mods.length
      ? "第一轮先验证固定组，选择仅在本次查找生效。"
      : "当前没有可固定的已启用根目录 Mod。"),
  );

  const actions = scanElement("div", "problem-scan-fixed-entry-actions");
  const count = scanElement("span", "problem-scan-fixed-count", "已固定 0 个");
  count.setAttribute("aria-live", "polite");
  const button = scanElement("button", "btn btn-outline", "选择 Mod");
  button.type = "button";
  button.id = "problem-scan-open-fixed-picker";
  button.disabled = mods.length === 0;
  button.addEventListener("click", () => {
    openFixedModPicker(mods, names, button, () => {
      count.textContent = `已固定 ${names.size} 个`;
    });
  });
  actions.append(count, button);
  entry.append(copy, actions);
  return { names, entry, button };
}

function openFixedModPicker(mods, names, trigger, onConfirm) {
  const draft = new Set(names);
  const dialog = scanElement("dialog", "problem-scan-fixed-dialog");
  const header = scanElement("header", "problem-scan-fixed-dialog-header");
  const title = scanElement("h2", "", "选择固定启用的 Mod");
  title.id = "problem-scan-fixed-dialog-title";
  dialog.setAttribute("aria-labelledby", title.id);
  header.append(title);

  const searchBar = scanElement("div", "problem-scan-fixed-search");
  const search = scanElement("input", "problem-scan-fixed-query");
  search.type = "search";
  search.autocomplete = "off";
  search.spellcheck = false;
  search.placeholder = "搜索 Mod 名称或文件名";
  search.setAttribute("aria-label", search.placeholder);
  searchBar.append(search);

  const list = scanElement("div", "problem-scan-fixed-options");
  const empty = scanElement("p", "problem-scan-empty-list", "没有匹配的 Mod");
  empty.setAttribute("role", "status");
  empty.hidden = true;

  const footer = scanElement("footer", "problem-scan-fixed-dialog-footer");
  const selectedCount = scanElement("span", "problem-scan-fixed-draft-count");
  selectedCount.setAttribute("aria-live", "polite");
  const updateCount = () => {
    selectedCount.textContent = `已选 ${draft.size} 个`;
  };
  updateCount();

  const actions = scanElement("div", "problem-scan-fixed-dialog-actions");
  const cancel = scanElement("button", "btn btn-secondary", "取消");
  cancel.type = "button";
  cancel.id = "problem-scan-fixed-cancel";
  cancel.addEventListener("click", () => dialog.close());
  const confirm = scanElement("button", "btn btn-primary", "确认选择");
  confirm.type = "button";
  confirm.id = "problem-scan-fixed-confirm";
  confirm.addEventListener("click", () => {
    names.clear();
    draft.forEach((name) => names.add(name));
    onConfirm();
    dialog.close();
  });
  actions.append(cancel, confirm);
  footer.append(selectedCount, actions);

  const rows = mods.map((file) => {
    const row = scanElement("label", "problem-scan-fixed-option");
    const checkbox = document.createElement("input");
    checkbox.type = "checkbox";
    checkbox.value = file.name;
    checkbox.checked = draft.has(file.name);
    checkbox.addEventListener("change", () => {
      if (checkbox.checked) draft.add(file.name);
      else draft.delete(file.name);
      updateCount();
    });
    row.append(checkbox, createModName(file));
    list.append(row);
    return { row, searchableText: `${displayName(file)}\n${file.name}`.toLowerCase() };
  });
  list.append(empty);
  search.addEventListener("input", () => {
    const query = search.value.trim().toLowerCase();
    let hasResults = false;
    for (const { row, searchableText } of rows) {
      const matches = searchableText.includes(query);
      row.hidden = !matches;
      hasResults ||= matches;
    }
    empty.hidden = hasResults;
    list.scrollTop = 0;
  });

  dialog.append(header, searchBar, list, footer);
  dialog.addEventListener("close", () => {
    dialog.remove();
    trigger.focus();
  }, { once: true });
  trigger.closest(".problem-scan-fixed-entry").append(dialog);
  dialog.showModal();
  search.focus();
}

async function startProblemScan(fixedNames, pickerButton) {
  const startBtn = document.getElementById("problem-scan-start");
  const cancelBtn = document.getElementById("problem-scan-intro-cancel");
  setButtonPending(startBtn, "正在准备...");
  cancelBtn.disabled = true;
  const pickerWasDisabled = pickerButton.disabled;
  pickerButton.disabled = true;
  try {
    const session = fixedNames.length
      ? await StartProblemModScanWithFixed(fixedNames)
      : await StartProblemModScan();
    await safeRefreshFiles();
    renderSession(session);
  } catch (error) {
    showError("开始查找失败: " + error);
    setButtonReady(startBtn, "开始查找");
    cancelBtn.disabled = false;
    pickerButton.disabled = pickerWasDisabled;
  }
}

function renderSession(session) {
  if (session.active) {
    renderActiveSession(session);
  } else if (session.fixedMods?.length) {
    renderFixedResult(session);
  } else {
    renderFoundSession(session);
  }
}

function renderActiveSession(session, options = {}) {
  activeSession = session;
  const modal = getModal();
  const candidateCount = session.currentCandidates?.length || 0;
  const appliedDisabled = getAppliedDisabled(session);
  const disabledCount = appliedDisabled.length;
  const fixedCount = session.fixedMods?.length || 0;

  setModalMode("active");
  setTitle(options.resumed ? "继续问题 Mod 查找" : "问题 Mod 查找中");
  getBody().innerHTML = `
    <div class="problem-scan-active">
      <div class="problem-scan-progress">
        <div class="problem-scan-stat">
          <span>当前轮次</span>
          <strong>${session.round || 1}</strong>
        </div>
        <div class="problem-scan-stat">
          <span>候选 Mod</span>
          <strong>${candidateCount}</strong>
        </div>
        <div class="problem-scan-stat">
          <span>当前已禁用</span>
          <strong>${disabledCount}</strong>
        </div>
      </div>
      <div class="problem-scan-round-card">
        <div class="problem-scan-round-title">
          <div>
            <h3>当前测试列表</h3>
            <p id="problem-scan-list-desc"></p>
          </div>
          <button type="button" class="btn btn-small btn-outline problem-scan-toggle-list" id="problem-scan-toggle-candidates">
            显示全部候选
          </button>
        </div>
        <div class="problem-scan-candidate-list" id="problem-scan-candidate-list">
        </div>
      </div>
      <div class="problem-scan-actions">
        <button type="button" class="btn btn-primary" id="problem-scan-launch">${playIcon()}<span>启动 L4D2 验证</span></button>
        <button type="button" class="btn btn-outline" id="problem-scan-tested">我已完成验证</button>
      </div>
      <div class="problem-scan-feedback hidden" id="problem-scan-feedback">
        <label class="problem-scan-closed-check">
          <input type="checkbox" id="problem-scan-game-closed">
          <span>我确认 Left 4 Dead 2 已关闭，可以继续切换 Mod 状态</span>
        </label>
        <div class="problem-scan-result-actions">
          <button type="button" class="btn btn-primary problem-scan-result-btn" data-result="still_exists" disabled>问题还在</button>
          <button type="button" class="btn btn-success problem-scan-result-btn" data-result="gone" disabled>问题不见了</button>
          <button type="button" class="btn btn-secondary" id="problem-scan-exit" disabled>退出查找模式</button>
        </div>
      </div>
    </div>
  `;
  getFooter().innerHTML = `<div class="problem-scan-footer-hint">查找模式进行中，弹框会保持打开以保护当前排查状态。</div>`;

  document.getElementById("problem-scan-launch")?.addEventListener("click", launchProblemScanGame);
  document.getElementById("problem-scan-tested")?.addEventListener("click", showProblemScanFeedback);
  const candidateToggle = document.getElementById("problem-scan-toggle-candidates");
  candidateToggle.addEventListener("click", () => {
    renderRoundCandidates(session, candidateToggle.dataset.showingAll !== "true");
  });
  renderRoundCandidates(session, false);
  if (fixedCount) {
    const progress = getBody().querySelector(".problem-scan-progress");
    const fixedStat = scanElement("div", "problem-scan-stat");
    fixedStat.append(scanElement("span", "", "已固定"), scanElement("strong", "", String(fixedCount)));
    progress.classList.add("has-fixed-mods");
    progress.append(fixedStat);
    renderFixedRoundDetails(session.phase);
  }
  document.getElementById("problem-scan-game-closed")?.addEventListener("change", syncProblemScanFeedbackButtons);
  document.querySelectorAll(".problem-scan-result-btn").forEach((button) => {
    button.addEventListener("click", () => submitProblemScanResult(button.dataset.result, button));
  });
  document.getElementById("problem-scan-exit")?.addEventListener("click", exitProblemScan);

  modal.classList.remove("hidden");
  if (options.resumed) {
    showNotification("已恢复未完成的问题 Mod 查找", "info");
  }
}

function renderFixedRoundDetails(phase) {
  const title = getBody().querySelector(".problem-scan-round-title h3");
  const guidance = scanElement("p", "problem-scan-round-guidance");
  switch (phase) {
    case "fixed_baseline":
      title.textContent = "先验证固定组";
      guidance.textContent = "本轮只启用固定组。确认问题消失后才会继续查找。";
      break;
    case "candidate_alone":
      title.textContent = "验证候选单独运行";
      guidance.textContent = "本轮暂时关闭固定组，只启用该候选。请用相同的步骤验证。";
      break;
    default:
      title.textContent = "验证候选组";
      guidance.textContent = "本轮保留固定组，并启用当前测试的候选。";
      break;
  }
  title.after(guidance);
}

function renderFixedResult(session) {
  activeSession = null;
  const titles = {
    fixed_problem: "请先检查固定组",
    inconclusive: "未定位到单个问题 Mod",
    individual: "候选单独启用时复现",
    fixed_conflict: "候选与固定组共同启用时复现",
  };
  const title = titles[session.finding] || titles[session.status] || "问题 Mod 查找完成";
  setModalMode("found");
  setTitle(title);
  const body = scanElement("div", "problem-scan-found");
  if (session.suspiciousMod) {
    const mod = session.suspiciousMod;
    body.append(scanElement("h3", "", displayName(mod)));
    if (mod.name !== displayName(mod)) {
      body.append(scanElement("p", "problem-scan-found-path", mod.name));
    }
  }
  body.append(
    scanElement("p", "", session.message || title),
    scanElement("p", "", "已恢复查找开始前的启用列表。"),
  );
  getBody().replaceChildren(body);
  renderFoundFooter();
  document.getElementById("problem-scan-finish").addEventListener("click", hideModal);
  getModal().classList.remove("hidden");
}

function renderFoundSession(session) {
  activeSession = null;
  const suspect = session.suspiciousMod;
  setModalMode("found");
  setTitle("已找到可疑 Mod");
  getBody().innerHTML = `
    <div class="problem-scan-found">
      <div class="problem-scan-found-icon">${checkIcon()}</div>
      <h3>${suspect ? escapeHtml(displayName(suspect)) : "已缩小到最后一个候选"}</h3>
      ${suspect ? `<p class="problem-scan-found-path">${escapeHtml(suspect.name)}</p>` : ""}
      <p>已恢复查找开始前的启用列表。这个结果基于单个 Mod 导致问题的假设；如果问题仍不稳定，可能是组合冲突或非 Mod 原因。</p>
    </div>
  `;
  renderFoundFooter(suspect);
  document.getElementById("problem-scan-finish")?.addEventListener("click", hideModal);
  document.getElementById("problem-scan-disable-suspect")?.addEventListener("click", (event) => {
    disableSuspiciousMod(suspect, event.currentTarget);
  });
  getModal().classList.remove("hidden");
}

function renderFoundFooter(suspect) {
  const footer = getFooter();
  footer.replaceChildren();

  if (suspect?.path) {
    const disableBtn = document.createElement("button");
    disableBtn.type = "button";
    disableBtn.className = "btn btn-danger";
    disableBtn.id = "problem-scan-disable-suspect";
    disableBtn.textContent = "禁用问题 Mod";
    footer.appendChild(disableBtn);
  }

  const finishBtn = document.createElement("button");
  finishBtn.type = "button";
  finishBtn.className = "btn btn-primary";
  finishBtn.id = "problem-scan-finish";
  finishBtn.textContent = "完成";
  footer.appendChild(finishBtn);
}

function renderRoundCandidates(session, showingAll) {
  const list = document.getElementById("problem-scan-candidate-list");
  const button = document.getElementById("problem-scan-toggle-candidates");
  const desc = document.getElementById("problem-scan-list-desc");
  const fixedMods = session.fixedMods || [];
  const enabledMods = session.currentEnabled || [];
  const enabledNames = new Set(enabledMods.map((item) => item.name));
  const fixedNames = new Set(fixedMods.map((item) => item.name));
  const items = showingAll ? [...fixedMods, ...(session.currentCandidates || [])] : enabledMods;

  button.dataset.showingAll = String(showingAll);
  button.textContent = showingAll ? "只看当前启用" : "显示全部候选";
  desc.textContent = showingAll
    ? "显示当前的候选及启用状态，已排除的其他 Mod 本轮保持禁用。"
    : "仅显示本轮在 addons 根目录启用的 Mod。";

  if (!items.length) {
    list.replaceChildren(scanElement("div", "problem-scan-empty-list", "当前没有可显示的 Mod"));
    return;
  }
  const rows = document.createDocumentFragment();
  for (const item of items) {
    rows.append(createRoundModRow(item, enabledNames.has(item.name), fixedNames.has(item.name)));
  }
  list.replaceChildren(rows);
}

function createRoundModRow(item, enabled, fixed) {
  const row = scanElement("div", "problem-scan-candidate");
  row.classList.toggle("is-disabled-round", !enabled);
  const meta = scanElement("div", "problem-scan-candidate-meta");
  const tags = [item.primaryTag, ...(item.secondaryTags || [])].filter(Boolean).slice(0, 4);
  for (const tag of tags) meta.append(scanElement("span", "", tag));
  if (fixed) meta.append(scanElement("span", "", "固定组"));
  meta.append(scanElement("strong", "", enabled ? "当前启用测试" : "本轮禁用测试"));
  row.append(createModName(item), meta);
  return row;
}

function createModName(item) {
  const label = scanElement("span", "problem-scan-candidate-main");
  const name = displayName(item);
  label.append(scanElement("span", "problem-scan-candidate-name", name));
  if (item.name !== name) {
    label.append(scanElement("span", "problem-scan-candidate-file", item.name));
  }
  return label;
}

function scanElement(tag, className = "", text = "") {
  const element = document.createElement(tag);
  if (className) element.className = className;
  element.textContent = text;
  return element;
}

async function launchProblemScanGame() {
  try {
    await LaunchL4D2ForProblemScan();
    showNotification("正在启动 Left 4 Dead 2...", "success");
  } catch (error) {
    showError("启动游戏失败: " + error);
  }
}

function showProblemScanFeedback() {
  document.querySelector(".problem-scan-active")?.classList.add("is-feedback-open");
  const feedback = document.getElementById("problem-scan-feedback");
  feedback?.classList.remove("hidden");
  document.getElementById("problem-scan-tested")?.setAttribute("disabled", "true");
}

function syncProblemScanFeedbackButtons() {
  const checkbox = document.getElementById("problem-scan-game-closed");
  const disabled = !checkbox?.checked || checkbox.disabled;
  document.querySelectorAll(".problem-scan-result-btn, #problem-scan-exit").forEach((button) => {
    button.disabled = disabled;
  });
}

async function submitProblemScanResult(result, button) {
  if (!activeSession) return;
  document.getElementById("problem-scan-game-closed").disabled = true;
  syncProblemScanFeedbackButtons();
  setButtonPending(button, "处理中...");
  try {
    const session = await SubmitProblemModScanResult(result);
    await safeRefreshFiles();
    renderSession(session);
  } catch (error) {
    showError("提交结果失败: " + error);
    renderActiveSession(activeSession);
  }
}

async function disableSuspiciousMod(suspect, button) {
  if (!suspect?.path) {
    showError("找不到问题 Mod 文件路径，请刷新后手动禁用");
    return;
  }

  setButtonPending(button, "正在禁用...");
  try {
    await ToggleVPKFile(suspect.path);
    await safeRefreshFiles();

    if (button) {
      button.classList.remove("btn-danger");
      button.classList.add("btn-secondary");
      button.textContent = "已禁用问题 Mod";
      button.disabled = true;
    }

    const foundBody = document.querySelector(".problem-scan-found");
    if (foundBody && !foundBody.querySelector(".problem-scan-found-status")) {
      const status = document.createElement("p");
      status.className = "problem-scan-found-status";
      status.textContent = "该 Mod 已移动到 disabled 目录。";
      foundBody.appendChild(status);
    }

    showNotification("已禁用问题 Mod", "success");
  } catch (error) {
    showError("禁用问题 Mod 失败: " + error);
    setButtonReady(button, "禁用问题 Mod");
  }
}

async function exitProblemScan() {
  const exitBtn = document.getElementById("problem-scan-exit");
  const checkbox = document.getElementById("problem-scan-game-closed");
  checkbox.disabled = true;
  syncProblemScanFeedbackButtons();
  setButtonPending(exitBtn, "正在恢复...");
  try {
    await RestoreProblemModScan();
    await safeRefreshFiles();
    hideModal();
    showNotification("已退出查找模式，并恢复开始前的启用列表", "success");
  } catch (error) {
    showError("退出查找失败: " + error);
    setButtonReady(exitBtn, "退出查找模式");
    checkbox.disabled = false;
    syncProblemScanFeedbackButtons();
  }
}

async function safeRefreshFiles() {
  try {
    await refreshFilesKeepFilter();
  } catch (error) {
    console.warn("刷新文件列表失败:", error);
  }
}

function getModal() {
  return document.getElementById("problem-scan-modal");
}

function getBody() {
  return document.getElementById("problem-scan-body");
}

function getFooter() {
  return document.getElementById("problem-scan-footer");
}

function setTitle(title) {
  const titleEl = document.getElementById("problem-scan-title");
  if (titleEl) titleEl.textContent = title;
}

function setModalMode(mode) {
  const modal = getModal();
  modal.dataset.mode = mode;
  modal.classList.toggle("problem-scan-locked", mode === "active");
}

function hideModal() {
  getModal()?.classList.add("hidden");
}

function setButtonPending(button, label) {
  if (!button) return;
  button.disabled = true;
  button.dataset.originalText = button.textContent;
  button.replaceChildren(scanElement("span", "btn-spinner"), label);
}

function setButtonReady(button, label) {
  if (!button) return;
  button.disabled = false;
  button.textContent = label || button.dataset.originalText || "确定";
}

function displayName(item) {
  return item?.title && item.title !== item.name ? item.title : item?.name || "未知 Mod";
}

function getAppliedDisabled(session) {
  if (Array.isArray(session?.appliedDisabled) && session.appliedDisabled.length > 0) {
    return session.appliedDisabled;
  }
  return session?.currentDisabled || [];
}

function escapeHtml(value) {
  return String(value ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#039;");
}

function boltIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2 4 14h7l-1 8 10-12h-7l1-8z"/></svg>`;
}

function checkIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>`;
}

function folderIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M3 7h7l2 2h9v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7z"/></svg>`;
}

function alertIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M12 9v4"/><path d="M12 17h.01"/><path d="M10.3 3.6 2.5 18a2 2 0 0 0 1.8 3h15.4a2 2 0 0 0 1.8-3L13.7 3.6a2 2 0 0 0-3.4 0z"/></svg>`;
}

function lockIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/></svg>`;
}

function playIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polygon points="5 3 19 12 5 21 5 3"/></svg>`;
}
