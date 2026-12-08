const DEFAULT_SETTINGS = {
  apiBaseUrl: "http://localhost:8080",
  enabled: true,
  requireShift: false,
  showZhuyin: false,
  xrayMode: "grammar", // "grammar" | "srs" | "off"
  xraySpacing: true,
  legendCollapsed: false,
};

const analyzeCache = new Map();
const MAX_ANALYZE_CACHE = 250;

const examplesCache = new Map();
const MAX_EXAMPLES_CACHE = 180;

const audioCache = new Map();
const MAX_AUDIO_CACHE = 120;

const translateCache = new Map();
const MAX_TRANSLATE_CACHE = 120;

let knownMapCache = null;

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
  knownMapCache = null;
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
  return merged;
}

async function saveSettings(partial) {
  const current = await getSettings();
  const next = { ...current, ...partial };
  if (typeof next.apiBaseUrl === "string") {
    next.apiBaseUrl = next.apiBaseUrl.trim().replace(/\/+$/, "") || DEFAULT_SETTINGS.apiBaseUrl;
  }
  if (current.apiBaseUrl !== next.apiBaseUrl) {
    clearUserCaches();
    audioCache.clear();
  }
  await chrome.storage.local.set(next);
  await broadcastSettings(next);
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

async function handleMessage(msg) {
  switch (msg?.type) {
    case "GET_SETTINGS": {
      return { ok: true, settings: await getSettings() };
    }
    case "UPDATE_SETTINGS": {
      const updated = await saveSettings(msg.settings || {});
      return { ok: true, settings: updated };
    }
    case "CHECK_HEALTH": {
      const data = await apiFetchJSON("/api/v1/health", { method: "GET" });
      return { ok: true, data };
    }
    case "ANALYZE": {
      const text = msg.text || "";
      const cursor = Number.isInteger(msg.cursor) ? msg.cursor : 0;
      const cacheKey = `${cursor}|${text}`;
      const cached = lruGet(analyzeCache, cacheKey);
      if (cached) {
        return { ok: true, data: cached };
      }
      const data = await apiFetchJSON("/api/v1/analyze", {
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
      const cached = lruGet(examplesCache, text);
      if (cached) {
        return { ok: true, data: cached };
      }
      const data = await apiFetchJSON(`/api/v1/examples?text=${encodeURIComponent(text)}&limit=2`, {
        method: "GET",
      });
      lruSet(examplesCache, text, data, MAX_EXAMPLES_CACHE);
      return { ok: true, data };
    }
    case "HANZI_DETAIL": {
      const ch = msg.char || "";
      const data = await apiFetchJSON(`/api/v1/hanzi/${encodeURIComponent(ch)}`, { method: "GET" });
      return { ok: true, data };
    }
    case "GET_KNOWN_MAP": {
      if (!msg.force && knownMapCache) {
        return { ok: true, data: knownMapCache };
      }
      const data = await apiFetchJSON("/api/v1/user/known-map", { method: "GET" });
      knownMapCache = data;
      return { ok: true, data };
    }
    case "MINE_HANZI": {
      const data = await apiFetchJSON("/api/v1/cards/mine-hanzi", {
        method: "POST",
        body: JSON.stringify(msg.payload || {}),
      });
      clearUserCaches();
      return { ok: true, data };
    }
    case "MINE_VOCAB": {
      const data = await apiFetchJSON("/api/v1/cards/mine-vocab", {
        method: "POST",
        body: JSON.stringify(msg.payload || {}),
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
      const data = await apiFetchJSON("/api/v1/translate", {
        method: "POST",
        body: JSON.stringify({ text, from_lang: fromLang, to_lang: toLang }),
      });
      lruSet(translateCache, cacheKey, data, MAX_TRANSLATE_CACHE);
      return { ok: true, data };
    }
    case "FETCH_AUDIO": {
      const audioPath = msg.path || "";
      if (!audioPath.startsWith("/media/")) {
        throw new Error("Caminho de áudio inválido");
      }
      const cached = lruGet(audioCache, audioPath);
      if (cached) {
        return { ok: true, dataUrl: cached };
      }
      const settings = await getSettings();
      const resp = await fetch(`${settings.apiBaseUrl}${audioPath}`);
      if (!resp.ok) {
        throw new Error(`Áudio não encontrado (${resp.status})`);
      }
      const buf = await resp.arrayBuffer();
      const dataUrl = `data:audio/mpeg;base64,${arrayBufferToBase64(buf)}`;
      lruSet(audioCache, audioPath, dataUrl, MAX_AUDIO_CACHE);
      return { ok: true, dataUrl };
    }
    default:
      return { ok: false, error: `Mensagem desconhecida: ${msg?.type}` };
  }
}

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  handleMessage(msg)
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
