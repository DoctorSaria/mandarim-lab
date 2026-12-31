export const DEFAULT_GEMINI_BASE_URL = "https://generativelanguage.googleapis.com";
export const DEFAULT_TUTOR_MODEL = "gemini-3.5-flash-lite";
export const RECOMMENDED_TUTOR_MODELS = [
  "gemini-3.5-flash-lite",
  "gemini-3.1-flash-lite",
  "gemini-4-hydrogen",
];
export const GEMINI_API_REVISION = "2026-05-20";

export const LENS_ITEMS = [
  { id: "role_in_sentence", icon: "🎯", label: "Papel na frase", desc: "Função desta palavra neste contexto" },
  { id: "sentence_structure", icon: "🧩", label: "Estrutura da frase", desc: "Blocos gramaticais, literal vs natural" },
  { id: "nuance", icon: "⚖️", label: "Nuance & parecidas", desc: "Diferença entre sinônimos e usos" },
  { id: "hanzi_logic", icon: "汉字", label: "Lógica dos Hanzi", desc: "Como cada caractere forma a palavra" },
  { id: "examples_i1", icon: "🔄", label: "Exemplos i+1", desc: "Frases curtas para aprovar e salvar" },
  { id: "naturalize", icon: "✍️", label: "Naturalizar", desc: "Avaliar e naturalizar sua frase" },
  { id: "create_lesson", icon: "🎓", label: "Virar aula do curso", desc: "Gera e salva lição completa" },
];

const EXAMPLE_BLOCK_RE = /:::example\s*\n([\s\S]*?)\n:::/g;
const LESSON_BLOCK_RE = /:::lesson\s*\n([\s\S]*?)\n:::/g;

export function isGeminiBaseURL(baseURL) {
  return String(baseURL || "").toLowerCase().includes("generativelanguage.googleapis.com");
}

export function geminiThinkingLevel(model, responseMode = "concise") {
  if (responseMode === "detailed") return "medium";
  return String(model || "").toLowerCase().trim().startsWith("gemini-4") ? "low" : "minimal";
}

export function stripExampleBlocks(text) {
  return String(text || "")
    .replace(EXAMPLE_BLOCK_RE, "")
    .replace(LESSON_BLOCK_RE, "")
    .replace(/\n{3,}/g, "\n\n")
    .trim();
}

export function parseTutorLessons(text) {
  const out = [];
  const raw = String(text || "");
  LESSON_BLOCK_RE.lastIndex = 0;
  let m;
  while ((m = LESSON_BLOCK_RE.exec(raw)) !== null) {
    let body = String(m[1] || "").trim();
    body = body.replace(/^```(?:json)?/i, "").replace(/```$/, "").trim();
    try {
      const parsed = JSON.parse(body);
      if (parsed && parsed.title && parsed.summary) out.push(parsed);
    } catch {
      // ignore partial chunks while streaming
    }
  }
  return out;
}

export function parseTutorExamples(text) {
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

function lensGuide(lens) {
  switch (lens) {
    case "role_in_sentence":
      return "Explique exatamente o que a palavra em foco está fazendo DENTRO dessa frase: sentido contextual preciso, função gramatical/nuance e como a frase mudaria sem ela.";
    case "sentence_structure":
      return "Quebre a frase inteira em blocos visuais, destaque padrões gramaticais fixos, compare esqueleto literal com tradução natural em PT-BR e indique o registro.";
    case "nuance":
      return "Compare a palavra em foco com 2 ou 3 sinônimos ou termos fáceis de confundir, mostrando diferenças práticas de uso, tom e colocação.";
    case "hanzi_logic":
      return "Use abordagem Hanzi-First: mostre como o sentido atômico de cada caractere se combina na palavra composta e destaque pistas fonéticas/semânticas e sósias.";
    case "examples_i1":
      return "Gere 3 frases curtas, naturais e úteis reutilizando a palavra em foco (ou o padrão da frase), preferindo vocabulário simples/i+1. Use sempre blocos :::example ... :::.";
    case "naturalize":
      return "Avalie e naturalize a frase do usuário: diga o que está bom, corrija escolhas/ordem e mostre uma versão mais natural (Putonghua).";
    case "create_lesson":
      return "Crie uma aula completa e memorável para o Curso de Gramática sobre este ponto/dúvida, incluindo sub-usos, 3 a 4 exemplos Putonghua com Pinyin e PT-BR, armadilha e 1-2 perguntas de quiz. SEMPRE emita o bloco :::lesson {JSON} :::.";
    default:
      return "";
  }
}

export function buildTutorSystemPrompt({
  kind = "context",
  lens = "free_question",
  sentence = "",
  word = "",
  hanzi = "",
  scopeLabel = "",
  dictFacts = "",
  srsSummary = "",
  responseMode = "concise",
  pinyinMode = "smart",
  allowExamples = true,
} = {}) {
  const parts = [
    `Você é o Tutor Linguístico de Mandarim do Mandarim Lab (estilo Pleco avançado + professor nativo prático).`,
    `- Idioma das explicações: Português do Brasil (PT-BR), claro e direto ao ponto.`,
    `- Padrão de chinês: Mandarim Simplificado (简体字) e Putonghua Mainland.`,
    `- Sem roleplay e sem historinhas: seja objetivo, estruturado e preciso.`,
    `- Privacidade e trecho curto: você só recebe o trecho que o usuário escolheu enviar. Se for fragmento curto sem contexto, NÃO peça o resto da página — reconstrua o uso provável e explique onde se encaixa.`,
  ];

  if (kind === "chat") {
    parts.push(`- Modo conversa livre: se o usuário fizer uma pergunta geral (ex.: "qual a capital de tal lugar?"), responda em Mandarim Simplificado natural com apoio claro em PT-BR e vocabulário-chave.`);
  }
  if (responseMode === "detailed") {
    parts.push("- Profundidade (Profundo): explique gramática, registro, contra-exemplos e lógica dos Hanzi quando relevante.");
  } else {
    parts.push("- Profundidade (Direto/Pleco): vá direto ao ponto em aproximadamente 5 a 10 linhas organizadas.");
  }
  if (pinyinMode === "all") parts.push("- Pinyin (Sempre): sempre inclua Pinyin com tons.");
  else if (pinyinMode === "off") parts.push("- Pinyin (Oculto): evite Pinyin automático, exceto leituras ambíguas.");
  else parts.push("- Pinyin (Inteligente): inclua Pinyin com tons nas palavras novas, difíceis ou em foco.");

  if (allowExamples) {
    parts.push(`- Sugestão opcional de exemplos: quando útil ou solicitado, use até 3 blocos exatamente assim (o usuário decide se salva):
:::example
target: <palavra alvo em 简体字>
zh: <frase em 简体字>
pinyin: <pinyin com tons>
pt: <tradução PT-BR>
:::`);
  }

  parts.push(`
- PODER ESPECIAL — Criar aulas para o Curso de Gramática: sempre que o usuário pedir para criar uma aula, lição ou salvar um padrão no curso, inclua exatamente UM bloco :::lesson ... ::: com JSON válido:
:::lesson
{"title":"Título claro em PT-BR","track":"particles|complements|structures|traps|pronunciation|custom","hsk_level":2,"pattern":"Fórmula/molde curto","summary":"Explicação clara em PT-BR","uses":[{"label":"Uso 1","detail":"Explicação"}],"examples":[{"zh":"例句简体字。","pinyin":"Lìjù jiǎntǐzì.","pt":"Tradução em PT-BR.","note":"Nota prática."}],"pitfall":"Armadilha comum","quiz":[{"prompt":"Pergunta curta?","options":["A","B","C"],"answer":0,"explain":"Explicação."}],"tags":["tag1","tag2"]}
:::`);

  if (sentence || word || hanzi) {
    parts.push("\n---\nÂncora enviada explicitamente:");
    if (scopeLabel) parts.push(`Escopo: ${scopeLabel}`);
    if (sentence) parts.push(`Trecho/Frase: ${sentence}`);
    if (word) parts.push(`Palavra em foco: ${word}`);
    if (hanzi) parts.push(`Hanzi em foco: ${hanzi}`);
  }
  if (dictFacts) parts.push(`\n---\nFatos do dicionário offline:\n${dictFacts}`);
  if (srsSummary) parts.push(`\n---\nStatus SRS do usuário:\n${srsSummary}\nPriorize explicar termos novos/em estudo.`);
  const lg = lensGuide(lens);
  if (lg) parts.push(`\n---\nFoco desta lente:\n${lg}`);
  return parts.join("\n");
}

export function defaultTutorUserPrompt(lens, sentence, word, hanzi, question = "") {
  if (question && question.trim()) return question.trim();
  const target = (word || hanzi || "").trim();
  const sent = (sentence || "").trim();
  switch (lens) {
    case "role_in_sentence":
      return target && sent ? `🎯 Papel de「${target}」na frase: ${sent}` : `🎯 Papel dos termos em: ${sent || target}`;
    case "sentence_structure":
      return sent ? `🧩 Estrutura da frase: ${sent}` : `🧩 Estrutura e padrões com「${target}」`;
    case "nuance":
      return `⚖️ Nuances e parecidas de「${target || sent}」`;
    case "hanzi_logic":
      return `汉字 Lógica de「${hanzi || target}」`;
    case "examples_i1":
      return `🔄 Exemplos i+1 com「${target || sent}」`;
    case "naturalize":
      return `✍️ Avaliar e naturalizar: ${sent || target}`;
    case "create_lesson":
      return `🎓 Criar aula do curso sobre「${target || sent}」`;
    default:
      return sent || target;
  }
}

function resolveGeminiInteractionsEndpoint(baseURL) {
  const b = String(baseURL || DEFAULT_GEMINI_BASE_URL).trim().replace(/\/+$/, "").replace(/\/(openai|v1beta|v1)$/, "");
  return `${b}/v1/interactions`;
}

export function buildGeminiInput(messages) {
  const steps = [];
  for (const m of Array.isArray(messages) ? messages : []) {
    const text = String(m?.content || "").trim();
    if (!text) continue;
    const role = String(m?.role || "").trim().toLowerCase();
    let stepType = "";
    if (role === "user") stepType = "user_input";
    else if (role === "assistant" || role === "model") stepType = "model_output";
    else continue;

    const part = { type: "text", text };
    const prev = steps[steps.length - 1];
    if (prev && prev.type === stepType) {
      prev.content.push(part);
    } else {
      steps.push({ type: stepType, content: [part] });
    }
  }
  if (!steps.length) return "";
  if (steps.length === 1 && steps[0].type === "user_input" && steps[0].content.length === 1) {
    return steps[0].content[0].text;
  }
  return steps;
}

export async function streamTutorReply({ config, model, systemInstruction, messages, responseMode, signal, onDelta }) {
  const chosenModel = (model || config.model || DEFAULT_TUTOR_MODEL).trim();
  const apiKey = String(config.api_key || "").trim();
  const baseURL = String(config.base_url || DEFAULT_GEMINI_BASE_URL).trim();
  if (!apiKey) throw new Error("Configure sua Gemini API Key nas opções do Tutor (ou sincronize com o PC).");

  if (!isGeminiBaseURL(baseURL)) {
    const endpoint = baseURL.replace(/\/+$/, "").replace(/\/chat\/completions$/, "") + "/chat/completions";
    const resp = await fetch(endpoint, {
      method: "POST",
      headers: { Authorization: `Bearer ${apiKey}`, "Content-Type": "application/json", Accept: "text/event-stream" },
      body: JSON.stringify({
        model: chosenModel,
        stream: true,
        temperature: 0.25,
        messages: [{ role: "system", content: systemInstruction }, ...messages],
      }),
      signal,
    });
    if (!resp.ok) {
      const txt = await resp.text().catch(() => "");
      throw new Error(`HTTP ${resp.status}: ${txt.slice(0, 260)}`);
    }
    return readSSE(resp.body, signal, onDelta, (evName, payload, append) => {
      void evName;
      const chunk = payload?.choices?.[0]?.delta?.content || "";
      if (chunk) append(chunk);
    }, chosenModel);
  }

  const input = buildGeminiInput(messages);

  const resp = await fetch(resolveGeminiInteractionsEndpoint(baseURL), {
    method: "POST",
    headers: {
      "x-goog-api-key": apiKey,
      "Api-Revision": GEMINI_API_REVISION,
      "Content-Type": "application/json",
      Accept: "text/event-stream",
    },
    body: JSON.stringify({
      model: chosenModel,
      system_instruction: systemInstruction,
      input,
      stream: true,
      store: false,
      generation_config: {
        thinking_level: geminiThinkingLevel(chosenModel, responseMode),
      },
    }),
    signal,
  });

  if (!resp.ok) {
    const txt = await resp.text().catch(() => "");
    throw new Error(`Gemini HTTP ${resp.status}: ${txt.slice(0, 260).replaceAll(apiKey, "[REDACTED]")}`);
  }

  return readSSE(resp.body, signal, onDelta, (evName, payload, append, setModel) => {
    const t = payload?.event_type || evName;
    if (payload?.interaction?.model) setModel(payload.interaction.model);
    if (payload?.error?.message) throw new Error(payload.error.message);
    if (t === "step.delta" && payload?.delta?.type === "text" && payload.delta.text) {
      append(payload.delta.text);
    }
  }, chosenModel);
}

async function readSSE(body, signal, onDelta, onEvent, initialModel = "") {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buf = "";
  let full = "";
  let model = initialModel;

  const append = (chunk) => {
    full += chunk;
    if (typeof onDelta === "function") onDelta(chunk);
  };
  const setModel = (m) => {
    if (m) model = m;
  };

  while (true) {
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
    const { done, value } = await reader.read();
    if (done) break;
    buf += decoder.decode(value, { stream: true }).replaceAll("\r\n", "\n");
    let sep;
    while ((sep = buf.indexOf("\n\n")) !== -1) {
      const block = buf.slice(0, sep).trim();
      buf = buf.slice(sep + 2);
      if (!block) continue;
      let evName = "";
      const dataLines = [];
      for (const line of block.split("\n")) {
        if (line.startsWith("event:")) evName = line.slice(6).trim();
        else if (line.startsWith("data:")) dataLines.push(line.slice(5).trim());
      }
      if (!dataLines.length) continue;
      const raw = dataLines.join("\n");
      if (raw === "[DONE]") return { content: full, model };
      let payload = null;
      try {
        payload = JSON.parse(raw);
      } catch {
        continue;
      }
      onEvent(evName, payload, append, setModel);
    }
  }
  return { content: full, model };
}

export function streamTutorReplyWithCallback(opts) {
  return streamTutorReply(opts);
}
