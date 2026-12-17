package dictionary

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

// IMECandidate represents a ranked Pinyin -> Hanzi suggestion returned by the built-in offline IME.
type IMECandidate struct {
	Text     string `json:"text"`
	Pinyin   string `json:"pinyin"`
	Meaning  string `json:"meaning,omitempty"`
	Consumed int    `json:"consumed"`
	Source   string `json:"source"` // "known" | "hsk" | "hanzi" | "cedict" | "composed"
	Score    int    `json:"-"`
}

type imeRecord struct {
	text        string
	pinyinMarks string
	pinyinTones string // tone digits per syllable, e.g. "3" or "12"
	meaning     string
	hskLevelMin int16
	baseScore   int
	source      string
}

// commonSingleHanziList ranks ~240 high-frequency everyday Simplified Hanzi so single-syllable
// IME lookups ("wo", "ni", "de", "shi", "bu", "le", "ma", "shui", "nv", etc.) feel natural.
var commonSingleHanziList = []string{
	"的", "一", "是", "不", "了", "在", "人", "有", "我", "他",
	"这", "个", "们", "中", "来", "上", "大", "为", "和", "国",
	"地", "到", "以", "说", "时", "要", "就", "出", "会", "可",
	"也", "你", "对", "生", "能", "而", "子", "那", "得", "于",
	"着", "下", "自", "之", "年", "过", "发", "后", "作", "里",
	"用", "道", "行", "所", "然", "家", "种", "事", "成", "方",
	"多", "经", "么", "去", "法", "学", "如", "都", "同", "现",
	"当", "没", "动", "面", "起", "看", "定", "天", "分", "还",
	"进", "好", "小", "部", "其", "些", "主", "样", "理", "心",
	"她", "本", "前", "开", "但", "因", "只", "从", "想", "实",
	"日", "军", "者", "意", "无", "力", "它", "与", "长", "把",
	"机", "十", "民", "第", "公", "此", "已", "工", "使", "情",
	"明", "性", "知", "全", "三", "又", "关", "点", "正", "业",
	"外", "将", "两", "高", "间", "由", "问", "很", "最", "重",
	"并", "物", "手", "应", "战", "向", "头", "文", "体", "政",
	"美", "相", "见", "被", "利", "什", "二", "等", "产", "或",
	"新", "己", "制", "身", "果", "加", "西", "斯", "月", "话",
	"合", "回", "特", "代", "内", "信", "表", "化", "老", "给",
	"世", "位", "次", "度", "门", "任", "常", "先", "海", "通",
	"教", "儿", "原", "东", "声", "提", "立", "及", "比", "员",
	"解", "水", "名", "真", "论", "处", "走", "义", "各", "入",
	"几", "口", "认", "条", "平", "系", "气", "题", "活", "尔",
	"更", "别", "打", "女", "变", "四", "神", "总", "何", "电",
	"数", "安", "少", "报", "才", "结", "反", "受", "目", "太",
	"量", "再", "感", "建", "务", "做", "接", "必", "场", "件",
	"计", "管", "期", "市", "直", "德", "资", "命", "山", "金",
	"指", "克", "许", "统", "区", "保", "至", "队", "形", "社",
	"便", "空", "决", "治", "展", "马", "科", "司", "五", "基",
	"眼", "书", "非", "则", "听", "白", "却", "界", "达", "光",
	"放", "强", "即", "像", "难", "且", "权", "思", "王", "象",
	"完", "设", "式", "色", "路", "记", "南", "品", "住", "告",
	"类", "求", "据", "程", "北", "边", "死", "张", "该", "交",
	"规", "万", "取", "拉", "格", "望", "觉", "术", "领", "共",
	"确", "传", "师", "观", "清", "今", "切", "院", "让", "识",
	"候", "带", "导", "争", "运", "笑", "飞", "风", "步", "改",
	"收", "根", "干", "造", "言", "联", "持", "组", "每", "济",
	"车", "亲", "极", "林", "服", "快", "办", "议", "往", "元",
	"英", "士", "证", "近", "失", "转", "夫", "令", "准", "布",
	"始", "怎", "呢", "存", "未", "远", "叫", "台", "单", "影",
	"具", "罗", "字", "爱", "击", "流", "备", "兵", "连", "调",
	"深", "商", "算", "质", "团", "红", "破", "吗", "吧", "啊",
	"哪", "谁", "睡", "喝", "吃", "买", "卖", "茶", "饭", "钱",
	"绿", "旅", "妈", "爸", "哥", "姐", "弟", "妹", "朋", "友",
	"喜", "欢", "校", "狗", "猫", "鱼", "鸟", "花", "雨", "雪",
	"冷", "热", "忙", "累", "饿", "渴", "病", "痛", "唱", "跳",
	"画", "写", "读", "玩", "坐", "跑", "穿", "洗", "拿", "送",
	"借", "换", "帮", "找", "忘", "懂", "错",
}

var commonSingleHanziBonus = func() map[string]int {
	m := make(map[string]int, len(commonSingleHanziList))
	total := len(commonSingleHanziList)
	for i, ch := range commonSingleHanziList {
		if _, exists := m[ch]; !exists {
			// Earlier characters receive up to +450 bonus.
			m[ch] = 150 + ((total - i) * 300 / total)
		}
	}
	return m
}()

// normalizeIMEPinyinKey turns diacritic or numbered Pinyin into lowercase ASCII keys.
// primaryKey preserves 'v' for 'ü' (standard Mainland IME: nv -> 女, lv -> 绿/旅).
// altUKey replaces 'v' with 'u' as a fallback key when different from primaryKey.
// tones contains one digit ('1'-'5') per syllable when available.
func normalizeIMEPinyinKey(raw string) (primaryKey string, altUKey string, tones string) {
	if raw == "" {
		return "", "", ""
	}
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.NewReplacer("u:", "v", "ü", "v").Replace(s)

	var prim strings.Builder
	var alt strings.Builder
	var toneBuf strings.Builder
	prim.Grow(len(s))
	alt.Grow(len(s))

	curTone := byte(0)
	hasLetters := false
	flushTone := func() {
		if !hasLetters {
			return
		}
		if curTone == 0 {
			curTone = '5'
		}
		toneBuf.WriteByte(curTone)
		curTone = 0
		hasLetters = false
	}

	for _, r := range s {
		if info, ok := markToBaseTone[r]; ok {
			base := unicode.ToLower(info.base)
			if base == 'ü' {
				prim.WriteByte('v')
				alt.WriteByte('u')
			} else {
				prim.WriteRune(base)
				alt.WriteRune(base)
			}
			curTone = byte('0' + info.tone)
			hasLetters = true
			continue
		}
		if r >= 'a' && r <= 'z' {
			prim.WriteRune(r)
			if r == 'v' {
				alt.WriteByte('u')
			} else {
				alt.WriteRune(r)
			}
			hasLetters = true
			continue
		}
		if r >= '1' && r <= '5' {
			if hasLetters {
				curTone = byte(r)
				flushTone()
			}
			continue
		}
		if r == ' ' || r == '\'' || r == '-' || r == '/' || r == ',' {
			flushTone()
		}
	}
	flushTone()

	pk := prim.String()
	ak := alt.String()
	if ak == pk {
		ak = ""
	}
	return pk, ak, toneBuf.String()
}

func (e *Engine) buildIMEIndexLocked(hanzi []domain.Hanzi, vocabs []domain.VocabItem, cedict []domain.CedictEntry) {
	e.imeByPinyin = make(map[string][]imeRecord, len(hanzi)+len(vocabs)+len(cedict)/2)

	addRec := func(key string, rec imeRecord) {
		if key == "" || len(key) > 32 || rec.text == "" {
			return
		}
		list := e.imeByPinyin[key]
		for i := range list {
			if list[i].text == rec.text {
				if rec.baseScore > list[i].baseScore {
					list[i] = rec
				}
				return
			}
		}
		e.imeByPinyin[key] = append(list, rec)
	}

	// 1. Single Hanzi
	for _, h := range hanzi {
		if h.Literal == "" {
			continue
		}
		mean := ""
		if len(h.MeaningsEN) > 0 {
			mean = h.MeaningsEN[0]
		}
		score := 420 + hskBoost(h.HSKLevelMin) + commonSingleHanziBonus[h.Literal]
		for idx, py := range h.PinyinReadings {
			pk, ak, tones := normalizeIMEPinyinKey(py)
			s := score
			if idx > 0 {
				s -= 40
			}
			rec := imeRecord{
				text:        h.Literal,
				pinyinMarks: py,
				pinyinTones: tones,
				meaning:     mean,
				hskLevelMin: h.HSKLevelMin,
				baseScore:   s,
				source:      "hanzi",
			}
			addRec(pk, rec)
			if ak != "" {
				recAlt := rec
				recAlt.baseScore -= 25
				addRec(ak, recAlt)
			}
		}
	}

	// 2. Curated HSK Vocabulary
	for _, v := range vocabs {
		e.addVocabIMERecordLocked(v, addRec)
	}

	// 3. CC-CEDICT Simplified entries
	for _, c := range cedict {
		if c.Simplified == "" || len(domain.ExtractHanziRunes(c.Simplified)) == 0 {
			continue
		}
		rc := utf8.RuneCountInString(c.Simplified)
		if rc > 6 {
			continue
		}
		rawPy := c.PinyinNumbered
		if rawPy == "" {
			rawPy = c.PinyinMarks
		}
		pk, ak, tones := normalizeIMEPinyinKey(rawPy)
		if pk == "" {
			continue
		}
		mean := ""
		if len(c.Definitions) > 0 {
			mean = c.Definitions[0]
		}
		score := 300
		if rc == 1 {
			score += commonSingleHanziBonus[c.Simplified]
		} else if rc == 2 {
			score += 90
		} else if rc <= 4 {
			score += 50
		}
		lowerMean := strings.ToLower(mean)
		if strings.HasPrefix(lowerMean, "surname ") || strings.Contains(lowerMean, "old variant of") || strings.Contains(lowerMean, "variant of") {
			score -= 180
		}
		rec := imeRecord{
			text:        c.Simplified,
			pinyinMarks: c.PinyinMarks,
			pinyinTones: tones,
			meaning:     mean,
			baseScore:   score,
			source:      "cedict",
		}
		addRec(pk, rec)
		if ak != "" {
			recAlt := rec
			recAlt.baseScore -= 25
			addRec(ak, recAlt)
		}
	}

	// Sort each bucket by baseScore desc and cap per-key list so runtime lookup stays sub-millisecond.
	e.imeKeys = make([]string, 0, len(e.imeByPinyin))
	for k, list := range e.imeByPinyin {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].baseScore != list[j].baseScore {
				return list[i].baseScore > list[j].baseScore
			}
			return list[i].text < list[j].text
		})
		if len(list) > 40 {
			list = list[:40]
		}
		e.imeByPinyin[k] = list
		e.imeKeys = append(e.imeKeys, k)
	}
	sort.Strings(e.imeKeys)
}

func (e *Engine) addVocabIMERecordLocked(v domain.VocabItem, addRec func(string, imeRecord)) {
	if v.Simplified == "" || len(domain.ExtractHanziRunes(v.Simplified)) == 0 {
		return
	}
	rawPy := v.PinyinNumbered
	if rawPy == "" {
		rawPy = v.Pinyin
	}
	pk, ak, tones := normalizeIMEPinyinKey(rawPy)
	if pk == "" {
		return
	}
	mean := ""
	if len(v.MeaningsPT) > 0 {
		mean = v.MeaningsPT[0]
	} else if len(v.MeaningsEN) > 0 {
		mean = v.MeaningsEN[0]
	}
	rc := utf8.RuneCountInString(v.Simplified)
	score := 560 + hskBoost(v.HSKLevelMin)
	if rc == 1 {
		score += commonSingleHanziBonus[v.Simplified]
	} else if rc == 2 {
		score += 120
	} else if rc <= 4 {
		score += 70
	}
	pyMarks := v.Pinyin
	if pyMarks == "" {
		pyMarks = NumberedToMarks(v.PinyinNumbered)
	}
	rec := imeRecord{
		text:        v.Simplified,
		pinyinMarks: pyMarks,
		pinyinTones: tones,
		meaning:     mean,
		hskLevelMin: v.HSKLevelMin,
		baseScore:   score,
		source:      "hsk",
	}
	addRec(pk, rec)
	if ak != "" {
		recAlt := rec
		recAlt.baseScore -= 25
		addRec(ak, recAlt)
	}
}

func (e *Engine) registerVocabIMELocked(v domain.VocabItem) {
	if e.imeByPinyin == nil {
		return
	}
	addedNewKey := false
	addRec := func(key string, rec imeRecord) {
		if key == "" || len(key) > 32 || rec.text == "" {
			return
		}
		list, exists := e.imeByPinyin[key]
		if !exists {
			addedNewKey = true
		}
		for i := range list {
			if list[i].text == rec.text {
				if rec.baseScore > list[i].baseScore {
					list[i] = rec
				}
				return
			}
		}
		list = append(list, rec)
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].baseScore > list[j].baseScore
		})
		e.imeByPinyin[key] = list
	}
	e.addVocabIMERecordLocked(v, addRec)
	if addedNewKey {
		e.imeKeys = make([]string, 0, len(e.imeByPinyin))
		for k := range e.imeByPinyin {
			e.imeKeys = append(e.imeKeys, k)
		}
		sort.Strings(e.imeKeys)
	}
}

func hskBoost(level int16) int {
	switch level {
	case 1:
		return 600
	case 2:
		return 500
	case 3:
		return 400
	case 4:
		return 300
	case 5:
		return 200
	case 6:
		return 100
	case 7:
		return 50
	default:
		return 0
	}
}

func parseIMEQuery(raw string) (cleanRaw string, letters string, toneDigits string) {
	var rawBuf strings.Builder
	var letBuf strings.Builder
	var digBuf strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if r >= 'a' && r <= 'z' {
			rawBuf.WriteRune(r)
			letBuf.WriteRune(r)
		} else if r >= '1' && r <= '5' {
			rawBuf.WriteRune(r)
			digBuf.WriteRune(r)
		} else if r == '\'' {
			rawBuf.WriteRune(r)
		}
	}
	return rawBuf.String(), letBuf.String(), digBuf.String()
}

// IMECandidates returns ranked Simplified Hanzi/word candidates for a raw Pinyin buffer.
// Supports exact matches, O(log N) prefix completions, tone-digit filtering, user-known boosting,
// and greedy multi-word composition with partial-chunk candidates.
func (e *Engine) IMECandidates(rawQuery string, known *UserKnownSnapshot, limit int) []IMECandidate {
	if e == nil {
		return nil
	}
	if limit <= 0 {
		limit = 9
	} else if limit > 15 {
		limit = 15
	}

	cleanRaw, baseKey, toneFilter := parseIMEQuery(rawQuery)
	if baseKey == "" {
		return nil
	}
	consumedFull := len(cleanRaw)

	e.mu.RLock()
	defer e.mu.RUnlock()

	scoreRec := func(rec imeRecord, bonus int) (int, string) {
		sc := rec.baseScore + bonus
		src := rec.source
		if known != nil {
			if _, ok := known.VocabBySimplified[rec.text]; ok {
				sc += 900
				src = "known"
			} else if utf8.RuneCountInString(rec.text) == 1 {
				if _, ok := known.Hanzi[rec.text]; ok {
					sc += 750
					src = "known"
				}
			}
		}
		if toneFilter != "" && rec.pinyinTones != "" {
			if rec.pinyinTones == toneFilter {
				sc += 700
			} else if strings.HasPrefix(rec.pinyinTones, toneFilter) {
				sc += 350
			} else {
				sc -= 500
			}
		}
		return sc, src
	}

	bestByText := make(map[string]IMECandidate, limit*3)
	pushCand := func(c IMECandidate) {
		if c.Text == "" {
			return
		}
		if prev, ok := bestByText[c.Text]; !ok || c.Score > prev.Score {
			bestByText[c.Text] = c
		}
	}

	// 1. Exact matches for full baseKey
	exactList := e.imeByPinyin[baseKey]
	for _, rec := range exactList {
		sc, src := scoreRec(rec, 1200)
		pushCand(IMECandidate{
			Text:     rec.text,
			Pinyin:   rec.pinyinMarks,
			Meaning:  rec.meaning,
			Consumed: consumedFull,
			Source:   src,
			Score:    sc,
		})
	}

	// 2. Prefix completion via binary search on sorted imeKeys (e.g. "zhongg" -> "中国")
	if len(baseKey) >= 2 && len(e.imeKeys) > 0 {
		startIdx := sort.SearchStrings(e.imeKeys, baseKey)
		scanned := 0
		for i := startIdx; i < len(e.imeKeys) && scanned < 60; i++ {
			k := e.imeKeys[i]
			if !strings.HasPrefix(k, baseKey) {
				break
			}
			scanned++
			if k == baseKey {
				continue
			}
			extraLen := len(k) - len(baseKey)
			if extraLen > 8 {
				continue
			}
			list := e.imeByPinyin[k]
			capN := 3
			if len(list) < capN {
				capN = len(list)
			}
			for j := 0; j < capN; j++ {
				rec := list[j]
				sc, src := scoreRec(rec, 400-extraLen*35)
				pushCand(IMECandidate{
					Text:     rec.text,
					Pinyin:   rec.pinyinMarks,
					Meaning:  rec.meaning,
					Consumed: consumedFull,
					Source:   src,
					Score:    sc,
				})
			}
		}
	}

	// 3. Multi-word greedy composition & first-chunk candidates when typing phrases (e.g. "woxihuan")
	if len(baseKey) >= 3 && len(exactList) == 0 {
		if compText, compPy, compConsumed := e.composeGreedyLocked(baseKey, known); compText != "" {
			consumed := consumedFull
			if compConsumed < len(baseKey) {
				consumed = mapBaseLenToCleanRaw(cleanRaw, compConsumed)
			}
			pushCand(IMECandidate{
				Text:     compText,
				Pinyin:   compPy,
				Meaning:  "frase composta",
				Consumed: consumed,
				Source:   "composed",
				Score:    2400,
			})
		}

		// Also offer partial prefix word candidates so the user can commit chunk-by-chunk (e.g. "wo" -> "我").
		maxPref := len(baseKey) - 1
		if maxPref > 12 {
			maxPref = 12
		}
		for l := maxPref; l >= 1; l-- {
			sub := baseKey[:l]
			list := e.imeByPinyin[sub]
			if len(list) == 0 {
				continue
			}
			partConsumed := mapBaseLenToCleanRaw(cleanRaw, l)
			capN := 4
			if len(list) < capN {
				capN = len(list)
			}
			for j := 0; j < capN; j++ {
				rec := list[j]
				sc, src := scoreRec(rec, 250+l*40)
				pushCand(IMECandidate{
					Text:     rec.text,
					Pinyin:   rec.pinyinMarks,
					Meaning:  rec.meaning,
					Consumed: partConsumed,
					Source:   src,
					Score:    sc,
				})
			}
			if l >= 2 {
				break
			}
		}
	}

	out := make([]IMECandidate, 0, len(bestByText))
	for _, c := range bestByText {
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Text < out[j].Text
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (e *Engine) composeGreedyLocked(baseKey string, known *UserKnownSnapshot) (string, string, int) {
	var textParts []string
	var pyParts []string
	pos := 0
	chunks := 0

	for pos < len(baseKey) && chunks < 10 {
		maxLen := len(baseKey) - pos
		if maxLen > 16 {
			maxLen = 16
		}
		bestLen := 0
		var bestRec imeRecord
		bestScore := -1

		for l := maxLen; l >= 1; l-- {
			sub := baseKey[pos : pos+l]
			list := e.imeByPinyin[sub]
			if len(list) == 0 {
				continue
			}
			top := list[0]
			topSc := top.baseScore
			if known != nil {
				for _, cand := range list {
					sc := cand.baseScore
					if _, ok := known.VocabBySimplified[cand.text]; ok {
						sc += 900
					} else if utf8.RuneCountInString(cand.text) == 1 {
						if _, ok := known.Hanzi[cand.text]; ok {
							sc += 750
						}
					}
					if sc > topSc {
						topSc = sc
						top = cand
					}
				}
			}
			bestLen = l
			bestRec = top
			bestScore = topSc
			break
		}

		if bestLen == 0 || bestScore < 0 {
			break
		}
		textParts = append(textParts, bestRec.text)
		if bestRec.pinyinMarks != "" {
			pyParts = append(pyParts, bestRec.pinyinMarks)
		}
		pos += bestLen
		chunks++
	}

	if chunks < 2 {
		return "", "", 0
	}
	return strings.Join(textParts, ""), strings.Join(pyParts, " "), pos
}

func mapBaseLenToCleanRaw(cleanRaw string, letterCount int) int {
	seen := 0
	for i := 0; i < len(cleanRaw); i++ {
		c := cleanRaw[i]
		if c >= 'a' && c <= 'z' {
			seen++
			if seen == letterCount {
				j := i + 1
				for j < len(cleanRaw) && ((cleanRaw[j] >= '1' && cleanRaw[j] <= '5') || cleanRaw[j] == '\'') {
					j++
				}
				return j
			}
		}
	}
	return len(cleanRaw)
}
