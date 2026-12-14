export function setupServerSortMenu(onChange, onClose) {
  const button = document.getElementById("server-sort-btn");
  const menu = document.getElementById("server-sort-menu");
  const wrapper = button.parentElement;
  const label = button.querySelector(".server-sort-label");
  const options = [...menu.querySelectorAll("[data-sort]")];

  function close() {
    if (menu.classList.contains("hidden")) return;
    menu.classList.add("hidden");
    button.setAttribute("aria-expanded", "false");
    onClose();
  }

  function open() {
    document.getElementById("global-dropdown").classList.add("hidden");
    menu.classList.remove("hidden");
    button.setAttribute("aria-expanded", "true");
    menu.querySelector('[aria-checked="true"]').focus();
  }

  button.addEventListener("click", () => {
    if (menu.classList.contains("hidden")) open();
    else close();
  });
  button.addEventListener("keydown", (event) => {
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    event.preventDefault();
    open();
  });

  for (const option of options) {
    option.addEventListener("click", () => {
      for (const item of options) {
        item.setAttribute("aria-checked", String(item === option));
      }
      label.textContent = option.querySelector("span").textContent;
      onChange(option.dataset.sort);
      button.focus();
      close();
    });
  }

  menu.addEventListener("keydown", (event) => {
    const index = options.indexOf(event.target);
    if (event.key === "Escape" || event.key === "Tab") {
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
      }
      button.focus();
      close();
      return;
    }
    let next;
    switch (event.key) {
      case "ArrowDown": next = (index + 1) % options.length; break;
      case "ArrowUp": next = (index + options.length - 1) % options.length; break;
      case "Home": next = 0; break;
      case "End": next = options.length - 1; break;
      default: return;
    }
    event.preventDefault();
    options[next].focus();
  });

  wrapper.addEventListener("focusout", (event) => {
    if (!wrapper.contains(event.relatedTarget)) close();
  });
  // “更多”按钮会阻止点击冒泡，因此在捕获阶段关闭排序菜单。
  document.addEventListener("click", (event) => {
    if (!wrapper.contains(event.target)) close();
  }, true);
}
