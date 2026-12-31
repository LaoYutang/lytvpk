import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import vm from "node:vm";

const source = await readFile(
  new URL("../src/js/features/file-list/render.js", import.meta.url),
  "utf8"
);
const renderList = source
  .slice(
    source.indexOf("export function renderFileList"),
    source.indexOf("export function refreshUpdateBadges")
  )
  .replace("export ", "");

test("manual pack expansion survives categorization, selections and filtering within the same directory", () => {
  const element = () => ({
    children: [],
    append(child) {
      this.children.push(child);
    },
  });
  const container = {
    ...element(),
    classList: { add() {}, remove() {} },
    replaceChildren() {
      this.children = [];
    },
  };
  const file = { path: "A/a.vpk" };
  const appState = {
    modLibrary: { root: "A", packTypes: [{ id: "map", name: "地图" }] },
    vpkFiles: [file],
    categoryFilter: "voice",
    selectedSecondaryTags: [],
    selectedLocations: [],
    selectedFiles: new Set([file.path]),
    packExpansion: new Map(),
  };
  const render = vm.runInNewContext(renderList + "\nrenderFileList", {
    appState,
    document: {
      getElementById: () => container,
      querySelector: () => null,
      createElement: element,
    },
    createTextElement: element,
    createFileItem: element,
    syncCategoryFilter() {},
    updateModRotationUI() {},
    packOf: () => ({ id: "pack-1", type: "map", name: "雨季" }),
  });
  const group = () => {
    render();
    return container.children[0];
  };
  const toggle = () => group().children[0].onclick({ preventDefault() {} });
  assert.equal(group().open, true);
  toggle();
  appState.modLibrary = structuredClone(appState.modLibrary);
  assert.equal(group().open, false);
  appState.vpkFiles = [];
  render();
  appState.vpkFiles = [file];
  assert.equal(group().open, false);
  appState.modLibrary.root = "B";
  assert.equal(group().open, true);
  appState.modLibrary.root = "A";
  assert.equal(group().open, false);
  toggle();
  appState.categoryFilter = "";
  appState.selectedFiles.clear();
  assert.equal(group().open, true);
});
