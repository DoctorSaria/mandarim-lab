(function () {
  "use strict";

  const elHealthPill = document.getElementById("health-pill");
  const elTabActive = document.getElementById("opt-tab-active");
  const elTabStatusLine = document.getElementById("tab-status-line");
  const btnQuickXray = document.getElementById("btn-quick-xray");
  const btnQuickBar = document.getElementById("btn-quick-bar");
  const btnQuickSidebar = document.getElementById("btn-quick-sidebar");
  const btnPopFollow = document.getElementById("btn-pop-follow");
  const btnPopClassic = document.getElementById("btn-pop-classic");
  const elXrayMode = document.getElementById("opt-xray-mode");
  const elSavedMediaCount = document.getElementById("saved-media-count");
  const elSavedMediaList = document.getElementById("saved-media-list");
  const btnOpenMediaLib = document.getElementById("btn-open-media-lib");
  const btnOpenOptions = document.getElementById("btn-open-options");
  const btnOpenTutor = document.getElementById("btn-open-tutor");
  const btnOpenSrs = document.getElementById("btn-open-srs");
  const btnOpenPwa = document.getElementById("btn-open-pwa");

  let latestSettings = {};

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

  function applyUI(s) {
    latestSettings = s || {};
    const mode = ["grammar", "srs", "off"].includes(s.xrayMode) ? s.xrayMode : "grammar";
    if (elXrayMode) elXrayMode.value = mode;
    const isClassic = s.popupMode === "classic";
    btnPopFollow?.classList.toggle("active", !isClassic);
    btnPopClassic?.classList.toggle("active", isClassic);
  }

  async function refreshHealth() {
    if (!elHealthPill) return;
    const resp = await sendMsg({ type: "CHECK_HEALTH" });
    if (resp.ok && resp.data?.status === "ok") {
      elHealthPill.textContent = resp.data.mode === "cloud" ? "☁ OK" : "● OK";
      elHealthPill.className = "pill online";
    } else {
      elHealthPill.textContent = "○ Offline";
      elHealthPill.className = "pill offline";
    }
  }

  async function refreshTabState() {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    if (tab?.id === undefined) return;
    chrome.tabs.sendMessage(tab.id, { type: "GET_TAB_STATE" }, (resp) => {
      if (chrome.runtime.lastError || !resp?.ok) {
        if (elTabStatusLine) elTabStatusLine.textContent = "Recarregue a aba para controles rápidos";
        return;
      }
      if (elTabActive) elTabActive.checked = !resp.tabPaused;
      if (elTabStatusLine) {
        elTabStatusLine.textContent = resp.tabPaused
          ? "Pausado só nesta aba (outras seguem ativas)"
          : "Ativo só nesta aba (Alt+M pausa rápido)";
      }
      btnQuickXray?.classList.toggle("active", !resp.tabPaused && resp.xrayMode !== "off");
      if (btnQuickBar) {
        btnQuickBar.disabled = !resp.hasVideo;
        btnQuickBar.classList.toggle("active", Boolean(resp.hasVideo && !resp.tabPaused && !resp.barHidden));
      }
      if (btnQuickSidebar) {
        btnQuickSidebar.disabled = !resp.hasVideo;
        btnQuickSidebar.classList.toggle("active", Boolean(resp.hasVideo && !resp.tabPaused && resp.sidebarOpen));
      }
    });
  }

  async function refreshSavedMedia() {
    if (!elSavedMediaCount || !elSavedMediaList) return;
    const res = await sendMsg({ type: "MEDIA_LIST_TRACKS" });
    const tracks = Array.isArray(res?.data?.tracks) ? res.data.tracks : [];
    elSavedMediaCount.textContent = `${tracks.length} link(s) com legenda salva`;
    if (!tracks.length) {
      elSavedMediaList.innerHTML = `<span style="font-size:11px;color:#94a3b8;">Abra um vídeo no YouTube/Bilibili e use 📋 Lista ou Alt+S.</span>`;
      return;
    }
    const esc = (v) => String(v || "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
    elSavedMediaList.innerHTML = tracks
      .slice(0, 5)
      .map((t) => {
        const displayTitle = t.song_title || t.title || t.track_key || "";
        const subParts = [];
        if (t.artist) subParts.push(t.artist);
        subParts.push(t.platform === "bilibili" ? "Bilibili" : "YouTube");
        const verTag = t.version_tag && t.version_tag !== "original" ? `<span class="media-ver">${esc(t.version_tag)}</span>` : "";
        const count = Array.isArray(t.cues) ? t.cues.length : 0;
        return `<a class="media-item" href="${esc(t.url)}" target="_blank" rel="noopener noreferrer" title="${esc(t.title || displayTitle)}">
          <div class="media-item-text">
            <span class="media-item-title">${t.platform === "bilibili" ? "📺" : "▶"} ${esc(displayTitle)}</span>
            <span class="media-item-sub">${esc(subParts.join(" · "))}</span>
          </div>
          <div class="media-item-meta">${verTag}<span class="media-cnt">${count}</span></div>
        </a>`;
      })
      .join("");
  }

  async function init() {
    const resp = await sendMsg({ type: "GET_SETTINGS" });
    if (resp.ok && resp.settings) applyUI(resp.settings);
    refreshHealth();
    refreshTabState();
    refreshSavedMedia();

    elTabActive?.addEventListener("change", async () => {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      if (tab?.id === undefined) return;
      chrome.tabs.sendMessage(tab.id, { type: "SET_TAB_PAUSED", paused: !elTabActive.checked }, () => refreshTabState());
    });

    btnQuickXray?.addEventListener("click", async () => {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      if (tab?.id === undefined) return;
      chrome.tabs.sendMessage(tab.id, { type: "TOGGLE_XRAY_QUICK" }, () => {
        refreshTabState();
        sendMsg({ type: "GET_SETTINGS" }).then((r) => { if (r.ok && r.settings) applyUI(r.settings); });
      });
    });

    btnQuickBar?.addEventListener("click", async () => {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      if (tab?.id === undefined) return;
      chrome.tabs.sendMessage(tab.id, { type: "TOGGLE_VIDEO_BAR" }, () => refreshTabState());
    });

    btnQuickSidebar?.addEventListener("click", async () => {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      if (tab?.id === undefined) return;
      chrome.tabs.sendMessage(tab.id, { type: "TOGGLE_VIDEO_SIDEBAR" }, () => refreshTabState());
    });

    btnPopFollow?.addEventListener("click", async () => {
      const r = await sendMsg({ type: "UPDATE_SETTINGS", settings: { popupMode: "follow" } });
      if (r.ok && r.settings) applyUI(r.settings);
    });
    btnPopClassic?.addEventListener("click", async () => {
      const r = await sendMsg({ type: "UPDATE_SETTINGS", settings: { popupMode: "classic" } });
      if (r.ok && r.settings) applyUI(r.settings);
    });
    elXrayMode?.addEventListener("change", async () => {
      const r = await sendMsg({ type: "UPDATE_SETTINGS", settings: { xrayMode: elXrayMode.value } });
      if (r.ok && r.settings) applyUI(r.settings);
      refreshTabState();
    });

    btnOpenOptions?.addEventListener("click", () => sendMsg({ type: "OPEN_OPTIONS_PAGE" }));
    btnOpenMediaLib?.addEventListener("click", () => sendMsg({ type: "OPEN_MEDIA_LIBRARY" }));
    btnOpenTutor?.addEventListener("click", () => sendMsg({ type: "OPEN_TUTOR_TAB" }));
    btnOpenSrs?.addEventListener("click", () => {
      const url = (latestSettings.apiBaseUrl || "http://localhost:18760").trim().replace(/\/+$/, "");
      chrome.tabs.create({ url });
    });
    btnOpenPwa?.addEventListener("click", () => {
      const url = (latestSettings.pwaUrl || "https://doctorsaria.github.io/mandarim-lab/").trim();
      chrome.tabs.create({ url });
    });
  }

  init();
})();
