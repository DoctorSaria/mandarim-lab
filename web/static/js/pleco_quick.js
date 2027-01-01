import { playPronunciation } from "./audio.js";
import { bindPlecoContext, plecoContext, renderPlecoContext } from "./pleco_context.js";

(function () {
  "use strict";

  const MODE_KEY = "mlab_pleco_mode";
  const RECENT_KEY = "mlab_pleco_recent";
  const PLECO_SUGGESTIONS = ["起来", "虽然", "因为", "已经", "觉得", "明白", "其实", "应该", "家", "意思", "可能", "时候"];
  let topbarHits = [];

  function loadRecent() {
    try {
      const arr = JSON.parse(localStorage.getItem(RECENT_KEY) || "[]");
      return Array.isArray(arr) ? arr.filter((x) => x && x.surface).slice(0, 12) : [];
    } catch {
      return [];
    }
  }

  function pushRecent(surface) {
    const q = String(surface || "").trim();
    if (!q || q.length > 24) return;
    try {
      const prev = loadRecent().filter((x) => x.surface !== q);
      prev.unshift({ surface: q });
      localStorage.setItem(RECENT_KEY, JSON.stringify(prev.slice(0, 12)));
    } catch {
      // Ignore storage errors
    }
    renderMemoryBars();
  }

  function renderMemoryHTML() {
    const rec = loadRecent().slice(0, 8);
    const recHTML = rec.length
      ? `<div class="pleco-mem-group"><span class="pleco-mem-lbl">🕒 Recentes:</span>${rec
          .map((r) => `<button type="button" class="pleco-mem-chip" data-pleco-mem="${escapeHTML(r.surface)}">${escapeHTML(r.surface)}</button>`)
          .join("")}</div>`
      : "";
    const sugHTML = `<div class="pleco-mem-group"><span class="pleco-mem-lbl">⭐ Sugestões:</span>${PLECO_SUGGESTIONS
      .map((s) => `<button type="button" class="pleco-mem-chip is-sug" data-pleco-mem="${escapeHTML(s)}">${escapeHTML(s)}</button>`)
      .join("")}</div>`;
    return recHTML + sugHTML;
  }

  function renderMemoryBars() {
    const html = renderMemoryHTML();
    const ovMem = document.getElementById("pleco-overlay-memory");
    if (ovMem) ovMem.innerHTML = html;
    const pgMem = document.getElementById("dict-page-memory");
    if (pgMem) pgMem.innerHTML = html;
  }
  let topbarSelectedIdx = -1;
  let topbarTimer = null;
  let topbarAbort = null;
  let overlayHits = [];
  let overlayTimer = null;
  let overlayAbort = null;
  let overlayTrigger = null;

  function clearContext() {
    renderPlecoContext(document.getElementById("pleco-context"), null);
    window.MandarimTutorInline?.setContext(null);
  }

  function escapeHTML(str) {
    return String(str || "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  function getMode() {
    try {
      return localStorage.getItem(MODE_KEY) === "page" ? "page" : "overlay";
    } catch {
      return "overlay";
    }
  }

  function setMode(next, announce) {
    const mode = next === "page" ? "page" : "overlay";
    try {
      localStorage.setItem(MODE_KEY, mode);
    } catch {
      // Ignore storage failures
    }
    syncModeUI();
    if (announce) {
      const fb = document.getElementById("pleco-mode-feedback");
      if (fb) {
        fb.textContent =
          mode === "overlay"
            ? "✓ Modo Sobreposto ativado — buscas abrem em camada por cima da tela."
            : "✓ Modo Página Normal ativado — buscas abrem /dictionary.";
        setTimeout(() => {
          if (fb.textContent.startsWith("✓")) fb.textContent = "";
        }, 2600);
      }
    }
  }

  function syncModeUI() {
    const mode = getMode();
    for (const r of document.querySelectorAll("[data-pleco-mode-radio]")) {
      r.checked = r.dataset.plecoModeRadio === mode;
    }
    const overlayModeBtn = document.getElementById("pleco-overlay-mode-btn");
    if (overlayModeBtn) {
      overlayModeBtn.textContent = mode === "overlay" ? "🪟 Sobreposto" : "📄 Página";
    }
    const dropModeBtn = document.getElementById("pleco-drop-mode-btn");
    if (dropModeBtn) {
      dropModeBtn.textContent = mode === "overlay" ? "🪟 Sobreposto" : "📄 Página";
    }
  }

  function speak(text, audioURL) {
    playPronunciation(audioURL, text, { serverTTS: true });
  }

  function isOverlayOpen() {
    const ov = document.getElementById("pleco-overlay");
    return Boolean(ov && !ov.classList.contains("hidden"));
  }

  function closeTopbarDropdown() {
    const dd = document.getElementById("topbar-pleco-results");
    const inp = document.getElementById("topbar-pleco-input");
    if (dd) dd.classList.add("hidden");
    if (inp) inp.setAttribute("aria-expanded", "false");
    topbarSelectedIdx = -1;
  }

  function openOverlayShell() {
    window.MandarimNav?.closeDrawer?.();
    closeTopbarDropdown();
    const ov = document.getElementById("pleco-overlay");
    const bd = document.getElementById("pleco-overlay-backdrop");
    if (!ov) return;
    ov.classList.remove("hidden");
    ov.setAttribute("aria-hidden", "false");
    if (bd) {
      bd.classList.remove("hidden");
      bd.setAttribute("aria-hidden", "false");
    }
    syncModeUI();
    renderMemoryBars();
  }

  function closeOverlay() {
    const ov = document.getElementById("pleco-overlay");
    const bd = document.getElementById("pleco-overlay-backdrop");
    if (!ov) return;
    ov.classList.add("hidden");
    ov.setAttribute("aria-hidden", "true");
    if (bd) {
      bd.classList.add("hidden");
      bd.setAttribute("aria-hidden", "true");
    }
    const qh = document.getElementById("pleco-overlay-quickhits");
    if (qh) qh.classList.add("hidden");
    clearContext();
    overlayTrigger?.focus({ preventScroll: true });
    overlayTrigger = null;
  }

  function openEntry(surface, focusChar, forceOverlay, sentence = "") {
    const q = String(surface || "").trim();
    if (!q) return;
    pushRecent(q);

    const fullHref = `/dictionary?q=${encodeURIComponent(q)}`;
    if (!forceOverlay && getMode() === "page") {
      closeTopbarDropdown();
      window.location.href = fullHref;
      return;
    }

    openOverlayShell();
    clearTimeout(overlayTimer);
    overlayAbort?.abort();
    overlayHits = [];
    document.getElementById("pleco-overlay-quickhits")?.classList.add("hidden");
    if (!sentence) clearContext();
    const fullLink = document.getElementById("pleco-overlay-full-link");
    if (fullLink) fullLink.setAttribute("href", fullHref);
    const ovSearch = document.getElementById("pleco-overlay-search");
    if (ovSearch) ovSearch.value = q;

    const bodyEl = document.getElementById("pleco-overlay-body");
    if (!bodyEl) return;
    bodyEl.innerHTML = `<div class="card" style="text-align:center; padding:24px; color:var(--muted);">Carregando <strong>${escapeHTML(q)}</strong>…</div>`;

    let url = `/dictionary/entry?q=${encodeURIComponent(q)}&target=pleco-overlay-body`;
    if (focusChar) {
      url += `&char=${encodeURIComponent(focusChar)}`;
    }
    if (sentence) {
      url += `&sentence=${encodeURIComponent(sentence)}`;
    }
    window.MandarimTutorInline?.setContext({
      sentence: sentence || "",
      word: q,
      hanzi: focusChar || (Array.from(q).length === 1 ? q : ""),
      source: "Pleco",
    });
    if (window.htmx && typeof window.htmx.ajax === "function") {
      window.htmx.trigger(bodyEl, "htmx:abort");
      window.htmx.ajax("GET", url, { source: bodyEl, target: bodyEl, swap: "innerHTML" });
    } else {
      fetch(url)
        .then((r) => r.text())
        .then((html) => {
          bodyEl.innerHTML = html;
        })
        .catch(() => {
          bodyEl.innerHTML = `<div class="card"><div class="flash is-err-flash">Falha ao carregar verbete.</div></div>`;
        });
    }
  }

  function openContext(context, trigger) {
    if (!context) return;
    if (!isOverlayOpen()) overlayTrigger = trigger;
    renderPlecoContext(document.getElementById("pleco-context"), context, (word, sentence) => {
      openEntry(word, "", true, sentence);
    });
  }

  bindPlecoContext(openContext);

  function openSearch() {
    window.MandarimNav?.closeDrawer?.();
    if (isOverlayOpen()) {
      const ovInp = document.getElementById("pleco-overlay-search");
      if (ovInp) {
        ovInp.focus();
        ovInp.select();
      }
      return;
    }
    const inp = document.getElementById("topbar-pleco-input");
    if (inp) {
      inp.focus();
      inp.select();
      if (inp.value.trim()) {
        fetchTopbarHits(inp.value.trim());
      }
    }
  }

  function renderTopbarDropdown(query) {
    const dd = document.getElementById("topbar-pleco-results");
    const inp = document.getElementById("topbar-pleco-input");
    if (!dd) return;
    const mode = getMode();
    const modeLabel = mode === "overlay" ? "🪟 Sobreposto" : "📄 Página";

    let listHTML = "";
    if (!topbarHits.length) {
      listHTML = `<div class="pleco-drop-empty">Nenhum resultado para "${escapeHTML(query)}".</div>`;
    } else {
      listHTML = topbarHits
        .map((h, idx) => {
          const sel = idx === topbarSelectedIdx ? "is-selected" : "";
          const mean = Array.isArray(h.meanings_pt) && h.meanings_pt.length
            ? h.meanings_pt.slice(0, 2).join("; ")
            : Array.isArray(h.meanings_en)
              ? h.meanings_en.slice(0, 2).join("; ")
              : "";
          const hsk = h.hsk_level_min ? `<span class="badge hsk">HSK ${h.hsk_level_min === 7 ? "7-9" : h.hsk_level_min}</span>` : "";
          const trad = h.traditional && h.traditional !== h.simplified
            ? `<span class="pleco-drop-trad">[${escapeHTML(h.traditional)}]</span>`
            : "";
          return `
            <button type="button" class="pleco-drop-item ${sel}" role="option" data-pleco-hit-idx="${idx}">
              <div class="pleco-drop-row">
                <div>
                  <strong class="pleco-drop-word">${escapeHTML(h.simplified)}</strong>
                  ${trad}
                  <span class="pleco-drop-py">${escapeHTML(h.pinyin || "")}</span>
                </div>
                ${hsk}
              </div>
              ${mean ? `<div class="pleco-drop-mean">${escapeHTML(mean)}</div>` : ""}
            </button>
          `;
        })
        .join("");
    }

    dd.innerHTML = `
      <div class="pleco-drop-head">
        <span>Pleco Rápido · Enter abre</span>
        <button id="pleco-drop-mode-btn" type="button" class="pleco-drop-mode-btn" title="Alternar modo de abertura">${modeLabel}</button>
      </div>
      <div class="pleco-drop-list">${listHTML}</div>
      <a class="pleco-drop-footer" href="/dictionary?q=${encodeURIComponent(query)}">↗ Ver todos os resultados em /dictionary</a>
    `;
    dd.classList.remove("hidden");
    if (inp) inp.setAttribute("aria-expanded", "true");
  }

  async function fetchTopbarHits(query) {
    const q = String(query || "").trim();
    if (!q) {
      topbarHits = [];
      closeTopbarDropdown();
      return;
    }
    if (topbarAbort) {
      try {
        topbarAbort.abort();
      } catch {
        // Ignore abort errors
      }
    }
    topbarAbort = new AbortController();
    try {
      const resp = await fetch(`/api/v1/dictionary/search?q=${encodeURIComponent(q)}&limit=10`, {
        signal: topbarAbort.signal,
      });
      if (!resp.ok) return;
      const data = await resp.json();
      topbarHits = Array.isArray(data.hits) ? data.hits : [];
      topbarSelectedIdx = topbarHits.length > 0 ? 0 : -1;
      renderTopbarDropdown(q);
    } catch {
      // Ignore abort / network noise
    }
  }

  async function fetchOverlayHits(query) {
    const q = String(query || "").trim();
    const host = document.getElementById("pleco-overlay-quickhits");
    if (!host) return;
    if (!q) {
      overlayHits = [];
      host.classList.add("hidden");
      return;
    }
    if (overlayAbort) {
      try {
        overlayAbort.abort();
      } catch {
        // Ignore abort errors
      }
    }
    overlayAbort = new AbortController();
    try {
      const resp = await fetch(`/api/v1/dictionary/search?q=${encodeURIComponent(q)}&limit=8`, {
        signal: overlayAbort.signal,
      });
      if (!resp.ok) return;
      const data = await resp.json();
      overlayHits = Array.isArray(data.hits) ? data.hits : [];
      if (!overlayHits.length) {
        host.innerHTML = `<span style="font-size:12px; color:var(--muted);">Nenhum resultado para "${escapeHTML(q)}".</span>`;
      } else {
        host.innerHTML = overlayHits
          .map(
            (h, i) => `
            <button type="button" class="pleco-quick-chip" data-pleco-ov-idx="${i}">
              <strong>${escapeHTML(h.simplified)}</strong>
              <span>${escapeHTML(h.pinyin || "")}</span>
            </button>
          `
          )
          .join("");
      }
      host.classList.remove("hidden");
    } catch {
      // Ignore abort errors
    }
  }

  function bindControls() {
    const inp = document.getElementById("topbar-pleco-input");
    const dd = document.getElementById("topbar-pleco-results");
    const ovInp = document.getElementById("pleco-overlay-search");
    const ovQuick = document.getElementById("pleco-overlay-quickhits");

    if (inp && !inp.dataset.plecoBound) {
      inp.dataset.plecoBound = "1";
      inp.addEventListener("input", () => {
        clearTimeout(topbarTimer);
        const q = inp.value.trim();
        if (!q) {
          closeTopbarDropdown();
          return;
        }
        topbarTimer = setTimeout(() => fetchTopbarHits(q), 180);
      });
      inp.addEventListener("focus", () => {
        if (inp.value.trim() && topbarHits.length > 0) {
          dd?.classList.remove("hidden");
          inp.setAttribute("aria-expanded", "true");
        } else if (!inp.value.trim() && dd) {
          dd.innerHTML = `<div class="pleco-drop-head"><span>Pleco Rápido · Memória &amp; Sugestões</span></div><div class="pleco-memory-bar" style="padding:8px 10px;">${renderMemoryHTML()}</div>`;
          dd.classList.remove("hidden");
          inp.setAttribute("aria-expanded", "true");
        }
      });
      inp.addEventListener("keydown", (e) => {
        if (window.MandarimIME?.isComposing?.()) return;
        if (e.key === "ArrowDown") {
          if (topbarHits.length > 0) {
            e.preventDefault();
            topbarSelectedIdx = (topbarSelectedIdx + 1) % topbarHits.length;
            renderTopbarDropdown(inp.value.trim());
          }
          return;
        }
        if (e.key === "ArrowUp") {
          if (topbarHits.length > 0) {
            e.preventDefault();
            topbarSelectedIdx = (topbarSelectedIdx - 1 + topbarHits.length) % topbarHits.length;
            renderTopbarDropdown(inp.value.trim());
          }
          return;
        }
        if (e.key === "Enter") {
          e.preventDefault();
          const chosen =
            topbarSelectedIdx >= 0 && topbarHits[topbarSelectedIdx]
              ? topbarHits[topbarSelectedIdx].simplified
              : inp.value.trim();
          if (chosen) {
            openEntry(chosen);
          }
          return;
        }
        if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          closeTopbarDropdown();
          inp.blur();
        }
      });
    }

    if (ovInp && !ovInp.dataset.plecoBound) {
      ovInp.dataset.plecoBound = "1";
      ovInp.addEventListener("input", () => {
        clearContext();
        clearTimeout(overlayTimer);
        overlayTimer = setTimeout(() => fetchOverlayHits(ovInp.value), 180);
      });
      ovInp.addEventListener("keydown", (e) => {
        if (window.MandarimIME?.isComposing?.()) return;
        if (e.key === "Enter") {
          e.preventDefault();
          const chosen = overlayHits[0]?.simplified || ovInp.value.trim();
          if (chosen) {
            ovQuick?.classList.add("hidden");
            openEntry(chosen, "", true);
          }
        }
      });
    }

    syncModeUI();
    renderMemoryBars();
  }

  document.addEventListener(
    "keydown",
    (e) => {
      const isCtrlSpace = e.ctrlKey && !e.altKey && !e.metaKey && e.code === "Space";
      const isCtrlK = e.ctrlKey && !e.altKey && !e.metaKey && (e.key || "").toLowerCase() === "k";
      if (isCtrlSpace || isCtrlK) {
        e.preventDefault();
        e.stopPropagation();
        e.stopImmediatePropagation();
        openSearch();
        return;
      }

      if (e.key === "Escape" && !window.MandarimIME?.isComposing?.()) {
        const dd = document.getElementById("topbar-pleco-results");
        if (dd && !dd.classList.contains("hidden")) {
          e.preventDefault();
          e.stopPropagation();
          e.stopImmediatePropagation();
          closeTopbarDropdown();
          return;
        }
        if (isOverlayOpen()) {
          e.preventDefault();
          e.stopPropagation();
          e.stopImmediatePropagation();
          closeOverlay();
        }
      }

      // Tecla G (fora de inputs) alterna duplo sentido no verbete aberto!
      const tag = e.target?.tagName;
      const isTyping = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || e.target?.isContentEditable;
      if (!isTyping && !e.ctrlKey && !e.altKey && !e.metaKey && (e.key || "").toLowerCase() === "g") {
        const scope = isOverlayOpen()
          ? document.getElementById("pleco-overlay-body")
          : document.getElementById("dict-detail");
        const swapBtn = scope?.querySelector("[data-alt-swap-btn]");
        if (swapBtn) {
          e.preventDefault();
          swapBtn.click();
        }
      }
    },
    true
  );

  document.addEventListener("click", (e) => {
    const target = e.target;
    if (!target) return;

    const altSwap = target.closest("[data-alt-swap-btn]");
    if (altSwap) {
      e.preventDefault();
      const wrap = altSwap.closest("[data-alt-sense-wrap]");
      const list = wrap?.querySelector("[data-alt-sense-list]");
      const head = wrap?.querySelector("[data-alt-sense-heading]");
      if (list) {
        const isAlt = altSwap.classList.toggle("is-alt");
        const items = (isAlt ? altSwap.dataset.altDefs : altSwap.dataset.mainDefs || "")
          .split("||")
          .filter(Boolean);
        list.innerHTML = items.map((s) => `<li>${esc(s)}</li>`).join("");
        wrap.classList.toggle("is-alt-active", isAlt);
        altSwap.textContent = isAlt ? "↺ sentido padrão" : `▸ ${altSwap.dataset.altLabel || "outro sentido"}`;
        if (head) head.textContent = isAlt ? `Sentido alternativo (${altSwap.dataset.altLabel || "gíria"})` : "Definições";
      }
      return;
    }

    const memBtn = target.closest("[data-pleco-mem]");
    if (memBtn) {
      e.preventDefault();
      const term = memBtn.dataset.plecoMem || "";
      if (term) openEntry(term, "", isOverlayOpen() || !document.getElementById("dict-detail"));
      return;
    }

    const speakBtn = target.closest("[data-pleco-speak]");
    if (speakBtn) {
      e.preventDefault();
      speak(speakBtn.dataset.plecoSpeak || "", speakBtn.dataset.audioUrl || "");
      return;
    }

    const hitBtn = target.closest("[data-pleco-hit-idx]");
    if (hitBtn) {
      const hit = topbarHits[Number(hitBtn.dataset.plecoHitIdx)];
      if (hit) openEntry(hit.simplified);
      return;
    }

    const ovHitBtn = target.closest("[data-pleco-ov-idx]");
    if (ovHitBtn) {
      const hit = overlayHits[Number(ovHitBtn.dataset.plecoOvIdx)];
      if (hit) {
        document.getElementById("pleco-overlay-quickhits")?.classList.add("hidden");
        openEntry(hit.simplified, "", true);
      }
      return;
    }

    if (target.closest("#pleco-drop-mode-btn") || target.closest("#pleco-overlay-mode-btn")) {
      e.preventDefault();
      setMode(getMode() === "overlay" ? "page" : "overlay", true);
      return;
    }

    if (target.closest("#pleco-overlay-close") || target.closest("#pleco-overlay-backdrop")) {
      closeOverlay();
      return;
    }

    if (!target.closest("#topbar-pleco-wrap")) {
      closeTopbarDropdown();
    }
  });

  document.addEventListener("change", (e) => {
    const radio = e.target && e.target.closest("[data-pleco-mode-radio]");
    if (radio && radio.checked) {
      setMode(radio.dataset.plecoModeRadio, true);
    }
  });

  document.addEventListener("DOMContentLoaded", bindControls);
  document.body?.addEventListener("htmx:afterSwap", syncModeUI);

  window.MandarimPleco = {
    openEntry,
    openText: (text, trigger) => openContext(plecoContext(text), trigger),
    openSearch,
    closeOverlay,
    isOverlayOpen,
    getMode,
    setMode,
    speak,
  };
})();
