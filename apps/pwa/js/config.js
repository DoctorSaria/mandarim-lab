export const AUDIO_CACHE = "mlab-audio-v1";
export const LS_CFG_KEY = "mlab_pwa_cfg_v1";
export const LS_SESSION_KEY = "mlab_pwa_session_v1";

export const POS_LABELS = {
  "名": "Substantivo",
  "动": "Verbo",
  "形": "Adjetivo",
  "副": "Advérbio",
  "代": "Pronome",
  "数": "Numeral",
  "量": "Classificador",
  "介": "Preposição",
  "连": "Conjunção",
  "助": "Partícula",
  "叹": "Interjeição",
  "拟声": "Onomatopeia",
  "前缀": "Prefixo",
  "后缀": "Sufixo",
  "专": "Nome Próprio",
  "成": "Expressão (Chengyu)",
  "短语": "Locução",
  "趋": "Direcional",
  "能愿": "Verbo Modal",
  "方": "Locativo",
  "时": "Temporal",
  "语素": "Morfema",
};

export const $ = (id) => document.getElementById(id);

let cfg = { supabaseUrl: "", supabaseAnonKey: "", audioBucket: "mandarim-audio" };
let session = null; // { access_token, refresh_token, expires_at, email, user_id }

export function getConfig() {
  return cfg;
}

export function getSession() {
  return session;
}

export function decodeBase64UTF8(b64) {
  const norm = b64.replace(/-/g, "+").replace(/_/g, "/");
  const pad = norm.length % 4 === 0 ? "" : "=".repeat(4 - (norm.length % 4));
  const bin = atob(norm + pad);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return new TextDecoder().decode(bytes);
}

export function loadConfig() {
  const baked = window.__MLAB_CONFIG__ || {};
  let stored = {};
  try {
    stored = JSON.parse(localStorage.getItem(LS_CFG_KEY) || "{}");
  } catch {
    stored = {};
  }

  cfg = {
    supabaseUrl: (baked.supabaseUrl || stored.supabaseUrl || "").trim().replace(/\/+$/, ""),
    supabaseAnonKey: (baked.supabaseAnonKey || stored.supabaseAnonKey || "").trim(),
    audioBucket: (baked.audioBucket || stored.audioBucket || "mandarim-audio").trim() || "mandarim-audio",
  };

  if (location.hash && location.hash.startsWith("#setup=")) {
    try {
      const raw = decodeURIComponent(location.hash.slice("#setup=".length));
      const parsed = JSON.parse(decodeBase64UTF8(raw));
      if (parsed.supabaseUrl) cfg.supabaseUrl = String(parsed.supabaseUrl).trim().replace(/\/+$/, "");
      if (parsed.supabaseAnonKey) cfg.supabaseAnonKey = String(parsed.supabaseAnonKey).trim();
      if (parsed.audioBucket) cfg.audioBucket = String(parsed.audioBucket).trim();
      localStorage.setItem(LS_CFG_KEY, JSON.stringify(cfg));
      if (parsed.email && $("inp-email")) {
        $("inp-email").value = String(parsed.email).trim();
      }
      history.replaceState(null, "", location.pathname + location.search);
    } catch {
      // Ignore malformed setup fragment
    }
  }

  if ($("inp-sb-url")) $("inp-sb-url").value = cfg.supabaseUrl;
  if ($("inp-sb-key")) $("inp-sb-key").value = cfg.supabaseAnonKey;
  if ($("inp-sb-bucket")) $("inp-sb-bucket").value = cfg.audioBucket;
  if ($("cfg-url-display")) $("cfg-url-display").textContent = cfg.supabaseUrl || "(não configurado)";
  return cfg;
}

export function saveConfig(next) {
  cfg = {
    supabaseUrl: (next.supabaseUrl || "").trim().replace(/\/+$/, ""),
    supabaseAnonKey: (next.supabaseAnonKey || "").trim(),
    audioBucket: (next.audioBucket || "mandarim-audio").trim() || "mandarim-audio",
  };
  localStorage.setItem(LS_CFG_KEY, JSON.stringify(cfg));
  if ($("cfg-url-display")) $("cfg-url-display").textContent = cfg.supabaseUrl || "(não configurado)";
  return cfg;
}

export function consumeAuthRecoveryHash() {
  if (!location.hash || location.hash.startsWith("#setup=")) return null;
  const raw = location.hash.slice(1);
  if (!raw.includes("type=recovery") && !raw.includes("error_description=") && !raw.includes("error=")) {
    return null;
  }
  const params = new URLSearchParams(raw);
  const type = params.get("type") || "";
  const accessToken = params.get("access_token") || "";
  const errorDesc = params.get("error_description") || params.get("error") || "";
  if (type !== "recovery" && !errorDesc) return null;
  history.replaceState(null, "", location.pathname + location.search);
  return {
    type,
    accessToken,
    error: errorDesc ? decodeURIComponent(errorDesc.replace(/\+/g, " ")) : "",
  };
}

export function loadSession() {
  try {
    const s = JSON.parse(localStorage.getItem(LS_SESSION_KEY) || "null");
    if (s && s.access_token) session = s;
  } catch {
    session = null;
  }
  return session;
}

export function saveSession(next) {
  session = next;
  if (next) {
    localStorage.setItem(LS_SESSION_KEY, JSON.stringify(next));
  } else {
    localStorage.removeItem(LS_SESSION_KEY);
  }
  return session;
}

export function escapeHTML(str) {
  return String(str || "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

export function makeUUID() {
  if (crypto && typeof crypto.randomUUID === "function") return crypto.randomUUID();
  return "xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx".replace(/[xy]/g, (c) => {
    const r = (Math.random() * 16) | 0;
    const v = c === "x" ? r : (r & 0x3) | 0x8;
    return v.toString(16);
  });
}
