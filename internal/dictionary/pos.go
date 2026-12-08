package dictionary

import "strings"

// PoSTag describes a Chinese part-of-speech code with Portuguese and English labels.
type PoSTag struct {
	Code    string `json:"code"`
	LabelPT string `json:"label_pt"`
	LabelEN string `json:"label_en"`
}

var posCatalog = map[string]PoSTag{
	"名":   {Code: "名", LabelPT: "Substantivo", LabelEN: "Noun"},
	"动":   {Code: "动", LabelPT: "Verbo", LabelEN: "Verb"},
	"形":   {Code: "形", LabelPT: "Adjetivo", LabelEN: "Adjective"},
	"副":   {Code: "副", LabelPT: "Advérbio", LabelEN: "Adverb"},
	"代":   {Code: "代", LabelPT: "Pronome", LabelEN: "Pronoun"},
	"数":   {Code: "数", LabelPT: "Numeral", LabelEN: "Numeral"},
	"量":   {Code: "量", LabelPT: "Classificador", LabelEN: "Classifier"},
	"介":   {Code: "介", LabelPT: "Preposição", LabelEN: "Preposition"},
	"连":   {Code: "连", LabelPT: "Conjunção", LabelEN: "Conjunction"},
	"助":   {Code: "助", LabelPT: "Partícula", LabelEN: "Particle"},
	"叹":   {Code: "叹", LabelPT: "Interjeição", LabelEN: "Interjection"},
	"拟声":  {Code: "拟声", LabelPT: "Onomatopeia", LabelEN: "Onomatopoeia"},
	"前缀":  {Code: "前缀", LabelPT: "Prefixo", LabelEN: "Prefix"},
	"后缀":  {Code: "后缀", LabelPT: "Sufixo", LabelEN: "Suffix"},
	"专":   {Code: "专", LabelPT: "Nome Próprio", LabelEN: "Proper Noun"},
	"成":   {Code: "成", LabelPT: "Expressão (Chengyu)", LabelEN: "Idiom"},
	"短语":  {Code: "短语", LabelPT: "Locução", LabelEN: "Phrase"},
	"趋":   {Code: "趋", LabelPT: "Direcional", LabelEN: "Directional"},
	"能愿":  {Code: "能愿", LabelPT: "Verbo Modal", LabelEN: "Modal Verb"},
	"方":   {Code: "方", LabelPT: "Locativo", LabelEN: "Localizer"},
	"时":   {Code: "时", LabelPT: "Temporal", LabelEN: "Time Word"},
	"语素":  {Code: "语素", LabelPT: "Morfema", LabelEN: "Morpheme"},
}

// DescribePoS enriches raw PoS codes with human-readable labels, preserving order and deduplicating.
func DescribePoS(codes []string) []PoSTag {
	out := make([]PoSTag, 0, len(codes))
	seen := make(map[string]struct{}, len(codes))
	for _, c := range codes {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if _, dup := seen[c]; dup {
			continue
		}
		seen[c] = struct{}{}
		if tag, ok := posCatalog[c]; ok {
			out = append(out, tag)
		} else {
			out = append(out, PoSTag{
				Code:    c,
				LabelPT: c,
				LabelEN: c,
			})
		}
	}
	return out
}
