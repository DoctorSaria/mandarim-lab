import { $, escapeHTML } from "./config.js";
import { idbGetAll } from "./idb.js";

const STORAGE_KEY = "mlab_pwa_ime_enabled";
const PUNCT_MAP = {
  ".": "。",
  ",": "，",
  "?": "？",
  "!": "！",
  ":": "：",
  ";": "；",
};

const COMMON_SINGLE_HANZI = [
  "的", "一", "是", "不", "了", "在", "人", "有", "我", "他",
  "这", "个", "们", "中", "来", "上", "大", "为", "和", "国",
  "地", "到", "以", "说", "时", "要", "就", "出", "会", "可",
  "也", "你", "对", "生", "能", "而", "子", "那", "得", "于",
  "着", "下", "自", "之", "年", "过", "发", "后", "作", "里",
  "用", "道", "行", "所", "然", "家", "种", "事", "成", "方",
  "多", "经", "么", "去", "法", "学", "如", "都", "同", "现",
  "当", "没", "动", "面", "起", "看", "定", "天", "分", "还",
  "进", "好", "小", "部", "其", "些", "主", "样", "理", "心",
  "她", "本", "前", "开", "但", "因", "只", "从", "想", "实",
  "日", "机", "十", "工", "明", "知", "全", "三", "又", "关",
  "点", "正", "外", "两", "高", "间", "问", "很", "最", "重",
  "手", "向", "头", "文", "体", "美", "见", "新", "果", "加",
  "西", "月", "话", "回", "老", "给", "先", "海", "东", "水",
  "名", "真", "走", "几", "口", "认", "气", "题", "活", "更",
  "别", "打", "女", "四", "电", "少", "才", "太", "再", "做",
  "山", "马", "五", "书", "听", "白", "飞", "风", "车", "快",
  "证", "怎", "呢", "叫", "字", "爱", "红", "吗", "吧", "啊",
  "哪", "谁", "睡", "喝", "吃", "买", "卖", "茶", "饭", "钱",
  "绿", "旅", "妈", "爸", "哥", "姐", "弟", "妹", "朋", "友",
  "喜", "欢", "校", "狗", "猫", "鱼", "鸟", "花", "雨", "冷",
  "热", "忙", "累", "写", "读", "玩", "坐", "跑", "洗", "拿",
  "送", "等", "帮", "找", "忘", "懂", "错",
];

const COMMON_HANZI_BONUS = (() => {
  const m = new Map();
  const total = COMMON_SINGLE_HANZI.length;
  COMMON_SINGLE_HANZI.forEach((ch, idx) => {
    if (!m.has(ch)) {
      m.set(ch, 150 + Math.round(((total - idx) * 300) / total));
    }
  });
  return m;
})();

function normalizePinyinKey(raw) {
  const clean = String(raw || "")
    .toLowerCase()
    .replace(/u:/g, "v")
    .replace(/ü/g, "v")
    .replace(/[ǖǘǚǜ]/g, "v")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "");
  const primary = clean.replace(/[^a-z]/g, "");
  const alt = primary.includes("v") ? primary.replace(/v/g, "u") : "";
  return { primary, alt };
}

function hskBoost(lvl) {
  const n = Number(lvl || 0);
  if (n >= 1 && n <= 6) return (7 - n) * 100;
  if (n === 7) return 50;
  return 0;
}

function isEligibleInput(el) {
  if (!el || el.disabled || el.readOnly) return false;
  if (el.dataset?.noIme === "1") return false;
  if (el.tagName === "TEXTAREA") return true;
  if (el.tagName !== "INPUT") return false;
  const t = String(el.type || "text").toLowerCase();
  return t === "text" || t === "search" || t === "";
}

export function initOfflineIME({ getCards }) {
  let enabled = false;
  try {
    enabled = localStorage.getItem(STORAGE_KEY) === "1";
  } catch {
    enabled = false;
  }

  let indexByKey = new Map();
  let sortedKeys = [];
  let knownVocab = new Set();
  let knownHanzi = new Set();

  let activeInput = null;
  let buffer = "";
  let candidates = [];
  let selectedIdx = 0;
  let toastTimer = null;

  function addEntry(key, rec) {
    if (!key || key.length > 28 || !rec.text) return;
    let list = indexByKey.get(key);
    if (!list) {
      list = [];
      indexByKey.set(key, list);
    }
    const existing = list.find((item) => item.text === rec.text);
    if (existing) {
      if (rec.baseScore > existing.baseScore) {
        Object.assign(existing, rec);
      }
      return;
    }
    list.push(rec);
  }

  async function hydrate(preloadedHanzi = null, preloadedVocab = null) {
    const [hanziList, vocabList] = await Promise.all([
      preloadedHanzi || idbGetAll("dict_hanzi"),
      preloadedVocab || idbGetAll("dict_vocab"),
    ]);

    indexByKey = new Map();
    knownVocab = new Set();
    knownHanzi = new Set();

    // Seed from user's own SRS cards first so IME works immediately even before downloading dict pack.
    for (const sc of getCards?.() || []) {
      if (sc?.Hanzi?.literal) {
        knownHanzi.add(sc.Hanzi.literal);
        const pyList = sc.Hanzi.pinyin_readings || [];
        const base = 460 + hskBoost(sc.Hanzi.hsk_level_min) + (COMMON_HANZI_BONUS.get(sc.Hanzi.literal) || 0);
        for (const py of pyList) {
          const { primary, alt } = normalizePinyinKey(py);
          addEntry(primary, { text: sc.Hanzi.literal, pinyin: py, meaning: sc.Hanzi.meanings_en?.[0] || "", baseScore: base });
          if (alt) addEntry(alt, { text: sc.Hanzi.literal, pinyin: py, meaning: sc.Hanzi.meanings_en?.[0] || "", baseScore: base - 25 });
        }
      }
      if (sc?.Vocab?.Simplified) {
        knownVocab.add(sc.Vocab.Simplified);
        const py = sc.Vocab.Pinyin || sc.Vocab.PinyinNumbered || "";
        const { primary, alt } = normalizePinyinKey(py);
        const base = 600 + hskBoost(sc.Vocab.HSKLevelMin) + (COMMON_HANZI_BONUS.get(sc.Vocab.Simplified) || 80);
        addEntry(primary, { text: sc.Vocab.Simplified, pinyin: sc.Vocab.Pinyin || py, meaning: sc.Vocab.MeaningsEN?.[0] || "", baseScore: base });
        if (alt) addEntry(alt, { text: sc.Vocab.Simplified, pinyin: sc.Vocab.Pinyin || py, meaning: sc.Vocab.MeaningsEN?.[0] || "", baseScore: base - 25 });
      }
    }

    for (const h of hanziList || []) {
      if (!h?.literal) continue;
      const base = 420 + hskBoost(h.hsk_level_min) + (COMMON_HANZI_BONUS.get(h.literal) || 0);
      for (const [i, py] of (h.pinyin_readings || []).entries()) {
        const { primary, alt } = normalizePinyinKey(py);
        const sc = base - (i > 0 ? 40 : 0);
        addEntry(primary, { text: h.literal, pinyin: py, meaning: h.meanings_en?.[0] || "", baseScore: sc });
        if (alt) addEntry(alt, { text: h.literal, pinyin: py, meaning: h.meanings_en?.[0] || "", baseScore: sc - 25 });
      }
    }

    for (const v of vocabList || []) {
      if (!v?.simplified) continue;
      const py = v.pinyin_numbered || v.pinyin || "";
      const { primary, alt } = normalizePinyinKey(py);
      const rc = Array.from(v.simplified).length;
      const base = 560 + hskBoost(v.hsk_level_min) + (rc === 1 ? COMMON_HANZI_BONUS.get(v.simplified) || 0 : rc <= 3 ? 110 : 60);
      const mean = v.meanings_pt?.[0] || v.meanings_en?.[0] || "";
      addEntry(primary, { text: v.simplified, pinyin: v.pinyin || py, meaning: mean, baseScore: base });
      if (alt) addEntry(alt, { text: v.simplified, pinyin: v.pinyin || py, meaning: mean, baseScore: base - 25 });
    }

    for (const [k, list] of indexByKey.entries()) {
      list.sort((a, b) => b.baseScore - a.baseScore);
      if (list.length > 32) {
        indexByKey.set(k, list.slice(0, 32));
      }
    }
    sortedKeys = Array.from(indexByKey.keys()).sort();
  }

  function scoreRec(rec, bonus = 0) {
    let sc = rec.baseScore + bonus;
    if (knownVocab.has(rec.text)) sc += 900;
    else if (knownHanzi.has(rec.text)) sc += 750;
    return sc;
  }

  function composeGreedy(baseKey) {
    const texts = [];
    const pys = [];
    let pos = 0;
    let chunks = 0;
    while (pos < baseKey.length && chunks < 10) {
      let bestLen = 0;
      let bestRec = null;
      let bestScore = -1;
      for (let l = Math.min(14, baseKey.length - pos); l >= 1; l--) {
        const sub = baseKey.slice(pos, pos + l);
        const list = indexByKey.get(sub);
        if (!list || list.length === 0) continue;
        let top = list[0];
        let topSc = scoreRec(top);
        for (let i = 1; i < Math.min(6, list.length); i++) {
          const s = scoreRec(list[i]);
          if (s > topSc) {
            topSc = s;
            top = list[i];
          }
        }
        bestLen = l;
        bestRec = top;
        bestScore = topSc;
        break;
      }
      if (!bestLen || bestScore < 0) break;
      texts.push(bestRec.text);
      if (bestRec.pinyin) pys.push(bestRec.pinyin);
      pos += bestLen;
      chunks++;
    }
    if (chunks < 2) return null;
    return { text: texts.join(""), pinyin: pys.join(" "), consumed: pos };
  }

  function lookupCandidates(rawQuery, limit = 8) {
    const cleanRaw = String(rawQuery || "").toLowerCase().replace(/[^a-z']/g, "");
    const baseKey = cleanRaw.replace(/'/g, "");
    if (!baseKey) return [];

    const best = new Map();
    const push = (cand) => {
      const prev = best.get(cand.text);
      if (!prev || cand.score > prev.score) best.set(cand.text, cand);
    };

    const exact = indexByKey.get(baseKey) || [];
    for (const rec of exact) {
      push({ text: rec.text, pinyin: rec.pinyin, meaning: rec.meaning, consumed: cleanRaw.length, score: scoreRec(rec, 1200) });
    }

    if (baseKey.length >= 2) {
      let scanned = 0;
      for (const k of sortedKeys) {
        if (!k.startsWith(baseKey) || k === baseKey) continue;
        if (k.length - baseKey.length > 7) continue;
        scanned++;
        const list = indexByKey.get(k) || [];
        for (let i = 0; i < Math.min(3, list.length); i++) {
          const rec = list[i];
          push({
            text: rec.text,
            pinyin: rec.pinyin,
            meaning: rec.meaning,
            consumed: cleanRaw.length,
            score: scoreRec(rec, 380 - (k.length - baseKey.length) * 35),
          });
        }
        if (scanned >= 30) break;
      }
    }

    if (baseKey.length >= 3 && exact.length === 0) {
      const comp = composeGreedy(baseKey);
      if (comp) {
        push({
          text: comp.text,
          pinyin: comp.pinyin,
          meaning: "frase composta",
          consumed: comp.consumed >= baseKey.length ? cleanRaw.length : comp.consumed,
          score: 2400,
        });
      }
      for (let l = Math.min(10, baseKey.length - 1); l >= 1; l--) {
        const list = indexByKey.get(baseKey.slice(0, l));
        if (!list || list.length === 0) continue;
        for (let i = 0; i < Math.min(4, list.length); i++) {
          const rec = list[i];
          push({
            text: rec.text,
            pinyin: rec.pinyin,
            meaning: rec.meaning,
            consumed: l,
            score: scoreRec(rec, 250 + l * 40),
          });
        }
        if (l >= 2) break;
      }
    }

    return Array.from(best.values())
      .sort((a, b) => b.score - a.score)
      .slice(0, limit);
  }

  function ensurePopup() {
    let pop = $("pwa-ime-popup");
    if (pop) return pop;
    pop = document.createElement("div");
    pop.id = "pwa-ime-popup";
    pop.className = "ime-popup hidden";
    pop.addEventListener("pointerdown", (e) => {
      const btn = e.target.closest("[data-ime-idx]");
      if (!btn) return;
      e.preventDefault();
      commitCandidate(Number(btn.dataset.imeIdx));
    });
    document.body.appendChild(pop);
    return pop;
  }

  function showToast(msg) {
    let toast = $("pwa-ime-toast");
    if (!toast) {
      toast = document.createElement("div");
      toast.id = "pwa-ime-toast";
      toast.className = "ime-toast hidden";
      document.body.appendChild(toast);
    }
    toast.textContent = msg;
    toast.classList.remove("hidden");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toast.classList.add("hidden"), 2300);
  }

  function syncUI() {
    for (const btn of document.querySelectorAll("[data-pwa-ime-toggle]")) {
      btn.setAttribute("aria-pressed", enabled ? "true" : "false");
      btn.classList.toggle("is-active", enabled);
      const shortLbl = btn.querySelector("[data-pwa-ime-label]");
      if (shortLbl) shortLbl.textContent = enabled ? "中" : "PT";
      const longLbl = btn.querySelector("[data-pwa-ime-label-long]");
      if (longLbl) longLbl.textContent = enabled ? "Hanzi: ON (Alt+Z)" : "Hanzi: OFF (Alt+Z)";
    }
    const typingInp = $("pwa-typing-input");
    if (typingInp && !typingInp.disabled) {
      typingInp.placeholder = enabled
        ? "Teclado 中 ATIVO: digite Pinyin + Espaço/toque (ex.: woxihuan)"
        : "Digite em Hanzi ou Pinyin com tons 1–5 (wo3 xiang3 qu4)";
    }
  }

  function resetComposition() {
    buffer = "";
    candidates = [];
    selectedIdx = 0;
    const pop = $("pwa-ime-popup");
    if (pop) pop.classList.add("hidden");
  }

  function setEnabled(next, announce = true) {
    enabled = Boolean(next);
    try {
      localStorage.setItem(STORAGE_KEY, enabled ? "1" : "0");
    } catch {
      // Ignore storage errors
    }
    if (!enabled) resetComposition();
    syncUI();
    if (announce) {
      showToast(
        enabled
          ? "⌨️ Teclado Hanzi offline ATIVADO · toque para escolher 汉字"
          : "⌨️ Teclado normal (PT) ativado"
      );
    }
  }

  function toggle() {
    setEnabled(!enabled, true);
  }

  function positionPopup(pop, target) {
    const rect = target.getBoundingClientRect();
    const vw = window.innerWidth || 380;
    const vh = window.innerHeight || 720;
    pop.style.minWidth = `${Math.max(240, Math.min(vw - 20, rect.width))}px`;
    pop.style.left = `${Math.max(10, Math.min(rect.left, vw - 260))}px`;
    const below = rect.bottom + 6;
    if (below + 130 > vh && rect.top > 150) {
      pop.style.top = "auto";
      pop.style.bottom = `${vh - rect.top + 6}px`;
    } else {
      pop.style.bottom = "auto";
      pop.style.top = `${below}px`;
    }
  }

  function renderPopup() {
    const pop = ensurePopup();
    if (!enabled || !activeInput || !buffer) {
      pop.classList.add("hidden");
      return;
    }
    const listHTML = candidates.length
      ? candidates
          .map(
            (c, i) => `
          <button type="button" class="ime-cand ${i === selectedIdx ? "is-selected" : ""}" data-ime-idx="${i}">
            <span class="ime-cand-num">${i + 1}</span>
            <span class="ime-cand-text">${escapeHTML(c.text)}</span>
            ${c.pinyin ? `<span class="ime-cand-py">${escapeHTML(c.pinyin)}</span>` : ""}
          </button>`
          )
          .join("")
      : `<span class="ime-empty">Sem sugestão offline para "${escapeHTML(buffer)}" (Enter mantém texto)</span>`;

    pop.innerHTML = `
      <div class="ime-popup-head">
        <span class="ime-buffer">${escapeHTML(buffer)}</span>
        <span class="ime-hint">Espaço/1–9 ou toque</span>
      </div>
      <div class="ime-list">${listHTML}</div>
    `;
    pop.classList.remove("hidden");
    positionPopup(pop, activeInput);
  }

  function updateFromBuffer() {
    if (!buffer) {
      resetComposition();
      return;
    }
    candidates = lookupCandidates(buffer, 8);
    selectedIdx = 0;
    renderPopup();
  }

  function insertTextAtCaret(el, text) {
    if (!el || !text) return;
    const start = typeof el.selectionStart === "number" ? el.selectionStart : el.value.length;
    const end = typeof el.selectionEnd === "number" ? el.selectionEnd : start;
    const val = el.value || "";
    el.value = val.slice(0, start) + text + val.slice(end);
    const pos = start + text.length;
    try {
      el.setSelectionRange(pos, pos);
    } catch {
      // Ignore on unsupported fields
    }
    el.dispatchEvent(new Event("input", { bubbles: true }));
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
        updateFromBuffer();
        return;
      }
    }
    resetComposition();
  }

  // Handle virtual mobile keyboard input via input diff when IME is active on touch devices
  document.addEventListener("beforeinput", (e) => {
    if (!enabled) return;
    const target = e.target;
    if (!isEligibleInput(target)) return;
    if (e.isComposing) return;
    activeInput = target;

    if (e.inputType === "insertText" && e.data && /^[a-zA-Z]$/.test(e.data)) {
      e.preventDefault();
      buffer += e.data.toLowerCase();
      updateFromBuffer();
    } else if (e.inputType === "insertText" && e.data === " " && buffer.length > 0) {
      e.preventDefault();
      commitCandidate(selectedIdx);
    } else if (e.inputType === "insertText" && e.data && PUNCT_MAP[e.data] && buffer.length === 0) {
      e.preventDefault();
      insertTextAtCaret(target, PUNCT_MAP[e.data]);
    } else if (e.inputType === "deleteContentBackward" && buffer.length > 0) {
      e.preventDefault();
      buffer = buffer.slice(0, -1);
      updateFromBuffer();
    }
  });

  document.addEventListener(
    "keydown",
    (e) => {
      const k = (e.key || "").toLowerCase();
      if ((e.altKey && !e.ctrlKey && !e.metaKey && (k === "z" || e.code === "KeyZ")) ||
          (e.ctrlKey && !e.altKey && !e.metaKey && e.code === "Space")) {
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
      activeInput = target;
      if (e.ctrlKey || e.metaKey || e.altKey) return;

      const key = e.key || "";
      if (key.length === 1 && ((key >= "a" && key <= "z") || (key >= "A" && key <= "Z"))) {
        e.preventDefault();
        e.stopPropagation();
        buffer += key.toLowerCase();
        updateFromBuffer();
        return;
      }

      if (buffer.length > 0) {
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
          updateFromBuffer();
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
          if (candidates.length) {
            e.preventDefault();
            selectedIdx = (selectedIdx + 1) % candidates.length;
            renderPopup();
          }
          return;
        }
        if (key === "ArrowLeft" || key === "ArrowUp" || key === "-") {
          if (candidates.length) {
            e.preventDefault();
            selectedIdx = (selectedIdx - 1 + candidates.length) % candidates.length;
            renderPopup();
          }
        }
      } else if (PUNCT_MAP[key]) {
        e.preventDefault();
        insertTextAtCaret(activeInput, PUNCT_MAP[key]);
      }
    },
    true
  );

  document.addEventListener("click", (e) => {
    const toggleBtn = e.target?.closest("[data-pwa-ime-toggle]");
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
      if (activeInput && activeInput !== e.target) resetComposition();
      activeInput = e.target;
    } else if (!e.target?.closest("#pwa-ime-popup")) {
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
      }, 150);
    }
  });

  syncUI();

  return {
    hydrate,
    toggle,
    isEnabled: () => enabled,
    isComposing: () => Boolean(enabled && buffer.length > 0),
    syncUI,
  };
}
