import assert from "node:assert/strict";
import { registerHooks } from "node:module";
import test from "node:test";
import { setWorkshopInstallationState } from "../src/js/features/workshop/installed.js";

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
  refreshTaskList, updateTaskInList, updateTaskProgress, subscribeToDownloadTasks,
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
    this.classList = { contains: (name) => this.className.split(" ").includes(name) };
    this.listeners = new Map();
  }
  set innerHTML(_) { throw new Error("Task rendering must use DOM nodes"); }
  get firstElementChild() { return this.children[0] || null; }
  get nextElementSibling() {
    const siblings = this.parentElement?.children || [];
    return siblings[siblings.indexOf(this) + 1] || null;
  }
  get offsetTop() { return Math.max(0, this.parentElement?.children.indexOf(this) || 0) * 80; }
  get isConnected() { return this === document.body || Boolean(this.parentElement?.isConnected); }
  append(...nodes) { nodes.forEach((node) => this.appendChild(node)); }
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
      if (ancestor.hidden || ancestor.style.display === "none") return { top: 0, bottom: 0, height: 0 };
      ancestor = ancestor.parentElement;
    }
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
let refreshes;
let frames;
let snapshot;
test.beforeEach(async () => {
  const body = new Element("body");
  container = new Element();
  container.id = "download-tasks-list";
  body.appendChild(container);
  const visit = (node, id) => node.id === id ? node : node.children.map((child) => visit(child, id)).find(Boolean);
  const installedBadges = (node) => [
    ...(node.dataset.installedWorkshopId ? [node] : []),
    ...node.children.flatMap(installedBadges),
  ];
  globalThis.document = {
    body,
    documentElement: { clientHeight: 900 },
    createElement: (tag) => new Element(tag),
    createElementNS: (_, tag) => new Element(tag),
    getElementById: (id) => visit(body, id),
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
  await refreshTaskList();
  setWorkshopInstallationState({}, "unknown");
  requests = 0;
});

test.after(() => {
  for (const name of ["document", "window", "requestAnimationFrame", "cancelAnimationFrame", "__taskListTest"]) delete globalThis[name];
});

const task = (id, extra = {}) => ({ id, title: `Mod ${id}`, filename: `${id}.vpk`, status: "pending", progress: 0, ...extra });

test("the empty queue shows one download icon above its label only while there are no tasks", async () => {
  function assertEmptyQueue() {
    assert.equal(container.children.length, 1);
    const empty = container.firstElementChild;
    assert.ok(empty.classList.contains("empty-tasks"));
    const [icon, label] = empty.children;
    const svg = icon.firstElementChild;
    assert.equal(svg.tagName, "svg");
    assert.equal(svg["aria-hidden"], "true");
    assert.equal(svg.firstElementChild.tagName, "path");
    assert.equal(label.textContent, "暂无下载任务");
  }

  assertEmptyQueue();
  updateTaskInList(task("queued"));
  flushFrames();
  assert.equal(container.querySelector(".empty-tasks"), null);
  assert.equal(container.firstElementChild.id, "task-queued");

  snapshot = [task("queued", { status: "completed" })];
  await refreshTaskList();
  assert.equal(container.querySelector(".empty-tasks"), null);
  snapshot = [];
  await refreshTaskList();
  await refreshTaskList();
  assertEmptyQueue();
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

test("a late event for an earlier task still animates the displaced row", () => {
  updateTaskInList(task("203"));
  flushFrames();
  const row = document.getElementById("task-203");
  updateTaskInList(task("202"));
  updateTaskInList(task("201"));
  flushFrames();
  assert.equal(animations[0].target, row);
  assert.equal(animations[0].keyframes[0].transform, "translateY(-160px)");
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
