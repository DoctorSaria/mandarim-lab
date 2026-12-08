(function () {
  "use strict";

  const elHealthPill = document.getElementById("health-pill");
  const elHealthStats = document.getElementById("health-stats");
  const elXrayMode = document.getElementById("opt-xray-mode");
  const elXraySpacing = document.getElementById("opt-xray-spacing");
  const elLegendPreview = document.getElementById("xray-legend-preview");
  const elEnabled = document.getElementById("opt-enabled");
  const elShift = document.getElementById("opt-shift");
  const elZhuyin = document.getElementById("opt-zhuyin");
  const elApiUrl = document.getElementById("opt-api-url");
  const btnSaveUrl = document.getElementById("btn-save-url");
  const btnRefreshHl = document.getElementById("btn-refresh-hl");
  const btnOpenSrs = document.getElementById("btn-open-srs");

  const GRAMMAR_LEGEND = [
    { color: "#a855f7", label: "Pronome/Sujeito" },
    { color: "#e11d48", label: "Verbo" },
    { color: "#f59e0b", label: "Partícula/Estrut." },
    { color: "#3b82f6", label: "Substantivo" },
    { color: "#10b981", label: "Adj./Advérbio" },
    { color: "#06b6d4", label: "Num./Classif." },
  ];

  const SRS_LEGEND = [
    { color: "#22c55e", label: "Dominado" },
    { color: "#f59e0b", label: "Aprendendo" },
    { color: "#3b82f6", label: "Na fila SRS" },
    { color: "#06b6d4", label: "Hanzi parcial" },
    { color: "#64748b", label: "Novo" },
  ];

  function sendMsg(payload) {
    return new Promise((resolve) => {
      chrome.runtime.sendMessage(payload, (resp) => {
        if (chrome.runtime.lastError) {
          resolve({ ok: false, error: chrome.runtime.lastError.message });
          return;
        }
        resolve(resp || { ok: false, error: "Sem resposta" });
      });
    });
  }

  function renderLegend(mode) {
    const items = mode === "grammar" ? GRAMMAR_LEGEND : mode === "srs" ? SRS_LEGEND : [];
    if (items.length === 0) {
      elLegendPreview.innerHTML = "";
      return;
    }
    elLegendPreview.innerHTML = items
      .map(
        (it) =>
          `<span class="leg-chip"><span class="leg-swatch" style="background:${it.color}"></span>${it.label}</span>`
      )
      .join("");
  }

  async function refreshHealth() {
    elHealthPill.textContent = "Verificando...";
    elHealthPill.className = "pill offline";
    const resp = await sendMsg({ type: "CHECK_HEALTH" });
    if (resp.ok && resp.data?.status === "ok") {
      const eng = resp.data.engine || {};
      elHealthPill.textContent = "● Conectado";
      elHealthPill.className = "pill online";
      elHealthStats.textContent = `${eng.hanzi || 0} Hanzi · ${eng.vocab || 0} Palavras HSK · ${eng.cedict || 0} CEDICT`;
    } else {
      elHealthPill.textContent = "○ Offline";
      elHealthPill.className = "pill offline";
      elHealthStats.textContent = "Servidor Go parado. Rode make dev (ou ./bin/api) no terminal.";
    }
  }

  async function updateSettings(partial) {
    const resp = await sendMsg({ type: "UPDATE_SETTINGS", settings: partial });
    if (resp.ok && resp.settings) {
      applyUI(resp.settings);
    }
  }

  function applyUI(s) {
    const mode = ["grammar", "srs", "off"].includes(s.xrayMode) ? s.xrayMode : "grammar";
    elXrayMode.value = mode;
    elXraySpacing.checked = s.xraySpacing !== false;
    elEnabled.checked = Boolean(s.enabled);
    elShift.checked = Boolean(s.requireShift);
    elZhuyin.checked = Boolean(s.showZhuyin);
    elApiUrl.value = s.apiBaseUrl || "http://localhost:8080";
    renderLegend(mode);
  }

  async function init() {
    const resp = await sendMsg({ type: "GET_SETTINGS" });
    if (resp.ok && resp.settings) {
      applyUI(resp.settings);
    }
    await refreshHealth();

    elXrayMode.addEventListener("change", () => updateSettings({ xrayMode: elXrayMode.value }));
    elXraySpacing.addEventListener("change", () => updateSettings({ xraySpacing: elXraySpacing.checked }));
    elEnabled.addEventListener("change", () => updateSettings({ enabled: elEnabled.checked }));
    elShift.addEventListener("change", () => updateSettings({ requireShift: elShift.checked }));
    elZhuyin.addEventListener("change", () => updateSettings({ showZhuyin: elZhuyin.checked }));

    btnSaveUrl.addEventListener("click", async () => {
      await updateSettings({ apiBaseUrl: elApiUrl.value });
      await refreshHealth();
    });

    btnRefreshHl.addEventListener("click", async () => {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      if (tab?.id !== undefined) {
        chrome.tabs.sendMessage(tab.id, { type: "REFRESH_HIGHLIGHTS" }).catch(() => {});
      }
    });

    btnOpenSrs.addEventListener("click", () => {
      const url = (elApiUrl.value || "http://localhost:8080").trim().replace(/\/+$/, "");
      chrome.tabs.create({ url });
    });
  }

  init();
})();
