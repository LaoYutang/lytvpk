import assert from "node:assert/strict";
import test from "node:test";
import { switchAppPage } from "../src/js/core/ui-shell.js";
import {
  applyServerDisplayMode,
  applyServerSearch,
  configureServers,
  fetchServerInfo,
  getServers,
  initServerStorage,
  refreshAllServers,
  renderServers,
  setServerSort,
  setupServerActionMenu,
  setupServerModalListeners,
} from "../src/js/features/servers/servers.js";
import { setupFormModalListeners } from "../src/js/features/servers/form-modal.js";

class Element {
  constructor(tagName = "div") {
    this.tagName = tagName;
    this.children = [];
    this.dataset = {};
    this.attributes = new Map();
    this.listeners = new Map();
    this.style = {};
    this.className = "";
    this.value = "";
    this.classList = {
      contains: (name) => this.className.split(/\s+/).includes(name),
      toggle: (name, active = !this.classList.contains(name)) => {
        const names = new Set(this.className.split(/\s+/).filter(Boolean));
        if (active) names.add(name); else names.delete(name);
        this.className = [...names].join(" ");
        return active;
      },
      add: (...names) => names.forEach((name) => this.classList.toggle(name, true)),
      remove: (...names) => names.forEach((name) => this.classList.toggle(name, false)),
    };
  }
  set innerHTML(_) { throw new Error("Server rendering must create DOM nodes"); }
  set textContent(value) {
    this.replaceChildren();
    this.value = String(value ?? "");
  }
  get textContent() { return this.value + this.children.map((child) => child.textContent).join(""); }
  get isConnected() { return this === document.body || Boolean(this.parentElement?.isConnected); }
  append(...nodes) { nodes.forEach((node) => this.appendChild(node)); }
  appendChild(node) {
    node.remove();
    node.parentElement = this;
    this.children.push(node);
    return node;
  }
  insertBefore(node, reference) {
    if (reference == null) return this.appendChild(node);
    if (node === reference) return node;
    node.remove();
    const index = this.children.indexOf(reference);
    assert.notEqual(index, -1, "reference must be a child");
    this.children.splice(index, 0, node);
    node.parentElement = this;
    return node;
  }
  remove() {
    if (this.parentElement) this.parentElement.children.splice(this.parentElement.children.indexOf(this), 1);
    this.parentElement = null;
  }
  replaceChildren(...nodes) {
    for (const child of [...this.children]) child.remove();
    this.value = "";
    this.append(...nodes);
  }
  setAttribute(name, value) { this.attributes.set(name, String(value)); }
  removeAttribute(name) { this.attributes.delete(name); }
  focus() { document.activeElement = this; }
  showModal() { this.open = true; }
  close() { this.open = false; }
  addEventListener(name, callback) { this.listeners.set(name, callback); }
  matches(selector) {
    if (selector.includes(", ")) return selector.split(", ").some((part) => this.matches(part));
    if (selector === ".modal:not(.hidden)") return this.matches(".modal") && !this.matches(".hidden");
    if (selector === "dialog[open]") return this.tagName === "dialog" && this.open;
    if (selector === "[data-server-view-mode]") return "serverViewMode" in this.dataset;
    if (selector.startsWith("#")) return this.id === selector.slice(1);
    const [tag, ...classes] = selector.split(".");
    return (!tag || this.tagName === tag) && classes.every((name) => this.classList.contains(name));
  }
  querySelectorAll(selector) {
    return this.children.flatMap((child) => [
      ...(child.matches(selector) ? [child] : []), ...child.querySelectorAll(selector),
    ]);
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  closest(selector) {
    return this.matches(selector) ? this : this.parentElement?.closest(selector) || null;
  }
  getBoundingClientRect() { return { top: 0, bottom: 40, right: 240 }; }
  cloneNode(deep) {
    const clone = new Element(this.tagName);
    clone.className = this.className;
    clone.value = this.value;
    if (deep) this.children.forEach((child) => clone.appendChild(child.cloneNode(true)));
    return clone;
  }
}

let list;
let config;
let storage;
let queries;
let query;
let lookupMap;
let parsedIcons;
let connections;
let playerQueries;
let clipboardWrites;
let clipboardWrite;
let feedback;
let confirmAction;
let appendBatch;
let saveSnapshot;

function server(overrides = {}) {
  return { id: "favorite-one", name: "Favorite server", address: "127.0.0.1:27015", ...overrides };
}
function status(overrides = {}) {
  return { name: "Reported server", mode: "coop", map: "c1m1_hotel", players: 4, max_players: 8, ...overrides };
}
async function settle() { for (let index = 0; index < 8; index++) await Promise.resolve(); }
function row() { return list.querySelector("li.server-item"); }
function count(item = row()) { return item.querySelector(".server-population-count").textContent; }
function label(item = row()) { return item.querySelector(".server-population-label").textContent; }

test.beforeEach(async (t) => {
  t.mock.method(console, "error", () => {});
  const body = new Element("body");
  list = new Element("ul");
  list.id = "server-list";
  body.appendChild(list);
  for (const id of [
    "server-search-input", "global-dropdown",
    "server-form-modal", "server-form-title", "form-server-name", "form-server-address", "form-server-weight",
    "open-add-server-modal-btn", "close-server-form-modal-btn", "cancel-server-form-btn",
    "save-server-form-btn", "global-edit-server-btn", "global-delete-server-btn", "global-details-server-btn",
    "server-details-modal", "details-server-name", "server-details-loading",
    "server-details-content", "details-map", "details-players", "details-player-list",
  ]) {
    const node = new Element();
    node.id = id;
    if (id.endsWith("modal") || id === "global-dropdown") node.classList.add("hidden");
    body.appendChild(node);
  }
  globalThis.window = new EventTarget();
  globalThis.document = {
    body,
    createElement: (tag) => new Element(tag),
    importNode: (node, deep) => node.cloneNode(deep),
    querySelectorAll: (selector) => body.querySelectorAll(selector),
    getElementById: (id) => body.querySelector(`#${id}`),
  };
  parsedIcons = [];
  globalThis.DOMParser = class {
    parseFromString(source, type) {
      parsedIcons.push({ source, type });
      const svg = new Element("svg");
      svg.className = source.match(/class="([^"]*)"/)?.[1] || "";
      return { documentElement: svg };
    }
  };
  config = { displayMode: "card", serverDisplayMode: "list" };
  storage = { servers: [server()], recentServers: [] };
  queries = [];
  connections = [];
  playerQueries = [];
  clipboardWrites = [];
  feedback = [];
  confirmAction = undefined;
  clipboardWrite = async (address) => { clipboardWrites.push(address); };
  saveSnapshot = async (next) => { storage = structuredClone(next); };
  query = async () => status();
  lookupMap = async (code) => code;
  configureServers({
    getConfig: () => config,
    ClipboardSetText: (address) => clipboardWrite(address),
    showNotification: (message) => feedback.push({ type: "success", message }),
    showError: (message) => feedback.push({ type: "error", message }),
    showConfirmModal: (_, __, action) => { confirmAction = action; },
    GetServerStorage: async () => structuredClone(storage),
    SaveServerStorage: (next) => saveSnapshot(next),
    AddFavoriteServers: (rows) => appendBatch(rows),
    FetchServerInfo: (address) => { queries.push(address); return query(address); },
    FetchPlayerList: (address) => { playerQueries.push(address); return new Promise(() => {}); },
    ConnectToServer: async (address) => { connections.push(address); },
    GetMapName: (code) => lookupMap(code),
  });
  await initServerStorage();
});
test.after(() => {
  delete globalThis.window;
  delete globalThis.document;
  delete globalThis.DOMParser;
});

test("reported population is shown unchanged in both views, including capacity overflow and bots", async () => {
  query = async () => status({ players: 9, max_players: 8, bots: 7 });
  renderServers();
  await settle();
  assert.equal(count(), "9/8", "population must not subtract guessed bot counts or clamp to capacity");
  assert.equal(row().querySelector(".players-badge").textContent, "9/8");
  assert.equal(row().dataset.queryState, "online");
  assert.match(row().querySelector(".server-population").title, /可能包含机器人/);
  assert.doesNotMatch(row().textContent, /真人/);
  config.serverDisplayMode = "card";
  applyServerDisplayMode();
  assert.equal(count(), "9/8");
  assert.equal(config.displayMode, "card", "the Mod view remains independent");
});

test("copying a card address targets that favorite without opening details or querying players", async () => {
  config.serverDisplayMode = "card";
  renderServers();
  await settle();
  const button = row().querySelector(".copy-server-address-btn");
  let stopped = false;
  await button.listeners.get("click")({ stopPropagation() { stopped = true; } });
  assert.equal(stopped, true);
  assert.deepEqual(clipboardWrites, [server().address]);
  assert.equal(queries.length, 1);
  assert.equal(playerQueries.length, 0);
  assert.equal(document.getElementById("server-details-modal").classList.contains("hidden"), true);
  assert.deepEqual(feedback, [{ type: "success", message: "服务器地址已复制" }]);
});

test("clipboard failures show an error without reporting success", async () => {
  clipboardWrite = async () => { throw new Error("fixture clipboard unavailable"); };
  renderServers();
  await settle();
  await row().querySelector(".copy-server-address-btn").listeners.get("click")({ stopPropagation() {} });
  assert.equal(feedback.length, 1);
  assert.equal(feedback[0].type, "error");
  assert.match(feedback[0].message, /复制服务器地址失败/);
  assert.equal(playerQueries.length, 0);
});

test("the card subtitle uses literal live-server text and clears on query failure", async () => {
  const name = '<img src=x onerror="unexpected()">';
  query = async () => status({ name });
  renderServers();
  await settle();
  assert.equal(row().querySelector(".server-live-name").textContent, name);
  assert.equal(row().querySelector(".server-live-name").title, name);
  query = async () => { throw new Error("fixture timeout"); };
  await fetchServerInfo(server().address);
  assert.equal(row().querySelector(".server-live-name").textContent, "");
  assert.equal(label(), "查询失败");
});

test("zero population, a failed query and an unfinished retry remain distinct", async () => {
  query = async () => status({ players: 0 });
  renderServers();
  await settle();
  assert.equal(count(), "0/8");
  assert.equal(label(), "暂无玩家");
  assert.equal(row().dataset.queryState, "empty");

  query = async () => { throw new Error("fixture query timeout"); };
  await fetchServerInfo(server().address);
  assert.equal(count(), "—");
  assert.equal(label(), "查询失败");
  assert.equal(row().dataset.queryState, "error");
  assert.match(row().querySelector(".server-details").textContent, /刷新重试/);
  assert.equal(row().querySelector(".players-badge"), null, "stale zero must not survive a failed query");

  const retry = Promise.withResolvers();
  query = () => retry.promise;
  const pending = fetchServerInfo(server().address);
  assert.equal(count(), "—");
  assert.equal(label(), "查询中");
  assert.equal(row().querySelector(".server-details").attributes.get("aria-busy"), "true");
  retry.resolve(status({ players: 0 }));
  await pending;
  assert.equal(count(), "0/8");
  assert.equal(row().querySelector(".server-details").attributes.get("aria-busy"), "false");
});

test("favorite and live server text never becomes parsed HTML", async () => {
  const payload = '<img src=x onerror="globalThis.unexpected = true">';
  storage.servers = [server({ name: payload })];
  await initServerStorage();
  query = async () => status({ name: payload, mode: payload, map: payload });
  renderServers();
  await settle();
  assert.equal(row().querySelector(".server-name").textContent, payload);
  assert.equal(row().querySelector(".name-badge").textContent, payload);
  assert.equal(row().querySelector(".mode-badge").textContent, payload);
  assert.equal(row().querySelector(".map-badge").textContent, payload);
  assert.equal(row().querySelector("img"), null);
  assert.ok(parsedIcons.every(({ source, type }) => source.startsWith("<svg ") && type === "image/svg+xml"));
  assert.ok(parsedIcons.every(({ source }) => !source.includes(payload)));
});

for (const rejectOld of [false, true]) {
  test(`an older refresh ${rejectOld ? "failure" : "success"} cannot replace a newer population`, async () => {
    const old = Promise.withResolvers();
    const latest = Promise.withResolvers();
    query = () => old.promise;
    renderServers();
    query = () => latest.promise;
    const pending = fetchServerInfo(server().address);
    latest.resolve(status({ players: 6 }));
    await pending;
    assert.equal(count(), "6/8");
    if (rejectOld) old.reject(new Error("obsolete timeout"));
    else old.resolve(status({ players: 0 }));
    await settle();
    assert.equal(count(), "6/8");
    assert.equal(row().dataset.queryState, "online");
  });
}

test("a response for a removed row cannot alter its replacement at the same index", async () => {
  const old = Promise.withResolvers();
  query = () => old.promise;
  renderServers();
  const removed = row();
  storage.servers = [server({ id: "favorite-two", address: "127.0.0.2:27015", name: "Second server" })];
  await initServerStorage();
  query = async () => status({ players: 3 });
  renderServers();
  await settle();
  assert.equal(removed.isConnected, false);
  assert.equal(count(), "3/8");
  old.resolve(status({ players: 0 }));
  await settle();
  assert.equal(count(), "3/8");
  assert.equal(row().dataset.address, "127.0.0.2:27015");
  assert.equal(count(removed), "—", "detached content is not updated either");
});

test("view switches preserve row identity and pending work without sending more server queries", async () => {
  const pendingInfo = Promise.withResolvers();
  query = () => pendingInfo.promise;
  renderServers();
  const original = row();
  assert.equal(queries.length, 1);
  assert.equal(list.classList.contains("server-list-card"), false, "Mod card mode does not affect servers");
  config.serverDisplayMode = "card";
  applyServerDisplayMode();
  assert.equal(row(), original);
  assert.equal(list.classList.contains("server-list-card"), true);
  assert.equal(label(), "查询中");
  assert.equal(queries.length, 1);
  pendingInfo.resolve(status({ players: 5 }));
  await settle();
  assert.equal(count(), "5/8");
  const map = row().querySelector(".map-badge");
  config.serverDisplayMode = "list";
  applyServerDisplayMode();
  assert.equal(row(), original);
  assert.equal(row().querySelector(".map-badge"), map);
  assert.equal(count(), "5/8");
  assert.equal(queries.length, 1);
  assert.equal(list.classList.contains("server-list-card"), false);
  assert.equal(row().tabIndex, -1);
});

test("late map metadata does not replace metadata from a refreshed server query", async () => {
  const oldMapName = Promise.withResolvers();
  lookupMap = () => oldMapName.promise;
  renderServers();
  await settle();
  const originalMap = row().querySelector(".map-badge");
  const pendingName = originalMap.listeners.get("click")({ stopPropagation() {} });
  assert.equal(originalMap.textContent, "解析中...");
  query = async () => status({ map: "c2m1_highway" });
  await fetchServerInfo(server().address);
  const currentMap = row().querySelector(".map-badge");
  oldMapName.resolve("Obsolete map title");
  await pendingName;
  assert.equal(originalMap.isConnected, false);
  assert.equal(currentMap.textContent, "c2m1_highway");
});

test("empty favorites render a single empty state without population or queries", async () => {
  storage.servers = [];
  await initServerStorage();
  config.serverDisplayMode = "card";
  renderServers();
  assert.equal(list.children.length, 1);
  assert.match(list.children[0].textContent, /还没有收藏服务器/);
  assert.equal(list.querySelector(".server-population"), null);
  assert.equal(queries.length, 0);
});

test("card click and keyboard open details while list mode preserves double-click behavior", async () => {
  renderServers();
  await settle();
  const item = row();
  const name = item.querySelector(".server-name");
  const modal = document.getElementById("server-details-modal");
  const trigger = (type, target = name, extra = {}) => item.listeners.get(type)({ target, ...extra });
  assert.equal(playerQueries.length, 0, "cards do not fetch player names while rendering");
  trigger("click");
  assert.equal(modal.classList.contains("hidden"), true);
  assert.equal(queries.length, 1);
  trigger("dblclick");
  assert.equal(document.getElementById("details-server-name").textContent, server().name);
  assert.equal(modal.classList.contains("hidden"), false);
  assert.equal(queries.length, 2);

  modal.classList.add("hidden");
  config.serverDisplayMode = "card";
  applyServerDisplayMode();
  trigger("dblclick");
  assert.equal(modal.classList.contains("hidden"), true);
  trigger("click");
  assert.equal(modal.classList.contains("hidden"), false);
  assert.equal(queries.length, 3);
  trigger("click", item.querySelector(".connect-server-btn"));
  trigger("click", item.querySelector(".map-badge"));
  assert.equal(queries.length, 3, "nested operation buttons never open server details");

  let prevented = false;
  trigger("keydown", item, { key: "Enter", preventDefault() { prevented = true; } });
  assert.equal(prevented, true);
  assert.equal(queries.length, 4);
  assert.ok(queries.every((address) => address === server().address));
  await settle();
});

test("search hides rows without changing weight order or operation targets", async () => {
  const alpha = server({ name: "Alpha", weight: 10 });
  const bravo = server({ id: "bravo", address: "127.0.0.2:27015", name: "Bravo", weight: 30 });
  const another = server({ id: "alpha-two", address: "127.0.0.3:27015", name: "Alpha Two", weight: 0 });
  storage.servers = [alpha, bravo, another];
  await initServerStorage();
  renderServers();
  await settle();
  const original = document.querySelectorAll("li.server-item");
  assert.deepEqual(original.map((item) => item.dataset.address), [bravo.address, alpha.address, another.address]);
  config.serverDisplayMode = "card";
  applyServerDisplayMode();
  document.getElementById("server-search-input").value = "  aLPHa  ";
  applyServerSearch();
  assert.equal(original[0].classList.contains("hidden"), true);
  assert.equal(original[1].classList.contains("hidden"), false);
  assert.equal(original[2].classList.contains("hidden"), false);
  assert.equal(queries.length, 3, "filtering does not query servers again");

  const visible = original[1];
  const more = visible.querySelector(".server-more-btn");
  more.listeners.get("click")({ stopPropagation() {} });
  assert.equal(document.getElementById("global-dropdown").dataset.serverKey, "id:" + alpha.id);
  const connect = visible.querySelector(".connect-server-btn");
  connect.listeners.get("click")({ target: connect });
  await settle();
  assert.deepEqual(connections, [alpha.address]);
  visible.listeners.get("click")({ target: visible.querySelector(".server-name") });
  assert.equal(document.getElementById("details-server-name").textContent, alpha.name);
  assert.equal(queries.at(-1), alpha.address);

  document.getElementById("server-search-input").value = "";
  applyServerSearch();
  assert.deepEqual(document.querySelectorAll("li.server-item"), original, "clearing search restores the same nodes in their existing order");
  assert.ok(original.every((item) => !item.classList.contains("hidden")));
  assert.equal(document.getElementById("server-search-empty").classList.contains("hidden"), true);
  await settle();
});

test("search matches live server names as queries finish and keeps no-match distinct from no favorites", async () => {
  const gate = Promise.withResolvers();
  query = () => gate.promise;
  document.getElementById("server-search-input").value = "nightfall";
  renderServers();
  const item = row();
  assert.equal(item.classList.contains("hidden"), true);
  assert.equal(document.getElementById("server-search-empty").classList.contains("hidden"), false);
  assert.match(document.getElementById("server-search-empty").textContent, /没有匹配/);
  gate.resolve(status({ name: "Nightfall Hub" }));
  await settle();
  assert.equal(item.classList.contains("hidden"), false);
  assert.equal(document.getElementById("server-search-empty").classList.contains("hidden"), true);
  assert.equal(queries.length, 1);
  config.serverDisplayMode = "card";
  applyServerDisplayMode();
  assert.equal(item.classList.contains("hidden"), false);
  assert.equal(document.getElementById("server-search-input").value, "nightfall");
});

test.describe("favorite server toolbar", () => {
  let button;
  const alpha = server({ name: "Alpha" });
  const bravo = server({ id: "b", name: "Bravo", address: "127.0.0.2:27015" });

  function press(options = {}) {
    const event = Object.assign(new Event("keydown", { cancelable: true }), { key: "F5" }, options);
    document.dispatchEvent(event);
    return event.defaultPrevented;
  }

  test.beforeEach(async () => {
    globalThis.document = Object.assign(new EventTarget(), document, {
      querySelector: (selector) => document.body.querySelector(selector),
    });
    for (const id of [
      "close-server-details-modal-btn", "server-sort-btn", "server-sort-menu",
      "server-add-group", "server-add-toggle", "server-add-menu", "open-server-batch-btn",
      "server-batch-modal", "server-batch-input", "server-batch-feedback",
      "server-batch-save", "server-batch-cancel", "server-batch-close",
      "export-clipboard-btn", "export-file-btn", "import-clipboard-btn", "import-file-btn", "import-file-input",
      "image-preview-modal", "refresh-all-servers-btn",
    ]) {
      const node = new Element(id === "server-batch-modal" ? "dialog" : "div");
      node.id = id;
      document.body.appendChild(node);
    }
    document.getElementById("server-add-menu").classList.add("hidden");
    document.getElementById("server-sort-menu").classList.add("hidden");
    button = document.getElementById("refresh-all-servers-btn");
    button.click = () => { if (!button.disabled) button.listeners.get("click")(); };
    setupServerModalListeners();
    switchAppPage("servers", { silent: true });
    storage.servers = [alpha, bravo];
    await initServerStorage();
    await renderServers();
    queries.length = 0;
  });

  test.afterEach(() => {
    setServerSort("weight");
    switchAppPage("mods", { silent: true });
  });

  test("batch add validates current text and applies only a successful snapshot", async () => {
    const dialog = document.getElementById("server-batch-modal");
    const input = document.getElementById("server-batch-input");
    const message = document.getElementById("server-batch-feedback");
    const save = document.getElementById("server-batch-save");
    const submit = save.listeners.get("click");
    const requests = [];
    let resolve;
    appendBatch = (rows) => {
      requests.push(rows);
      return new Promise((done) => { resolve = done; });
    };
    document.getElementById("open-server-batch-btn").listeners.get("click")();
    assert.equal(press(), false);
    const bad = "example.org,Delta\n\n127.0.0.1:70000";
    input.value = bad;
    await submit();
    assert.equal(dialog.open, true);
    assert.equal(input.value, bad);
    assert.match(message.textContent, /第 3 行.*端口/u);
    assert.deepEqual(requests, []);

    input.value = "example.org,Delta\nEXAMPLE.org:27015\n127.0.0.1";
    input.listeners.get("input")();
    assert.equal(message.textContent, "");
    const pending = submit();
    await submit();
    assert.equal(requests.length, 1);
    assert.deepEqual(requests[0], [
      { line: 1, address: "example.org:27015", name: "Delta" },
      { line: 3, address: "127.0.0.1:27015", name: "" },
    ]);
    assert.equal(input.readOnly, true);
    assert.equal(queries.length, 0);
    const delta = server({ id: "d", name: "Delta", address: "example.org:27015" });
    resolve({ added: 1, storage: { servers: [alpha, bravo, delta], recentServers: [] } });
    await pending;
    assert.equal(dialog.open, false);
    assert.deepEqual(queries, [alpha.address, bravo.address, delta.address]);
    assert.equal(feedback.length, 1);
    assert.match(feedback[0].message, /1 台.*2 行/u);
  });

  test("no additions, save errors and cancellation leave the list untouched", async () => {
    const dialog = document.getElementById("server-batch-modal");
    const input = document.getElementById("server-batch-input");
    const submit = document.getElementById("server-batch-save").listeners.get("click");
    const message = document.getElementById("server-batch-feedback");
    document.getElementById("open-server-batch-btn").listeners.get("click")();
    input.value = "example.org";
    appendBatch = async () => ({ added: 0, storage: { servers: [] } });
    await submit();
    assert.match(message.textContent, /没有可添加/u);
    assert.equal(dialog.open, true);
    appendBatch = async () => { throw new Error("磁盘已满"); };
    await submit();
    assert.match(message.textContent, /磁盘已满/u);
    assert.equal(input.value, "example.org");
    assert.equal(input.readOnly, false);
    assert.equal(dialog.open, true);
    document.getElementById("server-batch-cancel").listeners.get("click")();
    assert.equal(dialog.open, false);
    assert.deepEqual(getServers().map((s) => s.name), ["Alpha", "Bravo"]);
    assert.deepEqual(queries, []);
    assert.deepEqual(feedback, []);
  });

  test("batch waits for a pending save and a delayed file import sees the appended favorites", async (t) => {
    const prior = Promise.withResolvers();
    const batch = Promise.withResolvers();
    const writes = [];
    saveSnapshot = async (next) => {
      writes.push(next);
      if (writes.length === 1) await prior.promise;
      storage = structuredClone(next);
    };
    row().querySelector(".connect-server-btn").listeners.get("click")();
    await settle();
    assert.equal(writes.length, 1);

    let finishImport;
    globalThis.FileReader = class {
      readAsText() {
        finishImport = () => this.onload({ target: { result: '[{"name":"Echo","address":"echo.test"}]' } });
      }
    };
    t.after(() => { delete globalThis.FileReader; });
    document.getElementById("import-file-input").listeners.get("change")({ target: { files: [{}] } });
    let started = false;
    appendBatch = () => {
      started = true;
      return batch.promise;
    };
    document.getElementById("open-server-batch-btn").listeners.get("click")();
    document.getElementById("server-batch-input").value = "delta.test,Delta";
    const pending = document.getElementById("server-batch-save").listeners.get("click")();
    assert.equal(started, false);
    prior.resolve();
    await settle();
    assert.equal(started, true);
    finishImport();
    await settle();
    assert.equal(writes.length, 1);
    const delta = server({ id: "d", name: "Delta", address: "delta.test:27015" });
    batch.resolve({ added: 1, storage: { ...storage, servers: [...storage.servers, delta] } });
    await pending;
    await settle();
    assert.equal(writes.length, 2);
    assert.deepEqual(storage.servers.map((s) => s.name), ["Alpha", "Bravo", "Delta", "Echo"]);
    assert.equal(storage.recentServers[0].address, alpha.address);
  });

  test("other pages, overlays, unrelated keys and modified F5 keep their default behavior", () => {
    switchAppPage("mods", { silent: true });
    assert.equal(press(), false);
    switchAppPage("servers", { silent: true });
    document.hidden = true;
    assert.equal(press(), false);
    document.hidden = false;
    document.body.classList.add("hidden");
    assert.equal(press(), false);
    document.body.classList.remove("hidden");
    for (const id of ["server-form-modal", "server-details-modal"]) {
      const modal = document.getElementById(id);
      modal.className = "modal";
      assert.equal(press(), false, id);
      modal.classList.add("hidden");
    }
    const dialog = new Element("dialog");
    document.body.appendChild(dialog);
    dialog.open = true;
    assert.equal(press(), false);
    dialog.open = false;
    const preview = document.getElementById("image-preview-modal");
    preview.style.display = "flex";
    assert.equal(press(), false);
    preview.style.display = "none";
    assert.equal(press({ key: "F6" }), false);
    for (const modifier of ["altKey", "ctrlKey", "shiftKey", "metaKey"]) {
      assert.equal(press({ [modifier]: true }), false, modifier);
    }
    assert.deepEqual(queries, []);
  });

  test("filtered F5 shares the button's requests and busy state, and reorders only after the last result", async () => {
    const search = document.getElementById("server-search-input");
    document.activeElement = search;
    search.value = "Alpha";
    search.listeners.get("input")();
    setServerSort("players");
    const [first, second] = list.querySelectorAll("li.server-item");
    assert.ok(second.classList.contains("hidden"));

    button.click();
    assert.equal(press(), true, "F5 during a click refresh must still suppress reload");
    await settle();
    const clicked = queries.splice(0);
    assert.deepEqual(clicked, [alpha.address, bravo.address]);

    const last = Promise.withResolvers();
    query = (address) => address === alpha.address ? last.promise : status({ players: 8 });
    assert.equal(press(), true);
    assert.equal(button.disabled, true);
    assert.equal(press(), true);
    assert.equal(press({ repeat: true }), true);
    await settle();
    assert.deepEqual(queries, clicked);
    assert.equal(row(), first);
    assert.equal(count(second), "8/8");
    last.resolve(status({ players: 1 }));
    await settle();
    assert.equal(row(), second);
    assert.ok(second.classList.contains("hidden"));
    assert.equal(search.value, "Alpha");
    assert.equal(button.disabled, false);
    assert.equal(press({ repeat: true }), true, "holding F5 past completion cannot start another round");
    assert.deepEqual(queries, clicked);
  });
});

test.describe("favorite server display order", () => {
  const alpha = server({ id: "a", name: "Alpha", weight: 20 });
  const bravo = server({ id: "b", name: "Bravo", address: "127.0.0.2:27015", weight: 10 });
  const rows = () => list.querySelectorAll("li.server-item");
  const order = () => rows().map((item) => item.dataset.address);

  async function showFavorites(servers) {
    storage.servers = servers;
    await initServerStorage();
    renderServers();
    await settle();
  }

  test.afterEach(() => setServerSort("weight"));

  test("default and restored weight order is stable; sorting, filtering and changing views only move existing rows", async () => {
    const yun = server({ id: "y", name: "云海", address: "127.0.0.3:27015", weight: 10 });
    const an = server({ id: "n", name: "安庆", address: "127.0.0.4:27015", weight: 10 });
    const favorites = [bravo, yun, an, alpha];
    query = async (address) => status({ name: address === alpha.address ? "Zebra" : "Aardvark" });
    await showFavorites(favorites);
    const weighted = [alpha, bravo, yun, an].map((item) => item.address);
    assert.deepEqual(order(), weighted);
    const original = rows();
    document.getElementById("server-search-input").value = "aardvark";
    applyServerSearch();
    setServerSort("name");
    const sorted = order();
    assert.ok(sorted.indexOf(alpha.address) < sorted.indexOf(bravo.address), "use favorite names, not reported names");
    assert.ok(sorted.indexOf(an.address) < sorted.indexOf(yun.address), "Chinese names use pinyin rather than code points");
    assert.deepEqual(getServers().map((item) => item.address), weighted);
    config.serverDisplayMode = "card";
    applyServerDisplayMode();
    assert.deepEqual(order(), sorted);
    const hidden = rows().filter((item) => item.classList.contains("hidden"));
    assert.equal(hidden.length, 1);
    assert.equal(hidden[0], original[0]);
    assert.ok(rows().every((item) => original.includes(item) && item.tabIndex === 0));
    document.getElementById("server-search-input").value = "";
    applyServerSearch();
    config.serverDisplayMode = "list";
    applyServerDisplayMode();
    assert.ok(rows().every((item) => !item.classList.contains("hidden") && item.tabIndex === -1));
    setServerSort("players");
    assert.deepEqual(order(), weighted, "equal populations retain canonical order even after name sorting");
    setServerSort("name");
    setServerSort("weight");
    assert.deepEqual(order(), weighted);
    assert.equal(queries.length, favorites.length);
    assert.equal(playerQueries.length, 0);
    assert.deepEqual(storage.servers, favorites);
  });

  test("players use the whole initial round, with stable ties, zero ahead of failure and no extra probes", async () => {
    const offline = server({ id: "f", name: "Offline", address: "127.0.0.3:27015", weight: 40 });
    const zero = server({ id: "z", name: "Zero", address: "127.0.0.4:27015", weight: 30 });
    const favorites = [offline, zero, alpha, bravo];
    const pending = new Map(favorites.map(({ address }) => [address, Promise.withResolvers()]));
    query = (address) => pending.get(address).promise;
    setServerSort("players");
    await showFavorites(favorites);
    pending.get(bravo.address).resolve(status({ players: 6 }));
    pending.get(zero.address).resolve(status({ players: 0 }));
    pending.get(offline.address).reject(new Error("offline"));
    await settle();
    assert.deepEqual(order(), favorites.map(({ address }) => address), "partial results do not move targets");
    assert.equal(count(rows()[3]), "6/8", "population can update in place");
    pending.get(alpha.address).resolve(status({ players: 6 }));
    await settle();
    assert.deepEqual(order(), [alpha.address, bravo.address, zero.address, offline.address]);
    assert.deepEqual(queries, favorites.map(({ address }) => address));
  });

  test("an older round cannot delay or overwrite a newer sort, including when it finishes last", async () => {
    const old = Promise.withResolvers();
    query = (address) => address === alpha.address ? old.promise : status({ players: 1 });
    await showFavorites([alpha, bravo]);
    setServerSort("players");
    query = async (address) => status({ players: address === alpha.address ? 2 : 5 });
    await refreshAllServers();
    assert.deepEqual(order(), [bravo.address, alpha.address]);
    old.resolve(status({ players: 8 }));
    await settle();
    assert.deepEqual(order(), [bravo.address, alpha.address]);
    assert.equal(count(rows()[1]), "2/8");
    assert.equal(queries.length, 4);
  });

  test("a menu holds the current order until its action runs and deletion follows the selected favorite", async () => {
    setupServerActionMenu();
    await showFavorites([alpha, bravo]);
    const a = Promise.withResolvers();
    query = (address) => address === alpha.address ? a.promise : status({ players: 8 });
    const round = refreshAllServers();
    await settle();
    setServerSort("players");
    assert.deepEqual(order(), [alpha.address, bravo.address], "switching mid-refresh uses the last complete round");
    row().querySelector(".server-more-btn").listeners.get("click")({ stopPropagation() {} });
    a.resolve(status({ players: 1 }));
    await round;
    assert.deepEqual(order(), [alpha.address, bravo.address], "do not move the open menu's target");
    document.getElementById("global-delete-server-btn").listeners.get("click")();
    assert.deepEqual(order(), [bravo.address, alpha.address]);
    storage.servers = [alpha, { ...bravo, weight: 50 }];
    await initServerStorage();
    await confirmAction();
    assert.deepEqual(storage.servers.map((item) => item.id), [bravo.id]);
  });

  test("after A and B trade places during a refresh, an existing edit still saves A by identity", async () => {
    setupServerActionMenu();
    setupFormModalListeners();
    await showFavorites([alpha, bravo]);
    setServerSort("players");
    assert.deepEqual(order(), [alpha.address, bravo.address]);
    const a = Promise.withResolvers();
    const b = Promise.withResolvers();
    query = (address) => address === alpha.address ? a.promise : b.promise;
    const round = refreshAllServers();
    row().querySelector(".server-more-btn").listeners.get("click")({ stopPropagation() {} });
    document.getElementById("global-edit-server-btn").listeners.get("click")();
    const name = document.getElementById("form-server-name");
    assert.equal(name.value, alpha.name);
    name.value = "Edited Alpha";
    b.resolve(status({ players: 8 }));
    await settle();
    assert.deepEqual(order(), [alpha.address, bravo.address]);
    a.resolve(status({ players: 1 }));
    await round;
    assert.deepEqual(order(), [bravo.address, alpha.address]);
    assert.deepEqual(getServers().map((item) => item.id), [alpha.id, bravo.id]);
    assert.equal(queries.length, 4);

    // A separate storage update also invalidates the original canonical index.
    storage.servers = [alpha, { ...bravo, weight: 50 }];
    await initServerStorage();
    assert.deepEqual(getServers().map((item) => item.id), [bravo.id, alpha.id]);
    await document.getElementById("save-server-form-btn").listeners.get("click")();
    await settle();
    assert.deepEqual(storage.servers.map(({ id, name, address }) => [id, name, address]), [
      [bravo.id, bravo.name, bravo.address],
      [alpha.id, "Edited Alpha", alpha.address],
    ]);
  });
});
