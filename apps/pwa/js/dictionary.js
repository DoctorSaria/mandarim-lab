import { $, POS_LABELS, escapeHTML, makeUUID } from "./config.js";
import { renderColoredPinyin } from "./fsrs.js";
import { idbAddPendingMine, idbGet, idbGetAll } from "./idb.js";
import {
  fetchOnlineHanziDetail,
  mineHanziOnline,
  mineVocabOnline,
  searchOnlineDictionary,
  storageAudioURL,
} from "./supabase.js";
import { mountWritingPad } from "./writing.js";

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

export function initDictionaryModule({ getCards, playAudio, onMined }) {
  let lastHits = [];
  let selectedHit = null;
  let searchTimer = null;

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

  async function runSearch() {
    const q = ($("dict-pwa-q")?.value || "").trim();
    const hskFilter = Number($("dict-pwa-hsk")?.value || 0);
    const modeBadge = $("dict-pwa-src");
    const listEl = $("dict-pwa-results");
    if (!listEl) return;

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

  async function openEntry(hit, focusChar = "") {
    selectedHit = hit;
    const sheet = $("dict-pwa-detail");
    if (!sheet) return;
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

    const hz = detail?.hanzi || null;
    const posHTML = (hit.pos_tags || [])
      .map((c) => `<span class="badge">${escapeHTML(c)} · ${escapeHTML(POS_LABELS[c] || c)}</span>`)
      .join(" ");
    const wordAudioURL = hit.audio_storage_key ? storageAudioURL(hit.audio_storage_key) : "";
    const defsHTML = (hit.meanings_en || []).slice(0, 4).map((d) => `<li>${escapeHTML(d)}</li>`).join("");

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
            <button type="button" class="btn btn-ghost btn-sm" id="dict-play-word">🔊</button>
            <button type="button" class="btn btn-ghost btn-sm" id="dict-close-detail">✕</button>
          </div>
        </div>
        ${posHTML ? `<div style="margin-top:6px; display:flex; gap:4px; flex-wrap:wrap;">${posHTML}</div>` : ""}
        ${defsHTML ? `<ul style="margin:8px 0 0 18px; padding:0; font-size:13px;">${defsHTML}</ul>` : ""}

        <div style="display:flex; gap:8px; margin-top:10px; flex-wrap:wrap; align-items:center;">
          ${
            hit.card_status && hit.card_status !== "none"
              ? `<span class="badge" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Já nos seus cards</span>`
              : `<button type="button" class="btn btn-primary btn-sm" id="dict-mine-vocab">＋ Puxar p/ Estudar${hit.hsk_level_min ? ` (HSK ${hit.hsk_level_min === 7 ? "7-9" : hit.hsk_level_min})` : ""}</button>`
          }
          ${
            activeChar
              ? (getCards?.() || []).some((sc) => sc?.Card?.SubjectType === "hanzi" && sc?.Hanzi?.literal === activeChar)
                ? `<span class="badge" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Hanzi ${escapeHTML(activeChar)} já nos cards</span>`
                : `<button type="button" class="btn btn-blue btn-sm" id="dict-mine-hanzi">＋ Incluir Hanzi (${escapeHTML(activeChar)})</button>`
              : ""
          }
        </div>
        <div id="dict-mine-status"></div>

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
                 <div id="pwa-writing-pad-host"></div>
                 ${confHTML}
                 ${relHTML}
               </div>`
            : ""
        }
      </div>
    `;

    if (activeChar) {
      const strokes = hz?.strokes_svg?.strokes || hz?.strokes || [];
      mountWritingPad($("pwa-writing-pad-host"), strokes, activeChar);
    }

    $("dict-close-detail")?.addEventListener("click", () => sheet.classList.add("hidden"));
    $("dict-play-word")?.addEventListener("click", () => playAudio(wordAudioURL, hit.simplified));

    for (const cBtn of sheet.querySelectorAll("[data-dict-char]")) {
      cBtn.addEventListener("click", () => openEntry(hit, cBtn.dataset.dictChar));
    }
    for (const wBtn of sheet.querySelectorAll("[data-open-word]")) {
      wBtn.addEventListener("click", async () => {
        const w = wBtn.dataset.openWord;
        const found = (await idbGetAll("dict_vocab")).find((v) => v.simplified === w);
        if (found) {
          openEntry(found);
        } else {
          $("dict-pwa-q").value = w;
          await runSearch();
        }
      });
    }

    $("dict-mine-hanzi")?.addEventListener("click", async (e) => {
      const btn = e.currentTarget;
      btn.disabled = true;
      const statusEl = $("dict-mine-status");
      try {
        if (navigator.onLine) {
          await mineHanziOnline(activeChar, hit.simplified);
          statusEl.innerHTML = `<div class="msg-ok">✓ Hanzi ${escapeHTML(activeChar)} salvo no Supabase!</div>`;
          await onMined?.();
        } else {
          await idbAddPendingMine({ id: makeUUID(), kind: "hanzi", literal: activeChar, sentence: hit.simplified });
          statusEl.innerHTML = `<div class="msg-ok">✈️ Hanzi ${escapeHTML(activeChar)} na fila offline (sobe no próximo sync)!</div>`;
        }
      } catch (err) {
        statusEl.innerHTML = `<div class="msg-err">${escapeHTML(err.message)}</div>`;
      } finally {
        btn.disabled = false;
      }
    });

    $("dict-mine-vocab")?.addEventListener("click", async (e) => {
      const btn = e.currentTarget;
      btn.disabled = true;
      const statusEl = $("dict-mine-status");
      const payload = {
        simplified: hit.simplified,
        traditional: hit.traditional || hit.simplified,
        pinyin: hit.pinyin || "",
        pos_tags: hit.pos_tags || [],
        meanings_en: hit.meanings_en || [],
        sentence: hit.simplified,
      };
      try {
        if (navigator.onLine) {
          const res = await mineVocabOnline(payload);
          const extra = res?.enqueued_hanzi?.length ? ` (+ Hanzi: ${res.enqueued_hanzi.join(" ")})` : "";
          statusEl.innerHTML = `<div class="msg-ok">✓ Palavra ${escapeHTML(hit.simplified)} salva!${escapeHTML(extra)}</div>`;
          await onMined?.();
        } else {
          await idbAddPendingMine({ id: makeUUID(), kind: "vocab", payload });
          statusEl.innerHTML = `<div class="msg-ok">✈️ Palavra ${escapeHTML(hit.simplified)} na fila offline!</div>`;
        }
      } catch (err) {
        statusEl.innerHTML = `<div class="msg-err">${escapeHTML(err.message)}</div>`;
      } finally {
        btn.disabled = false;
      }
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

  return { refresh: runSearch };
}
