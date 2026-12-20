const storageKey = "mlab_web_study_draft";
const stageId = "study-stage";

function readDraft(owner) {
  try {
    const draft = JSON.parse(sessionStorage.getItem(storageKey));
    if (draft?.owner === owner && /^\/study\/cards\/[0-9a-f-]+\/review$/i.test(draft.url)) return draft;
  } catch {
    // The current tab still supports provisional ratings without session storage.
  }
  return null;
}

function storeDraft(draft) {
  try {
    if (draft) sessionStorage.setItem(storageKey, JSON.stringify(draft));
    else sessionStorage.removeItem(storageKey);
  } catch {
    // Keep the draft in memory until it is confirmed or undone.
  }
}

function reviewID() {
  if (globalThis.crypto.randomUUID) return globalThis.crypto.randomUUID();
  const bytes = globalThis.crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 15) | 64;
  bytes[8] = (bytes[8] & 63) | 128;
  const hex = Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join("-");
}

export function bindStudyDraft(onStage) {
  const toolbar = document.getElementById("study-review-draft");
  const undo = toolbar?.querySelector("[data-review-undo]");
  const confirm = toolbar?.querySelector("[data-review-confirm]");
  const status = toolbar?.querySelector("[role=status]");
  if (!toolbar) return;
  const owner = toolbar.dataset.studyUser;
  let pending = readDraft(owner);
  let previousStage = null;
  let busy = false;

  function syncButtons() {
    undo.hidden = !pending || !previousStage;
    confirm.hidden = !pending;
    undo.disabled = busy;
    confirm.disabled = busy;
  }

  function replaceStage(element) {
    document.getElementById(stageId).replaceWith(element);
    window.htmx?.process(element);
    onStage();
  }

  async function fetchStage(mode, previous = "") {
    const params = new URLSearchParams({ mode, previous });
    const response = await fetch(`/study?${params}`, { headers: { "HX-Request": "true" } });
    if (!response.ok) throw new Error("Não foi possível carregar a fila.");
    const html = new DOMParser().parseFromString(await response.text(), "text/html");
    const stage = html.getElementById(stageId);
    if (!stage) throw new Error("A fila retornou uma resposta inválida.");
    return stage;
  }

  function send(draft, keepalive = false) {
    return fetch(draft.url, { method: "POST", body: new URLSearchParams(draft.form), keepalive });
  }

  async function commit() {
    if (!pending) return true;
    const draft = pending;
    const response = await send(draft);
    if (!response.ok && response.status !== 409) throw new Error("A nota está pendente. Use Salvar nota para tentar de novo.");
    pending = previousStage = null;
    storeDraft(null);
    if (response.status === 409) {
      replaceStage(await fetchStage(draft.form.mode));
      status.textContent = "O card mudou em outra sessão. A fila foi atualizada.";
      return false;
    }
    return true;
  }

  async function run(action) {
    if (busy) return;
    busy = true;
    syncButtons();
    status.textContent = "";
    try {
      await action();
    } catch (err) {
      status.textContent = err.message;
    } finally {
      busy = false;
      syncButtons();
    }
  }

  document.addEventListener("submit", (event) => {
    const form = event.target;
    if (!form.matches("#study-stage [data-study-review]")) return;
    event.preventDefault();
    event.stopPropagation();
    run(async () => {
      const stage = document.getElementById(stageId);
      if (stage.querySelector("#card-back.hidden") || !await commit()) return;
      const fields = Object.fromEntries(new FormData(form));
      fields.review_id = reviewID();
      const next = await fetchStage(fields.mode, form.dataset.cardId);
      pending = { owner, url: form.getAttribute("hx-post"), form: fields };
      previousStage = stage;
      storeDraft(pending);
      replaceStage(next);
      status.textContent = "Nota provisória.";
    });
  }, true);

  undo.addEventListener("click", () => {
    if (busy || !pending || !previousStage) return;
    replaceStage(previousStage);
    pending = previousStage = null;
    storeDraft(null);
    status.textContent = "Nota desfeita. Você pode avaliar de novo.";
    syncButtons();
  });

  function confirmAndRefresh() {
    run(async () => {
      const mode = document.getElementById(stageId).dataset.studyMode;
      if (await commit()) replaceStage(await fetchStage(mode));
    });
  }
  confirm.addEventListener("click", confirmAndRefresh);
  window.addEventListener("pagehide", () => {
    if (pending) send(pending, true).catch(() => {
      // A reopened study session retries the same review ID.
    });
  });
  window.addEventListener("pageshow", (event) => {
    if (event.persisted && pending) confirmAndRefresh();
  });
  syncButtons();
  if (pending) confirmAndRefresh();
}
