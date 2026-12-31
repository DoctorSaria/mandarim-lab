(function () {
  "use strict";

  const DEFAULT_PRESETS = [
    "gemini-3.5-flash-lite",
    "gemini-3.1-flash-lite",
    "gemini-4-hydrogen",
  ];
  const WORD_SEG = typeof Intl.Segmenter === "function"
    ? new Intl.Segmenter("zh", { granularity: "word" })
    : null;
  const HANZI_RE = /\p{Script=Han}/u;

  function qs(id) {
    return document.getElementById(id);
  }

  function escapeHTML(str) {
    return String(str || "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  function autoGrow(el) {
    if (!el || el.tagName !== "TEXTAREA") return;
    el.style.height = "auto";
    const next = Math.min(180, Math.max(54, el.scrollHeight));
    el.style.height = `${next}px`;
    el.style.overflowY = el.scrollHeight > 180 ? "auto" : "hidden";
  }

  function init() {
    const root = qs("tutor-app");
    if (!root) return;

    const inline = window.MandarimTutorInline;
    const storeAvailable = root.dataset.storeAvailable === "true";

    let profile = {
      configured: root.dataset.configured === "true",
      base_url: root.dataset.baseUrl || "https://generativelanguage.googleapis.com",
      model: root.dataset.defaultModel || "gemini-3.5-flash-lite",
      key_hint: root.dataset.keyHint || "",
      response_mode: root.dataset.defaultMode || "concise",
      pinyin_mode: root.dataset.defaultPinyin || "smart",
      use_srs_context: root.dataset.defaultSrs !== "false",
      allow_example_suggestions: root.dataset.defaultExamples !== "false",
    };
    let availableModels = [...DEFAULT_PRESETS];
    let threads = [];
    let activeFilter = "";
    let activeThreadId = "";
    let activeMessages = [];
    let streaming = false;
    let streamAbort = null;

    const listEl = qs("tutor-thread-list");
    const titleEl = qs("tutor-active-title");
    const metaEl = qs("tutor-active-meta");
    const bannerEl = qs("tutor-banner");
    const messagesEl = qs("tutor-messages");
    const anchorCardEl = qs("tutor-anchor-card");
    const anchorScopeEl = qs("tutor-anchor-scope");
    const anchorTokensEl = qs("tutor-anchor-tokens");
    const modeSel = qs("tutor-mode-sel");
    const pinyinSel = qs("tutor-pinyin-sel");
    const srsToggle = qs("tutor-srs-toggle");
    const modelQuickEl = qs("tutor-model-quick");
    const statusPillEl = qs("tutor-status-pill");
    const inputEl = qs("tutor-input");
    const sendBtn = qs("tutor-send-btn");
    const stopBtn = qs("tutor-stop-btn");
    const composerForm = qs("tutor-composer");
    const optionsModal = qs("tutor-options-modal");
    const optionsBackdrop = qs("tutor-options-backdrop");
    const optionsForm = qs("tutor-options-form");
    const chatNavBtn = qs("nav-chat-btn");
    const chatNavPop = qs("chat-nav-popover");

    function showBanner(msg, isErr) {
      if (!bannerEl) return;
      if (!msg) {
        bannerEl.classList.add("hidden");
        bannerEl.textContent = "";
        return;
      }
      bannerEl.classList.remove("hidden");
      bannerEl.classList.toggle("is-err", Boolean(isErr));
      bannerEl.classList.toggle("is-ok", !isErr);
      bannerEl.textContent = msg;
    }

    function activeThread() {
      return threads.find((t) => t.id === activeThreadId) || null;
    }

    function setStreaming(next) {
      streaming = Boolean(next);
      if (sendBtn) sendBtn.disabled = streaming;
      if (stopBtn) stopBtn.classList.toggle("hidden", !streaming);
    }

    async function apiJSON(url, opts) {
      const resp = await fetch(url, opts);
      if (resp.status === 204) return null;
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`);
      return data;
    }

    function syncProfileUI() {
      if (statusPillEl) {
        statusPillEl.textContent = profile.configured ? `Gemini ${profile.key_hint}` : "⚠ Chave Gemini";
        statusPillEl.style.color = profile.configured ? "#86efac" : "#fda4af";
        statusPillEl.style.borderColor = profile.configured ? "rgba(34,197,94,0.45)" : "rgba(244,63,94,0.45)";
      }
      const list = Array.from(new Set([profile.model, ...DEFAULT_PRESETS, ...availableModels].filter(Boolean)));
      if (modelQuickEl) {
        const th = activeThread();
        modelQuickEl.innerHTML =
          `<option value="">Padrão (${escapeHTML(profile.model)})</option>` +
          list.slice(0, 30).map((m) => `<option value="${escapeHTML(m)}">${escapeHTML(m)}</option>`).join("");
        modelQuickEl.value = th?.model_override || "";
      }
      const dl = qs("tutor-models-datalist");
      if (dl) dl.innerHTML = list.map((m) => `<option value="${escapeHTML(m)}"></option>`).join("");
      const presets = qs("tutor-model-presets");
      if (presets) {
        presets.innerHTML = DEFAULT_PRESETS.map(
          (m) => `<button type="button" class="charai-preset-chip" data-tutor-preset="${escapeHTML(m)}">${escapeHTML(m)}</button>`
        ).join("");
      }
    }

    function renderThreads() {
      if (!listEl) return;
      const visible = activeFilter ? threads.filter((t) => t.kind === activeFilter) : threads;
      if (visible.length === 0) {
        listEl.innerHTML = `<div class="charai-empty-mini">Nenhuma consulta ainda.</div>`;
        return;
      }
      listEl.innerHTML = visible
        .map((t) => {
          const active = t.id === activeThreadId ? " active" : "";
          const badge = t.kind === "chat" ? "Chat" : "Frase";
          return `
            <div class="charai-thread-row${active}">
              <button type="button" class="charai-thread-btn" data-tutor-thread="${escapeHTML(t.id)}">
                <span class="charai-thread-title">${escapeHTML(t.title || "Consulta")}</span>
                <span class="charai-thread-tag">${badge}</span>
              </button>
              <button type="button" class="charai-thread-del" data-tutor-del="${escapeHTML(t.id)}" title="Excluir">✕</button>
            </div>`;
        })
        .join("");
    }

    function renderAnchor(th) {
      if (!anchorCardEl || !anchorTokensEl) return;
      if (!th || (!th.anchor_sentence && !th.anchor_word && !th.anchor_hanzi)) {
        anchorCardEl.classList.add("hidden");
        return;
      }
      anchorCardEl.classList.remove("hidden");
      if (anchorScopeEl) {
        const ref = th.anchor_sentence || th.anchor_word || th.anchor_hanzi;
        anchorScopeEl.textContent = th.anchor_sentence
          ? `🔒 Só esta frase (${Array.from(ref).length} chars)`
          : `🔒 Só este termo (${Array.from(ref).length} chars)`;
      }
      const sentence = th.anchor_sentence || th.anchor_word || th.anchor_hanzi;
      const parts = WORD_SEG
        ? Array.from(WORD_SEG.segment(sentence), (p) => p.segment)
        : Array.from(sentence);
      anchorTokensEl.innerHTML = parts
        .map((tok) => {
          if (!HANZI_RE.test(tok)) return `<span>${escapeHTML(tok)}</span>`;
          const active = tok === th.anchor_word ? " is-active" : "";
          return `<button type="button" class="tutor-tok-btn${active}" data-anchor-word="${escapeHTML(tok)}">${escapeHTML(tok)}</button>`;
        })
        .join("");
    }

    function renderHeader() {
      const th = activeThread();
      if (titleEl) titleEl.textContent = th ? (th.title || "Tutor AI") : "Tutor de Mandarim (Gemini)";
      if (metaEl) {
        const parts = ["Isolado do Char AI · Sync PC-First"];
        if (th?.source_label) parts.push(`Origem: ${th.source_label}`);
        if (th?.anchor_word) parts.push(`Foco: ${th.anchor_word}`);
        metaEl.textContent = parts.join(" · ");
      }
      if (modeSel) modeSel.value = th ? th.response_mode : profile.response_mode;
      if (pinyinSel) pinyinSel.value = th ? th.pinyin_mode : profile.pinyin_mode;
      if (srsToggle) srsToggle.checked = th ? Boolean(th.use_srs_context) : Boolean(profile.use_srs_context);
      if (modelQuickEl) modelQuickEl.value = th?.model_override || "";
      renderAnchor(th);
    }

    function renderBubbleHTML(m, idx, isLastAssistant) {
      const isUser = m.role === "user";
      const cls = isUser ? "charai-msg is-user" : "charai-msg is-assistant";
      const bodyHTML = m.content
        ? (inline?.renderTextWithClickableCJK ? inline.renderTextWithClickableCJK(m.content) : escapeHTML(m.content))
        : (m._streaming ? "…" : "");
      const examples = !isUser && !m._streaming ? (inline?.parseExamples?.(m.content) || []) : [];
      const lessons = !isUser && !m._streaming ? (inline?.parseLessons?.(m.content) || []) : [];
      const exHTML = (examples.length && inline?.renderExampleCardsHTML
        ? `<div class="tutor-msg-examples">${inline.renderExampleCardsHTML(examples, activeThread()?.anchor_word || activeThread()?.anchor_hanzi || "", activeThreadId)}</div>`
        : "") + (lessons.length && inline?.renderLessonCardsHTML
        ? `<div class="tutor-msg-examples">${inline.renderLessonCardsHTML(lessons)}</div>`
        : "");
      const modelTag = !isUser && m.model ? `<span class="charai-msg-model">${escapeHTML(m.model)}</span>` : "";
      return `
        <article class="${cls}" data-tmsg-idx="${idx}">
          <div class="charai-msg-body" data-pleco-source>${bodyHTML}</div>
          ${exHTML}
          <div class="charai-msg-actions">
            ${modelTag}
            ${isLastAssistant && !streaming ? `<button type="button" class="charai-act-btn" data-tact="regen" data-tmsg-idx="${idx}" title="Regenerar resposta">🔄</button>` : ""}
            <button type="button" class="charai-act-btn" data-tact="copy" data-tmsg-idx="${idx}" title="Copiar">📋</button>
          </div>
        </article>`;
    }

    function renderMessages(scrollBottom) {
      if (!messagesEl) return;
      if (activeMessages.length === 0) {
        messagesEl.innerHTML = `
          <div class="charai-welcome">
            <strong>Tutor Linguístico &amp; Conversa de Estudo</strong>
            <p>Pergunte algo livre (ex.: <em>"qual a capital do Brasil?"</em>) ou ancore uma frase para analisar papel, estrutura, nuances ou exemplos <code>i+1</code>.</p>
          </div>`;
        return;
      }
      let lastA = -1;
      for (let i = activeMessages.length - 1; i >= 0; i--) {
        if (activeMessages[i].role === "assistant") {
          lastA = i;
          break;
        }
      }
      messagesEl.innerHTML = activeMessages.map((m, idx) => renderBubbleHTML(m, idx, idx === lastA)).join("");
      if (scrollBottom) messagesEl.scrollTop = messagesEl.scrollHeight;
    }

    async function loadMessages(threadId) {
      if (!threadId) {
        activeMessages = [];
        renderMessages(false);
        renderHeader();
        return;
      }
      const data = await apiJSON(`/api/v1/tutor/threads/${encodeURIComponent(threadId)}/messages`);
      activeMessages = Array.isArray(data?.messages) ? data.messages : [];
      renderMessages(true);
      renderHeader();
    }

    async function selectThread(threadId) {
      activeThreadId = threadId;
      renderThreads();
      renderHeader();
      showBanner("", false);
      try {
        await loadMessages(threadId);
      } catch (err) {
        showBanner(err.message, true);
      }
    }

    async function createThread(payload) {
      const th = await apiJSON("/api/v1/tutor/threads", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload || { kind: "chat" }),
      });
      threads.unshift(th);
      await selectThread(th.id);
      inputEl?.focus();
      return th;
    }

    async function patchThread(patch) {
      const th = activeThread();
      if (!th) return null;
      const updated = await apiJSON(`/api/v1/tutor/threads/${encodeURIComponent(th.id)}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(patch),
      });
      const idx = threads.findIndex((t) => t.id === th.id);
      if (idx >= 0) threads[idx] = updated;
      renderThreads();
      renderHeader();
      return updated;
    }

    async function consumeSSE(url, bodyObj, draft, draftIdx, onEvent) {
      streamAbort = new AbortController();
      setStreaming(true);
      try {
        const resp = await fetch(url, {
          method: "POST",
          headers: { "Content-Type": "application/json", Accept: "text/event-stream" },
          body: JSON.stringify(bodyObj || {}),
          signal: streamAbort.signal,
        });
        if (!resp.ok) {
          const err = await resp.json().catch(() => ({}));
          throw new Error(err.error || `HTTP ${resp.status}`);
        }
        const reader = resp.body.getReader();
        const decoder = new TextDecoder();
        let buf = "";

        const handle = (block) => {
          let ev = "message";
          const dataLines = [];
          for (const line of block.split("\n")) {
            if (line.startsWith("event:")) ev = line.slice(6).trim();
            else if (line.startsWith("data:")) dataLines.push(line.slice(5).trim());
          }
          if (!dataLines.length) return;
          let payload = null;
          try {
            payload = JSON.parse(dataLines.join("\n"));
          } catch {
            return;
          }
          if (onEvent && onEvent(ev, payload)) return;
          if (ev === "delta" && payload?.content) {
            draft.content += payload.content;
            const node = messagesEl.querySelector(`[data-tmsg-idx="${draftIdx}"] .charai-msg-body`);
            if (node) {
              node.innerHTML = inline?.renderTextWithClickableCJK ? inline.renderTextWithClickableCJK(draft.content) : escapeHTML(draft.content);
              messagesEl.scrollTop = messagesEl.scrollHeight;
            } else {
              renderMessages(true);
            }
          } else if (ev === "done" && payload) {
            draft._streaming = false;
            if (payload.message) activeMessages[draftIdx] = payload.message;
            renderMessages(true);
            renderHeader();
          } else if (ev === "error") {
            throw new Error(payload?.error || "Erro durante streaming.");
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
            if (block) handle(block);
          }
        }
        if (buf.trim()) handle(buf.trim());
      } catch (err) {
        draft._streaming = false;
        if (err.name === "AbortError") {
          showBanner("Geração interrompida.", false);
        } else {
          if (!draft.content) {
            const idx = activeMessages.indexOf(draft);
            if (idx >= 0) activeMessages.splice(idx, 1);
          }
          showBanner(err.message, true);
        }
        renderMessages(true);
      } finally {
        streamAbort = null;
        setStreaming(false);
        inputEl?.focus();
      }
    }

    async function sendChat(text, lens) {
      const clean = String(text || "").trim();
      if (streaming) return;
      if (!profile.configured) {
        openOptions();
        showBanner("Cole sua Gemini API Key para começar.", true);
        return;
      }
      if (!activeThreadId) {
        await createThread({ kind: "chat" });
      }
      const th = activeThread();
      const displayMsg = clean || lens;
      if (!displayMsg) return;

      const userIdx = activeMessages.length;
      const draft = { role: "assistant", content: "", model: "", _streaming: true };
      activeMessages.push({ role: "user", content: clean || `Lente: ${lens}` });
      activeMessages.push(draft);
      renderMessages(true);
      if (inputEl && clean) {
        inputEl.value = "";
        autoGrow(inputEl);
      }

      const url = lens && !clean
        ? "/api/v1/tutor/analyze"
        : `/api/v1/tutor/threads/${encodeURIComponent(activeThreadId)}/chat`;
      const body = lens && !clean
        ? {
            thread_id: activeThreadId,
            lens,
            sentence: th?.anchor_sentence || "",
            word: th?.anchor_word || "",
            hanzi: th?.anchor_hanzi || "",
            source_label: th?.source_label || "Tutor",
          }
        : {
            content: clean,
            lens: lens || "free_question",
            response_mode: modeSel?.value,
            pinyin_mode: pinyinSel?.value,
            use_srs_context: srsToggle?.checked,
            model_override: modelQuickEl?.value || "",
          };

      await consumeSSE(url, body, draft, userIdx + 1, (ev, payload) => {
        if (ev === "user_message" && payload) {
          activeMessages[userIdx] = payload;
          if (th && (th.title === "Nova conversa" || !th.title)) {
            th.title = String(payload.content || "").slice(0, 44);
            renderThreads();
            renderHeader();
          }
          return true;
        }
        return false;
      });
    }

    function openOptions() {
      const stLine = qs("tutor-opt-status-line");
      if (stLine) {
        stLine.innerHTML = profile.configured
          ? `<span class="badge" style="color:#86efac; border-color:rgba(34,197,94,0.45);">Gemini configurado (${escapeHTML(profile.key_hint)})</span>`
          : `<span class="badge" style="color:#fda4af; border-color:rgba(244,63,94,0.45);">Sem chave Gemini configurada</span>`;
      }
      qs("tutor-opt-url").value = profile.base_url || "https://generativelanguage.googleapis.com";
      qs("tutor-opt-key").value = "";
      qs("tutor-opt-model").value = profile.model || "gemini-3.5-flash-lite";
      qs("tutor-opt-mode").value = profile.response_mode || "concise";
      qs("tutor-opt-pinyin").value = profile.pinyin_mode || "smart";
      qs("tutor-opt-srs").checked = Boolean(profile.use_srs_context);
      qs("tutor-opt-examples").checked = Boolean(profile.allow_example_suggestions);
      qs("tutor-opt-clear-key")?.classList.toggle("hidden", !profile.configured);
      syncProfileUI();
      optionsModal?.classList.remove("hidden");
      optionsModal?.setAttribute("aria-hidden", "false");
      optionsBackdrop?.classList.remove("hidden");
      optionsBackdrop?.setAttribute("aria-hidden", "false");
    }

    function closeOptions() {
      optionsModal?.classList.add("hidden");
      optionsModal?.setAttribute("aria-hidden", "true");
      optionsBackdrop?.classList.add("hidden");
      optionsBackdrop?.setAttribute("aria-hidden", "true");
    }

    async function loadAll() {
      if (!storeAvailable) return;
      try {
        const [stData, tData] = await Promise.all([
          apiJSON("/api/v1/tutor/status"),
          apiJSON("/api/v1/tutor/threads"),
        ]);
        if (stData?.profile) profile = stData.profile;
        if (Array.isArray(stData?.recommended_models)) {
          availableModels = Array.from(new Set([...stData.recommended_models, ...availableModels]));
        }
        threads = Array.isArray(tData?.threads) ? tData.threads : [];
        syncProfileUI();

        const params = new URLSearchParams(window.location.search);
        const paramThread = params.get("thread");
        const paramSentence = params.get("sentence");
        const paramWord = params.get("word");
        const paramLens = params.get("lens");

        if (paramThread && threads.some((t) => t.id === paramThread)) {
          await selectThread(paramThread);
        } else if (paramSentence || paramWord) {
          const th = await createThread({
            kind: "context",
            anchor_sentence: paramSentence || "",
            anchor_word: paramWord || "",
            source_label: params.get("source") || "Link",
          });
          if (paramLens && profile.configured) {
            await sendChat("", paramLens);
          } else {
            renderHeader();
          }
          void th;
        } else if (threads.length > 0) {
          await selectThread(threads[0].id);
        } else {
          renderThreads();
          renderHeader();
          renderMessages(false);
        }
        if (!profile.configured) {
          showBanner("Clique em ⚙️ Opções & Chave Gemini para colar sua Gemini API Key.", true);
        }
      } catch (err) {
        showBanner(err.message, true);
      }
    }

    // Intercept 2nd click on Chat nav when on /tutor.
    chatNavBtn?.addEventListener("click", (e) => {
      if (chatNavBtn.dataset.chatActive === "true" && chatNavPop) {
        e.preventDefault();
        chatNavPop.classList.toggle("hidden");
      }
    });
    chatNavPop?.addEventListener("click", (e) => {
      const item = e.target.closest("[data-chat-pop]");
      if (!item) return;
      const act = item.dataset.chatPop;
      chatNavPop.classList.add("hidden");
      if (act === "tutor-new") createThread({ kind: "chat" });
      else if (act === "tutor-options") openOptions();
    });

    qs("tutor-new-chat")?.addEventListener("click", () => createThread({ kind: "chat" }));
    qs("tutor-options-btn")?.addEventListener("click", openOptions);
    statusPillEl?.addEventListener("click", openOptions);
    qs("tutor-options-close")?.addEventListener("click", closeOptions);
    qs("tutor-options-cancel")?.addEventListener("click", closeOptions);
    optionsBackdrop?.addEventListener("click", closeOptions);

    root.addEventListener("click", async (e) => {
      const fBtn = e.target.closest("[data-tutor-filter]");
      if (fBtn) {
        activeFilter = fBtn.dataset.tutorFilter || "";
        for (const b of root.querySelectorAll("[data-tutor-filter]")) {
          b.classList.toggle("active", b === fBtn);
        }
        renderThreads();
        return;
      }
      const thBtn = e.target.closest("[data-tutor-thread]");
      if (thBtn) {
        await selectThread(thBtn.dataset.tutorThread);
        return;
      }
      const delBtn = e.target.closest("[data-tutor-del]");
      if (delBtn) {
        const id = delBtn.dataset.tutorDel;
        await apiJSON(`/api/v1/tutor/threads/${encodeURIComponent(id)}`, { method: "DELETE" });
        threads = threads.filter((t) => t.id !== id);
        if (activeThreadId === id) {
          activeThreadId = threads[0]?.id || "";
          await loadMessages(activeThreadId);
        }
        renderThreads();
        return;
      }
      const anchorWordBtn = e.target.closest("[data-anchor-word]");
      if (anchorWordBtn) {
        await patchThread({ anchor_word: anchorWordBtn.dataset.anchorWord });
        return;
      }
      const lensBtn = e.target.closest("[data-tutor-lens]");
      if (lensBtn) {
        await sendChat("", lensBtn.dataset.tutorLens);
        return;
      }
      const presetBtn = e.target.closest("[data-tutor-preset]");
      if (presetBtn) {
        qs("tutor-opt-model").value = presetBtn.dataset.tutorPreset;
        return;
      }
      const actBtn = e.target.closest("[data-tact]");
      if (actBtn) {
        const idx = Number(actBtn.dataset.tmsgIdx);
        const m = activeMessages[idx];
        if (!m) return;
        if (actBtn.dataset.tact === "copy") {
          navigator.clipboard?.writeText(m.content || "").catch(() => {});
          showBanner("Resposta copiada.", false);
        } else if (actBtn.dataset.tact === "regen" && !streaming) {
          const draft = { role: "assistant", content: "", model: "", _streaming: true };
          activeMessages.splice(idx, 1, draft);
          renderMessages(true);
          await consumeSSE(`/api/v1/tutor/threads/${encodeURIComponent(activeThreadId)}/regenerate`, {}, draft, idx);
        }
      }
    });

    qs("tutor-anchor-clear")?.addEventListener("click", () => {
      patchThread({ anchor_sentence: "", anchor_word: "", anchor_hanzi: "" });
    });

    modeSel?.addEventListener("change", () => patchThread({ response_mode: modeSel.value }));
    pinyinSel?.addEventListener("change", () => patchThread({ pinyin_mode: pinyinSel.value }));
    srsToggle?.addEventListener("change", () => patchThread({ use_srs_context: srsToggle.checked }));
    modelQuickEl?.addEventListener("change", () => patchThread({ model_override: modelQuickEl.value }));

    qs("tutor-fetch-models-btn")?.addEventListener("click", async () => {
      try {
        const data = await apiJSON("/api/v1/tutor/models");
        if (Array.isArray(data?.models)) {
          availableModels = data.models;
          syncProfileUI();
          showBanner(`${data.models.length} modelos carregados.`, false);
        }
      } catch (err) {
        showBanner(err.message, true);
      }
    });

    qs("tutor-opt-clear-key")?.addEventListener("click", async () => {
      const data = await apiJSON("/api/v1/tutor/config/clear-key", { method: "POST" });
      if (data?.profile) profile = data.profile;
      syncProfileUI();
      closeOptions();
      showBanner("Chave Gemini removida.", false);
    });

    optionsForm?.addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        const data = await apiJSON("/api/v1/tutor/config", {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            base_url: qs("tutor-opt-url").value,
            api_key: qs("tutor-opt-key").value,
            model: qs("tutor-opt-model").value,
            response_mode: qs("tutor-opt-mode").value,
            pinyin_mode: qs("tutor-opt-pinyin").value,
            use_srs_context: qs("tutor-opt-srs").checked,
            allow_example_suggestions: qs("tutor-opt-examples").checked,
          }),
        });
        if (data?.profile) profile = data.profile;
        syncProfileUI();
        closeOptions();
        showBanner("Opções do Tutor salvas e enfileiradas para sync PC-first!", false);
      } catch (err) {
        showBanner(err.message, true);
      }
    });

    stopBtn?.addEventListener("click", () => streamAbort?.abort());

    inputEl?.addEventListener("input", () => autoGrow(inputEl));
    inputEl?.addEventListener("keydown", (e) => {
      if (window.MandarimIME?.isComposing?.()) return;
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        composerForm?.requestSubmit();
      }
    });
    composerForm?.addEventListener("submit", (e) => {
      e.preventDefault();
      sendChat(inputEl?.value || "", "");
    });

    loadAll();
  }

  document.addEventListener("DOMContentLoaded", init);
})();
