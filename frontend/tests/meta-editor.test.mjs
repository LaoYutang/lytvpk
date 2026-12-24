import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { registerHooks } from "node:module";
import test from "node:test";
import { setImmediate } from "node:timers/promises";

const hooks = registerHooks({
  resolve(specifier, context, next) {
    if (specifier.endsWith("/wailsjs/go/app/App")) return next(specifier + ".js", context);
    if (specifier === "../workshop/workshop-browser.js") {
      return { url: "data:text/javascript,export function handleProtocolWorkshop(){}", shortCircuit: true };
    }
    if (specifier === "../../core/toast.js") {
      return { shortCircuit: true, url: "data:text/javascript,export function showError(e){window.error=e} export function showSuccess(){} export function showNotification(){}" };
    }
    return next(specifier, context);
  },
});
const { appState } = await import("../src/js/features/state.js");
const { setupDetailEditor, showFileDetail, closeModal } = await import("../src/js/features/modals/detail.js");
hooks.deregister();

class Element extends EventTarget {
  nodes = new Map();
  classes = new Set();
  classList = {
    add: (key) => this.classes.add(key),
    remove: (key) => this.classes.delete(key),
    contains: (key) => this.classes.has(key),
    toggle: (key, value) => value ? this.classes.add(key) : this.classes.delete(key),
  };
  style = {};
  querySelector(key) {
    if (!this.nodes.has(key)) this.nodes.set(key, new Element());
    return this.nodes.get(key);
  }
  focus() { document.activeElement = this; }
  setAttribute(key, value) { this[key] = value; }
  getAttribute(key) { return this[key]; }
  removeAttribute(key) { delete this[key]; }
  contains(el) { return this === el; }
  replaceChildren(...children) { this.children = children; }
  append(el) { this.lastChild = el; }
  remove() { this.removed = true; }
  decode() { return Promise.resolve(); }
  input(value) {
    this.value = value;
    this.dispatchEvent(new Event("input"));
    this.oninput();
  }
}

const file = { path: "test/fog.vpk", name: "fog.vpk", title: "内置标题", author: "内置作者" };
const session = { sessionId: "abc", hasMeta: false, workshopId: "111111", idSource: "vpk" };
let byId, bridge, saves, releases, refreshes;
test.beforeEach(() => {
  const root = new Element();
  byId = (id) => root.querySelector(id);
  byId("file-detail-modal").id = "file-detail-modal";
  byId("meta-editor-template").content = { firstElementChild: { cloneNode: () => new Element() } };
  globalThis.document = Object.assign(new EventTarget(), {
    getElementById: byId,
    elementFromPoint: () => byId("file-detail-modal"),
    createElement: () => new Element(),
  });
  globalThis.Image = Element;
  globalThis.ResizeObserver = class { observe() {} disconnect() {} };
  saves = [];
  releases = [];
  refreshes = 0;
  bridge = {
    BeginVPKEdit: async () => ({ ...session }),
    GetVPKPreviewImage: async () => "",
    ChooseVPKEditImage: async () => ({ id: "chosen", name: "fog.gif", preview: "data:image/png;base64,AA==", staticGIF: true }),
    SaveVPKEdit: async (...args) => saves.push(args),
    CloseVPKEdit: async (id) => releases.push(id),
  };
  globalThis.window = { go: { app: { App: bridge } } };
  appState.allVpkFiles = appState.vpkFiles = [file];
  setupDetailEditor(async () => ++refreshes);
  showFileDetail(file.path);
});
test.afterEach(() => {
  closeModal();
  for (const key of ["document", "window", "Image", "ResizeObserver"]) delete globalThis[key];
});

function edit() {
  byId("edit-entry").dispatchEvent(new Event("click"));
  const instance = byId("file-detail-modal").lastChild;
  return (key) => instance.querySelector(key);
}

test("only ID, title and description are inputs in the real editor template", async () => {
  const html = await readFile(new URL("../index.html", import.meta.url), "utf8");
  const template = html.match(/<template id="meta-editor-template">([\s\S]*?)<\/template>/)[1];
  const inputs = [...template.matchAll(/<(?:input|textarea|select)\b[^>]*>/g)];
  assert.deepEqual(inputs.map(([tag]) => tag.match(/\bid="([^"]+)"/)?.[1]),
    ["meta-workshop-id", "meta-title", "meta-description"]);
  assert.doesNotMatch(template, /作者|author|creator/i);
  assert.match(html, /id="detail-vpk-author"/);
});

test("detail author is independent of old metadata and workshop creator values", async () => {
  assert.equal(byId("detail-vpk-author").textContent, file.author);
  assert.equal(byId("detail-vpk-author-item").style.display, "grid");
  bridge.BeginVPKEdit = async () => ({ ...session, hasMeta: true, idSource: "meta", author: "旧元数据作者" });
  bridge.QueryVPKEditWorkshop = async () => ({
    workshopId: "222222", title: "工坊标题", description: "工坊说明",
    author: "旧接口作者", creator: "76561198000000000", images: [],
  });
  const find = edit();
  await setImmediate();
  find("#meta-workshop-id").input("222222");
  await find(".meta-fetch").onclick();
  assert.equal(find("#meta-title").value, "工坊标题");
  assert.equal(find("#meta-description").value, "工坊说明");
  const selectors = [...byId("file-detail-modal").lastChild.nodes.keys()];
  assert.ok(!selectors.some((key) => /author|creator/i.test(key)));
  await find(".meta-save").onclick();
  assert.deepEqual(saves, [["abc", { workshopId: "222222", title: "工坊标题", description: "工坊说明" }, ""]]);
  assert.equal(byId("detail-vpk-author").textContent, file.author);
  assert.equal(byId("detail-vpk-author-item").style.display, "grid");
});

test("a detail with no preview opens an isolated draft, ignores the backdrop, then cancels on Escape", async () => {
  const find = edit();
  await setImmediate();
  assert.equal(find("#meta-title").value, "");
  assert.equal(find("#meta-title").placeholder, file.title);
  find("#meta-title").input("草稿");
  await find(".meta-local").onclick();
  assert.match(find(".modal-footer .meta-note span").textContent, /首帧/);
  closeModal({ target: byId("file-detail-modal") });
  assert.deepEqual(releases, []);
  document.dispatchEvent(Object.assign(new Event("keydown"), { key: "Escape" }));
  assert.deepEqual(releases, ["abc"]);
  assert.deepEqual(saves, []);
  assert.equal(document.activeElement, byId("edit-entry"));
  const again = edit();
  await setImmediate();
  assert.equal(again("#meta-title").value, "");
  assert.equal(again(".meta-save").disabled, true);
});

test("one confirmation commits the text and image together, and refreshes only on success", async () => {
  const find = edit();
  await setImmediate();
  find("#meta-title").input("新标题");
  await find(".meta-local").onclick();
  const save = find(".meta-save");
  assert.equal(save.disabled, false);
  assert.deepEqual(saves, []);
  await Promise.all([save.onclick(), save.onclick()]);
  assert.deepEqual(saves, [["abc", { title: "新标题", workshopId: "111111" }, "chosen"]]);
  assert.equal(refreshes, 1);
  assert.deepEqual(releases, []);
  assert.equal(document.activeElement, byId("edit-entry"));

  bridge.SaveVPKEdit = async () => { throw new Error("冲突"); };
  const retry = edit();
  await setImmediate();
  retry("#meta-title").input("另一个标题");
  await retry(".meta-save").onclick();
  assert.equal(refreshes, 1);
  assert.match(window.error, /冲突/);
  assert.equal(document.activeElement, byId("edit-entry"));
});

test("a late lookup cannot overwrite a new ID, and opening the gallery alone never fills metadata", async () => {
  const delayed = Promise.withResolvers();
  const find = edit();
  await setImmediate();
  bridge.QueryVPKEditWorkshop = () => delayed.promise;
  const previous = find(".meta-fetch").onclick();
  find("#meta-workshop-id").input("222222");
  bridge.QueryVPKEditWorkshop = async () => ({ workshopId: "222222", title: "新标题", images: [] });
  await find(".meta-remote").onclick();
  assert.equal(find("#meta-title").value, "");
  assert.match(find(".meta-tip").textContent, /没有可用图片/);
  await find(".meta-fetch").onclick();
  delayed.resolve({ workshopId: "111111", title: "旧标题", images: [] });
  await previous;
  assert.equal(find("#meta-title").value, "新标题");
  find(".close-btn").onclick();
  assert.deepEqual(releases, ["abc"]);
  assert.deepEqual(saves, []);
});

test("cancel before BeginVPKEdit returns still releases the late session", async () => {
  const delayed = Promise.withResolvers();
  bridge.BeginVPKEdit = () => delayed.promise;
  const find = edit();
  find(".meta-cancel").onclick();
  delayed.resolve(session);
  await setImmediate();
  assert.deepEqual(releases, ["abc"]);
  assert.deepEqual(saves, []);
});

test("empty gallery refresh discards only a vanished workshop image and can still save the text", async () => {
  let images = [{ id: "shot", role: "preview" }];
  bridge.QueryVPKEditWorkshop = async () => ({ workshopId: session.workshopId, images });
  bridge.LoadVPKEditImage = async () => ({ id: "remote-token", preview: "data:image/png;base64,AA==" });
  const find = edit();
  await setImmediate();
  const strip = find(".meta-gallery").querySelector(".detail-thumbnails");
  await find(".meta-remote").onclick();
  await setImmediate();
  strip.children[0].onclick();
  assert.equal(find(".meta-save").disabled, false);
  images = [];
  await find(".meta-remote").onclick();
  assert.equal(find(".meta-save").disabled, true);
  assert.equal(strip.children.length, 0);
  assert.equal(find(".meta-undo").hidden, true);
  assert.match(find(".meta-tip").textContent, /没有可用图片/);
  find("#meta-title").input("保留文字");
  await find(".meta-save").onclick();
  assert.deepEqual(saves, [["abc", { title: "保留文字", workshopId: session.workshopId }, ""]]);

  const local = edit();
  await setImmediate();
  await local(".meta-local").onclick();
  await local(".meta-remote").onclick();
  await local(".meta-save").onclick();
  assert.deepEqual(saves.at(-1), ["abc", {}, "chosen"]);
});

test("A → B → A ignores both late success and failure, and current failures preserve manual input", async () => {
  const first = Promise.withResolvers();
  const second = Promise.withResolvers();
  const find = edit();
  await setImmediate();
  const id = find("#meta-workshop-id");
  const title = find("#meta-title");
  const description = find("#meta-description");
  title.input("我的标题");
  bridge.QueryVPKEditWorkshop = () => first.promise;
  const oldA = find(".meta-fetch").onclick();
  id.input("222222");
  bridge.QueryVPKEditWorkshop = () => second.promise;
  const oldB = find(".meta-fetch").onclick();
  id.input(session.workshopId);
  bridge.QueryVPKEditWorkshop = async () => ({ workshopId: session.workshopId, title: "工坊", description: "新资料", images: [] });
  await find(".meta-fetch").onclick();
  first.resolve({ workshopId: session.workshopId, description: "过期资料", images: [] });
  second.reject(new Error("过期错误"));
  await Promise.all([oldA, oldB]);
  assert.equal(title.value, "我的标题");
  assert.equal(description.value, "新资料");
  assert.ok(!find("#meta-hint").classList.contains("error"));
  bridge.QueryVPKEditWorkshop = async () => { throw new Error("获取超时"); };
  await find(".meta-fetch").onclick();
  assert.match(find("#meta-hint").querySelector("span").textContent, /获取超时/);
  assert.equal(title.value, "我的标题");
  assert.equal(description.value, "新资料");
  assert.equal(find(".meta-fetch").disabled, false);
  assert.deepEqual(saves, []);
});
