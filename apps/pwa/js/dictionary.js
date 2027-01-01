import { $, POS_LABELS, escapeHTML } from "./config.js";
import { renderColoredPinyin } from "./fsrs.js";
import { idbGetAll } from "./idb.js";
import {
  fetchOnlineHanziDetail,
  searchOnlineDictionary,
  storageAudioURL,
} from "./supabase.js";
import { analyzeScriptVariant, hydrateTradConverter } from "./trad2simp.js";
import { mountWritingPad } from "./writing.js";
import { listSavedWordExamples } from "./tutor.js";
import { formatFreqBadgeHTML, getHanziFreq, getWordFreq, loadFrequencyCorpus } from "./coverage.js";

function stripPinyin(s) {
  return String(s || "")
    .toLowerCase()
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/[0-9\s'’·.,-]+/g, "")
    .replace(/v/g, "u");
}

function isCJKChar(ch) {
  return /[\u4E00-\u9FFF]/.test(ch);
}

function hasCJK(str) {
  return /[\u4E00-\u9FFF]/.test(String(str || ""));
}

function variantBadgeText(variant) {
  if (!variant || !variant.kind) return "";
  if (variant.kind === "japanese") return "🇯🇵 Versão japonesa (Shinjitai)";
  if (variant.kind === "mixed") return "🀄🇯🇵 Versão tradicional e japonesa";
  return "🀄 Versão tradicional";
}

function variantBannerClass(variant) {
  if (!variant || !variant.kind) return "script-variant-banner";
  if (variant.kind === "japanese") return "script-variant-banner is-japanese";
  if (variant.kind === "mixed") return "script-variant-banner is-mixed";
  return "script-variant-banner is-traditional";
}

function renderVariantBannerHTML(variant, extraStyle = "") {
  if (!variant || !variant.kind) return "";
  const mappings = Array.isArray(variant.mappings) ? variant.mappings : [];
  const chips = mappings.length
    ? mappings
        .map((m) => {
          const txt = m.kind === "japanese" && m.traditional
            ? `${m.original} → ${m.simplified} (Tradicional: ${m.traditional})`
            : `${m.original} → ${m.simplified}`;
          return `<span class="script-variant-chip">${escapeHTML(txt)}</span>`;
        })
        .join("")
    : `<span>${escapeHTML(variant.original)} → ${escapeHTML(variant.simplified)} (Simplificado)</span>`;
  return `
    <div class="${variantBannerClass(variant)}" style="${extraStyle}">
      <strong>${escapeHTML(variantBadgeText(variant))}</strong>
      <div class="script-variant-mappings">${chips}</div>
    </div>
  `;
}

export function initDictionaryModule({ getCards, playAudio, mineHanzi, mineVocab }) {
  loadFrequencyCorpus().catch(() => {});
  const RECENT_KEY = "mlab_pleco_recent";
  const PLECO_SUGGESTIONS = ["起来", "虽然", "因为", "已经", "觉得", "明白", "其实", "应该", "家", "意思", "可能", "时候"];

  const REGISTER_META = [
    { key: "slang", label: "Gíria / Coloquial", short: "Gíria", icon: "💬", cls: "reg-slang" },
    { key: "internet", label: "Internet / Animação / Jogos", short: "Net/Jogos", icon: "🌐", cls: "reg-internet" },
    { key: "vulgar", label: "Vulgar / Adulto / Ofensivo", short: "Vulgar/Adulto", icon: "🌶️", cls: "reg-vulgar" },
    { key: "archaic", label: "Época / Literário / Fantasia", short: "Época/Lit.", icon: "📜", cls: "reg-archaic" },
    { key: "idiom", label: "Expressão / Chengyu", short: "Expressão", icon: "🏮", cls: "reg-default" },
    { key: "dialect", label: "Dialeto / Regional", short: "Dialeto", icon: "🗺️", cls: "reg-default" },
    { key: "typo_variant", label: "Variante / Escrita da Web", short: "Var./Web", icon: "✏️", cls: "reg-typo" },
    { key: "loanword", label: "Sigla / Estrangeirismo", short: "Sigla/Estr.", icon: "🔤", cls: "reg-default" },
    { key: "proper_noun", label: "Nome Próprio / Lugar", short: "Nome/Lugar", icon: "🏷️", cls: "reg-default" },
    { key: "dated", label: "Arquivo / Memes Datados", short: "Arquivo", icon: "🕰️", cls: "reg-dated" },
  ];
  const SUBTAG_LABELS = {
    ocidental: "Fantasia ocidental",
    epico_oriental: "Épico oriental / cultivo",
    literario: "Literário / formal",
    acg: "Animação / mangá",
    jogos: "Jogos",
    web_geral: "Web atual",
    web_fala: "Fala da web",
    coloquial: "Coloquial",
    sigla: "Sigla",
    numerico: "Código numérico",
    regiao: "Regional",
    ofensa: "Ofensa",
    adulto: "Adulto / +18",
    eufemismo: "Disfarce / censura",
    meme_antigo: "Meme antigo",
  };
  const ACTION_LABELS = { usar: "Vale usar", reconhecer: "Só reconhecer", evitar: "Evitar falar" };
  const VITALITY_LABELS = { vivo: "Uso vivo", nicho: "Nicho", datado: "Datado", arcaico: "Época / arcaico" };
  const REG_BY_KEY = new Map(REGISTER_META.map((r) => [r.key, r]));
  let activeRegister = "";
  let extraLexicon = [];
  let extraBySimp = new Map();
  let extraLoaded = false;

  async function ensureExtraLexicon() {
    if (extraLoaded) return extraLexicon;
    try {
      const resp = await fetch("./data/extra_lexicon.json");
      if (resp.ok) {
        const arr = await resp.json();
        if (Array.isArray(arr)) {
          extraLexicon = arr;
          extraBySimp = new Map();
          for (const ex of arr) {
            if (!ex?.simplified) continue;
            extraBySimp.set(ex.simplified, ex);
            if (ex.traditional && ex.traditional !== ex.simplified) {
              extraBySimp.set(ex.traditional, ex);
            }
          }
        }
      }
    } catch {}
    extraLoaded = true;
    return extraLexicon;
  }

  function classifyDefsRegisters(hit) {
    const out = new Set(Array.isArray(hit?.registers) ? hit.registers : []);
    const ex = extraBySimp.get(hit?.simplified || "");
    if (ex && Array.isArray(ex.registers)) {
      for (const r of ex.registers) out.add(r);
    }
    const defs = [...(hit?.meanings_en || []), ...(hit?.meanings_pt || [])].join(" ").toLowerCase();
    if (/\((?:slang|coll\.|colloquial|jocular|humorous)\)/.test(defs)) out.add("slang");
    if (/\((?:internet slang|internet|acg|gaming|video gaming|meme)\)|femboy/.test(defs)) out.add("internet");
    if (/\((?:vulgar|derog\.|derogatory|pejorative|profanity|offensive|sexual|erotic|euphemism|taboo)\)/.test(defs)) out.add("vulgar");
    if (/\((?:archaic|literary|classical|historical|old|old term|old usage|obsolete|mythology|taoism|buddhism)\)/.test(defs)) out.add("archaic");
    if (/\((?:idiom|proverb|chengyu)/.test(defs)) out.add("idiom");
    if (/\((?:dialect|cantonese|tw|taiwan|beijing dialect|wu dialect|sichuan dialect|hokkien)\)/.test(defs)) out.add("dialect");
    if (/\((?:abbr\.|loanword)/.test(defs)) out.add("loanword");
    if (/variant of |also written |erroneous variant/.test(defs)) out.add("typo_variant");
    return REGISTER_META.filter((m) => out.has(m.key)).map((m) => m.key);
  }

  function formatPrimaryBadge(hit) {
    if (hit?.primary_badge) return { text: hit.primary_badge, cls: hit.primary_badge_class || "reg-default" };
    const regs = hit?.registers || [];
    const lm = hit?.lex_meta || null;
    if (lm && (lm.layer === 2 || lm.vitality === "datado")) {
      return { text: lm.era ? `🕰️ Arquivo · ${lm.era}` : "🕰️ Arquivo", cls: "reg-dated" };
    }
    if (lm?.alt_sense_label) return { text: `▸ ${lm.alt_sense_label}`, cls: "reg-alt" };
    if (regs.includes("vulgar")) {
      if (lm?.intensity === "leve") return { text: "🌶️ Vulgar · leve", cls: "reg-slang" };
      if (lm?.intensity === "medio") return { text: "🌶️ Vulgar · médio", cls: "reg-vulgar" };
      if (lm?.intensity === "pesado") return { text: "🌶️ Vulgar · pesado", cls: "reg-vulgar" };
      if (lm?.intensity === "adulto") return { text: "🌶️ Adulto · +18", cls: "reg-vulgar" };
      return { text: "🌶️ Vulgar", cls: "reg-vulgar" };
    }
    if (regs.includes("archaic")) {
      if (lm?.subtag === "ocidental") return { text: "📜 Época · ocidental", cls: "reg-archaic" };
      if (lm?.subtag === "epico_oriental") return { text: "📜 Época · oriental", cls: "reg-archaic" };
      if (lm?.subtag === "literario") return { text: "📜 Literário", cls: "reg-archaic" };
      return { text: "📜 Época/Lit.", cls: "reg-archaic" };
    }
    if (regs.includes("internet")) {
      if (lm?.subtag === "acg") return { text: "🌐 Net · animação", cls: "reg-internet" };
      if (lm?.subtag === "jogos") return { text: "🌐 Jogos", cls: "reg-internet" };
      return { text: "🌐 Net", cls: "reg-internet" };
    }
    if (regs.includes("slang")) return { text: "💬 Gíria", cls: "reg-slang" };
    if (regs.includes("typo_variant")) return { text: "✏️ Var./Web", cls: "reg-typo" };
    if (regs.includes("dialect")) return { text: lm?.origin ? `🗺️ ${lm.origin}` : "🗺️ Dialeto", cls: "reg-default" };
    if (regs.includes("idiom")) return { text: "🏮 Expressão", cls: "reg-default" };
    if (regs.includes("loanword")) return { text: "🔤 Sigla/Estr.", cls: "reg-default" };
    if (regs.includes("proper_noun")) return { text: "🏷️ Nome/Lugar", cls: "reg-default" };
    return null;
  }

  function enrichHit(hit) {
    if (!hit) return hit;
    const ex = extraBySimp.get(hit.simplified || "");
    const regs = classifyDefsRegisters(hit);
    const mergedPT = [...(hit.meanings_pt || [])];
    const hasAlt = Boolean(ex?.alt_sense_pt?.length || hit.lex_meta?.alt_sense_pt?.length);
    if (!hasAlt && ex && Array.isArray(ex.meanings_pt)) {
      for (const m of ex.meanings_pt) {
        if (m && !mergedPT.includes(m)) mergedPT.push(m);
      }
    }
    const lexMeta = hit.lex_meta || (ex ? {
      layer: ex.layer || 0,
      subtag: ex.subtag || "",
      subtag_label: SUBTAG_LABELS[ex.subtag] || "",
      intensity: ex.intensity || "",
      action: ex.action || "",
      vitality: ex.vitality || "",
      era: ex.era || "",
      origin: ex.origin || "",
      alt_sense_label: ex.alt_sense_label || "",
      alt_sense_pt: ex.alt_sense_pt || [],
      alt_sense_en: ex.alt_sense_en || [],
      variants: ex.variants || [],
      related: ex.related || [],
    } : null);
    const enriched = {
      ...hit,
      registers: regs,
      meanings_pt: mergedPT,
      lex_meta: lexMeta,
      note_pt: hit.note_pt || ex?.note_pt || "",
      ref_standard: hit.ref_standard || ex?.ref_standard || "",
    };
    const pb = formatPrimaryBadge(enriched);
    enriched.primary_badge = pb?.text || "";
    enriched.primary_badge_class = pb?.cls || "";
    return enriched;
  }

  function renderRegisterChips() {
    const host = $("dict-pwa-reg-chips");
    if (!host) return;
    const curHSK = Number($("dict-pwa-hsk")?.value || 0);
    const chips = [
      `<button type="button" class="dict-reg-chip ${activeRegister === "" && curHSK === 0 ? "active" : ""}" data-pwa-reg="">Todos</button>`,
      `<button type="button" class="dict-reg-chip ${activeRegister === "non_hsk" || (curHSK === -1 && activeRegister === "") ? "active" : ""}" data-pwa-reg="non_hsk">✨ Fora do HSK</button>`,
      ...REGISTER_META.filter((m) => m.key !== "proper_noun" && m.key !== "dated").map(
        (m) => `<button type="button" class="dict-reg-chip ${activeRegister === m.key ? "active" : ""}" data-pwa-reg="${m.key}">${m.icon} ${escapeHTML(m.short)}</button>`
      ),
      `<button type="button" class="dict-reg-chip is-archive ${activeRegister === "dated" ? "active" : ""}" data-pwa-reg="dated" title="Memes antigos e termos muito raros">🕰️ Arquivo</button>`,
    ];
    host.innerHTML = chips.join("");
  }

  function loadRecent() {
    try {
      const arr = JSON.parse(localStorage.getItem(RECENT_KEY) || "[]");
      return Array.isArray(arr) ? arr.filter((x) => x && x.surface).slice(0, 12) : [];
    } catch {
      return [];
    }
  }

  function pushRecent(surface) {
    const q = String(surface || "").trim();
    if (!q || q.length > 24) return;
    try {
      const prev = loadRecent().filter((x) => x.surface !== q);
      prev.unshift({ surface: q });
      localStorage.setItem(RECENT_KEY, JSON.stringify(prev.slice(0, 12)));
    } catch {}
    renderMemoryBars();
  }

  function renderMemoryBars() {
    const rec = loadRecent().slice(0, 8);
    const recHTML = rec.length
      ? `<div class="pleco-mem-group"><span class="pleco-mem-lbl">🕒 Recentes:</span>${rec
          .map((r) => `<button type="button" class="pleco-mem-chip" data-pwa-pleco-mem="${escapeHTML(r.surface)}">${escapeHTML(r.surface)}</button>`)
          .join("")}</div>`
      : "";
    const sugHTML = `<div class="pleco-mem-group"><span class="pleco-mem-lbl">⭐ Sugestões:</span>${PLECO_SUGGESTIONS
      .map((s) => `<button type="button" class="pleco-mem-chip is-sug" data-pwa-pleco-mem="${escapeHTML(s)}">${escapeHTML(s)}</button>`)
      .join("")}</div>`;
    const html = recHTML + sugHTML;
    const pg = $("dict-pwa-memory");
    if (pg) pg.innerHTML = html;
    const ov = $("pwa-pleco-memory");
    if (ov) ov.innerHTML = html;
  }

  let lastHits = [];
  let lastVariant = null;
  let searchTimer = null;
  let searchSeq = 0;
  const entryRequests = new WeakMap();

  // In-memory index cache for sub-millisecond mobile Pleco lookups.
  let memCache = null;
  let memPromise = null;
  const onlineSearchCache = new Map();
  const onlineHanziCache = new Map();

  function invalidateCache() {
    memCache = null;
    memPromise = null;
    onlineSearchCache.clear();
    onlineHanziCache.clear();
  }

  async function ensureCache() {
    if (memCache) return memCache;
    if (memPromise) return memPromise;
    memPromise = (async () => {
      const [hanziList, vocabList, confList, sentenceList] = await Promise.all([
        idbGetAll("dict_hanzi"),
        idbGetAll("dict_vocab"),
        idbGetAll("confusables"),
        idbGetAll("game_sentences"),
      ]);
      hydrateTradConverter(hanziList, vocabList);

      const hanziByLit = new Map();
      const hanziByTrad = new Map();
      for (const h of hanziList) {
        if (!h?.literal) continue;
        hanziByLit.set(h.literal, h);
        if (h.traditional && h.traditional !== h.literal && !hanziByTrad.has(h.traditional)) {
          hanziByTrad.set(h.traditional, h);
        }
      }

      const vocabBySimp = new Map();
      const vocabByTrad = new Map();
      for (const v of vocabList) {
        if (!v?.simplified) continue;
        if (!vocabBySimp.has(v.simplified)) vocabBySimp.set(v.simplified, []);
        vocabBySimp.get(v.simplified).push(v);
        if (v.traditional && v.traditional !== v.simplified) {
          if (!vocabByTrad.has(v.traditional)) vocabByTrad.set(v.traditional, []);
          vocabByTrad.get(v.traditional).push(v);
        }
      }

      const confsByA = new Map();
      for (const c of confList) {
        if (!c?.hanzi_a) continue;
        if (!confsByA.has(c.hanzi_a)) confsByA.set(c.hanzi_a, []);
        confsByA.get(c.hanzi_a).push(c);
      }

      const built = {
        hanziList,
        vocabList,
        sentenceList,
        hanziByLit,
        hanziByTrad,
        vocabBySimp,
        vocabByTrad,
        confsByA,
      };
      memCache = built;
      memPromise = null;
      return built;
    })().catch((err) => {
      memPromise = null;
      throw err;
    });
    return memPromise;
  }

  function buildCardStatusMaps() {
    const cardStatusByHanzi = new Map();
    const cardStatusByVocab = new Map();
    for (const sc of getCards() || []) {
      if (sc.Card?.SubjectType === "hanzi" && sc.Hanzi?.literal) {
        cardStatusByHanzi.set(sc.Hanzi.literal, sc.Card.State);
      } else if (sc.Card?.SubjectType === "vocab" && sc.Vocab?.Simplified) {
        cardStatusByVocab.set(sc.Vocab.Simplified, sc.Card.State);
      }
    }
    return { cardStatusByHanzi, cardStatusByVocab };
  }

  function vocabToHit(v, cardStatusByVocab, score = 1000) {
    return {
      kind: "vocab",
      simplified: v.simplified,
      traditional: v.traditional,
      pinyin: v.pinyin,
      meanings_en: v.meanings_en || [],
      meanings_pt: v.meanings_pt || [],
      pos_tags: v.pos_tags || [],
      hsk_level_min: v.hsk_level_min || 0,
      audio_storage_key: v.audio_storage_key || "",
      card_status: cardStatusByVocab.get(v.simplified) || "none",
      _score: score,
    };
  }

  function hanziToHit(h, cardStatusByHanzi, score = 950) {
    return {
      kind: "hanzi",
      literal: h.literal,
      simplified: h.literal,
      traditional: h.traditional || h.literal,
      pinyin: h.pinyin_readings?.[0] || "",
      meanings_en: h.meanings_en || [],
      meanings_pt: h.meanings_pt || [],
      pos_tags: h.pos_tags || [],
      radical: h.radical || "",
      stroke_count: h.stroke_count || 0,
      decomposition: h.decomposition || "",
      strokes: h.strokes || [],
      hsk_level_min: h.hsk_level_min || 0,
      audio_storage_key: h.audio_storage_key || "",
      card_status: cardStatusByHanzi.get(h.literal) || "none",
      _score: score,
    };
  }

  function mergeHitPoS(hit, hz, cache) {
    const out = [];
    const seen = new Set();
    const pushTags = (tags) => {
      if (!Array.isArray(tags)) return;
      for (const raw of tags) {
        const code = String(raw || "").trim();
        if (!code || seen.has(code)) continue;
        seen.add(code);
        out.push(code);
      }
    };
    pushTags(hit?.pos_tags);
    const simp = hit?.simplified || "";
    if (simp && cache) {
      const vocs = cache.vocabBySimp.get(simp);
      if (vocs?.length) {
        for (const v of vocs) pushTags(v.pos_tags);
      }
      if (Array.from(simp).length === 1) {
        const hLoc = cache.hanziByLit.get(simp) || cache.hanziByTrad.get(simp);
        pushTags(hLoc?.pos_tags);
      }
    }
    pushTags(hz?.pos_tags);
    return out;
  }

  function buildLocalHanziDetail(activeChar, cache) {
    if (!activeChar || !cache) return null;
    const localHz = cache.hanziByLit.get(activeChar) || cache.hanziByTrad.get(activeChar);
    if (!localHz) return null;
    const related = [];
    for (const v of cache.vocabList) {
      if ((v.simplified || "").includes(activeChar)) {
        related.push(v);
        if (related.length >= 8) break;
      }
    }
    const examples = [];
    for (const s of cache.sentenceList) {
      if ((s.chinese_text || "").includes(activeChar)) {
        examples.push(s);
        if (examples.length >= 2) break;
      }
    }
    return {
      hanzi: localHz,
      confusables: (cache.confsByA.get(activeChar) || []).slice(0, 4),
      related_words: related,
      examples,
    };
  }

  async function lookupLocalExact(word) {
    const raw = String(word || "").trim();
    if (!raw) return null;
    const cache = await ensureCache();
    const variant = analyzeScriptVariant(raw);
    const target = variant.kind ? variant.simplified : raw;
    const { cardStatusByHanzi, cardStatusByVocab } = buildCardStatusMaps();

    const vocabMatches = cache.vocabBySimp.get(target) || cache.vocabByTrad.get(raw) || null;
    const hanziMatch = Array.from(target).length === 1
      ? cache.hanziByLit.get(target) || cache.hanziByTrad.get(raw) || null
      : null;

    if (vocabMatches?.length) {
      const hit = vocabToHit(vocabMatches[0], cardStatusByVocab, 1000);
      if (hanziMatch?.pos_tags?.length) {
        hit.pos_tags = mergeHitPoS(hit, hanziMatch, cache);
      }
      return { hit, variant: variant.kind ? variant : null };
    }
    if (hanziMatch) {
      return { hit: hanziToHit(hanziMatch, cardStatusByHanzi, 950), variant: variant.kind ? variant : null };
    }
    return null;
  }

  async function searchLocal(query, hskFilter, regFilter = "") {
    await ensureExtraLexicon();
    const q = String(query || "").trim();
    const cache = await ensureCache();
    const variant = q && hasCJK(q) ? analyzeScriptVariant(q) : null;
    const searchQ = variant?.kind && variant.simplified ? variant.simplified : q;
    const qLow = searchQ.toLowerCase();
    const qPy = stripPinyin(searchQ);
    const { cardStatusByHanzi, cardStatusByVocab } = buildCardStatusMaps();
    const nonHSKOnly = hskFilter === -1 || regFilter === "non_hsk";
    const wantReg = regFilter && regFilter !== "non_hsk" ? regFilter : "";

    const hits = [];
    const seenSimp = new Set();

    if (!nonHSKOnly) {
      for (const v of cache.vocabList) {
        if (hskFilter > 0 && v.hsk_level_min !== hskFilter) continue;
        const baseHit = enrichHit(vocabToHit(v, cardStatusByVocab, 0));
        if (wantReg && !(baseHit.registers || []).includes(wantReg)) continue;
        let score = hskFilter > 0 && !searchQ ? 600 : 0;
        if (searchQ) {
          if (v.simplified === searchQ || v.traditional === searchQ || v.traditional === q) score = 1000;
          else if (v.simplified?.startsWith(searchQ)) score = 880;
          else if (v.simplified?.includes(searchQ)) score = 740;
          else if (qPy && stripPinyin(v.pinyin) === qPy) score = 840;
          else if (qPy && stripPinyin(v.pinyin).startsWith(qPy)) score = 680;
          else if (
            (baseHit.meanings_en || []).some((m) => m.toLowerCase().includes(qLow)) ||
            (baseHit.meanings_pt || []).some((m) => m.toLowerCase().includes(qLow))
          ) {
            score = 560;
          }
        }
        if (score > 0 || (wantReg && !searchQ)) {
          baseHit._score = score || 580;
          seenSimp.add(v.simplified);
          hits.push(baseHit);
        }
      }
    }

    if (!wantReg) {
      for (const h of cache.hanziList) {
        if (nonHSKOnly && h.hsk_level_min > 0) continue;
        if (nonHSKOnly && !searchQ) continue;
        if (hskFilter > 0 && h.hsk_level_min !== hskFilter) continue;
        let score = hskFilter > 0 && !searchQ ? 520 : 0;
        if (searchQ) {
          if (h.literal === searchQ || h.traditional === searchQ || h.traditional === q) score = 950;
          else if (qPy && (h.pinyin_readings || []).some((p) => stripPinyin(p) === qPy)) score = 780;
          else if (qPy && (h.pinyin_readings || []).some((p) => stripPinyin(p).startsWith(qPy))) score = 630;
          else if (
            (h.meanings_en || []).some((m) => m.toLowerCase().includes(qLow)) ||
            (h.meanings_pt || []).some((m) => m.toLowerCase().includes(qLow))
          ) {
            score = 520;
          }
        }
        if (score > 0) hits.push(enrichHit(hanziToHit(h, cardStatusByHanzi, score)));
      }
    }

    // Search curated non-HSK supplementary lexicon (gírias, internet, xingamentos, época/webnovel, erros da web)
    if (hskFilter <= 0 && (searchQ || nonHSKOnly || wantReg)) {
      for (const ex of extraLexicon) {
        if (!ex?.simplified || seenSimp.has(ex.simplified)) continue;
        if (nonHSKOnly && cache.vocabBySimp.has(ex.simplified)) continue;
        if (wantReg && !(ex.registers || []).includes(wantReg)) continue;
        // Default browse shows Layer 0+1 only; Layer 2 ("dated") appears under Arquivo chip or direct search.
        if (!searchQ && wantReg !== "dated" && (ex.layer === 2 || (ex.registers || []).includes("dated"))) continue;
        let score = !searchQ ? 760 - (Number(ex.layer || 0) * 40) : 0;
        if (searchQ) {
          if (ex.simplified === searchQ || ex.traditional === searchQ || ex.traditional === q) score = 960;
          else if (ex.simplified.startsWith(searchQ)) score = 840;
          else if (ex.simplified.includes(searchQ)) score = 720;
          else if (qPy && stripPinyin(ex.pinyin) === qPy) score = 810;
          else if (qPy && stripPinyin(ex.pinyin).startsWith(qPy)) score = 660;
          else if (
            (ex.meanings_pt || []).some((m) => m.toLowerCase().includes(qLow)) ||
            (ex.meanings_en || []).some((m) => m.toLowerCase().includes(qLow)) ||
            (ex.ref_standard || "").toLowerCase().includes(qLow)
          ) {
            score = 580;
          }
        }
        if (score > 0) {
          seenSimp.add(ex.simplified);
          hits.push(enrichHit({
            kind: "cedict",
            simplified: ex.simplified,
            traditional: ex.traditional || ex.simplified,
            pinyin: ex.pinyin || "",
            meanings_pt: ex.meanings_pt || [],
            meanings_en: ex.meanings_en || [],
            registers: ex.registers || [],
            note_pt: ex.note_pt || "",
            ref_standard: ex.ref_standard || "",
            hsk_level_min: 0,
            card_status: cardStatusByVocab.get(ex.simplified) || "none",
            _score: score,
          }));
        }
      }
    }

    hits.sort((a, b) => (b._score - a._score) || ((a.hsk_level_min || 99) - (b.hsk_level_min || 99)));
    return { hits: hits.slice(0, 40), variant: variant?.kind ? variant : null };
  }

  function mergeOnlineAndLocal(onlineHits, localHits) {
    const seen = new Set(onlineHits.map((h) => `${h.kind}:${h.simplified}:${h.pinyin}`));
    return [...onlineHits, ...localHits.filter((l) => !seen.has(`${l.kind}:${l.simplified}:${l.pinyin}`))].slice(0, 35);
  }

  async function fetchOnlineSearchCached(query) {
    if (onlineSearchCache.has(query)) return onlineSearchCache.get(query);
    const res = await searchOnlineDictionary(query, 25);
    const hits = Array.isArray(res?.hits) ? res.hits : [];
    onlineSearchCache.set(query, hits);
    return hits;
  }

  async function fetchOnlineHanziCached(literal) {
    if (onlineHanziCache.has(literal)) return onlineHanziCache.get(literal);
    const res = await fetchOnlineHanziDetail(literal);
    if (res?.found) onlineHanziCache.set(literal, res);
    return res;
  }

  async function searchEntries(query, hskFilter = 0) {
    const q = String(query || "").trim();
    const { hits: localHits, variant } = await searchLocal(q, hskFilter);
    const searchQ = variant?.simplified || q;
    let merged = localHits;
    let srcLabel = "Offline · Pacote local";

    if (navigator.onLine && searchQ && hskFilter === 0) {
      try {
        const onlineHits = await fetchOnlineSearchCached(searchQ);
        if (onlineHits.length > 0) {
          merged = mergeOnlineAndLocal(onlineHits, localHits);
          srcLabel = "Online · 125k+ CEDICT";
        }
      } catch {
        srcLabel = "Offline · Cache local";
      }
    }
    return { hits: merged, srcLabel, variant };
  }

  async function runSearch() {
    const seq = ++searchSeq;
    const q = ($("dict-pwa-q")?.value || "").trim();
    const hskFilter = Number($("dict-pwa-hsk")?.value || 0);
    const unseenOnly = Boolean($("dict-pwa-unseen")?.checked);
    const modeBadge = $("dict-pwa-src");
    const listEl = $("dict-pwa-results");
    if (!listEl) return;
    renderRegisterChips();

    const { hits: rawLocalHits, variant } = await searchLocal(q, hskFilter, activeRegister);
    const localHits = unseenOnly
      ? rawLocalHits.filter((h) => !h.card_status || h.card_status === "none")
      : rawLocalHits;
    if (seq !== searchSeq) return;
    lastHits = localHits;
    lastVariant = variant;
    if (modeBadge) modeBadge.textContent = navigator.onLine && q && hskFilter <= 0 ? "Local · buscando online…" : "Offline · HSK + Extra";
    renderResults();

    const searchQ = variant?.simplified || q;
    if (navigator.onLine && searchQ && hskFilter <= 0) {
      try {
        const onlineHits = (await fetchOnlineSearchCached(searchQ)).map(enrichHit);
        if (seq !== searchSeq) return;
        let filteredOnline = activeRegister && activeRegister !== "non_hsk"
          ? onlineHits.filter((h) => (h.registers || []).includes(activeRegister))
          : hskFilter === -1 || activeRegister === "non_hsk"
            ? onlineHits.filter((h) => !h.hsk_level_min)
            : onlineHits;
        if (unseenOnly) {
          filteredOnline = filteredOnline.filter((h) => !h.card_status || h.card_status === "none");
        }
        if (filteredOnline.length > 0) {
          lastHits = mergeOnlineAndLocal(filteredOnline, localHits);
          if (modeBadge) modeBadge.textContent = "Online · 125k+ CEDICT";
          renderResults();
        } else if (modeBadge) {
          modeBadge.textContent = "Offline · HSK + Extra";
        }
      } catch {
        if (seq === searchSeq && modeBadge) modeBadge.textContent = "Offline · Cache local";
      }
    }
  }

  function renderResults() {
    const listEl = $("dict-pwa-results");
    if (!listEl) return;
    const banner = renderVariantBannerHTML(lastVariant, "margin-bottom:8px;");
    if (!lastHits.length) {
      listEl.innerHTML = `${banner}<div class="card" style="text-align:center; color:var(--muted); font-size:13px;">Nenhum resultado encontrado. Use a busca acima ou baixe o pacote offline na aba Sync.</div>`;
      return;
    }
    listEl.innerHTML =
      banner +
      lastHits
        .map((h, i) => {
          const hskTxt = h.hsk_level_min ? `<span class="badge hsk">HSK ${h.hsk_level_min === 7 ? "7-9" : h.hsk_level_min}</span>` : "";
          const regTxt = h.primary_badge ? `<span class="badge ${escapeHTML(h.primary_badge_class || "reg-default")}">${escapeHTML(h.primary_badge)}</span>` : "";
          const stTxt = h.card_status && h.card_status !== "none" ? `<span class="badge" style="color:#93c5fd;">${escapeHTML(h.card_status)}</span>` : "";
          const defs = (h.meanings_pt?.length ? h.meanings_pt : h.meanings_en || []).slice(0, 2).join("; ");
          return `
            <button type="button" class="card pwa-dict-hit" data-hit-idx="${i}">
              <div style="display:flex; justify-content:space-between; align-items:center; gap:8px;">
                <div>
                  <strong style="font-size:20px; color:#fff;">${escapeHTML(h.simplified)}</strong>
                  ${h.traditional && h.traditional !== h.simplified ? `<span style="font-size:13px; color:var(--muted);">[${escapeHTML(h.traditional)}]</span>` : ""}
                  <span style="font-size:13px; color:#93c5fd; margin-left:6px;">${escapeHTML(h.pinyin)}</span>
                </div>
                <div style="display:flex; gap:4px; flex-wrap:wrap; justify-content:flex-end;">${hskTxt}${regTxt}${stTxt}</div>
              </div>
              <div style="font-size:12.5px; color:var(--muted); margin-top:3px; text-align:left;">${escapeHTML(defs)}</div>
              ${h.ref_standard ? `<div style="font-size:11px; color:#93c5fd; margin-top:2px; text-align:left;">Padrão: <strong>${escapeHTML(h.ref_standard)}</strong></div>` : ""}
            </button>
          `;
        })
        .join("");
  }

  function renderEntrySheet(sheet, hit, activeChar, chars, detail, savedExamples, variant, cache, { isOverlay, targetEl, onClose, sentence }) {
    const hz = detail?.hanzi || null;
    const posTags = mergeHitPoS(hit, hz, cache);
    const posHTML = posTags
      .map((c) => `<span class="pos-chip">${escapeHTML(c)} · ${escapeHTML(POS_LABELS[c] || c)}</span>`)
      .join(" ");
    const wordAudioURL = hit.audio_storage_key ? storageAudioURL(hit.audio_storage_key) : "";
    const meanings = hit.meanings_pt?.length ? hit.meanings_pt : hit.meanings_en || [];
    const defsHTML = meanings.slice(0, 4).map((d) => `<li>${escapeHTML(d)}</li>`).join("");
    const mergedExamples = [
      ...(savedExamples || []).map((ex) => ({ ...ex, source: ex.source || "tutor_ai" })),
      ...(detail?.examples || []),
    ];
    const examplesHTML = mergedExamples
      .map(
        (example) => `
      <div class="example-item">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:6px;">
          <span class="example-zh" data-pleco-text tabindex="0">${escapeHTML(example.chinese_text || "")}</span>
          ${example.source === "tutor_ai" ? `<span style="display:inline-flex; gap:4px; align-items:center;"><span class="badge tutor-ai-badge">🤖 IA</span>${example.id ? `<button type="button" class="btn btn-ghost btn-sm" data-pwa-del-ex="${escapeHTML(example.id)}">✕</button>` : ""}</span>` : ""}
        </div>
        ${example.pinyin_text ? `<div class="example-py">${escapeHTML(example.pinyin_text)}</div>` : ""}
        <div class="example-tr">${escapeHTML(example.translation_pt || example.translation_en || "")}</div>
      </div>
    `
      )
      .join("");

    const tilesHTML = chars
      .map(
        (c) =>
          `<button type="button" class="btn btn-sm ${c === activeChar ? "btn-blue" : "btn-ghost"}" data-dict-char="${escapeHTML(c)}">${escapeHTML(c)}</button>`
      )
      .join("");

    const confs = detail?.confusables || [];
    const confHTML = confs.length
      ? `<div class="conf-box"><strong>⚠️ Não confunda:</strong> ${confs
          .map((c) => `<div style="font-size:12px; margin-top:4px;"><b>${escapeHTML(c.literal || c.hanzi_b)}</b> (${escapeHTML(c.pinyin || c.pinyin_b || "")}) — ${escapeHTML(c.note_pt || c.meaning_b || "")}</div>`)
          .join("")}</div>`
      : "";

    const relWords = detail?.related_words || [];
    const relHTML = relWords.length
      ? `<div style="margin-top:10px;"><div style="font-size:11px; color:#93c5fd; font-weight:700; margin-bottom:6px;">FAMÍLIA DE PALAVRAS</div><div style="display:flex; gap:6px; flex-wrap:wrap;">${relWords
          .slice(0, 8)
          .map((rw) => `<button type="button" class="btn btn-ghost btn-sm" data-open-word="${escapeHTML(rw.simplified)}">${escapeHTML(rw.simplified)} <small>${escapeHTML(rw.pinyin)}</small></button>`)
          .join("")}</div></div>`
      : "";

    sheet.innerHTML = `
      <div class="card">
        ${renderVariantBannerHTML(variant, "margin-bottom:10px;")}
        <div style="display:flex; justify-content:space-between; align-items:flex-start; gap:8px;">
          <div>
            <div style="font-size:34px; font-weight:800; color:#fff; display:flex; align-items:center; gap:8px; flex-wrap:wrap;">
              <span>${escapeHTML(hit.simplified)}</span>
              ${formatFreqBadgeHTML(getWordFreq(hit.simplified))}
            </div>
            <div style="font-size:16px;">${renderColoredPinyin(hit.pinyin)}</div>
          </div>
          <div style="display:flex; gap:6px;">
            <button type="button" class="btn btn-ghost btn-sm" data-dict-play="1">🔊</button>
            <button type="button" class="btn btn-ghost btn-sm" data-dict-close="1">✕</button>
          </div>
        </div>
        ${posHTML ? `<div style="margin-top:6px; display:flex; gap:4px; flex-wrap:wrap;">${posHTML}</div>` : ""}
        ${
          (hit.primary_badge || hit.ref_standard || hit.note_pt)
            ? `<details class="dict-reg-details">
                 <summary class="dict-reg-summary">
                   ${hit.primary_badge ? `<span class="badge ${escapeHTML(hit.primary_badge_class || "reg-default")}">${escapeHTML(hit.primary_badge)}</span>` : `<span class="badge reg-default">ℹ️ Notas</span>`}
                   ${hit.lex_meta?.action ? `<span style="font-size:11px; color:var(--muted);">${escapeHTML(ACTION_LABELS[hit.lex_meta.action] || "")}</span>` : ""}
                   <span class="dict-reg-caret">detalhes ▾</span>
                 </summary>
                 <div class="dict-note-box">
                   ${hit.lex_meta ? `<div style="font-size:11.5px; color:#cbd5e1; display:flex; gap:8px; flex-wrap:wrap;">
                     ${hit.lex_meta.subtag_label ? `<span><b>Tipo:</b> ${escapeHTML(hit.lex_meta.subtag_label)}</span>` : ""}
                     ${hit.lex_meta.vitality ? `<span><b>Uso:</b> ${escapeHTML(VITALITY_LABELS[hit.lex_meta.vitality] || hit.lex_meta.vitality)}</span>` : ""}
                     ${hit.lex_meta.era ? `<span><b>Era:</b> ${escapeHTML(hit.lex_meta.era)}</span>` : ""}
                     ${hit.lex_meta.origin ? `<span><b>Origem:</b> ${escapeHTML(hit.lex_meta.origin)}</span>` : ""}
                   </div>` : ""}
                   ${hit.ref_standard ? `<div style="font-size:12px; color:#93c5fd; margin-top:3px;">Equivalente padrão: <strong>${escapeHTML(hit.ref_standard)}</strong></div>` : ""}
                   ${hit.note_pt ? `<div style="font-size:12px; color:#cbd5e1; margin-top:3px;">${escapeHTML(hit.note_pt)}</div>` : ""}
                 </div>
               </details>`
            : ""
        }
        ${
          hit.lex_meta?.alt_sense_pt?.length
            ? `<div style="margin-top:8px; display:flex; justify-content:space-between; align-items:center; gap:6px;">
                 <span style="font-size:10.5px; color:var(--muted); text-transform:uppercase; font-weight:700;" data-pwa-def-head="1">Definições</span>
                 <button type="button" class="dict-alt-swap-btn" data-pwa-alt-swap="1">▸ ${escapeHTML(hit.lex_meta.alt_sense_label || "outro sentido")}</button>
               </div>`
            : ""
        }
        ${defsHTML ? `<ul data-pwa-def-list="1" style="margin:6px 0 0 18px; padding:0; font-size:13px;">${defsHTML}</ul>` : ""}
        ${
          hit.lex_meta?.variants?.length || hit.lex_meta?.related?.length
            ? `<div class="dict-links-strip">
                 ${hit.lex_meta.variants?.length ? `<div class="dict-links-row"><span class="dict-links-lbl">Variantes:</span>${hit.lex_meta.variants.map((w, idx) => `${idx ? `<span style="color:var(--muted);">→</span>` : ""}<button type="button" class="btn btn-ghost btn-sm" style="padding:1px 6px;font-size:11.5px;" data-open-word="${escapeHTML(w)}">${escapeHTML(w)}</button>`).join("")}</div>` : ""}
                 ${hit.lex_meta.related?.length ? `<div class="dict-links-row"><span class="dict-links-lbl">Relacionados:</span>${hit.lex_meta.related.map((w) => `<button type="button" class="btn btn-ghost btn-sm" style="padding:1px 6px;font-size:11.5px;" data-open-word="${escapeHTML(w)}">${escapeHTML(w)}</button>`).join("")}</div>` : ""}
               </div>`
            : ""
        }
        ${hit.unlisted ? `<p>Verbete indisponível no dicionário atual.</p>` : ""}

        <div style="display:flex; gap:8px; margin-top:10px; flex-wrap:wrap; align-items:center;">
          ${
            hit.card_status && hit.card_status !== "none"
              ? `<span class="badge" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Já nos seus cards</span>`
              : hit.unlisted ? "" : `<button type="button" class="btn btn-primary btn-sm" data-dict-mine-vocab="1">＋ Puxar p/ Estudar${hit.hsk_level_min ? ` (HSK ${hit.hsk_level_min === 7 ? "7-9" : hit.hsk_level_min})` : ""}</button>`
          }
          ${
            activeChar
              ? (getCards?.() || []).some((sc) => sc?.Card?.SubjectType === "hanzi" && sc?.Hanzi?.literal === activeChar)
                ? `<span class="badge" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Hanzi ${escapeHTML(activeChar)} já nos cards</span>`
                : `<button type="button" class="btn btn-blue btn-sm" data-dict-mine-hanzi="1">＋ Incluir Hanzi (${escapeHTML(activeChar)})</button>`
              : ""
          }
        </div>
        <div data-dict-status="1"></div>

        ${chars.length > 0 ? `<div style="margin-top:12px; display:flex; gap:6px; align-items:center; flex-wrap:wrap;"><span style="font-size:11.5px; color:var(--muted);">Hanzi:</span>${tilesHTML}</div>` : ""}

        ${
          activeChar
            ? `<div style="margin-top:12px; border-top:1px solid var(--border); padding-top:12px;">
                 <div style="font-size:13px; margin-bottom:8px;">
                   <strong style="font-size:20px; color:#fef3c7;">${escapeHTML(activeChar)}</strong>
                   ${hz?.radical ? `<span class="badge">Radical ${escapeHTML(hz.radical)}</span>` : ""}
                   ${hz?.stroke_count ? `<span class="badge">${hz.stroke_count} traços</span>` : ""}
                   ${hz?.decomposition ? `<span class="badge">IDS ${escapeHTML(hz.decomposition)}</span>` : ""}
                   ${formatFreqBadgeHTML(getHanziFreq(activeChar))}
                 </div>
                 <div data-dict-pad-host="1"></div>
                 ${confHTML}
                 ${relHTML}
               </div>`
            : ""
        }
        ${examplesHTML}
      </div>
    `;

    if (activeChar) {
      const strokes = hz?.strokes_svg?.strokes || hz?.strokes || [];
      mountWritingPad(sheet.querySelector("[data-dict-pad-host]"), strokes, activeChar);
    }

    sheet.querySelector("[data-dict-close]")?.addEventListener("click", () => {
      if (typeof onClose === "function") onClose();
      else sheet.classList.add("hidden");
    });
    sheet.querySelector("[data-dict-play]")?.addEventListener("click", () => playAudio(wordAudioURL, hit.simplified));
    sheet.querySelector("[data-pwa-alt-swap]")?.addEventListener("click", (ev) => {
      const btn = ev.currentTarget;
      const list = sheet.querySelector("[data-pwa-def-list]");
      const head = sheet.querySelector("[data-pwa-def-head]");
      if (!list) return;
      const isAlt = btn.classList.toggle("is-alt");
      const items = isAlt ? (hit.lex_meta?.alt_sense_pt || []) : meanings.slice(0, 4);
      list.innerHTML = items.map((d) => `<li>${escapeHTML(d)}</li>`).join("");
      list.classList.toggle("dict-defs-alt", isAlt);
      btn.textContent = isAlt ? "↺ sentido padrão" : `▸ ${hit.lex_meta?.alt_sense_label || "outro sentido"}`;
      if (head) head.textContent = isAlt ? `Sentido alternativo (${hit.lex_meta?.alt_sense_label || "gíria"})` : "Definições";
    });

    for (const cBtn of sheet.querySelectorAll("[data-dict-char]")) {
      cBtn.addEventListener("click", () => openEntry(hit, cBtn.dataset.dictChar, targetEl, onClose, sentence, variant));
    }
    for (const wBtn of sheet.querySelectorAll("[data-open-word]")) {
      wBtn.addEventListener("click", async () => {
        const w = wBtn.dataset.openWord;
        const exact = await lookupLocalExact(w);
        if (exact?.hit) {
          openEntry(exact.hit, "", targetEl, onClose, sentence, exact.variant);
        } else if (isOverlay) {
          const { hits, variant: vInfo } = await searchEntries(w, 0);
          if (hits[0]) openEntry(hits[0], "", targetEl, onClose, sentence, vInfo);
        } else {
          $("dict-pwa-q").value = w;
          await runSearch();
        }
      });
    }

    async function mineEntry(btn, mine) {
      btn.disabled = true;
      const statusEl = sheet.querySelector("[data-dict-status]");
      try {
        const message = await mine();
        if (statusEl) statusEl.innerHTML = `<div class="msg-ok">${escapeHTML(message)}</div>`;
      } catch (err) {
        if (statusEl) statusEl.innerHTML = `<div class="msg-err">${escapeHTML(err.message)}</div>`;
      } finally {
        btn.disabled = false;
      }
    }

    sheet.querySelector("[data-dict-mine-hanzi]")?.addEventListener("click", (e) => {
      mineEntry(e.currentTarget, () => mineHanzi(activeChar, sentence || hit.simplified));
    });
    sheet.querySelector("[data-dict-mine-vocab]")?.addEventListener("click", (e) => {
      mineEntry(e.currentTarget, () =>
        mineVocab({
          simplified: hit.simplified,
          traditional: hit.traditional || hit.simplified,
          pinyin: hit.pinyin || "",
          pos_tags: posTags,
          meanings_en: hit.meanings_en || [],
          sentence: sentence || hit.simplified,
        })
      );
    });
  }

  async function openEntry(hit, focusChar = "", targetEl = null, onClose = null, sentence = "", variantInfo = null) {
    if (hit?.simplified) pushRecent(hit.simplified);
    const isOverlay = Boolean(targetEl);
    const sheet = targetEl || $("dict-pwa-detail");
    if (!sheet) return;
    const request = {};
    entryRequests.set(sheet, request);
    sheet.classList.remove("hidden");

    const cache = await ensureCache();
    if (entryRequests.get(sheet) !== request) return;

    const autoVar = variantInfo || analyzeScriptVariant(hit.simplified || "");
    const variant = autoVar?.kind ? autoVar : null;
    const chars = Array.from(hit.simplified || "").filter(isCJKChar);
    const activeChar = focusChar || hit.literal || chars[0] || "";

    const localDetail = activeChar ? buildLocalHanziDetail(activeChar, cache) : null;
    const cachedOnline = activeChar ? onlineHanziCache.get(activeChar) || null : null;
    const initialDetail = cachedOnline || localDetail;
    const savedExamples = await listSavedWordExamples(hit.simplified).catch(() => []);
    if (entryRequests.get(sheet) !== request) return;

    // Instant first paint using memory cache / cached online detail (no network stall).
    renderEntrySheet(sheet, hit, activeChar, chars, initialDetail, savedExamples, variant, cache, {
      isOverlay,
      targetEl,
      onClose,
      sentence,
    });

    // Background enrichment when online and not yet cached.
    if (activeChar && navigator.onLine && !cachedOnline) {
      fetchOnlineHanziCached(activeChar)
        .then((online) => {
          if (!online?.found || entryRequests.get(sheet) !== request) return;
          renderEntrySheet(sheet, hit, activeChar, chars, online, savedExamples, variant, cache, {
            isOverlay,
            targetEl,
            onClose,
            sentence,
          });
        })
        .catch(() => {
          // Keep instant local detail fallback
        });
    }
  }

  $("dict-pwa-q")?.addEventListener("input", () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(runSearch, 180);
  });
  $("dict-pwa-hsk")?.addEventListener("change", () => {
    const hskVal = Number($("dict-pwa-hsk")?.value || 0);
    if (hskVal > 0 && activeRegister === "non_hsk") activeRegister = "";
    runSearch();
  });
  $("dict-pwa-reg-chips")?.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-pwa-reg]");
    if (!btn) return;
    activeRegister = btn.dataset.pwaReg || "";
    const hskEl = $("dict-pwa-hsk");
    if (hskEl) {
      hskEl.value = activeRegister ? "-1" : "0";
    }
    runSearch();
  });
  $("dict-pwa-unseen")?.addEventListener("change", runSearch);
  $("dict-pwa-search-btn")?.addEventListener("click", runSearch);
  renderRegisterChips();
  $("dict-pwa-results")?.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-hit-idx]");
    if (!btn) return;
    const hit = lastHits[Number(btn.dataset.hitIdx)];
    if (hit) openEntry(hit, "", null, null, "", lastVariant);
  });

  document.addEventListener("click", async (e) => {
    const memBtn = e.target.closest("[data-pwa-pleco-mem]");
    if (!memBtn) return;
    const term = memBtn.dataset.pwaPlecoMem || "";
    if (!term) return;
    const exact = await lookupLocalExact(term);
    const inOverlay = Boolean(memBtn.closest("#pwa-pleco-overlay"));
    const targetEl = inOverlay ? $("pwa-pleco-overlay-detail") : null;
    if (exact?.hit) {
      if (inOverlay) $("pwa-pleco-quick-results")?.classList.add("hidden");
      openEntry(exact.hit, "", targetEl, null, "", exact.variant);
    } else {
      const inp = inOverlay ? $("pwa-pleco-quick-q") : $("dict-pwa-q");
      if (inp) {
        inp.value = term;
        inp.dispatchEvent(new Event("input", { bubbles: true }));
      }
    }
  });
  renderMemoryBars();

  // Pre-warm memory index gently after startup when idle.
  setTimeout(() => {
    ensureCache().catch(() => {});
  }, 400);

  return {
    refresh: runSearch,
    search: searchEntries,
    lookupLocalExact,
    invalidateCache,
    openEntryInto: (el, hit, focusChar = "", onClose = null, sentence = "", variantInfo = null) =>
      openEntry(hit, focusChar, el, onClose, sentence, variantInfo),
    cancelEntry: (el) => entryRequests.delete(el),
  };
}
