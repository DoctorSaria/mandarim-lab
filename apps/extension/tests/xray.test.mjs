import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { classifyGrammarClass, classifySRSClass } = require("../src/xray.js");

test("classifyGrammarClass classifies pronouns, particles, numbers, verbs, adjectives, and nouns", () => {
  assert.equal(classifyGrammarClass({ text: "我", pos: [] }), "mlab-pos-pron");
  assert.equal(classifyGrammarClass({ text: "的", pos: [] }), "mlab-pos-part");
  assert.equal(classifyGrammarClass({ text: "个", pos: [] }), "mlab-pos-num");
  assert.equal(classifyGrammarClass({ text: "发展", pos: [{ code: "动" }] }), "mlab-pos-verb");
  assert.equal(classifyGrammarClass({ text: "快", pos: [{ code: "形" }] }), "mlab-pos-adj");
  assert.equal(classifyGrammarClass({ text: "企业", pos: [{ code: "名" }] }), "mlab-pos-noun");
  assert.equal(
    classifyGrammarClass({ text: "跑", pos: [], word: { meanings_en: ["to run fast"] } }),
    "mlab-pos-verb"
  );
  assert.equal(classifyGrammarClass({ text: "某", pos: [] }), "mlab-pos-other");
});

test("classifySRSClass prioritizes word status and aggregates character statuses", () => {
  assert.equal(
    classifySRSClass({ word: { card_status: "review" }, hanzi: [{ card_status: "new" }] }),
    "mlab-srs-review"
  );
  assert.equal(
    classifySRSClass({ hanzi: [{ card_status: "none" }, { card_status: "none" }] }),
    "mlab-srs-none"
  );
  assert.equal(
    classifySRSClass({ hanzi: [{ card_status: "review" }, { card_status: "none" }] }),
    "mlab-srs-partial"
  );
  assert.equal(
    classifySRSClass({ hanzi: [{ card_status: "review" }, { card_status: "learning" }] }),
    "mlab-srs-learning"
  );
  assert.equal(
    classifySRSClass({ hanzi: [{ card_status: "review" }, { card_status: "review" }] }),
    "mlab-srs-review"
  );
  assert.equal(
    classifySRSClass({ hanzi: [{ card_status: "new" }, { card_status: "review" }] }),
    "mlab-srs-new"
  );
});
