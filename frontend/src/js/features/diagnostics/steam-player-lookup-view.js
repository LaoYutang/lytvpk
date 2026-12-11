import {
  formatMetric,
  OVERVIEW_GROUPS,
  overviewValue,
  WEAPON_METRICS,
  weaponRows,
  weaponValue,
} from "./steam-player-stats.js";

const SVG_NS = "http://www.w3.org/2000/svg";
const ICONS = {
  lookup: [
    "M15 18.5H3v-1.3A5.2 5.2 0 0 1 8.2 12h2.6m8.8 4.4 2.4 2.4",
    "M12.1 7a3.1 3.1 0 1 1-6.2 0 3.1 3.1 0 0 1 6.2 0m8.4 7.2a3.1 3.1 0 1 1-6.2 0 3.1 3.1 0 0 1 6.2 0",
  ],
  search: ["M17 10.7a6.3 6.3 0 1 1-12.6 0 6.3 6.3 0 0 1 12.6 0m-1.9 4.4 4.3 4.3"],
  close: ["m6 6 12 12M6 18 18 6"],
  copy: ["M10 8h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-8a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2Zm5 0V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h2"],
  external: ["M13 5h6v6m0-6-8 8m6-6H6a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h10a1 1 0 0 0 1-1v-5"],
  add: ["M12 5v14M5 12h14"],
  compare: ["M6 4h12a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2Zm-2 5h16m-9 0v11"],
  back: ["M20 12H4m6-6-6 6 6 6"],
  warning: ["M10.3 4.8 2.8 18a1.7 1.7 0 0 0 1.5 2.5h15.4a1.7 1.7 0 0 0 1.5-2.5L13.7 4.8a1.7 1.7 0 0 0-3.4 0ZM12 9v4m0 3.7h.01"],
  check: ["m5 12 4 4L19 6"],
};

function element(tag, attributes = {}, ...children) {
  const node = document.createElement(tag);
  for (const [name, value] of Object.entries(attributes)) {
    if (value !== false) node.setAttribute(name, value === true ? "" : value);
  }
  node.append(...children);
  return node;
}

function icon(name) {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("class", "ico");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "1.8");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  for (const pathData of ICONS[name]) {
    const path = document.createElementNS(SVG_NS, "path");
    path.setAttribute("d", pathData);
    svg.append(path);
  }
  return svg;
}

export function createSteamPlayerSearchIcon() {
  return icon("search");
}

function button(id, label, className = "sp-button", glyph) {
  const node = element("button", { id, type: "button", class: className });
  setButtonLabel(node, label, glyph);
  return node;
}

function iconButton(id, label, iconName, className = "sp-icon-btn") {
  return element("button", {
    id: id || false,
    type: "button",
    class: className,
    "aria-label": label,
    title: label,
  }, icon(iconName));
}

export function setButtonLabel(node, label, glyph) {
  node.replaceChildren(...(glyph ? [icon(glyph), label] : [label]));
}

function tabs(label, attribute, options, extra = {}) {
  return element("div", { class: "sp-tabs", role: "group", "aria-label": label, ...extra },
    ...options.map(([value, caption], index) => element("button", {
      type: "button",
      [attribute]: value,
      "aria-pressed": String(index === 0),
    }, caption)));
}

function placeholder(id, title, description, glyph, hidden = true) {
  const content = [
    element("div", { class: "sp-mark" }, icon(glyph)),
    element("h3", {}, title),
  ];
  if (description) content.push(element("p", {}, description));
  return element("div", { id, class: "sp-placeholder", hidden }, ...content);
}

function queryForm() {
  const label = element("label", { for: "sp-id-input" }, "Steam ID");
  const input = element("input", {
    id: "sp-id-input",
    class: "sp-input",
    placeholder: "输入 Steam ID",
    "aria-describedby": "sp-formats sp-cache-note",
    spellcheck: "false",
    autocomplete: "off",
  });
  const submit = element("button", { id: "sp-submit", type: "submit", class: "sp-button sp-primary sp-search-btn" }, "查询");
  const row = element("div", { class: "sp-form-row" },
    element("div", { class: "sp-input-inner" }, createSteamPlayerSearchIcon(), input), submit);
  const formats = element("p", { id: "sp-formats", class: "sp-support" },
    "支持 ", element("code", {}, "SteamID64"),
    element("span", { class: "sp-divider" }, "·"), element("code", {}, "Steam2"),
    element("span", { class: "sp-divider" }, "·"), element("code", {}, "Steam3"));
  const cacheNote = element("p", { id: "sp-cache-note", class: "sp-support" },
    "完整结果和「未找到玩家」的结果，服务端默认缓存 1 小时。");
  return element("form", { id: "sp-form", class: "sp-search" }, label, row, formats, cacheNote);
}

function queryError() {
  const detail = element("div", { class: "sp-error-detail" },
    element("span", { id: "sp-error-query" },
      "本次查询 ", element("span", { id: "sp-error-id", class: "id" })),
    button("sp-retry", "重试", "sp-button sp-tiny"));
  return element("div", { id: "sp-query-error", hidden: true },
    element("div", { class: "sp-alert" }, icon("warning"),
      element("div", {}, element("h3", { id: "sp-error-title" }), element("p", { id: "sp-error-message" }))),
    detail);
}

function tableHead(firstColumn, metrics) {
  const row = element("tr", {}, element("th", { scope: "col", class: "sp-sticky" }, firstColumn));
  for (const [key, label, unit] of metrics) {
    row.append(element("th", { scope: "col" }, key === "playtime_seconds" ? `${label}（${unit}）` : label));
  }
  return row;
}

function profileResult() {
  const identity = element("div", { class: "sp-identity" },
    element("div", { id: "sp-profile-avatar", class: "sp-avatar" }),
    element("div", { class: "sp-profile-text" },
      element("h3", { id: "sp-profile-name", class: "sp-name" }),
      element("div", { class: "sp-profile-id flex" },
        element("span", {}, "SteamID64 ", element("span", { id: "sp-profile-id", class: "id" })),
        iconButton("sp-copy-id", "复制 SteamID64", "copy"))));
  const openProfile = button("sp-profile-link", "Steam 主页", "sp-button sp-tiny");
  openProfile.append(icon("external"));
  const actions = element("div", { class: "sp-actions" },
    openProfile, button("sp-add", "加入对比", "sp-button sp-accent sp-tiny", "add"));
  const profile = element("div", { class: "sp-profile" }, identity, actions);
  const gameNav = element("div", { class: "sp-content-nav" },
    tabs("游戏统计", "data-game-view", [["overview", "总览"], ["weapons", "武器统计"]]),
    element("span", { class: "sp-context" }, "求生之路 2"));
  const unavailable = placeholder("sp-game-empty", "游戏统计不可用", "Steam 暂未返回《求生之路 2》统计。", "warning");
  const overview = element("div", { id: "sp-overview" },
    element("dl", { id: "sp-metrics", class: "sp-metrics" }),
    element("div", { id: "sp-summary-groups", class: "sp-summary-groups" }));
  const weaponTable = element("table", { class: "sp-table", "aria-label": "武器统计" },
    element("thead", {}, tableHead("武器", WEAPON_METRICS)),
    element("tbody", { id: "sp-weapon-rows" }));
  const weapons = element("div", { id: "sp-weapons", hidden: true },
    element("div", {
      class: "sp-table-scroll sp-weapon-scroll", tabindex: "0", "aria-label": "武器统计表格，支持滚动",
    }, weaponTable),
    element("p", { class: "sp-table-note" }, "— 表示未返回该项"));
  return element("div", { id: "sp-profile-result", hidden: true },
    profile, element("p", { id: "sp-partial", class: "sp-profile-note sp-context", hidden: true }),
    gameNav, unavailable, overview, weapons);
}

function querySection() {
  const empty = placeholder("sp-empty-result", "查询 Steam 玩家",
    "输入 Steam ID，查看玩家公开资料和《求生之路 2》统计。", "lookup", false);
  const loading = element("div", { id: "sp-loading", class: "sp-placeholder sp-loading", hidden: true },
    element("div", { class: "loading-spinner", "aria-hidden": "true" }),
    element("h3", {}, "正在查询 Steam 玩家"));
  const result = element("div", { id: "sp-result", class: "sp-result", "aria-live": "polite" },
    empty, loading, queryError(), profileResult());
  return element("section", { id: "sp-query" }, queryForm(), result);
}

function compareSection() {
  const heading = element("div", { class: "sp-compare-top" },
    element("div", {}, element("h3", {}, "玩家对比"),
      element("span", { id: "sp-compare-count", class: "sp-context", "aria-live": "polite" })),
    button("sp-query-back", "返回查询", "sp-button", "back"));
  const roster = element("div", { class: "sp-order" },
    element("span", { id: "sp-order-label", class: "sp-order-label" }, "数值从上到下"),
    element("ol", { id: "sp-compare-roster", class: "sp-compare-roster", "aria-labelledby": "sp-order-label" }));
  const tools = element("div", { class: "sp-compare-tools" },
    tabs("对比视图", "data-compare-mode", [["overview", "总览"], ["weapons", "武器对比"]]),
    element("div", { class: "sp-legend" },
      element("span", { class: "flex" }, element("i", { class: "sp-key", "aria-hidden": "true" }), "同组最高值"),
      element("span", {}, "— 未返回")));
  const groups = tabs("对比指标组", "data-compare-group", OVERVIEW_GROUPS.map(({ id, title }) => [id, title]), {
    id: "sp-compare-overview-controls", class: "sp-tabs sp-compare-groups",
  });
  const table = element("table", { id: "sp-compare-table", class: "sp-table sp-compare-table" },
    element("thead", { id: "sp-compare-head" }), element("tbody", { id: "sp-compare-rows" }));
  const scroll = element("div", {
    id: "sp-compare-scroll", class: "sp-table-scroll sp-compare-scroll", tabindex: "0",
    "aria-label": "玩家对比表格，支持滚动",
  }, table);
  const unavailable = placeholder("sp-compare-no-weapons", "所选玩家暂无武器统计", "", "warning");
  const note = element("p", { id: "sp-scroll-help", class: "sp-table-note sp-scroll-help", hidden: true },
    "横向滚动可查看更多指标，项目列保持可见。");
  return element("section", { id: "sp-compare", hidden: true },
    heading, roster, tools, groups, scroll, unavailable, note);
}

export function createSteamPlayerLookupView() {
  const header = element("header", { class: "sp-header" },
    element("div", { class: "sp-heading" },
      element("div", { class: "sp-mark" }, icon("lookup")),
      element("h2", { id: "sp-title" }, "Steam 玩家信息查询")),
    element("button", {
      id: "sp-close",
      type: "button",
      class: "close-btn",
      "aria-label": "关闭弹窗",
      title: "关闭弹窗",
    }, "×"));
  const body = element("div", { class: "sp-body" }, querySection(), compareSection());
  const queryFooter = element("footer", { id: "sp-query-footer", class: "sp-footer" },
    element("span", { id: "sp-selection-label", class: "sp-footer-label" }, "对比列表"),
    element("div", { id: "sp-selection", class: "sp-selected" }),
    button("sp-compare-open", "查看对比", "sp-button sp-primary", "compare"));
  const compareFooter = element("footer", { id: "sp-compare-footer", class: "sp-footer", hidden: true },
    element("span", { class: "sp-fixed-note" }, "移除玩家后，会重新标记当前指标的最高值。"),
    button("sp-compare-close", "关闭"));
  const dialog = element("section", { class: "sp-dialog", role: "dialog", "aria-modal": "true", "aria-labelledby": "sp-title" },
    header, body, queryFooter, compareFooter);
  return element("div", { id: "steam-overlay", class: "modal sp-wrap" }, dialog);
}

export function playerName(player) {
  return player.nickname || player.steamid64;
}

export function renderAvatar(player, avatar = element("div", { class: "sp-avatar" })) {
  const initials = Array.from(playerName(player)).slice(0, 2).join("").toUpperCase();
  avatar.textContent = initials;
  avatar.setAttribute("aria-hidden", "true");
  try {
    const url = new URL(player.avatar_url);
    if (url.protocol === "https:" && !url.username && !url.password) {
      const image = element("img", { alt: "", referrerpolicy: "no-referrer" });
      image.addEventListener("error", () => image.replaceWith(initials), { once: true });
      avatar.replaceChildren(image);
      image.src = url.href;
    }
  } catch {
    // Keep initials when Steam does not provide an avatar.
  }
  return avatar;
}

export function createPlayerChip(player, index) {
  const name = playerName(player);
  const remove = iconButton("", "移除 " + name, "close");
  remove.dataset.remove = player.steamid64;
  const numbered = index !== undefined;
  const chip = element(numbered ? "li" : "div", { class: numbered ? "sp-compare-player" : "sp-chip" });
  if (numbered) chip.append(element("span", { class: "sp-order-number", "aria-hidden": "true" }, String(index + 1)));
  chip.append(renderAvatar(player), element("span", { class: "sp-chip-name", title: name }, name), remove);
  return chip;
}

function metricCell(tag, key, value, className = "") {
  const classes = value === null ? `${className} sp-missing`.trim() : className;
  const cell = element(tag, { class: classes }, formatMetric(key, value));
  if (value === null) cell.append(element("span", { class: "sr-only" }, " 未返回"));
  return cell;
}

export function renderPlayerStats(account, mainMetrics, summaryGroups, weaponTableBody) {
  const [core, ...groups] = OVERVIEW_GROUPS;
  mainMetrics.replaceChildren(...core.metrics.map(([key, label, unit]) => {
    const value = overviewValue(account, key);
    const metric = metricCell("dd", key, value, "number");
    if (value !== null) metric.append(element("small", {}, unit));
    return element("div", { class: "sp-metric" }, element("dt", {}, label), metric);
  }));
  summaryGroups.replaceChildren(...groups.map(({ detailTitle, metrics }) => {
    const cells = metrics.map(([key, label]) => element("div", { class: "sp-fact" },
      element("dt", {}, label), metricCell("dd", key, overviewValue(account, key), "number")));
    return element("section", { class: "sp-summary" },
      element("h3", {}, detailTitle), element("dl", { class: "sp-fact-grid" }, ...cells));
  }));
  weaponTableBody.replaceChildren(...weaponRows([account]).map(({ id, label, usesWeaponId }) => {
    const name = element("th", { class: "sp-sticky", scope: "row" }, weaponName(label, usesWeaponId));
    const cells = WEAPON_METRICS.map(([key]) => metricCell("td", key, weaponValue(account, id, key)));
    return element("tr", { "data-weapon-id": id }, name, ...cells);
  }));
}

function weaponName(label, usesWeaponId) {
  return element("span", { class: usesWeaponId ? "sp-weapon-id" : "" }, label);
}

function stackedName(label, players, usesWeaponId) {
  const order = element("ol", { class: "sp-stack-keys", "aria-hidden": "true" },
    ...players.map((_, index) => element("li", {}, String(index + 1))));
  return element("th", { class: "sp-sticky sp-stack-name-cell", scope: "row" },
    element("div", { class: "sp-stack-name" }, weaponName(label, usesWeaponId), order));
}

function stackedMetric(key, values, players) {
  const present = values.filter((value) => value !== null);
  const maximum = present.length ? Math.max(...present) : null;
  const lines = values.map((value, index) => {
    const name = playerName(players[index].player);
    const line = metricCell("span", key, value, "sp-stack-value");
    line.title = name + " · " + (value === null ? "未返回" : formatMetric(key, value));
    line.prepend(element("span", { class: "sr-only" }, name + " "));
    if (value !== null && value === maximum) {
      line.classList.add("sp-max");
      line.append(element("span", { class: "sr-only" }, "，最高值"));
    }
    return line;
  });
  return element("td", { class: "sp-stack-cell" }, ...lines);
}

export function renderComparison(table, players, group, compareWeapons) {
  const entries = compareWeapons ? weaponRows(players) : [{ label: group.title }];
  const metrics = compareWeapons ? WEAPON_METRICS : group.metrics;
  table.classList.toggle("sp-compare-wide", !compareWeapons && group.id === "items");
  table.classList.toggle("sp-weapon-table", compareWeapons);
  table.setAttribute("aria-label", compareWeapons ? "武器对比" : "统计总览对比");
  table.tHead.replaceChildren(tableHead(compareWeapons ? "武器" : "统计组", metrics));
  table.tBodies[0].replaceChildren(...entries.map(({ id, label, usesWeaponId }) => {
    const name = stackedName(label, players, usesWeaponId);
    const cells = metrics.map(([key]) => {
      const values = players.map((account) => compareWeapons ? weaponValue(account, id, key) : overviewValue(account, key));
      return stackedMetric(key, values, players);
    });
    return element("tr", compareWeapons ? { "data-weapon-id": id } : {}, name, ...cells);
  }));
  return entries.length > 0;
}
