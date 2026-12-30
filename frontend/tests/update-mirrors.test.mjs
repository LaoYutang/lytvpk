import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { registerHooks } from "node:module";
import test from "node:test";
import { setImmediate } from "node:timers/promises";
import { checkAndInstallUpdate, configureUpdates, manualCheckUpdate, showUpdateModal } from "../src/js/features/update/updates.js";

const hooks = registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.endsWith("/logo.png")) {
      return { url: "data:text/javascript,export default ''", shortCircuit: true };
    }
    return nextResolve(specifier, context);
  },
});
const { renderAboutPage } = await import("../src/js/features/about/about.js");
hooks.deregister();

const html = await readFile(new URL("../index.html", import.meta.url), "utf8");
const urls = [
  "", "https://gh-proxy.com/", "https://gh.acmsz.top/", "https://hk.gh-proxy.com/",
  "https://v4.gh-proxy.org/", "https://ghproxy.net/", "https://ghproxy.io/",
];

class Element extends EventTarget {
  children = [];
  style = {};
  className = "";
  classList = {
    contains: (name) => this.className.split(" ").includes(name),
    add: (name) => { if (!this.classList.contains(name)) this.className += " " + name; },
    remove: (...names) => { this.className = this.className.split(" ").filter((n) => !names.includes(n)).join(" "); },
    toggle: (name, on) => on ? this.classList.add(name) : this.classList.remove(name),
  };
  constructor(tag) { super(); this.tag = tag; }
  append(...nodes) { this.children.push(...nodes); }
  appendChild(node) { this.append(node); }
  replaceChildren(...nodes) { this.children = nodes; }
  contains(node) { return this.children.includes(node); }
  cloneNode() {
    const copy = new Element(this.tag);
    copy.className = this.className;
    copy.textContent = this.textContent;
    copy.children = this.children.map((child) => child.cloneNode(true));
    return copy;
  }
  querySelectorAll(selector) {
    return this.children.flatMap((child) => [
      ...(selector === child.tag || child.classList.contains(selector.slice(1)) ? [child] : []),
      ...child.querySelectorAll(selector),
    ]);
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0]; }
}

function fixture(t, { beforeCheck, beforeMirrors } = {}) {
  const nodes = Object.fromEntries([...html.matchAll(/id="([\w-]+)"/g)].map(([, id]) => [id, new Element()]));
  for (const id of ["about-page-content", "about-check-update-btn", "about-update-status", "about-current-version"]) {
    nodes[id] = new Element();
  }
  nodes["about-check-update-btn"].append(new Element("span"));
  nodes["update-modal"].classList.add("hidden");
  const body = new Element();
  body.className = "modal-body";
  nodes["update-modal"].append(body);
  globalThis.document = Object.assign(new EventTarget(), {
    body: new Element(), createElement: (tag) => new Element(tag),
    getElementById: (id) => nodes[id], querySelectorAll: () => [],
  });
  globalThis.window = new EventTarget();
  t.after(() => { delete globalThis.document; delete globalThis.window; });

  const info = {
    has_update: true, latest_ver: "2.15.5", current_ver: "2.15.4",
    metadata_source: "mirror", has_official_digest: false,
    release_note: "【v2.15.5】\n- feat: <img src=x>",
  };
  const listeners = new Map();
  const downloads = [];
  const probes = [];
  const emit = (url, latency) => listeners.get("mirror_latency_result")?.({ url, latency });
  const CheckUpdate = async () => {
    await beforeCheck?.();
    return info;
  };
  configureUpdates({
    CheckUpdate,
    getConfig: () => ({}),
    GetMirrorsInitial: async () => {
      await beforeMirrors?.();
      return urls.map((url) => ({ url, latency: 0 }));
    },
    EventsOn: (name, fn) => { listeners.set(name, fn); return () => listeners.delete(name); },
    TestMirrorsLatency: (warmup) => { probes.push(warmup); emit(urls[6], 120); },
    DoUpdate: async (url) => { downloads.push(url); return "模拟下载失败"; },
  });
  return { nodes, info, CheckUpdate, emit, probes, downloads, listeners };
}

test("About check keeps the source list fixed and respects manual downloads", async (t) => {
  const { nodes, CheckUpdate, emit, probes, downloads, listeners } = fixture(t);
  await renderAboutPage({ CheckUpdate, showUpdateModal, GetAppVersion: async () => "2.15.4" });
  nodes["about-check-update-btn"].dispatchEvent(new Event("click"));
  await setImmediate();
  assert.match(nodes["about-update-status"].textContent, /2\.15\.5/);
  assert.equal(nodes["update-modal"].classList.contains("hidden"), false);
  assert.match(nodes["update-source-info"].textContent, /第三方镜像.*暂无官方 SHA-256/);
  assert.equal(nodes["release-notes-content"].querySelector(".update-note-text").textContent, "<img src=x>");

  const list = nodes["mirror-options-list"];
  const labels = () => list.children.map((option) => option.querySelector(".mirror-url").textContent);
  const expected = ["GitHub 直连", ...urls.slice(1), "自定义镜像源..."];
  const selected = nodes["mirror-select-value"];
  assert.deepEqual(labels(), expected);
  assert.equal(selected.value, urls[6], "the synchronous first probe is not lost");
  emit(urls[1], -1);
  emit(urls[4], 39);
  emit("", 52);
  assert.equal(selected.value, urls[4]);
  assert.equal(list.children[1].querySelector(".latency-tag").textContent, "超时");
  list.children[5].onclick();
  emit(urls[5], 300);
  emit(urls[2], 1);
  assert.equal(selected.value, urls[5]);
  assert.equal(nodes["mirror-selected-display"].querySelector(".latency-tag").textContent, "300ms");
  assert.deepEqual(downloads, []);
  await nodes["confirm-update-btn"].onclick();
  assert.deepEqual(downloads, [urls[5]]);

  nodes["refresh-mirrors-btn"].dispatchEvent(new Event("click"));
  assert.deepEqual(probes, [true, false]);
  emit("", 25);
  assert.equal(selected.value, "");
  list.children.at(-1).onclick();
  emit(urls[3], 3);
  assert.equal(nodes["custom-mirror-input"].classList.contains("hidden"), false);
  nodes["custom-mirror-input"].value = " https://mirror.example.com/ ";
  await nodes["confirm-update-btn"].onclick();
  assert.deepEqual(downloads, [urls[5], "https://mirror.example.com/"]);
  assert.deepEqual(labels(), expected);
  nodes["cancel-update-btn"].onclick();
  assert.equal(listeners.size, 0);
});

test("manual checks distinguish web fallback and available or missing GitHub digests", async (t) => {
  const { nodes, info } = fixture(t);
  for (const [source, digest, message] of [
    ["web", false, /发布页跳转.*暂无官方 SHA-256/],
    ["mirror", true, /第三方镜像.*安装前将按官方 SHA-256 校验/],
    ["github", true, /GitHub.*安装前将按官方 SHA-256 校验/],
    ["github", false, /GitHub.*暂无官方 SHA-256/],
  ]) {
    info.metadata_source = source;
    info.has_official_digest = digest;
    await manualCheckUpdate();
    const note = nodes["update-source-info"];
    assert.match(note.textContent, message);
    assert.equal(note.classList.contains("unverified"), !digest);
    nodes["cancel-update-btn"].onclick();
  }
});

test("About and settings identify fallback results even without an update", async (t) => {
  const { nodes, info, CheckUpdate, probes } = fixture(t);
  info.has_update = false;
  info.current_ver = info.latest_ver;
  await renderAboutPage({ CheckUpdate, showUpdateModal });
  for (const [source, hint] of [["mirror", "（镜像查询）"], ["web", "（网页查询）"], ["github", ""]]) {
    info.metadata_source = source;
    nodes["about-check-update-btn"].dispatchEvent(new Event("click"));
    await setImmediate();
    await manualCheckUpdate();
    for (const id of ["about-update-status", "update-status-msg"]) {
      assert.equal(nodes[id].textContent, `当前已是最新版本 v2.15.5${hint}`);
    }
  }
  assert.deepEqual(probes, []);
});

test("startup, About and settings share one check and one dialog until closed", async (t) => {
  const check = Promise.withResolvers();
  const mirrors = Promise.withResolvers();
  let checks = 0;
  let loads = 0;
  const { nodes, CheckUpdate, probes, listeners } = fixture(t, {
    beforeCheck: () => { checks++; return check.promise; },
    beforeMirrors: () => { loads++; return mirrors.promise; },
  });
  await renderAboutPage({ CheckUpdate, showUpdateModal });
  const startup = checkAndInstallUpdate();
  nodes["about-check-update-btn"].dispatchEvent(new Event("click"));
  assert.equal(checks, 1);
  check.resolve();
  await setImmediate();
  const settings = manualCheckUpdate();
  mirrors.resolve();
  await Promise.all([startup, settings]);
  assert.equal(checks, 1);
  assert.equal(loads, 1);
  assert.deepEqual(probes, [true]);
  assert.equal(listeners.size, 1);

  const body = nodes["update-modal"].querySelector(".modal-body");
  const notes = nodes["release-notes-content"];
  body.scrollTop = 179;
  notes.scrollTop = 80;
  await manualCheckUpdate();
  assert.equal(checks, 1);
  assert.equal(loads, 1);
  nodes["close-update-modal-btn"].onclick();
  assert.equal(listeners.size, 0);
  await manualCheckUpdate();
  assert.equal(checks, 2);
  assert.deepEqual(probes, [true, true]);
  assert.equal(body.scrollTop, 0);
  assert.equal(notes.scrollTop, 0);
  nodes["cancel-update-btn"].onclick();
});
