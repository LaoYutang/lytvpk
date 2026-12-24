import assert from "node:assert/strict";
import test from "node:test";
import { buildMetaPatch, createMetaDraft, validWorkshopID } from "../src/js/features/modals/meta-draft.js";

function setup(meta = {}) {
  const fields = Object.fromEntries(["workshopId", "title", "description"].map((key) => [key, new EventTarget()]));
  const draft = createMetaDraft(meta, fields);
  const type = (key, value) => {
    fields[key].value = value;
    fields[key].dispatchEvent(new Event("input"));
  };
  return { fields, draft, type };
}

test("workshop IDs retain precision up to the signed 64-bit limit", () => {
  for (const id of ["100000", "00100000", "3512345678", "9223372036854775807"]) assert.ok(validWorkshopID(id));
  for (const id of ["", "99999", "12345e6", "-100000", "9223372036854775808"]) assert.ok(!validWorkshopID(id));
});

test("image-only saves never write inferred IDs, text edits only bind a new sidecar", () => {
  for (const hasMeta of [true, false]) {
    for (const idSource of ["vpk", "filename"]) {
      const { draft, type } = setup({ workshopId: "100001", hasMeta, idSource });
      assert.deepEqual(draft.patch(), {});
      type("title", "地图");
      assert.deepEqual(draft.patch(), hasMeta ? { title: "地图" } : { title: "地图", workshopId: "100001" });
      type("title", "");
      assert.deepEqual(draft.patch(), {});
      draft.fill({ title: "工坊标题" });
      assert.deepEqual(draft.patch(), { workshopId: "100001" });
    }
  }
});

test("manual information without an ID does not synthesize any other fields", () => {
  const { draft, type } = setup();
  type("description", "手动说明");
  assert.deepEqual(draft.patch(), { description: "手动说明" });
});

test("legacy author and creator values are never editable or submitted", () => {
  const initial = { hasMeta: true, idSource: "meta", workshopId: "123456", title: "标题", description: "说明", author: "原作者" };
  const legacy = { ...initial, author: "旧接口作者", creator: "76561198000000000" };
  const { draft } = setup(initial);
  draft.fill(legacy);
  assert.deepEqual(draft.patch(), {});
  assert.deepEqual(buildMetaPatch(initial, { ...legacy, title: "新标题" }), { title: "新标题" });
});

test("workshop changes preserve typed fields and discard the previous automatic suggestions", () => {
  const { draft, type } = setup({
    hasMeta: true, workshopId: "100000", idSource: "meta", description: "原描述",
  });
  type("title", "手填标题");
  draft.fill({ title: "工坊标题", description: "工坊描述" });
  assert.deepEqual(draft.patch(), { title: "手填标题", description: "工坊描述" });
  type("workshopId", "100001");
  draft.resetFetched();
  assert.deepEqual(draft.patch(), { title: "手填标题", workshopId: "100001" });
  type("workshopId", "");
  type("description", "");
  assert.deepEqual(draft.patch(), { title: "手填标题", workshopId: "", description: "" });
});
