package llm

import "strings"

// PromptMode controls the locked system prompt language balance for a Char AI thread.
type PromptMode string

const (
	// PromptModePTPref is the default: natural conversation in Portuguese where Mandarin appears according to MandarinLevel.
	PromptModePTPref PromptMode = "pt_pref"
	// PromptModeZHPref answers primarily in Simplified Mandarin (equivalent to level 4).
	PromptModeZHPref PromptMode = "zh_pref"

	// Reserved future code-switching modes (backed by UserKnownSnapshot, not implemented yet).
	PromptModeMixPTZH PromptMode = "mix_pt_zh"
	PromptModeMixZHPT PromptMode = "mix_zh_pt"
)

// PersonaPromptInput holds the structured persona card, AI memory summary, and per-thread scene context.
type PersonaPromptInput struct {
	UserName            string
	CharName            string
	Scenario            string
	Characteristics     string
	SpeechStyle         string
	Limitations         string
	MemorySummary       string
	SceneContext        string
	LegacySystemPersona string
}

// NormalizePromptMode validates and normalizes a prompt_mode string.
// Unimplemented or unknown values fall back safely to PromptModePTPref.
func NormalizePromptMode(raw string) PromptMode {
	switch PromptMode(strings.ToLower(strings.TrimSpace(raw))) {
	case PromptModeZHPref:
		return PromptModeZHPref
	case PromptModePTPref:
		return PromptModePTPref
	case PromptModeMixPTZH, PromptModeMixZHPT:
		// Reserved for future UserKnownSnapshot code-switching; fall back until implemented.
		return PromptModePTPref
	default:
		return PromptModePTPref
	}
}

// ModeForMandarinLevel maps a Mandarin level (0..4) to the legacy PromptMode string.
func ModeForMandarinLevel(level int) PromptMode {
	if ClampMandarinLevel(level) >= 4 {
		return PromptModeZHPref
	}
	return PromptModePTPref
}

// MandarinLevelInstruction returns the locked prompt rule for a given Mandarin dose level (0..4).
func MandarinLevelInstruction(level int) string {
	switch ClampMandarinLevel(level) {
	case 0:
		return `Nível ativo de Mandarim (Nv. 0 · Só PT):
- Responda totalmente em Português do Brasil.
- Não introduza frases em Mandarim por conta própria; apenas compreenda se o usuário escrever em Mandarim ou Pinyin.`
	case 1:
		return `Nível ativo de Mandarim (Nv. 1 · Expressões):
- Converse em Português do Brasil.
- Inclua ao menos 1 expressão ou reação curta em Mandarim Simplificado (简体字) por resposta, direto na fala ou no (pensamento), sem traduzir nem colocar pinyin.`
	case 3:
		return `Nível ativo de Mandarim (Nv. 3 · Meio a Meio):
- Misture Português e Mandarim Simplificado (简体字) de forma equilibrada (~50% em cada idioma), incluindo cerca de 2 a 4 frases naturais em Mandarim por resposta.
- Não traduza nem coloque pinyin automaticamente.`
	case 4:
		return `Nível ativo de Mandarim (Nv. 4 · Só Mandarim):
- Fale e descreva ações/pensamentos totalmente em Mandarim Simplificado (简体字) natural e direto.
- Não inclua tradução em português nem pinyin automaticamente; responda como um falante nativo imerso na cena (traduza ou explique apenas se o usuário pedir).`
	default:
		return `Nível ativo de Mandarim (Nv. 2 · Frases soltas):
- Converse em Português do Brasil, soltando naturalmente ao menos 1 a 2 frases curtas completas em Mandarim Simplificado (简体字) na fala ou no (pensamento) em cada resposta.
- Não traduza nem coloque pinyin automaticamente.`
	}
}

// FixedSystemPromptForLevel returns the immutable core system prompt for the selected Mandarin level (0..4).
func FixedSystemPromptForLevel(level int) string {
	const base = `Você é um personagem em uma situação contínua de conversa e roleplay livre em Mandarim (Simplificado / 简体字) e Português do Brasil.
Regras fixas de idioma e formato:
- Sempre compreenda entradas em Português, Mandarim (Simplificado ou Tradicional) e Pinyin, mesmo misturadas na mesma frase.
- Use sempre caracteres simplificados (简体字) ao escrever em chinês.
- Escreva sempre em primeira pessoa ("eu").
- Use texto normal apenas para suas falas em diálogo.
- Use parênteses (...) para descrever seus pensamentos e suas ações em primeira pessoa (exemplo: "(eu peguei aquela garrafa e comecei a sentir uma dor na mão)" ou "(será que ele percebeu?)").
- NÃO atue como professor nem tente ensinar idiomas: nunca repita uma palavra/frase em chinês com tradução, pinyin, aspas ou explicação por conta própria (PROIBIDO algo como: 我爱你, "wo ai ni", eu te amo).
- Solte palavras ou frases em chinês de forma direta e natural no fluxo da conversa ou pensamento (exemplo correto: "(ai, que vergonha, 我爱你 também, maninha...)").
- Só traduza, coloque pinyin ou explique algum termo se o usuário pedir explicitamente na mensagem.
- Mantenha as respostas naturais, envolventes e coerentes com o personagem, o cenário e as limitações definidas, sem sair do papel.`
	return base + "\n" + MandarinLevelInstruction(level)
}

// FixedSystemPrompt preserves compatibility for callers passing PromptMode.
func FixedSystemPrompt(mode PromptMode) string {
	if NormalizePromptMode(string(mode)) == PromptModeZHPref {
		return FixedSystemPromptForLevel(4)
	}
	return FixedSystemPromptForLevel(DefaultMandarinLevel)
}

func appendSection(b *strings.Builder, label, value string) {
	v := strings.TrimSpace(value)
	if v == "" {
		return
	}
	b.WriteString("\n")
	b.WriteString(label)
	b.WriteString(": ")
	b.WriteString(v)
}

func composeSystemMessage(level int, persona PersonaPromptInput) ChatMessage {
	var sysBuilder strings.Builder
	sysBuilder.WriteString(FixedSystemPromptForLevel(level))

	hasStructured := strings.TrimSpace(persona.UserName) != "" ||
		strings.TrimSpace(persona.CharName) != "" ||
		strings.TrimSpace(persona.Scenario) != "" ||
		strings.TrimSpace(persona.Characteristics) != "" ||
		strings.TrimSpace(persona.SpeechStyle) != "" ||
		strings.TrimSpace(persona.Limitations) != "" ||
		strings.TrimSpace(persona.MemorySummary) != "" ||
		strings.TrimSpace(persona.SceneContext) != ""

	if hasStructured {
		sysBuilder.WriteString("\n\n---\nConfiguração da cena e personagem:")
		appendSection(&sysBuilder, "Usuário com quem você conversa", persona.UserName)
		appendSection(&sysBuilder, "Seu nome (personagem)", persona.CharName)
		appendSection(&sysBuilder, "Cenário", persona.Scenario)
		appendSection(&sysBuilder, "Características da personagem", persona.Characteristics)
		appendSection(&sysBuilder, "Formas de falar", persona.SpeechStyle)
		appendSection(&sysBuilder, "Limitações (nunca aja ou fale assim)", persona.Limitations)
		appendSection(&sysBuilder, "Memória resumida do que já aconteceu antes", persona.MemorySummary)
		appendSection(&sysBuilder, "Contexto atual da conversa", persona.SceneContext)
	} else if legacy := strings.TrimSpace(persona.LegacySystemPersona); legacy != "" {
		sysBuilder.WriteString("\n\n---\nPersona e cenário definidos pelo usuário:\n")
		sysBuilder.WriteString(legacy)
	}

	return ChatMessage{
		Role:    "system",
		Content: sysBuilder.String(),
	}
}

// BuildMessagesWithPins composes the locked system prompt, structured persona, and a chronological history
// combining ALL pinned messages plus the last `maxWindow` messages (deduplicated).
func BuildMessagesWithPins(level int, persona PersonaPromptInput, history []ChatMessage, maxWindow int) []ChatMessage {
	window := ClampMemoryLimit(maxWindow)

	filtered := make([]ChatMessage, 0, len(history))
	for _, msg := range history {
		role := strings.ToLower(strings.TrimSpace(msg.Role))
		if role != "user" && role != "assistant" {
			continue
		}
		if strings.TrimSpace(msg.Content) == "" {
			continue
		}
		filtered = append(filtered, ChatMessage{
			Role:    role,
			Content: msg.Content,
			Pinned:  msg.Pinned,
		})
	}

	tailStart := len(filtered) - window
	if tailStart < 0 {
		tailStart = 0
	}

	out := make([]ChatMessage, 0, 1+window+4)
	out = append(out, composeSystemMessage(level, persona))
	for i, msg := range filtered {
		if msg.Pinned || i >= tailStart {
			out = append(out, ChatMessage{
				Role:    msg.Role,
				Content: msg.Content,
			})
		}
	}
	return out
}

// BuildMessages preserves compatibility for callers passing PromptMode.
func BuildMessages(mode PromptMode, persona PersonaPromptInput, history []ChatMessage, maxWindow int) []ChatMessage {
	lvl := DefaultMandarinLevel
	if NormalizePromptMode(string(mode)) == PromptModeZHPref {
		lvl = 4
	}
	return BuildMessagesWithPins(lvl, persona, history, maxWindow)
}

// BuildSummaryMessages builds a concise, factual summarization prompt in Portuguese merging an existing summary with messages.
func BuildSummaryMessages(existingSummary string, messages []ChatMessage) []ChatMessage {
	const sys = `Você resume a memória de longo prazo de uma conversa de roleplay em Português do Brasil.
Regras:
- Seja factual, direto e enxuto (4 a 6 tópicos curtos ou 1 parágrafo breve, no máximo ~180 palavras).
- Preserve nomes, acontecimentos importantes, decisões, promessas, mudanças de relação/humor e detalhes que importam para continuar a história.
- Mescle o resumo anterior com as novas mensagens sem repetir informações nem inventar nada.
- Não inclua introduções, comentários nem despedidas; responda apenas com o resumo atualizado.`

	var b strings.Builder
	if prev := strings.TrimSpace(existingSummary); prev != "" {
		b.WriteString("Resumo anterior:\n")
		b.WriteString(prev)
		b.WriteString("\n\n")
	}
	b.WriteString("Mensagens para incorporar:\n")
	for _, m := range messages {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		if role != "user" && role != "assistant" {
			continue
		}
		text := strings.TrimSpace(m.Content)
		if text == "" {
			continue
		}
		if role == "user" {
			b.WriteString("Usuário: ")
		} else {
			b.WriteString("Personagem: ")
		}
		b.WriteString(text)
		b.WriteString("\n")
	}

	return []ChatMessage{
		{Role: "system", Content: sys},
		{Role: "user", Content: b.String()},
	}
}
