import assert from "node:assert/strict";
import test from "node:test";
import { analyzeScriptVariant, toSimplified } from "../../apps/pwa/js/trad2simp.js";

test("detects Japanese Shinjitai and Traditional Chinese variants", () => {
  const cases = [
    ["暁", "晓", "japanese"],
    ["気", "气", "japanese"],
    ["凌 暁雨", "凌 晓雨", "japanese"],
    ["氣", "气", "traditional"],
    ["學習", "学习", "traditional"],
    ["国", "国", ""],
    ["气", "气", ""],
    ["学习", "学习", ""],
    ["広", "广", "japanese"],
    ["図", "图", "japanese"],
  ];
  for (const [input, wantSimp, wantKind] of cases) {
    const got = analyzeScriptVariant(input);
    assert.equal(got.simplified, wantSimp, `simplified for ${input}`);
    assert.equal(got.kind, wantKind, `kind for ${input}`);
    assert.equal(toSimplified(input), wantSimp, `toSimplified for ${input}`);
  }

  const xiao = analyzeScriptVariant("暁");
  assert.equal(xiao.mappings[0].original, "暁");
  assert.equal(xiao.mappings[0].simplified, "晓");
  assert.equal(xiao.mappings[0].traditional, "曉");
});
