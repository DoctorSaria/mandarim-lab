package games

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

// mainlandWordReadings prioritizes Mainland China (Putonghua) standard pronunciations
// and common erhua forms over Taiwan variants or isolated character defaults.
var mainlandWordReadings = map[string]string{
	"垃圾":  "la1 ji1",
	"星期":  "xing1 qi1",
	"研究":  "yan2 jiu1",
	"企业":  "qi3 ye4",
	"质量":  "zhi4 liang4",
	"法国":  "fa3 guo2",
	"虽然":  "sui1 ran2",
	"和":   "he2",
	"微":   "wei1",
	"室":   "shi4",
	"哪儿":  "nar3",
	"这儿":  "zher4",
	"那儿":  "nar4",
	"一点儿": "yi4 dianr3",
	"一会儿": "yi2 huir4",
	"玩儿":  "wanr2",
	"聊天儿": "liao2 tianr1",
	"画儿":  "huar4",
	"事儿":  "shir4",
	"门儿":  "menr2",
	"花儿":  "huar1",
	"鸟儿":  "niaor3",
	"歌儿":  "ger1",
	"词儿":  "cir2",
	"字儿":  "zir4",
}

// PhonologyUnit represents one spoken syllable/hanzi alignment unit in a sentence.
type PhonologyUnit struct {
	Hanzi             string   `json:"hanzi"`
	Base              string   `json:"base"`
	LexicalTone       int      `json:"lexical_tone"`
	SpokenTone        int      `json:"spoken_tone"`
	SpokenNumbered    string   `json:"spoken_numbered"`
	AcceptedForms     []string `json:"accepted_forms"`
	IsErhua           bool     `json:"is_erhua,omitempty"`
	FollowedByPunct   bool     `json:"-"`
	PrecededByOrdinal bool     `json:"-"`
	IsNumericPart     bool     `json:"-"`
}

// SentencePhonology carries contextual Mainland Putonghua readings, sandhi rules, and erhua forms.
type SentencePhonology struct {
	Units                 []PhonologyUnit `json:"units"`
	DisplayPinyinMarks    string          `json:"display_pinyin_marks"`
	DisplayPinyinNumbered string          `json:"display_pinyin_numbered"`
	SandhiNotes           []string        `json:"sandhi_notes,omitempty"`
}

// TypingDiffItem describes per-character or per-syllable comparison for UI feedback.
type TypingDiffItem struct {
	Expected string `json:"expected"`
	Got      string `json:"got"`
	Status   string `json:"status"` // "ok", "wrong_tone", "wrong", "missing", "extra"
}

// TypingCheckResult returns detailed Mainland Pinyin or Hanzi validation results.
type TypingCheckResult struct {
	Correct          bool             `json:"correct"`
	InputMode        string           `json:"input_mode"` // "hanzi" or "pinyin"
	FeedbackPT       string           `json:"feedback_pt"`
	ExpectedHanzi    string           `json:"expected_hanzi"`
	ExpectedPinyin   string           `json:"expected_pinyin"`
	ExpectedNumbered string           `json:"expected_numbered"`
	SandhiNotes      []string         `json:"sandhi_notes,omitempty"`
	Diff             []TypingDiffItem `json:"diff"`
}

// BuildSentencePhonology builds contextual Putonghua (Mainland China) phonology for a Chinese sentence.
func BuildSentencePhonology(text string, engine *dictionary.Engine, known *dictionary.UserKnownSnapshot) SentencePhonology {
	var units []PhonologyUnit
	if engine == nil {
		for _, r := range domain.ExtractHanziRunes(text) {
			units = append(units, PhonologyUnit{Hanzi: string(r), LexicalTone: 5, SpokenTone: 5})
		}
		return finalizePhonology(units)
	}

	tokens := engine.Segment(text, known)
	for _, tok := range tokens {
		if !tok.IsChinese {
			if len(units) > 0 && hasPunctuation(tok.Text) {
				units[len(units)-1].FollowedByPunct = true
			}
			continue
		}

		wordNum := resolveContextualTokenNumbered(tok)
		syls := splitNumberedSyllables(wordNum)
		runes := domain.ExtractHanziRunes(tok.Text)

		tokUnits := alignTokenRunesAndSyllables(runes, syls, tok)
		units = append(units, tokUnits...)
	}

	units = applyMainlandSandhi(units)
	return finalizePhonology(units)
}

func resolveContextualTokenNumbered(tok dictionary.SegmentToken) string {
	if override, ok := mainlandWordReadings[tok.Text]; ok {
		return override
	}
	if tok.Word != nil {
		if override, ok := mainlandWordReadings[tok.Word.Simplified]; ok {
			return override
		}
		if num := strings.TrimSpace(tok.Word.PinyinNumbered); num != "" {
			return num
		}
		if marks := strings.TrimSpace(tok.Word.Pinyin); marks != "" {
			if num := dictionary.MarksToNumbered(marks); num != "" {
				return num
			}
		}
	}
	var parts []string
	for _, hl := range tok.Hanzi {
		if len(hl.PinyinReadings) > 0 {
			num := dictionary.MarksToNumbered(hl.PinyinReadings[0])
			if num != "" {
				parts = append(parts, num)
			}
		}
	}
	return strings.Join(parts, " ")
}

func alignTokenRunesAndSyllables(runes []rune, syls []string, tok dictionary.SegmentToken) []PhonologyUnit {
	if len(runes) == 0 {
		return nil
	}
	out := make([]PhonologyUnit, 0, len(runes))
	si := 0
	for ri := 0; ri < len(runes); ri++ {
		ch := string(runes[ri])
		rawSyl := ""
		if si < len(syls) {
			rawSyl = syls[si]
			si++
		} else if ri < len(tok.Hanzi) && len(tok.Hanzi[ri].PinyinReadings) > 0 {
			rawSyl = dictionary.MarksToNumbered(tok.Hanzi[ri].PinyinReadings[0])
		}

		base, tone, isErhua := parseSingleSyllable(rawSyl)

		// Merge trailing 儿 when the dictionary stores it as "r5" (e.g. "na3 r5") or when
		// the syllable already has 'r' fused ("nar3") and the next rune is '儿'.
		if isErhua && ri+1 < len(runes) && runes[ri+1] == '儿' {
			ch += "儿"
			ri++
		} else if ch == "儿" && len(out) > 0 && (rawSyl == "r5" || rawSyl == "r") {
			prev := &out[len(out)-1]
			prev.Hanzi += "儿"
			prev.IsErhua = true
			continue
		}

		u := PhonologyUnit{
			Hanzi:       ch,
			Base:        base,
			LexicalTone: tone,
			SpokenTone:  tone,
			IsErhua:     isErhua,
		}
		if ri > 0 && runes[ri-1] == '第' {
			u.PrecededByOrdinal = true
		}
		if isChineseDigit(runes[ri]) {
			u.IsNumericPart = true
		}
		out = append(out, u)
	}

	// Handle cases where dictionary gave e.g. "yi4 dian3 r5" or "na3 er5" on known erhua words
	if len(out) >= 2 {
		last := out[len(out)-1]
		if last.Hanzi == "儿" && (last.Base == "r" || (last.Base == "er" && last.LexicalTone == 5)) {
			prev := &out[len(out)-2]
			prev.Hanzi += "儿"
			prev.IsErhua = true
			out = out[:len(out)-1]
		}
	}
	return out
}

func applyMainlandSandhi(units []PhonologyUnit) []PhonologyUnit {
	for i := range units {
		u := &units[i]
		if i > 0 && units[i-1].Hanzi == "第" {
			u.PrecededByOrdinal = true
		}
	}

	// Apply 一 and 不 sandhi first (using lexical tone of following syllable).
	for i := 0; i < len(units)-1; i++ {
		u := &units[i]
		if u.FollowedByPunct {
			continue
		}
		next := units[i+1]
		switch u.Hanzi {
		case "一":
			if u.PrecededByOrdinal {
				continue
			}
			if i > 0 && units[i-1].IsNumericPart {
				continue
			}
			if next.IsNumericPart && next.Hanzi != "一" {
				continue
			}
			// Preserve lexical baseline yi1 while allowing Mainland sandhi spoken tone.
			if u.LexicalTone == 0 || u.LexicalTone == 5 {
				u.LexicalTone = 1
			}
			switch next.LexicalTone {
			case 4:
				u.SpokenTone = 2
			case 1, 2, 3:
				u.SpokenTone = 4
			}
		case "不":
			if u.LexicalTone == 0 || u.LexicalTone == 5 {
				u.LexicalTone = 4
			}
			if next.LexicalTone == 4 {
				u.SpokenTone = 2
			}
		}
	}

	// Apply 3rd + 3rd tone sandhi (spoken tone becomes 2nd tone).
	for i := 0; i < len(units)-1; i++ {
		if units[i].FollowedByPunct {
			continue
		}
		if units[i].LexicalTone == 3 && units[i+1].LexicalTone == 3 {
			units[i].SpokenTone = 2
		}
	}
	return units
}

func finalizePhonology(units []PhonologyUnit) SentencePhonology {
	var notes []string
	seenNotes := make(map[string]struct{})
	addNote := func(n string) {
		if _, ok := seenNotes[n]; !ok {
			seenNotes[n] = struct{}{}
			notes = append(notes, n)
		}
	}

	var marksParts []string
	var numParts []string

	for i := range units {
		u := &units[i]
		if u.SpokenTone == 0 {
			u.SpokenTone = u.LexicalTone
		}
		if u.SpokenTone == 0 {
			u.SpokenTone = 5
		}
		if u.LexicalTone == 0 {
			u.LexicalTone = u.SpokenTone
		}

		// Record helpful Mainland sandhi notes
		if u.Hanzi == "一" && u.SpokenTone == 2 {
			addNote("Sandhi: 一 antes de 4º tom soa yí (yi2)")
		} else if u.Hanzi == "一" && u.SpokenTone == 4 {
			addNote("Sandhi: 一 antes de 1º/2º/3º tom soa yì (yi4)")
		} else if u.Hanzi == "不" && u.SpokenTone == 2 {
			addNote("Sandhi: 不 antes de 4º tom soa bú (bu2)")
		} else if u.LexicalTone == 3 && u.SpokenTone == 2 {
			addNote("Sandhi: dois 3ºs tons seguidos -> o primeiro soa como 2º tom")
		}
		if u.IsErhua {
			addNote("Erhua (儿化): pronúncia continental com sufixo -r (ex.: nar3 / zher4)")
		}

		u.SpokenNumbered = formatSyllableNumbered(u.Base, u.SpokenTone, u.IsErhua)
		u.AcceptedForms = buildAcceptedForms(*u)

		numParts = append(numParts, u.SpokenNumbered)
		if u.IsErhua {
			marksParts = append(marksParts, dictionary.NumberedToMarks(fmt.Sprintf("%s%d", u.Base, u.SpokenTone))+"r")
		} else {
			marksParts = append(marksParts, dictionary.NumberedToMarks(u.SpokenNumbered))
		}
	}

	return SentencePhonology{
		Units:                 units,
		DisplayPinyinMarks:    strings.Join(marksParts, " "),
		DisplayPinyinNumbered: strings.Join(numParts, " "),
		SandhiNotes:           notes,
	}
}

func formatSyllableNumbered(base string, tone int, isErhua bool) string {
	if base == "" {
		return ""
	}
	if isErhua {
		return fmt.Sprintf("%sr%d", base, tone)
	}
	return fmt.Sprintf("%s%d", base, tone)
}

func buildAcceptedForms(u PhonologyUnit) []string {
	if u.Base == "" {
		return nil
	}
	tones := []int{u.SpokenTone}
	if u.LexicalTone != 0 && u.LexicalTone != u.SpokenTone {
		tones = append(tones, u.LexicalTone)
	}
	// Neutral tone variants of 一/不 only if originally 1/4
	if u.Hanzi == "一" {
		if u.SpokenTone != 1 {
			tones = appendUniqueInt(tones, 1)
		}
	}
	if u.Hanzi == "不" {
		if u.SpokenTone != 4 {
			tones = appendUniqueInt(tones, 4)
		}
	}

	var forms []string
	seen := make(map[string]struct{}, 10)
	add := func(s string) {
		if s == "" {
			return
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			forms = append(forms, s)
		}
	}

	for _, t := range tones {
		if u.IsErhua {
			add(fmt.Sprintf("%sr%d", u.Base, t))
			add(fmt.Sprintf("%s%dr", u.Base, t))
			add(fmt.Sprintf("%s%dr5", u.Base, t))
			add(fmt.Sprintf("%s%der5", u.Base, t))
			add(fmt.Sprintf("%s%der2", u.Base, t))
		} else {
			add(fmt.Sprintf("%s%d", u.Base, t))
		}
	}
	return forms
}

func appendUniqueInt(s []int, v int) []int {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

// CheckTypingAnswer validates a user's Hanzi or numbered-Pinyin typing attempt against
// the sentence's Mainland Putonghua phonology (including tone sandhi and erhua).
func CheckTypingAnswer(expectedText, userInput string, engine *dictionary.Engine, known *dictionary.UserKnownSnapshot) TypingCheckResult {
	if engine != nil {
		expectedText = engine.ToSimplified(expectedText)
	}
	phon := BuildSentencePhonology(expectedText, engine, known)
	res := TypingCheckResult{
		ExpectedHanzi:    expectedText,
		ExpectedPinyin:   phon.DisplayPinyinMarks,
		ExpectedNumbered: phon.DisplayPinyinNumbered,
		SandhiNotes:      phon.SandhiNotes,
	}

	trimmed := strings.TrimSpace(userInput)
	if trimmed == "" {
		res.InputMode = "pinyin"
		res.FeedbackPT = "Digite a frase em Hanzi ou em Pinyin com números (ex.: wo3 xiang3 qu4)."
		return res
	}

	userHanzi := domain.ExtractHanziRunes(trimmed)
	if len(userHanzi) > 0 {
		if engine != nil {
			userHanzi = domain.ExtractHanziRunes(engine.ToSimplified(trimmed))
		}
		res.InputMode = "hanzi"
		return checkHanziTyping(expectedText, userHanzi, engine, res)
	}

	res.InputMode = "pinyin"
	return checkPinyinTyping(phon, trimmed, res)
}

func checkHanziTyping(expectedText string, gotRunes []rune, engine *dictionary.Engine, res TypingCheckResult) TypingCheckResult {
	expRunes := domain.ExtractHanziRunes(expectedText)
	maxLen := len(expRunes)
	if len(gotRunes) > maxLen {
		maxLen = len(gotRunes)
	}

	allOK := len(expRunes) > 0
	diff := make([]TypingDiffItem, 0, maxLen)
	for i := 0; i < maxLen; i++ {
		switch {
		case i >= len(expRunes):
			allOK = false
			diff = append(diff, TypingDiffItem{Got: string(gotRunes[i]), Status: "extra"})
		case i >= len(gotRunes):
			allOK = false
			diff = append(diff, TypingDiffItem{Expected: string(expRunes[i]), Status: "missing"})
		default:
			eLit := string(expRunes[i])
			gLit := string(gotRunes[i])
			matched := eLit == gLit
			if !matched && engine != nil {
				// Accept Traditional variant of the expected Hanzi
				if _, hl, _, ok := engine.LookupWord(eLit, nil); ok && len(hl) > 0 {
					if hl[0].Traditional == gLit || hl[0].Literal == gLit {
						matched = true
					}
				}
			}
			if matched {
				diff = append(diff, TypingDiffItem{Expected: eLit, Got: gLit, Status: "ok"})
			} else {
				allOK = false
				diff = append(diff, TypingDiffItem{Expected: eLit, Got: gLit, Status: "wrong"})
			}
		}
	}

	res.Diff = diff
	res.Correct = allOK
	if allOK {
		res.FeedbackPT = "✓ Perfeito em Hanzi!"
	} else {
		res.FeedbackPT = "✗ Confira os caracteres destacados abaixo."
	}
	return res
}

type parsedUserToken struct {
	raw     string
	base    string
	tone    int
	isErhua bool
	hasTone bool
}

func checkPinyinTyping(phon SentencePhonology, rawInput string, res TypingCheckResult) TypingCheckResult {
	userToks, hasAnyDigit := tokenizeUserNumberedPinyin(rawInput)
	if len(userToks) == 0 {
		res.FeedbackPT = "Use letras e números dos tons (1–5) em cada sílaba, ex.: wo3 xiang3 qu4."
		return res
	}

	needsDigits := false
	for _, u := range phon.Units {
		if u.SpokenTone >= 1 && u.SpokenTone <= 4 {
			needsDigits = true
			break
		}
	}
	if needsDigits && !hasAnyDigit {
		res.FeedbackPT = "Use os números dos tons (1–5) em cada sílaba, ex.: wo3 xiang3 qu4 (ou digite em Hanzi)."
		for _, u := range phon.Units {
			res.Diff = append(res.Diff, TypingDiffItem{
				Expected: u.SpokenNumbered,
				Got:      "",
				Status:   "wrong_tone",
			})
		}
		return res
	}

	allOK := len(phon.Units) > 0
	ui := 0
	for ei, exp := range phon.Units {
		if ui >= len(userToks) {
			allOK = false
			res.Diff = append(res.Diff, TypingDiffItem{
				Expected: exp.SpokenNumbered,
				Got:      "",
				Status:   "missing",
			})
			continue
		}

		// Collapse separated erhua input (e.g. "na3" + "er5"/"r5"/"er2") if expected is erhua.
		cand := userToks[ui]
		consumed := 1
		if exp.IsErhua && !cand.isErhua && ui+1 < len(userToks) {
			next := userToks[ui+1]
			if next.base == "er" || next.base == "r" {
				cand = parsedUserToken{
					raw:     cand.raw + next.raw,
					base:    cand.base,
					tone:    cand.tone,
					isErhua: true,
					hasTone: cand.hasTone,
				}
				consumed = 2
			}
		}
		ui += consumed

		if !cand.hasTone {
			allOK = false
			res.Diff = append(res.Diff, TypingDiffItem{
				Expected: exp.SpokenNumbered,
				Got:      cand.raw,
				Status:   "wrong_tone",
			})
			continue
		}

		candStr := cand.raw
		if matchesAny(candStr, exp.AcceptedForms) {
			res.Diff = append(res.Diff, TypingDiffItem{
				Expected: exp.SpokenNumbered,
				Got:      cand.raw,
				Status:   "ok",
			})
			continue
		}

		allOK = false
		if cand.base == exp.Base && cand.isErhua == exp.IsErhua {
			res.Diff = append(res.Diff, TypingDiffItem{
				Expected: exp.SpokenNumbered,
				Got:      cand.raw,
				Status:   "wrong_tone",
			})
		} else if ei >= 0 {
			res.Diff = append(res.Diff, TypingDiffItem{
				Expected: exp.SpokenNumbered,
				Got:      cand.raw,
				Status:   "wrong",
			})
		}
	}

	for ui < len(userToks) {
		allOK = false
		res.Diff = append(res.Diff, TypingDiffItem{
			Got:    userToks[ui].raw,
			Status: "extra",
		})
		ui++
	}

	res.Correct = allOK
	if allOK {
		res.FeedbackPT = "✓ Pronúncia Putonghua exata!"
	} else {
		res.FeedbackPT = "✗ Quase! Veja sílaba por sílaba onde o som ou o tom divergiu."
	}
	return res
}

func tokenizeUserNumberedPinyin(raw string) ([]parsedUserToken, bool) {
	norm := strings.NewReplacer("ü", "u:", "Ü", "u:", "v", "u:", "V", "u:").Replace(strings.ToLower(raw))
	runes := []rune(norm)
	var out []parsedUserToken
	hasDigit := false

	i := 0
	for i < len(runes) {
		if !isPinyinBaseRune(runes[i]) && !(runes[i] >= '1' && runes[i] <= '5') {
			i++
			continue
		}

		start := i
		for i < len(runes) && isPinyinBaseRune(runes[i]) {
			i++
		}
		if i == start {
			// stray digit without preceding letters
			i++
			continue
		}
		letters := string(runes[start:i])
		tone := 0
		hasTone := false
		if i < len(runes) && runes[i] >= '1' && runes[i] <= '5' {
			tone = int(runes[i] - '0')
			hasTone = true
			hasDigit = true
			i++
		}

		// Handle "na3r" or "na3r5"
		suffixEr := ""
		if hasTone && i < len(runes) && runes[i] == 'r' {
			isErSuffix := i+1 >= len(runes) || !isPinyinVowelOrColon(runes[i+1])
			if isErSuffix {
				suffixEr = "r"
				i++
				if i < len(runes) && runes[i] == '5' {
					suffixEr = "r5"
					i++
				}
			}
		}

		if !hasTone {
			// Keep chunk un-numbered so missing-tone feedback triggers clearly
			out = append(out, parsedUserToken{
				raw:     letters,
				base:    letters,
				tone:    0,
				hasTone: false,
			})
			continue
		}

		rawTok := fmt.Sprintf("%s%d%s", letters, tone, suffixEr)
		base := letters
		isErhua := suffixEr != ""
		if !isErhua && strings.HasSuffix(letters, "r") && letters != "er" && letters != "r" && len(letters) >= 3 {
			base = strings.TrimSuffix(letters, "r")
			isErhua = true
		}

		out = append(out, parsedUserToken{
			raw:     rawTok,
			base:    base,
			tone:    tone,
			isErhua: isErhua,
			hasTone: true,
		})
	}
	return out, hasDigit
}

func splitNumberedSyllables(num string) []string {
	var out []string
	for _, f := range strings.Fields(strings.ToLower(strings.TrimSpace(num))) {
		f = strings.NewReplacer("ü", "u:", "v", "u:").Replace(f)
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func parseSingleSyllable(raw string) (base string, tone int, isErhua bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.NewReplacer("ü", "u:", "v", "u:").Replace(s)
	if s == "" {
		return "", 5, false
	}
	last := s[len(s)-1]
	if last >= '1' && last <= '5' {
		tone = int(last - '0')
		base = s[:len(s)-1]
	} else {
		tone = 5
		base = s
	}
	if strings.HasSuffix(base, "r") && base != "er" && base != "r" && len(base) >= 3 {
		base = strings.TrimSuffix(base, "r")
		isErhua = true
	}
	return base, tone, isErhua
}

func matchesAny(cand string, accepted []string) bool {
	for _, a := range accepted {
		if cand == a {
			return true
		}
	}
	return false
}

func isPinyinBaseRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || r == ':'
}

func isPinyinVowelOrColon(r rune) bool {
	switch r {
	case 'a', 'e', 'i', 'o', 'u', ':':
		return true
	default:
		return false
	}
}

func hasPunctuation(s string) bool {
	for _, r := range s {
		if unicode.IsPunct(r) || r == '\n' {
			return true
		}
	}
	return false
}

func isChineseDigit(r rune) bool {
	switch r {
	case '零', '一', '二', '两', '三', '四', '五', '六', '七', '八', '九', '十', '百', '千', '万', '亿':
		return true
	default:
		return false
	}
}
