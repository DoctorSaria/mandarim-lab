(function () {
  "use strict";

  const { escapeHTML, stateBadgeMeta } = globalThis.MandarimTextUtils;
  const ROOT_ID = "mandarim-lab-root";
  const AUDIO_SVG = `<svg class="mlab-audio-svg" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"></polygon><path d="M15.54 8.46a5 5 0 0 1 0 7.07"></path><path d="M19.07 4.93a10 10 0 0 1 0 14.14"></path></svg>`;

  const ext = (globalThis.MandarimLabExt = globalThis.MandarimLabExt || {});
  const state = (ext.state = ext.state || {
    settings: {
      apiBaseUrl: "http://localhost:18760",
      enabled: true,
      requireShift: false,
      showZhuyin: false,
      xrayMode: "grammar",
      xraySpacing: true,
      legendCollapsed: false,
    },
    shadowHost: null,
    shadowRoot: null,
    cardEl: null,
    legendEl: null,
    isMouseOverPopup: false,
    isPinned: false,
    altSenseActive: false,
    regInfoOpen: false,
    lastSide: null,
    hideTimer: null,
    lastQueryKey: "",
    currentAnalyze: null,
    selectedHanziIndex: 0,
    strokeCache: new Map(),
    popupExamplesMap: new Map(),
    sentenceTranslations: new Map(),
    tutorResults: new Map(),
    tutorMenuOpen: false,
    selPillEl: null,
    activeSelectionText: "",
    expandedStrokesChar: "",
    activeAudio: null,
    pageStats: { totalHanzi: 0, knownHanzi: 0, tokensCount: 0 },
  });

  function ensureShadowPopup() {
    if (state.shadowHost && state.shadowRoot && state.cardEl && state.legendEl) return;

    state.shadowHost = document.createElement("div");
    state.shadowHost.id = ROOT_ID;
    state.shadowHost.style.all = "initial";
    state.shadowHost.style.position = "fixed";
    state.shadowHost.style.zIndex = "2147483647";
    state.shadowHost.style.top = "0";
    state.shadowHost.style.left = "0";
    state.shadowHost.style.pointerEvents = "none";

    state.shadowRoot = state.shadowHost.attachShadow({ mode: "open" });
    const style = document.createElement("style");
    style.textContent = SHADOW_CSS;

    state.cardEl = document.createElement("div");
    state.cardEl.className = "mlab-popup hidden";
    state.cardEl.style.pointerEvents = "auto";

    state.cardEl.addEventListener("mouseenter", () => {
      state.isMouseOverPopup = true;
      clearTimeout(state.hideTimer);
    });
    state.cardEl.addEventListener("mouseleave", () => {
      state.isMouseOverPopup = false;
      if (!state.isPinned) {
        scheduleHide(220);
      }
    });
    state.cardEl.addEventListener("click", (e) => ext.onPopupClick?.(e));

    state.legendEl = document.createElement("div");
    state.legendEl.className = "mlab-legend hidden";
    state.legendEl.style.pointerEvents = "auto";
    state.legendEl.addEventListener("click", (e) => ext.xray?.handleLegendClick?.(e));

    state.selPillEl = document.createElement("div");
    state.selPillEl.className = "mlab-sel-pill hidden";
    state.selPillEl.style.pointerEvents = "auto";
    state.selPillEl.addEventListener("click", (e) => ext.onSelectionPillClick?.(e));

    state.shadowRoot.appendChild(style);
    state.shadowRoot.appendChild(state.cardEl);
    state.shadowRoot.appendChild(state.legendEl);
    state.shadowRoot.appendChild(state.selPillEl);
    (document.body || document.documentElement).appendChild(state.shadowHost);
  }

  function scheduleHide(delayMs = 240) {
    clearTimeout(state.hideTimer);
    state.hideTimer = setTimeout(() => {
      if (!state.isMouseOverPopup && !state.isPinned) {
        hidePopup();
      }
    }, delayMs);
  }

  function hidePopup() {
    if (!state.cardEl) return;
    state.cardEl.classList.add("hidden");
    state.isPinned = false;
    state.altSenseActive = false;
    state.regInfoOpen = false;
    state.lastSide = null;
    state.lastQueryKey = "";
    state.expandedStrokesChar = "";
  }

  function applyPopupPreferences() {
    if (!state.cardEl) return;
    const s = state.settings || {};
    const mode = s.popupMode === "classic" ? "classic" : "follow";
    const isFollowActive = mode === "follow" && !state.isPinned;
    state.cardEl.style.pointerEvents = isFollowActive ? "none" : "auto";
    state.cardEl.classList.toggle("is-following", isFollowActive);
    state.cardEl.classList.toggle("is-locked", Boolean(state.isPinned));

    const width = Math.max(300, Math.min(480, Number(s.popupWidthPx) || 380));
    const scale = Math.max(85, Math.min(135, Number(s.popupFontScale) || 100));
    const opacity = Math.max(70, Math.min(100, Number(s.popupOpacity) || 96)) / 100;
    state.cardEl.style.setProperty("--mlab-width", `${width}px`);
    state.cardEl.style.setProperty("--mlab-font-scale", `${scale}%`);
    state.cardEl.style.setProperty("--mlab-opacity", String(opacity));
    state.cardEl.classList.remove("theme-dark", "theme-paper", "theme-contrast");
    state.cardEl.classList.add(`theme-${s.popupTheme === "paper" ? "paper" : s.popupTheme === "contrast" ? "contrast" : "dark"}`);
  }

  function positionPopup(x, y) {
    if (!state.cardEl) return;
    applyPopupPreferences();
    const s = state.settings || {};
    const margin = Math.max(12, Math.min(48, Number(s.popupOffsetPx) || 22));
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const rect = state.cardEl.getBoundingClientRect();
    const width = rect.width || Number(s.popupWidthPx) || 380;
    const height = rect.height || 320;
    const mode = s.popupMode === "classic" ? "classic" : "follow";
    const placement = s.popupPlacement || "auto";

    let left;
    let top;

    if (mode === "follow") {
      // No modo acompanhar, posiciona ABAIXO ou ACIMA da linha para você arrastar
      // horizontalmente palavra por palavra sem o mouse nunca cair dentro do popup!
      // Histerese evita pulos repetidos ao cruzar o meio vertical da janela.
      left = Math.max(10, Math.min(vw - width - 10, x - Math.round(width * 0.25)));
      const spaceBelow = vh - (y + margin) - 10;
      const spaceAbove = (y - margin) - 10;
      let side = "below";
      if (placement === "above") {
        side = "above";
      } else if (placement === "below") {
        side = "below";
      } else if (spaceBelow >= height && spaceAbove >= height) {
        side = state.lastSide || "below";
      } else if (state.lastSide === "above" && spaceAbove + 64 >= height && spaceBelow < height) {
        side = "above";
      } else if (state.lastSide === "below" && spaceBelow + 64 >= height && spaceAbove < height) {
        side = "below";
      } else {
        side = spaceBelow < height && spaceAbove > spaceBelow ? "above" : "below";
      }
      if (placement === "auto" && spaceBelow < height && spaceAbove < height && Math.max(spaceBelow, spaceAbove) < 160) {
        // Fallback se a viewport for baixa demais: joga lateralmente respeitando distância
        top = Math.max(10, Math.min(vh - height - 10, y - Math.round(height / 2)));
        left = x + margin + 12 + width <= vw - 10 ? x + margin + 12 : Math.max(10, x - width - margin - 12);
      } else if (side === "above") {
        state.lastSide = "above";
        top = Math.max(10, y - height - margin);
      } else {
        state.lastSide = "below";
        top = Math.min(vh - height - 10, y + margin);
      }
    } else {
      state.lastSide = null;
      left = x + margin;
      top = y + margin + 6;
      if (left + width > vw - 10) left = Math.max(10, x - width - margin);
      if (top + height > vh - 10) top = Math.max(10, y - height - margin);
    }

    state.cardEl.style.left = `${Math.round(left)}px`;
    state.cardEl.style.top = `${Math.round(top)}px`;
  }


  function renderError(errMsg) {
    ensureShadowPopup();
    state.cardEl.classList.remove("hidden");
    state.cardEl.innerHTML = `
      <div class="mlab-header">
        <span class="mlab-brand">Mandarim Lab</span>
        <button class="mlab-icon-btn" data-action="close" title="Fechar (Esc)">✕</button>
      </div>
      <div class="mlab-error">
        <strong>Servidor local indisponível</strong>
        <p>${escapeHTML(errMsg)}</p>
        <small>Inicie o backend com <code>make dev</code> ou <code>./bin/api</code>.</small>
      </div>
    `;
  }

  function renderConfusablesStrip(activeHanzi) {
    const list = Array.isArray(activeHanzi?.confusables) ? activeHanzi.confusables.slice(0, 3) : [];
    if (list.length === 0) return "";
    const itemsHTML = list
      .map((c) => {
        const py = c.pinyin ? ` <span class="mlab-conf-py">${escapeHTML(c.pinyin)}</span>` : "";
        const mean = c.meaning ? ` (${escapeHTML(c.meaning)})` : "";
        const note = c.note_pt ? `<div class="mlab-conf-note">${escapeHTML(c.note_pt)}</div>` : "";
        return `
          <div class="mlab-conf-row">
            <div><strong class="mlab-conf-char">${escapeHTML(c.literal)}</strong>${py}${mean}</div>
            ${note}
          </div>
        `;
      })
      .join("");
    return `
      <div class="mlab-conf-box">
        <div class="mlab-conf-title">⚠️ Não confunda ${escapeHTML(activeHanzi.literal)} com:</div>
        ${itemsHTML}
      </div>
    `;
  }

  function renderTranslationHTML(sentenceText) {
    if (!sentenceText || !state.sentenceTranslations.has(sentenceText)) return "";
    const tr = state.sentenceTranslations.get(sentenceText);
    if (!tr) return "";
    if (tr.loading) {
      return `<div class="mlab-tatoeba-box"><span class="mlab-muted">Traduzindo via CTranslate2 local...</span></div>`;
    }
    if (tr.error) {
      return `<div class="mlab-feedback err">${escapeHTML(tr.error)}</div>`;
    }
    return `
      <div class="mlab-tatoeba-box">
        <div class="mlab-tatoeba-top">
          <span>Tradução Local (${escapeHTML(tr.provider || "ct2")})</span>
          <span class="mlab-tatoeba-badge">${escapeHTML((tr.from_lang || "zh").toUpperCase())}→${escapeHTML((tr.to_lang || "en").toUpperCase())}</span>
        </div>
        <div class="mlab-tatoeba-tr">${escapeHTML(tr.target_text || "")}</div>
      </div>
    `;
  }

  function renderExampleHTML(wordText) {
    if (!state.popupExamplesMap.has(wordText)) {
      return "";
    }
    const list = state.popupExamplesMap.get(wordText) || [];
    if (list.length === 0) return "";
    const ex = list[0];
    const trText = ex.translation_pt || ex.translation_en || "";
    const trTag = ex.translation_pt ? "PT" : "EN";
    const badge = ex.source === "tutor_ai" ? "🤖 Exemplo IA" : ex.is_i_plus_one ? "i+1" : `${ex.known_percent || 0}%`;
    const delBtn = ex.source === "tutor_ai" && ex.example_id
      ? `<button class="mlab-icon-btn" data-action="delete-word-example" data-ex-id="${escapeHTML(ex.example_id)}" title="Remover exemplo IA">✕</button>`
      : "";
    return `
      <div class="mlab-tatoeba-box">
        <div class="mlab-tatoeba-top">
          <span>${ex.source === "tutor_ai" ? "Exemplo salvo (Tutor AI)" : "Exemplo Tatoeba"}</span>
          <span style="display:inline-flex; gap:4px; align-items:center;"><span class="mlab-tatoeba-badge">${escapeHTML(badge)}</span>${delBtn}</span>
        </div>
        <div class="mlab-tatoeba-zh">${highlightWordInSentence(ex.chinese_text || "", wordText)}</div>
        ${ex.pinyin_text ? `<div class="mlab-tatoeba-py">${escapeHTML(ex.pinyin_text)}</div>` : ""}
        ${trText ? `<div class="mlab-tatoeba-tr"><b>${trTag}:</b> ${escapeHTML(trText)}</div>` : ""}
      </div>
    `;
  }


  function renderPopup(feedbackMsg = "", feedbackKind = "ok") {
    ensureShadowPopup();
    const token = state.currentAnalyze?.active_token;
    if (!token || !token.is_chinese) {
      hidePopup();
      return;
    }

    const hanziList = Array.isArray(token.hanzi) ? token.hanzi : [];
    const word = token.word || null;
    const posList = Array.isArray(token.pos) ? token.pos : [];
    const activeHanzi = hanziList[state.selectedHanziIndex] || hanziList[0] || null;

    const tilesHTML = hanziList
      .map((h, idx) => {
        const meta = stateBadgeMeta(h.card_status);
        const selCls = idx === state.selectedHanziIndex ? "is-selected" : "";
        const hovCls = h.is_hovered ? "is-hovered" : "";
        return `
          <button class="mlab-hanzi-tile ${selCls} ${hovCls}" data-action="select-hanzi" data-idx="${idx}" title="${escapeHTML(meta.label)}">
            <span class="mlab-tile-char">${escapeHTML(h.literal)}</span>
            <span class="mlab-dot ${meta.cls}"></span>
          </button>
        `;
      })
      .join("");

    let hanziCardHTML = "";
    if (activeHanzi) {
      const hMeta = stateBadgeMeta(activeHanzi.card_status);
      const hReadings = (activeHanzi.pinyin_readings || []).join(" · ") || "—";
      const hMeanings = (activeHanzi.meanings_en || []).slice(0, 3).join("; ") || "Sem definição atômica";
      const hasCard = activeHanzi.card_status && activeHanzi.card_status !== "none";
      const isStrokesOpen = state.expandedStrokesChar === activeHanzi.literal;
      const strokeDetail = isStrokesOpen ? state.strokeCache.get(activeHanzi.literal) : null;

      hanziCardHTML = `
        <div class="mlab-hanzi-box">
          <div class="mlab-hanzi-main">
            <div class="mlab-hanzi-glyph">${escapeHTML(activeHanzi.literal)}</div>
            <div class="mlab-hanzi-info">
              <div class="mlab-hanzi-top">
                <span class="mlab-pinyin-plain">${escapeHTML(hReadings)}</span>
                <span class="mlab-badge ${hMeta.cls}">${escapeHTML(hMeta.label)}</span>
              </div>
              <div class="mlab-hanzi-meta">
                ${activeHanzi.radical ? `<span>Radical <b>${escapeHTML(activeHanzi.radical)}</b></span>` : ""}
                ${activeHanzi.stroke_count ? `<span>${activeHanzi.stroke_count} traços</span>` : ""}
                ${activeHanzi.decomposition ? `<span>IDS ${escapeHTML(activeHanzi.decomposition)}</span>` : ""}
                ${activeHanzi.hsk_level_min ? `<span class="mlab-meta-pill">HSK ${activeHanzi.hsk_level_min === 7 ? "7-9" : activeHanzi.hsk_level_min}</span>` : ""}
                ${state.settings.showFreqBadge !== false && activeHanzi.freq_rank ? `<span class="mlab-meta-pill">#${activeHanzi.freq_rank}${activeHanzi.freq_share_pct ? ` · ${Number(activeHanzi.freq_share_pct).toFixed(2).replace(".", ",")}%` : ""}</span>` : ""}
              </div>
              <div class="mlab-hanzi-def">${escapeHTML(hMeanings)}</div>
            </div>
          </div>
          ${renderConfusablesStrip(activeHanzi)}
          <div class="mlab-hanzi-actions">
            <button class="mlab-btn mlab-btn-ghost ${hasCard ? "is-done" : ""}" data-action="mine-hanzi" data-lit="${escapeHTML(activeHanzi.literal)}">
              ${hasCard ? "✓ Hanzi no SRS" : `+ Card Hanzi (${escapeHTML(activeHanzi.literal)})`}
            </button>
            <button class="mlab-btn mlab-btn-ghost" data-action="toggle-strokes" data-lit="${escapeHTML(activeHanzi.literal)}">
              ${isStrokesOpen ? "Ocultar traços" : "Traços SVG"}
            </button>
            ${activeHanzi.audio_url ? `<button class="mlab-audio-btn" data-action="play-audio" data-audio="${escapeHTML(activeHanzi.audio_url)}" title="Ouvir caractere">${AUDIO_SVG}</button>` : ""}
          </div>
          ${isStrokesOpen ? renderStrokesPanel(activeHanzi.literal, strokeDetail) : ""}
        </div>
      `;
    }

    let wordHTML = "";
    if (word) {
      const wMeta = stateBadgeMeta(word.card_status);
      const showTrad = word.traditional && word.traditional !== word.simplified;
      const syllablesHTML = (word.syllables || []).length
        ? word.syllables.map((s) => `<span class="tone-${s.tone || 5}">${escapeHTML(s.text)}</span>`).join(" ")
        : `<span>${escapeHTML(word.pinyin || "")}</span>`;

      const defs = (word.meanings_en || []).slice(0, 5);
      const lm = word.lex_meta || null;
      const hasAltSense = Boolean(lm && Array.isArray(lm.alt_sense_pt) && lm.alt_sense_pt.length > 0);
      const showingAlt = hasAltSense && state.altSenseActive;
      const activeDefs = showingAlt ? lm.alt_sense_pt : defs;
      const defsHTML = activeDefs.length
        ? `<ul class="mlab-defs${showingAlt ? " is-alt-active" : ""}">${activeDefs.map((d) => `<li>${escapeHTML(d)}</li>`).join("")}</ul>`
        : `<p class="mlab-muted">Sem definições em inglês cadastradas.</p>`;

      const altSenseBtnHTML = hasAltSense
        ? `<button class="mlab-alt-swap-btn${showingAlt ? " is-alt" : ""}" data-action="toggle-alt-sense" type="button" title="Alternar sentido padrão / duplo sentido (Tab ou G)">${showingAlt ? "↺ sentido padrão" : `▸ ${escapeHTML(lm.alt_sense_label || "outro sentido")}`}</button>`
        : "";

      const primaryBadgeHTML = word.primary_badge && !hasAltSense
        ? `<button class="mlab-reg-pill ${escapeHTML(word.primary_badge_class || "reg-default")}" data-action="toggle-reg-info" type="button" title="Ver nota de uso (Tab ou G)">${escapeHTML(word.primary_badge)}</button>`
        : "";

      let regInfoHTML = "";
      if (state.regInfoOpen && (word.primary_badge || word.note_pt || word.ref_standard || (lm && (lm.variants?.length || lm.related?.length)))) {
        const metaBits = [
          lm?.subtag_label ? `Tipo: ${escapeHTML(lm.subtag_label)}` : "",
          lm?.vitality ? `Uso: ${escapeHTML(lm.vitality === "datado" ? "Datado" : lm.vitality === "arcaico" ? "Época" : lm.vitality === "nicho" ? "Nicho" : "Vivo")}` : "",
          lm?.action ? `${escapeHTML(lm.action === "evitar" ? "Evitar falar" : lm.action === "reconhecer" ? "Só reconhecer" : "Vale usar")}` : "",
          lm?.era ? `Era: ${escapeHTML(lm.era)}` : "",
          lm?.origin ? `Origem: ${escapeHTML(lm.origin)}` : "",
        ].filter(Boolean);
        regInfoHTML = `
          <div class="mlab-reg-box">
            ${metaBits.length ? `<div class="mlab-reg-meta">${metaBits.join(" · ")}</div>` : ""}
            ${word.ref_standard ? `<div class="mlab-reg-line">Padrão: <strong>${escapeHTML(word.ref_standard)}</strong></div>` : ""}
            ${word.note_pt ? `<div class="mlab-reg-line">${escapeHTML(word.note_pt)}</div>` : ""}
            ${lm?.variants?.length ? `<div class="mlab-reg-line">Variantes: ${lm.variants.map((x) => escapeHTML(x)).join(" → ")}</div>` : ""}
            ${lm?.related?.length ? `<div class="mlab-reg-line">Relacionados: ${lm.related.map((x) => escapeHTML(x)).join(" · ")}</div>` : ""}
          </div>
        `;
      }

      const gateHTML = word.hanzi_gate_ready
        ? `<span class="mlab-gate ok">✓ Hanzi base dominados</span>`
        : `<span class="mlab-gate pending">Hanzi pendentes: ${escapeHTML((word.missing_hanzi || []).join(" "))}</span>`;

      const hskBadge = word.hsk_level_min
        ? `<span class="mlab-meta-pill">HSK ${word.hsk_level_min === 7 ? "7-9" : word.hsk_level_min}</span>`
        : `<span class="mlab-meta-pill muted">${escapeHTML((word.source || "cedict").toUpperCase())}</span>`;
      const freqBadge = state.settings.showFreqBadge !== false && word.freq_rank
        ? `<span class="mlab-meta-pill">#${word.freq_rank}${word.freq_share_pct ? ` · ${Number(word.freq_share_pct).toFixed(2).replace(".", ",")}%` : ""}</span>`
        : "";

      const altList = (word.alternate_readings || []).slice(0, 2);
      const altHTML = altList.length
        ? `<div class="mlab-alts">${altList.map((a) => `<span>Outras leituras: <b>${escapeHTML(a.pinyin)}</b> — ${escapeHTML((a.meanings_en || []).slice(0, 2).join("; "))}</span>`).join("")}</div>`
        : "";

      wordHTML = `
        <div class="mlab-section">
          <div class="mlab-layer-label">2 · Palavra no Contexto</div>
          <div class="mlab-word-head">
            <div class="mlab-word-forms">
              <span class="mlab-word-simp">${escapeHTML(word.simplified)}</span>
              ${showTrad ? `<span class="mlab-word-trad">[${escapeHTML(word.traditional)}]</span>` : ""}
              <span class="mlab-pinyin-tones">${syllablesHTML}</span>
              ${state.settings.showZhuyin && word.zhuyin ? `<span class="mlab-zhuyin">${escapeHTML(word.zhuyin)}</span>` : ""}
            </div>
            <div class="mlab-word-tools">
              <button class="mlab-audio-btn" data-action="play-audio" data-audio="${escapeHTML(word.audio_url || "")}" data-tts="${escapeHTML(word.simplified)}" title="Ouvir pronúncia (com fallback TTS)">${AUDIO_SVG}</button>
              ${hskBadge}
              ${freqBadge}
            </div>
          </div>
          <div class="mlab-word-status-row">
            <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
              <span class="mlab-badge ${wMeta.cls}">${escapeHTML(wMeta.label)}</span>
              ${primaryBadgeHTML}
              ${altSenseBtnHTML}
            </div>
            ${gateHTML}
          </div>
          ${regInfoHTML}
          ${defsHTML}
          ${altHTML}
        </div>
      `;
    }

    const posChips = posList.length
      ? posList.map((p) => `<span class="mlab-pos-chip">${escapeHTML(p.code)} · ${escapeHTML(p.label_pt)}</span>`).join("")
      : `<span class="mlab-pos-chip muted">Classe inferida pelo contexto</span>`;

    const sentenceText = state.currentAnalyze?.text || "";
    const wordText = word?.simplified || token.text;
    const hasWordCard = word && word.card_status && word.card_status !== "none";

    const s = state.settings || {};
    const showHanzi = s.showLayerHanzi !== false;
    const showWord = s.showLayerWord !== false;
    const showCtx = s.showLayerContext !== false;
    const showTutor = s.showTutorBar !== false;
    const showMine = s.showMiningButtons !== false;
    const lockKey = s.popupLockKey || "Shift";
    const isCompactFollow = s.popupCompactFollow !== false && s.popupMode !== "classic" && !state.isPinned;

    if (isCompactFollow) {
      const targetWord = word || { simplified: token.text, traditional: token.text, pinyin: "", syllables: [], meanings_en: [], card_status: "none", source: "cedict" };
      const wMeta = stateBadgeMeta(targetWord.card_status);
      const showTrad = targetWord.traditional && targetWord.traditional !== targetWord.simplified;
      const syllablesHTML = (targetWord.syllables || []).length
        ? targetWord.syllables.map((sy) => `<span class="tone-${sy.tone || 5}">${escapeHTML(sy.text)}</span>`).join(" ")
        : `<span>${escapeHTML(targetWord.pinyin || "")}</span>`;
      const defs = (targetWord.meanings_en || []).slice(0, 3);
      const defsText = defs.length ? defs.join(" · ") : "Sem definições cadastradas.";
      const metaBits = [
        `<span class="mlab-meta-dot ${wMeta.cls}"></span>${escapeHTML(wMeta.label)}`,
        targetWord.hsk_level_min ? `HSK ${targetWord.hsk_level_min === 7 ? "7-9" : targetWord.hsk_level_min}` : "",
        s.showFreqBadge !== false && targetWord.freq_rank ? `#${targetWord.freq_rank}${targetWord.freq_share_pct ? ` · ${Number(targetWord.freq_share_pct).toFixed(2).replace(".", ",")}%` : ""}` : "",
        !targetWord.hanzi_gate_ready && (targetWord.missing_hanzi || []).length ? `Pend.: ${escapeHTML(targetWord.missing_hanzi.join(" "))}` : "",
      ].filter(Boolean);

      state.cardEl.classList.remove("hidden");
      state.cardEl.classList.add("is-compact");
      applyPopupPreferences();
      state.cardEl.innerHTML = `
        <div class="mlab-header mlab-header-compact">
          <div style="display:flex;align-items:center;gap:6px;min-width:0;">
            <span class="mlab-brand">Mandarim Lab</span>
            <span class="mlab-lock-hint">${escapeHTML(lockKey)} trava</span>
          </div>
          <span class="mlab-compact-top-meta">${escapeHTML((posList[0]?.label_pt || "").split(" ")[0] || "")}</span>
        </div>
        <div class="mlab-compact-body">
          <div class="mlab-word-head">
            <div class="mlab-word-forms">
              <span class="mlab-word-simp">${escapeHTML(targetWord.simplified)}</span>
              ${showTrad ? `<span class="mlab-word-trad">[${escapeHTML(targetWord.traditional)}]</span>` : ""}
              <span class="mlab-pinyin-tones">${syllablesHTML}</span>
              ${s.showZhuyin && targetWord.zhuyin ? `<span class="mlab-zhuyin">${escapeHTML(targetWord.zhuyin)}</span>` : ""}
            </div>
            <span class="mlab-audio-indicator" aria-hidden="true">${AUDIO_SVG}</span>
          </div>
          <div class="mlab-compact-def">${escapeHTML(defsText)}</div>
          <div class="mlab-meta-soft">${metaBits.join(` <span class="mlab-sep">·</span> `)}</div>
          ${hanziList.length ? `<div class="mlab-tiles mlab-tiles-compact">${tilesHTML}</div>` : ""}
          <div class="mlab-compact-hint">Aperte <kbd>${escapeHTML(lockKey)}</kbd> para expandir detalhes, traços, IA e + Card</div>
        </div>
      `;
      return;
    }

    state.cardEl.classList.remove("is-compact");
    const lockHint = state.isPinned
      ? `<span class="mlab-lock-hint is-on">📌 Travado (Esc solta)</span>`
      : s.popupMode !== "classic"
        ? `<span class="mlab-lock-hint">${escapeHTML(lockKey)} trava</span>`
        : "";

    state.cardEl.classList.remove("hidden");
    applyPopupPreferences();
    state.cardEl.innerHTML = `
      <div class="mlab-header">
        <div style="display:flex;align-items:center;gap:6px;min-width:0;">
          <span class="mlab-brand">Mandarim Lab</span>
          ${lockHint}
        </div>
        <div class="mlab-win-btns">
          <button class="mlab-icon-btn ${state.isPinned ? "active" : ""}" data-action="toggle-pin" title="Travar/soltar popup">📌</button>
          <button class="mlab-icon-btn" data-action="close" title="Fechar (Esc)">✕</button>
        </div>
      </div>

      ${showHanzi ? `<div class="mlab-section">
        <div class="mlab-layer-label">1 · Hanzi (Caractere primeiro)</div>
        <div class="mlab-tiles">${tilesHTML}</div>
        ${hanziCardHTML}
      </div>` : ""}

      ${showWord ? wordHTML : ""}

      ${(showCtx || showTutor || showMine) ? `<div class="mlab-section mlab-layer3">
        ${showCtx ? `<div class="mlab-layer-label">3 · Tipo de Palavra &amp; Contexto</div>
        <div class="mlab-pos-row">${posChips}</div>
        <div class="mlab-sentence-preview" title="Clique numa palavra para trocar o foco">${renderInteractiveSentenceHTML(sentenceText, token, state.currentAnalyze?.tokens)}</div>
        <div id="mlab-tr-slot">${renderTranslationHTML(sentenceText)}</div>
        <div id="mlab-example-slot">${renderExampleHTML(wordText)}</div>` : ""}
        ${showTutor ? `<div class="mlab-tutor-strip">
          <button class="mlab-btn mlab-btn-tutor" data-action="toggle-tutor-menu">🤖 Tutor ▾</button>
          <span class="mlab-privacy-tag">🔒 Só esta frase (${Array.from(sentenceText || wordText).length})</span>
        </div>
        ${state.tutorMenuOpen ? renderTutorMenuHTML() : ""}
        <div id="mlab-tutor-slot">${renderTutorResultHTML(sentenceText, wordText)}</div>` : ""}
        ${showMine ? `<div class="mlab-mine-footer">
          <button class="mlab-btn mlab-btn-ghost" data-action="translate-sentence" title="Traduzir frase offline (CTranslate2)">🌐 Traduzir</button>
          ${
            hasWordCard
              ? `<span class="mlab-badge" style="border-color:rgba(34,197,94,0.55); color:#86efac; padding:5px 10px;">✓ Já nos seus cards</span>`
              : `<button class="mlab-btn mlab-btn-vocab" data-action="mine-vocab">＋ Puxar p/ Estudar (${escapeHTML(wordText)})</button>`
          }
        </div>` : ""}
        ${feedbackMsg ? `<div class="mlab-feedback ${feedbackKind}">${escapeHTML(feedbackMsg)}</div>` : ""}
      </div>` : (feedbackMsg ? `<div class="mlab-section"><div class="mlab-feedback ${feedbackKind}">${escapeHTML(feedbackMsg)}</div></div>` : "")}
    `;

    ext.requestExamples?.(wordText);
  }

  function renderStrokesPanel(literal, detail) {
    if (!detail) {
      return `<div class="mlab-strokes-box"><span class="mlab-muted">Carregando traços SVG de ${escapeHTML(literal)}...</span></div>`;
    }
    if (detail.error) {
      return `<div class="mlab-strokes-box"><span class="mlab-muted">${escapeHTML(detail.error)}</span></div>`;
    }

    const strokes = detail.strokes_svg?.strokes || [];
    const svgPaths = strokes
      .map((d, idx) => `<path d="${escapeHTML(d)}" fill="#f8fafc" opacity="${(0.55 + 0.45 * ((idx + 1) / Math.max(1, strokes.length))).toFixed(2)}"></path>`)
      .join("");

    const related = (detail.related_words || []).slice(0, 4);
    const relHTML = related.length
      ? `<div class="mlab-rel-words">${related.map((rw) => `<span class="mlab-rel-chip">${escapeHTML(rw.simplified)} <small>${escapeHTML(rw.pinyin)}</small></span>`).join("")}</div>`
      : "";

    return `
      <div class="mlab-strokes-box">
        ${strokes.length ? `
          <svg class="mlab-hanzi-svg" viewBox="0 0 1024 1024" aria-label="Traços de ${escapeHTML(literal)}">
            <line x1="0" y1="512" x2="1024" y2="512" stroke="#334155" stroke-dasharray="16 16" stroke-width="4" />
            <line x1="512" y1="0" x2="512" y2="1024" stroke="#334155" stroke-dasharray="16 16" stroke-width="4" />
            <g transform="scale(1, -1) translate(0, -900)">${svgPaths}</g>
          </svg>
        ` : `<span class="mlab-muted">Sem vetores SVG para este caractere.</span>`}
        <div class="mlab-strokes-right">
          <div class="mlab-muted">${strokes.length} traços · Palavras HSK com ${escapeHTML(literal)}:</div>
          ${relHTML || `<span class="mlab-muted">Nenhuma palavra HSK vinculada.</span>`}
        </div>
      </div>
    `;
  }

  function highlightWordInSentence(sentence, target) {
    if (!sentence) return "";
    if (!target) return escapeHTML(sentence);
    const idx = sentence.indexOf(target);
    if (idx < 0) return escapeHTML(sentence);
    return (
      escapeHTML(sentence.slice(0, idx)) +
      `<mark class="mlab-mark">${escapeHTML(target)}</mark>` +
      escapeHTML(sentence.slice(idx + target.length))
    );
  }


  function renderInteractiveSentenceHTML(sentence, activeToken, allTokens) {
    if (!Array.isArray(allTokens) || allTokens.length === 0) {
      return highlightWordInSentence(sentence, activeToken?.text || "");
    }
    return allTokens
      .map((t) => {
        if (!t.is_chinese) return escapeHTML(t.text || "");
        const isSel = activeToken && t.start_rune === activeToken.start_rune && t.text === activeToken.text;
        return `<button type="button" class="mlab-ctx-tok ${isSel ? "is-active" : ""}" data-action="select-token" data-cursor="${t.start_rune}">${escapeHTML(t.text)}</button>`;
      })
      .join("");
  }

  function renderTutorMenuHTML() {
    const items = globalThis.MandarimTutorUtils?.LENS_ITEMS || [];
    return `
      <div class="mlab-tutor-menu">
        ${items.map((l) => `<button type="button" class="mlab-tutor-opt" data-action="tutor-lens" data-lens="${escapeHTML(l.id)}"><b>${l.icon} ${escapeHTML(l.label)}</b><small>${escapeHTML(l.desc)}</small></button>`).join("")}
        <div class="mlab-tutor-ask">
          <input type="text" class="mlab-tutor-inp" placeholder="Perguntar sobre este trecho…" />
          <button type="button" class="mlab-btn mlab-btn-tutor" data-action="tutor-ask">➤</button>
        </div>
      </div>`;
  }

  function renderTutorResultHTML(sentenceText, wordText) {
    const key = `${wordText}|${sentenceText}`;
    if (!state.tutorResults.has(key)) return "";
    const res = state.tutorResults.get(key);
    if (!res) return "";
    if (res.loading) {
      return `<div class="mlab-tutor-box"><span class="mlab-muted">Consultando Gemini (${escapeHTML(res.scopeLabel || "só este trecho")})…</span></div>`;
    }
    if (res.error) {
      return `<div class="mlab-feedback err">${escapeHTML(res.error)}</div>`;
    }
    const clean = globalThis.MandarimTutorUtils?.stripExampleBlocks(res.content) || res.content;
    const exs = Array.isArray(res.suggested_examples) ? res.suggested_examples : [];
    const exHTML = exs
      .map((ex, i) => `
        <div class="mlab-tutor-ex" data-ex-idx="${i}">
          <div class="mlab-tutor-ex-zh">${escapeHTML(ex.chinese_text)}</div>
          ${ex.pinyin_text ? `<div class="mlab-tatoeba-py">${escapeHTML(ex.pinyin_text)}</div>` : ""}
          ${ex.translation_pt ? `<div class="mlab-tatoeba-tr">${escapeHTML(ex.translation_pt)}</div>` : ""}
          <button type="button" class="mlab-btn mlab-btn-vocab" style="margin-top:4px;"
            data-action="tutor-save-ex"
            data-target="${escapeHTML(ex.target || wordText)}"
            data-zh="${escapeHTML(ex.chinese_text)}"
            data-py="${escapeHTML(ex.pinyin_text || "")}"
            data-pt="${escapeHTML(ex.translation_pt || "")}"
            data-tid="${escapeHTML(res.thread_id || "")}"
          >＋ Permitir e salvar em ${escapeHTML(ex.target || wordText)}</button>
        </div>`)
      .join("");
    return `
      <div class="mlab-tutor-box">
        <div class="mlab-tatoeba-top">
          <span>🤖 Tutor AI · ${escapeHTML(res.model || "Gemini")}</span>
          <span class="mlab-privacy-tag">🔒 ${escapeHTML(res.scopeLabel || "só este trecho")}</span>
        </div>
        <div class="mlab-tutor-text">${escapeHTML(clean).replace(/\n/g, "<br/>")}</div>
        ${exHTML}
        <div style="margin-top:6px; display:flex; justify-content:flex-end;">
          <button type="button" class="mlab-btn mlab-btn-ghost" data-action="tutor-open-tab" data-tid="${escapeHTML(res.thread_id || "")}">↗ Abrir no Chat Tutor</button>
        </div>
      </div>`;
  }

  function showSelectionPill(text, x, y) {
    ensureShadowPopup();
    const clean = String(text || "").trim();
    if (!clean) {
      hideSelectionPill();
      return;
    }
    state.activeSelectionText = clean;
    const len = Array.from(clean).length;
    state.selPillEl.innerHTML = `
      <button type="button" data-sel-act="pleco">📚 Pleco</button>
      <button type="button" data-sel-act="tutor" data-lens="role_in_sentence">🤖 Analisar (${len})</button>
      <button type="button" data-sel-act="tutor" data-lens="sentence_structure">🧩 Estrutura</button>
      <button type="button" data-sel-act="close">✕</button>
    `;
    state.selPillEl.style.left = `${Math.max(8, Math.min(window.innerWidth - 290, Math.round(x)))}px`;
    state.selPillEl.style.top = `${Math.max(8, Math.round(y - 42))}px`;
    state.selPillEl.classList.remove("hidden");
  }

  function hideSelectionPill() {
    state.selPillEl?.classList.add("hidden");
    state.activeSelectionText = "";
  }

  async function playAudio(audioPath, ttsText = "") {
    try {
      let resp = audioPath ? await ext.sendMsg({ type: "FETCH_AUDIO", path: audioPath }) : { ok: false };
      if ((!resp.ok || !resp.dataUrl) && ttsText) {
        resp = await ext.sendMsg({ type: "FETCH_TTS", text: ttsText });
      }
      if (resp.ok && resp.dataUrl) {
        if (state.activeAudio) state.activeAudio.pause();
        state.activeAudio = new Audio(resp.dataUrl);
        await state.activeAudio.play();
        return;
      }
      if (ttsText && "speechSynthesis" in window) {
        window.speechSynthesis.cancel();
        const ut = new SpeechSynthesisUtterance(ttsText);
        ut.lang = "zh-CN";
        ut.rate = 0.9;
        window.speechSynthesis.speak(ut);
        return;
      }
      renderPopup(resp.error || "Falha ao carregar áudio", "err");
    } catch (err) {
      renderPopup(`Erro de reprodução: ${err.message}`, "err");
    }
  }


  const SHADOW_CSS = `
    :host { all: initial; }
    .hidden { display: none !important; }
    .mlab-popup {
      position: fixed;
      width: var(--mlab-width, 384px);
      max-width: calc(100vw - 20px);
      max-height: calc(100vh - 20px);
      overflow-y: auto;
      background: rgba(15, 23, 42, var(--mlab-opacity, 0.96));
      color: #f8fafc;
      border: 1px solid #334155;
      border-radius: 12px;
      box-shadow: 0 18px 40px rgba(0, 0, 0, 0.55);
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Noto Sans SC", "Microsoft YaHei", sans-serif;
      font-size: calc(13px * var(--mlab-font-scale, 100%) / 100%);
      line-height: 1.45;
      transition: left 0.04s linear, top 0.04s linear;
    }
    .mlab-popup.is-following {
      box-shadow: 0 12px 30px rgba(0, 0, 0, 0.42);
    }
    .mlab-popup.is-locked {
      border-color: rgba(251, 191, 36, 0.72);
    }
    .mlab-popup.theme-paper {
      background: rgba(246, 239, 226, var(--mlab-opacity, 0.97));
      color: #1f1b16;
      border-color: #c8bca8;
    }
    .mlab-popup.theme-paper .mlab-header { background: #ebe1cf; border-color: #c8bca8; }
    .mlab-popup.theme-paper .mlab-hanzi-box { background: #f0e8d8; border-color: #d2c6b2; }
    .mlab-popup.theme-paper .mlab-hanzi-glyph { color: #7c2d12; }
    .mlab-popup.theme-paper .mlab-word-simp { color: #1f1b16; }
    .mlab-popup.theme-paper .mlab-defs { color: #2b241c; }
    .mlab-popup.theme-paper .mlab-compact-def { color: #2b241c; }
    .mlab-popup.theme-paper .mlab-compact-hint { color: #6b5e4c; border-color: #d9cebc; }
    .mlab-popup.theme-paper .mlab-hanzi-tile { background: #efe7d8; border-color: #cbbda6; color: #1f1b16; }
    .mlab-popup.theme-paper .mlab-pinyin-plain { color: #2b241c; }
    .mlab-popup.theme-paper .mlab-audio-btn { background: #efe7d8; border-color: #cbbda6; color: #1f1b16; }
    .mlab-popup.theme-paper .mlab-meta-pill { background: rgba(124, 45, 18, 0.08); border-color: #cbbda6; color: #5c4d3a; }
    .mlab-popup.theme-paper .mlab-section { border-color: #d9cebc; }
    .mlab-popup.is-compact .mlab-header-compact { padding: 6px 11px; }
    .mlab-compact-top-meta { font-size: 10.5px; color: #94a3b8; font-weight: 600; }
    .mlab-compact-body { padding: 9px 12px 10px; display: flex; flex-direction: column; gap: 6px; }
    .mlab-compact-def { font-size: 12.5px; color: #e2e8f0; line-height: 1.38; }
    .mlab-meta-soft { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; font-size: 11px; color: #94a3b8; }
    .mlab-meta-dot { display: inline-block; width: 6px; height: 6px; border-radius: 50%; background: #64748b; margin-right: 2px; }
    .mlab-meta-dot.status-new { background: #60a5fa; }
    .mlab-meta-dot.status-learning { background: #f59e0b; }
    .mlab-meta-dot.status-review { background: #22c55e; }
    .mlab-sep { opacity: 0.55; }
    .mlab-tiles-compact { margin-bottom: 0; gap: 5px; }
    .mlab-tiles-compact .mlab-hanzi-tile { padding: 3px 8px; font-size: 15.5px; }
    .mlab-compact-hint {
      font-size: 10.5px;
      color: #94a3b8;
      border-top: 1px solid rgba(51, 65, 85, 0.55);
      padding-top: 5px;
    }
    .mlab-compact-hint kbd {
      background: rgba(148, 163, 184, 0.16);
      border: 1px solid rgba(148, 163, 184, 0.32);
      border-radius: 4px;
      padding: 0 4px;
      font-size: 10px;
      font-family: inherit;
      font-weight: 700;
      color: #fde68a;
    }
    .mlab-meta-pill {
      font-size: 10px;
      font-weight: 600;
      padding: 1px 6px;
      border-radius: 999px;
      background: rgba(148, 163, 184, 0.1);
      border: 1px solid rgba(148, 163, 184, 0.22);
      color: #cbd5e1;
      font-variant-numeric: tabular-nums;
    }
    .mlab-meta-pill.muted { opacity: 0.78; }
    .mlab-audio-indicator {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      color: #94a3b8;
      padding: 2px;
    }
    .mlab-audio-svg { display: block; }
    .mlab-popup.theme-contrast {
      background: rgba(2, 6, 23, var(--mlab-opacity, 0.99));
      border-color: #60a5fa;
    }
    .mlab-lock-hint {
      font-size: 9.5px;
      font-weight: 700;
      padding: 1px 6px;
      border-radius: 999px;
      background: rgba(148, 163, 184, 0.16);
      color: #cbd5e1;
      border: 1px solid rgba(148, 163, 184, 0.35);
      white-space: nowrap;
    }
    .mlab-lock-hint.is-on {
      background: rgba(251, 191, 36, 0.18);
      color: #fde68a;
      border-color: rgba(251, 191, 36, 0.55);
    }
    .mlab-header {
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 8px 12px;
      background: #1e293b;
      border-bottom: 1px solid #334155;
      border-radius: 12px 12px 0 0;
    }
    .mlab-brand {
      font-weight: 700;
      font-size: 12px;
      letter-spacing: 0.03em;
      color: #fbbf24;
    }
    .mlab-win-btns { display: flex; gap: 4px; }
    .mlab-icon-btn {
      background: transparent;
      border: 1px solid transparent;
      color: #cbd5e1;
      border-radius: 6px;
      padding: 2px 6px;
      cursor: pointer;
      font-size: 12px;
    }
    .mlab-icon-btn:hover, .mlab-icon-btn.active {
      background: #334155;
      color: #ffffff;
      border-color: #475569;
    }
    .mlab-section {
      padding: 10px 12px;
      border-bottom: 1px solid #1e293b;
    }
    .mlab-section:last-child { border-bottom: none; }
    .mlab-layer-label {
      font-size: 10px;
      text-transform: uppercase;
      letter-spacing: 0.08em;
      color: #94a3b8;
      margin-bottom: 6px;
      font-weight: 700;
    }
    .mlab-tiles {
      display: flex;
      flex-wrap: wrap;
      gap: 6px;
      margin-bottom: 8px;
    }
    .mlab-hanzi-tile {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      background: #1e293b;
      border: 1px solid #334155;
      color: #f8fafc;
      border-radius: 8px;
      padding: 4px 10px;
      cursor: pointer;
      font-size: 17px;
      font-weight: 600;
    }
    .mlab-hanzi-tile.is-hovered { border-style: dashed; }
    .mlab-hanzi-tile.is-selected {
      background: #1d4ed8;
      border-color: #60a5fa;
    }
    .mlab-dot {
      width: 7px;
      height: 7px;
      border-radius: 50%;
      background: #64748b;
    }
    .mlab-dot.status-new { background: #60a5fa; }
    .mlab-dot.status-learning { background: #f59e0b; }
    .mlab-dot.status-review { background: #22c55e; }
    .mlab-hanzi-box {
      background: #162033;
      border: 1px solid #27344d;
      border-radius: 8px;
      padding: 8px 10px;
    }
    .mlab-hanzi-main {
      display: flex;
      gap: 10px;
      align-items: flex-start;
    }
    .mlab-hanzi-glyph {
      font-size: 36px;
      line-height: 1.05;
      font-weight: 700;
      color: #fef3c7;
      min-width: 42px;
      text-align: center;
    }
    .mlab-hanzi-info { flex: 1; min-width: 0; }
    .mlab-hanzi-top {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 6px;
    }
    .mlab-pinyin-plain { font-weight: 600; color: #e2e8f0; }
    .mlab-hanzi-meta {
      display: flex;
      flex-wrap: wrap;
      gap: 8px;
      font-size: 11px;
      color: #94a3b8;
      margin-top: 2px;
    }
    .mlab-hsk-mini { color: #fbbf24; font-weight: 600; }
    .mlab-hanzi-def {
      margin-top: 4px;
      font-size: 12px;
      color: #cbd5e1;
    }
    .mlab-conf-box {
      margin-top: 7px;
      padding: 6px 8px;
      border-radius: 6px;
      background: rgba(245, 158, 11, 0.1);
      border: 1px solid rgba(245, 158, 11, 0.35);
      font-size: 11.5px;
      color: #e2e8f0;
    }
    .mlab-conf-title {
      font-weight: 700;
      color: #fde68a;
      margin-bottom: 3px;
      font-size: 11px;
    }
    .mlab-conf-row + .mlab-conf-row {
      margin-top: 4px;
      padding-top: 4px;
      border-top: 1px dashed rgba(245, 158, 11, 0.25);
    }
    .mlab-conf-char { font-size: 15px; color: #fef3c7; }
    .mlab-conf-py { color: #93c5fd; font-weight: 600; }
    .mlab-conf-note { font-size: 10.5px; color: #fcd34d; }
    .mlab-hanzi-actions {
      display: flex;
      flex-wrap: wrap;
      gap: 6px;
      margin-top: 8px;
    }
    .mlab-strokes-box {
      margin-top: 8px;
      padding-top: 8px;
      border-top: 1px solid #27344d;
      display: flex;
      gap: 10px;
      align-items: center;
    }
    .mlab-hanzi-svg {
      width: 82px;
      height: 82px;
      flex-shrink: 0;
      background: #0f172a;
      border: 1px solid #334155;
      border-radius: 6px;
    }
    .mlab-strokes-right { flex: 1; min-width: 0; }
    .mlab-rel-words {
      display: flex;
      flex-wrap: wrap;
      gap: 4px;
      margin-top: 4px;
    }
    .mlab-rel-chip {
      background: #1e293b;
      border: 1px solid #334155;
      border-radius: 6px;
      padding: 2px 6px;
      font-size: 12px;
    }
    .mlab-rel-chip small { color: #94a3b8; margin-left: 3px; }
    .mlab-word-head {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
    }
    .mlab-word-forms {
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      gap: 6px;
    }
    .mlab-word-simp { font-size: 20px; font-weight: 700; color: #ffffff; }
    .mlab-word-trad { font-size: 14px; color: #94a3b8; }
    .mlab-pinyin-tones { font-size: 15px; font-weight: 700; }
    .mlab-zhuyin { font-size: 12px; color: #cbd5e1; }
    .tone-1 { color: #fb7185; }
    .tone-2 { color: #fbbf24; }
    .tone-3 { color: #4ade80; }
    .tone-4 { color: #60a5fa; }
    .tone-5 { color: #94a3b8; }
    .mlab-word-tools { display: flex; align-items: center; gap: 6px; flex-shrink: 0; }
    .mlab-audio-btn {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      background: transparent;
      border: 1px solid rgba(148, 163, 184, 0.32);
      color: #cbd5e1;
      border-radius: 7px;
      padding: 4px 6px;
      cursor: pointer;
    }
    .mlab-audio-btn:hover { background: rgba(148, 163, 184, 0.16); color: #ffffff; }
    .mlab-chip {
      font-size: 10px;
      font-weight: 700;
      padding: 2px 6px;
      border-radius: 999px;
      background: #334155;
      color: #e2e8f0;
    }
    .mlab-chip.hsk { background: #78350f; color: #fde68a; }
    .mlab-word-status-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 6px;
      margin-top: 5px;
    }
    .mlab-badge {
      font-size: 10px;
      font-weight: 700;
      padding: 2px 7px;
      border-radius: 999px;
      background: #334155;
      color: #cbd5e1;
    }
    .mlab-badge.status-new { background: rgba(59, 130, 246, 0.22); color: #93c5fd; }
    .mlab-badge.status-learning { background: rgba(245, 158, 11, 0.22); color: #fcd34d; }
    .mlab-badge.status-review { background: rgba(34, 197, 94, 0.22); color: #86efac; }
    .mlab-gate { font-size: 11px; }
    .mlab-gate.ok { color: #4ade80; }
    .mlab-gate.pending { color: #fbbf24; }
    .mlab-defs {
      margin: 6px 0 0 16px;
      padding: 0;
      color: #e2e8f0;
    }
    .mlab-defs li { margin-bottom: 2px; }
    .mlab-defs.is-alt-active {
      margin-top: 6px;
      padding: 6px 8px 6px 22px;
      border-radius: 7px;
      background: rgba(251, 191, 36, 0.1);
      border: 1px solid rgba(251, 191, 36, 0.45);
      color: #fef3c7;
    }
    .mlab-alt-swap-btn {
      border: 1px solid rgba(251, 191, 36, 0.55);
      background: rgba(251, 191, 36, 0.12);
      color: #fde68a;
      border-radius: 999px;
      padding: 1px 8px;
      font-size: 10.5px;
      font-weight: 700;
      cursor: pointer;
    }
    .mlab-alt-swap-btn:hover { background: rgba(251, 191, 36, 0.24); }
    .mlab-alt-swap-btn.is-alt {
      border-color: rgba(96, 165, 250, 0.65);
      background: rgba(59, 130, 246, 0.18);
      color: #dbeafe;
    }
    .mlab-reg-pill {
      border: 1px solid rgba(148, 163, 184, 0.4);
      background: rgba(148, 163, 184, 0.1);
      color: #cbd5e1;
      border-radius: 999px;
      padding: 1px 7px;
      font-size: 10px;
      font-weight: 700;
      cursor: pointer;
    }
    .mlab-reg-pill.reg-vulgar { border-color: rgba(244, 63, 94, 0.55); color: #fda4af; background: rgba(244, 63, 94, 0.14); }
    .mlab-reg-pill.reg-internet { border-color: rgba(56, 189, 248, 0.55); color: #bae6fd; background: rgba(56, 189, 248, 0.14); }
    .mlab-reg-pill.reg-slang { border-color: rgba(251, 191, 36, 0.55); color: #fde68a; background: rgba(251, 191, 36, 0.12); }
    .mlab-reg-pill.reg-archaic { border-color: rgba(192, 132, 252, 0.55); color: #e9d5ff; background: rgba(192, 132, 252, 0.14); }
    .mlab-reg-pill.reg-typo { border-color: rgba(45, 212, 191, 0.55); color: #99f6e4; background: rgba(45, 212, 191, 0.12); }
    .mlab-reg-pill.reg-dated { border-color: rgba(148, 163, 184, 0.5); color: #cbd5e1; background: rgba(71, 85, 105, 0.28); }
    .mlab-reg-box {
      margin-top: 6px;
      padding: 6px 8px;
      border-radius: 7px;
      background: rgba(15, 23, 42, 0.85);
      border: 1px solid rgba(148, 163, 184, 0.28);
      font-size: 11px;
      color: #cbd5e1;
      display: grid;
      gap: 3px;
    }
    .mlab-reg-meta { color: #94a3b8; font-weight: 600; }
    .mlab-reg-line strong { color: #93c5fd; }
    .mlab-alts {
      margin-top: 6px;
      font-size: 11px;
      color: #94a3b8;
      display: flex;
      flex-direction: column;
      gap: 2px;
    }
    .mlab-pos-row {
      display: flex;
      flex-wrap: wrap;
      gap: 6px;
      margin-bottom: 7px;
    }
    .mlab-pos-chip {
      background: #1e293b;
      border: 1px solid #475569;
      color: #fde68a;
      border-radius: 6px;
      padding: 2px 8px;
      font-size: 11px;
      font-weight: 600;
    }
    .mlab-pos-chip.muted { color: #94a3b8; }
    .mlab-sentence-preview {
      background: #020617;
      border: 1px solid #1e293b;
      border-radius: 6px;
      padding: 6px 8px;
      font-size: 12px;
      color: #cbd5e1;
      max-height: 54px;
      overflow: hidden;
    }
    .mlab-tatoeba-box {
      margin-top: 7px;
      padding: 6px 8px;
      background: #162033;
      border: 1px solid #27344d;
      border-radius: 6px;
      font-size: 11.5px;
    }
    .mlab-tatoeba-top {
      display: flex;
      justify-content: space-between;
      align-items: center;
      font-size: 10px;
      color: #94a3b8;
      text-transform: uppercase;
      font-weight: 700;
      margin-bottom: 2px;
    }
    .mlab-tatoeba-badge {
      background: rgba(34, 197, 94, 0.2);
      color: #86efac;
      padding: 1px 5px;
      border-radius: 4px;
    }
    .mlab-tatoeba-zh { font-size: 13px; color: #f8fafc; font-weight: 600; }
    .mlab-tatoeba-py { font-size: 11px; color: #93c5fd; }
    .mlab-tatoeba-tr { font-size: 11.5px; color: #cbd5e1; margin-top: 2px; }
    .mlab-mark {
      background: rgba(251, 191, 36, 0.25);
      color: #fef3c7;
      border-radius: 3px;
      padding: 0 2px;
    }
    .mlab-mine-footer { margin-top: 8px; display: flex; gap: 6px; }
    .mlab-btn {
      border: none;
      border-radius: 7px;
      padding: 6px 10px;
      font-size: 12px;
      font-weight: 600;
      cursor: pointer;
    }
    .mlab-btn:disabled { opacity: 0.6; cursor: wait; }
    .mlab-btn-hanzi { background: #2563eb; color: #ffffff; }
    .mlab-btn-hanzi:hover { background: #1d4ed8; }
    .mlab-btn-hanzi.is-done { background: #14532d; color: #bbf7d0; }
    .mlab-btn-vocab { width: 100%; background: #be123c; color: #ffffff; }
    .mlab-btn-vocab:hover { background: #9f1239; }
    .mlab-btn-vocab.is-done { background: #14532d; color: #bbf7d0; }
    .mlab-btn-ghost {
      background: transparent;
      border: 1px solid #475569;
      color: #e2e8f0;
    }
    .mlab-btn-ghost:hover { background: #334155; }
    .mlab-feedback {
      margin-top: 6px;
      font-size: 11px;
      font-weight: 600;
      padding: 4px 8px;
      border-radius: 6px;
    }
    .mlab-feedback.ok { background: rgba(34, 197, 94, 0.16); color: #86efac; }
    .mlab-feedback.err { background: rgba(239, 68, 68, 0.18); color: #fca5a5; }
    .mlab-error { padding: 12px; color: #fca5a5; }
    .mlab-error p { margin: 4px 0; color: #e2e8f0; }
    .mlab-muted { color: #94a3b8; font-size: 11px; }

    /* Floating X-Ray Legend Pill */
    .mlab-legend {
      position: fixed;
      right: 14px;
      bottom: 14px;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      font-size: 11px;
      color: #f8fafc;
    }
    .mlab-leg-mini {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      background: rgba(15, 23, 42, 0.92);
      border: 1px solid #334155;
      color: #fde68a;
      border-radius: 999px;
      padding: 5px 11px;
      font-size: 11px;
      font-weight: 700;
      cursor: pointer;
      box-shadow: 0 8px 20px rgba(0, 0, 0, 0.4);
    }
    .mlab-leg-pct {
      color: #86efac;
      font-weight: 700;
    }
    .mlab-leg-box {
      background: rgba(15, 23, 42, 0.94);
      border: 1px solid #334155;
      border-radius: 10px;
      padding: 7px 9px;
      box-shadow: 0 10px 26px rgba(0, 0, 0, 0.48);
      max-width: 340px;
    }
    .mlab-leg-top {
      display: flex;
      justify-content: space-between;
      align-items: center;
      gap: 8px;
      margin-bottom: 5px;
    }
    .mlab-leg-modes {
      display: flex;
      gap: 4px;
    }
    .mlab-lmode {
      background: #1e293b;
      border: 1px solid #334155;
      color: #cbd5e1;
      border-radius: 6px;
      padding: 2px 7px;
      font-size: 10.5px;
      font-weight: 700;
      cursor: pointer;
    }
    .mlab-lmode:hover { background: #334155; }
    .mlab-lmode.active {
      background: #1d4ed8;
      border-color: #60a5fa;
      color: #ffffff;
    }
    .mlab-leg-chips {
      display: flex;
      flex-wrap: wrap;
      gap: 6px;
    }
    .mlab-lchip {
      display: inline-flex;
      align-items: center;
      gap: 4px;
      font-size: 10px;
      color: #cbd5e1;
    }
    .mlab-lchip i {
      display: inline-block;
      width: 8px;
      height: 8px;
      border-radius: 2px;
    }
    .mlab-ctx-tok {
      background: #1e293b;
      border: 1px solid #334155;
      color: #f8fafc;
      border-radius: 5px;
      padding: 1px 5px;
      margin: 1px;
      font: inherit;
      cursor: pointer;
    }
    .mlab-ctx-tok.is-active {
      border-color: #fbbf24;
      color: #fbbf24;
      background: rgba(251, 191, 36, 0.14);
    }
    .mlab-tutor-strip {
      display: flex;
      align-items: center;
      gap: 6px;
      margin-top: 8px;
      flex-wrap: wrap;
    }
    .mlab-btn-ghost.is-done { border-color: rgba(34, 197, 94, 0.5); color: #86efac; }
    .mlab-btn-tutor {
      background: transparent;
      color: #93c5fd;
      border: 1px solid rgba(96, 165, 250, 0.45);
    }
    .mlab-btn-tutor:hover { background: rgba(59, 130, 246, 0.16); color: #dbeafe; }
    .mlab-privacy-tag {
      font-size: 10px;
      font-weight: 700;
      color: #86efac;
      background: rgba(34, 197, 94, 0.12);
      border: 1px solid rgba(34, 197, 94, 0.35);
      border-radius: 999px;
      padding: 2px 7px;
    }
    .mlab-tutor-menu {
      margin-top: 6px;
      padding: 6px;
      border-radius: 9px;
      background: #0b1120;
      border: 1px solid #334155;
      display: flex;
      flex-direction: column;
      gap: 4px;
    }
    .mlab-tutor-opt {
      text-align: left;
      background: #162033;
      border: 1px solid #263554;
      color: #f8fafc;
      border-radius: 7px;
      padding: 5px 8px;
      cursor: pointer;
      font-size: 11.5px;
    }
    .mlab-tutor-opt:hover { border-color: #60a5fa; }
    .mlab-tutor-opt small { display: block; color: #94a3b8; font-size: 10px; }
    .mlab-tutor-ask { display: flex; gap: 4px; margin-top: 2px; }
    .mlab-tutor-inp {
      flex: 1;
      background: #162033;
      border: 1px solid #334155;
      color: #f8fafc;
      border-radius: 6px;
      padding: 4px 7px;
      font-size: 11.5px;
    }
    .mlab-tutor-box {
      margin-top: 8px;
      padding: 8px 9px;
      border-radius: 9px;
      background: rgba(11, 17, 32, 0.92);
      border: 1px solid rgba(96, 165, 250, 0.45);
    }
    .mlab-tutor-text {
      font-size: 12px;
      line-height: 1.5;
      color: #e2e8f0;
      margin-top: 4px;
    }
    .mlab-tutor-ex {
      margin-top: 6px;
      padding: 6px 8px;
      border-radius: 7px;
      background: #111a2e;
      border: 1px solid #263554;
    }
    .mlab-tutor-ex-zh { font-size: 13.5px; font-weight: 700; color: #fef3c7; }
    .mlab-sel-pill {
      position: fixed;
      display: inline-flex;
      gap: 4px;
      padding: 5px 6px;
      border-radius: 999px;
      background: rgba(15, 23, 42, 0.96);
      border: 1px solid #60a5fa;
      box-shadow: 0 12px 30px rgba(0, 0, 0, 0.6);
    }
    .mlab-sel-pill button {
      border: 1px solid #334155;
      background: #1e293b;
      color: #f8fafc;
      border-radius: 999px;
      padding: 3px 8px;
      font-size: 11px;
      font-weight: 700;
      cursor: pointer;
    }
    .mlab-sel-pill button:hover { border-color: #fbbf24; color: #fbbf24; }
  `;

  ext.popup = {
    ROOT_ID,
    ensureShadowPopup,
    scheduleHide,
    hidePopup,
    positionPopup,
    renderError,
    renderExampleHTML,
    renderPopup,
    showSelectionPill,
    hideSelectionPill,
    playAudio,
    isOpen: () => Boolean(state.cardEl && !state.cardEl.classList.contains("hidden")),
    updateTutorSlot: (sentenceText, wordText) => {
      if (!state.shadowRoot || !state.cardEl || state.cardEl.classList.contains("hidden")) return;
      const slot = state.shadowRoot.getElementById("mlab-tutor-slot");
      if (slot) slot.innerHTML = renderTutorResultHTML(sentenceText, wordText);
    },
    updateExampleSlot: (wordText) => {
      if (!state.shadowRoot || !state.cardEl || state.cardEl.classList.contains("hidden")) return;
      const curWord = state.currentAnalyze?.active_token?.word?.simplified || state.currentAnalyze?.active_token?.text || "";
      if (curWord !== wordText) return;
      const slot = state.shadowRoot.getElementById("mlab-example-slot");
      if (slot) slot.innerHTML = renderExampleHTML(wordText);
    },
    updateTranslationSlot: (sentenceText) => {
      if (!state.shadowRoot || !state.cardEl || state.cardEl.classList.contains("hidden")) return;
      if ((state.currentAnalyze?.text || "") !== sentenceText) return;
      const slot = state.shadowRoot.getElementById("mlab-tr-slot");
      if (slot) slot.innerHTML = renderTranslationHTML(sentenceText);
    },
  };
})();
