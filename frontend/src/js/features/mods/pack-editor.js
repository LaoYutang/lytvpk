import { packFiles, unavailableReason } from "./pack-files.js";
import { appState } from "../state.js";
import { formatFileSize } from "../../core/utils.js";
import { editLabel, rolesFor } from "./categories.js";
import {
  button,
  hint,
  input,
  modal,
  node,
  persist,
  select,
  toggle,
} from "./library-ui.js";

const isBody = (m) => ["model", "whole", "main"].includes(m.kind);
const row = (cls, ...children) => node("div", cls, ...children);
const text = (s) => node("span", "", s);
function checkbox(label, checked, change) {
  const box = node("input", "");
  box.type = "checkbox";
  box.checked = checked;
  box.setAttribute("aria-label", label);
  box.onchange = () => change(box.checked);
  return box;
}

// Groups live only in the draft until save. Each member is stored once in
// parts, so existing file rename and ownership handling applies to every tab.
export function packEditor(lib, pack, initial, back) {
  const draft = pack
    ? structuredClone(pack)
    : { id: "pack-" + crypto.randomUUID(), name: "", type: "", parts: [] };
  const files = new Map(
    appState.allVpkFiles
      .filter((f) => f.location !== "workshop")
      .map((f) => [f.name, f])
  );
  const inventory = packFiles(appState.allVpkFiles, lib.packs, draft.id);
  const elsewhere = new Map(
    inventory.filter((e) => e.owner).map((e) => [e.file.name, e.owner.kind])
  );
  const groups = [];
  for (const m of draft.parts.filter((x) => x.group)) {
    let group = groups.find((g) => g.name === m.group);
    if (!group) {
      group = { name: m.group, random: m.kind === "random", items: [] };
      groups.push(group);
    }
    group.items.push(m);
  }
  draft.parts = draft.parts.filter((x) => !x.group);
  const name = input("组合包名称", draft.name);
  const survivorLabel = lib.categories.find((c) => c.id === "survivor").name;
  const query = input("搜索名称、文件名或标签");
  const types = select("组合包类型", [], "");
  const tabs = row("pack-tabs"),
    bar = row("pack-choices"),
    filter = select("筛选 MOD 分类", [], ""),
    list = row("pack-scroll"),
    selected = row("pack-scroll");
  const grid = row("pack-grid"),
    tip = hint(""),
    count = text(""),
    selectedTitle = text("");
  const category = (file) => lib.classes[file] || "none";
  const categories = () => [...lib.categories, { id: "none", name: "未分类" }];
  const survivor = () => draft.type === "survivor";
  let tab = pack ? "parts" : "body",
    cat = "",
    group = groups[0];
  const items = () =>
    tab === "choice"
      ? group?.items || []
      : draft.parts.filter((m) => isBody(m) === (tab === "body"));
  const allParts = () => draft.parts.concat(...groups.map((g) => g.items));
  const title = (f) => f.title || f.name;

  function changeType(id) {
    if (!id) {
      types.value = draft.type;
      return;
    }
    draft.type = id;
    for (const m of draft.parts.filter(isBody))
      m.kind = survivor() ? "model" : "main";
    if (!pack && !allParts().length) {
      for (const f of initial) {
        if (elsewhere.has(f.name) || category(f.name) === "platform") continue;
        const body = tab === "body" || category(f.name) === "survivor";
        draft.parts.push({
          file: f.name,
          kind: body ? (survivor() ? "model" : "main") : "optional",
          use: true,
        });
      }
    }
    cat = "";
    reset();
  }
  function mount() {
    types.replaceChildren(
      new Option("请选择类型", ""),
      ...lib.packTypes.map((t) => new Option(t.name, t.id))
    );
    filter.replaceChildren(
      new Option("全部分类", ""),
      ...categories().map((c) => new Option(c.name, c.id))
    );
    filter.value = cat;
    filter.onchange = () => {
      cat = filter.value;
      list.scrollTop = 0;
      drawList();
    };
    types.value = draft.type;
    types.onchange = () => changeType(types.value);
    const addType = button("新增类型", () =>
      editLabel(
        lib,
        (next, id) => {
          lib = next;
          if (id) changeType(id);
          mount();
        },
        null,
        "packTypes"
      )
    );
    const header = row("pack-fields", name, types, addType);
    const cancel = button("取消", () => back(pack?.id));
    const actions = [cancel, button("保存组合", save, "primary")];
    if (pack) actions.unshift(button("解散组合", dissolve, "danger"));
    const dialog = modal(
      pack ? "编辑组合包" : "创建组合包",
      [header, tabs, bar, grid, tip],
      actions,
      "pack-editor"
    );
    draw();
    if (pack) query.focus();
    else types.focus();
    dialog.querySelector(".modal-body").scrollTop = 0;
  }
  const all = checkbox("全选当前列表", false, (on) => {
    for (const { file, reason } of visible()) if (!reason) mark(file.name, on);
    draw();
  });
  const clear = button("清空", () => {
    for (const m of [...items()]) mark(m.file, false);
    draw();
  });
  const available = row(
    "pack-available",
    row("pack-search", query, filter),
    node("label", "pack-all", all, count),
    list
  );
  const basket = row(
    "pack-selected",
    row("pack-selected-header", selectedTitle, clear),
    selected
  );
  grid.append(available, basket);
  query.type = "search";
  query.oninput = () => {
    list.scrollTop = 0;
    drawList();
  };
  function reset() {
    filter.value = cat;
    query.value = "";
    list.scrollTop = 0;
    selected.scrollTop = 0;
    draw();
  }
  function mark(file, on) {
    const pool = tab === "choice" ? group.items : draft.parts;
    const i = pool.findIndex((m) => m.file === file);
    if (on && i < 0) {
      let kind = elsewhere.get(file) || "optional";
      if (category(file) === "platform") kind = "platform";
      else if (tab === "body") kind = survivor() ? "model" : "main";
      else if (tab === "choice") kind = "choice";
      pool.push({ file, kind, use: tab !== "choice" || !pool.length });
    } else if (!on && i >= 0) {
      const [removed] = pool.splice(i, 1);
      if (tab === "choice" && removed.use && pool.length) pool[0].use = true;
    }
  }
  function changeTab(next) {
    tab = next;
    cat = "";
    reset();
  }
  function drawGroups() {
    bar.replaceChildren();
    bar.hidden = tab !== "choice";
    if (bar.hidden) return;
    const add = button("新建必选组", () => {
      let i = groups.length + 1;
      while (groups.some((g) => g.name === "必选组 " + i)) i++;
      group = { name: "必选组 " + i, random: false, items: [] };
      groups.push(group);
      reset();
      const field = bar.querySelector("input");
      field.focus();
      field.select();
    });
    if (!group) {
      bar.append(hint("为互斥组件新建一个组，例如「服装版本」。"), add);
      return;
    }
    const picker = select(
      "当前必选组",
      groups.map((g, i) => [i, g.name + " (" + g.items.length + ")"]),
      groups.indexOf(group)
    );
    picker.onchange = () => {
      group = groups[picker.selectedIndex];
      reset();
    };
    const field = input("必选组名称", group.name);
    field.oninput = () => {
      group.name = field.value;
      picker.selectedOptions[0].textContent =
        field.value + " (" + group.items.length + ")";
    };
    const mode = select(
      "选择方式",
      [
        ["choice", "固定选择"],
        ["random", "随机选择"],
      ],
      group.random ? "random" : "choice"
    );
    mode.onchange = () => {
      group.random = mode.value === "random";
      draw();
    };
    bar.append(
      picker,
      field,
      mode,
      add,
      button(
        "删除组",
        () => {
          groups.splice(groups.indexOf(group), 1);
          group = groups[0];
          reset();
        },
        "danger"
      )
    );
  }

  let candidates = [];
  function draw() {
    const bodies = draft.parts.filter(isBody).length;
    tabs.replaceChildren();
    for (const [id, label, n] of [
      ["body", "主体文件", bodies],
      ["parts", "配套组件", draft.parts.length - bodies],
      ["choice", "必选组", groups.length],
    ]) {
      const b = button(label, () => changeTab(id));
      b.append(text(n));
      b.setAttribute("aria-pressed", String(id === tab));
      tabs.append(b);
    }
    drawGroups();
    const ready = tab !== "choice" || !!group;
    grid.classList.toggle("hidden", !ready);

    tip.textContent = !draft.type
      ? "请选择组合包类型。「" +
        lib.packTypes[0].name +
        "」支持角色轮换，其他类型可独立启停。"
      : tab === "body"
        ? survivor()
          ? "可从全部 MOD 中选择主体。其他分类的文件会在保存前提示确认改类，原标签和启用状态保留。"
          : "主体按原分类保留。启停本包不替换其他组合包。"
        : tab === "choice"
          ? (group?.random
              ? "每次启用时从可用文件中随机选一项，其余禁用。"
              : "至少添加两个组件，并用右侧单选按钮指定唯一启用项。") +
            " 可从配套组件的类型菜单移入本组。"
          : "勾选添加组件，不改变原分类。手动启用整包可联动其他分类，动作平台独立启停。";
    if (!ready) return;
    const used = new Set(allParts().map((m) => m.file));
    const chosen = new Set(items().map((m) => m.file));
    candidates = inventory
      .map((entry) => {
        const file = entry.file;
        const id =
          file.location === "workshop" ? "workshop" : category(file.name);
        return {
          file,
          id,
          reason: unavailableReason(entry, tab, id, used, chosen),
        };
      })
      .sort((a, b) => Number(!!a.reason) - Number(!!b.reason));
    drawList();
    drawBasket();
  }
  function visible() {
    const q = query.value.trim().toLowerCase();
    return candidates.filter(
      ({ file: f, id }) =>
        (!cat || id === cat) &&
        (!q ||
          [f.name, f.title, f.primaryTag, ...(f.secondaryTags || [])].some(
            (t) => t?.toLowerCase().includes(q)
          ))
    );
  }
  function drawList() {
    const rows = visible(),
      chosen = new Set(items().map((m) => m.file));
    const available = rows.filter((r) => !r.reason);
    let n = available.filter((r) => chosen.has(r.file.name)).length;
    function updateAll() {
      all.checked = n > 0 && n === available.length;
      all.indeterminate = n > 0 && n < available.length;
    }
    updateAll();
    all.disabled = !available.length;
    count.textContent =
      "全选可用项 · " +
      available.length +
      " 个可选 / 共 " +
      rows.length +
      " 个 MOD";
    const y = list.scrollTop;
    const content = document.createDocumentFragment();
    const labels = new Map(categories().map((c) => [c.id, c.name]));
    for (const { file: f, reason, id } of rows) {
      const box = checkbox(title(f), !reason && chosen.has(f.name), (on) => {
        mark(f.name, on);
        // A single check does not change eligibility in this tab. Keep
        // the list mounted so large libraries retain scroll and focus.
        n += on ? 1 : -1;
        updateAll();
        if (tab === "choice") drawGroups();
        else
          tabs.querySelector('[aria-pressed="true"] span').textContent =
            items().length;
        drawBasket();
        if (on) selected.scrollTop = selected.scrollHeight;
      });
      box.disabled = !!reason;
      const categoryName = labels.get(id) || "创意工坊";
      const tag = reason || categoryName;
      const meta = row(
        "pack-meta",
        hint(f.name + " · " + formatFileSize(f.size)),
        node("span", "pack-label", tag)
      );
      const label = node(
        "label",
        "pack-file",
        box,
        row("pack-info", node("strong", "", title(f)), meta)
      );
      label.title = [
        title(f),
        f.name,
        categoryName,
        ...(f.secondaryTags || []),
        reason,
      ]
        .filter(Boolean)
        .join(" · ");
      content.append(label);
    }
    if (!rows.length)
      content.append(hint("没有匹配的 MOD，请调整分类或搜索词。"));
    list.replaceChildren(content);
    list.scrollTop = y;
  }
  function drawBasket() {
    const members = items(),
      y = selected.scrollTop;
    selectedTitle.textContent =
      (tab === "choice"
        ? "组内选项"
        : tab === "body"
          ? "已选主体"
          : "已选配套组件") +
      " · " +
      members.length;
    clear.disabled = !members.length;
    selected.replaceChildren();
    for (const m of members) {
      const f = files.get(m.file),
        label = f ? title(f) : "文件缺失 · " + m.file;
      const remove = button("", () => {
        mark(m.file, false);
        draw();
      });
      remove.className = "close-btn";
      remove.setAttribute("aria-label", "移除 " + label);
      const head = row("pack-item-title", node("strong", "", label), remove);
      head.title = label + " · " + m.file;
      const controls = row("pack-controls");
      const catName =
        categories().find((c) => c.id === category(m.file))?.name || "未分类";
      if (tab === "choice") {
        if (!group.random) {
          const radio = node("input", "");
          radio.type = "radio";
          radio.name = "choice";
          radio.checked = m.use;
          radio.setAttribute("aria-label", "选用 " + label);
          radio.onchange = () => {
            for (const part of members) part.use = part === m;
          };
          head.prepend(radio);
        }
        controls.append(
          hint(catName + " · " + (group.random ? "随机候选" : m.file))
        );
      } else if (m.kind === "platform")
        controls.append(hint("平台引用 · 独立启停"));
      else if (elsewhere.has(m.file))
        controls.append(hint("共享组件 · " + catName));
      else if (m.kind === "main") controls.append(hint(catName));
      else {
        const entries =
          tab === "body"
            ? [
                ["model", "单人主体"],
                ["whole", "整合主体"],
              ]
            : [
                ["optional", "可选组件"],
                ["required", "必需组件"],
                ["shared", "共享组件"],
                ...groups.map((g, i) => [
                  "group-" + i,
                  "移入「" + g.name + "」",
                ]),
              ];
        const kind = select(label + " 类型", entries, m.kind);
        kind.onchange = () => {
          if (kind.value.startsWith("group-")) {
            group = groups[Number(kind.value.slice(6))];
            mark(m.file, false);
            group.items.push({
              file: m.file,
              kind: "choice",
              use: !group.items.length,
            });
            draw();
            return;
          }
          m.kind = kind.value;
          drawBasket();
        };
        controls.append(kind);
        if (m.kind === "optional") {
          const use = checkbox(
            label + " 随包启用",
            m.use,
            (on) => (m.use = on)
          );
          controls.append(hint("随包启用"), toggle(use));
        } else if (m.kind === "model") {
          const roles = rolesFor(f || {}, "survivor");
          controls.append(hint(roles.length === 1 ? roles[0] : "仅整包"));
        } else controls.append(hint(catName));
      }
      selected.append(row("pack-item", head, controls));
    }
    if (!members.length)
      selected.append(hint("勾选左侧文件后，将在这里显示。"));
    selected.scrollTop = y;
  }
  async function save() {
    draft.name = name.value.trim();
    if (!draft.type) throw new Error("请选择组合包类型");
    if (
      !draft.name ||
      lib.packs.some((p) => p.id !== draft.id && p.name === draft.name)
    )
      throw new Error("请使用不重复的组合包名称");
    if (!draft.parts.some(isBody)) throw new Error("请至少勾选一个主体文件");
    const parts = [...draft.parts],
      names = new Set();
    for (const g of groups) {
      const key = g.name.trim().toLowerCase();
      if (!key || names.has(key))
        throw new Error("请为每个必选组填写不同的名称");
      names.add(key);
      if (
        g.items.length < 2 ||
        (!g.random && g.items.filter((m) => m.use).length !== 1)
      )
        throw new Error(
          "请检查「" + g.name + "」，至少需要两个组件，固定选择需选中一项"
        );
      for (const m of g.items)
        parts.push({
          ...m,
          kind: g.random ? "random" : "choice",
          group: g.name.trim(),
        });
    }
    const changes = survivor()
      ? parts.filter((m) => isBody(m) && category(m.file) !== "survivor")
      : [];
    if (changes.length) {
      const labels = new Map(categories().map((c) => [c.id, c.name]));
      modal(
        "确认主体分类",
        [
          hint(
            "以下 " +
              changes.length +
              " 个主体需要归入「" +
              survivorLabel +
              "」。仅更新分类，保留原标签和启用状态。"
          ),
          ...changes.map((m) =>
            row(
              "library-item",
              node("strong", "", files.get(m.file)?.title || m.file),
              hint(labels.get(category(m.file)) + " → " + survivorLabel)
            )
          ),
        ],
        [
          button("返回编辑", mount),
          button("确认改类并保存", () => commit(parts, changes), "primary"),
        ]
      );
      return;
    }
    await commit(parts, changes);
  }
  async function commit(parts, changes) {
    await persist(lib, (d) => {
      for (const m of changes) {
        d.classes[m.file] = "survivor";
        delete d.roles[m.file];
      }
      const result = { ...draft, parts };
      if (pack) d.packs[d.packs.findIndex((p) => p.id === pack.id)] = result;
      else d.packs.push(result);
    });
    back(draft.id);
  }
  function dissolve() {
    modal(
      "解散组合",
      [hint("解除「" + pack.name + "」的关联，保留文件、分类及标签。")],
      [
        button("取消", mount),
        button(
          "确认解散",
          async () => {
            await persist(
              lib,
              (d) => (d.packs = d.packs.filter((p) => p.id !== pack.id))
            );
            back();
          },
          "danger"
        ),
      ]
    );
  }
  if (initial.length && pack) {
    for (const f of initial)
      if (!elsewhere.has(f.name) && !allParts().some((m) => m.file === f.name))
        mark(f.name, true);
  }
  mount();
}
