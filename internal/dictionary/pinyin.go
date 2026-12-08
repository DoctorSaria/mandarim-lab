package dictionary

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

var toneTable = map[rune][5]rune{
	'a': {'a', 'ā', 'á', 'ǎ', 'à'},
	'e': {'e', 'ē', 'é', 'ě', 'è'},
	'i': {'i', 'ī', 'í', 'ǐ', 'ì'},
	'o': {'o', 'ō', 'ó', 'ǒ', 'ò'},
	'u': {'u', 'ū', 'ú', 'ǔ', 'ù'},
	'ü': {'ü', 'ǖ', 'ǘ', 'ǚ', 'ǜ'},
	'A': {'A', 'Ā', 'Á', 'Ǎ', 'À'},
	'E': {'E', 'Ē', 'É', 'Ě', 'È'},
	'I': {'I', 'Ī', 'Í', 'Ǐ', 'Ì'},
	'O': {'O', 'Ō', 'Ó', 'Ǒ', 'Ò'},
	'U': {'U', 'Ū', 'Ú', 'Ǔ', 'Ù'},
	'Ü': {'Ü', 'Ǖ', 'Ǘ', 'Ǚ', 'Ǜ'},
}

var markToBaseTone = func() map[rune]struct {
	base rune
	tone int
} {
	m := make(map[rune]struct {
		base rune
		tone int
	})
	for base, forms := range toneTable {
		for t := 1; t <= 4; t++ {
			m[forms[t]] = struct {
				base rune
				tone int
			}{base: base, tone: t}
		}
	}
	return m
}()

// NumberedToMarks converts numbered Pinyin (CC-CEDICT style, e.g. "zhong1 guo2", "lu:4", "nv3")
// into diacritic tone marks (e.g. "zhōng guó", "lǜ", "nǚ").
func NumberedToMarks(s string) string {
	var out strings.Builder
	out.Grow(len(s))

	runes := []rune(s)
	i := 0
	for i < len(runes) {
		if !isPinyinLetter(runes[i]) {
			out.WriteRune(runes[i])
			i++
			continue
		}

		start := i
		for i < len(runes) {
			if isPinyinLetter(runes[i]) {
				i++
				continue
			}
			// Handle "u:" / "U:" inside a syllable
			if runes[i] == ':' && i > start && (runes[i-1] == 'u' || runes[i-1] == 'U') {
				i++
				continue
			}
			break
		}

		syllable := string(runes[start:i])
		tone := 0
		if i < len(runes) && runes[i] >= '1' && runes[i] <= '5' {
			tone = int(runes[i] - '0')
			i++
		}

		out.WriteString(applyToneToSyllable(syllable, tone))
	}

	return out.String()
}

func isPinyinLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == 'ü' || r == 'Ü' || r == 'ê' || r == 'Ê'
}

func applyToneToSyllable(syllable string, tone int) string {
	normalized := strings.NewReplacer("u:", "ü", "U:", "Ü", "v", "ü", "V", "Ü").Replace(syllable)
	if tone == 0 || tone == 5 {
		return normalized
	}

	sr := []rune(normalized)
	targetIdx := findToneVowelIndex(sr)
	if targetIdx < 0 {
		return normalized
	}

	if forms, ok := toneTable[sr[targetIdx]]; ok {
		sr[targetIdx] = forms[tone]
	}
	return string(sr)
}

func findToneVowelIndex(sr []rune) int {
	for i, r := range sr {
		if r == 'a' || r == 'A' {
			return i
		}
	}
	for i, r := range sr {
		if r == 'e' || r == 'E' {
			return i
		}
	}
	for i := 0; i < len(sr)-1; i++ {
		if (sr[i] == 'o' || sr[i] == 'O') && (sr[i+1] == 'u' || sr[i+1] == 'U') {
			return i
		}
	}
	lastVowel := -1
	for i, r := range sr {
		switch r {
		case 'i', 'I', 'o', 'O', 'u', 'U', 'ü', 'Ü':
			lastVowel = i
		}
	}
	return lastVowel
}

// validPinyinSyllables stores canonical lowercase Mandarin syllables (with "u:" for ü).
var validPinyinSyllables = buildValidSyllableSet()

func buildValidSyllableSet() map[string]struct{} {
	list := []string{
		"a", "ai", "an", "ang", "ao",
		"ba", "bai", "ban", "bang", "bao", "bei", "ben", "beng", "bi", "bian", "biao", "bie", "bin", "bing", "bo", "bu",
		"ca", "cai", "can", "cang", "cao", "ce", "cei", "cen", "ceng", "cha", "chai", "chan", "chang", "chao", "che", "chen", "cheng", "chi", "chong", "chou", "chu", "chua", "chuai", "chuan", "chuang", "chui", "chun", "chuo", "ci", "cong", "cou", "cu", "cuan", "cui", "cun", "cuo",
		"da", "dai", "dan", "dang", "dao", "de", "dei", "den", "deng", "di", "dia", "dian", "diao", "die", "ding", "diu", "dong", "dou", "du", "duan", "dui", "dun", "duo",
		"e", "ei", "en", "eng", "er",
		"fa", "fan", "fang", "fei", "fen", "feng", "fiao", "fo", "fou", "fu",
		"ga", "gai", "gan", "gang", "gao", "ge", "gei", "gen", "geng", "gong", "gou", "gu", "gua", "guai", "guan", "guang", "gui", "gun", "guo",
		"ha", "hai", "han", "hang", "hao", "he", "hei", "hen", "heng", "hm", "hng", "hong", "hou", "hu", "hua", "huai", "huan", "huang", "hui", "hun", "huo",
		"ji", "jia", "jian", "jiang", "jiao", "jie", "jin", "jing", "jiong", "jiu", "ju", "juan", "jue", "jun",
		"ka", "kai", "kan", "kang", "kao", "ke", "kei", "ken", "keng", "kong", "kou", "ku", "kua", "kuai", "kuan", "kuang", "kui", "kun", "kuo",
		"la", "lai", "lan", "lang", "lao", "le", "lei", "leng", "li", "lia", "lian", "liang", "liao", "lie", "lin", "ling", "liu", "lo", "long", "lou", "lu", "lu:", "luan", "lu:e", "lun", "luo",
		"m", "ma", "mai", "man", "mang", "mao", "me", "mei", "men", "meng", "mi", "mian", "miao", "mie", "min", "ming", "miu", "mo", "mou", "mu",
		"n", "na", "nai", "nan", "nang", "nao", "ne", "nei", "nen", "neng", "ng", "ni", "nian", "niang", "niao", "nie", "nin", "ning", "niu", "nong", "nou", "nu", "nu:", "nuan", "nu:e", "nuo",
		"o", "ou",
		"pa", "pai", "pan", "pang", "pao", "pei", "pen", "peng", "pi", "pian", "piao", "pie", "pin", "ping", "po", "pou", "pu",
		"qi", "qia", "qian", "qiang", "qiao", "qie", "qin", "qing", "qiong", "qiu", "qu", "quan", "que", "qun",
		"r", "ran", "rang", "rao", "re", "ren", "reng", "ri", "rong", "rou", "ru", "rua", "ruan", "rui", "run", "ruo",
		"sa", "sai", "san", "sang", "sao", "se", "sei", "sen", "seng", "sha", "shai", "shan", "shang", "shao", "she", "shei", "shen", "sheng", "shi", "shou", "shu", "shua", "shuai", "shuan", "shuang", "shui", "shun", "shuo", "si", "song", "sou", "su", "suan", "sui", "sun", "suo",
		"ta", "tai", "tan", "tang", "tao", "te", "tei", "teng", "ti", "tian", "tiao", "tie", "ting", "tong", "tou", "tu", "tuan", "tui", "tun", "tuo",
		"wa", "wai", "wan", "wang", "wei", "wen", "weng", "wo", "wu",
		"xi", "xia", "xian", "xiang", "xiao", "xie", "xin", "xing", "xiong", "xiu", "xu", "xuan", "xue", "xun",
		"ya", "yan", "yang", "yao", "ye", "yi", "yin", "ying", "yo", "yong", "you", "yu", "yuan", "yue", "yun",
		"za", "zai", "zan", "zang", "zao", "ze", "zei", "zen", "zeng", "zha", "zhai", "zhan", "zhang", "zhao", "zhe", "zhei", "zhen", "zheng", "zhi", "zhong", "zhou", "zhu", "zhua", "zhuai", "zhuan", "zhuang", "zhui", "zhun", "zhuo", "zi", "zong", "zou", "zu", "zuan", "zui", "zun", "zuo",
	}
	set := make(map[string]struct{}, len(list))
	for _, s := range list {
		set[s] = struct{}{}
	}
	return set
}

// MarksToNumbered converts tone-marked Pinyin (including concatenated forms like "fāzhǎn" or "wǒmen")
// into space-separated numbered Pinyin (e.g. "fa1 zhan3", "wo3 men5").
func MarksToNumbered(s string) string {
	var syllables []string
	// Split on non-pinyin separators (spaces, apostrophes, hyphens, middle dots, commas)
	var chunk strings.Builder
	flushChunk := func() {
		if chunk.Len() == 0 {
			return
		}
		syllables = append(syllables, segmentMarkedWord(chunk.String())...)
		chunk.Reset()
	}

	for _, r := range s {
		if isPinyinLetter(r) || r == ':' || (r >= '1' && r <= '5') {
			chunk.WriteRune(r)
		} else {
			if _, ok := markToBaseTone[r]; ok {
				chunk.WriteRune(r)
			} else {
				flushChunk()
			}
		}
	}
	flushChunk()
	return strings.Join(syllables, " ")
}

type baseCharTone struct {
	ch   string
	tone int
}

func segmentMarkedWord(word string) []string {
	// Convert word into slice of base ASCII units (ü -> "u:") and per-unit tone
	var units []baseCharTone
	for _, r := range word {
		lr := unicode.ToLower(r)
		if info, ok := markToBaseTone[lr]; ok {
			if info.base == 'ü' {
				units = append(units, baseCharTone{ch: "u:", tone: info.tone})
			} else {
				units = append(units, baseCharTone{ch: string(info.base), tone: info.tone})
			}
			continue
		}
		if lr == 'ü' || lr == 'v' {
			units = append(units, baseCharTone{ch: "u:", tone: 0})
			continue
		}
		if lr == 'ê' {
			units = append(units, baseCharTone{ch: "e", tone: 0})
			continue
		}
		if lr >= '1' && lr <= '5' && len(units) > 0 {
			units[len(units)-1].tone = int(lr - '0')
			continue
		}
		if lr >= 'a' && lr <= 'z' {
			units = append(units, baseCharTone{ch: string(lr), tone: 0})
		}
	}

	if len(units) == 0 {
		return nil
	}

	// DP / greedy segmentation preferring valid syllables and checking remainder validity.
	memo := make(map[int][]string)
	var solve func(pos int) ([]string, bool)
	solve = func(pos int) ([]string, bool) {
		if pos == len(units) {
			return nil, true
		}
		if cached, ok := memo[pos]; ok {
			return cached, cached != nil
		}

		// Try longest syllable first (max length in units is ~6, e.g., "zhuang")
		maxEnd := pos + 7
		if maxEnd > len(units) {
			maxEnd = len(units)
		}
		var candidates []int
		for end := maxEnd; end > pos; end-- {
			var b strings.Builder
			for k := pos; k < end; k++ {
				b.WriteString(units[k].ch)
			}
			if _, ok := validPinyinSyllables[b.String()]; ok {
				candidates = append(candidates, end)
			}
		}

		// Sort longest first (already descending)
		sort.SliceStable(candidates, func(i, j int) bool { return candidates[i] > candidates[j] })

		for _, end := range candidates {
			var b strings.Builder
			tone := 0
			toneCount := 0
			for k := pos; k < end; k++ {
				b.WriteString(units[k].ch)
				if units[k].tone != 0 {
					tone = units[k].tone
					toneCount++
				}
			}
			if toneCount > 1 {
				continue
			}
			rest, ok := solve(end)
			if ok {
				if tone == 0 {
					tone = 5
				}
				res := make([]string, 0, 1+len(rest))
				res = append(res, fmt.Sprintf("%s%d", b.String(), tone))
				res = append(res, rest...)
				memo[pos] = res
				return res, true
			}
		}

		memo[pos] = nil
		return nil, false
	}

	if res, ok := solve(0); ok {
		return res
	}

	// Fallback: emit flattened base string with detected tone
	var b strings.Builder
	tone := 5
	for _, u := range units {
		b.WriteString(u.ch)
		if u.tone != 0 {
			tone = u.tone
		}
	}
	return []string{fmt.Sprintf("%s%d", b.String(), tone)}
}

// SyllableTone represents a single Pinyin syllable with its tone number (1-5).
type SyllableTone struct {
	Text string `json:"text"`
	Tone int    `json:"tone"`
}

// SplitSyllablesWithTones splits Pinyin into per-syllable tone-marked tokens for colored UI rendering.
func SplitSyllablesWithTones(pinyinMarks, pinyinNumbered string) []SyllableTone {
	src := strings.TrimSpace(pinyinNumbered)
	if src == "" {
		src = MarksToNumbered(pinyinMarks)
	}
	if src == "" {
		return []SyllableTone{}
	}

	fields := strings.Fields(src)
	out := make([]SyllableTone, 0, len(fields))
	for _, f := range fields {
		tone := 5
		last := f[len(f)-1]
		if last >= '1' && last <= '5' {
			tone = int(last - '0')
		}
		text := NumberedToMarks(f)
		if text != "" {
			out = append(out, SyllableTone{
				Text: text,
				Tone: tone,
			})
		}
	}
	return out
}

// NormalizePinyinForMatch lowercases Pinyin and strips spaces, apostrophes, and separators
// while keeping tone marks intact so Anki Pinyin matches HTML wrapper spans.
func NormalizePinyinForMatch(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsSpace(r) {
			continue
		}
		switch r {
		case '\'', '’', '-', '·', '.', ',':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
