import assert from "node:assert/strict";
import { registerHooks } from "node:module";
import test from "node:test";
import { setWorkshopInstallationState } from "../src/js/features/workshop/installed.js";
import { EventsOn } from "../wailsjs/runtime/runtime.js";

const moduleUrl = new URL("../src/js/features/downloads/task-list.js", import.meta.url).href;
const dependencies = {
  "../../core/toast.js": ["showError", "showNotification"],
  "../modals/confirm.js": ["showConfirmModal"],
  "../file-list/filters.js": ["refreshFilesKeepFilter"],
  "../file-list/operations.js": ["renameFile"],
  "../file-list/tags.js": ["openSetTagsModal"],
  "../../../../wailsjs/go/app/App": ["GetDownloadTasks", "CancelDownloadTask", "RetryDownloadTask", "ClearCompletedTasks"],
};
const hooks = registerHooks({
  resolve(specifier, context, nextResolve) {
    if (context.parentURL === moduleUrl && specifier === "../state.js") {
      return { url: "data:text/javascript,export const appState = { allVpkFiles: [], vpkFiles: [] };", shortCircuit: true };
    }
    if (context.parentURL === moduleUrl && dependencies[specifier]) {
      const source = dependencies[specifier].map((name) =>
        `export const ${name} = (...args) => globalThis.__taskListTest.${name}(...args);`
      ).join("\n");
      return { url: `data:text/javascript,${encodeURIComponent(source)}`, shortCircuit: true };
    }
    return nextResolve(specifier, context);
  },
});
const {
  refreshTaskList, updateTaskInList, updateTaskProgress, updateTaskCover, subscribeToDownloadTasks, setupTaskGroups, setupTaskEvents,
} = await import(moduleUrl);
hooks.deregister();

class Element {
  constructor(tag = "div") {
    this.tagName = tag;
    this.children = [];
    this.style = {};
    this.dataset = {};
    this.className = "";
    this.hidden = false;
    this.scrollTop = 0;
    this.scrollLeft = 0;
    this.classList = {
      contains: (name) => this.className.split(" ").includes(name),
      toggle: (name, enabled) => {
        const classes = new Set(this.className.split(" ").filter(Boolean));
        if (enabled) classes.add(name); else classes.delete(name);
        this.className = [...classes].join(" ");
      },
    };
    this.listeners = new Map();
  }
  set innerHTML(_) { throw new Error("Task rendering must use DOM nodes"); }
  get firstElementChild() { return this.children[0] || null; }
  get lastElementChild() { return this.children.at(-1) || null; }
  get nextElementSibling() {
    const siblings = this.parentElement?.children || [];
    return siblings[siblings.indexOf(this) + 1] || null;
  }
  get offsetTop() { return Math.max(0, this.parentElement?.children.indexOf(this) || 0) * 80; }
  get isConnected() { return this === document.body || Boolean(this.parentElement?.isConnected); }
  append(...nodes) { nodes.forEach((node) => this.appendChild(node)); }
  prepend(node) { this.insertBefore(node, this.firstElementChild); }
  focus() { document.activeElement = this; }
  appendChild(node) { return this.insertBefore(node, null); }
  insertBefore(node, next) {
    node.remove();
    const index = next ? this.children.indexOf(next) : this.children.length;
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
    this.append(...nodes);
  }
  setAttribute(name, value) { this[name] = value; }
  getAttribute(name) { return this[name] ?? null; }
  addEventListener(name, callback) { this.listeners.set(name, callback); }
  querySelector(selector) {
    for (const child of this.children) {
      if (selector.startsWith(".") && child.classList.contains(selector.slice(1))) return child;
      const found = child.querySelector(selector);
      if (found) return found;
    }
    return null;
  }
  getBoundingClientRect() {
    let ancestor = this;
    while (ancestor) {
      if (ancestor.hidden || ancestor.style.display === "none") return { top: 0, left: 0, bottom: 0, width: 0, height: 0 };
      ancestor = ancestor.parentElement;
    }
    if (this.rect) return this.rect;
    const height = this.id === "download-tasks-list" ? this.children.length * 80 : 70;
    return { top: this.offsetTop, bottom: this.offsetTop + height, height };
  }
  animate(keyframes, options) {
    const result = { target: this, keyframes, options, finished: Promise.resolve(), cancel() { this.cancelled = true; } };
    animations.push(result);
    return result;
  }
}

let container;
let requests;
let animations;
let panelReplays;
let refreshes;
let frames;
let snapshot;
const groupNames = ["all", "active", "completed", "failed", "cancelled"];

function createGroupNav() {
  const groups = new Element();
  groups.id = "task-groups";
  groups.inert = true;
  groups.setAttribute("role", "group");
  const nav = new Element();
  nav.className = "task-group-items";
  groups.appendChild(nav);
  groups.rect = { left: 60, top: 132, width: 144, height: 206 };
  nav.rect = groups.rect;
  const indicator = new Element();
  indicator.className = "settings-active-indicator";
  nav.appendChild(indicator);
  groupNames.forEach((name, index) => {
    const button = new Element("button");
    button.id = `task-group-${name}`;
    const selected = name === "active";
    button.className = selected ? "settings-nav-item active" : "settings-nav-item";
    button.rect = { ...nav.rect, top: nav.rect.top + index * 42, height: 38 };
    button.setAttribute("aria-pressed", String(selected));
    button.tabIndex = selected ? 0 : -1;
    const icon = new Element("span");
    icon.className = "settings-nav-icon";
    icon.appendChild(new Element("svg"));
    const count = new Element("span");
    count.id = `task-count-${name}`;
    button.append(icon, count);
    nav.appendChild(button);
  });
  return groups;
}

test.beforeEach(async () => {
  const body = new Element("body");
  container = new Element();
  container.id = "download-tasks-list";
  body.appendChild(createGroupNav());
  const content = new Element();
  content.className = "settings-content downloads-content";
  content.dataset.settingsDirection = "down";
  const panel = new Element("section");
  panel.id = "downloads-panel-tasks";
  panel.className = "settings-panel downloads-panel active";
  panel.style.animation = "";
  panelReplays = [];
  Object.defineProperty(panel, "offsetHeight", {
    get() {
      panelReplays.push([content.dataset.settingsDirection, panel.style.animation]);
      return 500;
    },
  });
  body.appendChild(content);
  content.appendChild(panel);
  for (const id of ["task-group-title", "task-batch-pause", "task-batch-resume", "task-batch-retry"]) {
    const node = new Element(id === "task-group-title" ? "h3" : "button");
    node.id = id;
    if (id === "task-group-title") node.textContent = "进行中";
    panel.appendChild(node);
  }
  panel.appendChild(container);
  const visit = (node, id) => node.id === id ? node : node.children.map((child) => visit(child, id)).find(Boolean);
  const installedBadges = (node) => [
    ...(node.dataset.installedWorkshopId ? [node] : []),
    ...node.children.flatMap(installedBadges),
  ];
  globalThis.document = {
    body,
    documentElement: { clientHeight: 900 },
    createElement: (tag) => new Element(tag),
    createDocumentFragment: () => new Element("fragment"),
    createElementNS: (_, tag) => new Element(tag),
    getElementById: (id) => visit(body, id),
    querySelector: (selector) => body.querySelector(selector),
    querySelectorAll: (selector) => selector === "[data-installed-workshop-id]" ? installedBadges(body) : [],
  };
  globalThis.window = { innerHeight: 900, matchMedia: () => ({ matches: false }) };
  frames = new Map();
  globalThis.requestAnimationFrame = (callback) => { const id = Symbol(); frames.set(id, callback); return id; };
  globalThis.cancelAnimationFrame = (id) => frames.delete(id);
  requests = 0;
  animations = [];
  refreshes = 0;
  snapshot = [];
  globalThis.__taskListTest = {
    GetDownloadTasks: async () => { requests++; return snapshot; },
    refreshFilesKeepFilter: () => refreshes++,
    showError() {}, showNotification() {}, showConfirmModal() {},
    renameFile() {}, openSetTagsModal() {},
    CancelDownloadTask() {}, RetryDownloadTask() {}, ClearCompletedTasks() {},
  };
  setupTaskGroups();
  document.getElementById("task-groups").inert = false; // These tests exercise the open task panel.
  await refreshTaskList();
  setWorkshopInstallationState({}, "unknown");
  requests = 0;
});

test.after(() => {
  for (const name of ["document", "window", "requestAnimationFrame", "cancelAnimationFrame", "__taskListTest"]) delete globalThis[name];
});

const task = (id, extra = {}) => ({ id, title: `Mod ${id}`, filename: `${id}.vpk`, status: "pending", progress: 0, ...extra });
const byId = (id) => document.getElementById(id);
const click = (id) => byId(id).listeners.get("click")();
const counts = () => groupNames.map((group) => byId(`task-count-${group}`).textContent);
const visible = () => container.children.filter((row) => row.id && !row.hidden).map((row) => row.id);
const visibleActions = () => ["pause", "resume", "retry"].filter((action) => !byId(`task-batch-${action}`).hidden);

test("rapid clicks and keyboard navigation move one indicator without disturbing icons or focus on count changes", () => {
  const nav = byId("task-groups");
  nav.scrollTop = 3;
  const indicator = nav.querySelector(".settings-active-indicator");
  const buttons = groupNames.map((group) => byId(`task-group-${group}`));
  const icons = buttons.map((button) => button.querySelector(".settings-nav-icon").firstElementChild);
  const moves = [];
  indicator.style = new Proxy(indicator.style, {
    set(style, name, value) {
      if (name === "transform") moves.push({ value, transition: style.transition });
      return Reflect.set(style, name, value);
    },
  });
  function assertSelection(index) {
    assert.deepEqual(buttons.filter((button) => button.classList.contains("active")), [buttons[index]]);
    assert.deepEqual(buttons.filter((button) => button["aria-pressed"] === "true"), [buttons[index]]);
    assert.deepEqual(buttons.filter((button) => button.tabIndex === 0), [buttons[index]]);
    assert.equal(indicator.style.transform, `translateY(${index * 42 + nav.scrollTop}px)`);
    assert.equal(indicator.style.height, "38px");
  }

  for (const index of [2, 4, 0, 3, 4, 1]) {
    click(buttons[index].id);
    assertSelection(index);
  }
  assert.notEqual(moves.at(-1).transition, "none", "ordinary selection allows a sliding transition");
  for (const [key, index] of [["End", 4], ["ArrowDown", 0], ["ArrowLeft", 4], ["ArrowUp", 3], ["Home", 0], ["ArrowRight", 1]]) {
    let prevented = false;
    nav.querySelector(".active").listeners.get("keydown")({ key, preventDefault() { prevented = true; } });
    assert.equal(prevented, true);
    assert.equal(document.activeElement, buttons[index]);
    assertSelection(index);
  }
  const before = moves.length;
  updateTaskInList(task("live"));
  flushFrames();
  updateTaskInList({ id: "live", status: "completed" });
  flushFrames();
  assert.deepEqual(counts(), ["1", "0", "1", "0", "0"]);
  assertSelection(1);
  assert.equal(document.activeElement, buttons[1]);
  assert.equal(moves.length, before, "count updates must not restart an in-flight slide");
  assert.deepEqual(nav.querySelector(".task-group-items").children, [indicator, ...buttons]);
  buttons.forEach((button, index) => assert.equal(button.querySelector(".settings-nav-icon").firstElementChild, icons[index]));
  window.matchMedia = (query) => ({ matches: query.includes("prefers-reduced-motion") });
  click(buttons[2].id);
  assertSelection(2);
  assert.equal(moves.at(-1).transition, "none", "reduced motion snaps to the new group");
  window.matchMedia = () => ({ matches: false });
  click(buttons[0].id);
  assertSelection(0);
  assert.notEqual(moves.at(-1).transition, "none", "a one-off snap must not disable later slides");
  assert.equal(requests, 0);
});

test("group changes replay the task panel in menu order, including consecutive slides and empty groups", () => {
  const panel = byId("downloads-panel-tasks");
  click("task-group-active");
  updateTaskInList(task("live", { status: "downloading" }));
  flushFrames();
  updateTaskProgress({ id: "live", progress: 25 });
  updateTaskInList({ id: "live", status: "paused" });
  flushFrames();
  assert.deepEqual(panelReplays, [], "initial rendering, same-group clicks and task updates stay still");

  byId("task-group-active").listeners.get("keydown")({ key: "ArrowDown", preventDefault() {} });
  assert.ok(container.querySelector(".empty-tasks"));
  assert.deepEqual(panelReplays, [["down", "none"]]);
  assert.equal(panel.style.animation, "", "the stylesheet owns the actual animation");
  click("task-group-completed");
  click("task-group-failed");
  click("task-group-active");
  click("task-group-all");
  assert.deepEqual(panelReplays, [["down", "none"], ["down", "none"], ["up", "none"], ["up", "none"]]);
  assert.equal(panel.style.animation, "");
  assert.equal(byId("download-tasks-list"), container);
  assert.deepEqual(visible(), ["task-live"]);
  assert.equal(animations.some((animation) => animation.target === container), false, "no second animation on the list");
  window.matchMedia = (query) => ({ matches: query.includes("prefers-reduced-motion") });
  click("task-group-failed");
  assert.equal(panelReplays.length, 4, "reduced motion updates content without restarting the panel");
  assert.equal(byId("task-group-title").textContent, "失败");
  assert.ok(container.querySelector(".empty-tasks"));
});

test("group navigation filters existing nodes locally and live state transitions never switch categories", async () => {
  snapshot = ["pending", "selecting_ip", "downloading", "paused", "pausing", "failing", "cancelling", "finalizing", "completed", "failed", "cancelled", "future_state"]
    .map((status, index) => task(String(index), { status, preview_url: `https://example.com/${index}.jpg` }));
  await refreshTaskList();
  assert.deepEqual(counts(), ["12", "9", "1", "1", "1"]);
  assert.deepEqual(visible(), [...snapshot.slice(0, 8).map(({ id }) => `task-${id}`), "task-11"]);
  assert.equal(byId("task-group-title").textContent, "进行中");
  assert.deepEqual(visibleActions(), ["pause", "resume"]);
  assert.equal(byId("task-batch-pause").disabled, false);
  assert.equal(byId("task-batch-resume").disabled, false);
  const image = byId("task-8").querySelector(".task-preview").firstElementChild;
  byId("task-group-active").listeners.get("keydown")({ key: "ArrowDown", preventDefault() {} });
  assert.deepEqual(visible(), ["task-8"]);
  assert.equal(document.activeElement, byId("task-group-completed"));
  assert.equal(byId("task-group-completed")["aria-pressed"], "true");
  assert.deepEqual(visibleActions(), []);
  click("task-group-failed");
  assert.deepEqual(visible(), ["task-9"]);
  assert.deepEqual(visibleActions(), ["retry"]);
  assert.equal(byId("task-batch-retry").disabled, false);
  updateTaskInList({ id: "9", status: "pending" });
  updateTaskInList({ id: "7", status: "completed" });
  flushFrames();
  assert.deepEqual(counts(), ["12", "9", "2", "0", "1"]);
  assert.equal(byId("task-group-title").textContent, "失败");
  assert.deepEqual(visible(), []);
  assert.equal(byId("task-batch-retry").disabled, true);
  click("task-group-cancelled");
  assert.deepEqual(visible(), ["task-10"]);
  assert.deepEqual(visibleActions(), []);
  assert.equal(byId("task-group-title").textContent, "已取消");
  assert.equal(byId("task-10").querySelector(".retry-task-btn").hidden, false);
  click("task-group-completed");
  assert.deepEqual(visible(), ["task-7", "task-8"]);
  assert.equal(byId("task-8").querySelector(".task-preview").firstElementChild, image);
  assert.equal(requests, 1, "no task snapshot was requested when changing categories");
  assert.equal(refreshes, 1, "only the actual completion triggered a file scan");
});

test("all tasks keeps one row per id in creation order across duplicate events, transitions and category changes", async () => {
  const states = ["failed", "finalizing", "completed", "cancelled", "pending", "paused", "future_state"];
  const tasks = states.map((status, index) => task(`100-${index + 7}`, { status, preview_url: `https://example.com/${index}.jpg` }));
  snapshot = [...tasks].reverse().concat(tasks[3]);
  await refreshTaskList();
  const rows = tasks.map(({ id }) => byId(`task-${id}`));
  const previews = rows.map((row) => row.querySelector(".task-preview").firstElementChild);
  click("task-group-all");
  assert.equal(byId("task-group-title").textContent, "全部任务");
  assert.deepEqual(visibleActions(), []);
  assert.deepEqual(counts(), ["7", "4", "1", "1", "1"]);
  assert.deepEqual(visible(), rows.map((row) => row.id));
  assert.equal(rows[0].querySelector(".retry-task-btn").hidden, false);
  assert.equal(rows[3].querySelector(".retry-task-btn").hidden, false);
  assert.equal(rows[4].querySelector(".pause-task-btn").hidden, false);
  assert.equal(rows[5].querySelector(".resume-task-btn").hidden, false);
  updateTaskInList({ id: tasks[1].id, status: "completed" });
  updateTaskInList({ id: tasks[1].id, status: "completed" });
  updateTaskInList({ id: tasks[4].id, status: "cancelled" });
  flushFrames();
  assert.equal(byId("task-group-all")["aria-pressed"], "true");
  assert.deepEqual(counts(), ["7", "2", "2", "1", "2"]);
  assert.deepEqual(visible(), rows.map((row) => row.id));
  click("task-group-cancelled");
  assert.deepEqual(visible(), [rows[3].id, rows[4].id]);
  click("task-group-all");
  rows.forEach((row, index) => {
    assert.equal(container.children[index], row);
    assert.equal(row.querySelector(".task-preview").firstElementChild, previews[index]);
  });
  assert.equal(requests, 1);
  assert.equal(refreshes, 1);
});

test("batch pause keeps one id snapshot across risk changes and unlocks on dismissal", async () => {
  snapshot = ["downloading", "pending", "selecting_ip", "paused", "pausing", "finalizing", "cancelled", "failed"]
    .map((status, index) => task(String(index), { status }));
  await refreshTaskList();
  const calls = [];
  const dialogs = [];
  const notifications = [];
  const settle = () => new Promise((resolve) => setImmediate(resolve));
  globalThis.__taskListTest.showConfirmModal = (...args) => dialogs.push(args);
  globalThis.__taskListTest.showNotification = (...args) => notifications.push(args);
  window.go = { app: { App: { PauseDownloadTasks: async (ids, token) => {
    calls.push({ ids: [...ids], token });
    if (!token) return { confirmation: "first", known: 1, unknown: 1 };
    if (token === "first") return { confirmation: "stronger", known: 2, unknown: 0 };
    snapshot[0].status = "pausing";
    snapshot[1].status = "paused";
    return { applied: 2, skipped: 1, failures: [] };
  } } } };
  const cancelled = click("task-batch-pause");
  await settle();
  assert.match(dialogs[0][1], /1 个任务将清空.*1 个任务可能清空/);
  assert.equal(byId("task-batch-resume").disabled, true);
  const pause = byId("task-0").querySelector(".pause-task-btn");
  assert.equal(pause.disabled, true);
  await pause.listeners.get("click")({ stopPropagation() {} });
  await click("task-batch-pause");
  dialogs.shift()[5]();
  await cancelled;
  assert.equal(calls.length, 1);
  assert.equal(notifications.length, 0);
  assert.equal(requests, 1, "cancelling does not issue another operation or snapshot");
  assert.equal(pause.disabled, false);
  const accepted = click("task-batch-pause");
  await settle();
  const late = task("mcp-late");
  snapshot.push(late);
  updateTaskInList(late);
  flushFrames();
  for (const expected of [/1 个任务可能清空/, /2 个任务将清空/]) {
    assert.equal(dialogs.length, 1);
    const dialog = dialogs.shift();
    assert.match(dialog[1], expected);
    dialog[2]();
    dialog[5]();
    await settle();
  }
  await accepted;
  assert.deepEqual(calls, ["", "", "first", "stronger"].map((token) => ({ ids: ["0", "1", "2"], token })));
  assert.deepEqual(notifications, [["已请求暂停 2 项，跳过 1 项", "warning"]]);
  assert.equal(byId("task-mcp-late").querySelector(".pause-task-btn").disabled, false);
  assert.equal(byId("task-0").querySelector(".pause-task-btn").disabled, true);
  assert.deepEqual(panelReplays, [], "batch actions and snapshot refreshes do not replay group transitions");
  assert.equal(animations.some((animation) => animation.target === container), false);
});

test("resume includes restored pauses, retry omits cancellations and each failed item retains its reason", async () => {
  snapshot = [
    task("4", { status: "paused" }), task("2", { status: "paused", notice: "重启后已恢复记录" }),
    task("1", { status: "failed", error: "原失败原因" }), task("3", { status: "cancelled" }),
    task("5", { status: "failed" }),
  ];
  await refreshTaskList();
  const resumed = [], retried = [], paused = [];
  const error = "<b>写入失败</b>";
  window.go = { app: { App: {
    PauseDownloadTasks: async (ids) => { paused.push(ids); return { applied: 0, skipped: ids.length }; },
    ResumeDownloadTasks: async (ids) => {
      resumed.push(ids);
      snapshot[0].status = "pending";
      return { applied: 1, skipped: 0, failures: [{ id: "2", error }] };
    },
    RetryFailedDownloadTasks: async (ids) => {
      retried.push(ids);
      if (retried.length === 1) {
        snapshot[4].status = "pending";
        return { applied: 1, skipped: 0, failures: [{ id: "1", error }] };
      }
      snapshot[2].status = "pending";
      snapshot[2].error = "";
      return { applied: 1, skipped: 0, failures: [] };
    },
  } } };
  assert.equal(byId("task-batch-pause").disabled, true);
  await click("task-batch-retry");
  assert.equal(retried.length, 0);
  await click("task-batch-resume");
  assert.deepEqual(resumed, [["2", "4"]]);
  assert.equal(byId("task-2").querySelector(".task-error").textContent, error);
  for (const group of ["all", "completed", "cancelled"]) {
    click(`task-group-${group}`);
    assert.deepEqual(visibleActions(), []);
    // Invoking even a stale listener must respect the current group.
    for (const action of ["pause", "resume", "retry"]) await click(`task-batch-${action}`);
  }
  assert.deepEqual(paused, []);
  assert.deepEqual(resumed, [["2", "4"]]);
  assert.deepEqual(retried, []);
  click("task-group-failed");
  await click("task-batch-retry");
  assert.deepEqual(retried, [["1", "5"]]);
  assert.deepEqual(visible(), ["task-1"]);
  assert.deepEqual(counts(), ["5", "3", "0", "1", "1"]);
  const detail = byId("task-1").querySelector(".task-error");
  assert.equal(detail.textContent, `原失败原因 · ${error}`);
  await click("task-batch-retry");
  assert.deepEqual(retried, [["1", "5"], ["1"]]);
  assert.equal(detail.hidden, true);
  assert.deepEqual(visible(), []);
  assert.deepEqual(counts(), ["5", "4", "0", "0", "1"]);
  assert.equal(byId("task-batch-retry").disabled, true);
  click("task-group-cancelled");
  assert.deepEqual(visible(), ["task-3"]);
  let singleRetry;
  globalThis.__taskListTest.RetryDownloadTask = (id) => {
    singleRetry = id;
    updateTaskInList({ id, status: "pending" });
  };
  await byId("task-3").querySelector(".retry-task-btn").listeners.get("click")({ stopPropagation() {} });
  flushFrames();
  assert.equal(singleRetry, "3");
  assert.deepEqual(retried, [["1", "5"], ["1"]]);
  assert.deepEqual(counts(), ["5", "5", "0", "0", "0"]);
  assert.deepEqual(visible(), []);
  assert.equal(byId("task-group-title").textContent, "已取消");
});

test("batch transport errors refresh actual state, unlock controls and never claim success", async () => {
  snapshot = [task("1"), task("2")];
  await refreshTaskList();
  const errors = [], successes = [];
  globalThis.__taskListTest.showError = (fragment) => errors.push(fragment.textContent);
  globalThis.__taskListTest.showNotification = (message) => successes.push(message);
  window.go = { app: { App: { PauseDownloadTasks: async () => {
    snapshot[1].status = "paused";
    throw new Error("<disk full>");
  } } } };
  await click("task-batch-pause");
  assert.equal(errors.length, 1);
  assert.match(errors[0], /<disk full>/);
  assert.deepEqual(successes, []);
  assert.equal(byId("task-batch-pause").disabled, false);
  assert.equal(byId("task-batch-resume").disabled, false);
  assert.equal(byId("task-2").querySelector(".resume-task-btn").disabled, false);
});

test("all five empty categories keep the shared download icon and their own label, even without any records", async () => {
  function assertEmptyQueue(message) {
    assert.equal(container.children.length, 1);
    const empty = container.firstElementChild;
    assert.ok(empty.classList.contains("empty-tasks"));
    const [icon, label] = empty.children;
    const svg = icon.firstElementChild;
    assert.equal(svg.tagName, "svg");
    assert.equal(svg["aria-hidden"], "true");
    assert.equal(svg.firstElementChild.tagName, "path");
    assert.equal(label.textContent, message);
    return svg;
  }

  const initialIcon = assertEmptyQueue("暂无进行中的任务");
  const messages = ["暂无下载任务", "暂无进行中的任务", "暂无已完成的任务", "暂无失败的任务", "暂无已取消的任务"];
  for (const [index, group] of groupNames.entries()) {
    click(`task-group-${group}`);
    assert.equal(assertEmptyQueue(messages[index]), initialIcon);
    assert.deepEqual(counts(), ["0", "0", "0", "0", "0"]);
  }
  assert.equal(requests, 0);
  click("task-group-active");
  updateTaskInList(task("queued"));
  flushFrames();
  assert.equal(container.querySelector(".empty-tasks"), null);
  assert.equal(container.firstElementChild.id, "task-queued");

  snapshot = [task("queued", { status: "completed" })];
  await refreshTaskList();
  assert.equal(container.querySelector(".empty-tasks").lastElementChild.textContent, "暂无进行中的任务");
  assert.equal(document.getElementById("task-queued").hidden, true);
  click("task-group-completed");
  assert.equal(container.querySelector(".empty-tasks"), null);
  assert.equal(document.getElementById("task-queued").hidden, false);
  snapshot = [];
  await refreshTaskList();
  assertEmptyQueue("暂无已完成的任务");
  click("task-group-active");
  await refreshTaskList();
  assertEmptyQueue("暂无进行中的任务");
});

test("task totals include every status and only decrease when records are cleared", async () => {
  snapshot = ["pending", "selecting_ip", "downloading", "completed", "failed", "cancelled", "paused"]
    .map((status, index) => task(`count-${index}`, { status }));
  await refreshTaskList();
  const counts = [];
  const unsubscribe = subscribeToDownloadTasks((ids) => counts.push(ids.length));
  assert.deepEqual(counts, [7]);
  updateTaskInList({ id: "count-0", status: "completed" });
  assert.deepEqual(counts, [7]);
  updateTaskInList({ id: "count-4", status: "pending" });
  assert.deepEqual(counts, [7]);
  updateTaskProgress({ id: "count-2", progress: 70 });
  assert.deepEqual(counts, [7], "status and progress updates do not change the total");
  snapshot = [task("count-6", { status: "paused" })];
  await refreshTaskList();
  assert.deepEqual(counts, [7, 1]);
  unsubscribe();
  updateTaskInList(task("count-7"));
  assert.deepEqual(counts, [7, 1]);
});

test("queued events without a desktop submission show pause and cancel, and resume and retry rejoin the queue", async (t) => {
  const counts = [];
  t.after(subscribeToDownloadTasks((ids) => counts.push(ids.length)));
  const emit = (status) => {
    snapshot = [task("mcp-4", { status })];
    updateTaskInList(snapshot[0]);
  };
  emit("pending");
  flushFrames();
  const row = document.getElementById("task-mcp-4");
  const pause = row.querySelector(".pause-task-btn");
  const resume = row.querySelector(".resume-task-btn");
  const cancel = row.querySelector(".cancel-task-btn");
  const retry = row.querySelector(".retry-task-btn");
  const status = row.querySelector(".task-status");
  const click = (button) => button.listeners.get("click")({ stopPropagation() {} });
  function checkQueued() {
    assert.equal(status.textContent, "排队中");
    assert.equal(pause.hidden || pause.disabled, false);
    assert.equal(cancel.hidden || cancel.disabled, false);
    assert.equal(resume.hidden, true);
    assert.equal(retry.hidden, true);
  }
  checkQueued();
  assert.equal(requests, 0, "the task event alone is enough to add the row");
  window.go = { app: { App: {
    PauseDownloadTask: () => emit("paused"),
    ResumeDownloadTask: () => emit("pending"),
  } } };
  await click(pause);
  assert.equal(status.textContent, "已暂停");
  assert.equal(resume.hidden || resume.disabled, false);
  await click(resume);
  checkQueued();

  let confirmCancel;
  globalThis.__taskListTest.showConfirmModal = (_, __, confirm) => { confirmCancel = confirm; };
  globalThis.__taskListTest.CancelDownloadTask = () => emit("cancelled");
  globalThis.__taskListTest.RetryDownloadTask = () => emit("pending");
  await click(cancel);
  checkQueued();
  await confirmCancel();
  assert.equal(status.textContent, "已取消");
  assert.equal(retry.hidden || retry.disabled, false);
  await click(retry);
  checkQueued();
  updateTaskProgress({ id: "mcp-4", status: "downloading", progress: 80, speed: "9 MB/s" });
  assert.equal(row.querySelector(".task-percent").textContent, "0%");
  assert.doesNotMatch(row.querySelector(".task-size").textContent, /MB\/s/);
  emit("downloading");
  updateTaskProgress({ id: "mcp-4", progress: 10 });
  assert.equal(status.textContent, "下载中");
  assert.equal(row.querySelector(".task-percent").textContent, "10%");
  assert.deepEqual(counts, [0, 1]);
});

test("pause and resume keep row identity, lock duplicate actions, and ignore late progress", async (t) => {
  snapshot = [task("pause-1", { status: "downloading", progress: 40 })];
  await refreshTaskList();
  const counts = [];
  t.after(subscribeToDownloadTasks((ids) => counts.push(ids.length)));
  const row = document.getElementById("task-pause-1");
  const pause = row.querySelector(".pause-task-btn");
  const resume = row.querySelector(".resume-task-btn");
  const gate = Promise.withResolvers();
  let pauses = 0;
  let resumes = 0;
  const emit = (patch) => {
    snapshot[0] = { ...snapshot[0], ...patch };
    updateTaskInList(snapshot[0]);
  };
  window.go = { app: { App: {
    PauseDownloadTask: async (id) => {
      assert.equal(id, "pause-1");
      pauses++;
      emit({ status: "pausing" });
      await gate.promise;
      emit({ status: "paused", notice: "已保存的下载进度" });
    },
    ResumeDownloadTask: async () => { resumes++; emit({ status: "downloading", notice: "" }); },
  } } };
  const event = { stopPropagation() {} };
  const pending = pause.listeners.get("click")(event);
  assert.equal(pause.disabled, true);
  assert.equal(row.querySelector(".cancel-task-btn").disabled, true);
  await pause.listeners.get("click")(event);
  assert.equal(pauses, 1);
  updateTaskProgress({ id: "pause-1", status: "downloading", progress: 90 });
  assert.equal(row.dataset.status, "pausing");
  assert.equal(row.querySelector(".task-percent").textContent, "40%");
  gate.resolve();
  await pending;
  assert.equal(document.getElementById("task-pause-1"), row);
  assert.equal(row.querySelector(".task-status").textContent, "已暂停");
  assert.equal(resume.hidden, false);
  assert.equal(pause.hidden, true);
  assert.equal(row.querySelector(".task-notice").textContent, "已保存的下载进度");
  assert.equal(counts.at(-1), 1, "pausing a task keeps it in the total");
  updateTaskProgress({ id: "pause-1", status: "downloading", progress: 95 });
  assert.equal(row.dataset.status, "paused");
  assert.equal(row.querySelector(".task-percent").textContent, "40%");
  await resume.listeners.get("click")(event);
  assert.equal(resumes, 1);
  assert.equal(row.dataset.status, "downloading");
  assert.equal(pause.hidden, false);
  assert.equal(resume.hidden, true);
  assert.equal(counts.at(-1), 1);
});

test("loss-risk pause confirmation can be dismissed without pausing or accepted explicitly", async () => {
  snapshot = [task("pause-risk", { status: "downloading", progress: 42 })];
  await refreshTaskList();
  const row = document.getElementById("task-pause-risk");
  const button = row.querySelector(".pause-task-btn");
  let confirmation;
  let confirmed = 0;
  globalThis.__taskListTest.showConfirmModal = (...args) => { confirmation = args; };
  window.go = { app: { App: {
    PauseDownloadTask: async () => { throw new Error("DOWNLOAD_PAUSE_CONFIRMATION_REQUIRED_KNOWN"); },
    ConfirmPauseDownloadTask: async () => {
      confirmed++;
      snapshot[0] = { ...snapshot[0], status: "paused", progress: 0, notice: "继续时需要重新下载" };
      updateTaskInList(snapshot[0]);
    },
  } } };
  const event = { stopPropagation() {} };
  await button.listeners.get("click")(event);
  assert.equal(button.disabled, true);
  assert.match(confirmation[1], /暂停将清空已下载进度/);
  confirmation[5]();
  assert.equal(button.disabled, false);
  assert.equal(confirmed, 0);
  assert.equal(row.dataset.status, "downloading");
  await refreshTaskList();
  await button.listeners.get("click")(event);
  await confirmation[2]();
  confirmation[5]();
  await refreshTaskList();
  assert.equal(confirmed, 1);
  assert.equal(row.dataset.status, "paused");
  assert.equal(row.querySelector(".task-percent").textContent, "0%");
  assert.equal(row.querySelector(".resume-task-btn").hidden, false);
});

test("restored paused tasks remain in the total and offer resume", async (t) => {
  snapshot = [task("restored", { status: "paused", progress: 65, notice: "重启后已恢复记录" })];
  await refreshTaskList();
  const counts = [];
  t.after(subscribeToDownloadTasks((ids) => counts.push(ids.length)));
  const row = document.getElementById("task-restored");
  assert.equal(row.querySelector(".resume-task-btn").hidden, false);
  assert.equal(row.querySelector(".pause-task-btn").hidden, true);
  assert.equal(row.querySelector(".cancel-task-btn").hidden, false);
  assert.equal(row.querySelector(".task-percent").textContent, "65%");
  assert.equal(row.querySelector(".task-notice").textContent, "重启后已恢复记录");
  assert.deepEqual(counts, [1]);
  updateTaskInList(task("restored", { status: "downloading", progress: 65 }));
  assert.equal(row.querySelector(".task-notice").hidden, true, "an omitted optional notice clears the restored pause message");
  assert.equal(counts.at(-1), 1);
});
function flushFrames() {
  const pending = [...frames.values()];
  frames.clear();
  pending.forEach((callback) => callback());
}

test("status, progress and full refresh retain the same task and progress nodes", async () => {
  updateTaskInList(task("101", { status: "downloading" }));
  flushFrames();
  const row = document.getElementById("task-101");
  const fill = row.querySelector(".progress-fill");
  updateTaskProgress({ id: "101", progress: 45, downloaded_size: 45, total_size: 100 });
  updateTaskInList(task("101", { status: "completed", progress: 100, file_path: "C:/mods/101.vpk" }));
  snapshot = [task("101", { status: "completed", progress: 100 })];
  await refreshTaskList();
  assert.equal(document.getElementById("task-101"), row);
  assert.equal(row.querySelector(".progress-fill"), fill);
  assert.equal(fill.style.width, "100%");
  assert.equal(row.querySelector(".cancel-task-btn").style.display, "none");
  assert.equal(refreshes, 1);
});

test("new tasks append in a batch without requesting snapshots or shifting older rows", () => {
  updateTaskInList(task("201"));
  flushFrames();
  const row = document.getElementById("task-201");
  updateTaskInList(task("202"));
  updateTaskInList(task("203"));
  assert.equal(frames.size, 1);
  flushFrames();
  assert.equal(requests, 0);
  assert.deepEqual(container.children.map((node) => node.id), ["task-201", "task-202", "task-203"]);
  assert.equal(document.getElementById("task-201"), row);
  assert.equal(animations.length, 0);
});

test("a late event animates the displaced row until a group switch takes over", () => {
  updateTaskInList(task("203"));
  flushFrames();
  const row = document.getElementById("task-203");
  updateTaskInList(task("202"));
  updateTaskInList(task("201"));
  flushFrames();
  assert.equal(animations[0].target, row);
  assert.equal(animations[0].keyframes[0].transform, "translateY(-160px)");
  click("task-group-all");
  assert.equal(animations[0].cancelled, true);
  assert.equal(byId("task-203"), row);
  assert.deepEqual(panelReplays, [["up", "none"]]);

  const panel = byId("downloads-panel-tasks");
  panel.getAnimations = () => [{ playState: "running" }];
  updateTaskInList(task("200"));
  flushFrames();
  assert.equal(container.firstElementChild.id, "task-200");
  assert.equal(animations.length, 1, "live data updates without adding a second slide");
  panel.getAnimations = () => [];
  updateTaskInList(task("199"));
  flushFrames();
  assert.ok(animations.length > 1, "normal row movement resumes after the panel settles");
});

test("restored tasks, queued additions and progress events retain creation order in rows and subscriptions", async (t) => {
  const ids = ["1900000000000000001-99", "1900000000000000002-9", "1900000000000000002-10"];
  const tasks = ids.map((id) => task(id, { status: "paused", created_at: "2026-12-14 10:03:00" }));
  snapshot = [tasks[1], tasks[0]];
  await refreshTaskList();
  const published = [];
  t.after(subscribeToDownloadTasks((current) => published.push(current)));
  const order = () => container.children.map((row) => row.id);
  const rows = ids.map((id) => `task-${id}`);
  assert.deepEqual(order(), rows.slice(0, 2));
  const firstRow = container.firstElementChild;
  updateTaskInList({ ...tasks[2], status: "pending" });
  flushFrames();
  assert.deepEqual(order(), rows);
  updateTaskInList({ id: ids[0], status: "downloading" });
  updateTaskProgress({ id: ids[0], progress: 42 });
  assert.equal(firstRow.querySelector(".task-percent").textContent, "42%");
  updateTaskInList({ id: ids[1], status: "completed" });
  flushFrames();
  assert.deepEqual(order(), rows);
  assert.equal(container.firstElementChild, firstRow);
  assert.deepEqual(published, [ids.slice(0, 2), ids]);
  snapshot = [tasks[2], tasks[0]];
  await refreshTaskList();
  assert.deepEqual(order(), [rows[0], rows[2]]);
  assert.deepEqual(published.at(-1), [ids[0], ids[2]]);
});

test("hidden panels skip list movement measurements and animation", () => {
  updateTaskInList(task("302"));
  flushFrames();
  container.hidden = true;
  updateTaskInList(task("301"));
  flushFrames();
  assert.equal(animations.length, 0);
});

test("task text is rendered as text even when metadata contains markup", () => {
  updateTaskInList(task("501", { title: "<img src=x onerror=alert(1)>", error: "<script>bad</script>" }));
  flushFrames();
  const row = document.getElementById("task-501");
  assert.equal(row.querySelector(".task-title").textContent, "<img src=x onerror=alert(1)>");
  assert.equal(row.querySelector(".task-error").textContent, "<script>bad</script>");
});

test("late snapshots cannot overwrite received progress or restore cleared rows", async () => {
  updateTaskInList(task("601", { status: "downloading" }));
  flushFrames();
  const row = document.getElementById("task-601");
  const oldSnapshot = Promise.withResolvers();
  globalThis.__taskListTest.GetDownloadTasks = () => oldSnapshot.promise;
  const stale = refreshTaskList();
  updateTaskProgress({ id: "601", progress: 75 });
  oldSnapshot.resolve([task("601", { progress: 0 })]);
  await stale;
  assert.equal(document.getElementById("task-601"), row);
  assert.equal(row.querySelector(".task-percent").textContent, "75%");

  const outdated = Promise.withResolvers();
  const current = Promise.withResolvers();
  let calls = 0;
  globalThis.__taskListTest.GetDownloadTasks = () => ++calls === 1 ? outdated.promise : current.promise;
  const olderRefresh = refreshTaskList();
  const newerRefresh = refreshTaskList();
  current.resolve([]);
  await newerRefresh;
  outdated.resolve([task("601")]);
  await olderRefresh;
  assert.equal(document.getElementById("task-601"), undefined);
  assert.equal(container.firstElementChild.className, "empty-tasks");
});

test("reduced motion still inserts and updates new tasks without movement effects", () => {
  window.matchMedia = () => ({ matches: true });
  updateTaskInList(task("702"));
  flushFrames();
  updateTaskInList(task("701"));
  updateTaskInList(task("703", { status: "downloading" }));
  updateTaskProgress({ id: "703", progress: 33 });
  flushFrames();
  assert.deepEqual(container.children.map((node) => node.id), ["task-701", "task-702", "task-703"]);
  assert.equal(document.getElementById("task-703").querySelector(".task-percent").textContent, "33%");
  assert.equal(animations.length, 0);
});

test("completed tasks only show installed after a local scan and patch their badge without replacing rows", async () => {
  snapshot = [task("installed", { workshop_id: "123456", status: "completed" })];
  await refreshTaskList();
  const row = document.getElementById("task-installed");
  const badge = row.querySelector(".workshop-installed-badge");
  const progress = row.querySelector(".progress-fill");
  assert.equal(badge.hidden, true, "download completion alone does not confirm installation");
  const state = {};
  setWorkshopInstallationState(state, "ready", [{ workshopId: "123456", enabled: false }]);
  assert.equal(badge.hidden, false);
  setWorkshopInstallationState(state, "loading");
  assert.equal(badge.hidden, true);
  setWorkshopInstallationState(state, "ready", []);
  assert.equal(badge.hidden, true, "deleting the file hides the existing task's badge");
  assert.equal(document.getElementById("task-installed"), row);
  assert.equal(row.querySelector(".progress-fill"), progress);
  assert.equal(requests, 1, "badge updates never refetch task snapshots");
  assert.equal(refreshes, 0, "badge updates never request local rescans");
});

test("a task can gain a workshop ID later without duplicating its installation badge", () => {
  const state = {};
  setWorkshopInstallationState(state, "ready", [{ workshopId: "123456" }]);
  updateTaskInList(task("identity"));
  flushFrames();
  const row = document.getElementById("task-identity");
  assert.equal(row.querySelector(".workshop-installed-badge"), null);
  updateTaskInList({ id: "identity", workshop_id: "123456" });
  const badge = row.querySelector(".workshop-installed-badge");
  assert.equal(badge.hidden, false);
  updateTaskProgress({ id: "identity", progress: 45 });
  updateTaskInList({ id: "identity", workshop_id: "123456" });
  assert.equal(row.querySelector(".workshop-installed-badge"), badge);
  assert.equal(document.querySelectorAll("[data-installed-workshop-id]").length, 1);
});

const clickButton = (button) => button.listeners.get("click")({ stopPropagation() {} });
const settle = () => new Promise((resolve) => setImmediate(resolve));
function subscribeTaskEvents() {
  const events = new Map();
  window.runtime = { EventsOnMultiple(name, listener, max) {
    assert.equal(max, -1);
    events.set(name, listener);
  } };
  setupTaskEvents(EventsOn);
  return (name, data) => events.get(name)(data);
}

test("a cover uses its own bytes and ring and never loads an online preview or cache", async () => {
  let reads = 0;
  window.go = { app: { App: { GetDownloadCover: () => { reads++; } } } };
  snapshot = [task("parallel", {
    status: "downloading", progress: 64, downloaded_size: 640, total_size: 1000, speed: "12 MB/s",
    preview_url: "https://images.steamusercontent.com/ugc/image.jpg",
    cover_status: "downloading", cover_downloaded_size: 6 * 1024 ** 2, cover_total_size: 20 * 1024 ** 2,
    cover_sequence: 1,
  }), task("none", { preview_url: "http://127.0.0.1:8888/proxy?token=x&url=y" })];
  await refreshTaskList();
  const row = byId("task-parallel");
  const preview = row.querySelector(".task-preview");
  const ring = row.querySelector(".task-cover-ring");
  const size = row.querySelector(".task-cover-size");
  const mainSize = row.querySelector(".task-size").textContent;
  assert.equal(readyImage(preview), undefined);
  assert.match(ring.style.background, /30%/);
  assert.equal(size.textContent, "6 / 20 MB");
  assert.match(mainSize, /12 MB\/s/);
  assert.equal(row.querySelector(".cancel-cover-btn").hidden, true);
  assert.equal(byId("task-none").querySelector(".task-cover-info").hidden, true);
  assert.equal(readyImage(byId("task-none").querySelector(".task-preview")), undefined);
  updateTaskCover({
    id: "parallel", status: "completed", progress: 100, speed: "", cover_sequence: 2,
    cover_status: "downloading", cover_downloaded_size: 864 * 1024, cover_total_size: 0,
  });
  assert.equal(ring.classList.contains("is-indeterminate"), true);
  assert.equal(ring.style.background, "");
  assert.equal(size.textContent, "已下载 864 KB");
  assert.equal(row.querySelector(".task-percent").textContent, "64%");
  assert.equal(row.querySelector(".task-size").textContent, mainSize);
  assert.equal(row.dataset.status, "downloading");
  assert.equal(reads, 0);
  assert.equal(refreshes, 0);
  assert.deepEqual(counts(), ["2", "2", "0", "0", "0"]);
});

function readyImage(preview) {
  return preview.firstElementChild?.src;
}

test("late cover cancellation and retry only affect the installed task's cover, not groups or selection", async (t) => {
  const actions = [];
  const retryGate = Promise.withResolvers();
  const emit = (cover_status, cover_sequence, extra = {}) =>
    updateTaskCover({ id: "independent", cover_status, cover_sequence, ...extra });
  window.go = { app: { App: {
    CancelDownloadCover(id) { actions.push(["cancel", id]); emit("cancelled", 2); },
    async RetryDownloadCover(id) { actions.push(["retry", id]); await retryGate.promise; emit("downloading", 3); },
    GetDownloadCover(id) { actions.push(["read", id]); return "data:image/png;base64,YQ=="; },
  } } };
  globalThis.__taskListTest.RetryDownloadTask = () => assert.fail("VPK should never be retried");
  snapshot = [task("independent", {
    status: "downloading", cover_status: "downloading", cover_sequence: 1,
    file_path: "D:/addons/test.vpk", workshop_id: "123456",
  })];
  await refreshTaskList();
  const totals = [];
  t.after(subscribeToDownloadTasks((ids) => totals.push(ids.length)));
  const row = byId("task-independent");
  updateTaskInList({ id: "independent", status: "completed", progress: 100 });
  flushFrames();
  assert.deepEqual(visible(), []);
  click("task-group-completed");
  panelReplays.length = 0;
  assert.equal(row.querySelector(".task-status").textContent, "VPK 已完成");
  assert.equal(row.querySelector(".task-cover-label").textContent, "封面下载中");
  assert.equal(row.querySelector(".task-completed-actions").hidden, false);
  const cancel = row.querySelector(".cancel-cover-btn");
  const retry = row.querySelector(".retry-cover-btn");
  assert.equal(cancel.hidden, false);
  await clickButton(cancel);
  assert.equal(cancel.hidden, true);
  assert.equal(retry.hidden, false);
  const pending = clickButton(retry);
  assert.equal(retry.disabled, true);
  await clickButton(retry);
  retryGate.resolve();
  await pending;
  assert.equal(retry.hidden, true);
  assert.equal(cancel.hidden, false);
  emit("failed", 4, { cover_error: "网络连接中断" });
  assert.equal(row.querySelector(".task-cover-label").textContent, "封面下载失败");
  assert.equal(row.querySelector(".task-cover-info").title, "网络连接中断");
  assert.equal(retry.hidden, false);
  assert.equal(row.querySelector(".retry-task-btn").hidden, true);
  assert.equal(refreshes, 1);
  assert.deepEqual(actions, [["cancel", "independent"], ["retry", "independent"]]);
  emit("completed", 6, { cover_error: "", cover_available: true, cover_revision: 1 });
  emit("downloading", 5);
  await settle();
  assert.equal(row.querySelector(".task-cover-label").textContent, "封面已下载");
  assert.equal(readyImage(row.querySelector(".task-preview")), "data:image/png;base64,YQ==");
  assert.equal(row.querySelector(".task-percent").textContent, "100%");
  assert.equal(refreshes, 2, "one file refresh after installation, one after the new sidecar arrived");
  assert.deepEqual(visible(), ["task-independent"]);
  assert.deepEqual(counts(), ["1", "0", "1", "0", "0"]);
  assert.deepEqual(totals, [1]);
  assert.equal(byId("task-group-completed")["aria-pressed"], "true");
  assert.equal(panelReplays.length, 0);
  assert.equal(requests, 1);
});

test("a failed cover update keeps the previous local image throughout retry and late callbacks", async () => {
  const publish = subscribeTaskEvents();
  const oldImage = "data:image/png;base64,b2xk";
  const newImage = "data:image/png;base64,bmV3";
  const delayedRead = Promise.withResolvers();
  let reads = 0;
  let retries = 0;
  const emit = (cover_status, cover_sequence, cover_revision) =>
    publish("task_cover_updated", { id: "updating", cover_status, cover_sequence, cover_revision, cover_available: true });
  window.go = { app: { App: {
    GetDownloadCover() { reads++; return reads === 1 ? oldImage : reads === 2 ? delayedRead.promise : newImage; },
    RetryDownloadCover() { retries++; emit("downloading", 3, 1); },
  } } };
  snapshot = [task("updating", {
    status: "completed", update_target: { path: "D:/addons/old.vpk" }, cover_status: "downloading",
    cover_sequence: 1, cover_revision: 1, cover_available: true, cover_has_previous: true,
  })];
  await refreshTaskList();
  await settle();
  click("task-group-all");
  const row = byId("task-updating");
  const preview = row.querySelector(".task-preview");
  assert.equal(readyImage(preview), oldImage);
  emit("failed", 2, 1);
  assert.equal(row.querySelector(".task-cover-label").textContent, "封面更新失败");
  assert.equal(row.querySelector(".task-cover-size").textContent, "已保留旧封面");
  await clickButton(row.querySelector(".retry-cover-btn"));
  emit("downloading", 4, 1);
  emit("ready", 5, 1);
  assert.equal(retries, 1);
  assert.equal(reads, 1);
  assert.equal(readyImage(preview), oldImage);
  emit("completed", 6, 2);
  assert.equal(readyImage(preview), oldImage, "keep old art while the replacement is decoding");
  emit("completed", 7, 3);
  await settle();
  delayedRead.resolve(oldImage);
  await settle();
  assert.equal(readyImage(preview), newImage);
  assert.equal(reads, 3);
  assert.equal(refreshes, 1);
  assert.equal(byId("task-group-all")["aria-pressed"], "true");
});

test("validated staged previews are local and a paused or cancelled VPK cannot restart the cover", async () => {
  const publish = subscribeTaskEvents();
  const image = "data:image/png;base64,c3RhZ2Vk";
  let reads = 0;
  window.go = { app: { App: { GetDownloadCover() { return ++reads === 1 ? image : "https://example.test/image"; } } } };
  publish("task_updated", task("staged", { status: "downloading", cover_status: "downloading", cover_sequence: 1 }));
  flushFrames();
  const row = byId("task-staged");
  const preview = row.querySelector(".task-preview");
  const ready = { id: "staged", cover_status: "ready", cover_sequence: 2, cover_revision: 1, cover_available: true };
  publish("task_cover_updated", ready);
  publish("task_cover_updated", ready);
  publish("task_progress", { id: "staged", progress: 73, cover_sequence: 1, cover_status: "downloading", cover_available: false });
  await settle();
  assert.equal(readyImage(preview), image);
  assert.equal(row.querySelector(".task-percent").textContent, "73%");
  assert.equal(reads, 1);
  assert.equal(row.dataset.status, "downloading");
  assert.equal(refreshes, 0);
  updateTaskInList({ id: "staged", status: "paused", cover_status: "failed", cover_sequence: 3 });
  assert.equal(row.querySelector(".task-cover-label").textContent, "封面保存失败");
  assert.equal(row.querySelector(".task-cover-size").textContent, "已保留暂存图");
  assert.equal(row.querySelector(".retry-cover-btn").hidden, true);
  updateTaskInList({ id: "staged", status: "cancelled", cover_status: "cancelled", cover_available: false, cover_sequence: 4 });
  assert.equal(row.querySelector(".retry-cover-btn").hidden, true);
  assert.equal(readyImage(preview), undefined);
  updateTaskInList({ id: "staged", status: "downloading", cover_status: "ready", cover_available: true, cover_revision: 2, cover_sequence: 5 });
  await settle();
  assert.equal(readyImage(preview), undefined, "remote URLs returned in place of local data must not be displayed");
});

test("a snapshot beating the corresponding Wails event refreshes installed files once per transition", async () => {
  const publish = subscribeTaskEvents();
  window.go = { app: { App: { GetDownloadCover: () => "data:image/png;base64,YQ==" } } };
  const downloading = task("raced", { status: "downloading", cover_status: "downloading", cover_sequence: 1 });
  const installed = { ...downloading, status: "completed", progress: 100 };
  const complete = { ...installed, cover_status: "completed", cover_sequence: 2, cover_available: true };
  snapshot = [downloading];
  await refreshTaskList();
  snapshot = [installed];
  await refreshTaskList();
  publish("task_updated", installed);
  assert.equal(refreshes, 1);
  snapshot = [complete];
  await refreshTaskList();
  publish("task_cover_updated", complete);
  await refreshTaskList();
  assert.equal(refreshes, 2);
});
