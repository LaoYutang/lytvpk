import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { registerHooks } from "node:module";
import test from "node:test";
import { buildModUpdateView, updatePathKey } from "../src/js/features/update/mod-updates-state.js";

// Only the existing Wails-backed icon, badge and size helpers require stubs.
const hooks = registerHooks({
  resolve(specifier, context, nextResolve) {
    const source = {
      "../file-list/render.js": "export const createLocationBadge = () => document.createElement('span')",
      "../downloads/task-list.js": "export const createTaskIcon = () => document.createElement('svg'); export const formatBytes = n => n + ' B'",
    }[specifier];
    if (source) return { url: "data:text/javascript," + encodeURIComponent(source), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});
const { createModUpdatesModal } = await import("../src/js/features/update/mod-updates-modal.js");
hooks.deregister();
const html = await readFile(new URL("../index.html", import.meta.url), "utf8");

class Element extends EventTarget {
  constructor(tagName) {
    super();
    this.tagName = tagName;
    this.children = [];
    this.dataset = {};
    this.classList = {
      classes: new Set(),
      add(name) { this.classes.add(name); },
      remove(name) { this.classes.delete(name); },
      toggle(name, visible) { if (visible) this.add(name); else this.remove(name); },
      contains(name) { return this.classes.has(name); },
    };
    this.scrollTop = 0;
    this.tabIndex = 0;
    this.textContent = "";
  }
  get isConnected() { return this === document.body || !!this.parent?.isConnected; }
  getClientRects() { return this.hidden ? [] : [{}]; }
  setAttribute(name, value) { this[name] = value; }
  set textContent(value) { this.text = value; this.replaceChildren(); }
  get textContent() { return this.text + this.children.map((c) => c.textContent).join(""); }
  insertBefore(child, sibling) {
    child.remove();
    this.children.splice(sibling ? this.children.indexOf(sibling) : this.children.length, 0, child);
    child.parent = this;
  }
  append(...nodes) { nodes.forEach((child) => this.insertBefore(child, null)); }
  prepend(node) { this.insertBefore(node, this.children[0]); }
  remove() {
    if (!this.parent) return;
    this.parent.children.splice(this.parent.children.indexOf(this), 1);
    this.parent = null;
  }
  replaceChildren(...nodes) {
    for (const child of [...this.children]) child.remove();
    this.append(...nodes);
  }
  contains(child) { return child === this || this.children.some((node) => node.contains(child)); }
  focus() { document.activeElement = this; }
  click() { if (!this.disabled && !this.hidden) this.dispatchEvent(new Event("click")); }
  scrollIntoView() { this.scrolled = true; }
  descendants() { return this.children.flatMap((node) => [node, ...node.descendants()]); }
  querySelectorAll(selector) {
    assert.equal(selector, "button:enabled");
    return this.descendants().filter((node) => node.tagName === "button" && !node.disabled);
  }
}

function fixture(t) {
  const nodes = {};
  for (const [, tag, id] of html.matchAll(/<(\w+) id="mod-updates-([\w-]+)"/g)) {
    assert.equal(nodes[id], undefined, "unique control " + id);
    nodes[id] = new Element(tag);
    nodes[id].id = "mod-updates-" + id;
  }
  const body = new Element("body");
  const { modal, btn, list } = nodes;
  body.append(btn, modal);
  modal.classList.add("hidden");
  for (const element of Object.values(nodes)) {
    if (element !== btn && element !== modal) modal.append(element);
  }
  globalThis.document = Object.assign(new EventTarget(), {
    activeElement: btn, body, elementFromPoint: () => modal,
    createElement: (name) => new Element(name),
    getElementById: (id) => nodes[id?.replace("mod-updates-", "")],
  });
  globalThis.window = { innerHeight: 640, innerWidth: 1024 };
  t.after(() => { delete globalThis.document; delete globalThis.window; });
  const key = (key, shiftKey = false) => document.dispatchEvent(
    Object.assign(new Event("keydown", { cancelable: true }), { key, shiftKey })
  );
  const actions = [];
  const dialog = createModUpdatesModal({ onAction: (...args) => actions.push(args) });
  const render = (data) => dialog.render({ enabled: true, count: 0, available: [], history: [], ignored: [], ...data });
  return { nodes, list, actions, dialog, render, key };
}

const copy = {
  path: "D:\\mods\\disabled\\a.vpk", filename: "a.vpk", location: "disabled", status: "ready",
  workshop_id: "9007199254740993", title: "<img src=x> & 长标题", version: "2026-12-01T00:00:00Z",
};
const second = { ...copy, path: "D:\\mods\\a.vpk", location: "root" };
const findButton = (row, label) => row.descendants().find(
  (node) => node.tagName === "button" && !node.hidden && node.textContent === label
);

test("entry visibility, unfiltered count, copy targeting and partial check feedback", (t) => {
  const { dialog, nodes, list, actions, render } = fixture(t);
  assert.match(html, /更新时请勿启动游戏，避免 VPK 替换失败/);
  assert.ok(html.indexOf('id="refresh-btn"') < html.indexOf('id="mod-updates-btn"'));
  render({ enabled: false });
  assert.ok(nodes.btn.classList.contains("hidden"));
  render({ count: 2, available: [copy, second], error: "1 个本地 Mod 未能完成检查。" });
  assert.equal(nodes.count.textContent, " (2)");
  nodes.btn.click();
  dialog.open("available", "d:/mods/a.vpk");
  assert.equal(list.children[1].scrolled, true);
  assert.equal(document.activeElement, list.children[1]);
  assert.equal(list.children[0].children[0].children[0].textContent, copy.title);
  assert.equal(nodes["all-label"].textContent, "全部更新 (2)");
  assert.equal(nodes.error.hidden, false);
  nodes.check.click();
  nodes.all.click();
  findButton(list.children[0], "忽略该版").click();
  findButton(list.children[1], "更新").click();
  assert.deepEqual(actions, [["open"], ["check"], ["all"], ["ignore", copy], ["update", second]]);
  render({});
  assert.equal(nodes.count.textContent, "");
  assert.equal(nodes.all.disabled, true);
  assert.equal(nodes.empty.hidden, false);
  assert.equal(list.children.length, 0);
  render({ enabled: false });
  assert.equal(dialog.isOpen(), false);
});

test("progress, pause, resume and replacement keep the same row and follow task status", (t) => {
  const { dialog, list, actions, render } = fixture(t);
  const task = { ...copy, task_id: "42", status: "downloading", progress: 40, downloaded_size: 40, total_size: 100 };
  const update = (patch) => render({ available: [{ ...task, ...patch }] });
  update({});
  dialog.open();
  const row = list.children[0];
  const pause = findButton(row, "暂停");
  pause.focus();
  list.scrollTop = 63;
  update({ progress: 64, downloaded_size: 64, speed: "8 MB/s" });
  assert.equal(list.children[0], row);
  assert.equal(list.scrollTop, 63);
  assert.equal(document.activeElement, pause);
  assert.match(row.textContent, /更新中64%64 B \/ 100 B \(8 MB\/s\)/);
  pause.click();
  assert.equal(actions[0][1].progress, 64);
  update({ status: "pausing" });
  assert.equal(pause.disabled, true);
  update({ status: "paused", notice: "继续时将从头下载" });
  assert.match(row.textContent, /继续时将从头下载/);
  findButton(row, "继续").click();
  update({ status: "finalizing" });
  assert.match(row.textContent, /正在替换100%/);
  assert.equal(findButton(row, "暂停"), undefined);
  update({ status: "failed", error: "替换失败", canRetry: true });
  assert.match(row.textContent, /替换失败/);
  findButton(row, "重试").click();
  assert.deepEqual(actions.map(([name]) => name), ["pause", "resume", "retry"]);
});

test("a busy copy is excluded from the count and opening a detail does not freeze task state", (t) => {
  const { dialog, nodes, list, actions, render } = fixture(t);
  const snapshot = { items: [copy, second] };
  function sync(tasks, pending = new Set()) {
    render(buildModUpdateView(snapshot, tasks, pending, () => false));
  }
  sync([], new Set([updatePathKey(copy.path)]));
  dialog.open();
  assert.match(list.children[0].textContent, /准备中/);
  assert.equal(nodes.count.textContent, " (1)");
  const detail = findButton(list.children[0], "查看工坊详情");
  detail.focus();
  detail.click();
  dialog.suspend();
  const task = { update_target: copy, id: "77", status: "paused", progress: 81, downloaded_size: 81, total_size: 100 };
  sync([task]);
  dialog.restore();
  assert.equal(document.activeElement, detail);
  assert.match(list.children[0].textContent, /已暂停81%/);
  assert.equal(nodes["all-label"].textContent, "全部更新 (1)");
  sync([{ ...task, status: "completed" }]);
  assert.equal(list.children.length, 1);
  assert.equal(nodes.count.textContent, " (1)");
  assert.deepEqual(actions.map(([name]) => name), ["detail"]);
});

test("clear records is only offered for history and stays disabled while empty, loading or clearing", (t) => {
  const { dialog, nodes, actions, render } = fixture(t);
  const history = [{ ...copy, task_id: "27", attempt: 1, finished_at: copy.version, status: "completed" }];
  render({ history });
  dialog.open();
  assert.equal(nodes.clear.hidden, true);
  nodes.history.click();
  assert.equal(nodes.clear.hidden, false);
  for (const state of [{ history, loading: true }, { history, clearing: true }, { history: [] }]) {
    render(state);
    assert.equal(nodes.clear.disabled, true);
    nodes.clear.click();
  }
  render({ history });
  assert.equal(nodes.clear.disabled, false);
  nodes.clear.click();
  nodes.ignored.click();
  assert.equal(nodes.clear.hidden, true);
  assert.deepEqual(actions, [["clear"]]);
});

test("history, ignored items, detail return and keyboard navigation preserve context", (t) => {
  const { dialog, nodes, list, actions, render, key } = fixture(t);
  const failed = { ...copy, status: "failed", task_id: "23", attempt: 1, finished_at: copy.version };
  const retried = { ...failed, status: "completed", attempt: 2 };
  render({ history: [retried, failed], ignored: [second] });
  dialog.open();
  key("ArrowRight");
  assert.equal(nodes.all.hidden, true);
  assert.equal(nodes.history["aria-selected"], "true");
  assert.equal(list.children.length, 2);
  assert.match(list.children[0].textContent, /更新成功/);
  assert.equal(findButton(list.children[1], "重试"), undefined);
  const detail = findButton(list.children[1], "查看工坊详情");
  detail.focus();
  detail.click();
  list.scrollTop = 78;
  dialog.suspend();
  assert.equal(dialog.isOpen(), false);
  dialog.restore();
  assert.equal(document.activeElement, detail);
  assert.equal(list.scrollTop, 78);
  assert.equal(nodes.history.tabIndex, 0);
  nodes.downloads.click();
  nodes.ignored.click();
  assert.equal(nodes.warning.hidden, true);
  assert.equal(nodes.downloads.hidden, true);
  findButton(list.children[0], "恢复提醒").click();
  assert.deepEqual(actions, [["detail", failed], ["downloads"], ["restore", second]]);
  nodes.close.focus();
  key("Tab");
  assert.equal(document.activeElement, nodes.dismiss);
  document.elementFromPoint = () => new Element("confirm");
  key("Escape");
  assert.ok(dialog.isOpen());
  document.elementFromPoint = () => nodes.modal;
  key("Escape");
  assert.equal(dialog.isOpen(), false);
  assert.equal(document.activeElement, nodes.btn);
});
