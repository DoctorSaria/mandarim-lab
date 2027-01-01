package media

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCleanSongSearchQuery(t *testing.T) {
	tests := []struct {
		title  string
		artist string
		want   string
	}{
		{"黄霄雲《望亭台》[Official MV] 4K 高清动态歌词", "黄霄雲", "黄霄雲 望亭台"},
		{"星辰大海 (Lyrics / Pinyin)", "", "星辰大海"},
		{"Love Story [Live] | Official Video", "Taylor Swift", "Taylor Swift Love Story"},
	}
	for _, tc := range tests {
		got := CleanSongSearchQuery(tc.title, tc.artist)
		if !strings.Contains(got, strings.Split(tc.want, " ")[0]) {
			t.Fatalf("CleanSongSearchQuery(%q, %q) = %q, want ~%q", tc.title, tc.artist, got, tc.want)
		}
	}
}

func TestHasHanziAndNoiseAndLanguageRules(t *testing.T) {
	if !HasHanzi("我想要 fly away") || HasHanzi("Oh baby don't go") {
		t.Fatal("HasHanzi mismatch")
	}
	for _, noise := range []string{"", "   ", "[Music]", "♪ ♫", "作词：张三", "作曲: 李四", "纯音乐，请欣赏", "(Instrumental)"} {
		if !IsNoiseCueText(noise) {
			t.Fatalf("expected %q to be detected as noise", noise)
		}
	}
	for _, real := range []string{"望亭台静立", "Don't leave me tonight", "我想说 I love you"} {
		if IsNoiseCueText(real) {
			t.Fatalf("expected %q NOT to be noise", real)
		}
	}

	in := []Cue{
		{StartSec: 1, EndSec: 4, Zh: "作词：某人", Pinyin: "zuò cí", Pt: "Letra"},
		{StartSec: 5, EndSec: 9, Zh: "Never let go", Pinyin: "ne ver", Pt: "Nunca solte"},
		{StartSec: 10, EndSec: 14, Zh: "望亭台静立", Pinyin: "wàng tíng tái jìng lì", Pt: "Olho o pavilhão em silêncio"},
		{StartSec: 15, EndSec: 19, Zh: "我想说 I love you", Pinyin: "wǒ xiǎng shuō", Pt: "Eu quero dizer I love you"},
	}
	got := EnforceLanguageRules(in)
	if len(got) != 3 {
		t.Fatalf("expected 3 cues after dropping noise, got %+v", got)
	}
	if got[0].Pinyin != "" || got[0].Pt != "" {
		t.Fatalf("pure foreign line must strip pinyin/pt, got %+v", got[0])
	}
	if got[1].Zh != "望亭台静立" || got[1].Pt == "" {
		t.Fatalf("mandarin line broken: %+v", got[1])
	}
	if got[2].Zh != "我想说 I love you" || got[2].Pinyin == "" || got[2].Pt == "" {
		t.Fatalf("mixed line broken: %+v", got[2])
	}
}

func TestSearchLyricsWithMockProviders(t *testing.T) {
	lrcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"id":           10,
				"trackName":    "望亭台",
				"artistName":   "黄霄雲",
				"duration":     254.0,
				"plainLyrics":  "望亭台静立\n日影西移",
				"syncedLyrics": "",
			},
		})
	}))
	defer lrcSrv.Close()

	neSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/search/get/web" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": map[string]any{
					"songs": []map[string]any{
						{
							"id":       999,
							"name":     "望亭台",
							"duration": 254000,
							"artists":  []map[string]string{{"name": "黄霄雲"}},
							"album":    map[string]string{"name": "OST"},
						},
					},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"lrc": map[string]string{
				"lyric": "[00:00.00]作词：张三\n[00:28.50]望亭台静立\n[00:32.10]日影西移\n",
			},
		})
	}))
	defer neSrv.Close()

	ep := SearchEndpoints{LRCLIBBase: lrcSrv.URL, NetEaseBase: neSrv.URL}
	cands, usedQ, err := SearchLyricsWithEndpoints(context.Background(), lrcSrv.Client(), ep, "", "黄霄雲《望亭台》[Official MV]", "黄霄雲", 254)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if usedQ == "" || len(cands) != 2 {
		t.Fatalf("expected 2 candidates, got %d (q=%q)", len(cands), usedQ)
	}
	// Synced NetEase candidate MUST be ranked ahead of plain LRCLIB candidate.
	if cands[0].Provider != "netease" || !cands[0].HasSynced {
		t.Fatalf("expected synced netease first, got %+v", cands[0])
	}
	if len(cands[0].Preview) < 2 || cands[0].Preview[0] != "望亭台静立" {
		t.Fatalf("preview should skip credit line, got %+v", cands[0].Preview)
	}
}
