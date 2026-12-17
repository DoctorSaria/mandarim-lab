(function () {
  "use strict";

  const PRONOUN_FALLBACK = new Set([
    "我", "你", "您", "他", "她", "它", "我们", "你们", "他们", "她们", "它们",
    "自己", "大家", "这", "那", "哪", "谁", "什么", "怎么",
  ]);
  const PARTICLE_FALLBACK = new Set([
    "的", "了", "着", "过", "吗", "呢", "吧", "啊", "呀", "嘛", "啦", "地", "得",
    "把", "被", "在", "从", "向", "往", "对", "跟", "和", "与", "或", "但", "但是", "因为", "所以", "如果",
  ]);
  const NUM_FALLBACK = new Set([
    "一", "二", "两", "三", "四", "五", "六", "七", "八", "九", "十", "百", "千", "万", "零",
    "个", "位", "本", "张", "条", "只", "件", "次", "种", "些",
  ]);

  const $ = (id) => document.getElementById(id);

  let state = {
    profile: null,
    config: null,
    hud_ui: {
      interactive: false,
      visible: true,
      selected_token_idx: -1,
      selected_hanzi_idx: 0,
      history_count: 0,
      history_index: -1,
    },
    subtitle: null,
    providers: [],
    ocr_available: false,
    ocr_message: "",
    pending_outbox: 0,
  };
  let drawerOpen = false;
  let activeAudio = null;
  let strokesExpanded = false;
  let toastTimer = null;
  const strokesCache = new Map();
  const examplesCache = new Map();

  function postHost(msg) {
    try {
      window.webkit?.messageHandlers?.hud?.postMessage(msg);
    } catch {
      // Running in regular browser preview
    }
  }

  function clampNum(v, lo, hi) {
    return Math.min(hi, Math.max(lo, v));
  }

  window.__mlabSetMonitor = (mon) => {
    if (!mon || !(mon.w > 0 && mon.h > 0)) return;
    fetch("/api/ui-state", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ monitor: mon }),
    }).catch(() => {});
  };

  function escapeHTML(str) {
    return String(str || "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function classifyGrammar(tok) {
    const codes = (tok.pos || []).map((p) => p.code);
    if (codes.includes("代") || PRONOUN_FALLBACK.has(tok.text)) return "mlab-pos-pron";
    if (codes.some((c) => c === "助" || c === "介" || c === "连" || c === "叹") || PARTICLE_FALLBACK.has(tok.text)) {
      return "mlab-pos-part";
    }
    if (codes.some((c) => c === "量" || c === "数") || NUM_FALLBACK.has(tok.text)) return "mlab-pos-num";
    if (codes.some((c) => c === "动" || c === "能愿" || c === "趋")) return "mlab-pos-verb";
    if (codes.some((c) => c === "形" || c === "副")) return "mlab-pos-adj";
    if (codes.some((c) => c === "名" || c === "专" || c === "时" || c === "方")) return "mlab-pos-noun";
    const gloss = (tok.word?.meanings_en?.[0] || "").toLowerCase();
    if (gloss.startsWith("to ")) return "mlab-pos-verb";
    if (tok.word) return "mlab-pos-noun";
    return "mlab-pos-other";
  }

  function classifySRS(tok) {
    const ws = tok.word?.card_status;
    if (ws && ws !== "none") return `mlab-srs-${ws}`;
    const hz = tok.hanzi || [];
    let studied = 0;
    let rank = 99;
    for (const h of hz) {
      const st = h.card_status || "none";
      if (st === "none") continue;
      studied++;
      if (st === "new") rank = Math.min(rank, 1);
      else if (st === "learning" || st === "relearning") rank = Math.min(rank, 2);
      else if (st === "review") rank = Math.min(rank, 3);
    }
    if (studied === 0) return "mlab-srs-none";
    if (studied < hz.length) return "mlab-srs-partial";
    if (rank === 3) return "mlab-srs-review";
    if (rank === 2) return "mlab-srs-learning";
    return "mlab-srs-new";
  }

  function notifyLayout() {
    const bar = $("hud-bar");
    const popup = $("hud-popup");
    const toast = $("hud-toast");
    const barH = bar ? Math.ceil(bar.getBoundingClientRect().height) : 92;
    const popVisible = popup && !popup.classList.contains("hidden");
    const toastVisible = toast && !toast.classList.contains("hidden");
    const popH = popVisible ? Math.ceil(popup.getBoundingClientRect().height) + 12 : 0;
    const toastH = toastVisible ? Math.ceil(toast.getBoundingClientRect().height) + 10 : 0;
    postHost({
      type: "layout",
      barHeight: barH,
      extraHeight: popH + toastH,
      hasPopup: popVisible,
      drawerOpen,
    });
  }

  function showToast(text, kind = "ok") {
    const el = $("hud-toast");
    if (!el || !text) return;
    el.textContent = text;
    el.className = `hud-toast ${kind}`;
    clearTimeout(toastTimer);
    notifyLayout();
    toastTimer = setTimeout(() => {
      el.classList.add("hidden");
      notifyLayout();
    }, 2800);
  }

  function showFeedback(msg, kind = "ok") {
    const el = $("hud-feedback");
    if (!el) return;
    if (!msg) {
      el.classList.add("hidden");
      return;
    }
    el.textContent = msg;
    el.className = `hud-feedback ${kind}`;
    setTimeout(() => el.classList.add("hidden"), 3200);
  }

  function applyVisualConfig() {
    const cfg = state.config || {};
    const ui = state.hud_ui || {};
    const rootStyle = document.documentElement.style;
    rootStyle.setProperty("--hud-blur", `${cfg.blur_px ?? 14}px`);
    rootStyle.setProperty("--hud-bg-alpha", String(cfg.bg_opacity ?? 0.36));
    rootStyle.setProperty("--hud-cover-alpha", String(cfg.cover_opacity ?? 0.88));
    rootStyle.setProperty("--hud-zh-size", `${cfg.font_size_zh ?? 26}px`);
    rootStyle.setProperty("--hud-tr-size", `${cfg.font_size_tr ?? 15}px`);

    const interactive = Boolean(ui.interactive);
    const root = $("hud-root");
    root.classList.toggle("passive-mode", !interactive);
    root.classList.toggle("force-toolbar", Boolean(cfg.show_toolbar));
    if (!interactive && drawerOpen && !cfg.show_toolbar) {
      drawerOpen = false;
      $("hud-drawer").classList.add("hidden");
      $("btn-menu").classList.remove("active");
    }

    if ($("hud-mode-badge")) {
      $("hud-mode-badge").textContent = interactive ? "Clicável" : "Passivo";
    }
    if ($("btn-interactive")) {
      $("btn-interactive").textContent = interactive ? "🔒 Passivo" : "🖱 Clicável";
      $("btn-interactive").classList.toggle("active", interactive);
    }

    postHost({ type: "click_through", enabled: !interactive });
    postHost({ type: "visible", visible: ui.visible !== false });
  }

  function renderProfileUI() {
    const p = state.profile;
    if (!p) return;
    const root = $("hud-root");
    root.classList.toggle("mode-cover", p.overlay_mode === "cover");
    root.classList.toggle("mode-above", p.overlay_mode !== "cover");

    $("hud-game-badge").textContent = p.game_id || "default";
    $("hud-outbox-badge").textContent = `${state.pending_outbox || 0} pendentes`;

    const autoBtn = $("btn-auto");
    autoBtn.textContent = p.auto_capture ? "Auto ON" : "Auto OFF";
    autoBtn.classList.toggle("active", Boolean(p.auto_capture));

    const coverBtn = $("btn-cover");
    const modeLabel = p.overlay_mode === "cover"
      ? "Cobrir"
      : p.overlay_mode === "inplace"
        ? "Em cima (AR)"
        : "Acima";
    coverBtn.textContent = modeLabel;
    coverBtn.classList.toggle("active", p.overlay_mode === "cover" || p.overlay_mode === "inplace");

    $("sel-xray").value = p.xray_mode || "grammar";
    $("sel-overlay-mode").value = p.overlay_mode || "above";
    $("sel-direction").value = `${p.from_lang || "zh"}:${p.to_lang || "en"}`;
    $("sel-provider").value = p.translator_provider || "local_ct2";
    $("chk-pinyin").checked = p.show_pinyin !== false;
    $("chk-zhuyin").checked = Boolean(p.show_zhuyin);
    $("chk-cover-auto").checked = Boolean(p.cover_auto_capture);

    const reg = p.region;
    $("hud-region-label").textContent =
      reg && reg.w > 0 ? `Região: ${reg.x},${reg.y} ${reg.w}x${reg.h}` : "Região: não definida";

    const ct2 = (state.providers || []).find((pr) => pr.name === "local_ct2");
    const ocrTxt = state.ocr_available ? "OCR OK" : "OCR off";
    const ct2Txt = ct2?.available ? `CT2 (${ct2.device || "cpu"})` : "CT2 off";
    $("hud-health-label").textContent = `${ocrTxt} · ${ct2Txt}`;

    postHost({
      type: "mode_region",
      mode: p.overlay_mode || "above",
      region: p.region || { x: 0, y: 0, w: 0, h: 0 },
    });
  }

  function isARSubtitle(sub, profile) {
    if (!sub || !Array.isArray(sub.blocks)) return false;
    const hasSpatial = sub.blocks.some((b) => b && b.nw > 0 && b.nh > 0);
    if (!hasSpatial) return false;
    return sub.source === "full_ocr" || profile?.overlay_mode === "inplace";
  }

  function renderTokenHTML(tok, idx, selTokIdx, xrayMode, showPinyin) {
    if (!tok.is_chinese) {
      return `<span class="hud-punct">${escapeHTML(tok.text)}</span>`;
    }
    let colorCls = "";
    if (xrayMode === "srs") colorCls = classifySRS(tok);
    else if (xrayMode === "grammar") colorCls = classifyGrammar(tok);
    const py = tok.word?.pinyin || (tok.hanzi?.[0]?.pinyin_readings?.[0] || "");
    return `
      <span class="hud-tok ${colorCls} ${idx === selTokIdx ? "active" : ""}" data-tok-idx="${idx}">
        ${showPinyin && py ? `<span class="hud-tok-py">${escapeHTML(py)}</span>` : ""}
        <span class="hud-tok-zh">${escapeHTML(tok.text)}</span>
      </span>
    `;
  }

  function renderARLayer(sub, p, selTokIdx) {
    const layer = $("hud-ar-layer");
    if (!layer) return;
    const xrayMode = p.xray_mode || "grammar";
    const showPinyin = p.show_pinyin !== false;
    const vh = Math.max(360, window.innerHeight || 1080);

    let tokOffset = 0;
    const boxesHTML = (sub.blocks || []).map((blk) => {
      const blkTokens = blk.analysis?.tokens || [];
      const baseIdx = tokOffset;
      tokOffset += blkTokens.length;
      if (!(blk.nw > 0 && blk.nh > 0)) return "";

      const leftPct = clampNum((blk.nx || 0) * 100, 0, 92).toFixed(3);
      const topPct = clampNum((blk.ny || 0) * 100, 0, 92).toFixed(3);
      const minWPct = clampNum((blk.nw || 0) * 100, 2, 70).toFixed(3);

      const rawZh = Math.round((blk.nh || 0.025) * vh * 0.72);
      const zhPx = clampNum(rawZh, 12, 24);
      const pyPx = clampNum(Math.round(zhPx * 0.56), 9, 11);
      const trPx = clampNum(Math.round(zhPx * 0.72), 10, 15);

      const zhHTML = blkTokens.length > 0
        ? blkTokens.map((tok, i) => renderTokenHTML(tok, baseIdx + i, selTokIdx, xrayMode, showPinyin)).join("")
        : escapeHTML(blk.text || "");
      const trText = blk.translation?.target_text || "";

      return `
        <div class="hud-ar-box" style="left:${leftPct}%;top:${topPct}%;min-width:${minWPct}%;--ar-zh-size:${zhPx}px;--ar-py-size:${pyPx}px;--ar-tr-size:${trPx}px;">
          <div class="hud-ar-zh">${zhHTML}</div>
          ${trText ? `<div class="hud-ar-tr">${escapeHTML(trText)}</div>` : ""}
        </div>
      `;
    }).join("");

    layer.innerHTML = boxesHTML;
  }

  function renderSubtitleLine() {
    const root = $("hud-root");
    const arLayer = $("hud-ar-layer");
    const zhEl = $("hud-zh-line");
    const trEl = $("hud-tr-text");
    const metaEl = $("hud-tr-meta");
    const sub = state.subtitle;
    const p = state.profile || {};
    const ui = state.hud_ui || {};
    const selTokIdx = typeof ui.selected_token_idx === "number" ? ui.selected_token_idx : -1;

    const arActive = isARSubtitle(sub, p);
    root?.classList.toggle("ar-active", arActive);
    arLayer?.classList.toggle("hidden", !arActive);
    postHost({ type: "ar_fullscreen", enabled: arActive || p.overlay_mode === "inplace" });

    if (!sub || !sub.text) {
      const evdevEnabled = Boolean(state.config?.enable_evdev_hotkeys);
      const fullKey = state.config?.hotkeys?.capture_full || "[";
      const regCapKey = state.config?.hotkeys?.capture || "]";
      const visKey = state.config?.hotkeys?.toggle_visible || "Alt+Shift+C";
      zhEl.className = "hud-zh-line empty";
      zhEl.innerHTML = evdevEnabled
        ? `HUD passivo — <code>${escapeHTML(fullKey)}</code> tela toda · <code>${escapeHTML(regCapKey)}</code> região · <code>${escapeHTML(visKey)}</code> ligar/desligar · <code>/control</code>.`
        : `HUD passivo (atalhos COSMIC / ctl) — <code>capture-full</code> · <code>capture</code> · <code>toggle-visible</code> · <code>/control</code>.`;
      trEl.textContent = "";
      metaEl.textContent = "";
      if (arLayer) arLayer.innerHTML = "";
      $("hud-popup").classList.add("hidden");
      notifyLayout();
      return;
    }

    if (arActive) {
      renderARLayer(sub, p, selTokIdx);
    } else if (arLayer) {
      arLayer.innerHTML = "";
    }

    const tokens = sub.analysis?.tokens || [];
    const xrayMode = p.xray_mode || "grammar";
    const showPinyin = p.show_pinyin !== false;

    if (tokens.length === 0) {
      zhEl.className = "hud-zh-line";
      zhEl.textContent = sub.text;
    } else {
      zhEl.className = "hud-zh-line";
      zhEl.innerHTML = tokens
        .map((tok, idx) => renderTokenHTML(tok, idx, selTokIdx, xrayMode, showPinyin))
        .join("");
    }

    const histInfo = ui.history_count > 1 && ui.history_index >= 0
      ? ` · [${ui.history_index + 1}/${ui.history_count}]`
      : "";
    if (sub.translation?.target_text) {
      trEl.textContent = sub.translation.target_text;
      metaEl.textContent = `[${sub.translation.from_lang}→${sub.translation.to_lang} · ${sub.translation.provider}${histInfo}]`;
    } else if (sub.translate_err) {
      trEl.textContent = "";
      metaEl.textContent = sub.translate_err + histInfo;
    } else {
      trEl.textContent = "";
      metaEl.textContent = (p.translator_provider === "off" ? "[Só Dicionário]" : "") + histInfo;
    }

    if (selTokIdx >= 0 && tokens[selTokIdx]) {
      renderPopup();
    } else {
      $("hud-popup").classList.add("hidden");
      notifyLayout();
    }
  }

  function playSound(audioURL, ttsText) {
    if (activeAudio) {
      activeAudio.pause();
      activeAudio = null;
    }
    if (audioURL) {
      activeAudio = new Audio(audioURL);
      activeAudio.play().catch(() => speakFallback(ttsText));
      activeAudio.onerror = () => speakFallback(ttsText);
      return;
    }
    speakFallback(ttsText);
  }

  function speakFallback(text) {
    if (!text || !("speechSynthesis" in window)) return;
    try {
      window.speechSynthesis.cancel();
      const u = new SpeechSynthesisUtterance(text);
      u.lang = "zh-CN";
      u.rate = 0.88;
      window.speechSynthesis.speak(u);
    } catch {
      // Ignore synthesis errors
    }
  }

  async function renderPopup(statusBanner = "") {
    const popup = $("hud-popup");
    const tokens = state.subtitle?.analysis?.tokens || [];
    const ui = state.hud_ui || {};
    const selTokIdx = typeof ui.selected_token_idx === "number" ? ui.selected_token_idx : -1;
    const selHzIdx = typeof ui.selected_hanzi_idx === "number" ? ui.selected_hanzi_idx : 0;
    const tok = tokens[selTokIdx];
    if (!tok || !tok.is_chinese) {
      popup.classList.add("hidden");
      notifyLayout();
      return;
    }

    const hzList = tok.hanzi || [];
    const activeHz = hzList[selHzIdx] || hzList[0] || null;
    const w = tok.word || null;
    const wordText = w?.simplified || tok.text;

    const tabsHTML = hzList
      .map((h, i) => `<button class="pop-htab ${i === selHzIdx ? "active" : ""}" data-hz-idx="${i}" type="button">${escapeHTML(h.literal)}</button>`)
      .join("");

    let hzHTML = "";
    if (activeHz) {
      const py = (activeHz.pinyin_readings || []).join(" · ");
      const zy = state.profile?.show_zhuyin && activeHz.zhuyin_readings?.length
        ? `<div style="font-size:11px;color:#cbd5e1;">Zhuyin: ${escapeHTML(activeHz.zhuyin_readings.join(" · "))}</div>`
        : "";
      const confHTML = (activeHz.confusables || []).length
        ? `<div style="margin-top:4px;font-size:11px;color:#fde68a;">⚠️ Sósias: ${activeHz.confusables.slice(0, 3).map((c) => `${escapeHTML(c.literal)} (${escapeHTML(c.pinyin)})`).join(" · ")}</div>`
        : "";

      let strokeHTML = "";
      if (strokesExpanded) {
        const detail = strokesCache.get(activeHz.literal);
        if (!detail) {
          strokeHTML = `<div style="font-size:11px;color:var(--muted);margin-top:4px;">Carregando traços...</div>`;
        } else if (detail.strokes_svg?.strokes?.length) {
          strokeHTML = `
            <div class="pop-strokes">
              <svg class="pop-svg" viewBox="0 0 1024 1024">
                <g transform="scale(1, -1) translate(0, -900)">
                  ${detail.strokes_svg.strokes.map((d) => `<path d="${escapeHTML(d)}" fill="#f8fafc" opacity="0.9"></path>`).join("")}
                </g>
              </svg>
              <div style="font-size:11px;color:var(--muted);">${detail.stroke_count} traços · ${escapeHTML(detail.decomposition || "")}</div>
            </div>
          `;
        }
      }

      hzHTML = `
        <div class="pop-section">
          <div class="pop-tag">Camada 1 · Hanzi (${escapeHTML(activeHz.card_status || "none")})</div>
          <div class="pop-row">
            <div>
              <span class="pop-big">${escapeHTML(activeHz.literal)}</span>
              <span style="color:#93c5fd;margin-left:6px;">${escapeHTML(py)}</span>
            </div>
            <div style="font-size:11px;color:var(--muted);">
              ${activeHz.radical ? `Radical ${escapeHTML(activeHz.radical)}` : ""} ${activeHz.stroke_count ? `· ${activeHz.stroke_count} tr.` : ""}
            </div>
          </div>
          ${zy}
          <div style="margin-top:3px;">${escapeHTML((activeHz.meanings_en || []).slice(0, 4).join("; "))}</div>
          ${confHTML}
          ${strokeHTML}
          <div class="pop-actions">
            ${
              activeHz.card_status && activeHz.card_status !== "none"
                ? `<span class="hud-pill" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Hanzi ${escapeHTML(activeHz.literal)} nos cards</span>`
                : `<button class="hud-btn primary" data-act="mine-hanzi" data-lit="${escapeHTML(activeHz.literal)}" type="button">＋ Incluir Hanzi (${escapeHTML(activeHz.literal)})</button>`
            }
            <button class="hud-btn" data-act="toggle-strokes" data-lit="${escapeHTML(activeHz.literal)}" type="button">${strokesExpanded ? "Ocultar traços" : "Traços SVG"}</button>
            ${activeHz.audio_url ? `<button class="hud-btn" data-act="play-audio" data-audio="${escapeHTML(activeHz.audio_url)}" data-tts="${escapeHTML(activeHz.literal)}" type="button">🔊</button>` : ""}
          </div>
        </div>
      `;
    }

    const posHTML = (tok.pos || []).length
      ? tok.pos.map((p) => `<span class="hud-pill">${escapeHTML(p.code)} · ${escapeHTML(p.label_pt || p.code)}</span>`).join(" ")
      : `<span class="hud-pill">Sem tag PoS</span>`;

    const syllables = (w?.syllables || []).length
      ? w.syllables.map((s) => `<span class="tone-${s.tone || 5}">${escapeHTML(s.text)}</span>`).join(" ")
      : escapeHTML(w?.pinyin || "");

    const hk = state.config?.hotkeys || {};
    const wordHTML = `
      <div class="pop-section">
        <div class="pop-tag">Camada 2 & 3 · Palavra &amp; Gramática (${escapeHTML(w?.card_status || "none")})</div>
        <div class="pop-row">
          <div>
            <span class="pop-big">${escapeHTML(wordText)}</span>
            <span style="margin-left:6px;font-weight:600;">${syllables}</span>
          </div>
          <div>${posHTML}</div>
        </div>
        <div style="margin-top:4px;">${escapeHTML((w?.meanings_en || []).slice(0, 4).join("; "))}</div>
        ${w && !w.hanzi_gate_ready && w.missing_hanzi?.length ? `<div style="font-size:11px;color:#fde68a;margin-top:4px;">Gate Hanzi-First faltando: ${escapeHTML(w.missing_hanzi.join(" "))}</div>` : ""}
        <div class="pop-actions">
          ${
            w?.card_status && w.card_status !== "none"
              ? `<span class="hud-pill" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Já nos seus cards</span>`
              : `<button class="hud-btn primary" data-act="mine-vocab" type="button">＋ Puxar p/ Estudar</button>`
          }
          ${w?.audio_url ? `<button class="hud-btn" data-act="play-audio" data-audio="${escapeHTML(w.audio_url)}" data-tts="${escapeHTML(wordText)}" type="button">🔊 Ouvir Palavra</button>` : ""}
        </div>
        <div class="pop-hotkey-hint">
          Atalhos: ${escapeHTML(hk.prev_word || "Alt+Shift+Left")}/${escapeHTML(hk.next_word || "Alt+Shift+Right")} navegar · ${escapeHTML(hk.mine_word || "Alt+Shift+S")} salvar palavra · ${escapeHTML(hk.mine_hanzi || "Alt+Shift+H")} Hanzi · ${escapeHTML(hk.play_audio || "Alt+Shift+P")} áudio
        </div>
      </div>
    `;

    const exList = examplesCache.get(wordText);
    let exHTML = "";
    if (Array.isArray(exList) && exList.length > 0) {
      const ex = exList[0];
      exHTML = `
        <div class="pop-section" style="margin-bottom:0;">
          <div class="pop-tag">Exemplo Tatoeba (${ex.is_i_plus_one ? "i+1" : `${ex.known_percent}%`})</div>
          <div style="font-size:13px;">${escapeHTML(ex.chinese_text)}</div>
          ${ex.translation_pt || ex.translation_en ? `<div style="font-size:11px;color:var(--muted);">${escapeHTML(ex.translation_pt || ex.translation_en)}</div>` : ""}
        </div>
      `;
    }

    popup.classList.remove("hidden");
    popup.innerHTML = `
      <div class="pop-head">
        <div class="pop-hanzi-tabs">${tabsHTML}</div>
        <button class="hud-btn" data-act="close-popup" type="button">✕</button>
      </div>
      ${hzHTML}
      ${wordHTML}
      ${exHTML}
      ${statusBanner ? `<div class="hud-feedback" style="margin-top:6px;">${escapeHTML(statusBanner)}</div>` : ""}
    `;
    notifyLayout();

    if (!examplesCache.has(wordText)) {
      examplesCache.set(wordText, []);
      fetch(`/api/examples?text=${encodeURIComponent(wordText)}&limit=1`)
        .then((r) => r.json())
        .then((data) => {
          if (Array.isArray(data.examples)) {
            examplesCache.set(wordText, data.examples);
            if (state.hud_ui?.selected_token_idx >= 0) renderPopup();
          }
        })
        .catch(() => {});
    }
  }

  async function apiPost(path, body) {
    const resp = await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body || {}),
    });
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`);
    return data;
  }

  async function patchProfile(patch) {
    try {
      state.profile = await apiPost("/api/profile", patch);
      renderProfileUI();
      renderSubtitleLine();
    } catch (err) {
      showFeedback(err.message, "err");
    }
  }

  function wireEvents() {
    $("btn-capture-full")?.addEventListener("click", () => apiPost("/api/action", { action: "capture_full" }).catch((e) => showToast(e.message, "err")));
    $("btn-capture").addEventListener("click", () => apiPost("/api/action", { action: "capture" }).catch((e) => showToast(e.message, "err")));
    $("btn-auto").addEventListener("click", () => apiPost("/api/action", { action: "toggle_auto" }).catch(() => {}));
    $("btn-cover").addEventListener("click", () => apiPost("/api/action", { action: "toggle_mode" }).catch(() => {}));
    $("btn-region").addEventListener("click", () => apiPost("/api/action", { action: "select_region" }).catch((e) => showToast(e.message, "err")));
    $("btn-interactive").addEventListener("click", () => apiPost("/api/action", { action: "toggle_interactive" }).catch(() => {}));
    $("btn-clear")?.addEventListener("click", () => apiPost("/api/action", { action: "clear" }).catch((e) => showToast(e.message, "err")));
    $("btn-menu").addEventListener("click", () => {
      drawerOpen = !drawerOpen;
      $("hud-drawer").classList.toggle("hidden", !drawerOpen);
      $("btn-menu").classList.toggle("active", drawerOpen);
      notifyLayout();
    });
    $("btn-quit").addEventListener("click", async () => {
      await apiPost("/api/quit", {}).catch(() => {});
      postHost({ type: "close" });
    });

    $("sel-xray").addEventListener("change", (e) => patchProfile({ xray_mode: e.target.value }));
    $("sel-overlay-mode").addEventListener("change", (e) => patchProfile({ overlay_mode: e.target.value }));
    $("sel-direction").addEventListener("change", (e) => {
      const [from_lang, to_lang] = e.target.value.split(":");
      const model_profile = (to_lang === "pt" || from_lang === "pt" || to_lang === "zh")
        ? "nllb-600m"
        : "opus-mt-zh-en";
      patchProfile({ from_lang, to_lang, model_profile });
    });
    $("sel-provider").addEventListener("change", (e) => patchProfile({ translator_provider: e.target.value }));
    $("chk-pinyin").addEventListener("change", (e) => patchProfile({ show_pinyin: e.target.checked }));
    $("chk-zhuyin").addEventListener("change", (e) => patchProfile({ show_zhuyin: e.target.checked }));
    $("chk-cover-auto").addEventListener("change", (e) => patchProfile({ cover_auto_capture: e.target.checked }));

    const qi = $("quick-input");
    qi.addEventListener("focus", () => postHost({ type: "focus", keyboard: true }));
    qi.addEventListener("blur", () => postHost({ type: "focus", keyboard: false }));

    $("quick-form").addEventListener("submit", async (e) => {
      e.preventDefault();
      const txt = qi.value.trim();
      if (!txt) return;
      try {
        await apiPost("/api/subtitle", { text: txt, source: "quick_translate" });
        qi.value = "";
      } catch (err) {
        showFeedback(err.message, "err");
      }
    });

    function handleTokenClick(e) {
      const tokEl = e.target.closest("[data-tok-idx]");
      if (!tokEl) return;
      const idx = Number(tokEl.dataset.tokIdx);
      const nextIdx = state.hud_ui?.selected_token_idx === idx ? -1 : idx;
      strokesExpanded = false;
      apiPost("/api/ui-state", { selected_token_idx: nextIdx, selected_hanzi_idx: 0 }).catch(() => {});
    }

    $("hud-zh-line").addEventListener("click", handleTokenClick);
    $("hud-ar-layer")?.addEventListener("click", handleTokenClick);

    $("hud-popup").addEventListener("click", async (e) => {
      const tab = e.target.closest("[data-hz-idx]");
      if (tab) {
        const hzIdx = Number(tab.dataset.hzIdx) || 0;
        strokesExpanded = false;
        apiPost("/api/ui-state", { selected_hanzi_idx: hzIdx }).catch(() => {});
        return;
      }
      const btn = e.target.closest("[data-act]");
      if (!btn) return;
      const act = btn.dataset.act;
      if (act === "close-popup") {
        apiPost("/api/action", { action: "clear_selection" }).catch(() => {});
        return;
      }
      if (act === "play-audio") {
        playSound(btn.dataset.audio, btn.dataset.tts);
        return;
      }
      if (act === "toggle-strokes") {
        const lit = btn.dataset.lit;
        strokesExpanded = !strokesExpanded;
        renderPopup();
        if (strokesExpanded && lit && !strokesCache.has(lit)) {
          fetch(`/api/hanzi/${encodeURIComponent(lit)}`)
            .then((r) => r.json())
            .then((d) => {
              strokesCache.set(lit, d);
              renderPopup();
            })
            .catch(() => {});
        }
        return;
      }
      if (act === "mine-hanzi") {
        try {
          const lit = btn.dataset.lit;
          await apiPost("/api/mine-hanzi", {
            literal: lit,
            sentence_text: state.subtitle?.text || "",
          });
          renderPopup(`Hanzi ${lit} salvo offline!`);
        } catch (err) {
          renderPopup(err.message);
        }
        return;
      }
      if (act === "mine-vocab") {
        try {
          const res = await apiPost("/api/action", { action: "mine_word" });
          renderPopup(res.message || "Palavra salva offline!");
        } catch (err) {
          renderPopup(err.message);
        }
      }
    });
  }

  function connectSSE() {
    const es = new EventSource("/api/events");
    es.addEventListener("state", (e) => {
      state = JSON.parse(e.data);
      postHost({ type: "ready" });
      applyVisualConfig();
      renderProfileUI();
      renderSubtitleLine();
    });
    es.addEventListener("config", (e) => {
      state.config = JSON.parse(e.data);
      applyVisualConfig();
      renderSubtitleLine();
    });
    es.addEventListener("profile", (e) => {
      state.profile = JSON.parse(e.data);
      renderProfileUI();
      renderSubtitleLine();
    });
    es.addEventListener("hud_ui", (e) => {
      state.hud_ui = JSON.parse(e.data);
      strokesExpanded = false;
      applyVisualConfig();
      renderSubtitleLine();
    });
    es.addEventListener("subtitle", (e) => {
      state.subtitle = JSON.parse(e.data);
      strokesExpanded = false;
      renderSubtitleLine();
    });
    es.addEventListener("outbox", (e) => {
      const d = JSON.parse(e.data);
      state.pending_outbox = d.pending_outbox ?? state.pending_outbox;
      if ($("hud-outbox-badge")) {
        $("hud-outbox-badge").textContent = `${state.pending_outbox} pendentes`;
      }
    });
    es.addEventListener("toast", (e) => {
      const d = JSON.parse(e.data);
      showToast(d.text || "", d.kind || "ok");
    });
    es.addEventListener("play_audio", (e) => {
      const d = JSON.parse(e.data);
      playSound(d.audio_url || "", d.text || "");
    });
    es.addEventListener("host_cmd", (e) => {
      const d = JSON.parse(e.data);
      postHost(d);
    });
  }

  wireEvents();
  connectSSE();
})();
