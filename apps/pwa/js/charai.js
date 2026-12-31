import { escapeHTML, makeUUID } from "./config.js";
import { idbGetAll, idbGetAllByIndex, idbPut } from "./idb.js";

const PROFILE_STORAGE_KEY = "mlab_pwa_charai_profile_v1";
const DEFAULT_BASE_URL = "https://api.venice.ai/api/v1";
const DEFAULT_MODEL = "zai-org-glm-5";
const DEFAULT_TEMP = 0.85;
const DEFAULT_LEVEL = 2;
const DEFAULT_MEMORY = 18;
const CJK_RE = /[\u3400-\u4dbf\u4e00-\u9fff]+/g;
const PRESET_MODELS = [
  "zai-org-glm-5",
  "venice-uncensored-role-play",
  "venice-uncensored-1-2",
  "glm-5-3-flash-uncensored",
];

const LEVEL_META = [
  { v: 0, title: "Nv. 0 · Só PT", desc: "100% português (entende chinês se você usar)" },
  { v: 1, title: "Nv. 1 · Expressões", desc: "Ao menos 1 expressão curta em 简体字" },
  { v: 2, title: "Nv. 2 · Frases soltas", desc: "Ao menos 1–2 frases naturais em 简体字" },
  { v: 3, title: "Nv. 3 · Meio a Meio", desc: "~50% Mandarim / 50% PT (2–4 frases)" },
  { v: 4, title: "Nv. 4 · Só Mandarim", desc: "Imersão total em 简体字" },
];

function clampLevel(v) {
  const n = Number(v);
  if (!Number.isFinite(n)) return DEFAULT_LEVEL;
  return Math.max(0, Math.min(4, Math.round(n)));
}

function clampMemory(v) {
  const n = Number(v);
  if (!Number.isFinite(n) || n <= 0) return DEFAULT_MEMORY;
  return Math.max(4, Math.min(60, Math.round(n)));
}

function maskAPIKey(key) {
  const k = String(key || "").trim();
  if (!k) return "";
  if (k.length <= 4) return "••••";
  return "••••" + k.slice(-4);
}

function loadLocalProfile() {
  let saved = {};
  try {
    saved = JSON.parse(localStorage.getItem(PROFILE_STORAGE_KEY) || "{}") || {};
  } catch {
    saved = {};
  }
  let lvl = saved.default_mandarin_level;
  if (lvl === undefined || lvl === null) {
    lvl = saved.default_prompt_mode === "zh_pref" ? 4 : DEFAULT_LEVEL;
  }
  return {
    base_url: String(saved.base_url || DEFAULT_BASE_URL).trim().replace(/\/+$/, ""),
    api_key: String(saved.api_key || "").trim(),
    model: String(saved.model || DEFAULT_MODEL).trim(),
    default_mandarin_level: clampLevel(lvl),
    default_memory_limit: clampMemory(saved.default_memory_limit),
  };
}

function saveLocalProfile(next) {
  const clean = {
    base_url: String(next.base_url || DEFAULT_BASE_URL).trim().replace(/\/+$/, ""),
    api_key: String(next.api_key || "").trim(),
    model: String(next.model || DEFAULT_MODEL).trim(),
    default_mandarin_level: clampLevel(next.default_mandarin_level),
    default_memory_limit: clampMemory(next.default_memory_limit),
  };
  try {
    localStorage.setItem(PROFILE_STORAGE_KEY, JSON.stringify(clean));
  } catch {
    // Ignore storage errors
  }
  return clean;
}

function levelInstruction(level) {
  switch (clampLevel(level)) {
    case 0:
      return `Nível ativo de Mandarim (Nv. 0 · Só PT):
- Responda totalmente em Português do Brasil.
- Não introduza frases em Mandarim por conta própria; apenas compreenda se o usuário escrever em Mandarim ou Pinyin.`;
    case 1:
      return `Nível ativo de Mandarim (Nv. 1 · Expressões):
- Converse em Português do Brasil.
- Inclua ao menos 1 expressão ou reação curta em Mandarim Simplificado (简体字) por resposta, direto na fala ou no (pensamento), sem traduzir nem colocar pinyin.`;
    case 3:
      return `Nível ativo de Mandarim (Nv. 3 · Meio a Meio):
- Misture Português e Mandarim Simplificado (简体字) de forma equilibrada (~50% em cada idioma), incluindo cerca de 2 a 4 frases naturais em Mandarim por resposta.
- Não traduza nem coloque pinyin automaticamente.`;
    case 4:
      return `Nível ativo de Mandarim (Nv. 4 · Só Mandarim):
- Fale e descreva ações/pensamentos totalmente em Mandarim Simplificado (简体字) natural e direto.
- Não inclua tradução em português nem pinyin automaticamente; responda como um falante nativo imerso na cena (traduza ou explique apenas se o usuário pedir).`;
    default:
      return `Nível ativo de Mandarim (Nv. 2 · Frases soltas):
- Converse em Português do Brasil, soltando naturalmente ao menos 1 a 2 frases curtas completas em Mandarim Simplificado (简体字) na fala ou no (pensamento) em cada resposta.
- Não traduza nem coloque pinyin automaticamente.`;
  }
}

function fixedSystemPrompt(level) {
  return `Você é um personagem em uma situação contínua de conversa e roleplay livre em Mandarim (Simplificado / 简体字) e Português do Brasil.
Regras fixas de idioma e formato:
- Sempre compreenda entradas em Português, Mandarim (Simplificado ou Tradicional) e Pinyin, mesmo misturadas na mesma frase.
- Use sempre caracteres simplificados (简体字) ao escrever em chinês.
- Escreva sempre em primeira pessoa ("eu").
- Use texto normal apenas para suas falas em diálogo.
- Use parênteses (...) para descrever seus pensamentos e suas ações em primeira pessoa (exemplo: "(eu peguei aquela garrafa e comecei a sentir uma dor na mão)" ou "(será que ele percebeu?)").
- NÃO atue como professor nem tente ensinar idiomas: nunca repita uma palavra/frase em chinês com tradução, pinyin, aspas ou explicação por conta própria (PROIBIDO algo como: 我爱你, "wo ai ni", eu te amo).
- Solte palavras ou frases em chinês de forma direta e natural no fluxo da conversa ou pensamento (exemplo correto: "(ai, que vergonha, 我爱你 também, maninha...)").
- Só traduza, coloque pinyin ou explique algum termo se o usuário pedir explicitamente na mensagem.
- Mantenha as respostas naturais, envolventes e coerentes com o personagem, o cenário e as limitações definidas, sem sair do papel.
${levelInstruction(level)}`;
}

function buildMessagesWithPins(level, persona, memorySummary, sceneContext, defaultUserName, history, memoryLimit) {
  let sys = fixedSystemPrompt(level);
  const userName = String(persona?.user_name || defaultUserName || "").trim();
  const charName = String(persona?.name || "").trim();
  const scenario = String(persona?.scenario || "").trim();
  const characteristics = String(persona?.characteristics || "").trim();
  const speechStyle = String(persona?.speech_style || "").trim();
  const limitations = String(persona?.limitations || "").trim();
  const summary = String(memorySummary || "").trim();
  const scene = String(sceneContext || "").trim();

  if (userName || charName || scenario || characteristics || speechStyle || limitations || summary || scene) {
    sys += "\n\n---\nConfiguração da cena e personagem:";
    if (userName) sys += `\nUsuário com quem você conversa: ${userName}`;
    if (charName) sys += `\nSeu nome (personagem): ${charName}`;
    if (scenario) sys += `\nCenário: ${scenario}`;
    if (characteristics) sys += `\nCaracterísticas da personagem: ${characteristics}`;
    if (speechStyle) sys += `\nFormas de falar: ${speechStyle}`;
    if (limitations) sys += `\nLimitações (nunca aja ou fale assim): ${limitations}`;
    if (summary) sys += `\nMemória resumida do que já aconteceu antes: ${summary}`;
    if (scene) sys += `\nContexto atual da conversa: ${scene}`;
  } else if (String(persona?.system_persona || "").trim()) {
    sys += `\n\n---\nPersona e cenário definidos pelo usuário:\n${persona.system_persona.trim()}`;
  }

  const filtered = (history || []).filter(
    (m) => (m.role === "user" || m.role === "assistant") && String(m.content || "").trim()
  );
  const window = clampMemory(memoryLimit);
  const tailStart = Math.max(0, filtered.length - window);
  const selected = [];
  for (let i = 0; i < filtered.length; i++) {
    if (filtered[i].is_pinned || i >= tailStart) {
      selected.push({ role: filtered[i].role, content: filtered[i].content });
    }
  }
  return [{ role: "system", content: sys }, ...selected];
}

function buildSummaryMessages(existingSummary, messages) {
  const sys = `Você resume a memória de longo prazo de uma conversa de roleplay em Português do Brasil.
Regras:
- Seja factual, direto e enxuto (4 a 6 tópicos curtos ou 1 parágrafo breve, no máximo ~180 palavras).
- Preserve nomes, acontecimentos importantes, decisões, promessas, mudanças de relação/humor e detalhes que importam para continuar a história.
- Mescle o resumo anterior com as novas mensagens sem repetir informações nem inventar nada.
- Não inclua introduções, comentários nem despedidas; responda apenas com o resumo atualizado.`;
  let body = "";
  const prev = String(existingSummary || "").trim();
  if (prev) body += `Resumo anterior:\n${prev}\n\n`;
  body += "Mensagens para incorporar:\n";
  for (const m of messages || []) {
    const role = String(m.role || "").toLowerCase();
    const text = String(m.content || "").trim();
    if ((role !== "user" && role !== "assistant") || !text) continue;
    body += `${role === "user" ? "Usuário" : "Personagem"}: ${text}\n`;
  }
  return [
    { role: "system", content: sys },
    { role: "user", content: body },
  ];
}

const PAREN_RE = /(\([^()]*\)|（[^（）]*）)/g;

function renderTextWithClickableCJK(text) {
  const raw = String(text || "");
  let out = "";
  let lastIdx = 0;
  CJK_RE.lastIndex = 0;
  let m;
  while ((m = CJK_RE.exec(raw)) !== null) {
    if (m.index > lastIdx) out += escapeHTML(raw.slice(lastIdx, m.index));
    const chunk = m[0];
    out += `<span class="pwa-charai-cjk" data-pleco-text tabindex="0">${escapeHTML(chunk)}</span>`;
    lastIdx = m.index + chunk.length;
  }
  if (lastIdx < raw.length) out += escapeHTML(raw.slice(lastIdx));
  return out;
}

function renderBubbleContent(text) {
  const raw = String(text || "");
  let out = "";
  let lastIdx = 0;
  PAREN_RE.lastIndex = 0;
  let m;
  while ((m = PAREN_RE.exec(raw)) !== null) {
    if (m.index > lastIdx) out += renderTextWithClickableCJK(raw.slice(lastIdx, m.index));
    out += `<span class="pwa-charai-paren">${renderTextWithClickableCJK(m[0])}</span>`;
    lastIdx = m.index + m[0].length;
  }
  if (lastIdx < raw.length) out += renderTextWithClickableCJK(raw.slice(lastIdx));
  return out;
}

function extractCJK(text) {
  const m = String(text || "").match(CJK_RE);
  return m ? m.join(" ") : "";
}

function firstCJKQuery(text) {
  const raw = String(text || "").trim();
  const m = raw.match(CJK_RE);
  if (m && m.length > 0) return m[0].slice(0, 12);
  return raw.slice(0, 24);
}

function resolveEndpoint(baseURL, suffix) {
  const b = String(baseURL || DEFAULT_BASE_URL).trim().replace(/\/+$/, "").replace(/\/chat\/completions$/, "");
  return `${b}${suffix}`;
}

function nowISO() {
  return new Date().toISOString();
}

function clampTemp(v) {
  const n = Number(v);
  if (!Number.isFinite(n)) return DEFAULT_TEMP;
  return Math.max(0, Math.min(2, n));
}

function sanitizeError(msg, apiKey) {
  let out = String(msg || "").slice(0, 320);
  if (apiKey) out = out.replaceAll(apiKey, "[REDACTED]");
  return out;
}

function autoGrow(el) {
  if (!el || el.tagName !== "TEXTAREA") return;
  el.style.height = "auto";
  if (el.dataset.autogrow === "composer") {
    const next = Math.min(150, Math.max(50, el.scrollHeight));
    el.style.height = `${next}px`;
    el.style.overflowY = el.scrollHeight > 150 ? "auto" : "hidden";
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

export function initCharAIModule({ openPlecoQuery, playAudio, openInReader, getDefaultUserName } = {}) {
  const root = document.getElementById("pwa-charai-root");
  if (!root) return null;

  let profile = loadLocalProfile();
  let availableModels = [...PRESET_MODELS];
  let personas = [];
  let threads = [];
  let activeThreadID = "";
  let activeMessages = [];
  let editingMsgIdx = -1;
  let initialized = false;
  let streaming = false;
  let summarizing = false;
  let streamAbort = null;
  let activeModal = ""; // "" | "new" | "personas" | "memory" | "context" | "options"
  let activePop = ""; // "" | "level"
  let editingPersonaID = "";
  let lastPWAPersonaSnapshot = null;
  let showPWACopyBar = false;
  let showPWAExpandBox = false;
  let bannerText = "";
  let bannerErr = false;
  let escBound = false;

  function defaultUserName() {
    return (typeof getDefaultUserName === "function" ? getDefaultUserName() : "") || "Usuário";
  }

  function activeThread() {
    return threads.find((t) => t.id === activeThreadID) || null;
  }

  function activePersona(th) {
    const pid = th?.persona_id || personas[0]?.id || "";
    return personas.find((p) => p.id === pid) || personas[0] || null;
  }

  function threadLevel(th) {
    if (!th) return profile.default_mandarin_level;
    if (th.mandarin_level !== undefined && th.mandarin_level !== null) return clampLevel(th.mandarin_level);
    return th.prompt_mode === "zh_pref" ? 4 : DEFAULT_LEVEL;
  }

  function threadMemory(th) {
    return clampMemory(th?.memory_limit || profile.default_memory_limit);
  }

  function closeOverlays() {
    if (!activeModal && !activePop) return;
    activeModal = "";
    activePop = "";
    render();
  }

  function setBanner(text, isErr = false) {
    bannerText = text || "";
    bannerErr = Boolean(isErr);
    const el = root.querySelector("#pwa-charai-banner");
    if (!el) return;
    if (!bannerText) {
      el.classList.add("hidden");
      el.textContent = "";
      return;
    }
    el.classList.remove("hidden");
    el.className = bannerErr ? "msg-err" : "msg-ok";
    el.style.marginTop = "8px";
    el.textContent = bannerText;
  }

  function makeStarterPersona(existingID, createdAt) {
    const now = nowISO();
    return {
      id: existingID || makeUUID(),
      user_name: defaultUserName(),
      name: "Mei",
      description: "Amiga de cafeteria em Xangai para conversar no dia a dia.",
      scenario: "Fim de tarde em uma cafeteria tranquila em Xangai, com chuva fina na janela e duas xícaras quentes na mesa.",
      characteristics: "Tenho 24 anos, sou barista, curiosa, acolhedora e bem-humorada. Gosto de música, jogos, viagens e conversas leves sobre o dia a dia.",
      speech_style: "Falo de forma natural e próxima, soltando expressões e frases curtas em Mandarim direto na fala sem traduzir.",
      limitations: "Não ajo como professora rígida, não corrijo nem traduzo minhas próprias frases em chinês e nunca saio do personagem.",
      first_message: "(eu apoio os cotovelos no balcão enquanto preparo dois cafés) Oi! Que bom que você apareceu. 你今天怎么样？ Como foi seu dia hoje?",
      system_persona: "",
      temperature: DEFAULT_TEMP,
      created_at: createdAt || now,
      updated_at: now,
      deleted_at: "",
    };
  }

  async function ensureStarterPersona() {
    const all = await idbGetAll("charai_personas");
    const legacy = all.find((p) => !p.deleted_at && p.name === "Mei · Cafeteria em Xangai" && !p.scenario);
    if (legacy) {
      const upgraded = makeStarterPersona(legacy.id, legacy.created_at);
      await idbPut("charai_personas", upgraded);
      return all.map((p) => (p.id === upgraded.id ? upgraded : p));
    }
    if (all.length > 0) return all;
    const starter = makeStarterPersona();
    await idbPut("charai_personas", starter);
    return [starter];
  }

  async function ensureReady() {
    profile = loadLocalProfile();
    if (!initialized) {
      initialized = true;
      await reloadData();
    }
  }

  async function reloadData() {
    const [allP, allT] = await Promise.all([
      ensureStarterPersona(),
      idbGetAll("charai_threads"),
    ]);
    personas = allP
      .filter((p) => !p.deleted_at)
      .sort((a, b) => String(b.updated_at || "").localeCompare(String(a.updated_at || "")));
    threads = allT
      .filter((t) => !t.deleted_at)
      .sort((a, b) => String(b.updated_at || "").localeCompare(String(a.updated_at || "")));

    if (activeThreadID && !threads.some((t) => t.id === activeThreadID)) activeThreadID = "";
    if (!activeThreadID && threads.length > 0) activeThreadID = threads[0].id;
    await loadMessages(activeThreadID);
  }

  async function loadMessages(threadID) {
    editingMsgIdx = -1;
    if (!threadID) {
      activeMessages = [];
      return;
    }
    const rows = await idbGetAllByIndex("charai_messages", "by_thread", threadID);
    activeMessages = rows
      .filter((m) => !m.deleted_at)
      .sort((a, b) => String(a.created_at || "").localeCompare(String(b.created_at || "")));
  }

  function renderMessagesOnly(scrollBottom) {
    const listEl = root.querySelector("#pwa-charai-messages");
    if (!listEl) return;
    if (activeMessages.length === 0) {
      listEl.innerHTML = `
        <div style="text-align:center; padding:18px 10px; color:var(--muted); font-size:12.5px;">
          Toque direto em qualquer trecho em <strong>汉字</strong> para abrir no Pleco, ou use <code>📌</code>, <code>✎</code>, <code>🔄</code> e <code>📖</code> em cada balão.
        </div>`;
      return;
    }
    let lastAssistantIdx = -1;
    for (let i = activeMessages.length - 1; i >= 0; i--) {
      if (activeMessages[i].role === "assistant") {
        lastAssistantIdx = i;
        break;
      }
    }
    listEl.innerHTML = activeMessages
      .map((m, idx) => {
        const isUser = m.role === "user";
        const cjk = extractCJK(m.content);
        const isLastA = idx === lastAssistantIdx;
        if (editingMsgIdx === idx) {
          return `
            <div class="pwa-charai-msg ${isUser ? "is-user" : "is-assistant"}${m.is_pinned ? " is-pinned" : ""}" data-pmsg-idx="${idx}">
              <textarea class="input pwa-charai-autogrow" data-autogrow="1" data-pedit-ta="${idx}" rows="3">${escapeHTML(m.content || "")}</textarea>
              <div style="font-size:11px; color:var(--muted); margin-top:4px;">
                ${isUser ? "Mensagens abaixo serão descartadas e a resposta será refeita." : "Edita apenas este balão."}
              </div>
              <div class="pwa-charai-msg-actions">
                <button type="button" class="btn btn-primary btn-sm" data-pact="save-edit" data-pmsg-idx="${idx}">${isUser ? "Salvar e continuar" : "Salvar"}</button>
                <button type="button" class="btn btn-ghost btn-sm" data-pact="cancel-edit" data-pmsg-idx="${idx}">Cancelar</button>
              </div>
            </div>`;
        }
        return `
          <div class="pwa-charai-msg ${isUser ? "is-user" : "is-assistant"}${m.is_pinned ? " is-pinned" : ""}" data-pmsg-idx="${idx}">
            ${m.is_pinned ? `<div class="pwa-charai-pin-badge">📌 Fixada</div>` : ""}
            <div class="pwa-charai-msg-body" data-pleco-source>${m.content ? renderBubbleContent(m.content) : (m._streaming ? "…" : "")}</div>
            <div class="pwa-charai-msg-actions">
              ${!isUser && m.model ? `<span class="pwa-charai-model">${escapeHTML(m.model)}</span>` : ""}
              <button type="button" class="pwa-charai-act${m.is_pinned ? " is-active" : ""}" data-pact="pin" data-pmsg-idx="${idx}">${m.is_pinned ? "📌 Fixada" : "📌"}</button>
              ${!streaming ? `<button type="button" class="pwa-charai-act" data-pact="edit" data-pmsg-idx="${idx}">✎</button>` : ""}
              ${isLastA && !streaming ? `<button type="button" class="pwa-charai-act" data-pact="regen" data-pmsg-idx="${idx}">🔄</button>` : ""}
              <button type="button" class="pwa-charai-act" data-pact="copy" data-pmsg-idx="${idx}">📋</button>
              <button type="button" class="pwa-charai-act" data-pact="pleco" data-pmsg-idx="${idx}">🔍</button>
              ${cjk ? `<button type="button" class="pwa-charai-act" data-pact="reader" data-pmsg-idx="${idx}">📖</button>` : ""}
              ${cjk ? `<button type="button" class="pwa-charai-act" data-pact="speak" data-pmsg-idx="${idx}">🔊</button>` : ""}
            </div>
          </div>`;
      })
      .join("");
    autoGrowAll(listEl);
    if (scrollBottom) listEl.scrollTop = listEl.scrollHeight;
  }

  function renderActiveModal(th, isConfigured, keyHint, defUser) {
    if (activeModal === "new") {
      return `
        <div id="pwa-charai-modal-backdrop" class="pwa-charai-modal-backdrop"></div>
        <div class="pwa-charai-modal" role="dialog" aria-modal="true" aria-label="Nova Conversa">
          <div class="pwa-charai-modal-head">
            <div>
              <h3 class="card-title" style="margin:0;">＋ Nova Conversa</h3>
              <small style="color:var(--muted);">Escolha um character ou crie uma nova persona.</small>
            </div>
            <button id="pwa-charai-modal-close" type="button" class="btn btn-ghost btn-sm">✕</button>
          </div>
          <div class="pwa-charai-modal-body">
            ${personas.map((x) => `
              <button type="button" class="pwa-charai-picker-card" data-ppick="${escapeHTML(x.id)}">
                <div style="display:flex; justify-content:space-between; gap:6px; align-items:center;">
                  <strong>${escapeHTML(x.name)}</strong>
                  <span class="badge">temp ${Number(x.temperature ?? DEFAULT_TEMP).toFixed(2)}</span>
                </div>
                <small>${escapeHTML((x.scenario || x.characteristics || x.description || "").slice(0, 120))}</small>
              </button>
            `).join("")}
          </div>
          <div class="pwa-charai-modal-foot">
            <button id="pwa-new-create-persona" type="button" class="btn btn-primary btn-sm">＋ Criar nova persona</button>
            <button id="pwa-charai-modal-cancel" type="button" class="btn btn-ghost btn-sm">Fechar</button>
          </div>
        </div>`;
    }

    if (activeModal === "options") {
      return `
        <div id="pwa-charai-modal-backdrop" class="pwa-charai-modal-backdrop"></div>
        <div class="pwa-charai-modal" role="dialog" aria-modal="true" aria-label="Opções do Char AI">
          <div class="pwa-charai-modal-head">
            <div>
              <h3 class="card-title" style="margin:0;">⚙️ Opções do Char AI</h3>
              <small style="color:var(--muted);">Salvo apenas neste aparelho (<code>localStorage</code>).</small>
            </div>
            <button id="pwa-charai-modal-close" type="button" class="btn btn-ghost btn-sm">✕</button>
          </div>
          <form id="pwa-charai-cfg-form" class="pwa-charai-modal-form">
            <div class="pwa-charai-modal-body">
              <div class="field">
                <label for="pwa-ca-url">Base URL (OpenAI-compatible)</label>
                <input id="pwa-ca-url" class="input" type="url" data-no-ime="1" value="${escapeHTML(profile.base_url)}" placeholder="${DEFAULT_BASE_URL}" />
              </div>
              <div class="field">
                <label for="pwa-ca-key">API Key ${isConfigured ? `(em branco mantém ${escapeHTML(keyHint)})` : ""}</label>
                <input id="pwa-ca-key" class="input" type="password" autocomplete="new-password" data-no-ime="1" value="" placeholder="${isConfigured ? `Configurada (${escapeHTML(keyHint)})` : "Cole sua chave Venice / OpenRouter / Groq..."}" />
              </div>
              <div class="field">
                <label for="pwa-ca-model">Modelo padrão</label>
                <div style="display:flex; gap:6px;">
                  <input id="pwa-ca-model" class="input" style="flex:1;" type="text" data-no-ime="1" list="pwa-ca-models-list" value="${escapeHTML(profile.model)}" placeholder="${DEFAULT_MODEL}" />
                  <button id="pwa-ca-fetch-models" type="button" class="btn btn-ghost btn-sm">↻ Buscar</button>
                </div>
                <datalist id="pwa-ca-models-list">
                  ${availableModels.map((m) => `<option value="${escapeHTML(m)}"></option>`).join("")}
                </datalist>
                <div class="pwa-charai-preset-row">
                  ${PRESET_MODELS.map((m) => `<button type="button" class="pwa-charai-preset-chip" data-ppreset="${escapeHTML(m)}">${escapeHTML(m)}</button>`).join("")}
                </div>
              </div>
              <div class="pwa-charai-modal-row2">
                <div class="field">
                  <label for="pwa-ca-level">Nível padrão</label>
                  <select id="pwa-ca-level" class="input">
                    ${LEVEL_META.map((l) => `<option value="${l.v}" ${profile.default_mandarin_level === l.v ? "selected" : ""}>${escapeHTML(l.title)}</option>`).join("")}
                  </select>
                </div>
                <div class="field">
                  <label for="pwa-ca-mem">Memória (4–60)</label>
                  <input id="pwa-ca-mem" class="input" type="number" min="4" max="60" value="${profile.default_memory_limit}" />
                </div>
              </div>
            </div>
            <div class="pwa-charai-modal-foot">
              <button type="submit" class="btn btn-primary btn-sm">Salvar Local</button>
              <button id="pwa-charai-modal-cancel" type="button" class="btn btn-ghost btn-sm">Fechar</button>
              ${isConfigured ? `<button id="pwa-ca-clear-key" type="button" class="btn btn-ghost btn-sm" style="margin-left:auto; color:#fda4af;">Remover Chave</button>` : ""}
            </div>
          </form>
        </div>`;
    }

    if (activeModal === "memory") {
      const memLim = threadMemory(th);
      const pinnedCnt = activeMessages.filter((m) => m.is_pinned).length;
      return `
        <div id="pwa-charai-modal-backdrop" class="pwa-charai-modal-backdrop"></div>
        <div class="pwa-charai-modal" role="dialog" aria-modal="true" aria-label="Memória da IA">
          <div class="pwa-charai-modal-head">
            <div>
              <h3 class="card-title" style="margin:0;">🧠 Memória da IA</h3>
              <small style="color:var(--muted);">Separado de 📝 Contexto (que você mesmo adiciona).</small>
            </div>
            <button id="pwa-charai-modal-close" type="button" class="btn btn-ghost btn-sm">✕</button>
          </div>
          <form id="pwa-charai-mem-form" class="pwa-charai-modal-form">
            <div class="pwa-charai-modal-body">
              <div style="font-size:12px; color:var(--muted);">
                Enviando últimas ${memLim} mensagens + ${pinnedCnt} fixada${pinnedCnt === 1 ? "" : "s"} (${activeMessages.length} no total).
              </div>
              <div class="field">
                <label for="pwa-ca-mem-inp">Limite de mensagens recentes na janela (4–60)</label>
                <input id="pwa-ca-mem-inp" class="input" type="number" min="4" max="60" value="${memLim}" style="max-width:130px;" />
              </div>
              <label class="pwa-charai-mem-check">
                <input id="pwa-ca-mem-auto" type="checkbox" ${th?.auto_summarize ? "checked" : ""} />
                <span>
                  <strong>Auto-resumir após passar da janela</strong>
                  <small>Desligado por padrão para evitar gasto extra. Quando ligado, atualiza a cada 10 novas mensagens.</small>
                </span>
              </label>
              <div class="field">
                <div style="display:flex; justify-content:space-between; align-items:center; gap:6px; flex-wrap:wrap; margin-bottom:4px;">
                  <label for="pwa-ca-mem-sum" style="margin:0;">Memória resumida pela IA (editável)</label>
                  <button id="pwa-ca-summarize-btn" type="button" class="btn btn-blue btn-sm" ${summarizing || !th || activeMessages.length === 0 ? "disabled" : ""}>${summarizing ? "⏳ Resumindo..." : "✨ Atualizar resumo agora"}</button>
                </div>
                <textarea id="pwa-ca-mem-sum" class="input pwa-charai-autogrow" rows="4" data-autogrow="1" placeholder="Toque em '✨ Atualizar resumo agora' ou escreva fatos que a IA deve lembrar...">${escapeHTML(th?.memory_summary || "")}</textarea>
              </div>
            </div>
            <div class="pwa-charai-modal-foot">
              <button type="submit" class="btn btn-primary btn-sm">Salvar Memória</button>
              <button id="pwa-charai-modal-cancel" type="button" class="btn btn-ghost btn-sm">Fechar</button>
            </div>
          </form>
        </div>`;
    }

    if (activeModal === "context") {
      return `
        <div id="pwa-charai-modal-backdrop" class="pwa-charai-modal-backdrop"></div>
        <div class="pwa-charai-modal" role="dialog" aria-modal="true" aria-label="Contexto atual da conversa">
          <div class="pwa-charai-modal-head">
            <div>
              <h3 class="card-title" style="margin:0;">📝 Contexto atual da conversa</h3>
              <small style="color:var(--muted);">Salvo apenas nesta conversa, separado da persona.</small>
            </div>
            <button id="pwa-charai-modal-close" type="button" class="btn btn-ghost btn-sm">✕</button>
          </div>
          <form id="pwa-charai-ctx-form" class="pwa-charai-modal-form">
            <div class="pwa-charai-modal-body">
              <div class="field">
                <div style="display:flex; justify-content:space-between; align-items:center; gap:6px; flex-wrap:wrap; margin-bottom:4px;">
                  <label for="pwa-ca-scene-ctx" style="margin:0;">O que está acontecendo agora?</label>
                  <button id="pwa-ca-ctx-expand" type="button" class="btn btn-blue btn-sm">✨ Expandir c/ Venice</button>
                </div>
                <textarea id="pwa-ca-scene-ctx" class="input pwa-charai-autogrow" rows="4" data-autogrow="1" placeholder="O que mudou ou está acontecendo agora...">${escapeHTML(th?.scene_context || "")}</textarea>
                <div id="pwa-ca-ctx-expand-status" class="charai-expand-status" role="status"></div>
              </div>
            </div>
            <div class="pwa-charai-modal-foot">
              <button type="submit" class="btn btn-primary btn-sm">Salvar contexto</button>
              <button id="pwa-charai-modal-cancel" type="button" class="btn btn-ghost btn-sm">Fechar</button>
            </div>
          </form>
        </div>`;
    }

    if (activeModal === "personas") {
      const editingPersona = editingPersonaID ? personas.find((x) => x.id === editingPersonaID) : null;
      return `
        <div id="pwa-charai-modal-backdrop" class="pwa-charai-modal-backdrop"></div>
        <div class="pwa-charai-modal" role="dialog" aria-modal="true" aria-label="Characters">
          <div class="pwa-charai-modal-head">
            <div>
              <h3 class="card-title" style="margin:0;">${editingPersona ? `🎭 Editar · ${escapeHTML(editingPersona.name)}` : "🎭 Nova Persona"}</h3>
              <small style="color:var(--muted);">Os campos crescem conforme você digita.</small>
            </div>
            <button id="pwa-charai-modal-close" type="button" class="btn btn-ghost btn-sm">✕</button>
          </div>
          <div style="display:flex; gap:5px; flex-wrap:wrap; padding:8px 14px; border-bottom:1px solid var(--border); background:rgba(15,23,42,0.45);">
            <select id="pwa-cp-switcher" class="input" style="flex:1; min-width:130px; padding:6px 8px; font-size:12.5px;">
              <option value="" ${!editingPersonaID ? "selected" : ""}>✨ Nova persona (em branco)</option>
              ${personas.map((x) => `<option value="${escapeHTML(x.id)}" ${x.id === editingPersonaID ? "selected" : ""}>${escapeHTML(x.name)}</option>`).join("")}
            </select>
            ${personas.length ? `<button id="pwa-cp-toggle-copy" type="button" class="btn btn-ghost btn-sm ${showPWACopyBar ? "btn-blue" : ""}">📋</button>` : ""}
            <button id="pwa-cp-toggle-exp" type="button" class="btn btn-ghost btn-sm ${showPWAExpandBox ? "btn-blue" : ""}">✨</button>
            <button id="pwa-cp-new" type="button" class="btn btn-blue btn-sm">＋ Nova</button>
          </div>
          ${personas.length && showPWACopyBar ? `
            <div id="pwa-cp-copy-bar" class="pwa-charai-copy-bar">
              <span style="font-size:11px; color:var(--muted); font-weight:700;">📋 Copiar:</span>
              <select id="pwa-cp-copy-src" class="input" style="max-width:140px; padding:3px 6px; font-size:11.5px;">
                ${personas.map((x) => `<option value="${escapeHTML(x.id)}">${escapeHTML(x.name)}</option>`).join("")}
              </select>
              <button type="button" class="btn btn-ghost btn-sm" data-pwa-copy="all">Tudo</button>
              <button type="button" class="btn btn-ghost btn-sm" data-pwa-copy="scenario">Cenário</button>
              <button type="button" class="btn btn-ghost btn-sm" data-pwa-copy="personality">Persona</button>
              <button type="button" class="btn btn-ghost btn-sm" data-pwa-copy="limitations">Limites</button>
              <button type="button" class="btn btn-ghost btn-sm" data-pwa-copy="first_message">1ª Fala</button>
              <span id="pwa-cp-copy-fb" style="font-size:11px; color:#86efac;"></span>
            </div>` : ""}
          <form id="pwa-charai-persona-form" class="pwa-charai-modal-form">
            <div class="pwa-charai-modal-body">
              ${showPWAExpandBox ? `
              <div class="pwa-charai-expand-box">
                <strong style="font-size:12px; color:#bfdbfe; display:block; margin-bottom:5px;">✨ Complexificar / Criar com Venice</strong>
                <input id="pwa-cp-exp-instr" class="input" type="text" placeholder="Direção opcional (ex.: mais misterioso, mais fofo)..." style="margin-bottom:6px; font-size:12px;" />
                <div style="display:flex; gap:6px; flex-wrap:wrap;">
                  <select id="pwa-cp-exp-target" class="input" style="flex:1; min-width:120px; font-size:12px;">
                    <option value="all">Ficha inteira</option>
                    <option value="scenario">Só Cenário</option>
                    <option value="characteristics">Só Características</option>
                    <option value="speech_style">Só Forma de falar</option>
                    <option value="limitations">Só Limitações</option>
                    <option value="first_message">Só 1ª Fala</option>
                  </select>
                  <button id="pwa-cp-exp-btn" type="button" class="btn btn-blue btn-sm">✨ Complexificar</button>
                  <button id="pwa-cp-exp-undo" type="button" class="btn btn-ghost btn-sm ${lastPWAPersonaSnapshot ? "" : "hidden"}">↩</button>
                </div>
                <div id="pwa-cp-exp-status" class="charai-expand-status" role="status"></div>
              </div>` : ""}
              <div class="field">
                <label for="pwa-cp-user">Seu nome (usuário)</label>
                <input id="pwa-cp-user" class="input" type="text" value="${escapeHTML(editingPersona ? (editingPersona.user_name || defUser) : defUser)}" placeholder="${escapeHTML(defUser)}" />
              </div>
              <div class="pwa-charai-modal-row2">
                <div class="field">
                  <label for="pwa-cp-name">Nome da Char AI</label>
                  <input id="pwa-cp-name" class="input" type="text" required value="${escapeHTML(editingPersona?.name || "")}" placeholder="Ex.: Mei ou Leon Kennedy" />
                </div>
                <div class="field">
                  <label for="pwa-cp-temp">Temp (0–2)</label>
                  <input id="pwa-cp-temp" class="input" type="number" step="0.05" min="0" max="2" value="${escapeHTML(String(Number(editingPersona?.temperature ?? DEFAULT_TEMP)))}" />
                </div>
              </div>
              <div class="field">
                <label for="pwa-cp-scenario">Cenário</label>
                <textarea id="pwa-cp-scenario" class="input pwa-charai-autogrow" rows="2" data-autogrow="1">${escapeHTML(editingPersona?.scenario || "")}</textarea>
              </div>
              <div class="field">
                <label for="pwa-cp-char">Características da personagem</label>
                <textarea id="pwa-cp-char" class="input pwa-charai-autogrow" rows="3" data-autogrow="1">${escapeHTML(editingPersona?.characteristics || editingPersona?.system_persona || "")}</textarea>
              </div>
              <div class="field">
                <label for="pwa-cp-speech">Formas de falar (opcional)</label>
                <textarea id="pwa-cp-speech" class="input pwa-charai-autogrow" rows="2" data-autogrow="1">${escapeHTML(editingPersona?.speech_style || "")}</textarea>
              </div>
              <div class="field">
                <label for="pwa-cp-limits">Limitações (opcional)</label>
                <textarea id="pwa-cp-limits" class="input pwa-charai-autogrow" rows="2" data-autogrow="1">${escapeHTML(editingPersona?.limitations || "")}</textarea>
              </div>
              <div class="field">
                <label for="pwa-cp-first">Primeira fala (opcional)</label>
                <textarea id="pwa-cp-first" class="input pwa-charai-autogrow" rows="2" data-autogrow="1">${escapeHTML(editingPersona?.first_message || "")}</textarea>
              </div>
            </div>
            <div class="pwa-charai-modal-foot">
              <button type="submit" class="btn btn-primary btn-sm">Salvar Persona</button>
              <button id="pwa-charai-modal-cancel" type="button" class="btn btn-ghost btn-sm">Cancelar</button>
              ${editingPersona ? `<button id="pwa-cp-del" type="button" class="btn btn-ghost btn-sm" style="margin-left:auto; color:#fda4af;">Excluir</button>` : ""}
            </div>
          </form>
        </div>`;
    }

    return "";
  }

  function render() {
    const th = activeThread();
    const p = activePersona(th);
    const lvl = threadLevel(th);
    const memLim = threadMemory(th);
    const pinnedCnt = activeMessages.filter((m) => m.is_pinned).length;
    const inWin = Math.min(activeMessages.length, memLim);
    const isConfigured = Boolean(profile.api_key && profile.base_url && profile.model);
    const keyHint = maskAPIKey(profile.api_key);
    const defUser = defaultUserName();
    const modelList = Array.from(new Set([profile.model, ...PRESET_MODELS, ...availableModels].filter(Boolean)));

    root.innerHTML = `
      <div class="card pwa-charai-card">
        <div style="display:flex; justify-content:space-between; align-items:center; gap:6px; flex-wrap:wrap;">
          <div>
            <h2 class="card-title" style="margin:0;">💬 ${escapeHTML(p?.name || "Char AI")}</h2>
            <small style="color:var(--muted);">Local · Roleplay livre</small>
          </div>
          <div style="display:flex; gap:5px; align-items:center; flex-wrap:wrap;">
            <button id="pwa-charai-cfg-toggle" type="button" class="badge" style="cursor:pointer; background:var(--surface-2); color:${isConfigured ? "#86efac" : "#fda4af"}; border-color:${isConfigured ? "rgba(34,197,94,0.45)" : "rgba(244,63,94,0.45)"};">
              ${isConfigured ? `API ${escapeHTML(keyHint)}` : "⚠ Chave"}
            </button>
            <button id="pwa-charai-new-btn" type="button" class="btn btn-primary btn-sm">＋ Nova</button>
          </div>
        </div>

        <div class="pwa-charai-toolbar">
          <select id="pwa-charai-thread-sel" class="input" style="flex:1; min-width:110px; padding:6px 8px; font-size:12.5px;">
            ${threads.length === 0
              ? `<option value="">Nova conversa</option>`
              : threads.map((t) => `<option value="${escapeHTML(t.id)}" ${t.id === activeThreadID ? "selected" : ""}>${escapeHTML(t.title || "Nova conversa")} (Nv.${threadLevel(t)})</option>`).join("")}
          </select>
          ${th ? `<button id="pwa-charai-del-thread" type="button" class="btn btn-ghost btn-sm" title="Excluir conversa">🗑</button>` : ""}
          <button id="pwa-charai-persona-edit" type="button" class="btn btn-ghost btn-sm" title="Characters / Personas">🎭</button>
        </div>

        <div class="pwa-charai-toolbar" style="flex-wrap:wrap; margin-top:4px;">
          <div class="pwa-charai-pop-wrap">
            <button id="pwa-ca-level-btn" type="button" class="btn btn-ghost btn-sm">汉字 Nv.${lvl} ▾</button>
            ${activePop === "level" ? `
              <div class="pwa-charai-popover">
                ${LEVEL_META.map((l) => `
                  <button type="button" class="pwa-charai-pop-opt ${l.v === lvl ? "active" : ""}" data-pset-level="${l.v}">
                    <strong>${escapeHTML(l.title)}</strong>
                    <small>${escapeHTML(l.desc)}</small>
                  </button>`).join("")}
              </div>` : ""}
          </div>

          <button id="pwa-ca-mem-btn" type="button" class="btn btn-ghost btn-sm">🧠 ${inWin}/${memLim}${pinnedCnt ? `+${pinnedCnt}📌` : ""}${th?.memory_summary?.trim() ? " ✨" : ""}</button>

          <button id="pwa-charai-ctx-toggle" type="button" class="btn btn-ghost btn-sm">${th?.scene_context ? "📝 Contexto•" : "📝 Contexto"}</button>

          <select id="pwa-ca-model-quick" class="input" style="max-width:140px; padding:4px 6px; font-size:11.5px;">
            <option value="">Padrão</option>
            ${modelList.slice(0, 30).map((m) => `<option value="${escapeHTML(m)}" ${th?.model_override === m ? "selected" : ""}>${escapeHTML(m)}</option>`).join("")}
          </select>
        </div>

        <div id="pwa-charai-banner" class="${bannerText ? (bannerErr ? "msg-err" : "msg-ok") : "hidden"}" style="margin-top:8px;">${escapeHTML(bannerText)}</div>

        <div id="pwa-charai-messages" class="pwa-charai-messages"></div>

        <form id="pwa-charai-composer" class="pwa-charai-composer">
          <textarea id="pwa-charai-input" class="input pwa-charai-autogrow" rows="2" data-autogrow="composer" placeholder="Escreva em PT, Mandarim ou Pinyin (Alt+Z p/ IME)…"></textarea>
          <div style="display:flex; justify-content:flex-end; gap:6px;">
            <button id="pwa-charai-stop" type="button" class="btn btn-ghost btn-sm ${streaming ? "" : "hidden"}">⏹ Parar</button>
            <button id="pwa-charai-send" type="submit" class="btn btn-primary btn-sm" ${streaming ? "disabled" : ""}>Enviar ➤</button>
          </div>
        </form>
      </div>
      ${renderActiveModal(th, isConfigured, keyHint, defUser)}
    `;

    renderMessagesOnly(true);
    autoGrowAll(root);
    requestAnimationFrame(() => autoGrowAll(root));
    bindEvents();
    window.dispatchEvent(new CustomEvent("mlab:pwa-dom-updated"));
  }

  async function createThreadWithPersona(personaId) {
    const now = nowISO();
    const p = personas.find((x) => x.id === personaId) || personas[0] || null;
    const th = {
      id: makeUUID(),
      persona_id: p?.id || "",
      title: "Nova conversa",
      prompt_mode: profile.default_mandarin_level >= 4 ? "zh_pref" : "pt_pref",
      mandarin_level: profile.default_mandarin_level,
      memory_limit: profile.default_memory_limit,
      model_override: "",
      scene_context: "",
      created_at: now,
      updated_at: now,
      deleted_at: "",
    };
    await idbPut("charai_threads", th);
    threads.unshift(th);
    activeThreadID = th.id;
    activeMessages = [];

    const firstMsg = String(p?.first_message || "").trim();
    if (firstMsg) {
      const m = {
        id: makeUUID(),
        thread_id: th.id,
        role: "assistant",
        content: firstMsg,
        model: "",
        meta_json: JSON.stringify({ source: "first_message" }),
        is_pinned: false,
        created_at: now,
        updated_at: now,
        deleted_at: "",
      };
      await idbPut("charai_messages", m);
      activeMessages.push(m);
    }
    activeModal = "";
    activePop = "";
    bannerText = "";
    render();
    return th;
  }

  async function streamReply(th) {
    const p = activePersona(th);
    const lvl = threadLevel(th);
    const memLim = threadMemory(th);
    const model = th.model_override || profile.model;
    const temperature = clampTemp(p?.temperature ?? DEFAULT_TEMP);
    const metaJSON = JSON.stringify({ mandarin_level: lvl, memory_limit: memLim, persona_id: p?.id || "", temperature, model });

    const draft = {
      id: makeUUID(),
      thread_id: th.id,
      role: "assistant",
      content: "",
      model,
      meta_json: metaJSON,
      is_pinned: false,
      created_at: nowISO(),
      updated_at: nowISO(),
      deleted_at: "",
      _streaming: true,
    };
    const historySnapshot = activeMessages.slice();
    activeMessages.push(draft);
    const draftIdx = activeMessages.length - 1;

    streaming = true;
    streamAbort = new AbortController();
    setBanner("", false);
    root.querySelector("#pwa-charai-stop")?.classList.remove("hidden");
    const sendBtn = root.querySelector("#pwa-charai-send");
    if (sendBtn) sendBtn.disabled = true;
    renderMessagesOnly(true);

    try {
      const llmMessages = buildMessagesWithPins(lvl, p, th.memory_summary, th.scene_context, defaultUserName(), historySnapshot, memLim);
      const resp = await fetch(resolveEndpoint(profile.base_url, "/chat/completions"), {
        method: "POST",
        headers: {
          Authorization: `Bearer ${profile.api_key}`,
          "Content-Type": "application/json",
          Accept: "text/event-stream",
        },
        body: JSON.stringify({
          model,
          temperature,
          stream: true,
          messages: llmMessages,
        }),
        signal: streamAbort.signal,
      });

      if (!resp.ok) {
        const errBody = await resp.text().catch(() => "");
        throw new Error(`HTTP ${resp.status}: ${sanitizeError(errBody, profile.api_key)}`);
      }
      if (!resp.body) throw new Error("Stream SSE não suportado neste navegador.");

      const reader = resp.body.getReader();
      const decoder = new TextDecoder();
      let buf = "";

      const processLine = (line) => {
        const trimmed = line.trim();
        if (!trimmed || trimmed.startsWith(":") || !trimmed.startsWith("data:")) return;
        const data = trimmed.slice(5).trim();
        if (data === "[DONE]") return;
        let chunk;
        try { chunk = JSON.parse(data); } catch { return; }
        if (chunk.model) draft.model = chunk.model;
        const delta = chunk.choices?.[0]?.delta?.content || chunk.choices?.[0]?.message?.content || "";
        if (!delta) return;
        draft.content += delta;
        const bodyNode = root.querySelector(`[data-pmsg-idx="${draftIdx}"] .pwa-charai-msg-body`);
        const listEl = root.querySelector("#pwa-charai-messages");
        if (bodyNode) {
          bodyNode.innerHTML = renderBubbleContent(draft.content);
          if (listEl) listEl.scrollTop = listEl.scrollHeight;
        }
      };

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true }).replaceAll("\r\n", "\n");
        const lines = buf.split("\n");
        buf = lines.pop() || "";
        for (const l of lines) processLine(l);
      }
      if (buf.trim()) processLine(buf);
    } catch (err) {
      if (err.name === "AbortError") setBanner("Geração interrompida.", false);
      else setBanner(sanitizeError(err.message, profile.api_key), true);
    } finally {
      draft._streaming = false;
      streaming = false;
      streamAbort = null;
      if (draft.content.trim()) {
        const toSave = { ...draft, updated_at: nowISO() };
        delete toSave._streaming;
        await idbPut("charai_messages", toSave);
        activeMessages[draftIdx] = toSave;
        th.updated_at = nowISO();
        await idbPut("charai_threads", th);
      } else {
        activeMessages.pop();
      }
      root.querySelector("#pwa-charai-stop")?.classList.add("hidden");
      const btn = root.querySelector("#pwa-charai-send");
      if (btn) btn.disabled = false;
      renderMessagesOnly(true);
      if (
        draft.content.trim() &&
        th?.auto_summarize &&
        activeMessages.length > memLim &&
        activeMessages.length - (th.summarized_msg_count || 0) >= 10
      ) {
        summarizeThread(th, true);
      }
    }
  }

  async function summarizeThread(th, isAuto) {
    if (!th || summarizing || activeMessages.length === 0) return;
    if (!profile.api_key || !profile.base_url || !profile.model) {
      if (!isAuto) {
        activeModal = "options";
        bannerText = "Configure sua API Key antes de resumir a memória.";
        bannerErr = true;
        render();
      }
      return;
    }
    summarizing = true;
    const sumBtn = root.querySelector("#pwa-ca-summarize-btn");
    if (sumBtn) { sumBtn.disabled = true; sumBtn.textContent = "⏳ Resumindo..."; }
    try {
      const memLim = threadMemory(th);
      let targetMsgs = activeMessages;
      if (activeMessages.length > memLim) {
        const older = activeMessages.slice(0, activeMessages.length - memLim);
        targetMsgs = older.length < 4 ? activeMessages : older.slice(-40);
      }
      const model = th.model_override || profile.model;
      const resp = await fetch(resolveEndpoint(profile.base_url, "/chat/completions"), {
        method: "POST",
        headers: {
          Authorization: `Bearer ${profile.api_key}`,
          "Content-Type": "application/json",
          Accept: "application/json",
        },
        body: JSON.stringify({
          model,
          temperature: 0.3,
          stream: false,
          messages: buildSummaryMessages(th.memory_summary, targetMsgs),
        }),
      });
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok) throw new Error(sanitizeError(data?.error?.message || `HTTP ${resp.status}`, profile.api_key));
      const summary = String(data?.choices?.[0]?.message?.content || "").trim();
      if (!summary) throw new Error("Resposta vazia ao resumir memória.");
      th.memory_summary = summary;
      th.summarized_msg_count = activeMessages.length;
      th.updated_at = nowISO();
      await idbPut("charai_threads", th);
      bannerText = isAuto ? "✨ Memória atualizada automaticamente." : "✨ Resumo de memória atualizado!";
      bannerErr = false;
      render();
    } catch (err) {
      if (!isAuto) setBanner(sanitizeError(err.message, profile.api_key), true);
    } finally {
      summarizing = false;
      const b = root.querySelector("#pwa-ca-summarize-btn");
      if (b) { b.disabled = !activeThread() || activeMessages.length === 0; b.textContent = "✨ Atualizar resumo agora"; }
    }
  }

  async function sendMessage(text) {
    const clean = String(text || "").trim();
    if (!clean || streaming) return;
    if (!profile.api_key || !profile.base_url || !profile.model) {
      activeModal = "options";
      bannerText = "Configure sua API Key antes de enviar.";
      bannerErr = true;
      render();
      return;
    }
    let th = activeThread();
    if (!th) th = await createThreadWithPersona(personas[0]?.id || "");
    const now = nowISO();
    const userMsg = {
      id: makeUUID(),
      thread_id: th.id,
      role: "user",
      content: clean,
      model: "",
      meta_json: JSON.stringify({ mandarin_level: threadLevel(th), memory_limit: threadMemory(th) }),
      is_pinned: false,
      created_at: now,
      updated_at: now,
      deleted_at: "",
    };
    await idbPut("charai_messages", userMsg);
    if (!th.title || th.title === "Nova conversa") th.title = clean.replace(/\s+/g, " ").slice(0, 48);
    th.updated_at = now;
    await idbPut("charai_threads", th);
    activeMessages.push(userMsg);
    const inp = root.querySelector("#pwa-charai-input");
    if (inp) { inp.value = ""; autoGrow(inp); }
    await streamReply(th);
  }

  function bindEvents() {
    for (const ta of root.querySelectorAll("textarea[data-autogrow]")) {
      ta.addEventListener("input", () => autoGrow(ta));
    }

    root.querySelector("#pwa-charai-modal-backdrop")?.addEventListener("click", closeOverlays);
    root.querySelector("#pwa-charai-modal-close")?.addEventListener("click", closeOverlays);
    root.querySelector("#pwa-charai-modal-cancel")?.addEventListener("click", closeOverlays);

    root.querySelector("#pwa-charai-cfg-toggle")?.addEventListener("click", () => {
      activeModal = "options";
      activePop = "";
      render();
    });
    root.querySelector("#pwa-charai-new-btn")?.addEventListener("click", () => {
      activeModal = "new";
      activePop = "";
      render();
    });
    root.querySelector("#pwa-charai-persona-edit")?.addEventListener("click", () => {
      const p = activePersona(activeThread());
      editingPersonaID = p?.id || "";
      activeModal = "personas";
      activePop = "";
      render();
    });
    root.querySelector("#pwa-charai-ctx-toggle")?.addEventListener("click", () => {
      activeModal = "context";
      activePop = "";
      render();
    });

    root.querySelector("#pwa-ca-level-btn")?.addEventListener("click", () => {
      activePop = activePop === "level" ? "" : "level";
      render();
    });
    for (const opt of root.querySelectorAll("[data-pset-level]")) {
      opt.addEventListener("click", async () => {
        const lvl = clampLevel(opt.dataset.psetLevel);
        const th = activeThread();
        if (th) {
          th.mandarin_level = lvl;
          th.prompt_mode = lvl >= 4 ? "zh_pref" : "pt_pref";
          th.updated_at = nowISO();
          await idbPut("charai_threads", th);
        } else {
          profile = saveLocalProfile({ ...profile, default_mandarin_level: lvl });
        }
        activePop = "";
        render();
      });
    }

    root.querySelector("#pwa-ca-mem-btn")?.addEventListener("click", () => {
      activeModal = "memory";
      activePop = "";
      render();
    });
    root.querySelector("#pwa-ca-summarize-btn")?.addEventListener("click", () => {
      const th = activeThread();
      if (th) summarizeThread(th, false);
    });
    root.querySelector("#pwa-charai-mem-form")?.addEventListener("submit", async (e) => {
      e.preventDefault();
      const val = clampMemory(root.querySelector("#pwa-ca-mem-inp")?.value);
      const autoSum = Boolean(root.querySelector("#pwa-ca-mem-auto")?.checked);
      const sumText = root.querySelector("#pwa-ca-mem-sum")?.value || "";
      const th = activeThread();
      if (th) {
        th.memory_limit = val;
        th.auto_summarize = autoSum;
        th.memory_summary = sumText.trim();
        th.updated_at = nowISO();
        await idbPut("charai_threads", th);
      } else {
        profile = saveLocalProfile({ ...profile, default_memory_limit: val });
      }
      activeModal = "";
      bannerText = "Memória da conversa salva!";
      bannerErr = false;
      render();
    });

    root.querySelector("#pwa-ca-model-quick")?.addEventListener("change", async (e) => {
      const th = activeThread();
      if (!th) return;
      th.model_override = e.target.value;
      th.updated_at = nowISO();
      await idbPut("charai_threads", th);
      render();
    });

    // New thread modal picker
    for (const card of root.querySelectorAll("[data-ppick]")) {
      card.addEventListener("click", () => createThreadWithPersona(card.dataset.ppick));
    }
    root.querySelector("#pwa-new-create-persona")?.addEventListener("click", () => {
      editingPersonaID = "";
      activeModal = "personas";
      render();
    });

    // Options modal
    for (const chip of root.querySelectorAll("[data-ppreset]")) {
      chip.addEventListener("click", () => {
        const inp = root.querySelector("#pwa-ca-model");
        if (inp) inp.value = chip.dataset.ppreset;
      });
    }
    root.querySelector("#pwa-ca-fetch-models")?.addEventListener("click", async () => {
      const urlVal = root.querySelector("#pwa-ca-url")?.value.trim() || profile.base_url;
      const keyVal = root.querySelector("#pwa-ca-key")?.value.trim() || profile.api_key;
      if (!keyVal) {
        setBanner("Cole a API Key primeiro para buscar modelos.", true);
        return;
      }
      try {
        const resp = await fetch(resolveEndpoint(urlVal, "/models"), {
          headers: { Authorization: `Bearer ${keyVal}` },
        });
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
        const ids = Array.isArray(data?.data) ? data.data.map((x) => x.id).filter(Boolean) : [];
        if (ids.length > 0) {
          availableModels = ids;
          setBanner(`${ids.length} modelos carregados!`, false);
          render();
        }
      } catch (err) {
        setBanner("Falha ao buscar modelos: " + err.message, true);
      }
    });
    root.querySelector("#pwa-ca-clear-key")?.addEventListener("click", () => {
      if (!window.confirm("Remover a API Key deste aparelho?")) return;
      profile = saveLocalProfile({ ...profile, api_key: "" });
      activeModal = "";
      bannerText = "Chave removida deste aparelho.";
      bannerErr = false;
      render();
    });
    root.querySelector("#pwa-charai-cfg-form")?.addEventListener("submit", (e) => {
      e.preventDefault();
      const newKey = root.querySelector("#pwa-ca-key").value.trim();
      profile = saveLocalProfile({
        base_url: root.querySelector("#pwa-ca-url").value,
        model: root.querySelector("#pwa-ca-model").value,
        api_key: newKey || profile.api_key,
        default_mandarin_level: root.querySelector("#pwa-ca-level").value,
        default_memory_limit: root.querySelector("#pwa-ca-mem").value,
      });
      activeModal = "";
      bannerText = profile.api_key ? `Opções salvas (${maskAPIKey(profile.api_key)}).` : "Opções salvas (sem chave).";
      bannerErr = false;
      render();
    });

    // Context modal
    root.querySelector("#pwa-charai-ctx-form")?.addEventListener("submit", async (e) => {
      e.preventDefault();
      let th = activeThread();
      if (!th) th = await createThreadWithPersona(personas[0]?.id || "");
      th.scene_context = root.querySelector("#pwa-ca-scene-ctx")?.value.trim() || "";
      th.updated_at = nowISO();
      await idbPut("charai_threads", th);
      activeModal = "";
      bannerText = "Contexto salvo!";
      bannerErr = false;
      render();
    });

    // Personas modal
    async function callVeniceExpand(payload) {
      if (!profile.api_key || !profile.base_url || !profile.model) {
        throw new Error("Configure sua chave API em Char AI → Opções primeiro.");
      }
      if (!navigator.onLine) {
        throw new Error("Você precisa estar online para complexificar com a Venice.");
      }
      const target = payload.target || "all";
      const sysPrompt = `Você é roteirista especialista em roleplay em PT-BR. Respeite integralmente a base do usuário e complexifique/enriqueça com detalhes vívidos, atmosfera e ganchos. Responda APENAS com um objeto JSON válido contendo somente as chaves relevantes para "${target}" (entre: "scenario", "characteristics", "speech_style", "limitations", "first_message", "scene_context").`;
      const baseURL = String(profile.base_url).replace(/\/+$/, "");
      const res = await fetch(`${baseURL}/chat/completions`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${profile.api_key}`,
        },
        body: JSON.stringify({
          model: profile.model,
          temperature: 0.75,
          messages: [
            { role: "system", content: sysPrompt },
            { role: "user", content: JSON.stringify(payload) },
          ],
        }),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      const content = String(data?.choices?.[0]?.message?.content || "").trim();
      const s = content.indexOf("{");
      const e = content.lastIndexOf("}");
      let parsed = null;
      if (s >= 0 && e > s) {
        try { parsed = JSON.parse(content.slice(s, e + 1)); } catch { parsed = null; }
      }
      if (!parsed && target !== "all" && content) {
        parsed = { [target === "context" ? "scene_context" : target]: content };
      }
      if (!parsed) throw new Error("A Venice não retornou JSON válido.");
      return parsed;
    }

    root.querySelector("#pwa-ca-ctx-expand")?.addEventListener("click", async () => {
      const btn = root.querySelector("#pwa-ca-ctx-expand");
      const st = root.querySelector("#pwa-ca-ctx-expand-status");
      const ta = root.querySelector("#pwa-ca-scene-ctx");
      const p = activePersona(activeThread());
      if (btn) { btn.disabled = true; btn.textContent = "⏳…"; }
      if (st) { st.className = "charai-expand-status"; st.textContent = "Complexificando cenário…"; }
      try {
        const fields = await callVeniceExpand({
          target: "context",
          name: p?.name || "",
          scenario: p?.scenario || "",
          characteristics: p?.characteristics || "",
          scene_context: ta?.value.trim() || "",
        });
        if (ta && fields.scene_context) {
          ta.value = fields.scene_context;
          ta.dispatchEvent(new Event("input"));
        }
        if (st) { st.className = "charai-expand-status is-ok"; st.textContent = "✓ Cenário expandido!"; }
      } catch (err) {
        if (st) { st.className = "charai-expand-status is-err"; st.textContent = "Erro: " + err.message; }
      } finally {
        if (btn) { btn.disabled = false; btn.textContent = "✨ Expandir c/ Venice"; }
      }
    });

    root.querySelector("#pwa-cp-switcher")?.addEventListener("change", (e) => {
      editingPersonaID = e.target.value;
      lastPWAPersonaSnapshot = null;
      render();
    });
    root.querySelector("#pwa-cp-new")?.addEventListener("click", () => {
      editingPersonaID = "";
      lastPWAPersonaSnapshot = null;
      render();
    });
    root.querySelector("#pwa-cp-toggle-copy")?.addEventListener("click", () => {
      showPWACopyBar = !showPWACopyBar;
      render();
    });
    root.querySelector("#pwa-cp-toggle-exp")?.addEventListener("click", () => {
      showPWAExpandBox = !showPWAExpandBox;
      render();
    });
    root.querySelector("#pwa-cp-copy-bar")?.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-pwa-copy]");
      if (!btn) return;
      const src = personas.find((x) => x.id === root.querySelector("#pwa-cp-copy-src")?.value);
      if (!src) return;
      const sc = btn.dataset.pwaCopy;
      if (sc === "all") {
        root.querySelector("#pwa-cp-user").value = src.user_name || defaultUserName();
        root.querySelector("#pwa-cp-temp").value = String(Number(src.temperature ?? DEFAULT_TEMP));
        root.querySelector("#pwa-cp-scenario").value = src.scenario || "";
        root.querySelector("#pwa-cp-char").value = src.characteristics || src.system_persona || "";
        root.querySelector("#pwa-cp-speech").value = src.speech_style || "";
        root.querySelector("#pwa-cp-limits").value = src.limitations || "";
        root.querySelector("#pwa-cp-first").value = src.first_message || "";
        if (!root.querySelector("#pwa-cp-name").value.trim()) root.querySelector("#pwa-cp-name").value = `${src.name} (cópia)`;
      } else if (sc === "scenario") {
        root.querySelector("#pwa-cp-scenario").value = src.scenario || "";
      } else if (sc === "personality") {
        root.querySelector("#pwa-cp-char").value = src.characteristics || src.system_persona || "";
        root.querySelector("#pwa-cp-speech").value = src.speech_style || "";
      } else if (sc === "limitations") {
        root.querySelector("#pwa-cp-limits").value = src.limitations || "";
      } else if (sc === "first_message") {
        root.querySelector("#pwa-cp-first").value = src.first_message || "";
      }
      const fb = root.querySelector("#pwa-cp-copy-fb");
      if (fb) fb.textContent = `✓ Copiado de ${src.name}!`;
    });
    root.querySelector("#pwa-cp-exp-undo")?.addEventListener("click", () => {
      if (!lastPWAPersonaSnapshot) return;
      const s = lastPWAPersonaSnapshot;
      root.querySelector("#pwa-cp-scenario").value = s.scenario;
      root.querySelector("#pwa-cp-char").value = s.characteristics;
      root.querySelector("#pwa-cp-speech").value = s.speech_style;
      root.querySelector("#pwa-cp-limits").value = s.limitations;
      root.querySelector("#pwa-cp-first").value = s.first_message;
      lastPWAPersonaSnapshot = null;
      root.querySelector("#pwa-cp-exp-undo")?.classList.add("hidden");
    });
    root.querySelector("#pwa-cp-exp-btn")?.addEventListener("click", async () => {
      const btn = root.querySelector("#pwa-cp-exp-btn");
      const st = root.querySelector("#pwa-cp-exp-status");
      const snap = {
        scenario: root.querySelector("#pwa-cp-scenario").value,
        characteristics: root.querySelector("#pwa-cp-char").value,
        speech_style: root.querySelector("#pwa-cp-speech").value,
        limitations: root.querySelector("#pwa-cp-limits").value,
        first_message: root.querySelector("#pwa-cp-first").value,
      };
      lastPWAPersonaSnapshot = snap;
      if (btn) { btn.disabled = true; btn.textContent = "⏳…"; }
      if (st) { st.className = "charai-expand-status"; st.textContent = "Consultando Venice…"; }
      try {
        const fields = await callVeniceExpand({
          target: root.querySelector("#pwa-cp-exp-target")?.value || "all",
          instruction: root.querySelector("#pwa-cp-exp-instr")?.value.trim() || "",
          name: root.querySelector("#pwa-cp-name")?.value.trim() || "",
          ...snap,
        });
        if (typeof fields.scenario === "string") root.querySelector("#pwa-cp-scenario").value = fields.scenario;
        if (typeof fields.characteristics === "string") root.querySelector("#pwa-cp-char").value = fields.characteristics;
        if (typeof fields.speech_style === "string") root.querySelector("#pwa-cp-speech").value = fields.speech_style;
        if (typeof fields.limitations === "string") root.querySelector("#pwa-cp-limits").value = fields.limitations;
        if (typeof fields.first_message === "string") root.querySelector("#pwa-cp-first").value = fields.first_message;
        root.querySelector("#pwa-cp-exp-undo")?.classList.remove("hidden");
        if (st) { st.className = "charai-expand-status is-ok"; st.textContent = "✓ Expandido! Revise e salve a persona."; }
      } catch (err) {
        if (st) { st.className = "charai-expand-status is-err"; st.textContent = "Erro: " + err.message; }
      } finally {
        if (btn) { btn.disabled = false; btn.textContent = "✨ Complexificar"; }
      }
    });
    root.querySelector("#pwa-cp-del")?.addEventListener("click", async () => {
      if (!editingPersonaID || !window.confirm("Excluir esta persona?")) return;
      const p = personas.find((x) => x.id === editingPersonaID);
      if (p) {
        const now = nowISO();
        await idbPut("charai_personas", { ...p, deleted_at: now, updated_at: now });
      }
      editingPersonaID = "";
      activeModal = "";
      await reloadData();
      render();
    });
    root.querySelector("#pwa-charai-persona-form")?.addEventListener("submit", async (e) => {
      e.preventDefault();
      const name = root.querySelector("#pwa-cp-name").value.trim();
      if (!name) return;
      const now = nowISO();
      const existing = editingPersonaID ? personas.find((x) => x.id === editingPersonaID) : null;
      const saved = {
        id: existing ? existing.id : makeUUID(),
        user_name: root.querySelector("#pwa-cp-user").value.trim() || defaultUserName(),
        name,
        description: existing?.description || "",
        scenario: root.querySelector("#pwa-cp-scenario").value.trim(),
        characteristics: root.querySelector("#pwa-cp-char").value.trim(),
        speech_style: root.querySelector("#pwa-cp-speech").value.trim(),
        limitations: root.querySelector("#pwa-cp-limits").value.trim(),
        first_message: root.querySelector("#pwa-cp-first").value.trim(),
        system_persona: "",
        temperature: clampTemp(root.querySelector("#pwa-cp-temp").value),
        created_at: existing?.created_at || now,
        updated_at: now,
        deleted_at: "",
      };
      await idbPut("charai_personas", saved);
      activeModal = "";
      await reloadData();
      render();
    });

    // Thread selector & delete
    root.querySelector("#pwa-charai-thread-sel")?.addEventListener("change", async (e) => {
      activeThreadID = e.target.value;
      await loadMessages(activeThreadID);
      render();
    });
    root.querySelector("#pwa-charai-del-thread")?.addEventListener("click", async () => {
      const th = activeThread();
      if (!th || !window.confirm("Excluir esta conversa?")) return;
      const now = nowISO();
      th.deleted_at = now;
      th.updated_at = now;
      await idbPut("charai_threads", th);
      for (const m of activeMessages) {
        await idbPut("charai_messages", { ...m, deleted_at: now, updated_at: now });
      }
      threads = threads.filter((t) => t.id !== th.id);
      activeThreadID = threads[0]?.id || "";
      await loadMessages(activeThreadID);
      render();
    });

    // Messages interactions
    root.querySelector("#pwa-charai-messages")?.addEventListener("click", async (e) => {
      const btn = e.target.closest("[data-pact]");
      if (!btn) return;
      const idx = Number(btn.dataset.pmsgIdx);
      const msg = activeMessages[idx];
      if (!msg) return;
      const act = btn.dataset.pact;

      if (act === "copy") {
        try {
          await navigator.clipboard.writeText(msg.content || "");
          btn.textContent = "✓";
          setTimeout(() => { btn.textContent = "📋"; }, 1200);
        } catch {
          setBanner("Não foi possível copiar.", true);
        }
      } else if (act === "pleco") {
        const sel = window.getSelection?.()?.toString().trim() || "";
        const q = sel || msg.content || "";
        if (q && typeof openPlecoQuery === "function") openPlecoQuery(q, btn);
      } else if (act === "reader") {
        if (typeof openInReader === "function") await openInReader(msg.content || "");
      } else if (act === "speak") {
        const cjk = extractCJK(msg.content);
        if (cjk && typeof playAudio === "function") playAudio(null, cjk.slice(0, 120));
      } else if (act === "pin") {
        msg.is_pinned = !msg.is_pinned;
        msg.updated_at = nowISO();
        await idbPut("charai_messages", msg);
        render();
      } else if (act === "edit") {
        editingMsgIdx = idx;
        renderMessagesOnly(false);
        const ta = root.querySelector(`[data-pedit-ta="${idx}"]`);
        if (ta) { autoGrow(ta); ta.focus(); }
      } else if (act === "cancel-edit") {
        editingMsgIdx = -1;
        renderMessagesOnly(false);
      } else if (act === "save-edit") {
        const ta = root.querySelector(`[data-pedit-ta="${idx}"]`);
        const newText = (ta?.value || "").trim();
        if (!newText) return;
        const now = nowISO();
        if (msg.role === "assistant") {
          msg.content = newText;
          msg.updated_at = now;
          await idbPut("charai_messages", msg);
          editingMsgIdx = -1;
          renderMessagesOnly(false);
          return;
        }
        const after = activeMessages.slice(idx + 1);
        if (after.length > 2 && !window.confirm(`Descartar ${after.length} mensagens abaixo e continuar daqui?`)) return;
        for (const old of after) {
          await idbPut("charai_messages", { ...old, deleted_at: now, updated_at: now });
        }
        msg.content = newText;
        msg.updated_at = now;
        await idbPut("charai_messages", msg);
        activeMessages = activeMessages.slice(0, idx + 1);
        editingMsgIdx = -1;
        const th = activeThread();
        if (th && profile.api_key) await streamReply(th);
        else renderMessagesOnly(true);
      } else if (act === "regen") {
        const th = activeThread();
        if (!th || !profile.api_key) { activeModal = "options"; render(); return; }
        const last = activeMessages.pop();
        if (last) {
          const now = nowISO();
          await idbPut("charai_messages", { ...last, deleted_at: now, updated_at: now });
        }
        await streamReply(th);
      }
    });

    root.querySelector("#pwa-charai-stop")?.addEventListener("click", () => streamAbort?.abort());
    root.querySelector("#pwa-charai-composer")?.addEventListener("submit", (e) => {
      e.preventDefault();
      sendMessage(root.querySelector("#pwa-charai-input")?.value || "");
    });
    root.querySelector("#pwa-charai-input")?.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        sendMessage(e.target.value);
      }
    });

    if (!escBound) {
      escBound = true;
      document.addEventListener("keydown", (e) => {
        if (e.key !== "Escape") return;
        const plecoOv = document.getElementById("pwa-pleco-overlay");
        if (plecoOv && !plecoOv.classList.contains("hidden")) return;
        if (editingMsgIdx >= 0) {
          editingMsgIdx = -1;
          renderMessagesOnly(false);
          return;
        }
        if (activeModal || activePop) {
          e.preventDefault();
          closeOverlays();
        }
      });
    }
  }

  return {
    async refresh() {
      await ensureReady();
      render();
    },
    async openNewThreadModal() {
      await ensureReady();
      activeModal = "new";
      activePop = "";
      render();
    },
    async openPersonasModal() {
      await ensureReady();
      editingPersonaID = activePersona(activeThread())?.id || "";
      activeModal = "personas";
      activePop = "";
      render();
    },
    async openOptionsModal() {
      await ensureReady();
      activeModal = "options";
      activePop = "";
      render();
    },
  };
}
