import assert from "node:assert/strict";
import test from "node:test";
import { setImmediate } from "node:timers/promises";
import { workshopDeps } from "../src/js/features/workshop/deps.js";
import { layoutWorkshopDescription } from "../src/js/features/workshop/detail-description.js";
import { bindWorkshopDetailTranslation, splitDescriptionParagraphs } from "../src/js/features/workshop/detail-translation.js";
import { translateWorkshopText } from "../src/js/features/workshop/detail-translation-text.js";

test("falls back to translating around terms that the provider changes", async () => {
  const title = "New Ellis with AK-47 [VScript]";
  const calls = [];
  const translated = await translateWorkshopText(title, async (text) => {
    calls.push(text);
    return {
      [title]: "新版艾利斯搭配步枪 [脚本]",
      New: "新款",
      with: "搭配",
    }[text];
  }, { isTitle: true });
  assert.deepEqual(calls, [title, "New", "with"]);
  assert.equal(translated, "新款 Ellis 搭配 AK-47 [VScript]");
});

test("Chinese titles keep both Chinese prose and accompanying foreign labels", async () => {
  for (const title of [
    "【蔚蓝档案/blue archive】和乐千世[Waraku Chise]官模改UZI",
    "【明日方舟/Arknights】能天使武器替换 [VScript]",
    "星穹铁道银狼替换武器 (Silver Wolf)",
  ]) {
    const translated = await translateWorkshopText(title, () => {
      assert.fail(`already Chinese title requested translation: ${title}`);
    }, { isTitle: true, targetLanguage: "zh-Hans" });
    assert.equal(translated, title);
  }
});

test("English, Japanese with Kana and Korean titles still translate to Chinese", async () => {
  for (const title of ["Classic weapon sounds", "新しい武器の音", "새로운 무기 소리"]) {
    const calls = [];
    const translated = await translateWorkshopText(title, async (text) => {
      calls.push(text);
      return "经典武器音效";
    }, { isTitle: true, targetLanguage: "zh-Hans" });
    assert.deepEqual(calls, [title]);
    assert.equal(translated, "经典武器音效");
  }
});

test("a short Chinese tag is kept while the foreign title around it is translated", async () => {
  const title = "Classic weapon sounds [汉化]";
  const translated = await translateWorkshopText(title, async (text) => {
    assert.equal(text, "Classic weapon sounds");
    return "经典武器音效";
  }, { isTitle: true, targetLanguage: "zh-Hans" });
  assert.equal(translated, "经典武器音效 [汉化]");
  assert.equal(await translateWorkshopText(
    title,
    async () => "Different weapon audio [汉化]",
    { isTitle: true, targetLanguage: "zh-Hans" },
  ), title);
});

test("the Chinese title shortcut and result guard only apply to a Chinese target", async () => {
  const title = "【明日方舟/Arknights】能天使武器替换";
  const calls = [];
  const translated = await translateWorkshopText(title, async (text) => {
    calls.push(text);
    return "Exusiai weapon replacement";
  }, { isTitle: true, targetLanguage: "en" });
  assert.ok(calls.length > 0);
  assert.match(translated, /Exusiai weapon replacement/);
});

test("translates both parts of the Armory title and keeps its stylized name and parentheses", async () => {
  const calls = [];
  const translated = await translateWorkshopText("BlueWatery Armory (Gun SFX)", async (text) => {
    calls.push(text);
    return { Armory: "(军械库)", "Gun SFX": "（枪械音效））" }[text];
  }, { isTitle: true, targetLanguage: "zh-Hans" });
  assert.deepEqual(calls, ["Armory", "Gun SFX"]);
  assert.equal(translated, "BlueWatery 军械库 (枪械音效)");
});

test("provider punctuation cannot alter original mixed, nested, or unbalanced parentheses", async () => {
  const translations = {
    Armory: ")军械库）",
    "Gun SFX": "（枪械音效))",
    "Extra Maps": "(额外地图）",
  };
  for (const [original, expected] of [
    ["(Armory) NightOps （Gun SFX）", "(军械库) NightOps （枪械音效）"],
    ["NightOps Armory (Gun SFX （Extra Maps）)", "NightOps 军械库 (枪械音效 （额外地图）)"],
    ["NightOps Armory) (Gun SFX", "NightOps 军械库) (枪械音效"],
  ]) {
    const translated = await translateWorkshopText(original, async (text) => {
      assert.ok(Object.hasOwn(translations, text), `unexpected provider input: ${text}`);
      return translations[text];
    }, { isTitle: true, targetLanguage: "zh-Hans" });
    assert.equal(translated, expected);
    assert.deepEqual(translated.match(/[()（）]/g), original.match(/[()（）]/g));
  }
  assert.equal(await translateWorkshopText(
    "Weapon overhaul",
    async () => "武器)改造",
    { isTitle: true, targetLanguage: "zh-Hans" },
  ), "Weapon overhaul");
});

function element(text = "") {
  let listener;
  let ownText = text;
  const classes = new Set();
  return {
    disabled: false,
    hidden: false,
    children: [],
    classList: {
      add(...names) { for (const name of names) classes.add(name); },
      remove(...names) { for (const name of names) classes.delete(name); },
      toggle(name, force) {
        const enabled = force === undefined ? !classes.has(name) : force;
        if (enabled) classes.add(name);
        else classes.delete(name);
        return enabled;
      },
      contains(name) { return classes.has(name); },
    },
    get textContent() { return ownText + this.children.map((child) => child.textContent).join(""); },
    set textContent(value) { ownText = value; this.children = []; },
    set className(value) {
      classes.clear();
      for (const name of value.split(/\s+/).filter(Boolean)) classes.add(name);
    },
    setAttribute() {},
    addEventListener(type, callback) { if (type === "click") listener = callback; },
    appendChild(child) { this.children.push(child); },
    prepend(child) { this.children.unshift(child); },
    replaceChildren(...children) { this.textContent = ""; this.children = children; },
    querySelector(selector) { return selector === "span" ? this.children.at(-1) : null; },
    click() { return this.disabled ? undefined : listener?.(); },
  };
}

const isHidden = (node) => node.hidden || node.classList.contains("hidden");

let nextID = 1_000_000;
function bindDetail(t, { title = "", description, translate, batch, isCurrent = () => true, publishedfileid = String(nextID++) }) {
  const detail = Object.freeze({ publishedfileid, title, description });
  const calls = [];
  const batches = [];
  const notices = [];
  const button = element();
  const icon = element();
  const label = element("翻译");
  button.appendChild(icon);
  button.appendChild(label);
  button.querySelector = (selector) => ({ svg: icon, span: label })[selector] ?? null;
  const heading = element(title);
  let originalTitle;
  heading.after = (node) => { originalTitle = node; };
  const paragraphs = splitDescriptionParagraphs(description);
  const originals = paragraphs.map((paragraph) => element(paragraph));
  const results = paragraphs.map(() => {
    const result = element();
    result.classList.add("hidden");
    return result;
  });
  const selectors = new Map([
    ["[data-translate-description-btn]", button],
    [".detail-title-large", heading],
  ]);
  const view = {
    querySelector: (selector) => selectors.get(selector) ?? null,
    contains: (node) => node === button,
    querySelectorAll(selector) {
      assert.equal(selector, "[data-description-paragraph-index]");
      return originals.map((original, index) => ({
        querySelector: (childSelector) => ({
          ".detail-description-original": original,
          ".detail-paragraph-translation": results[index],
        })[childSelector],
      }));
    },
  };
  const previous = { ...workshopDeps };
  const previousDocument = globalThis.document;
  globalThis.document = { createElement: () => element(), createElementNS: () => element() };
  Object.assign(workshopDeps, {
    GetWorkshopTranslateProvider: async () => "microsoft",
    TranslateWorkshopDescription: async (text) => {
      calls.push(text);
      return { provider: "microsoft", text: await translate(text) };
    },
    TranslateWorkshopDescriptionBatch: batch && (async (texts) => {
      batches.push([...texts]);
      return batch(texts);
    }),
    showNotification: (message) => notices.push(message),
    showError: (message) => notices.push(message),
  });
  t.after(() => {
    Object.assign(workshopDeps, previous);
    if (previousDocument === undefined) delete globalThis.document;
    else globalThis.document = previousDocument;
  });
  bindWorkshopDetailTranslation(view, detail, isCurrent);
  return { detail, button, heading, originalTitle, originals, results, calls, batches, notices };
}

test("description originals stay visible in bilingual and original-only modes", async (t) => {
  const fixture = bindDetail(t, {
    title: "Playable Coach - AK-47 [VScript]",
    description: "[b]Original paragraph[/b]",
    translate(text) {
      return {
        Playable: "可玩",
        "Original paragraph": "原始段落",
      }[text];
    },
  });
  assert.deepEqual(fixture.calls, []);
  assert.equal(isHidden(fixture.originals[0]), false);
  assert.equal(isHidden(fixture.results[0]), true);
  await fixture.button.click();
  assert.deepEqual([...fixture.calls].sort(), ["Original paragraph", "Playable"]);
  assert.equal(fixture.heading.textContent, "可玩 Coach - AK-47 [VScript]");
  assert.equal(fixture.originalTitle.textContent, "Playable Coach - AK-47 [VScript]");
  assert.equal(isHidden(fixture.originalTitle), false);
  assert.equal(fixture.results[0].textContent, "原始段落");
  assert.equal(isHidden(fixture.results[0]), false);
  assert.equal(isHidden(fixture.originals[0]), false);
  assert.match(fixture.button.textContent, /查看原文/);

  await fixture.button.click();
  assert.equal(fixture.heading.textContent, "Playable Coach - AK-47 [VScript]");
  assert.equal(isHidden(fixture.originalTitle), true);
  assert.equal(isHidden(fixture.results[0]), true);
  assert.equal(isHidden(fixture.originals[0]), false);
  assert.equal(fixture.originals[0].textContent, "[b]Original paragraph[/b]");
  assert.match(fixture.button.textContent, /查看译文/);
  await fixture.button.click();
  assert.equal(fixture.heading.textContent, "可玩 Coach - AK-47 [VScript]");
  assert.equal(isHidden(fixture.results[0]), false);
  assert.equal(isHidden(fixture.originals[0]), false);
  assert.equal(fixture.calls.length, 2);
  assert.equal(fixture.detail.title, "Playable Coach - AK-47 [VScript]");
  assert.equal(fixture.detail.description, "[b]Original paragraph[/b]");
});

test("a title-only detail never sends an empty description", async (t) => {
  const fixture = bindDetail(t, {
    title: "Only a title",
    description: " \n ",
    translate: () => "只有标题",
  });
  await fixture.button.click();
  assert.deepEqual(fixture.calls, ["Only a title"]);
  assert.equal(fixture.heading.textContent, "只有标题");
  assert.deepEqual(fixture.results, []);
});

test("a failed title translation leaves the original title and keeps successful paragraphs", async (t) => {
  const fixture = bindDetail(t, {
    title: "Original heading",
    description: "Successful paragraph",
    translate(text) {
      if (text === "Original heading") throw new Error("fixture failure");
      return "成功段落";
    },
  });
  await fixture.button.click();
  assert.equal(fixture.heading.textContent, "Original heading");
  assert.equal(isHidden(fixture.originalTitle), true);
  assert.equal(fixture.results[0].textContent, "成功段落");
  assert.equal(isHidden(fixture.results[0]), false);
  assert.equal(isHidden(fixture.originals[0]), false);
  assert.match(fixture.button.textContent, /查看原文/);
});

test("the screenshot title is not sent to the provider and the description stays bilingual", async (t) => {
  const title = "【蔚蓝档案/blue archive】和乐千世[Waraku Chise]官模改UZI";
  const fixture = bindDetail(t, {
    title,
    description: "[b]Original description[/b]",
    translate(text) {
      assert.equal(text, "Original description");
      return "描述译文";
    },
  });
  await fixture.button.click();
  assert.deepEqual(fixture.calls, ["Original description"]);
  assert.equal(fixture.heading.textContent, title);
  assert.equal(isHidden(fixture.originalTitle), true);
  assert.equal(isHidden(fixture.originals[0]), false);
  assert.equal(fixture.results[0].textContent, "描述译文");
  assert.match(fixture.button.textContent, /查看原文/);
});

test("a provider response in the wrong language never replaces the title", async (t) => {
  const title = "Weapon overhaul";
  const fixture = bindDetail(t, {
    title,
    description: "Original description",
    translate(text) {
      return text === title ? "Completely different English output" : "描述译文";
    },
  });
  await fixture.button.click();
  assert.deepEqual([...fixture.calls].sort(), ["Original description", title]);
  assert.equal(fixture.heading.textContent, title);
  assert.equal(isHidden(fixture.originalTitle), true);
  assert.equal(isHidden(fixture.originals[0]), false);
  assert.equal(fixture.results[0].textContent, "描述译文");
});

test("a failed paragraph keeps its original alongside the bilingual successful paragraph", async (t) => {
  const fixture = bindDetail(t, {
    title: "原文标题",
    description: "First paragraph\n\nBroken paragraph",
    translate(text) {
      if (text === "Broken paragraph") throw new Error("fixture failure");
      return "第一段译文";
    },
  });
  await fixture.button.click();
  assert.deepEqual(fixture.originals.map((node) => node.textContent), ["First paragraph", "Broken paragraph"]);
  assert.deepEqual(fixture.originals.map(isHidden), [false, false]);
  assert.deepEqual(fixture.results.map((node) => node.textContent), ["第一段译文", "这一段翻译失败"]);
  assert.deepEqual(fixture.results.map(isHidden), [false, false]);
  await fixture.button.click();
  assert.deepEqual(fixture.originals.map(isHidden), [false, false]);
  assert.deepEqual(fixture.results.map(isHidden), [true, true]);
});

test("a stale detail cannot publish a delayed failed or successful translation", async (t) => {
  const title = Promise.withResolvers();
  const description = Promise.withResolvers();
  let active = true;
  const fixture = bindDetail(t, {
    title: "Pending title",
    description: "Pending paragraph",
    translate: (text) => text === "Pending title" ? title.promise : description.promise,
    isCurrent: () => active,
  });
  const request = fixture.button.click();
  await setImmediate();
  assert.deepEqual([...fixture.calls].sort(), ["Pending paragraph", "Pending title"]);
  active = false;
  title.resolve("过时标题");
  description.reject(new Error("fixture stale failure"));
  await request;
  assert.equal(fixture.heading.textContent, "Pending title");
  assert.equal(fixture.results[0].textContent.includes("过时"), false);
  assert.deepEqual(fixture.notices, []);
});

test("headings, item continuations and separate lines keep their own bilingual slots in one batch", async (t) => {
  const fixture = bindDetail(t, {
    title: "Patch notes",
    description: "[h1]Changes[/h1][list]\r\n[*][b]First[/b]\r\ncontinued\r\n[*][img]preview[/img]\r\n[*]Second[/list]\r\nAfter\r\nNext\r\n \t\r\nLast",
    batch: () => ["更新说明", "改动", "第一项及续文", "第二项", "其后", "下一行", "最后"],
  });
  await fixture.button.click();
  assert.deepEqual(fixture.batches, [["Patch notes", "Changes", "First\ncontinued", "Second", "After", "Next", "Last"]]);
  assert.deepEqual(fixture.calls, []);
  assert.equal(fixture.heading.textContent, "更新说明");
  assert.deepEqual(fixture.originals.map(node => node.textContent), [
    "[h1]Changes[/h1]", "[b]First[/b]\ncontinued", "[img]preview[/img]", "Second", "After", "Next", "Last",
  ]);
  assert.deepEqual(fixture.results.map(node => node.textContent), ["改动", "第一项及续文", "", "第二项", "其后", "下一行", "最后"]);
  assert.equal(isHidden(fixture.results[2]), true);
});

test("nested lists close inside their parent item and preserve inline links and slot indices", () => {
  const link = "[url=https://example.org/help]Read help[/url]";
  const { paragraphs, html } = layoutWorkshopDescription(
    "[h2]Guide[/h2][list][*]Main[list=a][*]Child[*]" + link + "[/list]Tail[*]Next[/list]\n\nDone",
    text => text,
  );
  assert.deepEqual(paragraphs, ["[h2]Guide[/h2]", "Main", "Child", link, "Tail", "Next", "Done"]);
  assert.match(html, /<ol type="a" class="bbcode-list">/);
  assert.match(html, /is-heading" data-description-paragraph-index="0"/);
  assert.match(html, /is-separated" data-description-paragraph-index="6"/);
  const order = [...html.matchAll(/<(\/?(?:li|ol|ul))\b|data-description-paragraph-index="(\d+)"/g)];
  assert.deepEqual(order.map(([, tag, index]) => tag ?? index), [
    "0", "ul", "li", "1", "ol", "li", "2", "/li", "li", "3", "/li", "/ol", "4", "/li", "li", "5", "/li", "/ul", "6",
  ]);
  assert.deepEqual([...html.matchAll(/data-description-paragraph-translation="(\d+)"/g)].map(m => Number(m[1])),
    paragraphs.map((_, i) => i));
});

test("multiline formatting and protected blocks stay intact between ordinary paragraphs", () => {
  const blocks = [
    "Before", "[h3]Two\nlines[/h3]", "[b]Bold\ncontinued[/b]",
    "[url=https://example.org]Link\nlabel[/url]", "[code]one\n\n[*]two[/code]", "After",
  ];
  assert.deepEqual(splitDescriptionParagraphs(blocks.join("\r\n")), blocks);
});

test("a missing middle translation never shifts a later result onto the wrong item", async (t) => {
  const fixture = bindDetail(t, {
    description: "First\nMiddle\nLast",
    batch: () => ["第一项", "", "最后一项"],
  });
  await fixture.button.click();
  assert.deepEqual(fixture.results.map(node => node.textContent), ["第一项", "这一段翻译失败", "最后一项"]);
  assert.deepEqual(fixture.notices, ["部分内容翻译失败，已保留对应原文"]);
  assert.deepEqual(fixture.calls, []);
});

test("a shortened response with unknown missing indices rejects the entire batch", async (t) => {
  const fixture = bindDetail(t, {
    description: "First\nMiddle\nLast",
    batch: () => ["第一项", "最后一项"],
  });
  await fixture.button.click();
  assert.deepEqual(fixture.results.map(node => node.textContent), Array(3).fill("这一段翻译失败"));
  assert.match(fixture.notices[0], /翻译结果数量不匹配/);
  assert.deepEqual(fixture.calls, []);
});

test("repeated rows share requests and toggling or reopening the same detail reuses translations", async (t) => {
  const options = {
    publishedfileid: String(nextID++),
    description: "First\nSecond\nFirst",
    batch: () => ["第一项", "第二项"],
  };
  for (const opening of ["initial", "cached"]) {
    await t.test(opening, async (t) => {
      const fixture = bindDetail(t, options);
      await fixture.button.click();
      await fixture.button.click();
      assert.ok(fixture.results.every(isHidden));
      await fixture.button.click();
      assert.deepEqual(fixture.results.map(node => node.textContent), ["第一项", "第二项", "第一项"]);
      assert.deepEqual(fixture.batches, opening === "initial" ? [["First", "Second"]] : []);
      assert.deepEqual(fixture.calls, []);
    });
  }
});

test("Microsoft groups by UTF-16 units and sends an oversized row intact to the single-text backend", async (t) => {
  const prefix = "a".repeat(399);
  const emoji = "b" + "🤖".repeat(200);
  const oversized = "c" + "🤖".repeat(400);
  const fixture = bindDetail(t, {
    description: [prefix, emoji, "Small", "Other", oversized, "End", "Final"].join("\n"),
    batch: texts => texts.map(text => "译" + text[0]),
    translate: () => "长段",
  });
  await fixture.button.click();
  assert.deepEqual(fixture.batches, [[prefix, emoji], ["Small", "Other"], ["End", "Final"]]);
  assert.deepEqual(fixture.calls, [oversized]);
  assert.deepEqual(fixture.results.map(node => node.textContent), ["译a", "译b", "译S", "译O", "长段", "译E", "译F"]);
});

test("leaving the detail while a batch is pending stops the queue and suppresses late results", async (t) => {
  let active = true;
  const pending = Promise.withResolvers();
  const first = ["a".repeat(400), "b".repeat(400)];
  const fixture = bindDetail(t, {
    description: [...first, "Later", "Last"].join("\n"),
    isCurrent: () => active,
    batch: () => pending.promise,
  });
  const click = fixture.button.click();
  await setImmediate();
  assert.deepEqual(fixture.batches, [first]);
  active = false;
  pending.resolve(["过时一", "过时二"]);
  await click;
  assert.deepEqual(fixture.batches, [first]);
  assert.deepEqual(fixture.calls, []);
  assert.ok(fixture.results.every(node => !node.textContent.includes("过时")));
  assert.deepEqual(fixture.notices, []);
});

test("a rate-limited batch stops queued work without retrying individual items", async (t) => {
  const first = ["a".repeat(400), "b".repeat(400)];
  const fixture = bindDetail(t, {
    description: [...first, "Queued"].join("\n"),
    batch: () => { throw new Error("HTTP 429"); },
  });
  await fixture.button.click();
  assert.deepEqual(fixture.batches, [first]);
  assert.deepEqual(fixture.calls, []);
  assert.ok(fixture.results.every(isHidden));
  assert.equal(fixture.notices.length, 1);
  assert.match(fixture.notices[0], /429/);
});

test("a later rate limit keeps completed rows and shows one notice for the stopped queue", async (t) => {
  const first = ["a".repeat(400), "b".repeat(400)];
  const fixture = bindDetail(t, {
    description: [...first, "Next", "Later", "c".repeat(800)].join("\n"),
    batch: texts => {
      if (texts[0] === "Next") throw "翻译接口返回状态码: 429，服务码: 429001";
      return ["第一条", "第二条"];
    },
  });
  await fixture.button.click();
  assert.deepEqual(fixture.batches, [first, ["Next", "Later"]]);
  assert.deepEqual(fixture.calls, []);
  assert.deepEqual(fixture.results.map(node => node.textContent), ["第一条", "第二条", "", "", ""]);
  assert.deepEqual(fixture.notices, ["翻译已停止，已保留完成的译文和其余原文"]);
});
