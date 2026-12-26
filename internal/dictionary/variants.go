package dictionary

import (
	"strings"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

// ScriptVariantKind classifies whether a lookup query uses Traditional Chinese or Japanese Shinjitai forms.
type ScriptVariantKind string

const (
	VariantNone        ScriptVariantKind = ""
	VariantTraditional ScriptVariantKind = "traditional"
	VariantJapanese    ScriptVariantKind = "japanese"
	VariantMixed       ScriptVariantKind = "mixed"
)

// CharVariantMapping records one non-Simplified character and its equivalent Mainland Simplified (and optional Traditional) form.
type CharVariantMapping struct {
	Original    string            `json:"original"`
	Simplified  string            `json:"simplified"`
	Traditional string            `json:"traditional,omitempty"`
	Kind        ScriptVariantKind `json:"kind"`
}

// ScriptVariantInfo summarizes variant normalization for a query or surface string.
type ScriptVariantInfo struct {
	Original   string               `json:"original"`
	Simplified string               `json:"simplified"`
	Kind       ScriptVariantKind    `json:"kind"`
	LabelPT    string               `json:"label_pt,omitempty"`
	Mappings   []CharVariantMapping `json:"mappings,omitempty"`
}

type jpVariantEntry struct {
	Simp rune
	Trad rune
}

// jpShinjitaiMap maps common Japanese Jōyō Kanji Shinjitai and variant glyphs whose Unicode codepoint
// differs from both Mainland Simplified Chinese and standard Traditional Chinese (or from SC==TC).
// Shared SC/JP glyphs (e.g. 国, 学, 体, 来, 恋) and standard TC glyphs (e.g. 並, 偽, 漢, 館, 顔)
// as well as valid SC characters (e.g. 芸, 弁, 浜) are intentionally excluded.
var jpShinjitaiMap = map[rune]jpVariantEntry{
	'亜': {Simp: '亚', Trad: '亞'},
	'悪': {Simp: '恶', Trad: '惡'},
	'圧': {Simp: '压', Trad: '壓'},
	'囲': {Simp: '围', Trad: '圍'},
	'為': {Simp: '为', Trad: '為'},
	'壱': {Simp: '壹', Trad: '壹'},
	'栄': {Simp: '荣', Trad: '榮'},
	'円': {Simp: '圆', Trad: '圓'},
	'塩': {Simp: '盐', Trad: '鹽'},
	'奥': {Simp: '奥', Trad: '奧'},
	'応': {Simp: '应', Trad: '應'},
	'欧': {Simp: '欧', Trad: '歐'},
	'殴': {Simp: '殴', Trad: '毆'},
	'穏': {Simp: '稳', Trad: '穩'},
	'仮': {Simp: '假', Trad: '假'},
	'価': {Simp: '价', Trad: '價'},
	'画': {Simp: '画', Trad: '畫'},
	'会': {Simp: '会', Trad: '會'},
	'絵': {Simp: '绘', Trad: '繪'},
	'拡': {Simp: '扩', Trad: '擴'},
	'覚': {Simp: '觉', Trad: '覺'},
	'楽': {Simp: '乐', Trad: '樂'},
	'陥': {Simp: '陷', Trad: '陷'},
	'渇': {Simp: '渴', Trad: '渴'},
	'巻': {Simp: '卷', Trad: '卷'},
	'寛': {Simp: '宽', Trad: '寬'},
	'勧': {Simp: '劝', Trad: '勸'},
	'歓': {Simp: '欢', Trad: '歡'},
	'観': {Simp: '观', Trad: '觀'},
	'気': {Simp: '气', Trad: '氣'},
	'帰': {Simp: '归', Trad: '歸'},
	'犠': {Simp: '牺', Trad: '犧'},
	'戯': {Simp: '戏', Trad: '戲'},
	'拠': {Simp: '据', Trad: '據'},
	'挙': {Simp: '举', Trad: '舉'},
	'暁': {Simp: '晓', Trad: '曉'},
	'勲': {Simp: '勋', Trad: '勳'},
	'薫': {Simp: '熏', Trad: '薰'},
	'渓': {Simp: '溪', Trad: '溪'},
	'経': {Simp: '经', Trad: '經'},
	'軽': {Simp: '轻', Trad: '輕'},
	'掲': {Simp: '揭', Trad: '揭'},
	'蛍': {Simp: '萤', Trad: '螢'},
	'鶏': {Simp: '鸡', Trad: '雞'},
	'検': {Simp: '检', Trad: '檢'},
	'剣': {Simp: '剑', Trad: '劍'},
	'圏': {Simp: '圈', Trad: '圈'},
	'権': {Simp: '权', Trad: '權'},
	'厳': {Simp: '严', Trad: '嚴'},
	'広': {Simp: '广', Trad: '廣'},
	'黒': {Simp: '黑', Trad: '黑'},
	'歳': {Simp: '岁', Trad: '歲'},
	'済': {Simp: '济', Trad: '濟'},
	'斎': {Simp: '斋', Trad: '齋'},
	'剤': {Simp: '剂', Trad: '劑'},
	'雑': {Simp: '杂', Trad: '雜'},
	'産': {Simp: '产', Trad: '產'},
	'桟': {Simp: '栈', Trad: '棧'},
	'残': {Simp: '残', Trad: '殘'},
	'歯': {Simp: '齿', Trad: '齒'},
	'児': {Simp: '儿', Trad: '兒'},
	'辞': {Simp: '辞', Trad: '辭'},
	'湿': {Simp: '湿', Trad: '濕'},
	'実': {Simp: '实', Trad: '實'},
	'釈': {Simp: '释', Trad: '釋'},
	'従': {Simp: '从', Trad: '從'},
	'渋': {Simp: '涩', Trad: '澀'},
	'獣': {Simp: '兽', Trad: '獸'},
	'縦': {Simp: '纵', Trad: '縱'},
	'処': {Simp: '处', Trad: '處'},
	'証': {Simp: '证', Trad: '證'},
	'称': {Simp: '称', Trad: '稱'},
	'焼': {Simp: '烧', Trad: '燒'},
	'乗': {Simp: '乘', Trad: '乘'},
	'剰': {Simp: '剩', Trad: '剩'},
	'浄': {Simp: '净', Trad: '淨'},
	'畳': {Simp: '叠', Trad: '疊'},
	'嬢': {Simp: '娘', Trad: '孃'},
	'譲': {Simp: '让', Trad: '讓'},
	'醸': {Simp: '酿', Trad: '釀'},
	'嘱': {Simp: '嘱', Trad: '囑'},
	'慎': {Simp: '慎', Trad: '愼'},
	'粋': {Simp: '粹', Trad: '粹'},
	'酔': {Simp: '醉', Trad: '醉'},
	'穂': {Simp: '穗', Trad: '穗'},
	'図': {Simp: '图', Trad: '圖'},
	'瀬': {Simp: '濑', Trad: '瀨'},
	'摂': {Simp: '摄', Trad: '攝'},
	'節': {Simp: '节', Trad: '節'},
	'銭': {Simp: '钱', Trad: '錢'},
	'繊': {Simp: '纤', Trad: '纖'},
	'専': {Simp: '专', Trad: '專'},
	'戦': {Simp: '战', Trad: '戰'},
	'禅': {Simp: '禅', Trad: '禪'},
	'挿': {Simp: '插', Trad: '插'},
	'巣': {Simp: '巢', Trad: '巢'},
	'捜': {Simp: '搜', Trad: '搜'},
	'総': {Simp: '总', Trad: '總'},
	'騒': {Simp: '骚', Trad: '騷'},
	'増': {Simp: '增', Trad: '增'},
	'蔵': {Simp: '藏', Trad: '藏'},
	'臓': {Simp: '脏', Trad: '臟'},
	'続': {Simp: '续', Trad: '續'},
	'荘': {Simp: '庄', Trad: '莊'},
	'対': {Simp: '对', Trad: '對'},
	'帯': {Simp: '带', Trad: '帶'},
	'滝': {Simp: '泷', Trad: '瀧'},
	'択': {Simp: '择', Trad: '擇'},
	'沢': {Simp: '泽', Trad: '澤'},
	'単': {Simp: '单', Trad: '單'},
	'弾': {Simp: '弹', Trad: '彈'},
	'団': {Simp: '团', Trad: '團'},
	'鋳': {Simp: '铸', Trad: '鑄'},
	'庁': {Simp: '厅', Trad: '廳'},
	'徴': {Simp: '征', Trad: '徵'},
	'聴': {Simp: '听', Trad: '聽'},
	'鎮': {Simp: '镇', Trad: '鎮'},
	'逓': {Simp: '递', Trad: '遞'},
	'鉄': {Simp: '铁', Trad: '鐵'},
	'転': {Simp: '转', Trad: '轉'},
	'伝': {Simp: '传', Trad: '傳'},
	'闘': {Simp: '斗', Trad: '鬥'},
	'徳': {Simp: '德', Trad: '德'},
	'読': {Simp: '读', Trad: '讀'},
	'呑': {Simp: '吞', Trad: '吞'},
	'縄': {Simp: '绳', Trad: '繩'},
	'弐': {Simp: '贰', Trad: '貳'},
	'悩': {Simp: '恼', Trad: '惱'},
	'脳': {Simp: '脑', Trad: '腦'},
	'廃': {Simp: '废', Trad: '廢'},
	'拝': {Simp: '拜', Trad: '拜'},
	'売': {Simp: '卖', Trad: '賣'},
	'抜': {Simp: '拔', Trad: '拔'},
	'発': {Simp: '发', Trad: '發'},
	'髪': {Simp: '发', Trad: '髮'},
	'払': {Simp: '拂', Trad: '拂'},
	'仏': {Simp: '佛', Trad: '佛'},
	'変': {Simp: '变', Trad: '變'},
	'辺': {Simp: '边', Trad: '邊'},
	'歩': {Simp: '步', Trad: '步'},
	'舗': {Simp: '铺', Trad: '鋪'},
	'毎': {Simp: '每', Trad: '每'},
	'満': {Simp: '满', Trad: '滿'},
	'麺': {Simp: '面', Trad: '麵'},
	'黙': {Simp: '默', Trad: '默'},
	'戻': {Simp: '戾', Trad: '戾'},
	'訳': {Simp: '译', Trad: '譯'},
	'薬': {Simp: '药', Trad: '藥'},
	'揺': {Simp: '摇', Trad: '搖'},
	'様': {Simp: '样', Trad: '樣'},
	'謡': {Simp: '谣', Trad: '謠'},
	'頼': {Simp: '赖', Trad: '賴'},
	'竜': {Simp: '龙', Trad: '龍'},
	'猟': {Simp: '猎', Trad: '獵'},
	'緑': {Simp: '绿', Trad: '綠'},
	'涙': {Simp: '泪', Trad: '淚'},
	'霊': {Simp: '灵', Trad: '靈'},
	'暦': {Simp: '历', Trad: '曆'},
	'歴': {Simp: '历', Trad: '歷'},
	'齢': {Simp: '龄', Trad: '齡'},
	'隣': {Simp: '邻', Trad: '鄰'},
	'錬': {Simp: '炼', Trad: '鍊'},
	'労': {Simp: '劳', Trad: '勞'},
	'録': {Simp: '录', Trad: '錄'},
	'恵': {Simp: '惠', Trad: '惠'},
	'駅': {Simp: '驿', Trad: '驛'},
	'桜': {Simp: '樱', Trad: '櫻'},
	'氷': {Simp: '冰', Trad: '冰'},
}

func init() {
	// Remove any entry whose key equals its own Simplified or standard Traditional form.
	for k, v := range jpShinjitaiMap {
		if k == v.Simp || (v.Trad != 0 && k == v.Trad) {
			delete(jpShinjitaiMap, k)
		}
	}
}

// AnalyzeScriptVariant inspects text for Traditional Chinese and Japanese Shinjitai characters
// and returns the normalized Mainland Simplified text along with per-character annotations.
func (e *Engine) AnalyzeScriptVariant(text string) ScriptVariantInfo {
	if e == nil || text == "" {
		return ScriptVariantInfo{Original: text, Simplified: text}
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.analyzeScriptVariantLocked(text)
}

func (e *Engine) analyzeScriptVariantLocked(text string) ScriptVariantInfo {
	runes := []rune(text)
	n := len(runes)
	var b strings.Builder
	b.Grow(len(text))

	var mappings []CharVariantMapping
	seenMap := make(map[rune]struct{}, 8)
	hasTrad := false
	hasJP := false

	recordMapping := func(orig, simp, trad rune, kind ScriptVariantKind) {
		if orig == simp {
			return
		}
		if kind == VariantJapanese {
			hasJP = true
		} else if kind == VariantTraditional {
			hasTrad = true
		}
		if _, seen := seenMap[orig]; seen {
			return
		}
		seenMap[orig] = struct{}{}
		tradStr := ""
		if trad != 0 && trad != orig && trad != simp {
			tradStr = string(trad)
		}
		mappings = append(mappings, CharVariantMapping{
			Original:    string(orig),
			Simplified:  string(simp),
			Traditional: tradStr,
			Kind:        kind,
		})
	}

	for i := 0; i < n; {
		r := runes[i]
		if !domain.IsHanzi(r) {
			b.WriteRune(r)
			i++
			continue
		}

		// 1. Check multi-character Traditional phrases and identity guards first.
		maxLen := e.tradMaxLen
		if n-i < maxLen {
			maxLen = n - i
		}
		matchedPhrase := false
		for l := maxLen; l >= 2; l-- {
			sub := string(runes[i : i+l])
			if repl, ok := e.tradPhraseMap[sub]; ok {
				b.WriteString(repl)
				replRunes := []rune(repl)
				if len(replRunes) == l {
					for k := 0; k < l; k++ {
						if runes[i+k] != replRunes[k] {
							recordMapping(runes[i+k], replRunes[k], runes[i+k], VariantTraditional)
						}
					}
				}
				i += l
				matchedPhrase = true
				break
			}
		}
		if matchedPhrase {
			continue
		}

		// 2. Check unambiguous Japanese Shinjitai / variant kanji.
		if jp, ok := jpShinjitaiMap[r]; ok {
			b.WriteRune(jp.Simp)
			recordMapping(r, jp.Simp, jp.Trad, VariantJapanese)
			i++
			continue
		}

		// 3. Check Traditional Chinese single-character mapping.
		if repl, ok := e.tradCharMap[r]; ok && repl != r {
			b.WriteRune(repl)
			recordMapping(r, repl, r, VariantTraditional)
			i++
			continue
		}
		if h, ok := e.hanziByTrad[string(r)]; ok && h.Literal != "" && h.Literal != string(r) {
			hr := []rune(h.Literal)
			if len(hr) == 1 {
				b.WriteRune(hr[0])
				recordMapping(r, hr[0], r, VariantTraditional)
				i++
				continue
			}
		}

		b.WriteRune(r)
		i++
	}

	info := ScriptVariantInfo{
		Original:   text,
		Simplified: b.String(),
		Mappings:   mappings,
	}
	switch {
	case hasTrad && hasJP:
		info.Kind = VariantMixed
		info.LabelPT = "Versão tradicional e japonesa"
	case hasJP:
		info.Kind = VariantJapanese
		info.LabelPT = "Versão japonesa (Shinjitai)"
	case hasTrad:
		info.Kind = VariantTraditional
		info.LabelPT = "Versão tradicional"
	default:
		info.Kind = VariantNone
	}
	return info
}
