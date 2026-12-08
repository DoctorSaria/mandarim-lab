import { AUDIO_CACHE, getConfig, getSession, saveSession } from "./config.js";
import {
  idbClearPendingMines,
  idbClearPendingReviews,
  idbGetAll,
  idbReplaceCards,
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
  saveSession(next);
  return next;
}

export async function callSupabaseRPC(fnName, params = {}) {
  const cfg = getConfig();
  const sess = await ensureValidSession();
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
    throw new Error(data?.message || data?.error || `Erro RPC ${fnName} (HTTP ${resp.status})`);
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
  const pending = await idbGetAll("pending_reviews");
  if (pending.length === 0) return 0;
  await callSupabaseRPC("sync_mobile_reviews", { p_reviews: pending });
  await idbClearPendingReviews(pending.map((p) => p.log_id));
  await idbSetMeta("last_sync_at", new Date().toISOString());
  return pending.length;
}

export async function syncPendingMines() {
  const mines = await idbGetAll("pending_mines");
  if (mines.length === 0) return 0;
  const doneIds = [];
  for (const m of mines) {
    if (m.kind === "hanzi") {
      await mineHanziOnline(m.literal, m.sentence || "");
      doneIds.push(m.id);
    } else if (m.kind === "vocab") {
      await mineVocabOnline(m.payload || {});
      doneIds.push(m.id);
    }
  }
  if (doneIds.length > 0) {
    await idbClearPendingMines(doneIds);
  }
  return doneIds.length;
}

export async function downloadOfflineBundle({
  currentCards,
  currentSettings,
  includeAudio = true,
  onProgress = () => {},
}) {
  if (!navigator.onLine) {
    throw new Error("Sem conexão com a internet no momento.");
  }
  onProgress("Baixando cards, sósias e frases do Supabase...", 10);
  const bundle = await callSupabaseRPC("get_mobile_offline_bundle", { p_limit: 150 });
  const nextSettings = bundle.settings || currentSettings;
  const nextHSK = Array.isArray(bundle.hsk) ? bundle.hsk : [];
  await idbSetMeta("settings", nextSettings);
  await idbSetMeta("hsk_progress", nextHSK);
  await idbSetMeta("last_sync_at", new Date().toISOString());

  const pending = await idbGetAll("pending_reviews");
  const pendingSet = new Set(pending.map((p) => p.card_id));
  const existingById = new Map(currentCards.map((c) => [c.Card.ID, c]));

  const nextCards = (bundle.cards || []).map((sc) => {
    if (pendingSet.has(sc.Card.ID) && existingById.has(sc.Card.ID)) {
      return existingById.get(sc.Card.ID);
    }
    return sc;
  });
  await idbReplaceCards(nextCards);

  const audioKeys = Array.isArray(bundle.audio_keys) ? bundle.audio_keys : [];
  if (includeAudio && audioKeys.length > 0 && "caches" in window) {
    const cache = await caches.open(AUDIO_CACHE);
    let done = 0;
    for (const key of audioKeys) {
      done++;
      const pct = Math.round((done * 100) / audioKeys.length);
      onProgress(`Cacheando áudios no celular (${done}/${audioKeys.length})...`, pct);
      const aUrl = storageAudioURL(key);
      if (!aUrl) continue;
      try {
        const hit = await cache.match(aUrl);
        if (!hit) {
          const r = await fetch(aUrl);
          if (r && r.ok) await cache.put(aUrl, r);
        }
      } catch {
        // Ignore individual missing audio files in Storage bucket
      }
    }
  }

  return { settings: nextSettings, hskProgress: nextHSK, cards: nextCards };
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
