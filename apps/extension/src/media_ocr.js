(function () {
  "use strict";

  const ext = (globalThis.MandarimLabExt = globalThis.MandarimLabExt || {});
  const CJK_RE = /[\u3400-\u9fff\uf900-\ufaff]/;
  const HOST_ID = "mandarim-lab-media-ocr-host";

  let shadowRoot = null;
  let hostEl = null;
  let ocrToolbarEl = null;
  let ocrOverlayEl = null;
  let cropOverlayEl = null;
  let ytBarEl = null;
  let includeTranslation = true;
  let busyOCR = false;
  let ytObserver = null;
  let ytTimer = null;
  let lastCaptionText = "";
  let currentOCRBlocks = [];

  function sendMsg(payload) {
    if (ext.sendMsg) return ext.sendMsg(payload);
    return new Promise((resolve) => {
      try {
        chrome.runtime.sendMessage(payload, (resp) => {
          if (chrome.runtime.lastError) {
            resolve({ ok: false, error: chrome.runtime.lastError.message });
            return;
          }
          resolve(resp || { ok: false, error: "Sem resposta" });
        });
      } catch (err) {
        resolve({ ok: false, error: err?.message || String(err) });
      }
    });
  }

  function escapeHTML(str) {
    if (str === null || str === undefined) return "";
    return String(str)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function tokenColorClass(tok) {
    if (!tok || !tok.is_chinese) return "xr-plain";
    const mode = ext.state?.settings?.xrayMode || "grammar";
    if (mode === "srs" && ext.xray?.classifySRSClass) {
      return ext.xray.classifySRSClass(tok);
    }
    if (mode === "grammar" && ext.xray?.classifyGrammarClass) {
      return ext.xray.classifyGrammarClass(tok);
    }
    return "xr-default";
  }

  const MEDIA_CSS = `
    :host { all: initial; }
    * { box-sizing: border-box; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; }
    .hidden { display: none !important; }
    .ocr-toolbar {
      position: fixed;
      top: 14px;
      right: 14px;
      z-index: 2147483645;
      display: flex;
      align-items: center;
      gap: 6px;
      flex-wrap: wrap;
      padding: 6px 8px;
      background: rgba(15, 23, 42, 0.94);
      border: 1px solid #334155;
      border-radius: 10px;
      box-shadow: 0 10px 28px rgba(0, 0, 0, 0.55);
      color: #f8fafc;
      font-size: 12px;
      backdrop-filter: blur(8px);
    }
    .ocr-brand { font-weight: 800; color: #fde68a; font-size: 11.5px; margin-right: 2px; }
    .ocr-btn {
      border: 1px solid #334155;
      background: #1e293b;
      color: #f8fafc;
      border-radius: 6px;
      padding: 4px 8px;
      font-size: 11.5px;
      font-weight: 600;
      cursor: pointer;
    }
    .ocr-btn:hover { background: #334155; }
    .ocr-btn.primary { background: #be123c; border-color: #e11d48; color: #fff; }
    .ocr-btn.primary:hover { background: #9f1239; }
    .ocr-btn.active { background: #1d4ed8; border-color: #60a5fa; color: #fff; }
    .ocr-btn:disabled { opacity: 0.6; cursor: wait; }
    .ocr-status { font-size: 11px; color: #94a3b8; max-width: 240px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
    .ocr-status.err { color: #fca5a5; }
    .ocr-overlay {
      position: fixed;
      inset: 0;
      z-index: 2147483640;
      pointer-events: none;
    }
    .ocr-box {
      position: fixed;
      pointer-events: auto;
      background: rgba(10, 15, 29, 0.88);
      border: 1px solid rgba(251, 191, 36, 0.72);
      border-radius: 8px;
      padding: 4px 7px;
      box-shadow: 0 8px 24px rgba(0, 0, 0, 0.55);
      display: flex;
      flex-direction: column;
      gap: 3px;
      min-width: 48px;
    }
    .ocr-tokens {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 4px;
    }
    .ocr-tr {
      font-size: 11px;
      line-height: 1.25;
      color: #e2e8f0;
      background: rgba(15, 23, 42, 0.92);
      border-top: 1px solid #334155;
      padding-top: 2px;
    }
    .tok-btn {
      border: none;
      background: transparent;
      color: #f8fafc;
      font-size: 16px;
      font-weight: 700;
      padding: 1px 4px;
      border-radius: 5px;
      cursor: pointer;
      line-height: 1.2;
    }
    .tok-btn:hover { background: rgba(251, 191, 36, 0.22); }
    .xr-gram-pron { color: #c084fc; }
    .xr-gram-verb { color: #fb7185; }
    .xr-gram-part { color: #fbbf24; }
    .xr-gram-noun { color: #60a5fa; }
    .xr-gram-mod  { color: #34d399; }
    .xr-gram-num  { color: #22d3ee; }
    .xr-srs-review { color: #4ade80; }
    .xr-srs-learning { color: #fbbf24; }
    .xr-srs-new { color: #60a5fa; }
    .xr-srs-partial { color: #22d3ee; }
    .xr-srs-unseen { color: #e2e8f0; }

    .crop-overlay {
      position: fixed;
      inset: 0;
      z-index: 2147483644;
      background: rgba(2, 6, 23, 0.35);
      cursor: crosshair;
    }
    .crop-rect {
      position: fixed;
      border: 2px dashed #fbbf24;
      background: rgba(251, 191, 36, 0.14);
      pointer-events: none;
    }
    .crop-hint {
      position: fixed;
      top: 16px;
      left: 50%;
      transform: translateX(-50%);
      background: #0f172a;
      border: 1px solid #fbbf24;
      color: #fde68a;
      padding: 6px 12px;
      border-radius: 999px;
      font-size: 12px;
      font-weight: 700;
      pointer-events: none;
    }

    .yt-bar {
      position: fixed;
      z-index: 2147483642;
      background: rgba(10, 15, 29, 0.92);
      border: 1px solid rgba(51, 65, 85, 0.95);
      border-radius: 10px;
      padding: 6px 12px;
      box-shadow: 0 10px 28px rgba(0, 0, 0, 0.6);
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 4px;
      max-width: min(820px, calc(100vw - 32px));
      pointer-events: auto;
      backdrop-filter: blur(8px);
    }
    .yt-tokens {
      display: flex;
      flex-wrap: wrap;
      justify-content: center;
      gap: 5px;
    }
    .yt-bar .tok-btn { font-size: 18px; }
    .yt-meta {
      display: flex;
      align-items: center;
      gap: 8px;
      font-size: 11px;
      color: #94a3b8;
    }
  `;

  function ensureHost() {
    if (shadowRoot && hostEl?.isConnected) return;
    hostEl = document.getElementById(HOST_ID);
    if (!hostEl) {
      hostEl = document.createElement("div");
      hostEl.id = HOST_ID;
      document.documentElement.appendChild(hostEl);
    }
    shadowRoot = hostEl.shadowRoot || hostEl.attachShadow({ mode: "open" });
    shadowRoot.innerHTML = `
      <style>${MEDIA_CSS}</style>
      <div id="mlab-ocr-toolbar" class="ocr-toolbar hidden">
        <span class="ocr-brand">📷 OCR Web</span>
        <button id="mlab-ocr-scan" class="ocr-btn primary" type="button" title="Ler todo o vídeo/imagem visível na aba">📷 Ler Tela/Vídeo</button>
        <button id="mlab-ocr-crop" class="ocr-btn" type="button" title="Arrastar mouse em cima da legenda ou balão de mangá">⬚ Recortar Área</button>
        <button id="mlab-ocr-tr" class="ocr-btn active" type="button" title="Incluir tradução automática">🌐 + Traduzir</button>
        <button id="mlab-ocr-clear" class="ocr-btn" type="button" title="Limpar caixas">🧹 Limpar</button>
        <span id="mlab-ocr-status" class="ocr-status"></span>
        <button id="mlab-ocr-close" class="ocr-btn" type="button" title="Fechar barra OCR">✕</button>
      </div>
      <div id="mlab-ocr-overlay" class="ocr-overlay hidden"></div>
      <div id="mlab-crop-overlay" class="crop-overlay hidden">
        <div class="crop-hint">Arraste sobre a imagem/vídeo para ler chinês (ESC cancela)</div>
        <div id="mlab-crop-rect" class="crop-rect hidden"></div>
      </div>
      <div id="mlab-yt-bar" class="yt-bar hidden"></div>
    `;

    ocrToolbarEl = shadowRoot.getElementById("mlab-ocr-toolbar");
    ocrOverlayEl = shadowRoot.getElementById("mlab-ocr-overlay");
    cropOverlayEl = shadowRoot.getElementById("mlab-crop-overlay");
    ytBarEl = shadowRoot.getElementById("mlab-yt-bar");

    shadowRoot.getElementById("mlab-ocr-scan").addEventListener("click", () => scanRegion(null));
    shadowRoot.getElementById("mlab-ocr-crop").addEventListener("click", startCropMode);
    shadowRoot.getElementById("mlab-ocr-tr").addEventListener("click", (e) => {
      includeTranslation = !includeTranslation;
      e.currentTarget.classList.toggle("active", includeTranslation);
    });
    shadowRoot.getElementById("mlab-ocr-clear").addEventListener("click", clearOCRBoxes);
    shadowRoot.getElementById("mlab-ocr-close").addEventListener("click", () => {
      clearOCRBoxes();
      sendMsg({ type: "UPDATE_SETTINGS", settings: { ocrModeEnabled: false } });
    });

    ocrOverlayEl.addEventListener("click", (e) => handleTokenButtonClick(e, currentOCRBlocks));
    ytBarEl.addEventListener("click", handleYTBarClick);
  }

  function setStatus(text, isErr = false) {
    ensureHost();
    const el = shadowRoot.getElementById("mlab-ocr-status");
    if (!el) return;
    el.textContent = text || "";
    el.className = `ocr-status${isErr ? " err" : ""}`;
  }

  function clearOCRBoxes() {
    currentOCRBlocks = [];
    if (ocrOverlayEl) {
      ocrOverlayEl.innerHTML = "";
      ocrOverlayEl.classList.add("hidden");
    }
    setStatus("");
  }

  async function openWordInPopup(sentence, cursorRune, anchorEl) {
    if (!sentence || !ext.popup || !ext.state) return;
    const rect = anchorEl.getBoundingClientRect();
    const resp = await sendMsg({ type: "ANALYZE", text: sentence, cursor: cursorRune || 0 });
    if (!resp.ok || !resp.data?.active_token) {
      setStatus(resp.error || "Falha ao analisar palavra", true);
      return;
    }
    ext.state.currentAnalyze = resp.data;
    ext.state.selectedHanziIndex = 0;
    ext.state.expandedStrokesChar = "";
    ext.state.isPinned = true;
    ext.popup.renderPopup();
    ext.popup.positionPopup(rect.left + Math.min(rect.width / 2, 40), rect.bottom + 4);
  }

  function handleTokenButtonClick(e, blockList) {
    const btn = e.target.closest("[data-block-idx][data-start-rune]");
    if (!btn) return;
    const blockIdx = Number(btn.dataset.blockIdx);
    const startRune = Number(btn.dataset.startRune) || 0;
    const block = blockList[blockIdx];
    if (!block) return;
    openWordInPopup(block.text, startRune, btn);
  }

  function captureViewportImage(cropRect) {
    return new Promise((resolve, reject) => {
      const prevBar = ocrToolbarEl ? ocrToolbarEl.style.visibility : "";
      const prevOverlay = ocrOverlayEl ? ocrOverlayEl.style.visibility : "";
      const prevCrop = cropOverlayEl ? cropOverlayEl.classList.contains("hidden") : true;
      if (ocrToolbarEl) ocrToolbarEl.style.visibility = "hidden";
      if (ocrOverlayEl) ocrOverlayEl.style.visibility = "hidden";
      if (cropOverlayEl) cropOverlayEl.classList.add("hidden");

      requestAnimationFrame(() => {
        setTimeout(async () => {
          try {
            const capResp = await sendMsg({ type: "CAPTURE_VISIBLE_TAB" });
            if (ocrToolbarEl) ocrToolbarEl.style.visibility = prevBar;
            if (ocrOverlayEl) ocrOverlayEl.style.visibility = prevOverlay;
            if (!capResp.ok || !capResp.dataUrl) {
              reject(new Error(capResp.error || "Não foi possível capturar a aba."));
              return;
            }
            if (!cropRect) {
              resolve(capResp.dataUrl);
              return;
            }
            const img = new Image();
            img.onload = () => {
              const scaleX = img.naturalWidth / Math.max(window.innerWidth, 1);
              const scaleY = img.naturalHeight / Math.max(window.innerHeight, 1);
              const sx = Math.max(0, Math.round(cropRect.x * scaleX));
              const sy = Math.max(0, Math.round(cropRect.y * scaleY));
              const sw = Math.max(8, Math.round(cropRect.w * scaleX));
              const sh = Math.max(8, Math.round(cropRect.h * scaleY));
              const canvas = document.createElement("canvas");
              canvas.width = Math.min(sw, img.naturalWidth - sx);
              canvas.height = Math.min(sh, img.naturalHeight - sy);
              const ctx = canvas.getContext("2d");
              ctx.drawImage(img, sx, sy, canvas.width, canvas.height, 0, 0, canvas.width, canvas.height);
              resolve(canvas.toDataURL("image/png"));
            };
            img.onerror = () => reject(new Error("Falha ao recortar captura"));
            img.src = capResp.dataUrl;
          } catch (err) {
            if (ocrToolbarEl) ocrToolbarEl.style.visibility = prevBar;
            if (ocrOverlayEl) ocrOverlayEl.style.visibility = prevOverlay;
            if (!prevCrop && cropOverlayEl) cropOverlayEl.classList.remove("hidden");
            reject(err);
          }
        }, 45);
      });
    });
  }

  async function scanRegion(cropRect) {
    if (busyOCR) return;
    ensureHost();
    busyOCR = true;
    const scanBtn = shadowRoot.getElementById("mlab-ocr-scan");
    const cropBtn = shadowRoot.getElementById("mlab-ocr-crop");
    if (scanBtn) scanBtn.disabled = true;
    if (cropBtn) cropBtn.disabled = true;
    setStatus("Lendo imagem via RapidOCR...");

    try {
      const dataUrl = await captureViewportImage(cropRect);
      const resp = await sendMsg({
        type: "OCR_ANALYZE_IMAGE",
        image_data_url: dataUrl,
        translate: includeTranslation,
        from_lang: "zh",
        to_lang: "en",
      });
      if (!resp.ok) {
        throw new Error(resp.error || "OCR indisponível");
      }
      const blocks = Array.isArray(resp.data?.blocks) ? resp.data.blocks : [];
      renderOCRBlocks(blocks, cropRect);
      setStatus(blocks.length ? `${blocks.length} bloco(s) lido(s)` : "Nenhum Hanzi encontrado", blocks.length === 0);
    } catch (err) {
      setStatus(err?.message || "Erro no OCR", true);
    } finally {
      busyOCR = false;
      if (scanBtn) scanBtn.disabled = false;
      if (cropBtn) cropBtn.disabled = false;
    }
  }

  function renderOCRBlocks(blocks, cropRect) {
    ensureHost();
    currentOCRBlocks = blocks;
    if (!blocks || blocks.length === 0) {
      ocrOverlayEl.innerHTML = "";
      ocrOverlayEl.classList.add("hidden");
      return;
    }

    const baseX = cropRect ? cropRect.x : 0;
    const baseY = cropRect ? cropRect.y : 0;
    const baseW = cropRect ? cropRect.w : window.innerWidth;
    const baseH = cropRect ? cropRect.h : window.innerHeight;

    ocrOverlayEl.classList.remove("hidden");
    ocrOverlayEl.innerHTML = blocks
      .map((b, bIdx) => {
        const left = Math.max(8, Math.min(window.innerWidth - 180, Math.round(baseX + b.nx * baseW)));
        const top = Math.max(54, Math.min(window.innerHeight - 60, Math.round(baseY + b.ny * baseH)));
        const tokens = b.analysis?.tokens || [];
        const toksHTML = tokens.length
          ? tokens
              .map((t) => {
                if (!t.is_chinese) {
                  return `<span style="color:#cbd5e1;font-size:13px;">${escapeHTML(t.text)}</span>`;
                }
                const cls = tokenColorClass(t);
                return `<button class="tok-btn ${cls}" type="button" data-block-idx="${bIdx}" data-start-rune="${t.start_rune || 0}">${escapeHTML(t.text)}</button>`;
              })
              .join("")
          : `<button class="tok-btn" type="button" data-block-idx="${bIdx}" data-start-rune="0">${escapeHTML(b.text)}</button>`;

        const trText = b.translation?.target_text ? `<div class="ocr-tr">${escapeHTML(b.translation.target_text)}</div>` : "";
        return `
          <div class="ocr-box" style="left:${left}px;top:${top}px;">
            <div class="ocr-tokens">${toksHTML}</div>
            ${trText}
          </div>
        `;
      })
      .join("");
  }

  function startCropMode() {
    ensureHost();
    const rectEl = shadowRoot.getElementById("mlab-crop-rect");
    cropOverlayEl.classList.remove("hidden");
    rectEl.classList.add("hidden");
    let startX = 0;
    let startY = 0;
    let dragging = false;

    const cleanup = () => {
      cropOverlayEl.classList.add("hidden");
      rectEl.classList.add("hidden");
      cropOverlayEl.removeEventListener("mousedown", onDown);
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
      window.removeEventListener("keydown", onKey);
    };

    const onKey = (e) => {
      if (e.key === "Escape") cleanup();
    };
    const onDown = (e) => {
      dragging = true;
      startX = e.clientX;
      startY = e.clientY;
      rectEl.classList.remove("hidden");
      rectEl.style.left = `${startX}px`;
      rectEl.style.top = `${startY}px`;
      rectEl.style.width = "0px";
      rectEl.style.height = "0px";
    };
    const onMove = (e) => {
      if (!dragging) return;
      const x = Math.min(startX, e.clientX);
      const y = Math.min(startY, e.clientY);
      const w = Math.abs(e.clientX - startX);
      const h = Math.abs(e.clientY - startY);
      rectEl.style.left = `${x}px`;
      rectEl.style.top = `${y}px`;
      rectEl.style.width = `${w}px`;
      rectEl.style.height = `${h}px`;
    };
    const onUp = (e) => {
      if (!dragging) return;
      dragging = false;
      const x = Math.min(startX, e.clientX);
      const y = Math.min(startY, e.clientY);
      const w = Math.abs(e.clientX - startX);
      const h = Math.abs(e.clientY - startY);
      cleanup();
      if (w >= 16 && h >= 12) {
        scanRegion({ x, y, w, h });
      }
    };

    cropOverlayEl.addEventListener("mousedown", onDown);
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
    window.addEventListener("keydown", onKey);
  }

  // ============================================================================
  // YouTube Real-Time Interactive Captions
  // ============================================================================

  function isYouTubeHost() {
    return location.hostname === "www.youtube.com" || location.hostname === "youtube.com" || location.hostname === "m.youtube.com";
  }

  function extractYouTubeCaptionText() {
    const segs = document.querySelectorAll(".ytp-caption-segment");
    if (!segs || segs.length === 0) return "";
    const parts = [];
    for (const seg of segs) {
      const t = (seg.textContent || "").trim();
      if (t) parts.push(t);
    }
    return parts.join(" ").trim();
  }

  function positionYTBar() {
    if (!ytBarEl) return;
    const player = document.getElementById("movie_player");
    if (!player) {
      ytBarEl.style.left = "50%";
      ytBarEl.style.bottom = "64px";
      ytBarEl.style.transform = "translateX(-50%)";
      return;
    }
    const rect = player.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    ytBarEl.style.left = `${Math.round(rect.left + rect.width / 2)}px`;
    ytBarEl.style.top = `${Math.max(12, Math.round(rect.bottom - 96))}px`;
    ytBarEl.style.bottom = "auto";
    ytBarEl.style.transform = "translate(-50%, -100%)";
  }

  let currentYTAnalyze = null;

  async function refreshYouTubeCaption() {
    const s = ext.state?.settings;
    if (!s?.enabled || s.youtubeCaptionsEnabled === false || !isYouTubeHost()) {
      hideYTBar();
      return;
    }
    const text = extractYouTubeCaptionText();
    if (!text || !CJK_RE.test(text)) {
      return;
    }
    if (text === lastCaptionText && ytBarEl && !ytBarEl.classList.contains("hidden")) {
      positionYTBar();
      return;
    }
    lastCaptionText = text;
    const resp = await sendMsg({ type: "SEGMENT_BATCH", texts: [text] });
    const tokens = resp.ok && resp.data?.results?.[0]?.tokens ? resp.data.results[0].tokens : null;
    currentYTAnalyze = { text, tokens };
    renderYTBar(text, tokens);
  }

  function renderYTBar(text, tokens) {
    ensureHost();
    const list = Array.isArray(tokens) && tokens.length > 0 ? tokens : [{ text, start_rune: 0, is_chinese: true }];
    const toksHTML = list
      .map((t) => {
        if (!t.is_chinese) {
          return `<span style="color:#cbd5e1;font-size:15px;">${escapeHTML(t.text)}</span>`;
        }
        const cls = tokenColorClass(t);
        return `<button class="tok-btn ${cls}" type="button" data-yt-start="${t.start_rune || 0}">${escapeHTML(t.text)}</button>`;
      })
      .join("");

    ytBarEl.innerHTML = `
      <div class="yt-tokens">${toksHTML}</div>
      <div class="yt-meta">
        <span>YouTube Mandarim Lab · Clique em qualquer palavra</span>
        <button class="ocr-btn" id="mlab-yt-tr" type="button" style="padding:1px 6px;font-size:10.5px;">🌐 Traduzir</button>
        <button class="ocr-btn" id="mlab-yt-hide" type="button" style="padding:1px 6px;font-size:10.5px;">✕</button>
      </div>
      <div id="mlab-yt-tr-out" class="ocr-tr hidden" style="border-top:none;background:transparent;"></div>
    `;
    ytBarEl.classList.remove("hidden");
    positionYTBar();
  }

  async function handleYTBarClick(e) {
    const tokBtn = e.target.closest("[data-yt-start]");
    if (tokBtn && currentYTAnalyze?.text) {
      const video = document.querySelector("video");
      if (video && !video.paused) video.pause();
      await openWordInPopup(currentYTAnalyze.text, Number(tokBtn.dataset.ytStart) || 0, tokBtn);
      return;
    }
    if (e.target.id === "mlab-yt-hide") {
      hideYTBar();
      return;
    }
    if (e.target.id === "mlab-yt-tr" && currentYTAnalyze?.text) {
      const out = shadowRoot.getElementById("mlab-yt-tr-out");
      if (!out) return;
      out.textContent = "Traduzindo...";
      out.classList.remove("hidden");
      const resp = await sendMsg({ type: "TRANSLATE", text: currentYTAnalyze.text, from_lang: "zh", to_lang: "en" });
      out.textContent = resp.ok && resp.data?.target_text ? resp.data.target_text : resp.error || "Tradutor offline";
    }
  }

  function hideYTBar() {
    if (ytBarEl) ytBarEl.classList.add("hidden");
  }

  function startYouTubeWatcher() {
    if (!isYouTubeHost()) return;
    if (!ytObserver) {
      ytObserver = new MutationObserver(() => {
        clearTimeout(ytTimer);
        ytTimer = setTimeout(refreshYouTubeCaption, 90);
      });
      if (document.body) {
        ytObserver.observe(document.body, { childList: true, subtree: true, characterData: true });
      }
    }
  }

  function stopYouTubeWatcher() {
    if (ytObserver) {
      ytObserver.disconnect();
      ytObserver = null;
    }
    hideYTBar();
  }

  function syncSettings(settings) {
    ensureHost();
    const showOCR = Boolean(settings?.enabled && settings?.ocrModeEnabled);
    ocrToolbarEl?.classList.toggle("hidden", !showOCR);
    if (!showOCR) {
      clearOCRBoxes();
    }
    if (settings?.enabled && settings?.youtubeCaptionsEnabled !== false && isYouTubeHost()) {
      startYouTubeWatcher();
    } else {
      stopYouTubeWatcher();
    }
  }

  ext.mediaOcr = {
    syncSettings,
    clearOCRBoxes,
  };
})();
