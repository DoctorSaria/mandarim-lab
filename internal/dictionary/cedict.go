package dictionary

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

type cedictKey struct {
	simplified     string
	traditional    string
	pinyinNumbered string
}

// ParseCedict parses CC-CEDICT UTF-8 lines into deduplicated CedictEntry values.
func ParseCedict(r io.Reader) ([]domain.CedictEntry, error) {
	scanner := bufio.NewScanner(r)
	// Some CC-CEDICT lines can be long; expand scanner buffer safely.
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)

	order := make([]cedictKey, 0, 128000)
	byKey := make(map[cedictKey]*domain.CedictEntry, 128000)

	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimPrefix(scanner.Text(), "\ufeff")
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		entry, ok := parseCedictLine(line)
		if !ok {
			continue
		}

		key := cedictKey{
			simplified:     entry.Simplified,
			traditional:    entry.Traditional,
			pinyinNumbered: entry.PinyinNumbered,
		}
		if existing, exists := byKey[key]; exists {
			existing.Definitions = appendUniqueStrings(existing.Definitions, entry.Definitions...)
			existing.Classifiers = appendUniqueStrings(existing.Classifiers, entry.Classifiers...)
			existing.PoSTags = appendUniqueStrings(existing.PoSTags, entry.PoSTags...)
			if existing.VariantOf == "" && entry.VariantOf != "" {
				existing.VariantOf = entry.VariantOf
			}
			continue
		}

		copyEntry := entry
		byKey[key] = &copyEntry
		order = append(order, key)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("erro ao ler CC-CEDICT na linha %d: %w", lineNum, err)
	}

	out := make([]domain.CedictEntry, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out, nil
}

func parseCedictLine(line string) (domain.CedictEntry, bool) {
	// Format: Traditional Simplified [pinyin] /def1/def2/.../
	openBracket := strings.IndexByte(line, '[')
	closeBracket := strings.IndexByte(line, ']')
	if openBracket < 0 || closeBracket <= openBracket {
		return domain.CedictEntry{}, false
	}

	head := strings.Fields(line[:openBracket])
	if len(head) < 2 {
		return domain.CedictEntry{}, false
	}
	traditional := head[0]
	simplified := head[1]
	pinyinNum := strings.TrimSpace(line[openBracket+1 : closeBracket])

	rest := strings.TrimSpace(line[closeBracket+1:])
	firstSlash := strings.IndexByte(rest, '/')
	if firstSlash < 0 {
		return domain.CedictEntry{}, false
	}
	defsPart := rest[firstSlash:]
	rawDefs := strings.Split(defsPart, "/")

	var defs []string
	var classifiers []string
	var variantOf string

	for _, d := range rawDefs {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		defs = append(defs, d)

		if strings.HasPrefix(d, "CL:") {
			clRaw := strings.TrimPrefix(d, "CL:")
			for _, c := range strings.Split(clRaw, ",") {
				c = strings.TrimSpace(c)
				if c != "" {
					classifiers = appendUniqueStrings(classifiers, c)
				}
			}
		}
		if variantOf == "" {
			lower := strings.ToLower(d)
			if idx := strings.Index(lower, "variant of "); idx >= 0 {
				variantOf = strings.TrimSpace(d[idx+len("variant of "):])
			}
		}
	}

	if len(defs) == 0 {
		return domain.CedictEntry{}, false
	}

	pinyinMarks := NumberedToMarks(pinyinNum)
	posTags := inferCedictPoSTags(pinyinNum, defs, classifiers)

	return domain.CedictEntry{
		Simplified:     simplified,
		Traditional:    traditional,
		PinyinNumbered: pinyinNum,
		PinyinMarks:    pinyinMarks,
		PoSTags:        posTags,
		Definitions:    defs,
		Classifiers:    classifiers,
		VariantOf:      variantOf,
		RawLine:        line,
	}, true
}

func inferCedictPoSTags(pinyinNum string, defs, classifiers []string) []string {
	var tags []string
	if len(classifiers) > 0 {
		tags = appendUniqueStrings(tags, "名")
	}
	for _, r := range pinyinNum {
		if unicode.IsLetter(r) {
			if unicode.IsUpper(r) {
				tags = appendUniqueStrings(tags, "专")
			}
			break
		}
	}
	for _, d := range defs {
		lower := strings.ToLower(d)
		if strings.HasPrefix(lower, "to ") {
			tags = appendUniqueStrings(tags, "动")
		}
		if strings.HasPrefix(lower, "classifier for ") {
			tags = appendUniqueStrings(tags, "量")
		}
		if strings.Contains(lower, "surname ") {
			tags = appendUniqueStrings(tags, "专")
		}
	}
	if tags == nil {
		tags = []string{}
	}
	return tags
}

func appendUniqueStrings(dst []string, items ...string) []string {
	for _, item := range items {
		if item == "" {
			continue
		}
		found := false
		for _, ex := range dst {
			if ex == item {
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, item)
		}
	}
	return dst
}
