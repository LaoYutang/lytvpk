import assert from "node:assert/strict";
import { registerHooks } from "node:module";
import test from "node:test";
import { getAPILineSnapshot, setAPILineState } from "../src/js/core/api-line.js";

class Element {
  constructor(tag = "div") {
    this.tagName = tag;
    this.children = [];
    this.parentElement = null;
    this.connected = true;
    this.classes = new Set();
    this.attributes = new Map();
    this.listeners = new Map();
    this.dataset = {};
    this.style = {};
    this.value = "";
    this.checked = false;
    this.disabled = false;
    this.hidden = false;
    this.classList = {
      add: (...names) => names.forEach((name) => this.classes.add(name)),
      remove: (...names) => names.forEach((name) => this.classes.delete(name)),
      contains: (name) => this.classes.has(name),
      toggle: (name, force = !this.classes.has(name)) => {
        if (force) this.classes.add(name);
        else this.classes.delete(name);
      },
    };
  }
  get className() { return [...this.classes].join(" "); }
  set className(value) { this.classes = new Set(String(value).split(/\s+/).filter(Boolean)); }
  get childNodes() { return this.children; }
  get isConnected() { return this.connected && (!this.parentElement || this.parentElement.isConnected); }
  get textContent() { return (this.text || "") + this.children.map((child) => child.textContent).join(""); }
  set textContent(value) { this.replaceChildren(); this.text = String(value); }
  set innerHTML(_) { throw new Error("IP settings must create DOM nodes"); }
  append(...nodes) { nodes.forEach((node) => this.appendChild(node)); }
  appendChild(node) {
    if (typeof node === "string") { const text = new Element("#text"); text.text = node; node = text; }
    node.remove();
    node.connected = true;
    node.parentElement = this;
    this.children.push(node);
    return node;
  }
  remove() {
    if (this.parentElement) this.parentElement.children.splice(this.parentElement.children.indexOf(this), 1);
    this.parentElement = null;
    this.connected = false;
  }
  replaceChildren(...nodes) {
    this.children.forEach((child) => { child.parentElement = null; child.connected = false; });
    this.children = [];
    this.text = "";
    this.append(...nodes);
  }
  setAttribute(name, value) {
    this.attributes.set(name, String(value));
    if (name === "class") this.className = value;
    else if (name === "disabled") this.disabled = true;
    else this[name] = String(value);
  }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  removeAttribute(name) { this.attributes.delete(name); if (name === "disabled") this.disabled = false; }
  addEventListener(type, callback) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(callback);
  }
  removeEventListener(type, callback) {
    this.listeners.set(type, (this.listeners.get(type) || []).filter((listener) => listener !== callback));
  }
  async dispatch(type, extra = {}) {
    const event = { target: this, preventDefault() {}, stopPropagation() {}, ...extra };
    if (typeof this[`on${type}`] === "function") await this[`on${type}`](event);
    for (const callback of this.listeners.get(type) || []) await callback(event);
  }
  async click() { if (!this.disabled) await this.dispatch("click"); }
  focus() { this.focused = true; document.activeElement = this; }
  getBoundingClientRect() { return this.bounds ?? { top: 0, bottom: 0, height: 0 }; }
  contains(node) { return node === this || this.children.some((child) => child.contains(node)); }
  matches(selector) {
    const attrs = [...selector.matchAll(/\[([\w-]+)(?:=["']?([^\]"']+)["']?)?\]/g)];
    const base = selector.replace(/\[[^\]]*\]/g, "");
    if (base.startsWith("#") && this.id !== base.slice(1)) return false;
    if (base.startsWith(".") && !this.classList.contains(base.slice(1))) return false;
    if (base && !/^[#.]/.test(base) && this.tagName !== base) return false;
    return attrs.every(([, key, value]) => value === undefined ? this[key] !== undefined : String(this[key] ?? this.attributes.get(key)) === value);
  }
  querySelectorAll(selector) {
    const selectors = selector.split(",").map((part) => part.trim());
    return this.children.flatMap((child) => [...(selectors.some((part) => child.matches(part)) ? [child] : []), ...child.querySelectorAll(selector)]);
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  closest(selector) { return this.matches(selector) ? this : this.parentElement?.closest(selector) || null; }
}

const documentListeners = new Map();
globalThis.document = {
  body: new Element("body"),
  createElement: (tag) => new Element(tag),
  createTextNode: (value) => { const node = new Element("#text"); node.text = value; return node; },
  getElementById(id) { return this.body.querySelector(`#${id}`); },
  querySelector(selector) { return this.body.querySelector(selector); },
  querySelectorAll(selector) { return this.body.querySelectorAll(selector); },
  addEventListener(type, callback) {
    if (!documentListeners.has(type)) documentListeners.set(type, []);
    documentListeners.get(type).push(callback);
  },
  removeEventListener(type, callback) { documentListeners.set(type, (documentListeners.get(type) || []).filter((listener) => listener !== callback)); },
  dispatchEvent(event) { for (const callback of documentListeners.get(event.type) || []) callback(event); return true; },
};
globalThis.window = { innerHeight: 760, addEventListener() {}, removeEventListener() {} };

const configURL = new URL("../src/js/core/config.js", import.meta.url).href;
const hooks = registerHooks({
  resolve(specifier, context, nextResolve) {
    if (context.parentURL === configURL && specifier.endsWith("wailsjs/go/app/App")) {
      const source = ["GetAppConfig", "GetConfigMigrationVersion", "MigrateLocalStorageConfig", "SaveAppConfig"]
        .map((name) => `export const ${name} = (...args) => globalThis.__preferredIPTest.${name}(...args);`).join("\n");
      return { url: `data:text/javascript,${encodeURIComponent(source)}`, shortCircuit: true };
    }
    return nextResolve(specifier, context);
  },
});
const { initConfig, getConfig, saveConfig, updateConfigCache } = await import(configURL);
const { appendPreferredIPSettings, normalizeFixedIP } = await import("../src/js/features/settings/preferred-ip.js");
const { appendDownloadLimitSettings } = await import("../src/js/features/settings/download-limit.js");
const { appendNetworkSettings } = await import("../src/js/features/settings/workshop-proxy.js");
hooks.deregister();

let persisted;
let writes;
let genericSaves;
let notifications;
let mounted;
test.beforeEach(async () => {
  document.body.replaceChildren();
  document.activeElement = document.body;
  mounted = [];
  persisted = { enabled: true, fixedIP: "", operator: "" };
  writes = [];
  genericSaves = 0;
  notifications = [];
  globalThis.__preferredIPTest = {
    GetAppConfig: async () => ({ apiLine: "primary", theme: "dark", workshopDNS: { mode: "alidns", customAddress: "" }, workshopPreferredIP: true, workshopFixedIP: "" }),
    SaveAppConfig: async () => { genericSaves++; },
  };
  await initConfig();
});
test.afterEach(() => { mounted.forEach((entry) => entry.leave()); });
test.after(() => { delete globalThis.document; delete globalThis.window; delete globalThis.__preferredIPTest; });

async function mount(overrides = {}) {
  const container = new Element();
  const panel = new Element();
  panel.id = "settings-panel-network";
  container.append(panel);
  document.body.append(container);
  let current = true;
  let optionCalls = 0;
  const events = new Map();
  const deps = {
    isCurrentRender: () => current && container.isConnected,
    GetWorkshopIPSettings: async () => ({ ...persisted }),
    SetWorkshopIPSettings: async (next) => { writes.push({ ...next }); persisted = { ...next }; },
    ReselectWorkshopIP: async () => {},
    GetWorkshopIPOptions: async () => { optionCalls++; return [{ ip: "192.0.2.4", category: "候选" }]; },
    GetAPILineStatus: async () => ({ line: getAPILineSnapshot().line, ipPoolFallback: false }),
    IsSelectingIP: async () => false,
    GetCurrentBestIPOption: async () => ({ ip: "192.0.2.4", category: "已优选" }),
    GetCurrentBestIP: async () => "192.0.2.4",
    EventsOn(name, callback) { events.set(name, callback); return () => events.delete(name); },
    showNotification(...args) { notifications.push(args); },
    ...overrides,
  };
  const result = await appendPreferredIPSettings(container, deps);
  const form = result || panel.querySelector("#settings-preferred-ip-form");
  const entry = {
    form, container, panel,
    leave() { current = false; container.remove(); },
    async emit(name) { await events.get(name)?.(); await settle(); },
    get optionCalls() { return optionCalls; },
  };
  mounted.push(entry);
  await settle();
  return entry;
}
function input(form) { return form.querySelector("#settings-fixed-ip"); }
function toggle(form) { return form.querySelector("#settings-preferred-ip"); }
function mode(form, value) { return form.querySelector(`input[name="settings-ip-mode"][value="${value}"]`); }
function trigger(form) { return form.querySelector("#settings-ip-option-trigger"); }
function menu(form) { return form.querySelector("#settings-ip-option-menu"); }
function status(form) { return form.querySelector("#settings-ip-status"); }
function error(form) { return form.querySelector("#settings-preferred-ip-error"); }

async function mountNetwork(overrides = {}) {
  const panel = new Element();
  panel.id = "settings-panel-network";
  document.body.append(panel);
  const tests = [];
  const saves = [];
  let candidates = 0;
  await appendNetworkSettings(document.body, {
    isCurrentRender: () => panel.isConnected,
    GetWorkshopProxyConfig: async () => getConfig().workshopProxy,
    SetWorkshopProxyConfig: async (value) => { saves.push(value); },
    TestWorkshopProxy: async (value) => { tests.push(value); return "工坊主线路和 Steam CDN 连接成功"; },
    GetAPILine: async () => getConfig().apiLine,
    GetWorkshopIPSettings: async () => persisted,
    GetWorkshopIPOptions: async () => { candidates++; return []; },
    GetWorkshopDNSConfig: async () => getConfig().workshopDNS,
    GetCurrentBestIPOption: async () => null,
    GetCurrentBestIP: async () => "",
    IsSelectingIP: async () => false,
    showNotification: (...args) => notifications.push(args),
    ...overrides,
  });
  const byID = (name) => panel.querySelector("#settings-proxy-" + name);
  const form = byID("form");
  const proxyToggle = byID("enabled");
  return {
    panel, form, proxyToggle, host: byID("host"), port: byID("port"), status: byID("status"),
    test: form?.querySelector(".btn-ghost"), save: form?.querySelector(".btn-primary"),
    tests, saves, get candidates() { return candidates; },
    async setEnabled(value) { proxyToggle.checked = value; await proxyToggle.dispatch("change"); },
  };
}

test("one connection card keeps the direct choices and testing a draft never applies it", async () => {
  updateConfigCache({ apiLine: "backup" });
  const h = await mountNetwork();
  const direct = h.panel.querySelector("#settings-network-direct");
  const dns = h.panel.querySelector("#settings-workshop-dns-form");
  assert.deepEqual(direct.children.map((child) => child.id), ["settings-api-line-form", "settings-preferred-ip-form"]);
  assert.equal(h.panel.children.length, 3);
  assert.equal(h.form.hidden, true);
  assert.equal(h.host.value + h.port.value, "");
  await h.setEnabled(true);
  assert.ok(direct.hidden && dns.hidden && !h.form.hidden);
  assert.ok(h.panel.querySelector("#settings-max-concurrent-downloads"));
  await h.test.click();
  assert.match(h.status.textContent, /代理 IP/);
  h.host.value = "http://user:password@localhost/";
  h.port.value = "1080";
  await h.form.dispatch("submit");
  assert.doesNotMatch(h.status.textContent, /password/);
  h.host.value = "localhost";
  h.port.value = "65536";
  await h.test.click();
  assert.match(h.status.textContent, /端口/);
  assert.deepEqual(h.tests, []);
  assert.deepEqual(notifications, []);
  h.port.value = "1080";
  await h.port.dispatch("input");
  const types = h.form.querySelectorAll("input[type=radio]");
  types[0].checked = false;
  types[1].checked = true;
  await types[1].dispatch("change");
  const next = { enabled: true, type: "socks5", host: "localhost", port: 1080 };
  await h.test.click();
  assert.deepEqual(h.tests, [next]);
  assert.deepEqual(notifications, [["工坊主线路和 Steam CDN 连接成功", "success"]]);
  assert.ok(h.status.hidden);
  assert.equal(h.status.textContent, "");
  assert.deepEqual(h.saves, []);
  assert.equal(getConfig().workshopProxy.enabled, false);
  await h.form.dispatch("submit");
  assert.deepEqual(h.saves, [next]);
  assert.deepEqual(notifications.at(-1), ["工坊代理已启用", "success"]);
  assert.ok(h.save.hidden);
  assert.equal(getConfig().apiLine, "backup");
  assert.deepEqual(getConfig().workshopProxy, next);
  await h.setEnabled(false);
  assert.equal(h.form.hidden, true);
  assert.equal(direct.hidden, false);
  assert.deepEqual(h.saves[1], { ...next, enabled: false });
  assert.equal(h.panel.querySelector("input[value=backup]").checked, true);
  assert.equal(h.panel.querySelector("input[value=alidns]").checked, true);
  assert.equal(genericSaves, 0);
});

test("proxy testing and saving validate IPv6 without URL.canParse", async (t) => {
  const descriptor = Object.getOwnPropertyDescriptor(URL, "canParse");
  delete URL.canParse;
  t.after(() => { if (descriptor) Object.defineProperty(URL, "canParse", descriptor); });
  const h = await mountNetwork();
  await h.setEnabled(true);
  h.port.value = "1080";
  for (const address of ["2001:::1", "localhost:1080", "[::1]:1080"]) {
    h.host.value = address;
    await h.host.dispatch("input");
    await h.test.click();
    await h.form.dispatch("submit");
    assert.equal(h.host.getAttribute("aria-invalid"), "true");
  }
  assert.deepEqual(h.tests, []);
  assert.deepEqual(h.saves, []);
  h.host.value = "2001:db8::1";
  await h.host.dispatch("input");
  await h.test.click();
  assert.deepEqual(h.tests, [{ enabled: true, type: "http", host: "2001:db8::1", port: 1080 }]);
  h.host.value = "[::1]";
  await h.host.dispatch("input");
  await h.form.dispatch("submit");
  assert.deepEqual(h.saves, [{ enabled: true, type: "http", host: "[::1]", port: 1080 }]);
});

test("proxy test errors use one redacted error toast and restore the test button", async () => {
  updateConfigCache({ workshopProxy: { enabled: true, host: "localhost", port: 8080, type: "http" } });
  const pending = Promise.withResolvers();
  const h = await mountNetwork({ TestWorkshopProxy: () => pending.promise });
  const testing = h.test.click();
  assert.ok(h.test.disabled && h.save.disabled);
  assert.equal(h.test.textContent, "正在测试…");
  assert.deepEqual(notifications, []);
  pending.reject(new Error("Steam CDN 测试失败：http://name:secret@private.invalid"));
  await testing;
  assert.equal(notifications.length, 1);
  assert.equal(notifications[0][1], "error");
  assert.match(notifications[0][0], /代理连接失败/);
  assert.doesNotMatch(notifications[0][0], /secret|private/);
  assert.ok(h.status.hidden);
  assert.equal(h.status.textContent, "");
  assert.equal(h.test.textContent, "测试连接");
  assert.ok(!h.test.disabled && !h.save.disabled);
  assert.deepEqual(h.saves, []);
});

test("a proxy test failing after leaving the settings page stays silent", async () => {
  updateConfigCache({ workshopProxy: { enabled: true, host: "localhost", port: 8080, type: "http" } });
  const pending = Promise.withResolvers();
  const h = await mountNetwork({ TestWorkshopProxy: () => pending.promise });
  const testing = h.test.click();
  h.panel.remove();
  pending.reject(new Error("Steam CDN 测试失败"));
  await testing;
  assert.deepEqual(notifications, []);
});

test("enabled proxy skips candidate loading and late tests cannot overwrite an edit or failed disable", async () => {
  const proxy = { enabled: true, host: "localhost", port: 8080, type: "http" };
  updateConfigCache({ workshopProxy: proxy });
  const pending = Promise.withResolvers();
  const h = await mountNetwork({
    TestWorkshopProxy: () => pending.promise,
    SetWorkshopProxyConfig: async () => { throw new Error("代理连接失败 http://name:secret@private.invalid"); },
  });
  assert.equal(h.candidates, 0);
  assert.equal(h.panel.children.length, 2);
  assert.equal(h.panel.querySelector("#settings-workshop-dns-form"), null);
  assert.ok(h.save.hidden);
  const testing = h.test.click();
  h.port.value = "1080";
  await h.port.dispatch("input");
  assert.equal(h.save.hidden, false);
  await h.setEnabled(false);
  pending.resolve("过期的测试结果");
  await testing;
  assert.ok(h.proxyToggle.checked && !h.form.hidden);
  assert.match(h.status.textContent, /保存代理设置失败/);
  assert.doesNotMatch(h.status.textContent, /过期|secret|private/);
  assert.deepEqual(notifications, []);
  assert.deepEqual(getConfig().workshopProxy, proxy);
});
function autoTools(form) { return form.querySelector("#settings-auto-ip-tools"); }
function fixedTools(form) { return form.querySelector("#settings-fixed-ip-tools"); }
function operator(form) { return form.querySelector("#settings-ip-operator"); }
function operatorMenu(form) { return form.querySelector("#settings-ip-operator-menu"); }
function operatorOptions(form) { return operatorMenu(form).querySelectorAll('[role="option"]'); }
function selectedOperator(form) { return operatorOptions(form).find((node) => node.getAttribute("aria-selected") === "true"); }
function reselect(form) { return form.querySelector("#settings-ip-reselect"); }
async function setOperator(form, value) {
  await operator(form).click();
  await operatorOptions(form).find((node) => node.dataset.value === value).click();
}
async function setEnabled(form, value) {
  toggle(form).checked = value;
  await toggle(form).dispatch("change");
}
async function typeIP(form, value) {
  input(form).value = value;
  await input(form).dispatch("input");
}
async function choose(form, value) {
  for (const candidate of form.querySelectorAll('input[name="settings-ip-mode"]')) candidate.checked = candidate.value === value;
  await mode(form, value).dispatch("change");
}
async function fixedDraft(form, value) {
  await choose(form, "fixed");
  await typeIP(form, value);
}
async function settle() { for (let index = 0; index < 20; index++) await Promise.resolve(); }

test("mode controls appear directly after their own option and are hidden in the other mode", async () => {
  const h = await mount();
  const modeOrder = h.form.querySelectorAll('input[name="settings-ip-mode"], #settings-auto-ip-tools, #settings-fixed-ip-tools');
  assert.deepEqual(modeOrder, [mode(h.form, "auto"), autoTools(h.form), mode(h.form, "fixed"), fixedTools(h.form)]);
  const visible = (node) => !node.hidden && node.style.display !== "none";
  assert.equal(visible(autoTools(h.form)), true);
  assert.equal(visible(fixedTools(h.form)), false);

  await choose(h.form, "fixed");
  assert.equal(visible(autoTools(h.form)), false);
  assert.equal(visible(fixedTools(h.form)), true);
  await choose(h.form, "auto");
  assert.equal(visible(autoTools(h.form)), true);
  assert.equal(visible(fixedTools(h.form)), false);
  await setEnabled(h.form, false);
  assert.equal(visible(autoTools(h.form)), false);
  assert.equal(visible(h.form.querySelector("#settings-ip-mode-section")), false);
});

test("both modes place their compact controls next to the corresponding heading and explanation", async () => {
  const h = await mount();
  for (const [tools, title, explanation, fields] of [
    [autoTools(h.form), "网络运营商", "优先测速推荐节点", [operator(h.form), reselect(h.form)]],
    [fixedTools(h.form), "固定 IP", "选择候选或输入地址", [trigger(h.form), input(h.form)]],
  ]) {
    const info = tools.querySelector(".setting-row-info");
    const controls = tools.querySelector(".setting-row-control");
    assert.equal(info.querySelector(".setting-row-label").textContent, title);
    assert.equal(info.querySelector(".setting-row-desc").textContent, explanation);
    assert.equal(fields.every((field) => controls.contains(field)), true);
  }
  const operatorDescription = h.form.querySelector("#settings-ip-operator-description");
  assert.equal(operator(h.form).getAttribute("aria-describedby"), operatorDescription.id);
});

test("the IP card has no Save, Cancel or unsaved-guidance surface", async () => {
  const h = await mount();
  assert.ok(h.form);
  assert.equal(h.optionCalls, 1, "the existing asynchronous preload remains enabled");
  assert.equal(h.form.querySelectorAll("button").some((node) => /^(?:保存|取消)$/.test(node.textContent.trim())), false);
  assert.doesNotMatch(h.form.textContent, /点击[“”\s]*保存|尚未保存|取消/);
  assert.equal(notifications.length, 0);
  await mode(h.form, "auto").click();
  await h.form.dispatch("submit");
  assert.deepEqual(writes, [], "confirming an unchanged pair without queued work is a no-op");
});

test("the enable toggle immediately applies the IP settings and updates their cache fields", async () => {
  const h = await mount();
  await setEnabled(h.form, false);
  await settle();
  assert.deepEqual(writes, [{ enabled: false, fixedIP: "", operator: "" }]);
  assert.deepEqual(persisted, writes[0]);
  assert.equal(getConfig().workshopPreferredIP, false);
  assert.equal(getConfig().workshopFixedIP, "");
  assert.equal(getConfig().workshopIPOperator, "");
  assert.equal(getConfig().theme, "dark");
  assert.equal(getConfig().apiLine, "primary");
  assert.deepEqual(getConfig().workshopDNS, { mode: "alidns", customAddress: "" });
  assert.equal(genericSaves, 0);
  assert.equal(notifications.length, 0, "ordinary successful autosaves stay quiet");
});

test("automatic mode immediately clears the fixed IP while disabled fixed settings retain their mode", async () => {
  persisted = { enabled: false, fixedIP: "192.0.2.9", operator: "" };
  const h = await mount();
  assert.equal(toggle(h.form).checked, false);
  assert.equal(mode(h.form, "fixed").checked, true);
  assert.equal(input(h.form).value, "192.0.2.9");
  await setEnabled(h.form, true);
  await choose(h.form, "auto");
  await settle();
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "192.0.2.9", operator: "" }, { enabled: true, fixedIP: "", operator: "" }]);
  assert.equal(input(h.form).value, "");
  assert.deepEqual(persisted, { enabled: true, fixedIP: "", operator: "" });
});

test("fixed mode and each typed character remain pending until a valid address is confirmed", async () => {
  const h = await mount();
  const previousStatus = status(h.form).textContent;
  await choose(h.form, "fixed");
  assert.equal(error(h.form).hidden, false);
  for (const value of ["1", "192.", "192.0.2.", "192.0.2.9"]) await typeIP(h.form, value);
  assert.deepEqual(writes, []);
  assert.equal(getConfig().workshopFixedIP, "");
  assert.equal(status(h.form).textContent, previousStatus);
  await input(h.form).dispatch("change");
  assert.deepEqual(writes, [], "native change must remain a draft until blur or Enter");
  await input(h.form).dispatch("blur");
  await h.form.dispatch("submit");
  await settle();
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "192.0.2.9", operator: "" }]);
  assert.match(status(h.form).textContent, /当前固定 IP.*192\.0\.2\.9/);
  assert.equal(notifications.length, 0);
});

test("Enter confirms a valid manual address and later change or blur does not duplicate it", async () => {
  const h = await mount();
  await fixedDraft(h.form, " 2001:0DB8:0:0:0:0:0:1 ");
  await h.form.dispatch("submit");
  await input(h.form).dispatch("change");
  await input(h.form).dispatch("blur");
  await settle();
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "2001:db8::1", operator: "" }]);
  assert.equal(input(h.form).value, "2001:db8::1");
});

test("empty or malformed fixed confirmations show an inline Chinese error and send no pair", async () => {
  const h = await mount();
  await choose(h.form, "fixed");
  for (const value of ["", "host.invalid", "192.0.2.1:443", "192.0.2.0/24", "001.2.3.4", "1::2::3", "[2001:db8::1]", "fe80::1%eth0"]) {
    await typeIP(h.form, value);
    await input(h.form).dispatch("change");
    await input(h.form).dispatch("blur");
    await h.form.dispatch("submit");
    assert.equal(error(h.form).hidden, false, value);
    assert.match(error(h.form).textContent, /有效.*IPv4.*IPv6/);
  }
  assert.deepEqual(writes, []);
  assert.deepEqual(persisted, { enabled: true, fixedIP: "", operator: "" });
});

test("invalid blur reports validation without stealing focus back from the next control", async () => {
  const h = await mount();
  await fixedDraft(h.form, "invalid address");
  input(h.form).focused = false;
  await input(h.form).dispatch("blur", { relatedTarget: new Element("outside") });
  assert.equal(error(h.form).hidden, false);
  assert.equal(input(h.form).focused, false);
  assert.deepEqual(writes, []);
});

for (const action of ["candidate", "auto mode", "disable", "dropdown trigger"]) {
  test(`blur toward ${action} defers the manual draft and lets the discrete action own its one pair`, async () => {
    persisted = { enabled: true, fixedIP: "192.0.2.9", operator: "" };
    const h = await mount();
    await typeIP(h.form, "192.0.2.8");
    const target = action === "candidate" ? menu(h.form).querySelector(".settings-ip-option")
      : action === "auto mode" ? mode(h.form, "auto")
      : action === "disable" ? toggle(h.form) : trigger(h.form);
    await input(h.form).dispatch("change");
    await input(h.form).dispatch("blur", { relatedTarget: target });
    assert.deepEqual(writes, [], "focus transfer must not apply the intermediate typed address");
    if (action === "candidate") await target.click();
    else if (action === "auto mode") await choose(h.form, "auto");
    else if (action === "disable") await setEnabled(h.form, false);
    else await target.click();
    await settle();
    const expected = action === "candidate" ? [{ enabled: true, fixedIP: "192.0.2.4", operator: "" }]
      : action === "auto mode" ? [{ enabled: true, fixedIP: "", operator: "" }]
      : action === "disable" ? [{ enabled: false, fixedIP: "192.0.2.9", operator: "" }] : [];
    assert.deepEqual(writes, expected);
    if (action === "dropdown trigger") assert.equal(input(h.form).value, "192.0.2.8");
  });
}

for (const priorFixedIP of ["", "192.0.2.9"]) {
  test(`explicit disable discards an invalid manual draft and retains saved fixed IP ${priorFixedIP || '(auto)'}`, async () => {
    persisted = { enabled: true, fixedIP: priorFixedIP, operator: "" };
    const h = await mount();
    await fixedDraft(h.form, "invalid address");
    await setEnabled(h.form, false);
    await settle();
    assert.deepEqual(writes, [{ enabled: false, fixedIP: priorFixedIP, operator: "" }]);
    assert.deepEqual(persisted, { enabled: false, fixedIP: priorFixedIP, operator: "" });
    assert.equal(input(h.form).value, priorFixedIP);
    assert.equal(mode(h.form, priorFixedIP ? "fixed" : "auto").checked, true);
  });
}

test("a candidate choice immediately applies its pair while opening and closing menus do not write", async () => {
  const h = await mount();
  await choose(h.form, "fixed");
  await trigger(h.form).click();
  document.dispatchEvent({ type: "click", target: new Element("outside") });
  assert.equal(menu(h.form).classList.contains("hidden"), true);
  assert.deepEqual(writes, []);
  await trigger(h.form).click();
  await menu(h.form).querySelector(".settings-ip-option").click();
  await settle();
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "192.0.2.4", operator: "" }]);
  assert.equal(input(h.form).value, "192.0.2.4");
  assert.equal(menu(h.form).classList.contains("hidden"), true);
  await trigger(h.form).click();
  await trigger(h.form).click();
  assert.equal(writes.length, 1);
  assert.equal(h.optionCalls, 1);
});

test("a manual-only recommendation stays selectable as a fixed IP", async () => {
  const h = await mount({
    GetWorkshopIPOptions: async () => [{ ip: "192.0.2.9", category: "保留线路", recommend: "手动,移动" }],
  });
  await choose(h.form, "fixed");
  await trigger(h.form).click();
  const candidate = menu(h.form).querySelector(".settings-ip-option");
  assert.match(candidate.textContent, /保留线路/);
  assert.equal(candidate.disabled, false);
  await candidate.click();
  await settle();
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "192.0.2.9", operator: "" }]);
  assert.equal(input(h.form).value, "192.0.2.9");
});

test("the fixed candidate menu opens on the roomier side and limits height to the panel", async () => {
  persisted.fixedIP = "192.0.2.9";
  const h = await mount();
  const tools = fixedTools(h.form);
  const popup = menu(h.form);
  h.panel.bounds = { top: 120, bottom: 720, height: 600 };
  popup.bounds = { top: 0, bottom: 240, height: 240 };
  tools.bounds = { top: 540, bottom: 590, height: 50 };
  await trigger(h.form).click();
  assert.equal(popup.classList.contains("settings-ip-option-menu-up"), true);
  await trigger(h.form).click();

  h.panel.bounds = { top: 380, bottom: 620, height: 240 };
  tools.bounds = { top: 435, bottom: 480, height: 45 };
  await trigger(h.form).click();
  assert.equal(popup.classList.contains("settings-ip-option-menu-up"), false);
  const height = Number.parseFloat(popup.style.maxHeight);
  assert.ok(height > 0 && height <= 140, "height must fit inside the panel below the fixed row");
});

test("autosave locks every IP control and candidate and coalesces repeated confirmations", async () => {
  const gate = Promise.withResolvers();
  const h = await mount({ SetWorkshopIPSettings: async (next) => { writes.push({ ...next }); await gate.promise; persisted = { ...next }; } });
  await fixedDraft(h.form, "192.0.2.9");
  const pending = input(h.form).dispatch("blur");
  await settle();
  try {
    const menu = operatorMenu(h.form);
    const button = operator(h.form);
    for (const control of h.form.querySelectorAll("input, button")) {
      if (control === button || menu.contains(control)) continue;
      assert.equal(control.disabled, true, control.id || control.textContent);
    }
    assert.equal(button.getAttribute("aria-disabled"), "true");
    await button.click();
    assert.equal(menu.classList.contains("hidden"), true);
    await input(h.form).dispatch("blur");
    await h.form.dispatch("submit");
    assert.equal(writes.length, 1);
  } finally {
    gate.resolve();
    await pending;
  }
  await settle();
  await input(h.form).dispatch("blur");
  assert.equal(writes.length, 1);
  assert.equal(input(h.form).disabled, false);
});

test("late candidate loading cannot unlock controls or alter input during an autosave", async () => {
  const pool = Promise.withResolvers();
  const saving = Promise.withResolvers();
  const h = await mount({
    GetWorkshopIPOptions: () => pool.promise,
    SetWorkshopIPSettings: async (next) => { writes.push({ ...next }); await saving.promise; persisted = { ...next }; },
  });
  const pending = setEnabled(h.form, false);
  await settle();
  pool.resolve([{ ip: "192.0.2.4", category: "迟到候选" }]);
  await settle();
  const candidate = menu(h.form).querySelector(".settings-ip-option");
  assert.ok(candidate);
  assert.equal(trigger(h.form).disabled, true);
  assert.equal(candidate.disabled, true);
  await candidate.click();
  assert.equal(input(h.form).value, "");
  assert.equal(writes.length, 1);
  saving.resolve();
  await pending;
  await settle();
  assert.equal(trigger(h.form).disabled, false);
  assert.equal(candidate.disabled, false);
});

for (const action of ["toggle", "mode", "candidate"]) {
  test(`a failed discrete ${action} action rolls controls back to the saved pair`, async () => {
    persisted = { enabled: true, fixedIP: "192.0.2.9", operator: "" };
    const h = await mount({ SetWorkshopIPSettings: async (next) => { writes.push({ ...next }); throw new Error("https://private.invalid/ secret=fixture-secret"); } });
    const oldCache = getConfig();
    const oldStatus = status(h.form).textContent;
    if (action === "toggle") await setEnabled(h.form, false);
    else if (action === "mode") await choose(h.form, "auto");
    else {
      await trigger(h.form).click();
      await menu(h.form).querySelector(".settings-ip-option").click();
    }
    await settle();
    assert.equal(writes.length, 1);
    assert.equal(toggle(h.form).checked, true);
    assert.equal(mode(h.form, "fixed").checked, true);
    assert.equal(input(h.form).value, "192.0.2.9");
    assert.equal(error(h.form).hidden, false);
    assert.doesNotMatch(error(h.form).textContent, /private|https?:|fixture-secret/);
    assert.deepEqual(getConfig(), oldCache);
    assert.equal(status(h.form).textContent, oldStatus);
    assert.equal(notifications.length, 0);
  });
}

test("a failed manual confirmation retains input, cache and effective status and can retry on blur", async () => {
  let attempts = 0;
  const h = await mount({ SetWorkshopIPSettings: async (next) => {
    writes.push({ ...next });
    if (++attempts === 1) throw new Error("https://private.invalid/ secret=fixture-secret");
    persisted = { ...next };
  } });
  const oldStatus = status(h.form).textContent;
  await fixedDraft(h.form, "192.0.2.9");
  await input(h.form).dispatch("blur");
  await settle();
  assert.equal(error(h.form).hidden, false);
  assert.match(error(h.form).textContent, /失败|未能/);
  assert.doesNotMatch(error(h.form).textContent, /private|https?:|fixture-secret/);
  assert.equal(input(h.form).value, "192.0.2.9");
  assert.equal(mode(h.form, "fixed").checked, true);
  assert.equal(getConfig().workshopFixedIP, "");
  assert.equal(status(h.form).textContent, oldStatus);
  assert.equal(notifications.length, 0);
  await input(h.form).dispatch("blur");
  await settle();
  assert.equal(writes.length, 2);
  assert.deepEqual(persisted, { enabled: true, fixedIP: "192.0.2.9", operator: "" });
});

test("leaving discards unconfirmed text and detached controls cannot confirm it", async () => {
  const old = await mount();
  await fixedDraft(old.form, "192.0.2.9");
  old.leave();
  const latest = await mount();
  assert.equal(toggle(latest.form).checked, true);
  assert.equal(mode(latest.form, "auto").checked, true);
  assert.equal(input(latest.form).value, "");
  await input(old.form).dispatch("change");
  await old.form.dispatch("submit");
  assert.deepEqual(writes, []);
});

test("a failed settings read displays a safe error without editable controls", async () => {
  const h = await mount({ GetWorkshopIPSettings: async () => { throw new Error("https://private.invalid/ secret=fixture-secret"); } });
  assert.ok(h.form);
  assert.equal(error(h.form).hidden, false);
  assert.match(error(h.form).textContent, /读取 IP 设置失败/);
  assert.doesNotMatch(h.form.textContent, /private|https?:|fixture-secret/);
  assert.equal(h.form.querySelector("#settings-preferred-ip"), null);
  assert.equal(h.form.querySelectorAll("button").length, 0);
  await h.form.dispatch("submit");
  assert.deepEqual(writes, []);
});

test("an older page autosave never replaces a newer unconfirmed input draft", async () => {
  const gate = Promise.withResolvers();
  const old = await mount({ SetWorkshopIPSettings: async (next) => { writes.push({ ...next }); await gate.promise; persisted = { ...next }; } });
  const pending = setEnabled(old.form, false);
  await settle();
  old.leave();
  const latest = await mount();
  await fixedDraft(latest.form, "192.0.2.8");
  gate.resolve();
  await pending;
  await settle();
  assert.equal(input(latest.form).value, "192.0.2.8");
  assert.equal(toggle(latest.form).checked, true);
  assert.equal(mode(latest.form, "fixed").checked, true);
  assert.equal(notifications.length, 0);
  latest.leave();
  const reopened = await mount();
  assert.equal(toggle(reopened.form).checked, false);
  assert.equal(mode(reopened.form, "auto").checked, true);
  assert.equal(input(reopened.form).value, "");
});

test("a getter started before an old autosave completes cannot restore an outdated pair", async () => {
  const saveGate = Promise.withResolvers();
  const readGate = Promise.withResolvers();
  const old = await mount({ SetWorkshopIPSettings: async (next) => { writes.push({ ...next }); await saveGate.promise; persisted = { ...next }; } });
  const saving = setEnabled(old.form, false);
  await settle();
  old.leave();
  const opening = mount({ GetWorkshopIPSettings: () => readGate.promise });
  await settle();
  saveGate.resolve();
  await saving;
  readGate.resolve({ enabled: true, fixedIP: "", operator: "" });
  const latest = await opening;
  assert.equal(toggle(latest.form).checked, false);
  assert.equal(mode(latest.form, "auto").checked, true);
  assert.deepEqual(writes, [{ enabled: false, fixedIP: "", operator: "" }]);
});

test("clicking the already checked radio on a new page queues its pair behind an older pending change", async () => {
  const gate = Promise.withResolvers();
  const setter = async (next) => { writes.push({ ...next }); if (writes.length === 1) await gate.promise; persisted = { ...next }; };
  const old = await mount({ SetWorkshopIPSettings: setter });
  const first = setEnabled(old.form, false);
  await settle();
  old.leave();
  const latest = await mount({ SetWorkshopIPSettings: setter });
  const second = mode(latest.form, "auto").click();
  await settle();
  assert.deepEqual(writes, [{ enabled: false, fixedIP: "", operator: "" }]);
  gate.resolve();
  await first;
  await second;
  await settle();
  assert.deepEqual(writes, [{ enabled: false, fixedIP: "", operator: "" }, { enabled: true, fixedIP: "", operator: "" }]);
  assert.deepEqual(persisted, { enabled: true, fixedIP: "", operator: "" });
  assert.equal(getConfig().workshopPreferredIP, true);
  assert.equal(genericSaves, 0);
});

test("late candidates use current unconfirmed input without applying or overwriting it", async () => {
  const gate = Promise.withResolvers();
  const h = await mount({ GetWorkshopIPOptions: () => gate.promise });
  await fixedDraft(h.form, "192.0.2.9");
  assert.equal(input(h.form).disabled, false);
  await typeIP(h.form, "192.0.2.8");
  gate.resolve([{ ip: "192.0.2.9", category: "旧选择" }, { ip: "192.0.2.8", category: "新选择" }]);
  await settle();
  assert.equal(input(h.form).value, "192.0.2.8");
  assert.equal(trigger(h.form).textContent, "推荐固定 IP");
  assert.match(trigger(h.form).getAttribute("aria-label"), /192\.0\.2\.8/);
  const selected = menu(h.form).querySelectorAll(".settings-ip-option").find((node) => node.classList.contains("active"));
  assert.equal(selected?.dataset.value, "192.0.2.8");
  assert.deepEqual(writes, []);
});

test("line changes invalidate candidates without applying or fetching until the user reopens", async () => {
  const old = Promise.withResolvers();
  const lines = [];
  const h = await mount({ GetWorkshopIPOptions: () => { lines.push(getAPILineSnapshot().line); return lines.length === 1 ? old.promise : [{ ip: "192.0.2.8", category: "新线路" }]; } });
  await fixedDraft(h.form, "192.0.2.9");
  setAPILineState("backup");
  assert.deepEqual(lines, ["primary"]);
  assert.equal(input(h.form).value, "192.0.2.9");
  await trigger(h.form).click();
  old.resolve([{ ip: "192.0.2.4", category: "过期线路" }]);
  await settle();
  assert.deepEqual(lines, ["primary", "backup"]);
  assert.match(menu(h.form).textContent, /新线路/);
  assert.doesNotMatch(menu(h.form).textContent, /过期线路/);
  assert.equal(input(h.form).value, "192.0.2.9");
  assert.deepEqual(writes, []);
});

test("status events describe committed mode while manual text has not been confirmed", async () => {
  const h = await mount();
  assert.match(status(h.form).textContent, /当前优选 IP/);
  await fixedDraft(h.form, "192.0.2.9");
  await h.emit("ip_selection_end");
  assert.match(status(h.form).textContent, /当前优选 IP/);
  assert.doesNotMatch(status(h.form).textContent, /当前固定 IP/);
  assert.equal(input(h.form).value, "192.0.2.9");
  assert.deepEqual(writes, []);
});

test("a late auto-status result cannot replace a newly applied fixed IP", async () => {
  const gate = Promise.withResolvers();
  const h = await mount({ GetCurrentBestIPOption: () => gate.promise });
  await fixedDraft(h.form, "192.0.2.9");
  await input(h.form).dispatch("blur");
  await settle();
  gate.resolve({ ip: "192.0.2.4", category: "旧优选" });
  await settle();
  assert.match(status(h.form).textContent, /当前固定 IP/);
  assert.match(status(h.form).textContent, /192\.0\.2\.9/);
  assert.doesNotMatch(status(h.form).textContent, /旧优选/);
});

test("deferred candidate preload waits for all network cards and shares one initial promise", async () => {
  const gate = Promise.withResolvers();
  let requests = 0;
  let statusReads = 0;
  const h = await mount({
    deferCandidateLoad: true,
    GetWorkshopIPOptions: () => {
      requests++;
      assert.ok(document.getElementById("settings-api-line-form")?.isConnected);
      assert.ok(document.getElementById("settings-workshop-dns-form")?.isConnected);
      return gate.promise;
    },
    GetAPILineStatus: async () => { statusReads++; return { line: "primary", ipPoolFallback: true }; },
  });
  assert.equal(requests, 0);
  assert.equal(statusReads, 0);
  const api = new Element("form");
  api.id = "settings-api-line-form";
  const fallbackStatus = new Element();
  fallbackStatus.id = "settings-api-line-status";
  fallbackStatus.hidden = true;
  api.append(fallbackStatus);
  const dns = new Element("form");
  dns.id = "settings-workshop-dns-form";
  h.panel.append(api, dns);
  const first = h.form.loadIPOptions();
  const second = h.form.loadIPOptions();
  assert.equal(first, second);
  assert.equal(requests, 1);
  gate.resolve([{ ip: "192.0.2.4", category: "内置" }]);
  await first;
  assert.equal(statusReads, 1);
  assert.equal(fallbackStatus.hidden, false);
  assert.match(fallbackStatus.textContent, /IP 列表获取失败.*内置候选/);
  assert.equal(h.form.loadIPOptions(), first);
  assert.equal(requests, 1);
});

test("a deferred preload never starts after the settings card has been left", async () => {
  let requests = 0;
  const h = await mount({ deferCandidateLoad: true, GetWorkshopIPOptions: async () => { requests++; return []; } });
  h.leave();
  await h.form.loadIPOptions();
  assert.equal(requests, 0);
  assert.deepEqual(writes, []);
});

test("literal normalization preserves all valid IP ranges and rejects URL, network and ambiguous forms", () => {
  for (const [value, expected] of [
    ["192.0.2.9", "192.0.2.9"], [" 2001:0DB8:0:0:0:0:0:1 ", "2001:db8::1"], ["::ffff:192.0.2.9", "192.0.2.9"],
    ["0.0.0.0", "0.0.0.0"], ["224.0.0.1", "224.0.0.1"], ["::", "::"], ["FF02:0:0:0:0:0:0:1", "ff02::1"],
    ["::ffff:224.0.0.1", "224.0.0.1"], ["::ffff:0.0.0.0", "0.0.0.0"], ["::ffff:0", "::ffff:0"], ["::ffff:0:192.0.2.9", "::ffff:0:c000:209"],
  ]) assert.equal(normalizeFixedIP(value), expected, value);
  for (const value of ["", "[2001:db8::1]", "fe80::1%eth0", "192.0.2.1:443", "192.0.2.0/24", "host.invalid", "127.1", "2130706433", "001.2.3.4"]) assert.equal(normalizeFixedIP(value), null, value);
});

test("clicking the already checked fixed radio confirms manual text and keeps manual versus discrete failure semantics", async () => {
  persisted = { enabled: true, fixedIP: "192.0.2.9", operator: "" };
  let fail = false;
  const setter = async (next) => {
    writes.push({ ...next });
    if (fail) throw new Error("fixture update failed");
    persisted = { ...next };
  };
  const h = await mount({ SetWorkshopIPSettings: setter });
  const fixed = mode(h.form, "fixed");
  await typeIP(h.form, "192.0.2.8");
  await input(h.form).dispatch("blur", { relatedTarget: fixed });
  assert.deepEqual(writes, []);
  await fixed.click();
  await settle();
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "192.0.2.8", operator: "" }]);
  assert.equal(input(h.form).value, "192.0.2.8");

  fail = true;
  await typeIP(h.form, "192.0.2.7");
  await input(h.form).dispatch("blur", { relatedTarget: fixed });
  await fixed.click();
  await settle();
  assert.equal(input(h.form).value, "192.0.2.7", "a checked-radio manual confirmation failure preserves the typed address");
  assert.equal(mode(h.form, "fixed").checked, true);
  assert.equal(error(h.form).hidden, false);
  assert.deepEqual(persisted, { enabled: true, fixedIP: "192.0.2.8", operator: "" });
  assert.match(status(h.form).textContent, /192\.0\.2\.8/);

  h.leave();
  persisted = { enabled: true, fixedIP: "", operator: "" };
  const next = await mount({ SetWorkshopIPSettings: setter });
  await typeIP(next.form, "192.0.2.6");
  await choose(next.form, "fixed");
  await settle();
  assert.equal(mode(next.form, "auto").checked, true, "a newly chosen fixed mode is still a discrete action and rolls back on failure");
  assert.equal(input(next.form).value, "");
  assert.equal(error(next.form).hidden, false);
  assert.deepEqual(writes, [
    { enabled: true, fixedIP: "192.0.2.8", operator: "" },
    { enabled: true, fixedIP: "192.0.2.7", operator: "" },
    { enabled: true, fixedIP: "192.0.2.6", operator: "" },
  ]);
});

test("leaving the card after a trigger focus transfer confirms once while internal focus changes do not", async () => {
  const gate = Promise.withResolvers();
  const h = await mount({ SetWorkshopIPSettings: async (next) => { writes.push({ ...next }); await gate.promise; persisted = { ...next }; } });
  await fixedDraft(h.form, "192.0.2.9");
  await input(h.form).dispatch("blur", { relatedTarget: trigger(h.form) });
  await h.form.dispatch("focusout", { target: input(h.form), relatedTarget: trigger(h.form) });
  await trigger(h.form).click();
  assert.deepEqual(writes, []);
  const sidebar = new Element("button");
  document.body.append(sidebar);
  const pending = h.form.dispatch("focusout", { target: trigger(h.form), relatedTarget: sidebar });
  await settle();
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "192.0.2.9", operator: "" }]);
  await h.form.dispatch("focusout", { target: trigger(h.form), relatedTarget: sidebar });
  await input(h.form).dispatch("blur", { relatedTarget: sidebar });
  await h.form.dispatch("submit");
  assert.equal(writes.length, 1, "focusout, blur and Enter cannot duplicate an in-flight confirmation");
  gate.resolve();
  await pending;
  await settle();
  await h.form.dispatch("focusout", { relatedTarget: sidebar });
  assert.equal(writes.length, 1);
  assert.deepEqual(persisted, { enabled: true, fixedIP: "192.0.2.9", operator: "" });
});

test("a queued disable preserves the newest confirmed fixed IP instead of its stale page snapshot", async () => {
  persisted = { enabled: true, fixedIP: "192.0.2.9", operator: "" };
  const gate = Promise.withResolvers();
  const setter = async (next) => {
    writes.push({ ...next });
    if (writes.length === 1) await gate.promise;
    persisted = { ...next };
  };
  const old = await mount({ SetWorkshopIPSettings: setter });
  await typeIP(old.form, "192.0.2.8");
  const first = input(old.form).dispatch("blur");
  await settle();
  old.leave();
  const latest = await mount({ SetWorkshopIPSettings: setter });
  assert.equal(input(latest.form).value, "192.0.2.9", "the new page initially reads the last committed pair");
  const second = setEnabled(latest.form, false);
  await settle();
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "192.0.2.8", operator: "" }]);
  gate.resolve();
  await first;
  await second;
  await settle();
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "192.0.2.8", operator: "" }, { enabled: false, fixedIP: "192.0.2.8", operator: "" }]);
  assert.deepEqual(persisted, { enabled: false, fixedIP: "192.0.2.8", operator: "" });
  assert.equal(toggle(latest.form).checked, false);
  assert.equal(mode(latest.form, "fixed").checked, true);
  assert.equal(input(latest.form).value, "192.0.2.8");
  assert.equal(getConfig().workshopPreferredIP, false);
  assert.equal(getConfig().workshopFixedIP, "192.0.2.8");
  assert.equal(genericSaves, 0);
});

test("operators default to unspecified in old settings and remain saved through mode changes", async () => {
  delete persisted.operator;
  const h = await mount();
  assert.equal(autoTools(h.form).hidden, false);
  assert.equal(selectedOperator(h.form).dataset.value, "");
  assert.deepEqual(operatorOptions(h.form).map((option) => option.dataset.value), ["", "电信", "移动", "联通"]);
  await setOperator(h.form, "联通");
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "", operator: "联通" }]);
  assert.equal(getConfig().workshopIPOperator, "联通");

  await typeIP(h.form, "192.0.2.9");
  await choose(h.form, "fixed");
  assert.equal(autoTools(h.form).hidden, true);
  assert.deepEqual(persisted, { enabled: true, fixedIP: "192.0.2.9", operator: "联通" });
  await choose(h.form, "auto");
  assert.equal(autoTools(h.form).hidden, false);
  await setEnabled(h.form, false);
  assert.equal(autoTools(h.form).hidden, true);
  assert.equal(reselect(h.form).disabled, true);
  await setEnabled(h.form, true);
  h.leave();
  const latest = await mount();
  assert.equal(selectedOperator(latest.form).dataset.value, "联通");
  await setOperator(latest.form, "");
  assert.deepEqual(persisted, { enabled: true, fixedIP: "", operator: "" });
});

test("the themed operator list preserves selection and supports keyboard navigation and dismissal", async () => {
  persisted.operator = "移动";
  const h = await mount();
  const button = operator(h.form);
  const popup = operatorMenu(h.form);
  const [unspecified, telecom, mobile, unicom] = operatorOptions(h.form);
  assert.equal(button.classList.contains("select-trigger"), true);
  assert.equal(popup.classList.contains("select-menu"), true);
  assert.equal(button.getAttribute("aria-controls"), popup.id);
  assert.equal(button.getAttribute("aria-expanded"), "false");
  assert.equal(popup.classList.contains("hidden"), true);

  await button.dispatch("keydown", { key: "ArrowDown" });
  assert.equal(button.getAttribute("aria-expanded"), "true");
  assert.equal(popup.classList.contains("hidden"), false);
  assert.equal(document.activeElement, mobile);
  assert.equal(selectedOperator(h.form), mobile);
  await popup.dispatch("keydown", { target: mobile, key: "ArrowDown" });
  assert.equal(document.activeElement, unicom);
  await popup.dispatch("keydown", { target: unicom, key: "ArrowDown" });
  assert.equal(document.activeElement, unspecified);
  await popup.dispatch("keydown", { target: unspecified, key: "End" });
  assert.equal(document.activeElement, unicom);
  await popup.dispatch("keydown", { target: unicom, key: "Home" });
  assert.equal(document.activeElement, unspecified);
  await popup.dispatch("keydown", { target: unspecified, key: "Escape" });
  assert.equal(button.getAttribute("aria-expanded"), "false");
  assert.equal(document.activeElement, button);
  assert.deepEqual(writes, []);

  await button.click();
  await telecom.click();
  assert.equal(selectedOperator(h.form), telecom);
  assert.equal(button.getAttribute("aria-expanded"), "false");
  assert.equal(document.activeElement, button);
  assert.deepEqual(writes, [{ enabled: true, fixedIP: "", operator: "电信" }]);

  await button.click();
  await choose(h.form, "fixed");
  assert.equal(popup.classList.contains("hidden"), true);
  assert.equal(autoTools(h.form).hidden, true);
});

async function mountDownloadSettings() {
  const h = await mount();
  h.panel.classList.add("settings-panel");
  appendDownloadLimitSettings(h.container, {
    isCurrentRender: () => h.container.isConnected,
    showNotification: (...args) => notifications.push(args),
    showError: (error) => notifications.push([error, "error"]),
  });
  const button = h.panel.querySelector("#settings-max-concurrent-downloads");
  const popup = h.panel.querySelector("#settings-max-concurrent-downloads-menu");
  assert.ok(button && popup, "the download setting must render a dropdown trigger and a separate listbox");
  const options = popup.querySelectorAll('[role="option"]');
  function checkCount(count) {
    assert.equal(button.value, String(count));
    assert.equal(button.querySelector("#settings-max-concurrent-downloads-value").textContent, `${count} 个`);
    for (const option of options) {
      const selected = option.dataset.value === String(count);
      assert.equal(option.getAttribute("aria-selected"), String(selected));
      assert.equal(option.classList.contains("active"), selected);
    }
  }
  return { ...h, button, popup, options, checkCount };
}

test("download count shares the operator dropdown and saves numeric preferences without changing the operator", async () => {
  const saved = [];
  globalThis.__preferredIPTest.SaveAppConfig = async (config) => saved.push(structuredClone(config));
  const stale = getConfig();
  const h = await mountDownloadSettings();
  const { button, popup, options } = h;
  assert.equal(button.tagName, "button");
  assert.equal(button.classList.contains("select-trigger"), true);
  assert.equal(button.closest(".single-select-dropdown").contains(popup), true);
  assert.equal(popup.classList.contains("select-menu"), true);
  assert.equal(popup.getAttribute("role"), "listbox");
  assert.equal(button.getAttribute("aria-controls"), popup.id);
  assert.equal(button.getAttribute("aria-labelledby"), "settings-download-limit-label settings-max-concurrent-downloads-value");
  assert.equal(h.panel.querySelector("#" + popup.getAttribute("aria-labelledby")).textContent, "同时下载任务数");
  assert.equal(h.panel.querySelector("#" + button.getAttribute("aria-describedby")).textContent,
    "超过上限的任务会排队。多个任务会共享带宽，调高并不一定能更快下完，反而可能让每个文件下载得更慢。");
  assert.deepEqual(options.map((option) => option.dataset.value), ["1", "2", "3", "4", "5", "6", "7", "8"]);
  assert.ok(options.every((option) => option.tagName === "button" && option.classList.contains("select-option")));
  h.checkCount(3);
  assert.deepEqual(saved, []);
  await button.click();
  await options[7].click();
  h.checkCount(8);
  assert.equal(document.activeElement, button);
  assert.equal(button.getAttribute("aria-expanded"), "false");
  assert.equal(popup.classList.contains("hidden"), true);
  assert.equal(notifications.at(-1)[1], "success");
  assert.equal(selectedOperator(h.form).dataset.value, "");
  assert.deepEqual(writes, []);
  assert.equal(saved[0].maxConcurrentDownloads, 8);
  assert.equal(saved[0].theme, "dark");
  await saveConfig({ ...stale, theme: "light" });
  assert.equal(saved[1].maxConcurrentDownloads, 8);
  h.leave();
  globalThis.__preferredIPTest.GetAppConfig = async () => saved[1];
  await initConfig();
  (await mountDownloadSettings()).checkCount(8);
});

test("download list supports keyboard navigation and outside dismissal without saving a draft", async () => {
  const h = await mountDownloadSettings();
  const { button, popup, options } = h;
  assert.equal(button.getAttribute("aria-expanded"), "false");
  await button.dispatch("keydown", { key: "ArrowDown" });
  assert.equal(button.getAttribute("aria-expanded"), "true");
  assert.equal(document.activeElement, options[2]);
  await popup.dispatch("keydown", { target: options[2], key: "ArrowUp" });
  assert.equal(document.activeElement, options[1]);
  await popup.dispatch("keydown", { target: options[1], key: "Escape" });
  assert.equal(popup.classList.contains("hidden"), true);
  assert.equal(document.activeElement, button);
  await button.click();
  assert.equal(popup.classList.contains("hidden"), false);
  document.dispatchEvent({ type: "click", target: operator(h.form) });
  assert.equal(button.getAttribute("aria-expanded"), "false");
  assert.equal(popup.classList.contains("hidden"), true);
  h.checkCount(3);
  assert.equal(genericSaves, 0);
});

test("the download menu fits a short panel and closes when its trigger scrolls out of view", async () => {
  const { button, popup, panel } = await mountDownloadSettings();
  const dropdown = button.closest(".single-select-dropdown");
  panel.bounds = { top: 100, bottom: 380, height: 280 };
  dropdown.bounds = { top: 290, bottom: 320, height: 30 };
  popup.bounds = { height: 260 };
  await button.click();
  assert.equal(popup.classList.contains("settings-menu-up"), true);
  const height = Number.parseFloat(popup.style.maxHeight);
  assert.ok(height > 0 && height <= 190);
  dropdown.bounds = { top: 50, bottom: 80, height: 30 };
  await panel.dispatch("scroll");
  assert.equal(button.getAttribute("aria-expanded"), "false");
  assert.equal(popup.classList.contains("hidden"), true);
  assert.equal(genericSaves, 0);
});

test("a failed download save unlocks the dropdown and restores the selection across settings visits", async (t) => {
  t.mock.method(console, "error", () => {});
  updateConfigCache({ maxConcurrentDownloads: 6 });
  const first = await mountDownloadSettings();
  const gate = Promise.withResolvers();
  globalThis.__preferredIPTest.SaveAppConfig = () => gate.promise;
  await first.button.click();
  const saving = first.options[1].click();
  assert.equal(first.button.getAttribute("aria-disabled"), "true");
  assert.equal(first.button.classList.contains("is-disabled"), true);
  await first.button.click();
  assert.equal(first.popup.classList.contains("hidden"), true);
  first.leave();
  const current = await mountDownloadSettings();
  assert.equal(current.button.getAttribute("aria-disabled"), "true");
  updateConfigCache({ theme: "light" });
  gate.reject(new Error("disk full"));
  await saving;
  current.checkCount(6);
  assert.equal(current.button.getAttribute("aria-disabled"), "false");
  assert.equal(current.button.classList.contains("is-disabled"), false);
  assert.equal(getConfig().maxConcurrentDownloads, 6);
  assert.equal(getConfig().theme, "light");
  assert.deepEqual(notifications, []);
  await current.button.click();
  await current.options[0].click();
  assert.equal(notifications.at(-1)[1], "error");
  current.checkCount(6);
});

test("reselection blocks duplicate clicks while running and keeps the last IP visible on failure", async () => {
  const work = Promise.withResolvers();
  let selecting = true;
  let calls = 0;
  const h = await mount({
    IsSelectingIP: async () => selecting,
    ReselectWorkshopIP: () => { calls++; return work.promise; },
  });
  assert.equal(reselect(h.form).disabled, true, "automatic background selection also blocks this button");
  await reselect(h.form).click();
  assert.equal(calls, 0);
  selecting = false;
  await h.emit("ip_selection_end");
  assert.equal(reselect(h.form).disabled, false);

  const pending = reselect(h.form).click();
  await settle();
  assert.equal(reselect(h.form).disabled, true);
  assert.match(status(h.form).textContent, /正在优选/);
  await reselect(h.form).dispatch("click");
  assert.equal(calls, 1);
  work.reject("重新优选失败，请重试。");
  await pending;
  await settle();
  assert.equal(reselect(h.form).disabled, false);
  assert.match(error(h.form).textContent, /重新优选失败/);
  assert.equal(error(h.form).hidden, false);
  assert.match(status(h.form).textContent, /192\.0\.2\.4/);
});

test("a reselection result from an older operator leaves the current status and settings intact", async () => {
  const work = Promise.withResolvers();
  let best = "192.0.2.4";
  const h = await mount({
    ReselectWorkshopIP: () => work.promise,
    GetCurrentBestIPOption: async () => ({ ip: best, category: "已优选" }),
  });
  const pending = reselect(h.form).click();
  await settle();
  assert.equal(operator(h.form).getAttribute("aria-disabled"), "false", "the operator can change during a selection");
  await setOperator(h.form, "移动");
  best = "192.0.2.6";
  work.reject("旧设置的重新优选失败");
  await pending;
  await settle();
  assert.equal(selectedOperator(h.form).dataset.value, "移动");
  assert.equal(error(h.form).hidden, true);
  assert.match(status(h.form).textContent, /192\.0\.2\.6/);
  assert.deepEqual(notifications, []);
});
