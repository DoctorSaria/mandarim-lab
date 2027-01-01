package media

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const MaxCues = 600

// Cue represents one timed subtitle/lyric line.
type Cue struct {
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
	Zh       string  `json:"zh"`
	Pinyin   string  `json:"pinyin,omitempty"`
	Pt       string  `json:"pt,omitempty"`
}

// Track stores a saved translated song/video linked to its canonical URL.
type Track struct {
	TrackKey    string  `json:"track_key"`
	Platform    string  `json:"platform"`
	VideoID     string  `json:"video_id"`
	URL         string  `json:"url"`
	Title       string  `json:"title"`
	Artist      string  `json:"artist,omitempty"`
	Source      string  `json:"source,omitempty"`
	DurationSec float64 `json:"duration_sec,omitempty"`
	Cues        []Cue   `json:"cues"`
	UpdatedAt   string  `json:"updated_at,omitempty"`
}

var (
	ytIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{6,20}$`)
	biliBVRe = regexp.MustCompile(`(?i)\b(BV[0-9A-Za-z]{8,14})\b`)
	lrcTagRe = regexp.MustCompile(`\[(\d{1,2}):(\d{2})(?:[.:](\d{1,3}))?\]`)
	srtTime  = regexp.MustCompile(`(\d{2}):(\d{2}):(\d{2})[,.](\d{1,3})\s*-->\s*(\d{2}):(\d{2}):(\d{2})[,.](\d{1,3})`)
	metaTag  = regexp.MustCompile(`^\[(ti|ar|al|by|offset|re|ve|length|verse|chorus|bridge|intro|outro|hook|pre-chorus|refrao|refrão|ponte)[^\]]*\]$`)
)

// NormalizeMediaURL extracts a canonical key for YouTube, YouTube Music, Shorts, and Bilibili URLs.
func NormalizeMediaURL(rawURL string) (platform, videoID, trackKey, canonicalURL string, ok bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", "", "", "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", "", "", false
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	host = strings.TrimPrefix(host, "m.")

	// YouTube & YouTube Music
	if host == "youtu.be" {
		id := strings.Trim(strings.Split(u.Path, "/")[1], "/")
		if len(strings.Split(u.Path, "/")) > 1 && ytIDRe.MatchString(id) {
			return "youtube", id, "youtube:" + id, "https://www.youtube.com/watch?v=" + id, true
		}
	}
	if host == "youtube.com" || host == "music.youtube.com" || host == "youtube-nocookie.com" {
		if v := u.Query().Get("v"); ytIDRe.MatchString(v) {
			return "youtube", v, "youtube:" + v, "https://www.youtube.com/watch?v=" + v, true
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live") && ytIDRe.MatchString(parts[1]) {
			id := parts[1]
			return "youtube", id, "youtube:" + id, "https://www.youtube.com/watch?v=" + id, true
		}
	}

	// Bilibili
	if strings.HasSuffix(host, "bilibili.com") {
		if m := biliBVRe.FindStringSubmatch(u.Path); len(m) > 1 {
			bvid := "BV" + m[1][2:]
			return "bilibili", bvid, "bilibili:" + bvid, "https://www.bilibili.com/video/" + bvid, true
		}
	}

	// Generic HTTP(S) fallback
	sum := sha1.Sum([]byte(trimmed))
	id := hex.EncodeToString(sum[:])[:12]
	return "web", id, "web:" + id, trimmed, true
}

func round2(v float64) float64 {
	if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

// SanitizeTrack normalizes metadata, clamps/sorts cues, and validates required fields.
func SanitizeTrack(t Track) (Track, error) {
	t.Title = strings.TrimSpace(t.Title)
	t.Artist = strings.TrimSpace(t.Artist)
	t.Source = strings.TrimSpace(t.Source)
	if t.Source == "" {
		t.Source = "gemini"
	}

	if t.URL != "" {
		if plat, vid, key, canon, ok := NormalizeMediaURL(t.URL); ok {
			t.Platform = plat
			t.VideoID = vid
			t.TrackKey = key
			t.URL = canon
		}
	} else if t.TrackKey != "" {
		if strings.HasPrefix(t.TrackKey, "youtube:") {
			id := strings.TrimPrefix(t.TrackKey, "youtube:")
			t.Platform = "youtube"
			t.VideoID = id
			t.URL = "https://www.youtube.com/watch?v=" + id
		} else if strings.HasPrefix(t.TrackKey, "bilibili:") {
			id := strings.TrimPrefix(t.TrackKey, "bilibili:")
			t.Platform = "bilibili"
			t.VideoID = id
			t.URL = "https://www.bilibili.com/video/" + id
		}
	}

	if t.TrackKey == "" || t.URL == "" {
		return t, errors.New("url ou track_key inválido")
	}
	if t.Title == "" {
		t.Title = t.TrackKey
	}
	if len([]rune(t.Title)) > 180 {
		t.Title = string([]rune(t.Title)[:180])
	}

	clean := make([]Cue, 0, len(t.Cues))
	for _, c := range t.Cues {
		zh := strings.TrimSpace(c.Zh)
		py := strings.TrimSpace(c.Pinyin)
		pt := strings.TrimSpace(c.Pt)
		if zh == "" && pt == "" {
			continue
		}
		start := round2(c.StartSec)
		end := round2(c.EndSec)
		if end <= start {
			end = round2(start + 4.0)
		}
		clean = append(clean, Cue{
			StartSec: start,
			EndSec:   end,
			Zh:       zh,
			Pinyin:   py,
			Pt:       pt,
		})
		if len(clean) >= MaxCues {
			break
		}
	}
	sort.SliceStable(clean, func(i, j int) bool {
		return clean[i].StartSec < clean[j].StartSec
	})
	for i := range clean {
		if i+1 < len(clean) && clean[i+1].StartSec > clean[i].StartSec && clean[i].EndSec > clean[i+1].StartSec {
			clean[i].EndSec = clean[i+1].StartSec
		}
	}
	t.Cues = clean
	if t.DurationSec < 0 {
		t.DurationSec = 0
	}
	return t, nil
}

func parseFrac(frac string) float64 {
	if frac == "" {
		return 0
	}
	n, _ := strconv.ParseFloat("0."+frac, 64)
	return n
}

// ParseLRC parses timed .lrc lyrics supporting multiple timestamp tags per line.
func ParseLRC(raw string) []Cue {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var cues []Cue
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		locs := lrcTagRe.FindAllStringSubmatchIndex(line, -1)
		if len(locs) == 0 {
			continue
		}
		lastEnd := locs[len(locs)-1][1]
		text := strings.TrimSpace(line[lastEnd:])
		if text == "" {
			continue
		}
		for _, loc := range locs {
			mm, _ := strconv.Atoi(line[loc[2]:loc[3]])
			ss, _ := strconv.Atoi(line[loc[4]:loc[5]])
			frac := ""
			if loc[6] >= 0 && loc[7] >= 0 {
				frac = line[loc[6]:loc[7]]
			}
			sec := float64(mm*60+ss) + parseFrac(frac)
			cues = append(cues, Cue{
				StartSec: round2(sec),
				Zh:       text,
			})
		}
	}
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].StartSec < cues[j].StartSec })
	for i := range cues {
		if i+1 < len(cues) && cues[i+1].StartSec > cues[i].StartSec {
			cues[i].EndSec = cues[i+1].StartSec
		} else {
			cues[i].EndSec = round2(cues[i].StartSec + 4.5)
		}
	}
	return cues
}

// ParseSRT parses standard SubRip .srt subtitles.
func ParseSRT(raw string) []Cue {
	norm := strings.ReplaceAll(strings.TrimSpace(raw), "\r\n", "\n")
	blocks := strings.Split(norm, "\n\n")
	var cues []Cue
	for _, block := range blocks {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		if len(lines) < 2 {
			continue
		}
		timeIdx := -1
		var m []string
		for i, ln := range lines {
			if match := srtTime.FindStringSubmatch(ln); len(match) == 9 {
				timeIdx = i
				m = match
				break
			}
		}
		if timeIdx < 0 || timeIdx+1 >= len(lines) {
			continue
		}
		toSec := func(h, min, s, ms string) float64 {
			hh, _ := strconv.Atoi(h)
			mm, _ := strconv.Atoi(min)
			ss, _ := strconv.Atoi(s)
			return float64(hh*3600+mm*60+ss) + parseFrac(ms)
		}
		start := round2(toSec(m[1], m[2], m[3], m[4]))
		end := round2(toSec(m[5], m[6], m[7], m[8]))
		if end <= start {
			end = round2(start + 3.0)
		}
		text := strings.TrimSpace(strings.Join(lines[timeIdx+1:], " "))
		if text == "" {
			continue
		}
		cues = append(cues, Cue{
			StartSec: start,
			EndSec:   end,
			Zh:       text,
		})
	}
	return cues
}

// ParseLyricsInput auto-detects LRC, SRT, or plain line-by-line lyrics.
func ParseLyricsInput(raw string, durationSec float64) []Cue {
	if srtTime.MatchString(raw) {
		if cues := ParseSRT(raw); len(cues) > 0 {
			return cues
		}
	}
	if lrcTagRe.MatchString(raw) {
		if cues := ParseLRC(raw); len(cues) > 0 {
			return cues
		}
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	clean := make([]string, 0, len(lines))
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		if metaTag.MatchString(strings.ToLower(ln)) {
			continue
		}
		clean = append(clean, ln)
		if len(clean) >= MaxCues {
			break
		}
	}
	if len(clean) == 0 {
		return nil
	}
	step := 4.0
	if durationSec >= float64(len(clean))*1.5 {
		step = durationSec / float64(len(clean))
	}
	cues := make([]Cue, 0, len(clean))
	for i, txt := range clean {
		start := round2(float64(i) * step)
		end := round2(float64(i+1) * step)
		cues = append(cues, Cue{
			StartSec: start,
			EndSec:   end,
			Zh:       txt,
		})
	}
	return cues
}

// ParseGeminiCuesResponse extracts a JSON array of Cue objects from a model response.
func ParseGeminiCuesResponse(text string) ([]Cue, error) {
	s := strings.TrimSpace(text)
	if s == "" {
		return nil, errors.New("resposta vazia da IA")
	}
	if idx := strings.Index(s, "```"); idx >= 0 {
		rest := s[idx+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			s = strings.TrimSpace(rest[:end])
		}
	}
	start := strings.IndexByte(s, '[')
	end := strings.LastIndexByte(s, ']')
	if start < 0 || end <= start {
		return nil, errors.New("JSON de legendas não encontrado na resposta")
	}
	var cues []Cue
	if err := json.Unmarshal([]byte(s[start:end+1]), &cues); err != nil {
		return nil, fmt.Errorf("falha ao interpretar legendas JSON: %w", err)
	}
	if len(cues) == 0 {
		return nil, errors.New("nenhuma linha de legenda retornada")
	}
	return cues, nil
}
