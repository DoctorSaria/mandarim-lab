package media

import "testing"

func TestParseSongIdentity(t *testing.T) {
	tests := []struct {
		title       string
		channel     string
		wantSong    string
		wantArtist  string
		wantVersion string
	}{
		{
			title:       "【黄霄雲x鸣潮】玄方主题曲 MV | 《定玄》",
			channel:     "黄霄雲 Huang Xiaoyun 粉丝 频道",
			wantSong:    "定玄",
			wantArtist:  "黄霄雲",
			wantVersion: "original",
		},
		{
			title:       "Reverse: 1999 - 「剑问长生」 鹭鸶剪 Cosplay Cover by 真栗Makuri",
			channel:     "真栗Makuri",
			wantSong:    "剑问长生",
			wantArtist:  "真栗Makuri",
			wantVersion: "cover",
		},
		{
			title:       "Reverse: 1999 - Rubuska the First 【野树莓一世】 Cosplay Cover by 真栗Makuri",
			channel:     "真栗Makuri",
			wantSong:    "野树莓一世",
			wantArtist:  "真栗Makuri",
			wantVersion: "cover",
		},
		{
			title:       "黄霄雲 - 星辰大海 (Live)",
			channel:     "CCTV",
			wantSong:    "星辰大海",
			wantArtist:  "黄霄雲",
			wantVersion: "live",
		},
	}

	for _, tc := range tests {
		got := ParseSongIdentity(tc.title, tc.channel)
		if got.SongTitle != tc.wantSong {
			t.Fatalf("ParseSongIdentity(%q).SongTitle = %q, want %q", tc.title, got.SongTitle, tc.wantSong)
		}
		if got.Artist != tc.wantArtist {
			t.Fatalf("ParseSongIdentity(%q).Artist = %q, want %q", tc.title, got.Artist, tc.wantArtist)
		}
		if got.VersionTag != tc.wantVersion {
			t.Fatalf("ParseSongIdentity(%q).VersionTag = %q, want %q", tc.title, got.VersionTag, tc.wantVersion)
		}
	}
}

func TestMatchSavedTrack(t *testing.T) {
	saved := []Track{
		{
			TrackKey:    "youtube:orig123",
			Title:       "【黄霄雲x鸣潮】玄方主题曲 MV | 《定玄》",
			SongTitle:   "定玄",
			Artist:      "黄霄雲",
			VersionTag:  "original",
			SongKey:     "定玄",
			DurationSec: 254,
			Cues:        []Cue{{StartSec: 10, EndSec: 14, Zh: "望亭台静立"}},
		},
	}

	// Exact same song & duration in a different YouTube link
	m, kind, sameVer, _ := MatchSavedTrack(saved, "《定玄》 Official Audio - 鸣潮OST", "Wuthering Waves", 250)
	if m == nil || kind != "same_song" || !sameVer {
		t.Fatalf("expected same_song match, got m=%v kind=%q sameVer=%v", m, kind, sameVer)
	}

	// Cover version of the same song
	m2, kind2, sameVer2, _ := MatchSavedTrack(saved, "《定玄》 Cover by 某歌手", "某歌手", 240)
	if m2 == nil || kind2 != "different_version" || sameVer2 {
		t.Fatalf("expected different_version for cover, got m=%v kind=%q sameVer=%v", m2, kind2, sameVer2)
	}

	// Much longer duration (e.g. extended MV cut) -> different_version
	m3, kind3, sameVer3, _ := MatchSavedTrack(saved, "《定玄》 MV", "Channel", 310)
	if m3 == nil || kind3 != "different_version" || sameVer3 {
		t.Fatalf("expected different_version for duration delta, got m=%v kind=%q sameVer=%v", m3, kind3, sameVer3)
	}

	// Unrelated song
	m4, kind4, _, _ := MatchSavedTrack(saved, "《野树莓一世》 Cover by 真栗Makuri", "真栗Makuri", 200)
	if m4 != nil || kind4 != "none" {
		t.Fatalf("expected no match for unrelated song, got m=%v kind=%q", m4, kind4)
	}
}
