(function () {
  "use strict";

  const CJK_RE = /[\u3400-\u4dbf\u4e00-\u9fff]+/g;
  const EXAMPLE_BLOCK_RE = /:::example\s*\n([\s\S]*?)\n:::/g;
  const LESSON_BLOCK_RE = /:::lesson\s*\n([\s\S]*?)\n:::/g;

  const LENS_ITEMS = [
    { id: "role_in_sentence", icon: "🎯", label: "Papel na frase", desc: "Função desta palavra neste contexto" },
    { id: "sentence_structure", icon: "🧩", label: "Estrutura da frase", desc: "Blocos gramaticais, literal vs natural" },
    { id: "nuance", icon: "⚖️", label: "Nuance & parecidas", desc: "Diferença entre sinônimos e usos" },
    { id: "hanzi_logic", icon: "汉字", label: "Lógica dos Hanzi", desc: "Como cada caractere forma a palavra" },
    { id: "examples_i1", icon: "🔄", label: "Exemplos i+1", desc: "Frases curtas para aprovar e salvar" },
    { id: "create_lesson", icon: "🎓", label: "Virar aula do curso", desc: "Gera e salva lição completa em /grammar" },
  ];

  function escapeHTML(str) {
    return String(str || "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  function stripExampleBlocks(text) {
    return String(text || "")
      .replace(EXAMPLE_BLOCK_RE, "")
      .replace(LESSON_BLOCK_RE, "")
      .replace(/\n{3,}/g, "\n\n")
      .trim();
  }

  function parseLessons(text) {
    const out = [];
    const raw = String(text || "");
    LESSON_BLOCK_RE.lastIndex = 0;
    let m;
    while ((m = LESSON_BLOCK_RE.exec(raw)) !== null) {
      let body = String(m[1] || "").trim();
      body = body.replace(/^```(?:json)?/i, "").replace(/```$/, "").trim();
      try {
        const parsed = JSON.parse(body);
        if (parsed && parsed.title && parsed.summary) {
          out.push(parsed);
        }
      } catch {
        // Ignore malformed streaming chunks until complete.
      }
    }
    return out;
  }

  function renderLessonCardsHTML(lessons) {
    if (!Array.isArray(lessons) || lessons.length === 0) return "";
    return lessons
      .map((l) => {
        const encoded = encodeURIComponent(JSON.stringify(l));
        return `
          <div class="tutor-ex-card tutor-lesson-card">
            <div class="tutor-ex-head">
              <span class="badge" style="border-color:rgba(167,139,250,0.55); color:#ddd6fe;">🎓 Nova Aula para o Curso</span>
              ${l.hsk_level ? `<span class="badge hsk">HSK ${l.hsk_level === 7 ? "7-9" : l.hsk_level}</span>` : ""}
            </div>
            <div style="font-size:15px; font-weight:800; color:#f8fafc; margin:4px 0 2px;">${escapeHTML(l.title)}</div>
            ${l.pattern ? `<div style="font-size:12px; color:#93c5fd; margin-bottom:4px;">${escapeHTML(l.pattern)}</div>` : ""}
            <div style="font-size:12.5px; color:#cbd5e1; margin-bottom:8px;">${escapeHTML(l.summary)}</div>
            <div class="tutor-ex-actions">
              <button type="button" class="btn btn-primary btn-sm" data-save-tutor-lesson="${encoded}">🎓 Salvar Aula no Curso</button>
              <span class="tutor-ex-feedback" role="status"></span>
            </div>
          </div>`;
      })
      .join("");
  }

  function parseExamples(text) {
    const out = [];
    const raw = String(text || "");
    EXAMPLE_BLOCK_RE.lastIndex = 0;
    let m;
    while ((m = EXAMPLE_BLOCK_RE.exec(raw)) !== null) {
      const ex = { target: "", chinese_text: "", pinyin_text: "", translation_pt: "" };
      for (const line of String(m[1] || "").split("\n")) {
        const idx = line.indexOf(":");
        if (idx <= 0) continue;
        const k = line.slice(0, idx).trim().toLowerCase();
        const v = line.slice(idx + 1).trim();
        if (k === "target" || k === "palavra" || k === "word") ex.target = v;
        else if (k === "zh" || k === "chinese" || k === "frase") ex.chinese_text = v;
        else if (k === "pinyin" || k === "py") ex.pinyin_text = v;
        else if (k === "pt" || k === "translation" || k === "traducao" || k === "tradução") ex.translation_pt = v;
      }
      if (ex.chinese_text) out.push(ex);
    }
    return out;
  }

  function renderTextWithClickableCJK(text) {
    const raw = stripExampleBlocks(text);
    let out = "";
    let lastIdx = 0;
    CJK_RE.lastIndex = 0;
    let m;
    while ((m = CJK_RE.exec(raw)) !== null) {
      if (m.index > lastIdx) out += escapeHTML(raw.slice(lastIdx, m.index));
      const chunk = m[0];
      out += `<span class="charai-cjk" data-pleco-text tabindex="0" title="Clique para abrir no Pleco">${escapeHTML(chunk)}</span>`;
      lastIdx = m.index + chunk.length;
    }
    if (lastIdx < raw.length) out += escapeHTML(raw.slice(lastIdx));
    return out.replace(/\n/g, "<br/>");
  }

  function renderExampleCardsHTML(examples, defaultTarget, threadID) {
    if (!Array.isArray(examples) || examples.length === 0) return "";
    return examples
      .map((ex, i) => {
        const target = ex.target || defaultTarget || "";
        return `
          <div class="tutor-ex-card" data-tutor-ex-card="${i}">
            <div class="tutor-ex-head">
              <span class="badge">🤖 Sugestão de Exemplo</span>
              <label class="tutor-ex-target-lbl">
                Palavra:
                <input type="text" class="input tutor-ex-target-inp" value="${escapeHTML(target)}" placeholder="ex.: 就" />
              </label>
            </div>
            <div class="tutor-ex-zh" data-pleco-text tabindex="0">${escapeHTML(ex.chinese_text)}</div>
            ${ex.pinyin_text ? `<div class="tutor-ex-py">${escapeHTML(ex.pinyin_text)}</div>` : ""}
            ${ex.translation_pt ? `<div class="tutor-ex-pt">${escapeHTML(ex.translation_pt)}</div>` : ""}
            <div class="tutor-ex-actions">
              <button
                type="button"
                class="btn btn-primary btn-sm"
                data-save-tutor-ex="1"
                data-ex-zh="${escapeHTML(ex.chinese_text)}"
                data-ex-py="${escapeHTML(ex.pinyin_text || "")}"
                data-ex-pt="${escapeHTML(ex.translation_pt || "")}"
                data-ex-thread="${escapeHTML(threadID || "")}"
              >＋ Permitir e salvar exemplo</button>
              <span class="tutor-ex-feedback" role="status"></span>
            </div>
          </div>`;
      })
      .join("");
  }

  function buildLensMenuHTML() {
    return LENS_ITEMS.map(
      (l) => `
        <button type="button" class="charai-pop-opt" data-inline-lens="${l.id}">
          <strong>${l.icon} ${escapeHTML(l.label)}</strong>
          <small>${escapeHTML(l.desc)}</small>
        </button>`
    ).join("");
  }

  let plecoState = { sentence: "", word: "", hanzi: "", source: "Pleco", threadID: "" };
  let activeAbort = null;

  function setPlecoContext(next) {
    plecoState = {
      sentence: String(next?.sentence || "").trim(),
      word: String(next?.word || "").trim(),
      hanzi: String(next?.hanzi || "").trim(),
      source: next?.source || "Pleco",
      threadID: "",
    };
    const bar = document.getElementById("pleco-tutor-bar");
    const panel = document.getElementById("pleco-tutor-panel");
    const scopeEl = document.getElementById("pleco-tutor-scope");
    if (bar) {
      const hasAny = Boolean(plecoState.sentence || plecoState.word || plecoState.hanzi);
      bar.hidden = !hasAny;
      if (scopeEl) {
        const ref = plecoState.sentence || plecoState.word || plecoState.hanzi;
        const len = Array.from(ref).length;
        scopeEl.textContent = plecoState.sentence
          ? `🔒 Só esta frase (${len} chars)`
          : `🔒 Só este termo (${len} chars)`;
      }
    }
    if (panel) {
      panel.hidden = true;
      panel.innerHTML = "";
    }
    document.getElementById("pleco-tutor-menu")?.classList.add("hidden");
  }

  async function runInlineAnalyze(hostEl, ctx, lens, question) {
    if (!hostEl) return;
    activeAbort?.abort();
    activeAbort = new AbortController();
    const scopeText = ctx.sentence || ctx.word || ctx.hanzi || "";
    const scopeLabel = ctx.sentence
      ? `só esta frase (${Array.from(ctx.sentence).length} chars)`
      : `só este termo (${Array.from(scopeText).length} chars)`;

    hostEl.hidden = false;
    hostEl.innerHTML = `
      <div class="tutor-inline-head">
        <strong>🤖 Tutor AI · Gemini</strong>
        <span class="tutor-privacy-pill">🔒 ${escapeHTML(scopeLabel)}</span>
        <button type="button" class="btn btn-ghost btn-sm" data-inline-tutor-close="1" title="Fechar análise">✕</button>
      </div>
      <div class="tutor-inline-body">Consultando Gemini…</div>
      <div class="tutor-inline-examples"></div>
      <div class="tutor-inline-foot hidden">
        <a class="btn btn-blue btn-sm" data-inline-tutor-open href="/tutor">↗ Abrir no Chat Tutor</a>
      </div>
    `;

    const bodyEl = hostEl.querySelector(".tutor-inline-body");
    const exEl = hostEl.querySelector(".tutor-inline-examples");
    const footEl = hostEl.querySelector(".tutor-inline-foot");
    const openLink = hostEl.querySelector("[data-inline-tutor-open]");

    let accText = "";
    let threadID = ctx.threadID || "";
    let suggested = [];

    try {
      const resp = await fetch("/api/v1/tutor/analyze", {
        method: "POST",
        headers: { "Content-Type": "application/json", Accept: "text/event-stream" },
        body: JSON.stringify({
          thread_id: threadID,
          lens,
          sentence: ctx.sentence,
          word: ctx.word,
          hanzi: ctx.hanzi,
          question: question || "",
          scope_label: scopeLabel,
          source_label: ctx.source || "Pleco",
        }),
        signal: activeAbort.signal,
      });
      if (!resp.ok) {
        const err = await resp.json().catch(() => ({}));
        throw new Error(err.error || `HTTP ${resp.status}`);
      }
      const reader = resp.body.getReader();
      const decoder = new TextDecoder();
      let buf = "";

      const handleEvent = (rawBlock) => {
        let evName = "message";
        const dataLines = [];
        for (const line of rawBlock.split("\n")) {
          if (line.startsWith("event:")) evName = line.slice(6).trim();
          else if (line.startsWith("data:")) dataLines.push(line.slice(5).trim());
        }
        if (!dataLines.length) return;
        let payload = null;
        try {
          payload = JSON.parse(dataLines.join("\n"));
        } catch {
          return;
        }
        if (evName === "thread" && payload?.id) {
          threadID = payload.id;
          ctx.threadID = threadID;
          if (openLink) openLink.setAttribute("href", `/tutor?thread=${encodeURIComponent(threadID)}`);
        } else if (evName === "delta" && payload?.content) {
          accText += payload.content;
          if (bodyEl) bodyEl.innerHTML = renderTextWithClickableCJK(accText);
        } else if (evName === "done") {
          if (payload?.thread_id) {
            threadID = payload.thread_id;
            ctx.threadID = threadID;
            if (openLink) openLink.setAttribute("href", `/tutor?thread=${encodeURIComponent(threadID)}`);
          }
          suggested = Array.isArray(payload?.suggested_examples) && payload.suggested_examples.length
            ? payload.suggested_examples
            : parseExamples(accText);
          if (bodyEl) bodyEl.innerHTML = renderTextWithClickableCJK(accText);
          if (exEl) {
            const lCards = renderLessonCardsHTML(parseLessons(accText));
            const eCards = suggested.length ? renderExampleCardsHTML(suggested, ctx.word || ctx.hanzi, threadID) : "";
            if (eCards || lCards) exEl.innerHTML = eCards + lCards;
          }
          footEl?.classList.remove("hidden");
        } else if (evName === "error") {
          throw new Error(payload?.error || "Erro durante análise do Tutor.");
        }
      };

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true }).replaceAll("\r\n", "\n");
        let sep;
        while ((sep = buf.indexOf("\n\n")) !== -1) {
          const block = buf.slice(0, sep).trim();
          buf = buf.slice(sep + 2);
          if (block) handleEvent(block);
        }
      }
      if (buf.trim()) handleEvent(buf.trim());
    } catch (err) {
      if (err.name === "AbortError") return;
      if (bodyEl) {
        bodyEl.innerHTML = `<div class="flash is-err-flash">${escapeHTML(err.message)} <a href="/tutor" style="color:#93c5fd; margin-left:6px;">Configurar Gemini →</a></div>`;
      }
    } finally {
      activeAbort = null;
    }
  }

  document.addEventListener("click", async (e) => {
    // Delete saved AI example anywhere in Dictionary/Study/Reader.
    const delBtn = e.target.closest("[data-delete-word-example]");
    if (delBtn) {
      e.preventDefault();
      const id = delBtn.dataset.deleteWordExample;
      if (!id) return;
      delBtn.disabled = true;
      try {
        const resp = await fetch(`/api/v1/tutor/examples/${encodeURIComponent(id)}`, { method: "DELETE" });
        if (resp.ok || resp.status === 204) {
          delBtn.closest(".example-item")?.remove();
        } else {
          delBtn.disabled = false;
        }
      } catch {
        delBtn.disabled = false;
      }
      return;
    }

    // Approve & save suggested Tutor example.
    const saveExBtn = e.target.closest("[data-save-tutor-ex]");
    if (saveExBtn) {
      e.preventDefault();
      const card = saveExBtn.closest(".tutor-ex-card");
      const targetInp = card?.querySelector(".tutor-ex-target-inp");
      const fb = card?.querySelector(".tutor-ex-feedback");
      const targetWord = (targetInp?.value || "").trim();
      if (!targetWord) {
        if (fb) fb.textContent = "Informe a palavra alvo.";
        return;
      }
      saveExBtn.disabled = true;
      if (fb) fb.textContent = "Salvando…";
      try {
        const resp = await fetch("/api/v1/tutor/examples", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            target_word: targetWord,
            chinese_text: saveExBtn.dataset.exZh || "",
            pinyin_text: saveExBtn.dataset.exPy || "",
            translation_pt: saveExBtn.dataset.exPt || "",
            source: "tutor_ai",
            thread_id: saveExBtn.dataset.exThread || "",
          }),
        });
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`);
        saveExBtn.textContent = `✓ Salvo em ${targetWord}`;
        if (fb) fb.textContent = "";
      } catch (err) {
        saveExBtn.disabled = false;
        if (fb) fb.textContent = err.message;
      }
      return;
    }

    // Close inline panel.
    const closeInline = e.target.closest("[data-inline-tutor-close]");
    if (closeInline) {
      activeAbort?.abort();
      const panel = closeInline.closest(".tutor-inline-panel");
      if (panel) {
        panel.hidden = true;
        panel.innerHTML = "";
      }
      return;
    }

    // Toggle Pleco overlay Tutor menu.
    const plecoToggle = e.target.closest("#pleco-tutor-btn");
    if (plecoToggle) {
      e.preventDefault();
      const menu = document.getElementById("pleco-tutor-menu");
      if (menu) {
        if (!menu.innerHTML.trim()) menu.innerHTML = buildLensMenuHTML();
        menu.classList.toggle("hidden");
      }
      return;
    }

    // Click a lens inside Pleco overlay menu.
    const plecoLens = e.target.closest("#pleco-tutor-menu [data-inline-lens]");
    if (plecoLens) {
      e.preventDefault();
      document.getElementById("pleco-tutor-menu")?.classList.add("hidden");
      const q = (document.getElementById("pleco-tutor-q")?.value || "").trim();
      runInlineAnalyze(document.getElementById("pleco-tutor-panel"), plecoState, plecoLens.dataset.inlineLens, q);
      return;
    }

    // Submit free question inside Pleco overlay.
    if (e.target.closest("#pleco-tutor-ask-btn")) {
      e.preventDefault();
      const inp = document.getElementById("pleco-tutor-q");
      const q = (inp?.value || "").trim();
      if (!q) return;
      document.getElementById("pleco-tutor-menu")?.classList.add("hidden");
      runInlineAnalyze(document.getElementById("pleco-tutor-panel"), plecoState, "free_question", q);
      if (inp) inp.value = "";
      return;
    }

    // Reader inspector Tutor button toggle.
    const readerToggle = e.target.closest("[data-reader-tutor-toggle]");
    if (readerToggle) {
      e.preventDefault();
      const wrap = readerToggle.closest(".tutor-menu-wrap");
      const menu = wrap?.querySelector(".tutor-lens-popover");
      if (menu) {
        if (!menu.innerHTML.trim()) menu.innerHTML = buildLensMenuHTML();
        menu.classList.toggle("hidden");
      }
      return;
    }

    // Reader inspector lens click.
    const readerLens = e.target.closest(".reader-tutor-wrap [data-inline-lens]");
    if (readerLens) {
      e.preventDefault();
      const wrap = readerLens.closest(".reader-tutor-wrap");
      const btn = wrap?.querySelector("[data-reader-tutor-toggle]");
      wrap?.querySelector(".tutor-lens-popover")?.classList.add("hidden");
      const ctx = {
        sentence: btn?.dataset.tutorSentence || "",
        word: btn?.dataset.tutorWord || "",
        hanzi: btn?.dataset.tutorHanzi || "",
        source: btn?.dataset.tutorSource || "Leitor i+1",
        threadID: "",
      };
      runInlineAnalyze(document.getElementById("reader-tutor-panel"), ctx, readerLens.dataset.inlineLens, "");
      return;
    }

    const saveLessonBtn = e.target.closest("[data-save-tutor-lesson]");
    if (saveLessonBtn) {
      e.preventDefault();
      const fb = saveLessonBtn.parentElement?.querySelector(".tutor-ex-feedback");
      saveLessonBtn.disabled = true;
      try {
        const lesson = JSON.parse(decodeURIComponent(saveLessonBtn.dataset.saveTutorLesson));
        lesson.source = "tutor_ai";
        const res = await fetch("/api/v1/grammar/lessons", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(lesson),
        });
        const data = await res.json();
        if (!res.ok) throw new Error(data.error || "Falha ao salvar aula");
        saveLessonBtn.textContent = "✓ Salva no Curso!";
        if (fb) fb.innerHTML = `<a href="/grammar?lesson=${encodeURIComponent(data.lesson.id)}" style="color:#86efac; font-weight:700;">Abrir no Curso →</a>`;
      } catch (err) {
        saveLessonBtn.disabled = false;
        if (fb) fb.textContent = "Erro: " + err.message;
      }
      return;
    }

    if (!e.target.closest(".tutor-menu-wrap")) {
      for (const m of document.querySelectorAll(".tutor-lens-popover")) {
        m.classList.add("hidden");
      }
    }
  });

  document.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && e.target?.id === "pleco-tutor-q") {
      e.preventDefault();
      document.getElementById("pleco-tutor-ask-btn")?.click();
    }
  });

  window.MandarimTutorInline = {
    setContext: setPlecoContext,
    stripExampleBlocks,
    parseExamples,
    parseLessons,
    renderTextWithClickableCJK,
    renderExampleCardsHTML,
    renderLessonCardsHTML,
    buildLensMenuHTML,
    LENS_ITEMS,
  };
})();
