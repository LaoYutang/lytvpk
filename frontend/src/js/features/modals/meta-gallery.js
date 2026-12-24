// A candidate ID identifies a download. The ID returned by load identifies
// the verified file and may be shared by several different candidates.
export async function decodeEditPreview(image, preview) {
  if (!/^data:image\/(?:png|jpeg|gif);base64,/i.test(preview)) {
    throw new Error("未收到有效的本地预览图");
  }
  image.src = preview;
  await image.decode();
}

function thumbnailStrip(root) {
  const strip = root.querySelector(".detail-thumbnails");
  const prev = root.querySelector(".meta-prev");
  const next = root.querySelector(".meta-next");
  function update() {
    prev.disabled = strip.scrollLeft <= 1;
    next.disabled = strip.scrollLeft + strip.clientWidth >= strip.scrollWidth - 1;
    root.classList.toggle("fade-start", !prev.disabled);
    root.classList.toggle("fade-end", !next.disabled);
  }
  function reveal(item) {
    if (!item || !strip.clientWidth) return;
    const viewport = strip.getBoundingClientRect();
    const rect = item.getBoundingClientRect();
    const padding = parseFloat(getComputedStyle(strip).paddingLeft);
    const left = rect.left - viewport.left - padding;
    const right = rect.right - viewport.right + padding;
    if (left < 0 || right > 0) strip.scrollLeft += left < 0 ? left : right;
  }
  function layout() {
    if (!strip.clientWidth) return;
    // Exclude the reserved arrow space when deciding whether arrows are needed.
    const first = strip.firstElementChild;
    const last = strip.lastElementChild;
    const overflow = Boolean(last && last.offsetLeft + last.offsetWidth - first.offsetLeft > strip.clientWidth);
    root.classList.toggle("overflow", overflow);
    prev.hidden = next.hidden = !overflow;
    reveal(strip.querySelector(".active"));
    update();
  }
  const observer = new ResizeObserver(layout);
  observer.observe(strip);
  strip.onscroll = update;
  strip.addEventListener("focusin", (event) => {
    if (event.target.matches(":focus-visible")) reveal(event.target);
  });
  prev.onclick = () => strip.scrollBy({ left: -strip.clientWidth / 2, behavior: "smooth" });
  next.onclick = () => strip.scrollBy({ left: strip.clientWidth / 2, behavior: "smooth" });
  root.addEventListener("wheel", (event) => {
    if (event.ctrlKey || strip.scrollWidth <= strip.clientWidth) return;
    event.preventDefault();
    const delta = Math.abs(event.deltaX) > Math.abs(event.deltaY) ? event.deltaX : event.deltaY;
    const unit = event.deltaMode === 1 ? 32 : event.deltaMode === 2 ? strip.clientWidth : 1;
    strip.scrollLeft += delta * unit;
  }, { passive: false });
  return { strip, layout, reveal, disconnect: () => observer.disconnect() };
}

export function createMetaGallery(root, load, onChoice) {
  const { strip, layout, reveal, disconnect } = thumbnailStrip(root);
  let items = [];
  let sources = [];
  let selectedId = "";
  let pending = [];
  let running = 0;

  function markSelection() {
    let shot = 0;
    items.forEach((item, index) => {
      const { button, role, image } = item;
      const label = role === "cover" ? "工坊封面" : "工坊截图 " + (++shot);
      const active = image?.id === selectedId;
      button.classList.toggle("active", active);
      button.setAttribute("aria-pressed", String(active));
      if (!button.classList.contains("retry")) button.title = label;
      button.setAttribute("aria-label", button.classList.contains("retry") ? "重试加载" + label : label);
      if (active) onChoice(image, label, (index + 1) + " / " + items.length);
    });
  }

  function syncBadge(item) {
    if (item.role !== "cover") {
      item.badge?.remove();
      item.badge = null;
    } else if (item.image && !item.badge) {
      const badge = document.createElement("span");
      badge.className = "meta-cover";
      badge.textContent = "工坊封面";
      item.button.append(badge);
      item.badge = badge;
    }
  }

  function loaded(item, image) {
    item.image = image;
    item.button.classList.remove("skeleton-anim");
    item.button.disabled = false;
    syncBadge(item);
    // A slower cover still wins over an identical, already selected screenshot.
    const duplicates = items.filter((other) => other.image?.id === image.id);
    if (duplicates.length > 1) {
      for (const duplicate of duplicates.slice(1)) {
        duplicates[0].aliases.push(duplicate.id, ...duplicate.aliases);
        duplicate.button.remove();
      }
      items = items.filter((other) => other.image?.id !== image.id || other === duplicates[0]);
      markSelection();
      layout();
    }
  }

  async function download(item) {
    const { button } = item;
    const img = document.createElement("img");
    img.alt = "";
    button.replaceChildren(img);
    try {
      const image = await load(item.id, item.retry);
      if (!items.includes(item)) return;
      await decodeEditPreview(img, image.preview);
      if (items.includes(item)) loaded(item, image);
    } catch (error) {
      if (!items.includes(item)) return;
      button.classList.remove("skeleton-anim");
      button.classList.add("retry");
      button.title = String(error);
      button.setAttribute("aria-label", "重试加载" + button.getAttribute("aria-label"));
      button.textContent = "重试";
      button.disabled = false;
    }
  }

  function drain() {
    while (running < 4 && pending.length) {
      const item = pending.shift();
      running++;
      download(item).finally(() => {
        running--;
        drain();
      });
    }
  }

  function makeItem(candidate) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "thumbnail-item skeleton-anim";
    button.disabled = true;
    const item = { ...candidate, button, retry: false, aliases: [] };
    button.onclick = () => {
      if (button.disabled) return;
      if (item.image) {
        selectedId = item.image.id;
        markSelection();
        reveal(button);
      } else {
        button.disabled = true;
        button.classList.remove("retry");
        button.classList.add("skeleton-anim");
        button.replaceChildren();
        markSelection();
        item.retry = true;
        pending.unshift(item);
        drain();
      }
    };
    return item;
  }

  function stop() {
    items = [];
    sources = [];
    pending = [];
    selectedId = "";
  }

  function reset() {
    stop();
    strip.replaceChildren();
    root.hidden = true;
  }

  return {
    reset,
    stop,
    show(candidates) {
      root.hidden = !candidates.length;
      // Reopening a gallery should not reinsert aliases already merged by
      // content, restart the shimmer, or reset the user's scroll position.
      if (sources.length === candidates.length &&
          sources.every(({ id, role }, i) => candidates[i].id === id && candidates[i].role === role)) {
        layout();
        return;
      }
      sources = candidates;
      const byId = new Map();
      for (const item of items) {
        byId.set(item.id, item);
        for (const alias of item.aliases) byId.set(alias, item);
      }
      // A refresh can promote a screenshot to cover or keep only a known
      // alias of the same verified file. Keep the first role in display order.
      const retained = new Set();
      items = [];
      for (const source of candidates) {
        const item = byId.get(source.id) || makeItem(source);
        if (retained.has(item)) continue;
        retained.add(item);
        item.role = source.role;
        syncBadge(item);
        items.push(item);
      }
      if (selectedId && !items.some((item) => item.image?.id === selectedId)) {
        selectedId = "";
        onChoice(null);
      }
      const savedScroll = strip.scrollLeft;
      strip.replaceChildren(...items.map((item) => item.button));
      strip.scrollLeft = savedScroll;
      pending = [...pending.filter((item) => items.includes(item)), ...items.filter((item) => !byId.has(item.id))];
      markSelection();
      layout();
      drain();
    },
    unselect() {
      selectedId = "";
      markSelection();
    },
    dispose() {
      disconnect();
      reset();
    },
  };
}
