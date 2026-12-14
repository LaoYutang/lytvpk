import { positionDownloadIndicator } from "./nav-indicator.js";

const groupDetails = {
  all: { name: "全部任务", empty: "暂无下载任务" },
  active: { name: "进行中", empty: "暂无进行中的任务" },
  completed: { name: "已完成", empty: "暂无已完成的任务" },
  failed: { name: "失败", empty: "暂无失败的任务" },
  cancelled: { name: "已取消", empty: "暂无已取消的任务" },
};
const groups = Object.keys(groupDetails);
const batchGroups = { pause: "active", resume: "active", retry: "failed" };

export function taskGroup(status) {
  if (status === "completed" || status === "failed" || status === "cancelled") return status;
  return "active";
}

export function taskGroupEmptyMessage(group) {
  return groupDetails[group].empty;
}

export function taskBatchAction(status) {
  if (["pending", "selecting_ip", "downloading"].includes(status)) return "pause";
  if (status === "paused") return "resume";
  if (status === "failed") return "retry";
  return null;
}

export function bindTaskGroups(selectGroup, runBatch, createIcon) {
  groups.forEach((group, index) => {
    const button = document.getElementById(`task-group-${group}`);
    button.addEventListener("click", () => selectGroup(group));
    button.addEventListener("keydown", (event) => {
      let next = index;
      if (event.key === "ArrowDown" || event.key === "ArrowRight") next++;
      else if (event.key === "ArrowUp" || event.key === "ArrowLeft") next--;
      else if (event.key === "Home") next = 0;
      else if (event.key === "End") next = groups.length - 1;
      else return;
      event.preventDefault();
      const selected = groups[(next + groups.length) % groups.length];
      selectGroup(selected);
      document.getElementById(`task-group-${selected}`).focus();
    });
  });
  for (const action of Object.keys(batchGroups)) {
    const button = document.getElementById(`task-batch-${action}`);
    button.prepend(createIcon(action));
    button.addEventListener("click", () => runBatch(action));
  }
}

export function updateTaskGroupIndicator(skipTransition = false) {
  const nav = document.getElementById("task-groups");
  if (nav?.inert) return;
  positionDownloadIndicator(nav, nav?.querySelector(".active"), skipTransition);
}

export function animateTaskGroupChange(previous, selected) {
  const panel = document.getElementById("downloads-panel-tasks");
  if (!panel || panel.hidden || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  const content = document.querySelector(".downloads-content");
  if (!content) return;
  // Reuse the active panel's CSS entrance, even for consecutive moves in the same direction.
  // Keep the panel mounted so its layout and controls stay available throughout the switch.
  panel.style.animation = "none";
  content.dataset.settingsDirection = groups.indexOf(selected) > groups.indexOf(previous) ? "down" : "up";
  void panel.offsetHeight;
  panel.style.animation = "";
}

export function updateTaskGroups(tasks, selected, busy) {
  const counts = { all: tasks.length, active: 0, completed: 0, failed: 0, cancelled: 0 };
  const available = new Set();
  for (const task of tasks) {
    counts[taskGroup(task.status)]++;
    const action = taskBatchAction(task.status);
    if (action) available.add(action);
  }
  for (const group of groups) {
    const count = document.getElementById(`task-count-${group}`);
    const value = String(counts[group]);
    if (count.textContent !== value) count.textContent = value;
  }
  // A status or count event must not interrupt a slide in progress.
  if (!document.getElementById(`task-group-${selected}`).classList.contains("active")) {
    for (const group of groups) {
      const button = document.getElementById(`task-group-${group}`);
      button.classList.toggle("active", group === selected);
      button.setAttribute("aria-pressed", String(group === selected));
      button.tabIndex = group === selected ? 0 : -1;
    }
    document.getElementById("task-group-title").textContent = groupDetails[selected].name;
    updateTaskGroupIndicator();
  }
  for (const [action, group] of Object.entries(batchGroups)) {
    const button = document.getElementById(`task-batch-${action}`);
    button.hidden = group !== selected;
    button.disabled = button.hidden || busy || !available.has(action);
  }
  return counts[selected];
}

export function batchPauseMessage({ known, unknown }) {
  const risks = [];
  if (known) risks.push(`${known} 个任务将清空已下载进度`);
  if (unknown) risks.push(`${unknown} 个任务可能清空已下载进度`);
  return `部分文件的服务器标识缺失或尚未通过验证。暂停后，${risks.join("，")}。进度清空的文件需要重新下载。确定全部暂停吗？`;
}

export function batchResultMessage(action, { applied, skipped, failures }) {
  const labels = { pause: "已请求暂停", resume: "已请求继续", retry: "已请求重试" };
  const parts = applied ? [`${labels[action]} ${applied} 项`] : [];
  if (skipped) parts.push(`跳过 ${skipped} 项`);
  if (failures?.length) parts.push(`${failures.length} 项操作失败，详见任务卡片`);
  return parts.join("，") || "没有符合条件的任务";
}
