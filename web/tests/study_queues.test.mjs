import assert from "node:assert/strict";
import test from "node:test";
import { getEligibleCards, reviewBudget } from "../../apps/pwa/js/fsrs.js";

const now = Date.parse("2026-12-20T12:00:00Z");
const card = (ID, Facet, SubjectType) => ({ Card: { ID, Facet, SubjectType, State: "new" } });

test("cards and audio use separate budgets and never include writing", () => {
  const settings = { DailyNewHanziLimit: 2, DailyNewVocabLimit: 2, DailyReviewLimit: 4 };
  const snapshot = { day: "2026-12-20", reviews: [
    { log_id: "audio", facet: "audio", subject_type: "vocab", state_before: "new" },
    { log_id: "write", facet: "write", subject_type: "hanzi", state_before: "new" },
  ] };
  const legacyLocal = { log_id: "audio", reviewed_at: new Date(now).toISOString(), subject_type: "vocab", state_before: "new" };
  const entries = [card("hanzi", "meaning", "hanzi"), card("word", "meaning", "vocab"), card("write", "write", "hanzi"), card("audio", "audio", "vocab")];
  const cases = [
    ["all", { newHanzi: 2, newVocab: 2, reviews: 4 }, ["hanzi", "word"]],
    ["hanzi", { newHanzi: 2, newVocab: 2, reviews: 4 }, ["hanzi"]],
    ["vocab", { newHanzi: 2, newVocab: 2, reviews: 4 }, ["word"]],
    ["audio", { newHanzi: 2, newVocab: 1, reviews: 3 }, ["audio"]],
  ];
  for (const [mode, expected, ids] of cases) {
    const budget = reviewBudget(settings, snapshot, [legacyLocal], now, mode);
    assert.deepEqual(budget, expected, mode);
    assert.deepEqual(getEligibleCards(entries, mode, budget, now).map(({ Card }) => Card.ID), ids, mode);
  }
});
