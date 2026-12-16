// Package reader implements the i+1 Graded Reader analyzer, smart selective Pinyin,
// comprehension thermometer, and Hanzi-First per-text study plan ranking.
package reader

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
)

const (
	// MaxReaderRunes caps input text size per analysis to keep HTMX rendering sub-10ms.
	MaxReaderRunes = 24000
	// LeechLapsesThreshold flags cards with >= 4 lapses as leeches in smart Pinyin & Raio-X.
	LeechLapsesThreshold = 4
)

// PresetText provides ready-to-read graded Mandarin passages for immediate practice.
type PresetText struct {
	Slug        string
	Title       string
	LevelTag    string
	Description string
	Content     string
}

// PresetTexts returns curated graded reading passages (HSK 1-3 + Game Sci-Fi dialogue).
func PresetTexts() []PresetText {
	return []PresetText{
		{
			Slug:        "hsk1-rotina",
			Title:       "HSK 1–2 · Um Dia de Estudo",
			LevelTag:    "HSK 1–2",
			Description: "Texto curto sobre rotina diária, perfeito para testar o Pinyin Inteligente.",
			Content: "今天早上七点，我喝了一杯热茶，然后去学校上课。\n" +
				"在教室里，老师教我们写新的汉字，也让我们多听、多说中文。\n" +
				"中午我和朋友一起去食堂吃午饭，我们都喜欢吃米饭和炒菜。\n" +
				"晚上回家以后，我复习今天学的词，明天还要继续加油！",
		},
		{
			Slug:        "hsk3-chuva",
			Title:       "HSK 3 · Chá Quente em Dia de Chuva",
			LevelTag:    "HSK 3",
			Description: "Narrativa cotidiana com verbos compostos, partículas de aspecto e conectores.",
			Content: "下午突然下起大雨，街上的行人纷纷跑进旁边的书店躲雨。\n" +
				"店里非常安静，只有雨点打在玻璃窗上的声音。\n" +
				"我选了一本介绍中国历史的小书，坐在窗边慢慢地读了起来。\n" +
				"虽然外面的风很冷，但是手里端着一杯热茶，心里觉得特别温暖。",
		},
		{
			Slug:        "scifi-missao",
			Title:       "Jogo / Sci-Fi · Relatório da Equipe de Exploração",
			LevelTag:    "Diálogo de Jogo",
			Description: "Trecho estilo diálogo/relatório de RPG sci-fi para treinar vocabulário de exploração.",
			Content: "前方检测到强烈的能量波动，请所有队员立刻检查防护装备。\n" +
				"根据扫描结果，遗迹大门的密码由三个古老的符号组成。\n" +
				"不要轻易靠近未知装置，先记录数据并传回基地进行分析。\n" +
				"等系统稳定以后，我们再决定下一步的行动路线。",
		},
	}
}

// TokenView represents one segmented word or punctuation span in the graded reader paper.
type TokenView struct {
	Text            string
	IsChinese       bool
	Pinyin          string
	Syllables       []dictionary.SyllableTone
	GrammarClass    string
	PoSLabel        string
	SRSClass        string // "known", "learning", "unknown", "leech"
	ShowSmartPinyin bool
	FocusChar       string
	Sentence        string
}

// StudyPlanHanzi represents one unmastered Hanzi ranked by its frequency impact in the text.
type StudyPlanHanzi struct {
	Literal           string
	Pinyin            string
	Meaning           string
	Radical           string
	HSKLevel          int16
	Occurrences       int
	SharePct          float64
	CumulativeGainPct float64
	InQueue           bool
	SampleSentence    string
}

// Analysis holds the full segmented i+1 reading workspace model.
type Analysis struct {
	Title                 string
	RawText               string
	Truncated             bool
	Paragraphs            [][]TokenView
	TotalHanziOccurrences int
	KnownOccurrences      int
	ComprehensionPct      float64
	UniqueTotal           int
	UniqueKnown           int
	UniqueLearning        int
	UniqueUnknown         int
	UniqueLeeches         int
	LevelLabel            string
	LevelClass            string
	StudyPlan             []StudyPlanHanzi
	NewUnlockableCount    int
	Top10NewGainPct       float64
}

type hanziAgg struct {
	literal  string
	pinyin   string
	meaning  string
	radical  string
	hskLevel int16
	occ      int
	ready    bool
	inQueue  bool
	isLeech  bool
	sample   string
}

// Analyze segments raw Mandarin text and computes i+1 comprehension, smart Pinyin visibility,
// X-Ray grammar/SRS classes, and a Hanzi-First study plan ordered by frequency impact.
func Analyze(title, rawText string, engine *dictionary.Engine, known *dictionary.UserKnownSnapshot) Analysis {
	clean := strings.ReplaceAll(rawText, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")
	truncated := false
	if utf8.RuneCountInString(clean) > MaxReaderRunes {
		runes := []rune(clean)
		clean = string(runes[:MaxReaderRunes])
		truncated = true
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Texto de Leitura"
	}

	out := Analysis{
		Title:     title,
		RawText:   clean,
		Truncated: truncated,
	}

	minStab := 1.0
	if known != nil && known.HanziUnlockMinStab > 0 {
		minStab = known.HanziUnlockMinStab
	}

	aggMap := make(map[string]*hanziAgg, 128)
	lines := strings.Split(clean, "\n")

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if engine == nil {
			out.Paragraphs = append(out.Paragraphs, []TokenView{{Text: trimmed}})
			continue
		}

		tokens := engine.Segment(trimmed, known)
		sentMap := buildSentenceMap(trimmed)
		paraViews := make([]TokenView, 0, len(tokens))

		for _, tok := range tokens {
			sent := sentenceForRune(sentMap, tok.StartRune, trimmed)
			if !tok.IsChinese {
				paraViews = append(paraViews, TokenView{
					Text:     tok.Text,
					Sentence: sent,
				})
				continue
			}

			tv := TokenView{
				Text:         tok.Text,
				IsChinese:    true,
				GrammarClass: classifyGrammar(tok),
				PoSLabel:     firstPoSLabel(tok),
				Sentence:     sent,
			}

			if tok.Word != nil {
				tv.Pinyin = tok.Word.Pinyin
				tv.Syllables = tok.Word.Syllables
			}
			if tv.Pinyin == "" && len(tok.Hanzi) > 0 {
				var pys []string
				for _, hl := range tok.Hanzi {
					if len(hl.PinyinReadings) > 0 {
						pys = append(pys, hl.PinyinReadings[0])
					}
				}
				tv.Pinyin = strings.Join(pys, " ")
				if tv.Pinyin != "" {
					tv.Syllables = dictionary.SplitSyllablesWithTones(tv.Pinyin, "")
				}
			}

			allHanziReady := len(tok.Hanzi) > 0
			anyHanziInQueue := false
			anyLeech := tok.Word != nil && tok.Word.Lapses >= LeechLapsesThreshold
			focusChar := ""

			for _, hl := range tok.Hanzi {
				isReady := known != nil && hl.Reps > 0 && hl.Stability >= minStab
				inQueue := known != nil && hl.CardStatus != "" && hl.CardStatus != "none" && !isReady
				isLeech := hl.Lapses >= LeechLapsesThreshold

				if !isReady {
					allHanziReady = false
					if focusChar == "" {
						focusChar = hl.Literal
					}
				}
				if inQueue || (known != nil && hl.CardStatus != "" && hl.CardStatus != "none") {
					anyHanziInQueue = true
				}
				if isLeech {
					anyLeech = true
					if focusChar == "" {
						focusChar = hl.Literal
					}
				}

				out.TotalHanziOccurrences++
				if isReady {
					out.KnownOccurrences++
				}

				agg, exists := aggMap[hl.Literal]
				if !exists {
					py := ""
					if len(hl.PinyinReadings) > 0 {
						py = hl.PinyinReadings[0]
					}
					mean := ""
					if len(hl.MeaningsPT) > 0 {
						mean = hl.MeaningsPT[0]
					} else if len(hl.MeaningsEN) > 0 {
						mean = hl.MeaningsEN[0]
					}
					agg = &hanziAgg{
						literal:  hl.Literal,
						pinyin:   py,
						meaning:  mean,
						radical:  hl.Radical,
						hskLevel: hl.HSKLevelMin,
						ready:    isReady,
						inQueue:  inQueue,
						isLeech:  isLeech,
						sample:   sent,
					}
					aggMap[hl.Literal] = agg
				}
				agg.occ++
			}
			if focusChar == "" && len(tok.Hanzi) > 0 {
				focusChar = tok.Hanzi[0].Literal
			}
			tv.FocusChar = focusChar

			vocabReady := false
			vocabInQueue := false
			if tok.Word != nil && known != nil {
				if tok.Word.VocabID != "" {
					if cs, ok := known.VocabByID[tok.Word.VocabID]; ok {
						vocabInQueue = true
						if cs.Reps > 0 && cs.Stability >= minStab {
							vocabReady = true
						}
					}
				}
				if !vocabReady {
					if cs, ok := known.VocabBySimplified[tok.Word.Simplified]; ok {
						vocabInQueue = true
						if cs.Reps > 0 && cs.Stability >= minStab {
							vocabReady = true
						}
					}
				}
			}

			switch {
			case anyLeech:
				tv.SRSClass = "leech"
			case allHanziReady || vocabReady:
				tv.SRSClass = "known"
			case vocabInQueue || anyHanziInQueue:
				tv.SRSClass = "learning"
			default:
				tv.SRSClass = "unknown"
			}
			tv.ShowSmartPinyin = tv.SRSClass != "known"

			paraViews = append(paraViews, tv)
		}

		out.Paragraphs = append(out.Paragraphs, paraViews)
	}

	if out.TotalHanziOccurrences > 0 {
		out.ComprehensionPct = (float64(out.KnownOccurrences) * 100.0) / float64(out.TotalHanziOccurrences)
	}

	var plan []StudyPlanHanzi
	for _, agg := range aggMap {
		out.UniqueTotal++
		if agg.isLeech {
			out.UniqueLeeches++
		}
		switch {
		case agg.ready:
			out.UniqueKnown++
		case agg.inQueue:
			out.UniqueLearning++
		default:
			out.UniqueUnknown++
			out.NewUnlockableCount++
		}

		if !agg.ready {
			share := 0.0
			if out.TotalHanziOccurrences > 0 {
				share = (float64(agg.occ) * 100.0) / float64(out.TotalHanziOccurrences)
			}
			plan = append(plan, StudyPlanHanzi{
				Literal:        agg.literal,
				Pinyin:         agg.pinyin,
				Meaning:        agg.meaning,
				Radical:        agg.radical,
				HSKLevel:       agg.hskLevel,
				Occurrences:    agg.occ,
				SharePct:       share,
				InQueue:        agg.inQueue,
				SampleSentence: agg.sample,
			})
		}
	}

	sort.Slice(plan, func(i, j int) bool {
		if plan[i].InQueue != plan[j].InQueue {
			return !plan[i].InQueue
		}
		if plan[i].Occurrences != plan[j].Occurrences {
			return plan[i].Occurrences > plan[j].Occurrences
		}
		hi, hj := effectiveHSKOrder(plan[i].HSKLevel), effectiveHSKOrder(plan[j].HSKLevel)
		if hi != hj {
			return hi < hj
		}
		return plan[i].Literal < plan[j].Literal
	})

	running := 0.0
	newCount := 0
	for i := range plan {
		running += plan[i].SharePct
		plan[i].CumulativeGainPct = running
		if !plan[i].InQueue && newCount < 10 {
			out.Top10NewGainPct += plan[i].SharePct
			newCount++
		}
	}
	out.StudyPlan = plan
	out.LevelLabel, out.LevelClass = classifyLevel(out.TotalHanziOccurrences, out.ComprehensionPct)
	return out
}

func effectiveHSKOrder(lvl int16) int16 {
	if lvl <= 0 {
		return 99
	}
	return lvl
}

func classifyLevel(totalOcc int, pct float64) (string, string) {
	if totalOcc == 0 {
		return "Sem caracteres Hanzi", "lvl-empty"
	}
	switch {
	case pct >= 95.0:
		return "Leitura confortável (>95%)", "lvl-easy"
	case pct >= 85.0:
		return "Zona ideal i+1 (85–95%)", "lvl-ideal"
	case pct >= 70.0:
		return "Desafio moderado (70–85%)", "lvl-mod"
	default:
		return "Texto denso (<70%)", "lvl-hard"
	}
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

func firstPoSLabel(tok dictionary.SegmentToken) string {
	if len(tok.PoS) == 0 {
		return ""
	}
	return tok.PoS[0].Code + " · " + tok.PoS[0].LabelPT
}

type sentenceSpan struct {
	start int
	end   int
	text  string
}

func buildSentenceMap(paragraph string) []sentenceSpan {
	runes := []rune(paragraph)
	var spans []sentenceSpan
	start := 0
	for i, r := range runes {
		if isSentenceEnd(r) || i == len(runes)-1 {
			end := i + 1
			seg := strings.TrimSpace(string(runes[start:end]))
			if seg != "" {
				segRunes := []rune(seg)
				if len(segRunes) > 180 {
					seg = string(segRunes[:180])
				}
				spans = append(spans, sentenceSpan{start: start, end: end, text: seg})
			}
			start = end
		}
	}
	return spans
}

func sentenceForRune(spans []sentenceSpan, runePos int, fallback string) string {
	for _, sp := range spans {
		if runePos >= sp.start && runePos < sp.end {
			return sp.text
		}
	}
	fb := strings.TrimSpace(fallback)
	r := []rune(fb)
	if len(r) > 180 {
		return string(r[:180])
	}
	return fb
}

func isSentenceEnd(r rune) bool {
	switch r {
	case '。', '！', '？', '!', '?', '；', ';':
		return true
	default:
		return false
	}
}
