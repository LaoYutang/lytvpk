// Paths identify installed copies. The same workshop ID can be installed in
// multiple directories and the same file can be installed again later.
export function updatePathKey(path) {
  return String(path || "").replaceAll("/", "\\").replace(/\\+$/, "").toLowerCase();
}

export function updateTarget(row) {
  const { path, workshop_id, version, downloaded_at } = row;
  const target = { path, workshop_id, version, downloaded_at };
  if (row.tracking_started_at) target.tracking_started_at = row.tracking_started_at;
  return target;
}

const terminal = new Set(["completed", "failed", "cancelled"]);

function matchesInstall(target, item) {
  return target.workshop_id === item.workshop_id && target.downloaded_at === item.downloaded_at &&
    (target.tracking_started_at || "") === (item.tracking_started_at || "");
}

export function canEnqueue(row) {
  return !row.busy && (row.status === "ready" || row.canRetry);
}

export function buildModUpdateView(snapshot, tasks, pending, isTransferBusy) {
  const available = [], ignored = [];
  const current = new Map();
  for (const item of snapshot?.items || []) {
    const key = updatePathKey(item.path);
    if (!key || current.has(key)) continue;
    current.set(key, { ...item, busy: pending.has(key), status: "ready" });
  }

  // getUpdateTasks is newest-first. An active task reserves its destination
  // even if another Workshop version appeared while it was downloading.
  const byPath = new Map();
  for (const task of tasks) {
    const target = task.update_target;
    if (!target) continue;
    const key = updatePathKey(target.path);
    const item = current.get(key);
    if (!item || !matchesInstall(target, item)) continue;
    if (terminal.has(task.status) && target.version !== item.version) continue;
    const selected = byPath.get(key);
    if (!selected || (terminal.has(selected.status) && !terminal.has(task.status))) byPath.set(key, task);
  }

  const latest = new Map();
  for (const entry of snapshot?.history || []) {
    const key = updatePathKey(entry.path);
    if (!latest.has(key)) latest.set(key, entry);
  }

  for (const [key, item] of current) {
    const task = byPath.get(key);
    const previous = latest.get(key);
    if (task?.status === "completed") continue;
    if (item.ignored && (!task || terminal.has(task.status))) {
      ignored.push(item);
      continue;
    }
    if (item.blocked_reason && (!task || terminal.has(task.status))) {
      Object.assign(item, { status: "blocked", error: item.blocked_reason });
    } else if (task && task.status !== "cancelled") {
      const { id, status, progress, speed, downloaded_size, total_size, error, notice } = task;
      Object.assign(item, { task_id: id, status, progress, speed, downloaded_size, total_size, error, notice });
      item.busy ||= isTransferBusy(id);
    } else if (!task && previous?.status === "failed" && previous.version === item.version && matchesInstall(previous, item)) {
      // Clearing the downloads list does not remove update history.
      Object.assign(item, { status: "failed", error: previous.error, task_id: previous.task_id });
    }
    item.canRetry = item.status === "failed" && !item.busy;
    available.push(item);
  }

  const history = (snapshot?.history || []).map((entry) => {
    const key = updatePathKey(entry.path);
    const item = current.get(key);
    const canRetry = entry.status === "failed" && latest.get(key) === entry &&
      item?.canRetry === true && entry.version === item.version &&
      entry.task_id === item.task_id && matchesInstall(entry, item);
    return { ...entry, busy: item?.busy || false, canRetry };
  });
  return { available, history, ignored, count: available.filter(canEnqueue).length };
}
