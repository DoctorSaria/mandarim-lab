import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const {
  geminiThinkingLevel,
  formatScopeLabel,
  stripExampleBlocks,
  parseTutorExamples,
  buildTutorSystemPrompt,
  buildGeminiInput,
} = require("../src/tutor_prompts.js");

test("geminiThinkingLevel avoids minimal on gemini-4 models", () => {
  assert.equal(geminiThinkingLevel("gemini-3.5-flash-lite", "concise"), "minimal");
  assert.equal(geminiThinkingLevel("gemini-4-hydrogen", "concise"), "low");
  assert.equal(geminiThinkingLevel("gemini-3.5-flash-lite", "detailed"), "medium");
});

test("formatScopeLabel clearly states privacy scope", () => {
  assert.equal(formatScopeLabel("你好世界", "selection"), "só sua seleção (4 chars)");
  assert.equal(formatScopeLabel("他就去。", "sentence"), "só esta frase (4 chars)");
});

test("parseTutorExamples and stripExampleBlocks roundtrip", () => {
  const txt = `Explicação breve.
:::example
target: 就
zh: 我马上就去。
pinyin: Wǒ mǎshàng jiù qù.
pt: Vou já já.
:::`;
  const exs = parseTutorExamples(txt);
  assert.equal(exs.length, 1);
  assert.equal(exs[0].target, "就");
  assert.equal(exs[0].chinese_text, "我马上就去。");
  assert.equal(stripExampleBlocks(txt), "Explicação breve.");
});

test("buildTutorSystemPrompt enforces short-fragment reconstruction rule", () => {
  const sys = buildTutorSystemPrompt({
    lens: "role_in_sentence",
    sentence: "我就去。",
    word: "就",
    scopeLabel: "só esta frase (4 chars)",
  });
  assert.ok(sys.includes("Putonghua"));
  assert.ok(sys.includes("NÃO peça o resto da página"));
  assert.ok(sys.includes("só esta frase"));
});

test("buildGeminiInput emits single string on turn 1 and typed Step[] on multi-turn", () => {
  assert.equal(buildGeminiInput([{ role: "user", content: "你好" }]), "你好");

  const steps = buildGeminiInput([
    { role: "user", content: "Explique 就" },
    { role: "assistant", content: "Dá ênfase." },
    { role: "user", content: "Mais um exemplo" },
    { role: "user", content: "Curto" },
  ]);
  assert.deepEqual(steps, [
    { type: "user_input", content: [{ type: "text", text: "Explique 就" }] },
    { type: "model_output", content: [{ type: "text", text: "Dá ênfase." }] },
    {
      type: "user_input",
      content: [
        { type: "text", text: "Mais um exemplo" },
        { type: "text", text: "Curto" },
      ],
    },
  ]);
});
