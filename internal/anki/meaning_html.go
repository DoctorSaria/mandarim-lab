package anki

import (
	"strings"

	"golang.org/x/net/html"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
)

// ExtractMeaningsFromHTML parses Anki Xiehanzi HTML meanings and prefers list items
// matching targetPinyin when multiple readings exist in the same HTML block.
func ExtractMeaningsFromHTML(rawHTML, targetPinyin string) []string {
	doc, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return nil
	}

	targetNorm := dictionary.NormalizePinyinForMatch(targetPinyin)
	var currentPinyinNorm string
	var matched []string
	var all []string

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if n.Data == "span" && hasClass(n, "pinYinWrapper") {
				currentPinyinNorm = dictionary.NormalizePinyinForMatch(extractNodeText(n))
				return
			}
			if n.Data == "li" {
				text := cleanSpaces(extractNodeText(n))
				if text != "" {
					all = appendUnique(all, text)
					if targetNorm != "" && currentPinyinNorm == targetNorm {
						matched = appendUnique(matched, text)
					}
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	if len(matched) > 0 {
		return matched
	}
	if all == nil {
		return []string{}
	}
	return all
}

// NormalizePoS splits Anki PoS strings like "形、介、（动、量）" into clean deduplicated tags.
func NormalizePoS(raw string) []string {
	cleaned := strings.NewReplacer("（", "", "）", "", "(", "", ")", "").Replace(raw)
	parts := strings.FieldsFunc(cleaned, func(r rune) bool {
		return r == '、' || r == ',' || r == '/' || r == ';' || r == '；'
	})
	var tags []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			tags = appendUnique(tags, p)
		}
	}
	if tags == nil {
		return []string{}
	}
	return tags
}

func hasClass(n *html.Node, className string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, cls := range strings.Fields(a.Val) {
				if cls == className {
					return true
				}
			}
		}
	}
	return false
}

func extractNodeText(n *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return b.String()
}

func cleanSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func appendUnique(dst []string, item string) []string {
	for _, ex := range dst {
		if ex == item {
			return dst
		}
	}
	return append(dst, item)
}
