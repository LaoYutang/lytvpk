import { appState } from "../state.js";
import { closeFilterMenus, performSearch } from "../file-list/filters.js";
import { createSettingsDropdown } from "../settings/settings-dropdown.js";
import {
  button,
  close,
  done,
  hint,
  input,
  line,
  modal,
  node,
  openLibrary,
  persist,
  select,
  selectedLocal,
} from "./library-ui.js";

const none = { id: "none", name: "未分类" };
const survivors = [
  "Bill",
  "Francis",
  "Louis",
  "Zoey",
  "Coach",
  "Ellis",
  "Nick",
  "Rochelle",
];
const infected = [
  "tank",
  "witch",
  "hunter",
  "smoker",
  "boomer",
  "charger",
  "jockey",
  "spitter",
];
export function rolesFor(file, id) {
  const roles = ["survivor", "voice"].includes(id)
    ? survivors
    : ["infected", "sound"].includes(id)
      ? infected
      : [];
  return roles.filter((role) =>
    file.secondaryTags?.some((t) => t.toLowerCase() === role.toLowerCase())
  );
}
let filter, filterCategories;
export function syncCategoryFilter() {
  const list = appState.modLibrary?.categories;
  if (!filter || filterCategories !== list) {
    filter?.close();
    filterCategories = list;
    const label = document.getElementById("category-filter-label");
    const entries = [{ id: "", name: "全部" }, ...(list || []), none];
    filter = createSettingsDropdown({
      id: "category-filter",
      label,
      values: entries.map((c) => c.id),
      format: (id) => entries.find((c) => c.id === id)?.name || "全部",
      isAvailable: () => true,
      onSelect: (id) => {
        appState.categoryFilter = id;
        appState.selectedFiles.clear();
        performSearch();
      },
    });
    filter.dropdown.classList.remove("settings-dropdown");
    filter.trigger.addEventListener(
      "click",
      () => closeFilterMenus(filter.dropdown.querySelector(".select-menu")),
      true
    );
    label.parentElement.replaceChildren(label, filter.dropdown);
  }
  filter.setValue(appState.categoryFilter || "");
}
export function setupCategories() {
  document.getElementById("manage-categories").onclick = () =>
    openLibrary(manage);
  document.getElementById("batch-classify").onclick = () => classify();
  syncCategoryFilter();
}
export function editLabel(lib, back, item = null, field = "categories") {
  const type = field === "categories" ? "分类" : "类型";
  const name = input(type + "名称", item?.name);
  const save = button(
    item ? "保存名称" : "创建" + type,
    async () => {
      const text = name.value.trim();
      const key = (s) => s.normalize("NFKC").toLowerCase();
      if (
        !text ||
        [...lib[field], none, { name: "全部" }].some(
          (c) => c !== item && key(c.name) === key(text)
        )
      )
        throw new Error("请输入不重复的" + type + "名称");
      const id = item?.id ?? "custom-" + crypto.randomUUID();
      const next = await persist(lib, (d) => {
        if (item) d[field].find((c) => c.id === id).name = text;
        else d[field].push({ id, name: text });
      });
      back(next, id);
    },
    "primary"
  );
  name.onkeydown = (e) => {
    if (e.key === "Enter" && !e.isComposing) {
      e.preventDefault();
      save.click();
    }
  };
  modal(
    (item ? "重命名" : "新增") + type,
    [
      name,
      hint(
        item
          ? "仅修改名称，保留文件关联和轮换规则。"
          : field === "categories"
            ? "自定义分类独立轮换，启动轮换默认关闭。"
            : "该类型可独立启停组合包，不参与幸存者轮换。"
      ),
    ],
    [button("取消", () => back(lib)), save]
  );
  name.focus();
  name.select();
}
function manage(lib) {
  const rows = lib.categories.map((c) => {
    const count = Object.values(lib.classes).filter((id) => id === c.id).length;
    const remove = () =>
      modal(
        "删除自定义分类",
        [
          node("strong", "", c.name),
          hint(
            count +
              " 个 MOD 将回到未分类，保留原有标签及启用状态。此分类的轮换设置会一并移除。"
          ),
        ],
        [
          button("取消", () => manage(lib)),
          button(
            "确认删除",
            async () => {
              const next = await persist(lib, (d) => {
                d.categories = d.categories.filter((v) => v.id !== c.id);
                d.auto = d.auto.filter((id) => id !== c.id);
                for (const [name, id] of Object.entries(d.classes))
                  if (id === c.id) {
                    d.classes[name] = "none";
                    delete d.roles[name];
                  }
              });
              manage(next);
            },
            "danger"
          ),
        ]
      );
    return line(
      node("strong", "", c.name),
      hint(count + " 个 MOD"),
      button("重命名", () => editLabel(lib, manage, c)),
      ...(c.id.startsWith("custom-") ? [button("删除", remove, "danger")] : [])
    );
  });
  modal(
    "分类管理",
    [
      hint("内置分类可重命名，自定义分类还可删除。"),
      ...rows,
      hint("分类只保存在当前目录的管理器配置中，不会修改文件名或标签。"),
    ],
    [
      button("新增分类", () => editLabel(lib, manage), "primary"),
      button("完成", close),
    ]
  );
}

export function classify(files = selectedLocal()) {
  openLibrary((lib) => {
    if (!files.length)
      throw new Error("请选中本地 MOD。创意工坊文件请先转移。");
    if (
      files.some((f) =>
        lib.packs.some((p) => p.parts.some((m) => m.file === f.name))
      )
    )
      throw new Error("所选文件已关联组合包，请先在「组合包」中移除关联。");
    const initial = lib.classes[files[0].name] || "none";
    const same = files.every(
      (f) => (lib.classes[f.name] || "none") === initial
    );
    function show(state, choice = same ? initial : "") {
      const grid = node("div", "category-choices");
      const roleBox = node("div", "");
      let role;
      function choose(id) {
        choice = id;
        for (const b of grid.children)
          b.setAttribute("aria-pressed", String(b.dataset.id === choice));
        roleBox.replaceChildren();
        role = null;
        if (!["survivor", "voice", "infected", "sound"].includes(id)) return;
        const candidates = files.map((f) => rolesFor(f, id));
        if (files.length === 1 && candidates[0].length > 1) {
          role = select(
            "轮换角色",
            [["", "请选择轮换角色"], ...candidates[0].map((r) => [r, r])],
            state.roles[files[0].name] || ""
          );
          roleBox.append(role);
        } else {
          const skip = candidates.filter(
            (a, i) => a.length !== 1 && !a.includes(state.roles[files[i].name])
          ).length;
          roleBox.append(
            hint(
              skip
                ? skip +
                    " 个文件缺少唯一角色，请在设置标签中补全角色或单独指定轮换角色。"
                : "将按角色子标签独立轮换。"
            )
          );
        }
      }
      for (const c of [...state.categories, none]) {
        const b = button(c.name, () => choose(c.id));
        b.dataset.id = c.id;
        grid.append(b);
      }
      grid.append(
        button("新增分类", () =>
          editLabel(state, (next, id) => show(next, id || choice))
        )
      );
      choose(choice);
      modal(
        files.length === 1 ? "设置分类" : "批量分类",
        [
          node(
            "strong",
            "",
            files.length === 1
              ? files[0].title || files[0].name
              : "已选 " + files.length + " 个本地 MOD"
          ),
          grid,
          roleBox,
          hint(
            "仅修改分类，保留自定义标签和启用状态。明确设为未分类的文件不参与轮换。"
          ),
        ],
        [
          button("取消", close),
          button(
            "应用分类",
            async () => {
              if (!choice) throw new Error("请选择分类");
              await persist(state, (d) => {
                for (const f of files) {
                  d.classes[f.name] = choice;
                  if (role?.value) d.roles[f.name] = role.value;
                  else if (
                    role ||
                    !rolesFor(f, choice).includes(d.roles[f.name])
                  )
                    delete d.roles[f.name];
                }
              });
              done("已更新 " + files.length + " 个 MOD 的分类");
            },
            "primary"
          ),
        ]
      );
    }
    show(lib);
  });
}

export function categoryButton(file) {
  if (file.location === "workshop")
    return node("span", "library-hint", "创意工坊");
  const lib = appState.modLibrary;
  const id = lib?.classes[file.name];
  const c = lib?.categories.find((t) => t.id === id) || none;
  const b = node("button", "category-chip", c.name);
  b.type = "button";
  b.title = "设置分类 · " + c.name;
  b.dataset.id = c.id;
  b.onclick = (e) => {
    e.stopPropagation();
    classify([file]);
  };
  return b;
}
