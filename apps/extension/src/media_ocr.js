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
  let lrLauncherEl = null;
  let lrSidebarEl = null;
  let lrModalEl = null;
  let lrTarget = null; // { platform, videoId, trackKey, canonicalUrl }
  let lrTrackTitle = "";
  let lrTrackArtist = "";
  let lrCues = []; // [{ start_sec, end_sec, zh, pinyin, pt }]
  let lrSourceLabel = ""; // "Salva" | "Bilibili CC" | "YouTube CC" | "Gemini" | "Local"
  let lrActiveCueIdx = -1;
  let lrAutoPause = false;
  let lrAutoPausedForIdx = -1;
  let lrShowPinyin = true;
  let lrShowPT = true;
  let lrSyncMode = false;
  let lrSyncCursor = 0;
  let lrSidebarOpen = false;
  let lrHasSyncedSeed = false;
  let lrSearchCandidates = [];
  let lrTimeTimer = null;
  let lrNavTimer = null;
  let lrLastHref = "";
  let lrLastTrackKey = "";
  let lrPrevVideoTitle = "";
  let lrLastResolvedTitle = "";
  let lrTitleTimer = null;
  let lrBarManuallyHidden = false;
  let lrBoundVideoEl = null;
  let lrEditingCueIdx = -1;
  let lrFullscreenBound = false;
  let lrTTSAudio = null;
  let lrTabPaused = false;
  let lrMoreMenuOpen = false;
  let lrOffsetTotalSec = 0;
  let lrMatchedInfo = null; // { match_type, same_version, match_note, matched_track, identity }
  let lrDragBound = false;
  let lrCustomPos = null; // { xPct, yPct }
  const BAR_POS_KEY = "mlab_lr_bar_pos";
  const lrSegCache = new Map();
  let lrKeyBound = false;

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
      background: rgba(10, 15, 29, var(--lr-bar-alpha, 0.94));
      border: 1px solid rgba(51, 65, 85, 0.95);
      border-radius: 12px;
      padding: 8px 14px;
      box-shadow: 0 12px 30px rgba(0, 0, 0, 0.65);
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 4px;
      max-width: min(var(--lr-bar-max-w, 860px), calc(100vw - 32px));
      pointer-events: auto;
      backdrop-filter: blur(8px);
      transition: background 0.16s ease, border-color 0.16s ease, box-shadow 0.16s ease;
    }
    .yt-bar.style-cinema {
      background: transparent;
      border-color: transparent;
      box-shadow: none;
      backdrop-filter: none;
      padding: 4px 10px 6px;
    }
    .yt-bar.style-cinema:hover,
    .yt-bar.style-cinema.menu-open {
      background: rgba(10, 15, 29, 0.72);
      border-color: rgba(148, 163, 184, 0.28);
      box-shadow: 0 10px 28px rgba(0, 0, 0, 0.45);
      backdrop-filter: blur(8px);
    }
    .yt-bar.style-cinema .tok-btn,
    .yt-bar.style-cinema .lr-pinyin,
    .yt-bar.style-cinema .lr-pt,
    .yt-bar.style-cinema .lr-foreign-line {
      text-shadow: 0 2px 6px rgba(0, 0, 0, 0.95), 0 0 2px rgba(0, 0, 0, 0.98), 0 1px 1px rgba(0, 0, 0, 0.95);
    }
    .yt-bar.style-cinema .yt-meta,
    .yt-bar.style-glass .yt-meta {
      opacity: 0;
      pointer-events: none;
      transition: opacity 0.16s ease;
    }
    .yt-bar.style-cinema:hover .yt-meta,
    .yt-bar.style-cinema.menu-open .yt-meta,
    .yt-bar.style-glass:hover .yt-meta,
    .yt-bar.style-glass.menu-open .yt-meta {
      opacity: 1;
      pointer-events: auto;
    }
    .lr-more-wrap {
      position: relative;
      display: inline-flex;
      align-items: center;
    }
    .lr-more-menu {
      position: absolute;
      bottom: calc(100% + 8px);
      right: 0;
      min-width: 178px;
      background: rgba(11, 17, 32, 0.96);
      border: 1px solid #334155;
      border-radius: 10px;
      padding: 6px;
      box-shadow: 0 14px 32px rgba(0, 0, 0, 0.65);
      display: flex;
      flex-direction: column;
      gap: 4px;
      backdrop-filter: blur(10px);
      z-index: 2147483645;
    }
    .lr-more-row {
      display: flex;
      align-items: center;
      gap: 4px;
      flex-wrap: wrap;
    }
    .lr-more-item {
      width: 100%;
      text-align: left;
      border: 1px solid transparent;
      background: transparent;
      color: #e2e8f0;
      border-radius: 7px;
      padding: 5px 8px;
      font-size: 11.5px;
      font-weight: 600;
      cursor: pointer;
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
    }
    .lr-more-item:hover { background: #1e293b; border-color: #334155; color: #fff; }
    .lr-more-item.active { background: rgba(29, 78, 216, 0.35); border-color: #60a5fa; color: #dbeafe; }
    .lr-more-item.primary { background: rgba(190, 18, 60, 0.25); border-color: rgba(225, 29, 72, 0.5); color: #fecdd3; }
    .lr-more-item.primary:hover { background: #be123c; color: #fff; }
    .lr-more-sep { height: 1px; background: #1e293b; margin: 2px 0; }
    .lr-more-status { font-size: 10px; color: #94a3b8; padding: 2px 6px 0; display: flex; justify-content: space-between; align-items: center; }
    .yt-tokens {
      display: flex;
      flex-wrap: wrap;
      justify-content: center;
      gap: 5px;
    }
    .yt-bar .tok-btn { font-size: var(--lr-zh-px, 20px); }
    .ocr-box {
      background: rgba(10, 15, 29, var(--ocr-alpha, 0.9));
    }
    .ocr-box .tok-btn { font-size: var(--ocr-font-px, 16px); }
    .lr-pinyin {
      font-size: var(--lr-py-px, 13px);
      color: #93c5fd;
      text-align: center;
      line-height: 1.25;
    }
    .lr-pt {
      font-size: var(--lr-pt-px, 13.5px);
      color: #fef3c7;
      text-align: center;
      line-height: 1.3;
    }
    .yt-meta {
      display: flex;
      align-items: center;
      justify-content: center;
      flex-wrap: wrap;
      gap: 5px;
      font-size: 10.5px;
      color: #94a3b8;
      margin-top: 2px;
    }
    .lr-badge {
      padding: 1px 6px;
      border-radius: 999px;
      font-size: 10px;
      font-weight: 700;
      border: 1px solid #334155;
      background: #0f172a;
      color: #cbd5e1;
    }
    .lr-badge.saved {
      border-color: rgba(34, 197, 94, 0.55);
      color: #86efac;
    }
    .lr-launcher {
      position: fixed;
      right: 12px;
      top: 50%;
      transform: translateY(-50%);
      z-index: 2147483641;
      display: flex;
      align-items: center;
      gap: 4px;
      padding: 6px 8px;
      background: rgba(10, 15, 29, 0.84);
      border: 1px solid rgba(251, 191, 36, 0.45);
      border-radius: 999px;
      box-shadow: 0 6px 18px rgba(0, 0, 0, 0.45);
      color: #fef3c7;
      font-size: 12px;
      font-weight: 700;
      backdrop-filter: blur(8px);
      opacity: 0.72;
      transition: opacity 0.18s ease, background 0.18s ease;
    }
    .lr-launcher.is-pill {
      top: auto;
      bottom: 72px;
      right: 16px;
      transform: none;
      opacity: 0.96;
    }
    .lr-launcher.is-pill .lr-dock-acts {
      display: flex;
    }
    .lr-launcher.is-expanded,
    .lr-launcher:hover,
    .lr-launcher:focus-within,
    .lr-launcher.has-match {
      opacity: 1;
      background: rgba(10, 15, 29, 0.96);
      border-color: rgba(251, 191, 36, 0.75);
    }
    .lr-launcher .lr-dock-acts {
      display: none;
      align-items: center;
      gap: 4px;
    }
    .lr-launcher.is-expanded .lr-dock-acts,
    .lr-launcher:hover .lr-dock-acts,
    .lr-launcher:focus-within .lr-dock-acts {
      display: flex;
    }
    .lr-drag-handle {
      cursor: grab;
      user-select: none;
      touch-action: none;
      color: #94a3b8;
      font-size: 12px;
      padding: 1px 4px;
      border-radius: 4px;
      line-height: 1;
    }
    .lr-drag-handle:hover { color: #fde68a; background: rgba(255,255,255,0.08); }
    .lr-drag-handle:active { cursor: grabbing; }
    .lr-reuse-banner {
      display: flex;
      justify-content: space-between;
      align-items: center;
      gap: 8px;
      flex-wrap: wrap;
      padding: 8px 10px;
      border-radius: 9px;
      background: rgba(16, 185, 129, 0.14);
      border: 1px solid rgba(52, 211, 153, 0.45);
      font-size: 11.5px;
      color: #d1fae5;
    }
    .lr-reuse-banner.is-diff {
      background: rgba(251, 191, 36, 0.12);
      border-color: rgba(251, 191, 36, 0.45);
      color: #fef3c7;
    }
    .lr-sidebar {
      position: fixed;
      top: 64px;
      right: 12px;
      bottom: 12px;
      width: min(360px, calc(100vw - 24px));
      z-index: 2147483644;
      background: rgba(11, 17, 32, 0.96);
      border: 1px solid #334155;
      border-radius: 12px;
      box-shadow: 0 16px 40px rgba(0, 0, 0, 0.72);
      display: flex;
      flex-direction: column;
      overflow: hidden;
      color: #f8fafc;
      backdrop-filter: blur(10px);
    }
    .lr-sb-head {
      display: flex;
      justify-content: space-between;
      align-items: center;
      gap: 6px;
      padding: 10px 12px;
      border-bottom: 1px solid #1e293b;
      background: rgba(15, 23, 42, 0.95);
    }
    .lr-sb-head strong { font-size: 13px; color: #fde68a; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .lr-sb-tools {
      display: flex;
      gap: 5px;
      flex-wrap: wrap;
      padding: 7px 10px;
      border-bottom: 1px solid #1e293b;
    }
    .lr-sb-list {
      flex: 1;
      overflow-y: auto;
      padding: 8px;
      display: flex;
      flex-direction: column;
      gap: 6px;
    }
    .lr-cue-row {
      padding: 7px 9px;
      border-radius: 9px;
      border: 1px solid transparent;
      border-left: 3px solid transparent;
      background: rgba(15, 23, 42, 0.45);
      display: flex;
      justify-content: space-between;
      gap: 6px;
      cursor: pointer;
      opacity: 0.52;
      transition: opacity 0.16s ease, border-color 0.14s ease, background 0.14s ease;
    }
    .lr-cue-row:hover { opacity: 0.92; border-color: rgba(71, 85, 105, 0.6); background: rgba(15, 23, 42, 0.8); }
    .lr-cue-row.is-active {
      opacity: 1;
      border-color: rgba(251, 191, 36, 0.28);
      border-left: 3px solid #fbbf24;
      background: rgba(251, 191, 36, 0.10);
    }
    .lr-cue-row.is-editing {
      opacity: 1;
      border-color: #475569;
      background: rgba(15, 23, 42, 0.95);
    }
    .lr-cue-row.is-sync-target {
      opacity: 1;
      border-color: #38bdf8;
      border-left: 3px solid #38bdf8;
      box-shadow: 0 0 0 1px rgba(56, 189, 248, 0.35);
    }
    .lr-cue-main { min-width: 0; flex: 1; }
    .lr-cue-time { font-size: 10.5px; color: #94a3b8; font-variant-numeric: tabular-nums; margin-right: 6px; }
    .lr-cue-zh { font-size: 14.5px; font-weight: 700; color: #f8fafc; line-height: 1.35; }
    .lr-cue-py { font-size: 11px; color: #93c5fd; margin-top: 2px; }
    .lr-cue-pt { font-size: 11.5px; color: #cbd5e1; margin-top: 2px; }
    .lr-cue-acts {
      display: flex;
      flex-direction: column;
      gap: 3px;
      flex-shrink: 0;
      opacity: 0;
      pointer-events: none;
      transition: opacity 0.14s ease;
    }
    .lr-cue-row:hover .lr-cue-acts,
    .lr-cue-row.is-active .lr-cue-acts,
    .lr-cue-row.is-editing .lr-cue-acts,
    .lr-sidebar.is-sync-mode .lr-cue-acts {
      opacity: 1;
      pointer-events: auto;
    }
    .lr-modal-backdrop {
      position: fixed;
      inset: 0;
      z-index: 2147483646;
      background: rgba(2, 6, 23, 0.65);
      display: flex;
      align-items: center;
      justify-content: center;
      padding: 16px;
    }
    .lr-modal {
      width: min(560px, 100%);
      max-height: calc(100vh - 32px);
      overflow-y: auto;
      background: #0f172a;
      border: 1px solid #334155;
      border-radius: 14px;
      padding: 14px 16px;
      color: #f8fafc;
      box-shadow: 0 20px 50px rgba(0, 0, 0, 0.75);
      display: grid;
      gap: 9px;
    }
    .lr-input, .lr-textarea {
      width: 100%;
      background: #0b1120;
      border: 1px solid #334155;
      border-radius: 8px;
      padding: 7px 10px;
      color: #f8fafc;
      font-size: 12.5px;
      font-family: inherit;
    }
    .lr-textarea { min-height: 140px; resize: vertical; line-height: 1.45; }
    .lr-msg { font-size: 11.5px; color: #93c5fd; min-height: 16px; }
    .lr-msg.err { color: #fca5a5; }
    .lr-foreign-line {
      font-size: 16.5px;
      font-style: italic;
      color: #cbd5e1;
      text-align: center;
      line-height: 1.35;
      letter-spacing: 0.01em;
    }
    .lr-offset-bar {
      display: flex;
      align-items: center;
      gap: 4px;
      flex-wrap: wrap;
      padding: 6px 10px;
      border-bottom: 1px solid #1e293b;
      background: rgba(15, 23, 42, 0.55);
      font-size: 10.5px;
      color: #94a3b8;
    }
    .lr-step-title {
      font-size: 11px;
      font-weight: 800;
      text-transform: uppercase;
      letter-spacing: 0.04em;
      color: #fbbf24;
      margin-top: 2px;
    }
    .lr-cand-list {
      display: grid;
      gap: 6px;
      max-height: 170px;
      overflow-y: auto;
    }
    .lr-cand-card {
      text-align: left;
      border: 1px solid #334155;
      background: #0b1120;
      border-radius: 9px;
      padding: 7px 9px;
      color: #f8fafc;
      cursor: pointer;
      display: grid;
      gap: 3px;
    }
    .lr-cand-card:hover {
      border-color: #fbbf24;
      background: rgba(251, 191, 36, 0.08);
    }
    .lr-cand-top {
      display: flex;
      justify-content: space-between;
      align-items: center;
      gap: 6px;
      flex-wrap: wrap;
      font-size: 12px;
    }
    .lr-cand-prev {
      font-size: 11px;
      color: #94a3b8;
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
    }
    .ocr-btn.ok {
      background: rgba(21, 128, 61, 0.35);
      border-color: rgba(74, 222, 128, 0.6);
      color: #bbf7d0;
    }
    .tone-1 { color: #fb7185; }
    .tone-2 { color: #fbbf24; }
    .tone-3 { color: #4ade80; }
    .tone-4 { color: #60a5fa; }
    .tone-5 { color: #94a3b8; }
    .lr-edit-box {
      display: grid;
      gap: 4px;
      margin-top: 4px;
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
      <div id="mlab-lr-launcher" class="lr-launcher hidden" title="Mandarim Lab Estúdio (passe o mouse para expandir · Alt+L legenda)">
        <span id="mlab-lr-status-dot">🎵</span>
        <div class="lr-dock-acts">
          <button id="mlab-lr-toggle-bar" class="ocr-btn" type="button" style="border-radius:999px;padding:3px 7px;" title="Mostrar / ocultar barra de legenda (Alt+L)">💬</button>
          <button id="mlab-lr-open-list" class="ocr-btn" type="button" style="border-radius:999px;padding:3px 7px;" title="Lista de versos">📋</button>
          <button id="mlab-lr-open-studio" class="ocr-btn primary" type="button" style="border-radius:999px;padding:3px 8px;" title="Estúdio de letras / IA">✨ IA</button>
        </div>
      </div>
      <aside id="mlab-lr-sidebar" class="lr-sidebar hidden"></aside>
      <div id="mlab-lr-modal" class="lr-modal-backdrop hidden"></div>
    `;

    ocrToolbarEl = shadowRoot.getElementById("mlab-ocr-toolbar");
    ocrOverlayEl = shadowRoot.getElementById("mlab-ocr-overlay");
    cropOverlayEl = shadowRoot.getElementById("mlab-crop-overlay");
    ytBarEl = shadowRoot.getElementById("mlab-yt-bar");
    lrLauncherEl = shadowRoot.getElementById("mlab-lr-launcher");
    lrSidebarEl = shadowRoot.getElementById("mlab-lr-sidebar");
    lrModalEl = shadowRoot.getElementById("mlab-lr-modal");

    if (!lrCustomPos) {
      try {
        const saved = JSON.parse(localStorage.getItem(BAR_POS_KEY) || "null");
        if (saved && Number.isFinite(saved.xPct) && Number.isFinite(saved.yPct)) {
          lrCustomPos = saved;
        }
      } catch {}
    }
    bindDragHandle();

    shadowRoot.getElementById("mlab-lr-status-dot").style.cursor = "pointer";
    shadowRoot.getElementById("mlab-lr-status-dot").addEventListener("click", () => {
      lrLauncherEl?.classList.toggle("is-expanded");
    });
    shadowRoot.getElementById("mlab-lr-toggle-bar").addEventListener("click", () => {
      lrBarManuallyHidden = !lrBarManuallyHidden;
      if (lrBarManuallyHidden) {
        hideYTBar();
      } else {
        syncVideoTimeLoop();
      }
    });
    shadowRoot.getElementById("mlab-lr-open-list").addEventListener("click", () => {
      lrSidebarOpen = !lrSidebarOpen;
      renderSidebar();
    });
    shadowRoot.getElementById("mlab-lr-open-studio").addEventListener("click", openStudioModal);
    lrSidebarEl.addEventListener("click", handleSidebarClick);
    lrModalEl.addEventListener("click", handleModalClick);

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
    document.addEventListener("mousedown", (e) => {
      if (!lrMoreMenuOpen) return;
      if (e.composedPath && e.composedPath().includes(ytBarEl)) return;
      lrMoreMenuOpen = false;
      if (currentYTAnalyze?.cue && ytBarEl && !ytBarEl.classList.contains("hidden")) {
        renderYTBar(currentYTAnalyze.cue, currentYTAnalyze.tokens, currentYTAnalyze.hasZh);
      }
    });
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
        to_lang: ext.state?.settings?.ocrTargetLang || "pt",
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
  // Language Reactor Studio (YouTube + YouTube Music + Bilibili)
  // ============================================================================

  function mediaUtils() {
    return ext.mediaUtils || null;
  }

  function detectTarget() {
    const mu = mediaUtils();
    return mu ? mu.detectVideoTarget(location.href) : null;
  }

  function isSupportedVideoHost() {
    const h = (location.hostname || "").toLowerCase().replace(/^www\./, "").replace(/^m\./, "");
    return h === "youtube.com" || h === "music.youtube.com" || h === "youtu.be" || h.endsWith("bilibili.com");
  }

  function isSupportedVideoPage() {
    return Boolean(detectTarget());
  }

  function getActiveVideoEl() {
    return document.querySelector("#movie_player video, .bpx-player-video-wrap video, video");
  }

  function onVideoPlayStateChange() {
    if (!ytBarEl || ytBarEl.classList.contains("hidden")) return;
    const btn = shadowRoot?.querySelector('[data-lr-act="playpause"]');
    const video = getActiveVideoEl();
    if (btn && video) {
      btn.textContent = video.paused ? "▶" : "⏸";
      btn.title = video.paused ? "Reproduzir vídeo" : "Pausar vídeo";
    }
  }

  function bindVideoElEvents() {
    const video = getActiveVideoEl();
    if (video === lrBoundVideoEl) return;
    if (lrBoundVideoEl) {
      lrBoundVideoEl.removeEventListener("play", onVideoPlayStateChange);
      lrBoundVideoEl.removeEventListener("pause", onVideoPlayStateChange);
    }
    lrBoundVideoEl = video || null;
    if (lrBoundVideoEl) {
      lrBoundVideoEl.addEventListener("play", onVideoPlayStateChange);
      lrBoundVideoEl.addEventListener("pause", onVideoPlayStateChange);
    }
  }

  function renderColoredPinyinHTML(pinyin) {
    const raw = String(pinyin || "");
    if (!raw) return "";
    if (ext.state?.settings?.lrColoredPinyin === false) return escapeHTML(raw);
    const mu = mediaUtils();
    if (!mu?.tokenizePinyinTones) return escapeHTML(raw);
    return mu
      .tokenizePinyinTones(raw)
      .map((tok) => (tok.tone > 0 ? `<span class="tone-${tok.tone}">${escapeHTML(tok.text)}</span>` : escapeHTML(tok.text)))
      .join("");
  }

  async function speakCuePutonghua(text) {
    const phrase = String(text || "").trim();
    if (!phrase) return;
    const video = getActiveVideoEl();
    if (video && !video.paused) video.pause();
    try {
      if (lrTTSAudio) {
        lrTTSAudio.pause();
        lrTTSAudio = null;
      }
    } catch {}
    const resp = await sendMsg({ type: "FETCH_TTS", text: phrase });
    if (resp?.ok && resp.dataUrl) {
      try {
        lrTTSAudio = new Audio(resp.dataUrl);
        await lrTTSAudio.play();
        return;
      } catch {}
    }
    // Fallback para síntese local zh-CN caso servidor esteja offline
    try {
      if ("speechSynthesis" in window) {
        window.speechSynthesis.cancel();
        const u = new SpeechSynthesisUtterance(phrase);
        u.lang = "zh-CN";
        u.rate = 0.92;
        window.speechSynthesis.speak(u);
      }
    } catch {}
  }

  function cleanDocTitle() {
    return (document.title || "")
      .replace(/^\(\d+\)\s*/, "")
      .replace(/\s*[-–|]\s*(YouTube Music|YouTube|哔哩哔哩.*|Bilibili.*)$/i, "")
      .trim();
  }

  function getPageVideoTitle() {
    const docTitle = cleanDocTitle();
    const sels = [
      "h1.ytd-watch-metadata yt-formatted-string",
      "h1.ytd-video-primary-info-renderer",
      "ytmusic-player-bar .title",
      "h1.video-title",
      ".video-title",
    ];
    let h1Title = "";
    for (const sel of sels) {
      const el = document.querySelector(sel);
      const t = (el?.textContent || "").trim();
      if (t) {
        h1Title = t;
        break;
      }
    }
    // Evita usar título antigo do SPA se o h1 ainda não atualizou mas document.title já mudou.
    if (h1Title && lrPrevVideoTitle && h1Title === lrPrevVideoTitle && docTitle && docTitle !== lrPrevVideoTitle) {
      lrLastResolvedTitle = docTitle;
      return docTitle;
    }
    const chosen = h1Title || docTitle;
    if (chosen && chosen !== lrPrevVideoTitle) {
      lrLastResolvedTitle = chosen;
    }
    return chosen;
  }

  function extractPageDescriptionLyrics() {
    const sels = [
      "#description-inline-expander",
      "ytd-text-inline-expander#description-inline-expander",
      "#description",
      ".basic-desc-info",
      ".desc-info-text",
    ];
    for (const sel of sels) {
      const el = document.querySelector(sel);
      const txt = (el?.innerText || el?.textContent || "").trim();
      if (txt && CJK_RE.test(txt)) {
        // Keep only lines containing Chinese characters or LRC timestamps
        const lines = txt
          .split(/\r?\n/)
          .map((l) => l.trim())
          .filter((l) => l && (CJK_RE.test(l) || /\[\d{1,2}:\d{2}/.test(l)));
        if (lines.length) return lines.slice(0, 120).join("\n");
      }
    }
    return "";
  }

  function extractNativeCaptionText() {
    const ytSegs = document.querySelectorAll(".ytp-caption-segment");
    if (ytSegs.length) {
      return [...ytSegs].map((s) => (s.textContent || "").trim()).filter(Boolean).join(" ").trim();
    }
    const biliSegs = document.querySelectorAll(".bpx-player-subtitle-panel-text, .bilibili-player-video-subtitle-item-text");
    if (biliSegs.length) {
      return [...biliSegs].map((s) => (s.textContent || "").trim()).filter(Boolean).join(" ").trim();
    }
    return "";
  }

  function getPageChannelName() {
    const sels = [
      "#channel-name a",
      "ytd-channel-name a",
      "ytmusic-player-bar .byline a",
      ".up-name",
      ".staff-name",
    ];
    for (const sel of sels) {
      const el = document.querySelector(sel);
      const t = (el?.textContent || "").trim();
      if (t) return t;
    }
    return "";
  }

  function loadCustomBarPos() {
    if (lrCustomPos && Number.isFinite(lrCustomPos.xPct) && Number.isFinite(lrCustomPos.yPct)) {
      return lrCustomPos;
    }
    return null;
  }

  function saveCustomBarPos(pos) {
    lrCustomPos = pos;
    try {
      if (pos) localStorage.setItem(BAR_POS_KEY, JSON.stringify(pos));
      else localStorage.removeItem(BAR_POS_KEY);
    } catch {}
  }

  function bindDragHandle() {
    if (lrDragBound || !ytBarEl) return;
    lrDragBound = true;
    let dragging = false;
    let offsetX = 0;
    let offsetY = 0;

    ytBarEl.addEventListener("pointerdown", (e) => {
      const handle = e.target.closest("[data-lr-drag]");
      if (!handle) return;
      e.preventDefault();
      e.stopPropagation();
      const rect = ytBarEl.getBoundingClientRect();
      dragging = true;
      offsetX = e.clientX - (rect.left + rect.width / 2);
      offsetY = e.clientY - (rect.top + rect.height / 2);
      handle.setPointerCapture?.(e.pointerId);
    });

    ytBarEl.addEventListener("dblclick", (e) => {
      if (!e.target.closest("[data-lr-drag]")) return;
      saveCustomBarPos(null);
      positionYTBar();
    });

    window.addEventListener("pointermove", (e) => {
      if (!dragging || !ytBarEl) return;
      const vw = Math.max(window.innerWidth, 320);
      const vh = Math.max(window.innerHeight, 240);
      const cx = Math.max(40, Math.min(vw - 40, e.clientX - offsetX));
      const cy = Math.max(30, Math.min(vh - 30, e.clientY - offsetY));
      const pos = { xPct: cx / vw, yPct: cy / vh };
      lrCustomPos = pos;
      ytBarEl.style.left = `${Math.round(cx)}px`;
      ytBarEl.style.top = `${Math.round(cy)}px`;
      ytBarEl.style.bottom = "auto";
      ytBarEl.style.transform = "translate(-50%, -50%)";
    });

    window.addEventListener("pointerup", () => {
      if (!dragging) return;
      dragging = false;
      if (lrCustomPos) saveCustomBarPos(lrCustomPos);
    });
  }

  function positionYTBar() {
    if (!ytBarEl) return;
    const custom = loadCustomBarPos();
    if (custom) {
      const vw = Math.max(window.innerWidth, 320);
      const vh = Math.max(window.innerHeight, 240);
      const cx = Math.max(40, Math.min(vw - 40, custom.xPct * vw));
      const cy = Math.max(30, Math.min(vh - 30, custom.yPct * vh));
      ytBarEl.style.left = `${Math.round(cx)}px`;
      ytBarEl.style.top = `${Math.round(cy)}px`;
      ytBarEl.style.bottom = "auto";
      ytBarEl.style.transform = "translate(-50%, -50%)";
      return;
    }
    const player =
      document.getElementById("movie_player") ||
      document.querySelector(".bpx-player-video-area") ||
      getActiveVideoEl();
    if (!player) {
      ytBarEl.style.left = "50%";
      ytBarEl.style.bottom = "64px";
      ytBarEl.style.top = "auto";
      ytBarEl.style.transform = "translateX(-50%)";
      return;
    }
    const rect = player.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    ytBarEl.style.left = `${Math.round(rect.left + rect.width / 2)}px`;
    ytBarEl.style.top = `${Math.max(24, Math.round(rect.bottom - 88))}px`;
    ytBarEl.style.bottom = "auto";
    ytBarEl.style.transform = "translate(-50%, -100%)";
  }

  let currentYTAnalyze = null;

  async function segmentTextCached(text) {
    if (!text) return null;
    if (lrSegCache.has(text)) return lrSegCache.get(text);
    const resp = await sendMsg({ type: "SEGMENT_BATCH", texts: [text] });
    const tokens = resp.ok && resp.data?.results?.[0]?.tokens ? resp.data.results[0].tokens : null;
    if (tokens) {
      if (lrSegCache.size > 160) lrSegCache.clear();
      lrSegCache.set(text, tokens);
    }
    return tokens;
  }

  async function showCueOnBar(cue, cueIdx = -1) {
    ensureHost();
    const text = cue?.zh || "";
    if (!text) return;
    const mu = mediaUtils();
    const hasZh = mu ? mu.hasHanzi(text) : CJK_RE.test(text);
    const tokens = hasZh ? await segmentTextCached(text) : null;
    currentYTAnalyze = { text, tokens, cue, cueIdx, hasZh };
    renderYTBar(cue, tokens, hasZh);
  }

  function renderYTBar(cue, tokens, hasZhOverride) {
    ensureHost();
    const text = cue?.zh || "";
    const mu = mediaUtils();
    const hasZh = typeof hasZhOverride === "boolean" ? hasZhOverride : (mu ? mu.hasHanzi(text) : CJK_RE.test(text));
    let mainHTML = "";
    let pyHTML = "";
    let ptHTML = "";

    if (!hasZh) {
      // Verso 100% em outro idioma: exibe no original discreto, SEM Pinyin e SEM tradução.
      mainHTML = `<div class="lr-foreign-line">${escapeHTML(text)}</div>`;
    } else {
      const list = Array.isArray(tokens) && tokens.length > 0 ? tokens : [{ text, start_rune: 0, is_chinese: true }];
      const toksHTML = list
        .map((t) => {
          if (!t.is_chinese) {
            return `<span style="color:#cbd5e1;font-size:17px;">${escapeHTML(t.text)}</span>`;
          }
          const cls = tokenColorClass(t);
          return `<button class="tok-btn ${cls}" type="button" data-yt-start="${t.start_rune || 0}">${escapeHTML(t.text)}</button>`;
        })
        .join("");
      mainHTML = `<div class="yt-tokens">${toksHTML}</div>`;
      pyHTML = lrShowPinyin && cue?.pinyin ? `<div class="lr-pinyin">${renderColoredPinyinHTML(cue.pinyin)}</div>` : "";
      ptHTML = lrShowPT && cue?.pt ? `<div class="lr-pt">${escapeHTML(cue.pt)}</div>` : "";
    }

    const video = getActiveVideoEl();
    const isPaused = Boolean(video?.paused);
    const badgeCls = lrSourceLabel === "Salva" ? "lr-badge saved" : "lr-badge";
    const badgeLabel =
      lrSourceLabel === "Salva"
        ? "✓ Salva"
        : lrSourceLabel === "gemini_video"
          ? "🎬 Gemini Vídeo"
          : lrSourceLabel;
    const badgeTxt = badgeLabel ? `<span class="${badgeCls}">${escapeHTML(badgeLabel)}</span>` : "";

    const barStyle = ext.state?.settings?.lrBarStyle || "cinema";
    const styleCls = barStyle === "always" ? "style-always" : barStyle === "glass" ? "style-glass" : "style-cinema";
    ytBarEl.classList.remove("style-cinema", "style-glass", "style-always", "menu-open");
    ytBarEl.classList.add(styleCls);
    if (lrMoreMenuOpen) ytBarEl.classList.add("menu-open");

    const moreMenuHTML = lrMoreMenuOpen
      ? `<div class="lr-more-menu" role="menu">
           <div class="lr-more-row">
             <button class="ocr-btn ${lrShowPinyin ? "active" : ""}" data-lr-act="toggle-py" type="button" style="flex:1;padding:3px 6px;font-size:11px;">Py</button>
             <button class="ocr-btn ${lrShowPT ? "active" : ""}" data-lr-act="toggle-pt" type="button" style="flex:1;padding:3px 6px;font-size:11px;">PT</button>
             <button class="ocr-btn ${lrAutoPause ? "active" : ""}" data-lr-act="autopause" type="button" style="flex:1;padding:3px 6px;font-size:11px;" title="Auto-pausar no fim de cada verso">Auto⏸</button>
           </div>
           ${hasZh ? `<button class="lr-more-item" data-lr-act="tr" type="button"><span>🌐 Traduzir verso</span></button>` : ""}
           <button class="lr-more-item" data-lr-act="list" type="button"><span>📋 Lista</span><span style="opacity:.65;font-size:10px;">Alt+S</span></button>
           <button class="lr-more-item primary" data-lr-act="studio" type="button"><span>✨ IA / Letra</span></button>
           <div class="lr-more-sep"></div>
           ${badgeTxt ? `<div class="lr-more-status"><span>Fonte</span>${badgeTxt}</div>` : ""}
           <button class="lr-more-item" data-lr-act="hide" type="button"><span>✕ Ocultar legenda</span><span style="opacity:.65;font-size:10px;">Alt+L</span></button>
         </div>`
      : "";

    ytBarEl.innerHTML = `
      ${mainHTML}
      ${pyHTML}
      ${ptHTML}
      <div class="yt-meta">
        <span class="lr-drag-handle" data-lr-drag="1" title="Arraste para mover a legenda (duplo clique volta ao padrão)">⋮⋮</span>
        <button class="ocr-btn" data-lr-act="prev" type="button" title="Verso anterior (A)">◀</button>
        <button class="ocr-btn" data-lr-act="playpause" type="button" title="${isPaused ? "Reproduzir vídeo" : "Pausar vídeo"}">${isPaused ? "▶" : "⏸"}</button>
        <button class="ocr-btn" data-lr-act="repeat" type="button" title="Repetir verso (S)">↻</button>
        <button class="ocr-btn" data-lr-act="next" type="button" title="Próximo verso (D)">▶|</button>
        ${hasZh ? `<button class="ocr-btn" data-lr-act="speak" type="button" title="Ouvir pronúncia falada Putonghua">🔊</button>` : ""}
        <div class="lr-more-wrap">
          <button class="ocr-btn ${lrMoreMenuOpen ? "active" : ""}" data-lr-act="more" type="button" title="Mais opções">⋯</button>
          ${moreMenuHTML}
        </div>
      </div>
      <div id="mlab-yt-tr-out" class="ocr-tr hidden" style="border-top:none;background:transparent;"></div>
    `;
    ytBarEl.classList.remove("hidden");
    positionYTBar();
  }

  function jumpToCue(idx) {
    if (!lrCues.length) return;
    const clamped = Math.max(0, Math.min(lrCues.length - 1, idx));
    const video = getActiveVideoEl();
    const cue = lrCues[clamped];
    if (video && cue) {
      lrAutoPausedForIdx = -1;
      video.currentTime = Math.max(0, Number(cue.start_sec) || 0);
      video.play().catch(() => {});
    }
    lrActiveCueIdx = clamped;
    showCueOnBar(cue, clamped);
    highlightSidebarActive();
  }

  function stampCurrentTimeOnSyncCue() {
    const video = getActiveVideoEl();
    if (!video || !lrCues.length) return;
    const idx = Math.max(0, Math.min(lrCues.length - 1, lrSyncCursor));
    const now = Math.round((video.currentTime || 0) * 100) / 100;
    lrCues[idx].start_sec = now;
    if (idx > 0 && lrCues[idx - 1].start_sec < now) {
      lrCues[idx - 1].end_sec = now;
    }
    if (idx + 1 < lrCues.length && lrCues[idx + 1].start_sec > now) {
      lrCues[idx].end_sec = lrCues[idx + 1].start_sec;
    } else {
      lrCues[idx].end_sec = Math.round((now + 4.0) * 100) / 100;
    }
    lrSyncCursor = Math.min(lrCues.length - 1, idx + 1);
    lrActiveCueIdx = idx;
    renderSidebar();
  }

  async function saveCurrentTrack(msgEl) {
    if (!lrTarget) return;
    const title = lrTrackTitle || getPageVideoTitle() || lrTarget.trackKey;
    const video = getActiveVideoEl();
    const track = {
      track_key: lrTarget.trackKey,
      platform: lrTarget.platform,
      video_id: lrTarget.videoId,
      url: lrTarget.canonicalUrl,
      title,
      artist: lrTrackArtist || "",
      source: lrSourceLabel || "custom",
      duration_sec: video ? Math.round(video.duration || 0) : 0,
      cues: lrCues,
    };
    const resp = await sendMsg({ type: "MEDIA_SAVE_TRACK", track });
    if (resp.ok) {
      lrSourceLabel = "Salva";
      lrOffsetTotalSec = 0;
      if (msgEl) {
        msgEl.textContent = "✓ Link e legenda salvos! Sempre carregará ao abrir este vídeo.";
        msgEl.className = "lr-msg";
      }
      updateLauncherDot();
      syncMediaBadge();
      renderSidebar();
      if (currentYTAnalyze?.cue) renderYTBar(currentYTAnalyze.cue, currentYTAnalyze.tokens);
    } else if (msgEl) {
      msgEl.textContent = resp.error || "Falha ao salvar legenda.";
      msgEl.className = "lr-msg err";
    }
  }

  function syncMediaBadge() {
    if (ext.state?.tabPaused || lrTabPaused) {
      sendMsg({ type: "SET_TAB_BADGE", kind: "paused" });
      return;
    }
    if (lrTarget && lrSourceLabel === "Salva") {
      sendMsg({ type: "SET_TAB_BADGE", kind: "saved" });
      return;
    }
    if (lrTarget && lrMatchedInfo?.matched_track?.cues?.length) {
      sendMsg({ type: "SET_TAB_BADGE", kind: "match" });
      return;
    }
    sendMsg({ type: "SET_TAB_BADGE", kind: "clear" });
  }

  function updateLauncherDot() {
    const dot = shadowRoot?.getElementById("mlab-lr-status-dot");
    if (!dot) return;
    dot.textContent = lrSourceLabel === "Salva" ? "✅" : lrCues.length ? "📜" : "🎵";
  }

  async function handleYTBarClick(e) {
    const tokBtn = e.target.closest("[data-yt-start]");
    if (tokBtn && currentYTAnalyze?.text) {
      const video = getActiveVideoEl();
      if (ext.state?.settings?.lrAutoPauseOnWordClick !== false && video && !video.paused) video.pause();
      await openWordInPopup(currentYTAnalyze.text, Number(tokBtn.dataset.ytStart) || 0, tokBtn);
      return;
    }
    const actBtn = e.target.closest("[data-lr-act]");
    if (!actBtn) return;
    const act = actBtn.dataset.lrAct;
    if (act === "more") {
      lrMoreMenuOpen = !lrMoreMenuOpen;
      if (currentYTAnalyze?.cue) renderYTBar(currentYTAnalyze.cue, currentYTAnalyze.tokens, currentYTAnalyze.hasZh);
      return;
    }
    if (act === "hide") {
      lrMoreMenuOpen = false;
      lrBarManuallyHidden = true;
      return hideYTBar();
    }
    if (act === "playpause") {
      const video = getActiveVideoEl();
      if (video) {
        if (video.paused) video.play().catch(() => {});
        else video.pause();
        onVideoPlayStateChange();
      }
      return;
    }
    if (act === "speak" && currentYTAnalyze?.text) {
      return speakCuePutonghua(currentYTAnalyze.text);
    }
    if (act === "prev") return jumpToCue(lrActiveCueIdx >= 0 ? lrActiveCueIdx - 1 : 0);
    if (act === "repeat") return jumpToCue(lrActiveCueIdx >= 0 ? lrActiveCueIdx : 0);
    if (act === "next") return jumpToCue(lrActiveCueIdx >= 0 ? lrActiveCueIdx + 1 : 0);
    if (act === "autopause") {
      lrAutoPause = !lrAutoPause;
      lrAutoPausedForIdx = -1;
      if (currentYTAnalyze?.cue) renderYTBar(currentYTAnalyze.cue, currentYTAnalyze.tokens);
      return;
    }
    if (act === "toggle-py") {
      lrShowPinyin = !lrShowPinyin;
      if (currentYTAnalyze?.cue) renderYTBar(currentYTAnalyze.cue, currentYTAnalyze.tokens);
      return;
    }
    if (act === "toggle-pt") {
      lrShowPT = !lrShowPT;
      if (currentYTAnalyze?.cue) renderYTBar(currentYTAnalyze.cue, currentYTAnalyze.tokens);
      return;
    }
    if (act === "list") {
      lrMoreMenuOpen = false;
      lrSidebarOpen = !lrSidebarOpen;
      renderSidebar();
      return;
    }
    if (act === "studio") {
      lrMoreMenuOpen = false;
      return openStudioModal();
    }
    if (act === "tr" && currentYTAnalyze?.text) {
      lrMoreMenuOpen = false;
      if (currentYTAnalyze?.cue) renderYTBar(currentYTAnalyze.cue, currentYTAnalyze.tokens, currentYTAnalyze.hasZh);
      const out = shadowRoot.getElementById("mlab-yt-tr-out");
      if (!out) return;
      out.textContent = "Traduzindo...";
      out.classList.remove("hidden");
      const resp = await sendMsg({ type: "TRANSLATE", text: currentYTAnalyze.text, from_lang: "zh", to_lang: "pt" });
      out.textContent = resp.ok && resp.data?.target_text ? resp.data.target_text : resp.error || "Tradutor offline";
    }
  }

  function renderSidebar() {
    ensureHost();
    if (!lrSidebarEl) return;
    lrSidebarEl.classList.toggle("hidden", !lrSidebarOpen);
    lrSidebarEl.classList.toggle("is-sync-mode", Boolean(lrSyncMode));
    if (!lrSidebarOpen) return;
    const mu = mediaUtils();
    const title = lrTrackTitle || getPageVideoTitle() || "Transcrição / Letra";
    const rowsHTML = lrCues.length
      ? lrCues
          .map((c, idx) => {
            const isEditing = lrEditingCueIdx === idx;
            const cls = [
              "lr-cue-row",
              idx === lrActiveCueIdx ? "is-active" : "",
              isEditing ? "is-editing" : "",
              lrSyncMode && idx === lrSyncCursor ? "is-sync-target" : "",
            ]
              .filter(Boolean)
              .join(" ");
            const muLocal = mediaUtils();
            const hasZh = muLocal ? muLocal.hasHanzi(c.zh || "") : CJK_RE.test(c.zh || "");
            return `
              <div class="${cls}" data-cue-idx="${idx}">
                <div class="lr-cue-main">
                  ${
                    isEditing
                      ? `<div class="lr-edit-box" data-edit-box="${idx}">
                           <input class="lr-input" type="text" data-edit-zh="${idx}" value="${escapeHTML(c.zh || "")}" placeholder="Chinês / texto original" />
                           <input class="lr-input" type="text" data-edit-pt="${idx}" value="${escapeHTML(c.pt || "")}" placeholder="Tradução PT-BR (opcional)" />
                           <div style="display:flex;gap:4px;">
                             <button class="ocr-btn ok" type="button" data-save-edit="${idx}">✓ Aplicar</button>
                             <button class="ocr-btn" type="button" data-cancel-edit="${idx}">Cancelar</button>
                           </div>
                         </div>`
                      : `<div>
                           <span class="lr-cue-time">${mu ? mu.formatTimestamp(c.start_sec) : "00:00"}</span>
                           <span class="lr-cue-zh">${escapeHTML(c.zh || "")}</span>
                         </div>
                         ${c.pinyin ? `<div class="lr-cue-py">${renderColoredPinyinHTML(c.pinyin)}</div>` : ""}
                         ${c.pt ? `<div class="lr-cue-pt">${escapeHTML(c.pt)}</div>` : ""}`
                  }
                </div>
                <div class="lr-cue-acts">
                  ${lrSyncMode ? `<button class="ocr-btn" type="button" data-sync-cue="${idx}" title="Marcar tempo atual aqui (T)">⏱</button>` : ""}
                  ${hasZh ? `<button class="ocr-btn" type="button" data-speak-cue="${idx}" title="Ouvir pronúncia falada Putonghua">🔊</button>` : ""}
                  <button class="ocr-btn" type="button" data-edit-cue="${idx}" title="Editar texto deste verso">✏️</button>
                  <button class="ocr-btn" type="button" data-game-cue="${idx}" title="Enviar verso para Minhas Frases nos Jogos">🎮</button>
                </div>
              </div>`;
          })
          .join("")
      : `<div style="padding:18px;text-align:center;color:#94a3b8;font-size:12px;">
           Nenhuma legenda carregada ainda.<br/>
           Clique em <strong>✨ IA / Letra</strong> para colar uma letra ou traduzir esta música!
         </div>`;

    lrSidebarEl.innerHTML = `
      <div class="lr-sb-head">
        <strong>📜 ${escapeHTML(title)}</strong>
        <button class="ocr-btn" type="button" data-sb-act="close">✕</button>
      </div>
      <div class="lr-sb-tools">
        <button class="ocr-btn primary" type="button" data-sb-act="studio">✨ IA / Letra</button>
        <button class="ocr-btn ${lrSyncMode ? "active" : ""}" type="button" data-sb-act="sync-mode" title="Ative e aperte T enquanto a música toca para marcar os tempos">${lrSyncMode ? "⏱ Sync ON (T)" : "⏱ Sync"}</button>
        ${lrCues.length ? `<button class="ocr-btn" type="button" data-sb-act="save">💾 Salvar</button>` : ""}
        <button class="ocr-btn ${lrAutoPause ? "active" : ""}" type="button" data-sb-act="autopause">⏸ Auto</button>
      </div>
      ${
        lrCues.length
          ? `<div class="lr-offset-bar">
               <span>Tempo:</span>
               <button class="ocr-btn" type="button" data-sb-offset="-1" style="padding:2px 6px;font-size:10.5px;">-1s</button>
               <button class="ocr-btn" type="button" data-sb-offset="-0.5" style="padding:2px 6px;font-size:10.5px;">-0.5s</button>
               <button class="ocr-btn" type="button" data-sb-offset="0.5" style="padding:2px 6px;font-size:10.5px;">+0.5s</button>
               <button class="ocr-btn" type="button" data-sb-offset="1" style="padding:2px 6px;font-size:10.5px;">+1s</button>
               <button class="ocr-btn ok" type="button" data-sb-act="align-first" style="padding:2px 6px;font-size:10.5px;" title="Desloca toda a letra para que o 1º verso comece no segundo atual do vídeo">🎯 Alinhar 1º aqui</button>
               ${
                 Math.abs(lrOffsetTotalSec) >= 0.01
                   ? `<span style="margin-left:auto;color:#fde68a;font-weight:700;font-variant-numeric:tabular-nums;">Offset: ${lrOffsetTotalSec > 0 ? "+" : ""}${lrOffsetTotalSec.toFixed(1).replace(".", ",")}s</span>
                      <button class="ocr-btn" type="button" data-sb-act="reset-offset" style="padding:1px 6px;font-size:10.5px;" title="Desfazer deslocamento de tempo">↺</button>`
                   : ""
               }
             </div>`
          : ""
      }
      <div id="mlab-lr-sb-msg" class="lr-msg" style="padding:0 10px;"></div>
      <div class="lr-sb-list" id="mlab-lr-sb-list">${rowsHTML}</div>
    `;
    highlightSidebarActive();
  }

  function highlightSidebarActive() {
    if (!lrSidebarOpen || !lrSidebarEl) return;
    const rows = lrSidebarEl.querySelectorAll(".lr-cue-row");
    for (const r of rows) {
      const idx = Number(r.dataset.cueIdx);
      const active = idx === lrActiveCueIdx;
      r.classList.toggle("is-active", active);
      r.classList.toggle("is-sync-target", lrSyncMode && idx === lrSyncCursor);
      if (active) {
        try {
          r.scrollIntoView({ block: "nearest", behavior: "smooth" });
        } catch {}
      }
    }
  }

  async function handleSidebarClick(e) {
    const offsetBtn = e.target.closest("[data-sb-offset]");
    if (offsetBtn && lrCues.length) {
      const mu = mediaUtils();
      const delta = Number(offsetBtn.dataset.sbOffset) || 0;
      if (mu && delta) {
        lrCues = mu.shiftCuesOffset(lrCues, delta);
        lrOffsetTotalSec = Math.round((lrOffsetTotalSec + delta) * 100) / 100;
        lrActiveCueIdx = -1;
        renderSidebar();
        syncVideoTimeLoop();
        const msg = shadowRoot.getElementById("mlab-lr-sb-msg");
        if (msg) msg.textContent = `Tempo ajustado em ${delta > 0 ? "+" : ""}${delta}s (clique 💾 Salvar para gravar).`;
      }
      return;
    }
    const sbAct = e.target.closest("[data-sb-act]");
    if (sbAct) {
      const a = sbAct.dataset.sbAct;
      if (a === "reset-offset" && lrCues.length && Math.abs(lrOffsetTotalSec) >= 0.01) {
        const mu = mediaUtils();
        if (mu) {
          lrCues = mu.shiftCuesOffset(lrCues, -lrOffsetTotalSec);
          lrOffsetTotalSec = 0;
          lrActiveCueIdx = -1;
          renderSidebar();
          syncVideoTimeLoop();
          const msg = shadowRoot.getElementById("mlab-lr-sb-msg");
          if (msg) msg.textContent = "↺ Offset restaurado.";
        }
        return;
      }
      if (a === "align-first" && lrCues.length) {
        const mu = mediaUtils();
        const video = getActiveVideoEl();
        if (mu && video) {
          const delta = Math.round(((Number(video.currentTime) || 0) - (Number(lrCues[0].start_sec) || 0)) * 100) / 100;
          lrCues = mu.shiftCuesOffset(lrCues, delta);
          lrOffsetTotalSec = Math.round((lrOffsetTotalSec + delta) * 100) / 100;
          lrActiveCueIdx = -1;
          renderSidebar();
          syncVideoTimeLoop();
          const msg = shadowRoot.getElementById("mlab-lr-sb-msg");
          if (msg) msg.textContent = `🎯 1º verso alinhado (${delta > 0 ? "+" : ""}${delta}s). Clique 💾 Salvar para gravar!`;
        }
        return;
      }
      if (a === "close") {
        lrSidebarOpen = false;
        renderSidebar();
      } else if (a === "studio") {
        openStudioModal();
      } else if (a === "sync-mode") {
        lrSyncMode = !lrSyncMode;
        lrSyncCursor = Math.max(0, lrActiveCueIdx >= 0 ? lrActiveCueIdx : 0);
        renderSidebar();
      } else if (a === "save") {
        await saveCurrentTrack(shadowRoot.getElementById("mlab-lr-sb-msg"));
      } else if (a === "autopause") {
        lrAutoPause = !lrAutoPause;
        renderSidebar();
        if (currentYTAnalyze?.cue) renderYTBar(currentYTAnalyze.cue, currentYTAnalyze.tokens);
      }
      return;
    }
    const editBtn = e.target.closest("[data-edit-cue]");
    if (editBtn) {
      e.stopPropagation();
      const idx = Number(editBtn.dataset.editCue);
      lrEditingCueIdx = lrEditingCueIdx === idx ? -1 : idx;
      renderSidebar();
      return;
    }
    const cancelEditBtn = e.target.closest("[data-cancel-edit]");
    if (cancelEditBtn) {
      e.stopPropagation();
      lrEditingCueIdx = -1;
      renderSidebar();
      return;
    }
    const saveEditBtn = e.target.closest("[data-save-edit]");
    if (saveEditBtn) {
      e.stopPropagation();
      const idx = Number(saveEditBtn.dataset.saveEdit);
      const zhInp = shadowRoot.querySelector(`[data-edit-zh="${idx}"]`);
      const ptInp = shadowRoot.querySelector(`[data-edit-pt="${idx}"]`);
      if (lrCues[idx]) {
        lrCues[idx].zh = (zhInp?.value || "").trim() || lrCues[idx].zh;
        lrCues[idx].pt = (ptInp?.value || "").trim();
      }
      lrEditingCueIdx = -1;
      renderSidebar();
      if (idx === lrActiveCueIdx) showCueOnBar(lrCues[idx], idx);
      const msg = shadowRoot.getElementById("mlab-lr-sb-msg");
      if (msg) msg.textContent = "Verso editado (clique 💾 Salvar para gravar).";
      return;
    }
    if (e.target.closest("[data-edit-box]")) {
      return;
    }
    const speakBtn = e.target.closest("[data-speak-cue]");
    if (speakBtn) {
      e.stopPropagation();
      const cue = lrCues[Number(speakBtn.dataset.speakCue)];
      if (cue?.zh) speakCuePutonghua(cue.zh);
      return;
    }
    const syncBtn = e.target.closest("[data-sync-cue]");
    if (syncBtn) {
      e.stopPropagation();
      lrSyncCursor = Number(syncBtn.dataset.syncCue) || 0;
      stampCurrentTimeOnSyncCue();
      return;
    }
    const gameBtn = e.target.closest("[data-game-cue]");
    if (gameBtn) {
      e.stopPropagation();
      const cue = lrCues[Number(gameBtn.dataset.gameCue)];
      if (!cue?.zh) return;
      gameBtn.disabled = true;
      const resp = await sendMsg({
        type: "MEDIA_SEND_TO_GAMES",
        payload: {
          chinese_text: cue.zh,
          pinyin_text: cue.pinyin || "",
          translation_pt: cue.pt || "",
          source_note: lrTrackTitle || getPageVideoTitle() || "YouTube/Bilibili",
        },
      });
      gameBtn.textContent = resp.ok ? "✓" : "!";
      return;
    }
    const row = e.target.closest("[data-cue-idx]");
    if (row) {
      jumpToCue(Number(row.dataset.cueIdx) || 0);
    }
  }

  function renderSearchCandidates() {
    const host = shadowRoot?.getElementById("lr-md-cands");
    if (!host) return;
    const mu = mediaUtils();
    if (!lrSearchCandidates.length) {
      host.innerHTML = "";
      return;
    }
    host.innerHTML = lrSearchCandidates
      .map((c, idx) => {
        const dur = c.duration_sec ? (mu ? mu.formatTimestamp(c.duration_sec) : `${Math.round(c.duration_sec)}s`) : "";
        const syncBadge = c.has_synced
          ? `<span class="lr-badge saved">⏱ .LRC</span>`
          : `<span class="lr-badge">📄 Letra</span>`;
        const provBadge = `<span class="lr-badge">${c.provider === "netease" ? "NetEase" : "LRCLIB"}</span>`;
        const prev = Array.isArray(c.preview) && c.preview.length ? c.preview.slice(0, 2).join(" / ") : "";
        return `
          <button class="lr-cand-card" type="button" data-md-cand="${idx}">
            <div class="lr-cand-top">
              <strong>${escapeHTML(c.title || "")}${c.artist ? ` — ${escapeHTML(c.artist)}` : ""}</strong>
              <span style="display:flex;gap:4px;align-items:center;">${dur ? `<span style="color:#94a3b8;font-size:10.5px;">${dur}</span>` : ""}${syncBadge}${provBadge}</span>
            </div>
            ${prev ? `<div class="lr-cand-prev">${escapeHTML(prev)}</div>` : ""}
          </button>`;
      })
      .join("");
  }

  function openStudioModal() {
    ensureHost();
    if (!lrModalEl) return;
    const ident = lrMatchedInfo?.identity;
    const defaultTitle = lrTrackTitle || ident?.song_title || getPageVideoTitle() || "";
    const defaultArtist = lrTrackArtist || ident?.artist || getPageChannelName() || "";
    const isYT = lrTarget?.platform === "youtube";
    const existingRaw = lrCues
      .map((c) => {
        const mu = mediaUtils();
        return mu ? `[${mu.formatTimestamp(c.start_sec)}.00]${c.zh}` : c.zh;
      })
      .join("\n");
    lrHasSyncedSeed = existingRaw.includes("[");

    const matched = lrMatchedInfo?.matched_track;
    const reuseBannerHTML = matched
      ? `<div class="lr-reuse-banner ${lrMatchedInfo.same_version ? "" : "is-diff"}">
           <span>${lrMatchedInfo.same_version ? "♻️" : "🎵"} ${escapeHTML(lrMatchedInfo.match_note || "Música parecida já salva!")} (${escapeHTML(matched.song_title || matched.title)} · ${Array.isArray(matched.cues) ? matched.cues.length : 0} versos)</span>
           <button class="ocr-btn ${lrMatchedInfo.same_version ? "ok" : "active"}" type="button" data-md-act="reuse-matched">${lrMatchedInfo.same_version ? "✓ Usar legenda salva" : "Reusar letra + alinhar"}</button>
         </div>`
      : "";

    lrModalEl.innerHTML = `
      <div class="lr-modal" role="dialog" aria-modal="true">
        <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;">
          <strong style="font-size:15px;color:#fde68a;">🎵 Estúdio de Letras Reais &amp; Legendas</strong>
          <button class="ocr-btn" type="button" data-md-act="close">✕</button>
        </div>
        ${reuseBannerHTML}
        <div class="lr-step-title">1. Buscar letra real na internet (LRCLIB + NetEase)</div>
        <div style="display:flex;gap:6px;flex-wrap:wrap;">
          <input id="lr-md-search-q" class="lr-input" style="flex:1;min-width:180px;" type="text" placeholder="Nome da música e artista (ex.: 黄霄雲 定玄)" value="${escapeHTML(defaultTitle)}" />
          <button class="ocr-btn active" type="button" id="lr-md-btn-search" data-md-act="search-lrc">🔎 Buscar .lrc</button>
        </div>
        <div id="lr-md-cands" class="lr-cand-list"></div>

        <div class="lr-step-title">2. Conferir / colar letra ou .lrc</div>
        <div style="display:grid;grid-template-columns:2fr 1fr;gap:8px;">
          <input id="lr-md-title" class="lr-input" type="text" placeholder="Título da música/vídeo" value="${escapeHTML(defaultTitle)}" />
          <input id="lr-md-artist" class="lr-input" type="text" placeholder="Artista (opcional)" value="${escapeHTML(defaultArtist)}" />
        </div>
        <div style="display:flex;gap:6px;flex-wrap:wrap;">
          <button class="ocr-btn" type="button" data-md-act="extract-desc">📄 Extrair da descrição</button>
          <button class="ocr-btn" type="button" data-md-act="use-loaded">📜 Usar linhas atuais (${lrCues.length})</button>
        </div>
        <textarea id="lr-md-lyrics" class="lr-textarea" placeholder="A letra .lrc real aparecerá aqui ao escolher um resultado acima (ou cole manualmente .lrc / .srt / texto)...">${escapeHTML(existingRaw)}</textarea>

        <div class="lr-step-title">3. Traduzir / sincronizar com Gemini &amp; salvar</div>
        <div style="display:flex;gap:6px;flex-wrap:wrap;">
          <button class="ocr-btn primary" type="button" id="lr-md-btn-ai" data-md-act="translate-ai">✨ Traduzir letra acima</button>
          ${isYT ? `<button class="ocr-btn active" type="button" id="lr-md-btn-watch" data-md-act="watch-yt" title="Envia o vídeo real do YouTube para o Gemini ouvir e ler qualquer legenda embutida">🎬 Assistir YouTube (IA)</button>` : ""}
          <button class="ocr-btn" type="button" data-md-act="load-raw">⚡ Só carregar</button>
          <button class="ocr-btn ok" type="button" data-md-act="save">💾 Salvar</button>
        </div>
        <div style="font-size:10.5px;color:#94a3b8;">
          Versos 100% em outro idioma (ex.: inglês) ficam no original sem tradução. Partes instrumentais ficam ocultas automaticamente.
        </div>
        <div id="lr-md-msg" class="lr-msg"></div>
      </div>
    `;
    renderSearchCandidates();
    lrModalEl.classList.remove("hidden");
  }

  function closeStudioModal() {
    lrModalEl?.classList.add("hidden");
  }

  async function handleModalClick(e) {
    if (e.target === lrModalEl) return closeStudioModal();

    const candBtn = e.target.closest("[data-md-cand]");
    if (candBtn) {
      const cand = lrSearchCandidates[Number(candBtn.dataset.mdCand)];
      if (!cand) return;
      const lyricsEl = shadowRoot.getElementById("lr-md-lyrics");
      const titleEl = shadowRoot.getElementById("lr-md-title");
      const artistEl = shadowRoot.getElementById("lr-md-artist");
      const msgEl = shadowRoot.getElementById("lr-md-msg");
      if (lyricsEl) lyricsEl.value = cand.has_synced ? cand.synced_lrc : (cand.plain_lyrics || "");
      if (titleEl && !titleEl.value.trim()) titleEl.value = cand.title || "";
      if (artistEl && cand.artist) artistEl.value = cand.artist;
      lrHasSyncedSeed = Boolean(cand.has_synced);
      if (msgEl) {
        msgEl.textContent = cand.has_synced
          ? `✓ .LRC sincronizado carregado (${cand.provider}). Clique em ✨ Traduzir letra acima!`
          : `✓ Letra real sem tempo carregada (${cand.provider}). Clique em ✨ Traduzir letra acima para alinhar pelo vídeo!`;
        msgEl.className = "lr-msg";
      }
      return;
    }

    const actBtn = e.target.closest("[data-md-act]");
    if (!actBtn) return;
    const act = actBtn.dataset.mdAct;
    const msgEl = shadowRoot.getElementById("lr-md-msg");
    const titleEl = shadowRoot.getElementById("lr-md-title");
    const artistEl = shadowRoot.getElementById("lr-md-artist");
    const lyricsEl = shadowRoot.getElementById("lr-md-lyrics");
    const searchQEl = shadowRoot.getElementById("lr-md-search-q");

    if (act === "close") return closeStudioModal();
    if (act === "reuse-matched") {
      const m = lrMatchedInfo?.matched_track;
      if (!m || !Array.isArray(m.cues) || !m.cues.length) return;
      lrCues = m.cues.map((c) => ({ ...c }));
      lrTrackTitle = lrMatchedInfo?.identity?.song_title || m.song_title || getPageVideoTitle();
      lrTrackArtist = lrMatchedInfo?.identity?.artist || m.artist || getPageChannelName();
      lrSourceLabel = lrMatchedInfo.same_version ? "Salva" : "Reusada";
      lrSidebarOpen = true;
      updateLauncherDot();
      renderSidebar();
      syncVideoTimeLoop();
      if (msgEl) {
        msgEl.textContent = lrMatchedInfo.same_version
          ? "✓ Legenda reaproveitada sem gastar IA! Clique 💾 Salvar para vincular a este link."
          : "✓ Letra reaproveitada! Ajuste com 🎯 Alinhar 1º aqui na lista ou 🎬 Assistir YouTube e depois 💾 Salvar.";
        msgEl.className = "lr-msg";
      }
      return;
    }
    if (act === "search-lrc") {
      const btn = shadowRoot.getElementById("lr-md-btn-search");
      const video = getActiveVideoEl();
      if (btn) btn.disabled = true;
      if (msgEl) {
        msgEl.textContent = "Buscando letras reais em LRCLIB e NetEase Cloud Music...";
        msgEl.className = "lr-msg";
      }
      const reqTrackKey = lrTarget?.trackKey || "";
      const resp = await sendMsg({
        type: "MEDIA_SEARCH_LYRICS",
        payload: {
          query: (searchQEl?.value || "").trim(),
          title: (titleEl?.value || "").trim() || getPageVideoTitle(),
          artist: (artistEl?.value || "").trim(),
          duration_sec: video ? Math.round(video.duration || 0) : 0,
        },
      });
      if (reqTrackKey !== (lrTarget?.trackKey || "")) return;
      if (btn) btn.disabled = false;
      if (!resp.ok) {
        if (msgEl) {
          msgEl.textContent = resp.error || "Falha ao buscar letras.";
          msgEl.className = "lr-msg err";
        }
        return;
      }
      lrSearchCandidates = Array.isArray(resp.data?.candidates) ? resp.data.candidates : [];
      renderSearchCandidates();
      if (msgEl) {
        msgEl.textContent = lrSearchCandidates.length
          ? `✓ ${lrSearchCandidates.length} resultado(s) para "${resp.data.query_used}". Clique no correto acima!`
          : `Nenhuma letra encontrada para "${resp.data.query_used || ""}". Tente simplificar o nome ou use 🎬 Assistir YouTube (IA).`;
        msgEl.className = lrSearchCandidates.length ? "lr-msg" : "lr-msg err";
      }
      return;
    }
    if (act === "extract-desc") {
      const desc = extractPageDescriptionLyrics();
      if (desc && lyricsEl) {
        lyricsEl.value = desc;
        lrHasSyncedSeed = /\[\d{1,2}:\d{2}/.test(desc);
        if (msgEl) {
          msgEl.textContent = "✓ Texto chinês extraído da descrição!";
          msgEl.className = "lr-msg";
        }
      } else if (msgEl) {
        msgEl.textContent = "Nenhum texto chinês encontrado na descrição (expanda a descrição e tente novamente).";
        msgEl.className = "lr-msg err";
      }
      return;
    }
    if (act === "use-loaded") {
      if (lyricsEl && lrCues.length) {
        const mu = mediaUtils();
        lyricsEl.value = lrCues.map((c) => `${mu ? `[${mu.formatTimestamp(c.start_sec)}.00]` : ""}${c.zh}`).join("\n");
        lrHasSyncedSeed = true;
      }
      return;
    }
    if (act === "load-raw") {
      const mu = mediaUtils();
      const raw = (lyricsEl?.value || "").trim();
      const video = getActiveVideoEl();
      const cues = mu ? mu.parseAnyLyrics(raw, video?.duration || 0) : [];
      if (!cues.length) {
        if (msgEl) {
          msgEl.textContent = "Cole pelo menos uma linha de texto/letra.";
          msgEl.className = "lr-msg err";
        }
        return;
      }
      lrTrackTitle = (titleEl?.value || "").trim() || getPageVideoTitle();
      lrTrackArtist = (artistEl?.value || "").trim();
      lrCues = cues;
      lrSourceLabel = "Manual";
      lrSidebarOpen = true;
      updateLauncherDot();
      renderSidebar();
      syncVideoTimeLoop();
      if (msgEl) {
        msgEl.textContent = `✓ ${cues.length} linhas carregadas! Use -0.5s/+0.5s ou 🎯 Alinhar 1º aqui na lista.`;
        msgEl.className = "lr-msg";
      }
      return;
    }
    if (act === "watch-yt" || act === "translate-ai") {
      const isWatch = act === "watch-yt";
      const btn = shadowRoot.getElementById(isWatch ? "lr-md-btn-watch" : "lr-md-btn-ai");
      const btnOther = shadowRoot.getElementById(isWatch ? "lr-md-btn-ai" : "lr-md-btn-watch");
      const title = (titleEl?.value || "").trim() || getPageVideoTitle();
      const artist = (artistEl?.value || "").trim();
      const raw = isWatch ? "" : (lyricsEl?.value || "").trim();
      const video = getActiveVideoEl();
      const mu = mediaUtils();
      const seedCues = !isWatch && raw && mu ? mu.parseAnyLyrics(raw, video?.duration || 0) : [];
      const hasTimed = !isWatch && (lrHasSyncedSeed || /\[\d{1,2}:\d{2}/.test(raw) || raw.includes("-->"));

      if (!isWatch && !seedCues.length && lrTarget?.platform !== "youtube") {
        if (msgEl) {
          msgEl.textContent = "Use 🔎 Buscar .lrc ou cole a letra real antes de traduzir.";
          msgEl.className = "lr-msg err";
        }
        return;
      }

      if (btn) btn.disabled = true;
      if (btnOther) btnOther.disabled = true;
      if (msgEl) {
        msgEl.textContent = isWatch
          ? "🎬 Gemini assistindo/ouvindo o vídeo do YouTube (pode levar 20–60s)..."
          : hasTimed
            ? "Traduzindo letra sincronizada (Pinyin Putonghua + PT-BR)..."
            : "🎬 Gemini alinhando a letra real ao vídeo do YouTube (20–60s)...";
        msgEl.className = "lr-msg";
      }

      const mode = isWatch ? "watch_youtube" : (hasTimed ? "translate_cues" : "auto");
      const reqTrackKey = lrTarget?.trackKey || "";
      const resp = await sendMsg({
        type: "MEDIA_TRANSLATE_LYRICS",
        payload: {
          url: lrTarget?.canonicalUrl || location.href,
          title,
          artist,
          raw_lyrics: raw,
          duration_sec: video ? Math.round(video.duration || 0) : 0,
          cues: seedCues,
          mode,
          has_timestamps: hasTimed,
        },
      });
      if (reqTrackKey !== (lrTarget?.trackKey || "")) return;
      if (btn) btn.disabled = false;
      if (btnOther) btnOther.disabled = false;
      if (!resp.ok || !Array.isArray(resp.data?.cues) || !resp.data.cues.length) {
        if (msgEl) {
          msgEl.textContent = resp.error || "Não foi possível obter legendas reais agora.";
          msgEl.className = "lr-msg err";
        }
        return;
      }
      lrTrackTitle = title;
      lrTrackArtist = artist;
      lrCues = resp.data.cues;
      lrSourceLabel =
        resp.data.source === "gemini_video"
          ? "gemini_video"
          : resp.data.source === "gemini"
            ? "Gemini"
            : "Local";
      lrSidebarOpen = true;
      updateLauncherDot();
      renderSidebar();
      syncVideoTimeLoop();
      if (msgEl) {
        msgEl.textContent = `✓ ${lrCues.length} versos prontos (${lrSourceLabel})! Clique em 💾 Salvar para gravar neste link.`;
        msgEl.className = "lr-msg";
      }
      return;
    }
    if (act === "save") {
      lrTrackTitle = (titleEl?.value || "").trim() || getPageVideoTitle();
      lrTrackArtist = (artistEl?.value || "").trim();
      await saveCurrentTrack(msgEl);
    }
  }

  function hideYTBar() {
    if (ytBarEl) ytBarEl.classList.add("hidden");
  }

  function syncVideoTimeLoop() {
    const s = ext.state?.settings;
    if (!s?.enabled || s.youtubeCaptionsEnabled === false || !lrTarget) return;
    bindVideoElEvents();
    if (!lrCues.length || lrBarManuallyHidden) return;
    const video = getActiveVideoEl();
    if (!video) return;
    const mu = mediaUtils();
    if (!mu) return;

    const now = Number(video.currentTime) || 0;
    const idx = mu.findActiveCueIndex(lrCues, now, {
      holdSec: Number(s.lrCueHoldSec),
      bridgeSec: Number(s.lrCueBridgeSec),
    });
    if (idx < 0) {
      // Instrumental longo / pausa: oculta a legenda para não ficar congelada na tela.
      if (lrActiveCueIdx !== -1 || (ytBarEl && !ytBarEl.classList.contains("hidden"))) {
        lrActiveCueIdx = -1;
        hideYTBar();
        highlightSidebarActive();
      }
      return;
    }
    if (idx !== lrActiveCueIdx || (ytBarEl && ytBarEl.classList.contains("hidden"))) {
      lrActiveCueIdx = idx;
      lrAutoPausedForIdx = -1;
      showCueOnBar(lrCues[idx], idx);
      highlightSidebarActive();
    } else if (ytBarEl && !ytBarEl.classList.contains("hidden")) {
      positionYTBar();
      const cue = lrCues[idx];
      if (lrAutoPause && !video.paused && lrAutoPausedForIdx !== idx && cue?.end_sec && now >= cue.end_sec - 0.12) {
        lrAutoPausedForIdx = idx;
        video.pause();
      }
    }
  }

  async function refreshNativeCaption() {
    const s = ext.state?.settings;
    if (!s?.enabled || s.youtubeCaptionsEnabled === false || !lrTarget) {
      hideYTBar();
      return;
    }
    // Saved / AI / Bilibili API cues take priority over live DOM caption scraping.
    if (lrSourceLabel === "Salva" || lrSourceLabel === "Gemini" || lrSourceLabel === "gemini_video" || lrSourceLabel === "Local" || lrSourceLabel === "Manual" || lrSourceLabel === "Bilibili CC") {
      return;
    }
    const text = extractNativeCaptionText();
    if (!text || !CJK_RE.test(text)) return;
    if (text === lastCaptionText && ytBarEl && !ytBarEl.classList.contains("hidden")) {
      positionYTBar();
      return;
    }
    lastCaptionText = text;
    const video = getActiveVideoEl();
    const start = video ? Math.round((video.currentTime || 0) * 100) / 100 : 0;
    const cue = { start_sec: start, end_sec: Math.round((start + 4.0) * 100) / 100, zh: text, pinyin: "", pt: "" };
    lrSourceLabel = lrTarget.platform === "bilibili" ? "Bilibili Live" : "YouTube CC";
    if (!lrCues.length || lrCues[lrCues.length - 1].zh !== text) {
      lrCues.push(cue);
      lrActiveCueIdx = lrCues.length - 1;
      if (lrSidebarOpen) renderSidebar();
    }
    showCueOnBar(cue, lrActiveCueIdx);
  }

  function clearCurrentVideoUI() {
    if (lrTitleTimer) {
      clearTimeout(lrTitleTimer);
      lrTitleTimer = null;
    }
    lrPrevVideoTitle = lrTrackTitle || lrLastResolvedTitle || lrPrevVideoTitle;
    lrTrackTitle = "";
    lrTrackArtist = "";
    lrCues = [];
    lrSourceLabel = "";
    lrActiveCueIdx = -1;
    lrAutoPausedForIdx = -1;
    lrSearchCandidates = [];
    lrHasSyncedSeed = false;
    lrBarManuallyHidden = false;
    lrEditingCueIdx = -1;
    lrMoreMenuOpen = false;
    lrOffsetTotalSec = 0;
    lrMatchedInfo = null;
    lrLauncherEl?.classList.remove("has-match");
    currentYTAnalyze = null;
    lastCaptionText = "";
    hideYTBar();
    closeStudioModal();
    if (lrSidebarOpen) renderSidebar();
  }

  function refreshStaleTitleIfNeeded() {
    if (!lrTarget || lrSourceLabel === "Salva") return;
    const fresh = getPageVideoTitle();
    if (!fresh || fresh === lrPrevVideoTitle) return;
    if (!lrTrackTitle || lrTrackTitle === lrPrevVideoTitle) {
      lrTrackTitle = fresh;
      if (lrSidebarOpen) renderSidebar();
      if (lrModalEl && !lrModalEl.classList.contains("hidden")) {
        const titleEl = shadowRoot?.getElementById("lr-md-title");
        const searchQEl = shadowRoot?.getElementById("lr-md-search-q");
        if (titleEl && (!titleEl.value.trim() || titleEl.value.trim() === lrPrevVideoTitle)) titleEl.value = fresh;
        if (searchQEl && (!searchQEl.value.trim() || searchQEl.value.trim() === lrPrevVideoTitle)) searchQEl.value = fresh;
      }
    }
  }

  async function initVideoTarget() {
    const target = detectTarget();
    lrLastHref = location.href;
    lrLastTrackKey = target?.trackKey || "";
    clearCurrentVideoUI();

    if (!target) {
      lrTarget = null;
      lrLauncherEl?.classList.add("hidden");
      lrSidebarEl?.classList.add("hidden");
      syncMediaBadge();
      return;
    }
    ensureHost();
    lrTarget = target;
    bindVideoElEvents();
    lrLauncherEl?.classList.remove("hidden");
    updateLauncherDot();
    syncMediaBadge();
    if (lrSidebarOpen) renderSidebar();

    // Re-checa o título após o SPA do YouTube/Bilibili terminar de atualizar o DOM
    lrTitleTimer = setTimeout(refreshStaleTitleIfNeeded, 650);

    // 1. Check saved translated track for this exact URL (or smart match same song/different version)
    const videoEl = getActiveVideoEl();
    const savedResp = await sendMsg({
      type: "MEDIA_LOOKUP_TRACK",
      url: target.canonicalUrl,
      trackKey: target.trackKey,
      title: getPageVideoTitle(),
      channel: getPageChannelName(),
      duration: videoEl ? Math.round(videoEl.duration || 0) : 0,
    });
    if (lrTarget?.trackKey !== target.trackKey) return;
    if (savedResp.ok && savedResp.data?.identity) {
      lrMatchedInfo = savedResp.data;
    }
    if (savedResp.ok && savedResp.data?.found && savedResp.data.track?.cues?.length) {
      const t = savedResp.data.track;
      lrTrackTitle = t.song_title || t.title || getPageVideoTitle();
      lrTrackArtist = t.artist || "";
      lrCues = t.cues;
      lrSourceLabel = "Salva";
      updateLauncherDot();
      syncMediaBadge();
      if (lrSidebarOpen) renderSidebar();
      syncVideoTimeLoop();
      return;
    }
    if (savedResp.ok && savedResp.data?.matched_track?.cues?.length) {
      lrLauncherEl?.classList.add("has-match");
      const dot = shadowRoot?.getElementById("mlab-lr-status-dot");
      if (dot) dot.textContent = savedResp.data.same_version ? "♻️" : "🎵";
      syncMediaBadge();
    }

    // 2. On Bilibili, try fetching full public CC track automatically
    if (target.platform === "bilibili") {
      const biliResp = await sendMsg({ type: "BILIBILI_FETCH_SUBTITLES", bvid: target.videoId });
      if (lrTarget?.trackKey !== target.trackKey) return;
      if (biliResp.ok && Array.isArray(biliResp.cues) && biliResp.cues.length) {
        lrTrackTitle = biliResp.title || getPageVideoTitle();
        lrCues = biliResp.cues;
        lrSourceLabel = "Bilibili CC";
        updateLauncherDot();
        if (lrSidebarOpen) renderSidebar();
        syncVideoTimeLoop();
      }
    }
  }

  function checkSPANavigation() {
    const curKey = detectTarget()?.trackKey || "";
    if (location.href !== lrLastHref || curKey !== lrLastTrackKey) {
      initVideoTarget();
    }
  }

  function onFullscreenChange() {
    if (!hostEl) return;
    const container = document.fullscreenElement || document.webkitFullscreenElement || document.documentElement;
    if (hostEl.parentElement !== container) {
      container.appendChild(hostEl);
    }
    if (ytBarEl && !ytBarEl.classList.contains("hidden")) {
      setTimeout(positionYTBar, 80);
    }
  }

  function handleStudioKeydown(e) {
    if (!lrTarget || !lrCues.length || e.ctrlKey || e.altKey || e.metaKey) return;
    if (lrModalEl && !lrModalEl.classList.contains("hidden")) return;
    const tag = e.target?.tagName;
    if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || e.target?.isContentEditable) return;
    const k = (e.key || "").toLowerCase();
    if (k === "a") {
      e.preventDefault();
      jumpToCue(lrActiveCueIdx >= 0 ? lrActiveCueIdx - 1 : 0);
    } else if (k === "s") {
      e.preventDefault();
      jumpToCue(lrActiveCueIdx >= 0 ? lrActiveCueIdx : 0);
    } else if (k === "d") {
      e.preventDefault();
      jumpToCue(lrActiveCueIdx >= 0 ? lrActiveCueIdx + 1 : 0);
    } else if (k === "t" && lrSyncMode) {
      e.preventDefault();
      stampCurrentTimeOnSyncCue();
    }
  }

  function startYouTubeWatcher() {
    if (!isSupportedVideoHost()) {
      stopYouTubeWatcher();
      return;
    }
    ensureHost();
    if (!lrKeyBound) {
      lrKeyBound = true;
      document.addEventListener("keydown", handleStudioKeydown);
      window.addEventListener("yt-navigate-start", () => {
        clearCurrentVideoUI();
      });
      window.addEventListener("yt-navigate-finish", checkSPANavigation);
      window.addEventListener("yt-page-data-updated", () => {
        checkSPANavigation();
        refreshStaleTitleIfNeeded();
      });
      window.addEventListener("popstate", checkSPANavigation);
    }
    if (!lrFullscreenBound) {
      lrFullscreenBound = true;
      document.addEventListener("fullscreenchange", onFullscreenChange);
      document.addEventListener("webkitfullscreenchange", onFullscreenChange);
    }
    if (!ytObserver) {
      ytObserver = new MutationObserver(() => {
        clearTimeout(ytTimer);
        ytTimer = setTimeout(refreshNativeCaption, 100);
      });
      if (document.body) {
        ytObserver.observe(document.body, { childList: true, subtree: true, characterData: true });
      }
    }
    if (!lrTimeTimer) {
      lrTimeTimer = setInterval(syncVideoTimeLoop, 180);
    }
    if (!lrNavTimer) {
      lrNavTimer = setInterval(checkSPANavigation, 500);
    }
    checkSPANavigation();
  }

  function stopYouTubeWatcher() {
    if (ytObserver) {
      ytObserver.disconnect();
      ytObserver = null;
    }
    if (lrTimeTimer) {
      clearInterval(lrTimeTimer);
      lrTimeTimer = null;
    }
    if (lrNavTimer) {
      clearInterval(lrNavTimer);
      lrNavTimer = null;
    }
    if (lrTitleTimer) {
      clearTimeout(lrTitleTimer);
      lrTitleTimer = null;
    }
    if (lrBoundVideoEl) {
      lrBoundVideoEl.removeEventListener("play", onVideoPlayStateChange);
      lrBoundVideoEl.removeEventListener("pause", onVideoPlayStateChange);
      lrBoundVideoEl = null;
    }
    lrTarget = null;
    lrLastTrackKey = "";
    lrLastHref = "";
    hideYTBar();
    lrLauncherEl?.classList.add("hidden");
    lrSidebarEl?.classList.add("hidden");
    lrModalEl?.classList.add("hidden");
    syncMediaBadge();
  }

  function applyStudioPreferences(settings) {
    if (!hostEl) return;
    const s = settings || {};
    hostEl.style.setProperty("--lr-zh-px", `${Math.max(14, Math.min(36, Number(s.lrFontZhPx) || 20))}px`);
    hostEl.style.setProperty("--lr-py-px", `${Math.max(10, Math.min(24, Number(s.lrFontPyPx) || 13))}px`);
    hostEl.style.setProperty("--lr-pt-px", `${Math.max(10, Math.min(24, Number(s.lrFontPtPx) || 13))}px`);
    hostEl.style.setProperty("--lr-bar-max-w", `${Math.max(480, Math.min(1200, Number(s.lrBarMaxWidthPx) || 860))}px`);
    hostEl.style.setProperty("--lr-bar-alpha", String(Math.max(0.55, Math.min(1, (Number(s.lrBarOpacity) || 94) / 100))));
    hostEl.style.setProperty("--ocr-font-px", `${Math.max(12, Math.min(26, Number(s.ocrFontPx) || 16))}px`);
    hostEl.style.setProperty("--ocr-alpha", String(Math.max(0.55, Math.min(1, (Number(s.ocrOpacity) || 90) / 100))));
    if (typeof s.ocrAutoTranslate === "boolean") {
      includeTranslation = s.ocrAutoTranslate;
      shadowRoot?.getElementById("mlab-ocr-tr")?.classList.toggle("active", includeTranslation);
    }
    if (typeof s.lrShowPinyinDefault === "boolean") lrShowPinyin = s.lrShowPinyinDefault;
    if (typeof s.lrShowPTDefault === "boolean") lrShowPT = s.lrShowPTDefault;
    if (lrLauncherEl) {
      const style = s.lrDockStyle || "edge";
      lrLauncherEl.classList.toggle("is-pill", style === "pill");
      if (style === "hidden") lrLauncherEl.classList.add("hidden");
      else if (lrTarget && !lrTabPaused) lrLauncherEl.classList.remove("hidden");
    }
    if (currentYTAnalyze?.cue && ytBarEl && !ytBarEl.classList.contains("hidden")) {
      renderYTBar(currentYTAnalyze.cue, currentYTAnalyze.tokens, currentYTAnalyze.hasZh);
    }
    if (lrSidebarOpen) renderSidebar();
  }

  function syncSettings(settings) {
    ensureHost();
    applyStudioPreferences(settings);
    const showOCR = Boolean(settings?.enabled && !lrTabPaused && settings?.ocrModeEnabled);
    ocrToolbarEl?.classList.toggle("hidden", !showOCR);
    if (!showOCR) {
      clearOCRBoxes();
    }
    if (settings?.enabled && !lrTabPaused && settings?.youtubeCaptionsEnabled !== false && isSupportedVideoHost()) {
      startYouTubeWatcher();
      if (settings?.lrAutoOpenSidebar && lrTarget && !lrSidebarOpen) {
        lrSidebarOpen = true;
        renderSidebar();
      }
    } else {
      stopYouTubeWatcher();
    }
  }

  function setTabPaused(paused) {
    lrTabPaused = Boolean(paused);
    syncSettings(ext.state?.settings || {});
  }

  function toggleVideoBar() {
    if (!lrTarget || lrTabPaused) return false;
    lrBarManuallyHidden = !lrBarManuallyHidden;
    if (lrBarManuallyHidden) hideYTBar();
    else syncVideoTimeLoop();
    return !lrBarManuallyHidden;
  }

  function toggleSidebar() {
    if (!lrTarget || lrTabPaused) return false;
    ensureHost();
    lrSidebarOpen = !lrSidebarOpen;
    renderSidebar();
    return lrSidebarOpen;
  }

  ext.mediaOcr = {
    syncSettings,
    syncBadge: syncMediaBadge,
    clearOCRBoxes,
    setTabPaused,
    toggleVideoBar,
    toggleSidebar,
    isSidebarOpen: () => Boolean(lrSidebarOpen),
    isVideoHost: isSupportedVideoHost,
    hasActiveVideo: () => Boolean(lrTarget),
    isBarHidden: () => Boolean(lrBarManuallyHidden),
  };
})();
