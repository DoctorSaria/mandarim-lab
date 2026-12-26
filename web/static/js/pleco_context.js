const hanzi = /\p{Script=Han}/u;
const sentenceEnd = /[。！？!?；;\n]/u;
const wordSegments = typeof Intl.Segmenter === "function"
  ? new Intl.Segmenter("zh", { granularity: "word" })
  : null;

export function plecoContext(text, cursor = 0) {
  const chars = Array.from(text);
  const at = chars.findIndex((char, index) => index >= cursor && hanzi.test(char));
  if (at < 0) return null;
  let start = at;
  let end = at + 1;
  while (start > 0 && !sentenceEnd.test(chars[start - 1])) start--;
  while (end < chars.length && !sentenceEnd.test(chars[end])) end++;
  if (end < chars.length) end++;
  start = Math.max(start, at - 140);
  end = Math.min(end, at + 140);
  const sentence = chars.slice(start, end).join("");
  const offset = chars.slice(start, at).join("").length;
  const parts = wordSegments?.segment(sentence) || [...sentence.matchAll(/\p{Script=Han}|[^\p{Script=Han}]+/gu)];
  const tokens = Array.from(parts, (part) => ({
    text: part.segment ?? part[0],
    index: part.index,
  }));
  const selected = tokens.findIndex(({ text, index }) => offset >= index && offset < index + text.length);
  return { sentence, tokens, selected };
}

export function renderPlecoContext(host, context, choose) {
  host.replaceChildren();
  host.hidden = !context;
  if (!context) return;
  const buttons = new Map();
  context.tokens.forEach(({ text }, index) => {
    if (!hanzi.test(text)) {
      host.append(text);
      return;
    }
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = text;
    button.setAttribute("aria-pressed", String(index === context.selected));
    button.addEventListener("click", () => {
      buttons.get(context.selected)?.setAttribute("aria-pressed", "false");
      context.selected = index;
      button.setAttribute("aria-pressed", "true");
      choose(text, context.sentence);
    });
    buttons.set(index, button);
    host.append(button);
  });
  choose(context.tokens[context.selected].text, context.sentence);
}

// Caret APIs return a boundary between characters. Check the rectangles of
// both adjacent glyphs so either half of a character opens the same word.
function clickedRune(element, event) {
  if (!event.detail) return 0;
  const { clientX: x, clientY: y } = event;
  const caret = document.caretPositionFromPoint?.(x, y);
  const point = caret || document.caretRangeFromPoint?.(x, y);
  const node = point?.offsetNode ?? point?.startContainer;
  const offset = point?.offset ?? point?.startOffset;
  if (node?.nodeType !== Node.TEXT_NODE || !element.contains(node)) return 0;

  const before = Array.from(node.data.slice(0, offset));
  const chars = Array.from(node.data);
  const range = document.createRange();
  range.selectNodeContents(element);
  range.setEnd(node, 0);
  const base = Array.from(range.toString()).length;
  for (const index of [before.length, before.length - 1]) {
    if (index < 0 || index >= chars.length) continue;
    const start = chars.slice(0, index).join("").length;
    range.setStart(node, start);
    range.setEnd(node, start + chars[index].length);
    for (const rect of range.getClientRects()) {
      if (x >= rect.left && x <= rect.right && y >= rect.top && y <= rect.bottom) {
        return hanzi.test(chars[index]) ? base + index : null;
      }
    }
  }
  // Touch fallback: pick the nearest Hanzi rune around the caret boundary.
  for (const index of [before.length, before.length - 1, before.length + 1]) {
    if (index >= 0 && index < chars.length && hanzi.test(chars[index])) {
      return base + index;
    }
  }
  return null;
}

export function bindPlecoContext(open) {
  function activate(event) {
    const element = event.target.closest("[data-pleco-text], [data-pleco-word]");
    if (!element || element.closest(".card-front, .sentence-front") || element.closest(".card-back.hidden")) return;
    if (event.type === "keydown" && (element.matches("button, a") || event.key !== "Enter")) return;
    if (event.type === "click" && window.getSelection()?.isCollapsed === false) return;

    const word = element.dataset.plecoWord;
    const glyph = element.querySelector("rb, .reader-zh");
    const cursor = glyph ? clickedRune(glyph, event) ?? 0 : word ? 0 : clickedRune(element, event);
    if (cursor === null) return;
    let text = word || element.textContent;
    let index = cursor;
    const source = element.parentElement?.closest("[data-pleco-source]");
    if (source === element.parentElement) {
      const chunks = [...source.childNodes];
      const textOf = (node) => node.dataset?.plecoWord || (node.nodeName === "BR" ? "\n" : node.textContent);
      text = chunks.map(textOf).join("");
      index += Array.from(chunks.slice(0, chunks.indexOf(element)).map(textOf).join("")).length;
    } else if (element.dataset.plecoSentence) {
      const sentence = element.dataset.plecoSentence;
      const start = sentence.indexOf(text);
      if (start >= 0) {
        index += Array.from(sentence.slice(0, start)).length;
        text = sentence;
      }
    }
    const context = plecoContext(text, index);
    if (!context) return;
    event.preventDefault();
    event.stopPropagation();
    open(context, element);
  }
  document.addEventListener("click", activate, true);
  document.addEventListener("keydown", activate, true);
}
