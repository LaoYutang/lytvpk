import { showError, showSuccess } from "../../core/toast.js";
import {
  createPlayerChip,
  createSteamPlayerLookupView,
  playerName,
  renderAvatar,
  renderComparison,
  renderPlayerStats,
  setButtonLabel,
} from "./steam-player-lookup-view.js";
import { OVERVIEW_GROUPS, overviewValue, weaponRows } from "./steam-player-stats.js";

const PLAYER_LIMIT = 3;
const MIN_COMPARE = 2;
const ERROR_STATES = new Map([
  ["invalid_steamid64", ["Steam ID 格式不正确", "请输入 SteamID64、Steam2 或 Steam3。", false]],
  ["profile_private", ["玩家资料未公开", "这位玩家的 Steam 资料无法查看。", false]],
  ["player_not_found", ["未找到玩家", "请检查 Steam ID 是否正确。", false]],
  ["upstream_rate_limited", ["查询过于频繁", "请稍后再试。", true]],
  ["upstream_failure", ["Steam 查询暂不可用", "暂未取得完整的 Steam 数据，请稍后重试。", true]],
  ["service_unavailable", ["查询服务暂不可用", "请稍后重试。", true]],
  ["network_error", ["网络连接失败", "请检查网络连接后重试。", true]],
  ["request_timeout", ["查询超时", "请稍后重试。", true]],
]);

let activeDialog;

function statusMessage(result, fallback) {
  const message = result?.message || fallback;
  const wait = result?.retry_after_seconds;
  return Number.isFinite(wait) && wait > 0 && !/\d+\s*秒/u.test(message)
    ? `${message} 请等待 ${Math.ceil(wait)} 秒后重试。`
    : message;
}

export function openSteamPlayerLookup({ lookupPlayer, copyText, openExternal, initialSteamID = "" } = {}) {
  if (activeDialog?.isConnected) {
    activeDialog.querySelector("#sp-close").focus();
    return;
  }

  const previousFocus = document.activeElement;
  const background = document.getElementById("app");
  const wasInert = background?.inert;
  const overlay = createSteamPlayerLookupView();
  const $ = (id) => overlay.querySelector("#sp-" + id);
  const body = overlay.querySelector(".sp-body");
  const input = $("id-input");
  const submit = $("submit");
  const retry = $("retry");
  const comparisonTable = $("compare-table");
  const compareScroll = $("compare-scroll");
  const compareOpen = $("compare-open");
  const add = $("add");
  const selected = new Map();

  let current;
  let inCompare = false;
  let gameView = "overview";
  let compareMode = "overview";
  let group = OVERVIEW_GROUPS[0];
  let request = 0;
  let pendingQuery = "";
  let lastQuery = "";
  let rateLimitedUntil = 0;
  let retryTimer;

  function updatePressed(attribute, value) {
    for (const control of overlay.querySelectorAll(`[${attribute}]`)) {
      control.setAttribute("aria-pressed", String(control.getAttribute(attribute) === value));
    }
  }

  function renderTray() {
    $("selection-label").textContent = "对比列表 · " + selected.size;
    compareOpen.disabled = selected.size < MIN_COMPARE;
    compareOpen.title = compareOpen.disabled ? "加入至少两位玩家后可查看对比" : "";
    const chips = [...selected.values()].map(({ player }) => createPlayerChip(player));
    if (!chips.length) {
      const empty = document.createElement("span");
      empty.className = "sp-empty";
      empty.textContent = "加入至少两位玩家后可查看对比";
      chips.push(empty);
    }
    $("selection").replaceChildren(...chips);
    if (!current) return;
    const included = selected.has(current.player.steamid64);
    const full = selected.size >= PLAYER_LIMIT;
    add.disabled = included || full;
    const label = included ? "已加入" : full ? "对比列表已满" : "加入对比";
    setButtonLabel(add, label, included ? "check" : "add");
  }

  function renderGame() {
    updatePressed("data-game-view", gameView);
    const hasOverview = OVERVIEW_GROUPS.some(({ metrics }) => metrics.some(([key]) => overviewValue(current, key) !== null));
    const hasWeapons = weaponRows([current]).length > 0;
    const overview = gameView === "overview";
    $("game-empty").hidden = overview ? hasOverview : hasWeapons;
    $("overview").hidden = !overview || !hasOverview;
    $("weapons").hidden = overview || !hasWeapons;
  }

  function renderProfile(account) {
    current = account;
    const { player, status, message } = account;
    $("profile-result").hidden = false;
    $("profile-name").textContent = playerName(player);
    $("profile-name").title = playerName(player);
    $("profile-id").textContent = player.steamid64;
    renderAvatar(player, $("profile-avatar"));

    const partial = $("partial");
    const noGameStats = status === "game_stats_unavailable" && account.game == null;
    partial.hidden = !status || status === "ok" || noGameStats;
    partial.textContent = partial.hidden ? "" : statusMessage(account, "暂未取得完整的 Steam 数据。");
    $("game-empty").querySelector("p").textContent = noGameStats
      ? message || "Steam 暂未返回《求生之路 2》统计。"
      : "Steam 暂未返回《求生之路 2》统计。";

    renderPlayerStats(account, $("metrics"), $("summary-groups"), $("weapon-rows"));
    $("weapons").querySelector(".sp-table-scroll").scrollTo(0, 0);
    renderGame();
    renderTray();
  }

  function showQueryError(result, query) {
    const descriptor = ERROR_STATES.get(result?.status) ?? ERROR_STATES.get("upstream_failure");
    const [title, fallback, canRetry] = descriptor;
    $("query-error").hidden = false;
    $("error-title").textContent = title;
    $("error-query").hidden = !query;
    $("error-id").textContent = query.slice(0, 128);
    retry.hidden = !canRetry;
    $("error-message").textContent = statusMessage(result, fallback);
    if (result?.status === "invalid_steamid64" && input.value.trim() === query) {
      input.setAttribute("aria-invalid", "true");
      input.focus();
    }
    updateSubmit();
  }

  function queryBlocked(query) {
    return Date.now() < rateLimitedUntil || Boolean(query && query === pendingQuery);
  }

  function updateSubmit() {
    submit.disabled = queryBlocked(input.value.trim());
    retry.disabled = queryBlocked(lastQuery);
  }

  async function queryPlayer(query) {
    if (queryBlocked(query)) return;
    const ticket = ++request;
    clearTimeout(retryTimer);
    rateLimitedUntil = 0;
    lastQuery = query;
    pendingQuery = query;
    current = null;
    gameView = "overview";
    input.removeAttribute("aria-invalid");
    $("profile-result").hidden = true;
    $("empty-result").hidden = true;
    $("query-error").hidden = true;
    $("loading").hidden = !query;
    updateSubmit();
    if (!query) {
      showQueryError({ status: "invalid_steamid64", message: "请输入要查询的 Steam ID。" }, query);
      return;
    }

    let result;
    try {
      result = await lookupPlayer(query);
    } catch {
      result = { status: "upstream_failure" };
    }
    if (!overlay.isConnected || ticket !== request) return;

    pendingQuery = "";
    $("loading").hidden = true;
    const wait = result?.retry_after_seconds;
    if (Number.isFinite(wait) && wait > 0) {
      rateLimitedUntil = Date.now() + wait * 1000;
      retryTimer = setTimeout(updateSubmit, wait * 1000);
    }
    updateSubmit();
    const player = result?.player;
    if (typeof player?.steamid64 === "string" && /^\d{17}$/.test(player.steamid64)) {
      if (selected.has(player.steamid64)) selected.set(player.steamid64, result);
      renderProfile(result);
    } else {
      showQueryError(result, query);
    }
  }

  function updateScrollNote() {
    $("scroll-help").hidden = compareScroll.hidden || compareScroll.scrollWidth <= compareScroll.clientWidth;
  }

  function renderCompare() {
    const players = [...selected.values()];
    const compareWeapons = compareMode === "weapons";
    $("compare-count").textContent = "已选择 " + players.length + " 位玩家";
    $("compare-roster").replaceChildren(...players.map(({ player }, index) => createPlayerChip(player, index)));
    $("compare-overview-controls").hidden = compareWeapons;
    updatePressed("data-compare-mode", compareMode);
    updatePressed("data-compare-group", group.id);
    const hasData = renderComparison(comparisonTable, players, group, compareWeapons);
    $("compare-no-weapons").hidden = hasData;
    compareScroll.hidden = !hasData;
    updateScrollNote();
  }

  function showCompare(show) {
    inCompare = show;
    $("query").hidden = show;
    $("query-footer").hidden = show;
    $("compare").hidden = !show;
    $("compare-footer").hidden = !show;
    body.scrollTop = 0;
    if (show) {
      renderCompare();
      compareScroll.scrollTo(0, 0);
      $("query-back").focus();
    } else {
      input.focus();
    }
  }

  function removePlayer(remove) {
    const focusIndex = [...selected.keys()].indexOf(remove.dataset.remove);
    selected.delete(remove.dataset.remove);
    renderTray();
    if (inCompare && selected.size < MIN_COMPARE) {
      showCompare(false);
      return;
    }
    if (inCompare) renderCompare();
    const list = inCompare ? $("compare-roster") : $("selection");
    const buttons = list.querySelectorAll("[data-remove]");
    (buttons[Math.min(focusIndex, buttons.length - 1)] ?? input).focus();
  }

  const resize = new ResizeObserver(updateScrollNote);

  function close() {
    clearTimeout(retryTimer);
    resize.disconnect();
    overlay.remove();
    activeDialog = null;
    if (background) background.inert = wasInert;
    previousFocus?.focus();
  }

  $("form").addEventListener("submit", (event) => {
    event.preventDefault();
    void queryPlayer(input.value.trim());
  });
  input.addEventListener("input", () => {
    input.removeAttribute("aria-invalid");
    updateSubmit();
  });
  retry.addEventListener("click", () => {
    input.value = lastQuery;
    input.focus();
    void queryPlayer(lastQuery);
  });
  add.addEventListener("click", () => {
    if (!current || selected.size >= PLAYER_LIMIT) return;
    selected.set(current.player.steamid64, current);
    renderTray();
    if (!compareOpen.disabled) compareOpen.focus();
    else input.focus();
  });
  compareOpen.addEventListener("click", () => {
    if (selected.size >= MIN_COMPARE) showCompare(true);
  });
  $("query-back").addEventListener("click", () => showCompare(false));
  $("close").addEventListener("click", close);
  $("compare-close").addEventListener("click", close);

  $("copy-id").addEventListener("click", async () => {
    if (!current) return;
    let copied = false;
    try {
      copied = await copyText(current.player.steamid64);
    } catch {
      // The native clipboard may be unavailable.
    }
    if (!overlay.isConnected) return;
    if (copied) showSuccess("SteamID64 已复制");
    else showError("复制 SteamID64 失败");
  });
  $("profile-link").addEventListener("click", async () => {
    if (!current) return;
    try {
      await openExternal("https://steamcommunity.com/profiles/" + current.player.steamid64 + "/");
    } catch {
      if (overlay.isConnected) showError("打开 Steam 主页失败");
    }
  });
  overlay.addEventListener("mousedown", (event) => {
    // Keep focus in the dialog so Escape still works after a backdrop click.
    if (event.target === overlay) event.preventDefault();
  });
  overlay.addEventListener("click", (event) => {
    const remove = event.target.closest("[data-remove]");
    const tab = event.target.closest("[data-game-view], [data-compare-mode], [data-compare-group]");
    if (remove) {
      removePlayer(remove);
    } else if (tab?.dataset.gameView && current) {
      gameView = tab.dataset.gameView;
      renderGame();
    } else if (tab?.dataset.compareMode) {
      compareMode = tab.dataset.compareMode;
      renderCompare();
      compareScroll.scrollTo(0, 0);
    } else if (tab?.dataset.compareGroup) {
      group = OVERVIEW_GROUPS.find(({ id }) => id === tab.dataset.compareGroup) ?? group;
      renderCompare();
      compareScroll.scrollTo(0, 0);
    }
  });
  overlay.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && !event.isComposing) {
      event.preventDefault();
      event.stopPropagation();
      close();
    } else if (event.key === "Tab") {
      const tabbable = [...overlay.querySelectorAll("button, input, [tabindex='0']")]
        .filter((node) => !node.disabled && !node.closest("[hidden]"));
      const first = tabbable[0];
      const last = tabbable.at(-1);
      if (event.shiftKey ? document.activeElement === first : document.activeElement === last) {
        event.preventDefault();
        (event.shiftKey ? last : first).focus();
      }
    }
  });

  activeDialog = overlay;
  document.body.append(overlay);
  if (background) background.inert = true;
  resize.observe(comparisonTable);
  renderTray();
  input.value = initialSteamID;
  input.focus();
  if (initialSteamID) void queryPlayer(initialSteamID);
}
