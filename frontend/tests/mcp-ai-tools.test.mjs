import assert from "node:assert/strict";
import test from "node:test";
import { appendAIToolsPanel } from "../src/js/features/settings/ai-tools.js";

class Element {
  constructor(className = "") {
    this.className = className;
    this.children = [];
    this.listeners = new Map();
    this.dataset = {};
    this.attributes = {};
    this.isConnected = true;
    this.value = "";
    this.classList = {
      contains: (name) => this.className.split(" ").includes(name),
      toggle: (name, on) => {
        const names = new Set(this.className.split(" ").filter(Boolean));
        if (on) names.add(name);
        else names.delete(name);
        this.className = [...names].join(" ");
      },
    };
  }
  append(...nodes) { this.children.push(...nodes); }
  setAttribute(name, value) { this.attributes[name] = value; }
  focus() { this.focused = true; }
  addEventListener(type, handler, options = {}) {
    this.listeners.set(type, handler);
    options.signal?.addEventListener("abort", () => this.listeners.delete(type));
  }
  emit(type, event = {}) { return this.listeners.get(type)?.({ preventDefault() {}, ...event }); }
  matches(selector) {
    return selector.startsWith("#") ? this.id === selector.slice(1) : this.classList.contains(selector.slice(1));
  }
  querySelector(selector) {
    if (this.matches(selector)) return this;
    return this.children.map((child) => child.querySelector(selector)).find(Boolean) || null;
  }
  closest(selector) { return this.matches(selector) ? this : null; }
}

const url = (port) => "http://127.0.0.1:" + port + "/mcp";

function fixture({
  enabled = false,
  running = enabled,
  workshopAccess = false,
  modDownloadAccess = false,
  modReadAccess = false,
  modWriteAccess = false,
  hasToken = false,
  bindError,
  rotate,
} = {}) {
  const initialPort = 19528;
  const state = {
    settings: { port: initialPort, enabled, workshopAccess, modDownloadAccess, modReadAccess, modWriteAccess },
    running, hasToken, url: url(initialPort), error: bindError,
  };
  const checkedUpdates = [];
  const copied = [];
  const document = new Element();
  document.createElement = () => new Element();
  const layout = new Element();
  const sidebar = new Element("settings-sidebar");
  const panels = new Element("settings-panels-track");
  const otherTab = new Element("settings-nav-item");
  sidebar.append(otherTab);
  layout.append(sidebar, panels);
  globalThis.document = document;
  globalThis.window = {
    go: { app: { App: {
      async GetMCPStatus() { return structuredClone(state); },
      async SetMCPSettings(settings) {
        checkedUpdates.push(structuredClone(settings));
        if (settings.enabled && settings.port === 19529) {
          state.error = "测试监听端口已占用。";
        } else {
          Object.assign(state, {
            settings: structuredClone(settings),
            url: url(settings.port),
            running: settings.enabled,
            error: undefined,
          });
        }
        return structuredClone(state);
      },
      async RotateMCPToken() {
        const value = await rotate?.() || "fixture-only-token";
        state.hasToken = true;
        return value;
      },
    } } },
    runtime: { ClipboardSetText: async (text) => { copied.push(text); return true; } },
  };
  appendAIToolsPanel(layout, { isCurrentRender: () => true, showNotification() {} });
  const nav = sidebar.children.at(-1);
  const panel = panels.children[0];
  panel.classList.toggle("active", true);
  const find = (suffix) => panel.querySelector("#settings-mcp-" + suffix);
  async function editPort(value) {
    const input = find("port");
    input.value = value;
    await input.emit("input");
  }
  function setChecked(suffix, checked) {
    const input = find(suffix);
    input.checked = checked;
    return input.emit("change");
  }
  return {
    state, checkedUpdates, copied, document, layout, find, editPort, setChecked,
    refresh: () => nav.emit("click"),
    setEnabled: (value) => setChecked("enabled", value),
    leaveTab() {
      panel.classList.toggle("active", false);
      return sidebar.emit("click", { target: otherTab });
    },
    returnToTab() {
      panel.classList.toggle("active", true);
      return nav.emit("click");
    },
    submitPort: () => panel.querySelector(".settings-mcp-section").querySelector(".settings-mcp-row").emit("submit"),
  };
}

test.after(() => {
  delete globalThis.document;
  delete globalThis.window;
});

test("workshop access reuses the MOD list checkbox and keeps its saved selection while MCP is off", async () => {
  const ui = fixture({ enabled: true, workshopAccess: true });
  await ui.refresh();
  const check = ui.find("workshop-access");
  const permission = ui.layout.querySelector(".settings-mcp-permission");
  const label = permission.querySelector(".settings-mcp-permission-option");
  assert.equal(label.children[0], check);
  assert.equal(check.type, "checkbox");
  assert.equal(check.className, "file-checkbox");
  assert.equal(check.disabled, false);

  await ui.setEnabled(false);
  assert.deepEqual(ui.checkedUpdates[0], { enabled: false, workshopAccess: true, modDownloadAccess: false, modReadAccess: false, modWriteAccess: false, port: 19528 });
  assert.equal(check.checked, true);
  assert.equal(check.disabled, true);
  assert.equal(permission.dataset.disabled, "true");
  assert.equal(ui.find("port").disabled, false);
});

test("MOD downloads are off for old settings and can be toggled independently from workshop access", async () => {
  const ui = fixture({ enabled: true });
  delete ui.state.settings.modDownloadAccess;
  await ui.refresh();

  const workshop = ui.find("workshop-access");
  const download = ui.find("mod-download-access");
  const permissionList = ui.layout.querySelector(".settings-mcp-permission-list");
  const [workshopCard, downloadCard] = permissionList.children;
  assert.equal(downloadCard.className, workshopCard.className);
  assert.equal(downloadCard.querySelector(".settings-mcp-permission-option").children[0], download);
  assert.equal(download.className, "file-checkbox");
  assert.equal(download.type, "checkbox");
  assert.equal(download.checked, false);
  assert.equal(download.disabled, false);
  assert.equal(ui.find("mod-download-title").textContent, "MOD 下载");
  assert.equal(download.attributes["aria-labelledby"], ui.find("mod-download-title").id);
  assert.equal(download.attributes["aria-describedby"], ui.find("mod-download-description").id);

  await ui.setChecked("mod-download-access", true);
  assert.equal(workshop.checked, false);
  assert.equal(download.checked, true);
  await ui.setChecked("workshop-access", true);
  assert.equal(download.checked, true);
  await ui.setChecked("mod-download-access", false);
  assert.equal(workshop.checked, true);
  await ui.setChecked("mod-download-access", true);
  await ui.setEnabled(false);
  assert.equal(download.checked, true);
  assert.equal(download.disabled, true);
  assert.equal(downloadCard.dataset.disabled, "true");
  await ui.setEnabled(true);
  assert.equal(download.checked, true);
  assert.equal(download.disabled, false);
  assert.deepEqual(ui.checkedUpdates, [
    { enabled: true, workshopAccess: false, modDownloadAccess: true, port: 19528 },
    { enabled: true, workshopAccess: true, modDownloadAccess: true, port: 19528 },
    { enabled: true, workshopAccess: true, modDownloadAccess: false, port: 19528 },
    { enabled: true, workshopAccess: true, modDownloadAccess: true, port: 19528 },
    { enabled: false, workshopAccess: true, modDownloadAccess: true, port: 19528 },
    { enabled: true, workshopAccess: true, modDownloadAccess: true, port: 19528 },
  ].map((settings) => ({ ...settings, modReadAccess: false, modWriteAccess: false })));
});

test("local MOD permissions default off, and changing read access preserves workshop and download permissions", async () => {
  const ui = fixture({ enabled: true, workshopAccess: true, modDownloadAccess: true });
  delete ui.state.settings.modReadAccess;
  delete ui.state.settings.modWriteAccess;
  await ui.refresh();

  const read = ui.find("mod-read-access");
  const write = ui.find("mod-write-access");
  assert.equal(ui.find("mod-read-title").textContent, "查看本地 MOD");
  assert.equal(ui.find("mod-write-title").textContent, "修改本地 MOD");
  assert.equal(read.checked, false);
  assert.equal(read.disabled, false);
  assert.equal(write.checked, false);
  assert.equal(write.disabled, true);

  await ui.setChecked("mod-read-access", true);
  assert.equal(write.disabled, false);
  await ui.setChecked("mod-write-access", true);
  assert.equal(write.checked, true);
  assert.equal(ui.find("workshop-access").checked, true);
  assert.equal(ui.find("mod-download-access").checked, true);

  await ui.setEnabled(false);
  assert.equal(read.checked, true);
  assert.equal(write.checked, true);
  await ui.setEnabled(true);
  await ui.setChecked("mod-read-access", false);
  assert.equal(write.checked, false);
  assert.equal(write.disabled, true);
  assert.deepEqual(ui.checkedUpdates.at(-1), {
    enabled: true, workshopAccess: true, modDownloadAccess: true, modReadAccess: false, modWriteAccess: false, port: 19528,
  });

  await ui.setChecked("mod-read-access", true);
  assert.equal(write.checked, false);
  assert.equal(write.disabled, false);
});

test("port input validates without a save and can save a valid port with the service off", async () => {
  const ui = fixture({ modDownloadAccess: true, modReadAccess: true, modWriteAccess: true });
  await ui.refresh();
  assert.equal(ui.find("port").value, "19528");
  for (const value of ["0", "-1", "65536", "1e3", "8080.5"]) {
    await ui.editPort(value);
    await ui.submitPort();
    assert.equal(ui.find("port").attributes["aria-invalid"], "true");
    assert.ok(!ui.find("error").hidden);
  }
  assert.equal(ui.checkedUpdates.length, 0);
  await ui.editPort("24680");
  await ui.submitPort();
  assert.deepEqual(ui.checkedUpdates[0], { enabled: false, workshopAccess: false, modDownloadAccess: true, modReadAccess: true, modWriteAccess: true, port: 24680 });
  assert.equal(ui.find("address").textContent, url(24680));
  await ui.find("copy-address").emit("click");
  assert.deepEqual(ui.copied, [url(24680)]);
});

test("a failed port move keeps the old listener and lets the user restore or retry the draft", async () => {
  const ui = fixture({ enabled: true, workshopAccess: true });
  await ui.refresh();
  await ui.editPort("19529");
  await ui.submitPort();
  assert.equal(ui.find("state").textContent, "运行中");
  assert.equal(ui.find("address").textContent, url(19528));
  assert.equal(ui.find("port").value, "19529");
  assert.ok(!ui.find("error").hidden);
  assert.equal(ui.find("save-port").disabled, false);
  await ui.find("copy-address").emit("click");
  assert.deepEqual(ui.copied, [url(19528)]);

  await ui.find("restore-port").emit("click");
  assert.equal(ui.find("port").value, "19528");
  await ui.editPort("19530");
  await ui.submitPort();
  assert.equal(ui.find("port").value, "19530");
  assert.equal(ui.find("address").textContent, url(19530));
  assert.equal(ui.find("error").hidden, true);
});

test("a saved port can be retried when startup binding failed", async () => {
  const ui = fixture({ enabled: true, running: false, bindError: "测试监听端口已占用。" });
  await ui.refresh();
  assert.equal(ui.find("state").textContent, "启动失败");
  assert.equal(ui.find("port").disabled, false);
  assert.equal(ui.find("save-port").textContent, "重试绑定");
  await ui.submitPort();
  assert.equal(ui.find("address").textContent, url(19528));
  assert.equal(ui.find("state").textContent, "运行中");
});

test("only fresh credentials can be copied, and the AI prompt is built locally at click from saved address", async () => {
  const fixtureToken = "fixture-only-token";
  const ui = fixture({ modReadAccess: true, modWriteAccess: true, rotate: async () => fixtureToken });
  await ui.refresh();
  const actions = ui.layout.querySelector(".settings-mcp-fresh-actions");
  const secret = ui.layout.querySelector(".settings-mcp-token");
  assert.equal(actions.hidden, true);
  await ui.find("rotate-token").emit("click");
  assert.ok(secret.value === fixtureToken, "new token should be shown only in the current visit");
  assert.equal(actions.hidden, false);
  assert.deepEqual(ui.copied, []);
  await ui.editPort("23456");
  await ui.find("copy-address").emit("click");
  assert.deepEqual(ui.copied, [url(19528)]);
  await ui.find("copy-token").emit("click");
  assert.ok(ui.copied[1] === fixtureToken, "copy token should contain only the token");
  await ui.find("copy-prompt").emit("click");
  const prompt = ui.copied[2];
  assert.ok(prompt.split("\n", 1)[0] === "请添加名为 LytVPK 的 MCP 服务器。", "copy prompt should start with the direct setup request");
  for (const word of [
    url(19528), "Streamable HTTP", "Authorization: Bearer " + fixtureToken, "tools/list", "不要回显",
    "workshop_list_filters", "workshop_search", "workshop_get_item", "workshop_get_images",
    "开启 MOD 下载时", "workshop_resolve", "workshop_enqueue_downloads", "workshop_get_download_status",
    "mod_list", "mod_list_tags", "mod_set_enabled", "mod_set_tags", "mod_rename", "获取库内 ID", "传入 confirmed: true",
    "workshop_resolve 的 items", "请我确认是否允许替换", "等我在对话中明确确认要下载的条目",
    "本批解析返回的 resolve_id 和本批确认下载的 workshop_ids",
    "只将我明确同意替换的已选条目填入 replace_workshop_ids", "workshop_get_download_status 的 task_ids",
  ]) {
    assert.ok(prompt.includes(word), "copy prompt omitted a required configuration instruction");
  }
  assert.equal(ui.find("mod-read-access").checked, true);
  assert.equal(ui.find("mod-write-access").checked, true);
  assert.ok(!prompt.includes("23456"), "copy prompt used the unsaved port");
  await ui.document.emit("app:page-change", { detail: { page: "mods" } });
  assert.equal(actions.hidden, true);
  assert.equal(secret.value, "");
  await ui.find("copy-prompt").emit("click");
  assert.equal(ui.copied.length, 3);
});

test("a token reply received after returning to the tab cannot appear in the later visit", async () => {
  const gate = Promise.withResolvers();
  const ui = fixture({ rotate: () => gate.promise });
  await ui.refresh();
  const request = ui.find("rotate-token").emit("click");
  await ui.leaveTab();
  await ui.returnToTab();
  gate.resolve("delayed-fixture-token");
  await request;
  assert.equal(ui.layout.querySelector(".settings-mcp-fresh-actions").hidden, true);
  assert.equal(ui.layout.querySelector(".settings-mcp-token").value, "");
  assert.equal(ui.find("rotate-token").textContent, "重置令牌");
  assert.deepEqual(ui.copied, []);
});
