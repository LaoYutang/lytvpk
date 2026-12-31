import { appState } from "../state.js";
import { showError } from "../../core/toast.js";
import { getConfig, saveConfig } from "../../core/config.js";
import {
  button,
  close,
  done,
  hint,
  line,
  modal,
  node,
  openLibrary,
  persist,
  runRotation,
  select,
  toggle,
} from "./library-ui.js";
import {
  GetModRotation,
  ManualRotateMods,
  SetModRotation,
} from "../../../../wailsjs/go/app/App";

const modes = [
  ["solo", "单人轮换", "按角色子标签轮换，使用组合包时先恢复单人建模。"],
  ["pack", "整包轮换", "随机启用一个完整组合包，配套组件同步切换。"],
  [
    "cross",
    "跨包轮换",
    "8 个角色来自 8 个不同组合包，每包仅取一个单人主体。无法配齐时保持原状。",
  ],
  ["mixed", "混合轮换", "在整包方案和单人方案之间随机选择。"],
];

export async function manualRotate(type) {
  try {
    await ManualRotateMods({
      enableCharacters: type !== "weapon",
      enableWeapons: type !== "character",
    });
  } catch (e) {
    showError("轮换失败：" + e);
  }
}

let legacy = {};
export async function initModRotationState() {
  try {
    legacy = await GetModRotation();
    updateModRotationUI();
  } catch (e) {
    showError("读取轮换配置失败：" + e);
  }
}
export function updateModRotationUI() {
  const btn = document.getElementById("mod-rotation-btn");
  if (!btn) return;
  const n =
    (appState.modLibrary?.auto.length || 0) +
    Number(!!legacy.enableCharacters) +
    Number(!!legacy.enableWeapons);
  btn.classList.toggle("btn-rotation-enabled", n > 0);
  btn.classList.toggle("btn-outline", !n);
  btn.lastChild.textContent = n ? " 轮换已启用 (" + n + ")" : " 轮换已关闭";
}
export function toggleModRotation() {
  openLibrary((lib) => {
    const flags = { ...legacy };
    const auto = new Set(lib.auto);
    const mode = select(
      lib.categories.find((c) => c.id === "survivor").name + "模式",
      modes,
      lib.mode
    );
    const explain = hint("");
    mode.onchange = () =>
      (explain.textContent = modes.find((m) => m[0] === mode.value)[2]);
    mode.onchange();
    const list = [];
    function option(id, name, field) {
      const input = node("input", "");
      input.type = "checkbox";
      input.checked = field ? !!flags[field] : auto.has(id);
      input.setAttribute("aria-label", name + "启动轮换");
      input.onchange = () => {
        if (field) flags[field] = input.checked;
        else if (input.checked) auto.add(id);
        else auto.delete(id);
      };
      const count = Object.values(lib.classes).filter((c) => c === id).length;
      const run = button("手动轮换", () =>
        runRotation(lib, id, mode.value, "", toggleModRotation)
      );
      run.setAttribute("aria-label", "手动轮换" + name);
      list.push(
        line(
          node("strong", "", name),
          hint(field ? "原版" : count + " 个文件"),
          node("div", "launch-option", "启动时", toggle(input)),
          run
        )
      );
      if (id === "survivor") list.push(line(mode, explain));
    }
    for (const c of lib.categories) option(c.id, c.name);
    list.push(hint("以下原版开关沿用全局配置，只处理从未手动分类的文件。"));
    option("character", "人物", "enableCharacters");
    option("weapon", "武器", "enableWeapons");
    modal(
      "设置 MOD 随机轮换",
      [
        hint(
          "手动轮换立即生效。启动和连接服务器时仅轮换已保存的勾选项。全部禁用的分组会跳过。"
        ),
        ...list,
      ],
      [
        button("取消", close),
        button(
          "保存",
          async () => {
            await persist(lib, (d) => {
              d.mode = mode.value;
              d.auto = [...auto];
            });
            await SetModRotation(flags);
            legacy = flags;
            const config = getConfig();
            config.modRotationConfig = flags;
            config.modRotationEnabled =
              flags.enableCharacters || flags.enableWeapons;
            saveConfig(config);
            updateModRotationUI();
            done("轮换设置已保存");
          },
          "primary"
        ),
      ]
    );
  });
}
