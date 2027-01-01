import { playPronunciation } from "./audio.js";
import { bindGamepad, ratingButtons } from "./gamepad.js";
import { bindPlecoContext, plecoContext, renderPlecoContext } from "./pleco_context.js";
import {
  $,
  POS_LABELS,
  consumeAuthRecoveryHash,
  escapeHTML,
  getSession,
  loadConfig,
  loadSession,
  makeUUID,
  saveConfig,
  saveSession,
} from "./config.js";
import {
  applyFSRSReview,
  cardPriorityScore,
  getEligibleCards,
  getPreviewsForCard,
  loadGoFSRS,
  renderColoredPinyin,
  reviewBudget,
  studyKnowledge,
} from "./fsrs.js";
import {
  idbAddCardConfusable,
  idbAddPendingMine,
  idbGetAll,
  idbGetMeta,
  idbRecentReviews,
  idbFinishStudyReview,
  idbStageStudyReview,
  idbSaveStudyBundle,
  idbSetMeta,
} from "./idb.js";
import {
  cacheOfflineAudio,
  callSupabaseRPC,
  downloadOfflineDictionaryPack,
  fetchOfflineBundle,
  mineHanziOnline,
  mineVocabOnline,
  requestPasswordReset,
  saveUserSettingsOnline,
  signInPassword,
  signOutSession,
  storageAudioURL,
  syncPendingMines,
  syncPendingReviews,
  syncPendingSettings,
  updatePasswordWithToken,
} from "./supabase.js";
import { analyzeScriptVariant } from "./trad2simp.js";
import { initDictionaryModule } from "./dictionary.js";
import { initGamesModule } from "./games.js";
import { initReaderModule } from "./reader.js";
import { initCharAIModule } from "./charai.js";
import { initTutorModule, listSavedWordExamples } from "./tutor.js";
import { initOfflineIME } from "./ime.js";
import { hydrateTradConverter, toSimplified } from "./trad2simp.js";
import {
  CUSTOM_SENTENCE,
  READER_TEXT,
  initLearningLibrary,
  listLearningLibrary,
  pendingLearningCount,
  syncLearningLibrary,
} from "./learning.js";
import {
  evaluateCoverage,
  invalidateCoverageDictCache,
  loadFrequencyCorpus,
  renderCoverageMiniWidget,
  renderCoverageTab,
} from "./coverage.js";
import { initGrammarModule } from "./grammar.js";
import { initMediaModule } from "./media.js";

let dictModule = null;
let gamesModule = null;
let readerModule = null;
let charAIModule = null;
let tutorModule = null;
let grammarModule = null;
let mediaModule = null;
let imeModule = null;

let settings = null;
let cards = [];
let hskProgress = [];
let studyState = null;
let dailyReviews = [];
let activeTab = "home";
let activeMode = "all";
let currentCard = null;
let revealed = false;
let shownAt = Date.now();
let strokeTimer = null;
let savingReview = false;
let studyDraft = null;
let librarySyncTimer = null;
let plecoOverlayHits = [];
let plecoOverlayVariant = null;
let plecoOverlayTimer = null;
let plecoRevision = 0;
let plecoTrigger = null;
let recoveryToken = "";
const PLECO_MODE_KEY = "mlab_pwa_pleco_mode";

function serializeTasks() {
  let tail = Promise.resolve();
  return (task) => {
    const result = tail.then(task);
    // An action can fail without blocking later actions.
    tail = result.catch(() => {});
    return result;
  };
}

const queueSync = serializeTasks();
const queueStudyWrite = serializeTasks();

function getPlecoMode() {
  try {
    return localStorage.getItem(PLECO_MODE_KEY) === "page" ? "page" : "overlay";
  } catch {
    return "overlay";
  }
}

function syncPlecoModeUI() {
  const mode = getPlecoMode();
  const modeBtn = $("pwa-pleco-mode-btn");
  if (modeBtn) {
    modeBtn.textContent = mode === "overlay" ? "🪟" : "📄";
    modeBtn.title = mode === "overlay" ? "Modo Sobreposto (toque para mudar para Aba)" : "Modo Aba (toque para mudar para Sobreposto)";
  }
  for (const b of document.querySelectorAll("[data-pwa-pleco-mode]")) {
    const active = b.dataset.pwaPlecoMode === mode;
    b.classList.toggle("btn-primary", active);
    b.classList.toggle("btn-ghost", !active);
  }
}

function setPlecoMode(next) {
  const mode = next === "page" ? "page" : "overlay";
  try {
    localStorage.setItem(PLECO_MODE_KEY, mode);
  } catch {
    // Ignore storage errors
  }
  syncPlecoModeUI();
}

function isPlecoOverlayOpen() {
  const ov = $("pwa-pleco-overlay");
  return Boolean(ov && !ov.classList.contains("hidden"));
}

function openPlecoOverlay(focusSearch = true) {
  closeDrawer();
  const ov = $("pwa-pleco-overlay");
  const bd = $("pwa-pleco-overlay-backdrop");
  if (!ov) return;
  ov.classList.remove("hidden");
  ov.setAttribute("aria-hidden", "false");
  if (bd) {
    bd.classList.remove("hidden");
    bd.setAttribute("aria-hidden", "false");
  }
  syncPlecoModeUI();
  const inp = $("pwa-pleco-quick-q");
  if (inp && focusSearch) {
    inp.focus();
    inp.select();
  }
}

function closePlecoOverlay() {
  const ov = $("pwa-pleco-overlay");
  const bd = $("pwa-pleco-overlay-backdrop");
  if (!ov) return;
  ov.classList.add("hidden");
  ov.setAttribute("aria-hidden", "true");
  if (bd) {
    bd.classList.add("hidden");
    bd.setAttribute("aria-hidden", "true");
  }
  clearTimeout(plecoOverlayTimer);
  plecoRevision++;
  dictModule?.cancelEntry($("pwa-pleco-overlay-detail"));
  tutorModule?.setPlecoContext?.(null);
  plecoTrigger?.focus({ preventScroll: true });
  plecoTrigger = null;
}

function triggerPlecoQuickSearch() {
  if (getPlecoMode() === "page") {
    closePlecoOverlay();
    switchTab("dict");
    setTimeout(() => {
      const inp = $("dict-pwa-q");
      if (inp) {
        inp.focus();
        inp.select();
      }
    }, 60);
    return;
  }
  openPlecoOverlay();
}

function openPlecoContext(context, trigger) {
  if (!context || !dictModule) return;
  if (!isPlecoOverlayOpen()) plecoTrigger = trigger;
  openPlecoOverlay(false);
  $("pwa-pleco-quick-q")?.blur();
  renderPlecoContext($("pwa-pleco-context"), context, async (word, sentence) => {
    clearTimeout(plecoOverlayTimer);
    const revision = ++plecoRevision;
    const detail = $("pwa-pleco-overlay-detail");
    dictModule.cancelEntry(detail);
    $("pwa-pleco-quick-q").value = word;
    $("pwa-pleco-quick-results").replaceChildren();
    plecoOverlayHits = [];
    detail.classList.remove("hidden");

    const variant = analyzeScriptVariant(word);
    const lookupWord = variant.kind ? variant.simplified : word;
    const vInfo = variant.kind ? variant : null;
    tutorModule?.setPlecoContext?.({
      sentence: sentence || "",
      word: lookupWord,
      hanzi: Array.from(lookupWord).length === 1 ? lookupWord : "",
      source: "Pleco Mobile",
    });

    try {
      // Fast local-first lookup from in-memory cache (<10ms).
      const local = await dictModule.lookupLocalExact(word);
      if (revision !== plecoRevision) return;
      if (local?.hit) {
        await dictModule.openEntryInto(detail, local.hit, "", closePlecoOverlay, sentence, local.variant || vInfo);
        return;
      }

      detail.textContent = "Carregando verbete…";
      const { hits, variant: searchVariant } = await dictModule.search(word, 0);
      if (revision !== plecoRevision) return;
      const targetSimp = (searchVariant?.simplified || lookupWord);
      const exactHits = hits.filter((h) => h.simplified === targetSimp || h.traditional === word || h.simplified === word);
      const hit = exactHits.find((h) => h.pos_tags?.length) || exactHits[0];
      await dictModule.openEntryInto(
        detail,
        hit || { simplified: targetSimp, unlisted: true },
        "",
        closePlecoOverlay,
        sentence,
        searchVariant || vInfo
      );
    } catch {
      if (revision === plecoRevision) detail.textContent = "Não foi possível carregar o verbete.";
    }
  });
}

async function runPlecoOverlaySearch() {
  const revision = ++plecoRevision;
  const q = ($("pwa-pleco-quick-q")?.value || "").trim();
  const resEl = $("pwa-pleco-quick-results");
  const detEl = $("pwa-pleco-overlay-detail");
  if (!resEl) return;
  dictModule?.cancelEntry(detEl);
  detEl?.classList.add("hidden");
  renderPlecoContext($("pwa-pleco-context"), null);
  if (!q) {
    plecoOverlayHits = [];
    plecoOverlayVariant = null;
    resEl.innerHTML = `<div style="font-size:12.5px; color:var(--muted); text-align:center; padding:12px;">Digite um Hanzi, pinyin ou significado para consultar sem sair desta tela.</div>`;
    return;
  }
  const { hits, variant } = (await dictModule?.search(q, 0)) || { hits: [], variant: null };
  if (revision !== plecoRevision) return;
  plecoOverlayHits = hits.slice(0, 15);
  plecoOverlayVariant = variant?.kind ? variant : null;
  if (detEl) detEl.classList.add("hidden");
  const varBanner = plecoOverlayVariant
    ? `<div class="script-variant-banner ${plecoOverlayVariant.kind === "japanese" ? "is-japanese" : plecoOverlayVariant.kind === "mixed" ? "is-mixed" : "is-traditional"}" style="margin-bottom:8px;"><strong>${escapeHTML(plecoOverlayVariant.kind === "japanese" ? "🇯🇵 Versão japonesa (Shinjitai)" : plecoOverlayVariant.kind === "mixed" ? "🀄🇯🇵 Versão tradicional e japonesa" : "🀄 Versão tradicional")}</strong><span>${escapeHTML(plecoOverlayVariant.original)} → ${escapeHTML(plecoOverlayVariant.simplified)}</span></div>`
    : "";
  if (!plecoOverlayHits.length) {
    resEl.innerHTML = `${varBanner}<div style="font-size:12.5px; color:var(--muted); text-align:center; padding:12px;">Nenhum resultado para "${escapeHTML(q)}".</div>`;
    return;
  }
  resEl.innerHTML =
    varBanner +
    plecoOverlayHits
      .map((h, i) => {
        const defs = (h.meanings_pt?.length ? h.meanings_pt : h.meanings_en || []).slice(0, 2).join("; ");
        return `
          <button type="button" class="pwa-pleco-hit" data-pwa-ov-hit="${i}">
            <div>
              <strong>${escapeHTML(h.simplified)}</strong>
              <span class="pwa-pleco-py">${escapeHTML(h.pinyin || "")}</span>
            </div>
            ${defs ? `<small>${escapeHTML(defs)}</small>` : ""}
          </button>
        `;
      })
      .join("");
}

function setBanner(el, msg, kind) {
  if (!el) return;
  if (!msg) {
    el.innerHTML = "";
    return;
  }
  const cls = kind === "ok" ? "msg-ok" : "msg-err";
  el.innerHTML = `<div class="${cls}">${escapeHTML(msg)}</div>`;
}

function showProgress(text, pct) {
  const w = $("pwa-progress-wrap");
  if (!w) return;
  w.classList.remove("hidden");
  if ($("pwa-progress-text")) $("pwa-progress-text").textContent = text;
  if ($("pwa-progress-fill")) $("pwa-progress-fill").style.width = `${Math.max(0, Math.min(100, pct))}%`;
}

function hideProgress() {
  if ($("pwa-progress-wrap")) $("pwa-progress-wrap").classList.add("hidden");
}

function updateNetPill() {
  const dot = $("pwa-net-dot");
  const syncTxt = $("sync-net-status");
  if (navigator.onLine) {
    if (dot) {
      dot.className = "net-dot online";
      dot.title = "Online";
      dot.setAttribute("aria-label", "Status de rede: Online");
    }
    if (syncTxt) syncTxt.textContent = "🟢 Online";
  } else {
    if (dot) {
      dot.className = "net-dot offline";
      dot.title = "Offline";
      dot.setAttribute("aria-label", "Status de rede: Offline");
    }
    if (syncTxt) syncTxt.textContent = "✈️ Offline";
  }
}

function isDrawerOpen() {
  return Boolean($("pwa-drawer")?.classList.contains("is-open"));
}

function openDrawer() {
  const d = $("pwa-drawer");
  const bd = $("pwa-drawer-backdrop");
  const btn = $("btn-pwa-menu");
  if (!d) return;
  d.classList.add("is-open");
  d.setAttribute("aria-hidden", "false");
  if (bd) {
    bd.classList.add("is-open");
    bd.setAttribute("aria-hidden", "false");
  }
  if (btn) btn.setAttribute("aria-expanded", "true");
}

function closeDrawer() {
  const d = $("pwa-drawer");
  const bd = $("pwa-drawer-backdrop");
  const btn = $("btn-pwa-menu");
  if (!d) return;
  d.classList.remove("is-open");
  d.setAttribute("aria-hidden", "true");
  if (bd) {
    bd.classList.remove("is-open");
    bd.setAttribute("aria-hidden", "true");
  }
  if (btn) btn.setAttribute("aria-expanded", "false");
}

function toggleDrawer() {
  if (isDrawerOpen()) closeDrawer();
  else openDrawer();
}

async function refreshOfflineModules() {
  const [hanziList, vocabList] = await Promise.all([
    idbGetAll("dict_hanzi"),
    idbGetAll("dict_vocab"),
  ]);
  hydrateTradConverter(hanziList, vocabList);
  await imeModule?.hydrate(hanziList, vocabList);
}

async function loadCachedStudy() {
  const userID = getSession()?.user_id;
  const [rows, cachedSettings, cachedHSK, cachedState, cachedDraft] = await Promise.all([
    idbGetAll("cards"), idbGetMeta("settings"), idbGetMeta("hsk_progress"),
    userID ? idbGetMeta(`study_state_${userID}`) : null,
    userID ? idbGetMeta(`study_draft_${userID}`) : null,
  ]);
  cards = rows.map((row) => row.data).filter((sc) => sc && (!sc.Card.UserID || sc.Card.UserID === userID));
  settings = cachedSettings && (!cachedSettings.UserID || cachedSettings.UserID === userID) ? cachedSettings : null;
  hskProgress = settings ? cachedHSK || [] : [];
  studyState = cachedState;
  studyDraft = cachedDraft;
  dailyReviews = await idbRecentReviews(userID, cards);
  populateSettingsForm();
  loadFrequencyCorpus().catch(() => {});
}

function refreshAfterMining() {
  runBundleDownload(false).catch((err) => {
    hideProgress();
    setBanner($("sync-msg"), "Card salvo. Falha ao atualizar o pacote: " + err.message, "err");
  });
}

async function mineHanziOfflineAware(literal, sentence = "") {
  const cleanLit = String(literal || "").trim();
  const cleanSent = toSimplified(sentence);
  if (!cleanLit) throw new Error("Hanzi inválido");
  if (navigator.onLine) {
    await mineHanziOnline(cleanLit, cleanSent);
    refreshAfterMining();
    return `✓ Hanzi ${cleanLit} salvo no Supabase!`;
  }
  await idbAddPendingMine({ id: makeUUID(), kind: "hanzi", literal: cleanLit, sentence: cleanSent });
  await updateSyncPanel();
  return `✈️ Hanzi ${cleanLit} salvo na fila offline!`;
}

async function mineVocabOfflineAware(payload) {
  const cleanPayload = {
    ...payload,
    simplified: toSimplified(payload.simplified || ""),
    sentence: toSimplified(payload.sentence || payload.simplified || ""),
  };
  if (!cleanPayload.simplified) throw new Error("Palavra inválida");
  if (navigator.onLine) {
    const res = await mineVocabOnline(cleanPayload);
    const extra = res?.enqueued_hanzi?.length ? ` (+ Hanzi: ${res.enqueued_hanzi.join(" ")})` : "";
    refreshAfterMining();
    return `✓ Palavra ${cleanPayload.simplified} salva!${extra}`;
  }
  await idbAddPendingMine({ id: makeUUID(), kind: "vocab", payload: cleanPayload });
  await updateSyncPanel();
  return `✈️ Palavra ${cleanPayload.simplified} salva na fila offline!`;
}

let coverageTab = "hanzi";
let coverageProfile = "general";
let lastCoverageReport = null;

function renderHomeDashboard() {
  const host = $("pwa-home-host");
  if (!host) return;
  const nowMs = Date.now();
  let dueCount = 0;
  let newCount = 0;
  let learningCount = 0;
  let matureCount = 0;
  let total = 0;
  const leeches = [];

  for (const sc of cards) {
    const c = sc.Card;
    if (!c || c.Facet === "write" || c.Facet === "audio" || c.IsSuspended || c.IsBuried) continue;
    total++;
    const dueMs = Date.parse(c.DueAt || "") || 0;
    if (c.State === "new") newCount++;
    else if (c.State === "learning" || c.State === "relearning") {
      learningCount++;
      if (dueMs <= nowMs) dueCount++;
    } else if (c.State === "review") {
      if (dueMs <= nowMs) dueCount++;
      if ((c.ScheduledDays || 0) >= 21 || (c.Stability || 0) >= 21) matureCount++;
    }
    if ((c.Lapses || 0) >= 4) {
      const label = sc.Hanzi?.literal || sc.Vocab?.Simplified || "";
      if (label) leeches.push({ label, lapses: c.Lapses });
    }
  }
  leeches.sort((a, b) => b.lapses - a.lapses);

  const maturePct = total > 0 ? Math.round((matureCount * 100) / total) : 0;

  host.innerHTML = `
    <div class="card pwa-home-hero">
      <div style="display:flex; justify-content:space-between; align-items:center; gap:8px;">
        <strong style="font-size:15px;">Pronto para estudar</strong>
        <span class="badge">${dueCount + newCount} pendentes</span>
      </div>
      <div class="pwa-home-hero-actions">
        <button type="button" class="btn btn-primary btn-sm" data-home-go="study">▶ Estudar (${dueCount + newCount})</button>
        <button type="button" class="btn btn-blue btn-sm" data-home-audio="1">🔊 Escuta</button>
        <button type="button" class="btn btn-ghost btn-sm" data-home-go="reader">📖 Leitor i+1</button>
        <button type="button" class="btn btn-ghost btn-sm" data-home-go="grammar">🎓 Curso</button>
      </div>
    </div>
    <div id="pwa-home-cov-slot">${lastCoverageReport ? renderCoverageMiniWidget(lastCoverageReport) : ""}</div>
    <div class="card">
      <div style="display:flex; justify-content:space-between; align-items:center; gap:8px;">
        <h2 class="card-title" style="margin:0;">Saúde da Memória (FSRS 6)</h2>
        <span class="badge">${total} cards offline</span>
      </div>
      <div class="kpi-grid-4">
        <div class="kpi-box"><span class="kpi-num" style="color:#fb7185;">${dueCount}</span><span class="kpi-lbl">Vencidos Agora</span></div>
        <div class="kpi-box"><span class="kpi-num" style="color:#60a5fa;">${newCount}</span><span class="kpi-lbl">Novos na Fila</span></div>
        <div class="kpi-box"><span class="kpi-num" style="color:#fbbf24;">${learningCount}</span><span class="kpi-lbl">Aprendendo</span></div>
        <div class="kpi-box"><span class="kpi-num" style="color:#4ade80;">${matureCount}</span><span class="kpi-lbl">Maduros (≥21d)</span></div>
      </div>

      <div style="font-size:12px; color:var(--muted); margin-bottom:4px;">Maturidade do pacote: ${maturePct}%</div>
      <div class="progress-track"><div class="progress-fill-vocab" style="width:${maturePct}%;"></div></div>

      ${leeches.length ? `
        <div style="margin-top:10px; font-size:12px; color:#fda4af; font-weight:700;">⚠️ Atenção (Leeches / Erros ≥ 4):</div>
        <div class="leech-row">
          ${leeches.slice(0, 8).map((l) => `<span class="leech-chip">${escapeHTML(l.label)} (${l.lapses}×)</span>`).join("")}
        </div>` : ""}

      <div style="display:grid; grid-template-columns:1fr 1fr; gap:8px; margin-top:14px;">
        <button type="button" class="btn btn-ghost btn-sm" data-home-go="games">🎮 Jornada de Frases</button>
        <button type="button" class="btn btn-ghost btn-sm" data-home-go="sync">🔄 Sync &amp; Pacote</button>
      </div>
    </div>
  `;

  for (const b of host.querySelectorAll("[data-home-audio]")) {
    b.addEventListener("click", () => {
      switchTab("study");
      selectStudyMode("audio");
    });
  }
  for (const b of host.querySelectorAll("[data-home-go]")) {
    b.addEventListener("click", () => switchTab(b.dataset.homeGo));
  }

  evaluateCoverage(studyKnowledge(cards, settings, studyState))
    .then((rep) => {
      lastCoverageReport = rep;
      const slot = $("pwa-home-cov-slot");
      if (!slot) return;
      slot.innerHTML = renderCoverageMiniWidget(rep);
      for (const b of slot.querySelectorAll("[data-home-go]")) {
        b.addEventListener("click", () => switchTab(b.dataset.homeGo));
      }
    })
    .catch(() => {});
}

async function refreshCoverageTab() {
  const host = $("pwa-coverage-host");
  if (!host) return;
  try {
    invalidateCoverageDictCache();
    let customTexts = [];
    if (coverageProfile === "games") {
      try {
        const [gs, rt] = await Promise.all([
          listLearningLibrary(CUSTOM_SENTENCE),
          listLearningLibrary(READER_TEXT),
        ]);
        customTexts = [
          ...gs.map((x) => x.chinese_text || x.content || "").filter(Boolean),
          ...rt.map((x) => x.content || "").filter(Boolean),
        ];
      } catch {
        customTexts = [];
      }
    }
    const rep = await evaluateCoverage(studyKnowledge(cards, settings, studyState), {
      profile: coverageProfile,
      customTexts,
    });
    lastCoverageReport = rep;
    const defaultPace = Math.max(1, Math.min(50, Number(settings?.DailyNewHanziLimit) || 10));
    renderCoverageTab(host, rep, coverageTab, {
      defaultPace,
      onTabChange: (next) => {
        coverageTab = next === "words" ? "words" : "hanzi";
        refreshCoverageTab();
      },
      onProfileChange: (next) => {
        coverageProfile = next === "formal" || next === "games" ? next : "general";
        refreshCoverageTab();
      },
      onMineItem: async (kind, text) => {
        const msg = kind === "words"
          ? await mineVocabOfflineAware({ simplified: text })
          : await mineHanziOfflineAware(text, "");
        setBanner($("pwa-cov-msg"), msg, "ok");
      },
      onInspect: (text) => {
        const ctx = plecoContext(text, 0);
        if (ctx) openPlecoContext(ctx, null);
        else openPlecoOverlay(true);
      },
    });
  } catch (err) {
    host.innerHTML = `<div class="card"><p style="color:#fda4af; font-size:13px;">Erro ao carregar cobertura: ${escapeHTML(err.message)}</p></div>`;
  }
}

async function updateSyncPanel() {
  const [pending, pendingMines, pendingSettings, dictMeta, pendingLearning, pendingTutor] = await Promise.all([
    idbGetAll("pending_reviews"),
    idbGetAll("pending_mines"),
    idbGetMeta("pending_settings"),
    idbGetMeta("dict_pack_meta"),
    pendingLearningCount(),
    tutorModule?.pendingCount?.() || 0,
  ]);
  const session = getSession();
  const hasPendingSettings = Boolean(pendingSettings?.settings && (!pendingSettings.user_id || pendingSettings.user_id === session?.user_id));
  const cnt = pending.filter((item) => !item.user_id || item.user_id === session?.user_id).length
    + pendingMines.length + (hasPendingSettings ? 1 : 0) + pendingLearning + pendingTutor;
  if ($("drawer-pending-cnt")) $("drawer-pending-cnt").textContent = String(cnt);
  if ($("sync-pending-cnt")) $("sync-pending-cnt").textContent = String(cnt);
  $("menu-pending-dot")?.classList.toggle("hidden", cnt === 0);
  if ($("sync-cards-cnt")) $("sync-cards-cnt").textContent = String(cards.length);
  if ($("sync-dict-cnt")) {
    $("sync-dict-cnt").textContent = dictMeta
      ? `${dictMeta.hanziCount} Hanzi · ${dictMeta.vocabCount} pal. (HSK 1-${dictMeta.hskMax === 7 ? "9" : dictMeta.hskMax})`
      : "Não baixado";
  }
  if ($("sync-user-email")) $("sync-user-email").textContent = session?.email || "-";
  const last = await idbGetMeta("last_sync_at");
  if ($("sync-last-at")) $("sync-last-at").textContent = last ? new Date(last).toLocaleString("pt-BR") : "Nunca";
}

function switchTab(tabName) {
  const leavingStudy = activeTab === "study" && tabName !== "study";
  if (tabName === "study" && activeTab !== "study") selectStudyMode("all");
  activeTab = tabName || "home";
  closeDrawer();

  for (const b of document.querySelectorAll(".bnav-btn[data-tab]")) {
    b.classList.toggle("active", b.dataset.tab === activeTab);
  }
  for (const dBtn of document.querySelectorAll(".pwa-drawer-item[data-tab]")) {
    dBtn.classList.toggle("active", dBtn.dataset.tab === activeTab);
  }
  const isMenuSub = ["coverage", "grammar", "reader", "dict", "hsk", "sync"].includes(activeTab);
  $("btn-pwa-menu")?.classList.toggle("active", isMenuSub);
  $("pwa-chat-popover")?.classList.add("hidden");
  showStudyModes(false);

  $("pane-home")?.classList.toggle("hidden", activeTab !== "home");
  $("pane-coverage")?.classList.toggle("hidden", activeTab !== "coverage");
  $("pane-grammar")?.classList.toggle("hidden", activeTab !== "grammar");
  $("pane-media")?.classList.toggle("hidden", activeTab !== "media");
  $("pane-study")?.classList.toggle("hidden", activeTab !== "study");
  $("pane-games")?.classList.toggle("hidden", activeTab !== "games");
  $("pane-reader")?.classList.toggle("hidden", activeTab !== "reader");
  $("pane-charai")?.classList.toggle("hidden", activeTab !== "charai");
  $("pane-tutor")?.classList.toggle("hidden", activeTab !== "tutor");
  $("pane-dict")?.classList.toggle("hidden", activeTab !== "dict");
  $("pane-hsk")?.classList.toggle("hidden", activeTab !== "hsk");
  $("pane-sync")?.classList.toggle("hidden", activeTab !== "sync");

  if (activeTab === "home") renderHomeDashboard();
  if (activeTab === "coverage") refreshCoverageTab();
  if (activeTab === "grammar") grammarModule?.refresh();
  if (activeTab === "media") mediaModule?.refresh();
  if (activeTab === "study" && !currentCard) pickAndRenderNext();
  if (activeTab === "dict") dictModule?.refresh();
  if (activeTab === "games") gamesModule?.start();
  if (activeTab === "reader") readerModule?.refresh();
  if (activeTab === "charai") charAIModule?.refresh();
  if (activeTab === "tutor") tutorModule?.refresh();
  if (activeTab === "sync") populateSettingsForm();
  if (leavingStudy && studyDraft) resolveStudyDraft(false);
}

function showView(isLoggedIn) {
  $("view-login").classList.toggle("hidden", isLoggedIn);
  $("view-app").classList.toggle("hidden", !isLoggedIn);
  $("pwa-bottom-nav")?.classList.toggle("hidden", !isLoggedIn);
  $("btn-pwa-menu")?.classList.toggle("hidden", !isLoggedIn);
  $("btn-pwa-pleco-search")?.classList.toggle("hidden", !isLoggedIn);
}

function showLoginMode(mode = "login") {
  $("login-form")?.classList.toggle("hidden", mode !== "login");
  $("forgot-form")?.classList.toggle("hidden", mode !== "forgot");
  $("reset-password-form")?.classList.toggle("hidden", mode !== "reset");
}

async function performLogout(scope = "local") {
  clearTimeout(librarySyncTimer);
  closeDrawer();
  const res = await signOutSession(scope);
  recoveryToken = "";
  showLoginMode("login");
  showView(false);
  if (scope === "global") {
    if (res.remoteRevoked) {
      setBanner($("login-msg"), "Sessão encerrada em todos os dispositivos.", "ok");
    } else {
      setBanner($("login-msg"), "Sessão removida deste aparelho. Conecte-se para revogar nos demais.", "");
    }
  } else {
    setBanner($("login-msg"), "Sessão encerrada neste aparelho.", "");
  }
}

function showStudyModes(show) {
  $("pwa-study-popover").classList.toggle("hidden", !show);
  document.querySelector('.bnav-btn[data-tab="study"]').setAttribute("aria-expanded", String(show));
}

function selectStudyMode(mode) {
  showStudyModes(false);
  if (mode === activeMode && currentCard) return;
  if (savingReview) return;
  setStudyMode(mode);
  pickAndRenderNext();
}

function setStudyMode(mode) {
  activeMode = mode;
  $("pwa-card-modes").hidden = mode === "audio";
  $("pwa-audio-mode").hidden = mode !== "audio";
  for (const button of document.querySelectorAll("#pwa-card-modes .pwa-mode-btn")) {
    const selected = button.dataset.mode === mode;
    button.classList.toggle("btn-primary", selected);
    button.classList.toggle("btn-ghost", !selected);
  }
}

function bindBottomNav() {
  const handle = $("pwa-bottom-nav-handle");
  const items = $("pwa-bottom-nav-items");
  const key = "mlab_pwa_bottom_nav_collapsed";
  let collapsed = false;
  let drag = null;
  let dragged = false;
  try {
    collapsed = localStorage.getItem(key) === "1";
  } catch {
    // The gesture still works when browser storage is unavailable.
  }

  function showCollapsed(next) {
    collapsed = next;
    document.body.classList.toggle("pwa-nav-collapsed", next);
    items.hidden = next;
    handle.setAttribute("aria-expanded", String(!next));
    handle.setAttribute("aria-label", next ? "Mostrar barra inferior" : "Recolher barra inferior");
    $("pwa-chat-popover")?.classList.add("hidden");
    showStudyModes(false);
  }

  function setCollapsed(next) {
    showCollapsed(next);
    try {
      localStorage.setItem(key, next ? "1" : "0");
    } catch {
      // Keep the new state for this session.
    }
  }

  showCollapsed(collapsed);
  handle.addEventListener("pointerdown", (event) => {
    if (!event.isPrimary || event.button !== 0) return;
    dragged = false;
    drag = { id: event.pointerId, x: event.clientX, y: event.clientY };
    handle.setPointerCapture(event.pointerId);
  });
  handle.addEventListener("pointerup", (event) => {
    if (!drag || drag.id !== event.pointerId) return;
    const dy = event.clientY - drag.y;
    const dx = event.clientX - drag.x;
    drag = null;
    dragged = Math.max(Math.abs(dx), Math.abs(dy)) >= 14;
    if (Math.abs(dy) >= 24 && Math.abs(dy) > Math.abs(dx)) setCollapsed(dy > 0);
  });
  handle.addEventListener("pointercancel", () => { drag = null; });
  handle.addEventListener("click", (event) => {
    if (!dragged || event.detail === 0) setCollapsed(!collapsed);
    dragged = false;
  });
}

function playAudioWithFallback(url, ttsText) {
  playPronunciation(url, ttsText, { voiceRate: 0.88 });
}

function playCurrentStudyAudio() {
  if (!currentCard) return;
  const isHanzi = currentCard.Card.SubjectType === "hanzi";
  const key = isHanzi ? currentCard.Hanzi?.audio_storage_key : currentCard.Vocab?.AudioStorageKey;
  const text = isHanzi ? currentCard.Hanzi?.literal : currentCard.Vocab?.Simplified;
  playAudioWithFallback(storageAudioURL(key), text);
}

function animateSVG(svgId) {
  const svg = $(svgId);
  if (!svg) return;
  clearInterval(strokeTimer);
  const paths = Array.from(svg.querySelectorAll("path[data-stroke]"));
  if (paths.length === 0) return;
  for (const p of paths) {
    p.setAttribute("fill", "#334155");
    p.setAttribute("opacity", "0.35");
  }
  let idx = 0;
  const step = () => {
    if (idx >= paths.length) {
      clearInterval(strokeTimer);
      return;
    }
    paths[idx].setAttribute("fill", "#fbbf24");
    paths[idx].setAttribute("opacity", "1");
    if (idx > 0) {
      paths[idx - 1].setAttribute("fill", "#f8fafc");
      paths[idx - 1].setAttribute("opacity", "0.9");
    }
    idx++;
  };
  step();
  strokeTimer = setInterval(step, 520);
}

function renderExamplesHTML(examples) {
  if (!Array.isArray(examples) || examples.length === 0) return "";
  const aiItems = examples.filter((ex) => ex.source === "tutor_ai").slice(0, 3);
  const corpusItems = examples.filter((ex) => ex.source !== "tutor_ai").slice(0, 2);
  const shown = [...aiItems, ...corpusItems];
  const heading = aiItems.length > 0 ? "Frases de Exemplo (IA & Tatoeba)" : "Frases Reais (Tatoeba)";
  return `
    <div class="examples-box">
      <strong style="font-size:13px;">${heading}</strong>
      ${shown
        .map((ex) => {
          const zh = toSimplified(ex.chinese_text);
          return `
        <div class="example-item">
          <div style="display:flex; justify-content:space-between; align-items:center; gap:6px;">
            <div class="example-zh" data-pleco-text tabindex="0">${escapeHTML(zh)}</div>
            <span style="display:inline-flex; align-items:center; gap:4px;">
              ${ex.source === "tutor_ai" ? `<span class="badge tutor-ai-badge">🤖 IA</span>${ex.id ? `<button class="btn btn-ghost btn-sm" type="button" data-pwa-del-ex="${escapeHTML(ex.id)}">✕</button>` : ""}` : ""}
              <button class="btn btn-ghost btn-sm" type="button" data-play-url="" data-tts="${escapeHTML(zh)}">🔊</button>
            </span>
          </div>
          ${ex.pinyin_text ? `<div class="example-py">${escapeHTML(ex.pinyin_text)}</div>` : ""}
          ${
            ex.translation_pt
              ? `<div class="example-tr"><strong style="color:#86efac;">PT:</strong> ${escapeHTML(ex.translation_pt)}</div>`
              : ex.translation_en
                ? `<div class="example-tr"><strong style="color:#93c5fd;">EN:</strong> ${escapeHTML(ex.translation_en)}</div>`
                : ""
          }
        </div>
      `;
        })
        .join("")}
    </div>
  `;
}

async function hydrateStudyCardExamples(sc) {
  const target = sc?.Hanzi ? sc.Hanzi.literal : sc?.Vocab?.Simplified;
  if (!target) return;
  const saved = await listSavedWordExamples(target);
  if (!saved.length || !revealed || currentCard?.Card?.ID !== sc.Card.ID) return;
  const slot = $("pwa-study-examples-slot");
  if (!slot) return;
  const base = Array.isArray(sc.Examples) ? sc.Examples : [];
  const seen = new Set(saved.map((ex) => ex.chinese_text));
  const merged = [...saved, ...base.filter((ex) => !seen.has(ex.chinese_text))];
  slot.innerHTML = renderExamplesHTML(merged);
  for (const aBtn of slot.querySelectorAll("[data-play-url]")) {
    aBtn.addEventListener("click", () => playAudioWithFallback(aBtn.dataset.playUrl, aBtn.dataset.tts));
  }
}

function pickAndRenderNext(restored = null) {
  const now = Date.now();
  const reviews = studyDraft ? [...dailyReviews, studyDraft.item] : dailyReviews;
  const budget = reviewBudget(settings, studyState, reviews, now, activeMode);
  const candidates = studyDraft ? cards.filter(({ Card }) => Card.ID !== studyDraft.card.ID) : cards;
  const q = getEligibleCards(candidates, activeMode, budget, now);
  if ($("tab-queue-cnt")) $("tab-queue-cnt").textContent = String(q.length);
  currentCard = restored || q[0] || null;
  if (!restored && activeMode === "audio" && currentCard) {
    const score = cardPriorityScore(currentCard, now);
    const next = q.filter((entry) => cardPriorityScore(entry, now) === score);
    currentCard = next[Math.floor(Math.random() * next.length)];
  }
  $("pwa-audio-pending").textContent = activeMode === "audio" ? String(q.length) : "0";
  revealed = Boolean(restored);
  shownAt = Date.now();
  clearInterval(strokeTimer);
  renderStage();
  renderHomeDashboard();
}

async function finishStudyDraft(undo = false) {
  const draft = studyDraft;
  if (!draft) return "empty";
  const outcome = await idbFinishStudyReview(draft, undo);
  studyDraft = null;
  if (outcome === "saved") {
    const sc = cards.find(({ Card }) => Card.ID === draft.card.ID);
    if (sc) sc.Card = draft.card;
    dailyReviews.push(draft.item);
    if (navigator.onLine) syncPendingOnlyInBackground();
  } else if (outcome === "changed" || outcome === "missing") {
    await loadCachedStudy();
  }
  return outcome;
}

async function resolveStudyDraft(undo) {
  if (savingReview || !studyDraft) return;
  savingReview = true;
  const draft = studyDraft;
  try {
    await queueStudyWrite(async () => {
      const outcome = await finishStudyDraft(undo);
      const restored = undo && outcome === "undone" && cards.find(({ Card }) => Card.ID === draft.card.ID);
      if (restored) {
        setStudyMode(draft.mode || activeMode);
      }
      pickAndRenderNext(restored);
      $("pwa-review-status").textContent = restored ? "Nota desfeita. Você pode avaliar de novo."
        : outcome === "changed" || outcome === "missing" ? "A fila mudou em outra janela e foi atualizada." : "";
    });
    await updateSyncPanel();
  } catch (err) {
    $("pwa-review-status").textContent = err.message;
  } finally {
    savingReview = false;
  }
}

async function fetchStudyState(userID) {
  try {
    return await callSupabaseRPC("get_mobile_study_state", {}, userID);
  } catch (err) {
    // A PWA arriving before migration 0006 can still study and sync cards.
    if (err.code === "PGRST202") return null;
    throw err;
  }
}

async function syncLibraryCloud() {
  try {
    await syncLearningLibrary();
    if (activeTab === "games") await gamesModule?.refreshLibrary();
    return true;
  } catch (err) {
    if (err.code === "PGRST202") return false;
    throw err;
  }
}

function onLibraryChange() {
  updateSyncPanel().catch(console.warn);
  clearTimeout(librarySyncTimer);
  if (!navigator.onLine) return;
  const user = getSession()?.user_id;
  librarySyncTimer = setTimeout(() => {
    queueSync(async () => {
      if (user !== getSession()?.user_id || !navigator.onLine) return;
      try {
        await syncLibraryCloud();
      } finally {
        await updateSyncPanel();
      }
    }).catch((err) => setBanner($("sync-msg"), "Biblioteca pendente: " + err.message, "err"));
  }, 650);
}

async function runBundleDownload(includeAudio, pushPending = false) {
  const userID = getSession()?.user_id;
  let librarySynced = true;
  const bundle = await queueSync(async () => {
    if (userID !== getSession()?.user_id) throw new Error("A conta mudou durante a sincronização.");
    if (pushPending) {
      showProgress("Enviando revisões, configurações e itens minerados...", 5);
      await syncPendingSettings().catch(() => {});
      await syncPendingReviews();
      await syncPendingMines();
    }
    showProgress("Baixando cards, sósias e frases do Supabase...", 10);
    const next = await fetchOfflineBundle();
    if (!Array.isArray(next?.cards)) throw new Error("O Supabase não retornou o pacote de cards.");
    const nextStudy = await fetchStudyState(userID);
    await queueStudyWrite(async () => {
      if (userID !== getSession()?.user_id) throw new Error("A conta mudou durante a sincronização.");
      const nextSettings = next.settings || settings;
      const nextHSK = Array.isArray(next.hsk) ? next.hsk : [];
      cards = await idbSaveStudyBundle({
        cards: next.cards, settings: nextSettings, hskProgress: nextHSK, studyState: nextStudy, userID,
      });
      settings = nextSettings;
      hskProgress = nextHSK;
      if (nextStudy) studyState = nextStudy;
      dailyReviews = await idbRecentReviews(userID, cards);
      populateSettingsForm();
      renderHSKList();
      pickAndRenderNext();
    });
    if (pushPending) {
      librarySynced = await syncLibraryCloud();
      try {
        await tutorModule?.sync?.();
      } catch {
        // Tutor sync awaits migration 0009 if not yet applied.
      }
    }
    return next;
  });
  await refreshOfflineModules();
  await updateSyncPanel();
  if (includeAudio) await cacheOfflineAudio(bundle.audio_keys, showProgress);
  showProgress(`Pronto! ${cards.length} cards offline salvos.`, 100);
  setTimeout(hideProgress, 2000);
  return librarySynced;
}

async function syncNow(includeAudio = true) {
  if (!navigator.onLine) {
    setBanner($("pwa-study-banner"), "Sem internet: suas revisões estão seguras no aparelho e sobem depois.", "err");
    return;
  }
  try {
    const librarySynced = await runBundleDownload(includeAudio, true);
    setBanner($("sync-msg"), librarySynced
      ? "Estudo e biblioteca sincronizados."
      : "Cards sincronizados. A biblioteca aguarda a migração 0006 do Supabase.", librarySynced ? "ok" : "err");
    setBanner($("pwa-study-banner"), "", "");
  } catch (err) {
    hideProgress();
    setBanner($("sync-msg"), "Erro no sync: " + err.message, "err");
    setBanner($("pwa-study-banner"), "Sync pendente: " + err.message, "err");
    await updateSyncPanel();
  }
}

async function syncPendingOnlyInBackground(includeLibrary = false) {
  const userID = getSession()?.user_id;
  try {
    await queueSync(async () => {
      if (userID !== getSession()?.user_id || !navigator.onLine) return;
      try {
        await syncPendingSettings().catch(() => {});
        await syncPendingReviews();
        await syncPendingMines();
        const next = await fetchStudyState(userID);
        if (next && userID && userID === getSession()?.user_id) {
          await idbSetMeta(`study_state_${userID}`, next);
          studyState = next;
        }
        if (includeLibrary) {
          await syncLibraryCloud();
          try {
            await tutorModule?.sync?.();
          } catch {
            // Tutor sync awaits migration 0009 if not yet applied.
          }
        }
      } finally {
        await updateSyncPanel();
      }
    });
  } catch {
    // Keeps pending items safely in IndexedDB
  }
}

async function submitReview(sc, rating) {
  if (savingReview || sc !== currentCard || !revealed || !Number.isInteger(rating) || rating < 1 || rating > 4) return;
  savingReview = true;
  const now = new Date();
  const userID = getSession()?.user_id;
  const durationMs = Math.max(0, now.getTime() - shownAt);
  try {
    const saved = await queueStudyWrite(async () => {
      if (sc !== currentCard || userID !== getSession()?.user_id) return false;
      const outcome = await finishStudyDraft();
      if (outcome === "changed" || outcome === "missing") {
        pickAndRenderNext();
        $("pwa-review-status").textContent = "A fila mudou em outra janela e foi atualizada.";
        return false;
      }
      dailyReviews = await idbRecentReviews(userID, cards);
      const budget = reviewBudget(settings, studyState, dailyReviews, now.getTime(), activeMode);
      if (!getEligibleCards(cards, activeMode, budget, now.getTime()).includes(sc)) {
        pickAndRenderNext();
        setBanner($("pwa-study-banner"), "O limite diário deste tipo de card foi atingido.", "err");
        return false;
      }
      const { card, review_log: log } = applyFSRSReview(sc, rating, now, durationMs, settings);
      const review = {
        log_id: makeUUID(), user_id: userID, subject_type: card.SubjectType, facet: card.Facet,
        reviewed_at: now.toISOString(), state_before: log.StateBefore,
      };
      const item = {
        ...review,
        card_id: card.ID,
        rating,
        duration_ms: durationMs,
        state: card.State,
        due_at: card.DueAt,
        stability: card.Stability,
        difficulty: card.Difficulty,
        elapsed_days: log.ElapsedDays,
        scheduled_days: log.ScheduledDays,
        reps: card.Reps,
        lapses: card.Lapses,
        learning_step: card.LearningStep,
        stability_before: log.StabilityBefore,
        difficulty_before: log.DifficultyBefore,
      };
      const draft = { previousCard: sc.Card, card, item, mode: activeMode };
      await idbStageStudyReview(draft);
      studyDraft = draft;
      pickAndRenderNext();
      return true;
    });
    if (!saved) return;

    setBanner($("pwa-study-banner"), "", "");
    await updateSyncPanel();
  } catch (err) {
    setBanner($("pwa-study-banner"), "Erro na revisão: " + err.message, "err");
  } finally {
    savingReview = false;
  }
}

function renderStage() {
  const stage = $("pwa-stage");
  if (!stage) return;
  $("pwa-review-undo").hidden = !studyDraft;
  $("pwa-review-confirm").hidden = !studyDraft;
  $("pwa-review-status").textContent = studyDraft ? "Nota provisória." : "";

  if (!currentCard) {
    const refreshLocally = cards.length > 0 && !navigator.onLine;
    const limited = cards.length > 0
      && getEligibleCards(cards, activeMode, { newHanzi: Infinity, newVocab: Infinity, reviews: Infinity }).length > 0;
    stage.innerHTML = `
      <div class="flashcard" style="text-align:center; padding: 32px 16px;">
        <h2 style="margin-top:0; color: var(--gold);">
          ${cards.length === 0 ? "Pacote offline vazio" : limited ? "Limite diário atingido" : "Fila concluída!"}
        </h2>
        <p style="color: var(--muted); font-size: 13.5px;">
          ${cards.length === 0
            ? "Toque abaixo para baixar seus cards e áudios do Supabase."
            : limited ? "Você pode liberar mais cards agora direto aqui ou ajustar seus limites diários."
              : "Todos os cards deste modo já foram revisados até o próximo vencimento. Você pode destravar mais em Menu → Destravar HSK!"}
        </p>
        <div style="display:flex; gap:8px; justify-content:center; flex-wrap:wrap;">
          ${limited ? `<button id="pwa-bump-limit-btn" class="btn btn-primary" type="button">＋ Liberar +10 novos agora</button>
          <button id="pwa-open-limits-btn" class="btn btn-ghost" type="button">⚙️ Ajustar limites</button>` : `<button id="pwa-empty-btn" class="btn btn-primary" type="button">
            ${refreshLocally ? "Atualizar fila" : cards.length === 0 ? "📥 Baixar Pacote Offline" : "🔄 Sincronizar Agora"}
          </button>`}
        </div>
      </div>
    `;
    $("pwa-bump-limit-btn")?.addEventListener("click", async () => {
      const curH = Number(settings?.DailyNewHanziLimit ?? 10);
      const curV = Number(settings?.DailyNewVocabLimit ?? 15);
      await saveSettingsPatch(
        { DailyNewHanziLimit: curH + 10, DailyNewVocabLimit: curV + 10 },
        $("pwa-study-banner")
      );
    });
    $("pwa-open-limits-btn")?.addEventListener("click", () => {
      switchTab("sync");
      populateSettingsForm();
      $("pwa-settings-card")?.scrollIntoView({ behavior: "smooth", block: "start" });
    });
    const emptyBtn = $("pwa-empty-btn");
    emptyBtn?.addEventListener("click", () => {
      if (cards.length > 0 && !navigator.onLine) pickAndRenderNext();
      else syncNow(true);
    });
    return;
  }

  const sc = currentCard;
  const isHanzi = sc.Card.SubjectType === "hanzi" && sc.Hanzi;
  const previews = revealed ? getPreviewsForCard(sc, settings) : null;
  const showTrad = settings ? settings.ShowTraditional !== false : true;
  const showZy = settings ? Boolean(settings.ShowZhuyin) : false;
  const handKeys = ["A", "S", "D", "F"];
  const frontSentence = sc.Sentence?.ChineseText ? toSimplified(sc.Sentence.ChineseText) : "";

  let frontHTML = "";
  let backHTML = "";

  if (isHanzi) {
    const h = sc.Hanzi;
    const aUrl = storageAudioURL(h.audio_storage_key);
    frontHTML = `
      <div class="card-badges">
        <div>
          <span class="badge hanzi">HANZI · ${escapeHTML(sc.Card.Facet)}</span>
          ${h.hsk_level_min ? `<span class="badge hsk" style="margin-left:5px;">HSK ${h.hsk_level_min === 7 ? "7-9" : h.hsk_level_min}</span>` : ""}
        </div>
        <span class="badge">${escapeHTML(sc.Card.State)}</span>
      </div>
      <div class="card-front">
        <div class="glyph-huge">${escapeHTML(h.literal)}</div>
        ${showTrad && h.traditional && h.traditional !== h.literal ? `<div class="word-trad-sub">Tradicional: ${escapeHTML(h.traditional)}</div>` : ""}
        ${h.radical ? `<div class="hint-line">Radical <strong>${escapeHTML(h.radical)}</strong> · ${h.stroke_count || 0} traços</div>` : ""}
        ${frontSentence ? `<div class="sentence-front">${escapeHTML(frontSentence)} <button class="btn btn-ghost btn-sm" type="button" data-play-url="" data-tts="${escapeHTML(frontSentence)}">🔊</button></div>` : ""}
      </div>
    `;

    const strokes = h.strokes_svg?.strokes || [];
    const svgHTML = strokes.length
      ? `
        <div style="text-align:center; margin-top:10px;">
          <svg id="pwa-hanzi-svg" class="svg-box" viewBox="0 0 1024 1024">
            <line x1="0" y1="512" x2="1024" y2="512" stroke="#263554" stroke-dasharray="18 18" stroke-width="5"/>
            <line x1="512" y1="0" x2="512" y2="1024" stroke="#263554" stroke-dasharray="18 18" stroke-width="5"/>
            <g transform="scale(1, -1) translate(0, -900)">
              ${strokes.map((d, i) => `<path data-stroke="${i}" d="${escapeHTML(d)}" fill="#f8fafc" opacity="0.9"></path>`).join("")}
            </g>
          </svg>
          <div style="margin-top:6px;">
            <button id="pwa-anim-svg" class="btn btn-ghost btn-sm" type="button">▶ Animar traços (Q)</button>
          </div>
        </div>
      `
      : "";

    const confs = Array.isArray(sc.Confusables) ? sc.Confusables.slice(0, 4) : [];
    const confHTML = `
      <div class="confusables-box">
        <div class="confusables-head">⚠️ Não Confunda ${escapeHTML(h.literal)}!</div>
        ${confs.map((cf) => `
          <div class="confusable-item">
            <button type="button" class="confusable-glyph" data-pleco-word="${escapeHTML(cf.literal)}">${escapeHTML(cf.literal)}</button>
            <div>
              <div style="font-size:13px;"><strong>${escapeHTML(cf.pinyin)}</strong> ${cf.meaning ? "· " + escapeHTML(cf.meaning) : ""}</div>
              ${cf.note_pt ? `<div class="confusable-note">${escapeHTML(cf.note_pt)}</div>` : ""}
            </div>
          </div>
        `).join("")}
        <form id="pwa-conf-form" style="display:flex; gap:6px; margin-top:8px; flex-wrap:wrap;">
          <input id="pwa-conf-char" class="input" style="width:68px; padding:6px; text-align:center;" maxlength="2" placeholder="Sósia" required />
          <input id="pwa-conf-note" class="input" style="flex:1; min-width:120px; padding:6px 8px; font-size:12px;" placeholder="Dica opcional" />
          <button class="btn btn-ghost btn-sm" type="submit">+ Marcar</button>
        </form>
        <div id="pwa-conf-msg"></div>
      </div>
    `;

    backHTML = `
      <div class="pinyin-row">
        <span>${escapeHTML((h.pinyin_readings || []).join(" · "))}</span>
        <button id="pwa-card-audio-btn" class="btn btn-ghost btn-sm" type="button" data-play-url="${escapeHTML(aUrl)}" data-tts="${escapeHTML(h.literal)}">🔊 Ouvir (E/R)</button>
      </div>
      ${showZy && (h.zhuyin_readings || []).length ? `<div class="zhuyin-line">${escapeHTML(h.zhuyin_readings.join(" · "))}</div>` : ""}
      <div class="meanings-box">
        <strong>Significado atômico ${h.decomposition ? "· IDS " + escapeHTML(h.decomposition) : ""}</strong>
        <ul>${(h.meanings_en || []).slice(0, 5).map((m) => `<li>${escapeHTML(m)}</li>`).join("")}</ul>
      </div>
      ${svgHTML}
      ${confHTML}
      <div id="pwa-study-examples-slot">${renderExamplesHTML(sc.Examples)}</div>
    `;
  } else if (sc.Vocab) {
    const v = sc.Vocab;
    const aUrl = storageAudioURL(v.AudioStorageKey);
    const isAudioFront = sc.Card.Facet === "audio" && (aUrl || v.Simplified);

    frontHTML = `
      <div class="card-badges">
        <div>
          <span class="badge vocab">PALAVRA · ${escapeHTML(sc.Card.Facet)}</span>
          ${v.HSKLevelMin ? `<span class="badge hsk" style="margin-left:5px;">HSK ${v.HSKLevelMin === 7 ? "7-9" : v.HSKLevelMin}</span>` : ""}
        </div>
        <span class="badge">${escapeHTML(sc.Card.State)}</span>
      </div>
      <div class="card-front">
        ${isAudioFront
          ? `<div class="hint-line">Ouça o áudio e identifique a palavra:</div><div style="margin-top:12px;"><button class="btn btn-blue" type="button" data-play-url="${escapeHTML(aUrl)}" data-tts="${escapeHTML(v.Simplified)}">🔊 Tocar Áudio (E/R)</button></div>`
          : `<div class="word-huge">${escapeHTML(v.Simplified)}</div>${showTrad && v.Traditional && v.Traditional !== v.Simplified ? `<div class="word-trad-sub">${escapeHTML(v.Traditional)}</div>` : ""}`
        }
        ${frontSentence && !isAudioFront ? `<div class="sentence-front">${escapeHTML(frontSentence)} <button class="btn btn-ghost btn-sm" type="button" data-play-url="" data-tts="${escapeHTML(frontSentence)}">🔊</button></div>` : ""}
      </div>
    `;

    const posHTML = (v.PoSTags || []).length
      ? `<div class="pos-list">${v.PoSTags.map((code) => `<span class="pos-chip">${escapeHTML(code)} · ${escapeHTML(POS_LABELS[code] || code)}</span>`).join("")}</div>`
      : "";

    const hanziChips = (v.HanziBreakdown || []).length
      ? `
        <div class="hanzi-chips-row">
          ${v.HanziBreakdown.map((hl) => `
            <button type="button" class="hanzi-chip-btn" data-pleco-word="${escapeHTML(hl.literal)}">
              <span class="hanzi-chip-char">${escapeHTML(hl.literal)}</span>
              <span>${escapeHTML((hl.pinyin_readings || []).slice(0, 1).join(""))}</span>
            </button>
          `).join("")}
        </div>
      `
      : "";

    backHTML = `
      <div style="text-align:center; margin-bottom:8px;"><span class="word-huge" data-pleco-text tabindex="0">${escapeHTML(v.Simplified)}</span></div>
      ${isAudioFront && frontSentence ? `<div class="example-zh-row">
        <span class="example-zh" data-pleco-text tabindex="0">${escapeHTML(frontSentence)}</span>
        <button class="btn btn-ghost btn-sm" type="button" data-play-url="" data-tts="${escapeHTML(frontSentence)}" aria-label="Ouvir frase">🔊</button>
      </div>` : ""}
      <div class="pinyin-row">
        <span>${renderColoredPinyin(v.Pinyin, v.PinyinNumbered)}</span>
        <button id="pwa-card-audio-btn" class="btn btn-ghost btn-sm" type="button" data-play-url="${escapeHTML(aUrl)}" data-tts="${escapeHTML(v.Simplified)}">🔊 Ouvir (E/R)</button>
      </div>
      ${showZy && v.Zhuyin ? `<div class="zhuyin-line">${escapeHTML(v.Zhuyin)}</div>` : ""}
      ${posHTML}
      <div class="meanings-box">
        <strong>Definições</strong>
        <ul>${(v.MeaningsEN || []).slice(0, 6).map((m) => `<li>${escapeHTML(m)}</li>`).join("")}</ul>
        ${sc.Sentence?.SourceTitle ? `<div style="margin-top:6px; font-size:11.5px; color: var(--muted);">Fonte minerada: ${escapeHTML(sc.Sentence.SourceTitle)}</div>` : ""}
      </div>
      ${hanziChips}
      <div id="pwa-study-examples-slot">${renderExamplesHTML(sc.Examples)}</div>
    `;
  }

  stage.innerHTML = `
    <div class="flashcard">
      ${frontHTML}
      ${!revealed ? `
        <div class="bottom-dock">
          <button id="pwa-reveal-btn" class="btn btn-primary btn-full" type="button" data-gamepad-grade style="padding:13px;">Mostrar Resposta (Espaço / F) <kbd class="gamepad-hint gamepad-study-command">A B X Y</kbd></button>
        </div>
      ` : `
        <div class="card-back">${backHTML}</div>
        <div class="bottom-dock">
          ${previews ? `
            <div class="rating-bar">
            ${previews.map((p, idx) => `
              <button id="pwa-rate-${idx + 1}" class="rate-btn rate-${idx + 1}" type="button" data-rate="${p.rating}" data-gamepad-grade>
                <small style="font-size:9.5px; opacity:0.65;">${idx + 1} · ${handKeys[idx]}</small>
                <kbd class="gamepad-hint gamepad-study-command">${ratingButtons[idx]}</kbd>
                <strong>${escapeHTML(p.label)}</strong>
                <span>${escapeHTML(p.interval_label)}</span>
              </button>
            `).join("")}
            </div>
          ` : '<div class="msg-err" role="status">Motor FSRS indisponível. Recarregue o app para tentar novamente.</div>'}
        </div>
      `}
    </div>
  `;

  const revealBtn = $("pwa-reveal-btn");
  if (revealBtn) {
    revealBtn.addEventListener("click", () => {
      revealed = true;
      renderStage();
      playCurrentStudyAudio();
    });
  }

  const animBtn = $("pwa-anim-svg");
  if (animBtn) animBtn.addEventListener("click", () => animateSVG("pwa-hanzi-svg"));

  for (const aBtn of stage.querySelectorAll("[data-play-url]")) {
    aBtn.addEventListener("click", () => playAudioWithFallback(aBtn.dataset.playUrl, aBtn.dataset.tts));
  }
  for (const rBtn of stage.querySelectorAll("[data-rate]")) {
    rBtn.addEventListener("click", () => submitReview(sc, Number(rBtn.dataset.rate)));
  }

  const confForm = $("pwa-conf-form");
  if (confForm && isHanzi) {
    confForm.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (!navigator.onLine) {
        setBanner($("pwa-conf-msg"), "Conecte-se à internet para salvar sósias pessoais.", "err");
        return;
      }
      const hanziB = $("pwa-conf-char").value.trim();
      const notePT = $("pwa-conf-note").value.trim();
      try {
        const added = await callSupabaseRPC("add_mobile_confusable", {
          p_hanzi_a: sc.Hanzi.literal,
          p_hanzi_b: hanziB,
          p_note_pt: notePT,
        });
        const confusable = { literal: added.hanzi_b, pinyin: "", meaning: "", note_pt: added.note_pt };
        await queueStudyWrite(async () => {
          const studyCard = cards.find((item) => item.Card.ID === sc.Card.ID);
          if (!studyCard) return;
          await idbAddCardConfusable(studyCard.Card.ID, confusable);
          studyCard.Confusables = [confusable, ...(studyCard.Confusables || [])];
          if (currentCard === studyCard) renderStage();
        });
      } catch (err) {
        setBanner($("pwa-conf-msg"), err.message, "err");
      }
    });
  }

  if (revealed) hydrateStudyCardExamples(sc);
}

function renderHSKList() {
  const container = $("hsk-list");
  if (!container) return;
  if (!Array.isArray(hskProgress) || hskProgress.length === 0) {
    container.innerHTML = `<p style="color:var(--muted); font-size:13px;">Sincronize para ver seu progresso New HSK.</p>`;
    return;
  }
  container.innerHTML = hskProgress
    .map((lvl) => {
      const hp = lvl.total_hanzi ? Math.min(100, Math.round((lvl.unlocked_hanzi * 100) / lvl.total_hanzi)) : 0;
      const vp = lvl.total_vocab ? Math.min(100, Math.round((lvl.unlocked_vocab * 100) / lvl.total_vocab)) : 0;
      return `
        <div class="hsk-card">
          <div style="display:flex; justify-content:space-between; align-items:center; margin-bottom:6px;">
            <strong style="color:#fde68a;">${escapeHTML(lvl.label)}</strong>
            <span class="badge">${lvl.unlocked_hanzi}/${lvl.total_hanzi} Hanzi</span>
          </div>
          <div style="font-size:12px; color:var(--muted);">Hanzi no SRS: ${lvl.unlocked_hanzi} / ${lvl.total_hanzi}</div>
          <div class="progress-track"><div class="progress-fill-hanzi" style="width:${hp}%"></div></div>
          <div style="font-size:12px; color:var(--muted); margin-top:6px;">Palavras no SRS: ${lvl.unlocked_vocab} / ${lvl.total_vocab}</div>
          <div class="progress-track"><div class="progress-fill-vocab" style="width:${vp}%"></div></div>
          <div class="hsk-actions">
            <button class="btn btn-blue btn-sm" type="button" data-unlock-lvl="${lvl.level}" data-unlock-target="hanzi">+10 Hanzi</button>
            <button class="btn btn-ghost btn-sm" type="button" data-unlock-lvl="${lvl.level}" data-unlock-target="vocab">+10 Palavras</button>
          </div>
        </div>
      `;
    })
    .join("");

  for (const btn of container.querySelectorAll("[data-unlock-lvl]")) {
    btn.addEventListener("click", async () => {
      if (!navigator.onLine) {
        setBanner($("hsk-msg"), "Você precisa estar online para destravar novos lotes no Supabase.", "err");
        return;
      }
      btn.disabled = true;
      try {
        const res = await callSupabaseRPC("unlock_mobile_hsk_batch", {
          p_level: Number(btn.dataset.unlockLvl),
          p_target: btn.dataset.unlockTarget,
          p_batch: 10,
        });
        setBanner($("hsk-msg"), `Destravado: +${res.hanzi_created} Hanzi e +${res.vocab_created} Palavras! Baixando pacote...`, "ok");
        await runBundleDownload(true);
      } catch (err) {
        setBanner($("hsk-msg"), err.message, "err");
      } finally {
        btn.disabled = false;
      }
    });
  }
}

function normalizedSettingsDefaults(base = {}) {
  return {
    ...base,
    DailyNewHanziLimit: Math.max(0, Math.min(200, Math.round(Number(base.DailyNewHanziLimit ?? 10)))),
    DailyNewVocabLimit: Math.max(0, Math.min(200, Math.round(Number(base.DailyNewVocabLimit ?? 15)))),
    DailyReviewLimit: Math.max(10, Math.min(2000, Math.round(Number(base.DailyReviewLimit ?? 200)))),
    DesiredRetention: Math.max(0.75, Math.min(0.97, Number(base.DesiredRetention ?? 0.9))),
    HanziUnlockMinStab: Math.max(0, Math.min(365, Number(base.HanziUnlockMinStab ?? 1))),
    EnforceHanziFirstGate: base.EnforceHanziFirstGate !== false,
    ShowTraditional: base.ShowTraditional !== false,
    ShowZhuyin: Boolean(base.ShowZhuyin),
  };
}

function populateSettingsForm() {
  const cur = normalizedSettingsDefaults(settings || {});
  if ($("cfg-daily-hanzi")) $("cfg-daily-hanzi").value = String(cur.DailyNewHanziLimit);
  if ($("cfg-daily-vocab")) $("cfg-daily-vocab").value = String(cur.DailyNewVocabLimit);
  if ($("cfg-daily-reviews")) $("cfg-daily-reviews").value = String(cur.DailyReviewLimit);
  if ($("cfg-retention")) $("cfg-retention").value = cur.DesiredRetention.toFixed(2);
  if ($("cfg-min-stab")) $("cfg-min-stab").value = String(cur.HanziUnlockMinStab);
  if ($("cfg-hanzi-gate")) $("cfg-hanzi-gate").checked = cur.EnforceHanziFirstGate;
  if ($("cfg-show-trad")) $("cfg-show-trad").checked = cur.ShowTraditional;
  if ($("cfg-show-zhuyin")) $("cfg-show-zhuyin").checked = cur.ShowZhuyin;
}

async function saveSettingsPatch(patch, feedbackEl = $("cfg-settings-msg")) {
  const userID = getSession()?.user_id || "";
  const next = normalizedSettingsDefaults({ ...(settings || {}), UserID: userID || settings?.UserID || "", ...patch });
  settings = next;
  await idbSetMeta("settings", next);
  await idbSetMeta("pending_settings", { user_id: userID, settings: next });
  populateSettingsForm();
  pickAndRenderNext();
  await updateSyncPanel();

  if (!navigator.onLine) {
    setBanner(feedbackEl, "✓ Salvo localmente (sobe ao conectar).", "ok");
    return;
  }
  try {
    await saveUserSettingsOnline(next);
    await idbSetMeta("pending_settings", null);
    await updateSyncPanel();
    setBanner(feedbackEl, "✓ Salvo e sincronizado com o PC!", "ok");
  } catch (err) {
    setBanner(feedbackEl, `✓ Salvo localmente (sync pendente: ${err.message}).`, "err");
  }
}

function bindSettingsForm() {
  $("btn-save-pwa-settings")?.addEventListener("click", async () => {
    const patch = {
      DailyNewHanziLimit: Number($("cfg-daily-hanzi")?.value ?? 10),
      DailyNewVocabLimit: Number($("cfg-daily-vocab")?.value ?? 15),
      DailyReviewLimit: Number($("cfg-daily-reviews")?.value ?? 200),
      DesiredRetention: Number($("cfg-retention")?.value ?? 0.9),
      HanziUnlockMinStab: Number($("cfg-min-stab")?.value ?? 1),
      EnforceHanziFirstGate: Boolean($("cfg-hanzi-gate")?.checked),
      ShowTraditional: Boolean($("cfg-show-trad")?.checked),
      ShowZhuyin: Boolean($("cfg-show-zhuyin")?.checked),
    };
    await saveSettingsPatch(patch, $("cfg-settings-msg"));
  });

  for (const btn of document.querySelectorAll("[data-quick-limit]")) {
    btn.addEventListener("click", async () => {
      const [kind, deltaRaw] = String(btn.dataset.quickLimit || "").split(":");
      const delta = Number(deltaRaw) || 10;
      const cur = normalizedSettingsDefaults(settings || {});
      const patch = {};
      if (kind === "hanzi" || kind === "both") patch.DailyNewHanziLimit = cur.DailyNewHanziLimit + delta;
      if (kind === "vocab" || kind === "both") patch.DailyNewVocabLimit = cur.DailyNewVocabLimit + delta;
      await saveSettingsPatch(patch, $("cfg-settings-msg"));
    });
  }
}

async function init() {
  loadConfig();
  loadSession();
  updateNetPill();
  bindBottomNav();
  $("pwa-review-undo").addEventListener("click", () => resolveStudyDraft(true));
  $("pwa-review-confirm").addEventListener("click", () => resolveStudyDraft(false));
  $("gamepad-menu").addEventListener("click", (event) => {
    const item = event.target.closest("[data-gamepad-tab]");
    if (!item) return;
    switchTab(item.dataset.gamepadTab);
    if (item.dataset.gamepadMode) selectStudyMode(item.dataset.gamepadMode);
  });
  bindGamepad({
    ready: () => !($("view-app").classList.contains("hidden")),
    study: () => activeTab === "study" ? {
      answer: (rating) => {
        if (!currentCard || savingReview) return;
        if (!revealed) $("pwa-reveal-btn")?.click();
        else submitReview(currentCard, rating);
      },
      audio: playCurrentStudyAudio,
      undo: () => resolveStudyDraft(true),
    } : null,
    game: () => activeTab === "games" && gamesModule?.gamepad?.active() ? gamesModule.gamepad : null,
    plecoAudio: (layer) => {
      const btn = (layer || document).querySelector("[data-pleco-speak], .dict-audio-btn");
      if (btn) {
        btn.click();
        return true;
      }
      return false;
    },
    close: (layer) => {
      if (layer?.id === "pwa-pleco-overlay") return closePlecoOverlay();
      if (layer?.id === "pwa-drawer") return closeDrawer();
      if (layer?.id === "pwa-study-popover") return showStudyModes(false);
      if (layer?.id === "pwa-chat-popover") return layer.classList.add("hidden");
      if (layer) return layer.querySelector("[data-gamepad-close], button[aria-label^=Fechar], button[title^=Fechar]")?.click();
      if (activeTab !== "home") switchTab("home");
    },
  });

  window.addEventListener("online", () => {
    updateNetPill();
    if (getSession()) syncPendingOnlyInBackground(true);
  });
  window.addEventListener("offline", updateNetPill);

  for (const btn of document.querySelectorAll(".bnav-btn[data-tab]")) {
    btn.addEventListener("click", () => {
      if (btn.dataset.tab === "study") {
        if (activeTab === "study") {
          showStudyModes($("pwa-study-popover").classList.contains("hidden"));
          return;
        }
      }
      if (btn.dataset.tab === "charai" && activeTab === "charai") {
        $("pwa-chat-popover")?.classList.toggle("hidden");
        return;
      }
      switchTab(btn.dataset.tab);
    });
  }
  $("pwa-chat-popover")?.addEventListener("click", async (e) => {
    const item = e.target.closest("[data-pwa-chat-pop]");
    if (!item) return;
    $("pwa-chat-popover")?.classList.add("hidden");
    const act = item.dataset.pwaChatPop;
    if (act === "charai") switchTab("charai");
    else if (act === "tutor") switchTab("tutor");
    else if (act === "new-thread") await charAIModule?.openNewThreadModal?.();
    else if (act === "personas") await charAIModule?.openPersonasModal?.();
    else if (act === "options") await charAIModule?.openOptionsModal?.();
  });
  document.addEventListener("click", (e) => {
    if (!e.target.closest("#pwa-chat-popover") && !e.target.closest('.bnav-btn[data-tab="charai"]')) {
      $("pwa-chat-popover")?.classList.add("hidden");
    }
    if (!e.target.closest('#pwa-study-popover, .bnav-btn[data-tab="study"]')) showStudyModes(false);
  });
  for (const dBtn of document.querySelectorAll(".pwa-drawer-item[data-tab]")) {
    dBtn.addEventListener("click", () => {
      if (dBtn.dataset.tab === "study") selectStudyMode("all");
      switchTab(dBtn.dataset.tab);
    });
  }
  $("btn-pwa-menu")?.addEventListener("click", toggleDrawer);
  $("pwa-drawer-close")?.addEventListener("click", closeDrawer);
  $("pwa-drawer-backdrop")?.addEventListener("click", closeDrawer);

  $("btn-pwa-pleco-search")?.addEventListener("click", triggerPlecoQuickSearch);
  $("pwa-pleco-close")?.addEventListener("click", closePlecoOverlay);
  $("pwa-pleco-overlay-backdrop")?.addEventListener("click", closePlecoOverlay);
  $("pwa-pleco-mode-btn")?.addEventListener("click", () => {
    const next = getPlecoMode() === "overlay" ? "page" : "overlay";
    setPlecoMode(next);
    if (next === "page") {
      const q = ($("pwa-pleco-quick-q")?.value || "").trim();
      closePlecoOverlay();
      switchTab("dict");
      if (q && $("dict-pwa-q")) {
        $("dict-pwa-q").value = q;
        dictModule?.refresh();
      }
    }
  });
  for (const mb of document.querySelectorAll("[data-pwa-pleco-mode]")) {
    mb.addEventListener("click", () => setPlecoMode(mb.dataset.pwaPlecoMode));
  }
  $("pwa-pleco-quick-q")?.addEventListener("input", () => {
    plecoRevision++;
    clearTimeout(plecoOverlayTimer);
    plecoOverlayTimer = setTimeout(runPlecoOverlaySearch, 180);
  });
  $("pwa-pleco-quick-q")?.addEventListener("keydown", (e) => {
    if (imeModule?.isComposing?.()) return;
    if (e.key === "Enter" && plecoOverlayHits[0]) {
      e.preventDefault();
      dictModule?.openEntryInto(
        $("pwa-pleco-overlay-detail"),
        plecoOverlayHits[0],
        "",
        () => {
          $("pwa-pleco-overlay-detail")?.classList.add("hidden");
        },
        "",
        plecoOverlayVariant
      );
    }
  });
  $("pwa-pleco-quick-results")?.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-pwa-ov-hit]");
    if (!btn) return;
    const hit = plecoOverlayHits[Number(btn.dataset.pwaOvHit)];
    if (hit) {
      dictModule?.openEntryInto(
        $("pwa-pleco-overlay-detail"),
        hit,
        "",
        () => {
          $("pwa-pleco-overlay-detail")?.classList.add("hidden");
        },
        "",
        plecoOverlayVariant
      );
    }
  });
  syncPlecoModeUI();
  bindPlecoContext(openPlecoContext);

  document.addEventListener("keydown", (e) => {
    if ($("gamepad-menu").open) return;
    const isCtrlSpace = e.ctrlKey && !e.altKey && !e.metaKey && e.code === "Space";
    const isCtrlK = e.ctrlKey && !e.altKey && !e.metaKey && (e.key || "").toLowerCase() === "k";
    if (isCtrlSpace || isCtrlK) {
      if (getSession()) {
        e.preventDefault();
        e.stopPropagation();
        triggerPlecoQuickSearch();
      }
      return;
    }

    if (e.key === "Escape" && isPlecoOverlayOpen() && !imeModule?.isComposing?.()) {
      e.preventDefault();
      closePlecoOverlay();
      return;
    }

    if (e.ctrlKey || e.altKey || e.metaKey) return;
    if (imeModule?.isComposing?.()) return;
    if (!$("pwa-study-popover").classList.contains("hidden")) {
      if (e.key === "Escape") {
        showStudyModes(false);
        document.querySelector('.bnav-btn[data-tab="study"]')?.focus();
      }
      return;
    }
    const tag = e.target?.tagName || "";
    const isTyping = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || e.target?.isContentEditable;

    if (e.key === "Tab" && !isTyping) {
      e.preventDefault();
      toggleDrawer();
      return;
    }
    if (e.key === "Escape" && isDrawerOpen()) {
      e.preventDefault();
      closeDrawer();
      return;
    }
    if (isTyping || e.target?.closest?.("#pwa-bottom-nav") || isDrawerOpen() || isPlecoOverlayOpen()) return;

    if (activeTab === "study" && currentCard) {
      if (e.repeat) return;
      const k = (e.key || "").toLowerCase();
      if (!revealed && (e.code === "Space" || e.key === "Enter" || k === "f")) {
        e.preventDefault();
        $("pwa-reveal-btn")?.click();
        return;
      }
      if (k === "e" || k === "r") {
        e.preventDefault();
        playCurrentStudyAudio();
        return;
      }
      if (k === "w") {
        if (activeMode === "audio" && !revealed) return;
        const ex = currentCard.Sentence?.ChineseText || currentCard.Examples?.[0]?.chinese_text;
        if (ex) {
          e.preventDefault();
          playAudioWithFallback("", toSimplified(ex));
        }
        return;
      }
      if (revealed && k === "q" && $("pwa-hanzi-svg")) {
        e.preventDefault();
        animateSVG("pwa-hanzi-svg");
        return;
      }
      const rMap = { "1": 1, a: 1, "2": 2, s: 2, "3": 3, d: 3, "4": 4, f: 4 };
      if (revealed && rMap[k]) {
        e.preventDefault();
        $(`pwa-rate-${rMap[k]}`)?.click();
      }
      return;
    }

    if (activeTab === "games") {
      gamesModule?.handleKey?.(e);
    }
  });

  for (const btn of document.querySelectorAll(".pwa-mode-btn")) {
    btn.addEventListener("click", () => selectStudyMode(btn.dataset.mode || "all"));
  }

  $("login-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    saveConfig({
      supabaseUrl: $("inp-sb-url").value,
      supabaseAnonKey: $("inp-sb-key").value,
      audioBucket: $("inp-sb-bucket").value,
    });
    const btn = $("btn-login");
    btn.disabled = true;
    setBanner($("login-msg"), "", "");
    try {
      await signInPassword($("inp-email").value.trim(), $("inp-password").value);
      await initLearningLibrary();
      await loadCachedStudy();
      showView(true);
      await syncNow(true);
    } catch (err) {
      setBanner($("login-msg"), err.message, "err");
    } finally {
      btn.disabled = false;
    }
  });

  $("btn-download-bundle").addEventListener("click", () => syncNow(true));
  $("btn-sync-now").addEventListener("click", () => syncNow(true));
  $("btn-quick-sync").addEventListener("click", () => syncNow(false));

  $("btn-download-dict")?.addEventListener("click", async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    try {
      const hskMax = Number($("sel-pack-hsk")?.value || 3);
      await downloadOfflineDictionaryPack({ hskMax, onProgress: showProgress });
      dictModule?.invalidateCache?.();
      setTimeout(hideProgress, 2000);
      await refreshOfflineModules();
      await updateSyncPanel();
      setBanner($("sync-msg"), "Pacote de Dicionário, Leitor i+1 e Jogos salvo para uso offline!", "ok");
    } catch (err) {
      hideProgress();
      setBanner($("sync-msg"), "Erro ao baixar dicionário: " + err.message, "err");
    } finally {
      btn.disabled = false;
    }
  });

  $("btn-logout").addEventListener("click", () => performLogout("local"));
  $("btn-logout-all")?.addEventListener("click", () => performLogout("global"));
  $("btn-drawer-logout")?.addEventListener("click", () => performLogout("global"));

  $("btn-show-forgot")?.addEventListener("click", () => {
    const emailVal = $("inp-email")?.value?.trim() || "";
    if (emailVal && $("inp-forgot-email")) $("inp-forgot-email").value = emailVal;
    setBanner($("forgot-msg"), "", "");
    setBanner($("login-msg"), "", "");
    showLoginMode("forgot");
    $("inp-forgot-email")?.focus();
  });

  $("btn-back-login")?.addEventListener("click", () => {
    setBanner($("forgot-msg"), "", "");
    showLoginMode("login");
    $("inp-email")?.focus();
  });

  $("btn-cancel-reset")?.addEventListener("click", () => {
    recoveryToken = "";
    setBanner($("reset-msg"), "", "");
    showLoginMode("login");
  });

  $("forgot-form")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    saveConfig({
      supabaseUrl: $("inp-sb-url").value,
      supabaseAnonKey: $("inp-sb-key").value,
      audioBucket: $("inp-sb-bucket").value,
    });
    const btn = $("btn-send-reset");
    btn.disabled = true;
    setBanner($("forgot-msg"), "", "");
    try {
      await requestPasswordReset($("inp-forgot-email").value);
      setBanner($("forgot-msg"), "Se este e-mail estiver cadastrado, enviamos um link de recuperação. Confira sua caixa de entrada e spam.", "ok");
    } catch (err) {
      setBanner($("forgot-msg"), err.message, "err");
    } finally {
      btn.disabled = false;
    }
  });

  $("reset-password-form")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const p1 = $("inp-new-password").value;
    const p2 = $("inp-new-password-confirm").value;
    if (p1.length < 6) {
      setBanner($("reset-msg"), "A nova senha deve ter pelo menos 6 caracteres.", "err");
      return;
    }
    if (p1 !== p2) {
      setBanner($("reset-msg"), "As senhas não coincidem.", "err");
      return;
    }
    const btn = $("btn-save-new-password");
    btn.disabled = true;
    setBanner($("reset-msg"), "", "");
    try {
      await updatePasswordWithToken(recoveryToken, p1);
      recoveryToken = "";
      $("inp-new-password").value = "";
      $("inp-new-password-confirm").value = "";
      showLoginMode("login");
      setBanner($("login-msg"), "Senha atualizada! Entre com sua nova senha.", "ok");
    } catch (err) {
      setBanner($("reset-msg"), err.message, "err");
    } finally {
      btn.disabled = false;
    }
  });

  imeModule = initOfflineIME({ getCards: () => cards });
  window.addEventListener("mlab:pwa-dom-updated", () => imeModule?.syncUI());

  dictModule = initDictionaryModule({
    getCards: () => cards,
    playAudio: playAudioWithFallback,
    mineHanzi: mineHanziOfflineAware,
    mineVocab: mineVocabOfflineAware,
  });
  gamesModule = initGamesModule({
    getCards: () => cards,
    playAudio: playAudioWithFallback,
    mineHanzi: mineHanziOfflineAware,
    mineVocab: mineVocabOfflineAware,
    onLibraryChange,
  });
  readerModule = initReaderModule({
    getKnowledge: () => studyKnowledge(cards, settings, studyState),
    playAudio: playAudioWithFallback,
    mineHanzi: mineHanziOfflineAware,
    mineVocab: mineVocabOfflineAware,
    onLibraryChange,
  });
  charAIModule = initCharAIModule({
    openPlecoQuery: (text, trigger) => openPlecoContext(plecoContext(text), trigger),
    playAudio: playAudioWithFallback,
    openInReader: async (text) => {
      switchTab("reader");
      await readerModule?.openText?.(text, "Trecho do Char AI");
    },
    getDefaultUserName: () => {
      const email = String(getSession()?.email || "").trim();
      const at = email.indexOf("@");
      return at > 0 ? email.slice(0, at) : (email || "Usuário");
    },
  });

  tutorModule = initTutorModule({
    onOpenTab: (tab) => switchTab(tab),
    onSyncRequested: () => {
      updateSyncPanel();
      if (navigator.onLine) syncPendingOnlyInBackground(true);
    },
  });
  grammarModule = initGrammarModule({
    getTutorConfig: () => tutorModule?.getConfig?.(),
    playAudio: playPronunciation,
    onSyncRequested: () => {
      updateSyncPanel();
      if (navigator.onLine) syncPendingOnlyInBackground(true);
    },
  });
  mediaModule = initMediaModule({
    playAudio: playPronunciation,
    onLibraryChange: () => {
      updateSyncPanel();
      if (navigator.onLine) syncPendingOnlyInBackground(true);
    },
    openReader: async (text) => {
      switchTab("reader");
      await readerModule?.openText?.(text, "Letra de música/vídeo");
    },
  });

  // Theme toggle (dark <-> warm paper)
  const applyPWATheme = (t) => {
    const next = t === "paper" ? "paper" : "dark";
    document.documentElement.dataset.theme = next;
    try { localStorage.setItem("mlab_theme", next); } catch {}
    const btn = $("btn-pwa-theme-toggle");
    if (btn) {
      btn.textContent = next === "paper" ? "🌙 Modo Escuro" : "📜 Papel Quente";
      btn.setAttribute("aria-pressed", String(next === "paper"));
    }
  };
  applyPWATheme(document.documentElement.dataset.theme || "dark");
  $("btn-pwa-theme-toggle")?.addEventListener("click", () => {
    applyPWATheme(document.documentElement.dataset.theme === "paper" ? "dark" : "paper");
  });

  await loadGoFSRS();

  bindSettingsForm();
  await initLearningLibrary();
  await loadCachedStudy();
  await refreshOfflineModules();

  const recovery = consumeAuthRecoveryHash();
  if (recovery) {
    showView(false);
    if (recovery.error) {
      showLoginMode("forgot");
      setBanner($("forgot-msg"), recovery.error, "err");
    } else {
      recoveryToken = recovery.accessToken;
      showLoginMode("reset");
    }
    return;
  }

  if (!getSession()) {
    showLoginMode("login");
    showView(false);
    return;
  }

  showView(true);
  await updateSyncPanel();
  renderHSKList();

  if (cards.length === 0 && navigator.onLine) {
    await syncNow(true);
  } else {
    pickAndRenderNext();
    switchTab("home");
    if (navigator.onLine) {
      syncPendingOnlyInBackground(true);
    }
  }

  if (location.hash && !location.hash.startsWith("#setup=")) {
    const params = new URLSearchParams(location.hash.slice(1));
    const deepLink = {
      thread: params.get("thread") || "",
      sentence: params.get("sentence") || "",
      word: params.get("word") || "",
      lens: params.get("lens") || "",
      source: params.get("source") || "",
    };
    if (deepLink.thread || deepLink.sentence || deepLink.word || deepLink.lens) {
      await tutorModule?.openDeepLink?.(deepLink);
      switchTab("tutor");
      history.replaceState(null, "", location.pathname + location.search);
    }
  }
}

init();
