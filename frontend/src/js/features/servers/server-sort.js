const nameOrder = new Intl.Collator("zh-CN-u-co-pinyin", {
  sensitivity: "base",
  numeric: true,
});

let mode = "weight";
let weightedRows = [];
let pending = false;

// 始终从 getServers() 的原始顺序出发，同值不受此前选择的排序方式影响。
function applyOrder() {
  pending = false;
  const list = document.getElementById("server-list");
  if (!list || weightedRows.length < 2 || weightedRows[0].item.parentElement !== list) return;

  const rows = [...weightedRows];
  if (mode === "name") {
    rows.sort((a, b) => nameOrder.compare(a.name, b.name));
  } else if (mode === "players") {
    rows.sort((a, b) => b.players - a.players);
  }

  rows.forEach(({ item }, index) => {
    const current = list.children[index];
    if (current !== item) list.insertBefore(item, current);
  });
}

export function setServerSort(value) {
  mode = value;
  applyOrder();
}

export function resetServerOrder(rows) {
  weightedRows = rows;
  applyOrder();
}

export function finishServerRefresh() {
  // 一轮查询全部结束才发布人数快照。刷新中切换排序仍使用上一轮结果。
  for (const row of weightedRows) row.players = row.nextPlayers;
  if (mode === "players") {
    pending = true;
    flushServerOrder();
  }
}

export function flushServerOrder() {
  if (!pending) return;
  const list = document.getElementById("server-list");
  if (list.querySelector(".server-item:hover, .server-item:focus-visible, .server-item :focus-visible")) return;
  if (list.querySelector('.server-item[data-query-state="loading"]')) return;
  for (const id of ["global-dropdown", "server-sort-menu"]) {
    const menu = document.getElementById(id);
    if (menu && !menu.classList.contains("hidden")) return;
  }
  applyOrder();
}

export function setupServerOrderListeners() {
  const list = document.getElementById("server-list");
  // 等浏览器更新悬停和焦点后再决定是否移动，避免指针跨过子元素时误触发。
  const resume = () => {
    if (pending) requestAnimationFrame(flushServerOrder);
  };
  list.addEventListener("pointerout", resume);
  list.addEventListener("focusout", resume);
}
