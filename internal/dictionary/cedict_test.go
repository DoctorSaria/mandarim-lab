package dictionary

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseCedict(t *testing.T) {
	input := strings.Join([]string{
		"# CC-CEDICT header comment",
		"",
		"發展 发展 [fa1 zhan3] /development/growth/to develop/to grow/to expand/",
		"企業 企业 [qi3 ye4] /company/firm/enterprise/corporation/CL:家[jia1]/",
		"個 个 [ge4] /individual/this/that/classifier for people or objects in general/",
		"中國 中国 [Zhong1 guo2] /China/",
		"發展 发展 [fa1 zhan3] /to evolve/CL:個|个[ge4]/",
		"爲 为 [wei4] /variant of 為|为[wei4]/because of/",
	}, "\n")

	entries, err := ParseCedict(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseCedict returned error: %v", err)
	}

	// Duplicate key (发展, 發展, fa1 zhan3) must be merged into 5 total entries.
	if len(entries) != 5 {
		t.Fatalf("got %d entries, want 5", len(entries))
	}

	// Entry 0: 发展 (merged)
	e0 := entries[0]
	if e0.Simplified != "发展" || e0.Traditional != "發展" || e0.PinyinMarks != "fā zhǎn" {
		t.Fatalf("unexpected entry 0: %+v", e0)
	}
	wantDefs0 := []string{"development", "growth", "to develop", "to grow", "to expand", "to evolve", "CL:個|个[ge4]"}
	if !reflect.DeepEqual(e0.Definitions, wantDefs0) {
		t.Fatalf("entry 0 defs = %v, want %v", e0.Definitions, wantDefs0)
	}
	if !reflect.DeepEqual(e0.PoSTags, []string{"动", "名"}) {
		t.Fatalf("entry 0 PoSTags = %v, want [动 名]", e0.PoSTags)
	}

	// Entry 2: 个 (classifier)
	if !reflect.DeepEqual(entries[2].PoSTags, []string{"量"}) {
		t.Fatalf("entry 2 PoSTags = %v, want [量]", entries[2].PoSTags)
	}

	// Entry 3: 中国 (proper noun)
	if !reflect.DeepEqual(entries[3].PoSTags, []string{"专"}) {
		t.Fatalf("entry 3 PoSTags = %v, want [专]", entries[3].PoSTags)
	}

	// Entry 4: variant_of
	if entries[4].VariantOf != "為|为[wei4]" {
		t.Fatalf("entry 4 VariantOf = %q, want %q", entries[4].VariantOf, "為|为[wei4]")
	}
}
