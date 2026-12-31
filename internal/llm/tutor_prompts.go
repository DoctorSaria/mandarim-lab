package llm

import (
	"fmt"
	"regexp"
	"strings"
)

// TutorLens identifies a structured linguistic analysis lens for the Tutor AI.
type TutorLens string

const (
	TutorLensRoleInSentence    TutorLens = "role_in_sentence"
	TutorLensSentenceStructure TutorLens = "sentence_structure"
	TutorLensNuance            TutorLens = "nuance"
	TutorLensHanziLogic        TutorLens = "hanzi_logic"
	TutorLensExamplesI1        TutorLens = "examples_i1"
	TutorLensNaturalize        TutorLens = "naturalize"
	TutorLensCreateLesson      TutorLens = "create_lesson"
	TutorLensFreeQuestion      TutorLens = "free_question"
)

// TutorExampleSuggestion represents a structured example sentence proposed by the Tutor AI.
// It is never saved automatically; the user must explicitly approve it.
type TutorExampleSuggestion struct {
	Target        string `json:"target"`
	ChineseText   string `json:"chinese_text"`
	PinyinText    string `json:"pinyin_text"`
	TranslationPT string `json:"translation_pt"`
}

// TutorContextInput holds all facts and user preferences injected into the Tutor system prompt.
type TutorContextInput struct {
	Kind          string // "context" | "chat"
	Lens          TutorLens
	Sentence      string
	Word          string
	Hanzi         string
	ScopeLabel    string
	DictFacts     string
	SRSSummary    string
	ResponseMode  string // "concise" | "detailed"
	PinyinMode    string // "smart" | "all" | "off"
	AllowExamples bool
}

// NormalizeTutorLens returns a valid TutorLens, defaulting to free_question.
func NormalizeTutorLens(raw string) TutorLens {
	switch TutorLens(strings.ToLower(strings.TrimSpace(raw))) {
	case TutorLensRoleInSentence:
		return TutorLensRoleInSentence
	case TutorLensSentenceStructure:
		return TutorLensSentenceStructure
	case TutorLensNuance:
		return TutorLensNuance
	case TutorLensHanziLogic:
		return TutorLensHanziLogic
	case TutorLensExamplesI1:
		return TutorLensExamplesI1
	case TutorLensNaturalize:
		return TutorLensNaturalize
	case TutorLensCreateLesson:
		return TutorLensCreateLesson
	default:
		return TutorLensFreeQuestion
	}
}

// BuildTutorSystemPrompt builds the isolated, privacy-aware Tutor system prompt (Putonghua + PT-BR).
func BuildTutorSystemPrompt(in TutorContextInput) string {
	var b strings.Builder

	b.WriteString(`Você é o Tutor Linguístico de Mandarim do Mandarim Lab (estilo Pleco avançado + professor nativo prático).
Diretrizes permanentes:
- Idioma das explicações: Português do Brasil (PT-BR), claro, natural e direto ao ponto.
- Padrão de chinês: Mandarim Simplificado (简体字) e pronúncia Mainland China (Putonghua), mencionando tone sandhi (一, 不, 3º+3º) e erhua apenas quando realmente ajudar.
- Sem roleplay e sem historinhas: seja objetivo, estruturado e preciso.
- Privacidade e trecho curto: você só recebe exatamente o trecho que o usuário decidiu enviar. Se for uma frase curta ou fragmento sem contexto anterior, NÃO peça o resto da página nem reclame de falta de contexto — reconstrua rapidamente o uso mais provável e explique em que situações/frases esse trecho se encaixa naturalmente.`)

	if strings.EqualFold(strings.TrimSpace(in.Kind), "chat") {
		b.WriteString(`
- Modo conversa de estudo livre: se o usuário fizer uma pergunta geral (ex.: "qual a capital de tal lugar?", dúvidas de cultura, ciência ou dia a dia), RESPONDA em Mandarim Simplificado natural junto com apoio claro para o aluno entender (tradução PT-BR, vocabulário-chave e estrutura curta), transformando a resposta em prática real de Mandarim.`)
	}

	switch NormalizeTutorResponseMode(in.ResponseMode) {
	case "detailed":
		b.WriteString("\n- Profundidade (Profundo): explique gramática, registro (formal/coloquial/escrito), contra-exemplos e lógica dos Hanzi quando relevante, mantendo leitura escaneável com títulos curtos ou tópicos.")
	default:
		b.WriteString("\n- Profundidade (Direto/Pleco): vá direto ao ponto em aproximadamente 5 a 10 linhas bem organizadas, evitando introduções longas.")
	}

	switch NormalizeTutorPinyinMode(in.PinyinMode) {
	case "all":
		b.WriteString("\n- Pinyin (Sempre): sempre inclua Pinyin com tons para as palavras e frases em chinês que você citar.")
	case "off":
		b.WriteString("\n- Pinyin (Oculto): evite colocar Pinyin automaticamente, exceto se for indispensável para diferenciar uma leitura ambígua ou se o usuário pedir.")
	default:
		b.WriteString("\n- Pinyin (Inteligente): inclua Pinyin com tons nas palavras novas, difíceis, polifônicas ou em destaque; evite repetir Pinyin em palavras muito básicas que o usuário já domina.")
	}

	if in.AllowExamples {
		b.WriteString(`
- Sugestão opcional de exemplos para o dicionário: quando a tarefa pedir exemplos (ou quando você apresentar uma frase de exemplo muito útil para uma palavra-alvo), você pode sugerir até 3 blocos exatamente neste formato para que o usuário decida se salva ou não:
:::example
target: <palavra alvo em 简体字>
zh: <frase natural em 简体字>
pinyin: <pinyin completo com tons>
pt: <tradução natural em PT-BR>
:::`)
	}

	b.WriteString(`

- PODER ESPECIAL — Criar aulas para o Curso de Gramática (/grammar): sempre que o usuário pedir para criar uma aula, lição, resumo estruturado de dúvida ou salvar um padrão no curso (ex.: "cria uma aula sobre...", "salva isso no curso"), inclua exatamente UM bloco :::lesson ... ::: contendo um JSON válido:
:::lesson
{"title":"Título claro em PT-BR","track":"particles|complements|structures|traps|pronunciation|custom","hsk_level":2,"pattern":"Fórmula/molde curto","summary":"Explicação clara e prática em PT-BR","uses":[{"label":"Uso 1","detail":"Explicação"}],"examples":[{"zh":"例句简体字。","pinyin":"Lìjù jiǎntǐzì.","pt":"Tradução em PT-BR.","note":"Nota prática."}],"pitfall":"Armadilha comum a evitar","quiz":[{"prompt":"Pergunta curta?","options":["A","B","C"],"answer":0,"explain":"Explicação da resposta."}],"tags":["tag1","tag2"]}
:::`)

	if in.Sentence != "" || in.Word != "" || in.Hanzi != "" {
		b.WriteString("\n\n---\nÂncora enviada explicitamente pelo usuário:")
		if s := strings.TrimSpace(in.ScopeLabel); s != "" {
			fmt.Fprintf(&b, "\nEscopo enviado: %s", s)
		}
		if s := strings.TrimSpace(in.Sentence); s != "" {
			fmt.Fprintf(&b, "\nTrecho/Frase: %s", s)
		}
		if s := strings.TrimSpace(in.Word); s != "" {
			fmt.Fprintf(&b, "\nPalavra em foco: %s", s)
		}
		if s := strings.TrimSpace(in.Hanzi); s != "" {
			fmt.Fprintf(&b, "\nHanzi em foco: %s", s)
		}
	}

	if facts := strings.TrimSpace(in.DictFacts); facts != "" {
		b.WriteString("\n\n---\nFatos do dicionário offline (use como referência para não inventar leituras ou radicais):\n")
		b.WriteString(facts)
	}

	if srs := strings.TrimSpace(in.SRSSummary); srs != "" {
		b.WriteString("\n\n---\nStatus SRS (FSRS) do usuário para este trecho:\n")
		b.WriteString(srs)
		b.WriteString("\nFoque sua explicação nos itens novos/em estudo/leech e evite gastar espaço explicando palavras já dominadas.")
	}

	if lensGuide := tutorLensInstruction(in.Lens); lensGuide != "" {
		b.WriteString("\n\n---\nFoco desta lente:\n")
		b.WriteString(lensGuide)
	}

	return b.String()
}

func tutorLensInstruction(lens TutorLens) string {
	switch NormalizeTutorLens(string(lens)) {
	case TutorLensRoleInSentence:
		return "Explique exatamente o que a palavra em foco está fazendo DENTRO dessa frase: sentido contextual preciso, função gramatical/nuance (ênfase, tempo, aspecto, partícula, resultado) e como a frase mudaria sem ela ou com outra escolha."
	case TutorLensSentenceStructure:
		return "Quebre a frase inteira em blocos visuais (ex.: [Tópico] + [Tempo] + [Verbo + Complemento]), destaque padrões gramaticais fixos, compare o esqueleto literal com a tradução natural em PT-BR e indique o registro (coloquial, neutro, formal/escrito)."
	case TutorLensNuance:
		return "Compare a palavra em foco com 2 ou 3 sinônimos ou termos fáceis de confundir em chinês, mostrando diferenças práticas de uso, tom e colocação (com frases curtas de contraste)."
	case TutorLensHanziLogic:
		return "Use abordagem Hanzi-First: mostre como o sentido atômico de cada caractere se combina na palavra composta (e/ou explique o componente semântico + pista fonética do Hanzi em foco e como diferenciá-lo de sósias visuais)."
	case TutorLensExamplesI1:
		return "Gere 3 frases curtas, naturais e úteis do cotidiano reutilizando a palavra em foco (ou o padrão da frase), preferindo vocabulário simples/i+1. Use sempre blocos :::example ... ::: para que o usuário possa aprovar e salvar cada exemplo se quiser."
	case TutorLensNaturalize:
		return "Avalie e naturalize a frase/tentativa do usuário: diga o que já está bom, corrija erros de ordem/escolha lexical/partícula e mostre uma versão mais natural de falante nativo (Putonghua)."
	case TutorLensCreateLesson:
		return "Crie uma aula completa, didática e memorável para o Curso de Gramática do usuário sobre este ponto/dúvida. Inclua sub-usos, 3 a 4 exemplos em Mandarim Simplificado Putonghua com Pinyin e PT-BR, a principal armadilha e 1–2 perguntas de quiz. SEMPRE emita o bloco :::lesson {JSON} ::: completo."
	default:
		return ""
	}
}

// DefaultTutorUserPrompt formats the visible user message stored in history when invoking a quick lens.
func DefaultTutorUserPrompt(lens TutorLens, sentence, word, hanzi, customQuestion string) string {
	if q := strings.TrimSpace(customQuestion); q != "" {
		return q
	}
	target := strings.TrimSpace(word)
	if target == "" {
		target = strings.TrimSpace(hanzi)
	}
	sent := strings.TrimSpace(sentence)
	switch NormalizeTutorLens(string(lens)) {
	case TutorLensRoleInSentence:
		if target != "" && sent != "" {
			return fmt.Sprintf("🎯 Papel de「%s」na frase: %s", target, sent)
		}
		if sent != "" {
			return fmt.Sprintf("🎯 Analise o papel dos termos-chave nesta frase: %s", sent)
		}
		return fmt.Sprintf("🎯 Como usar「%s」em contexto?", target)
	case TutorLensSentenceStructure:
		if sent != "" {
			return fmt.Sprintf("🧩 Estrutura da frase: %s", sent)
		}
		return fmt.Sprintf("🧩 Estrutura e padrões comuns com「%s」", target)
	case TutorLensNuance:
		if target != "" {
			return fmt.Sprintf("⚖️ Nuances e parecidas de「%s」", target)
		}
		return fmt.Sprintf("⚖️ Nuances das expressões em: %s", sent)
	case TutorLensHanziLogic:
		if hanzi != "" {
			return fmt.Sprintf("汉字 Lógica do Hanzi「%s」", hanzi)
		}
		return fmt.Sprintf("汉字 Lógica dos Hanzi em「%s」", target)
	case TutorLensExamplesI1:
		if target != "" {
			return fmt.Sprintf("🔄 Exemplos i+1 com「%s」", target)
		}
		return fmt.Sprintf("🔄 Exemplos i+1 no padrão de: %s", sent)
	case TutorLensNaturalize:
		return fmt.Sprintf("✍️ Avaliar e naturalizar: %s", sent)
	case TutorLensCreateLesson:
		if target != "" {
			return fmt.Sprintf("🎓 Criar aula do curso sobre「%s」", target)
		}
		return fmt.Sprintf("🎓 Criar aula do curso sobre: %s", sent)
	default:
		if sent != "" {
			return sent
		}
		return target
	}
}

var tutorExampleBlockRE = regexp.MustCompile(`(?s):::example\s*\n(.*?)\n:::`)

// ParseTutorExamples extracts structured :::example ... ::: suggestions from assistant text.
func ParseTutorExamples(text string) []TutorExampleSuggestion {
	matches := tutorExampleBlockRE.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]TutorExampleSuggestion, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		var ex TutorExampleSuggestion
		for _, line := range strings.Split(m[1], "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			idx := strings.IndexByte(line, ':')
			if idx <= 0 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(line[:idx]))
			v := strings.TrimSpace(line[idx+1:])
			switch k {
			case "target", "palavra", "word":
				ex.Target = v
			case "zh", "chinese", "frase":
				ex.ChineseText = v
			case "pinyin", "py":
				ex.PinyinText = v
			case "pt", "translation", "traducao", "tradução":
				ex.TranslationPT = v
			}
		}
		if ex.ChineseText != "" {
			out = append(out, ex)
		}
	}
	return out
}
