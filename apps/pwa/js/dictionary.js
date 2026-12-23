import { $, POS_LABELS, escapeHTML } from "./config.js";
import { renderColoredPinyin } from "./fsrs.js";
import { idbGet, idbGetAll } from "./idb.js";
import {
  fetchOnlineHanziDetail,
  searchOnlineDictionary,
  storageAudioURL,
} from "./supabase.js";
import { mountWritingPad } from "./writing.js";
import { listSavedWordExamples } from "./tutor.js";

function stripPinyin(s) {
  return String(s || "")
    .toLowerCase()
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/[0-9\s'’·.,-]+/g, "")
    .replace(/v/g, "u");
}

function isCJKChar(ch) {
  return /[\u4E00-\u9FFF]/.test(ch);
}

export function initDictionaryModule({ getCards, playAudio, mineHanzi, mineVocab }) {
  let lastHits = [];
  let selectedHit = null;
  let searchTimer = null;
  const entryRequests = new WeakMap();

  async function searchLocal(query, hskFilter) {
    const q = String(query || "").trim();
    const qLow = q.toLowerCase();
    const qPy = stripPinyin(q);

    const [hanziList, vocabList] = await Promise.all([
      idbGetAll("dict_hanzi"),
      idbGetAll("dict_vocab"),
    ]);

    const cardStatusByHanzi = new Map();
    const cardStatusByVocab = new Map();
    for (const sc of getCards() || []) {
      if (sc.Card?.SubjectType === "hanzi" && sc.Hanzi?.literal) {
        cardStatusByHanzi.set(sc.Hanzi.literal, sc.Card.State);
      } else if (sc.Card?.SubjectType === "vocab" && sc.Vocab?.Simplified) {
        cardStatusByVocab.set(sc.Vocab.Simplified, sc.Card.State);
      }
    }

    const hits = [];
    for (const v of vocabList) {
      if (hskFilter > 0 && v.hsk_level_min !== hskFilter) continue;
      let score = hskFilter > 0 && !q ? 600 : 0;
      if (q) {
        if (v.simplified === q || v.traditional === q) score = 1000;
        else if (v.simplified?.startsWith(q)) score = 880;
        else if (v.simplified?.includes(q)) score = 740;
        else if (qPy && stripPinyin(v.pinyin) === qPy) score = 840;
        else if (qPy && stripPinyin(v.pinyin).startsWith(qPy)) score = 680;
        else if (
          (v.meanings_en || []).some((m) => m.toLowerCase().includes(qLow)) ||
          (v.meanings_pt || []).some((m) => m.toLowerCase().includes(qLow))
        ) {
          score = 560;
        }
      }
      if (score > 0) {
        hits.push({
          kind: "vocab",
          simplified: v.simplified,
          traditional: v.traditional,
          pinyin: v.pinyin,
          meanings_en: v.meanings_en || [],
          meanings_pt: v.meanings_pt || [],
          pos_tags: v.pos_tags || [],
          hsk_level_min: v.hsk_level_min || 0,
          audio_storage_key: v.audio_storage_key || "",
          card_status: cardStatusByVocab.get(v.simplified) || "none",
          _score: score,
        });
      }
    }

    for (const h of hanziList) {
      if (hskFilter > 0 && h.hsk_level_min !== hskFilter) continue;
      let score = hskFilter > 0 && !q ? 520 : 0;
      if (q) {
        if (h.literal === q || h.traditional === q) score = 950;
        else if (qPy && (h.pinyin_readings || []).some((p) => stripPinyin(p) === qPy)) score = 780;
        else if (qPy && (h.pinyin_readings || []).some((p) => stripPinyin(p).startsWith(qPy))) score = 630;
        else if (
          (h.meanings_en || []).some((m) => m.toLowerCase().includes(qLow)) ||
          (h.meanings_pt || []).some((m) => m.toLowerCase().includes(qLow))
        ) {
          score = 520;
        }
      }
      if (score > 0) {
        hits.push({
          kind: "hanzi",
          literal: h.literal,
          simplified: h.literal,
          traditional: h.traditional || h.literal,
          pinyin: h.pinyin_readings?.[0] || "",
          meanings_en: h.meanings_en || [],
          meanings_pt: h.meanings_pt || [],
          radical: h.radical || "",
          stroke_count: h.stroke_count || 0,
          decomposition: h.decomposition || "",
          strokes: h.strokes || [],
          hsk_level_min: h.hsk_level_min || 0,
          audio_storage_key: h.audio_storage_key || "",
          card_status: cardStatusByHanzi.get(h.literal) || "none",
          _score: score,
        });
      }
    }

    hits.sort((a, b) => (b._score - a._score) || ((a.hsk_level_min || 99) - (b.hsk_level_min || 99)));
    return hits.slice(0, 30);
  }

  async function searchEntries(query, hskFilter = 0) {
    const q = String(query || "").trim();
    const localHits = await searchLocal(q, hskFilter);
    let merged = localHits;
    let srcLabel = "Offline · Pacote local";

    if (navigator.onLine && q && hskFilter === 0) {
      try {
        const res = await searchOnlineDictionary(q, 25);
        const onlineHits = Array.isArray(res?.hits) ? res.hits : [];
        if (onlineHits.length > 0) {
          const seen = new Set(onlineHits.map((h) => `${h.kind}:${h.simplified}:${h.pinyin}`));
          merged = [...onlineHits, ...localHits.filter((l) => !seen.has(`${l.kind}:${l.simplified}:${l.pinyin}`))].slice(0, 35);
          srcLabel = "Online · 125k+ CEDICT";
        }
      } catch {
        srcLabel = "Offline · Cache local";
      }
    }
    return { hits: merged, srcLabel };
  }

  async function runSearch() {
    const q = ($("dict-pwa-q")?.value || "").trim();
    const hskFilter = Number($("dict-pwa-hsk")?.value || 0);
    const modeBadge = $("dict-pwa-src");
    const listEl = $("dict-pwa-results");
    if (!listEl) return;

    const { hits: merged, srcLabel } = await searchEntries(q, hskFilter);
    if (modeBadge) modeBadge.textContent = srcLabel;
    lastHits = merged;
    renderResults();
  }

  function renderResults() {
    const listEl = $("dict-pwa-results");
    if (!listEl) return;
    if (!lastHits.length) {
      listEl.innerHTML = `<div class="card" style="text-align:center; color:var(--muted); font-size:13px;">Nenhum resultado encontrado. Use a busca acima ou baixe o pacote offline na aba Sync.</div>`;
      return;
    }
    listEl.innerHTML = lastHits
      .map((h, i) => {
        const hskTxt = h.hsk_level_min ? `<span class="badge">HSK ${h.hsk_level_min === 7 ? "7-9" : h.hsk_level_min}</span>` : "";
        const stTxt = h.card_status && h.card_status !== "none" ? `<span class="badge" style="color:#93c5fd;">${escapeHTML(h.card_status)}</span>` : "";
        const defs = (h.meanings_pt?.length ? h.meanings_pt : h.meanings_en || []).slice(0, 2).join("; ");
        return `
          <button type="button" class="card pwa-dict-hit" data-hit-idx="${i}">
            <div style="display:flex; justify-content:space-between; align-items:center; gap:8px;">
              <div>
                <strong style="font-size:20px; color:#fff;">${escapeHTML(h.simplified)}</strong>
                ${h.traditional && h.traditional !== h.simplified ? `<span style="font-size:13px; color:var(--muted);">[${escapeHTML(h.traditional)}]</span>` : ""}
                <span style="font-size:13px; color:#93c5fd; margin-left:6px;">${escapeHTML(h.pinyin)}</span>
              </div>
              <div style="display:flex; gap:4px;">${hskTxt}${stTxt}</div>
            </div>
            <div style="font-size:12.5px; color:var(--muted); margin-top:3px; text-align:left;">${escapeHTML(defs)}</div>
          </button>
        `;
      })
      .join("");
  }

  async function openEntry(hit, focusChar = "", targetEl = null, onClose = null, sentence = "") {
    selectedHit = hit;
    const isOverlay = Boolean(targetEl);
    const sheet = targetEl || $("dict-pwa-detail");
    if (!sheet) return;
    const request = {};
    entryRequests.set(sheet, request);
    sheet.classList.remove("hidden");

    const chars = Array.from(hit.simplified || "").filter(isCJKChar);
    const activeChar = focusChar || hit.literal || chars[0] || "";

    let detail = null;
    if (activeChar) {
      const localHz = await idbGet("dict_hanzi", activeChar);
      if (localHz) {
        detail = {
          hanzi: localHz,
          confusables: (await idbGetAll("confusables")).filter((c) => c.hanzi_a === activeChar).slice(0, 4),
          related_words: (await idbGetAll("dict_vocab")).filter((v) => (v.simplified || "").includes(activeChar)).slice(0, 8),
          examples: (await idbGetAll("game_sentences")).filter((s) => (s.chinese_text || "").includes(activeChar)).slice(0, 2),
        };
      }
      if (navigator.onLine) {
        try {
          const online = await fetchOnlineHanziDetail(activeChar);
          if (online?.found) detail = online;
        } catch {
          // Keep offline detail fallback
        }
      }
    }

    if (entryRequests.get(sheet) !== request) return;
    const hz = detail?.hanzi || null;
    const posHTML = (hit.pos_tags || [])
      .map((c) => `<span class="badge">${escapeHTML(c)} · ${escapeHTML(POS_LABELS[c] || c)}</span>`)
      .join(" ");
    const wordAudioURL = hit.audio_storage_key ? storageAudioURL(hit.audio_storage_key) : "";
    const meanings = hit.meanings_pt?.length ? hit.meanings_pt : hit.meanings_en || [];
    const defsHTML = meanings.slice(0, 4).map((d) => `<li>${escapeHTML(d)}</li>`).join("");
    const savedExamples = await listSavedWordExamples(hit.simplified);
    const mergedExamples = [
      ...savedExamples.map((ex) => ({ ...ex, source: ex.source || "tutor_ai" })),
      ...(detail?.examples || []),
    ];
    const examplesHTML = mergedExamples.map((example) => `
      <div class="example-item">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:6px;">
          <span class="example-zh" data-pleco-text tabindex="0">${escapeHTML(example.chinese_text || "")}</span>
          ${example.source === "tutor_ai" ? `<span style="display:inline-flex; gap:4px; align-items:center;"><span class="badge tutor-ai-badge">🤖 IA</span>${example.id ? `<button type="button" class="btn btn-ghost btn-sm" data-pwa-del-ex="${escapeHTML(example.id)}">✕</button>` : ""}</span>` : ""}
        </div>
        ${example.pinyin_text ? `<div class="example-py">${escapeHTML(example.pinyin_text)}</div>` : ""}
        <div class="example-tr">${escapeHTML(example.translation_pt || example.translation_en || "")}</div>
      </div>
    `).join("");

    const tilesHTML = chars
      .map(
        (c) =>
          `<button type="button" class="btn btn-sm ${c === activeChar ? "btn-blue" : "btn-ghost"}" data-dict-char="${escapeHTML(c)}">${escapeHTML(c)}</button>`
      )
      .join("");

    const confs = detail?.confusables || [];
    const confHTML = confs.length
      ? `<div class="conf-box"><strong>⚠️ Não confunda:</strong> ${confs
          .map((c) => `<div style="font-size:12px; margin-top:4px;"><b>${escapeHTML(c.literal || c.hanzi_b)}</b> (${escapeHTML(c.pinyin || c.pinyin_b || "")}) — ${escapeHTML(c.note_pt || c.meaning_b || "")}</div>`)
          .join("")}</div>`
      : "";

    const relWords = detail?.related_words || [];
    const relHTML = relWords.length
      ? `<div style="margin-top:10px;"><div style="font-size:11px; color:#93c5fd; font-weight:700; margin-bottom:6px;">FAMÍLIA DE PALAVRAS</div><div style="display:flex; gap:6px; flex-wrap:wrap;">${relWords
          .slice(0, 8)
          .map((rw) => `<button type="button" class="btn btn-ghost btn-sm" data-open-word="${escapeHTML(rw.simplified)}">${escapeHTML(rw.simplified)} <small>${escapeHTML(rw.pinyin)}</small></button>`)
          .join("")}</div></div>`
      : "";

    sheet.innerHTML = `
      <div class="card">
        <div style="display:flex; justify-content:space-between; align-items:flex-start; gap:8px;">
          <div>
            <div style="font-size:34px; font-weight:800; color:#fff;">${escapeHTML(hit.simplified)}</div>
            <div style="font-size:16px;">${renderColoredPinyin(hit.pinyin)}</div>
          </div>
          <div style="display:flex; gap:6px;">
            <button type="button" class="btn btn-ghost btn-sm" data-dict-play="1">🔊</button>
            <button type="button" class="btn btn-ghost btn-sm" data-dict-close="1">✕</button>
          </div>
        </div>
        ${posHTML ? `<div style="margin-top:6px; display:flex; gap:4px; flex-wrap:wrap;">${posHTML}</div>` : ""}
        ${defsHTML ? `<ul style="margin:8px 0 0 18px; padding:0; font-size:13px;">${defsHTML}</ul>` : ""}
        ${hit.unlisted ? `<p>Verbete indisponível no dicionário atual.</p>` : ""}

        <div style="display:flex; gap:8px; margin-top:10px; flex-wrap:wrap; align-items:center;">
          ${
            hit.card_status && hit.card_status !== "none"
              ? `<span class="badge" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Já nos seus cards</span>`
              : hit.unlisted ? "" : `<button type="button" class="btn btn-primary btn-sm" data-dict-mine-vocab="1">＋ Puxar p/ Estudar${hit.hsk_level_min ? ` (HSK ${hit.hsk_level_min === 7 ? "7-9" : hit.hsk_level_min})` : ""}</button>`
          }
          ${
            activeChar
              ? (getCards?.() || []).some((sc) => sc?.Card?.SubjectType === "hanzi" && sc?.Hanzi?.literal === activeChar)
                ? `<span class="badge" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Hanzi ${escapeHTML(activeChar)} já nos cards</span>`
                : `<button type="button" class="btn btn-blue btn-sm" data-dict-mine-hanzi="1">＋ Incluir Hanzi (${escapeHTML(activeChar)})</button>`
              : ""
          }
        </div>
        <div data-dict-status="1"></div>

        ${chars.length > 0 ? `<div style="margin-top:12px; display:flex; gap:6px; align-items:center; flex-wrap:wrap;"><span style="font-size:11.5px; color:var(--muted);">Hanzi:</span>${tilesHTML}</div>` : ""}

        ${
          activeChar
            ? `<div style="margin-top:12px; border-top:1px solid var(--border); padding-top:12px;">
                 <div style="font-size:13px; margin-bottom:8px;">
                   <strong style="font-size:20px; color:#fef3c7;">${escapeHTML(activeChar)}</strong>
                   ${hz?.radical ? `<span class="badge">Radical ${escapeHTML(hz.radical)}</span>` : ""}
                   ${hz?.stroke_count ? `<span class="badge">${hz.stroke_count} traços</span>` : ""}
                   ${hz?.decomposition ? `<span class="badge">IDS ${escapeHTML(hz.decomposition)}</span>` : ""}
                 </div>
                 <div data-dict-pad-host="1"></div>
                 ${confHTML}
                 ${relHTML}
               </div>`
            : ""
        }
        ${examplesHTML}
      </div>
    `;

    if (activeChar) {
      const strokes = hz?.strokes_svg?.strokes || hz?.strokes || [];
      mountWritingPad(sheet.querySelector("[data-dict-pad-host]"), strokes, activeChar);
    }

    sheet.querySelector("[data-dict-close]")?.addEventListener("click", () => {
      if (typeof onClose === "function") onClose();
      else sheet.classList.add("hidden");
    });
    sheet.querySelector("[data-dict-play]")?.addEventListener("click", () => playAudio(wordAudioURL, hit.simplified));

    for (const cBtn of sheet.querySelectorAll("[data-dict-char]")) {
      cBtn.addEventListener("click", () => openEntry(hit, cBtn.dataset.dictChar, targetEl, onClose, sentence));
    }
    for (const wBtn of sheet.querySelectorAll("[data-open-word]")) {
      wBtn.addEventListener("click", async () => {
        const w = wBtn.dataset.openWord;
        const found = (await idbGetAll("dict_vocab")).find((v) => v.simplified === w);
        if (found) {
          openEntry(found, "", targetEl, onClose);
        } else if (isOverlay) {
          const { hits } = await searchEntries(w, 0);
          if (hits[0]) openEntry(hits[0], "", targetEl, onClose);
        } else {
          $("dict-pwa-q").value = w;
          await runSearch();
        }
      });
    }

    async function mineEntry(btn, mine) {
      btn.disabled = true;
      const statusEl = sheet.querySelector("[data-dict-status]");
      try {
        const message = await mine();
        if (statusEl) statusEl.innerHTML = `<div class="msg-ok">${escapeHTML(message)}</div>`;
      } catch (err) {
        if (statusEl) statusEl.innerHTML = `<div class="msg-err">${escapeHTML(err.message)}</div>`;
      } finally {
        btn.disabled = false;
      }
    }

    sheet.querySelector("[data-dict-mine-hanzi]")?.addEventListener("click", (e) => {
      mineEntry(e.currentTarget, () => mineHanzi(activeChar, sentence || hit.simplified));
    });
    sheet.querySelector("[data-dict-mine-vocab]")?.addEventListener("click", (e) => {
      mineEntry(e.currentTarget, () => mineVocab({
        simplified: hit.simplified,
        traditional: hit.traditional || hit.simplified,
        pinyin: hit.pinyin || "",
        pos_tags: hit.pos_tags || [],
        meanings_en: hit.meanings_en || [],
        sentence: sentence || hit.simplified,
      }));
    });
  }

  $("dict-pwa-q")?.addEventListener("input", () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(runSearch, 240);
  });
  $("dict-pwa-hsk")?.addEventListener("change", runSearch);
  $("dict-pwa-search-btn")?.addEventListener("click", runSearch);
  $("dict-pwa-results")?.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-hit-idx]");
    if (!btn) return;
    const hit = lastHits[Number(btn.dataset.hitIdx)];
    if (hit) openEntry(hit);
  });

  return {
    refresh: runSearch,
    search: searchEntries,
    openEntryInto: (el, hit, focusChar = "", onClose = null, sentence = "") => openEntry(hit, focusChar, el, onClose, sentence),
    cancelEntry: (el) => entryRequests.delete(el),
  };
}
