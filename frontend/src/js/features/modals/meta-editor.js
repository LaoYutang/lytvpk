import {
  BeginVPKEdit, ChooseVPKEditImage, CloseVPKEdit, LoadVPKEditImage,
  QueryVPKEditWorkshop, SaveVPKEdit,
} from "../../../../wailsjs/go/app/App";
import { showError, showNotification, showSuccess } from "../../core/toast.js";
import { createMetaDraft, validWorkshopID } from "./meta-draft.js";
import { createMetaPreview } from "./meta-preview.js";

function saveHint(file, meta, patch, image) {
  const name = file.name.replace(/\.vpk$/i, "") + ".meta";
  const info = Object.keys(patch).length > 0;
  const changes = [];
  if (info) changes.push((meta.hasMeta ? "更新 " : "新建 ") + name);
  if (image) changes.push("替换预览图");
  if (!changes.length) return "确定后才会保存修改，取消将放弃草稿。";
  const gif = image?.staticGIF ? "GIF 超过 1 MiB，仅保存首帧。" : "";
  return gif + "确定后" + changes.join("并") + "，不修改 VPK。";
}

function bindingHint(meta, patch) {
  if (patch.workshopId === "") return "清空 ID 后将停止跟踪该 MOD 的更新。";
  if (patch.workshopId) return "确定后开始跟踪更新，此前版本未知。";
  if (meta.trackingStartedAt) return "已从绑定时开始跟踪更新，此前版本未知。";
  if (meta.idSource === "meta") return "ID 来自现有 .meta，可修改。获取的信息仅用于预填。";
  if (meta.idSource) return "已从" + (meta.idSource === "vpk" ? " VPK " : "文件名") + "自动填入 ID，尚未查询工坊。";
  return "无需工坊 ID，也可以直接填写下方信息。";
}

// One template instance per editing session. The detail view remains mounted
// underneath so cancellation restores the exact scroll position and opener.
export function openMetaEditor(file, originalPreview, refreshFiles, onExit) {
  const modal = document.getElementById("file-detail-modal");
  const detail = modal.querySelector(".modal-content");
  const editor = document.getElementById("meta-editor-template").content.firstElementChild.cloneNode(true);
  const find = (selector) => editor.querySelector(selector);
  const fields = {
    workshopId: find("#meta-workshop-id"),
    title: find("#meta-title"),
    description: find("#meta-description"),
  };
  const fetch = find(".meta-fetch");
  const remote = find(".meta-remote");
  const local = find(".meta-local");
  const save = find(".meta-save");
  const body = find(".modal-body");
  const hint = find("#meta-hint");
  const workshopID = () => fields.workshopId.value.trim();
  let meta, draft, preview, image;
  let closed = false;
  let saving = false;
  let choosing = false;
  let lookup = null;
  let fetched = false;
  let queried = false;
  let warning = "";

  function render() {
    const id = workshopID();
    const valid = validWorkshopID(id);
    const invalid = Boolean(id) && !valid;
    const patch = draft.patch();
    fetch.disabled = remote.disabled = !valid || Boolean(lookup) || choosing;
    local.disabled = choosing;
    fetch.querySelector("span").textContent = lookup ? "正在获取…" : "从工坊获取";
    fields.workshopId.setAttribute("aria-invalid", String(invalid));
    const binding = bindingHint(meta, patch);
    let message = queried && !patch.workshopId ? "已查询工坊，选图不会更改 MOD 信息。" : binding;
    if (fetched) message = patch.workshopId
      ? "已预填工坊信息。确定后开始跟踪，当前安装版本未知。"
      : "工坊信息已填入草稿，可继续修改。";
    if (lookup) message = "正在获取工坊信息…";
    if (warning) message = warning;
    if (invalid) message = "请输入有效的数字 ID，或留空后手动填写。";
    hint.querySelector("span").textContent = message;
    hint.classList.toggle("error", invalid || Boolean(warning));
    hint.classList.toggle("filled", fetched && !lookup && !warning);
    hint.querySelector("path").setAttribute("d", fetched && !lookup && !warning ? "m8 12 3 3 5-6" : "M12 11v5M12 8h.01");
    save.disabled = saving || invalid || choosing || Boolean(lookup) || (!Object.keys(patch).length && !image);
    find(".modal-footer .meta-note span").textContent = saveHint(file, meta, patch, image);
  }

  async function query(fill) {
    const id = workshopID();
    if (lookup || !validWorkshopID(id)) return;
    // A fresh identity also handles A → B → A, where checking the ID alone
    // would allow a late response from the first A to overwrite the draft.
    const request = {};
    lookup = request;
    warning = "";
    render();
    try {
      const result = await QueryVPKEditWorkshop(meta.sessionId, id);
      if (lookup !== request) return;
      if (result.workshopId !== id.replace(/^0+/, "")) throw new Error("返回的工坊 ID 不匹配");
      if (fill) {
        draft.fill(result);
        fetched = true;
      }
      queried = true;
      warning = result.warning;
      preview.showGallery(result.images);
    } catch (error) {
      if (lookup === request) warning = "获取失败，请重试。" + String(error);
    } finally {
      if (lookup === request) {
        lookup = null;
        render();
      }
    }
  }

  async function choose() {
    choosing = true;
    render();
    try {
      const chosen = await ChooseVPKEditImage(meta.sessionId);
      if (!closed) await preview.chooseLocal(chosen);
    } catch (error) {
      if (!closed) showError("无法使用这张图片，" + error);
    } finally {
      choosing = false;
      if (!closed) render();
    }
  }

  function finish(saved) {
    closed = true;
    lookup = null;
    preview?.dispose();
    document.removeEventListener("keydown", onKeyDown, true);
    editor.remove();
    detail.hidden = false;
    modal.setAttribute("aria-labelledby", "detail-file-name");
    onExit(saved);
  }
  function release(id) {
    CloseVPKEdit(id).catch((error) => showError("清理编辑缓存失败，" + error));
  }
  function cancel() {
    if (closed || saving) return false;
    if (meta) release(meta.sessionId);
    finish(false);
    return true;
  }

  async function commit() {
    if (save.disabled || saving || closed) return;
    saving = true;
    editor.inert = true;
    save.disabled = true;
    save.textContent = "保存中…";
    preview.stopDownloads();
    try {
      // Save takes ownership of this session on both success and failure.
      await SaveVPKEdit(meta.sessionId, draft.patch(), image?.id || "");
    } catch (error) {
      finish(false);
      showError("保存失败，请重新编辑。" + error, 8000);
      return;
    }
    try {
      const result = await refreshFiles();
      if (result) showSuccess("已保存修改");
      else showNotification("修改已保存，请刷新列表查看。", "warning");
    } catch (error) {
      showError("修改已保存，刷新列表失败。" + error);
    } finally {
      finish(true);
    }
  }

  function onKeyDown(event) {
    if (event.isComposing || !["Tab", "Escape"].includes(event.key)) return;
    if (find(".meta-lightbox").open) return;
    if (!modal.contains(document.elementFromPoint(window.innerWidth / 2, window.innerHeight / 2))) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopImmediatePropagation();
      if (!event.repeat) cancel();
      return;
    }
    const controls = [...editor.querySelectorAll("button:enabled, input, textarea")]
      .filter((el) => !el.closest("[inert]") && el.getClientRects().length);
    if (!controls.includes(document.activeElement) ||
        document.activeElement === (event.shiftKey ? controls[0] : controls.at(-1))) {
      event.preventDefault();
      (event.shiftKey ? controls.at(-1) : controls[0])?.focus();
    }
  }

  async function begin() {
    try {
      meta = await BeginVPKEdit(file.path);
      if (closed) return release(meta.sessionId);
      draft = createMetaDraft(meta, fields);
      if (!meta.hasMeta) {
        if (file.title) fields.title.placeholder = file.title;
        if (file.desc) fields.description.placeholder = file.desc;
      }
      const badge = find(".meta-badge");
      badge.classList.toggle("absent", !meta.hasMeta);
      badge.textContent = meta.hasMeta ? "已有 .meta" : "未找到 .meta";
      preview = createMetaPreview(editor, originalPreview, meta.imageName || "VPK 内置图片",
        (id, retry) => LoadVPKEditImage(meta.sessionId, id, retry),
        (choice) => { image = choice; render(); });
      preview.changeID(validWorkshopID(workshopID()));
      fields.workshopId.oninput = () => {
        lookup = null;
        fetched = false;
        queried = false;
        warning = "";
        draft.resetFetched();
        preview.changeID(validWorkshopID(workshopID()));
      };
      for (const input of [fields.title, fields.description]) input.oninput = render;
      fetch.onclick = () => query(true);
      remote.onclick = () => query(false);
      local.onclick = choose;
      save.onclick = commit;
      body.inert = false;
      fields.workshopId.focus({ preventScroll: true });
    } catch (error) {
      if (closed) return;
      cancel();
      showError("无法打开编辑器，" + error);
    }
  }

  detail.hidden = true;
  modal.append(editor);
  modal.setAttribute("aria-labelledby", "meta-editor-title");
  find(".meta-filename").textContent = find(".meta-filename").title = file.name;
  find(".meta-badge").textContent = "读取中…";
  body.inert = true;
  find(".close-btn").onclick = find(".meta-cancel").onclick = cancel;
  find(".close-btn").focus({ preventScroll: true });
  document.addEventListener("keydown", onKeyDown, true);
  begin();
  return cancel;
}
