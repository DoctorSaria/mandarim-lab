const DB_NAME = "mandarim-lab-pwa-v1";
const DB_VERSION = 5;

let idb = null;

export function openIDB() {
  if (idb) return Promise.resolve(idb);
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, DB_VERSION);
    req.onupgradeneeded = () => {
      const db = req.result;
      if (!db.objectStoreNames.contains("meta")) db.createObjectStore("meta", { keyPath: "key" });
      if (!db.objectStoreNames.contains("cards")) db.createObjectStore("cards", { keyPath: "id" });
      if (!db.objectStoreNames.contains("pending_reviews")) {
        db.createObjectStore("pending_reviews", { keyPath: "log_id" });
      }
      if (!db.objectStoreNames.contains("dict_hanzi")) db.createObjectStore("dict_hanzi", { keyPath: "literal" });
      if (!db.objectStoreNames.contains("dict_vocab")) db.createObjectStore("dict_vocab", { keyPath: "key" });
      if (!db.objectStoreNames.contains("radicals")) db.createObjectStore("radicals", { keyPath: "radical" });
      if (!db.objectStoreNames.contains("confusables")) db.createObjectStore("confusables", { keyPath: "key" });
      if (!db.objectStoreNames.contains("game_sentences")) db.createObjectStore("game_sentences", { keyPath: "tatoeba_id" });
      if (!db.objectStoreNames.contains("pending_mines")) db.createObjectStore("pending_mines", { keyPath: "id" });
      if (!db.objectStoreNames.contains("learning_items")) {
        const items = db.createObjectStore("learning_items", { keyPath: ["user_id", "kind", "item_id"] });
        items.createIndex("by_user", "user_id");
      }
      if (!db.objectStoreNames.contains("daily_reviews")) db.createObjectStore("daily_reviews", { keyPath: "log_id" });
      if (!db.objectStoreNames.contains("charai_personas")) {
        db.createObjectStore("charai_personas", { keyPath: "id" });
      }
      if (!db.objectStoreNames.contains("charai_threads")) {
        db.createObjectStore("charai_threads", { keyPath: "id" });
      }
      if (!db.objectStoreNames.contains("charai_messages")) {
        const msgs = db.createObjectStore("charai_messages", { keyPath: "id" });
        msgs.createIndex("by_thread", "thread_id");
      }
      if (!db.objectStoreNames.contains("tutor_threads")) {
        db.createObjectStore("tutor_threads", { keyPath: "id" });
      }
      if (!db.objectStoreNames.contains("tutor_messages")) {
        const tmsgs = db.createObjectStore("tutor_messages", { keyPath: "id" });
        tmsgs.createIndex("by_thread", "thread_id");
      }
      if (!db.objectStoreNames.contains("user_word_examples")) {
        const wex = db.createObjectStore("user_word_examples", { keyPath: "id" });
        wex.createIndex("by_word", "target_word");
      }
    };
    req.onsuccess = () => {
      idb = req.result;
      resolve(idb);
    };
    req.onerror = () => reject(req.error);
  });
}

export async function idbGetAll(storeName) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(storeName, "readonly");
    const req = tx.objectStore(storeName).getAll();
    req.onsuccess = () => resolve(req.result || []);
    req.onerror = () => reject(req.error);
  });
}

export async function idbGet(storeName, key) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(storeName, "readonly");
    const req = tx.objectStore(storeName).get(key);
    req.onsuccess = () => resolve(req.result || null);
    req.onerror = () => reject(req.error);
  });
}

export async function idbGetMeta(key) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("meta", "readonly");
    const req = tx.objectStore("meta").get(key);
    req.onsuccess = () => resolve(req.result ? req.result.value : null);
    req.onerror = () => reject(req.error);
  });
}

export async function writeTransaction(storeNames, write) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(storeNames, "readwrite");
    let writeError;
    tx.oncomplete = () => resolve();
    tx.onabort = () => reject(writeError || tx.error || new Error("Gravação offline cancelada."));
    // Runs writes in the initial task or in an IndexedDB success handler.
    const run = (operation) => {
      try {
        operation();
      } catch (err) {
        writeError = err;
        tx.abort();
      }
    };
    run(() => write(tx, run));
  });
}

export function idbSetMeta(key, value) {
  return writeTransaction("meta", (tx) => tx.objectStore("meta").put({ key, value }));
}

function replaceRecords(store, items) {
  store.clear();
  for (const item of items || []) {
    if (item) store.put(item);
  }
}

export function idbReplaceStore(storeName, items) {
  return writeTransaction(storeName, (tx) => replaceRecords(tx.objectStore(storeName), items));
}

export async function idbSaveStudyBundle({ cards, settings, hskProgress, studyState, userID }) {
  let savedCards;
  await writeTransaction(["cards", "pending_reviews", "meta"], (tx, run) => {
    const cardStore = tx.objectStore("cards");
    const pending = tx.objectStore("pending_reviews").getAll();
    pending.onsuccess = () => run(() => {
      const pendingIDs = new Set(pending.result.map((review) => review.card_id));
      const draft = tx.objectStore("meta").get(`study_draft_${userID}`);
      const existing = cardStore.getAll();
      existing.onsuccess = () => run(() => {
        const byID = new Map(cards.filter((sc) => sc?.Card?.ID).map((sc) => [sc.Card.ID, sc]));
        const otherAccounts = [];
        // The cloud bundle has a size limit and can omit cards reviewed offline.
        for (const { id, data } of existing.result) {
          if (userID && data.Card.UserID && data.Card.UserID !== userID) {
            otherAccounts.push({ id, data });
          } else if (pendingIDs.has(id) || (draft.result?.value?.card.ID === id && !byID.has(id))) {
            byID.set(id, data);
          }
        }
        savedCards = Array.from(byID.values());
        replaceRecords(cardStore, [...otherAccounts, ...savedCards.map((sc) => ({ id: sc.Card.ID, data: sc }))]);
        const meta = tx.objectStore("meta");
        meta.put({ key: "settings", value: settings });
        meta.put({ key: "hsk_progress", value: hskProgress });
        if (studyState && userID) meta.put({ key: `study_state_${userID}`, value: studyState });
        meta.put({ key: "last_sync_at", value: new Date().toISOString() });
      });
    });
  });
  return savedCards;
}

export function idbAddCardConfusable(cardID, confusable) {
  return writeTransaction("cards", (tx, run) => {
    const store = tx.objectStore("cards");
    const req = store.get(cardID);
    req.onsuccess = () => run(() => {
      const row = req.result;
      if (row) {
        row.data.Confusables = [confusable, ...(row.data.Confusables || [])];
        store.put(row);
      }
    });
  });
}

export function idbStageStudyReview(draft) {
  return writeTransaction("meta", (tx, run) => {
    const meta = tx.objectStore("meta");
    const key = `study_draft_${draft.item.user_id}`;
    const request = meta.get(key);
    request.onsuccess = () => run(() => {
      if (request.result?.value) throw new Error("Já há uma nota provisória em outra janela.");
      meta.put({ key, value: draft });
    });
  });
}

export async function idbFinishStudyReview({ previousCard, card, item }, undo = false) {
  let result = "missing";
  await writeTransaction(["cards", "pending_reviews", "daily_reviews", "meta"], (tx, run) => {
    const meta = tx.objectStore("meta");
    const key = `study_draft_${item.user_id}`;
    const draft = meta.get(key);
    const store = tx.objectStore("cards");
    const req = store.get(card.ID);
    req.onsuccess = () => run(() => {
      if (draft.result?.value?.item.log_id !== item.log_id) return;
      meta.delete(key);
      if (undo) {
        result = "undone";
        return;
      }
      const row = req.result;
      if (!row || row.data.Card.UpdatedAt !== previousCard.UpdatedAt || row.data.Card.LastReviewAt !== previousCard.LastReviewAt ||
          row.data.Card.IsSuspended || row.data.Card.IsBuried) {
        result = "changed";
        return;
      }
      row.data.Card = card;
      store.put(row);
      tx.objectStore("pending_reviews").add(item);
      tx.objectStore("daily_reviews").add({
        log_id: item.log_id, user_id: item.user_id, reviewed_at: item.reviewed_at,
        card_id: card.ID, subject_type: card.SubjectType, state_before: item.state_before, facet: card.Facet,
      });
      result = "saved";
    });
  });
  return result;
}

export async function idbRecentReviews(userID, cards) {
  const [local, pending] = await Promise.all([idbGetAll("daily_reviews"), idbGetAll("pending_reviews")]);
  const since = new Date(Date.now() - 86400000).toISOString().slice(0, 10);
  const recent = new Map();
  const oldIDs = [];
  for (const review of local) {
    if (!review.reviewed_at || review.reviewed_at.slice(0, 10) < since) oldIDs.push(review.log_id);
    else if (review.user_id === userID) recent.set(review.log_id, review);
  }
  if (oldIDs.length > 0) {
    await writeTransaction("daily_reviews", (tx) => {
      const store = tx.objectStore("daily_reviews");
      for (const id of oldIDs) store.delete(id);
    });
  }
  const owned = new Map(cards
    .filter(({ Card }) => !Card.UserID || Card.UserID === userID)
    .map(({ Card }) => [Card.ID, Card]));
  for (const review of pending) {
    const card = owned.get(review.card_id);
    if (review.user_id === userID || (!review.user_id && card)) {
      const item = recent.get(review.log_id) || review;
      recent.set(review.log_id, {
        ...item, subject_type: item.subject_type || card?.SubjectType, facet: item.facet || review.facet || card?.Facet,
      });
    }
  }
  return Array.from(recent.values());
}

export function idbClearPendingReviews(logIDs) {
  return writeTransaction("pending_reviews", (tx) => {
    const st = tx.objectStore("pending_reviews");
    for (const id of logIDs) st.delete(id);
  });
}

export function idbAddPendingMine(item) {
  return writeTransaction("pending_mines", (tx) => tx.objectStore("pending_mines").put(item));
}

export function idbClearPendingMine(id) {
  return writeTransaction("pending_mines", (tx) => tx.objectStore("pending_mines").delete(id));
}

export function idbPut(storeName, value) {
  return writeTransaction(storeName, (tx) => tx.objectStore(storeName).put(value));
}

export function idbDelete(storeName, key) {
  return writeTransaction(storeName, (tx) => tx.objectStore(storeName).delete(key));
}

export async function idbGetAllByIndex(storeName, indexName, query) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(storeName, "readonly");
    const req = tx.objectStore(storeName).index(indexName).getAll(query);
    req.onsuccess = () => resolve(req.result || []);
    req.onerror = () => reject(req.error);
  });
}
