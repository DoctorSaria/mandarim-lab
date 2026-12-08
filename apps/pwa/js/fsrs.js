import { $, escapeHTML } from "./config.js";

let wasmReady = false;

export async function loadGoFSRS() {
  const badge = $("pwa-wasm-badge");
  if (typeof globalThis.Go !== "function") {
    if (badge) badge.textContent = "JS Fallback";
    return false;
  }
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
        wasmReady = true;
        if (badge) {
          badge.textContent = "Go FSRS WASM";
          badge.style.borderColor = "#3b82f6";
          badge.style.color = "#93c5fd";
        }
        return true;
      }
      await new Promise((r) => setTimeout(r, 25));
    }
  } catch (err) {
    if (badge) badge.textContent = "WASM Erro";
    console.warn("WASM load failed:", err);
  }
  return false;
}

export function cardPriorityScore(sc, nowMs) {
  const c = sc.Card;
  const dueMs = Date.parse(c.DueAt || "") || 0;
  if ((c.State === "learning" || c.State === "relearning") && dueMs <= nowMs) return 1;
  if (c.State === "review" && dueMs <= nowMs) return 2;
  if (c.State === "new" && c.SubjectType === "hanzi") return 3;
  if (c.State === "new" && c.SubjectType === "vocab") return 4;
  if (c.State === "learning" || c.State === "relearning") return 5;
  return 99;
}

export function getEligibleCards(cards, activeMode) {
  const nowMs = Date.now();
  const list = [];
  for (const sc of cards) {
    const c = sc.Card;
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
  return list.map((x) => x.sc);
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
    } catch {
      // Fallback below
    }
  }
  return [
    { rating: 1, label: "Errei", interval_label: "1m" },
    { rating: 2, label: "Difícil", interval_label: "5m" },
    { rating: 3, label: "Bom", interval_label: "10m" },
    { rating: 4, label: "Fácil", interval_label: "4d" },
  ];
}

export function applyFSRSReview(sc, rating, now, durationMs, settings) {
  if (wasmReady && globalThis.MandarimFSRS) {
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
    if (res && res.card) {
      sc.Card = res.card;
      return res.review_log || null;
    }
  }
  sc.Card.Reps = (sc.Card.Reps || 0) + 1;
  sc.Card.State = rating === 4 ? "review" : "learning";
  const mins = rating === 1 ? 1 : rating === 2 ? 5 : rating === 3 ? 10 : 1440;
  sc.Card.DueAt = new Date(now.getTime() + mins * 60000).toISOString();
  return null;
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
