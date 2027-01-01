import { AUDIO_CACHE, getConfig, getSession, saveSession } from "./config.js";
import {
  idbClearPendingMine,
  idbClearPendingReviews,
  idbGetAll,
  idbGetMeta,
  idbReplaceStore,
  idbSetMeta,
} from "./idb.js";

export async function signInPassword(email, password) {
  const cfg = getConfig();
  if (!cfg.supabaseUrl || !cfg.supabaseAnonKey) {
    throw new Error("Configure SUPABASE_URL e SUPABASE_ANON_KEY nas configurações abaixo.");
  }
  const resp = await fetch(`${cfg.supabaseUrl}/auth/v1/token?grant_type=password`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      apikey: cfg.supabaseAnonKey,
    },
    body: JSON.stringify({ email, password }),
  });
  const data = await resp.json().catch(() => ({}));
  if (!resp.ok || !data.access_token) {
    throw new Error(data.error_description || data.msg || data.error || `HTTP ${resp.status}`);
  }
  const sess = {
    access_token: data.access_token,
    refresh_token: data.refresh_token,
    expires_at: Date.now() + (Number(data.expires_in || 3600) * 1000),
    email: data.user?.email || email,
    user_id: data.user?.id || "",
  };
  saveSession(sess);
  return sess;
}

export async function signOutSession(scope = "local") {
  const cfg = getConfig();
  const sess = getSession();
  const normalizedScope = scope === "global" ? "global" : "local";
  let remoteErr = null;
  if (navigator.onLine && cfg.supabaseUrl && cfg.supabaseAnonKey && sess?.access_token) {
    try {
      const resp = await fetch(`${cfg.supabaseUrl}/auth/v1/logout?scope=${normalizedScope}`, {
        method: "POST",
        headers: {
          apikey: cfg.supabaseAnonKey,
          Authorization: `Bearer ${sess.access_token}`,
        },
      });
      if (!resp.ok && resp.status !== 401 && resp.status !== 403 && resp.status !== 404) {
        const data = await resp.json().catch(() => ({}));
        remoteErr = new Error(data.error_description || data.msg || data.error || `HTTP ${resp.status}`);
      }
    } catch (err) {
      remoteErr = err;
    }
  }
  saveSession(null);
  return { remoteRevoked: !remoteErr, error: remoteErr };
}

export async function requestPasswordReset(email) {
  const cfg = getConfig();
  if (!cfg.supabaseUrl || !cfg.supabaseAnonKey) {
    throw new Error("Configure SUPABASE_URL e SUPABASE_ANON_KEY nas configurações abaixo.");
  }
  const cleanEmail = String(email || "").trim();
  if (!cleanEmail) {
    throw new Error("Informe o e-mail da sua conta.");
  }
  const redirectTo = `${location.origin}${location.pathname}`;
  const resp = await fetch(
    `${cfg.supabaseUrl}/auth/v1/recover?redirect_to=${encodeURIComponent(redirectTo)}`,
    {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        apikey: cfg.supabaseAnonKey,
      },
      body: JSON.stringify({ email: cleanEmail }),
    }
  );
  if (!resp.ok) {
    const data = await resp.json().catch(() => ({}));
    throw new Error(data.error_description || data.msg || data.error || `HTTP ${resp.status}`);
  }
  return true;
}

export async function updatePasswordWithToken(accessToken, newPassword) {
  const cfg = getConfig();
  if (!cfg.supabaseUrl || !cfg.supabaseAnonKey) {
    throw new Error("Configure SUPABASE_URL e SUPABASE_ANON_KEY antes de redefinir a senha.");
  }
  if (!accessToken) {
    throw new Error("Link de recuperação inválido ou expirado. Solicite um novo link.");
  }
  const resp = await fetch(`${cfg.supabaseUrl}/auth/v1/user`, {
    method: "PUT",
    headers: {
      "Content-Type": "application/json",
      apikey: cfg.supabaseAnonKey,
      Authorization: `Bearer ${accessToken}`,
    },
    body: JSON.stringify({ password: newPassword }),
  });
  const data = await resp.json().catch(() => ({}));
  if (!resp.ok) {
    throw new Error(data.error_description || data.msg || data.error || `HTTP ${resp.status}`);
  }
  return data;
}

export async function ensureValidSession() {
  const cfg = getConfig();
  const session = getSession();
  if (!session || !session.access_token) {
    throw new Error("Faça login primeiro.");
  }
  if (!navigator.onLine) {
    return session;
  }
  if (Date.now() < (session.expires_at || 0) - 60000) {
    return session;
  }
  if (!session.refresh_token) {
    return session;
  }
  const resp = await fetch(`${cfg.supabaseUrl}/auth/v1/token?grant_type=refresh_token`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      apikey: cfg.supabaseAnonKey,
    },
    body: JSON.stringify({ refresh_token: session.refresh_token }),
  });
  const data = await resp.json().catch(() => ({}));
  if (!resp.ok || !data.access_token) {
    if (resp.status === 400 || resp.status === 401) {
      throw new Error("Sessão expirada. Entre novamente na aba Sync ou faça login de novo.");
    }
    throw new Error(data.error_description || `Erro ao renovar sessão (${resp.status})`);
  }
  const next = {
    access_token: data.access_token,
    refresh_token: data.refresh_token || session.refresh_token,
    expires_at: Date.now() + (Number(data.expires_in || 3600) * 1000),
    email: data.user?.email || session.email,
    user_id: data.user?.id || session.user_id,
  };
  if (getSession() !== session) throw new Error("A sessão mudou durante a renovação.");
  saveSession(next);
  return next;
}

export async function callSupabaseRPC(fnName, params = {}, expectedUser = "") {
  const cfg = getConfig();
  const sess = await ensureValidSession();
  if (expectedUser && (sess.user_id !== expectedUser || getSession()?.user_id !== expectedUser)) {
    throw new Error("A conta mudou durante a sincronização.");
  }
  const resp = await fetch(`${cfg.supabaseUrl}/rest/v1/rpc/${fnName}`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      apikey: cfg.supabaseAnonKey,
      Authorization: `Bearer ${sess.access_token}`,
    },
    body: JSON.stringify(params),
  });
  const data = await resp.json().catch(() => null);
  if (!resp.ok) {
    const err = new Error(data?.message || data?.error || `Erro RPC ${fnName} (HTTP ${resp.status})`);
    err.code = data?.code;
    throw err;
  }
  return data;
}

export function storageAudioURL(storageKey) {
  const cfg = getConfig();
  if (!storageKey || !cfg.supabaseUrl || !cfg.audioBucket) return "";
  const encoded = storageKey
    .split("/")
    .map((seg) => encodeURIComponent(seg))
    .join("/");
  return `${cfg.supabaseUrl}/storage/v1/object/public/${encodeURIComponent(cfg.audioBucket)}/${encoded}`;
}

export async function syncPendingReviews() {
  const user = getSession()?.user_id;
  const pending = (await idbGetAll("pending_reviews")).filter((p) => !p.user_id || p.user_id === user);
  if (pending.length === 0) return 0;
  await callSupabaseRPC("sync_mobile_reviews", { p_reviews: pending }, user);
  await idbClearPendingReviews(pending.map((p) => p.log_id));
  await idbSetMeta("last_sync_at", new Date().toISOString());
  return pending.length;
}

export async function syncPendingMines() {
  const mines = await idbGetAll("pending_mines");
  let count = 0;
  for (const m of mines) {
    if (m.kind === "hanzi") {
      await mineHanziOnline(m.literal, m.sentence || "");
    } else if (m.kind === "vocab") {
      await mineVocabOnline(m.payload || {});
    } else {
      continue;
    }
    await idbClearPendingMine(m.id);
    count++;
  }
  return count;
}

export async function fetchOfflineBundle() {
  if (!navigator.onLine) {
    throw new Error("Sem conexão com a internet no momento.");
  }
  return callSupabaseRPC("get_mobile_offline_bundle", { p_limit: 150 });
}

export async function cacheOfflineAudio(audioKeys, onProgress) {
  if (!Array.isArray(audioKeys) || audioKeys.length === 0 || !("caches" in window)) return;
  const cache = await caches.open(AUDIO_CACHE);
  for (const [index, key] of audioKeys.entries()) {
    const done = index + 1;
    const pct = Math.round((done * 100) / audioKeys.length);
    onProgress(`Cacheando áudios no celular (${done}/${audioKeys.length})...`, pct);
    const aUrl = storageAudioURL(key);
    if (!aUrl) continue;
    try {
      const hit = await cache.match(aUrl);
      if (!hit || hit.type === "opaque") {
        const r = await fetch(aUrl);
        if (r.ok) await cache.put(aUrl, r);
      }
    } catch {
      // Individual audio failures leave the app free to use speech synthesis.
    }
  }
}

export async function downloadOfflineDictionaryPack({ hskMax = 3, onProgress = () => {} } = {}) {
  if (!navigator.onLine) {
    throw new Error("Conecte-se à internet para baixar o dicionário e jogos offline.");
  }
  onProgress(`Baixando Dicionário HSK 1–${hskMax === 7 ? "9" : hskMax}, SVG e Jogos...`, 25);
  const limit = hskMax >= 6 ? 3200 : 1400;
  const pack = await callSupabaseRPC("get_mobile_offline_dictionary_pack", {
    p_hsk_max: hskMax,
    p_limit: limit,
  });

  const hanzi = Array.isArray(pack.hanzi) ? pack.hanzi : [];
  const vocab = Array.isArray(pack.vocab) ? pack.vocab : [];
  const radicals = Array.isArray(pack.radicals) ? pack.radicals : [];
  const confusables = Array.isArray(pack.confusables) ? pack.confusables : [];
  const sentences = Array.isArray(pack.sentences) ? pack.sentences : [];

  onProgress(`Gravando ${hanzi.length} Hanzi e ${vocab.length} palavras no aparelho...`, 75);
  await idbReplaceStore("dict_hanzi", hanzi);
  await idbReplaceStore("dict_vocab", vocab);
  await idbReplaceStore("radicals", radicals);
  await idbReplaceStore("confusables", confusables);
  await idbReplaceStore("game_sentences", sentences);

  const meta = {
    hskMax: pack.hsk_max || hskMax,
    hanziCount: hanzi.length,
    vocabCount: vocab.length,
    radicalsCount: radicals.length,
    sentencesCount: sentences.length,
    updatedAt: new Date().toISOString(),
  };
  await idbSetMeta("dict_pack_meta", meta);
  onProgress("Dicionário e Jogos prontos para uso offline!", 100);
  return meta;
}

export async function searchOnlineDictionary(query, limit = 25) {
  return callSupabaseRPC("search_mobile_dictionary", {
    p_query: query,
    p_limit: limit,
  });
}

export async function fetchOnlineHanziDetail(literal) {
  return callSupabaseRPC("get_mobile_hanzi_detail", { p_literal: literal });
}

export async function mineHanziOnline(literal, sentence = "") {
  return callSupabaseRPC("mine_mobile_hanzi", { p_literal: literal, p_sentence: sentence });
}

export async function mineVocabOnline(payload) {
  return callSupabaseRPC("mine_mobile_vocab", {
    p_simplified: payload.simplified || "",
    p_traditional: payload.traditional || "",
    p_pinyin: payload.pinyin || "",
    p_pos_tags: Array.isArray(payload.pos_tags) ? payload.pos_tags : [],
    p_meanings_en: Array.isArray(payload.meanings_en) ? payload.meanings_en : [],
    p_sentence: payload.sentence || "",
  });
}

export async function saveUserSettingsOnline(nextSettings) {
  const cfg = getConfig();
  const sess = await ensureValidSession();
  const body = {
    user_id: sess.user_id,
    daily_new_hanzi_limit: Math.max(0, Math.min(200, Number(nextSettings?.DailyNewHanziLimit ?? 10))),
    daily_new_vocab_limit: Math.max(0, Math.min(200, Number(nextSettings?.DailyNewVocabLimit ?? 15))),
    daily_review_limit: Math.max(10, Math.min(2000, Number(nextSettings?.DailyReviewLimit ?? 200))),
    desired_retention: Math.max(0.75, Math.min(0.97, Number(nextSettings?.DesiredRetention ?? 0.9))),
    hanzi_unlock_min_stability: Math.max(0, Math.min(365, Number(nextSettings?.HanziUnlockMinStab ?? 1))),
    enforce_hanzi_first_gate: nextSettings?.EnforceHanziFirstGate !== false,
    show_traditional: nextSettings?.ShowTraditional !== false,
    show_zhuyin: Boolean(nextSettings?.ShowZhuyin),
    updated_at: new Date().toISOString(),
  };
  const resp = await fetch(`${cfg.supabaseUrl}/rest/v1/user_settings`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      apikey: cfg.supabaseAnonKey,
      Authorization: `Bearer ${sess.access_token}`,
      Prefer: "resolution=merge-duplicates,return=representation",
    },
    body: JSON.stringify(body),
  });
  const data = await resp.json().catch(() => null);
  if (!resp.ok) {
    throw new Error(data?.message || data?.error || `Erro ao salvar configurações (HTTP ${resp.status})`);
  }
  return Array.isArray(data) ? data[0] : data;
}

export async function syncPendingSettings() {
  const user = getSession()?.user_id;
  const pending = await idbGetMeta("pending_settings");
  if (!pending?.settings || (pending.user_id && pending.user_id !== user)) {
    return false;
  }
  await saveUserSettingsOnline(pending.settings);
  await idbSetMeta("pending_settings", null);
  return true;
}
