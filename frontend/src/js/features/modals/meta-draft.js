// Match the bridge's signed 64-bit decimal IDs without converting to Number.
export function validWorkshopID(id) {
  return /^\d{6,20}$/.test(id) && BigInt(id) >= 100000n && BigInt(id) <= 9223372036854775807n;
}

const textKeys = ["title", "description"];
const editableKeys = ["workshopId", ...textKeys];

export function buildMetaPatch(initial, fields) {
  const patch = {};
  for (const key of editableKeys) {
    if (fields[key] !== initial[key]) patch[key] = fields[key];
  }
  // An inferred ID belongs to a new record only if metadata will actually be
  // created. An image-only save must not bind a previously unbound MOD.
  if (!initial.hasMeta && fields.workshopId && Object.keys(patch).length) {
    patch.workshopId = fields.workshopId;
  }
  return patch;
}

export function createMetaDraft(meta, fields) {
  const manual = new Set();
  let bindFetchedID = false;
  const read = () => ({
    workshopId: fields.workshopId.value.trim(),
    title: fields.title.value,
    description: fields.description.value,
  });
  for (const key of editableKeys) fields[key].value = meta[key] || "";
  // Compare against the DOM's normalized newlines, not the original CRLF text.
  const initial = { hasMeta: meta.hasMeta, ...read() };
  for (const key of textKeys) fields[key].addEventListener("input", () => manual.add(key));

  return {
    patch() {
      const values = read();
      const patch = buildMetaPatch(initial, values);
      if (bindFetchedID) patch.workshopId = values.workshopId;
      return patch;
    },
    fill(result) {
      bindFetchedID = meta.idSource !== "meta";
      for (const key of textKeys) {
        if (!manual.has(key)) fields[key].value = result[key] || initial[key];
      }
    },
    resetFetched() {
      bindFetchedID = false;
      for (const key of textKeys) {
        if (!manual.has(key)) fields[key].value = initial[key];
      }
    },
  };
}
