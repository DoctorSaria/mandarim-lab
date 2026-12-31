// Package coverage evaluates real-world Mandarin reading coverage using
// Zipf-distributed corpus frequency tables for Hanzi and segmented words.
package coverage

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"sync"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

//go:embed data/frequency_corpus.json
var rawCorpusJSON []byte

const (
	curvePlotLeft   = 34.0
	curvePlotTop    = 12.0
	curvePlotWidth  = 374.0
	curvePlotHeight = 114.0

	maxMissingItems = 25
	maxKnownItems   = 18
	nextBatchSize   = 10
)

type rawCorpus struct {
	Source    string          `json:"source"`
	Sentences int             `json:"sentences"`
	HTotal    int             `json:"h_total"`
	WTotal    int             `json:"w_total"`
	H         [][]interface{} `json:"h"`
	W         [][]interface{} `json:"w"`
}

// Entry represents one ranked corpus token (either a single Hanzi or a word).
type Entry struct {
	Text     string
	Rank     int
	Count    int
	SharePct float64
	CumPct   float64
	Band     string
}

// FreqItem is a user-contextualized frequency entry with SRS status and dictionary metadata.
type FreqItem struct {
	Text       string  `json:"text"`
	Rank       int     `json:"rank"`
	Count      int     `json:"count"`
	SharePct   float64 `json:"share_pct"`
	CumPct     float64 `json:"cum_pct"`
	Band       string  `json:"band"`
	Pinyin     string  `json:"pinyin,omitempty"`
	Meaning    string  `json:"meaning,omitempty"`
	HSKLevel   int16   `json:"hsk_level,omitempty"`
	CardStatus string  `json:"card_status"`
}

// Milestone represents a cumulative reading coverage target.
type Milestone struct {
	TargetPct    float64 `json:"target_pct"`
	TitlePT      string  `json:"title_pt"`
	SubtitlePT   string  `json:"subtitle_pt"`
	Reached      bool    `json:"reached"`
	ProgressPct  float64 `json:"progress_pct"`
	RemainingPct float64 `json:"remaining_pct"`
	ItemsNeeded  int     `json:"items_needed"`
}

// BandProgress summarizes user mastery within a frequency rank band.
type BandProgress struct {
	Label          string  `json:"label"`
	StartRank      int     `json:"start_rank"`
	EndRank        int     `json:"end_rank"`
	TotalItems     int     `json:"total_items"`
	KnownItems     int     `json:"known_items"`
	LearningItems  int     `json:"learning_items"`
	BandWeightPct  float64 `json:"band_weight_pct"`
	KnownWeightPct float64 `json:"known_weight_pct"`
	CompletionPct  float64 `json:"completion_pct"`
}

// CurvePoint is a pre-projected coordinate for the inline SVG Zipf curve (420x150 viewBox).
type CurvePoint struct {
	Rank   int     `json:"rank"`
	CumPct float64 `json:"cum_pct"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
}

// Report aggregates Hanzi and Word coverage metrics for a user snapshot.
type Report struct {
	Source            string  `json:"source"`
	Profile           string  `json:"profile"`
	ProfileLabel      string  `json:"profile_label"`
	ProfileNote       string  `json:"profile_note"`
	SentenceCount     int     `json:"sentence_count"`
	TotalTrackedHanzi int     `json:"total_tracked_hanzi"`
	TotalTrackedWords int     `json:"total_tracked_words"`
	HanziMaxPct       float64 `json:"hanzi_max_pct"`
	WordMaxPct        float64 `json:"word_max_pct"`

	HanziKnownPct         float64        `json:"hanzi_known_pct"`
	HanziLearningPct      float64        `json:"hanzi_learning_pct"`
	HanziTotalActivePct   float64        `json:"hanzi_total_active_pct"`
	HanziKnownCount       int            `json:"hanzi_known_count"`
	HanziLearningCount    int            `json:"hanzi_learning_count"`
	HanziNext10GainPct    float64        `json:"hanzi_next10_gain_pct"`
	HanziCurrentMilestone Milestone      `json:"hanzi_current_milestone"`
	HanziNextMilestone    *Milestone     `json:"hanzi_next_milestone,omitempty"`
	HanziMilestones       []Milestone    `json:"hanzi_milestones"`
	HanziBands            []BandProgress `json:"hanzi_bands"`
	TopMissingHanzi       []FreqItem     `json:"top_missing_hanzi"`
	TopKnownHanzi         []FreqItem     `json:"top_known_hanzi"`
	HanziCurve            []CurvePoint   `json:"hanzi_curve"`
	HanziUserCurveX       float64        `json:"hanzi_user_curve_x"`
	HanziUserCurveY       float64        `json:"hanzi_user_curve_y"`

	WordKnownPct         float64        `json:"word_known_pct"`
	WordLearningPct      float64        `json:"word_learning_pct"`
	WordTotalActivePct   float64        `json:"word_total_active_pct"`
	WordKnownCount       int            `json:"word_known_count"`
	WordLearningCount    int            `json:"word_learning_count"`
	WordNext10GainPct    float64        `json:"word_next10_gain_pct"`
	WordCurrentMilestone Milestone      `json:"word_current_milestone"`
	WordNextMilestone    *Milestone     `json:"word_next_milestone,omitempty"`
	WordMilestones       []Milestone    `json:"word_milestones"`
	WordBands            []BandProgress `json:"word_bands"`
	TopMissingWords      []FreqItem     `json:"top_missing_words"`
	TopKnownWords        []FreqItem     `json:"top_known_words"`
	WordCurve            []CurvePoint   `json:"word_curve"`
	WordUserCurveX       float64        `json:"word_user_curve_x"`
	WordUserCurveY       float64        `json:"word_user_curve_y"`
}

// Index holds the parsed, immutable corpus frequency rankings in memory.
type Index struct {
	source    string
	sentences int
	hTotal    int
	wTotal    int
	hMaxPct   float64
	wMaxPct   float64
	hanzi     []Entry
	words     []Entry
	hanziMap  map[string]Entry
	wordMap   map[string]Entry
	hCurve    []CurvePoint
	wCurve    []CurvePoint
}

var (
	defaultOnce  sync.Once
	defaultIndex *Index
)

// Default returns the lazily initialized embedded frequency corpus index.
func Default() *Index {
	defaultOnce.Do(func() {
		idx, err := Load(rawCorpusJSON)
		if err != nil {
			panic(fmt.Sprintf("coverage: embedded corpus inválido: %v", err))
		}
		defaultIndex = idx
	})
	return defaultIndex
}

// Load parses a compact frequency corpus JSON payload into an Index.
func Load(data []byte) (*Index, error) {
	var raw rawCorpus
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse frequency corpus: %w", err)
	}
	if raw.HTotal <= 0 || raw.WTotal <= 0 {
		return nil, fmt.Errorf("totais inválidos no corpus (h_total=%d, w_total=%d)", raw.HTotal, raw.WTotal)
	}

	hanzi, hMap, hMax := buildEntries(raw.H, raw.HTotal)
	words, wMap, wMax := buildEntries(raw.W, raw.WTotal)

	return &Index{
		source:    raw.Source,
		sentences: raw.Sentences,
		hTotal:    raw.HTotal,
		wTotal:    raw.WTotal,
		hMaxPct:   hMax,
		wMaxPct:   wMax,
		hanzi:     hanzi,
		words:     words,
		hanziMap:  hMap,
		wordMap:   wMap,
		hCurve:    buildCurve(hanzi),
		wCurve:    buildCurve(words),
	}, nil
}

func buildEntries(pairs [][]interface{}, total int) ([]Entry, map[string]Entry, float64) {
	entries := make([]Entry, 0, len(pairs))
	m := make(map[string]Entry, len(pairs))
	cum := 0.0
	for i, p := range pairs {
		if len(p) != 2 {
			continue
		}
		txt, ok1 := p[0].(string)
		cntF, ok2 := p[1].(float64)
		if !ok1 || !ok2 || txt == "" || cntF <= 0 {
			continue
		}
		cnt := int(cntF)
		share := (float64(cnt) / float64(total)) * 100.0
		cum += share
		rank := i + 1
		e := Entry{
			Text:     txt,
			Rank:     rank,
			Count:    cnt,
			SharePct: share,
			CumPct:   cum,
			Band:     bandLabelForRank(rank),
		}
		entries = append(entries, e)
		m[txt] = e
	}
	return entries, m, round2(cum)
}

func bandLabelForRank(rank int) string {
	switch {
	case rank <= 100:
		return "Top 100"
	case rank <= 300:
		return "101–300"
	case rank <= 600:
		return "301–600"
	case rank <= 1000:
		return "601–1.000"
	case rank <= 2000:
		return "1.001–2.000"
	default:
		return "2.001+"
	}
}

type bandDef struct {
	start int
	end   int
	label string
}

var defaultBandDefs = []bandDef{
	{1, 100, "Top 100"},
	{101, 300, "101–300"},
	{301, 600, "301–600"},
	{601, 1000, "601–1.000"},
	{1001, 2000, "1.001–2.000"},
	{2001, 999999, "2.001+"},
}

type milestoneDef struct {
	target   float64
	title    string
	subtitle string
}

var defaultMilestones = []milestoneDef{
	{50, "Primeiros Passos", "Pronomes, verbos essenciais e partículas básicas"},
	{75, "Base do Cotidiano", "Você já capta o assunto geral de frases curtas"},
	{85, "Diálogos Simples", "Conversas do dia a dia e legendas leves começam a fluir"},
	{90, "Leitura Funcional", "Compreende a maioria das frases comuns com pouco dicionário"},
	{95, "Leitura Fluente", "Limiar de leitura confortável (≈ i+1 em textos naturais)"},
	{98, "Domínio Amplo", "Textos, jogos e artigos técnicos com raros desconhecidos"},
	{99, "Quase 100% (Assintótico)", "Restam apenas nomes próprios, jargões e termos raros"},
}

func buildCurve(entries []Entry) []CurvePoint {
	maxRank := len(entries)
	if maxRank == 0 {
		return nil
	}
	sampleRanks := []int{0, 10, 25, 50, 100, 175, 250, 350, 500, 700, 950, 1250, 1600, 2000, 2500, 3200, 4000, 5000}
	points := make([]CurvePoint, 0, len(sampleRanks)+1)
	addedMax := false
	for _, r := range sampleRanks {
		if r > maxRank {
			break
		}
		if r == maxRank {
			addedMax = true
		}
		cum := 0.0
		if r > 0 {
			cum = entries[r-1].CumPct
		}
		points = append(points, CurvePoint{
			Rank:   r,
			CumPct: round2(cum),
			X:      projectX(r, maxRank),
			Y:      projectY(cum),
		})
	}
	if !addedMax {
		cum := entries[maxRank-1].CumPct
		points = append(points, CurvePoint{
			Rank:   maxRank,
			CumPct: round2(cum),
			X:      projectX(maxRank, maxRank),
			Y:      projectY(cum),
		})
	}
	return points
}

func projectX(rank, maxRank int) float64 {
	if maxRank <= 0 {
		return curvePlotLeft
	}
	if rank < 0 {
		rank = 0
	}
	if rank > maxRank {
		rank = maxRank
	}
	return round1(curvePlotLeft + (float64(rank)/float64(maxRank))*curvePlotWidth)
}

func projectY(pct float64) float64 {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return round1(curvePlotTop + curvePlotHeight - (pct/100.0)*curvePlotHeight)
}

// HanziInfo returns corpus frequency metadata for a single Simplified Hanzi.
func (idx *Index) HanziInfo(literal string) (FreqItem, bool) {
	if idx == nil {
		return FreqItem{}, false
	}
	e, ok := idx.hanziMap[literal]
	if !ok {
		return FreqItem{}, false
	}
	return FreqItem{
		Text:     e.Text,
		Rank:     e.Rank,
		Count:    e.Count,
		SharePct: round3(e.SharePct),
		CumPct:   round2(e.CumPct),
		Band:     e.Band,
	}, true
}

// WordInfo returns corpus frequency metadata for a Simplified word.
func (idx *Index) WordInfo(word string) (FreqItem, bool) {
	if idx == nil {
		return FreqItem{}, false
	}
	e, ok := idx.wordMap[word]
	if !ok {
		return FreqItem{}, false
	}
	return FreqItem{
		Text:     e.Text,
		Rank:     e.Rank,
		Count:    e.Count,
		SharePct: round3(e.SharePct),
		CumPct:   round2(e.CumPct),
		Band:     e.Band,
	}, true
}

// TopMissingUntracked returns up to limit highest-frequency items that have no SRS card yet.
// kind must be "hanzi" or "words".
func (idx *Index) TopMissingUntracked(kind string, known *dictionary.UserKnownSnapshot, limit int) []FreqItem {
	if idx == nil || limit <= 0 {
		return nil
	}
	var source []Entry
	if kind == "words" {
		source = idx.words
	} else {
		source = idx.hanzi
	}
	out := make([]FreqItem, 0, limit)
	for _, e := range source {
		status := classifyStatus(kind, e.Text, known)
		if status == "untracked" {
			out = append(out, FreqItem{
				Text:       e.Text,
				Rank:       e.Rank,
				Count:      e.Count,
				SharePct:   round3(e.SharePct),
				CumPct:     round2(e.CumPct),
				Band:       e.Band,
				CardStatus: status,
			})
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// AllHanziRanks returns a copy of the corpus rank map (literal -> 1-based rank).
func (idx *Index) AllHanziRanks() map[string]int {
	if idx == nil {
		return nil
	}
	out := make(map[string]int, len(idx.hanzi))
	for _, e := range idx.hanzi {
		out[e.Text] = e.Rank
	}
	return out
}

// NormalizeProfile sanitizes a corpus profile identifier.
func NormalizeProfile(raw string) string {
	switch raw {
	case "formal", "games":
		return raw
	default:
		return "general"
	}
}

func profileMeta(profile string, customCount int) (label, note string) {
	switch profile {
	case "formal":
		return "Escrita & Formal", "Reponderado para artigos/notícias: atenua pronomes orais e reforça conectivos e termos HSK 4–7."
	case "games":
		if customCount > 0 {
			return "Jogos & RPG", fmt.Sprintf("Prioriza vocabulário gamer/ação/UI + %d frases pessoais suas (Jogos/Leitor).", customCount)
		}
		return "Jogos & RPG", "Prioriza vocabulário gamer/ação/UI/diálogo. Adicione frases de jogos para personalizar ainda mais."
	default:
		return "Conversa & Cotidiano", "Frequência base do corpus Tatoeba Mandarim (diálogos e frases naturais)."
	}
}

// Evaluate computes the complete reading coverage report using the default conversational profile.
func (idx *Index) Evaluate(known *dictionary.UserKnownSnapshot, engine *dictionary.Engine) Report {
	return idx.EvaluateWithProfile(known, engine, "general", nil)
}

// EvaluateWithProfile computes coverage using a corpus profile ("general", "formal", or "games").
func (idx *Index) EvaluateWithProfile(known *dictionary.UserKnownSnapshot, engine *dictionary.Engine, profile string, customTexts []string) Report {
	profile = NormalizeProfile(profile)
	pLabel, pNote := profileMeta(profile, len(customTexts))

	hanziEntries := idx.hanzi
	wordEntries := idx.words
	hCurve := idx.hCurve
	wCurve := idx.wCurve
	hMaxPct := idx.hMaxPct
	wMaxPct := idx.wMaxPct

	if profile != "general" {
		hanziEntries, hMaxPct = idx.buildProfileEntries("hanzi", profile, customTexts, engine)
		wordEntries, wMaxPct = idx.buildProfileEntries("words", profile, customTexts, engine)
		hCurve = buildCurve(hanziEntries)
		wCurve = buildCurve(wordEntries)
	}

	r := Report{
		Source:            idx.source,
		Profile:           profile,
		ProfileLabel:      pLabel,
		ProfileNote:       pNote,
		SentenceCount:     idx.sentences,
		TotalTrackedHanzi: len(hanziEntries),
		TotalTrackedWords: len(wordEntries),
		HanziMaxPct:       hMaxPct,
		WordMaxPct:        wMaxPct,
		HanziCurve:        hCurve,
		WordCurve:         wCurve,
	}

	// Hanzi pass
	hEval := evaluateSeries("hanzi", hanziEntries, known, engine)
	r.HanziKnownPct = round2(hEval.knownPct)
	r.HanziLearningPct = round2(hEval.learningPct)
	r.HanziTotalActivePct = round2(hEval.knownPct + hEval.learningPct)
	r.HanziKnownCount = hEval.knownCount
	r.HanziLearningCount = hEval.learningCount
	r.HanziNext10GainPct = round2(hEval.next10GainPct)
	r.HanziMilestones, r.HanziCurrentMilestone, r.HanziNextMilestone = buildMilestones(hEval.knownPct, hEval.missingShares)
	r.HanziBands = hEval.bands
	r.TopMissingHanzi = hEval.topMissing
	r.TopKnownHanzi = hEval.topKnown
	r.HanziUserCurveX = projectX(hEval.knownCount, len(hanziEntries))
	r.HanziUserCurveY = projectY(hEval.knownPct)

	// Words pass
	wEval := evaluateSeries("words", wordEntries, known, engine)
	r.WordKnownPct = round2(wEval.knownPct)
	r.WordLearningPct = round2(wEval.learningPct)
	r.WordTotalActivePct = round2(wEval.knownPct + wEval.learningPct)
	r.WordKnownCount = wEval.knownCount
	r.WordLearningCount = wEval.learningCount
	r.WordNext10GainPct = round2(wEval.next10GainPct)
	r.WordMilestones, r.WordCurrentMilestone, r.WordNextMilestone = buildMilestones(wEval.knownPct, wEval.missingShares)
	r.WordBands = wEval.bands
	r.TopMissingWords = wEval.topMissing
	r.TopKnownWords = wEval.topKnown
	r.WordUserCurveX = projectX(wEval.knownCount, len(wordEntries))
	r.WordUserCurveY = projectY(wEval.knownPct)

	return r
}

var formalDownweight = map[string]bool{
	"我": true, "你": true, "他": true, "她": true, "们": true, "吗": true, "呢": true, "吧": true, "啊": true, "呀": true,
	"嘛": true, "哦": true, "哈": true, "嗯": true, "咱": true, "咱们": true, "他们": true, "我们": true, "你们": true, "她们": true,
	"谢谢": true, "再见": true, "拜托": true, "喂": true, "嗨": true,
}

var formalUpweight = map[string]bool{
	"因此": true, "然而": true, "但是": true, "虽然": true, "因为": true, "所以": true, "如果": true, "以及": true, "关于": true, "根据": true,
	"对于": true, "进行": true, "实现": true, "发展": true, "研究": true, "问题": true, "社会": true, "经济": true, "政府": true, "国家": true,
	"世界": true, "系统": true, "技术": true, "影响": true, "重要": true, "表示": true, "认为": true, "已经": true, "通过": true, "建立": true,
	"需要": true, "情况": true, "活动": true, "计划": true, "报告": true, "政策": true, "市场": true, "环境": true, "文化": true, "教育": true,
	"数据": true, "分析": true, "管理": true, "其": true, "之": true, "于": true, "为": true, "与": true, "或": true, "并": true,
	"将": true, "被": true, "由": true, "及": true, "则": true, "而": true, "亦": true, "若": true, "需": true, "须": true,
	"应": true, "可": true,
}

var gameBoostTerms = map[string]bool{
	"战": true, "斗": true, "攻": true, "击": true, "防": true, "御": true, "杀": true, "死": true, "血": true, "伤": true,
	"魔": true, "法": true, "技": true, "能": true, "力": true, "量": true, "速": true, "度": true, "级": true, "等": true,
	"升": true, "经": true, "验": true, "任": true, "务": true, "目": true, "标": true, "奖": true, "励": true, "道": true,
	"具": true, "装": true, "备": true, "武": true, "器": true, "剑": true, "盾": true, "护": true, "甲": true, "药": true,
	"金": true, "币": true, "宝": true, "箱": true, "门": true, "关": true, "卡": true, "地": true, "图": true, "城": true,
	"镇": true, "村": true, "队": true, "友": true, "敌": true, "怪": true, "兽": true, "王": true, "龙": true, "神": true,
	"灵": true, "魂": true, "暗": true, "光": true, "火": true, "冰": true, "雷": true, "风": true, "毒": true, "阵": true,
	"符": true, "咒": true, "唤": true, "召": true, "启": true, "动": true, "停": true, "选": true, "择": true, "确": true,
	"认": true, "取": true, "消": true, "返": true, "回": true, "保": true, "存": true, "退": true, "出": true, "继": true,
	"续": true, "胜": true, "利": true, "败": true, "亡": true, "复": true, "活": true, "闪": true, "避": true, "暴": true,
	"控": true, "制": true, "成": true, "就": true, "隐": true, "藏": true, "追": true, "踪": true, "探": true, "索": true,
	"收": true, "集": true, "打": true, "破": true, "战斗": true, "攻击": true, "防御": true, "技能": true, "任务": true, "装备": true,
	"武器": true, "道具": true, "经验": true, "升级": true, "生命": true, "魔法": true, "能量": true, "敌人": true, "队友": true, "世界": true,
	"地图": true, "确认": true, "取消": true, "继续": true, "保存": true, "胜利": true, "失败": true, "复活": true, "探索": true, "收集": true,
	"奖励": true, "目标": true, "危险": true, "保护": true, "开始": true, "结束": true, "力量": true, "速度": true, "记忆": true, "秘密": true,
	"真相": true, "命运": true, "骑士": true, "精灵": true, "英雄": true,
}

func (idx *Index) buildProfileEntries(kind, profile string, customTexts []string, engine *dictionary.Engine) ([]Entry, float64) {
	base := idx.hanzi
	tailReserve := 0.015
	if kind == "words" {
		base = idx.words
		tailReserve = 0.040
	}

	customCounts := make(map[string]int)
	if profile == "games" && len(customTexts) > 0 {
		for _, raw := range customTexts {
			if kind == "hanzi" {
				for _, r := range raw {
					if r >= 0x4E00 && r <= 0x9FFF {
						customCounts[string(r)]++
					}
				}
			} else {
				runes := []rune(raw)
				for i := 0; i < len(runes); {
					if runes[i] < 0x4E00 || runes[i] > 0x9FFF {
						i++
						continue
					}
					matched := ""
					maxL := 6
					if len(runes)-i < maxL {
						maxL = len(runes) - i
					}
					for l := maxL; l >= 1; l-- {
						cand := string(runes[i : i+l])
						if _, ok := idx.wordMap[cand]; ok {
							matched = cand
							break
						}
					}
					if matched != "" {
						customCounts[matched]++
						i += utf8.RuneCountInString(matched)
					} else {
						i++
					}
				}
			}
		}
	}

	type weightedEntry struct {
		text   string
		count  int
		weight float64
	}
	items := make([]weightedEntry, len(base))
	sumW := 0.0
	for i, e := range base {
		w := float64(e.Count)
		switch profile {
		case "formal":
			if formalDownweight[e.Text] {
				w *= 0.38
			} else if formalUpweight[e.Text] {
				w *= 1.65
			}
			if engine != nil {
				if word, hList, _, ok := engine.LookupWord(e.Text, nil); ok {
					lvl := int16(0)
					if kind == "hanzi" && len(hList) > 0 {
						lvl = hList[0].HSKLevelMin
					} else if word != nil {
						lvl = word.HSKLevelMin
					}
					if lvl >= 4 {
						w *= 1.35
					}
				}
			}
		case "games":
			if gameBoostTerms[e.Text] {
				w *= 1.8
			}
			if cc := customCounts[e.Text]; cc > 0 {
				w += float64(cc) * 120.0
			}
		}
		items[i] = weightedEntry{text: e.Text, count: e.Count, weight: w}
		sumW += w
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].weight != items[j].weight {
			return items[i].weight > items[j].weight
		}
		return items[i].count > items[j].count
	})

	totalW := sumW / (1.0 - tailReserve)
	if totalW <= 0 {
		totalW = 1
	}
	out := make([]Entry, len(items))
	cum := 0.0
	for i, it := range items {
		share := (it.weight / totalW) * 100.0
		cum += share
		rank := i + 1
		out[i] = Entry{
			Text:     it.text,
			Rank:     rank,
			Count:    it.count,
			SharePct: share,
			CumPct:   cum,
			Band:     bandLabelForRank(rank),
		}
	}
	return out, round2(cum)
}

type seriesResult struct {
	knownPct      float64
	learningPct   float64
	knownCount    int
	learningCount int
	next10GainPct float64
	missingShares []float64
	bands         []BandProgress
	topMissing    []FreqItem
	topKnown      []FreqItem
}

func evaluateSeries(kind string, entries []Entry, known *dictionary.UserKnownSnapshot, engine *dictionary.Engine) seriesResult {
	res := seriesResult{
		topMissing: make([]FreqItem, 0, maxMissingItems),
		topKnown:   make([]FreqItem, 0, maxKnownItems),
	}

	bands := make([]BandProgress, 0, len(defaultBandDefs))
	for _, bd := range defaultBandDefs {
		if bd.start > len(entries) {
			break
		}
		end := bd.end
		label := bd.label
		if end >= len(entries) {
			end = len(entries)
			if bd.start == 2001 {
				label = fmt.Sprintf("2.001–%s", formatIntBR(end))
			}
		}
		bands = append(bands, BandProgress{
			Label:     label,
			StartRank: bd.start,
			EndRank:   end,
		})
	}

	missingForBatch := 0
	for _, e := range entries {
		status := classifyStatus(kind, e.Text, known)
		bi := bandIndexForRank(e.Rank, len(bands))
		if bi >= 0 {
			bands[bi].TotalItems++
			bands[bi].BandWeightPct += e.SharePct
		}

		switch status {
		case "known":
			res.knownCount++
			res.knownPct += e.SharePct
			if bi >= 0 {
				bands[bi].KnownItems++
				bands[bi].KnownWeightPct += e.SharePct
			}
			if len(res.topKnown) < maxKnownItems {
				res.topKnown = append(res.topKnown, hydrateItem(e, status, kind, known, engine))
			}
		case "learning":
			res.learningCount++
			res.learningPct += e.SharePct
			res.missingShares = append(res.missingShares, e.SharePct)
			if bi >= 0 {
				bands[bi].LearningItems++
			}
			if len(res.topMissing) < maxMissingItems {
				res.topMissing = append(res.topMissing, hydrateItem(e, status, kind, known, engine))
			}
		default: // "new" or "untracked"
			res.missingShares = append(res.missingShares, e.SharePct)
			if missingForBatch < nextBatchSize {
				res.next10GainPct += e.SharePct
				missingForBatch++
			}
			if len(res.topMissing) < maxMissingItems {
				res.topMissing = append(res.topMissing, hydrateItem(e, status, kind, known, engine))
			}
		}
	}

	for i := range bands {
		bands[i].BandWeightPct = round2(bands[i].BandWeightPct)
		bands[i].KnownWeightPct = round2(bands[i].KnownWeightPct)
		if bands[i].TotalItems > 0 {
			bands[i].CompletionPct = round1((float64(bands[i].KnownItems) / float64(bands[i].TotalItems)) * 100.0)
		}
	}
	res.bands = bands
	return res
}

func bandIndexForRank(rank, bandCount int) int {
	for i := 0; i < bandCount && i < len(defaultBandDefs); i++ {
		if rank >= defaultBandDefs[i].start && rank <= defaultBandDefs[i].end {
			return i
		}
	}
	return -1
}

func classifyStatus(kind, text string, known *dictionary.UserKnownSnapshot) string {
	if known == nil {
		return "untracked"
	}
	threshold := known.HanziUnlockMinStab
	if threshold <= 0 {
		threshold = 1.0
	}

	if kind == "hanzi" {
		if c, ok := known.Hanzi[text]; ok {
			return summaryStatus(c, threshold)
		}
		return "untracked"
	}

	// For words, check VocabBySimplified first; for single-character words,
	// also credit mastery of the corresponding Hanzi card.
	best := "untracked"
	if c, ok := known.VocabBySimplified[text]; ok {
		best = summaryStatus(c, threshold)
	}
	if utf8.RuneCountInString(text) == 1 {
		if c, ok := known.Hanzi[text]; ok {
			hStatus := summaryStatus(c, threshold)
			if statusRank(hStatus) > statusRank(best) {
				best = hStatus
			}
		}
	}
	return best
}

func summaryStatus(c dictionary.CardSummary, threshold float64) string {
	if c.Reps > 0 && c.Stability >= threshold {
		return "known"
	}
	if c.Reps > 0 || (c.State != "" && c.State != domain.FSRSStateNew) {
		return "learning"
	}
	return "new"
}

func statusRank(s string) int {
	switch s {
	case "known":
		return 3
	case "learning":
		return 2
	case "new":
		return 1
	default:
		return 0
	}
}

func hydrateItem(e Entry, status, kind string, known *dictionary.UserKnownSnapshot, engine *dictionary.Engine) FreqItem {
	item := FreqItem{
		Text:       e.Text,
		Rank:       e.Rank,
		Count:      e.Count,
		SharePct:   round3(e.SharePct),
		CumPct:     round2(e.CumPct),
		Band:       e.Band,
		CardStatus: status,
	}
	if engine == nil {
		return item
	}
	word, hanziList, _, _ := engine.LookupWord(e.Text, known)
	if kind == "hanzi" && len(hanziList) > 0 {
		h := hanziList[0]
		if len(h.PinyinReadings) > 0 {
			item.Pinyin = h.PinyinReadings[0]
		}
		item.Meaning = firstShortMeaning(h.MeaningsPT, h.MeaningsEN)
		item.HSKLevel = h.HSKLevelMin
		return item
	}
	if word != nil {
		item.Pinyin = word.Pinyin
		item.Meaning = firstShortMeaning(word.MeaningsPT, word.MeaningsEN)
		item.HSKLevel = word.HSKLevelMin
		return item
	}
	if len(hanziList) > 0 {
		h := hanziList[0]
		if len(h.PinyinReadings) > 0 {
			item.Pinyin = h.PinyinReadings[0]
		}
		item.Meaning = firstShortMeaning(h.MeaningsPT, h.MeaningsEN)
		item.HSKLevel = h.HSKLevelMin
	}
	return item
}

func firstShortMeaning(pt, en []string) string {
	var raw string
	if len(pt) > 0 && pt[0] != "" {
		raw = pt[0]
	} else if len(en) > 0 && en[0] != "" {
		raw = en[0]
	}
	if raw == "" {
		return ""
	}
	runes := []rune(raw)
	if len(runes) > 38 {
		return string(runes[:37]) + "…"
	}
	return raw
}

func buildMilestones(knownPct float64, missingShares []float64) ([]Milestone, Milestone, *Milestone) {
	ms := make([]Milestone, 0, len(defaultMilestones))
	current := Milestone{
		TargetPct:  0,
		TitlePT:    "Início da Jornada",
		SubtitlePT: "Domine os primeiros 50–100 Hanzi para destravar metade das frases",
		Reached:    true,
	}
	var next *Milestone
	for _, def := range defaultMilestones {
		reached := knownPct >= def.target
		prog := 100.0
		rem := 0.0
		needed := 0
		if !reached {
			prog = round1((knownPct / def.target) * 100.0)
			if prog > 99.9 {
				prog = 99.9
			}
			rem = round2(def.target - knownPct)
			acc := knownPct
			needed = -1
			for i, sh := range missingShares {
				acc += sh
				if acc >= def.target {
					needed = i + 1
					break
				}
			}
		}
		m := Milestone{
			TargetPct:    def.target,
			TitlePT:      def.title,
			SubtitlePT:   def.subtitle,
			Reached:      reached,
			ProgressPct:  prog,
			RemainingPct: rem,
			ItemsNeeded:  needed,
		}
		ms = append(ms, m)
		if reached {
			current = m
		} else if next == nil {
			mc := m
			next = &mc
		}
	}
	return ms, current, next
}

func formatIntBR(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	return s[:len(s)-3] + "." + s[len(s)-3:]
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
