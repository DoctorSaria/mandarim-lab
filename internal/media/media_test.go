package media

import "testing"

func TestNormalizeMediaURL(t *testing.T) {
	tests := []struct {
		raw      string
		wantPlat string
		wantKey  string
		wantOK   bool
	}{
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42s", "youtube", "youtube:dQw4w9WgXcQ", true},
		{"https://music.youtube.com/watch?v=abc123DEF45&list=PL1", "youtube", "youtube:abc123DEF45", true},
		{"https://youtu.be/abc123DEF45?si=xyz", "youtube", "youtube:abc123DEF45", true},
		{"https://www.youtube.com/shorts/xyz789ABC12", "youtube", "youtube:xyz789ABC12", true},
		{"https://www.bilibili.com/video/BV1xx411c7mD/?p=1", "bilibili", "bilibili:BV1xx411c7mD", true},
		{"https://m.bilibili.com/video/bv1ab411c7mD", "bilibili", "bilibili:BV1ab411c7mD", true},
		{"not-a-url", "", "", false},
	}
	for _, tc := range tests {
		plat, _, key, _, ok := NormalizeMediaURL(tc.raw)
		if ok != tc.wantOK || plat != tc.wantPlat || key != tc.wantKey {
			t.Fatalf("NormalizeMediaURL(%q) = (%q, %q, %v), want (%q, %q, %v)", tc.raw, plat, key, ok, tc.wantPlat, tc.wantKey, tc.wantOK)
		}
	}
}

func TestParseLyricsInput(t *testing.T) {
	lrc := "[00:05.50]你好世界\n[00:10.00]我爱音乐\n"
	cues := ParseLyricsInput(lrc, 0)
	if len(cues) != 2 || cues[0].StartSec != 5.5 || cues[0].EndSec != 10 || cues[1].Zh != "我爱音乐" {
		t.Fatalf("unexpected LRC cues: %+v", cues)
	}

	srt := "1\n00:00:01,200 --> 00:00:04,500\n今天天气很好\n\n2\n00:00:05,000 --> 00:00:08,000\n我们去散步\n"
	scues := ParseLyricsInput(srt, 0)
	if len(scues) != 2 || scues[0].StartSec != 1.2 || scues[0].EndSec != 4.5 || scues[1].Zh != "我们去散步" {
		t.Fatalf("unexpected SRT cues: %+v", scues)
	}

	plain := "[Verse 1]\n月光照在窗前\n我还在想你\n"
	pcues := ParseLyricsInput(plain, 20)
	if len(pcues) != 2 || pcues[0].StartSec != 0 || pcues[0].EndSec != 10 || pcues[1].StartSec != 10 {
		t.Fatalf("unexpected plain cues: %+v", pcues)
	}
}

func TestParseGeminiCuesResponse(t *testing.T) {
	raw := "Aqui está:\n```json\n[{\"start_sec\":0,\"end_sec\":4,\"zh\":\"你好\",\"pinyin\":\"nǐ hǎo\",\"pt\":\"Olá\"}]\n```"
	cues, err := ParseGeminiCuesResponse(raw)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(cues) != 1 || cues[0].Zh != "你好" || cues[0].Pt != "Olá" {
		t.Fatalf("unexpected cues: %+v", cues)
	}
}
