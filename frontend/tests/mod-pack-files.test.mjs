import assert from "node:assert/strict";
import test from "node:test";
import {
  packFiles,
  unavailableReason,
} from "../src/js/features/mods/pack-files.js";

const local = (name, location = "root") => ({ name, location });
const empty = new Set();
const reason = (entry, category, tab = "body") =>
  unavailableReason(entry, tab, category, empty, empty);

test("pack picker includes all categories, hidden, disabled and workshop files", () => {
  const files = [
    local("voice"),
    local("_hidden", "disabled"),
    local("voice", "workshop"),
    local("base"),
  ];
  const rows = packFiles(files, [], "new");
  assert.deepEqual(
    rows.map((r) => r.file),
    files
  );
  assert.equal(reason(rows[0], "voice"), "");
  assert.equal(reason(rows[1], "none"), "");
  assert.match(reason(rows[2], "workshop"), /创意工坊/);
  assert.match(reason(rows[3], "platform"), /平台引用/);
  assert.equal(reason(rows[3], "platform", "parts"), "");
});

test("show ownership, prevent duplicate bodies, allow sharing and deselection", () => {
  const files = ["main", "sound", "extra"].map((name) => local(name));
  const packs = [
    {
      id: "first",
      name: "包一",
      parts: [
        { file: "main", kind: "main" },
        { file: "sound", kind: "shared" },
      ],
    },
  ];
  const rows = packFiles(files, packs, "second");
  assert.match(reason(rows[0], "none"), /包一/);
  assert.match(reason(rows[1], "voice"), /包一/);
  assert.equal(reason(rows[1], "voice", "parts"), "");
  const inDraft = new Set(["extra"]);
  assert.match(
    unavailableReason(rows[2], "body", "sound", inDraft, empty),
    /本包/
  );
  assert.equal(
    unavailableReason(rows[2], "parts", "sound", inDraft, inDraft),
    ""
  );
  assert.equal(reason(packFiles(files, packs, "first")[0], "none"), "");
});

test("duplicate local names remain visible and cannot be silently merged", () => {
  const rows = packFiles([local("same"), local("same", "disabled")], [], "new");
  assert.equal(rows.length, 2);
  for (const entry of rows) assert.match(reason(entry, "survivor"), /同名/);
});
