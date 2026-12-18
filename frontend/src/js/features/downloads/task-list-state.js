const taskIdOrder = new Intl.Collator(undefined, { numeric: true });
const numericTaskId = /^\d+(?:-\d+)?$/;

function compareTaskCreation(a, b) {
  // Go emits local time as YYYY-MM-DD HH:mm:ss. The numeric ID contains
  // nanoseconds and a sequence, so compare its digits without rounding to Number.
  const first = a.created_at || "";
  const second = b.created_at || "";
  if (first !== second) return first < second ? -1 : 1;
  // Opaque legacy IDs tie and retain their first-seen Map order.
  return taskIdOrder.compare(numericTaskId.test(a.id) ? a.id : "", numericTaskId.test(b.id) ? b.id : "");
}

// A cover can still advance after the VPK has stopped. Its events must not
// supersede a newer VPK snapshot (including removal), or vice versa.
function withNewerCover(task, update) {
  if (update?.cover_sequence == null || update.cover_sequence <= (task.cover_sequence ?? -1)) return task;
  const merged = { ...task };
  for (const [key, value] of Object.entries(update)) {
    if (key.startsWith("cover_")) merged[key] = value;
  }
  return merged;
}

// Events received after a refresh started are newer than that refresh's snapshot.
export function createTaskListStore() {
  const entries = new Map();
  let revision = 0;
  let requestSequence = 0;
  let pendingCovers;

  return {
    beginRefresh() {
      pendingCovers = new Map();
      return { request: ++requestSequence, revision };
    },
    applySnapshot(tasks, token) {
      if (token.request !== requestSequence) return false;
      const present = new Set();
      for (const task of tasks || []) {
        if (task?.id == null) continue;
        const id = String(task.id);
        present.add(id);
        const entry = entries.get(id);
        if (entry && entry.revision > token.revision) {
          entry.task = withNewerCover(entry.task, task);
        } else {
          const current = withNewerCover({ ...task, id }, entry?.task ?? pendingCovers?.get(id));
          entries.set(id, { task: current, revision: token.revision });
        }
      }
      pendingCovers = null;
      for (const [id, entry] of entries) {
        if (!present.has(id) && entry.revision <= token.revision) entries.delete(id);
      }
      return true;
    },
    upsert(task) {
      if (task?.id == null) return null;
      const id = String(task.id);
      const previous = entries.get(id)?.task ?? pendingCovers?.get(id);
      const merged = withNewerCover({ ...entries.get(id)?.task, ...task, id }, previous);
      entries.set(id, { task: merged, revision: ++revision });
      return merged;
    },
    updateCover(update) {
      if (update?.id == null) return null;
      const id = String(update.id);
      const entry = entries.get(id);
      if (!entry) {
        // A restored task's cover may finish during the first GetDownloadTasks.
        // Never recreate a cleared task from a cover notification alone.
        if (pendingCovers) pendingCovers.set(id, withNewerCover(pendingCovers.get(id) || {}, update));
        return null;
      }
      const merged = withNewerCover(entry.task, update);
      if (merged === entry.task) return null;
      entry.task = merged;
      return merged;
    },
    get(id) {
      return entries.get(String(id))?.task;
    },
    values() {
      return Array.from(entries.values(), (entry) => entry.task).sort(compareTaskCreation);
    },
  };
}
