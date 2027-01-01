import { playPronunciation } from "./audio.js";

(function () {
  "use strict";

  const $ = (id) => document.getElementById(id);

  let currentFormat = "mixed";
  let currentTrack = "auto";
  let session = null;
  let qIndex = 0;
  let score = 0;
  let combo = 0;
  let bestCombo = 0;
  let answered = false;
  let chosenTokenIndices = [];
  let typingHintVisible = false;
  let typingResult = null;
  let activeMiningTokenIdx = -1;

  function escapeHTML(str) {
    return String(str || "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function playAudioChain(audioURL, ttsText) {
    playPronunciation(audioURL, ttsText, { serverTTS: true, voiceRate: 0.88 });
  }

  function playQuestionAudio(audioURL, ttsText) {
    playAudioChain(audioURL, ttsText);
  }

  function applyProgressSummary(prog) {
    if (!prog) return;
    if ($("game-level")) $("game-level").textContent = String(prog.level || 1);
    if ($("game-mastered")) $("game-mastered").textContent = String(prog.mastered_count || 0);
    if ($("game-custom-count")) $("game-custom-count").textContent = String(prog.custom_count || 0);
    const nextXP = prog.next_level_xp || 250;
    const lvlXP = prog.level_xp || 0;
    const pct = Math.min(100, Math.round((lvlXP * 100) / nextXP));
    if ($("game-xp-bar")) $("game-xp-bar").style.width = `${pct}%`;
    if ($("game-xp-label")) $("game-xp-label").textContent = `${lvlXP} / ${nextXP} XP`;
  }

  function updateHUD() {
    if ($("game-score")) $("game-score").textContent = String(score);
    if ($("game-combo")) $("game-combo").textContent = `${combo}x`;
    const total = session?.questions?.length || 0;
    if ($("game-progress")) $("game-progress").textContent = `${Math.min(qIndex + 1, Math.max(1, total))}/${total}`;
  }

  async function recordResult(q, correct) {
    if (!q || !q.sentence_key) return;
    try {
      const resp = await fetch("/api/v1/games/progress", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          sentence_key: q.sentence_key,
          challenge_type: q.challenge_type || "assemble",
          correct: Boolean(correct),
        }),
      });
      if (resp.ok) {
        const prog = await resp.json();
        applyProgressSummary(prog);
      }
    } catch {
      // Offline resilient: ignore transient progress save errors
    }
  }

  async function startJourney(format = currentFormat, track = currentTrack) {
    currentFormat = format;
    currentTrack = track;
    for (const btn of document.querySelectorAll("[data-game-format]")) {
      btn.classList.toggle("active", btn.dataset.gameFormat === currentFormat);
    }
    for (const btn of document.querySelectorAll("[data-game-track]")) {
      btn.classList.toggle("active", btn.dataset.gameTrack === currentTrack);
    }

    const stage = $("games-stage");
    stage.innerHTML = `<div class="card"><p style="color:var(--muted);">Selecionando frases inéditas para o seu nível...</p></div>`;

    try {
      const url = `/api/v1/games/session?mode=journey&format=${encodeURIComponent(currentFormat)}&track=${encodeURIComponent(currentTrack)}&count=10`;
      const resp = await fetch(url);
      const data = await resp.json();
      if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`);
      session = data;
      applyProgressSummary(session.progress);
      qIndex = 0;
      score = 0;
      combo = 0;
      bestCombo = 0;
      answered = false;
      chosenTokenIndices = [];
      typingHintVisible = false;
      typingResult = null;
      activeMiningTokenIdx = -1;

      if (!session.questions || session.questions.length === 0) {
        const emptyHint =
          currentTrack === "custom"
            ? `Você ainda não adicionou frases próprias. Clique em <strong>＋ Adicionar Frase</strong> acima para colar qualquer frase da internet!`
            : `Não encontramos frases suficientes nessa faixa agora. Tente <strong>✨ Avançar (Auto)</strong> ou adicione frases próprias.`;
        stage.innerHTML = `<div class="card"><h3>Sem frases nesta faixa</h3><p style="color:var(--muted); margin:6px 0 0;">${emptyHint}</p></div>`;
        return;
      }

      renderCurrentQuestion();
    } catch (err) {
      stage.innerHTML = `<div class="card"><div class="flash">${escapeHTML(err.message)}</div></div>`;
    }
  }

  function renderSummary() {
    const stage = $("games-stage");
    const total = session?.questions?.length || 0;
    stage.innerHTML = `
      <div class="card" style="text-align:center; padding: 28px 18px;">
        <div class="badge hsk" style="margin-bottom:10px;">Jornada Concluída</div>
        <h2 style="margin:0 0 8px;">Sessão finalizada!</h2>
        <p style="color:var(--muted); margin:0 0 18px;">
          Pontuação: <strong style="color:#fbbf24;">${score}</strong> ·
          Maior combo: <strong style="color:#86efac;">${bestCombo}x</strong> ·
          Frases praticadas: <strong>${total}</strong>
        </p>
        <div style="display:flex; justify-content:center; gap:10px; flex-wrap:wrap;">
          <button class="btn btn-primary" type="button" id="btn-replay-game">▶ Próxima Rodada (Novas Frases)</button>
        </div>
      </div>
    `;
    $("btn-replay-game")?.addEventListener("click", () => startJourney(currentFormat, currentTrack));
  }

  function renderCurrentQuestion() {
    updateHUD();
    const stage = $("games-stage");
    const q = session?.questions?.[qIndex];
    if (!q) {
      renderSummary();
      return;
    }

    if (q.challenge_type === "cloze") {
      renderCloze(stage, q);
    } else if (q.challenge_type === "typing") {
      renderTyping(stage, q);
    } else {
      renderAssemble(stage, q);
    }
  }

  function challengeBadgeLabel(type) {
    if (type === "cloze") return "🕳️ Completar Lacuna";
    if (type === "typing") return "⌨️ Digitação (Hanzi ou Pinyin 1–5)";
    return "🧩 Montagem de Frase";
  }

  function renderPromptHeader(q) {
    const isPinyinFallback = !q.has_pt && (q.prompt === q.display_pinyin || q.prompt === q.pinyin);
    const langTag = q.has_pt
      ? `<span class="lang-tag pt">PT</span>`
      : isPinyinFallback
        ? `<span class="lang-tag">PINYIN</span>`
        : `<span class="lang-tag en">EN</span>`;
    return `
      <div style="display:flex; justify-content:space-between; align-items:center; gap:8px; flex-wrap:wrap; margin-bottom:10px;">
        <span class="badge hsk">${challengeBadgeLabel(q.challenge_type)}</span>
        <span class="badge">${escapeHTML(q.prompt_sub || "")}</span>
      </div>
      <div style="font-size:20px; font-weight:700; margin-bottom:4px;">
        ${langTag}${escapeHTML(q.prompt)}
      </div>
      ${q.hint_pt && q.hint_pt !== q.prompt ? `<div style="font-size:12.5px; color:var(--muted); margin-bottom:12px;">EN: ${escapeHTML(q.hint_pt)}</div>` : `<div style="margin-bottom:12px;"></div>`}
    `;
  }

  function renderAssemble(stage, q) {
    const distractorCount = (q.shuffled_chips || []).filter((c) => c.is_distractor).length;
    const selectedChips = chosenTokenIndices.map((idx) => q.shuffled_chips[idx]);
    const selectedHTML = selectedChips.length
      ? selectedChips
          .map(
            (ch, slotIdx) =>
              `<button type="button" class="game-chip grammar-${escapeHTML(ch.grammar_class)}" data-remove-slot="${slotIdx}">
                <span>${escapeHTML(ch.text)}</span>
                ${answered && ch.pinyin ? `<small>${escapeHTML(ch.pinyin)}</small>` : ""}
              </button>`
          )
          .join("")
      : `<span style="color:var(--muted); font-size:13px;">Monte a frase na ordem correta${distractorCount > 0 ? ` (ignore ${distractorCount} palavra(s) intrusa(s))` : ""}...</span>`;

    const poolHTML = (q.shuffled_chips || [])
      .map((ch, idx) => {
        const used = chosenTokenIndices.includes(idx);
        return `
          <button type="button" class="game-chip grammar-${escapeHTML(ch.grammar_class)} ${used ? "is-used" : ""}" data-pick-idx="${idx}" ${used || answered ? "disabled" : ""}>
            <span>${escapeHTML(ch.text)}</span>
            ${answered && ch.pinyin ? `<small>${escapeHTML(ch.pinyin)}</small>` : ""}
          </button>
        `;
      })
      .join("");

    stage.innerHTML = `
      <div class="card">
        ${renderPromptHeader(q)}
        <div class="game-answer-tray" id="sb-tray">${selectedHTML}</div>
        <div class="game-chip-pool" id="sb-pool">${poolHTML}</div>
        <div id="game-feedback" style="margin-top:12px;"></div>
        <div id="game-mining-host"></div>
        <div style="display:flex; gap:8px; flex-wrap:wrap; align-items:center; margin-top:14px;">
          ${
            !answered
              ? `<button type="button" class="btn btn-primary" id="btn-sb-check">✓ Verificar Ordem</button>
                 <button type="button" class="btn btn-ghost" id="btn-sb-clear">Limpar</button>`
              : `<button type="button" class="btn btn-ghost" id="btn-sb-audio">🔊 Ouvir Frase</button>
                 <button type="button" class="btn btn-primary" id="btn-game-next">Próxima →</button>`
          }
          <span style="margin-left:auto; font-size:11.5px; color:var(--muted);">Atalhos: Enter confirmar/avançar · R ouvir frase</span>
        </div>
      </div>
    `;

    $("sb-tray")?.addEventListener("click", (e) => {
      if (answered) return;
      const btn = e.target.closest("[data-remove-slot]");
      if (!btn) return;
      const slot = Number(btn.dataset.removeSlot);
      const removedPoolIdx = chosenTokenIndices[slot];
      chosenTokenIndices.splice(slot, 1);
      renderAssemble(stage, q);
      restoreGameFocus(stage, "remove-answer", removedPoolIdx);
    });

    $("sb-pool")?.addEventListener("click", (e) => {
      if (answered) return;
      const btn = e.target.closest("[data-pick-idx]");
      if (!btn) return;
      const idx = Number(btn.dataset.pickIdx);
      if (!chosenTokenIndices.includes(idx)) {
        chosenTokenIndices.push(idx);
        renderAssemble(stage, q);
        restoreGameFocus(stage, "pick-pool", idx);
      }
    });

    $("btn-sb-clear")?.addEventListener("click", () => {
      chosenTokenIndices = [];
      renderAssemble(stage, q);
      restoreGameFocus(stage, "next-round", 0);
    });

    $("btn-sb-check")?.addEventListener("click", () => {
      const built = chosenTokenIndices.map((idx) => q.shuffled_chips[idx].text).join("");
      const ok = built === q.answer_text;
      completeRound(stage, q, ok, () => renderAssemble(stage, q), ok
        ? `<div class="flash">✓ Correto! <strong>${escapeHTML(q.answer_text)}</strong> · ${escapeHTML(q.display_pinyin || q.pinyin)}</div>`
        : `<div class="flash is-err-flash">✗ Esperado: <strong>${escapeHTML(q.answer_text)}</strong> (${escapeHTML(q.display_pinyin || q.pinyin)})</div>`);
    });

    if (answered) {
      $("btn-sb-audio")?.addEventListener("click", () => playQuestionAudio(q.audio_url, q.tts_text));
      $("btn-game-next")?.addEventListener("click", advanceQuestion);
      renderPostAnswerMining(q);
    }
  }

  function renderCloze(stage, q) {
    const tokens = q.full_tokens || [];
    const sentenceHTML = tokens
      .map((tok, i) => {
        if (i === q.cloze_blank_idx) {
          if (answered) {
            return `<span class="cloze-filled">${escapeHTML(tok.text)}</span>`;
          }
          return `<span class="cloze-blank">[ ____ ]</span>`;
        }
        return `<span class="cloze-ctx-tok">${escapeHTML(tok.text)}</span>`;
      })
      .join(" ");

    const optsHTML = (q.options || [])
      .map(
        (opt, i) => `
          <button type="button" class="game-option-btn" data-opt-idx="${i}" ${answered ? "disabled" : ""}>
            <span class="game-opt-main">${escapeHTML(opt.label)}</span>
            ${answered && opt.sub ? `<span class="game-opt-sub">${escapeHTML(opt.sub)}</span>` : ""}
            ${answered && opt.meaning ? `<span class="game-opt-mean">${escapeHTML(opt.meaning)}</span>` : ""}
          </button>
        `
      )
      .join("");

    stage.innerHTML = `
      <div class="card">
        ${renderPromptHeader(q)}
        <div class="cloze-sentence-box">${sentenceHTML}</div>
        <div class="game-options-grid" id="cloze-options">${optsHTML}</div>
        <div id="game-feedback" style="margin-top:12px;"></div>
        <div id="game-mining-host"></div>
        <div id="game-next-wrap" class="${answered ? "" : "hidden"}" style="margin-top:14px; display:flex; gap:8px; flex-wrap:wrap; align-items:center;">
          <button type="button" class="btn btn-ghost" id="btn-sb-audio">🔊 Ouvir Frase</button>
          <button type="button" class="btn btn-primary" id="btn-game-next">Próxima →</button>
          <span style="margin-left:auto; font-size:11.5px; color:var(--muted);">Atalhos: Enter avançar · R ouvir frase</span>
        </div>
      </div>
    `;

    $("cloze-options")?.addEventListener("click", (e) => {
      if (answered) return;
      const btn = e.target.closest("[data-opt-idx]");
      if (!btn) return;
      const picked = Number(btn.dataset.optIdx);
      const ok = picked === q.answer_idx;
      completeRound(
        stage,
        q,
        ok,
        () => {
          renderCloze(stage, q);
          for (const ob of stage.querySelectorAll(".game-option-btn")) {
            const idx = Number(ob.dataset.optIdx);
            if (idx === q.answer_idx) ob.classList.add("is-correct");
            else if (idx === picked) ob.classList.add("is-wrong");
          }
        },
        ok
          ? `<div class="flash">✓ Correto! <strong>${escapeHTML(q.answer_text)}</strong> · ${escapeHTML(q.display_pinyin || q.pinyin)}</div>`
          : `<div class="flash is-err-flash">✗ A lacuna era <strong>${escapeHTML(q.cloze_target)}</strong> — ${escapeHTML(q.answer_text)} (${escapeHTML(q.display_pinyin || q.pinyin)})</div>`
      );
    });

    if (answered) {
      $("btn-sb-audio")?.addEventListener("click", () => playQuestionAudio(q.audio_url, q.tts_text));
      $("btn-game-next")?.addEventListener("click", advanceQuestion);
      renderPostAnswerMining(q);
    }
  }

  function renderTyping(stage, q) {
    const firstTok = (q.full_tokens || [])[0];
    const hintText = firstTok
      ? `Início: ${firstTok.text} (${firstTok.pinyin_numbered || firstTok.pinyin}) · ${(q.full_tokens || []).length} palavras`
      : "";
    const sandhiHTML =
      answered && (q.sandhi_notes || []).length > 0
        ? `<div class="sandhi-notes">${q.sandhi_notes.map((n) => `<span>💡 ${escapeHTML(n)}</span>`).join("")}</div>`
        : "";

    let diffHTML = "";
    if (typingResult && Array.isArray(typingResult.diff) && typingResult.diff.length > 0) {
      diffHTML = `
        <div class="typing-diff-row">
          ${typingResult.diff
            .map((d) => {
              const label = d.got || d.expected || "?";
              const expSub = d.status !== "ok" && d.expected && d.got ? `<small>→ ${escapeHTML(d.expected)}</small>` : "";
              return `<span class="tdiff tdiff-${escapeHTML(d.status)}"><span>${escapeHTML(label)}</span>${expSub}</span>`;
            })
            .join("")}
        </div>
      `;
    }

    stage.innerHTML = `
      <div class="card">
        ${renderPromptHeader(q)}
        <div style="font-size:12.5px; color:var(--muted); margin-bottom:8px;">
          Aceita <strong>Hanzi</strong> (teclado chinês) ou <strong>Pinyin numerado (1–5)</strong> na leitura Putonghua (ex.: <code>wo3 xiang3 qu4</code>).
        </div>
        <div class="typing-input-row">
          <input
            id="typing-answer-input"
            class="input"
            type="text"
            autocomplete="off"
            placeholder="Digite em Hanzi (我喜欢…) ou Pinyin com tons 1–5 (wo3 xi3 huan5…)"
            ${answered ? "disabled" : ""}
          />
          ${
            !answered
              ? `<button type="button" class="btn btn-primary" id="btn-typing-check">✓ Conferir</button>
                 <button type="button" class="btn btn-ghost" id="btn-typing-hint">💡 Dica</button>
                 <button type="button" class="btn btn-ghost ime-inline-btn" data-ime-toggle="1" title="Alternar teclado Pinyin → Hanzi integrado (Alt+Z)">⌨️ <span data-ime-label-long>Hanzi: OFF (Alt+Z)</span></button>`
              : ""
          }
        </div>
        <div id="typing-hint-box" class="typing-hint-box ${typingHintVisible ? "" : "hidden"}">${escapeHTML(hintText)}</div>
        ${diffHTML}
        ${sandhiHTML}
        <div id="game-feedback" style="margin-top:12px;"></div>
        <div id="game-mining-host"></div>
        ${
          answered
            ? `<div style="display:flex; gap:8px; flex-wrap:wrap; align-items:center; margin-top:14px;">
                 <button type="button" class="btn btn-ghost" id="btn-sb-audio">🔊 Ouvir Frase</button>
                 <button type="button" class="btn btn-primary" id="btn-game-next">Próxima →</button>
                 <span style="margin-left:auto; font-size:11.5px; color:var(--muted);">Atalhos: Alt+Z teclado Hanzi · Enter conferir/avançar · E/R ouvir frase</span>
               </div>`
            : ""
        }
      </div>
    `;

    const inp = $("typing-answer-input");
    window.MandarimIME?.syncUI?.();
    if (!answered && inp) {
      inp.focus();
      inp.addEventListener("keydown", (e) => {
        if (e.key === "Enter") {
          e.preventDefault();
          submitTypingCheck(stage, q);
        }
      });
      $("btn-typing-check")?.addEventListener("click", () => submitTypingCheck(stage, q));
      $("btn-typing-hint")?.addEventListener("click", () => {
        typingHintVisible = !typingHintVisible;
        $("typing-hint-box")?.classList.toggle("hidden", !typingHintVisible);
      });
    }

    if (answered) {
      $("btn-sb-audio")?.addEventListener("click", () => playQuestionAudio(q.audio_url, q.tts_text));
      $("btn-game-next")?.addEventListener("click", advanceQuestion);
      renderPostAnswerMining(q);
    }
  }

  async function submitTypingCheck(stage, q) {
    const inp = $("typing-answer-input");
    const answer = inp ? inp.value : "";
    try {
      const resp = await fetch("/api/v1/games/check-typing", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ sentence_text: q.tts_text || q.answer_text, answer }),
      });
      const res = await resp.json();
      if (!resp.ok) throw new Error(res.error || "Erro ao validar digitação");
      typingResult = res;

      // If missing tone digits entirely before answering, warn without locking the round yet
      if (!res.correct && res.feedback_pt && res.feedback_pt.includes("Use os números dos tons") && answer.trim() !== "") {
        renderTyping(stage, q);
        const fb = $("game-feedback");
        if (fb) {
          fb.innerHTML = `<div class="flash is-err-flash">${escapeHTML(res.feedback_pt)}</div>`;
        }
        return;
      }

      const msgHTML = res.correct
        ? `<div class="flash">${escapeHTML(res.feedback_pt)} <strong>${escapeHTML(res.expected_hanzi)}</strong> · ${escapeHTML(res.expected_pinyin)} (<code>${escapeHTML(res.expected_numbered)}</code>)</div>`
        : `<div class="flash is-err-flash">${escapeHTML(res.feedback_pt)} Esperado: <strong>${escapeHTML(res.expected_hanzi)}</strong> · ${escapeHTML(res.expected_pinyin)} (<code>${escapeHTML(res.expected_numbered)}</code>)</div>`;

      completeRound(stage, q, Boolean(res.correct), () => renderTyping(stage, q), msgHTML);
    } catch (err) {
      const fb = $("game-feedback");
      if (fb) fb.innerHTML = `<div class="flash is-err-flash">${escapeHTML(err.message)}</div>`;
    }
  }

  function restoreGameFocus(stage, action, refIdx = 0) {
    if (!stage) return;
    if (!document.documentElement.classList.contains("gamepad-active")) return;
    let target = null;
    if (action === "verify") {
      target = stage.querySelector("#btn-game-next");
    } else if (action === "remove-answer") {
      target = stage.querySelector(`[data-pick-idx="${refIdx}"]:not(:disabled)`) ||
        stage.querySelector("[data-remove-slot]") ||
        stage.querySelector("#sb-pool button:not(:disabled)");
    } else if (action === "pick-pool") {
      const avail = [...stage.querySelectorAll("#sb-pool button[data-pick-idx]:not(:disabled)")];
      if (avail.length) {
        target = avail.find((b) => Number(b.dataset.pickIdx) > refIdx) || avail[0];
      } else {
        target = stage.querySelector("#btn-sb-check");
      }
    } else if (action === "next-round") {
      target = stage.querySelector("#sb-pool button:not(:disabled), #cloze-options button:not(:disabled), #typing-answer-input:not(:disabled), #btn-replay-game");
    }
    if (target) {
      try {
        target.focus({ preventScroll: true });
        target.scrollIntoView({ block: "nearest", inline: "nearest" });
      } catch {
        target.focus();
      }
    }
  }

  function completeRound(stage, q, ok, rerenderFn, feedbackHTML) {
    answered = true;
    if (ok) {
      combo++;
      bestCombo = Math.max(bestCombo, combo);
      score += 100 + combo * 15;
    } else {
      combo = 0;
    }
    updateHUD();
    rerenderFn();
    const fb = $("game-feedback");
    if (fb) fb.innerHTML = feedbackHTML;
    playQuestionAudio(q.audio_url, q.tts_text);
    recordResult(q, ok);
    restoreGameFocus(stage, "verify");
  }

  function renderPostAnswerMining(q) {
    const host = $("game-mining-host");
    if (!host) return;
    const toks = q.full_tokens || [];
    if (toks.length === 0) return;

    const hasNew = toks.some((t) => t.is_new);
    const pillsHTML = toks
      .map((t, idx) => {
        const cls = t.is_new ? "is-new-word" : "is-known-word";
        const active = idx === activeMiningTokenIdx ? "is-selected" : "";
        return `
          <button type="button" class="mine-tok-pill ${cls} ${active}" data-mine-idx="${idx}" data-pleco-word="${escapeHTML(t.text)}" data-pleco-sentence="${escapeHTML(q.tts_text || q.answer_text)}">
            <span>${escapeHTML(t.text)}</span>
            <small>${escapeHTML(t.pinyin || "")}</small>
            ${t.is_new ? `<em class="mine-new-dot">+</em>` : ""}
          </button>
        `;
      })
      .join("");

    let detailHTML = "";
    if (activeMiningTokenIdx >= 0 && toks[activeMiningTokenIdx]) {
      const tok = toks[activeMiningTokenIdx];
      const hanziHTML = (tok.hanzi || [])
        .map(
          (h) => `
          <div class="mine-hz-chip">
            <div>
              <strong>${escapeHTML(h.literal)}</strong>
              <span style="color:#93c5fd; font-size:12px;">${escapeHTML(h.pinyin || "")}</span>
              <span style="color:var(--muted); font-size:11.5px;">${escapeHTML(h.meaning || "")}</span>
            </div>
            <div style="display:flex; gap:4px; align-items:center;">
              <button type="button" class="btn btn-ghost btn-sm" data-speak-hanzi="${escapeHTML(h.literal)}" data-speak-hanzi-url="${escapeHTML(h.audio_url || "")}" title="Ouvir Hanzi">🔊</button>
              ${
                h.card_status && h.card_status !== "none"
                  ? `<span class="badge" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Nos cards</span>`
                  : `<button type="button" class="btn btn-sm btn-blue" data-mine-hanzi="${escapeHTML(h.literal)}">＋ Estudar Hanzi</button>`
              }
            </div>
          </div>
        `
        )
        .join("");

      detailHTML = `
        <div class="mine-inspector-card">
          <div style="display:flex; justify-content:space-between; align-items:flex-start; gap:8px; flex-wrap:wrap;">
            <div>
              <strong style="font-size:22px; color:#fef3c7;">${escapeHTML(tok.text)}</strong>
              <span style="color:#93c5fd; margin-left:6px;">${escapeHTML(tok.pinyin || "")}</span>
              ${tok.pos_label ? `<span class="badge" style="margin-left:6px;">${escapeHTML(tok.pos_label)}</span>` : ""}
              <div style="font-size:13px; color:#e2e8f0; margin-top:4px;">${escapeHTML(tok.meaning || "Sem definição curta")}</div>
            </div>
            <div style="display:flex; gap:6px; flex-wrap:wrap; align-items:center;">
              <button type="button" class="btn btn-ghost btn-sm" data-speak-word="${escapeHTML(tok.text)}" data-speak-word-url="${escapeHTML(tok.audio_url || "")}" title="Ouvir palavra">🔊</button>
              ${
                tok.card_status && tok.card_status !== "none"
                  ? `<span class="badge" style="border-color:rgba(34,197,94,0.55); color:#86efac;">✓ Já nos seus cards</span>`
                  : `<button type="button" class="btn btn-sm btn-primary" id="btn-mine-word-ctx">＋ Incluir no Estudo</button>`
              }
            </div>
          </div>
          ${hanziHTML ? `<div class="mine-hz-grid">${hanziHTML}</div>` : ""}
          <div id="mine-inline-status" style="margin-top:6px;"></div>
        </div>
      `;
    }

    host.innerHTML = `
      <div class="game-mining-box">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:8px; flex-wrap:wrap; margin-bottom:6px;">
          <span style="font-size:12px; font-weight:700; color:#93c5fd;">
            ${hasNew ? "✨ Palavras novas nesta frase — clique em qualquer palavra para estudar no SRS:" : "🔍 Clique em qualquer palavra para revisar ou salvar no SRS:"}
          </span>
        </div>
        <div class="mine-tok-row">${pillsHTML}</div>
        ${detailHTML}
      </div>
    `;

    for (const pill of host.querySelectorAll("[data-mine-idx]")) {
      pill.addEventListener("click", () => {
        const idx = Number(pill.dataset.mineIdx);
        activeMiningTokenIdx = activeMiningTokenIdx === idx ? -1 : idx;
        renderPostAnswerMining(q);
      });
    }

    host.querySelector("[data-speak-word]")?.addEventListener("click", (e) => {
      const btn = e.currentTarget;
      playAudioChain(btn.dataset.speakWordUrl, btn.dataset.speakWord);
    });

    for (const hSpk of host.querySelectorAll("[data-speak-hanzi]")) {
      hSpk.addEventListener("click", () => {
        playAudioChain(hSpk.dataset.speakHanziUrl, hSpk.dataset.speakHanzi);
      });
    }

    host.querySelector("#btn-mine-word-ctx")?.addEventListener("click", async (e) => {
      const tok = toks[activeMiningTokenIdx];
      if (!tok) return;
      const btn = e.currentTarget;
      btn.disabled = true;
      try {
        const resp = await fetch("/api/v1/cards/mine-vocab", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            simplified: tok.text,
            pinyin: tok.pinyin || "",
            meanings_en: tok.meaning ? [tok.meaning] : [],
            sentence_text: q.tts_text || q.answer_text,
            source_type: "game_ocr",
            source_title: "Jogo Jornada de Frases",
          }),
        });
        const data = await resp.json();
        if (!resp.ok) throw new Error(data.error || "Erro ao salvar palavra");
        tok.is_new = false;
        tok.card_status = "new";
        for (const h of tok.hanzi || []) {
          h.is_new = false;
          h.card_status = h.card_status && h.card_status !== "none" ? h.card_status : "new";
        }
        renderPostAnswerMining(q);
        const st = $("mine-inline-status");
        if (st) {
          const extra = data.enqueued_hanzi?.length ? ` (+ Hanzi na fila: ${data.enqueued_hanzi.join(" ")})` : "";
          st.innerHTML = `<div class="flash">✓ <strong>${escapeHTML(tok.text)}</strong> incluída na sua fila de estudo!${escapeHTML(extra)}</div>`;
        }
      } catch (err) {
        const st = $("mine-inline-status");
        if (st) st.innerHTML = `<div class="flash is-err-flash">${escapeHTML(err.message)}</div>`;
      } finally {
        btn.disabled = false;
      }
    });

    for (const hBtn of host.querySelectorAll("[data-mine-hanzi]")) {
      hBtn.addEventListener("click", async () => {
        const lit = hBtn.dataset.mineHanzi;
        hBtn.disabled = true;
        try {
          const resp = await fetch("/api/v1/cards/mine-hanzi", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              literal: lit,
              sentence_text: q.tts_text || q.answer_text,
              source_type: "game_ocr",
              source_title: "Jogo Jornada de Frases",
            }),
          });
          const data = await resp.json();
          if (!resp.ok) throw new Error(data.error || "Erro ao salvar Hanzi");
          const tok = toks[activeMiningTokenIdx];
          for (const h of tok?.hanzi || []) {
            if (h.literal === lit) {
              h.is_new = false;
              h.card_status = "new";
            }
          }
          renderPostAnswerMining(q);
          const st = $("mine-inline-status");
          if (st) st.innerHTML = `<div class="flash">✓ Hanzi <strong>${escapeHTML(lit)}</strong> incluído na sua fila de estudo!</div>`;
        } catch (err) {
          const st = $("mine-inline-status");
          if (st) st.innerHTML = `<div class="flash is-err-flash">${escapeHTML(err.message)}</div>`;
        } finally {
          hBtn.disabled = false;
        }
      });
    }
  }

  function advanceQuestion() {
    answered = false;
    chosenTokenIndices = [];
    typingHintVisible = false;
    typingResult = null;
    activeMiningTokenIdx = -1;
    qIndex++;
    if (qIndex >= (session?.questions?.length || 0)) {
      renderSummary();
      return;
    }
    renderCurrentQuestion();
  }

  async function refreshCustomSentences() {
    const listEl = $("custom-sentences-list");
    if (!listEl) return;
    try {
      const resp = await fetch("/api/v1/games/custom-sentences");
      const data = await resp.json();
      if (!resp.ok) return;
      const items = data.items || [];
      if ($("game-custom-count")) $("game-custom-count").textContent = String(items.length);
      if (items.length === 0) {
        listEl.innerHTML = `<span style="font-size:12px; color:var(--muted);">Nenhuma frase própria salva ainda.</span>`;
        return;
      }
      listEl.innerHTML = items
        .map(
          (it) => `
          <div class="custom-sent-item">
            <div>
              <strong>${escapeHTML(it.chinese_text)}</strong>
              <span style="color:#93c5fd; font-size:12px; margin-left:6px;">${escapeHTML(it.pinyin_text || "")}</span>
              ${it.translation_pt ? `<div style="font-size:12px; color:var(--muted);">${escapeHTML(it.translation_pt)}</div>` : ""}
            </div>
            <button type="button" class="saved-text-del" data-del-custom="${escapeHTML(it.id)}" title="Remover frase">×</button>
          </div>
        `
        )
        .join("");

      for (const del of listEl.querySelectorAll("[data-del-custom]")) {
        del.addEventListener("click", async () => {
          const id = del.dataset.delCustom;
          const msg = $("custom-sentence-msg");
          del.disabled = true;
          try {
            const r = await fetch(`/api/v1/games/custom-sentences/${encodeURIComponent(id)}`, { method: "DELETE" });
            const d = await r.json();
            if (!r.ok) throw new Error(d.error || "Falha ao remover a frase.");
            applyProgressSummary(d.progress);
            if (session?.questions) {
              const key = "custom:" + id;
              const current = session.questions[qIndex];
              qIndex -= session.questions.slice(0, qIndex).filter((q) => q.sentence_key === key).length;
              session.questions = session.questions.filter((q) => q.sentence_key !== key);
              if (current?.sentence_key === key) {
                answered = false;
                chosenTokenIndices = [];
                typingHintVisible = false;
                typingResult = null;
                activeMiningTokenIdx = -1;
                renderCurrentQuestion();
              } else {
                updateHUD();
              }
            }
            if (msg) msg.textContent = "Frase removida.";
            await refreshCustomSentences();
          } catch (err) {
            if (msg) msg.textContent = err.message;
            del.disabled = false;
          }
        });
      }
    } catch {
      // Ignore
    }
  }

  function setupCustomPanel() {
    const panel = $("custom-sentence-panel");
    $("btn-toggle-custom-panel")?.addEventListener("click", () => {
      const hidden = panel?.classList.toggle("hidden");
      if (!hidden) refreshCustomSentences();
    });

    $("btn-play-custom-track")?.addEventListener("click", () => {
      startJourney(currentFormat, "custom");
    });

    $("btn-custom-translate")?.addEventListener("click", async () => {
      const zh = $("custom-zh")?.value?.trim();
      const msg = $("custom-sentence-msg");
      if (!zh) return;
      if (msg) msg.innerHTML = `<span style="font-size:12px; color:var(--muted);">Traduzindo via Sidecar IA...</span>`;
      try {
        const resp = await fetch("/api/v1/translate", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ text: zh, from_lang: "zh", to_lang: "pt" }),
        });
        const data = await resp.json();
        if (!resp.ok) throw new Error(data.error || "Sidecar IA desligado (use mlab-full ou digite a tradução manualmente)");
        if ($("custom-pt")) $("custom-pt").value = data.translated_text || data.target_text || "";
        if (msg) msg.innerHTML = "";
      } catch (err) {
        if (msg) msg.innerHTML = `<div class="flash is-err-flash">${escapeHTML(err.message)}</div>`;
      }
    });

    $("btn-custom-save")?.addEventListener("click", async () => {
      const zh = $("custom-zh")?.value?.trim();
      const pt = $("custom-pt")?.value?.trim();
      const note = $("custom-note")?.value?.trim();
      const msg = $("custom-sentence-msg");
      try {
        const resp = await fetch("/api/v1/games/custom-sentences", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ chinese_text: zh, translation_pt: pt, source_note: note }),
        });
        const data = await resp.json();
        if (!resp.ok) throw new Error(data.error || "Falha ao salvar frase");
        if ($("custom-zh")) $("custom-zh").value = "";
        if ($("custom-pt")) $("custom-pt").value = "";
        if ($("custom-note")) $("custom-note").value = "";
        applyProgressSummary(data.progress);
        if (msg) msg.innerHTML = `<div class="flash">✓ Minha frase salva na Jornada.</div>`;
        refreshCustomSentences();
      } catch (err) {
        if (msg) msg.innerHTML = `<div class="flash is-err-flash">${escapeHTML(err.message)}</div>`;
      }
    });
  }

  document.addEventListener("DOMContentLoaded", () => {
    const root = document.querySelector("[data-games-root]");
    if (!root) return;

    for (const btn of root.querySelectorAll("[data-game-format]")) {
      btn.addEventListener("click", () => startJourney(btn.dataset.gameFormat, currentTrack));
    }
    for (const btn of root.querySelectorAll("[data-game-track]")) {
      btn.addEventListener("click", () => startJourney(currentFormat, btn.dataset.gameTrack));
    }
    setupCustomPanel();
    document.addEventListener("keydown", (e) => {
      if (e.ctrlKey || e.altKey || e.metaKey) return;
      if (window.MandarimNav && typeof window.MandarimNav.isDrawerOpen === "function" && window.MandarimNav.isDrawerOpen()) {
        return;
      }
      if (window.MandarimPleco && typeof window.MandarimPleco.isOverlayOpen === "function" && window.MandarimPleco.isOverlayOpen()) {
        return;
      }
      const tag = e.target?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || e.target?.isContentEditable) {
        return;
      }
      const q = session?.questions?.[qIndex];
      if (!q) return;
      const key = (e.key || "").toLowerCase();
      if (e.key === "Enter" || (answered && e.code === "Space")) {
        if (answered) {
          e.preventDefault();
          advanceQuestion();
        } else if (q.challenge_type === "assemble" && chosenTokenIndices.length > 0) {
          e.preventDefault();
          $("btn-sb-check")?.click();
        }
      } else if ((key === "e" || key === "r") && answered) {
        e.preventDefault();
        playQuestionAudio(q.audio_url, q.tts_text);
      }
    });
    startJourney("mixed", "auto");

    window.MandarimGamesGamepad = {
      active: () => Boolean(document.getElementById("games-stage") && document.querySelector("[data-games-root]")),
      stageRoot: () => document.getElementById("games-stage"),
      undo: () => {
        const q = session?.questions?.[qIndex];
        if (!answered && q?.challenge_type === "assemble" && chosenTokenIndices.length > 0) {
          const removed = chosenTokenIndices.pop();
          const st = $("games-stage");
          if (st) {
            renderAssemble(st, q);
            restoreGameFocus(st, "remove-answer", removed);
          }
          return true;
        }
        return false;
      },
      submitOrNext: () => {
        const nextBtn = $("btn-game-next");
        if (nextBtn) {
          nextBtn.click();
          setTimeout(() => restoreGameFocus($("games-stage"), "next-round", 0), 30);
          return true;
        }
        const checkBtn = $("btn-sb-check") || $("btn-typing-check");
        if (checkBtn) {
          checkBtn.click();
          return true;
        }
        const replay = $("btn-replay-game");
        if (replay) {
          replay.click();
          return true;
        }
        return false;
      },
      audio: () => {
        const q = session?.questions?.[qIndex];
        if (!q) return false;
        playQuestionAudio(q.audio_url, q.tts_text);
        return true;
      },
    };
  });
})();
