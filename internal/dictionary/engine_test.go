package dictionary

import (
	"reflect"
	"testing"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

func buildTestEngine() *Engine {
	hanzi := []domain.Hanzi{
		{Literal: "中", PinyinReadings: []string{"zhōng", "zhòng"}, MeaningsEN: []string{"middle", "China"}, Radical: "丨", StrokeCount: 4, HSKLevelMin: 1, IsStandaloneWord: true, AudioStorageKey: "cmn/cmn-中.mp3"},
		{Literal: "国", Traditional: "國", PinyinReadings: []string{"guó"}, MeaningsEN: []string{"country"}, Radical: "囗", StrokeCount: 8, HSKLevelMin: 1},
		{Literal: "企", PinyinReadings: []string{"qǐ"}, MeaningsEN: []string{"plan; enterprise"}, Radical: "人", StrokeCount: 6, HSKLevelMin: 5},
		{Literal: "业", Traditional: "業", PinyinReadings: []string{"yè"}, MeaningsEN: []string{"business; industry"}, Radical: "一", StrokeCount: 5, HSKLevelMin: 3},
		{Literal: "发", Traditional: "發", PinyinReadings: []string{"fā"}, MeaningsEN: []string{"send out; develop"}, Radical: "又", StrokeCount: 5, Decomposition: "⿺？又", HSKLevelMin: 3},
		{Literal: "展", PinyinReadings: []string{"zhǎn"}, MeaningsEN: []string{"open; expand"}, Radical: "尸", StrokeCount: 10, Decomposition: "⿸尸？", HSKLevelMin: 3},
		{Literal: "很", PinyinReadings: []string{"hěn"}, MeaningsEN: []string{"very"}, Radical: "彳", StrokeCount: 9, HSKLevelMin: 1},
		{Literal: "快", PinyinReadings: []string{"kuài"}, MeaningsEN: []string{"fast"}, Radical: "忄", StrokeCount: 7, HSKLevelMin: 1},
	}

	vocabs := []domain.VocabItem{
		{ID: "v-zhong1", Simplified: "中", Traditional: "中", Pinyin: "zhōng", PinyinNumbered: "zhong1", PoSTags: []string{"名"}, MeaningsEN: []string{"China", "middle"}, HSKLevelMin: 3, AudioStorageKey: "cmn/cmn-中.mp3"},
		{ID: "v-zhong4", Simplified: "中", Traditional: "中", Pinyin: "zhòng", PinyinNumbered: "zhong4", PoSTags: []string{"动"}, MeaningsEN: []string{"to hit (a target)"}, HSKLevelMin: 6, AudioStorageKey: "cmn/cmn-中.mp3"},
		{ID: "v-qiye", Simplified: "企业", Traditional: "企業", Pinyin: "qǐyè", PinyinNumbered: "qi3 ye4", PoSTags: []string{"名"}, MeaningsEN: []string{"company", "enterprise"}, HSKLevelMin: 5, AudioStorageKey: "cmn/cmn-企业.mp3"},
		{ID: "v-fazhan", Simplified: "发展", Traditional: "發展", Pinyin: "fāzhǎn", PinyinNumbered: "fa1 zhan3", PoSTags: []string{"动"}, MeaningsEN: []string{"development", "to develop"}, HSKLevelMin: 3, AudioStorageKey: "cmn/cmn-发展.mp3"},
	}

	cedict := []domain.CedictEntry{
		{Simplified: "中国", Traditional: "中國", PinyinNumbered: "Zhong1 guo2", PinyinMarks: "Zhōng guó", PoSTags: []string{"专"}, Definitions: []string{"China"}},
		{Simplified: "很快", Traditional: "很快", PinyinNumbered: "hen3 kuai4", PinyinMarks: "hěn kuài", PoSTags: []string{}, Definitions: []string{"very fast"}},
		{Simplified: "发展", Traditional: "發展", PinyinNumbered: "fa1 zhan3", PinyinMarks: "fā zhǎn", PoSTags: []string{"动"}, Definitions: []string{"development", "to develop"}},
	}

	return NewEngine(hanzi, vocabs, cedict)
}

func TestEngineSegmentAndAnalyze(t *testing.T) {
	eng := buildTestEngine()

	known := &UserKnownSnapshot{
		EnforceHanziFirstGate: true,
		HanziUnlockMinStab:    1.0,
		Hanzi: map[string]CardSummary{
			"发": {CardID: "c-fa", State: domain.FSRSStateReview, Reps: 3, Stability: 4.5},
			// "展" not learned yet!
		},
		VocabBySimplified: map[string]CardSummary{},
		VocabByID:         map[string]CardSummary{},
	}

	tests := []struct {
		name            string
		text            string
		cursor          int
		wantTokenText   string
		wantHoveredChar string
		wantHoverIdx    int
		wantSource      string
		wantPoSCode     string
		wantAudioURL    string
		wantGateReady   bool
		wantMissing     []string
	}{
		{
			name:            "simplified hover on second char 展 of 发展",
			text:            "中国企业发展很快。",
			cursor:          5,
			wantTokenText:   "发展",
			wantHoveredChar: "展",
			wantHoverIdx:    1,
			wantSource:      "hsk",
			wantPoSCode:     "动",
			wantAudioURL:    "/media/cmn/cmn-发展.mp3",
			wantGateReady:   false,
			wantMissing:     []string{"展"},
		},
		{
			name:            "traditional hover on 業 of 企業",
			text:            "中國企業發展很快。",
			cursor:          3,
			wantTokenText:   "企業",
			wantHoveredChar: "業",
			wantHoverIdx:    1,
			wantSource:      "hsk",
			wantPoSCode:     "名",
			wantAudioURL:    "/media/cmn/cmn-企业.mp3",
			wantGateReady:   false,
			wantMissing:     []string{"企", "业"},
		},
		{
			name:            "cedict word 中国 prioritized in segmentation",
			text:            "中国企业发展很快。",
			cursor:          0,
			wantTokenText:   "中国",
			wantHoveredChar: "中",
			wantHoverIdx:    0,
			wantSource:      "cedict",
			wantPoSCode:     "专",
			wantAudioURL:    "",
			wantGateReady:   false,
			wantMissing:     []string{"中", "国"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := eng.Analyze(tc.text, tc.cursor, known)
			if res.ActiveToken == nil {
				t.Fatalf("expected ActiveToken, got nil")
			}
			if res.ActiveToken.Text != tc.wantTokenText {
				t.Fatalf("ActiveToken.Text = %q, want %q", res.ActiveToken.Text, tc.wantTokenText)
			}
			if res.HoveredChar != tc.wantHoveredChar {
				t.Fatalf("HoveredChar = %q, want %q", res.HoveredChar, tc.wantHoveredChar)
			}
			if !res.ActiveToken.Hanzi[tc.wantHoverIdx].IsHovered {
				t.Fatalf("expected Hanzi[%d] IsHovered=true", tc.wantHoverIdx)
			}
			if res.ActiveToken.Hanzi[1-tc.wantHoverIdx].IsHovered {
				t.Fatalf("expected Hanzi[%d] IsHovered=false", 1-tc.wantHoverIdx)
			}
			if res.ActiveToken.Word == nil {
				t.Fatal("expected Word layer")
			}
			if res.ActiveToken.Word.Source != tc.wantSource {
				t.Fatalf("Word.Source = %q, want %q", res.ActiveToken.Word.Source, tc.wantSource)
			}
			if res.ActiveToken.Word.AudioURL != tc.wantAudioURL {
				t.Fatalf("Word.AudioURL = %q, want %q", res.ActiveToken.Word.AudioURL, tc.wantAudioURL)
			}
			if len(res.ActiveToken.PoS) == 0 || res.ActiveToken.PoS[0].Code != tc.wantPoSCode {
				t.Fatalf("PoS = %+v, want first code %q", res.ActiveToken.PoS, tc.wantPoSCode)
			}
			if res.ActiveToken.Word.HanziGateReady != tc.wantGateReady {
				t.Fatalf("HanziGateReady = %v, want %v", res.ActiveToken.Word.HanziGateReady, tc.wantGateReady)
			}
			if !reflect.DeepEqual(res.ActiveToken.Word.MissingHanzi, tc.wantMissing) {
				t.Fatalf("MissingHanzi = %v, want %v", res.ActiveToken.Word.MissingHanzi, tc.wantMissing)
			}
		})
	}
}

func TestEngineAlternateReadingsAndGateReady(t *testing.T) {
	eng := buildTestEngine()

	// Both 发 and 展 are learned
	known := &UserKnownSnapshot{
		EnforceHanziFirstGate: true,
		HanziUnlockMinStab:    1.0,
		Hanzi: map[string]CardSummary{
			"发": {CardID: "c-fa", State: domain.FSRSStateReview, Reps: 2, Stability: 2.0},
			"展": {CardID: "c-zhan", State: domain.FSRSStateReview, Reps: 1, Stability: 1.5},
		},
		VocabBySimplified: map[string]CardSummary{},
		VocabByID:         map[string]CardSummary{},
	}

	res := eng.Analyze("发展", 0, known)
	if res.ActiveToken == nil || res.ActiveToken.Word == nil {
		t.Fatal("expected active word")
	}
	if !res.ActiveToken.Word.HanziGateReady || len(res.ActiveToken.Word.MissingHanzi) != 0 {
		t.Fatalf("expected HanziGateReady=true, missing=0; got ready=%v missing=%v",
			res.ActiveToken.Word.HanziGateReady, res.ActiveToken.Word.MissingHanzi)
	}

	w, _, _, ok := eng.LookupWord("中", known)
	if !ok || w == nil {
		t.Fatal("expected lookup for 中")
	}
	if w.HSKLevelMin != 3 || len(w.AlternateReadings) == 0 || w.AlternateReadings[0].Pinyin != "zhòng" {
		t.Fatalf("expected HSK 3 zhōng primary and zhòng alternate, got word=%+v", w)
	}

	// Register a mined word dynamically in RAM
	eng.RegisterVocab(domain.VocabItem{
		ID:         "v-new",
		Simplified: "很快",
		Pinyin:     "hěnkuài",
		PoSTags:    []string{"副"},
		MeaningsEN: []string{"very fast"},
	})
	w2, _, pos2, ok := eng.LookupWord("很快", known)
	if !ok || w2.Source != "vocab" || w2.VocabID != "v-new" || pos2[0].Code != "副" {
		t.Fatalf("RegisterVocab did not update RAM lookup: ok=%v w=%+v pos=%+v", ok, w2, pos2)
	}
}
