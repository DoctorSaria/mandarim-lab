package dictionary

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestParseMakeMeAHanzi(t *testing.T) {
	dictJSON := strings.Join([]string{
		`{"character":"发","definition":"hair; to send out","pinyin":["fā","fà"],"decomposition":"⿺？又","etymology":{"type":"ideographic","hint":"hand"},"radical":"又"}`,
		`{"character":"bad","definition":"ignored multi char","pinyin":["x"]}`,
	}, "\n")
	graphicsJSON := strings.Join([]string{
		`{"character":"发","strokes":["M 0 0 L 10 10","M 5 0 L 5 10","M 1 2 L 3 4"],"medians":[[[0,0],[10,10]],[[5,0],[5,10]],[[1,2],[3,4]]]}`,
		`{"character":"展","strokes":["M 0 0 L 1 1"],"medians":[[[0,0],[1,1]]]}`,
	}, "\n")

	m, err := ParseMakeMeAHanzi(strings.NewReader(dictJSON), strings.NewReader(graphicsJSON))
	if err != nil {
		t.Fatalf("ParseMakeMeAHanzi failed: %v", err)
	}

	if len(m) != 2 {
		t.Fatalf("got %d hanzi, want 2 (ignoring 'bad')", len(m))
	}

	fa := m["发"]
	if fa == nil {
		t.Fatal("missing 发")
	}
	if fa.Radical != "又" || fa.StrokeCount != 3 {
		t.Fatalf("unexpected radical/strokeCount: radical=%q strokes=%d", fa.Radical, fa.StrokeCount)
	}
	if !reflect.DeepEqual(fa.PinyinReadings, []string{"fā", "fà"}) {
		t.Fatalf("PinyinReadings = %v", fa.PinyinReadings)
	}
	if !json.Valid(fa.StrokesSVG) || !json.Valid(fa.Etymology) {
		t.Fatalf("invalid json fields: strokes=%s ety=%s", fa.StrokesSVG, fa.Etymology)
	}

	zhan := m["展"]
	if zhan == nil || zhan.StrokeCount != 1 {
		t.Fatalf("unexpected graphics-only hanzi 展: %+v", zhan)
	}
}
