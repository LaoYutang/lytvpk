// Keep unavailable files in the results. Only selectable rows belong to "全选".
export function packFiles(files, packs, currentId) {
  const owners = new Map();
  for (const pack of packs) {
    if (pack.id === currentId) continue;
    for (const part of pack.parts) {
      owners.set(part.file, { name: pack.name, kind: part.kind });
    }
  }
  const names = new Set(),
    duplicates = new Set();
  for (const f of files) {
    if (f.location === "workshop") continue;
    if (names.has(f.name)) duplicates.add(f.name);
    names.add(f.name);
  }
  return files.map((file) => ({
    file,
    owner: owners.get(file.name),
    blocked:
      file.location === "workshop"
        ? "创意工坊 · 请先转移"
        : duplicates.has(file.name)
          ? "本地同名文件"
          : "",
  }));
}

export function unavailableReason(entry, tab, category, used, selected) {
  const { file, owner, blocked } = entry;
  if (blocked) return blocked;
  if (selected.has(file.name)) return "";
  if (used.has(file.name)) return "本包已使用";
  if (category === "platform" && tab !== "parts") return "仅可作为平台引用";
  if (
    owner &&
    !(tab === "parts" && ["shared", "platform"].includes(owner.kind))
  ) {
    return "已加入「" + owner.name + "」";
  }
  return "";
}
