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

// Events received after a refresh started are newer than that refresh's snapshot.
export function createTaskListStore() {
  const entries = new Map();
  let revision = 0;
  let requestSequence = 0;

  return {
    beginRefresh() {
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
        if (!entry || entry.revision <= token.revision) {
          entries.set(id, { task: { ...task, id }, revision: token.revision });
        }
      }
      for (const [id, entry] of entries) {
        if (!present.has(id) && entry.revision <= token.revision) entries.delete(id);
      }
      return true;
    },
    upsert(task) {
      if (task?.id == null) return null;
      const id = String(task.id);
      const merged = { ...entries.get(id)?.task, ...task, id };
      entries.set(id, { task: merged, revision: ++revision });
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
