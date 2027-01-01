package dictionary

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
	"unicode"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

//go:embed data/extra_lexicon.json
var rawExtraLexiconJSON []byte

// Canonical register category slugs shared across Go, Web, API, Extension, and PWA.
const (
	RegNonHSK      = "non_hsk"
	RegSlang       = "slang"
	RegInternet    = "internet"
	RegVulgar      = "vulgar"
	RegArchaic     = "archaic"
	RegIdiom       = "idiom"
	RegDialect     = "dialect"
	RegLoanword    = "loanword"
	RegTypoVariant = "typo_variant"
	RegProperNoun  = "proper_noun"
	RegDated       = "dated"
)

// RegisterMeta describes one displayable register/category badge in PT-BR.
type RegisterMeta struct {
	Key     string `json:"key"`
	LabelPT string `json:"label_pt"`
	ShortPT string `json:"short_pt"`
	Icon    string `json:"icon"`
}

// RegisterCount pairs register metadata with the number of matching non-HSK entries.
type RegisterCount struct {
	RegisterMeta
	Count int `json:"count"`
}

// ExtraLexiconEntry represents one curated entry in extra_lexicon.json.
type ExtraLexiconEntry struct {
	Simplified     string   `json:"simplified"`
	Traditional    string   `json:"traditional,omitempty"`
	Pinyin         string   `json:"pinyin"`
	PinyinNumbered string   `json:"pinyin_numbered,omitempty"`
	Registers      []string `json:"registers"`
	MeaningsPT     []string `json:"meanings_pt,omitempty"`
	MeaningsEN     []string `json:"meanings_en,omitempty"`
	RefStandard    string   `json:"ref_standard,omitempty"`
	NotePT         string   `json:"note_pt,omitempty"`

	// 3-axis UX metadata (kept clean and optional so UI shows only 1 pill on list views).
	Layer         int      `json:"layer,omitempty"` // 0=essencial, 1=nicho, 2=arquivo/datado
	Subtag        string   `json:"subtag,omitempty"`
	Intensity     string   `json:"intensity,omitempty"` // leve|medio|pesado|adulto
	Action        string   `json:"action,omitempty"`    // usar|reconhecer|evitar
	Vitality      string   `json:"vitality,omitempty"`  // vivo|nicho|datado|arcaico
	Era           string   `json:"era,omitempty"`
	Origin        string   `json:"origin,omitempty"`
	AltSenseLabel string   `json:"alt_sense_label,omitempty"`
	AltSensePT    []string `json:"alt_sense_pt,omitempty"`
	AltSenseEN    []string `json:"alt_sense_en,omitempty"`
	Variants      []string `json:"variants,omitempty"`
	Related       []string `json:"related,omitempty"`
}

// LexMeta bundles compact 3-axis metadata returned on WordLayer and SearchHit.
type LexMeta struct {
	Layer         int      `json:"layer,omitempty"`
	Subtag        string   `json:"subtag,omitempty"`
	SubtagLabel   string   `json:"subtag_label,omitempty"`
	Intensity     string   `json:"intensity,omitempty"`
	Action        string   `json:"action,omitempty"`
	Vitality      string   `json:"vitality,omitempty"`
	Era           string   `json:"era,omitempty"`
	Origin        string   `json:"origin,omitempty"`
	AltSenseLabel string   `json:"alt_sense_label,omitempty"`
	AltSensePT    []string `json:"alt_sense_pt,omitempty"`
	AltSenseEN    []string `json:"alt_sense_en,omitempty"`
	Variants      []string `json:"variants,omitempty"`
	Related       []string `json:"related,omitempty"`
}

var orderedRegisterMeta = []RegisterMeta{
	{Key: RegSlang, LabelPT: "Gíria / Coloquial", ShortPT: "Gíria", Icon: "💬"},
	{Key: RegInternet, LabelPT: "Internet / Animação / Jogos", ShortPT: "Net/Jogos", Icon: "🌐"},
	{Key: RegVulgar, LabelPT: "Vulgar / Adulto / Ofensivo", ShortPT: "Vulgar/Adulto", Icon: "🌶️"},
	{Key: RegArchaic, LabelPT: "Época / Literário / Fantasia", ShortPT: "Época/Lit.", Icon: "📜"},
	{Key: RegIdiom, LabelPT: "Expressão / Chengyu", ShortPT: "Expressão", Icon: "🏮"},
	{Key: RegDialect, LabelPT: "Dialeto / Regional", ShortPT: "Dialeto", Icon: "🗺️"},
	{Key: RegTypoVariant, LabelPT: "Variante / Escrita da Web", ShortPT: "Var./Web", Icon: "✏️"},
	{Key: RegLoanword, LabelPT: "Sigla / Estrangeirismo", ShortPT: "Sigla/Estr.", Icon: "🔤"},
	{Key: RegProperNoun, LabelPT: "Nome Próprio / Lugar", ShortPT: "Nome/Lugar", Icon: "🏷️"},
	{Key: RegDated, LabelPT: "Arquivo / Memes Datados", ShortPT: "Arquivo", Icon: "🕰️"},
}

var registerMetaByKey = func() map[string]RegisterMeta {
	m := make(map[string]RegisterMeta, len(orderedRegisterMeta))
	for _, item := range orderedRegisterMeta {
		m[item.Key] = item
	}
	return m
}()

var subtagLabelsPT = map[string]string{
	"ocidental":      "Fantasia ocidental",
	"epico_oriental": "Épico oriental / cultivo",
	"literario":      "Literário / formal",
	"acg":            "Animação / mangá",
	"jogos":          "Jogos",
	"web_geral":      "Web atual",
	"web_fala":       "Fala da web",
	"coloquial":      "Coloquial",
	"sigla":          "Sigla",
	"numerico":       "Código numérico",
	"regiao":         "Regional",
	"ofensa":         "Ofensa",
	"adulto":         "Adulto / +18",
	"eufemismo":      "Disfarce / censura",
	"meme_antigo":    "Meme antigo",
}

// SubtagLabelPT translates a subtag slug into a readable PT-BR label.
func SubtagLabelPT(code string) string {
	if lbl, ok := subtagLabelsPT[strings.ToLower(strings.TrimSpace(code))]; ok {
		return lbl
	}
	return ""
}

// FormatPrimaryBadge returns ONE concise badge label + CSS class for list views (zero tag soup).
func FormatPrimaryBadge(regs []string, meta *LexMeta) (string, string) {
	if meta != nil && (meta.Layer == 2 || meta.Vitality == "datado") {
		if meta.Era != "" {
			return "🕰️ Arquivo · " + meta.Era, "reg-dated"
		}
		return "🕰️ Arquivo", "reg-dated"
	}
	if meta != nil && meta.AltSenseLabel != "" {
		return "▸ " + meta.AltSenseLabel, "reg-alt"
	}
	if hasRegister(regs, RegVulgar) {
		if meta != nil && meta.Intensity != "" {
			switch meta.Intensity {
			case "leve":
				return "🌶️ Vulgar · leve", "reg-slang"
			case "medio":
				return "🌶️ Vulgar · médio", "reg-vulgar"
			case "pesado":
				return "🌶️ Vulgar · pesado", "reg-vulgar"
			case "adulto":
				return "🌶️ Adulto · +18", "reg-vulgar"
			}
		}
		return "🌶️ Vulgar", "reg-vulgar"
	}
	if hasRegister(regs, RegArchaic) {
		if meta != nil && meta.Subtag == "ocidental" {
			return "📜 Época · ocidental", "reg-archaic"
		}
		if meta != nil && meta.Subtag == "epico_oriental" {
			return "📜 Época · oriental", "reg-archaic"
		}
		if meta != nil && meta.Subtag == "literario" {
			return "📜 Literário", "reg-archaic"
		}
		return "📜 Época/Lit.", "reg-archaic"
	}
	if hasRegister(regs, RegInternet) {
		if meta != nil && meta.Subtag == "acg" {
			return "🌐 Net · animação", "reg-internet"
		}
		if meta != nil && meta.Subtag == "jogos" {
			return "🌐 Jogos", "reg-internet"
		}
		return "🌐 Net", "reg-internet"
	}
	if hasRegister(regs, RegSlang) {
		return "💬 Gíria", "reg-slang"
	}
	if hasRegister(regs, RegTypoVariant) {
		return "✏️ Var./Web", "reg-typo"
	}
	if hasRegister(regs, RegDialect) {
		if meta != nil && meta.Origin != "" {
			return "🗺️ " + meta.Origin, "reg-default"
		}
		return "🗺️ Dialeto", "reg-default"
	}
	if hasRegister(regs, RegIdiom) {
		return "🏮 Expressão", "reg-default"
	}
	if hasRegister(regs, RegLoanword) {
		return "🔤 Sigla/Estr.", "reg-default"
	}
	if hasRegister(regs, RegProperNoun) {
		return "🏷️ Nome/Lugar", "reg-default"
	}
	return "", ""
}

var (
	extraLexOnce    sync.Once
	extraLexEntries []ExtraLexiconEntry
)

// AllRegisterMeta returns the ordered list of displayable register categories.
func AllRegisterMeta() []RegisterMeta {
	out := make([]RegisterMeta, len(orderedRegisterMeta))
	copy(out, orderedRegisterMeta)
	return out
}

// IsValidRegister reports whether code is a known register slug (excluding virtual "non_hsk").
func IsValidRegister(code string) bool {
	_, ok := registerMetaByKey[strings.ToLower(strings.TrimSpace(code))]
	return ok
}

// NormalizeRegisterFilter trims and normalizes a query register slug.
func NormalizeRegisterFilter(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	if c == RegNonHSK {
		return RegNonHSK
	}
	if _, ok := registerMetaByKey[c]; ok {
		return c
	}
	return ""
}

// DescribeRegisters maps raw register slugs to PT-BR metadata in stable order.
func DescribeRegisters(codes []string) []RegisterMeta {
	if len(codes) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(codes))
	for _, raw := range codes {
		c := strings.ToLower(strings.TrimSpace(raw))
		if _, ok := registerMetaByKey[c]; ok {
			seen[c] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]RegisterMeta, 0, len(seen))
	for _, meta := range orderedRegisterMeta {
		if _, ok := seen[meta.Key]; ok {
			out = append(out, meta)
		}
	}
	return out
}

// LoadExtraLexicon returns the embedded curated supplementary lexicon entries.
func LoadExtraLexicon() []ExtraLexiconEntry {
	extraLexOnce.Do(func() {
		var parsed []ExtraLexiconEntry
		if err := json.Unmarshal(rawExtraLexiconJSON, &parsed); err != nil {
			extraLexEntries = nil
			return
		}
		extraLexEntries = parsed
	})
	out := make([]ExtraLexiconEntry, len(extraLexEntries))
	copy(out, extraLexEntries)
	return out
}

func lexMetaFromExtra(ex *ExtraLexiconEntry) *LexMeta {
	if ex == nil {
		return nil
	}
	return &LexMeta{
		Layer:         ex.Layer,
		Subtag:        ex.Subtag,
		SubtagLabel:   SubtagLabelPT(ex.Subtag),
		Intensity:     ex.Intensity,
		Action:        ex.Action,
		Vitality:      ex.Vitality,
		Era:           ex.Era,
		Origin:        ex.Origin,
		AltSenseLabel: ex.AltSenseLabel,
		AltSensePT:    append([]string(nil), ex.AltSensePT...),
		AltSenseEN:    append([]string(nil), ex.AltSenseEN...),
		Variants:      append([]string(nil), ex.Variants...),
		Related:       append([]string(nil), ex.Related...),
	}
}

// ClassifyCedictRegisters extracts normalized register categories from a CC-CEDICT entry.
func ClassifyCedictRegisters(c domain.CedictEntry) []string {
	var tags []string
	add := func(k string) {
		tags = appendUniqueStrings(tags, k)
	}

	for _, r := range c.PinyinNumbered {
		if unicode.IsLetter(r) {
			if unicode.IsUpper(r) && len([]rune(c.Simplified)) > 1 {
				add(RegProperNoun)
			}
			break
		}
	}

	if c.VariantOf != "" {
		add(RegTypoVariant)
	}

	for _, rawDef := range c.Definitions {
		dl := strings.ToLower(rawDef)

		if strings.Contains(dl, "(slang)") ||
			strings.Contains(dl, "(coll.)") ||
			strings.Contains(dl, "(colloquial)") ||
			strings.Contains(dl, "(jocular)") ||
			strings.Contains(dl, "(humorous)") ||
			strings.Contains(dl, "(youth slang)") ||
			strings.Contains(dl, "(street slang)") {
			add(RegSlang)
		}

		if strings.Contains(dl, "(internet slang)") ||
			strings.Contains(dl, "(internet)") ||
			strings.Contains(dl, "(acg)") ||
			strings.Contains(dl, "(gaming)") ||
			strings.Contains(dl, "(video gaming)") ||
			strings.Contains(dl, "(net slang)") ||
			strings.Contains(dl, "(meme)") ||
			strings.Contains(dl, "femboy") {
			add(RegInternet)
		}

		if strings.Contains(dl, "(vulgar)") ||
			strings.Contains(dl, "(derog.)") ||
			strings.Contains(dl, "(often derog.)") ||
			strings.Contains(dl, "(usually derog.)") ||
			strings.Contains(dl, "(esp. derog.)") ||
			strings.Contains(dl, "(derogatory)") ||
			strings.Contains(dl, "(pejorative)") ||
			strings.Contains(dl, "(profanity)") ||
			strings.Contains(dl, "(offensive)") ||
			strings.Contains(dl, "(sexual)") ||
			strings.Contains(dl, "(erotic)") ||
			strings.Contains(dl, "(euphemism)") ||
			strings.Contains(dl, "(taboo)") ||
			strings.Contains(dl, "(insult") {
			add(RegVulgar)
		}

		if strings.Contains(dl, "(archaic)") ||
			strings.Contains(dl, "(literary)") ||
			strings.Contains(dl, "(classical)") ||
			strings.Contains(dl, "(historical)") ||
			strings.Contains(dl, "(old)") ||
			strings.Contains(dl, "(old term)") ||
			strings.Contains(dl, "(old usage)") ||
			strings.Contains(dl, "(obsolete)") ||
			strings.Contains(dl, "(mythology)") ||
			strings.Contains(dl, "(chinese mythology)") ||
			strings.Contains(dl, "(taoism)") ||
			strings.Contains(dl, "(buddhism)") ||
			strings.Contains(dl, "wuxia") ||
			strings.Contains(dl, "xianxia") {
			add(RegArchaic)
		}

		if strings.Contains(dl, "(idiom") ||
			strings.Contains(dl, "(proverb)") ||
			strings.Contains(dl, "(chengyu)") {
			add(RegIdiom)
		}

		if strings.Contains(dl, "(dialect)") ||
			strings.Contains(dl, "(cantonese)") ||
			strings.Contains(dl, "(from cantonese)") ||
			strings.Contains(dl, "(originally cantonese)") ||
			strings.Contains(dl, "(esp. cantonese)") ||
			strings.Contains(dl, "(tw)") ||
			strings.Contains(dl, "(taiwan)") ||
			strings.Contains(dl, "(in taiwan)") ||
			strings.Contains(dl, "(beijing dialect)") ||
			strings.Contains(dl, "(wu dialect)") ||
			strings.Contains(dl, "(sichuan dialect)") ||
			strings.Contains(dl, "(northern dialect)") ||
			strings.Contains(dl, "(shanghainese)") ||
			strings.Contains(dl, "(hokkien)") {
			add(RegDialect)
		}

		if strings.Contains(dl, "(abbr.)") ||
			strings.Contains(dl, "(loanword") ||
			strings.Contains(dl, "(orthographic borrowing") {
			add(RegLoanword)
		}

		if strings.HasPrefix(dl, "variant of ") ||
			strings.HasPrefix(dl, "old variant of ") ||
			strings.HasPrefix(dl, "erroneous variant of ") ||
			strings.HasPrefix(dl, "japanese variant of ") ||
			strings.HasPrefix(dl, "also written ") {
			add(RegTypoVariant)
		}

		if strings.HasPrefix(dl, "surname ") ||
			strings.Contains(dl, "city in ") ||
			strings.Contains(dl, "county in ") ||
			strings.Contains(dl, "district of ") ||
			strings.Contains(dl, "province in ") ||
			strings.Contains(dl, "river in ") {
			add(RegProperNoun)
		}
	}

	return tags
}

func hasRegister(list []string, target string) bool {
	if target == "" {
		return true
	}
	for _, r := range list {
		if r == target {
			return true
		}
	}
	return false
}
