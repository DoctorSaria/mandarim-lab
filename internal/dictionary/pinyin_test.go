package dictionary

import (
	"reflect"
	"testing"
)

func TestNumberedToMarks(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "tones 1 and 2", in: "zhong1 guo2", want: "zhōng guó"},
		{name: "tone 3 and 5", in: "wo3 men5", want: "wǒ men"},
		{name: "tone 4 with ou", in: "zou4", want: "zòu"},
		{name: "iu places tone on u", in: "liu2", want: "liú"},
		{name: "ui places tone on i", in: "dui4", want: "duì"},
		{name: "u colon umlaut", in: "lu:4 se4", want: "lǜ sè"},
		{name: "v as umlaut", in: "nv3 er2", want: "nǚ ér"},
		{name: "capitalized", in: "Zhong1 guo2", want: "Zhōng guó"},
		{name: "erhua r5", in: "hua1 r5", want: "huā r"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := NumberedToMarks(tc.in)
			if got != tc.want {
				t.Fatalf("NumberedToMarks(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestMarksToNumbered(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "concatenated 2 syllables", in: "fāzhǎn", want: "fa1 zhan3"},
		{name: "neutral tone suffix", in: "wǒmen", want: "wo3 men5"},
		{name: "apostrophe separator", in: "nǚ'ér", want: "nu:3 er2"},
		{name: "changan boundary", in: "Cháng'ān", want: "chang2 an1"},
		{name: "single neutral particle", in: "de", want: "de5"},
		{name: "capitalized China", in: "Zhōngguó", want: "zhong1 guo2"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := MarksToNumbered(tc.in)
			if got != tc.want {
				t.Fatalf("MarksToNumbered(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormalizePinyinForMatch(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "fā zhǎn", want: "fāzhǎn"},
		{in: "Zhōngguó", want: "zhōngguó"},
		{in: "nǚ'ér", want: "nǚér"},
		{in: "wǒ men", want: "wǒmen"},
	}
	for _, tc := range tests {
		if got := NormalizePinyinForMatch(tc.in); got != tc.want {
			t.Fatalf("NormalizePinyinForMatch(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSplitSyllablesWithTones(t *testing.T) {
	tests := []struct {
		name     string
		marks    string
		numbered string
		want     []SyllableTone
	}{
		{
			name:  "from marks fazhan",
			marks: "fāzhǎn",
			want: []SyllableTone{
				{Text: "fā", Tone: 1},
				{Text: "zhǎn", Tone: 3},
			},
		},
		{
			name:  "from marks women with neutral tone",
			marks: "wǒmen",
			want: []SyllableTone{
				{Text: "wǒ", Tone: 3},
				{Text: "men", Tone: 5},
			},
		},
		{
			name:     "from numbered cedict Zhong1 guo2",
			marks:    "Zhōng guó",
			numbered: "Zhong1 guo2",
			want: []SyllableTone{
				{Text: "Zhōng", Tone: 1},
				{Text: "guó", Tone: 2},
			},
		},
		{
			name:  "from marks nu er with apostrophe",
			marks: "nǚ'ér",
			want: []SyllableTone{
				{Text: "nǚ", Tone: 3},
				{Text: "ér", Tone: 2},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SplitSyllablesWithTones(tc.marks, tc.numbered)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SplitSyllablesWithTones(%q, %q) = %+v, want %+v", tc.marks, tc.numbered, got, tc.want)
			}
		})
	}
}
