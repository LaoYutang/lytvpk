import assert from "node:assert/strict";
import test from "node:test";
import { createTaskListStore } from "../src/js/features/downloads/task-list-state.js";

test("shuffled snapshots restore oldest first, preserving nanoseconds and numeric sequence ties", () => {
  const store = createTaskListStore();
  const ids = ["1900000000000000001-99", "1900000000000000002-9", "1900000000000000002-10"];
  const tasks = ids.map((id) => ({ id, created_at: "2026-12-14 10:03:00", status: "paused" }));
  store.applySnapshot([tasks[2], tasks[0], tasks[1]], store.beginRefresh());
  assert.deepEqual(store.values().map((task) => task.id), ids);
  store.upsert({ id: ids[0], status: "pending" });
  store.upsert({ id: ids[1], status: "downloading", progress: 42 });
  store.upsert({ id: ids[2], status: "completed" });
  assert.deepEqual(store.values().map((task) => task.id), ids);
  store.applySnapshot(tasks.toReversed(), store.beginRefresh());
  assert.deepEqual(store.values().map((task) => task.id), ids);
});

test("creation time takes priority and opaque legacy IDs keep their first-seen order on ties", () => {
  const store = createTaskListStore();
  const late = { id: "legacy-a", created_at: "2026-12-14 00:00:01" };
  const early = { id: "legacy-z", created_at: "2026-12-13 23:59:59" };
  const peer = { id: "legacy-b", created_at: early.created_at };
  store.applySnapshot([late, early, peer], store.beginRefresh());
  store.applySnapshot([peer, early, late], store.beginRefresh());
  store.upsert({ id: early.id, progress: 50 });
  assert.deepEqual(store.values().map((task) => task.id), [early.id, peer.id, late.id]);
});

test("old numeric IDs without creation metadata sort numerically", () => {
  const store = createTaskListStore();
  store.applySnapshot([{ id: "10" }, { id: "2" }], store.beginRefresh());
  assert.deepEqual(store.values().map((task) => task.id), ["2", "10"]);
});

test("late refresh snapshots cannot overwrite newer status or progress events", () => {
  const store = createTaskListStore();
  store.upsert({ id: "1", status: "downloading", progress: 2, title: "mod" });
  const request = store.beginRefresh();
  store.upsert({ id: "1", progress: 50 });
  store.applySnapshot([{ id: "1", status: "pending", progress: 0 }], request);
  assert.deepEqual(store.get("1"), { id: "1", status: "downloading", progress: 50, title: "mod" });
});

test("new task events survive a refresh that started before their arrival", () => {
  const store = createTaskListStore();
  const request = store.beginRefresh();
  store.upsert({ id: "2", status: "pending" });
  store.applySnapshot([], request);
  assert.equal(store.get("2").status, "pending");
});

test("a cleared-task snapshot removes only entries it can authoritatively replace", () => {
  const store = createTaskListStore();
  store.upsert({ id: "1", status: "completed" });
  store.upsert({ id: "2", status: "downloading" });
  const request = store.beginRefresh();
  store.upsert({ id: "2", progress: 30 });
  store.applySnapshot([], request);
  assert.equal(store.get("1"), undefined);
  assert.equal(store.get("2").progress, 30);
});

test("an older request completing last cannot restore removed tasks", () => {
  const store = createTaskListStore();
  const old = store.beginRefresh();
  const current = store.beginRefresh();
  assert.equal(store.applySnapshot([], current), true);
  assert.equal(store.applySnapshot([{ id: "1", status: "completed" }], old), false);
  assert.deepEqual(store.values(), []);
});

test("progress patches preserve task metadata and snapshots can refresh it later", () => {
  const store = createTaskListStore();
  store.upsert({ id: "1", title: "mod", file_url: "https://example.test/mod.vpk", progress: 0 });
  store.upsert({ id: "1", progress: 10 });
  assert.equal(store.get("1").file_url, "https://example.test/mod.vpk");
  const request = store.beginRefresh();
  store.applySnapshot([{ id: "1", title: "renamed", progress: 20 }], request);
  assert.equal(store.get("1").title, "renamed");
  assert.equal(store.get("1").progress, 20);
});

test("cover and VPK snapshots reconcile independent streams, including startup and late progress", () => {
  const store = createTaskListStore();
  const first = store.beginRefresh();
  const pending = { id: "1", cover_status: "pending", cover_sequence: 1 };
  const ready = { id: "1", cover_status: "ready", cover_available: true, cover_sequence: 3 };
  store.updateCover(ready);
  store.updateCover(pending);
  assert.equal(store.get("1"), undefined);
  store.applySnapshot([{ ...pending, status: "downloading" }], first);
  assert.equal(store.get("1").cover_status, "ready");
  const duringProgress = store.beginRefresh();
  store.upsert({ ...pending, status: "completed", progress: 100 });
  assert.equal(store.get("1").cover_status, "ready", "a delayed VPK event cannot regress a cover");
  store.applySnapshot([{ ...ready, cover_status: "completed", cover_sequence: 4, status: "downloading" }], duringProgress);
  assert.equal(store.get("1").status, "completed");
  assert.equal(store.get("1").cover_status, "completed");
  const clearing = store.beginRefresh();
  store.updateCover({ id: "1", cover_sequence: 5, cover_revision: 2, status: "downloading", progress: 0 });
  assert.equal(store.get("1").progress, 100);
  store.applySnapshot([], clearing);
  store.updateCover(ready);
  assert.equal(store.get("1"), undefined, "a cover-only notification cannot resurrect cleared tasks");
});

test("a cover event while refreshing cannot supersede a VPK install in the snapshot", () => {
  const store = createTaskListStore();
  const vpk = { id: "2", status: "downloading", cover_status: "downloading", cover_sequence: 1 };
  store.upsert(vpk);
  const request = store.beginRefresh();
  store.updateCover({ id: "2", cover_status: "failed", cover_sequence: 3 });
  store.applySnapshot([{ ...vpk, status: "completed" }], request);
  assert.equal(store.get("2").status, "completed");
  assert.equal(store.get("2").cover_status, "failed");
  assert.equal(store.updateCover({ id: "2", cover_status: "downloading", cover_sequence: 2 }), null);
});
