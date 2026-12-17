(function () {
  "use strict";

  const STORAGE_KEY = "mlab_ime_enabled";
  const PUNCT_MAP = {
    ".": "。",
    ",": "，",
    "?": "？",
    "!": "！",
    ":": "：",
    ";": "；",
  };

  let enabled = false;
  try {
    enabled = localStorage.getItem(STORAGE_KEY) === "1";
  } catch {
    enabled = false;
  }

  let activeInput = null;
  let buffer = "";
  let candidates = [];
  let selectedIdx = 0;
  let fetchSeq = 0;
  let fetchAbort = null;
  let toastTimer = null;
  const cache = new Map();

  function escapeHTML(str) {
    return String(str || "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  function isEligibleInput(el) {
    if (!el || el.disabled || el.readOnly) return false;
    if (el.dataset && el.dataset.noIme === "1") return false;
    const tag = el.tagName;
    if (tag === "TEXTAREA") return true;
    if (tag !== "INPUT") return false;
    const t = (el.type || "text").toLowerCase();
    return t === "text" || t === "search" || t === "";
  }

  function ensurePopup() {
    let pop = document.getElementById("mlab-ime-popup");
    if (pop) return pop;
    pop = document.createElement("div");
    pop.id = "mlab-ime-popup";
    pop.className = "ime-popup hidden";
    pop.setAttribute("role", "listbox");
    pop.setAttribute("aria-label", "Sugestões de Hanzi (Pinyin)");
    pop.addEventListener("mousedown", (e) => {
      const candBtn = e.target.closest("[data-ime-idx]");
      if (!candBtn) return;
      e.preventDefault();
      const idx = Number(candBtn.dataset.imeIdx);
      if (!Number.isNaN(idx)) {
        commitCandidate(idx);
      }
    });
    document.body.appendChild(pop);
    return pop;
  }

  function showToast(msg) {
    let toast = document.getElementById("mlab-ime-toast");
    if (!toast) {
      toast = document.createElement("div");
      toast.id = "mlab-ime-toast";
      toast.className = "ime-toast hidden";
      document.body.appendChild(toast);
    }
    toast.textContent = msg;
    toast.classList.remove("hidden");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      toast.classList.add("hidden");
    }, 2400);
  }

  function syncUI() {
    const btns = document.querySelectorAll("[data-ime-toggle]");
    for (const btn of btns) {
      btn.setAttribute("aria-pressed", enabled ? "true" : "false");
      btn.classList.toggle("is-active", enabled);
      const shortLbl = btn.querySelector("[data-ime-label]");
      if (shortLbl) {
        shortLbl.textContent = enabled ? "中" : "PT";
      }
      const longLbl = btn.querySelector("[data-ime-label-long]");
      if (longLbl) {
        longLbl.textContent = enabled ? "Hanzi: ON (Alt+Z)" : "Hanzi: OFF (Alt+Z)";
      }
    }
    const typingInp = document.getElementById("typing-answer-input");
    if (typingInp && !typingInp.disabled) {
      typingInp.placeholder = enabled
        ? "Modo Hanzi (中) ATIVO: digite Pinyin + Espaço/1–9 (ex.: woxihuan + Espaço) · Alt+Z para PT"
        : "Digite em Hanzi (我喜欢…) ou Pinyin com tons 1–5 (wo3 xi3 huan5…) · Alt+Z ativa teclado Hanzi";
    }
  }

  function resetComposition() {
    buffer = "";
    candidates = [];
    selectedIdx = 0;
    if (fetchAbort) {
      try {
        fetchAbort.abort();
      } catch {
        // Ignore abort errors
      }
      fetchAbort = null;
    }
    const pop = document.getElementById("mlab-ime-popup");
    if (pop) pop.classList.add("hidden");
  }

  function setEnabled(next, announce) {
    enabled = Boolean(next);
    try {
      localStorage.setItem(STORAGE_KEY, enabled ? "1" : "0");
    } catch {
      // Ignore storage failures
    }
    if (!enabled) {
      resetComposition();
    }
    syncUI();
    if (announce) {
      showToast(
        enabled
          ? "⌨️ Teclado Hanzi (Pinyin → 汉字) ATIVADO · Alt+Z para voltar"
          : "⌨️ Teclado normal (PT) ativado · Alt+Z para Hanzi"
      );
    }
  }

  function toggle() {
    setEnabled(!enabled, true);
  }

  function insertTextAtCaret(el, text) {
    if (!el || !text) return;
    const start = typeof el.selectionStart === "number" ? el.selectionStart : el.value.length;
    const end = typeof el.selectionEnd === "number" ? el.selectionEnd : start;
    const val = el.value || "";
    el.value = val.slice(0, start) + text + val.slice(end);
    const caret = start + text.length;
    try {
      el.setSelectionRange(caret, caret);
    } catch {
      // Ignore selection range errors on unsupported inputs
    }
    el.dispatchEvent(new Event("input", { bubbles: true }));
  }

  function positionPopup(pop, target) {
    if (!pop || !target) return;
    const rect = target.getBoundingClientRect();
    const vw = window.innerWidth || document.documentElement.clientWidth || 1024;
    const vh = window.innerHeight || document.documentElement.clientHeight || 768;

    pop.style.minWidth = `${Math.max(250, Math.min(440, rect.width))}px`;
    const left = Math.max(10, Math.min(rect.left, vw - 440));
    pop.style.left = `${left}px`;

    const belowTop = rect.bottom + 6;
    if (belowTop + 140 > vh && rect.top > 150) {
      pop.style.top = "auto";
      pop.style.bottom = `${vh - rect.top + 6}px`;
    } else {
      pop.style.bottom = "auto";
      pop.style.top = `${belowTop}px`;
    }
  }

  function renderPopup() {
    const pop = ensurePopup();
    if (!enabled || !activeInput || !buffer) {
      pop.classList.add("hidden");
      return;
    }

    const listHTML =
      candidates.length > 0
        ? candidates
            .map((c, idx) => {
              const sel = idx === selectedIdx ? "is-selected" : "";
              const py = c.pinyin ? `<span class="ime-cand-py">${escapeHTML(c.pinyin)}</span>` : "";
              return `<button type="button" class="ime-cand ${sel}" data-ime-idx="${idx}" title="${escapeHTML(c.meaning || "")}">
                <span class="ime-cand-num">${idx + 1}</span>
                <span class="ime-cand-text">${escapeHTML(c.text)}</span>
                ${py}
              </button>`;
            })
            .join("")
        : `<span class="ime-empty">Buscando… (Shift+Enter insere "${escapeHTML(buffer)}")</span>`;

    pop.innerHTML = `
      <div class="ime-popup-head">
        <span class="ime-buffer">${escapeHTML(buffer)}</span>
        <span class="ime-hint">Espaço/Enter 1º · 1–9 escolher · Esc cancelar</span>
      </div>
      <div class="ime-list">${listHTML}</div>
    `;
    pop.classList.remove("hidden");
    positionPopup(pop, activeInput);
  }

  async function refreshCandidates() {
    if (!buffer) {
      resetComposition();
      return;
    }
    const q = buffer;
    if (cache.has(q)) {
      candidates = cache.get(q);
      selectedIdx = 0;
      renderPopup();
      return;
    }

    renderPopup();
    const mySeq = ++fetchSeq;
    if (fetchAbort) {
      try {
        fetchAbort.abort();
      } catch {
        // Ignore abort
      }
    }
    fetchAbort = new AbortController();
    try {
      const resp = await fetch(`/api/v1/ime?q=${encodeURIComponent(q)}&limit=9`, {
        signal: fetchAbort.signal,
      });
      if (!resp.ok) return;
      const data = await resp.json();
      if (mySeq !== fetchSeq || buffer !== q) return;
      candidates = Array.isArray(data.candidates) ? data.candidates : [];
      selectedIdx = 0;
      if (cache.size > 200) cache.clear();
      cache.set(q, candidates);
      renderPopup();
    } catch {
      // Ignore abort / network noise
    }
  }

  function commitCandidate(idx) {
    if (!activeInput || !buffer) return;
    const cand = candidates[idx];
    if (!cand) {
      insertTextAtCaret(activeInput, buffer);
      resetComposition();
      return;
    }

    insertTextAtCaret(activeInput, cand.text);
    const consumed = Number(cand.consumed) || buffer.length;
    if (consumed < buffer.length) {
      buffer = buffer.slice(consumed).replace(/^'+/, "");
      if (buffer) {
        refreshCandidates();
        return;
      }
    }
    resetComposition();
  }

  function isToggleShortcut(e) {
    const key = (e.key || "").toLowerCase();
    if (e.altKey && !e.ctrlKey && !e.metaKey && (key === "z" || e.code === "KeyZ")) {
      return true;
    }
    if (e.ctrlKey && !e.altKey && !e.metaKey && e.code === "Space") {
      return true;
    }
    return false;
  }

  document.addEventListener(
    "keydown",
    (e) => {
      if (isToggleShortcut(e)) {
        e.preventDefault();
        e.stopPropagation();
        e.stopImmediatePropagation();
        toggle();
        return;
      }

      if (!enabled) return;
      const target = document.activeElement;
      if (!isEligibleInput(target)) {
        if (buffer) resetComposition();
        return;
      }
      if (activeInput !== target) {
        activeInput = target;
      }

      if (e.ctrlKey || e.metaKey || e.altKey) return;

      const key = e.key || "";
      if (key.length === 1 && ((key >= "a" && key <= "z") || (key >= "A" && key <= "Z"))) {
        e.preventDefault();
        e.stopPropagation();
        buffer += key.toLowerCase();
        refreshCandidates();
        return;
      }

      if (buffer.length > 0) {
        if (key === "'" && !buffer.endsWith("'")) {
          e.preventDefault();
          buffer += "'";
          renderPopup();
          return;
        }
        if (key >= "1" && key <= "9") {
          const idx = Number(key) - 1;
          if (idx < candidates.length) {
            e.preventDefault();
            e.stopPropagation();
            commitCandidate(idx);
          }
          return;
        }
        if (e.code === "Space" || key === " ") {
          e.preventDefault();
          e.stopPropagation();
          e.stopImmediatePropagation();
          commitCandidate(selectedIdx);
          return;
        }
        if (key === "Enter") {
          e.preventDefault();
          e.stopPropagation();
          e.stopImmediatePropagation();
          if (e.shiftKey || candidates.length === 0) {
            insertTextAtCaret(activeInput, buffer);
            resetComposition();
          } else {
            commitCandidate(selectedIdx);
          }
          return;
        }
        if (key === "Backspace") {
          e.preventDefault();
          e.stopPropagation();
          buffer = buffer.slice(0, -1);
          if (!buffer) {
            resetComposition();
          } else {
            refreshCandidates();
          }
          return;
        }
        if (key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          e.stopImmediatePropagation();
          resetComposition();
          return;
        }
        if (key === "ArrowRight" || key === "ArrowDown" || key === "=") {
          if (candidates.length > 0) {
            e.preventDefault();
            selectedIdx = (selectedIdx + 1) % candidates.length;
            renderPopup();
          }
          return;
        }
        if (key === "ArrowLeft" || key === "ArrowUp" || key === "-") {
          if (candidates.length > 0) {
            e.preventDefault();
            selectedIdx = (selectedIdx - 1 + candidates.length) % candidates.length;
            renderPopup();
          }
          return;
        }
        return;
      }

      if (PUNCT_MAP[key]) {
        e.preventDefault();
        insertTextAtCaret(activeInput, PUNCT_MAP[key]);
      }
    },
    true
  );

  document.addEventListener("click", (e) => {
    const toggleBtn = e.target && e.target.closest("[data-ime-toggle]");
    if (toggleBtn) {
      e.preventDefault();
      toggle();
      if (activeInput && document.body.contains(activeInput)) {
        activeInput.focus();
      }
    }
  });

  document.addEventListener("focusin", (e) => {
    if (isEligibleInput(e.target)) {
      if (activeInput && activeInput !== e.target) {
        resetComposition();
      }
      activeInput = e.target;
    } else if (!e.target.closest("#mlab-ime-popup")) {
      resetComposition();
    }
    syncUI();
  });

  document.addEventListener("focusout", (e) => {
    if (e.target === activeInput) {
      setTimeout(() => {
        if (!document.activeElement || document.activeElement !== activeInput) {
          resetComposition();
        }
      }, 120);
    }
  });

  window.addEventListener(
    "scroll",
    () => {
      const pop = document.getElementById("mlab-ime-popup");
      if (pop && !pop.classList.contains("hidden") && activeInput) {
        positionPopup(pop, activeInput);
      }
    },
    true
  );

  document.addEventListener("DOMContentLoaded", syncUI);
  document.body?.addEventListener("htmx:afterSwap", syncUI);

  window.MandarimIME = {
    isEnabled: () => enabled,
    setEnabled: (v) => setEnabled(v, true),
    toggle,
    isComposing: () => Boolean(enabled && buffer.length > 0),
    syncUI,
  };
})();
