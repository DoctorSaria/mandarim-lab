import { $, escapeHTML } from "./config.js";

const FSRS_WASM_VERSION = "fsrs-v6-go-wasm";
let wasmReady = false;

export async function loadGoFSRS() {
  const badge = $("pwa-wasm-badge");
  wasmReady = false;
  try {
    const go = new globalThis.Go();
    let result;
    if (WebAssembly.instantiateStreaming) {
      try {
        result = await WebAssembly.instantiateStreaming(fetch("./wasm/fsrs.wasm"), go.importObject);
      } catch {
        const r = await fetch("./wasm/fsrs.wasm");
        result = await WebAssembly.instantiate(await r.arrayBuffer(), go.importObject);
      }
    } else {
      const r = await fetch("./wasm/fsrs.wasm");
      result = await WebAssembly.instantiate(await r.arrayBuffer(), go.importObject);
    }
    go.run(result.instance);
    for (let i = 0; i < 40; i++) {
      if (globalThis.MandarimFSRS) {
        if (globalThis.MandarimFSRS.version !== FSRS_WASM_VERSION) {
          throw new Error("Versão incompatível do motor FSRS. Recarregue com conexão para atualizar.");
        }
        wasmReady = true;
        if (badge) {
          badge.textContent = "FSRS 6 · Go WASM";
          badge.style.borderColor = "#3b82f6";
          badge.style.color = "#93c5fd";
        }
        return true;
      }
      await new Promise((r) => setTimeout(r, 25));
    }
  } catch (err) {
    console.warn("WASM load failed:", err);
  }
  if (badge) badge.textContent = "FSRS indisponível";
  return false;
}

const LEARN_AHEAD_MS = 15 * 60 * 1000;

export function cardPriorityScore(sc, nowMs) {
  const c = sc.Card;
  const dueMs = Date.parse(c.DueAt || "") || 0;
  if ((c.State === "learning" || c.State === "relearning") && dueMs <= nowMs) return 1;
  if (c.State === "review" && dueMs <= nowMs) return 2;
  if (c.State === "new" && c.SubjectType === "hanzi") return 3;
  if (c.State === "new" && c.SubjectType === "vocab") return 4;
  if ((c.State === "learning" || c.State === "relearning") && dueMs <= nowMs + LEARN_AHEAD_MS) return 5;
  return 99;
}

export function reviewBudget(settings, snapshot, localReviews, nowMs = Date.now(), mode = "all") {
  const day = new Date(nowMs).toISOString().slice(0, 10);
  const events = new Map((snapshot?.day === day ? snapshot.reviews || [] : []).map((review) => [review.log_id, review]));
  for (const review of localReviews) {
    if (review.reviewed_at?.slice(0, 10) !== day) continue;
    const remote = events.get(review.log_id);
    events.set(review.log_id, { ...review, facet: review.facet || remote?.facet });
  }
  let newHanzi = settings?.DailyNewHanziLimit ?? 10;
  let newVocab = settings?.DailyNewVocabLimit ?? 15;
  let reviewed = 0;
  for (const review of events.values()) {
    if (review.facet === "write" || (review.facet === "audio") !== (mode === "audio")) continue;
    reviewed++;
    if (review.state_before !== "new") continue;
    if (review.subject_type === "hanzi") newHanzi--;
    if (review.subject_type === "vocab") newVocab--;
  }
  return { newHanzi, newVocab, reviews: (settings?.DailyReviewLimit ?? 200) - reviewed };
}

export function getEligibleCards(cards, activeMode, budget, nowMs = Date.now()) {
  const list = [];
  for (const sc of cards) {
    const c = sc.Card;
    if (c.IsSuspended || c.IsBuried) continue;
    if (c.Facet === "write" || (c.Facet === "audio") !== (activeMode === "audio")) continue;
    if (activeMode === "audio" && c.SubjectType !== "vocab") continue;
    if (activeMode === "hanzi" && c.SubjectType !== "hanzi") continue;
    if (activeMode === "vocab" && c.SubjectType !== "vocab") continue;
    const score = cardPriorityScore(sc, nowMs);
    if (score >= 99) continue;
    list.push({ sc, score, dueMs: Date.parse(c.DueAt || "") || 0 });
  }
  list.sort((a, b) => {
    if (a.score !== b.score) return a.score - b.score;
    if (a.sc.Card.SubjectType !== b.sc.Card.SubjectType) {
      return a.sc.Card.SubjectType === "hanzi" ? -1 : 1;
    }
    return a.dueMs - b.dueMs;
  });
  let { newHanzi, newVocab, reviews } = budget;
  return list.filter(({ score }) => {
    if (score === 2) return reviews-- > 0;
    if (score === 3) return newHanzi-- > 0;
    if (score === 4) return newVocab-- > 0;
    return true;
  }).map(({ sc }) => sc);
}

// Keep card ownership separate from mastery, even when the card is outside the latest pack.
export function studyKnowledge(cards, settings, snapshot) {
  const readyHanzi = new Set(snapshot?.hanzi || []);
  const readyVocab = new Set(snapshot?.vocab || []);
  const hanziWithCard = new Set(readyHanzi);
  const vocabWithCard = new Set(readyVocab);
  const threshold = settings?.HanziUnlockMinStab > 0 ? settings.HanziUnlockMinStab : 1;
  for (const sc of cards) {
    const ready = sc.Card.Reps > 0 && sc.Card.Stability >= threshold;
    if (sc.Card.SubjectType === "hanzi" && sc.Hanzi?.literal) {
      hanziWithCard.add(sc.Hanzi.literal);
      if (ready) readyHanzi.add(sc.Hanzi.literal);
    }
    if (sc.Card.SubjectType === "vocab" && sc.Vocab?.Simplified) {
      vocabWithCard.add(sc.Vocab.Simplified);
      if (ready) readyVocab.add(sc.Vocab.Simplified);
    }
  }
  return { readyHanzi, readyVocab, hanziWithCard, vocabWithCard };
}

export function getPreviewsForCard(sc, settings) {
  if (wasmReady && globalThis.MandarimFSRS) {
    try {
      const wJSON = settings?.FSRSWeights ? JSON.stringify(settings.FSRSWeights) : "";
      const ret = settings?.DesiredRetention || 0.9;
      const raw = globalThis.MandarimFSRS.preview(
        JSON.stringify(sc.Card),
        new Date().toISOString(),
        wJSON,
        ret
      );
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed) && parsed.length === 4) return parsed;
    } catch (err) {
      console.warn("FSRS preview failed:", err);
    }
  }
  return null;
}

export function applyFSRSReview(sc, rating, now, durationMs, settings) {
  if (!wasmReady || !globalThis.MandarimFSRS) {
    throw new Error("Motor FSRS indisponível. Recarregue o app para tentar novamente.");
  }
  const wJSON = settings?.FSRSWeights ? JSON.stringify(settings.FSRSWeights) : "";
  const ret = settings?.DesiredRetention || 0.9;
  const raw = globalThis.MandarimFSRS.review(
    JSON.stringify(sc.Card),
    rating,
    now.toISOString(),
    durationMs,
    wJSON,
    ret
  );
  const res = JSON.parse(raw);
  if (!res?.card || !res.review_log) {
    throw new Error(res?.error || "O motor FSRS não retornou a revisão.");
  }
  return res;
}

export function toneFromSyllable(sylMarks, sylNum) {
  const m = String(sylNum || "").match(/([1-5])$/);
  if (m) return Number(m[1]);
  if (/[āēīōūǖĀĒĪŌŪǕ]/.test(sylMarks)) return 1;
  if (/[áéíóúǘÁÉÍÓÚǗ]/.test(sylMarks)) return 2;
  if (/[ǎěǐǒǔǚǍĚǏǑǓǙ]/.test(sylMarks)) return 3;
  if (/[àèìòùǜÀÈÌÒÙǛ]/.test(sylMarks)) return 4;
  return 5;
}

export function renderColoredPinyin(pinyin, pinyinNumbered) {
  if (!pinyin) return "";
  const nums = String(pinyinNumbered || "").trim().split(/[\s']+/).filter(Boolean);
  const marks = String(pinyin).trim().split(/[\s']+/).filter(Boolean);
  if (nums.length > 0 && nums.length === marks.length) {
    return marks
      .map((m, i) => `<span class="tone-${toneFromSyllable(m, nums[i])}">${escapeHTML(m)}</span>`)
      .join(" ");
  }
  if (marks.length > 1) {
    return marks
      .map((m) => `<span class="tone-${toneFromSyllable(m, "")}">${escapeHTML(m)}</span>`)
      .join(" ");
  }
  return `<span class="tone-${toneFromSyllable(pinyin, pinyinNumbered)}">${escapeHTML(pinyin)}</span>`;
}
