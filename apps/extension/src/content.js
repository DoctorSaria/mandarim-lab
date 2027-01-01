(function () {
  "use strict";

  const {
    isHanziChar,
    extractSentenceContext,
  } = globalThis.MandarimTextUtils;

  const ext = globalThis.MandarimLabExt;
  const state = ext.state;
  const ROOT_ID = ext.popup.ROOT_ID;
  const CJK_REGEX = /[\u3400-\u9fff]/;
  const BLOCK_TAGS = new Set([
    "P", "DIV", "LI", "TD", "TH", "H1", "H2", "H3", "H4", "H5", "H6",
    "BLOCKQUOTE", "ARTICLE", "SECTION", "MAIN", "HEADER", "FOOTER", "PRE", "DD", "DT",
  ]);
  const SKIP_TAGS = new Set([
    "SCRIPT", "STYLE", "NOSCRIPT", "TEXTAREA", "INPUT", "SELECT", "OPTION", "SVG", "CODE", "PRE",
  ]);

  let hoverTimer = null;
  let lastClientX = 0;
  let lastClientY = 0;
  let mutationTimer = null;

  function sendMsg(payload) {
    return new Promise((resolve) => {
      try {
        chrome.runtime.sendMessage(payload, (resp) => {
          if (chrome.runtime.lastError) {
            resolve({ ok: false, error: chrome.runtime.lastError.message });
            return;
          }
          resolve(resp || { ok: false, error: "Sem resposta do background" });
        });
      } catch (err) {
        resolve({ ok: false, error: err?.message || String(err) });
      }
    });
  }

  ext.sendMsg = sendMsg;

  function getCaretTextPoint(x, y) {
    let node = null;
    let offset = 0;

    if (document.caretPositionFromPoint) {
      const pos = document.caretPositionFromPoint(x, y);
      if (pos) {
        node = pos.offsetNode;
        offset = pos.offset;
      }
    } else if (document.caretRangeFromPoint) {
      const range = document.caretRangeFromPoint(x, y);
      if (range) {
        node = range.startContainer;
        offset = range.startOffset;
      }
    }

    if (!node || node.nodeType !== Node.TEXT_NODE) return null;
    const data = node.data || "";
    if (!data.trim()) return null;

    let charOffset = offset;
    if (charOffset >= data.length) {
      charOffset = data.length - 1;
    }
    if (charOffset < 0) return null;

    const code = data.charCodeAt(charOffset);
    if (code >= 0xdc00 && code <= 0xdfff && charOffset > 0) {
      charOffset--;
    }

    const cp = data.codePointAt(charOffset);
    if (cp === undefined) return null;
    const ch = String.fromCodePoint(cp);
    if (!isHanziChar(ch)) return null;

    const charRange = document.createRange();
    const charLen = cp > 0xffff ? 2 : 1;
    charRange.setStart(node, charOffset);
    charRange.setEnd(node, Math.min(data.length, charOffset + charLen));
    const rect = charRange.getBoundingClientRect();
    const tol = 10;
    if (
      x < rect.left - tol ||
      x > rect.right + tol ||
      y < rect.top - tol ||
      y > rect.bottom + tol
    ) {
      return null;
    }

    return { node, charOffset, ch };
  }

  function collectContextFromNode(targetNode, targetOffset) {
    let container = targetNode.parentElement;
    while (
      container &&
      container.parentElement &&
      (container.classList.contains("mlab-xr") || !BLOCK_TAGS.has(container.tagName))
    ) {
      if (!container.classList.contains("mlab-xr") && (container.textContent || "").length > 260) {
        break;
      }
      container = container.parentElement;
    }
    if (!container) {
      return extractSentenceContext(targetNode.data, targetOffset);
    }

    const walker = document.createTreeWalker(container, NodeFilter.SHOW_TEXT, {
      acceptNode(n) {
        const p = n.parentElement;
        if (!p || SKIP_TAGS.has(p.tagName) || p.closest(`#${ROOT_ID}`)) {
          return NodeFilter.FILTER_REJECT;
        }
        return NodeFilter.FILTER_ACCEPT;
      },
    });

    let fullText = "";
    let globalOffset = -1;
    let cur;
    while ((cur = walker.nextNode())) {
      if (cur === targetNode) {
        globalOffset = fullText.length + targetOffset;
      }
      fullText += cur.data;
      if (fullText.length > 2000 && globalOffset >= 0) break;
    }

    if (globalOffset < 0) {
      return extractSentenceContext(targetNode.data, targetOffset);
    }
    return extractSentenceContext(fullText, globalOffset);
  }

  function isDomainIgnored() {
    const raw = String(state.settings?.ignoredDomains || "").trim();
    if (!raw) return false;
    const host = (location.hostname || "").toLowerCase();
    return raw
      .split(/[\n,;]+/)
      .map((s) => s.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/\/.*$/, ""))
      .filter(Boolean)
      .some((d) => host === d || host.endsWith("." + d));
  }

  async function onMouseMove(e) {
    lastClientX = e.clientX;
    lastClientY = e.clientY;

    if (!state.settings.enabled || state.tabPaused || state.isPinned) return;
    if (state.settings.requireShift && !e.shiftKey) return;

    const isFollow = state.settings.popupMode !== "classic";
    const target = e.target;
    if (!isFollow && target && target.closest && target.closest(`#${ROOT_ID}`)) {
      return;
    }

    if (isFollow && state.cardEl && !state.cardEl.classList.contains("hidden")) {
      ext.popup.positionPopup(lastClientX, lastClientY);
    }

    const delay = Math.max(20, Math.min(350, Number(state.settings.hoverDelayMs) || 45));
    clearTimeout(hoverTimer);
    hoverTimer = setTimeout(async () => {
      const hit = getCaretTextPoint(lastClientX, lastClientY);
      if (!hit) {
        if (!state.isMouseOverPopup) ext.popup.scheduleHide(isFollow ? 140 : 200);
        return;
      }

      clearTimeout(state.hideTimer);
      const { sentence, cursorRune } = collectContextFromNode(hit.node, hit.charOffset);
      if (!sentence) return;

      const qKey = `${cursorRune}|${sentence}`;
      if (qKey === state.lastQueryKey && state.cardEl && !state.cardEl.classList.contains("hidden")) {
        if (isFollow) ext.popup.positionPopup(lastClientX, lastClientY);
        return;
      }
      state.lastQueryKey = qKey;

      const resp = await sendMsg({ type: "ANALYZE", text: sentence, cursor: cursorRune });
      if (!resp.ok) {
        ext.popup.renderError(resp.error || "Falha ao consultar API local");
        ext.popup.positionPopup(lastClientX, lastClientY);
        return;
      }

      state.currentAnalyze = resp.data;
      state.altSenseActive = false;
      state.regInfoOpen = false;
      state.expandedStrokesChar = "";
      state.selectedHanziIndex = findHoveredHanziIndex(state.currentAnalyze?.active_token);
      ext.popup.renderPopup();
      ext.popup.positionPopup(lastClientX, lastClientY);
    }, delay);
  }

  function findHoveredHanziIndex(token) {
    if (!token || !Array.isArray(token.hanzi) || token.hanzi.length === 0) return 0;
    const idx = token.hanzi.findIndex((h) => h.is_hovered);
    return idx >= 0 ? idx : 0;
  }

  async function requestExamplesForPopup(wordText) {
    if (!wordText || state.popupExamplesMap.has(wordText)) return;
    state.popupExamplesMap.set(wordText, []); // in-flight guard
    const resp = await sendMsg({ type: "GET_EXAMPLES", text: wordText });
    if (resp.ok && Array.isArray(resp.data?.examples)) {
      state.popupExamplesMap.set(wordText, resp.data.examples);
    }
    ext.popup.updateExampleSlot(wordText);
  }

  async function handlePopupClick(e) {
    const btn = e.target.closest("[data-action]");
    if (!btn) return;
    e.preventDefault();
    e.stopPropagation();

    const action = btn.dataset.action;
    if (action === "close") {
      ext.popup.hidePopup();
      return;
    }
    if (action === "toggle-pin") {
      state.isPinned = !state.isPinned;
      ext.popup.renderPopup();
      return;
    }
    if (action === "toggle-alt-sense") {
      state.altSenseActive = !state.altSenseActive;
      ext.popup.renderPopup();
      ext.popup.positionPopup(lastClientX, lastClientY);
      return;
    }
    if (action === "toggle-reg-info") {
      state.regInfoOpen = !state.regInfoOpen;
      ext.popup.renderPopup();
      ext.popup.positionPopup(lastClientX, lastClientY);
      return;
    }
    if (action === "select-hanzi") {
      state.selectedHanziIndex = Number(btn.dataset.idx) || 0;
      state.expandedStrokesChar = "";
      ext.popup.renderPopup();
      return;
    }
    if (action === "play-audio") {
      await ext.popup.playAudio(btn.dataset.audio || "", btn.dataset.tts || "");
      return;
    }
    if (action === "select-token") {
      const sentence = state.currentAnalyze?.text || "";
      const cursor = Number(btn.dataset.cursor);
      if (!sentence || !Number.isInteger(cursor)) return;
      state.isPinned = true;
      state.tutorMenuOpen = false;
      const resp = await sendMsg({ type: "ANALYZE", text: sentence, cursor });
      if (resp.ok && resp.data) {
        state.currentAnalyze = resp.data;
        state.altSenseActive = false;
        state.regInfoOpen = false;
        state.selectedHanziIndex = findHoveredHanziIndex(resp.data.active_token);
        state.expandedStrokesChar = "";
        ext.popup.renderPopup();
      }
      return;
    }
    if (action === "toggle-tutor-menu") {
      state.isPinned = true;
      state.tutorMenuOpen = !state.tutorMenuOpen;
      ext.popup.renderPopup();
      return;
    }
    if (action === "tutor-lens" || action === "tutor-ask") {
      const token = state.currentAnalyze?.active_token;
      const sentence = (state.currentAnalyze?.text || "").trim();
      const word = token?.word?.simplified || token?.text || "";
      const hanzi = token?.hanzi?.[state.selectedHanziIndex]?.literal || "";
      const lens = action === "tutor-ask" ? "free_question" : (btn.dataset.lens || "role_in_sentence");
      const question = action === "tutor-ask"
        ? (state.shadowRoot?.querySelector(".mlab-tutor-inp")?.value || "").trim()
        : "";
      if (action === "tutor-ask" && !question) return;
      state.isPinned = true;
      state.tutorMenuOpen = false;
      const scopeLabel = globalThis.MandarimTutorUtils?.formatScopeLabel(sentence || word, "sentence") || `só esta frase`;
      const key = `${word}|${sentence}`;
      state.tutorResults.set(key, { loading: true, scopeLabel });
      ext.popup.renderPopup();
      const resp = await sendMsg({
        type: "TUTOR_ANALYZE",
        lens,
        sentence,
        word,
        hanzi,
        question,
        scopeLabel,
        sourceLabel: document.title || location.hostname || "Extensão",
      });
      if (resp.ok && resp.data) {
        state.tutorResults.set(key, { ...resp.data, scopeLabel: resp.data.scope_label || scopeLabel });
      } else {
        state.tutorResults.set(key, { error: resp.error || "Falha ao consultar Tutor AI", scopeLabel });
      }
      ext.popup.updateTutorSlot(sentence, word);
      return;
    }
    if (action === "tutor-save-ex") {
      btn.disabled = true;
      const resp = await sendMsg({
        type: "TUTOR_SAVE_EXAMPLE",
        payload: {
          target_word: btn.dataset.target || "",
          chinese_text: btn.dataset.zh || "",
          pinyin_text: btn.dataset.py || "",
          translation_pt: btn.dataset.pt || "",
          thread_id: btn.dataset.tid || "",
        },
      });
      btn.textContent = resp.ok ? `✓ Salvo em ${btn.dataset.target}` : `Erro: ${resp.error}`;
      state.popupExamplesMap.clear();
      return;
    }
    if (action === "delete-word-example") {
      btn.disabled = true;
      const resp = await sendMsg({ type: "TUTOR_DELETE_EXAMPLE", id: btn.dataset.exId });
      if (resp.ok) {
        state.popupExamplesMap.clear();
        ext.requestExamples?.(state.currentAnalyze?.active_token?.word?.simplified || state.currentAnalyze?.active_token?.text || "");
      }
      return;
    }
    if (action === "tutor-open-tab") {
      await sendMsg({ type: "OPEN_TUTOR_TAB", thread_id: btn.dataset.tid || "" });
      return;
    }
    if (action === "translate-sentence") {
      const sentence = (state.currentAnalyze?.text || "").trim();
      if (!sentence) return;
      state.sentenceTranslations.set(sentence, { loading: true });
      ext.popup.updateTranslationSlot(sentence);
      const resp = await sendMsg({ type: "TRANSLATE", text: sentence, from_lang: "zh", to_lang: "en" });
      if (resp.ok && resp.data) {
        state.sentenceTranslations.set(sentence, resp.data);
      } else {
        state.sentenceTranslations.set(sentence, { error: resp.error || "Tradutor offline" });
      }
      ext.popup.updateTranslationSlot(sentence);
      return;
    }
    if (action === "toggle-strokes") {
      const lit = btn.dataset.lit;
      if (!lit) return;
      if (state.expandedStrokesChar === lit) {
        state.expandedStrokesChar = "";
        ext.popup.renderPopup();
        return;
      }
      state.expandedStrokesChar = lit;
      ext.popup.renderPopup();
      if (!state.strokeCache.has(lit)) {
        const resp = await sendMsg({ type: "HANZI_DETAIL", char: lit });
        if (resp.ok) {
          state.strokeCache.set(lit, resp.data);
        } else {
          state.strokeCache.set(lit, { error: resp.error || "Erro ao carregar traços" });
        }
        ext.popup.renderPopup();
      }
      return;
    }
    if (action === "mine-hanzi") {
      const lit = btn.dataset.lit;
      if (!lit) return;
      btn.disabled = true;
      btn.textContent = "Salvando...";
      const resp = await sendMsg({
        type: "MINE_HANZI",
        payload: {
          literal: lit,
          sentence_text: state.currentAnalyze?.text || "",
          source_type: "web_extension",
          source_title: document.title || "",
          source_url: location.href || "",
        },
      });
      if (!resp.ok) {
        ext.popup.renderPopup(`Erro: ${resp.error}`, "err");
        return;
      }
      const token = state.currentAnalyze?.active_token;
      if (token && Array.isArray(token.hanzi)) {
        for (const h of token.hanzi) {
          if (h.literal === lit && h.card_status === "none") {
            h.card_status = "new";
          }
        }
      }
      state.popupExamplesMap.clear();
      ext.popup.renderPopup(`Hanzi ${lit} adicionado ao SRS!`, "ok");
      if (state.settings.xrayMode !== "off") ext.xray.applyPageXRay(true);
      return;
    }
    if (action === "mine-vocab") {
      const token = state.currentAnalyze?.active_token;
      const word = token?.word;
      const simplified = word?.simplified || token?.text;
      if (!simplified) return;

      btn.disabled = true;
      btn.textContent = "Salvando...";
      const posCodes = (token?.pos || []).map((p) => p.code);
      const resp = await sendMsg({
        type: "MINE_VOCAB",
        payload: {
          simplified,
          traditional: word?.traditional || simplified,
          pinyin: word?.pinyin || "",
          pos_tags: posCodes,
          meanings_en: word?.meanings_en || [],
          sentence_text: state.currentAnalyze?.text || "",
          target_pos: posCodes.join("、"),
          source_type: "web_extension",
          source_title: document.title || "",
          source_url: location.href || "",
        },
      });
      if (!resp.ok) {
        ext.popup.renderPopup(`Erro: ${resp.error}`, "err");
        return;
      }
      if (word) {
        word.card_status = word.card_status === "none" ? "new" : word.card_status;
      }
      const queued = resp.data?.enqueued_hanzi || [];
      if (token && Array.isArray(token.hanzi)) {
        for (const h of token.hanzi) {
          if (queued.includes(h.literal) && h.card_status === "none") {
            h.card_status = "new";
          }
        }
      }
      state.popupExamplesMap.clear();
      const extra = queued.length ? ` (+ Hanzi na fila: ${queued.join(" ")})` : "";
      ext.popup.renderPopup(`Palavra "${simplified}" + frase salvas!${extra}`, "ok");
      if (state.settings.xrayMode !== "off") ext.xray.applyPageXRay(true);
    }
  }

  ext.requestExamples = requestExamplesForPopup;
  ext.onPopupClick = handlePopupClick;
  ext.onSelectionPillClick = async (e) => {
    const btn = e.target.closest("[data-sel-act]");
    if (!btn) return;
    e.preventDefault();
    e.stopPropagation();
    const act = btn.dataset.selAct;
    const selected = state.activeSelectionText;
    ext.popup.hideSelectionPill();
    if (act === "close" || !selected) return;
    const rect = btn.getBoundingClientRect();
    state.isPinned = true;
    const resp = await sendMsg({ type: "ANALYZE", text: selected, cursor: 0 });
    if (resp.ok && resp.data) {
      state.currentAnalyze = resp.data;
      state.selectedHanziIndex = findHoveredHanziIndex(resp.data.active_token);
      state.expandedStrokesChar = "";
      ext.popup.renderPopup();
      ext.popup.positionPopup(rect.left, rect.bottom + 8);
      if (act === "tutor") {
        const word = resp.data.active_token?.word?.simplified || resp.data.active_token?.text || "";
        const scopeLabel = globalThis.MandarimTutorUtils?.formatScopeLabel(selected, "selection") || "só sua seleção";
        const key = `${word}|${selected}`;
        state.tutorResults.set(key, { loading: true, scopeLabel });
        ext.popup.renderPopup();
        const tResp = await sendMsg({
          type: "TUTOR_ANALYZE",
          lens: btn.dataset.lens || "role_in_sentence",
          sentence: selected,
          word,
          scopeLabel,
          sourceLabel: document.title || location.hostname || "Seleção",
        });
        state.tutorResults.set(key, tResp.ok && tResp.data ? { ...tResp.data, scopeLabel } : { error: tResp.error || "Erro", scopeLabel });
        ext.popup.updateTutorSlot(selected, word);
      }
    }
  };

  // Incremental observer for dynamically loaded content (SPAs, infinite scroll)
  const observer = new MutationObserver((mutations) => {
    if (ext.xray.isApplying() || !state.settings.enabled || state.settings.xrayMode === "off" || ext.xray.isOwnSRSInterface()) return;
    let hasNewCJK = false;
    for (const m of mutations) {
      if (m.target?.closest?.(`#${ROOT_ID}`)) continue;
      for (const node of m.addedNodes) {
        if (node.nodeType === Node.ELEMENT_NODE) {
          if (node.id === ROOT_ID || node.classList?.contains("mlab-xr")) continue;
          if (CJK_REGEX.test(node.textContent || "")) {
            hasNewCJK = true;
            break;
          }
        } else if (node.nodeType === Node.TEXT_NODE && CJK_REGEX.test(node.data || "")) {
          hasNewCJK = true;
          break;
        }
      }
      if (hasNewCJK) break;
    }
    if (hasNewCJK) {
      clearTimeout(mutationTimer);
      mutationTimer = setTimeout(() => {
        if (state.settings.enabled && state.settings.xrayMode !== "off" && document.body) {
          ext.xray.colorizeCJKNodes(document.body, ext.xray.currentVersion());
        }
      }, 650);
    }
  });

  // ============================================================================
  // Initialization & Event Listeners
  // ============================================================================

  let lastXrayActiveMode = "grammar";
  let toastEl = null;
  let toastTimer = null;

  function showTabToast(text) {
    try {
      if (!toastEl || !toastEl.isConnected) {
        toastEl = document.createElement("div");
        toastEl.id = "mlab-tab-toast";
        toastEl.style.cssText = [
          "position:fixed",
          "top:16px",
          "right:16px",
          "z-index:2147483647",
          "background:rgba(15,23,42,0.95)",
          "border:1px solid rgba(251,191,36,0.55)",
          "color:#fef3c7",
          "padding:7px 12px",
          "border-radius:999px",
          "font:600 12px/1.2 -apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif",
          "box-shadow:0 8px 24px rgba(0,0,0,0.45)",
          "pointer-events:none",
          "transition:opacity 0.2s ease",
        ].join(";");
        document.documentElement.appendChild(toastEl);
      }
      toastEl.textContent = text;
      toastEl.style.opacity = "1";
      clearTimeout(toastTimer);
      toastTimer = setTimeout(() => {
        if (toastEl) toastEl.style.opacity = "0";
      }, 1700);
    } catch {}
  }

  function syncXrayBodyClasses() {
    const s = state.settings || {};
    document.documentElement.classList.toggle("mlab-xr-subtle", s.xrayStyle !== "highlight");
    document.documentElement.classList.toggle("mlab-xr-hide-known", s.xrayHideKnown !== false);
  }

  function setTabPaused(paused, announce = false) {
    state.tabPaused = Boolean(paused);
    if (state.tabPaused) {
      ext.popup.hidePopup();
      ext.popup.hideSelectionPill?.();
      ext.xray.clearPageXRay();
      ext.mediaOcr?.setTabPaused?.(true);
      sendMsg({ type: "SET_TAB_BADGE", kind: "paused" });
      if (announce) showTabToast("Mandarim Lab pausado nesta aba (Alt+M para voltar)");
    } else {
      ext.mediaOcr?.setTabPaused?.(false);
      sendMsg({ type: "SET_TAB_BADGE", kind: "clear" });
      ext.mediaOcr?.syncBadge?.();
      if (state.settings.enabled && state.settings.xrayMode !== "off") {
        ext.xray.applyPageXRay(true);
      }
      if (announce) showTabToast("Mandarim Lab ativo nesta aba");
    }
  }
  ext.setTabPaused = setTabPaused;

  async function toggleXrayQuick() {
    if (state.tabPaused) {
      setTabPaused(false, true);
      return;
    }
    const cur = state.settings.xrayMode || "off";
    if (cur !== "off") lastXrayActiveMode = cur;
    const next = cur === "off" ? (lastXrayActiveMode || "grammar") : "off";
    state.settings.xrayMode = next;
    await sendMsg({ type: "UPDATE_SETTINGS", settings: { xrayMode: next } });
    if (next === "off") {
      ext.xray.clearPageXRay();
      showTabToast("Raio-X desligado (Alt+X para ligar)");
    } else {
      ext.xray.applyPageXRay(true);
      showTabToast(`Raio-X ligado: ${next === "grammar" ? "Gramática" : "SRS"} (Alt+X)`);
    }
  }
  ext.toggleXrayQuick = toggleXrayQuick;

  document.addEventListener("mousemove", (e) => {
    if (state.tabPaused) return;
    onMouseMove(e);
  }, { passive: true });
  document.addEventListener("mouseup", (e) => {
    if (!state.settings.enabled || state.tabPaused || state.settings.selectionPillEnabled === false) return;
    if (e.target?.closest?.(`#${ROOT_ID}`) || e.target?.closest?.("#mandarim-lab-media-ocr-host")) return;
    setTimeout(() => {
      const sel = window.getSelection();
      const txt = sel ? sel.toString().trim() : "";
      if (!txt || txt.length > 600 || !CJK_REGEX.test(txt)) {
        ext.popup.hideSelectionPill();
        return;
      }
      ext.popup.showSelectionPill(txt, e.clientX, e.clientY);
    }, 10);
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") {
      ext.popup.hidePopup();
      return;
    }
    const tag = e.target?.tagName;
    const isTyping = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || e.target?.isContentEditable;
    if (!isTyping && state.isPinned && state.cardEl && !state.cardEl.classList.contains("hidden")) {
      const k = (e.key || "").toLowerCase();
      if (e.key === "Tab" || k === "g") {
        const word = state.currentAnalyze?.active_token?.word;
        const hasAlt = Boolean(word?.lex_meta?.alt_sense_pt?.length);
        const hasBadge = Boolean(word?.primary_badge);
        if (hasAlt || hasBadge) {
          e.preventDefault();
          if (hasAlt) state.altSenseActive = !state.altSenseActive;
          else state.regInfoOpen = !state.regInfoOpen;
          ext.popup.renderPopup();
          ext.popup.positionPopup(lastClientX, lastClientY);
          return;
        }
      }
    }
    // Tecla configurável para travar/destravar o popup enquanto acompanha o mouse!
    if (!isTyping && state.settings.popupMode !== "classic" && state.cardEl && !state.cardEl.classList.contains("hidden")) {
      const lockKey = state.settings.popupLockKey || "Shift";
      const matchLock =
        (lockKey === "Space" && e.code === "Space") ||
        (lockKey === "Shift" && e.key === "Shift") ||
        (lockKey === "Alt" && e.key === "Alt") ||
        (lockKey === "Control" && e.key === "Control");
      if (matchLock && !e.repeat) {
        if (lockKey === "Space") e.preventDefault();
        state.isPinned = !state.isPinned;
        ext.popup.renderPopup();
        ext.popup.positionPopup(lastClientX, lastClientY);
        showTabToast(state.isPinned ? "Popup travado — Esc solta" : "Popup seguindo o mouse");
        return;
      }
    }
    if (isTyping) return;
    if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
      const k = (e.key || "").toLowerCase();
      if (k === "m") {
        e.preventDefault();
        setTabPaused(!state.tabPaused, true);
      } else if (k === "x") {
        e.preventDefault();
        toggleXrayQuick();
      } else if (k === "l") {
        if (ext.mediaOcr?.isVideoHost?.()) {
          e.preventDefault();
          const shown = ext.mediaOcr.toggleVideoBar?.();
          showTabToast(shown ? "Legenda do vídeo visível (Alt+L)" : "Legenda do vídeo oculta (Alt+L)");
        }
      } else if (k === "s") {
        if (ext.mediaOcr?.isVideoHost?.()) {
          e.preventDefault();
          const open = ext.mediaOcr.toggleSidebar?.();
          showTabToast(open ? "Lista lateral aberta (Alt+S)" : "Lista lateral fechada (Alt+S)");
        }
      }
    }
  });
  document.addEventListener("mousedown", (e) => {
    if (state.cardEl && !state.cardEl.classList.contains("hidden")) {
      const target = e.target;
      if (!target?.closest?.(`#${ROOT_ID}`) && !target?.closest?.("#mandarim-lab-media-ocr-host")) {
        ext.popup.hidePopup();
      }
    }
  });

  chrome.runtime.onMessage.addListener((msg, sender, sendResponse) => {
    void sender;
    if (msg?.type === "GET_TAB_STATE") {
      sendResponse({
        ok: true,
        tabPaused: Boolean(state.tabPaused),
        xrayMode: state.settings.xrayMode || "off",
        hasVideo: Boolean(ext.mediaOcr?.hasActiveVideo?.()),
        barHidden: Boolean(ext.mediaOcr?.isBarHidden?.()),
        sidebarOpen: Boolean(ext.mediaOcr?.isSidebarOpen?.()),
      });
      return true;
    }
    if (msg?.type === "TOGGLE_VIDEO_SIDEBAR") {
      const open = ext.mediaOcr?.toggleSidebar?.();
      sendResponse({ ok: true, open: Boolean(open) });
      return true;
    }
    if (msg?.type === "SET_TAB_PAUSED") {
      setTabPaused(Boolean(msg.paused), true);
      sendResponse({ ok: true, tabPaused: Boolean(state.tabPaused) });
      return true;
    }
    if (msg?.type === "TOGGLE_XRAY_QUICK") {
      toggleXrayQuick().then(() => sendResponse({ ok: true, xrayMode: state.settings.xrayMode }));
      return true;
    }
    if (msg?.type === "TOGGLE_VIDEO_BAR") {
      const shown = ext.mediaOcr?.toggleVideoBar?.();
      sendResponse({ ok: true, shown: Boolean(shown) });
      return true;
    }
    if (msg?.type === "EXTRACT_PAGE_TEXT") {
      // Strictly runs only when the user explicitly clicks the preview button in the extension popup.
      const mainEl = document.querySelector("main, article, [role='main']") || document.body;
      const text = String(mainEl?.innerText || "").replace(/\s{2,}/g, "\n").trim();
      sendResponse({ ok: Boolean(text), text, title: document.title || "" });
      return true;
    }
    if (msg?.type === "SETTINGS_CHANGED" && msg.settings) {
      const prevMode = state.settings.xrayMode;
      const prevSpacing = state.settings.xraySpacing;
      const prevEnabled = state.settings.enabled;
      const prevBackend = state.settings.backendMode;
      const prevLongOnly = state.settings.xrayLongTextOnly;
      state.settings = { ...state.settings, ...msg.settings };
      syncXrayBodyClasses();
      if (state.settings.xrayMode && state.settings.xrayMode !== "off") {
        lastXrayActiveMode = state.settings.xrayMode;
      }
      ext.mediaOcr?.syncSettings(state.settings);
      if (!state.settings.enabled || state.tabPaused) {
        ext.popup.hidePopup();
        ext.xray.clearPageXRay();
        return;
      }
      if (
        prevMode !== state.settings.xrayMode ||
        prevSpacing !== state.settings.xraySpacing ||
        prevEnabled !== state.settings.enabled ||
        prevBackend !== state.settings.backendMode ||
        prevLongOnly !== state.settings.xrayLongTextOnly
      ) {
        ext.xray.applyPageXRay(true);
      } else {
        ext.xray.renderFloatingLegend();
      }
    } else if (msg?.type === "REFRESH_HIGHLIGHTS") {
      if (!state.tabPaused) ext.xray.applyPageXRay(true);
    }
  });

  sendMsg({ type: "GET_SETTINGS" }).then((resp) => {
    if (resp.ok && resp.settings) {
      state.settings = { ...state.settings, ...resp.settings };
    }
    syncXrayBodyClasses();
    if (isDomainIgnored()) {
      state.tabPaused = true;
      sendMsg({ type: "SET_TAB_BADGE", kind: "paused" });
    }
    ext.mediaOcr?.syncSettings(state.settings);
    if (document.body) {
      observer.observe(document.body, { childList: true, subtree: true });
    }
    if (state.settings.enabled && !state.tabPaused && state.settings.xrayMode !== "off") {
      ext.xray.applyPageXRay(false);
    }
  });
})();
