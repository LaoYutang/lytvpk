import { appState } from "../state.js";
import { rolesFor } from "./categories.js";
import {
  button,
  close,
  hint,
  input,
  line,
  modal,
  node,
  openLibrary,
  persist,
  runRotation,
  select,
  selectedLocal,
} from "./library-ui.js";

const kinds = {
  model: "单人主体",
  whole: "整合主体",
  required: "必需组件",
  optional: "可选组件",
  shared: "共享组件",
  platform: "平台引用",
};

export function packOf(f) {
  if (f.location === "workshop") return null;
  return appState.modLibrary?.packs.find((p) =>
    p.parts.some((x) => x.file === f.name && x.kind !== "platform")
  );
}

export function openPacks(focus) {
  openLibrary((lib) => {
    const files = new Map(
      appState.allVpkFiles
        .filter((f) => f.location !== "workshop")
        .map((f) => [f.name, f])
    );
    const restore = () =>
      runRotation(lib, "survivor", "switch", "", () => openPacks());
    const groups = lib.packs.map((p, index) => {
      const picked = lib.picks?.[p.id];
      const status =
        lib.active === p.id
          ? "整包启用"
          : picked
            ? "跨包 · " +
              (rolesFor(files.get(picked) || {}, "survivor")[0] || picked)
            : p.parts.length + " 个文件";
      const section = node(
        "details",
        "library-pack",
        node("summary", "", p.name + " · " + status)
      );
      section.open = focus
        ? p.id === focus
        : lib.active === p.id || (!lib.active && !index);
      for (const m of p.parts) {
        const f = files.get(m.file);
        const label = node("span", "", f?.title || m.file);
        label.title = m.file;
        section.append(
          line(
            hint(kinds[m.kind]),
            label,
            hint(
              !f
                ? "文件缺失"
                : m.kind === "platform"
                  ? "独立管理"
                  : f.enabled
                    ? "已启用"
                    : "已禁用"
            )
          )
        );
      }
      section.append(
        line(
          button("管理配套组件", () => editPack(lib, p)),
          lib.active === p.id
            ? button("停用整包", restore)
            : button(
                "启用整包",
                () =>
                  runRotation(lib, "survivor", "switch", p.id, () =>
                    openPacks(p.id)
                  ),
                "primary"
              )
        )
      );
      return section;
    });
    modal(
      "组合包管理",
      [
        hint(
          "启用整包会暂停其他幸存者建模，停用时恢复原来的单人建模。跨包轮换可在轮换设置中选择。"
        ),
        ...(lib.active ? [button("恢复单人建模", restore)] : []),
        ...(groups.length
          ? groups
          : [hint("勾选本地 MOD 后可创建组合包，也可以逐个添加文件。")]),
      ],
      [
        button(
          "创建组合包",
          () => editPack(lib, null, selectedLocal()),
          "primary"
        ),
        button("完成", close),
      ]
    );
  });
}

export function joinPack(files = selectedLocal(), create = false) {
  openLibrary((lib) => {
    if (!files.length) throw new Error("请先选中本地 MOD");
    if (create || !lib.packs.length) return editPack(lib, null, files);
    modal(
      "加入组合包",
      [
        ...lib.packs.map((p) =>
          line(
            node("strong", "", p.name),
            button("选择", () => editPack(lib, p, files))
          )
        ),
      ],
      [
        button("取消", close),
        button("新建组合", () => editPack(lib, null, files), "primary"),
      ]
    );
  });
}

function editPack(lib, pack, initial = []) {
  if (lib.active)
    throw new Error("请先在组合包管理中恢复单人建模，再编辑组合。");
  const draft = pack
    ? structuredClone(pack)
    : { id: "pack-" + crypto.randomUUID(), name: "", parts: [] };
  const name = input("组合包名称", draft.name);
  const files = new Map(
    appState.allVpkFiles
      .filter((f) => f.location !== "workshop")
      .map((f) => [f.name, f])
  );
  const other = new Map(
    lib.packs
      .filter((p) => p.id !== draft.id)
      .flatMap((p) => p.parts.map((x) => [x.file, x.kind]))
  );
  const box = node("div", "library-parts");
  const picker = select("添加文件", [], "");
  const note = hint("");
  function available(file) {
    return (
      !draft.parts.some((x) => x.file === file) &&
      (!other.has(file) || ["shared", "platform"].includes(other.get(file)))
    );
  }
  function append(f) {
    if (!f || !available(f.name)) return;
    const kind =
      other.get(f.name) ||
      (lib.classes[f.name] === "platform"
        ? "platform"
        : pack
          ? "optional"
          : "model");
    draft.parts.push({ file: f.name, kind, use: true });
  }
  initial.forEach(append);
  function draw() {
    box.replaceChildren();
    picker.replaceChildren(new Option("选择本地文件…", ""));
    for (const f of files.values())
      if (available(f.name))
        picker.add(
          new Option(f.title ? f.title + " · " + f.name : f.name, f.name)
        );
    for (const m of draft.parts) {
      const f = files.get(m.file);
      const label = node("span", "", f?.title || m.file);
      label.title = m.file;
      const role = rolesFor(f || {}, "survivor");
      const caption =
        m.kind === "model"
          ? role.length === 1
            ? "跨包角色 · " + role[0]
            : "缺少唯一角色，仅整包"
          : "";
      const type = select(
        "成员类型",
        Object.entries(kinds).filter(([key]) => {
          if (other.has(m.file)) return other.get(m.file) === key;
          return (key === "platform") === (lib.classes[m.file] === "platform");
        }),
        m.kind
      );
      type.onchange = () => {
        m.kind = type.value;
        draw();
      };
      const row = line(
        node("div", "", label, hint(f ? caption : "文件缺失")),
        type
      );
      if (m.kind === "optional") {
        const use = node("input", "");
        use.type = "checkbox";
        use.checked = m.use;
        use.onchange = () => (m.use = use.checked);
        row.append(node("label", "", use, " 随包"));
      }
      row.append(
        button("移除", () => {
          draft.parts.splice(draft.parts.indexOf(m), 1);
          draw();
        })
      );
      box.append(row);
    }
    const changed = draft.parts.filter(
      (m) => m.kind !== "platform" && lib.classes[m.file] !== "survivor"
    );
    note.textContent = changed.length
      ? "保存后将把 " + changed.length + " 个文件归入幸存者建模，保留原标签。"
      : "动作平台仅引用，不随包启停。";
  }
  draw();
  const add = button("添加", () => {
    if (!picker.value) throw new Error("请选择文件");
    append(files.get(picker.value));
    draw();
    box.scrollTop = box.scrollHeight;
  });
  const save = button(
    "保存组合",
    async () => {
      draft.name = name.value.trim();
      if (
        !draft.name ||
        lib.packs.some((p) => p.id !== draft.id && p.name === draft.name)
      )
        throw new Error("请使用不重复的组合包名称");
      await persist(lib, (d) => {
        for (const m of draft.parts)
          if (m.kind !== "platform") d.classes[m.file] = "survivor";
        if (pack) d.packs[d.packs.findIndex((p) => p.id === pack.id)] = draft;
        else d.packs.push(draft);
      });
      openPacks(draft.id);
    },
    "primary"
  );
  const remove = button(
    "解散组合",
    () =>
      modal(
        "解散组合",
        [hint("解除「" + draft.name + "」的关联，保留所有文件、分类和标签。")],
        [
          button("取消", () => openPacks(draft.id)),
          button(
            "确认解散",
            async () => {
              await persist(lib, (d) => {
                d.packs = d.packs.filter((p) => p.id !== draft.id);
              });
              openPacks();
            },
            "danger"
          ),
        ]
      ),
    "danger"
  );
  modal(
    pack ? "管理配套组件" : "创建组合包",
    [
      name,
      hint(
        "单人主体使用唯一的幸存者子标签。整合主体只随整包启用。必需和共享组件随包启用，可选组件按勾选启用。"
      ),
      box,
      line(picker, add),
      note,
    ],
    [...(pack ? [remove] : []), button("取消", () => openPacks(pack?.id)), save]
  );
}
