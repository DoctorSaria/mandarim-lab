import { $, escapeHTML } from "./config.js";
import { idbGetAll } from "./idb.js";
import { storageAudioURL } from "./supabase.js";

function shuffleArray(arr) {
  const cp = [...arr];
  for (let i = cp.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [cp[i], cp[j]] = [cp[j], cp[i]];
  }
  return cp;
}

function segmentSentenceLocal(text, vocabSet) {
  const clean = String(text || "").trim();
  const chars = Array.from(clean);
  const tokens = [];
  let i = 0;
  while (i < chars.length) {
    if (!/[\u4E00-\u9FFF]/.test(chars[i])) {
      i++;
      continue;
    }
    let matched = "";
    for (let l = Math.min(4, chars.length - i); l >= 2; l--) {
      const sub = chars.slice(i, i + l).join("");
      if (vocabSet.has(sub)) {
        matched = sub;
        break;
      }
    }
    if (matched) {
      tokens.push(matched);
      i += Array.from(matched).length;
    } else {
      tokens.push(chars[i]);
      i++;
    }
  }
  return tokens;
}

export function initGamesModule({ getCards, playAudio }) {
  let mode = "sentence_builder";
  let questions = [];
  let idx = 0;
  let score = 0;
  let combo = 0;
  let answered = false;
  let chosen = [];

  function updateHeader() {
    if ($("pwa-game-score")) $("pwa-game-score").textContent = String(score);
    if ($("pwa-game-combo")) $("pwa-game-combo").textContent = `${combo}x`;
  }

  async function buildQuestions(nextMode) {
    mode = nextMode;
    score = 0;
    combo = 0;
    idx = 0;
    answered = false;
    chosen = [];
    updateHeader();

    for (const b of document.querySelectorAll("[data-pwa-game]")) {
      b.classList.toggle("btn-primary", b.dataset.pwaGame === mode);
      b.classList.toggle("btn-ghost", b.dataset.pwaGame !== mode);
    }

    const stage = $("pwa-games-stage");
    if (!stage) return;

    const [vocabList, hanziList, radList, confList, sentList] = await Promise.all([
      idbGetAll("dict_vocab"),
      idbGetAll("dict_hanzi"),
      idbGetAll("radicals"),
      idbGetAll("confusables"),
      idbGetAll("game_sentences"),
    ]);

    if (mode === "sentence_builder") {
      const vocabSet = new Set(vocabList.map((v) => v.simplified));
      const qs = [];
      for (const s of shuffleArray(sentList)) {
        const toks = segmentSentenceLocal(s.chinese_text, vocabSet);
        if (toks.length < 3) continue;
        let shuf = shuffleArray(toks);
        if (shuf.join("") === toks.join("") && shuf.length > 1) {
          [shuf[0], shuf[shuf.length - 1]] = [shuf[shuf.length - 1], shuf[0]];
        }
        qs.push({
          prompt: s.translation_pt || s.translation_en || s.pinyin_text,
          answer: toks.join(""),
          pinyin: s.pinyin_text,
          tts: s.chinese_text,
          chips: shuf,
        });
        if (qs.length >= 8) break;
      }
      questions = qs;
    } else if (mode === "audio_confusables") {
      const confMap = new Map();
      for (const c of confList) {
        if (!confMap.has(c.hanzi_a)) confMap.set(c.hanzi_a, []);
        confMap.get(c.hanzi_a).push({ literal: c.hanzi_b, sub: c.pinyin_b, note: c.note_pt });
      }
      const pool = [];
      for (const sc of getCards() || []) {
        if (sc.Card?.SubjectType === "hanzi" && sc.Hanzi?.literal) {
          pool.push({
            literal: sc.Hanzi.literal,
            pinyin: sc.Hanzi.pinyin_readings?.[0] || "",
            audioUrl: storageAudioURL(sc.Hanzi.audio_storage_key),
          });
        }
      }
      for (const h of hanziList) {
        if (pool.length >= 30) break;
        if (!pool.some((p) => p.literal === h.literal)) {
          pool.push({
            literal: h.literal,
            pinyin: h.pinyin_readings?.[0] || "",
            audioUrl: storageAudioURL(h.audio_storage_key),
          });
        }
      }
      const qs = [];
      for (const item of shuffleArray(pool)) {
        if (qs.length >= 8) break;
        const opts = [{ label: item.literal, sub: item.pinyin }];
        const used = new Set([item.literal]);
        let note = "";
        for (const c of confMap.get(item.literal) || []) {
          if (opts.length >= 4 || used.has(c.literal)) continue;
          used.add(c.literal);
          opts.push({ label: c.literal, sub: c.sub || "" });
          if (!note && c.note) note = c.note;
        }
        for (const fallback of pool) {
          if (opts.length >= 4) break;
          if (used.has(fallback.literal)) continue;
          used.add(fallback.literal);
          opts.push({ label: fallback.literal, sub: fallback.pinyin });
        }
        if (opts.length < 2) continue;
        const shuf = shuffleArray(opts);
        qs.push({
          answer: item.literal,
          pinyin: item.pinyin,
          audioUrl: item.audioUrl,
          note: note || `${item.literal} (${item.pinyin})`,
          options: shuf,
          answerIdx: shuf.findIndex((o) => o.label === item.literal),
        });
      }
      questions = qs;
    } else if (mode === "radical_sprint") {
      const shufRads = shuffleArray(radList);
      const qs = [];
      for (let i = 0; i < shufRads.length && qs.length < 10; i++) {
        const r = shufRads[i];
        const opts = [{ label: r.meaning_pt, sub: r.name_pt }];
        const used = new Set([r.meaning_pt]);
        for (let k = 1; k < shufRads.length && opts.length < 4; k++) {
          const cand = shufRads[(i + k * 7) % shufRads.length];
          if (!used.has(cand.meaning_pt)) {
            used.add(cand.meaning_pt);
            opts.push({ label: cand.meaning_pt, sub: cand.name_pt });
          }
        }
        if (opts.length < 2) continue;
        const shufOpts = shuffleArray(opts);
        qs.push({
          prompt: r.radical,
          sub: `#${r.kangxi_number} · ${r.pinyin} · ${r.stroke_count} tr.`,
          answer: r.meaning_pt,
          options: shufOpts,
          answerIdx: shufOpts.findIndex((o) => o.label === r.meaning_pt),
        });
      }
      questions = qs;
    }

    renderQuestion();
  }

  function renderQuestion() {
    const stage = $("pwa-games-stage");
    if (!stage) return;
    updateHeader();

    if (questions.length === 0) {
      stage.innerHTML = `
        <div class="card" style="text-align:center;">
          <p style="color:var(--muted); margin:0 0 10px;">
            Baixe o pacote offline na aba <strong>Sync</strong> (📚 Baixar Dicionário &amp; Jogos Offline) para jogar no celular mesmo sem internet.
          </p>
        </div>`;
      return;
    }

    if (idx >= questions.length) {
      stage.innerHTML = `
        <div class="card" style="text-align:center;">
          <h3 style="margin:0 0 6px; color:#fbbf24;">Sessão Finalizada!</h3>
          <p style="color:var(--muted);">Pontuação: <strong style="color:#86efac;">${score}</strong></p>
          <button type="button" class="btn btn-primary" id="pwa-game-replay">🔁 Jogar Novamente</button>
        </div>`;
      $("pwa-game-replay")?.addEventListener("click", () => buildQuestions(mode));
      return;
    }

    const q = questions[idx];
    if (mode === "sentence_builder") {
      const trayHTML = chosen.length
        ? chosen
            .map(
              (ci, slot) =>
                `<button type="button" class="btn btn-ghost btn-sm" data-rm="${slot}" style="font-size:18px;">${escapeHTML(q.chips[ci])}</button>`
            )
            .join("")
        : `<span style="color:var(--muted); font-size:12.5px;">Toque nas palavras abaixo na ordem...</span>`;

      const poolHTML = q.chips
        .map(
          (txt, ci) =>
            `<button type="button" class="btn btn-ghost btn-sm" data-pick="${ci}" style="font-size:18px; ${chosen.includes(ci) ? "opacity:0.35;" : ""}" ${chosen.includes(ci) || answered ? "disabled" : ""}>${escapeHTML(txt)}</button>`
        )
        .join("");

      stage.innerHTML = `
        <div class="card">
          <div style="font-size:11px; color:var(--muted);">Rodada ${idx + 1}/${questions.length}</div>
          <div style="font-size:18px; font-weight:700; margin:6px 0 10px;">${escapeHTML(q.prompt)}</div>
          <div style="min-height:48px; padding:8px; border:1px dashed var(--border); border-radius:10px; display:flex; gap:6px; flex-wrap:wrap;" id="pwa-sb-tray">${trayHTML}</div>
          <div style="margin-top:10px; display:flex; gap:6px; flex-wrap:wrap;" id="pwa-sb-pool">${poolHTML}</div>
          <div id="pwa-game-fb" style="margin-top:10px;"></div>
          <div style="margin-top:12px; display:flex; gap:8px;">
            ${
              !answered
                ? `<button type="button" class="btn btn-primary btn-sm" id="pwa-sb-check">✓ Verificar</button>
                   <button type="button" class="btn btn-ghost btn-sm" id="pwa-sb-clear">Limpar</button>`
                : `<button type="button" class="btn btn-primary btn-sm" id="pwa-game-next">Próxima →</button>`
            }
          </div>
        </div>
      `;

      $("pwa-sb-tray")?.addEventListener("click", (e) => {
        if (answered) return;
        const b = e.target.closest("[data-rm]");
        if (!b) return;
        chosen.splice(Number(b.dataset.rm), 1);
        renderQuestion();
      });
      $("pwa-sb-pool")?.addEventListener("click", (e) => {
        if (answered) return;
        const b = e.target.closest("[data-pick]");
        if (!b) return;
        chosen.push(Number(b.dataset.pick));
        renderQuestion();
      });
      $("pwa-sb-clear")?.addEventListener("click", () => {
        chosen = [];
        renderQuestion();
      });
      $("pwa-sb-check")?.addEventListener("click", () => {
        const built = chosen.map((ci) => q.chips[ci]).join("");
        const ok = built === q.answer;
        answered = true;
        if (ok) {
          combo++;
          score += 100 + combo * 15;
        } else {
          combo = 0;
        }
        renderQuestion();
        $("pwa-game-fb").innerHTML = ok
          ? `<div class="msg-ok">✓ ${escapeHTML(q.answer)} (${escapeHTML(q.pinyin)})</div>`
          : `<div class="msg-err">✗ Esperado: ${escapeHTML(q.answer)} (${escapeHTML(q.pinyin)})</div>`;
        playAudio("", q.tts);
      });
      $("pwa-game-next")?.addEventListener("click", () => {
        idx++;
        answered = false;
        chosen = [];
        renderQuestion();
      });
      return;
    }

    const isAudio = mode === "audio_confusables";
    stage.innerHTML = `
      <div class="card" style="text-align:center;">
        <div style="font-size:11px; color:var(--muted);">Rodada ${idx + 1}/${questions.length}</div>
        ${
          isAudio
            ? `<div style="margin:12px 0;"><button type="button" class="btn btn-primary" id="pwa-game-play">🔊 Ouvir</button></div>`
            : `<div style="font-size:48px; font-weight:800; color:#fef3c7; margin:8px 0 4px;">${escapeHTML(q.prompt)}</div><div style="font-size:12px; color:var(--muted); margin-bottom:10px;">${escapeHTML(q.sub || "")}</div>`
        }
        <div style="display:grid; grid-template-columns:1fr 1fr; gap:8px;" id="pwa-mc-grid">
          ${q.options
            .map(
              (o, i) =>
                `<button type="button" class="btn btn-ghost" data-opt="${i}" style="flex-direction:column; padding:12px 8px;">
                  <strong style="font-size:20px;">${escapeHTML(o.label)}</strong>
                  <small style="color:var(--muted); font-weight:500;">${escapeHTML(o.sub || "")}</small>
                </button>`
            )
            .join("")}
        </div>
        <div id="pwa-game-fb" style="margin-top:10px;"></div>
        <div id="pwa-game-next-wrap" class="hidden" style="margin-top:10px;">
          <button type="button" class="btn btn-primary btn-sm" id="pwa-game-next">Próxima →</button>
        </div>
      </div>
    `;

    if (isAudio) {
      playAudio(q.audioUrl, q.answer);
      $("pwa-game-play")?.addEventListener("click", () => playAudio(q.audioUrl, q.answer));
    }

    $("pwa-mc-grid")?.addEventListener("click", (e) => {
      if (answered) return;
      const b = e.target.closest("[data-opt]");
      if (!b) return;
      const picked = Number(b.dataset.opt);
      answered = true;
      const ok = picked === q.answerIdx;
      if (ok) {
        combo++;
        score += 100 + combo * 10;
      } else {
        combo = 0;
      }
      updateHeader();
      for (const ob of stage.querySelectorAll("[data-opt]")) {
        ob.disabled = true;
        const oi = Number(ob.dataset.opt);
        if (oi === q.answerIdx) ob.style.borderColor = "#22c55e";
        else if (oi === picked) ob.style.borderColor = "#f43f5e";
      }
      $("pwa-game-fb").innerHTML = ok
        ? `<div class="msg-ok">✓ ${escapeHTML(q.note || q.answer)}</div>`
        : `<div class="msg-err">✗ Era ${escapeHTML(q.answer)} · ${escapeHTML(q.note || "")}</div>`;
      $("pwa-game-next-wrap")?.classList.remove("hidden");
      $("pwa-game-next")?.addEventListener("click", () => {
        idx++;
        answered = false;
        renderQuestion();
      });
    });
  }

  for (const b of document.querySelectorAll("[data-pwa-game]")) {
    b.addEventListener("click", () => buildQuestions(b.dataset.pwaGame));
  }

  return { start: () => buildQuestions(mode) };
}
