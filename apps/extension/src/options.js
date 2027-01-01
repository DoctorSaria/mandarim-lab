(function () {
  "use strict";

  const PRESETS = {
    minimal: {
      popupMode: "follow",
      popupCompactFollow: true,
      popupTheme: "dark",
      popupWidthPx: 340,
      popupFontScale: 95,
      popupOpacity: 94,
      xrayStyle: "underline",
      xrayHideKnown: true,
      xrayLongTextOnly: true,
      showFloatingLegend: false,
      showFreqBadge: false,
      showLayerHanzi: true,
      showLayerWord: true,
      showLayerContext: false,
      showTutorBar: false,
      showMiningButtons: true,
      lrBarStyle: "cinema",
      lrDockStyle: "edge",
      lrAutoOpenSidebar: false,
    },
    intense: {
      popupMode: "classic",
      popupCompactFollow: false,
      popupTheme: "dark",
      popupWidthPx: 410,
      popupFontScale: 105,
      popupOpacity: 98,
      xrayStyle: "highlight",
      xrayHideKnown: false,
      xrayLongTextOnly: false,
      showFloatingLegend: true,
      showFreqBadge: true,
      showLayerHanzi: true,
      showLayerWord: true,
      showLayerContext: true,
      showTutorBar: true,
      showMiningButtons: true,
      lrBarStyle: "always",
      lrDockStyle: "pill",
      lrAutoOpenSidebar: true,
      lrAutoPauseOnWordClick: true,
      lrShowPinyinDefault: true,
      lrColoredPinyin: true,
      lrShowPTDefault: true,
    },
    cinema: {
      popupMode: "follow",
      popupCompactFollow: true,
      popupOpacity: 92,
      xrayStyle: "underline",
      xrayHideKnown: true,
      showFloatingLegend: false,
      lrBarStyle: "cinema",
      lrDockStyle: "edge",
      lrFontZhPx: 24,
      lrFontPyPx: 14,
      lrFontPtPx: 14,
      lrColoredPinyin: true,
      lrShowPinyinDefault: true,
      lrShowPTDefault: true,
      lrAutoOpenSidebar: false,
      lrCueHoldSec: 2.6,
      lrCueBridgeSec: 3.5,
    },
  };

  let activeTab = "reader";

  const savePill = document.getElementById("save-pill");
  let saveTimer = null;
  let settings = {};

  function sendMsg(payload) {
    return new Promise((resolve) => {
      chrome.runtime.sendMessage(payload, (resp) => {
        if (chrome.runtime.lastError) {
          resolve({ ok: false, error: chrome.runtime.lastError.message });
          return;
        }
        resolve(resp || { ok: false });
      });
    });
  }

  function flashSaved() {
    if (!savePill) return;
    savePill.classList.add("show");
    clearTimeout(saveTimer);
    saveTimer = setTimeout(() => savePill.classList.remove("show"), 1300);
  }

  function formatRangeValue(key, val) {
    if (key === "popupFontScale" || key === "popupOpacity" || key === "lrBarOpacity" || key === "ocrOpacity") return `${val}%`;
    if (key === "hoverDelayMs") return `${val}ms`;
    if (key === "lrCueHoldSec" || key === "lrCueBridgeSec") return `${Number(val).toFixed(1)}s`;
    return `${val}px`;
  }

  function updatePreviews() {
    const pvPop = document.getElementById("preview-popup");
    if (pvPop) {
      const w = Number(settings.popupWidthPx) || 380;
      const sc = Number(settings.popupFontScale) || 100;
      const op = (Number(settings.popupOpacity) || 96) / 100;
      pvPop.style.width = `${w}px`;
      pvPop.style.fontSize = `${(13 * sc) / 100}px`;
      if (settings.popupTheme === "paper") {
        pvPop.style.background = `rgba(246, 239, 226, ${op})`;
        pvPop.style.color = "#1f1b16";
        pvPop.style.borderColor = "#c8bca8";
      } else if (settings.popupTheme === "contrast") {
        pvPop.style.background = `rgba(2, 6, 23, ${op})`;
        pvPop.style.color = "#f8fafc";
        pvPop.style.borderColor = "#60a5fa";
      } else {
        pvPop.style.background = `rgba(15, 23, 42, ${op})`;
        pvPop.style.color = "#f8fafc";
        pvPop.style.borderColor = "#334155";
      }
    }

    const pvBar = document.getElementById("preview-subbar");
    const pvZh = document.getElementById("pv-zh");
    const pvPy = document.getElementById("pv-py");
    const pvPt = document.getElementById("pv-pt");
    if (pvBar) {
      const op = (Number(settings.lrBarOpacity) || 94) / 100;
      const isCinema = (settings.lrBarStyle || "cinema") === "cinema";
      pvBar.classList.toggle("is-cinema", isCinema);
      pvBar.style.background = isCinema ? "transparent" : `rgba(10, 15, 29, ${op})`;
    }
    if (pvZh) pvZh.style.fontSize = `${Number(settings.lrFontZhPx) || 20}px`;
    if (pvPy) {
      pvPy.style.fontSize = `${Number(settings.lrFontPyPx) || 13}px`;
      pvPy.style.display = settings.lrShowPinyinDefault === false ? "none" : "block";
      pvPy.style.color = settings.lrColoredPinyin === false ? "#93c5fd" : "";
      pvPy.querySelectorAll("span").forEach((sp, i) => {
        if (settings.lrColoredPinyin === false) sp.className = "";
        else sp.className = ["tone-4", "tone-2", "tone-2", "tone-4", "tone-4"][i] || "tone-5";
      });
    }
    if (pvPt) {
      pvPt.style.fontSize = `${Number(settings.lrFontPtPx) || 13}px`;
      pvPt.style.display = settings.lrShowPTDefault === false ? "none" : "block";
    }
  }

  function applySettingsToForm(s) {
    settings = s || {};
    document.querySelectorAll("[data-key]").forEach((el) => {
      const key = el.dataset.key;
      const val = settings[key];
      if (val === undefined) return;
      if (el.type === "checkbox") {
        el.checked = Boolean(val);
      } else {
        el.value = String(val);
      }
      const badge = document.getElementById(`val-${key}`);
      if (badge) badge.textContent = formatRangeValue(key, val);
    });
    updatePreviews();
  }

  async function savePartial(partial) {
    settings = { ...settings, ...partial };
    updatePreviews();
    const resp = await sendMsg({ type: "UPDATE_SETTINGS", settings: partial });
    if (resp?.ok) flashSaved();
  }

  function setupTabs() {
    document.querySelectorAll(".opt-tab").forEach((btn) => {
      btn.addEventListener("click", () => {
        activeTab = btn.dataset.tab;
        const searchEl = document.getElementById("opt-search");
        if (searchEl && searchEl.value.trim()) {
          searchEl.value = "";
          applySearch("");
        }
        document.querySelectorAll(".opt-tab").forEach((b) => b.classList.toggle("active", b === btn));
        document.querySelectorAll(".opt-panel").forEach((p) => p.classList.toggle("hidden", p.dataset.panel !== activeTab));
      });
    });
  }

  function applySearch(rawQuery) {
    const q = String(rawQuery || "").trim().toLowerCase();
    const emptyEl = document.getElementById("opt-search-empty");
    if (!q) {
      document.querySelectorAll(".opt-panel").forEach((p) => p.classList.toggle("hidden", p.dataset.panel !== activeTab));
      document.querySelectorAll(".opt-card, .opt-toggle, .opt-field").forEach((el) => el.classList.remove("hidden"));
      emptyEl?.classList.add("hidden");
      return;
    }

    let totalMatches = 0;
    document.querySelectorAll(".opt-panel").forEach((panel) => {
      let panelHasMatch = false;
      panel.querySelectorAll(".opt-card").forEach((card) => {
        const heading = (card.querySelector("h2")?.textContent || "").toLowerCase();
        const headingHit = heading.includes(q);
        const items = card.querySelectorAll(".opt-toggle, .opt-field");
        if (!items.length) {
          const hit = card.textContent.toLowerCase().includes(q);
          card.classList.toggle("hidden", !hit);
          if (hit) panelHasMatch = true;
          return;
        }
        let cardHasMatch = headingHit;
        items.forEach((item) => {
          const hit = headingHit || item.textContent.toLowerCase().includes(q);
          item.classList.toggle("hidden", !hit);
          if (hit) cardHasMatch = true;
        });
        card.classList.toggle("hidden", !cardHasMatch);
        if (cardHasMatch) panelHasMatch = true;
      });
      panel.classList.toggle("hidden", !panelHasMatch);
      if (panelHasMatch) totalMatches++;
    });
    emptyEl?.classList.toggle("hidden", totalMatches > 0);
  }

  function setupPreviewBackgrounds() {
    document.querySelectorAll(".preview-bg-switch").forEach((group) => {
      const targetId = group.dataset.pvGroup === "subbar" ? "preview-box-subbar" : "preview-box-popup";
      const box = document.getElementById(targetId);
      group.querySelectorAll(".pv-bg-btn").forEach((btn) => {
        btn.addEventListener("click", () => {
          const bg = btn.dataset.pvBg || "dark";
          group.querySelectorAll(".pv-bg-btn").forEach((b) => b.classList.toggle("active", b === btn));
          if (box) {
            box.classList.remove("pv-bg-dark", "pv-bg-light", "pv-bg-video");
            box.classList.add(`pv-bg-${bg}`);
          }
        });
      });
    });
  }

  function setupPresets() {
    document.querySelectorAll("[data-preset]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const preset = PRESETS[btn.dataset.preset];
        if (!preset) return;
        const next = { ...settings, ...preset };
        applySettingsToForm(next);
        await savePartial(preset);
      });
    });
  }

  async function init() {
    setupTabs();
    setupPreviewBackgrounds();
    setupPresets();
    document.getElementById("opt-search")?.addEventListener("input", (e) => applySearch(e.target.value));
    const resp = await sendMsg({ type: "GET_SETTINGS" });
    if (resp?.ok && resp.settings) applySettingsToForm(resp.settings);

    document.querySelectorAll("[data-key]").forEach((el) => {
      const key = el.dataset.key;
      const evName = el.type === "range" || el.tagName === "TEXTAREA" || el.type === "url" ? "input" : "change";
      el.addEventListener(evName, () => {
        const val = el.type === "checkbox" ? el.checked : (el.dataset.num ? Number(el.value) : el.value);
        const badge = document.getElementById(`val-${key}`);
        if (badge) badge.textContent = formatRangeValue(key, val);
        savePartial({ [key]: val });
      });
    });

    document.getElementById("btn-reset")?.addEventListener("click", async () => {
      if (!confirm("Restaurar padrões de leitura, visual, vídeo e OCR? (Sua conexão e conta são mantidas)")) return;
      const r = await sendMsg({ type: "RESET_SETTINGS" });
      if (r?.ok && r.settings) {
        applySettingsToForm(r.settings);
        flashSaved();
      }
    });
  }

  init();
})();
