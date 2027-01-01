(function (globalScope) {
  "use strict";

  const CJK_REGEX = /[\u3400-\u9fff]/;
  const SKIP_TAGS = new Set([
    "SCRIPT", "STYLE", "NOSCRIPT", "TEXTAREA", "INPUT", "SELECT", "OPTION", "SVG", "CODE", "PRE",
  ]);

  const PRONOUN_FALLBACK = new Set([
    "我", "你", "您", "他", "她", "它", "我们", "你们", "他们", "她们", "它们", "咱们",
    "自己", "大家", "别人", "这", "那", "哪", "这里", "那里", "哪里", "这儿", "那儿", "哪儿",
    "谁", "什么", "怎么", "怎样", "多少",
  ]);
  const PARTICLE_FALLBACK = new Set([
    "的", "了", "着", "过", "吗", "呢", "吧", "啊", "呀", "嘛", "啦", "地", "得",
    "把", "被", "在", "从", "向", "往", "对", "对于", "关于", "跟", "和", "与", "及",
    "或", "或者", "还是", "但", "但是", "可是", "不过", "因为", "所以", "虽然", "如果", "要是",
  ]);
  const NUM_MEASURE_FALLBACK = new Set([
    "一", "二", "两", "三", "四", "五", "六", "七", "八", "九", "十", "百", "千", "万", "零",
    "个", "位", "本", "张", "条", "只", "件", "次", "种", "些", "双", "杯", "块", "岁",
  ]);


  function classifyGrammarClass(token) {
    const codes = (token.pos || []).map((p) => p.code);
    if (codes.includes("代") || PRONOUN_FALLBACK.has(token.text)) {
      return "mlab-pos-pron";
    }
    if (
      codes.some((c) => c === "助" || c === "介" || c === "连" || c === "叹") ||
      PARTICLE_FALLBACK.has(token.text)
    ) {
      return "mlab-pos-part";
    }
    if (codes.some((c) => c === "量" || c === "数") || NUM_MEASURE_FALLBACK.has(token.text)) {
      return "mlab-pos-num";
    }
    if (codes.some((c) => c === "动" || c === "能愿" || c === "趋")) {
      return "mlab-pos-verb";
    }
    if (codes.some((c) => c === "形" || c === "副")) {
      return "mlab-pos-adj";
    }
    if (codes.some((c) => c === "名" || c === "专" || c === "时" || c === "方")) {
      return "mlab-pos-noun";
    }

    // Fallback heuristic for CC-CEDICT-only words without explicit HSK PoS tag
    const firstGloss = (token.word?.meanings_en?.[0] || "").toLowerCase();
    if (firstGloss.startsWith("to ")) {
      return "mlab-pos-verb";
    }
    if (firstGloss.includes("classifier for") || firstGloss.startsWith("measure word")) {
      return "mlab-pos-num";
    }
    if (token.word) {
      return "mlab-pos-noun";
    }
    return "mlab-pos-other";
  }

  function classifySRSClass(token) {
    const ws = token.word?.card_status;
    if (ws && ws !== "none") {
      return `mlab-srs-${ws}`;
    }
    const hanzi = Array.isArray(token.hanzi) ? token.hanzi : [];
    if (hanzi.length === 0) return "mlab-srs-none";

    let studied = 0;
    let rank = 99; // 1=new, 2=learning/relearning, 3=review
    for (const h of hanzi) {
      const st = h.card_status || "none";
      if (st === "none") continue;
      studied++;
      if (st === "new") rank = Math.min(rank, 1);
      else if (st === "learning" || st === "relearning") rank = Math.min(rank, 2);
      else if (st === "review") rank = Math.min(rank, 3);
    }

    if (studied === 0) return "mlab-srs-none";
    if (studied < hanzi.length) return "mlab-srs-partial";
    if (rank === 3) return "mlab-srs-review";
    if (rank === 2) return "mlab-srs-learning";
    return "mlab-srs-new";
  }

  if (typeof module !== "undefined" && module.exports) {
    module.exports = { classifyGrammarClass, classifySRSClass };
  }
  if (typeof document === "undefined") {
    return;
  }

  const ext = (globalScope.MandarimLabExt = globalScope.MandarimLabExt || {});
  const state = ext.state;
  const ROOT_ID = ext.popup?.ROOT_ID || "mandarim-lab-root";

  let isApplyingXRay = false;
  let xrayRunVersion = 0;

  function clearPageXRay() {
    isApplyingXRay = true;
    try {
      const spans = document.querySelectorAll("span.mlab-xr, span.mlab-hl");
      const parents = new Set();
      for (const sp of spans) {
        const parent = sp.parentNode;
        if (!parent) continue;
        parents.add(parent);
        parent.replaceChild(document.createTextNode(sp.textContent || ""), sp);
      }
      for (const p of parents) {
        p.normalize();
      }
      state.pageStats = { totalHanzi: 0, knownHanzi: 0, tokensCount: 0 };
      renderFloatingLegend();
    } finally {
      isApplyingXRay = false;
    }
  }

  function isOwnSRSInterface() {
    if (location.pathname === "/test-page") return false;
    return Boolean(document.querySelector("header.topbar a.brand"));
  }

  async function applyPageXRay(resetExisting = true) {
    const myVersion = ++xrayRunVersion;
    if (resetExisting) {
      clearPageXRay();
    }
    if (!state.settings.enabled || state.settings.xrayMode === "off" || !document.body || isOwnSRSInterface()) {
      renderFloatingLegend();
      return;
    }

    await colorizeCJKNodes(document.body, myVersion);
  }

  async function colorizeCJKNodes(rootEl, runVersion) {
    const longTextOnly = Boolean(state.settings?.xrayLongTextOnly);
    const BLOCK_SEL = "p, li, td, th, dd, dt, blockquote, article, section, main, h1, h2, h3, h4, h5, h6, div";
    const walker = document.createTreeWalker(rootEl, NodeFilter.SHOW_TEXT, {
      acceptNode(n) {
        const txt = n.data;
        if (!txt || !CJK_REGEX.test(txt)) return NodeFilter.FILTER_REJECT;
        const p = n.parentElement;
        if (!p) return NodeFilter.FILTER_REJECT;
        if (SKIP_TAGS.has(p.tagName) || p.isContentEditable) return NodeFilter.FILTER_REJECT;
        if (p.closest(`#${ROOT_ID}`) || p.closest(".mlab-xr")) return NodeFilter.FILTER_REJECT;
        if (longTextOnly) {
          const blk = p.closest(BLOCK_SEL) || p;
          const matches = (blk.textContent || "").match(/[\u3400-\u9fff]/g);
          if (!matches || matches.length < 12) return NodeFilter.FILTER_REJECT;
        }
        return NodeFilter.FILTER_ACCEPT;
      },
    });

    const textNodes = [];
    let cur;
    while ((cur = walker.nextNode())) {
      textNodes.push(cur);
      if (textNodes.length >= 1200) break;
    }

    if (textNodes.length === 0) {
      renderFloatingLegend();
      return;
    }

    // Deduplicate identical strings across DOM nodes
    const uniqueTexts = [];
    const textToIndex = new Map();
    for (const n of textNodes) {
      if (!textToIndex.has(n.data)) {
        textToIndex.set(n.data, uniqueTexts.length);
        uniqueTexts.push(n.data);
      }
    }

    const tokenResultsByText = new Map();
    const BATCH_SIZE = 120;
    for (let i = 0; i < uniqueTexts.length; i += BATCH_SIZE) {
      if (runVersion !== xrayRunVersion) return;
      const slice = uniqueTexts.slice(i, i + BATCH_SIZE);
      const resp = await ext.sendMsg({ type: "SEGMENT_BATCH", texts: slice });
      if (!resp.ok || !Array.isArray(resp.data?.results)) {
        return;
      }
      for (let j = 0; j < slice.length; j++) {
        tokenResultsByText.set(slice[j], resp.data.results[j] || []);
      }
    }

    if (runVersion !== xrayRunVersion) return;

    const mode = state.settings.xrayMode;
    const spaced = state.settings.xraySpacing !== false;

    isApplyingXRay = true;
    try {
      for (const textNode of textNodes) {
        if (!textNode.isConnected || !textNode.parentNode) continue;
        const tokens = tokenResultsByText.get(textNode.data);
        if (!tokens || tokens.length === 0) continue;

        const frag = document.createDocumentFragment();
        let hasChinese = false;

        for (const tok of tokens) {
          if (!tok.is_chinese) {
            frag.appendChild(document.createTextNode(tok.text));
            continue;
          }
          hasChinese = true;
          state.pageStats.tokensCount++;
          if (Array.isArray(tok.hanzi)) {
            for (const h of tok.hanzi) {
              state.pageStats.totalHanzi++;
              if (h.card_status && h.card_status !== "none") {
                state.pageStats.knownHanzi++;
              }
            }
          }

          const span = document.createElement("span");
          const colorCls = mode === "srs" ? classifySRSClass(tok) : classifyGrammarClass(tok);
          span.className = `mlab-xr ${colorCls}${spaced ? " mlab-spaced" : ""}`;
          span.textContent = tok.text;
          frag.appendChild(span);
        }

        if (hasChinese) {
          textNode.parentNode.replaceChild(frag, textNode);
        }
      }
    } finally {
      isApplyingXRay = false;
    }

    renderFloatingLegend();
  }

  function renderFloatingLegend() {
    ext.popup.ensureShadowPopup();
    if (!state.legendEl) return;

    if (!state.settings.enabled || state.tabPaused || state.settings.showFloatingLegend === false || state.settings.xrayMode === "off" || state.pageStats.totalHanzi === 0) {
      state.legendEl.classList.add("hidden");
      return;
    }

    const pct = state.pageStats.totalHanzi > 0
      ? Math.round((state.pageStats.knownHanzi * 100) / state.pageStats.totalHanzi)
      : 0;

    state.legendEl.classList.remove("hidden");
    if (state.settings.legendCollapsed) {
      state.legendEl.innerHTML = `
        <button class="mlab-leg-mini" data-leg-action="toggle-collapse" title="Expandir legenda Raio-X">
          <span>汉字 Raio-X</span>
          <span class="mlab-leg-pct">${pct}% SRS</span>
          <span>▴</span>
        </button>
      `;
      return;
    }

    const isGram = state.settings.xrayMode === "grammar";
    const chipsHTML = isGram
      ? `
        <span class="mlab-lchip"><i style="background:#a855f7"></i>Pron/Suj</span>
        <span class="mlab-lchip"><i style="background:#e11d48"></i>Verbo</span>
        <span class="mlab-lchip"><i style="background:#f59e0b"></i>Partícula</span>
        <span class="mlab-lchip"><i style="background:#3b82f6"></i>Subst.</span>
        <span class="mlab-lchip"><i style="background:#10b981"></i>Adj/Adv</span>
        <span class="mlab-lchip"><i style="background:#06b6d4"></i>Num/Cl.</span>
      `
      : `
        <span class="mlab-lchip"><i style="background:#22c55e"></i>Dominado</span>
        <span class="mlab-lchip"><i style="background:#f59e0b"></i>Aprendendo</span>
        <span class="mlab-lchip"><i style="background:#3b82f6"></i>Na fila</span>
        <span class="mlab-lchip"><i style="background:#06b6d4"></i>Parcial</span>
      `;

    state.legendEl.innerHTML = `
      <div class="mlab-leg-box">
        <div class="mlab-leg-top">
          <div class="mlab-leg-modes">
            <button class="mlab-lmode ${isGram ? "active" : ""}" data-leg-action="set-mode" data-mode="grammar">Gramática</button>
            <button class="mlab-lmode ${!isGram ? "active" : ""}" data-leg-action="set-mode" data-mode="srs">Meu SRS (${pct}%)</button>
            <button class="mlab-lmode" data-leg-action="set-mode" data-mode="off" title="Desligar cores na página">Off</button>
          </div>
          <button class="mlab-icon-btn" data-leg-action="toggle-collapse" title="Minimizar legenda">▾</button>
        </div>
        <div class="mlab-leg-chips">${chipsHTML}</div>
      </div>
    `;
  }

  async function handleLegendClick(e) {
    const btn = e.target.closest("[data-leg-action]");
    if (!btn) return;
    e.preventDefault();
    e.stopPropagation();

    const act = btn.dataset.legAction;
    if (act === "toggle-collapse") {
      state.settings.legendCollapsed = !state.settings.legendCollapsed;
      renderFloatingLegend();
      await ext.sendMsg({ type: "UPDATE_SETTINGS", settings: { legendCollapsed: state.settings.legendCollapsed } });
      return;
    }
    if (act === "set-mode") {
      const nextMode = btn.dataset.mode || "off";
      if (nextMode === state.settings.xrayMode) return;
      state.settings.xrayMode = nextMode;
      await ext.sendMsg({ type: "UPDATE_SETTINGS", settings: { xrayMode: nextMode } });
      await applyPageXRay(true);
    }
  }

  ext.xray = {
    classifyGrammarClass,
    classifySRSClass,
    clearPageXRay,
    isOwnSRSInterface,
    applyPageXRay,
    colorizeCJKNodes,
    renderFloatingLegend,
    handleLegendClick,
    isApplying: () => isApplyingXRay,
    currentVersion: () => xrayRunVersion,
  };
})(typeof globalThis !== "undefined" ? globalThis : this);
