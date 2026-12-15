import assert from "node:assert/strict";
import { registerHooks } from "node:module";
import test from "node:test";

test("startup without URL.canParse reaches storage even when the optional image bridge fails", async (t) => {
  const descriptor = Object.getOwnPropertyDescriptor(URL, "canParse");
  delete URL.canParse;
  t.after(() => {
    if (descriptor) Object.defineProperty(URL, "canParse", descriptor);
    delete globalThis.document;
    delete globalThis.window;
  });

  const base = "http://127.0.0.1:12345/proxy?token=session-only&url=";
  const source = "https://images.steamusercontent.com/ugc/123/test.jpg";
  const local = base + encodeURIComponent(source);
  const calls = [];
  const saves = [];
  let proxyEnabled = false;
  const App = {
    GetConfigMigrationVersion: async () => 2,
    GetAppConfig: async () => {
      calls.push("config");
      return { workshopProxy: { enabled: proxyEnabled, type: "http", host: "localhost", port: 8080 } };
    },
    GetServerStorage: async () => ({}),
    GetWorkshopWatchLaterStorage() {
      calls.push("watch-later");
      // Stop before the desktop UI is mounted. Only the bridge and DOM are simulated.
      return new Promise(() => {});
    },
    SaveWorkshopWatchLaterStorage: async (data) => saves.push(data),
  };
  globalThis.document = Object.assign(new EventTarget(), {
    getElementById: () => null, querySelector: () => null, querySelectorAll: () => [],
  });
  globalThis.window = Object.assign(new EventTarget(), {
    runtime: { EventsOnMultiple() {} }, go: { app: { App } },
  });
  const hooks = registerHooks({
    resolve(specifier, context, nextResolve) {
      if (/\.(css|png)$/.test(specifier)) return { url: "data:text/javascript,export default ''", shortCircuit: true };
      if (/wailsjs\/(go\/app\/App|runtime\/runtime)$/.test(specifier)) specifier += ".js";
      return nextResolve(specifier, context);
    },
  });
  try {
    await import("../src/js/main.js");
  } finally {
    hooks.deregister();
  }
  const { getWorkshopPreviewImages } = await import("../src/js/features/workshop/detail-images.js");
  const { createWatchLaterItem, saveWatchLaterItems } = await import("../src/js/features/workshop/watch-later.js");
  const item = { publishedfileid: "123", preview_url: source };
  async function start(getBase) {
    calls.length = 0;
    App.GetWorkshopImageBaseURL = () => {
      calls.push("image");
      return getBase();
    };
    document.dispatchEvent(new Event("DOMContentLoaded"));
    await new Promise(setImmediate);
    assert.deepEqual(calls, ["image", "config", "watch-later"]);
    return getWorkshopPreviewImages(item);
  }

  assert.deepEqual(await start(async () => base), [source]);
  proxyEnabled = true;
  assert.deepEqual(await start(async () => base), [local]);
  const thumbnail = local.replace("/proxy?", "/thumbnail?");
  assert.deepEqual(getWorkshopPreviewImages({ previews: [
    thumbnail, local.replace("session-only", "old-token"), "not a URL",
    "http://images.steamusercontent.com/test.jpg", "https://user@images.steamusercontent.com/test.jpg",
    "https://images.steamusercontent.com.invalid/test.jpg",
    base.replace("session-only", "old-token") + encodeURIComponent("https://[invalid"),
  ] }), [thumbnail, local]);
  saveWatchLaterItems([createWatchLaterItem(item)]);
  assert.equal(saves[0].items[0].preview_url, source);
  assert.doesNotMatch(JSON.stringify(saves), /session-only|127\.0\.0\.1/);

  for (const getBase of [
    () => { throw new Error("bridge unavailable"); },
    async () => { throw new Error("request rejected"); },
    async () => "not a URL",
    async () => base.replace("127.0.0.1", "example.com"),
  ]) {
    assert.deepEqual(await start(async () => base), [local]);
    assert.deepEqual(await start(getBase), [], "no stale local address or direct fallback");
  }
});
