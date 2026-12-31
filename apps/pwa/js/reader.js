import { $, escapeHTML, makeUUID, POS_LABELS } from "./config.js";
import { idbGetAll } from "./idb.js";
import { listLearningLibrary, READER_TEXT, saveLearningLibraryItem } from "./learning.js";
import { toSimplified } from "./trad2simp.js";
import { formatFreqBadgeHTML, getHanziFreq, loadFrequencyCorpus } from "./coverage.js";

const PRESETS = [
  {
    id: "preset-cafe",
    title: "☕ Manhã no Café (HSK 1–2)",
    body: "今天早上天气很好。我和朋友去一家小咖啡店喝茶聊天。他喜欢喝黑咖啡，我更喜欢喝绿茶。",
  },
  {
    id: "preset-study",
    title: "📖 Rotina de Estudo (HSK 2)",
    body: "每天晚上我都会看书和听中文歌。遇到新词的时候，我会先看汉字，再记拼音和意思。",
  },
  {
    id: "preset-city",
    title: "🚇 Caminho para a Escola (HSK 3)",
    body: "从我家到图书馆很近，坐地铁只要十分钟。周末很多学生在那里一起复习和准备考试。",
  },
];

export function initReaderModule({ getKnowledge, playAudio, mineHanzi, mineVocab, onLibraryChange }) {
  loadFrequencyCorpus().catch(() => {});
  let pinyinMode = "unknown"; // "unknown" | "all" | "none"
  let currentTitle = PRESETS[0].title;
  let currentBody = PRESETS[0].body;
  let currentID = "";
  let libraryMessage = "";
  let libraryError = false;
  let savedTexts = [];
  let tokens = [];
  let activeTokIdx = -1;
  let stats = { knownPct: 0, newWords: 0 };

  async function analyzeAndRender() {
    const root = $("pwa-reader-root");
    if (!root) return;

    const [hanziList, vocabList, saved] = await Promise.all([
      idbGetAll("dict_hanzi"),
      idbGetAll("dict_vocab"),
      listLearningLibrary(READER_TEXT),
    ]);
    savedTexts = saved;
    const { readyHanzi, readyVocab, hanziWithCard, vocabWithCard } = getKnowledge();

    const hanziMap = new Map();
    for (const h of hanziList) if (h?.literal) hanziMap.set(h.literal, h);
    const vocabMap = new Map();
    for (const v of vocabList) if (v?.simplified) vocabMap.set(v.simplified, v);

    const normalizedText = toSimplified(currentBody);
    const chars = Array.from(normalizedText);
    tokens = [];
    let totalH = 0;
    let knownH = 0;
    const seenNew = new Set();

    let i = 0;
    while (i < chars.length) {
      if (!/[\u4E00-\u9FFF]/.test(chars[i])) {
        tokens.push({ text: chars[i], isChinese: false });
        i++;
        continue;
      }
      let matched = "";
      for (let l = Math.min(4, chars.length - i); l >= 2; l--) {
        const sub = chars.slice(i, i + l).join("");
        if (vocabMap.has(sub) || vocabWithCard.has(sub)) {
          matched = sub;
          break;
        }
      }
      if (!matched) matched = chars[i];
      const runes = Array.from(matched);
      const vRec = vocabMap.get(matched);

      let allKnown = true;
      const hanziDetails = runes.map((r) => {
        totalH++;
        const hKnown = readyHanzi.has(r);
        if (hKnown) knownH++;
        else allKnown = false;
        const hRec = hanziMap.get(r);
        return {
          literal: r,
          pinyin: hRec?.pinyin_readings?.[0] || "",
          meaning: hRec?.meanings_pt?.[0] || hRec?.meanings_en?.[0] || "",
          radical: hRec?.radical || "",
          decomposition: hRec?.decomposition || "",
          isKnown: hKnown,
          hasCard: hanziWithCard.has(r),
        };
      });

      const hasVocabCard = vocabWithCard.has(matched);
      const inCatalog = Boolean(vRec || (runes.length === 1 && hanziMap.has(matched)));
      const isKnown = readyVocab.has(matched) || allKnown;
      if (!isKnown) seenNew.add(matched);

      const py = vRec?.pinyin || hanziDetails.map((h) => h.pinyin).filter(Boolean).join(" ");
      const mean = vRec?.meanings_pt?.[0] || vRec?.meanings_en?.[0] || hanziDetails[0]?.meaning || "";

      tokens.push({
        text: matched,
        traditional: vRec?.traditional || matched,
        isChinese: true,
        pinyin: py,
        meaning: mean,
        posTags: vRec?.pos_tags || [],
        hskLevel: vRec?.hsk_level_min || 0,
        isKnown,
        hasVocabCard,
        inCatalog,
        hanzi: hanziDetails,
      });
      i += runes.length;
    }

    stats = {
      knownPct: totalH > 0 ? Math.round((knownH * 100) / totalH) : 0,
      newWords: seenNew.size,
    };
    renderUI();
  }

  function renderUI() {
    const root = $("pwa-reader-root");
    if (!root) return;

    const textHTML = tokens
      .map((t, idx) => {
        if (!t.isChinese) {
          return t.text === "\n" ? "<br/>" : `<span>${escapeHTML(t.text)}</span>`;
        }
        const showPy = pinyinMode === "all" || (pinyinMode === "unknown" && !t.isKnown);
        const cls = `reader-tok ${t.isKnown ? "is-known" : "is-new"} ${activeTokIdx === idx ? "is-selected" : ""}`;
        return `<button type="button" class="${cls}" data-rtok="${idx}" data-pleco-word="${escapeHTML(t.text)}">
          ${showPy && t.pinyin ? `<span class="reader-rt">${escapeHTML(t.pinyin)}</span>` : ""}
          <span class="reader-zh">${escapeHTML(t.text)}</span>
        </button>`;
      })
      .join("");

    const active = activeTokIdx >= 0 ? tokens[activeTokIdx] : null;
    const inspectorHTML =
      active && active.isChinese
        ? `
      <div class="card" style="margin-top:10px; border-color:#fbbf24;">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:8px; flex-wrap:wrap;">
          <div>
            <strong style="font-size:24px; color:#fef3c7;">${escapeHTML(active.text)}</strong>
            <span style="margin-left:8px; color:#93c5fd;">${escapeHTML(active.pinyin)}</span>
          </div>
          <div style="display:flex; gap:6px; align-items:center;">
            <button type="button" class="btn btn-ghost btn-sm" id="pwa-reader-word-audio">🔊</button>
            ${
              active.hasVocabCard
                ? `<span class="badge" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Já nos cards</span>`
                : active.inCatalog
                  ? `<button type="button" class="btn btn-primary btn-sm" id="pwa-reader-mine-word">＋ Puxar p/ Estudar${active.hskLevel ? ` (HSK ${active.hskLevel === 7 ? "7-9" : active.hskLevel})` : ""}</button>`
                  : `<span class="badge">Fora do catálogo</span>`
            }
          </div>
        </div>
        ${active.meaning ? `<div style="font-size:13px; color:#cbd5e1; margin:6px 0;">${escapeHTML(active.meaning)}</div>` : ""}
        ${active.posTags.length ? `<div style="display:flex; gap:4px; flex-wrap:wrap;">
          ${active.posTags.map((tag) => `<span class="badge">${escapeHTML(tag)}${POS_LABELS[tag] ? " · " + escapeHTML(POS_LABELS[tag]) : ""}</span>`).join("")}
        </div>` : ""}
        <div style="display:flex; gap:6px; flex-wrap:wrap; margin-top:8px;">
          ${active.hanzi
            .map((h) =>
              `<div class="card" style="padding:8px;">
                <strong>${escapeHTML(h.literal)}</strong> ${escapeHTML(h.pinyin)} ${formatFreqBadgeHTML(getHanziFreq(h.literal))}
                ${h.meaning ? `<div>${escapeHTML(h.meaning)}</div>` : ""}
                ${h.radical || h.decomposition ? `<small>${[h.radical, h.decomposition].filter(Boolean).map(escapeHTML).join(" · ")}</small>` : ""}
                <div>${h.hasCard
                  ? `<span class="badge">${h.isKnown ? "Dominado" : "Na fila"}</span>`
                  : `<button type="button" class="btn btn-ghost btn-sm" data-rmine-hanzi="${escapeHTML(h.literal)}">＋ Estudar Hanzi</button>`
                }</div>
              </div>`
            )
            .join("")}
        </div>
        <div id="pwa-reader-mine-msg" style="margin-top:6px;"></div>
        <div class="tutor-lens-row" style="margin-top:8px;">
          <button type="button" class="tutor-lens-chip" data-preader-tutor-lens="role_in_sentence" data-word="${escapeHTML(active.text)}" data-hanzi="${escapeHTML(active.hanzi?.[0]?.literal || "")}" data-sentence="${escapeHTML(currentBody.slice(0, 140))}">🎯 Papel</button>
          <button type="button" class="tutor-lens-chip" data-preader-tutor-lens="sentence_structure" data-word="${escapeHTML(active.text)}" data-hanzi="${escapeHTML(active.hanzi?.[0]?.literal || "")}" data-sentence="${escapeHTML(currentBody.slice(0, 140))}">🧩 Estrutura</button>
          <button type="button" class="tutor-lens-chip" data-preader-tutor-lens="examples_i1" data-word="${escapeHTML(active.text)}" data-hanzi="${escapeHTML(active.hanzi?.[0]?.literal || "")}" data-sentence="${escapeHTML(currentBody.slice(0, 140))}">🔄 Exemplos</button>
        </div>
        <div id="pwa-reader-tutor-panel" class="tutor-inline-panel" hidden></div>
      </div>`
        : "";

    root.innerHTML = `
      <div class="card">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:8px; flex-wrap:wrap; margin-bottom:8px;">
          <h2 class="card-title" style="margin:0;">Leitor Graduado i+1</h2>
          <span class="badge">${stats.knownPct}% conhecido · ${stats.newWords} novas</span>
        </div>

        <div style="display:flex; gap:5px; flex-wrap:wrap; margin-bottom:8px;">
          ${PRESETS.map((p, i) => `<button type="button" class="btn btn-ghost btn-sm" data-preset="${i}">${escapeHTML(p.title)}</button>`).join("")}
        </div>

        ${savedTexts.length ? `
          <div style="display:flex; gap:5px; flex-wrap:wrap; margin-bottom:8px;">
            ${savedTexts.map((st, i) => `
              <span style="display:inline-flex; gap:3px; align-items:center;">
                <button type="button" class="btn btn-ghost btn-sm" data-saved-idx="${i}">📌 ${escapeHTML(st.title)}</button>
                <button type="button" class="btn btn-ghost btn-sm" data-del-saved="${escapeHTML(st.id)}" aria-label="Remover ${escapeHTML(st.title)}">✕</button>
              </span>
            `).join("")}
          </div>` : ""}

        <div style="display:flex; gap:5px; flex-wrap:wrap; align-items:center; margin-bottom:8px;">
          <span style="font-size:12px; color:var(--muted);">Pinyin:</span>
          <button type="button" class="btn btn-sm ${pinyinMode === "unknown" ? "btn-primary" : "btn-ghost"}" data-pymode="unknown">Só novas</button>
          <button type="button" class="btn btn-sm ${pinyinMode === "all" ? "btn-primary" : "btn-ghost"}" data-pymode="all">Todas</button>
          <button type="button" class="btn btn-sm ${pinyinMode === "none" ? "btn-primary" : "btn-ghost"}" data-pymode="none">Oculto</button>
          <button type="button" class="btn btn-ghost btn-sm" id="pwa-reader-read-all" style="margin-left:auto;">🔊 Ler texto</button>
        </div>

        <details style="margin-bottom:8px;">
          <summary style="cursor:pointer; font-size:12.5px; color:#93c5fd; font-weight:700;">✏️ Colar ou salvar outro texto</summary>
          <div style="margin-top:8px;">
            <input id="pwa-reader-title-inp" class="input" style="margin-bottom:6px;" value="${escapeHTML(currentTitle)}" placeholder="Título do texto" />
            <textarea id="pwa-reader-body-inp" class="input" rows="3" placeholder="Cole texto em mandarim aqui...">${escapeHTML(currentBody)}</textarea>
            <div style="display:flex; gap:6px; margin-top:6px;">
              <button type="button" class="btn btn-primary btn-sm" id="pwa-reader-analyze-btn">📖 Analisar i+1</button>
              <button type="button" class="btn btn-blue btn-sm" id="pwa-reader-save-btn">${currentID ? "Salvar alterações" : "Salvar na biblioteca"}</button>
            </div>
          </div>
        </details>
        ${libraryMessage ? `<div class="${libraryError ? "msg-err" : "msg-ok"}" role="status">${escapeHTML(libraryMessage)}</div>` : ""}
      </div>

      <div class="card reader-surface" id="pwa-reader-surface" data-pleco-source>${textHTML}</div>
      ${inspectorHTML}
    `;

    for (const p of root.querySelectorAll("[data-preset]")) {
      p.addEventListener("click", () => {
        const pr = PRESETS[Number(p.dataset.preset)];
        if (!pr) return;
        currentTitle = pr.title;
        currentBody = pr.body;
        currentID = "";
        activeTokIdx = -1;
        analyzeAndRender();
      });
    }
    for (const s of root.querySelectorAll("[data-saved-idx]")) {
      s.addEventListener("click", () => {
        const item = savedTexts[Number(s.dataset.savedIdx)];
        if (!item) return;
        currentTitle = item.title;
        currentBody = item.content;
        currentID = item.id;
        activeTokIdx = -1;
        analyzeAndRender();
      });
    }
    for (const d of root.querySelectorAll("[data-del-saved]")) {
      d.addEventListener("click", async () => {
        d.disabled = true;
        try {
          await saveLearningLibraryItem(READER_TEXT, d.dataset.delSaved, null);
          if (currentID === d.dataset.delSaved) {
            currentID = "";
            currentTitle = PRESETS[0].title;
            currentBody = PRESETS[0].body;
            activeTokIdx = -1;
          }
          libraryMessage = "Texto removido da biblioteca.";
          libraryError = false;
          onLibraryChange();
          await analyzeAndRender();
        } catch (err) {
          libraryMessage = err.message;
          libraryError = true;
          renderUI();
        }
      });
    }
    for (const m of root.querySelectorAll("[data-pymode]")) {
      m.addEventListener("click", () => {
        pinyinMode = m.dataset.pymode;
        renderUI();
      });
    }
    $("pwa-reader-read-all")?.addEventListener("click", () => playAudio("", toSimplified(currentBody)));
    $("pwa-reader-analyze-btn")?.addEventListener("click", () => {
      currentTitle = $("pwa-reader-title-inp")?.value.trim() || "Texto avulso";
      currentBody = $("pwa-reader-body-inp")?.value.trim() || currentBody;
      activeTokIdx = -1;
      analyzeAndRender();
    });
    $("pwa-reader-save-btn")?.addEventListener("click", async (event) => {
      const button = event.currentTarget;
      currentTitle = $("pwa-reader-title-inp")?.value.trim() || "Texto salvo";
      currentBody = $("pwa-reader-body-inp")?.value.trim() || currentBody;
      button.disabled = true;
      try {
        const id = currentID || makeUUID();
        await saveLearningLibraryItem(READER_TEXT, id, { title: currentTitle, content: currentBody });
        currentID = id;
        libraryMessage = "Texto salvo na biblioteca.";
        libraryError = false;
        onLibraryChange();
        await analyzeAndRender();
      } catch (err) {
        libraryMessage = err.message;
        libraryError = true;
        renderUI();
      }
    });
    $("pwa-reader-surface")?.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-rtok]");
      if (!btn) return;
      const idx = Number(btn.dataset.rtok);
      activeTokIdx = activeTokIdx === idx ? -1 : idx;
      renderUI();
    });

    if (active && active.isChinese) {
      $("pwa-reader-word-audio")?.addEventListener("click", () => playAudio("", active.text));
      $("pwa-reader-mine-word")?.addEventListener("click", async () => {
        const msg = $("pwa-reader-mine-msg");
        try {
          const out = await mineVocab({
            simplified: active.text,
            traditional: active.traditional || active.text,
            pinyin: active.pinyin || "",
            pos_tags: [],
            meanings_en: active.meaning ? [active.meaning] : [],
            sentence: toSimplified(currentBody).slice(0, 120),
          });
          if (msg) msg.innerHTML = `<div class="msg-ok">${escapeHTML(out)}</div>`;
          await analyzeAndRender();
        } catch (err) {
          if (msg) msg.innerHTML = `<div class="msg-err">${escapeHTML(err.message)}</div>`;
        }
      });
      for (const hb of root.querySelectorAll("[data-rmine-hanzi]")) {
        hb.addEventListener("click", async () => {
          const lit = hb.dataset.rmineHanzi;
          const msg = $("pwa-reader-mine-msg");
          try {
            const out = await mineHanzi(lit, toSimplified(currentBody).slice(0, 120));
            if (msg) msg.innerHTML = `<div class="msg-ok">${escapeHTML(out)}</div>`;
          } catch (err) {
            if (msg) msg.innerHTML = `<div class="msg-err">${escapeHTML(err.message)}</div>`;
          }
        });
      }
    }
  }

  return {
    refresh: analyzeAndRender,
    async openText(text, title = "Trecho do Char AI") {
      currentID = "";
      currentTitle = title;
      currentBody = String(text || "").trim() || currentBody;
      activeTokIdx = -1;
      await analyzeAndRender();
    },
  };
}
