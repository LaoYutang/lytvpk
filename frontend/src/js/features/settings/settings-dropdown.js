// Both network settings use the same listbox and the existing select styles.
export function createSettingsDropdown({ id, label, description, values, format, isAvailable, onSelect }) {
  const dropdown = document.createElement("div");
  dropdown.className = "single-select-dropdown settings-dropdown";
  const trigger = document.createElement("button");
  trigger.className = "select-trigger";
  trigger.id = id;
  trigger.type = "button";
  const text = document.createElement("span");
  text.id = `${id}-value`;
  trigger.append(text);
  const menu = document.createElement("div");
  menu.className = "select-menu hidden";
  menu.id = `${id}-menu`;
  menu.setAttribute("role", "listbox");
  menu.setAttribute("aria-labelledby", label.id);
  trigger.setAttribute("aria-haspopup", "listbox");
  trigger.setAttribute("aria-disabled", "false");
  trigger.setAttribute("aria-expanded", "false");
  trigger.setAttribute("aria-controls", menu.id);
  trigger.setAttribute("aria-labelledby", `${label.id} ${text.id}`);
  if (description) trigger.setAttribute("aria-describedby", description.id);
  const options = values.map((value) => {
    const option = document.createElement("button");
    option.className = "select-option";
    option.type = "button";
    option.textContent = format(value);
    option.dataset.value = String(value);
    option.tabIndex = -1;
    option.setAttribute("role", "option");
    menu.append(option);
    return option;
  });
  dropdown.append(trigger, menu);

  function setValue(value) {
    trigger.value = String(value);
    text.textContent = format(value);
    for (const option of options) {
      const selected = option.dataset.value === trigger.value;
      option.classList.toggle("active", selected);
      option.setAttribute("aria-selected", String(selected));
    }
  }

  function setDisabled(disabled) {
    trigger.setAttribute("aria-disabled", String(disabled));
    trigger.classList.toggle("is-disabled", disabled);
    if (disabled) close();
  }

  const available = () => trigger.getAttribute("aria-disabled") !== "true" && isAvailable();
  const outside = (event) => { if (!dropdown.contains(event.target)) close(); };
  const reposition = () => {
    if (!available() || !positionSettingsMenu(menu, dropdown)) close();
  };
  let panel;
  function close() {
    menu.classList.add("hidden");
    trigger.setAttribute("aria-expanded", "false");
    document.removeEventListener("click", outside);
    document.removeEventListener("app:page-change", close);
    window.removeEventListener("resize", reposition);
    panel?.removeEventListener("scroll", reposition);
  }
  function open() {
    if (!available()) return;
    panel = dropdown.closest(".settings-panel");
    menu.classList.remove("hidden");
    if (!positionSettingsMenu(menu, dropdown)) return close();
    trigger.setAttribute("aria-expanded", "true");
    document.addEventListener("click", outside);
    document.addEventListener("app:page-change", close);
    window.addEventListener("resize", reposition);
    panel?.addEventListener("scroll", reposition);
    options.find((option) => option.dataset.value === trigger.value)?.focus();
  }
  trigger.addEventListener("click", () => {
    if (menu.classList.contains("hidden")) open();
    else close();
  });
  trigger.addEventListener("keydown", (event) => {
    if (!available() || !["ArrowDown", "ArrowUp"].includes(event.key)) return;
    event.preventDefault();
    open();
  });
  menu.addEventListener("keydown", (event) => {
    const index = options.indexOf(event.target);
    if (index < 0) return;
    if (event.key === "Escape" || event.key === "Tab") {
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
      }
      trigger.focus();
      close();
      return;
    }
    let target;
    switch (event.key) {
      case "ArrowDown": target = options[(index + 1) % options.length]; break;
      case "ArrowUp": target = options[(index + options.length - 1) % options.length]; break;
      case "Home": target = options[0]; break;
      case "End": target = options.at(-1); break;
      default: return;
    }
    event.preventDefault();
    target.focus();
  });
  dropdown.addEventListener("focusout", (event) => {
    if (!dropdown.contains(event.relatedTarget)) close();
  });
  options.forEach((option) => {
    option.addEventListener("click", () => {
      if (menu.classList.contains("hidden") || !available()) return;
      setValue(option.dataset.value);
      trigger.focus();
      close();
      return onSelect(option.dataset.value);
    });
  });

  return { dropdown, trigger, setValue, setDisabled, close };
}

// Keep the popup in the scrolling settings panel, including in short windows.
export function positionSettingsMenu(menu, row, upClass = "settings-menu-up", gap = 4) {
  const panel = menu.closest(".settings-panel") || menu.closest("#settings-panel-network");
  if (!row || !panel) return true;

  const rowBounds = row.getBoundingClientRect();
  const panelBounds = panel.getBoundingClientRect();
  if (!rowBounds.height || !panelBounds.height) return true;
  const visibleTop = Math.max(0, panelBounds.top);
  const visibleBottom = Math.min(window.innerHeight, panelBounds.bottom);
  if (rowBounds.bottom <= visibleTop || rowBounds.top >= visibleBottom) {
    return false;
  }

  menu.style.maxHeight = "";
  const menuHeight = menu.getBoundingClientRect().height;
  const above = Math.max(0, Math.floor(rowBounds.top - visibleTop - gap));
  const below = Math.max(0, Math.floor(visibleBottom - rowBounds.bottom - gap));
  const opensUp = below < menuHeight && above > below;
  const available = opensUp ? above : below;
  menu.classList.toggle(upClass, opensUp);
  if (available < menuHeight) menu.style.maxHeight = `${available}px`;
  return true;
}
