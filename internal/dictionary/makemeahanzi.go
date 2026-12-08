package dictionary

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

type mmahDictRow struct {
	Character     string          `json:"character"`
	Definition    string          `json:"definition"`
	Pinyin        []string        `json:"pinyin"`
	Decomposition string          `json:"decomposition"`
	Etymology     json.RawMessage `json:"etymology"`
	Radical       string          `json:"radical"`
}

type mmahGraphicsRow struct {
	Character string          `json:"character"`
	Strokes   []string        `json:"strokes"`
	Medians   json.RawMessage `json:"medians"`
}

// ParseMakeMeAHanzi parses Make Me a Hanzi dictionary.txt and graphics.txt NDJSON streams
// into a map keyed by the single Hanzi literal.
func ParseMakeMeAHanzi(dictReader, graphicsReader io.Reader) (map[string]*domain.Hanzi, error) {
	result := make(map[string]*domain.Hanzi, 10000)

	if dictReader != nil {
		scanner := bufio.NewScanner(dictReader)
		scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
		lineNum := 0
		for scanner.Scan() {
			lineNum++
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var row mmahDictRow
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				return nil, fmt.Errorf("erro ao decodificar dictionary.txt linha %d: %w", lineNum, err)
			}
			if utf8.RuneCountInString(row.Character) != 1 {
				continue
			}

			var meanings []string
			if def := strings.TrimSpace(row.Definition); def != "" {
				meanings = []string{def}
			}
			var pinyins []string
			for _, p := range row.Pinyin {
				p = strings.TrimSpace(p)
				if p != "" {
					pinyins = appendUniqueStrings(pinyins, p)
				}
			}

			var ety json.RawMessage
			trimmedEty := strings.TrimSpace(string(row.Etymology))
			if trimmedEty != "" && trimmedEty != "null" {
				ety = json.RawMessage(trimmedEty)
			}

			result[row.Character] = &domain.Hanzi{
				Literal:        row.Character,
				PinyinReadings: nonNilSlice(pinyins),
				ZhuyinReadings: []string{},
				MeaningsEN:     nonNilSlice(meanings),
				MeaningsPT:     []string{},
				PoSTags:        []string{},
				Radical:        strings.TrimSpace(row.Radical),
				Decomposition:  strings.TrimSpace(row.Decomposition),
				Etymology:      ety,
			}
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("erro ao ler dictionary.txt: %w", err)
		}
	}

	if graphicsReader != nil {
		scanner := bufio.NewScanner(graphicsReader)
		scanner.Buffer(make([]byte, 128*1024), 4*1024*1024)
		lineNum := 0
		for scanner.Scan() {
			lineNum++
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var row mmahGraphicsRow
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				return nil, fmt.Errorf("erro ao decodificar graphics.txt linha %d: %w", lineNum, err)
			}
			if utf8.RuneCountInString(row.Character) != 1 {
				continue
			}

			h, ok := result[row.Character]
			if !ok {
				h = &domain.Hanzi{
					Literal:        row.Character,
					PinyinReadings: []string{},
					ZhuyinReadings: []string{},
					MeaningsEN:     []string{},
					MeaningsPT:     []string{},
					PoSTags:        []string{},
				}
				result[row.Character] = h
			}

			h.StrokeCount = int16(len(row.Strokes))
			payload, err := json.Marshal(struct {
				Strokes []string        `json:"strokes"`
				Medians json.RawMessage `json:"medians"`
			}{
				Strokes: row.Strokes,
				Medians: row.Medians,
			})
			if err != nil {
				return nil, fmt.Errorf("erro ao serializar strokes_svg para %s: %w", row.Character, err)
			}
			h.StrokesSVG = payload
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("erro ao ler graphics.txt: %w", err)
		}
	}

	return result, nil
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
