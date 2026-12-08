import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const {
  isHanziChar,
  utf16OffsetToRuneOffset,
  extractSentenceContext,
  escapeHTML,
  stateBadgeMeta,
} = require("../src/text_utils.js");

test("isHanziChar identifies CJK ideographs and rejects punctuation/latin", () => {
  assert.equal(isHanziChar("发"), true);
  assert.equal(isHanziChar("展"), true);
  assert.equal(isHanziChar("龢"), true);
  assert.equal(isHanziChar("𠮷"), true); // CJK Ext B surrogate pair
  assert.equal(isHanziChar("。"), false);
  assert.equal(isHanziChar("A"), false);
  assert.equal(isHanziChar(" "), false);
  assert.equal(isHanziChar(""), false);
});

test("utf16OffsetToRuneOffset handles surrogate pairs accurately", () => {
  const txt = "😀发展"; // 😀 takes 2 UTF-16 code units, so '发' is at UTF-16 offset 2, rune offset 1
  assert.equal(utf16OffsetToRuneOffset(txt, 0), 0);
  assert.equal(utf16OffsetToRuneOffset(txt, 2), 1);
  assert.equal(utf16OffsetToRuneOffset(txt, 3), 2);
});

test("extractSentenceContext splits by Chinese punctuation and preserves exact rune cursor", () => {
  const full = "  今天天气不错。中国企业发展很快！你觉得呢？";
  // Target '展' inside "中国企业发展很快！"
  const utf16Idx = full.indexOf("展");
  const { sentence, cursorRune } = extractSentenceContext(full, utf16Idx);

  assert.equal(sentence, "中国企业发展很快！");
  assert.equal(Array.from(sentence)[cursorRune], "展");
  assert.equal(cursorRune, 5);
});

test("extractSentenceContext handles surrogate pairs inside sentence before cursor", () => {
  const full = "第一句。😀中国发展。";
  const utf16Idx = full.indexOf("展");
  const { sentence, cursorRune } = extractSentenceContext(full, utf16Idx);

  assert.equal(sentence, "😀中国发展。");
  assert.equal(Array.from(sentence)[cursorRune], "展");
  assert.equal(cursorRune, 4);
});

test("escapeHTML and stateBadgeMeta sanitize and map safely", () => {
  assert.equal(escapeHTML(`<script>"a"&'b'</script>`), "&lt;script&gt;&quot;a&quot;&amp;&#39;b&#39;&lt;/script&gt;");
  assert.equal(stateBadgeMeta("review").cls, "status-review");
  assert.equal(stateBadgeMeta("learning").cls, "status-learning");
  assert.equal(stateBadgeMeta("new").cls, "status-new");
  assert.equal(stateBadgeMeta("none").cls, "status-none");
});
