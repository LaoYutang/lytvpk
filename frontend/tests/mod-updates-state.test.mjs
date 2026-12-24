import assert from "node:assert/strict";
import test from "node:test";
import {
  buildModUpdateView, canEnqueue, updateTarget,
} from "../src/js/features/update/mod-updates-state.js";

const first = {
  workshop_id: "9007199254740993", downloaded_at: "2026-01-10T12:00:00Z",
  path: "D:/addons/one.vpk", version: "2026-01-20T12:00:00Z",
};
const second = { ...first, path: "D:/addons/disabled/one.vpk" };
const task = (status, target = first) => ({ id: "42-1", status, update_target: target, progress: 100 });
const failed = { ...first, task_id: "42-1", attempt: 1, status: "failed", error: "VPK 替换失败" };
function view(items, tasks = [], history = [], pending = new Set()) {
  return buildModUpdateView({ items, history }, tasks, pending, () => false);
}

test("manual tracking dates survive queueing and distinguish a later rebinding", () => {
  const tracked = { ...first, downloaded_at: "", tracking_started_at: "2026-01-13T12:00:00Z" };
  const rebound = { ...tracked, tracking_started_at: "2026-01-14T12:00:00Z" };
  const row = view([tracked]).available[0];
  assert.deepEqual(updateTarget(row), tracked);
  assert.equal(view([tracked], [task("downloading", tracked)]).count, 0);
  assert.equal(view([rebound], [task("completed", tracked)]).count, 1);
  assert.equal(view([rebound], [], [{ ...failed, ...tracked }]).history[0].canRetry, false);
});

test("only idle, distinct installation targets can be submitted together", () => {
  const v = view([first, { ...first, path: first.path.toUpperCase() }, second, { ...first, path: "D:/addons/three.vpk", ignored: true }]);
  assert.equal(v.count, 2);
  assert.deepEqual(v.available.filter(canEnqueue).map(updateTarget), [first, second]);
  assert.equal(v.ignored.length, 1);
  const pending = new Set(["d:\\addons\\one.vpk"]);
  assert.equal(view([first, second], [], [], pending).count, 1);
  const busy = view([{ ...first, blocked_reason: "已有普通下载" }]);
  assert.equal(busy.count, 0);
  assert.equal(busy.available[0].status, "blocked");
});

test("progress at 100%, pause and finalization retain the row and reserve only that copy", () => {
  for (const status of ["pending", "selecting_ip", "downloading", "pausing", "paused", "finalizing", "failing", "cancelling"]) {
    const v = view([first, second], [task(status)]);
    assert.equal(v.available[0].status, status);
    assert.equal(v.available[0].progress, 100);
    assert.equal(v.count, 1);
    assert.deepEqual(v.available.filter(canEnqueue).map(updateTarget), [second]);
  }
  assert.deepEqual(view([first], [task("completed")]).available, []);
  assert.equal(view([first], [task("cancelled")]).count, 1);
});

test("a failed attempt can be retried from either tab even after clearing finished downloads", () => {
  const entries = [{ ...failed, attempt: 2 }, failed];
  for (const tasks of [[], [task("failed")]]) {
    const v = view([first], tasks, entries);
    assert.equal(v.count, 1);
    assert.ok(v.available[0].canRetry);
    assert.deepEqual(v.history.map(row => row.canRetry), [true, false]);
  }
  assert.equal(view([first], [task("pending")], entries).history[0].canRetry, false);
  assert.equal(view([first], [task("completed")], entries).history[0].canRetry, false);
});

test("old tasks cannot hide a newer version or a reinstalled copy", () => {
  for (const changed of [{ ...first, version: "2026-02-10T00:00:00Z" }, { ...first, downloaded_at: "2026-01-12T13:00:00Z" }]) {
    const v = view([changed], [task("completed")], [failed]);
    assert.equal(v.count, 1);
    assert.equal(v.available[0].status, "ready");
    assert.equal(v.history[0].canRetry, false);
  }
  const next = view([{ ...first, version: "2026-02-10T00:00:00Z" }], [task("downloading")]);
  assert.equal(next.count, 0);
  assert.equal(next.available[0].status, "downloading");
});
