(function () {
  "use strict";

  const $ = (id) => document.getElementById(id);

  let session = null;
  let qIndex = 0;
  let score = 0;
  let combo = 0;
  let bestCombo = 0;
  let answered = false;
  let chosenTokenIndices = [];
  let sprintTimer = null;
  let sprintLeft = 45;
  let activeAudio = null;

  function escapeHTML(str) {
    return String(str || "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function speakZh(text) {
    if (!text || !("speechSynthesis" in window)) return;
    try {
      window.speechSynthesis.cancel();
      const u = new SpeechSynthesisUtterance(text);
      u.lang = "zh-CN";
      u.rate = 0.88;
      window.speechSynthesis.speak(u);
    } catch {
      // Ignore synthesis restrictions
    }
  }

  function playQuestionAudio(audioURL, ttsText) {
    if (activeAudio) {
      activeAudio.pause();
      activeAudio = null;
    }
    if (audioURL) {
      const a = new Audio(audioURL);
      activeAudio = a;
      a.play().catch(() => speakZh(ttsText));
      a.onerror = () => speakZh(ttsText);
      return;
    }
    speakZh(ttsText);
  }

  function updateHUD() {
    if ($("game-score")) $("game-score").textContent = String(score);
    if ($("game-combo")) $("game-combo").textContent = `${combo}x`;
    const total = session?.questions?.length || 0;
    if ($("game-progress")) $("game-progress").textContent = `${Math.min(qIndex + 1, total)}/${total}`;
    const timerBox = $("game-timer-pill");
    if (timerBox) {
      timerBox.classList.toggle("hidden", session?.mode !== "radical_sprint");
      if ($("game-timer")) $("game-timer").textContent = `${sprintLeft}s`;
    }
  }

  function stopSprintTimer() {
    clearInterval(sprintTimer);
    sprintTimer = null;
  }

  function startSprintTimer() {
    stopSprintTimer();
    sprintLeft = 45;
    updateHUD();
    sprintTimer = setInterval(() => {
      sprintLeft--;
      updateHUD();
      if (sprintLeft <= 0) {
        stopSprintTimer();
        renderSummary("Tempo esgotado no Sprint!");
      }
    }, 1000);
  }

  async function startMode(mode) {
    stopSprintTimer();
    for (const btn of document.querySelectorAll("[data-game-mode]")) {
      btn.classList.toggle("active", btn.dataset.gameMode === mode);
    }
    const stage = $("games-stage");
    stage.innerHTML = `<div class="card"><p style="color:var(--muted);">Montando sessão com seus dados reais...</p></div>`;

    try {
      const resp = await fetch(`/api/v1/games/session?mode=${encodeURIComponent(mode)}&count=10`);
      const data = await resp.json();
      if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`);
      session = data;
      qIndex = 0;
      score = 0;
      combo = 0;
      bestCombo = 0;
      answered = false;
      chosenTokenIndices = [];

      if (!session.questions || session.questions.length === 0) {
        stage.innerHTML = `
          <div class="card">
            <h3>Nenhum item suficiente para este modo ainda</h3>
            <p style="color:var(--muted); margin:6px 0 0;">
              Destrave alguns Hanzi no Dashboard ou importe o corpus com <code>./bin/importer enrich</code>.
            </p>
          </div>
        `;
        return;
      }

      if (mode === "radical_sprint") {
        startSprintTimer();
      }
      renderCurrentQuestion();
    } catch (err) {
      stage.innerHTML = `<div class="card"><div class="flash">${escapeHTML(err.message)}</div></div>`;
    }
  }

  function renderSummary(heading = "Sessão concluída!") {
    stopSprintTimer();
    const stage = $("games-stage");
    const total = session?.questions?.length || 0;
    stage.innerHTML = `
      <div class="card" style="text-align:center; padding: 28px 18px;">
        <div class="badge hsk" style="margin-bottom:10px;">${escapeHTML(session?.title || "Jogo")}</div>
        <h2 style="margin:0 0 8px;">${escapeHTML(heading)}</h2>
        <p style="color:var(--muted); margin:0 0 18px;">
          Pontuação final: <strong style="color:#fbbf24;">${score}</strong> ·
          Maior combo: <strong style="color:#86efac;">${bestCombo}x</strong> ·
          Rodadas: <strong>${total}</strong>
        </p>
        <div style="display:flex; justify-content:center; gap:10px; flex-wrap:wrap;">
          <button class="btn btn-primary" type="button" id="btn-replay-game">🔁 Jogar Novamente</button>
        </div>
      </div>
    `;
    $("btn-replay-game")?.addEventListener("click", () => startMode(session.mode));
  }

  function renderCurrentQuestion() {
    updateHUD();
    const stage = $("games-stage");
    const q = session?.questions?.[qIndex];
    if (!q) {
      renderSummary();
      return;
    }

    if (session.mode === "sentence_builder") {
      renderSentenceBuilder(stage, q);
    } else {
      renderMultipleChoice(stage, q);
    }
  }

  function renderSentenceBuilder(stage, q) {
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
      : `<span style="color:var(--muted); font-size:13px;">Toque nas palavras abaixo na ordem correta...</span>`;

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
        <div style="display:flex; justify-content:space-between; align-items:center; gap:8px; flex-wrap:wrap; margin-bottom:10px;">
          <span class="badge hsk">Montagem de Frases</span>
          <span class="badge">${escapeHTML(q.prompt_sub || "")}</span>
        </div>
        <div style="font-size:20px; font-weight:700; margin-bottom:4px;">${escapeHTML(q.prompt)}</div>
        ${q.hint_pt && q.hint_pt !== q.prompt ? `<div style="font-size:12.5px; color:var(--muted); margin-bottom:12px;">EN: ${escapeHTML(q.hint_pt)}</div>` : ""}

        <div class="game-answer-tray" id="sb-tray">${selectedHTML}</div>
        <div class="game-chip-pool" id="sb-pool">${poolHTML}</div>

        <div id="game-feedback" style="margin-top:12px;"></div>
        <div style="display:flex; gap:8px; flex-wrap:wrap; margin-top:14px;">
          ${
            !answered
              ? `<button type="button" class="btn btn-primary" id="btn-sb-check">✓ Verificar Ordem</button>
                 <button type="button" class="btn btn-ghost" id="btn-sb-clear">Limpar</button>`
              : `<button type="button" class="btn btn-ghost" id="btn-sb-audio">🔊 Ouvir Frase</button>
                 <button type="button" class="btn btn-primary" id="btn-game-next">Próxima →</button>`
          }
        </div>
      </div>
    `;

    $("sb-tray")?.addEventListener("click", (e) => {
      if (answered) return;
      const btn = e.target.closest("[data-remove-slot]");
      if (!btn) return;
      chosenTokenIndices.splice(Number(btn.dataset.removeSlot), 1);
      renderSentenceBuilder(stage, q);
    });

    $("sb-pool")?.addEventListener("click", (e) => {
      if (answered) return;
      const btn = e.target.closest("[data-pick-idx]");
      if (!btn) return;
      const idx = Number(btn.dataset.pickIdx);
      if (!chosenTokenIndices.includes(idx)) {
        chosenTokenIndices.push(idx);
        renderSentenceBuilder(stage, q);
      }
    });

    $("btn-sb-clear")?.addEventListener("click", () => {
      chosenTokenIndices = [];
      renderSentenceBuilder(stage, q);
    });

    $("btn-sb-check")?.addEventListener("click", () => {
      const built = chosenTokenIndices.map((idx) => q.shuffled_chips[idx].text).join("");
      const ok = built === q.answer_text;
      answered = true;
      if (ok) {
        combo++;
        bestCombo = Math.max(bestCombo, combo);
        score += 100 + combo * 15;
      } else {
        combo = 0;
      }
      updateHUD();
      renderSentenceBuilder(stage, q);
      const fb = $("game-feedback");
      if (fb) {
        fb.innerHTML = ok
          ? `<div class="flash">✓ Correto! <strong>${escapeHTML(q.answer_text)}</strong> · ${escapeHTML(q.pinyin)}</div>`
          : `<div class="flash" style="border-color:rgba(244,63,94,0.45); background:rgba(244,63,94,0.12); color:#fda4af;">✗ Resposta esperada: <strong>${escapeHTML(q.answer_text)}</strong> (${escapeHTML(q.pinyin)})</div>`;
      }
      playQuestionAudio(q.audio_url, q.tts_text);
    });

    $("btn-sb-audio")?.addEventListener("click", () => playQuestionAudio(q.audio_url, q.tts_text));
    $("btn-game-next")?.addEventListener("click", advanceQuestion);
  }

  function renderMultipleChoice(stage, q) {
    const isAudio = session.mode === "audio_confusables";
    const optsHTML = (q.options || [])
      .map(
        (opt, i) => `
          <button type="button" class="game-option-btn" data-opt-idx="${i}">
            <span class="game-opt-main">${escapeHTML(opt.label)}</span>
            ${opt.sub ? `<span class="game-opt-sub">${escapeHTML(opt.sub)}</span>` : ""}
            <span class="game-opt-mean hidden">${escapeHTML(opt.meaning || "")}</span>
          </button>
        `
      )
      .join("");

    stage.innerHTML = `
      <div class="card" style="text-align:center;">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:8px; margin-bottom:10px;">
          <span class="badge hsk">${escapeHTML(session.title)}</span>
          <span class="badge">${isAudio ? "Sósias & Tons" : "Kangxi PT-BR"}</span>
        </div>

        ${
          isAudio
            ? `<div style="margin: 10px 0 14px;">
                 <button type="button" class="btn btn-primary" id="btn-play-quiz">🔊 Tocar Áudio</button>
                 <div style="font-size:12.5px; color:var(--muted); margin-top:8px;">${escapeHTML(q.prompt)}</div>
               </div>`
            : `<div style="margin: 8px 0 14px;">
                 <div style="font-size:52px; font-weight:800; color:#fef3c7; line-height:1.15;">${escapeHTML(q.prompt)}</div>
                 <div style="font-size:13px; color:var(--muted); margin-top:4px;">${escapeHTML(q.prompt_sub || "")}</div>
               </div>`
        }

        <div class="game-options-grid" id="mc-options">${optsHTML}</div>
        <div id="game-feedback" style="margin-top:12px;"></div>
        <div id="game-next-wrap" class="hidden" style="margin-top:12px; display:flex; justify-content:center; gap:8px;">
          <button type="button" class="btn btn-primary" id="btn-game-next">Próxima →</button>
        </div>
      </div>
    `;

    if (isAudio) {
      playQuestionAudio(q.audio_url, q.tts_text);
      $("btn-play-quiz")?.addEventListener("click", () => playQuestionAudio(q.audio_url, q.tts_text));
    }

    $("mc-options")?.addEventListener("click", (e) => {
      if (answered) return;
      const btn = e.target.closest("[data-opt-idx]");
      if (!btn) return;
      const picked = Number(btn.dataset.optIdx);
      answered = true;
      const ok = picked === q.answer_idx;
      if (ok) {
        combo++;
        bestCombo = Math.max(bestCombo, combo);
        score += 100 + combo * 10;
      } else {
        combo = 0;
      }
      updateHUD();

      for (const ob of stage.querySelectorAll(".game-option-btn")) {
        ob.disabled = true;
        const idx = Number(ob.dataset.optIdx);
        ob.querySelector(".game-opt-mean")?.classList.remove("hidden");
        if (idx === q.answer_idx) {
          ob.classList.add("is-correct");
        } else if (idx === picked) {
          ob.classList.add("is-wrong");
        }
      }

      const fb = $("game-feedback");
      if (fb) {
        fb.innerHTML = ok
          ? `<div class="flash">✓ Acertou! ${escapeHTML(q.hint_pt || q.answer_text)}</div>`
          : `<div class="flash" style="border-color:rgba(244,63,94,0.45); background:rgba(244,63,94,0.12); color:#fda4af;">✗ Era <strong>${escapeHTML(q.answer_text)}</strong> · ${escapeHTML(q.hint_pt || "")}</div>`;
      }
      $("game-next-wrap")?.classList.remove("hidden");
      $("btn-game-next")?.addEventListener("click", advanceQuestion);
    });
  }

  function advanceQuestion() {
    answered = false;
    chosenTokenIndices = [];
    qIndex++;
    if (qIndex >= (session?.questions?.length || 0)) {
      renderSummary();
      return;
    }
    renderCurrentQuestion();
  }

  document.addEventListener("DOMContentLoaded", () => {
    const root = document.querySelector("[data-games-root]");
    if (!root) return;
    for (const btn of root.querySelectorAll("[data-game-mode]")) {
      btn.addEventListener("click", () => startMode(btn.dataset.gameMode));
    }
    startMode("sentence_builder");
  });
})();
