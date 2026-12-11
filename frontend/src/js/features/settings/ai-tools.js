import { GetMCPStatus, RevokeMCPToken, RotateMCPToken, SetMCPSettings } from "../../../../wailsjs/go/app/App.js";
import { ClipboardSetText } from "../../../../wailsjs/runtime/runtime.js";
import { showConfirmModal } from "../modals/confirm.js";

const DEFAULT_PORT = 19528;
let pendingOperation = Promise.resolve();
let disposePanel;

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function button(text, id, className = "btn btn-outline btn-small") {
  const node = element("button", className, text);
  node.type = "button";
  if (id) node.id = id;
  return node;
}

function permissionCard(id, title, description) {
  const card = element("div", "settings-mcp-permission");
  const label = element("label", "settings-mcp-permission-option");
  const checkbox = element("input", "file-checkbox");
  checkbox.type = "checkbox";
  checkbox.id = "settings-mcp-" + id + "-access";
  const info = element("span", "settings-mcp-permission-info");
  const heading = element("strong", "", title);
  heading.id = "settings-mcp-" + id + "-title";
  const details = element("span", "setting-row-desc", description);
  details.id = "settings-mcp-" + id + "-description";
  checkbox.setAttribute("aria-labelledby", heading.id);
  checkbox.setAttribute("aria-describedby", details.id);
  info.append(heading, details);
  label.append(checkbox, info);
  card.append(label);
  return { card, checkbox };
}

function configurationPrompt(url, token) {
  return [
    "请添加名为 LytVPK 的 MCP 服务器。",
    "传输方式使用 Streamable HTTP。",
    "连接地址 " + url,
    "请求头 Authorization: Bearer " + token,
    "仅把令牌写入客户端本机配置或密钥存储。不要回显令牌、记录到日志，或将令牌发送到上述本机端点之外。",
    "",
    "如果服务尚未启用，请让我在 LytVPK 的设置 → AI 工具中开启 MCP 服务。创意工坊访问、MOD 下载和本地 MOD 权限按需开启。",
    "连接后调用 tools/list。开启创意工坊访问时，核对 workshop_list_filters、workshop_search、workshop_get_item 和 workshop_get_images。",
    "开启 MOD 下载时，核对 workshop_resolve、workshop_enqueue_downloads 和 workshop_get_download_status。",
    "开启查看本地 MOD 时，核对 mod_list 和 mod_list_tags。开启修改本地 MOD 时，核对 mod_set_enabled、mod_set_tags 和 mod_rename。",
    "本次配置只汇报连接和工具发现结果。",
    "",
    "处理下载请求时，先用 workshop_resolve 的 items 提交工坊链接或 ID，列出可下载项及不可下载的原因。如果下载可能替换已有 MOD，请先说明涉及哪些条目，并请我确认是否允许替换。",
    "等我在对话中明确确认要下载的条目后，再调用 workshop_enqueue_downloads。提交本批解析返回的 resolve_id 和本批确认下载的 workshop_ids。只将我明确同意替换的已选条目填入 replace_workshop_ids。",
    "用 workshop_get_download_status 的 task_ids 查询指定任务的状态、进度和失败原因。",
    "",
    "修改本地 MOD 前，先通过 mod_list 获取库内 ID，列出具体 MOD 和拟执行的修改。等我在对话中明确确认后，只对确认的 ID 执行修改，并传入 confirmed: true。",
  ].join("\n");
}

export function appendAIToolsPanel(layout, { isCurrentRender, showNotification }) {
  const sidebar = layout.querySelector(".settings-sidebar");
  const track = layout.querySelector(".settings-panels-track");
  if (!sidebar || !track || !isCurrentRender()) return;
  disposePanel?.();

  const nav = button("AI 工具", "", "settings-nav-item");
  nav.dataset.panel = "ai-tools";
  nav.setAttribute("aria-controls", "settings-panel-ai-tools");
  const panel = element("div", "settings-panel");
  panel.id = "settings-panel-ai-tools";
  const card = element("section", "setting-card settings-mcp-card");

  const service = element("div", "settings-mcp-service");
  const serviceInfo = element("div", "setting-row-info");
  const serviceTitle = element("div", "settings-mcp-service-title");
  const heading = element("h2", "", "MCP 服务");
  heading.id = "settings-mcp-heading";
  card.setAttribute("aria-labelledby", heading.id);
  const state = element("span", "settings-mcp-state");
  state.id = "settings-mcp-state";
  state.setAttribute("role", "status");
  serviceTitle.append(heading, state);
  serviceInfo.append(serviceTitle, element("p", "setting-row-desc", "允许同一设备上的 AI 客户端连接 LytVPK。"));

  const enabled = element("input");
  enabled.type = "checkbox";
  enabled.id = "settings-mcp-enabled";
  enabled.setAttribute("role", "switch");
  enabled.setAttribute("aria-label", "启用 MCP 服务");
  const toggle = element("label", "toggle-switch");
  const slider = element("span", "toggle-slider");
  slider.setAttribute("aria-hidden", "true");
  toggle.append(enabled, slider);
  service.append(serviceInfo, toggle);

  const permissions = element("section", "settings-mcp-permissions");
  const permissionsHeading = element("h3", "settings-mcp-section-title", "权限");
  permissionsHeading.id = "settings-mcp-permissions-heading";
  permissions.setAttribute("aria-labelledby", permissionsHeading.id);
  const permissionList = element("div", "settings-mcp-permission-list");
  const permissionControls = Object.entries({
    workshopAccess: permissionCard("workshop", "创意工坊访问", "搜索、筛选和排序公开的 L4D2 工坊内容，查看详情与预览图。"),
    modDownloadAccess: permissionCard("mod-download", "MOD 下载", "解析工坊链接和合集、添加下载任务，查看进度与失败原因。"),
    modReadAccess: permissionCard("mod-read", "查看本地 MOD", "查看已缓存的 MOD 列表、详情和标签。"),
    modWriteAccess: permissionCard("mod-write", "修改本地 MOD", "启用、禁用、改名或编辑本地 MOD 标签。需先开启「查看本地 MOD」。"),
  });
  for (const [, { card: permission }] of permissionControls) permissionList.append(permission);
  permissions.append(permissionsHeading, permissionList);

  const connection = element("section", "settings-mcp-section");
  const connectionHeading = element("h3", "settings-mcp-section-title", "本机连接");
  const portForm = element("form", "settings-mcp-row");
  const portLabel = element("label", "setting-row-label", "监听端口");
  const portInput = element("input", "form-input settings-mcp-port");
  portInput.id = "settings-mcp-port";
  portInput.type = "text";
  portInput.inputMode = "numeric";
  portInput.autocomplete = "off";
  portInput.placeholder = String(DEFAULT_PORT);
  portInput.setAttribute("aria-describedby", "settings-mcp-error");
  portLabel.htmlFor = portInput.id;
  const portActions = element("div", "settings-mcp-actions");
  const savePort = button("保存端口", "settings-mcp-save-port", "btn btn-primary btn-small");
  savePort.type = "submit";
  const restorePort = button("恢复", "settings-mcp-restore-port");
  restorePort.setAttribute("aria-label", "恢复已保存的端口");
  portActions.append(portInput, savePort, restorePort);
  portForm.append(portLabel, portActions);

  const endpointRow = element("div", "settings-mcp-row settings-mcp-endpoint");
  const endpointInfo = element("div", "setting-row-info");
  const addressLabel = element("div", "setting-row-label");
  const address = element("code", "settings-mcp-address");
  address.id = "settings-mcp-address";
  endpointInfo.append(addressLabel, address);
  const copyAddress = button("复制地址", "settings-mcp-copy-address");
  endpointRow.append(endpointInfo, copyAddress);
  const error = element("div", "settings-mcp-error");
  error.id = "settings-mcp-error";
  error.setAttribute("role", "alert");
  connection.append(connectionHeading, portForm, endpointRow, error);

  const credentials = element("section", "settings-mcp-section");
  const credentialRow = element("div", "settings-mcp-row settings-mcp-credential-row");
  const credentialInfo = element("div", "setting-row-info");
  const credentialHeading = element("h3", "settings-mcp-section-title", "连接令牌");
  const tokenHint = element("div", "setting-row-desc");
  credentialInfo.append(credentialHeading, tokenHint);
  const tokenActions = element("div", "settings-mcp-actions");
  const rotateToken = button("生成令牌", "settings-mcp-rotate-token");
  const revokeToken = button("撤销令牌", "settings-mcp-revoke-token", "btn btn-danger-outline btn-small");
  tokenActions.append(rotateToken, revokeToken);
  credentialRow.append(credentialInfo, tokenActions);

  const freshActions = element("div", "settings-mcp-fresh-actions");
  const tokenField = element("input", "form-input settings-mcp-token");
  tokenField.type = "text";
  tokenField.readOnly = true;
  tokenField.autocomplete = "off";
  tokenField.spellcheck = false;
  tokenField.setAttribute("aria-label", "当前访问中生成的连接令牌");
  const copies = element("div", "settings-mcp-actions");
  const copyToken = button("复制令牌", "settings-mcp-copy-token");
  const copyPrompt = button("复制 AI 配置提示词", "settings-mcp-copy-prompt");
  copies.append(copyToken, copyPrompt);
  freshActions.append(tokenField, copies);
  credentials.append(credentialRow, freshActions);

  card.append(service, permissions, connection, credentials);
  sidebar.append(nav);
  track.append(panel);
  panel.append(card);

  let status;
  let busy = false;
  let message = "";
  let portDraft;
  let portError = "";
  let visit = 0;
  const pageLifetime = new AbortController();
  const isCurrentPage = () => !pageLifetime.signal.aborted && panel.isConnected && isCurrentRender();
  const isVisible = () => isCurrentPage() && panel.classList.contains("active");

  function clearToken() {
    visit++;
    tokenField.value = "";
    freshActions.hidden = true;
  }

  const cleanup = () => {
    clearToken();
    pageLifetime.abort();
  };
  disposePanel = cleanup;
  document.addEventListener("app:page-change", (event) => {
    if (event.detail.page !== "settings") cleanup();
  }, { signal: pageLifetime.signal });
  sidebar.addEventListener("click", (event) => {
    const selected = event.target.closest(".settings-nav-item");
    if (selected && selected !== nav) clearToken();
  }, { signal: pageLifetime.signal });

  function render() {
    if (!isCurrentPage()) return;
    const settings = status?.settings;
    const running = status?.running === true;
    const hasToken = status?.hasToken === true;
    const editable = Boolean(settings) && !busy;
    const savedPort = settings ? String(settings.port ?? DEFAULT_PORT) : "";
    const draft = portDraft ?? savedPort;
    const portChanged = draft !== savedPort;
    const endpoint = status?.url || "";
    const retry = settings?.enabled && !running && !portChanged;

    enabled.checked = settings?.enabled === true;
    enabled.disabled = !editable;
    toggle.classList.toggle("toggle-switch-disabled", !editable);
    for (const [key, { card: permission, checkbox }] of permissionControls) {
      const canUsePermission = key !== "modWriteAccess" || settings?.modReadAccess === true;
      checkbox.checked = canUsePermission && settings?.[key] === true;
      checkbox.disabled = !editable || !enabled.checked || !canUsePermission;
      permission.dataset.disabled = String(!enabled.checked || !canUsePermission);
    }
    card.setAttribute("aria-busy", String(busy));

    state.dataset.state = running ? "running" : settings?.enabled ? "stopped" : "closed";
    if (running) state.textContent = "运行中";
    else if (!settings) state.textContent = message ? "状态未知" : "正在读取";
    else if (!settings.enabled) state.textContent = "已关闭";
    else state.textContent = status.error ? "启动失败" : "未运行";

    portInput.disabled = !editable;
    if (portInput.value !== draft) portInput.value = draft;
    portInput.setAttribute("aria-invalid", String(Boolean(portError)));
    savePort.disabled = !editable || (!portChanged && !retry);
    savePort.textContent = retry ? "重试绑定" : "保存端口";
    restorePort.disabled = !editable || !portChanged;

    addressLabel.textContent = running ? "当前连接地址" : "配置地址";
    address.textContent = endpoint || "暂无地址";
    copyAddress.disabled = busy || !endpoint;
    error.textContent = portError || message || status?.error || "";
    error.hidden = !error.textContent;

    rotateToken.textContent = hasToken ? "重置令牌" : "生成令牌";
    rotateToken.disabled = !editable;
    revokeToken.classList.toggle("hidden", !hasToken);
    revokeToken.disabled = !editable || !hasToken;
    const tokenAvailable = Boolean(tokenField.value);
    freshActions.hidden = !tokenAvailable;
    copyToken.disabled = busy || !tokenAvailable;
    copyPrompt.disabled = busy || !tokenAvailable || !endpoint;
    if (tokenAvailable) tokenHint.textContent = "新令牌仅在本次查看时显示。";
    else if (hasToken) tokenHint.textContent = "令牌已设置。需要查看或复制时，请重置令牌。";
    else tokenHint.textContent = "生成 Bearer 令牌后即可配置客户端。";
  }

  async function run(operation, failureMessage) {
    if (busy || !isCurrentPage()) return;
    busy = true;
    message = "";
    render();
    const current = pendingOperation.then(operation);
    pendingOperation = current.catch(() => {});
    try {
      await current;
    } catch (failure) {
      const detail = typeof failure === "string" ? failure : failure?.message;
      message = detail || failureMessage + "，请重试。";
    } finally {
      busy = false;
      render();
    }
  }

  nav.addEventListener("click", () => run(async () => {
    status = await GetMCPStatus();
    if (!status.hasToken) clearToken();
  }, "读取 MCP 状态失败"));

  async function applySettings(settings) {
    try {
      status = await SetMCPSettings(settings);
    } catch (failure) {
      status = await GetMCPStatus().catch(() => status);
      throw failure;
    }
  }

  function saveSettings() {
    if (!status?.settings || busy) return;
    const settings = {
      port: status.settings.port ?? DEFAULT_PORT,
      enabled: enabled.checked,
    };
    for (const [key, { checkbox }] of permissionControls) settings[key] = checkbox.checked;
    settings.modWriteAccess = settings.modReadAccess && settings.modWriteAccess;
    return run(() => applySettings(settings), "保存 MCP 设置失败");
  }
  enabled.addEventListener("change", saveSettings);
  for (const [, { checkbox }] of permissionControls) checkbox.addEventListener("change", saveSettings);

  portInput.addEventListener("input", () => {
    portDraft = portInput.value;
    portError = "";
    render();
  });
  portForm.addEventListener("submit", (event) => {
    event.preventDefault();
    if (savePort.disabled) return;
    const value = portInput.value.trim();
    const port = Number(value);
    if (!/^\d+$/.test(value) || port < 1 || port > 65535) {
      portError = "请输入 1 到 65535 的整数端口。";
      render();
      portInput.focus();
      return;
    }
    const settings = { ...status.settings, port };
    return run(async () => {
      await applySettings(settings);
      if (status.settings.port === port && !status.error) portDraft = undefined;
    }, "保存端口失败");
  });
  restorePort.addEventListener("click", () => {
    portDraft = undefined;
    portError = "";
    render();
  });

  async function copy(text, successMessage) {
    if (!text || busy || !isVisible()) return;
    try {
      const copied = await ClipboardSetText(text);
      if (!copied) throw new Error();
      if (isVisible()) showNotification(successMessage, "success");
    } catch {
      if (isVisible()) showNotification("复制失败，请重试。", "error");
    }
  }

  copyAddress.addEventListener("click", () => copy(status?.url, "连接地址已复制。"));
  copyToken.addEventListener("click", () => copy(tokenField.value, "连接令牌已复制。"));
  copyPrompt.addEventListener("click", () => {
    const url = status?.url;
    const token = tokenField.value;
    if (!url || !token || busy || !isVisible()) return;
    return copy(configurationPrompt(url, token), "AI 配置提示词已复制。");
  });

  function issueToken() {
    if (!isVisible()) return;
    const currentVisit = visit;
    return run(async () => {
      const token = await RotateMCPToken();
      status = { ...status, hasToken: true };
      if (isVisible() && currentVisit === visit) tokenField.value = token;
    }, "更新 MCP 令牌失败");
  }

  rotateToken.addEventListener("click", () => {
    if (status?.hasToken) {
      showConfirmModal("重置 MCP 令牌", "旧令牌会立即失效，已配置的客户端需要更换令牌。", issueToken);
    } else {
      return issueToken();
    }
  });

  revokeToken.addEventListener("click", () => {
    showConfirmModal("撤销 MCP 令牌", "客户端将无法继续使用现有令牌。重新连接前需要生成新令牌。", () => {
      if (!isVisible()) return;
      return run(async () => {
        status = await RevokeMCPToken();
        clearToken();
      }, "撤销 MCP 令牌失败");
    });
  });

  render();
}
