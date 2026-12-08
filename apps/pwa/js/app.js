import {
  $,
  POS_LABELS,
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
  getEligibleCards,
  getPreviewsForCard,
  loadGoFSRS,
  renderColoredPinyin,
} from "./fsrs.js";
import {
  idbAddPendingReview,
  idbGetAll,
  idbGetMeta,
  idbPutCard,
} from "./idb.js";
import {
  callSupabaseRPC,
  downloadOfflineBundle,
  downloadOfflineDictionaryPack,
  signInPassword,
  storageAudioURL,
  syncPendingMines,
  syncPendingReviews,
} from "./supabase.js";
import { initDictionaryModule } from "./dictionary.js";
import { initGamesModule } from "./games.js";

let dictModule = null;
let gamesModule = null;

let settings = null;
let cards = [];
let hskProgress = [];
let activeMode = "all";
let currentCard = null;
let revealed = false;
let shownAt = Date.now();
let activeAudio = null;
let strokeTimer = null;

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
  const el = $("pwa-net-pill");
  if (!el) return;
  if (navigator.onLine) {
    el.textContent = "🟢 Online";
    el.className = "net-pill online";
  } else {
    el.textContent = "✈️ Offline";
    el.className = "net-pill offline";
  }
}

async function updateSyncPanel() {
  const [pending, pendingMines, dictMeta] = await Promise.all([
    idbGetAll("pending_reviews"),
    idbGetAll("pending_mines"),
    idbGetMeta("dict_pack_meta"),
  ]);
  const cnt = pending.length + pendingMines.length;
  const session = getSession();
  if ($("tab-pending-cnt")) $("tab-pending-cnt").textContent = String(cnt);
  if ($("sync-pending-cnt")) $("sync-pending-cnt").textContent = String(cnt);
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
  for (const b of document.querySelectorAll(".tab-btn")) {
    b.classList.toggle("active", b.dataset.tab === tabName);
  }
  $("pane-study").classList.toggle("hidden", tabName !== "study");
  $("pane-dict")?.classList.toggle("hidden", tabName !== "dict");
  $("pane-games")?.classList.toggle("hidden", tabName !== "games");
  $("pane-hsk").classList.toggle("hidden", tabName !== "hsk");
  $("pane-sync").classList.toggle("hidden", tabName !== "sync");

  if (tabName === "dict") dictModule?.refresh();
  if (tabName === "games") gamesModule?.start();
}

function showView(isLoggedIn) {
  $("view-login").classList.toggle("hidden", isLoggedIn);
  $("view-app").classList.toggle("hidden", !isLoggedIn);
}

function speakMandarinTTS(text) {
  if (!text || !("speechSynthesis" in window)) return;
  try {
    window.speechSynthesis.cancel();
    const u = new SpeechSynthesisUtterance(text);
    u.lang = "zh-CN";
    u.rate = 0.88;
    window.speechSynthesis.speak(u);
  } catch {
    // Ignore speech synthesis restrictions
  }
}

function playAudioWithFallback(url, ttsText) {
  if (activeAudio) {
    activeAudio.pause();
    activeAudio = null;
  }
  if (url) {
    const a = new Audio(url);
    activeAudio = a;
    a.play().catch(() => speakMandarinTTS(ttsText));
    a.onerror = () => speakMandarinTTS(ttsText);
    return;
  }
  speakMandarinTTS(ttsText);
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
  return `
    <div class="examples-box">
      <strong style="font-size:13px;">Frases Reais (Tatoeba)</strong>
      ${examples.slice(0, 2).map((ex) => `
        <div class="example-item">
          <div class="example-zh">${escapeHTML(ex.chinese_text)}</div>
          ${ex.pinyin_text ? `<div class="example-py">${escapeHTML(ex.pinyin_text)}</div>` : ""}
          ${ex.translation_pt
            ? `<div class="example-tr"><strong style="color:#86efac;">PT:</strong> ${escapeHTML(ex.translation_pt)}</div>`
            : ex.translation_en ? `<div class="example-tr"><strong style="color:#93c5fd;">EN:</strong> ${escapeHTML(ex.translation_en)}</div>` : ""}
        </div>
      `).join("")}
    </div>
  `;
}

function pickAndRenderNext() {
  const q = getEligibleCards(cards, activeMode);
  if ($("tab-queue-cnt")) $("tab-queue-cnt").textContent = String(q.length);
  currentCard = q[0] || null;
  revealed = false;
  shownAt = Date.now();
  clearInterval(strokeTimer);
  renderStage();
}

async function runBundleDownload(includeAudio = true) {
  const res = await downloadOfflineBundle({
    currentCards: cards,
    currentSettings: settings,
    includeAudio,
    onProgress: showProgress,
  });
  settings = res.settings;
  hskProgress = res.hskProgress;
  cards = res.cards;
  showProgress(`Pronto! ${cards.length} cards offline salvos.`, 100);
  setTimeout(hideProgress, 2000);
  await updateSyncPanel();
  renderHSKList();
  pickAndRenderNext();
}

async function syncNow(includeAudio = true) {
  if (!navigator.onLine) {
    setBanner($("pwa-study-banner"), "Sem internet: suas revisões estão seguras no aparelho e sobem depois.", "err");
    return;
  }
  try {
    const pending = await idbGetAll("pending_reviews");
    const pendingMines = await idbGetAll("pending_mines");
    if (pending.length > 0 || pendingMines.length > 0) {
      showProgress(`Enviando ${pending.length} revisões e ${pendingMines.length} itens minerados...`, 35);
      if (pending.length > 0) await syncPendingReviews();
      if (pendingMines.length > 0) await syncPendingMines();
    }
    await runBundleDownload(includeAudio);
    setBanner($("sync-msg"), "Sincronizado direto com o Supabase Cloud!", "ok");
    setBanner($("pwa-study-banner"), "", "");
  } catch (err) {
    hideProgress();
    setBanner($("sync-msg"), "Erro no sync: " + err.message, "err");
    setBanner($("pwa-study-banner"), "Sync pendente: " + err.message, "err");
    await updateSyncPanel();
  }
}

async function syncPendingOnlyInBackground() {
  try {
    const pushedRev = await syncPendingReviews();
    const pushedMines = await syncPendingMines();
    if (pushedRev > 0 || pushedMines > 0) {
      await updateSyncPanel();
    }
  } catch {
    // Keeps pending items safely in IndexedDB
  }
}

async function submitReview(rating) {
  if (!currentCard || rating < 1 || rating > 4) return;
  const sc = currentCard;
  const now = new Date();
  const durationMs = Math.max(0, Date.now() - shownAt);
  const logID = makeUUID();

  const stateBefore = sc.Card.State;
  const stabBefore = sc.Card.Stability;
  const diffBefore = sc.Card.Difficulty;

  const revLog = applyFSRSReview(sc, rating, now, durationMs, settings);

  await idbPutCard(sc);
  await idbAddPendingReview({
    log_id: logID,
    card_id: sc.Card.ID,
    rating,
    duration_ms: durationMs,
    reviewed_at: now.toISOString(),
    state: sc.Card.State,
    due_at: sc.Card.DueAt,
    stability: sc.Card.Stability,
    difficulty: sc.Card.Difficulty,
    elapsed_days: revLog?.ElapsedDays ?? sc.Card.ElapsedDays,
    scheduled_days: revLog?.ScheduledDays ?? sc.Card.ScheduledDays,
    reps: sc.Card.Reps,
    lapses: sc.Card.Lapses,
    learning_step: sc.Card.LearningStep,
    state_before: stateBefore,
    stability_before: stabBefore,
    difficulty_before: diffBefore,
  });

  await updateSyncPanel();
  pickAndRenderNext();
  if (navigator.onLine) {
    syncPendingOnlyInBackground();
  }
}

function renderStage() {
  const stage = $("pwa-stage");
  if (!stage) return;

  if (!currentCard) {
    stage.innerHTML = `
      <div class="flashcard" style="text-align:center; padding: 32px 16px;">
        <h2 style="margin-top:0; color: var(--gold);">
          ${cards.length === 0 ? "Pacote offline vazio" : "Fila concluída!"}
        </h2>
        <p style="color: var(--muted); font-size: 13.5px;">
          ${cards.length === 0
            ? 'Toque abaixo para baixar seus cards e áudios do Supabase.'
            : "Todos os cards deste modo já foram revisados até o próximo vencimento. Você pode destravar mais na aba HSK!"}
        </p>
        <button id="pwa-empty-btn" class="btn btn-primary" type="button">
          ${cards.length === 0 ? "📥 Baixar Pacote Offline" : "🔄 Sincronizar Agora"}
        </button>
      </div>
    `;
    const emptyBtn = $("pwa-empty-btn");
    if (emptyBtn) emptyBtn.addEventListener("click", () => syncNow(true));
    return;
  }

  const sc = currentCard;
  const isHanzi = sc.Card.SubjectType === "hanzi" && sc.Hanzi;
  const previews = getPreviewsForCard(sc, settings);
  const showTrad = settings ? settings.ShowTraditional !== false : true;
  const showZy = settings ? Boolean(settings.ShowZhuyin) : false;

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
        ${sc.Sentence?.ChineseText ? `<div class="sentence-front">${escapeHTML(sc.Sentence.ChineseText)}</div>` : ""}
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
            <button id="pwa-anim-svg" class="btn btn-ghost btn-sm" type="button">▶ Animar traços</button>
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
            <div class="confusable-glyph">${escapeHTML(cf.literal)}</div>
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
        <button class="btn btn-ghost btn-sm" type="button" data-play-url="${escapeHTML(aUrl)}" data-tts="${escapeHTML(h.literal)}">🔊 Ouvir</button>
      </div>
      ${showZy && (h.zhuyin_readings || []).length ? `<div class="zhuyin-line">${escapeHTML(h.zhuyin_readings.join(" · "))}</div>` : ""}
      <div class="meanings-box">
        <strong>Significado atômico ${h.decomposition ? "· IDS " + escapeHTML(h.decomposition) : ""}</strong>
        <ul>${(h.meanings_en || []).slice(0, 5).map((m) => `<li>${escapeHTML(m)}</li>`).join("")}</ul>
      </div>
      ${svgHTML}
      ${confHTML}
      ${renderExamplesHTML(sc.Examples)}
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
          ? `<div class="hint-line">Ouça o áudio e identifique a palavra:</div><div style="margin-top:12px;"><button class="btn btn-blue" type="button" data-play-url="${escapeHTML(aUrl)}" data-tts="${escapeHTML(v.Simplified)}">🔊 Tocar Áudio</button></div>`
          : `<div class="word-huge">${escapeHTML(v.Simplified)}</div>${showTrad && v.Traditional && v.Traditional !== v.Simplified ? `<div class="word-trad-sub">${escapeHTML(v.Traditional)}</div>` : ""}`
        }
        ${sc.Sentence?.ChineseText ? `<div class="sentence-front">${escapeHTML(sc.Sentence.ChineseText)}</div>` : ""}
      </div>
    `;

    const posHTML = (v.PoSTags || []).length
      ? `<div class="pos-list">${v.PoSTags.map((code) => `<span class="pos-chip">${escapeHTML(code)} · ${escapeHTML(POS_LABELS[code] || code)}</span>`).join("")}</div>`
      : "";

    const hanziChips = (v.HanziBreakdown || []).length
      ? `
        <div class="hanzi-chips-row">
          ${v.HanziBreakdown.map((hl) => `
            <div class="hanzi-chip-btn">
              <span class="hanzi-chip-char">${escapeHTML(hl.literal)}</span>
              <span>${escapeHTML((hl.pinyin_readings || []).slice(0, 1).join(""))}</span>
            </div>
          `).join("")}
        </div>
      `
      : "";

    backHTML = `
      ${isAudioFront ? `<div style="text-align:center; margin-bottom:8px;"><span class="word-huge">${escapeHTML(v.Simplified)}</span></div>` : ""}
      <div class="pinyin-row">
        <span>${renderColoredPinyin(v.Pinyin, v.PinyinNumbered)}</span>
        <button class="btn btn-ghost btn-sm" type="button" data-play-url="${escapeHTML(aUrl)}" data-tts="${escapeHTML(v.Simplified)}">🔊 Ouvir</button>
      </div>
      ${showZy && v.Zhuyin ? `<div class="zhuyin-line">${escapeHTML(v.Zhuyin)}</div>` : ""}
      ${posHTML}
      <div class="meanings-box">
        <strong>Definições</strong>
        <ul>${(v.MeaningsEN || []).slice(0, 6).map((m) => `<li>${escapeHTML(m)}</li>`).join("")}</ul>
        ${sc.Sentence?.SourceTitle ? `<div style="margin-top:6px; font-size:11.5px; color: var(--muted);">Fonte minerada: ${escapeHTML(sc.Sentence.SourceTitle)}</div>` : ""}
      </div>
      ${hanziChips}
      ${renderExamplesHTML(sc.Examples)}
    `;
  }

  stage.innerHTML = `
    <div class="flashcard">
      ${frontHTML}
      ${!revealed ? `
        <div class="bottom-dock">
          <button id="pwa-reveal-btn" class="btn btn-primary btn-full" type="button" style="padding:13px;">Mostrar Resposta</button>
        </div>
      ` : `
        <div class="card-back">${backHTML}</div>
        <div class="bottom-dock">
          <div class="rating-bar">
            ${previews.map((p, idx) => `
              <button class="rate-btn rate-${idx + 1}" type="button" data-rate="${p.rating}">
                <strong>${escapeHTML(p.label)}</strong>
                <span>${escapeHTML(p.interval_label)}</span>
              </button>
            `).join("")}
          </div>
        </div>
      `}
    </div>
  `;

  const revealBtn = $("pwa-reveal-btn");
  if (revealBtn) {
    revealBtn.addEventListener("click", () => {
      revealed = true;
      renderStage();
      const aUrl = isHanzi ? storageAudioURL(sc.Hanzi?.audio_storage_key) : storageAudioURL(sc.Vocab?.AudioStorageKey);
      const ttsText = isHanzi ? sc.Hanzi?.literal : sc.Vocab?.Simplified;
      playAudioWithFallback(aUrl, ttsText);
    });
  }

  const animBtn = $("pwa-anim-svg");
  if (animBtn) animBtn.addEventListener("click", () => animateSVG("pwa-hanzi-svg"));

  for (const aBtn of stage.querySelectorAll("[data-play-url]")) {
    aBtn.addEventListener("click", () => playAudioWithFallback(aBtn.dataset.playUrl, aBtn.dataset.tts));
  }
  for (const rBtn of stage.querySelectorAll("[data-rate]")) {
    rBtn.addEventListener("click", () => submitReview(Number(rBtn.dataset.rate)));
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
        sc.Confusables = sc.Confusables || [];
        sc.Confusables.unshift({ literal: added.hanzi_b, pinyin: "", meaning: "", note_pt: added.note_pt });
        await idbPutCard(sc);
        renderStage();
      } catch (err) {
        setBanner($("pwa-conf-msg"), err.message, "err");
      }
    });
  }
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

async function init() {
  loadConfig();
  loadSession();
  updateNetPill();

  window.addEventListener("online", () => {
    updateNetPill();
    if (getSession()) syncPendingOnlyInBackground();
  });
  window.addEventListener("offline", updateNetPill);

  for (const btn of document.querySelectorAll(".tab-btn")) {
    btn.addEventListener("click", () => switchTab(btn.dataset.tab));
  }

  for (const btn of document.querySelectorAll(".pwa-mode-btn")) {
    btn.addEventListener("click", () => {
      activeMode = btn.dataset.mode || "all";
      for (const b of document.querySelectorAll(".pwa-mode-btn")) {
        const isSel = b === btn;
        b.classList.toggle("btn-primary", isSel);
        b.classList.toggle("btn-ghost", !isSel);
      }
      pickAndRenderNext();
    });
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
      setTimeout(hideProgress, 2000);
      await updateSyncPanel();
      setBanner($("sync-msg"), "Pacote de Dicionário, Escrita e Jogos salvo para uso offline!", "ok");
    } catch (err) {
      hideProgress();
      setBanner($("sync-msg"), "Erro ao baixar dicionário: " + err.message, "err");
    } finally {
      btn.disabled = false;
    }
  });

  $("btn-logout").addEventListener("click", () => {
    saveSession(null);
    showView(false);
  });

  dictModule = initDictionaryModule({
    getCards: () => cards,
    playAudio: playAudioWithFallback,
    onMined: () => runBundleDownload(false),
  });
  gamesModule = initGamesModule({
    getCards: () => cards,
    playAudio: playAudioWithFallback,
  });

  await loadGoFSRS();

  const savedCards = await idbGetAll("cards");
  cards = savedCards.map((r) => r.data).filter(Boolean);
  settings = await idbGetMeta("settings");
  hskProgress = (await idbGetMeta("hsk_progress")) || [];

  if (!getSession()) {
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
    if (navigator.onLine) {
      syncPendingOnlyInBackground();
    }
  }
}

init();
