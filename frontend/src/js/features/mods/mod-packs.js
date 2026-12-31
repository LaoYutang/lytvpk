import { appState } from "../state.js";
import { packEditor } from "./pack-editor.js";
import { rolesFor, editLabel } from "./categories.js";
import {
  button,
  close,
  hint,
  line,
  modal,
  node,
  openLibrary,
  runRotation,
  selectedLocal,
} from "./library-ui.js";

const kinds = {
  main: "主体文件",
  choice: "固定必选",
  random: "随机必选",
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
    function types(source) {
      modal(
        "类型管理",
        [
          hint("组合包类型独立于 MOD 分类。修改名称不会改变组合包的使用方式。"),
          ...source.packTypes.map((t) =>
            line(
              node("strong", "", t.name),
              hint(
                source.packs.filter((p) => p.type === t.id).length + " 个组合包"
              ),
              button("重命名", () => editLabel(source, types, t, "packTypes"))
            )
          ),
        ],
        [
          button(
            "新增类型",
            () => editLabel(source, types, null, "packTypes"),
            "primary"
          ),
          button("完成", () => openPacks(focus)),
        ]
      );
    }
    const restore = () =>
      runRotation(lib, "survivor", "switch", "", () => openPacks());
    const groups = lib.packs.map((p, index) => {
      const picked = lib.picks?.[p.id];
      const standalone = p.type !== "survivor";
      const enabled = standalone ? !!lib.backups?.[p.id] : lib.active === p.id;
      const typeName = lib.packTypes.find((t) => t.id === p.type).name;
      const status = enabled
        ? "整包启用"
        : picked
          ? "跨包 · " +
            (rolesFor(files.get(picked) || {}, "survivor")[0] || picked)
          : p.parts.length + " 个文件";
      const section = node(
        "details",
        "library-pack",
        node("summary", "", p.name + " · " + typeName + " · " + status)
      );
      section.open = focus
        ? p.id === focus
        : enabled ||
          (!lib.active && !Object.keys(lib.backups || {}).length && !index);
      for (const m of p.parts) {
        const f = files.get(m.file);
        const label = node("span", "", f?.title || m.file);
        label.title = m.file;
        section.append(
          line(
            hint(m.group ? m.group + " · " + kinds[m.kind] : kinds[m.kind]),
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
          button(
            enabled ? "停用整包" : "启用整包",
            () => {
              if (enabled && !standalone) return restore();
              return runRotation(
                lib,
                standalone ? "pack" : "survivor",
                "switch",
                p.id,
                () => openPacks(p.id)
              );
            },
            enabled ? "outline" : "primary"
          )
        )
      );
      return section;
    });
    modal(
      "组合包管理",
      [
        hint(
          "幸存者包会暂停单人建模。其他类型只切换包内文件，停用后恢复原状态。"
        ),
        ...(lib.active || lib.backups?.survivor
          ? [button(lib.active ? "恢复单人建模" : "恢复配套组件", restore)]
          : []),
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
        button("类型管理", () => types(lib)),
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
  if (
    pack &&
    (lib.backups?.[pack.id] ||
      (pack.type === "survivor" && (lib.active || lib.backups?.survivor)))
  )
    throw new Error("请先停用当前组合包再编辑。");
  packEditor(lib, pack, initial, openPacks);
}
