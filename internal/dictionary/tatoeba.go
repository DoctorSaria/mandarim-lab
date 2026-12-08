package dictionary

import (
	"bufio"
	"compress/bzip2"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

const (
	TatoebaCmnSentencesURL = "https://downloads.tatoeba.org/exports/per_language/cmn/cmn_sentences.tsv.bz2"
	TatoebaCmnPorLinksURL  = "https://downloads.tatoeba.org/exports/per_language/cmn/cmn-por_links.tsv.bz2"
	TatoebaCmnEngLinksURL  = "https://downloads.tatoeba.org/exports/per_language/cmn/cmn-eng_links.tsv.bz2"
	TatoebaPorSentencesURL = "https://downloads.tatoeba.org/exports/per_language/por/por_sentences.tsv.bz2"
	TatoebaEngSentencesURL = "https://downloads.tatoeba.org/exports/per_language/eng/eng_sentences.tsv.bz2"

	TatoebaCmnFile    = "cmn_sentences.tsv.bz2"
	TatoebaCmnPorFile = "cmn-por_links.tsv.bz2"
	TatoebaCmnEngFile = "cmn-eng_links.tsv.bz2"
	TatoebaPorFile    = "por_sentences.tsv.bz2"
	TatoebaEngFile    = "eng_sentences.tsv.bz2"
)

// CorpusSentence represents a bilingual/trilingual Mandarin example sentence from Tatoeba.
type CorpusSentence struct {
	TatoebaID     int64
	ChineseText   string
	PinyinText    string
	TranslationPT string
	TranslationEN string
	HanziChars    []string
	CharLen       int16
	HSKMaxLevel   int16
}

// DownloadTatoebaFiles downloads the 5 official Tatoeba per-language bzip2 exports into dir.
func DownloadTatoebaFiles(ctx context.Context, dir string, force bool) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("falha ao criar diretório tatoeba %s: %w", dir, err)
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	targets := []struct {
		name string
		url  string
		file string
	}{
		{"Tatoeba Links CMN-POR", TatoebaCmnPorLinksURL, TatoebaCmnPorFile},
		{"Tatoeba Links CMN-ENG", TatoebaCmnEngLinksURL, TatoebaCmnEngFile},
		{"Tatoeba Frases Mandarim (CMN)", TatoebaCmnSentencesURL, TatoebaCmnFile},
		{"Tatoeba Frases Português (POR)", TatoebaPorSentencesURL, TatoebaPorFile},
		{"Tatoeba Frases Inglês (ENG)", TatoebaEngSentencesURL, TatoebaEngFile},
	}

	for _, t := range targets {
		dest := filepath.Join(dir, t.file)
		if !force {
			if st, err := os.Stat(dest); err == nil && st.Size() > 0 {
				fmt.Printf("[tatoeba] %s já existe (%d bytes), pulando\n", t.file, st.Size())
				continue
			}
		}
		fmt.Printf("[tatoeba] Baixando %s...\n", t.name)
		if err := downloadFile(ctx, client, t.url, dest, false); err != nil {
			return fmt.Errorf("falha ao baixar %s: %w", t.name, err)
		}
		if st, err := os.Stat(dest); err == nil {
			fmt.Printf("[tatoeba] %s salvo (%d bytes)\n", t.file, st.Size())
		}
	}
	return nil
}

// BuildTatoebaCorpusFromDir reads the 5 .tsv.bz2 files in dir and joins Mandarin sentences
// with Portuguese and English translations.
func BuildTatoebaCorpusFromDir(dir string, engine *Engine, maxRows int) ([]CorpusSentence, error) {
	openBz2 := func(name string) (*os.File, io.Reader, error) {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return nil, nil, err
		}
		return f, bzip2.NewReader(f), nil
	}

	fPorLinks, rPorLinks, err := openBz2(TatoebaCmnPorFile)
	if err != nil {
		return nil, err
	}
	defer fPorLinks.Close()

	fEngLinks, rEngLinks, err := openBz2(TatoebaCmnEngFile)
	if err != nil {
		return nil, err
	}
	defer fEngLinks.Close()

	fPor, rPor, err := openBz2(TatoebaPorFile)
	if err != nil {
		return nil, err
	}
	defer fPor.Close()

	fEng, rEng, err := openBz2(TatoebaEngFile)
	if err != nil {
		return nil, err
	}
	defer fEng.Close()

	fCmn, rCmn, err := openBz2(TatoebaCmnFile)
	if err != nil {
		return nil, err
	}
	defer fCmn.Close()

	return BuildTatoebaCorpusReaders(rCmn, rPor, rEng, rPorLinks, rEngLinks, engine, maxRows)
}

// BuildTatoebaCorpusReaders joins unpacked TSV streams (cmn, por, eng, cmn-por links, cmn-eng links)
// keeping memory low by indexing only linked target sentence IDs.
func BuildTatoebaCorpusReaders(
	cmnTSV, porTSV, engTSV, cmnPorLinksTSV, cmnEngLinksTSV io.Reader,
	engine *Engine,
	maxRows int,
) ([]CorpusSentence, error) {
	if maxRows <= 0 {
		maxRows = 50000
	}

	cmnToPor, neededPor, err := readLinksTSV(cmnPorLinksTSV)
	if err != nil {
		return nil, fmt.Errorf("erro em cmn-por_links: %w", err)
	}
	cmnToEng, neededEng, err := readLinksTSV(cmnEngLinksTSV)
	if err != nil {
		return nil, fmt.Errorf("erro em cmn-eng_links: %w", err)
	}

	porTexts, err := readFilteredSentencesTSV(porTSV, neededPor)
	if err != nil {
		return nil, fmt.Errorf("erro em por_sentences: %w", err)
	}
	engTexts, err := readFilteredSentencesTSV(engTSV, neededEng)
	if err != nil {
		return nil, fmt.Errorf("erro em eng_sentences: %w", err)
	}

	byText := make(map[string]CorpusSentence, 60000)
	sc := bufio.NewScanner(cmnTSV)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)

	for sc.Scan() {
		id, text, ok := parseSentenceTSVLine(sc.Text())
		if !ok {
			continue
		}
		porID := cmnToPor[id]
		engID := cmnToEng[id]
		if porID == 0 && engID == 0 {
			continue
		}

		pt := strings.TrimSpace(porTexts[porID])
		en := strings.TrimSpace(engTexts[engID])
		if pt == "" && en == "" {
			continue
		}

		charLen := utf8.RuneCountInString(text)
		if charLen < 2 || charLen > 46 {
			continue
		}
		hanziRunes := domain.ExtractHanziRunes(text)
		if len(hanziRunes) < 2 || len(hanziRunes) > 36 {
			continue
		}

		uniqueChars := uniqueHanziStrings(hanziRunes)
		pinyinText, hskMax := annotateSentenceWithEngine(text, engine)

		cand := CorpusSentence{
			TatoebaID:     id,
			ChineseText:   text,
			PinyinText:    pinyinText,
			TranslationPT: pt,
			TranslationEN: en,
			HanziChars:    uniqueChars,
			CharLen:       int16(charLen),
			HSKMaxLevel:   hskMax,
		}

		if prev, exists := byText[text]; exists {
			// Merge PT and EN if split across duplicate Mandarin rows
			if prev.TranslationPT == "" && cand.TranslationPT != "" {
				prev.TranslationPT = cand.TranslationPT
			}
			if prev.TranslationEN == "" && cand.TranslationEN != "" {
				prev.TranslationEN = cand.TranslationEN
			}
			byText[text] = prev
			continue
		}
		byText[text] = cand
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("erro ao ler cmn_sentences: %w", err)
	}

	all := make([]CorpusSentence, 0, len(byText))
	for _, s := range byText {
		all = append(all, s)
	}

	// Prioritize ALL Portuguese-translated sentences first, then easiest/cleanest HSK sentences
	sort.Slice(all, func(i, j int) bool {
		hasPTi := all[i].TranslationPT != ""
		hasPTj := all[j].TranslationPT != ""
		if hasPTi != hasPTj {
			return hasPTi
		}
		hi, hj := all[i].HSKMaxLevel, all[j].HSKMaxLevel
		if hi == 0 {
			hi = 8
		}
		if hj == 0 {
			hj = 8
		}
		if hi != hj {
			return hi < hj
		}
		if all[i].CharLen != all[j].CharLen {
			return all[i].CharLen < all[j].CharLen
		}
		return all[i].TatoebaID < all[j].TatoebaID
	})

	if len(all) > maxRows {
		all = all[:maxRows]
	}
	return all, nil
}

func readLinksTSV(r io.Reader) (map[int64]int64, map[int64]struct{}, error) {
	srcToDst := make(map[int64]int64, 32000)
	neededDst := make(map[int64]struct{}, 32000)

	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		tab := strings.IndexByte(line, '\t')
		if tab <= 0 {
			continue
		}
		srcID, err1 := strconv.ParseInt(strings.TrimSpace(line[:tab]), 10, 64)
		dstID, err2 := strconv.ParseInt(strings.TrimSpace(line[tab+1:]), 10, 64)
		if err1 != nil || err2 != nil || srcID <= 0 || dstID <= 0 {
			continue
		}
		if _, exists := srcToDst[srcID]; !exists {
			srcToDst[srcID] = dstID
			neededDst[dstID] = struct{}{}
		}
	}
	return srcToDst, neededDst, sc.Err()
}

func readFilteredSentencesTSV(r io.Reader, needed map[int64]struct{}) (map[int64]string, error) {
	out := make(map[int64]string, len(needed))
	if len(needed) == 0 {
		return out, nil
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		id, text, ok := parseSentenceTSVLine(sc.Text())
		if !ok {
			continue
		}
		if _, want := needed[id]; want {
			out[id] = text
		}
	}
	return out, sc.Err()
}

func parseSentenceTSVLine(line string) (int64, string, bool) {
	// Format: id \t lang \t text
	t1 := strings.IndexByte(line, '\t')
	if t1 <= 0 {
		return 0, "", false
	}
	rest := line[t1+1:]
	t2 := strings.IndexByte(rest, '\t')
	if t2 <= 0 {
		return 0, "", false
	}
	id, err := strconv.ParseInt(strings.TrimSpace(line[:t1]), 10, 64)
	if err != nil || id <= 0 {
		return 0, "", false
	}
	text := strings.TrimSpace(rest[t2+1:])
	if text == "" {
		return 0, "", false
	}
	return id, text, true
}

func uniqueHanziStrings(runes []rune) []string {
	seen := make(map[rune]struct{}, len(runes))
	out := make([]string, 0, len(runes))
	for _, r := range runes {
		if _, ok := seen[r]; ok {
			continue
		}
		seen[r] = struct{}{}
		out = append(out, string(r))
	}
	return out
}

func annotateSentenceWithEngine(text string, engine *Engine) (string, int16) {
	if engine == nil {
		return "", 0
	}
	tokens := engine.Segment(text, nil)
	var parts []string
	var maxHSK int16
	for _, tok := range tokens {
		if !tok.IsChinese {
			trimmed := strings.TrimSpace(tok.Text)
			if trimmed != "" {
				parts = append(parts, trimmed)
			}
			continue
		}
		if tok.Word != nil && tok.Word.Pinyin != "" {
			parts = append(parts, tok.Word.Pinyin)
			if tok.Word.HSKLevelMin > maxHSK {
				maxHSK = tok.Word.HSKLevelMin
			}
		} else {
			parts = append(parts, tok.Text)
		}
		for _, h := range tok.Hanzi {
			if h.HSKLevelMin > maxHSK {
				maxHSK = h.HSKLevelMin
			}
		}
	}
	return strings.Join(parts, " "), maxHSK
}
