package dictionary

import (
	"strings"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

// curatedTradPhrases handles contextual Traditional->Simplified rules and
// protects valid Simplified words that happen to contain ambiguous Traditional-looking glyphs.
var curatedTradPhrases = map[string]string{
	"頭髮":  "头发",
	"發現":  "发现",
	"出發":  "出发",
	"發生":  "发生",
	"發展":  "发展",
	"乾淨":  "干净",
	"餅乾":  "饼干",
	"以後":  "以后",
	"後來":  "后来",
	"皇后":  "皇后",
	"裡面":  "里面",
	"這裡":  "这里",
	"哪裡":  "哪里",
	"那裡":  "那里",
	"什麼":  "什么",
	"為什麼": "为什么",
	"台灣":  "台湾",
	"臺灣":  "台湾",
	"圖書館": "图书馆",
	"喜歡":  "喜欢",
	"怎麼":  "怎么",
	"沒關係": "没关系",
	"對不起": "对不起",
	"請問":  "请问",
	"謝謝":  "谢谢",
	// Dual-script identity guards so single-char fallbacks (著->着, 乾->干) do not alter valid Simplified words.
	"著名": "著名",
	"著作": "著作",
	"著者": "著者",
	"名著": "名著",
	"原著": "原著",
	"巨著": "巨著",
	"合著": "合著",
	"专著": "专著",
	"專著": "专著",
	"译著": "译著",
	"譯著": "译著",
	"编著": "编著",
	"編著": "编著",
	"显著": "显著",
	"顯著": "显著",
	"土著": "土著",
	"著称": "著称",
	"著稱": "著称",
	"卓著": "卓著",
	"乾坤": "乾坤",
	"乾隆": "乾隆",
}

// curatedTradChars covers high-frequency Traditional glyphs that may not appear in single-rune CEDICT rows
// or appear with contextual homographs whose exceptions are guarded by curatedTradPhrases.
var curatedTradChars = map[rune]rune{
	'這': '这', '來': '来', '說': '说', '時': '时', '為': '为', '爲': '为',
	'嗎': '吗', '們': '们', '個': '个', '學': '学', '體': '体', '躰': '体',
	'愛': '爱', '開': '开', '門': '门', '車': '车', '書': '书', '買': '买',
	'賣': '卖', '電': '电', '話': '话', '語': '语', '見': '见', '覺': '觉',
	'發': '发', '髮': '发', '乾': '干', '幹': '干', '後': '后', '裡': '里',
	'裏': '里', '臺': '台', '檯': '台', '颱': '台', '麼': '么', '沒': '没',
	'對': '对', '謝': '谢', '請': '请', '問': '问', '聽': '听', '讀': '读',
	'寫': '写', '給': '给', '讓': '让', '還': '还', '過': '过', '進': '进',
	'點': '点', '現': '现', '經': '经', '會': '会', '應': '应', '該': '该',
	'當': '当', '從': '从', '與': '与', '無': '无', '將': '将', '著': '着',
	'樣': '样', '種': '种', '間': '间', '題': '题', '難': '难', '東': '东',
	'長': '长', '張': '张', '國': '国', '圖': '图', '館': '馆', '飯': '饭',
	'麵': '面', '魚': '鱼', '鳥': '鸟', '馬': '马', '風': '风', '雲': '云',
	'飛': '飞', '機': '机', '場': '场', '氣': '气', '熱': '热', '歲': '岁',
	'幾': '几', '兩': '两', '萬': '万', '錢': '钱', '塊': '块', '銀': '银',
	'號': '号', '網': '网', '視': '视', '樂': '乐', '歡': '欢', '興': '兴',
	'認': '认', '識': '识', '練': '练', '習': '习', '準': '准', '備': '备',
	'幫': '帮', '關': '关', '係': '系', '繫': '系', '結': '结', '實': '实',
	'際': '际', '確': '确', '選': '选', '變': '变', '產': '产', '業': '业',
	'務': '务', '員': '员', '師': '师', '醫': '医', '藥': '药', '頭': '头',
	'臉': '脸', '腳': '脚', '腦': '脑', '衛': '卫', '潔': '洁', '淨': '净',
	'濕': '湿', '滿': '满', '漢': '汉', '灣': '湾', '廣': '广', '華': '华',
	'術': '术', '藝': '艺', '樓': '楼', '層': '层', '橋': '桥', '郵': '邮',
	'區': '区', '環': '环', '園': '园', '樹': '树', '葉': '叶', '雞': '鸡',
	'豬': '猪', '貓': '猫', '鮮': '鲜', '餓': '饿', '飽': '饱', '飲': '饮',
	'湯': '汤', '煙': '烟', '菸': '烟', '燈': '灯', '燒': '烧', '盤': '盘',
	'鍋': '锅', '櫃': '柜', '傘': '伞', '褲': '裤', '襪': '袜', '裝': '装',
	'顏': '颜', '寶': '宝', '貴': '贵', '窮': '穷', '費': '费', '貨': '货',
	'資': '资', '財': '财', '規': '规', '條': '条', '約': '约', '協': '协',
	'議': '议', '論': '论', '談': '谈', '評': '评', '價': '价', '證': '证',
	'據': '据', '錄': '录', '檔': '档', '報': '报', '紙': '纸', '雜': '杂',
	'聞': '闻', '傳': '传', '達': '达', '運': '运', '轉': '转', '動': '动',
	'續': '续', '斷': '断', '絕': '绝', '離': '离', '閉': '闭', '鎖': '锁',
	'緊': '紧', '鬆': '松', '寬': '宽', '軟': '软', '圓': '圆', '彎': '弯',
	'淺': '浅', '濃': '浓', '響': '响', '聲': '声', '亂': '乱', '煩': '烦',
	'憂': '忧', '慮': '虑', '驚': '惊', '嚇': '吓', '憤': '愤', '戀': '恋',
	'禮': '礼', '節': '节', '慶': '庆', '賀': '贺', '紀': '纪', '歷': '历',
	'統': '统', '誰': '谁', '於': '于', '餘': '余', '範': '范', '錶': '表',
	'緻': '致', '眾': '众', '衆': '众', '羣': '群', '線': '线', '綫': '线',
	'夠': '够', '眞': '真', '敎': '教',
}

func (e *Engine) buildTradToSimpLocked(hanzi []domain.Hanzi, vocabs []domain.VocabItem, cedict []domain.CedictEntry) {
	e.tradPhraseMap = make(map[string]string, len(curatedTradPhrases)+len(vocabs)+len(cedict)/4)
	e.tradCharMap = make(map[rune]rune, len(curatedTradChars)+1024)
	e.tradMaxLen = 2

	for k, v := range curatedTradPhrases {
		e.tradPhraseMap[k] = v
		if l := utf8.RuneCountInString(k); l > e.tradMaxLen {
			e.tradMaxLen = l
		}
	}

	seenAsSimplified := make(map[rune]bool, 8192)
	markSimp := func(s string) {
		for _, r := range s {
			if domain.IsHanzi(r) {
				seenAsSimplified[r] = true
			}
		}
	}
	for _, h := range hanzi {
		markSimp(h.Literal)
	}
	for _, v := range vocabs {
		markSimp(v.Simplified)
	}
	for _, c := range cedict {
		markSimp(c.Simplified)
	}

	votes := make(map[rune]map[rune]int, 4096)
	addVote := func(trad, simp rune, weight int) {
		if trad == simp || !domain.IsHanzi(trad) || !domain.IsHanzi(simp) {
			return
		}
		m := votes[trad]
		if m == nil {
			m = make(map[rune]int, 2)
			votes[trad] = m
		}
		m[simp] += weight
	}

	for _, h := range hanzi {
		if h.Traditional == "" || h.Traditional == h.Literal {
			continue
		}
		tr := []rune(h.Traditional)
		sr := []rune(h.Literal)
		if len(tr) == 1 && len(sr) == 1 {
			addVote(tr[0], sr[0], 5)
		}
	}

	processPair := func(trad, simp string, phrasePriority bool, weight int) {
		if trad == "" || simp == "" || trad == simp {
			return
		}
		tr := []rune(trad)
		sr := []rune(simp)
		if len(tr) != len(sr) {
			return
		}
		if len(tr) >= 2 && len(tr) <= 12 {
			if _, exists := e.tradPhraseMap[trad]; !exists || phrasePriority {
				if _, curated := curatedTradPhrases[trad]; !curated {
					e.tradPhraseMap[trad] = simp
					if len(tr) > e.tradMaxLen {
						e.tradMaxLen = len(tr)
					}
				}
			}
		}
		for i := range tr {
			addVote(tr[i], sr[i], weight)
		}
	}

	// Process CC-CEDICT first, then curated HSK vocab with higher precedence.
	for _, c := range cedict {
		processPair(c.Traditional, c.Simplified, false, 1)
	}
	for _, v := range vocabs {
		processPair(v.Traditional, v.Simplified, true, 4)
	}

	// Only auto-map runes that are strictly Traditional (never appear as a Simplified character in corpus).
	for trad, counts := range votes {
		if seenAsSimplified[trad] {
			continue
		}
		var bestSimp rune
		bestVotes := -1
		for simp, w := range counts {
			if w > bestVotes {
				bestVotes = w
				bestSimp = simp
			}
		}
		if bestSimp != 0 {
			e.tradCharMap[trad] = bestSimp
		}
	}

	for trad, simp := range curatedTradChars {
		e.tradCharMap[trad] = simp
	}
}

func (e *Engine) registerTradPhraseLocked(trad, simp string) {
	if trad == "" || simp == "" || trad == simp {
		return
	}
	tr := []rune(trad)
	sr := []rune(simp)
	if len(tr) != len(sr) {
		return
	}
	if len(tr) >= 2 && len(tr) <= 12 {
		if _, curated := curatedTradPhrases[trad]; !curated {
			e.tradPhraseMap[trad] = simp
			if len(tr) > e.tradMaxLen {
				e.tradMaxLen = len(tr)
			}
		}
	}
	if len(tr) == 1 {
		if _, ok := e.tradCharMap[tr[0]]; !ok {
			e.tradCharMap[tr[0]] = sr[0]
		}
	}
}

// ToSimplified converts Traditional Chinese words and characters inside text to Mainland Simplified Chinese.
// Context-sensitive multi-character phrases and identity guards take precedence over single-character mapping.
func (e *Engine) ToSimplified(text string) string {
	if e == nil || text == "" {
		return text
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	runes := []rune(text)
	n := len(runes)
	var b strings.Builder
	b.Grow(len(text))

	for i := 0; i < n; {
		r := runes[i]
		if !domain.IsHanzi(r) {
			b.WriteRune(r)
			i++
			continue
		}

		maxLen := e.tradMaxLen
		if n-i < maxLen {
			maxLen = n - i
		}
		matched := false
		for l := maxLen; l >= 2; l-- {
			sub := string(runes[i : i+l])
			if repl, ok := e.tradPhraseMap[sub]; ok {
				b.WriteString(repl)
				i += l
				matched = true
				break
			}
		}
		if matched {
			continue
		}

		if jp, ok := jpShinjitaiMap[r]; ok {
			b.WriteRune(jp.Simp)
		} else if repl, ok := e.tradCharMap[r]; ok {
			b.WriteRune(repl)
		} else {
			b.WriteRune(r)
		}
		i++
	}
	return b.String()
}
