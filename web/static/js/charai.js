(function () {
  "use strict";

  const CJK_RE = /[\u3400-\u4dbf\u4e00-\u9fff]+/g;
  const LEVEL_LABELS = ["Nv. 0 · Só PT", "Nv. 1 · Expressões", "Nv. 2 · Frases soltas", "Nv. 3 · Meio a Meio", "Nv. 4 · Só Mandarim"];
  const DEFAULT_PRESETS = [
    "zai-org-glm-5",
    "venice-uncensored-role-play",
    "venice-uncensored-1-2",
    "glm-5-3-flash-uncensored",
  ];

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

  function extractCJK(text) {
    const matches = String(text || "").match(CJK_RE);
    return matches ? matches.join(" ") : "";
  }

  function firstCJKQuery(text) {
    const raw = String(text || "").trim();
    const matches = raw.match(CJK_RE);
    if (matches && matches.length > 0) {
      return matches[0].slice(0, 12);
    }
    return raw.slice(0, 24);
  }

  const PAREN_RE = /(\([^()]*\)|（[^（）]*）)/g;

  // Safely escape text, highlight (actions/thoughts) in soft italic, and keep CJK chunks clickable for Pleco.
  function renderTextWithClickableCJK(text) {
    const raw = String(text || "");
    let out = "";
    let lastIdx = 0;
    CJK_RE.lastIndex = 0;
    let m;
    while ((m = CJK_RE.exec(raw)) !== null) {
      if (m.index > lastIdx) {
        out += escapeHTML(raw.slice(lastIdx, m.index));
      }
      const chunk = m[0];
      out += `<span class="charai-cjk" data-pleco-text tabindex="0" title="Clique para abrir no Pleco">${escapeHTML(chunk)}</span>`;
      lastIdx = m.index + chunk.length;
    }
    if (lastIdx < raw.length) {
      out += escapeHTML(raw.slice(lastIdx));
    }
    return out;
  }

  function renderBubbleContent(text) {
    const raw = String(text || "");
    let out = "";
    let lastIdx = 0;
    PAREN_RE.lastIndex = 0;
    let m;
    while ((m = PAREN_RE.exec(raw)) !== null) {
      if (m.index > lastIdx) {
        out += renderTextWithClickableCJK(raw.slice(lastIdx, m.index));
      }
      out += `<span class="charai-paren">${renderTextWithClickableCJK(m[0])}</span>`;
      lastIdx = m.index + m[0].length;
    }
    if (lastIdx < raw.length) {
      out += renderTextWithClickableCJK(raw.slice(lastIdx));
    }
    return out;
  }

  function autoGrow(el) {
    if (!el || el.tagName !== "TEXTAREA") return;
    el.style.height = "auto";
    if (el.dataset.autogrow === "composer") {
      const next = Math.min(180, Math.max(54, el.scrollHeight));
      el.style.height = `${next}px`;
      el.style.overflowY = el.scrollHeight > 180 ? "auto" : "hidden";
      return;
    }
    const next = Math.max(64, el.scrollHeight);
    el.style.height = `${next}px`;
    el.style.overflowY = "hidden";
  }

  function autoGrowAll(container) {
    if (!container) return;
    for (const ta of container.querySelectorAll("textarea[data-autogrow]")) {
      autoGrow(ta);
    }
  }

  function init() {
    const root = qs("charai-app");
    if (!root) return;

    const storeAvailable = root.dataset.storeAvailable === "true";
    const defaultUserName = root.dataset.defaultUserName || "Usuário";

    let profile = {
      configured: root.dataset.configured === "true",
      base_url: root.dataset.baseUrl || "https://api.venice.ai/api/v1",
      model: root.dataset.defaultModel || "zai-org-glm-5",
      key_hint: root.dataset.keyHint || "",
      default_mandarin_level: Number(root.dataset.defaultLevel ?? 2),
      default_memory_limit: Number(root.dataset.defaultMemory ?? 18),
    };
    let availableModels = [...DEFAULT_PRESETS];

    const threadListEl = qs("charai-thread-list");
    const personaSelectEl = qs("charai-persona-select");
    const personaFormEl = qs("charai-persona-form");
    const personaModalEl = qs("charai-persona-modal");
    const personaBackdropEl = qs("charai-persona-backdrop");
    const personaModalTitleEl = qs("charai-persona-modal-title");
    const newModalEl = qs("charai-new-modal");
    const newBackdropEl = qs("charai-new-backdrop");
    const newGridEl = qs("charai-new-persona-grid");
    const contextModalEl = qs("charai-context-modal");
    const contextBackdropEl = qs("charai-context-backdrop");
    const contextFormEl = qs("charai-context-form");
    const sceneContextEl = qs("charai-scene-context");
    const contextToggleBtn = qs("charai-context-toggle");
    const memoryModalEl = qs("charai-memory-modal");
    const memoryBackdropEl = qs("charai-memory-backdrop");
    const memoryFormEl = qs("charai-memory-form");
    const memAutoEl = qs("charai-mem-auto");
    const memSummaryTA = qs("charai-mem-summary-ta");
    const memSummarizeBtn = qs("charai-mem-summarize-btn");
    const optionsModalEl = qs("charai-options-modal");
    const optionsBackdropEl = qs("charai-options-backdrop");
    const optionsFormEl = qs("charai-options-form");
    const levelBtn = qs("charai-level-btn");
    const levelPop = qs("charai-level-pop");
    const memBtn = qs("charai-mem-btn");
    const memInput = qs("charai-mem-input");
    const memSummary = qs("charai-mem-summary");
    const modelQuickEl = qs("charai-model-quick");
    const statusPillEl = qs("charai-status-pill");
    const messagesEl = qs("charai-messages");
    const activeTitleEl = qs("charai-active-title");
    const activeMetaEl = qs("charai-active-meta");
    const bannerEl = qs("charai-banner");
    const inputEl = qs("charai-input");
    const sendBtn = qs("charai-send-btn");
    const stopBtn = qs("charai-stop-btn");
    const composerForm = qs("charai-composer");
    const chatNavBtn = qs("nav-chat-btn");
    const chatNavPop = qs("chat-nav-popover");

    let personas = [];
    let threads = [];
    let activeThreadId = "";
    let activeMessages = [];
    let editingMsgIdx = -1;
    let streamAbort = null;
    let streaming = false;
    let summarizing = false;

    function showBanner(msg, isError) {
      if (!bannerEl) return;
      if (!msg) {
        bannerEl.classList.add("hidden");
        bannerEl.textContent = "";
        return;
      }
      bannerEl.classList.remove("hidden");
      bannerEl.classList.toggle("is-err", Boolean(isError));
      bannerEl.classList.toggle("is-ok", !isError);
      bannerEl.textContent = msg;
    }

    function activeThread() {
      return threads.find((t) => t.id === activeThreadId) || null;
    }

    function activePersona(thread) {
      const pid = thread?.persona_id || personaSelectEl?.value || "";
      return personas.find((p) => p.id === pid) || personas[0] || null;
    }

    function setStreaming(next) {
      streaming = Boolean(next);
      if (sendBtn) sendBtn.disabled = streaming;
      if (stopBtn) stopBtn.classList.toggle("hidden", !streaming);
    }

    function closePopovers() {
      levelPop?.classList.add("hidden");
      chatNavPop?.classList.add("hidden");
    }

    function toggleModal(modalEl, backdropEl, open) {
      if (!modalEl) return;
      if (open) {
        closeAllModals();
        closePopovers();
      }
      modalEl.classList.toggle("hidden", !open);
      modalEl.setAttribute("aria-hidden", open ? "false" : "true");
      backdropEl?.classList.toggle("hidden", !open);
      backdropEl?.setAttribute("aria-hidden", open ? "false" : "true");
      if (open) {
        autoGrowAll(modalEl);
        requestAnimationFrame(() => autoGrowAll(modalEl));
      }
    }

    function closeAllModals() {
      for (const [m, b] of [
        [newModalEl, newBackdropEl],
        [personaModalEl, personaBackdropEl],
        [memoryModalEl, memoryBackdropEl],
        [contextModalEl, contextBackdropEl],
        [optionsModalEl, optionsBackdropEl],
      ]) {
        m?.classList.add("hidden");
        m?.setAttribute("aria-hidden", "true");
        b?.classList.add("hidden");
        b?.setAttribute("aria-hidden", "true");
      }
    }

    function isAnyModalOpen() {
      return [newModalEl, personaModalEl, memoryModalEl, contextModalEl, optionsModalEl].some(
        (m) => m && !m.classList.contains("hidden")
      );
    }

    function syncProfileUI() {
      if (statusPillEl) {
        statusPillEl.textContent = profile.configured ? `API ${profile.key_hint}` : "⚠ Chave API";
        statusPillEl.style.color = profile.configured ? "#86efac" : "#fda4af";
        statusPillEl.style.borderColor = profile.configured ? "rgba(34,197,94,0.45)" : "rgba(244,63,94,0.45)";
      }
      renderModelQuickSelect();
      const dl = qs("charai-models-datalist");
      if (dl) {
        dl.innerHTML = availableModels.map((m) => `<option value="${escapeHTML(m)}"></option>`).join("");
      }
      const presetBox = qs("charai-model-presets");
      if (presetBox) {
        presetBox.innerHTML = DEFAULT_PRESETS.map(
          (m) => `<button type="button" class="charai-preset-chip" data-preset-model="${escapeHTML(m)}">${escapeHTML(m)}</button>`
        ).join("");
      }
    }

    function renderModelQuickSelect() {
      if (!modelQuickEl) return;
      const th = activeThread();
      const currentOverride = th?.model_override || "";
      const list = Array.from(new Set([profile.model, ...DEFAULT_PRESETS, ...availableModels].filter(Boolean)));
      modelQuickEl.innerHTML =
        `<option value="">Padrão (${escapeHTML(profile.model)})</option>` +
        list.slice(0, 40).map((m) => `<option value="${escapeHTML(m)}">${escapeHTML(m)}</option>`).join("");
      modelQuickEl.value = currentOverride;
    }

    function renderPersonasSelect(selectedId) {
      if (!personaSelectEl) return;
      const newOpt = `<option value="">✨ Nova persona (em branco)</option>`;
      personaSelectEl.innerHTML =
        newOpt +
        personas
          .map((p) => `<option value="${escapeHTML(p.id)}">${escapeHTML(p.name)} (${Number(p.temperature ?? 0.85).toFixed(2)})</option>`)
          .join("");
      if (selectedId && personas.some((p) => p.id === selectedId)) {
        personaSelectEl.value = selectedId;
      } else {
        personaSelectEl.value = "";
      }

      const copyBar = qs("charai-persona-copy-bar");
      const copySel = qs("charai-copy-source");
      const copyToggle = qs("charai-toggle-copy");
      if (copyToggle) copyToggle.classList.toggle("hidden", personas.length === 0);
      if (copyBar && copySel) {
        if (personas.length === 0) copyBar.classList.add("hidden");
        const prev = copySel.value;
        copySel.innerHTML = personas
          .map((p) => `<option value="${escapeHTML(p.id)}">${escapeHTML(p.name)}</option>`)
          .join("");
        if (prev && personas.some((p) => p.id === prev)) copySel.value = prev;
      }
    }

    let lastPersonaSnapshot = null;

    function capturePersonaFields() {
      return {
        scenario: qs("charai-persona-scenario")?.value || "",
        characteristics: qs("charai-persona-characteristics")?.value || "",
        speech_style: qs("charai-persona-speech-style")?.value || "",
        limitations: qs("charai-persona-limitations")?.value || "",
        first_message: qs("charai-persona-first-message")?.value || "",
      };
    }

    function applyPersonaFields(fields) {
      if (!fields) return;
      if (typeof fields.scenario === "string") qs("charai-persona-scenario").value = fields.scenario;
      if (typeof fields.characteristics === "string") qs("charai-persona-characteristics").value = fields.characteristics;
      if (typeof fields.speech_style === "string") qs("charai-persona-speech-style").value = fields.speech_style;
      if (typeof fields.limitations === "string") qs("charai-persona-limitations").value = fields.limitations;
      if (typeof fields.first_message === "string") qs("charai-persona-first-message").value = fields.first_message;
      autoGrowAll(personaModalEl);
    }

    function copyFromPersona(sourceId, scope) {
      const src = personas.find((p) => p.id === sourceId);
      const fb = qs("charai-copy-feedback");
      if (!src) return;
      if (scope === "all") {
        qs("charai-persona-user-name").value = src.user_name || defaultUserName;
        qs("charai-persona-temp").value = String(Number(src.temperature ?? 0.85));
        qs("charai-persona-scenario").value = src.scenario || "";
        qs("charai-persona-characteristics").value = src.characteristics || src.system_persona || "";
        qs("charai-persona-speech-style").value = src.speech_style || "";
        qs("charai-persona-limitations").value = src.limitations || "";
        qs("charai-persona-first-message").value = src.first_message || "";
        if (!qs("charai-persona-name").value.trim()) {
          qs("charai-persona-name").value = `${src.name} (cópia)`;
        }
      } else if (scope === "scenario") {
        qs("charai-persona-scenario").value = src.scenario || "";
      } else if (scope === "personality") {
        qs("charai-persona-characteristics").value = src.characteristics || src.system_persona || "";
        qs("charai-persona-speech-style").value = src.speech_style || "";
      } else if (scope === "limitations") {
        qs("charai-persona-limitations").value = src.limitations || "";
      } else if (scope === "first_message") {
        qs("charai-persona-first-message").value = src.first_message || "";
      }
      autoGrowAll(personaModalEl);
      if (fb) {
        fb.textContent = `✓ Copiado de ${src.name}!`;
        setTimeout(() => { if (fb.textContent.includes(src.name)) fb.textContent = ""; }, 2400);
      }
    }

    function renderThreads() {
      if (!threadListEl) return;
      if (threads.length === 0) {
        threadListEl.innerHTML = `<div class="charai-empty-mini">Nenhuma conversa ainda.</div>`;
        return;
      }
      threadListEl.innerHTML = threads
        .map((t) => {
          const active = t.id === activeThreadId ? " active" : "";
          const lvl = Number.isFinite(t.mandarin_level) ? t.mandarin_level : 2;
          return `
            <div class="charai-thread-row${active}">
              <button type="button" class="charai-thread-btn" data-thread-id="${escapeHTML(t.id)}">
                <span class="charai-thread-title">${escapeHTML(t.title || "Nova conversa")}</span>
                <span class="charai-thread-tag">Nv.${lvl}</span>
              </button>
              <button type="button" class="charai-thread-del" data-thread-del="${escapeHTML(t.id)}" title="Excluir conversa" aria-label="Excluir conversa">✕</button>
            </div>
          `;
        })
        .join("");
    }

    function renderHeader() {
      const th = activeThread();
      const p = activePersona(th);
      const lvl = th ? (Number.isFinite(th.mandarin_level) ? th.mandarin_level : 2) : profile.default_mandarin_level;
      const memLim = th ? (Number(th.memory_limit) || profile.default_memory_limit) : profile.default_memory_limit;
      const pinnedCount = activeMessages.filter((m) => m.is_pinned).length;
      const activeInWindow = Math.min(activeMessages.length, memLim);

      if (activeTitleEl) {
        activeTitleEl.textContent = th ? (th.title || "Nova conversa") : "Nova conversa";
      }
      if (activeMetaEl) {
        const parts = [];
        if (p) parts.push(`Char: ${p.name} · Você: ${p.user_name || defaultUserName}`);
        if (th?.scene_context) parts.push("Contexto ativo");
        if (pinnedCount > 0) parts.push(`${pinnedCount} fixada${pinnedCount > 1 ? "s" : ""}`);
        activeMetaEl.textContent = parts.join(" · ");
      }
      if (levelBtn) {
        levelBtn.textContent = `汉字 Nv. ${lvl} ▾`;
      }
      for (const opt of root.querySelectorAll("[data-set-level]")) {
        opt.classList.toggle("active", Number(opt.dataset.setLevel) === lvl);
      }
      if (memBtn) {
        const hasSum = Boolean(th?.memory_summary?.trim());
        memBtn.textContent = `🧠 ${activeInWindow}/${memLim}${pinnedCount ? ` +${pinnedCount}📌` : ""}${hasSum ? " ✨" : ""}`;
      }
      if (memSummary) {
        memSummary.textContent = `Enviando últimas ${memLim} mensagens + ${pinnedCount} fixada${pinnedCount === 1 ? "" : "s"} (${activeMessages.length} no total).`;
      }
      if (memInput && document.activeElement !== memInput) {
        memInput.value = String(memLim);
      }
      if (memAutoEl && document.activeElement !== memAutoEl) {
        memAutoEl.checked = Boolean(th?.auto_summarize);
      }
      if (memSummaryTA && document.activeElement !== memSummaryTA) {
        memSummaryTA.value = th ? (th.memory_summary || "") : "";
      }
      if (sceneContextEl) {
        sceneContextEl.value = th ? (th.scene_context || "") : "";
      }
      if (contextToggleBtn) {
        contextToggleBtn.textContent = th?.scene_context ? "📝 Contexto •" : "📝 Contexto";
      }
      renderModelQuickSelect();
    }

    function renderBubbleHTML(m, idx, isLastAssistant) {
      const isUser = m.role === "user";
      const cls = isUser ? "charai-msg is-user" : "charai-msg is-assistant";
      const pinnedCls = m.is_pinned ? " is-pinned" : "";
      const streamingCls = m._streaming ? " is-streaming" : "";
      const cjk = extractCJK(m.content);
      const modelTag = !isUser && m.model ? `<span class="charai-msg-model">${escapeHTML(m.model)}</span>` : "";

      if (editingMsgIdx === idx) {
        const label = isUser ? "Salvar e continuar daqui" : "Salvar edição";
        const hint = isUser
          ? "Mensagens abaixo desta serão descartadas e a Char AI vai responder de novo."
          : "Ajuste apenas este balão sem apagar o que veio depois.";
        return `
          <article class="${cls}${pinnedCls}" data-msg-idx="${idx}">
            <textarea class="input charai-autogrow charai-inline-edit" data-autogrow="1" data-edit-ta="${idx}" rows="3">${escapeHTML(m.content || "")}</textarea>
            <div style="font-size:11.5px; color:var(--muted); margin-top:4px;">${hint}</div>
            <div class="charai-msg-actions">
              <button type="button" class="btn btn-primary btn-sm" data-act="save-edit" data-msg-idx="${idx}">${label}</button>
              <button type="button" class="btn btn-ghost btn-sm" data-act="cancel-edit" data-msg-idx="${idx}">Cancelar</button>
            </div>
          </article>
        `;
      }

      const bodyHTML = m.content ? renderBubbleContent(m.content) : (m._streaming ? "…" : "");
      return `
        <article class="${cls}${pinnedCls}${streamingCls}" data-msg-idx="${idx}">
          ${m.is_pinned ? `<div class="charai-pin-badge">📌 Memória fixada</div>` : ""}
          <div class="charai-msg-body" data-pleco-source>${bodyHTML}</div>
          <div class="charai-msg-actions">
            ${modelTag}
            ${m.id ? `<button type="button" class="charai-act-btn${m.is_pinned ? " is-active" : ""}" data-act="pin" data-msg-idx="${idx}" title="Fixar mensagem como memória permanente">${m.is_pinned ? "📌 Fixada" : "📌"}</button>` : ""}
            ${m.id && !streaming ? `<button type="button" class="charai-act-btn" data-act="edit" data-msg-idx="${idx}" title="${isUser ? "Editar e continuar daqui" : "Ajustar esta fala"}">✎</button>` : ""}
            ${isLastAssistant && !streaming && m.id ? `<button type="button" class="charai-act-btn" data-act="regen" data-msg-idx="${idx}" title="Regenerar última resposta">🔄</button>` : ""}
            <button type="button" class="charai-act-btn" data-act="copy" data-msg-idx="${idx}" title="Copiar este balão">📋</button>
            <button type="button" class="charai-act-btn" data-act="pleco" data-msg-idx="${idx}" title="Abrir no Pleco Overlay">🔍</button>
            ${cjk ? `<button type="button" class="charai-act-btn" data-act="reader" data-msg-idx="${idx}" title="Abrir balão no Leitor i+1">📖</button>` : ""}
            ${cjk ? `<button type="button" class="charai-act-btn" data-act="speak" data-msg-idx="${idx}" title="Ouvir trecho em Mandarim">🔊</button>` : ""}
          </div>
        </article>
      `;
    }

    function renderMessages(scrollBottom) {
      if (!messagesEl) return;
      if (activeMessages.length === 0) {
        messagesEl.innerHTML = `
          <div class="charai-welcome">
            <strong>Pronto para conversar!</strong>
            <p>Clique direto em qualquer trecho em <strong>汉字</strong> para abrir no Pleco, ou use <code>📌</code>, <code>✎</code>, <code>🔄</code> e <code>📖</code> em cada balão.</p>
            <p style="font-size:12.5px; color:var(--muted);">Atalho <kbd>Alt+Z</kbd> ativa o teclado offline Pinyin → 汉字.</p>
          </div>
        `;
        return;
      }
      let lastAssistantIdx = -1;
      for (let i = activeMessages.length - 1; i >= 0; i--) {
        if (activeMessages[i].role === "assistant") {
          lastAssistantIdx = i;
          break;
        }
      }
      messagesEl.innerHTML = activeMessages
        .map((m, idx) => renderBubbleHTML(m, idx, idx === lastAssistantIdx))
        .join("");
      autoGrowAll(messagesEl);
      if (scrollBottom) {
        messagesEl.scrollTop = messagesEl.scrollHeight;
      }
    }

    function populatePersonaForm(persona) {
      if (!personaFormEl) return;
      if (personaModalTitleEl) {
        personaModalTitleEl.textContent = persona ? `🎭 Editar · ${persona.name}` : "🎭 Nova Persona";
      }
      qs("charai-persona-id").value = persona ? persona.id : "";
      qs("charai-persona-user-name").value = persona ? (persona.user_name || defaultUserName) : defaultUserName;
      qs("charai-persona-name").value = persona ? persona.name : "";
      qs("charai-persona-temp").value = persona ? String(Number(persona.temperature ?? 0.85)) : "0.85";
      qs("charai-persona-scenario").value = persona ? (persona.scenario || "") : "";
      qs("charai-persona-characteristics").value = persona ? (persona.characteristics || persona.system_persona || "") : "";
      qs("charai-persona-speech-style").value = persona ? (persona.speech_style || "") : "";
      qs("charai-persona-limitations").value = persona ? (persona.limitations || "") : "";
      qs("charai-persona-first-message").value = persona ? (persona.first_message || "") : "";
      qs("charai-persona-delete").classList.toggle("hidden", !persona);
      lastPersonaSnapshot = null;
      qs("charai-expand-undo")?.classList.add("hidden");
      const expSt = qs("charai-expand-status");
      if (expSt) { expSt.textContent = ""; expSt.className = "charai-expand-status"; }
      const copyFb = qs("charai-copy-feedback");
      if (copyFb) copyFb.textContent = "";
      autoGrowAll(personaModalEl);
    }

    function openPersonasModal(personaOrNull, isNew) {
      const target = isNew ? null : (personaOrNull || activePersona(activeThread()) || personas[0] || null);
      renderPersonasSelect(target?.id || "");
      populatePersonaForm(target);
      toggleModal(personaModalEl, personaBackdropEl, true);
      qs("charai-persona-name")?.focus();
    }

    function openNewThreadModal() {
      if (newGridEl) {
        if (personas.length === 0) {
          newGridEl.innerHTML = `<div class="charai-empty-mini">Nenhuma persona cadastrada. Crie uma abaixo!</div>`;
        } else {
          newGridEl.innerHTML = personas
            .map((p) => {
              const summary = (p.scenario || p.characteristics || p.description || "Sem descrição").slice(0, 120);
              return `
                <button type="button" class="charai-picker-card" data-pick-persona="${escapeHTML(p.id)}">
                  <div style="display:flex; justify-content:space-between; gap:6px; align-items:center;">
                    <strong>${escapeHTML(p.name)}</strong>
                    <span class="badge">temp ${Number(p.temperature ?? 0.85).toFixed(2)}</span>
                  </div>
                  <small>${escapeHTML(summary)}</small>
                </button>
              `;
            })
            .join("");
        }
      }
      toggleModal(newModalEl, newBackdropEl, true);
    }

    function openMemoryModal() {
      const th = activeThread();
      const memLim = th ? (Number(th.memory_limit) || profile.default_memory_limit) : profile.default_memory_limit;
      if (memInput) memInput.value = String(memLim);
      if (memAutoEl) memAutoEl.checked = Boolean(th?.auto_summarize);
      if (memSummaryTA) memSummaryTA.value = th ? (th.memory_summary || "") : "";
      if (memSummarizeBtn) memSummarizeBtn.disabled = summarizing || !th || activeMessages.length === 0;
      renderHeader();
      toggleModal(memoryModalEl, memoryBackdropEl, true);
    }

    async function summarizeThread(isAuto) {
      const th = activeThread();
      if (!th || summarizing || activeMessages.length === 0) return;
      if (!profile.configured) {
        if (!isAuto) {
          openOptionsModal();
          showBanner("Configure sua API Key antes de atualizar o resumo.", true);
        }
        return;
      }
      summarizing = true;
      const origLabel = memSummarizeBtn?.textContent || "✨ Atualizar resumo agora";
      if (memSummarizeBtn) {
        memSummarizeBtn.disabled = true;
        memSummarizeBtn.textContent = "⏳ Resumindo...";
      }
      try {
        const data = await apiJSON(`/api/v1/charai/threads/${encodeURIComponent(th.id)}/summarize`, {
          method: "POST",
        });
        if (data?.thread) {
          const idx = threads.findIndex((t) => t.id === th.id);
          if (idx >= 0) threads[idx] = data.thread;
          if (memSummaryTA) {
            memSummaryTA.value = data.thread.memory_summary || "";
            autoGrow(memSummaryTA);
          }
          renderHeader();
          showBanner(
            isAuto
              ? "✨ Memória da conversa atualizada automaticamente."
              : "✨ Resumo de memória atualizado!",
            false
          );
        }
      } catch (err) {
        if (!isAuto) showBanner(err.message || "Falha ao resumir memória.", true);
      } finally {
        summarizing = false;
        if (memSummarizeBtn) {
          memSummarizeBtn.disabled = !activeThread() || activeMessages.length === 0;
          memSummarizeBtn.textContent = origLabel;
        }
      }
    }

    function openContextModal() {
      const th = activeThread();
      if (sceneContextEl) sceneContextEl.value = th ? (th.scene_context || "") : "";
      toggleModal(contextModalEl, contextBackdropEl, true);
      sceneContextEl?.focus();
    }

    function openOptionsModal() {
      const stLine = qs("charai-opt-status-line");
      if (stLine) {
        stLine.innerHTML = profile.configured
          ? `<span class="badge" style="color:#86efac; border-color:rgba(34,197,94,0.45);">Chave configurada (${escapeHTML(profile.key_hint)})</span>`
          : `<span class="badge" style="color:#fda4af; border-color:rgba(244,63,94,0.45);">Sem chave API configurada</span>`;
      }
      qs("charai-opt-url").value = profile.base_url || "https://api.venice.ai/api/v1";
      qs("charai-opt-key").value = "";
      qs("charai-opt-model").value = profile.model || "zai-org-glm-5";
      qs("charai-opt-level").value = String(profile.default_mandarin_level ?? 2);
      qs("charai-opt-memory").value = String(profile.default_memory_limit ?? 18);
      qs("charai-opt-clear-key")?.classList.toggle("hidden", !profile.configured);
      syncProfileUI();
      toggleModal(optionsModalEl, optionsBackdropEl, true);
    }

    async function apiJSON(url, opts) {
      const resp = await fetch(url, opts);
      if (resp.status === 204) return null;
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok) {
        throw new Error(data.error || `HTTP ${resp.status}`);
      }
      return data;
    }

    async function loadMessages(threadId) {
      editingMsgIdx = -1;
      if (!threadId) {
        activeMessages = [];
        renderMessages(false);
        renderHeader();
        return;
      }
      const data = await apiJSON(`/api/v1/charai/threads/${encodeURIComponent(threadId)}/messages`);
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

    async function createThreadWithPersona(personaId) {
      const th = await apiJSON("/api/v1/charai/threads", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          persona_id: personaId,
          mandarin_level: profile.default_mandarin_level,
          memory_limit: profile.default_memory_limit,
        }),
      });
      threads.unshift(th);
      closeAllModals();
      await selectThread(th.id);
      inputEl?.focus();
    }

    async function loadAll() {
      if (!storeAvailable) return;
      try {
        const [stData, pData, tData] = await Promise.all([
          apiJSON("/api/v1/charai/status"),
          apiJSON("/api/v1/charai/personas"),
          apiJSON("/api/v1/charai/threads"),
        ]);
        if (stData?.profile) profile = stData.profile;
        if (Array.isArray(stData?.recommended_models)) {
          availableModels = Array.from(new Set([...stData.recommended_models, ...availableModels]));
        }
        syncProfileUI();
        personas = Array.isArray(pData?.personas) ? pData.personas : [];
        threads = Array.isArray(tData?.threads) ? tData.threads : [];
        renderPersonasSelect(personas[0]?.id || "");
        if (threads.length > 0) {
          await selectThread(threads[0].id);
        } else {
          renderThreads();
          renderHeader();
          renderMessages(false);
        }
        if (!profile.configured) {
          showBanner("Clique em 'Chat' → 'Opções & Chave API' (ou ⚙️) para configurar sua chave.", true);
        }
      } catch (err) {
        showBanner(err.message, true);
      }
    }

    async function consumeSSEStream(url, bodyObj, draftAssistant, draftIdx, onSpecialEvent) {
      streamAbort = new AbortController();
      setStreaming(true);
      try {
        const resp = await fetch(url, {
          method: "POST",
          headers: { "Content-Type": "application/json", Accept: "text/event-stream" },
          body: bodyObj ? JSON.stringify(bodyObj) : undefined,
          signal: streamAbort.signal,
        });
        if (!resp.ok) {
          const errData = await resp.json().catch(() => ({}));
          throw new Error(errData.error || `HTTP ${resp.status}`);
        }
        if (!resp.body) {
          throw new Error("Stream SSE indisponível neste navegador.");
        }

        const reader = resp.body.getReader();
        const decoder = new TextDecoder();
        let buf = "";

        const handleEvent = (rawBlock) => {
          let eventName = "message";
          const dataLines = [];
          for (const line of rawBlock.split("\n")) {
            if (line.startsWith("event:")) eventName = line.slice(6).trim();
            else if (line.startsWith("data:")) dataLines.push(line.slice(5).trim());
          }
          if (dataLines.length === 0) return;
          let payload = null;
          try {
            payload = JSON.parse(dataLines.join("\n"));
          } catch {
            return;
          }
          if (onSpecialEvent && onSpecialEvent(eventName, payload)) return;
          if (eventName === "delta" && payload?.content) {
            draftAssistant.content += payload.content;
            const node = messagesEl.querySelector(`[data-msg-idx="${draftIdx}"] .charai-msg-body`);
            if (node) {
              node.innerHTML = renderBubbleContent(draftAssistant.content);
              messagesEl.scrollTop = messagesEl.scrollHeight;
            } else {
              renderMessages(true);
            }
          } else if (eventName === "done" && payload) {
            draftAssistant._streaming = false;
            if (payload.message) {
              activeMessages[draftIdx] = payload.message;
            }
            if (payload.warning) {
              showBanner("Resposta parcial salva: " + payload.warning, true);
            }
            renderMessages(true);
            renderHeader();
            const curTh = activeThread();
            const memLim = curTh ? (Number(curTh.memory_limit) || profile.default_memory_limit) : profile.default_memory_limit;
            if (
              !payload.partial &&
              curTh?.auto_summarize &&
              activeMessages.length > memLim &&
              activeMessages.length - (curTh.summarized_msg_count || 0) >= 10
            ) {
              summarizeThread(true);
            }
          } else if (eventName === "error") {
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
            if (block) handleEvent(block);
          }
        }
        if (buf.trim()) handleEvent(buf.trim());
      } catch (err) {
        draftAssistant._streaming = false;
        if (err.name === "AbortError") {
          showBanner("Geração interrompida.", false);
        } else {
          if (!draftAssistant.content) {
            const idx = activeMessages.indexOf(draftAssistant);
            if (idx >= 0) activeMessages.splice(idx, 1);
          }
          showBanner(err.message || "Falha ao gerar resposta.", true);
        }
        renderMessages(true);
        renderHeader();
      } finally {
        streamAbort = null;
        setStreaming(false);
        inputEl?.focus();
      }
    }

    async function sendMessage(text) {
      const clean = String(text || "").trim();
      if (!clean || streaming) return;
      if (!storeAvailable) {
        showBanner("Char AI requer SQLite local.", true);
        return;
      }
      if (!profile.configured) {
        openOptionsModal();
        showBanner("Configure sua API Key antes de enviar mensagens.", true);
        return;
      }
      showBanner("", false);
      if (!activeThreadId) {
        const defaultP = personas[0];
        if (!defaultP) {
          openPersonasModal(null, true);
          return;
        }
        await createThreadWithPersona(defaultP.id);
      }
      const th = activeThread();
      const draftAssistant = { role: "assistant", content: "", model: "", _streaming: true };
      const tempUserIdx = activeMessages.length;
      activeMessages.push({ role: "user", content: clean });
      activeMessages.push(draftAssistant);
      renderMessages(true);
      renderHeader();
      if (inputEl) {
        inputEl.value = "";
        autoGrow(inputEl);
      }

      await consumeSSEStream(
        `/api/v1/charai/threads/${encodeURIComponent(activeThreadId)}/chat`,
        {
          content: clean,
          mandarin_level: th?.mandarin_level,
          memory_limit: th?.memory_limit,
          model_override: th?.model_override,
        },
        draftAssistant,
        tempUserIdx + 1,
        (eventName, payload) => {
          if (eventName === "user_message" && payload) {
            activeMessages[tempUserIdx] = payload;
            if (th && (!th.title || th.title === "Nova conversa")) {
              th.title = clean.replace(/\s+/g, " ").slice(0, 48);
              renderThreads();
              renderHeader();
            }
            return true;
          }
          return false;
        }
      );
    }

    async function patchThread(patch) {
      const th = activeThread();
      if (!th) return null;
      const updated = await apiJSON(`/api/v1/charai/threads/${encodeURIComponent(th.id)}`, {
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

    // Intercept 2nd click on topbar "Chat" link to toggle Chat menu popover.
    chatNavBtn?.addEventListener("click", (e) => {
      if (chatNavBtn.dataset.chatActive === "true" && chatNavPop) {
        e.preventDefault();
        chatNavPop.classList.toggle("hidden");
      }
    });

    chatNavPop?.addEventListener("click", (e) => {
      const item = e.target.closest("[data-chat-pop]");
      if (!item) return;
      const action = item.dataset.chatPop;
      closePopovers();
      if (action === "new-thread") openNewThreadModal();
      else if (action === "personas") openPersonasModal(null, false);
      else if (action === "options") openOptionsModal();
    });

    // Global autogrow, outside-click popover close, and Escape handler.
    root.addEventListener("input", (e) => {
      const target = e.target;
      if (target && target.tagName === "TEXTAREA" && target.dataset.autogrow) {
        autoGrow(target);
      }
    });

    document.addEventListener("click", (e) => {
      if (!e.target.closest(".charai-pop-wrap") && !e.target.closest(".nav-chat-wrap")) {
        closePopovers();
      }
    });

    document.addEventListener("keydown", (e) => {
      if (e.key !== "Escape") return;
      if (window.MandarimPleco?.isOverlayOpen?.()) return;
      if (editingMsgIdx >= 0) {
        editingMsgIdx = -1;
        renderMessages(false);
        return;
      }
      if (isAnyModalOpen()) {
        e.preventDefault();
        closeAllModals();
        return;
      }
      closePopovers();
    });

    // Sidebar & topbar controls
    qs("charai-new-thread")?.addEventListener("click", openNewThreadModal);
    qs("charai-personas-btn")?.addEventListener("click", () => openPersonasModal(null, false));
    qs("charai-options-btn")?.addEventListener("click", openOptionsModal);
    statusPillEl?.addEventListener("click", openOptionsModal);

    levelBtn?.addEventListener("click", () => {
      levelPop?.classList.toggle("hidden");
    });

    levelPop?.addEventListener("click", async (e) => {
      const opt = e.target.closest("[data-set-level]");
      if (!opt) return;
      const lvl = Number(opt.dataset.setLevel);
      closePopovers();
      if (!activeThread()) {
        profile.default_mandarin_level = lvl;
        renderHeader();
        return;
      }
      try {
        await patchThread({ mandarin_level: lvl });
        showBanner(`Dose de Mandarim ajustada para ${LEVEL_LABELS[lvl]}.`, false);
      } catch (err) {
        showBanner(err.message, true);
      }
    });

    // Memory modal
    memBtn?.addEventListener("click", openMemoryModal);
    qs("charai-memory-close")?.addEventListener("click", closeAllModals);
    qs("charai-memory-cancel")?.addEventListener("click", closeAllModals);
    memoryBackdropEl?.addEventListener("click", closeAllModals);
    memSummarizeBtn?.addEventListener("click", () => summarizeThread(false));
    memoryFormEl?.addEventListener("submit", async (e) => {
      e.preventDefault();
      const val = Math.max(4, Math.min(60, Number(memInput?.value || 18)));
      const autoSum = Boolean(memAutoEl?.checked);
      const summaryVal = memSummaryTA?.value || "";
      if (!activeThread()) {
        profile.default_memory_limit = val;
        closeAllModals();
        renderHeader();
        return;
      }
      try {
        await patchThread({
          memory_limit: val,
          auto_summarize: autoSum,
          memory_summary: summaryVal,
        });
        closeAllModals();
        showBanner("Memória da conversa salva!", false);
      } catch (err) {
        showBanner(err.message, true);
      }
    });

    modelQuickEl?.addEventListener("change", async () => {
      if (!activeThread()) return;
      try {
        await patchThread({ model_override: modelQuickEl.value });
        showBanner(
          modelQuickEl.value ? `Modelo desta conversa: ${modelQuickEl.value}` : `Usando modelo padrão (${profile.model}).`,
          false
        );
      } catch (err) {
        showBanner(err.message, true);
      }
    });

    // Context modal
    contextToggleBtn?.addEventListener("click", openContextModal);
    qs("charai-context-close")?.addEventListener("click", closeAllModals);
    qs("charai-context-cancel")?.addEventListener("click", closeAllModals);
    contextBackdropEl?.addEventListener("click", closeAllModals);
    contextFormEl?.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (!activeThread()) {
        showBanner("Crie ou selecione uma conversa primeiro.", true);
        return;
      }
      try {
        await patchThread({ scene_context: sceneContextEl?.value || "" });
        closeAllModals();
        showBanner("Contexto da conversa salvo!", false);
      } catch (err) {
        showBanner(err.message, true);
      }
    });

    // New conversation modal
    qs("charai-new-close")?.addEventListener("click", closeAllModals);
    qs("charai-new-cancel")?.addEventListener("click", closeAllModals);
    newBackdropEl?.addEventListener("click", closeAllModals);
    qs("charai-new-create-persona")?.addEventListener("click", () => openPersonasModal(null, true));
    newGridEl?.addEventListener("click", async (e) => {
      const card = e.target.closest("[data-pick-persona]");
      if (!card) return;
      try {
        await createThreadWithPersona(card.dataset.pickPersona);
      } catch (err) {
        showBanner(err.message, true);
      }
    });

    // Personas modal
    qs("charai-persona-close")?.addEventListener("click", closeAllModals);
    qs("charai-persona-cancel")?.addEventListener("click", closeAllModals);
    personaBackdropEl?.addEventListener("click", closeAllModals);
    personaSelectEl?.addEventListener("change", () => {
      const val = personaSelectEl.value;
      const p = val ? personas.find((x) => x.id === val) : null;
      populatePersonaForm(p || null);
    });
    qs("charai-persona-new-btn")?.addEventListener("click", () => {
      renderPersonasSelect("");
      populatePersonaForm(null);
      qs("charai-persona-name")?.focus();
    });
    qs("charai-toggle-copy")?.addEventListener("click", () => {
      const bar = qs("charai-persona-copy-bar");
      const btn = qs("charai-toggle-copy");
      if (!bar) return;
      const open = bar.classList.toggle("hidden") === false;
      btn?.classList.toggle("is-active", open);
    });
    qs("charai-toggle-expand")?.addEventListener("click", () => {
      const box = qs("charai-venice-expand-box");
      const btn = qs("charai-toggle-expand");
      if (!box) return;
      const open = box.classList.toggle("hidden") === false;
      btn?.classList.toggle("is-active", open);
      if (open) qs("charai-expand-instr")?.focus();
    });
    qs("charai-persona-copy-bar")?.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-copy-scope]");
      if (!btn) return;
      const srcId = qs("charai-copy-source")?.value || "";
      copyFromPersona(srcId, btn.dataset.copyScope);
    });
    qs("charai-expand-undo")?.addEventListener("click", () => {
      if (!lastPersonaSnapshot) return;
      applyPersonaFields(lastPersonaSnapshot);
      lastPersonaSnapshot = null;
      qs("charai-expand-undo")?.classList.add("hidden");
      const st = qs("charai-expand-status");
      if (st) { st.className = "charai-expand-status"; st.textContent = "↩ Texto anterior restaurado."; }
    });
    qs("charai-expand-btn")?.addEventListener("click", async () => {
      const btn = qs("charai-expand-btn");
      const st = qs("charai-expand-status");
      const target = qs("charai-expand-target")?.value || "all";
      const payload = {
        target,
        instruction: qs("charai-expand-instr")?.value.trim() || "",
        user_name: qs("charai-persona-user-name")?.value.trim() || defaultUserName,
        name: qs("charai-persona-name")?.value.trim() || "",
        ...capturePersonaFields(),
      };
      lastPersonaSnapshot = capturePersonaFields();
      if (btn) { btn.disabled = true; btn.textContent = "⏳ Expandindo…"; }
      if (st) { st.className = "charai-expand-status"; st.textContent = "Consultando Venice para complexificar sua base…"; }
      try {
        const res = await apiJSON("/api/v1/charai/personas/expand", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        applyPersonaFields(res.fields || {});
        qs("charai-expand-undo")?.classList.remove("hidden");
        if (st) { st.className = "charai-expand-status is-ok"; st.textContent = `✓ Expandido com ${res.model || "Venice"}! Revise e salve a persona.`; }
      } catch (err) {
        if (st) { st.className = "charai-expand-status is-err"; st.textContent = "Erro: " + err.message; }
      } finally {
        if (btn) { btn.disabled = false; btn.textContent = "✨ Complexificar"; }
      }
    });
    qs("charai-context-expand-btn")?.addEventListener("click", async () => {
      const btn = qs("charai-context-expand-btn");
      const st = qs("charai-context-expand-status");
      const ta = qs("charai-scene-context");
      const p = activePersona(activeThread());
      if (btn) { btn.disabled = true; btn.textContent = "⏳ Expandindo…"; }
      if (st) { st.className = "charai-expand-status"; st.textContent = "Complexificando cenário atual com Venice…"; }
      try {
        const res = await apiJSON("/api/v1/charai/personas/expand", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            target: "context",
            name: p?.name || "",
            scenario: p?.scenario || "",
            characteristics: p?.characteristics || "",
            scene_context: ta?.value.trim() || "",
          }),
        });
        if (ta && res.fields?.scene_context) {
          ta.value = res.fields.scene_context;
          autoGrowAll(contextModalEl);
        }
        if (st) { st.className = "charai-expand-status is-ok"; st.textContent = "✓ Cenário expandido! Clique em 'Salvar contexto' se gostou."; }
      } catch (err) {
        if (st) { st.className = "charai-expand-status is-err"; st.textContent = "Erro: " + err.message; }
      } finally {
        if (btn) { btn.disabled = false; btn.textContent = "✨ Complexificar com Venice"; }
      }
    });
    qs("charai-persona-delete")?.addEventListener("click", async () => {
      const id = qs("charai-persona-id").value;
      if (!id || !window.confirm("Excluir esta persona?")) return;
      try {
        await apiJSON(`/api/v1/charai/personas/${encodeURIComponent(id)}`, { method: "DELETE" });
        personas = personas.filter((p) => p.id !== id);
        renderPersonasSelect(personas[0]?.id || "");
        populatePersonaForm(personas[0] || null);
        renderHeader();
        showBanner("Persona removida.", false);
      } catch (err) {
        showBanner(err.message, true);
      }
    });
    personaFormEl?.addEventListener("submit", async (e) => {
      e.preventDefault();
      const id = qs("charai-persona-id").value.trim();
      const payload = {
        user_name: qs("charai-persona-user-name").value.trim() || defaultUserName,
        name: qs("charai-persona-name").value.trim(),
        scenario: qs("charai-persona-scenario").value.trim(),
        characteristics: qs("charai-persona-characteristics").value.trim(),
        speech_style: qs("charai-persona-speech-style").value.trim(),
        limitations: qs("charai-persona-limitations").value.trim(),
        first_message: qs("charai-persona-first-message").value.trim(),
        temperature: Number(qs("charai-persona-temp").value || 0.85),
      };
      try {
        const saved = id
          ? await apiJSON(`/api/v1/charai/personas/${encodeURIComponent(id)}`, {
              method: "PUT",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify(payload),
            })
          : await apiJSON("/api/v1/charai/personas", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify(payload),
            });
        const idx = personas.findIndex((p) => p.id === saved.id);
        if (idx >= 0) personas[idx] = saved;
        else personas.unshift(saved);
        closeAllModals();
        renderPersonasSelect(saved.id);
        renderHeader();
        showBanner(`Persona "${saved.name}" salva!`, false);
      } catch (err) {
        showBanner(err.message, true);
      }
    });

    // Options modal
    qs("charai-options-close")?.addEventListener("click", closeAllModals);
    qs("charai-options-cancel")?.addEventListener("click", closeAllModals);
    optionsBackdropEl?.addEventListener("click", closeAllModals);
    qs("charai-model-presets")?.addEventListener("click", (e) => {
      const chip = e.target.closest("[data-preset-model]");
      if (chip) qs("charai-opt-model").value = chip.dataset.presetModel;
    });
    qs("charai-fetch-models-btn")?.addEventListener("click", async () => {
      const btn = qs("charai-fetch-models-btn");
      if (btn) btn.disabled = true;
      try {
        const data = await apiJSON("/api/v1/charai/models");
        if (Array.isArray(data?.models) && data.models.length > 0) {
          availableModels = data.models;
          syncProfileUI();
          showBanner(
            data.source === "provider"
              ? `${data.models.length} modelos carregados da API!`
              : (data.warning || "Exibindo presets recomendados."),
            data.source !== "provider"
          );
        }
      } catch (err) {
        showBanner(err.message, true);
      } finally {
        if (btn) btn.disabled = false;
      }
    });
    qs("charai-opt-clear-key")?.addEventListener("click", async () => {
      if (!window.confirm("Remover a API Key do perfil char_ai deste computador?")) return;
      try {
        const data = await apiJSON("/api/v1/charai/config/clear-key", { method: "POST" });
        if (data?.profile) profile = data.profile;
        syncProfileUI();
        closeAllModals();
        showBanner("API Key removida deste computador.", false);
      } catch (err) {
        showBanner(err.message, true);
      }
    });
    optionsFormEl?.addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        const data = await apiJSON("/api/v1/charai/config", {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            base_url: qs("charai-opt-url").value.trim(),
            api_key: qs("charai-opt-key").value.trim(),
            model: qs("charai-opt-model").value.trim(),
            default_mandarin_level: Number(qs("charai-opt-level").value),
            default_memory_limit: Number(qs("charai-opt-memory").value),
          }),
        });
        if (data?.profile) profile = data.profile;
        syncProfileUI();
        closeAllModals();
        showBanner("Opções locais do Char AI salvas!", false);
      } catch (err) {
        showBanner(err.message, true);
      }
    });

    // Threads list
    threadListEl?.addEventListener("click", async (e) => {
      const delBtn = e.target.closest("[data-thread-del]");
      if (delBtn) {
        e.stopPropagation();
        const id = delBtn.dataset.threadDel;
        if (!window.confirm("Excluir esta conversa localmente?")) return;
        try {
          await apiJSON(`/api/v1/charai/threads/${encodeURIComponent(id)}`, { method: "DELETE" });
          threads = threads.filter((t) => t.id !== id);
          if (activeThreadId === id) activeThreadId = threads[0]?.id || "";
          renderThreads();
          await loadMessages(activeThreadId);
        } catch (err) {
          showBanner(err.message, true);
        }
        return;
      }
      const btn = e.target.closest("[data-thread-id]");
      if (btn) await selectThread(btn.dataset.threadId);
    });

    // Message bubble interactions (clickable CJK + pin/edit/rewind/regen/copy/pleco/reader/speak)
    messagesEl?.addEventListener("click", async (e) => {
      const actBtn = e.target.closest("[data-act]");
      if (!actBtn) return;
      const idx = Number(actBtn.dataset.msgIdx);
      const msg = activeMessages[idx];
      if (!msg) return;
      const act = actBtn.dataset.act;

      if (act === "copy") {
        try {
          await navigator.clipboard.writeText(msg.content || "");
          const orig = actBtn.textContent;
          actBtn.textContent = "✓";
          setTimeout(() => { actBtn.textContent = orig; }, 1200);
        } catch {
          showBanner("Não foi possível copiar.", true);
        }
      } else if (act === "pleco") {
        const sel = window.getSelection?.()?.toString().trim() || "";
        const query = sel || msg.content || "";
        if (query) {
          window.MandarimPleco?.openText(query, actBtn);
        }
      } else if (act === "reader") {
        try {
          sessionStorage.setItem("mlab_reader_prefill", msg.content || "");
        } catch {
          // Ignore storage error
        }
        window.location.href = "/reader";
      } else if (act === "speak") {
        const cjk = extractCJK(msg.content);
        if (cjk && window.MandarimPleco?.speak) {
          window.MandarimPleco.speak(cjk.slice(0, 120));
        }
      } else if (act === "pin") {
        try {
          const updated = await apiJSON(
            `/api/v1/charai/threads/${encodeURIComponent(activeThreadId)}/messages/${encodeURIComponent(msg.id)}`,
            {
              method: "PATCH",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ is_pinned: !msg.is_pinned }),
            }
          );
          activeMessages[idx] = updated;
          renderMessages(false);
          renderHeader();
        } catch (err) {
          showBanner(err.message, true);
        }
      } else if (act === "edit") {
        editingMsgIdx = idx;
        renderMessages(false);
        const ta = messagesEl.querySelector(`[data-edit-ta="${idx}"]`);
        if (ta) {
          autoGrow(ta);
          ta.focus();
        }
      } else if (act === "cancel-edit") {
        editingMsgIdx = -1;
        renderMessages(false);
      } else if (act === "save-edit") {
        const ta = messagesEl.querySelector(`[data-edit-ta="${idx}"]`);
        const newText = (ta?.value || "").trim();
        if (!newText) {
          showBanner("A mensagem não pode ficar vazia.", true);
          return;
        }
        if (msg.role === "assistant") {
          try {
            const updated = await apiJSON(
              `/api/v1/charai/threads/${encodeURIComponent(activeThreadId)}/messages/${encodeURIComponent(msg.id)}`,
              {
                method: "PATCH",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ content: newText }),
              }
            );
            activeMessages[idx] = updated;
            editingMsgIdx = -1;
            renderMessages(false);
            showBanner("Fala ajustada localmente!", false);
          } catch (err) {
            showBanner(err.message, true);
          }
          return;
        }
        // User message: rewind & regenerate from here
        const afterCount = activeMessages.length - 1 - idx;
        if (afterCount > 2 && !window.confirm(`Isso vai descartar ${afterCount} mensagens abaixo e continuar daqui. Continuar?`)) {
          return;
        }
        editingMsgIdx = -1;
        activeMessages = activeMessages.slice(0, idx + 1);
        activeMessages[idx] = { ...msg, content: newText };
        const draftAssistant = { role: "assistant", content: "", model: "", _streaming: true };
        activeMessages.push(draftAssistant);
        renderMessages(true);
        renderHeader();
        await consumeSSEStream(
          `/api/v1/charai/threads/${encodeURIComponent(activeThreadId)}/messages/${encodeURIComponent(msg.id)}/rewind-chat`,
          { content: newText },
          draftAssistant,
          idx + 1,
          (eventName, payload) => {
            if (eventName === "rewound" && payload?.message) {
              activeMessages[idx] = payload.message;
              return true;
            }
            return false;
          }
        );
      } else if (act === "regen") {
        if (!profile.configured) {
          openOptionsModal();
          return;
        }
        activeMessages.pop();
        const draftAssistant = { role: "assistant", content: "", model: "", _streaming: true };
        activeMessages.push(draftAssistant);
        const draftIdx = activeMessages.length - 1;
        renderMessages(true);
        await consumeSSEStream(
          `/api/v1/charai/threads/${encodeURIComponent(activeThreadId)}/regenerate`,
          null,
          draftAssistant,
          draftIdx,
          null
        );
      }
    });

    stopBtn?.addEventListener("click", () => streamAbort?.abort());
    composerForm?.addEventListener("submit", (e) => {
      e.preventDefault();
      sendMessage(inputEl?.value || "");
    });
    inputEl?.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        sendMessage(inputEl.value);
      }
    });

    if (inputEl) autoGrow(inputEl);
    loadAll();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
