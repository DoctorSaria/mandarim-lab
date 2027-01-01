import { getSession, makeUUID } from "./config.js";
import { openIDB, writeTransaction } from "./idb.js";
import { callSupabaseRPC } from "./supabase.js";

export const READER_TEXT = "reader_text";
export const CUSTOM_SENTENCE = "custom_sentence";
export const GRAMMAR_LESSON = "grammar_lesson";
export const GRAMMAR_PROGRESS = "grammar_progress";
export const MEDIA_TRACK = "media_track";
const GAME_PROGRESS = "game_progress";
const STORE = "learning_items";
const REPLICA_KEY = "learning_replica";

function learningItem(user, kind, id, data, previous = null, deleted = false) {
  const previousMs = Date.parse(previous?.updated_at || "") || 0;
  return {
    user_id: user, kind, item_id: id, data, deleted,
    revision: makeUUID(), updated_at: new Date(Math.max(Date.now(), previousMs + 1)).toISOString(),
    dirty: true,
  };
}

function compareVersion(a, b) {
  return Date.parse(a.updated_at) - Date.parse(b.updated_at)
    || Number(a.deleted) - Number(b.deleted)
    || (a.revision > b.revision ? 1 : a.revision < b.revision ? -1 : 0);
}

export function initLearningLibrary() {
  const user = getSession()?.user_id;
  if (!user) return Promise.resolve();
  return writeTransaction(["meta", STORE], (tx, run) => {
    const meta = tx.objectStore("meta");
    const req = meta.getAll();
    req.onsuccess = () => run(() => {
      const values = new Map(req.result.map(({ key, value }) => [key, value]));
      if (values.get(REPLICA_KEY)) return;
      const replica = makeUUID();
      const store = tx.objectStore(STORE);
      for (const text of values.get("pwa_reader_texts_v1") || []) {
        if (text.id && text.body) {
          store.put(learningItem(user, READER_TEXT, text.id, { title: text.title, content: text.body }));
        }
      }
      for (const sentence of values.get("pwa_custom_sentences_v1") || []) {
        if (sentence.id && sentence.chinese_text) {
          const item = learningItem(user, CUSTOM_SENTENCE, sentence.id, sentence);
          if (Number.isFinite(Date.parse(sentence.created_at))) item.updated_at = new Date(sentence.created_at).toISOString();
          store.put(item);
        }
      }
      const legacy = values.get("pwa_game_progress_v1");
      let computedXP = 0;
      for (const [oldKey, stats] of Object.entries(legacy?.history || {})) {
        const key = oldKey.replace(/^tatoeba:/, "tat:");
        const tier = stats.pass > 0 ? 1 : 0;
        const item = learningItem(user, GAME_PROGRESS, `${replica}/${key}`, {
          sentence_key: key, seen_count: stats.seen, pass_count: stats.pass,
          fail_count: stats.fail, mastery_tier: tier,
        });
        item.updated_at = new Date(stats.lastSeen || 0).toISOString();
        store.put(item);
        computedXP += stats.pass * 25 + tier * 15;
      }
      if (Number.isSafeInteger(legacy?.xp) && legacy.xp !== computedXP) {
        store.put(learningItem(user, GAME_PROGRESS, `${replica}/legacy:xp`, {
          sentence_key: "legacy:xp", seen_count: 0, pass_count: 0, fail_count: 0,
          mastery_tier: 0, xp_adjustment: legacy.xp - computedXP,
        }));
      }
      meta.put({ key: REPLICA_KEY, value: replica });
    });
  });
}

async function userLearningItems(user) {
  if (!user) return [];
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const req = db.transaction(STORE).objectStore(STORE).index("by_user").getAll(user);
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

export async function pendingLearningCount() {
  const items = await userLearningItems(getSession()?.user_id);
  return items.filter((item) => item.dirty).length;
}

export async function listLearningLibrary(kind) {
  const items = await userLearningItems(getSession()?.user_id);
  return items
    .filter((item) => item.kind === kind && !item.deleted)
    .sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at))
    .map((item) => ({ ...item.data, id: item.item_id }));
}

export function saveLearningLibraryItem(kind, id, data) {
  const user = getSession()?.user_id;
  if (!user) throw new Error("Entre na sua conta para gravar na biblioteca.");
  return writeTransaction(STORE, (tx, run) => {
    const store = tx.objectStore(STORE);
    const req = store.get([user, kind, id]);
    req.onsuccess = () => run(() => {
      const previous = req.result;
      if (previous?.deleted || (!previous && data === null)) {
        throw new Error("Este item já foi removido da biblioteca.");
      }
      store.put(learningItem(user, kind, id, data || {}, previous, data === null));
    });
  });
}

export function saveGameAttempt(sentenceKey, challenge, correct) {
  const user = getSession()?.user_id;
  if (!user) throw new Error("Entre na sua conta para salvar o progresso.");
  return writeTransaction(["meta", STORE], (tx, run) => {
    const replicaReq = tx.objectStore("meta").get(REPLICA_KEY);
    replicaReq.onsuccess = () => run(() => {
      const id = `${replicaReq.result.value}/${sentenceKey}`;
      const store = tx.objectStore(STORE);
      const previous = store.get([user, GAME_PROGRESS, id]);
      previous.onsuccess = () => run(() => {
        const old = previous.result?.data;
        const tier = !correct ? 0 : (challenge === "typing" || challenge === "cloze" ? 2 : 1);
        store.put(learningItem(user, GAME_PROGRESS, id, {
          sentence_key: sentenceKey,
          seen_count: (old?.seen_count || 0) + 1,
          pass_count: (old?.pass_count || 0) + Number(correct),
          fail_count: (old?.fail_count || 0) + Number(!correct),
          mastery_tier: Math.max(old?.mastery_tier || 0, tier),
        }, previous.result));
      });
    });
  });
}

export async function loadGameProgress() {
  const items = await userLearningItems(getSession()?.user_id);
  const history = Object.create(null);
  let xp = 0;
  for (const item of items) {
    if (item.kind !== GAME_PROGRESS || item.deleted) continue;
    const data = item.data;
    xp += Number(data.xp_adjustment || 0);
    if (!data.seen_count) continue;
    const stats = history[data.sentence_key] ||= { pass: 0, fail: 0, seen: 0, tier: 0, lastSeen: 0 };
    stats.pass += data.pass_count;
    stats.fail += data.fail_count;
    stats.seen += data.seen_count;
    stats.tier = Math.max(stats.tier, data.mastery_tier);
    stats.lastSeen = Math.max(stats.lastSeen, Date.parse(item.updated_at) || 0);
  }
  let mastered = 0;
  for (const stats of Object.values(history)) {
    if (stats.pass > 0) mastered++;
    xp += stats.pass * 25 + stats.tier * 15;
  }
  xp = Math.max(0, xp);
  return { xp, level: Math.floor(xp / 250) + 1, mastered, history };
}

async function mergeLearningItems(user, items) {
  return writeTransaction(STORE, (tx, run) => {
    const store = tx.objectStore(STORE);
    for (const item of items) {
      const req = store.get([user, item.kind, item.item_id]);
      req.onsuccess = () => run(() => {
        const local = req.result;
        if (!local || compareVersion(item, local) >= 0) {
          store.put({ ...item, user_id: user, dirty: false });
        }
      });
    }
  });
}

export async function syncLearningLibrary() {
  const user = getSession()?.user_id;
  if (!user) return;
  const pending = (await userLearningItems(user)).filter((item) => item.dirty);
  for (let i = 0; i < pending.length; i += 100) {
    const batch = pending.slice(i, i + 100).map(({ user_id, dirty, ...item }) => item);
    await callSupabaseRPC("sync_mobile_learning_items", { p_items: batch }, user);
    await mergeLearningItems(user, batch);
  }
  const remote = await callSupabaseRPC("get_mobile_learning_items", {}, user);
  if (!Array.isArray(remote)) throw new Error("O Supabase não retornou a biblioteca de estudo.");
  await mergeLearningItems(user, remote);
}
