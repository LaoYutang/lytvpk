import { updateConfigCache } from "../../core/config.js";
import { formatAPILineError } from "../../core/api-line.js";
import { tryParseURL } from "../../core/utils.js";
import { appendAPILineSettings } from "./api-line.js";
import { appendDownloadLimitSettings } from "./download-limit.js";
import { appendPreferredIPSettings } from "./preferred-ip.js";
import { appendWorkshopDNSSettings } from "./workshop-dns.js";

let pendingSave;

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text) node.textContent = text;
  return node;
}

function field(row, name, title, placeholder) {
  const label = element("label", "settings-proxy-field");
  const input = element("input", "form-input");
  input.id = "settings-proxy-" + name;
  input.type = "text";
  input.autocomplete = "off";
  input.spellcheck = false;
  input.placeholder = placeholder;
  input.setAttribute("aria-describedby", "settings-proxy-status");
  label.append(element("span", "setting-row-label", title), input);
  row.append(label);
  return input;
}

export async function appendNetworkSettings(layout, deps) {
  const panel = layout.querySelector("#settings-panel-network");
  const current = () => panel?.isConnected && deps.isCurrentRender();
  if (!current()) return;
  const card = element("section", "setting-card");
  const title = element("div", "setting-card-title settings-connection-title", "网络连接");
  const toggle = element("label", "toggle-switch", "代理模式");
  const enabled = element("input");
  enabled.id = "settings-proxy-enabled";
  enabled.type = "checkbox";
  enabled.disabled = true;
  toggle.append(enabled, element("span", "toggle-slider"));
  title.append(toggle);
  card.append(title);
  panel.append(card);
  appendDownloadLimitSettings(layout, deps);

  // A save started on a previous visit must finish before reading back the mode.
  await pendingSave;
  if (!current()) return;
  let saved;
  try {
    saved = await deps.GetWorkshopProxyConfig();
  } catch {
    if (current()) card.append(element("div", "settings-dns-error", "读取代理设置失败，请重新打开设置。"));
    return;
  }
  if (!current()) return;

  const direct = element("div");
  direct.id = "settings-network-direct";
  const form = element("form");
  form.id = "settings-proxy-form";
  form.noValidate = true;
  const group = element("div", "setting-radio-group settings-ip-mode-options settings-proxy-types");
  group.setAttribute("role", "radiogroup");
  group.setAttribute("aria-label", "代理类型");
  const radios = ["http", "socks5"].map((type) => {
    const label = element("label", "setting-radio-label");
    const radio = element("input");
    radio.type = "radio";
    radio.name = "settings-proxy-type";
    radio.value = type;
    label.append(radio, element("span", "", type.toUpperCase()));
    group.append(label);
    return radio;
  });
  const row = element("div", "settings-proxy-row");
  const host = field(row, "host", "代理地址", "IP 地址或主机名");
  const port = field(row, "port", "端口", "1–65535");
  port.inputMode = "numeric";
  const test = element("button", "btn btn-ghost", "测试连接");
  test.type = "button";
  row.append(test);
  const footer = element("div", "settings-proxy-footer");
  const hint = element("div", "setting-row-desc");
  const save = element("button", "btn btn-primary");
  save.type = "submit";
  footer.append(hint, save);
  const status = element("div", "setting-row-desc");
  status.id = "settings-proxy-status";
  status.setAttribute("role", "status");
  form.append(
    element("div", "setting-row-label", "代理类型"),
    element("div", "setting-row-desc", "工坊 API、图片和 VPK 下载均通过代理。工坊 API 只使用主线路，连接失败时不切换到备用线路。"),
    group, row, footer,
  );
  card.append(direct, form, status);

  let ipForm;
  let dnsCard;
  let testing = false;
  let saving = false;
  let revision = 0;
  const controls = [host, port, ...radios];
  function sync() {
    direct.hidden = enabled.checked;
    if (dnsCard) dnsCard.hidden = enabled.checked;
    form.hidden = !enabled.checked;
    enabled.disabled = saving;
    controls.forEach((input) => { input.disabled = saving; });
    test.disabled = testing || saving;
    test.textContent = testing ? "正在测试…" : "测试连接";
    save.disabled = testing || saving;
    save.textContent = saved.enabled ? "保存更改" : "保存并启用";
    save.hidden = saved.enabled && host.value.trim() === saved.host && port.value === String(saved.port) &&
      radios.some((radio) => radio.checked && radio.value === saved.type);
    hint.textContent = !saved.enabled
      ? "保存后启用代理并暂停优选 IP。关闭代理模式后，将恢复原来的网络设置。"
      : save.hidden ? "已暂停优选 IP。关闭代理模式后，将恢复原来的网络设置。"
        : "更改尚未保存，当前仍使用原代理。";
  }
  function resetFields() {
    host.value = saved.host || "";
    port.value = saved.port ? String(saved.port) : "";
    radios[0].checked = saved.type !== "socks5";
    radios[1].checked = !radios[0].checked;
  }
  function report(message = "", failed = false) {
    status.hidden = !message;
    status.textContent = message;
    status.className = failed ? "settings-dns-error" : "setting-row-desc";
  }
  function edited() {
    revision++;
    testing = false;
    report();
    host.removeAttribute("aria-invalid");
    port.removeAttribute("aria-invalid");
    sync();
  }
  function readDraft() {
    const address = host.value.trim();
    if (!address || /[\s@/?#\\]/.test(address) ||
        (address.includes(":") && !tryParseURL("http://[" + address.replace(/^\[|\]$/g, "") + "]/"))) {
      report("请单独填写代理 IP 地址或主机名，不要包含协议、端口或凭据。", true);
      host.setAttribute("aria-invalid", "true");
      host.focus();
      return;
    }
    if (!/^\d{1,5}$/.test(port.value) || Number(port.value) < 1 || Number(port.value) > 65535) {
      report("端口应为 1 到 65535 之间的整数。", true);
      port.setAttribute("aria-invalid", "true");
      port.focus();
      return;
    }
    return { enabled: true, type: radios[1].checked ? "socks5" : "http", host: address, port: Number(port.value) };
  }
  async function loadDirectSettings() {
    await appendAPILineSettings(layout, deps);
    if (!current()) return;
    ipForm = await appendPreferredIPSettings(layout, { ...deps, deferCandidateLoad: true });
    if (!current()) return;
    dnsCard = await appendWorkshopDNSSettings(layout, deps);
    if (current()) void ipForm?.loadIPOptions?.();
  }
  async function persist(next) {
    if (!next || saving || !current()) return;
    saving = true;
    revision++;
    testing = false;
    report();
    sync();
    try {
      await deps.SetWorkshopProxyConfig(next);
      saved = next;
      updateConfigCache({ workshopProxy: next });
      if (!current()) return;
      resetFields();
      if (saved.enabled) {
        ipForm?.dispose?.();
        direct.replaceChildren();
        dnsCard?.remove();
      } else {
        await loadDirectSettings();
      }
      if (current()) deps.showNotification(saved.enabled ? "工坊代理已启用" : "已恢复原来的网络设置", "success");
    } catch (error) {
      if (!current()) return;
      if (!next.enabled) enabled.checked = true;
      report(formatAPILineError(error, "保存代理设置失败，原设置仍然有效。"), true);
    } finally {
      saving = false;
      if (current()) sync();
    }
  }
  enabled.addEventListener("change", () => {
    if (!current() || saving) return;
    if (!enabled.checked && saved.enabled) {
      return pendingSave = persist({ ...saved, enabled: false });
    }
    resetFields();
    edited();
  });
  for (const input of controls) input.addEventListener(input.type === "radio" ? "change" : "input", edited);
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    if (!enabled.checked || save.hidden || testing || saving || !current()) return;
    return pendingSave = persist(readDraft());
  });
  test.addEventListener("click", async () => {
    if (!enabled.checked || test.disabled || !current()) return;
    const draft = readDraft();
    if (!draft) return;
    const request = ++revision;
    testing = true;
    report();
    sync();
    try {
      const result = await deps.TestWorkshopProxy(draft);
      if (current() && revision === request) {
        deps.showNotification(result || "工坊主线路和 Steam CDN 连接成功", "success");
      }
    } catch (error) {
      if (current() && revision === request) {
        deps.showNotification(formatAPILineError(error, "代理连接失败，请检查地址、端口和代理类型。"), "error");
      }
    } finally {
      if (current() && revision === request) {
        testing = false;
        sync();
      }
    }
  });
  resetFields();
  enabled.checked = saved.enabled;
  form.hidden = !saved.enabled;
  if (!saved.enabled) await loadDirectSettings();
  if (current()) sync();
}
