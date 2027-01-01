package media

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
)

// SongIdentity holds normalized song metadata extracted from noisy YouTube/Bilibili titles.
type SongIdentity struct {
	SongTitle  string `json:"song_title"`
	Artist     string `json:"artist"`
	VersionTag string `json:"version_tag"` // "original" | "cover" | "live" | "remix"
	SongKey    string `json:"song_key"`
}

var (
	bookTitleRe    = regexp.MustCompile(`《([^》]{1,60})》`)
	cornerTitleRe  = regexp.MustCompile(`「([^」]{1,60})」`)
	lentTitleRe    = regexp.MustCompile(`【([^】]{1,40})】`)
	coverByRe      = regexp.MustCompile(`(?i)(?:cosplay\s+)?(?:cover|翻唱)\s*(?:by|[:：])\s*([^|｜/／♪\-\[\(（【]{1,40})`)
	genericByRe    = regexp.MustCompile(`(?i)\bby\s+([^|｜/／♪\-\[\(（【]{2,36})`)
	collabArtistRe = regexp.MustCompile(`【\s*([^】xX×]{1,24}?)\s*[xX×][^】]{1,24}】`)
	versionCoverRe = regexp.MustCompile(`(?i)(cover|翻唱|cosplay\s+cover)`)
	versionLiveRe  = regexp.MustCompile(`(?i)(\blive\b|现场|現場|concert|演唱会|演唱會|纯享|純享|unplugged)`)
	versionRemixRe = regexp.MustCompile(`(?i)(\bremix\b|\bdj\b|nightcore|slowed|sped\s*up|\bpiano\b|acoustic|orchestral|guitar\s+ver|ver\.|版本|remix版)`)
	channelNoiseRe = regexp.MustCompile(`(?i)\s*([-–|]\s*topic|official(\s+channel)?|粉丝\s*频道|粉絲\s*頻道|vevo|音乐|音樂)\s*$`)
	mashupSepRe    = regexp.MustCompile(`[|｜♪♫]+`)
)

func cleanChannelName(channel string) string {
	s := strings.TrimSpace(channel)
	for {
		next := strings.TrimSpace(channelNoiseRe.ReplaceAllString(s, ""))
		if next == s {
			break
		}
		s = next
	}
	return s
}

func detectVersionTag(raw string) string {
	if versionCoverRe.MatchString(raw) {
		return "cover"
	}
	if versionLiveRe.MatchString(raw) {
		return "live"
	}
	if versionRemixRe.MatchString(raw) {
		return "remix"
	}
	return "original"
}

// NormalizeSongKey converts a song title into a compact comparable key (keeps CJK, letters, and digits).
func NormalizeSongKey(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		if unicode.Is(unicode.Han, r) || unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ParseSongIdentity extracts canonical song title, artist, version tag, and comparable SongKey from YouTube/Bilibili titles.
func ParseSongIdentity(rawTitle, channelName string) SongIdentity {
	raw := strings.TrimSpace(rawTitle)
	version := detectVersionTag(raw)

	var songTitle string
	// 1. Prefer 《...》 (standard Chinese song title marks)
	if m := bookTitleRe.FindStringSubmatch(raw); len(m) > 1 {
		songTitle = strings.TrimSpace(m[1])
	}
	// 2. Otherwise 「...」
	if songTitle == "" {
		if m := cornerTitleRe.FindStringSubmatch(raw); len(m) > 1 {
			songTitle = strings.TrimSpace(m[1])
		}
	}
	// 3. Otherwise 【...】 when it looks like a song title (has Hanzi and isn't a collab tag or MV/Official)
	if songTitle == "" {
		matches := lentTitleRe.FindAllStringSubmatch(raw, -1)
		for _, m := range matches {
			cand := strings.TrimSpace(m[1])
			low := strings.ToLower(cand)
			if cand == "" || strings.Contains(low, "official") || strings.Contains(low, "mv") || strings.Contains(cand, "×") || regexp.MustCompile(`[a-zA-Z0-9\p{Han}]x[a-zA-Z0-9\p{Han}]`).MatchString(cand) {
				continue
			}
			if HasHanzi(cand) {
				songTitle = cand
				break
			}
		}
	}
	// 4. Fallback: clean primary segment before mashup separators (| / ♪)
	if songTitle == "" {
		primary := raw
		if parts := mashupSepRe.Split(raw, -1); len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
			primary = strings.TrimSpace(parts[0])
		}
		songTitle = CleanSongSearchQuery(primary, "")
	}
	if len([]rune(songTitle)) > 64 {
		songTitle = strings.TrimSpace(string([]rune(songTitle)[:64]))
	}

	var artist string
	// 1. "Cover by <Artist>" / "by <Artist>"
	if m := coverByRe.FindStringSubmatch(raw); len(m) > 1 {
		artist = strings.TrimSpace(m[1])
	} else if m := collabArtistRe.FindStringSubmatch(raw); len(m) > 1 {
		artist = strings.TrimSpace(m[1])
	} else if m := genericByRe.FindStringSubmatch(raw); len(m) > 1 {
		artist = strings.TrimSpace(m[1])
	}
	// 2. "<Artist> - <Song>" pattern when songTitle wasn't taken from a game prefix
	if artist == "" {
		if idx := strings.IndexAny(raw, "-–—"); idx > 0 {
			prefix := strings.TrimSpace(raw[:idx])
			prefix = cleanChannelName(prefix)
			if prefix != "" && len([]rune(prefix)) <= 30 && !strings.Contains(strings.ToLower(prefix), "reverse: 1999") && !strings.Contains(strings.ToLower(prefix), "reverse") {
				artist = prefix
			}
		}
	}
	// If fallback songTitle still starts with "<artist> - ", strip the artist prefix cleanly.
	if artist != "" && strings.HasPrefix(strings.ToLower(songTitle), strings.ToLower(artist)) {
		rest := strings.TrimSpace(songTitle[len(artist):])
		rest = strings.TrimLeft(rest, " -–—·:：")
		if rest != "" {
			songTitle = rest
		}
	}
	// 3. Fallback to cleaned channel name
	if artist == "" {
		artist = cleanChannelName(channelName)
	}
	artist = strings.Trim(artist, " -–—·:：")
	if len([]rune(artist)) > 48 {
		artist = strings.TrimSpace(string([]rune(artist)[:48]))
	}

	return SongIdentity{
		SongTitle:  songTitle,
		Artist:     artist,
		VersionTag: version,
		SongKey:    NormalizeSongKey(songTitle),
	}
}

func songKeysMatch(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	// Avoid false positives on very short titles
	minLen := len([]rune(a))
	if lb := len([]rune(b)); lb < minLen {
		minLen = lb
	}
	hasZh := HasHanzi(a) && HasHanzi(b)
	if (hasZh && minLen >= 2) || (!hasZh && minLen >= 5) {
		return strings.Contains(a, b) || strings.Contains(b, a)
	}
	return false
}

// MatchSavedTrack searches existing saved tracks for the same song across different links/versions.
// Returns (matchedTrack, matchType, sameVersion, note).
// matchType is "same_song" | "different_version" | "none".
func MatchSavedTrack(tracks []Track, rawTitle, channelName string, durationSec float64) (*Track, string, bool, string) {
	cur := ParseSongIdentity(rawTitle, channelName)
	if cur.SongKey == "" {
		return nil, "none", false, ""
	}

	var bestDiff *Track
	var bestDiffNote string

	for i := range tracks {
		t := tracks[i]
		if len(t.Cues) == 0 {
			continue
		}
		tID := SongIdentity{
			SongTitle:  t.SongTitle,
			Artist:     t.Artist,
			VersionTag: t.VersionTag,
			SongKey:    t.SongKey,
		}
		if tID.SongKey == "" {
			tID = ParseSongIdentity(t.Title, t.Artist)
		}
		if tID.VersionTag == "" {
			tID.VersionTag = "original"
		}
		if !songKeysMatch(cur.SongKey, tID.SongKey) {
			continue
		}

		sameTag := cur.VersionTag == tID.VersionTag
		durClose := durationSec <= 0 || t.DurationSec <= 0 || math.Abs(durationSec-t.DurationSec) <= 18
		if sameTag && durClose {
			cp := t
			return &cp, "same_song", true, "Mesma música já traduzida em outro link — reuse sem gastar IA!"
		}

		if bestDiff == nil {
			cp := t
			bestDiff = &cp
			if !sameTag {
				bestDiffNote = fmt.Sprintf("Mesma música, versão diferente (%s → %s). Reuse a letra e ajuste o tempo!", tID.VersionTag, cur.VersionTag)
			} else {
				bestDiffNote = fmt.Sprintf("Mesma música com duração diferente (%.0fs vs %.0fs). Reuse a letra e alinhe o tempo!", t.DurationSec, durationSec)
			}
		}
	}

	if bestDiff != nil {
		return bestDiff, "different_version", false, bestDiffNote
	}
	return nil, "none", false, ""
}
