import { createMetaGallery, decodeEditPreview } from "./meta-gallery.js";

export function createMetaPreview(editor, originalPreview, originalName, load, onChange) {
  const find = (selector) => editor.querySelector(selector);
  const poster = find(".meta-zoom img");
  const compare = find(".meta-compare");
  const undo = find(".meta-undo");
  const lightbox = find(".meta-lightbox");
  const local = find(".meta-local");
  const remote = find(".meta-remote");
  const galleryRoot = find(".meta-gallery");
  const tip = find(".meta-tip");
  const original = find(".meta-original");
  let current = "";
  let selected = null;
  let comparing = false;
  let showingGallery = false;
  let hasID = false;
  let emptyMessage = "";
  let disposed = false;

  const gallery = createMetaGallery(galleryRoot, load, (image, label, index) => {
    selected = image ? { image, label, index } : null;
    update();
  });

  function showPoster() {
    const replacement = !comparing && selected;
    const src = replacement ? selected.image.preview : current;
    if (src && poster.getAttribute("src") !== src) poster.src = src;
    if (!src) poster.removeAttribute("src");
    poster.hidden = !src;
    find(".meta-zoom").disabled = !src;
    find(".meta-zoom span").hidden = Boolean(src);
    find(".meta-flag").textContent = comparing ? "原图" : replacement ? "替换预览" : "当前图片";
    const source = find(".meta-source");
    source.textContent = source.title = replacement ? selected.label : current ? originalName : "暂无图片";
    find(".meta-index").textContent = replacement ? selected.index || "" : "";
    const width = replacement ? selected.image.width : poster.naturalWidth;
    const height = replacement ? selected.image.height : poster.naturalHeight;
    find(".meta-size").textContent = src && width && height ? width + " × " + height : "";
  }

  function update() {
    showPoster();
    undo.hidden = !selected;
    compare.hidden = !current || !selected;
    local.classList.toggle("selected", Boolean(selected?.local) && !showingGallery);
    remote.classList.toggle("selected", showingGallery);
    galleryRoot.hidden = !showingGallery || Boolean(emptyMessage);
    original.hidden = showingGallery || !selected || !current;
    tip.hidden = !galleryRoot.hidden || !original.hidden;
    tip.textContent = showingGallery ? emptyMessage : hasID
      ? "获取工坊信息会保留原图，选图后可预览替换效果。"
      : "可单独更换本地图片。填写工坊 ID 后也可从工坊选图。";
    onChange(selected?.image);
  }

  originalPreview.then((src) => {
    if (disposed || !src) return;
    current = src;
    find(".meta-original img").src = src;
    find(".meta-original strong").textContent = "原图 · " + originalName;
    update();
  });
  poster.onload = showPoster;

  find(".meta-zoom").onclick = () => {
    find(".meta-lightbox img").src = poster.src;
    lightbox.showModal();
  };
  lightbox.onclick = () => lightbox.close();
  lightbox.onclose = () => find(".meta-lightbox img").removeAttribute("src");

  function toggleCompare(value) {
    comparing = value;
    showPoster();
  }
  compare.onpointerdown = (event) => {
    if (event.button !== 0) return;
    compare.setPointerCapture(event.pointerId);
    toggleCompare(true);
  };
  compare.onlostpointercapture = compare.onblur = () => toggleCompare(false);
  compare.onkeydown = compare.onkeyup = (event) => {
    if (event.key !== " " && event.key !== "Enter") return;
    event.preventDefault();
    toggleCompare(event.type === "keydown");
  };
  function restoreOriginal() {
    selected = null;
    gallery.unselect();
    update();
  }
  undo.onclick = restoreOriginal;

  return {
    changeID(valid) {
      hasID = valid;
      showingGallery = false;
      gallery.reset();
      if (!selected?.local) selected = null;
      update();
    },
    showGallery(images) {
      showingGallery = true;
      emptyMessage = images?.length ? "" : "该工坊物品没有可用图片，仍可选择本地图片。";
      gallery.show(images || []);
      update();
    },
    async chooseLocal(image) {
      if (!image?.id || disposed) return;
      // A new local selection invalidates the old bridge token, even if the
      // WebView subsequently fails to decode the new preview.
      if (selected?.local) restoreOriginal();
      await decodeEditPreview(new Image(), image.preview);
      if (disposed) return;
      showingGallery = false;
      gallery.unselect();
      selected = { local: true, image, label: "本地图片 · " + image.name };
      update();
    },
    stopDownloads: gallery.stop,
    dispose() {
      disposed = true;
      if (lightbox.open) lightbox.close();
      gallery.dispose();
    },
  };
}
