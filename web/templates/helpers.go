package templates

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rubuska/mandarim-lab/internal/coverage"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

type strokesPayload struct {
	Strokes []string `json:"strokes"`
}

func parseStrokePaths(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var p strokesPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil
	}
	return p.Strokes
}

func pct(part, total int) int {
	if total <= 0 {
		return 0
	}
	v := (part * 100) / total
	if v > 100 {
		return 100
	}
	return v
}

func pctAttr(part, total int) string {
	return fmt.Sprintf("width: %d%%", pct(part, total))
}

func hskTag(level int16) string {
	if level <= 0 {
		return ""
	}
	if level == 7 {
		return "HSK 7-9"
	}
	return fmt.Sprintf("HSK %d", level)
}

func formatStatePT(st domain.FSRSState) string {
	switch st {
	case domain.FSRSStateNew:
		return "Novo"
	case domain.FSRSStateLearning:
		return "Aprendendo"
	case domain.FSRSStateReview:
		return "Revisão"
	case domain.FSRSStateRelearning:
		return "Reaprendendo"
	default:
		return string(st)
	}
}

func formatFacetPT(f domain.CardFacet) string {
	switch f {
	case domain.FacetMeaning:
		return "Significado"
	case domain.FacetPinyin:
		return "Pinyin"
	case domain.FacetAudio:
		return "Áudio"
	case domain.FacetWrite:
		return "Escrita"
	case domain.FacetSentence:
		return "Frase"
	default:
		return string(f)
	}
}

func formatDueShort(due time.Time) string {
	if due.Before(time.Now()) {
		return "Agora"
	}
	return due.Local().Format("02/01 15:04")
}

func toneClass(tone int) string {
	if tone < 1 || tone > 5 {
		tone = 5
	}
	return fmt.Sprintf("tone-%d", tone)
}

func joinStrings(items []string, sep string) string {
	return strings.Join(items, sep)
}

func intOrEmpty(v int) string {
	if v <= 0 {
		return ""
	}
	return fmt.Sprintf("%d", v)
}

func firstNStrings(items []string, n int) []string {
	if n <= 0 || len(items) <= n {
		return items
	}
	return items[:n]
}

func domainState(raw string) domain.FSRSState {
	return domain.FSRSState(raw)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func isMenuSection(activeNav string) bool {
	switch activeNav {
	case "coverage", "grammar", "reader", "radicals", "dictionary", "collection", "game_hud", "media_library", "settings":
		return true
	default:
		return false
	}
}

func isWideSection(activeNav string) bool {
	switch activeNav {
	case "charai", "tutor", "grammar", "dictionary", "reader":
		return true
	default:
		return false
	}
}

func formatCovPct(v float64) string {
	s := fmt.Sprintf("%.1f%%", v)
	if v > 0 && v < 10 {
		s = fmt.Sprintf("%.2f%%", v)
	}
	return strings.ReplaceAll(s, ".", ",")
}

func formatSharePct(v float64) string {
	var s string
	if v >= 0.1 {
		s = fmt.Sprintf("%.2f%%", v)
	} else {
		s = fmt.Sprintf("%.3f%%", v)
	}
	return strings.ReplaceAll(s, ".", ",")
}

func formatPctWidth(v float64) string {
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return fmt.Sprintf("width: %.2f%%", v)
}

func hanziFreqInfo(lit string) (coverage.FreqItem, bool) {
	return coverage.Default().HanziInfo(lit)
}

func wordFreqInfo(word string) (coverage.FreqItem, bool) {
	return coverage.Default().WordInfo(word)
}

func curvePolylinePoints(pts []coverage.CurvePoint) string {
	if len(pts) == 0 {
		return ""
	}
	parts := make([]string, 0, len(pts))
	for _, p := range pts {
		parts = append(parts, fmt.Sprintf("%.1f,%.1f", p.X, p.Y))
	}
	return strings.Join(parts, " ")
}

func curveAreaPoints(pts []coverage.CurvePoint) string {
	if len(pts) == 0 {
		return ""
	}
	first := pts[0]
	last := pts[len(pts)-1]
	return fmt.Sprintf("%.1f,126.0 %s %.1f,126.0", first.X, curvePolylinePoints(pts), last.X)
}

func covStatusLabel(status string) string {
	switch status {
	case "known":
		return "Dominado"
	case "learning":
		return "Estudando"
	case "new":
		return "Na fila"
	default:
		return "Fora do SRS"
	}
}

func ratingHandKey(idx int) string {
	switch idx {
	case 0:
		return "A"
	case 1:
		return "S"
	case 2:
		return "D"
	case 3:
		return "F"
	default:
		return ""
	}
}

func forceStudyVocabLabel(hsk int16) string {
	if hsk > 0 {
		return fmt.Sprintf("＋ Puxar p/ Estudar (%s)", hskTag(hsk))
	}
	return "＋ Incluir no Estudo"
}

func chatNavHref(activeNav string) string {
	if activeNav == "tutor" {
		return "/tutor"
	}
	return "/charai"
}
