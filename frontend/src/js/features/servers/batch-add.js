import { parseServerBatch } from "./batch-parse.js";

function setupAddMenu(openBatch) {
  const group = document.getElementById("server-add-group");
  const main = document.getElementById("open-add-server-modal-btn");
  const toggle = document.getElementById("server-add-toggle");
  const menu = document.getElementById("server-add-menu");
  const item = document.getElementById("open-server-batch-btn");
  let pinned = false;

  function close() {
    pinned = false;
    menu.classList.add("hidden");
    toggle.setAttribute("aria-expanded", "false");
  }

  function open(focusItem) {
    menu.classList.remove("hidden");
    toggle.setAttribute("aria-expanded", "true");
    if (focusItem) {
      pinned = true;
      item.focus();
    }
  }

  group.addEventListener("pointerenter", (event) => {
    if (event.pointerType === "mouse") open(false);
  });
  group.addEventListener("pointerleave", () => {
    if (document.activeElement !== item) close();
  });
  main.addEventListener("click", close);
  // 鼠标进入时菜单已显示。首次点击箭头应把焦点交给菜单项。
  toggle.addEventListener("click", () => pinned ? close() : open(true));
  group.addEventListener("keydown", (event) => {
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      open(true);
    } else if (event.key === "Tab" && event.target === item) {
      toggle.focus();
      close();
    }
  });
  group.addEventListener("focusout", (event) => {
    if (!group.contains(event.relatedTarget)) close();
  });
  document.addEventListener("keydown", (event) => {
    if (event.key !== "Escape" || menu.classList.contains("hidden")) return;
    event.preventDefault();
    event.stopPropagation();
    if (document.activeElement === item) toggle.focus();
    close();
  }, true);
  document.addEventListener("click", (event) => {
    if (!group.contains(event.target)) close();
  }, true);
  item.addEventListener("click", () => {
    toggle.focus();
    close();
    openBatch();
  });
}

export function setupServerBatch(appendServerBatch, onSaved) {
  const dialog = document.getElementById("server-batch-modal");
  const input = document.getElementById("server-batch-input");
  const feedback = document.getElementById("server-batch-feedback");
  const save = document.getElementById("server-batch-save");
  const cancel = document.getElementById("server-batch-cancel");
  const close = document.getElementById("server-batch-close");

  function clearFeedback() {
    feedback.textContent = "";
    input.removeAttribute("aria-invalid");
  }

  function setBusy(busy) {
    save.disabled = cancel.disabled = close.disabled = input.readOnly = busy;
    save.textContent = busy ? "添加中…" : "添加";
  }

  setupAddMenu(() => {
    input.value = "";
    clearFeedback();
    dialog.showModal();
  });
  input.addEventListener("input", clearFeedback);
  cancel.addEventListener("click", () => dialog.close());
  close.addEventListener("click", () => dialog.close());
  dialog.addEventListener("keydown", (event) => {
    if (event.key === "Escape") event.stopPropagation();
  });
  dialog.addEventListener("cancel", (event) => {
    if (save.disabled) event.preventDefault();
  });

  save.addEventListener("click", async () => {
    if (save.disabled) return;
    clearFeedback();
    const { servers, errors, duplicateCount } = parseServerBatch(input.value);
    if (errors.length || !servers.length) {
      feedback.textContent = errors.length
        ? errors.map(({ line, reason }) => `第 ${line} 行：${reason}`).join("\n")
        : "请至少输入一个服务器地址。";
      input.setAttribute("aria-invalid", "true");
      input.focus();
      return;
    }

    // 已收藏地址和默认名称由后端在同一把锁内按最新文件判断。
    setBusy(true);
    let added;
    try {
      added = await appendServerBatch(servers);
    } catch (error) {
      feedback.textContent = `批量添加失败：${error?.message || error}`;
      return;
    } finally {
      setBusy(false);
    }
    const skipped = duplicateCount + servers.length - added;
    if (!added) {
      feedback.textContent = `没有可添加的服务器，${skipped} 行地址均已收藏或重复。`;
      return;
    }
    dialog.close();
    onSaved(added, skipped);
  });
}
