const DB_NAME = "mandarim-lab-pwa-v1";
const DB_VERSION = 2;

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

export async function idbSetMeta(key, value) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("meta", "readwrite");
    tx.objectStore("meta").put({ key, value });
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
  });
}

export async function idbReplaceStore(storeName, items) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(storeName, "readwrite");
    const st = tx.objectStore(storeName);
    st.clear();
    for (const item of items || []) {
      if (item) st.put(item);
    }
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
  });
}

export async function idbReplaceCards(studyCards) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("cards", "readwrite");
    const st = tx.objectStore("cards");
    st.clear();
    for (const sc of studyCards) {
      if (sc?.Card?.ID) st.put({ id: sc.Card.ID, data: sc });
    }
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
  });
}

export async function idbPutCard(sc) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("cards", "readwrite");
    tx.objectStore("cards").put({ id: sc.Card.ID, data: sc });
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
  });
}

export async function idbAddPendingReview(item) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("pending_reviews", "readwrite");
    tx.objectStore("pending_reviews").put(item);
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
  });
}

export async function idbClearPendingReviews(logIDs) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("pending_reviews", "readwrite");
    const st = tx.objectStore("pending_reviews");
    for (const id of logIDs) st.delete(id);
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
  });
}

export async function idbAddPendingMine(item) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("pending_mines", "readwrite");
    tx.objectStore("pending_mines").put(item);
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
  });
}

export async function idbClearPendingMines(ids) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("pending_mines", "readwrite");
    const st = tx.objectStore("pending_mines");
    for (const id of ids) st.delete(id);
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
  });
}
