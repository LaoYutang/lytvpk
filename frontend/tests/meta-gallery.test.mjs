import assert from "node:assert/strict";
import test from "node:test";
import { setImmediate } from "node:timers/promises";
import { createMetaGallery } from "../src/js/features/modals/meta-gallery.js";

class Element extends EventTarget {
  children = [];
  classes = new Set();
  classList = {
    contains: (key) => this.classes.has(key),
    add: (key) => this.classes.add(key),
    remove: (key) => this.classes.delete(key),
    toggle: (key, on) => on ? this.classes.add(key) : this.classes.delete(key),
  };
  set className(name) { this.classes = new Set(name.split(" ")); }
  setAttribute(key, value) { this[key] = value; }
  getAttribute(key) { return this[key]; }
  replaceChildren(...children) {
    this.children = children;
    for (const child of children) child.parent = this;
  }
  append(child) { this.children.push(child); child.parent = this; }
  remove() { this.parent.children = this.parent.children.filter((item) => item !== this); }
  querySelector(selector) { return this.children.find((item) => item.classes.has(selector.slice(1))); }
  decode() { return Promise.resolve(); }
}

const sources = (count) => Array.from({ length: count }, (_, i) => ({ id: i, role: i ? "preview" : "cover" }));
const image = (id) => ({ id, preview: "data:image/jpeg;base64,AA==" });

function setup(load) {
  const root = new Element();
  const strip = new Element();
  strip.className = "detail-thumbnails";
  root.append(strip);
  for (const name of ["meta-prev", "meta-next"]) {
    const button = new Element();
    button.className = name;
    root.append(button);
  }
  const selected = [];
  const gallery = createMetaGallery(root, load, (data, label) => selected.push(data ? [data.id, label] : null));
  return { gallery, strip, selected, root };
}

test.beforeEach(() => {
  globalThis.document = { createElement: () => new Element() };
  globalThis.ResizeObserver = class { observe() {} disconnect() {} };
});
test.afterEach(() => {
  delete globalThis.document;
  delete globalThis.ResizeObserver;
});

test("partial completion preserves order, skeletons and explicit retries", async () => {
  const slow = Promise.withResolvers();
  const calls = [];
  const { gallery, strip, selected } = setup(async (id, retry) => {
    calls.push([id, retry]);
    if (id === 0) return slow.promise;
    if (id === 2 && !retry) throw new Error("网络超时");
    return image("token-" + id);
  });
  const candidates = sources(7);
  gallery.show(candidates);
  assert.equal(calls.length, 4);
  const [cover, shot, failed] = strip.children;
  await setImmediate();
  assert.equal(calls.length, 7);
  assert.equal(cover.disabled, true);
  assert.ok(cover.classList.contains("skeleton-anim"));
  assert.equal(shot.disabled, false);
  assert.ok(!shot.classList.contains("skeleton-anim"));
  assert.equal(failed.textContent, "重试");
  assert.deepEqual(selected, []);
  shot.onclick();
  assert.deepEqual(selected, [["token-1", "工坊截图 1"]]);
  gallery.show(candidates);
  assert.equal(calls.length, 7);
  failed.onclick();
  failed.onclick();
  await setImmediate();
  assert.deepEqual(calls.slice(7), [[2, true]]);
  assert.ok(shot.classList.contains("active"));
  assert.equal(failed.disabled, false);
  slow.resolve(image("token-1"));
  await setImmediate();
  assert.equal(strip.children.length, 6);
  assert.equal(strip.children[0], cover);
  assert.ok(cover.classList.contains("active"));
  assert.deepEqual(selected.at(-1), ["token-1", "工坊封面"]);
  gallery.show(sources(7));
  assert.equal(strip.children.length, 6);
  assert.equal(calls.length, 8);
  gallery.show([{ id: 1, role: "preview" }]);
  assert.equal(calls.length, 8);
  assert.equal(strip.children[0], cover);
  assert.ok(cover.classList.contains("active"));
  assert.deepEqual(selected.at(-1), ["token-1", "工坊截图 1"]);
  assert.equal(cover.querySelector(".meta-cover"), undefined);
});

test("refreshing roles keeps the selected file, updates its badge and never selects a replacement", async () => {
  const { gallery, strip, selected } = setup(async (id) => image("file-" + id));
  gallery.show(sources(2));
  await setImmediate();
  const [cover, shot] = strip.children;
  shot.onclick();
  gallery.show([{ id: 1, role: "cover" }, { id: 0, role: "preview" }]);
  assert.equal(strip.children[0], shot);
  assert.equal(shot.querySelector(".meta-cover").textContent, "工坊封面");
  assert.equal(cover.querySelector(".meta-cover"), undefined);
  assert.deepEqual(selected.at(-1), ["file-1", "工坊封面"]);
  gallery.show(sources(2));
  assert.equal(shot.querySelector(".meta-cover"), undefined);
  assert.deepEqual(selected.at(-1), ["file-1", "工坊截图 1"]);
  gallery.show(sources(1));
  assert.equal(selected.at(-1), null);
  assert.ok(!cover.classList.contains("active"));
  gallery.show(sources(2));
  await setImmediate();
  assert.ok(strip.children.every((item) => !item.classList.contains("active")));
});

test("thumbnail selection waits for decode and remote URLs never enter an image element", async () => {
  const decoding = Promise.withResolvers();
  const { gallery, strip } = setup(async (id) => id === 0 ? image("file") :
    { id: "remote", preview: "https://example.invalid/cover.jpg" });
  gallery.show(sources(2));
  const [first, second] = strip.children;
  first.children[0].decode = () => decoding.promise;
  const remoteImage = second.children[0];
  await setImmediate();
  assert.equal(first.disabled, true);
  assert.equal(second.textContent, "重试");
  assert.equal(remoteImage.src, undefined);
  decoding.resolve();
  await setImmediate();
  assert.equal(first.disabled, false);
});

test("changing IDs drops queued work and ignores stale downloads even if candidates reuse an ID", async () => {
  const old = Promise.withResolvers();
  let calls = 0;
  const { gallery, strip, selected } = setup(() => ++calls <= 4 ? old.promise : image("current"));
  gallery.show(sources(20));
  gallery.reset();
  gallery.show(sources(1));
  old.resolve(image("stale"));
  await setImmediate();
  assert.equal(calls, 5);
  assert.equal(strip.children.length, 1);
  strip.children[0].onclick();
  assert.deepEqual(selected, [["current", "工坊封面"]]);
  gallery.dispose();
  assert.equal(strip.children.length, 0);
});
