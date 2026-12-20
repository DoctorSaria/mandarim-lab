import assert from "node:assert/strict";
import test from "node:test";
import { plecoContext } from "../static/js/pleco_context.js";

test("opens the selected word and preserves the containing sentence", () => {
  const examples = [
    ["好恶心！", 0, "好", "好恶心！"],
    ["好恶心！", 1, "恶心", "好恶心！"],
    ["好恶心！", 2, "恶心", "好恶心！"],
    ["你好！好恶心。再见。", 5, "恶心", "好恶心。"],
    ["😀 好惡心！", 4, "惡心", "😀 好惡心！"],
  ];
  for (const [text, cursor, word, sentence] of examples) {
    const context = plecoContext(text, cursor);
    assert.equal(context.tokens[context.selected].text, word, text);
    assert.equal(context.tokens.map((token) => token.text).join(""), sentence);
  }
  assert.equal(plecoContext("Apenas português"), null);
});
