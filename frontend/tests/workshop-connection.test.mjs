import assert from "node:assert/strict";
import test from "node:test";
import { getAPILineSnapshot, setAPILineState } from "../src/js/core/api-line.js";
import {
  getWorkshopRoute, isCurrentWorkshopRoute, originalWorkshopImageURL,
  setWorkshopImageBaseURL, setWorkshopProxyState, workshopImageURL,
} from "../src/js/core/workshop-connection.js";

const source = "https://images.steamusercontent.com/ugc/123/test/?imw=200&imh=90";
const base = "http://127.0.0.1:12345/proxy?token=local-token&url=";
const config = { enabled: true, type: "http", host: "localhost", port: 8080 };

test("proxy only changes the Workshop route and invalidates stale requests on server changes", () => {
  const saved = setAPILineState("backup");
  const direct = getWorkshopRoute();
  setWorkshopProxyState(config);
  const first = getWorkshopRoute();
  assert.equal(first.line, "primary");
  assert.equal(isCurrentWorkshopRoute(direct), false);
  setWorkshopProxyState({ ...config });
  assert.equal(isCurrentWorkshopRoute(first), true);
  setWorkshopProxyState({ ...config, port: 8081 });
  assert.equal(isCurrentWorkshopRoute(first), false);
  setWorkshopProxyState({ enabled: false });
  assert.equal(getWorkshopRoute().line, "backup");
  assert.deepEqual(getAPILineSnapshot(), saved);
  assert.equal(isCurrentWorkshopRoute(direct), false);
});

test("previews never fall back to a remote source and local tokens stay out of stored items", () => {
  const local = base + encodeURIComponent(source);
  const thumb = local.replace("/proxy?", "/thumbnail?preferred=1&");
  setWorkshopProxyState(config);
  assert.equal(workshopImageURL(source), "");
  setWorkshopImageBaseURL(base);
  assert.equal(workshopImageURL(source), local);
  for (const value of [local, thumb]) {
    assert.equal(workshopImageURL(value), value);
    assert.equal(originalWorkshopImageURL(value), source);
    assert.equal(workshopImageURL(value.replace("12345", "9876")), local);
  }
  for (const value of ["http://localhost:19527/", "https://example.com/file.jpg", "https://images.steamusercontent.com.invalid/", "data:text/plain,abc"]) {
    assert.equal(workshopImageURL(value), "");
  }
  setWorkshopImageBaseURL("");
  assert.equal(workshopImageURL(thumb), "");
  setWorkshopProxyState({ enabled: false });
  assert.equal(workshopImageURL(source), source);
});
