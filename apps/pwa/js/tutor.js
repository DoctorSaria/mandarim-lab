import { escapeHTML, makeUUID } from "./config.js";
import { idbGetAll, idbGetAllByIndex, idbGetMeta, idbPut, idbSetMeta } from "./idb.js";
import { callSupabaseRPC } from "./supabase.js";
import { GRAMMAR_LESSON, saveLearningLibraryItem } from "./learning.js";
import {
  DEFAULT_GEMINI_BASE_URL,
  DEFAULT_TUTOR_MODEL,
  LENS_ITEMS,
  RECOMMENDED_TUTOR_MODELS,
  buildTutorSystemPrompt,
  defaultTutorUserPrompt,
  parseTutorExamples,
  parseTutorLessons,
  streamTutorReplyWithCallback,
  stripExampleBlocks,
} from "./tutor_prompts.js";

const CONFIG_KEY = "tutor_config_v1";
const CJK_RE = /[\u3400-\u4dbf\u4e00-\u9fff]+/g;

function maskKey(k) {
  const s = String(k || "").trim();
  if (!s) return "";
  return s.length <= 4 ? "••••" : "••••" + s.slice(-4);
}

function nowISO() {
  return new Date().toISOString();
}

function renderClickableCJK(text) {
  const raw = stripExampleBlocks(text);
  let out = "";
  let last = 0;
  CJK_RE.lastIndex = 0;
  let m;
  while ((m = CJK_RE.exec(raw)) !== null) {
    if (m.index > last) out += escapeHTML(raw.slice(last, m.index));
    const chunk = m[0];
    out += `<span class="pwa-charai-cjk" data-pleco-text tabindex="0">${escapeHTML(chunk)}</span>`;
    last = m.index + chunk.length;
  }
  if (last < raw.length) out += escapeHTML(raw.slice(last));
  return out.replace(/\n/g, "<br/>");
}

function defaultConfig() {
  return {
    base_url: DEFAULT_GEMINI_BASE_URL,
    api_key: "",
    model: DEFAULT_TUTOR_MODEL,
    response_mode: "concise",
    pinyin_mode: "smart",
    use_srs_context: true,
    allow_example_suggestions: true,
    source_device: "mobile",
    updated_at: "",
    dirty: false,
  };
}

export async function listSavedWordExamples(targetWord) {
  const w = String(targetWord || "").trim();
  if (!w) return [];
  try {
    const rows = await idbGetAllByIndex("user_word_examples", "by_word", w);
    return rows
      .filter((r) => !r.deleted_at)
      .sort((a, b) => String(b.created_at || "").localeCompare(String(a.created_at || "")));
  } catch {
    return [];
  }
}

export async function saveWordExample(ex) {
  const now = nowISO();
  const row = {
    id: ex.id || makeUUID(),
    target_word: String(ex.target_word || "").trim(),
    chinese_text: String(ex.chinese_text || "").trim(),
    pinyin_text: String(ex.pinyin_text || "").trim(),
    translation_pt: String(ex.translation_pt || "").trim(),
    source: ex.source === "manual" ? "manual" : "tutor_ai",
    thread_id: ex.thread_id || null,
    source_device: "mobile",
    created_at: ex.created_at || now,
    updated_at: now,
    deleted_at: null,
    dirty: true,
  };
  await idbPut("user_word_examples", row);
  return row;
}

export async function deleteWordExample(id) {
  const rows = await idbGetAll("user_word_examples");
  const cur = rows.find((r) => r.id === id);
  if (!cur) return;
  const now = nowISO();
  await idbPut("user_word_examples", { ...cur, deleted_at: now, updated_at: now, source_device: "mobile", dirty: true });
}

export function initTutorModule({ onOpenTab, onSyncRequested } = {}) {
  const root = document.getElementById("pwa-tutor-root");
  let config = defaultConfig();
  let threads = [];
  let activeThreadID = "";
  let activeMessages = [];
  let activeFilter = "";
  let streaming = false;
  let streamAbort = null;
  let inlineAbort = null;
  let showOptions = false;
  let bannerText = "";
  let bannerErr = false;
  let plecoCtx = { sentence: "", word: "", hanzi: "", source: "Pleco Mobile", threadID: "" };

  function activeThread() {
    return threads.find((t) => t.id === activeThreadID) || null;
  }

  async function loadLocal() {
    const savedCfg = await idbGetMeta(CONFIG_KEY);
    config = savedCfg ? { ...defaultConfig(), ...savedCfg } : defaultConfig();
    const allT = await idbGetAll("tutor_threads");
    threads = allT
      .filter((t) => !t.deleted_at)
      .sort((a, b) => String(b.updated_at || "").localeCompare(String(a.updated_at || "")));
    if (activeThreadID && !threads.some((t) => t.id === activeThreadID)) activeThreadID = "";
    if (!activeThreadID && threads.length > 0) activeThreadID = threads[0].id;
    await loadMessages(activeThreadID);
  }

  async function loadMessages(tid) {
    if (!tid) {
      activeMessages = [];
      return;
    }
    const rows = await idbGetAllByIndex("tutor_messages", "by_thread", tid);
    activeMessages = rows
      .filter((m) => !m.deleted_at)
      .sort((a, b) => String(a.created_at || "").localeCompare(String(b.created_at || "")));
  }

  async function pendingCount() {
    const [allT, allM, allE] = await Promise.all([
      idbGetAll("tutor_threads"),
      idbGetAll("tutor_messages"),
      idbGetAll("user_word_examples"),
    ]);
    const cfg = await idbGetMeta(CONFIG_KEY);
    return (
      (cfg?.dirty ? 1 : 0) +
      allT.filter((x) => x.dirty).length +
      allM.filter((x) => x.dirty).length +
      allE.filter((x) => x.dirty).length
    );
  }

  // PC-first sync with mobile message append support.
  async function sync() {
    if (!navigator.onLine) return false;
    await loadLocal();
    const [allT, allM, allE] = await Promise.all([
      idbGetAll("tutor_threads"),
      idbGetAll("tutor_messages"),
      idbGetAll("user_word_examples"),
    ]);
    const payload = {};
    if (config.dirty) {
      payload.config = {
        base_url: config.base_url,
        api_key: config.api_key,
        model: config.model,
        response_mode: config.response_mode,
        pinyin_mode: config.pinyin_mode,
        use_srs_context: Boolean(config.use_srs_context),
        allow_example_suggestions: Boolean(config.allow_example_suggestions),
        source_device: "mobile",
        updated_at: config.updated_at || nowISO(),
      };
    }
    const dirtyT = allT.filter((x) => x.dirty).map(({ dirty, ...rest }) => rest);
    const dirtyM = allM.filter((x) => x.dirty).map(({ dirty, ...rest }) => rest);
    const dirtyE = allE.filter((x) => x.dirty).map(({ dirty, ...rest }) => rest);
    if (dirtyT.length) payload.threads = dirtyT;
    if (dirtyM.length) payload.messages = dirtyM;
    if (dirtyE.length) payload.word_examples = dirtyE;

    if (Object.keys(payload).length > 0) {
      await callSupabaseRPC("sync_mobile_tutor", { p_payload: payload });
    }

    const remote = await callSupabaseRPC("get_mobile_tutor_state", {});
    if (remote?.config) {
      config = { ...defaultConfig(), ...remote.config, dirty: false };
      await idbSetMeta(CONFIG_KEY, config);
    }
    if (Array.isArray(remote?.threads)) {
      for (const t of remote.threads) {
        await idbPut("tutor_threads", { ...t, dirty: false });
      }
    }
    if (Array.isArray(remote?.messages)) {
      for (const m of remote.messages) {
        await idbPut("tutor_messages", { ...m, dirty: false });
      }
    }
    if (Array.isArray(remote?.word_examples)) {
      for (const e of remote.word_examples) {
        await idbPut("user_word_examples", { ...e, dirty: false });
      }
    }
    await loadLocal();
    render();
    return true;
  }

  function renderExampleCards(examples, defaultTarget, threadID) {
    if (!examples.length) return "";
    return examples
      .map(
        (ex, i) => `
      <div class="tutor-ex-card" data-pex="${i}">
        <div class="tutor-ex-head">
          <span class="badge">🤖 Exemplo IA</span>
          <input class="input tutor-ex-target-inp" type="text" value="${escapeHTML(ex.target || defaultTarget || "")}" placeholder="Palavra" style="width:74px; padding:3px 6px;" />
        </div>
        <div class="tutor-ex-zh" data-pleco-text tabindex="0">${escapeHTML(ex.chinese_text)}</div>
        ${ex.pinyin_text ? `<div class="tutor-ex-py">${escapeHTML(ex.pinyin_text)}</div>` : ""}
        ${ex.translation_pt ? `<div class="tutor-ex-pt">${escapeHTML(ex.translation_pt)}</div>` : ""}
        <div style="margin-top:6px;">
          <button type="button" class="btn btn-primary btn-sm" data-pwa-save-ex="1"
            data-zh="${escapeHTML(ex.chinese_text)}"
            data-py="${escapeHTML(ex.pinyin_text || "")}"
            data-pt="${escapeHTML(ex.translation_pt || "")}"
            data-tid="${escapeHTML(threadID || "")}"
          >＋ Permitir e salvar</button>
        </div>
      </div>`
      )
      .join("");
  }

  function renderLessonCards(lessons) {
    if (!lessons.length) return "";
    return lessons
      .map((l) => {
        const enc = encodeURIComponent(JSON.stringify(l));
        return `
      <div class="tutor-ex-card tutor-lesson-card">
        <div class="tutor-ex-head">
          <span class="badge" style="border-color:rgba(167,139,250,0.55); color:#ddd6fe;">🎓 Nova Aula p/ Curso</span>
          ${l.hsk_level ? `<span class="badge">HSK ${l.hsk_level === 7 ? "7-9" : l.hsk_level}</span>` : ""}
        </div>
        <div style="font-size:14px; font-weight:800; color:#f8fafc; margin:3px 0 2px;">${escapeHTML(l.title)}</div>
        ${l.pattern ? `<div style="font-size:11.5px; color:#93c5fd;">${escapeHTML(l.pattern)}</div>` : ""}
        <div style="font-size:12px; color:#cbd5e1; margin:4px 0 6px;">${escapeHTML(l.summary)}</div>
        <button type="button" class="btn btn-primary btn-sm" data-pwa-save-lesson="${enc}">🎓 Salvar Aula no Curso</button>
      </div>`;
      })
      .join("");
  }

  function setPlecoContext(next) {
    plecoCtx = {
      sentence: String(next?.sentence || "").trim(),
      word: String(next?.word || "").trim(),
      hanzi: String(next?.hanzi || "").trim(),
      source: next?.source || "Pleco Mobile",
      threadID: "",
    };
    const bar = document.getElementById("pwa-pleco-tutor-bar");
    const panel = document.getElementById("pwa-pleco-tutor-panel");
    const scope = document.getElementById("pwa-pleco-tutor-scope");
    if (bar) {
      const hasAny = Boolean(plecoCtx.sentence || plecoCtx.word || plecoCtx.hanzi);
      bar.hidden = !hasAny;
      if (scope) {
        const ref = plecoCtx.sentence || plecoCtx.word || plecoCtx.hanzi;
        scope.textContent = plecoCtx.sentence
          ? `🔒 Só frase (${Array.from(ref).length})`
          : `🔒 Só termo (${Array.from(ref).length})`;
      }
    }
    if (panel) {
      panel.hidden = true;
      panel.innerHTML = "";
    }
  }

  async function createThreadLocal(init) {
    const now = nowISO();
    const kind = init.kind === "chat" ? "chat" : "context";
    const target = init.anchor_word || init.anchor_hanzi || "";
    const title = init.title || (kind === "chat"
      ? "Nova conversa"
      : `${target ? target + " · " : ""}${String(init.anchor_sentence || "").slice(0, 22)}`);
    const th = {
      id: makeUUID(),
      kind,
      title: title || "Consulta Tutor",
      anchor_sentence: init.anchor_sentence || "",
      anchor_word: init.anchor_word || "",
      anchor_hanzi: init.anchor_hanzi || "",
      source_label: init.source_label || "",
      response_mode: init.response_mode || config.response_mode || "concise",
      pinyin_mode: init.pinyin_mode || config.pinyin_mode || "smart",
      use_srs_context: init.use_srs_context ?? config.use_srs_context ?? true,
      model_override: init.model_override || "",
      source_device: "mobile",
      created_at: now,
      updated_at: now,
      deleted_at: null,
      dirty: true,
    };
    await idbPut("tutor_threads", th);
    threads.unshift(th);
    return th;
  }

  async function appendMsgLocal(tid, role, lens, content, model = "") {
    const now = nowISO();
    const m = {
      id: makeUUID(),
      thread_id: tid,
      role,
      lens: lens || "free_question",
      content,
      model,
      meta_json: {},
      is_pinned: false,
      source_device: "mobile",
      created_at: now,
      updated_at: now,
      deleted_at: null,
      dirty: true,
    };
    await idbPut("tutor_messages", m);
    const th = threads.find((t) => t.id === tid);
    if (th) {
      th.updated_at = now;
      if (role === "user" && (!th.title || th.title === "Nova conversa")) {
        th.title = content.replace(/\s+/g, " ").slice(0, 38);
      }
      th.dirty = true;
      await idbPut("tutor_threads", th);
    }
    return m;
  }

  async function runInlineAnalyze(hostEl, ctx, lens, question = "") {
    if (!hostEl) return;
    await loadLocal();
    inlineAbort?.abort();
    inlineAbort = new AbortController();
    const ref = ctx.sentence || ctx.word || ctx.hanzi || "";
    const scopeLabel = ctx.sentence
      ? `só esta frase (${Array.from(ref).length} chars)`
      : `só este termo (${Array.from(ref).length} chars)`;

    hostEl.hidden = false;
    hostEl.innerHTML = `
      <div class="tutor-inline-head">
        <strong>🤖 Tutor AI · Gemini</strong>
        <span class="tutor-privacy-pill">🔒 ${escapeHTML(scopeLabel)}</span>
        <button type="button" class="btn btn-ghost btn-sm" data-ptutor-inline-close="1">✕</button>
      </div>
      <div class="tutor-inline-body">Consultando Gemini…</div>
      <div class="tutor-inline-examples"></div>
      <div class="tutor-inline-foot hidden">
        <button type="button" class="btn btn-blue btn-sm" data-ptutor-open-thread="">↗ Continuar no Chat Tutor</button>
      </div>
    `;
    const bodyEl = hostEl.querySelector(".tutor-inline-body");
    const exEl = hostEl.querySelector(".tutor-inline-examples");
    const footEl = hostEl.querySelector(".tutor-inline-foot");
    const openBtn = hostEl.querySelector("[data-ptutor-open-thread]");

    try {
      if (!config.api_key) {
        throw new Error("Sem chave Gemini. Sincronize com o PC ou configure na aba Tutor.");
      }
      let tid = ctx.threadID || "";
      if (!tid) {
        const th = await createThreadLocal({
          kind: "context",
          anchor_sentence: ctx.sentence,
          anchor_word: ctx.word,
          anchor_hanzi: ctx.hanzi,
          source_label: ctx.source || "Pleco Mobile",
        });
        tid = th.id;
        ctx.threadID = tid;
      }
      const userPrompt = defaultTutorUserPrompt(lens, ctx.sentence, ctx.word, ctx.hanzi, question);
      await appendMsgLocal(tid, "user", lens, userPrompt);
      const sysPrompt = buildTutorSystemPrompt({
        kind: "context",
        lens,
        sentence: ctx.sentence,
        word: ctx.word,
        hanzi: ctx.hanzi,
        scopeLabel,
        responseMode: config.response_mode,
        pinyinMode: config.pinyin_mode,
        allowExamples: config.allow_example_suggestions,
      });

      let streamed = "";
      const res = await streamTutorReplyWithCallback({
        config,
        model: config.model,
        systemInstruction: sysPrompt,
        messages: [{ role: "user", content: userPrompt }],
        responseMode: config.response_mode,
        signal: inlineAbort.signal,
        onDelta: (chunk) => {
          streamed += chunk;
          if (bodyEl) bodyEl.innerHTML = renderClickableCJK(streamed);
        },
      });
      await appendMsgLocal(tid, "assistant", lens, res.content, res.model);
      if (bodyEl) bodyEl.innerHTML = renderClickableCJK(res.content);
      const exs = parseTutorExamples(res.content);
      if (exEl && exs.length) {
        exEl.innerHTML = renderExampleCards(exs, ctx.word || ctx.hanzi, tid);
      }
      if (openBtn) openBtn.dataset.ptutorOpenThread = tid;
      footEl?.classList.remove("hidden");
      onSyncRequested?.();
    } catch (err) {
      if (err.name === "AbortError") return;
      if (bodyEl) bodyEl.innerHTML = `<div class="msg-err">${escapeHTML(err.message)}</div>`;
    } finally {
      inlineAbort = null;
    }
  }

  function render() {
    if (!root) return;
    const th = activeThread();
    const visible = activeFilter ? threads.filter((t) => t.kind === activeFilter) : threads;
    const keyHint = maskKey(config.api_key);
    const modelOpts = Array.from(new Set([config.model, ...RECOMMENDED_TUTOR_MODELS].filter(Boolean)));

    root.innerHTML = `
      <div class="card pwa-charai-card">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:6px; flex-wrap:wrap;">
          <div>
            <h2 class="card-title" style="margin:0;">🤖 Tutor AI (Gemini)</h2>
            <small style="color:var(--muted);">PC-first sync · isolado do Char AI</small>
          </div>
          <div style="display:flex; gap:5px; align-items:center;">
            <button id="pwa-tutor-cfg-btn" type="button" class="badge" style="cursor:pointer; color:${config.api_key ? "#86efac" : "#fda4af"};">
              ${config.api_key ? `Gemini ${escapeHTML(keyHint)}` : "⚠ Chave"}
            </button>
            <button id="pwa-tutor-new-btn" type="button" class="btn btn-primary btn-sm">＋ Nova</button>
          </div>
        </div>

        <div style="display:flex; gap:4px; margin-top:4px;">
          <button type="button" class="btn btn-sm ${activeFilter === "" ? "btn-blue" : "btn-ghost"}" data-ptfilter="">Todas</button>
          <button type="button" class="btn btn-sm ${activeFilter === "context" ? "btn-blue" : "btn-ghost"}" data-ptfilter="context">Frases</button>
          <button type="button" class="btn btn-sm ${activeFilter === "chat" ? "btn-blue" : "btn-ghost"}" data-ptfilter="chat">Conversas</button>
        </div>

        <div class="pwa-charai-toolbar">
          <select id="pwa-tutor-thread-sel" class="input" style="flex:1; padding:6px 8px; font-size:12.5px;">
            ${visible.length === 0
              ? `<option value="">Nova conversa</option>`
              : visible.map((t) => `<option value="${escapeHTML(t.id)}" ${t.id === activeThreadID ? "selected" : ""}>[${t.kind === "chat" ? "Chat" : "Frase"}] ${escapeHTML(t.title || "Consulta")}</option>`).join("")}
          </select>
          ${th ? `<button id="pwa-tutor-del-th" type="button" class="btn btn-ghost btn-sm">🗑</button>` : ""}
        </div>

        <div class="pwa-charai-toolbar" style="flex-wrap:wrap;">
          <select id="pwa-tutor-mode" class="input" style="flex:1; min-width:110px; padding:5px 7px; font-size:12px;">
            <option value="concise" ${(th?.response_mode || config.response_mode) === "concise" ? "selected" : ""}>⚡ Direto</option>
            <option value="detailed" ${(th?.response_mode || config.response_mode) === "detailed" ? "selected" : ""}>🎓 Profundo</option>
          </select>
          <select id="pwa-tutor-pinyin" class="input" style="flex:1; min-width:110px; padding:5px 7px; font-size:12px;">
            <option value="smart" ${(th?.pinyin_mode || config.pinyin_mode) === "smart" ? "selected" : ""}>Py: Smart</option>
            <option value="all" ${(th?.pinyin_mode || config.pinyin_mode) === "all" ? "selected" : ""}>Py: Sempre</option>
            <option value="off" ${(th?.pinyin_mode || config.pinyin_mode) === "off" ? "selected" : ""}>Py: Oculto</option>
          </select>
          <select id="pwa-tutor-model" class="input" style="flex:1; min-width:130px; padding:5px 7px; font-size:11.5px;">
            ${modelOpts.map((m) => `<option value="${escapeHTML(m)}" ${(th?.model_override || config.model) === m ? "selected" : ""}>${escapeHTML(m)}</option>`).join("")}
          </select>
        </div>

        ${showOptions ? `
          <div class="pwa-charai-subpanel">
            <div class="field">
              <label for="pt-opt-key">Gemini API Key (vem do PC no sync)</label>
              <input id="pt-opt-key" class="input" type="password" value="" placeholder="${config.api_key ? `Salva (${escapeHTML(keyHint)})` : "AIza..."}" />
            </div>
            <div class="field">
              <label for="pt-opt-model">Modelo</label>
              <input id="pt-opt-model" class="input" type="text" value="${escapeHTML(config.model)}" />
            </div>
            <div style="display:flex; gap:6px;">
              <button id="pt-opt-save" type="button" class="btn btn-primary btn-sm">Salvar</button>
              <button id="pt-opt-sync" type="button" class="btn btn-blue btn-sm">🔄 Sincronizar c/ PC</button>
              <button id="pt-opt-close" type="button" class="btn btn-ghost btn-sm">Fechar</button>
            </div>
          </div>` : ""}

        ${bannerText ? `<div class="${bannerErr ? "msg-err" : "msg-ok"}">${escapeHTML(bannerText)}</div>` : ""}

        ${th && (th.anchor_sentence || th.anchor_word) ? `
          <div class="tutor-anchor-card" style="margin:0;">
            <div class="tutor-anchor-top">
              <span class="tutor-privacy-pill">🔒 ${escapeHTML(th.anchor_word || "Frase")}</span>
            </div>
            <div style="font-size:15px; color:#fef3c7; margin-bottom:6px;" data-pleco-text tabindex="0">${escapeHTML(th.anchor_sentence || th.anchor_word)}</div>
            <div class="tutor-lens-row">
              ${LENS_ITEMS.map((l) => `<button type="button" class="tutor-lens-chip" data-ptlens="${l.id}">${l.icon} ${escapeHTML(l.label)}</button>`).join("")}
            </div>
          </div>` : ""}

        <div id="pwa-tutor-messages" class="pwa-charai-messages">
          ${activeMessages.length === 0
            ? `<div style="text-align:center; padding:18px 8px; color:var(--muted); font-size:12.5px;">Pergunte qualquer coisa para estudar Mandarim ou use o botão <b>🤖 Tutor ▾</b> dentro do Pleco.</div>`
            : activeMessages.map((m) => {
                const isU = m.role === "user";
                const exs = !isU && !m._streaming ? parseTutorExamples(m.content) : [];
                const lns = !isU && !m._streaming ? parseTutorLessons(m.content) : [];
                return `
                  <div class="pwa-charai-msg ${isU ? "is-user" : "is-assistant"}">
                    <div class="pwa-charai-msg-body" data-pleco-source>${m.content ? renderClickableCJK(m.content) : "…"}</div>
                    ${exs.length ? `<div class="tutor-msg-examples">${renderExampleCards(exs, th?.anchor_word || "", activeThreadID)}</div>` : ""}
                    ${lns.length ? `<div class="tutor-msg-examples">${renderLessonCards(lns)}</div>` : ""}
                    ${!isU && m.model ? `<div class="pwa-charai-msg-actions"><span class="pwa-charai-model">${escapeHTML(m.model)}</span></div>` : ""}
                  </div>`;
              }).join("")}
        </div>

        <form id="pwa-tutor-composer" class="pwa-charai-composer">
          <textarea id="pwa-tutor-input" class="input" rows="2" placeholder="Pergunte algo ou cole uma frase em 汉字…"></textarea>
          <div style="display:flex; justify-content:flex-end; gap:6px;">
            ${streaming ? `<button id="pwa-tutor-stop" type="button" class="btn btn-ghost btn-sm">⏹ Parar</button>` : ""}
            <button type="submit" class="btn btn-primary btn-sm" ${streaming ? "disabled" : ""}>Enviar ➤</button>
          </div>
        </form>
      </div>
    `;

    const msgBox = root.querySelector("#pwa-tutor-messages");
    if (msgBox) msgBox.scrollTop = msgBox.scrollHeight;
    bindRootEvents();
  }

  async function sendChat(text, lens = "free_question") {
    if (streaming) return;
    const clean = String(text || "").trim();
    if (!config.api_key) {
      showOptions = true;
      bannerText = "Configure sua Gemini API Key ou sincronize com o PC.";
      bannerErr = true;
      render();
      return;
    }
    if (!activeThreadID) {
      const th = await createThreadLocal({ kind: "chat" });
      activeThreadID = th.id;
    }
    const th = activeThread();
    const promptText = clean || defaultTutorUserPrompt(lens, th?.anchor_sentence, th?.anchor_word, th?.anchor_hanzi, "");
    const uMsg = await appendMsgLocal(activeThreadID, "user", lens, promptText);
    activeMessages.push(uMsg);
    const draft = { id: "draft", role: "assistant", content: "", model: "", _streaming: true };
    activeMessages.push(draft);
    streaming = true;
    streamAbort = new AbortController();
    bannerText = "";
    render();

    try {
      const sysPrompt = buildTutorSystemPrompt({
        kind: th?.kind || "chat",
        lens,
        sentence: th?.anchor_sentence || "",
        word: th?.anchor_word || "",
        hanzi: th?.anchor_hanzi || "",
        responseMode: th?.response_mode || config.response_mode,
        pinyinMode: th?.pinyin_mode || config.pinyin_mode,
        allowExamples: config.allow_example_suggestions,
      });
      const hist = activeMessages.slice(0, -1).slice(-14).map((m) => ({ role: m.role, content: m.content }));
      const res = await streamTutorReplyWithCallback({
        config,
        model: th?.model_override || config.model,
        systemInstruction: sysPrompt,
        messages: hist,
        responseMode: th?.response_mode || config.response_mode,
        signal: streamAbort.signal,
        onDelta: (chunk) => {
          draft.content += chunk;
          const box = root.querySelector("#pwa-tutor-messages .pwa-charai-msg:last-child .pwa-charai-msg-body");
          if (box) box.innerHTML = renderClickableCJK(draft.content);
        },
      });
      const saved = await appendMsgLocal(activeThreadID, "assistant", lens, res.content, res.model);
      activeMessages[activeMessages.length - 1] = saved;
      onSyncRequested?.();
    } catch (err) {
      activeMessages.pop();
      bannerText = err.name === "AbortError" ? "Geração interrompida." : err.message;
      bannerErr = err.name !== "AbortError";
    } finally {
      streaming = false;
      streamAbort = null;
      render();
    }
  }

  function bindRootEvents() {
    root.querySelector("#pwa-tutor-cfg-btn")?.addEventListener("click", () => {
      showOptions = !showOptions;
      render();
    });
    root.querySelector("#pt-opt-close")?.addEventListener("click", () => {
      showOptions = false;
      render();
    });
    root.querySelector("#pt-opt-sync")?.addEventListener("click", async () => {
      try {
        await sync();
        bannerText = "Sincronizado com o PC!";
        bannerErr = false;
      } catch (err) {
        bannerText = err.message;
        bannerErr = true;
      }
      render();
    });
    root.querySelector("#pt-opt-save")?.addEventListener("click", async () => {
      const k = root.querySelector("#pt-opt-key")?.value?.trim();
      const m = root.querySelector("#pt-opt-model")?.value?.trim();
      config = {
        ...config,
        api_key: k || config.api_key,
        model: m || config.model,
        source_device: "mobile",
        updated_at: nowISO(),
        dirty: true,
      };
      await idbSetMeta(CONFIG_KEY, config);
      showOptions = false;
      bannerText = "Opções salvas (serão enviadas no sync se o PC ainda não definiu).";
      bannerErr = false;
      onSyncRequested?.();
      render();
    });
    root.querySelector("#pwa-tutor-new-btn")?.addEventListener("click", async () => {
      const th = await createThreadLocal({ kind: "chat" });
      activeThreadID = th.id;
      activeMessages = [];
      render();
    });
    root.querySelector("#pwa-tutor-del-th")?.addEventListener("click", async () => {
      const th = activeThread();
      if (!th) return;
      const now = nowISO();
      await idbPut("tutor_threads", { ...th, deleted_at: now, updated_at: now, source_device: "mobile", dirty: true });
      await loadLocal();
      onSyncRequested?.();
      render();
    });
    root.querySelector("#pwa-tutor-thread-sel")?.addEventListener("change", async (e) => {
      activeThreadID = e.target.value;
      await loadMessages(activeThreadID);
      render();
    });
    for (const f of root.querySelectorAll("[data-ptfilter]")) {
      f.addEventListener("click", () => {
        activeFilter = f.dataset.ptfilter || "";
        render();
      });
    }
    for (const l of root.querySelectorAll("[data-ptlens]")) {
      l.addEventListener("click", () => sendChat("", l.dataset.ptlens));
    }
    root.querySelector("#pwa-tutor-stop")?.addEventListener("click", () => streamAbort?.abort());
    root.querySelector("#pwa-tutor-composer")?.addEventListener("submit", (e) => {
      e.preventDefault();
      sendChat(root.querySelector("#pwa-tutor-input")?.value || "");
    });
    root.querySelector("#pwa-tutor-mode")?.addEventListener("change", async (e) => {
      const th = activeThread();
      if (th) {
        th.response_mode = e.target.value;
        th.updated_at = nowISO();
        th.dirty = true;
        await idbPut("tutor_threads", th);
      } else {
        config.response_mode = e.target.value;
        config.dirty = true;
        await idbSetMeta(CONFIG_KEY, config);
      }
      render();
    });
    root.querySelector("#pwa-tutor-pinyin")?.addEventListener("change", async (e) => {
      const th = activeThread();
      if (th) {
        th.pinyin_mode = e.target.value;
        th.updated_at = nowISO();
        th.dirty = true;
        await idbPut("tutor_threads", th);
      } else {
        config.pinyin_mode = e.target.value;
        config.dirty = true;
        await idbSetMeta(CONFIG_KEY, config);
      }
      render();
    });
    root.querySelector("#pwa-tutor-model")?.addEventListener("change", async (e) => {
      const th = activeThread();
      if (th) {
        th.model_override = e.target.value;
        th.updated_at = nowISO();
        th.dirty = true;
        await idbPut("tutor_threads", th);
      }
      render();
    });
  }

  // Global handlers for inline Pleco/Reader tutor bar & example approval/deletion.
  document.addEventListener("click", async (e) => {
    const saveBtn = e.target.closest("[data-pwa-save-ex]");
    if (saveBtn) {
      const card = saveBtn.closest(".tutor-ex-card");
      const target = card?.querySelector(".tutor-ex-target-inp")?.value?.trim();
      if (!target) return;
      saveBtn.disabled = true;
      await saveWordExample({
        target_word: target,
        chinese_text: saveBtn.dataset.zh,
        pinyin_text: saveBtn.dataset.py,
        translation_pt: saveBtn.dataset.pt,
        thread_id: saveBtn.dataset.tid || null,
        source: "tutor_ai",
      });
      saveBtn.textContent = `✓ Salvo em ${target}`;
      onSyncRequested?.();
      return;
    }

    const saveLesson = e.target.closest("[data-pwa-save-lesson]");
    if (saveLesson) {
      saveLesson.disabled = true;
      try {
        const l = JSON.parse(decodeURIComponent(saveLesson.dataset.pwaSaveLesson));
        const id = makeUUID();
        await saveLearningLibraryItem(GRAMMAR_LESSON, id, {
          ...l,
          id,
          source: "tutor_ai",
          created_at: nowISO(),
        });
        saveLesson.textContent = "✓ Aula salva no Curso!";
        onSyncRequested?.();
      } catch {
        saveLesson.disabled = false;
      }
      return;
    }

    const delEx = e.target.closest("[data-pwa-del-ex]");
    if (delEx) {
      delEx.disabled = true;
      await deleteWordExample(delEx.dataset.pwaDelEx);
      delEx.closest(".example-item")?.remove();
      onSyncRequested?.();
      return;
    }

    const openTh = e.target.closest("[data-ptutor-open-thread]");
    if (openTh) {
      const tid = openTh.dataset.ptutorOpenThread;
      await loadLocal();
      if (tid) {
        activeThreadID = tid;
        await loadMessages(tid);
      }
      onOpenTab?.("tutor");
      render();
      return;
    }

    if (e.target.closest("[data-ptutor-inline-close]")) {
      inlineAbort?.abort();
      const panel = e.target.closest(".tutor-inline-panel");
      if (panel) {
        panel.hidden = true;
        panel.innerHTML = "";
      }
      return;
    }

    if (e.target.closest("#pwa-pleco-tutor-btn")) {
      const menu = document.getElementById("pwa-pleco-tutor-menu");
      if (menu) {
        if (!menu.innerHTML.trim()) {
          menu.innerHTML = LENS_ITEMS.slice(0, 5)
            .map((l) => `<button type="button" class="pwa-charai-pop-opt" data-ppleco-lens="${l.id}"><strong>${l.icon} ${escapeHTML(l.label)}</strong><small>${escapeHTML(l.desc)}</small></button>`)
            .join("");
        }
        menu.classList.toggle("hidden");
      }
      return;
    }

    const lensBtn = e.target.closest("[data-ppleco-lens]");
    if (lensBtn) {
      document.getElementById("pwa-pleco-tutor-menu")?.classList.add("hidden");
      const q = document.getElementById("pwa-pleco-tutor-q")?.value?.trim() || "";
      await runInlineAnalyze(document.getElementById("pwa-pleco-tutor-panel"), plecoCtx, lensBtn.dataset.pplecoLens, q);
      return;
    }

    if (e.target.closest("#pwa-pleco-tutor-ask")) {
      const inp = document.getElementById("pwa-pleco-tutor-q");
      const q = inp?.value?.trim() || "";
      if (!q) return;
      await runInlineAnalyze(document.getElementById("pwa-pleco-tutor-panel"), plecoCtx, "free_question", q);
      if (inp) inp.value = "";
      return;
    }

    const rLens = e.target.closest("[data-preader-tutor-lens]");
    if (rLens) {
      const ctx = {
        sentence: rLens.dataset.sentence || "",
        word: rLens.dataset.word || "",
        hanzi: rLens.dataset.hanzi || "",
        source: "Leitor i+1 Mobile",
        threadID: "",
      };
      await runInlineAnalyze(document.getElementById("pwa-reader-tutor-panel"), ctx, rLens.dataset.preaderTutorLens, "");
    }
  });

  return {
    refresh: async () => {
      await loadLocal();
      render();
    },
    sync,
    pendingCount,
    setPlecoContext,
    getConfig: () => config,
    openOptions: async () => {
      await loadLocal();
      showOptions = true;
      render();
    },
    newChat: async () => {
      await loadLocal();
      const th = await createThreadLocal({ kind: "chat" });
      activeThreadID = th.id;
      activeMessages = [];
      render();
    },
    openDeepLink: async ({ thread, sentence, word, lens, source } = {}) => {
      await loadLocal();
      if (thread && threads.some((t) => t.id === thread)) {
        activeThreadID = thread;
        await loadMessages(thread);
        render();
        return;
      }
      if (sentence || word) {
        const th = await createThreadLocal({
          kind: "context",
          anchor_sentence: sentence || "",
          anchor_word: word || "",
          anchor_hanzi: Array.from(word || "").length === 1 ? word : "",
          source_label: source || "Extensão",
        });
        activeThreadID = th.id;
        activeMessages = [];
        render();
        onSyncRequested?.();
        if (lens && config.api_key && navigator.onLine) {
          void sendChat("", lens);
        }
        return;
      }
      render();
    },
  };
}
