// Only the structural tokens create translation slots. Keep inline BBCode and
// multi-line content such as code, links and tables together for the formatter.
const blockToken = /\[(h[1-3]|url|img|code|noparse|quote|table|center|left|right|indent|b|u|i|strike|spoiler|font|size|color)(?:=[^\]\n]*)?\][\s\S]*?\[\/\1\]|\[(list|olist)(?:=(1|a))?\]|\[\/(list|olist)\]|\[\*\]|\n(?:[ \t]*\n)*/gi;

// Rendering and binding consume the same ordered units, including image-only
// entries. Keeping the source index prevents an empty translation shifting a list.
export function layoutWorkshopDescription(value, formatOriginal) {
  const source = String(value ?? "").replace(/\r\n?/g, "\n");
  const paragraphs = [];
  const html = [];
  const lists = [];
  let start = 0;
  let newParagraph = false;

  function openItem() {
    const list = lists.at(-1);
    if (!list || list.item) return;
    list.item = true;
    html.push("<li>");
  }

  function emit(raw, heading = false) {
    const original = raw.trim();
    if (!original) return;
    openItem();
    const index = paragraphs.push(original) - 1;
    const style = heading ? " is-heading" : newParagraph ? " is-separated" : "";
    if (formatOriginal) {
      html.push(`<div class="detail-description-paragraph${style}" data-description-paragraph-index="${index}">
        <div class="detail-description-original">${formatOriginal(original)}</div>
        <div class="detail-paragraph-translation hidden" data-description-paragraph-translation="${index}"></div>
      </div>`);
    }
    newParagraph = false;
  }

  function closeList() {
    const list = lists.pop();
    if (list.item) html.push("</li>");
    html.push(`</${list.tag}>`);
  }

  for (const match of source.matchAll(blockToken)) {
    const [token, paired, opening, type, closing] = match;
    const list = lists.at(-1);
    if (paired && !/^h[1-3]$/i.test(paired)) continue;
    if (token === "[*]" && !list) continue;
    if (closing && closing.toLowerCase() !== list?.bbcode) continue;
    // A line after [*] can be a continuation of the same item.
    if (token[0] === "\n" && list) continue;

    emit(source.slice(start, match.index));
    start = match.index + token.length;
    if (paired) {
      emit(token, true);
    } else if (opening) {
      openItem();
      const bbcode = opening.toLowerCase();
      const tag = bbcode === "olist" || type ? "ol" : "ul";
      const alpha = type?.toLowerCase() === "a" ? ' type="a"' : "";
      html.push(`<${tag}${alpha} class="bbcode-list">`);
      lists.push({ bbcode, tag, item: false });
    } else if (closing) {
      closeList();
    } else if (token === "[*]") {
      if (list.item) html.push("</li>");
      list.item = false;
    } else {
      newParagraph = token.length > 1;
    }
  }
  emit(source.slice(start));
  while (lists.length) closeList();
  return { paragraphs, html: html.join("") };
}
