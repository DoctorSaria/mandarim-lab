package anki

import (
	"reflect"
	"testing"
)

func TestExtractMeaningsFromHTML(t *testing.T) {
	zhongHTML := `
<div class="char"><span class="text-color1">中</span></div>
<span class="pinYinWrapper"><span class="text-color1">Zhōng</span></span>
<ul><li>(bound form) China</li><li>surname Zhong</li></ul>
<div class="char"><span class="text-color1">中</span></div>
<span class="pinYinWrapper"><span class="text-color1">zhōng</span></span>
<ul><li>within</li><li>middle</li></ul>
<div class="char"><span class="text-color4">中</span></div>
<span class="pinYinWrapper"><span class="text-color4">zhòng</span></span>
<ul><li>to hit (a target)</li><li>to win (a prize or lottery)</li></ul>`

	tests := []struct {
		name         string
		html         string
		targetPinyin string
		want         []string
	}{
		{
			name:         "matches specific reading zhong4",
			html:         zhongHTML,
			targetPinyin: "zhòng",
			want:         []string{"to hit (a target)", "to win (a prize or lottery)"},
		},
		{
			name:         "matches zhong1 case-insensitively across Zhōng and zhōng",
			html:         zhongHTML,
			targetPinyin: "zhōng",
			want:         []string{"(bound form) China", "surname Zhong", "within", "middle"},
		},
		{
			name:         "fallback to all li when pinyin wrapper does not match",
			html:         `<span class="pinYinWrapper">fā zhǎn</span><ul><li>development</li><li>to develop</li></ul>`,
			targetPinyin: "other",
			want:         []string{"development", "to develop"},
		},
		{
			name:         "matches spaced wrapper with concatenated target pinyin",
			html:         `<span class="pinYinWrapper">fā zhǎn</span><ul><li>development</li><li>to develop</li></ul>`,
			targetPinyin: "fāzhǎn",
			want:         []string{"development", "to develop"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractMeaningsFromHTML(tc.html, tc.targetPinyin)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ExtractMeaningsFromHTML() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNormalizePoS(t *testing.T) {
	tests := []struct {
		raw  string
		want []string
	}{
		{raw: "动", want: []string{"动"}},
		{raw: "形、介、（动、量）", want: []string{"形", "介", "动", "量"}},
		{raw: "名、（动）、名", want: []string{"名", "动"}},
		{raw: "", want: []string{}},
	}
	for _, tc := range tests {
		got := NormalizePoS(tc.raw)
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("NormalizePoS(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}
