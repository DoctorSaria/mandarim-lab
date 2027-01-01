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
	raw := "Aqui está:\n```json\n[" +
		"{\"start\":\"01:03\",\"end\":\"01:07\",\"zh\":\"月下旋身赴此间\",\"pinyin\":\"yuè xià xuán shēn fù cǐ jiān\",\"pt\":\"Giro sob a lua\"}," +
		"{\"start\":\"01:02.50\",\"end\":\"01:05.75\",\"zh\":\"望亭台静立\"}," +
		"{\"start\":\"00:01:03,200\",\"end\":\"00:01:06,400\",\"zh\":\"日影西移\"}," +
		"{\"start_sec\":56,\"end_sec\":60,\"zh\":\"岂肯在人溺\"}" +
		"]\n```"
	cues, err := ParseGeminiCuesResponse(raw)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(cues) != 4 {
		t.Fatalf("expected 4 cues, got %d", len(cues))
	}
	if cues[0].StartSec != 63 || cues[0].EndSec != 67 || cues[0].Zh != "月下旋身赴此间" {
		t.Fatalf("unexpected MM:SS cue[0]: %+v", cues[0])
	}
	if cues[1].StartSec != 62.5 || cues[1].EndSec != 65.75 {
		t.Fatalf("unexpected MM:SS.xx cue[1]: %+v", cues[1])
	}
	if cues[2].StartSec != 63.2 || cues[2].EndSec != 66.4 {
		t.Fatalf("unexpected HH:MM:SS,mmm cue[2]: %+v", cues[2])
	}
	if cues[3].StartSec != 56 || cues[3].EndSec != 60 {
		t.Fatalf("unexpected legacy numeric cue[3]: %+v", cues[3])
	}
}
