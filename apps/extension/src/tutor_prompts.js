(function (root) {
  "use strict";

  const DEFAULT_GEMINI_BASE_URL = "https://generativelanguage.googleapis.com";
  const DEFAULT_TUTOR_MODEL = "gemini-3.5-flash-lite";
  const GEMINI_API_REVISION = "2026-05-20";
  const EXAMPLE_BLOCK_RE = /:::example\s*\n([\s\S]*?)\n:::/g;

  const LENS_ITEMS = [
    { id: "role_in_sentence", icon: "🎯", label: "Papel na frase", desc: "Função da palavra neste contexto" },
    { id: "sentence_structure", icon: "🧩", label: "Estrutura", desc: "Blocos gramaticais e literal vs natural" },
    { id: "nuance", icon: "⚖️", label: "Nuance", desc: "Diferença entre sinônimos e usos" },
    { id: "hanzi_logic", icon: "汉字", label: "Lógica Hanzi", desc: "Sentido atômico e componentes" },
    { id: "examples_i1", icon: "🔄", label: "Exemplos i+1", desc: "Frases curtas para aprovar e salvar" },
  ];

  function geminiThinkingLevel(model, responseMode = "concise") {
    if (responseMode === "detailed") return "medium";
    return String(model || "").toLowerCase().trim().startsWith("gemini-4") ? "low" : "minimal";
  }

  function formatScopeLabel(text, kind = "frase") {
    const clean = String(text || "").trim();
    const len = Array.from(clean).length;
    if (kind === "selection") return `só sua seleção (${len} chars)`;
    if (kind === "page") return `texto principal da aba (${len} chars)`;
    return `só esta frase (${len} chars)`;
  }

  function stripExampleBlocks(text) {
    return String(text || "").replace(EXAMPLE_BLOCK_RE, "").replace(/\n{3,}/g, "\n\n").trim();
  }

  function parseTutorExamples(text) {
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

  function lensInstruction(lens) {
    switch (lens) {
      case "role_in_sentence":
        return "Explique o que a palavra em foco faz DENTRO desse trecho: sentido contextual, função gramatical e nuance.";
      case "sentence_structure":
        return "Quebre o trecho em blocos gramaticais visuais, compare o esqueleto literal com a tradução natural PT-BR e indique o registro.";
      case "nuance":
        return "Compare a palavra em foco com 2 ou 3 termos parecidos, explicando quando usar cada um.";
      case "hanzi_logic":
        return "Abordagem Hanzi-First: explique como cada caractere forma o sentido da palavra e destaque componentes/sósias.";
      case "examples_i1":
        return "Gere 3 frases curtas naturais i+1 reutilizando a palavra/padrão. Use blocos :::example ... ::: para aprovação manual.";
      default:
        return "";
    }
  }

  function buildTutorSystemPrompt({
    lens = "free_question",
    sentence = "",
    word = "",
    hanzi = "",
    scopeLabel = "",
    responseMode = "concise",
    pinyinMode = "smart",
    allowExamples = true,
  } = {}) {
    const lines = [
      "Você é o Tutor Linguístico de Mandarim do Mandarim Lab (estilo Pleco avançado + Putonghua Mainland).",
      "- Responda em Português do Brasil (PT-BR), direto ao ponto, usando 简体字.",
      "- Privacidade: você só recebe o trecho enviado explicitamente pelo usuário. Se for curto ou sem contexto, NÃO peça o resto da página — reconstrua o uso provável e explique onde se encaixa.",
      responseMode === "detailed"
        ? "- Profundidade: detalhada e escaneável."
        : "- Profundidade (Direto/Pleco): 5 a 10 linhas bem organizadas.",
      pinyinMode === "all"
        ? "- Pinyin: sempre inclua tons."
        : pinyinMode === "off"
          ? "- Pinyin: omita, exceto em leituras ambíguas."
          : "- Pinyin: inclua tons nas palavras novas, difíceis ou em foco.",
    ];
    if (allowExamples) {
      lines.push(`- Exemplos opcionais (o usuário aprova antes de salvar):
:::example
target: <palavra>
zh: <frase em 简体字>
pinyin: <pinyin com tons>
pt: <tradução PT-BR>
:::`);
    }
    if (sentence || word || hanzi) {
      lines.push("\n---\nÂncora enviada:");
      if (scopeLabel) lines.push(`Escopo: ${scopeLabel}`);
      if (sentence) lines.push(`Trecho: ${sentence}`);
      if (word) lines.push(`Palavra em foco: ${word}`);
      if (hanzi) lines.push(`Hanzi em foco: ${hanzi}`);
    }
    const guide = lensInstruction(lens);
    if (guide) lines.push(`\n---\nFoco desta lente:\n${guide}`);
    return lines.join("\n");
  }

  function defaultUserPrompt(lens, sentence, word, hanzi, question = "") {
    if (String(question || "").trim()) return String(question).trim();
    const target = String(word || hanzi || "").trim();
    const sent = String(sentence || "").trim();
    switch (lens) {
      case "role_in_sentence":
        return target && sent ? `🎯 Papel de「${target}」na frase: ${sent}` : `🎯 Papel dos termos em: ${sent || target}`;
      case "sentence_structure":
        return `🧩 Estrutura: ${sent || target}`;
      case "nuance":
        return `⚖️ Nuance de「${target || sent}」`;
      case "hanzi_logic":
        return `汉字 Lógica de「${hanzi || target}」`;
      case "examples_i1":
        return `🔄 Exemplos i+1 com「${target || sent}」`;
      default:
        return sent || target;
    }
  }

  function buildGeminiInput(messages) {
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

  const api = {
    DEFAULT_GEMINI_BASE_URL,
    DEFAULT_TUTOR_MODEL,
    GEMINI_API_REVISION,
    LENS_ITEMS,
    geminiThinkingLevel,
    formatScopeLabel,
    stripExampleBlocks,
    parseTutorExamples,
    buildTutorSystemPrompt,
    defaultUserPrompt,
    buildGeminiInput,
  };

  if (typeof module !== "undefined" && module.exports) {
    module.exports = api;
  }
  root.MandarimTutorUtils = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
