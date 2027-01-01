import "./tutor_prompts.js";

const DEFAULT_SETTINGS = {
  backendMode: "local", // "local" | "cloud"
  apiBaseUrl: "http://localhost:18760",
  pwaUrl: "https://doctorsaria.github.io/mandarim-lab/",
  supabaseUrl: "",
  supabaseAnonKey: "",
  supabaseAudioBucket: "mandarim-audio",
  supabaseSession: null,
  enabled: true,
  requireShift: false,
  showZhuyin: false,
  xrayMode: "grammar", // "grammar" | "srs" | "off"
  xraySpacing: true,
  legendCollapsed: false,
  ocrModeEnabled: false,
  youtubeCaptionsEnabled: true,

  // Leitura & Popup
  popupMode: "follow", // "follow" | "classic"
  popupCompactFollow: true,
  popupLockKey: "Shift", // "Shift" | "Alt" | "Control" | "Space"
  popupOffsetPx: 22,
  popupPlacement: "auto", // "auto" | "below" | "above"
  hoverDelayMs: 45,
  selectionPillEnabled: true,
  popupWidthPx: 380,
  popupFontScale: 100,
  popupOpacity: 96,
  popupTheme: "dark", // "dark" | "paper" | "contrast"
  showLayerHanzi: true,
  showFreqBadge: true,
  showLayerWord: true,
  showLayerContext: true,
  showTutorBar: true,
  showMiningButtons: true,
  showFloatingLegend: true,
  xrayStyle: "underline", // "underline" | "highlight"
  xrayHideKnown: true,
  xrayLongTextOnly: false,

  // Músicas & Vídeos (Language Reactor)
  lrBarStyle: "cinema", // "cinema" | "glass" | "always"
  lrDockStyle: "edge", // "edge" | "pill" | "hidden"
  lrFontZhPx: 20,
  lrFontPyPx: 13,
  lrFontPtPx: 13,
  lrBarMaxWidthPx: 860,
  lrBarOpacity: 94,
  lrShowPinyinDefault: true,
  lrColoredPinyin: true,
  lrShowPTDefault: true,
  lrCueHoldSec: 2.2,
  lrCueBridgeSec: 3.5,
  lrAutoPauseOnWordClick: true,
  lrAutoOpenSidebar: false,

  // OCR de Vídeo & Imagens
  ocrAutoTranslate: true,
  ocrTargetLang: "pt", // "pt" | "en"
  ocrFontPx: 16,
  ocrOpacity: 90,

  // Sites ignorados
  ignoredDomains: "",
};

const POS_LABELS_PT = {
  v: "Verbo (动)",
  n: "Substantivo (名)",
  adj: "Adjetivo (形)",
  adv: "Advérbio (副)",
  pron: "Pronome (代)",
  m: "Classificador (量)",
  num: "Numeral (数)",
  p: "Partícula (助)",
  prep: "Preposição (介)",
  conj: "Conjunção (连)",
  int: "Interjeição (叹)",
  aux: "Auxiliar (助)",
};

const analyzeCache = new Map();
const MAX_ANALYZE_CACHE = 250;

const examplesCache = new Map();
const MAX_EXAMPLES_CACHE = 180;

const audioCache = new Map();
const MAX_AUDIO_CACHE = 120;

const translateCache = new Map();
const MAX_TRANSLATE_CACHE = 120;

const hanziDetailCloudCache = new Map();
const MAX_HANZI_DETAIL_CLOUD_CACHE = 300;

let knownMapCache = null;
let cloudLexiconCache = null; // { key, loadedAt, vocabMap, maxLen, knownMap }

function lruGet(cache, key) {
  if (!cache.has(key)) return undefined;
  const val = cache.get(key);
  cache.delete(key);
  cache.set(key, val);
  return val;
}

function lruSet(cache, key, val, max) {
  if (cache.has(key)) {
    cache.delete(key);
  } else if (cache.size >= max) {
    const oldest = cache.keys().next().value;
    cache.delete(oldest);
  }
  cache.set(key, val);
}

function clearUserCaches() {
  analyzeCache.clear();
  examplesCache.clear();
  hanziDetailCloudCache.clear();
  knownMapCache = null;
  cloudLexiconCache = null;
}

function sanitizeSettingsResponse(s) {
  if (!s) return s;
  const session = s.supabaseSession
    ? {
        email: s.supabaseSession.email || "",
        user_id: s.supabaseSession.user_id || "",
        expires_at: s.supabaseSession.expires_at || 0,
        signedIn: Boolean(s.supabaseSession.access_token),
      }
    : null;
  return { ...s, supabaseSession: session };
}

async function getSettings() {
  const keys = [...Object.keys(DEFAULT_SETTINGS), "highlightEnabled"];
  const stored = await chrome.storage.local.get(keys);
  const merged = { ...DEFAULT_SETTINGS, ...stored };
  if (!stored.xrayMode && stored.highlightEnabled === true) {
    merged.xrayMode = "srs";
  }
  if (!["grammar", "srs", "off"].includes(merged.xrayMode)) {
    merged.xrayMode = DEFAULT_SETTINGS.xrayMode;
  }
  if (!["local", "cloud"].includes(merged.backendMode)) {
    merged.backendMode = "local";
  }
  if (typeof merged.apiBaseUrl === "string") {
    merged.apiBaseUrl = merged.apiBaseUrl.trim().replace(/\/+$/, "") || DEFAULT_SETTINGS.apiBaseUrl;
  }
  if (typeof merged.pwaUrl === "string") {
    merged.pwaUrl = merged.pwaUrl.trim() || DEFAULT_SETTINGS.pwaUrl;
  }
  if (typeof merged.supabaseUrl === "string") {
    merged.supabaseUrl = merged.supabaseUrl.trim().replace(/\/+$/, "");
  }
  if (typeof merged.supabaseAnonKey === "string") {
    merged.supabaseAnonKey = merged.supabaseAnonKey.trim();
  }
  if (!merged.supabaseAudioBucket) {
    merged.supabaseAudioBucket = "mandarim-audio";
  }
  return merged;
}

async function saveSettings(partial) {
  const current = await getSettings();
  const next = { ...current, ...partial };
  if (typeof next.apiBaseUrl === "string") {
    next.apiBaseUrl = next.apiBaseUrl.trim().replace(/\/+$/, "") || DEFAULT_SETTINGS.apiBaseUrl;
  }
  if (typeof next.pwaUrl === "string") {
    next.pwaUrl = next.pwaUrl.trim() || DEFAULT_SETTINGS.pwaUrl;
  }
  if (typeof next.supabaseUrl === "string") {
    next.supabaseUrl = next.supabaseUrl.trim().replace(/\/+$/, "");
  }
  if (typeof next.supabaseAnonKey === "string") {
    next.supabaseAnonKey = next.supabaseAnonKey.trim();
  }
  if (
    current.apiBaseUrl !== next.apiBaseUrl ||
    current.backendMode !== next.backendMode ||
    current.supabaseUrl !== next.supabaseUrl
  ) {
    clearUserCaches();
    audioCache.clear();
  }
  await chrome.storage.local.set(next);
  await broadcastSettings(sanitizeSettingsResponse(next));
  return next;
}

async function broadcastSettings(settings) {
  try {
    const tabs = await chrome.tabs.query({});
    for (const tab of tabs) {
      if (tab.id !== undefined) {
        chrome.tabs.sendMessage(tab.id, { type: "SETTINGS_CHANGED", settings }).catch(() => {});
      }
    }
  } catch {
    // Ignore tab query errors when no window is open
  }
}

async function apiFetchJSON(path, options = {}) {
  const settings = await getSettings();
  const url = `${settings.apiBaseUrl}${path}`;
  let resp;
  try {
    resp = await fetch(url, {
      ...options,
      headers: {
        "Content-Type": "application/json",
        ...(options.headers || {}),
      },
    });
  } catch (err) {
    throw new Error(`Servidor Go offline em ${settings.apiBaseUrl} (${err.message})`);
  }

  let data = null;
  const ct = resp.headers.get("content-type") || "";
  if (ct.includes("application/json")) {
    data = await resp.json();
  } else {
    const txt = await resp.text();
    data = { raw: txt };
  }

  if (!resp.ok) {
    throw new Error(data?.error || `Erro HTTP ${resp.status} em ${path}`);
  }
  return data;
}

async function cloudSignInPassword(email, password, overrides = {}) {
  const cur = await getSettings();
  const supabaseUrl = (overrides.supabaseUrl ?? cur.supabaseUrl ?? "").trim().replace(/\/+$/, "");
  const supabaseAnonKey = (overrides.supabaseAnonKey ?? cur.supabaseAnonKey ?? "").trim();
  if (!supabaseUrl || !supabaseAnonKey) {
    throw new Error("Informe a SUPABASE_URL e a SUPABASE_ANON_KEY antes de entrar no modo Nuvem.");
  }
  const resp = await fetch(`${supabaseUrl}/auth/v1/token?grant_type=password`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      apikey: supabaseAnonKey,
    },
    body: JSON.stringify({ email: (email || "").trim(), password: password || "" }),
  });
  const data = await resp.json().catch(() => ({}));
  if (!resp.ok || !data.access_token) {
    throw new Error(data.error_description || data.msg || data.error || `HTTP ${resp.status}`);
  }
  const session = {
    access_token: data.access_token,
    refresh_token: data.refresh_token,
    expires_at: Date.now() + Number(data.expires_in || 3600) * 1000,
    email: data.user?.email || (email || "").trim(),
    user_id: data.user?.id || "",
  };
  await saveSettings({
    supabaseUrl,
    supabaseAnonKey,
    supabaseAudioBucket: (overrides.supabaseAudioBucket ?? cur.supabaseAudioBucket ?? "mandarim-audio").trim() || "mandarim-audio",
    backendMode: "cloud",
    supabaseSession: session,
  });
  clearUserCaches();
  return sanitizeSettingsResponse(await getSettings());
}

async function ensureCloudSession() {
  const s = await getSettings();
  if (!s.supabaseUrl || !s.supabaseAnonKey) {
    throw new Error("Configure SUPABASE_URL e SUPABASE_ANON_KEY para usar o modo Nuvem.");
  }
  const sess = s.supabaseSession;
  if (!sess || !sess.access_token) {
    throw new Error("Faça login na aba Nuvem do popup da extensão.");
  }
  if (Date.now() < Number(sess.expires_at || 0) - 60000) {
    return { settings: s, session: sess };
  }
  if (!sess.refresh_token) {
    return { settings: s, session: sess };
  }
  const resp = await fetch(`${s.supabaseUrl}/auth/v1/token?grant_type=refresh_token`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      apikey: s.supabaseAnonKey,
    },
    body: JSON.stringify({ refresh_token: sess.refresh_token }),
  });
  const data = await resp.json().catch(() => ({}));
  if (!resp.ok || !data.access_token) {
    throw new Error(data.error_description || "Sessão expirada no Supabase. Entre novamente no popup.");
  }
  const refreshed = {
    access_token: data.access_token,
    refresh_token: data.refresh_token || sess.refresh_token,
    expires_at: Date.now() + Number(data.expires_in || 3600) * 1000,
    email: data.user?.email || sess.email,
    user_id: data.user?.id || sess.user_id,
  };
  await saveSettings({ supabaseSession: refreshed });
  return { settings: await getSettings(), session: refreshed };
}

async function callSupabaseRPC(fnName, params = {}) {
  const { settings, session } = await ensureCloudSession();
  const resp = await fetch(`${settings.supabaseUrl}/rest/v1/rpc/${fnName}`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      apikey: settings.supabaseAnonKey,
      Authorization: `Bearer ${session.access_token}`,
    },
    body: JSON.stringify(params),
  });
  const data = await resp.json().catch(() => null);
  if (!resp.ok) {
    throw new Error(data?.message || data?.error || `Erro RPC ${fnName} (HTTP ${resp.status})`);
  }
  return data;
}

async function callSupabaseREST(pathAndQuery) {
  const { settings, session } = await ensureCloudSession();
  const resp = await fetch(`${settings.supabaseUrl}/rest/v1/${pathAndQuery}`, {
    method: "GET",
    headers: {
      apikey: settings.supabaseAnonKey,
      Authorization: `Bearer ${session.access_token}`,
    },
  });
  const data = await resp.json().catch(() => null);
  if (!resp.ok) {
    throw new Error(data?.message || data?.error || `Erro Supabase REST (HTTP ${resp.status})`);
  }
  return data;
}

function isCJKChar(ch) {
  if (!ch) return false;
  const cp = ch.codePointAt(0);
  if (cp === undefined) return false;
  return (
    (cp >= 0x4e00 && cp <= 0x9fff) ||
    (cp >= 0x3400 && cp <= 0x4dbf) ||
    (cp >= 0x20000 && cp <= 0x323af) ||
    (cp >= 0xf900 && cp <= 0xfaff)
  );
}

function detectSyllableTone(syl) {
  if (/[āēīōūǖ]/.test(syl) || /1$/.test(syl)) return 1;
  if (/[áéíóúǘ]/.test(syl) || /2$/.test(syl)) return 2;
  if (/[ǎěǐǒǔǚ]/.test(syl) || /3$/.test(syl)) return 3;
  if (/[àèìòùǜ]/.test(syl) || /4$/.test(syl)) return 4;
  return 5;
}

function parsePinyinSyllables(pinyinStr) {
  const clean = (pinyinStr || "").trim();
  if (!clean) return [];
  return clean.split(/\s+/).filter(Boolean).map((tok) => ({
    text: tok,
    tone: detectSyllableTone(tok),
  }));
}

function formatPoSTags(codes) {
  if (!Array.isArray(codes)) return [];
  return codes.filter(Boolean).map((code) => ({
    code,
    label_pt: POS_LABELS_PT[code] || code,
  }));
}

function cloudAudioURL(storageKey) {
  if (!storageKey) return "";
  const clean = String(storageKey).replace(/^\/+/, "");
  return clean ? `/cloud-media/${clean}` : "";
}

async function ensureCloudLexicon(force = false) {
  const { settings, session } = await ensureCloudSession();
  const cacheKey = `${settings.supabaseUrl}|${session.user_id || session.email}`;
  const ttlMs = 15 * 60 * 1000;
  if (!force && cloudLexiconCache && cloudLexiconCache.key === cacheKey && Date.now() - cloudLexiconCache.loadedAt < ttlMs) {
    return cloudLexiconCache;
  }

  const [vocabRows, cardRows] = await Promise.all([
    callSupabaseREST("vocab_items?select=simplified,traditional,pinyin,meanings_en,meanings_pt,pos_tags,hsk_level_min,audio_storage_key&limit=3500"),
    callSupabaseREST("cards?select=subject_type,hanzi_literal,state,reps,stability,vocab:vocab_id(simplified)&limit=5000"),
  ]);

  const vocabMap = new Map();
  let maxLen = 1;
  if (Array.isArray(vocabRows)) {
    for (const v of vocabRows) {
      if (!v?.simplified) continue;
      if (!vocabMap.has(v.simplified)) {
        vocabMap.set(v.simplified, v);
      }
      const rLen = Array.from(v.simplified).length;
      if (rLen > maxLen && rLen <= 8) maxLen = rLen;
    }
  }

  const knownMap = { hanzi: {}, vocab: {} };
  if (Array.isArray(cardRows)) {
    for (const c of cardRows) {
      const summary = { state: c.state || "new", reps: c.reps || 0, stability: c.stability || 0 };
      if (c.subject_type === "hanzi" && c.hanzi_literal) {
        knownMap.hanzi[c.hanzi_literal] = summary;
      } else if (c.subject_type === "vocab" && c.vocab?.simplified) {
        knownMap.vocab[c.vocab.simplified] = summary;
      }
    }
  }

  knownMapCache = knownMap;
  cloudLexiconCache = {
    key: cacheKey,
    loadedAt: Date.now(),
    vocabMap,
    maxLen: Math.min(maxLen, 6),
    knownMap,
  };
  return cloudLexiconCache;
}

function segmentCloudRunes(runes, lexicon) {
  const tokens = [];
  const { vocabMap, maxLen, knownMap } = lexicon;
  let i = 0;
  while (i < runes.length) {
    const ch = runes[i];
    if (!isCJKChar(ch)) {
      let j = i + 1;
      while (j < runes.length && !isCJKChar(runes[j])) j++;
      tokens.push({
        start_rune: i,
        end_rune: j,
        text: runes.slice(i, j).join(""),
        is_chinese: false,
      });
      i = j;
      continue;
    }

    let matchedWord = null;
    let matchLen = 1;
    const tryMax = Math.min(maxLen, runes.length - i);
    for (let len = tryMax; len >= 2; len--) {
      const cand = runes.slice(i, i + len).join("");
      if (vocabMap.has(cand)) {
        matchedWord = vocabMap.get(cand);
        matchLen = len;
        break;
      }
    }
    if (!matchedWord) {
      matchedWord = vocabMap.get(ch) || null;
    }

    const tokText = runes.slice(i, i + matchLen).join("");
    const pos = formatPoSTags(matchedWord?.pos_tags || []);
    const wordCardState = knownMap.vocab[tokText]?.state || "none";
    tokens.push({
      start_rune: i,
      end_rune: i + matchLen,
      text: tokText,
      is_chinese: true,
      pos,
      word: matchedWord
        ? {
            simplified: matchedWord.simplified,
            traditional: matchedWord.traditional || matchedWord.simplified,
            pinyin: matchedWord.pinyin || "",
            syllables: parsePinyinSyllables(matchedWord.pinyin || ""),
            meanings_en: matchedWord.meanings_en || [],
            meanings_pt: matchedWord.meanings_pt || [],
            hsk_level_min: matchedWord.hsk_level_min || 0,
            audio_url: cloudAudioURL(matchedWord.audio_storage_key),
            source: "vocab",
            card_status: wordCardState,
            hanzi_gate_ready: true,
          }
        : {
            simplified: tokText,
            traditional: tokText,
            pinyin: "",
            syllables: [],
            meanings_en: [],
            source: "cedict",
            card_status: wordCardState,
            hanzi_gate_ready: true,
          },
    });
    i += matchLen;
  }
  return tokens;
}

async function fetchCloudHanziDetailCached(lit) {
  const cached = lruGet(hanziDetailCloudCache, lit);
  if (cached) return cached;
  const data = await callSupabaseRPC("get_mobile_hanzi_detail", { p_literal: lit });
  lruSet(hanziDetailCloudCache, lit, data, MAX_HANZI_DETAIL_CLOUD_CACHE);
  return data;
}

async function cloudAnalyze(text, cursor) {
  const lexicon = await ensureCloudLexicon(false);
  const runes = Array.from(text || "");
  if (runes.length === 0) {
    return { text: "", cursor: 0, tokens: [] };
  }
  const safeCursor = Math.max(0, Math.min(cursor, runes.length - 1));
  const tokens = segmentCloudRunes(runes, lexicon);

  let active = tokens.find((t) => safeCursor >= t.start_rune && safeCursor < t.end_rune) || tokens[0];

  // Fallback to search_mobile_dictionary when a multi-char non-HSK word isn't in cached vocab_items
  if (active?.is_chinese && (!active.word || !active.word.pinyin)) {
    const win = runes.slice(safeCursor, Math.min(runes.length, safeCursor + 4)).join("");
    try {
      const searchRes = await callSupabaseRPC("search_mobile_dictionary", { p_query: win, p_limit: 8 });
      const hits = Array.isArray(searchRes?.hits) ? searchRes.hits : [];
      const best = hits.find((h) => h.simplified && win.startsWith(h.simplified)) || hits.find((h) => h.simplified === runes[safeCursor]);
      if (best) {
        active.text = best.simplified || active.text;
        active.end_rune = active.start_rune + Array.from(active.text).length;
        active.pos = formatPoSTags(best.pos_tags || []);
        active.word = {
          simplified: best.simplified || active.text,
          traditional: best.traditional || active.text,
          pinyin: best.pinyin || "",
          syllables: parsePinyinSyllables(best.pinyin || ""),
          meanings_en: best.meanings_en || [],
          meanings_pt: best.meanings_pt || [],
          hsk_level_min: best.hsk_level_min || 0,
          audio_url: cloudAudioURL(best.audio_storage_key),
          source: best.kind || "cedict",
          card_status: best.card_status || lexicon.knownMap.vocab[active.text]?.state || "none",
          hanzi_gate_ready: true,
        };
      }
    } catch {
      // Non-fatal fallback
    }
  }

  const hoveredChar = isCJKChar(runes[safeCursor]) ? runes[safeCursor] : Array.from(active?.text || "")[0] || "";
  if (active?.is_chinese) {
    const tokenChars = Array.from(active.text).filter(isCJKChar);
    const details = await Promise.all(
      tokenChars.map((ch) => fetchCloudHanziDetailCached(ch).catch(() => null))
    );
    const missingHanzi = [];
    active.hanzi = tokenChars.map((ch, idx) => {
      const d = details[idx]?.found ? details[idx].hanzi : null;
      const confs = details[idx]?.found && Array.isArray(details[idx].confusables) ? details[idx].confusables : [];
      const cardStatus = d?.card_status || lexicon.knownMap.hanzi[ch]?.state || "none";
      if (cardStatus === "none") missingHanzi.push(ch);
      return {
        literal: ch,
        traditional: d?.traditional || ch,
        pinyin_readings: d?.pinyin_readings || [],
        meanings_en: d?.meanings_en || [],
        meanings_pt: d?.meanings_pt || [],
        radical: d?.radical || "",
        stroke_count: d?.stroke_count || 0,
        decomposition: d?.decomposition || "",
        hsk_level_min: d?.hsk_level_min || 0,
        audio_url: cloudAudioURL(d?.audio_storage_key),
        is_standalone_word: Boolean(lexicon.vocabMap.get(ch)),
        is_hovered: ch === hoveredChar,
        card_status: cardStatus,
        confusables: confs,
      };
    });
    if (active.word) {
      active.word.hanzi_gate_ready = missingHanzi.length === 0;
      active.word.missing_hanzi = missingHanzi;
    }
  }

  return {
    text,
    cursor: safeCursor,
    hovered_char: hoveredChar,
    active_token: active,
    tokens,
  };
}

function arrayBufferToBase64(buffer) {
  const bytes = new Uint8Array(buffer);
  const chunkSize = 8192;
  let binary = "";
  for (let i = 0; i < bytes.length; i += chunkSize) {
    const slice = bytes.subarray(i, i + chunkSize);
    binary += String.fromCharCode(...slice);
  }
  return btoa(binary);
}

async function handleMessage(msg, sender) {
  const settings = await getSettings();
  const isCloud = settings.backendMode === "cloud";

  switch (msg?.type) {
    case "GET_SETTINGS": {
      return { ok: true, settings: sanitizeSettingsResponse(settings) };
    }
    case "UPDATE_SETTINGS": {
      const updated = await saveSettings(msg.settings || {});
      return { ok: true, settings: sanitizeSettingsResponse(updated) };
    }
    case "CLOUD_SIGN_IN": {
      const updated = await cloudSignInPassword(msg.email, msg.password, {
        supabaseUrl: msg.supabaseUrl,
        supabaseAnonKey: msg.supabaseAnonKey,
        supabaseAudioBucket: msg.supabaseAudioBucket,
      });
      return { ok: true, settings: updated };
    }
    case "CLOUD_SIGN_OUT": {
      await saveSettings({ supabaseSession: null });
      clearUserCaches();
      return { ok: true, settings: sanitizeSettingsResponse(await getSettings()) };
    }
    case "CHECK_HEALTH": {
      if (isCloud) {
        const lex = await ensureCloudLexicon(Boolean(msg.force));
        return {
          ok: true,
          data: {
            status: "ok",
            mode: "cloud",
            email: settings.supabaseSession?.email || "",
            engine: {
              hanzi: Object.keys(lex.knownMap.hanzi || {}).length,
              vocab: lex.vocabMap.size,
              cedict: 0,
            },
          },
        };
      }
      const data = await apiFetchJSON("/api/v1/health", { method: "GET" });
      return { ok: true, data: { ...data, mode: "local" } };
    }
    case "ANALYZE": {
      const text = msg.text || "";
      const cursor = Number.isInteger(msg.cursor) ? msg.cursor : 0;
      const cacheKey = `${settings.backendMode}|${cursor}|${text}`;
      const cached = lruGet(analyzeCache, cacheKey);
      if (cached) {
        return { ok: true, data: cached };
      }
      const data = isCloud
        ? await cloudAnalyze(text, cursor)
        : await apiFetchJSON("/api/v1/analyze", {
            method: "POST",
            body: JSON.stringify({ text, cursor }),
          });
      lruSet(analyzeCache, cacheKey, data, MAX_ANALYZE_CACHE);
      return { ok: true, data };
    }
    case "SEGMENT_BATCH": {
      const texts = Array.isArray(msg.texts) ? msg.texts.slice(0, 200) : [];
      if (texts.length === 0) {
        return { ok: true, data: { results: [] } };
      }
      if (isCloud) {
        const lex = await ensureCloudLexicon(false);
        const results = texts.map((txt) => ({
          text: txt,
          tokens: segmentCloudRunes(Array.from(String(txt || "")), lex),
        }));
        return { ok: true, data: { results } };
      }
      const data = await apiFetchJSON("/api/v1/dictionary/segment-batch", {
        method: "POST",
        body: JSON.stringify({ texts }),
      });
      return { ok: true, data };
    }
    case "GET_EXAMPLES": {
      const text = (msg.text || "").trim();
      if (!text) {
        return { ok: true, data: { text: "", examples: [] } };
      }
      const cacheKey = `${settings.backendMode}|${text}`;
      const cached = lruGet(examplesCache, cacheKey);
      if (cached) {
        return { ok: true, data: cached };
      }
      if (isCloud) {
        const firstHz = Array.from(text).find(isCJKChar) || "";
        if (!firstHz) return { ok: true, data: { text, examples: [] } };
        const d = await fetchCloudHanziDetailCached(firstHz);
        const rawEx = Array.isArray(d?.examples) ? d.examples : [];
        const data = {
          text,
          examples: rawEx.slice(0, 2).map((ex) => ({
            ...ex,
            known_percent: 0,
            is_i_plus_one: false,
          })),
        };
        lruSet(examplesCache, cacheKey, data, MAX_EXAMPLES_CACHE);
        return { ok: true, data };
      }
      const data = await apiFetchJSON(`/api/v1/examples?text=${encodeURIComponent(text)}&limit=2`, {
        method: "GET",
      });
      lruSet(examplesCache, cacheKey, data, MAX_EXAMPLES_CACHE);
      return { ok: true, data };
    }
    case "HANZI_DETAIL": {
      const ch = msg.char || "";
      const data = isCloud
        ? await fetchCloudHanziDetailCached(ch)
        : await apiFetchJSON(`/api/v1/hanzi/${encodeURIComponent(ch)}`, { method: "GET" });
      return { ok: true, data };
    }
    case "GET_KNOWN_MAP": {
      if (!msg.force && knownMapCache) {
        return { ok: true, data: knownMapCache };
      }
      if (isCloud) {
        const lex = await ensureCloudLexicon(Boolean(msg.force));
        return { ok: true, data: lex.knownMap };
      }
      const data = await apiFetchJSON("/api/v1/user/known-map", { method: "GET" });
      knownMapCache = data;
      return { ok: true, data };
    }
    case "MINE_HANZI": {
      const payload = msg.payload || {};
      const data = isCloud
        ? await callSupabaseRPC("mine_mobile_hanzi", {
            p_literal: payload.literal || "",
            p_sentence: payload.sentence_text || "",
          })
        : await apiFetchJSON("/api/v1/cards/mine-hanzi", {
            method: "POST",
            body: JSON.stringify(payload),
          });
      clearUserCaches();
      return { ok: true, data };
    }
    case "MINE_VOCAB": {
      const payload = msg.payload || {};
      const data = isCloud
        ? await callSupabaseRPC("mine_mobile_vocab", {
            p_simplified: payload.simplified || "",
            p_traditional: payload.traditional || "",
            p_pinyin: payload.pinyin || "",
            p_pos_tags: Array.isArray(payload.pos_tags) ? payload.pos_tags : [],
            p_meanings_en: Array.isArray(payload.meanings_en) ? payload.meanings_en : [],
            p_sentence: payload.sentence_text || "",
          })
        : await apiFetchJSON("/api/v1/cards/mine-vocab", {
            method: "POST",
            body: JSON.stringify(payload),
          });
      clearUserCaches();
      return { ok: true, data };
    }
    case "TRANSLATE": {
      const text = (msg.text || "").trim();
      const fromLang = msg.from_lang || "zh";
      const toLang = msg.to_lang || "en";
      if (!text) return { ok: false, error: "Frase vazia" };
      const cacheKey = `${fromLang}:${toLang}|${text}`;
      const cached = lruGet(translateCache, cacheKey);
      if (cached) return { ok: true, data: cached };
      try {
        const data = await apiFetchJSON("/api/v1/translate", {
          method: "POST",
          body: JSON.stringify({ text, from_lang: fromLang, to_lang: toLang }),
        });
        lruSet(translateCache, cacheKey, data, MAX_TRANSLATE_CACHE);
        return { ok: true, data };
      } catch (err) {
        if (isCloud) {
          throw new Error("Tradução de frase completa usa a IA local (rode ./bin/api + sidecar); vocabulário/Hanzi já estão ativos na Nuvem.");
        }
        throw err;
      }
    }
    case "CAPTURE_VISIBLE_TAB": {
      const windowId = sender?.tab?.windowId;
      const dataUrl = await chrome.tabs.captureVisibleTab(windowId, { format: "png" });
      return { ok: true, dataUrl };
    }
    case "OCR_ANALYZE_IMAGE": {
      const data = await apiFetchJSON("/api/v1/ocr/analyze", {
        method: "POST",
        body: JSON.stringify({
          image_data_url: msg.image_data_url || "",
          translate: Boolean(msg.translate),
          from_lang: msg.from_lang || "zh",
          to_lang: msg.to_lang || "en",
        }),
      });
      return { ok: true, data };
    }
    case "FETCH_TTS": {
      const text = (msg.text || "").trim();
      if (!text) throw new Error("Texto vazio para TTS");
      if (isCloud) {
        throw new Error("TTS de servidor indisponível no modo Nuvem");
      }
      const fetchURL = `${settings.apiBaseUrl}/api/v1/tts?text=${encodeURIComponent(text)}`;
      const cached = lruGet(audioCache, fetchURL);
      if (cached) return { ok: true, dataUrl: cached };
      const resp = await fetch(fetchURL);
      if (!resp.ok) throw new Error(`TTS indisponível (${resp.status})`);
      const buf = await resp.arrayBuffer();
      const ct = resp.headers.get("content-type") || "audio/mpeg";
      const dataUrl = `data:${ct};base64,${arrayBufferToBase64(buf)}`;
      lruSet(audioCache, fetchURL, dataUrl, MAX_AUDIO_CACHE);
      return { ok: true, dataUrl };
    }
    case "TUTOR_STATUS": {
      if (isCloud) {
        const state = await callSupabaseRPC("get_mobile_tutor_state", {});
        const c = state?.config || null;
        const key = String(c?.api_key || "").trim();
        return {
          ok: true,
          data: {
            mode: "cloud",
            configured: Boolean(key),
            model: c?.model || globalThis.MandarimTutorUtils.DEFAULT_TUTOR_MODEL,
            key_hint: key ? (key.length <= 4 ? "••••" : "••••" + key.slice(-4)) : "",
          },
        };
      }
      const data = await apiFetchJSON("/api/v1/tutor/status", { method: "GET" });
      return { ok: true, data: { ...data.profile, mode: "local" } };
    }
    case "TUTOR_ANALYZE": {
      const tutorUtils = globalThis.MandarimTutorUtils;
      const lens = msg.lens || "free_question";
      const sentence = String(msg.sentence || "").trim();
      const word = String(msg.word || "").trim();
      const hanzi = String(msg.hanzi || "").trim();
      const question = String(msg.question || "").trim();
      const scopeLabel = String(msg.scopeLabel || tutorUtils.formatScopeLabel(sentence || word || hanzi));
      const sourceLabel = String(msg.sourceLabel || "Extensão Brave");
      const threadId = String(msg.threadId || "").trim();

      if (!isCloud) {
        const resp = await fetch(`${settings.apiBaseUrl}/api/v1/tutor/analyze`, {
          method: "POST",
          headers: { "Content-Type": "application/json", Accept: "text/event-stream" },
          body: JSON.stringify({
            thread_id: threadId,
            lens,
            sentence,
            word,
            hanzi,
            question,
            scope_label: scopeLabel,
            source_label: sourceLabel,
          }),
        });
        if (!resp.ok) {
          const err = await resp.json().catch(() => ({}));
          throw new Error(err.error || `HTTP ${resp.status}`);
        }
        const rawSSE = await resp.text();
        let content = "";
        let model = "";
        let outThreadID = threadId;
        let suggested = [];
        for (const block of rawSSE.replaceAll("\r\n", "\n").split("\n\n")) {
          let evName = "";
          const dataLines = [];
          for (const line of block.split("\n")) {
            if (line.startsWith("event:")) evName = line.slice(6).trim();
            else if (line.startsWith("data:")) dataLines.push(line.slice(5).trim());
          }
          if (!dataLines.length) continue;
          try {
            const payload = JSON.parse(dataLines.join("\n"));
            if (evName === "thread" && payload?.id) outThreadID = payload.id;
            else if (evName === "delta" && payload?.content) content += payload.content;
            else if (evName === "done" && payload) {
              if (payload.thread_id) outThreadID = payload.thread_id;
              if (payload.message?.model) model = payload.message.model;
              if (Array.isArray(payload.suggested_examples)) suggested = payload.suggested_examples;
            } else if (evName === "error") {
              throw new Error(payload?.error || "Erro no Tutor local");
            }
          } catch (e) {
            if (evName === "error") throw e;
          }
        }
        if (!suggested.length) suggested = tutorUtils.parseTutorExamples(content);
        return { ok: true, data: { content, model, thread_id: outThreadID, suggested_examples: suggested, scope_label: scopeLabel } };
      }

      // Cloud mode: read synced PC-first Gemini config from Supabase and call Gemini directly from Service Worker.
      const state = await callSupabaseRPC("get_mobile_tutor_state", {});
      const cfg = state?.config;
      if (!cfg?.api_key) {
        throw new Error("Sem chave Gemini sincronizada. Configure no PC (Tutor AI) e sincronize.");
      }
      const chosenModel = cfg.model || tutorUtils.DEFAULT_TUTOR_MODEL;
      const baseURL = String(cfg.base_url || tutorUtils.DEFAULT_GEMINI_BASE_URL).replace(/\/+$/, "").replace(/\/(openai|v1beta|v1)$/, "");
      const sysPrompt = tutorUtils.buildTutorSystemPrompt({
        lens,
        sentence,
        word,
        hanzi,
        scopeLabel,
        responseMode: cfg.response_mode || "concise",
        pinyinMode: cfg.pinyin_mode || "smart",
        allowExamples: cfg.allow_example_suggestions !== false,
      });
      const userPrompt = tutorUtils.defaultUserPrompt(lens, sentence, word, hanzi, question);
      const priorMsgs = threadId && Array.isArray(state?.messages)
        ? state.messages
            .filter((m) => m && m.thread_id === threadId && !m.deleted_at)
            .sort((a, b) => String(a.created_at || "").localeCompare(String(b.created_at || "")))
            .slice(-14)
        : [];
      const inputPayload = tutorUtils.buildGeminiInput([...priorMsgs, { role: "user", content: userPrompt }]);
      const gemResp = await fetch(`${baseURL}/v1/interactions`, {
        method: "POST",
        headers: {
          "x-goog-api-key": cfg.api_key,
          "Api-Revision": tutorUtils.GEMINI_API_REVISION,
          "Content-Type": "application/json",
          Accept: "text/event-stream",
        },
        body: JSON.stringify({
          model: chosenModel,
          system_instruction: sysPrompt,
          input: inputPayload,
          stream: true,
          store: false,
          generation_config: {
            thinking_level: tutorUtils.geminiThinkingLevel(chosenModel, cfg.response_mode || "concise"),
          },
        }),
      });
      if (!gemResp.ok) {
        const txt = await gemResp.text().catch(() => "");
        throw new Error(`Gemini HTTP ${gemResp.status}: ${txt.slice(0, 220).replaceAll(cfg.api_key, "[REDACTED]")}`);
      }
      const sseText = await gemResp.text();
      let content = "";
      for (const block of sseText.replaceAll("\r\n", "\n").split("\n\n")) {
        for (const line of block.split("\n")) {
          if (!line.startsWith("data:")) continue;
          const raw = line.slice(5).trim();
          if (!raw || raw === "[DONE]") continue;
          try {
            const ev = JSON.parse(raw);
            if (ev?.event_type === "step.delta" && ev?.delta?.type === "text" && ev.delta.text) {
              content += ev.delta.text;
            }
          } catch {
            // Ignore malformed SSE lines
          }
        }
      }
      const now = new Date().toISOString();
      const tid = threadId || crypto.randomUUID();
      await callSupabaseRPC("sync_mobile_tutor", {
        p_payload: {
          threads: [{
            id: tid,
            kind: "context",
            title: `${word ? word + " · " : ""}${sentence.slice(0, 24)}` || "Extensão",
            anchor_sentence: sentence,
            anchor_word: word,
            anchor_hanzi: hanzi,
            source_label: sourceLabel,
            response_mode: cfg.response_mode || "concise",
            pinyin_mode: cfg.pinyin_mode || "smart",
            use_srs_context: cfg.use_srs_context !== false,
            model_override: "",
            source_device: "extension",
            created_at: now,
            updated_at: now,
          }],
          messages: [
            {
              id: crypto.randomUUID(),
              thread_id: tid,
              role: "user",
              lens,
              content: userPrompt,
              model: "",
              meta_json: { scope_label: scopeLabel },
              is_pinned: false,
              source_device: "extension",
              created_at: now,
              updated_at: now,
            },
            {
              id: crypto.randomUUID(),
              thread_id: tid,
              role: "assistant",
              lens,
              content,
              model: chosenModel,
              meta_json: {},
              is_pinned: false,
              source_device: "extension",
              created_at: now,
              updated_at: now,
            },
          ],
        },
      }).catch(() => {
        // Non-fatal if sync fails temporarily
      });
      const suggested = tutorUtils.parseTutorExamples(content);
      return { ok: true, data: { content, model: chosenModel, thread_id: tid, suggested_examples: suggested, scope_label: scopeLabel } };
    }
    case "TUTOR_SAVE_EXAMPLE": {
      const p = msg.payload || {};
      if (!isCloud) {
        const data = await apiFetchJSON("/api/v1/tutor/examples", {
          method: "POST",
          body: JSON.stringify({
            target_word: p.target_word || "",
            chinese_text: p.chinese_text || "",
            pinyin_text: p.pinyin_text || "",
            translation_pt: p.translation_pt || "",
            source: "tutor_ai",
            thread_id: p.thread_id || "",
          }),
        });
        examplesCache.clear();
        return { ok: true, data };
      }
      const now = new Date().toISOString();
      const ex = {
        id: crypto.randomUUID(),
        target_word: p.target_word || "",
        chinese_text: p.chinese_text || "",
        pinyin_text: p.pinyin_text || "",
        translation_pt: p.translation_pt || "",
        source: "tutor_ai",
        thread_id: p.thread_id || null,
        source_device: "extension",
        created_at: now,
        updated_at: now,
      };
      await callSupabaseRPC("sync_mobile_tutor", { p_payload: { word_examples: [ex] } });
      examplesCache.clear();
      return { ok: true, data: ex };
    }
    case "TUTOR_DELETE_EXAMPLE": {
      const id = String(msg.id || "").trim();
      if (!id) throw new Error("ID inválido");
      if (!isCloud) {
        await apiFetchJSON(`/api/v1/tutor/examples/${encodeURIComponent(id)}`, { method: "DELETE" });
        examplesCache.clear();
        return { ok: true };
      }
      const now = new Date().toISOString();
      await callSupabaseRPC("sync_mobile_tutor", {
        p_payload: { word_examples: [{ id, target_word: msg.target_word || "_", chinese_text: msg.chinese_text || "_", source: "tutor_ai", source_device: "extension", updated_at: now, deleted_at: now }] },
      });
      examplesCache.clear();
      return { ok: true };
    }
    case "OPEN_TUTOR_TAB": {
      const params = new URLSearchParams();
      if (msg.thread_id) params.set("thread", msg.thread_id);
      if (msg.sentence) params.set("sentence", msg.sentence);
      if (msg.word) params.set("word", msg.word);
      if (msg.lens) params.set("lens", msg.lens);
      if (msg.source) params.set("source", msg.source);
      const q = params.toString();
      const url = isCloud
        ? `${settings.pwaUrl}${q ? "#" + q : ""}`
        : `${settings.apiBaseUrl}/tutor${q ? "?" + q : ""}`;
      chrome.tabs.create({ url });
      return { ok: true, url };
    }
    case "OPEN_OPTIONS_PAGE": {
      if (chrome.runtime.openOptionsPage) {
        await chrome.runtime.openOptionsPage();
      } else {
        chrome.tabs.create({ url: chrome.runtime.getURL("src/options.html") });
      }
      return { ok: true };
    }
    case "SET_TAB_BADGE": {
      const tabId = sender?.tab?.id;
      if (tabId !== undefined && chrome.action?.setBadgeText) {
        const kind = msg.kind || "clear";
        let text = "";
        let color = "#475569";
        if (kind === "paused") {
          text = "OFF";
          color = "#475569";
        } else if (kind === "saved") {
          text = "✓";
          color = "#16a34a";
        } else if (kind === "match") {
          text = "♻";
          color = "#d97706";
        }
        await chrome.action.setBadgeText({ tabId, text }).catch(() => {});
        if (text && chrome.action?.setBadgeBackgroundColor) {
          await chrome.action.setBadgeBackgroundColor({ tabId, color }).catch(() => {});
        }
      }
      return { ok: true };
    }
    case "RESET_SETTINGS": {
      const cur = await getSettings();
      const preserved = {
        backendMode: cur.backendMode,
        apiBaseUrl: cur.apiBaseUrl,
        pwaUrl: cur.pwaUrl,
        supabaseUrl: cur.supabaseUrl,
        supabaseAnonKey: cur.supabaseAnonKey,
        supabaseAudioBucket: cur.supabaseAudioBucket,
        supabaseSession: cur.supabaseSession,
      };
      const reset = await saveSettings({ ...DEFAULT_SETTINGS, ...preserved });
      return { ok: true, settings: sanitizeSettingsResponse(reset) };
    }
    case "OPEN_MEDIA_LIBRARY": {
      const url = isCloud ? settings.pwaUrl : `${settings.apiBaseUrl}/media-library`;
      chrome.tabs.create({ url });
      return { ok: true, url };
    }
    case "MEDIA_LOOKUP_TRACK": {
      const cacheKey = "mlab_media_tracks_cache";
      const stored = await chrome.storage.local.get([cacheKey]);
      const cache = stored[cacheKey] || {};
      const url = String(msg.url || "").trim();
      const trackKey = String(msg.trackKey || "").trim();
      const title = String(msg.title || "").trim();
      const channel = String(msg.channel || "").trim();
      const duration = Number(msg.duration) || 0;
      if (!isCloud) {
        try {
          const params = new URLSearchParams();
          if (trackKey) params.set("key", trackKey);
          else if (url) params.set("url", url);
          if (title) params.set("title", title);
          if (channel) params.set("channel", channel);
          if (duration > 0) params.set("duration", String(Math.round(duration)));
          const data = await apiFetchJSON(`/api/v1/media/lookup?${params.toString()}`);
          if (data?.found && data.track?.track_key) {
            cache[data.track.track_key] = data.track;
            await chrome.storage.local.set({ [cacheKey]: cache });
          }
          return { ok: true, data };
        } catch {
          // Offline fallback to chrome.storage.local cache
        }
      }
      const hit = trackKey ? cache[trackKey] : Object.values(cache).find((t) => t?.url === url);
      return { ok: true, data: hit ? { found: true, match_type: "exact", track: hit } : { found: false, match_type: "none" } };
    }
    case "MEDIA_LIST_TRACKS": {
      const cacheKey = "mlab_media_tracks_cache";
      const stored = await chrome.storage.local.get([cacheKey]);
      const cache = stored[cacheKey] || {};
      if (!isCloud) {
        try {
          const data = await apiFetchJSON("/api/v1/media/tracks");
          const tracks = Array.isArray(data?.tracks) ? data.tracks : [];
          const next = {};
          for (const t of tracks) {
            if (t?.track_key) next[t.track_key] = t;
          }
          await chrome.storage.local.set({ [cacheKey]: next });
          return { ok: true, data: { tracks } };
        } catch {
          // Offline fallback
        }
      }
      const list = Object.values(cache).sort((a, b) => String(b.updated_at || "").localeCompare(String(a.updated_at || "")));
      return { ok: true, data: { tracks: list } };
    }
    case "MEDIA_SAVE_TRACK": {
      const cacheKey = "mlab_media_tracks_cache";
      const stored = await chrome.storage.local.get([cacheKey]);
      const cache = stored[cacheKey] || {};
      const payload = msg.track || {};
      let saved = { ...payload, updated_at: new Date().toISOString() };
      if (!isCloud) {
        const res = await apiFetchJSON("/api/v1/media/tracks", {
          method: "POST",
          body: JSON.stringify(payload),
        });
        if (res?.track) saved = res.track;
      }
      if (saved.track_key) {
        cache[saved.track_key] = saved;
        await chrome.storage.local.set({ [cacheKey]: cache });
      }
      return { ok: true, data: { track: saved } };
    }
    case "MEDIA_DELETE_TRACK": {
      const key = String(msg.trackKey || "").trim();
      const cacheKey = "mlab_media_tracks_cache";
      const stored = await chrome.storage.local.get([cacheKey]);
      const cache = stored[cacheKey] || {};
      if (!isCloud && key) {
        await apiFetchJSON(`/api/v1/media/tracks/${encodeURIComponent(key)}`, { method: "DELETE" }).catch(() => {});
      }
      if (key && cache[key]) {
        delete cache[key];
        await chrome.storage.local.set({ [cacheKey]: cache });
      }
      return { ok: true };
    }
    case "MEDIA_SEARCH_LYRICS": {
      if (isCloud) {
        throw new Error("A busca de letras .lrc (LRCLIB + NetEase) usa o servidor local Mandarim Lab.");
      }
      const data = await apiFetchJSON("/api/v1/media/search-lyrics", {
        method: "POST",
        body: JSON.stringify(msg.payload || {}),
      });
      return { ok: true, data };
    }
    case "MEDIA_TRANSLATE_LYRICS": {
      if (isCloud) {
        throw new Error("A tradução de músicas com Gemini usa o servidor local Mandarim Lab. Alterne para PC Local ou cole a tradução.");
      }
      const data = await apiFetchJSON("/api/v1/media/translate-lyrics", {
        method: "POST",
        body: JSON.stringify(msg.payload || {}),
      });
      return { ok: true, data };
    }
    case "MEDIA_SEND_TO_GAMES": {
      const p = msg.payload || {};
      if (isCloud) {
        throw new Error("Envio rápido para Jogos disponível no modo PC Local.");
      }
      const data = await apiFetchJSON("/api/v1/games/custom-sentences", {
        method: "POST",
        body: JSON.stringify({
          chinese_text: p.chinese_text || "",
          pinyin_text: p.pinyin_text || "",
          translation_pt: p.translation_pt || "",
          source_note: p.source_note || "YouTube/Bilibili",
        }),
      });
      return { ok: true, data };
    }
    case "BILIBILI_FETCH_SUBTITLES": {
      const bvid = String(msg.bvid || "").trim();
      if (!bvid) return { ok: false, cues: [] };
      const viewResp = await fetch(`https://api.bilibili.com/x/web-interface/view?bvid=${encodeURIComponent(bvid)}`);
      if (!viewResp.ok) return { ok: false, cues: [] };
      const viewData = await viewResp.json().catch(() => null);
      const cid = viewData?.data?.cid || viewData?.data?.pages?.[0]?.cid;
      if (!cid) return { ok: false, cues: [] };

      const plResp = await fetch(`https://api.bilibili.com/x/player/v2?bvid=${encodeURIComponent(bvid)}&cid=${cid}`);
      if (!plResp.ok) return { ok: false, cues: [] };
      const plData = await plResp.json().catch(() => null);
      const subs = plData?.data?.subtitle?.subtitles;
      if (!Array.isArray(subs) || !subs.length) return { ok: false, cues: [] };

      const chosen =
        subs.find((s) => /^zh(-CN|-Hans)?$/i.test(s.lan || "")) ||
        subs.find((s) => /zh/i.test(s.lan || "")) ||
        subs[0];
      let subUrl = chosen?.subtitle_url || "";
      if (!subUrl) return { ok: false, cues: [] };
      if (subUrl.startsWith("//")) subUrl = "https:" + subUrl;

      const sResp = await fetch(subUrl);
      if (!sResp.ok) return { ok: false, cues: [] };
      const sData = await sResp.json().catch(() => null);
      const body = Array.isArray(sData?.body) ? sData.body : [];
      const cues = body
        .map((row) => ({
          start_sec: Math.round((Number(row.from) || 0) * 100) / 100,
          end_sec: Math.round((Number(row.to) || (Number(row.from) || 0) + 3) * 100) / 100,
          zh: String(row.content || "").trim(),
          pinyin: "",
          pt: "",
        }))
        .filter((c) => c.zh);
      return {
        ok: cues.length > 0,
        title: viewData?.data?.title || "",
        lang: chosen?.lan_doc || chosen?.lan || "zh",
        cues,
      };
    }
    case "FETCH_AUDIO": {
      const audioPath = msg.path || "";
      let fetchURL = "";
      if (audioPath.startsWith("/media/")) {
        fetchURL = `${settings.apiBaseUrl}${audioPath}`;
      } else if (audioPath.startsWith("/cloud-media/")) {
        if (!settings.supabaseUrl) {
          throw new Error("Configure SUPABASE_URL para tocar áudio da nuvem");
        }
        const key = audioPath.slice("/cloud-media/".length);
        const encoded = key.split("/").map((seg) => encodeURIComponent(seg)).join("/");
        fetchURL = `${settings.supabaseUrl}/storage/v1/object/public/${encodeURIComponent(settings.supabaseAudioBucket || "mandarim-audio")}/${encoded}`;
      } else if (audioPath.startsWith("https://")) {
        fetchURL = audioPath;
      } else {
        throw new Error("Caminho de áudio inválido");
      }

      const cached = lruGet(audioCache, fetchURL);
      if (cached) {
        return { ok: true, dataUrl: cached };
      }
      const resp = await fetch(fetchURL);
      if (!resp.ok) {
        throw new Error(`Áudio não encontrado (${resp.status})`);
      }
      const buf = await resp.arrayBuffer();
      const dataUrl = `data:audio/mpeg;base64,${arrayBufferToBase64(buf)}`;
      lruSet(audioCache, fetchURL, dataUrl, MAX_AUDIO_CACHE);
      return { ok: true, dataUrl };
    }
    default:
      return { ok: false, error: `Mensagem desconhecida: ${msg?.type}` };
  }
}

chrome.runtime.onMessage.addListener((msg, sender, sendResponse) => {
  handleMessage(msg, sender)
    .then((res) => sendResponse(res))
    .catch((err) => sendResponse({ ok: false, error: err?.message || String(err) }));
  return true;
});

chrome.commands.onCommand.addListener(async (command) => {
  if (command === "toggle-reader") {
    const cur = await getSettings();
    await saveSettings({ enabled: !cur.enabled });
  }
});
