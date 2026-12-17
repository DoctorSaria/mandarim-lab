// Package games implements deterministic, offline-capable active Mandarin training modes
// powered by real user vocabulary, Tatoeba i+1 sentences, Hanzi confusables, and Kangxi radicals.
package games

import (
	"fmt"
	"math/rand"
	"strings"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

// Supported active game modes.
const (
	ModeJourney          = "journey"
	ModeSentenceBuilder  = "sentence_builder"
	ModeAudioConfusables = "audio_confusables"
	ModeRadicalSprint    = "radical_sprint"
)

// TokenHanziMini holds one constituent Hanzi summary for one-click in-game mining.
type TokenHanziMini struct {
	Literal    string `json:"literal"`
	Pinyin     string `json:"pinyin,omitempty"`
	Meaning    string `json:"meaning,omitempty"`
	AudioURL   string `json:"audio_url,omitempty"`
	CardStatus string `json:"card_status"`
	IsNew      bool   `json:"is_new,omitempty"`
}

// SentenceTokenChip is one segmented Chinese word chip in sentence games & in-game mining.
type SentenceTokenChip struct {
	Text           string           `json:"text"`
	Pinyin         string           `json:"pinyin,omitempty"`
	PinyinNumbered string           `json:"pinyin_numbered,omitempty"`
	GrammarClass   string           `json:"grammar_class"`
	PoSLabel       string           `json:"pos_label,omitempty"`
	Meaning        string           `json:"meaning,omitempty"`
	AudioURL       string           `json:"audio_url,omitempty"`
	CardStatus     string           `json:"card_status,omitempty"`
	IsNew          bool             `json:"is_new,omitempty"`
	IsDistractor   bool             `json:"is_distractor,omitempty"`
	Hanzi          []TokenHanziMini `json:"hanzi,omitempty"`
}

// GameOption represents one multiple-choice answer option.
type GameOption struct {
	Label   string `json:"label"`
	Sub     string `json:"sub,omitempty"`
	Meaning string `json:"meaning,omitempty"`
}

// GameQuestion represents one challenge item inside a game session.
type GameQuestion struct {
	ID                    string              `json:"id"`
	SentenceKey           string              `json:"sentence_key,omitempty"`
	Source                string              `json:"source,omitempty"`
	SourceNote            string              `json:"source_note,omitempty"`
	Track                 string              `json:"track,omitempty"`
	ChallengeType         string              `json:"challenge_type,omitempty"` // "assemble", "cloze", "typing"
	Prompt                string              `json:"prompt"`
	PromptSub             string              `json:"prompt_sub,omitempty"`
	AnswerText            string              `json:"answer_text,omitempty"`
	Pinyin                string              `json:"pinyin,omitempty"`
	DisplayPinyin         string              `json:"display_pinyin,omitempty"`
	DisplayPinyinNumbered string              `json:"display_pinyin_numbered,omitempty"`
	SandhiNotes           []string            `json:"sandhi_notes,omitempty"`
	AudioURL              string              `json:"audio_url,omitempty"`
	TTSText               string              `json:"tts_text,omitempty"`
	HintPT                string              `json:"hint_pt,omitempty"`
	HasPT                 bool                `json:"has_pt,omitempty"`
	KnownPercent          int                 `json:"known_percent,omitempty"`
	UnknownCount          int                 `json:"unknown_count,omitempty"`
	ClozeBlankIdx         int                 `json:"cloze_blank_idx,omitempty"`
	ClozeTarget           string              `json:"cloze_target,omitempty"`
	AnswerIdx             int                 `json:"answer_idx,omitempty"`
	Options               []GameOption        `json:"options,omitempty"`
	CorrectTokens         []SentenceTokenChip `json:"correct_tokens,omitempty"`
	ShuffledChips         []SentenceTokenChip `json:"shuffled_chips,omitempty"`
	FullTokens            []SentenceTokenChip `json:"full_tokens,omitempty"`
}

// GameSession carries the full batch of questions for one interactive play session.
type GameSession struct {
	Mode      string                        `json:"mode"`
	Title     string                        `json:"title"`
	Subtitle  string                        `json:"subtitle"`
	Progress  *supabase.GameProgressSummary `json:"progress,omitempty"`
	Questions []GameQuestion                `json:"questions"`
}

// AudioQuizItem provides one audio/character prompt item for Audio & Confusables.
type AudioQuizItem struct {
	Literal  string
	Pinyin   string
	Meaning  string
	AudioURL string
}

// BuildSentenceBuilderSession builds segmented Tatoeba i+1 sentence-ordering questions.
func BuildSentenceBuilderSession(
	sentences []supabase.ExampleSentence,
	engine *dictionary.Engine,
	known *dictionary.UserKnownSnapshot,
	count int,
	seed int64,
) GameSession {
	sess := GameSession{
		Mode:     ModeSentenceBuilder,
		Title:    "Montagem de Frases (Tatoeba i+1)",
		Subtitle: "Toque nas palavras na ordem natural do Mandarim.",
	}
	if engine == nil || len(sentences) == 0 {
		return sess
	}
	if count <= 0 {
		count = 8
	}
	rng := rand.New(rand.NewSource(seed))

	for _, sent := range sentences {
		if len(sess.Questions) >= count {
			break
		}
		sent.ChineseText = engine.ToSimplified(sent.ChineseText)
		toks := engine.Segment(sent.ChineseText, known)
		var chips []SentenceTokenChip
		for _, tok := range toks {
			if !tok.IsChinese {
				continue
			}
			py := ""
			if tok.Word != nil && tok.Word.Pinyin != "" {
				py = tok.Word.Pinyin
			} else if len(tok.Hanzi) > 0 && len(tok.Hanzi[0].PinyinReadings) > 0 {
				py = tok.Hanzi[0].PinyinReadings[0]
			}
			posLabel := ""
			if len(tok.PoS) > 0 {
				posLabel = tok.PoS[0].LabelPT
			}
			chips = append(chips, SentenceTokenChip{
				Text:         tok.Text,
				Pinyin:       py,
				GrammarClass: classifyGrammar(tok),
				PoSLabel:     posLabel,
			})
		}
		if len(chips) < 3 {
			continue
		}

		shuffled := append([]SentenceTokenChip(nil), chips...)
		rng.Shuffle(len(shuffled), func(i, j int) {
			shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
		})
		if sameChipOrder(chips, shuffled) {
			shuffled[0], shuffled[len(shuffled)-1] = shuffled[len(shuffled)-1], shuffled[0]
		}

		prompt := strings.TrimSpace(sent.TranslationPT)
		if prompt == "" {
			prompt = strings.TrimSpace(sent.TranslationEN)
		}
		if prompt == "" {
			prompt = sent.PinyinText
		}

		sess.Questions = append(sess.Questions, GameQuestion{
			ID:            fmt.Sprintf("sb-%d", sent.TatoebaID),
			Prompt:        prompt,
			PromptSub:     fmt.Sprintf("%d%% dos Hanzi conhecidos", sent.KnownPercent),
			AnswerText:    joinChipsText(chips),
			Pinyin:        sent.PinyinText,
			TTSText:       sent.ChineseText,
			HintPT:        sent.TranslationEN,
			CorrectTokens: chips,
			ShuffledChips: shuffled,
		})
	}
	return sess
}

// BuildAudioConfusablesSession creates 4-option audio/tone quizzes pitted against real visual & tone confusables.
func BuildAudioConfusablesSession(
	items []AudioQuizItem,
	confusables map[string][]dictionary.ConfusableHint,
	engine *dictionary.Engine,
	count int,
	seed int64,
) GameSession {
	sess := GameSession{
		Mode:     ModeAudioConfusables,
		Title:    "Áudio & Tons contra Sósias",
		Subtitle: "Ouça a pronúncia e diferencie o Hanzi certo dos sósias e tons vizinhos.",
	}
	if len(items) == 0 {
		return sess
	}
	if count <= 0 {
		count = 10
	}
	rng := rand.New(rand.NewSource(seed))

	pool := append([]AudioQuizItem(nil), items...)
	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })

	for _, target := range pool {
		if len(sess.Questions) >= count {
			break
		}
		if strings.TrimSpace(target.Literal) == "" {
			continue
		}

		options := []GameOption{{
			Label:   target.Literal,
			Sub:     target.Pinyin,
			Meaning: target.Meaning,
		}}
		used := map[string]struct{}{target.Literal: {}}
		var hintNote string

		// 1. Prioritize curated/user confusables from `hanzi_confusables`
		if confs := confusables[target.Literal]; len(confs) > 0 {
			for _, c := range confs {
				if _, dup := used[c.Literal]; dup || len(options) >= 4 {
					continue
				}
				used[c.Literal] = struct{}{}
				options = append(options, GameOption{
					Label:   c.Literal,
					Sub:     c.Pinyin,
					Meaning: c.Meaning,
				})
				if hintNote == "" && c.NotePT != "" {
					hintNote = c.NotePT
				}
			}
		}

		// 2. Add same-syllable tone confusables from dictionary Engine
		if engine != nil && utf8.RuneCountInString(target.Literal) == 1 && len(options) < 4 {
			for _, tc := range engine.SampleToneConfusables(target.Literal, 4) {
				if _, dup := used[tc.Literal]; dup || len(options) >= 4 {
					continue
				}
				used[tc.Literal] = struct{}{}
				py := ""
				if len(tc.PinyinReadings) > 0 {
					py = tc.PinyinReadings[0]
				}
				mean := ""
				if len(tc.MeaningsEN) > 0 {
					mean = tc.MeaningsEN[0]
				}
				options = append(options, GameOption{
					Label:   tc.Literal,
					Sub:     py,
					Meaning: mean,
				})
			}
		}

		// 3. Fallback distractors from pool
		for _, cand := range items {
			if len(options) >= 4 {
				break
			}
			if _, dup := used[cand.Literal]; dup {
				continue
			}
			used[cand.Literal] = struct{}{}
			options = append(options, GameOption{
				Label:   cand.Literal,
				Sub:     cand.Pinyin,
				Meaning: cand.Meaning,
			})
		}

		if len(options) < 2 {
			continue
		}
		rng.Shuffle(len(options), func(i, j int) { options[i], options[j] = options[j], options[i] })
		ansIdx := 0
		for i, opt := range options {
			if opt.Label == target.Literal {
				ansIdx = i
				break
			}
		}

		if hintNote == "" {
			hintNote = fmt.Sprintf("%s (%s) — %s", target.Literal, target.Pinyin, target.Meaning)
		}

		sess.Questions = append(sess.Questions, GameQuestion{
			ID:         "ac-" + target.Literal,
			Prompt:     "Qual caractere ou palavra corresponde ao áudio?",
			PromptSub:  target.Pinyin,
			AnswerText: target.Literal,
			Pinyin:     target.Pinyin,
			AudioURL:   target.AudioURL,
			TTSText:    target.Literal,
			HintPT:     hintNote,
			AnswerIdx:  ansIdx,
			Options:    options,
		})
	}
	return sess
}

// BuildRadicalSprintSession builds fast Kangxi radical <-> PT-BR meaning recognition rounds.
func BuildRadicalSprintSession(radicals []supabase.RadicalSummary, count int, seed int64) GameSession {
	sess := GameSession{
		Mode:     ModeRadicalSprint,
		Title:    "Sprint de Radicais Kangxi",
		Subtitle: "Associe o radical ao seu significado nuclear em Português contra o relógio.",
	}
	if len(radicals) < 4 {
		return sess
	}
	if count <= 0 {
		count = 12
	}
	rng := rand.New(rand.NewSource(seed))
	pool := append([]supabase.RadicalSummary(nil), radicals...)
	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })

	for i, rad := range pool {
		if len(sess.Questions) >= count {
			break
		}
		meaning := strings.TrimSpace(rad.MeaningPT)
		if meaning == "" {
			meaning = rad.NamePT
		}

		askMeaning := i%2 == 0
		var options []GameOption
		if askMeaning {
			options = append(options, GameOption{Label: meaning, Sub: rad.NamePT})
		} else {
			options = append(options, GameOption{Label: rad.Radical, Sub: rad.Pinyin})
		}
		used := map[string]struct{}{rad.Radical: {}}
		for idx := range pool {
			cand := pool[(i+idx*7+1)%len(pool)]
			if _, dup := used[cand.Radical]; dup {
				continue
			}
			cMean := strings.TrimSpace(cand.MeaningPT)
			if cMean == "" {
				cMean = cand.NamePT
			}
			if askMeaning && cMean == meaning {
				continue
			}
			used[cand.Radical] = struct{}{}
			if askMeaning {
				options = append(options, GameOption{Label: cMean, Sub: cand.NamePT})
			} else {
				options = append(options, GameOption{Label: cand.Radical, Sub: cand.Pinyin})
			}
			if len(options) >= 4 {
				break
			}
		}
		if len(options) < 2 {
			continue
		}

		rng.Shuffle(len(options), func(a, b int) { options[a], options[b] = options[b], options[a] })
		ansIdx := 0
		wantLabel := meaning
		if !askMeaning {
			wantLabel = rad.Radical
		}
		for k, opt := range options {
			if opt.Label == wantLabel {
				ansIdx = k
				break
			}
		}

		varHint := ""
		if len(rad.Variants) > 0 {
			varHint = "Variantes: " + strings.Join(rad.Variants, ", ")
		}

		prompt := rad.Radical
		promptSub := fmt.Sprintf("Kangxi #%d · %s · %d traços", rad.KangxiNumber, rad.Pinyin, rad.StrokeCount)
		if !askMeaning {
			prompt = fmt.Sprintf("Qual radical significa \"%s\"?", meaning)
			promptSub = fmt.Sprintf("%s · %d traços", rad.NamePT, rad.StrokeCount)
		}

		sess.Questions = append(sess.Questions, GameQuestion{
			ID:         fmt.Sprintf("rad-%d", rad.KangxiNumber),
			Prompt:     prompt,
			PromptSub:  promptSub,
			AnswerText: wantLabel,
			Pinyin:     rad.Pinyin,
			TTSText:    rad.Radical,
			HintPT:     varHint,
			AnswerIdx:  ansIdx,
			Options:    options,
		})
	}
	return sess
}

func classifyGrammar(tok dictionary.SegmentToken) string {
	for _, p := range tok.PoS {
		switch p.Code {
		case "代":
			return "pron"
		case "助", "介", "连", "叹":
			return "part"
		case "量", "数":
			return "num"
		case "动", "能愿", "趋":
			return "verb"
		case "形", "副":
			return "adj"
		case "名", "专", "时", "方":
			return "noun"
		}
	}
	if tok.Word != nil && len(tok.Word.MeaningsEN) > 0 && strings.HasPrefix(strings.ToLower(tok.Word.MeaningsEN[0]), "to ") {
		return "verb"
	}
	if tok.Word != nil {
		return "noun"
	}
	return "other"
}

func sameChipOrder(a, b []SentenceTokenChip) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Text != b[i].Text {
			return false
		}
	}
	return true
}

func joinChipsText(chips []SentenceTokenChip) string {
	var b strings.Builder
	for _, c := range chips {
		b.WriteString(c.Text)
	}
	return b.String()
}
