(function () {
  "use strict";

  const elHealthPill = document.getElementById("health-pill");
  const elHealthStats = document.getElementById("health-stats");
  const btnModeLocal = document.getElementById("btn-mode-local");
  const btnModeCloud = document.getElementById("btn-mode-cloud");
  const localConfigBox = document.getElementById("local-config-box");
  const cloudConfigBox = document.getElementById("cloud-config-box");
  const elCloudAuthStatus = document.getElementById("cloud-auth-status");
  const elCloudLoginFields = document.getElementById("cloud-login-fields");
  const elCloudSignedActions = document.getElementById("cloud-signed-actions");
  const elSupabaseUrl = document.getElementById("opt-supabase-url");
  const elSupabaseKey = document.getElementById("opt-supabase-key");
  const elPwaUrl = document.getElementById("opt-pwa-url");
  const elCloudEmail = document.getElementById("opt-cloud-email");
  const elCloudPass = document.getElementById("opt-cloud-pass");
  const btnCloudSignIn = document.getElementById("btn-cloud-signin");
  const btnCloudSignOut = document.getElementById("btn-cloud-signout");

  const elXrayMode = document.getElementById("opt-xray-mode");
  const elXraySpacing = document.getElementById("opt-xray-spacing");
  const elLegendPreview = document.getElementById("xray-legend-preview");
  const elEnabled = document.getElementById("opt-enabled");
  const elShift = document.getElementById("opt-shift");
  const elZhuyin = document.getElementById("opt-zhuyin");
  const elOcrMode = document.getElementById("opt-ocr-mode");
  const elYtCaptions = document.getElementById("opt-yt-captions");
  const elApiUrl = document.getElementById("opt-api-url");
  const btnSaveUrl = document.getElementById("btn-save-url");
  const btnRefreshHl = document.getElementById("btn-refresh-hl");
  const btnOpenSrs = document.getElementById("btn-open-srs");
  const btnOpenPwa = document.getElementById("btn-open-pwa");
  const btnOpenTutor = document.getElementById("btn-open-tutor");
  const elTutorStatus = document.getElementById("tutor-status-line");
  const btnExtractPage = document.getElementById("btn-extract-page");
  const elSavedMediaCount = document.getElementById("saved-media-count");
  const elSavedMediaList = document.getElementById("saved-media-list");
  const btnOpenMediaLib = document.getElementById("btn-open-media-lib");
  const pageConfirmBox = document.getElementById("page-confirm-box");
  const pageConfirmInfo = document.getElementById("page-confirm-info");
  const btnConfirmSendPage = document.getElementById("btn-confirm-send-page");
  let extractedPageText = "";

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

  async function refreshTutorStatus() {
    if (!elTutorStatus) return;
    const tr = await sendMsg({ type: "TUTOR_STATUS" });
    if (tr.ok && tr.data?.configured) {
      elTutorStatus.textContent = `Gemini pronto (${tr.data.model || "flash-lite"} ${tr.data.key_hint || ""})`;
    } else {
      elTutorStatus.textContent = "Configure a chave Gemini em /tutor";
    }
  }

  async function refreshHealth() {
    elHealthPill.textContent = "Verificando...";
    elHealthPill.className = "pill offline";
    const resp = await sendMsg({ type: "CHECK_HEALTH" });
    if (resp.ok && resp.data?.status === "ok") {
      const eng = resp.data.engine || {};
      if (resp.data.mode === "cloud") {
        elHealthPill.textContent = "☁ Nuvem OK";
        elHealthPill.className = "pill online";
        elHealthStats.textContent = `Supabase (${resp.data.email || "autenticado"}) · ${eng.vocab || 0} Palavras HSK carregadas`;
      } else {
        elHealthPill.textContent = "● Local OK";
        elHealthPill.className = "pill online";
        elHealthStats.textContent = `${eng.hanzi || 0} Hanzi · ${eng.vocab || 0} Palavras HSK · ${eng.cedict || 0} CEDICT`;
      }
    } else {
      elHealthPill.textContent = "○ Offline";
      elHealthPill.className = "pill offline";
      elHealthStats.textContent =
        latestSettings.backendMode === "cloud"
          ? resp.error || "Configure SUPABASE_URL, ANON_KEY e entre na conta acima."
          : "Servidor Go parado. Rode make dev (ou alterne para ☁ Nuvem).";
    }
    await refreshTutorStatus();
    await refreshSavedMedia();
  }

  async function refreshSavedMedia() {
    if (!elSavedMediaCount || !elSavedMediaList) return;
    const res = await sendMsg({ type: "MEDIA_LIST_TRACKS" });
    const tracks = Array.isArray(res?.data?.tracks) ? res.data.tracks : [];
    elSavedMediaCount.textContent = `${tracks.length} link(s) com legenda salva`;
    if (!tracks.length) {
      elSavedMediaList.innerHTML = `<span style="font-size:11px;color:#94a3b8;">Abra um vídeo no YouTube ou Bilibili e clique em ✨ IA / Letra no player.</span>`;
      return;
    }
    const esc = (v) => String(v || "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
    elSavedMediaList.innerHTML = tracks
      .slice(0, 5)
      .map(
        (t) =>
          `<a href="${esc(t.url)}" target="_blank" rel="noopener noreferrer" style="display:flex;justify-content:space-between;gap:6px;padding:4px 6px;border-radius:6px;background:rgba(30,41,59,0.7);color:#e2e8f0;text-decoration:none;font-size:11px;">
             <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${t.platform === "bilibili" ? "📺" : "▶"} ${esc(t.title)}</span>
             <span style="color:#94a3b8;flex-shrink:0;">${Array.isArray(t.cues) ? t.cues.length : 0}</span>
           </a>`
      )
      .join("");
  }

  async function updateSettings(partial) {
    const resp = await sendMsg({ type: "UPDATE_SETTINGS", settings: partial });
    if (resp.ok && resp.settings) {
      applyUI(resp.settings);
    }
    return resp;
  }

  function applyUI(s) {
    latestSettings = s || {};
    const isCloud = s.backendMode === "cloud";
    btnModeLocal.classList.toggle("active", !isCloud);
    btnModeCloud.classList.toggle("active", isCloud);
    localConfigBox.classList.toggle("hidden", isCloud);
    cloudConfigBox.classList.toggle("hidden", !isCloud);

    const signedIn = Boolean(s.supabaseSession?.signedIn);
    elCloudLoginFields.classList.toggle("hidden", signedIn);
    elCloudSignedActions.classList.toggle("hidden", !signedIn);
    if (signedIn) {
      elCloudAuthStatus.textContent = `Conectado como ${s.supabaseSession.email || "usuário"}`;
      elCloudAuthStatus.className = "cloud-status ok";
    } else {
      elCloudAuthStatus.textContent = "Entre com sua conta do Mandarim Lab para ler direto do Supabase.";
      elCloudAuthStatus.className = "cloud-status";
    }

    const mode = ["grammar", "srs", "off"].includes(s.xrayMode) ? s.xrayMode : "grammar";
    elXrayMode.value = mode;
    elXraySpacing.checked = s.xraySpacing !== false;
    elEnabled.checked = Boolean(s.enabled);
    elShift.checked = Boolean(s.requireShift);
    elZhuyin.checked = Boolean(s.showZhuyin);
    elOcrMode.checked = Boolean(s.ocrModeEnabled);
    elYtCaptions.checked = s.youtubeCaptionsEnabled !== false;
    elApiUrl.value = s.apiBaseUrl || "http://localhost:18760";
    elSupabaseUrl.value = s.supabaseUrl || "";
    elSupabaseKey.value = s.supabaseAnonKey || "";
    elPwaUrl.value = s.pwaUrl || "https://doctorsaria.github.io/mandarim-lab/";
    renderLegend(mode);
  }

  async function init() {
    const resp = await sendMsg({ type: "GET_SETTINGS" });
    if (resp.ok && resp.settings) {
      applyUI(resp.settings);
    }
    await refreshHealth();

    btnModeLocal.addEventListener("click", async () => {
      await updateSettings({ backendMode: "local" });
      await refreshHealth();
    });
    btnModeCloud.addEventListener("click", async () => {
      await updateSettings({ backendMode: "cloud" });
      await refreshHealth();
    });

    btnCloudSignIn.addEventListener("click", async () => {
      btnCloudSignIn.disabled = true;
      btnCloudSignIn.textContent = "Entrando...";
      const res = await sendMsg({
        type: "CLOUD_SIGN_IN",
        supabaseUrl: elSupabaseUrl.value,
        supabaseAnonKey: elSupabaseKey.value,
        email: elCloudEmail.value,
        password: elCloudPass.value,
      });
      btnCloudSignIn.disabled = false;
      btnCloudSignIn.textContent = "Entrar na Nuvem";
      if (!res.ok) {
        elCloudAuthStatus.textContent = res.error || "Falha no login Supabase";
        elCloudAuthStatus.className = "cloud-status err";
        return;
      }
      elCloudPass.value = "";
      applyUI(res.settings);
      await refreshHealth();
    });

    btnCloudSignOut.addEventListener("click", async () => {
      const res = await sendMsg({ type: "CLOUD_SIGN_OUT" });
      if (res.ok && res.settings) applyUI(res.settings);
      await refreshHealth();
    });

    elPwaUrl.addEventListener("change", () => updateSettings({ pwaUrl: elPwaUrl.value }));
    elSupabaseUrl.addEventListener("change", () => updateSettings({ supabaseUrl: elSupabaseUrl.value }));
    elSupabaseKey.addEventListener("change", () => updateSettings({ supabaseAnonKey: elSupabaseKey.value }));

    elXrayMode.addEventListener("change", () => updateSettings({ xrayMode: elXrayMode.value }));
    elXraySpacing.addEventListener("change", () => updateSettings({ xraySpacing: elXraySpacing.checked }));
    elEnabled.addEventListener("change", () => updateSettings({ enabled: elEnabled.checked }));
    elShift.addEventListener("change", () => updateSettings({ requireShift: elShift.checked }));
    elZhuyin.addEventListener("change", () => updateSettings({ showZhuyin: elZhuyin.checked }));
    elOcrMode.addEventListener("change", () => updateSettings({ ocrModeEnabled: elOcrMode.checked }));
    elYtCaptions.addEventListener("change", () => updateSettings({ youtubeCaptionsEnabled: elYtCaptions.checked }));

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

    btnOpenTutor?.addEventListener("click", () => {
      sendMsg({ type: "OPEN_TUTOR_TAB" });
    });

    btnExtractPage?.addEventListener("click", async () => {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      if (tab?.id === undefined) return;
      chrome.tabs.sendMessage(tab.id, { type: "EXTRACT_PAGE_TEXT" }, (resp) => {
        if (chrome.runtime.lastError || !resp?.ok || !resp.text) {
          if (pageConfirmBox && pageConfirmInfo) {
            pageConfirmBox.classList.remove("hidden");
            pageConfirmInfo.textContent = "Não foi possível ler o texto desta aba (recarregue a página).";
            btnConfirmSendPage?.classList.add("hidden");
          }
          return;
        }
        extractedPageText = resp.text.slice(0, 3500);
        if (pageConfirmBox && pageConfirmInfo) {
          pageConfirmBox.classList.remove("hidden");
          btnConfirmSendPage?.classList.remove("hidden");
          pageConfirmInfo.textContent = `🔒 Serão enviados ${Array.from(extractedPageText).length} chars da aba "${resp.title || "sem título"}" somente agora.`;
        }
      });
    });

    btnConfirmSendPage?.addEventListener("click", () => {
      if (!extractedPageText) return;
      sendMsg({
        type: "OPEN_TUTOR_TAB",
        sentence: extractedPageText,
        source: "Página inteira (confirmada)",
      });
    });

    btnOpenMediaLib?.addEventListener("click", () => {
      sendMsg({ type: "OPEN_MEDIA_LIBRARY" });
    });

    btnOpenSrs.addEventListener("click", () => {
      const url = (elApiUrl.value || "http://localhost:18760").trim().replace(/\/+$/, "");
      chrome.tabs.create({ url });
    });

    btnOpenPwa.addEventListener("click", () => {
      const url = (elPwaUrl.value || "https://doctorsaria.github.io/mandarim-lab/").trim();
      chrome.tabs.create({ url });
    });
  }

  init();
})();
