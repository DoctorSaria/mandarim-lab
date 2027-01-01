package media

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LyricsCandidate represents one real lyrics hit from LRCLIB or NetEase Cloud Music.
type LyricsCandidate struct {
	ID          string   `json:"id"`
	Provider    string   `json:"provider"` // "lrclib" | "netease"
	Title       string   `json:"title"`
	Artist      string   `json:"artist"`
	Album       string   `json:"album,omitempty"`
	DurationSec float64  `json:"duration_sec,omitempty"`
	HasSynced   bool     `json:"has_synced"`
	SyncedLRC   string   `json:"synced_lrc,omitempty"`
	PlainLyrics string   `json:"plain_lyrics,omitempty"`
	Preview     []string `json:"preview,omitempty"`
}

// SearchEndpoints allows overriding external API roots in unit tests.
type SearchEndpoints struct {
	LRCLIBBase  string
	NetEaseBase string
}

var defaultSearchEndpoints = SearchEndpoints{
	LRCLIBBase:  "https://lrclib.net",
	NetEaseBase: "https://music.163.com",
}

var (
	bracketNoiseRe = regexp.MustCompile(`(?i)[\[\(（【][^\]\)）】]*(official|mv|music\s*video|lyrics?|pinyin|eng\s*sub|vietsub|pt[\s-]?br|4k|hd|hq|1080p|60fps|live|cover|ver\.?|version|full|dynamic|动态歌词|歌詞|歌词|纯享|完整版|中文字幕|高音质|高清|官方|翻唱|现场|伴奏|无损|cc|sub|cc字幕|双语)[^\]\)）】]*[\]\)）】]`)
	wordNoiseRe    = regexp.MustCompile(`(?i)\b(official\s+(music\s+)?video|official\s+audio|official\s+mv|lyric\s+video|lyrics?|pinyin|eng\s*sub|4k|hd|hq|1080p|mv|ver\.?)\b`)
	cjkQuoteRe     = regexp.MustCompile(`[「『《》【】｜|丨/\\]+`)
	multiSpaceRe   = regexp.MustCompile(`\s+`)
)

// CleanSongSearchQuery removes common YouTube/Bilibili title clutter to improve lyrics search recall.
func CleanSongSearchQuery(title, artist string) string {
	t := strings.TrimSpace(title)
	a := strings.TrimSpace(artist)

	// Extract book-title quotes if present? No, just normalize delimiters into spaces.
	t = bracketNoiseRe.ReplaceAllString(t, " ")
	t = wordNoiseRe.ReplaceAllString(t, " ")
	t = cjkQuoteRe.ReplaceAllString(t, " ")
	t = strings.Trim(t, " -–—·:：")
	t = multiSpaceRe.ReplaceAllString(t, " ")

	a = bracketNoiseRe.ReplaceAllString(a, " ")
	a = multiSpaceRe.ReplaceAllString(a, " ")
	a = strings.Trim(a, " -–—·:：")

	if a != "" && !strings.Contains(strings.ToLower(t), strings.ToLower(a)) {
		return strings.TrimSpace(a + " " + t)
	}
	return strings.TrimSpace(t)
}

func buildPreviewLines(syncedLRC, plain string) []string {
	var rawLines []string
	if strings.TrimSpace(syncedLRC) != "" {
		cues := ParseLRC(syncedLRC)
		for _, c := range cues {
			if !IsNoiseCueText(c.Zh) {
				rawLines = append(rawLines, c.Zh)
				if len(rawLines) >= 3 {
					break
				}
			}
		}
		return rawLines
	}
	for _, ln := range strings.Split(strings.ReplaceAll(plain, "\r\n", "\n"), "\n") {
		ln = strings.TrimSpace(ln)
		if !IsNoiseCueText(ln) && !metaTag.MatchString(strings.ToLower(ln)) {
			rawLines = append(rawLines, ln)
			if len(rawLines) >= 3 {
				break
			}
		}
	}
	return rawLines
}

// SearchLyrics queries LRCLIB and NetEase Cloud Music in parallel and ranks synced matches first.
func SearchLyrics(ctx context.Context, httpClient *http.Client, query, title, artist string, targetDurationSec float64) ([]LyricsCandidate, string, error) {
	return SearchLyricsWithEndpoints(ctx, httpClient, defaultSearchEndpoints, query, title, artist, targetDurationSec)
}

// SearchLyricsWithEndpoints allows unit tests to target local mock HTTP servers.
func SearchLyricsWithEndpoints(ctx context.Context, httpClient *http.Client, ep SearchEndpoints, query, title, artist string, targetDurationSec float64) ([]LyricsCandidate, string, error) {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}
	usedQ := strings.TrimSpace(query)
	if usedQ == "" {
		usedQ = CleanSongSearchQuery(title, artist)
	}
	if usedQ == "" {
		return nil, "", fmt.Errorf("informe o título da música ou termo de busca")
	}

	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		all         []LyricsCandidate
		lrcErr      error
		neteaseErr  error
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		cands, err := searchLRCLIB(ctx, httpClient, ep.LRCLIBBase, usedQ)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			lrcErr = err
			return
		}
		all = append(all, cands...)
	}()
	go func() {
		defer wg.Done()
		cands, err := searchNetEase(ctx, httpClient, ep.NetEaseBase, usedQ)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			neteaseErr = err
			return
		}
		all = append(all, cands...)
	}()
	wg.Wait()

	// Deduplicate by provider + normalized title + artist + synced flag
	seen := make(map[string]bool)
	dedup := make([]LyricsCandidate, 0, len(all))
	for _, c := range all {
		if strings.TrimSpace(c.SyncedLRC) == "" && strings.TrimSpace(c.PlainLyrics) == "" {
			continue
		}
		k := strings.ToLower(fmt.Sprintf("%s|%s|%s|%v", c.Provider, c.Title, c.Artist, c.HasSynced))
		if seen[k] {
			continue
		}
		seen[k] = true
		dedup = append(dedup, c)
	}

	sort.SliceStable(dedup, func(i, j int) bool {
		if dedup[i].HasSynced != dedup[j].HasSynced {
			return dedup[i].HasSynced
		}
		if targetDurationSec > 0 && dedup[i].DurationSec > 0 && dedup[j].DurationSec > 0 {
			di := math.Abs(dedup[i].DurationSec - targetDurationSec)
			dj := math.Abs(dedup[j].DurationSec - targetDurationSec)
			if math.Abs(di-dj) > 2.0 {
				return di < dj
			}
		}
		return false
	})

	if len(dedup) > 12 {
		dedup = dedup[:12]
	}
	if len(dedup) == 0 && lrcErr != nil && neteaseErr != nil {
		return nil, usedQ, fmt.Errorf("lrclib: %v; netease: %v", lrcErr, neteaseErr)
	}
	return dedup, usedQ, nil
}

type lrclibItem struct {
	ID           int     `json:"id"`
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	AlbumName    string  `json:"albumName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	SyncedLyrics string  `json:"syncedLyrics"`
	PlainLyrics  string  `json:"plainLyrics"`
}

func searchLRCLIB(ctx context.Context, client *http.Client, baseURL, query string) ([]LyricsCandidate, error) {
	u := strings.TrimRight(baseURL, "/") + "/api/search?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MandarimLab/1.0 (+https://github.com/DoctorSaria/mandarim-lab)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var items []lrclibItem
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&items); err != nil {
		return nil, err
	}
	out := make([]LyricsCandidate, 0, len(items))
	for _, it := range items {
		if it.Instrumental {
			continue
		}
		synced := strings.TrimSpace(it.SyncedLyrics)
		plain := strings.TrimSpace(it.PlainLyrics)
		if synced == "" && plain == "" {
			continue
		}
		out = append(out, LyricsCandidate{
			ID:          "lrclib:" + strconv.Itoa(it.ID),
			Provider:    "lrclib",
			Title:       strings.TrimSpace(it.TrackName),
			Artist:      strings.TrimSpace(it.ArtistName),
			Album:       strings.TrimSpace(it.AlbumName),
			DurationSec: round2(it.Duration),
			HasSynced:   synced != "",
			SyncedLRC:   synced,
			PlainLyrics: plain,
			Preview:     buildPreviewLines(synced, plain),
		})
		if len(out) >= 6 {
			break
		}
	}
	return out, nil
}

type neteaseSearchResp struct {
	Result struct {
		Songs []struct {
			ID       int64  `json:"id"`
			Name     string `json:"name"`
			Duration int64  `json:"duration"`
			Artists  []struct {
				Name string `json:"name"`
			} `json:"artists"`
			Album struct {
				Name string `json:"name"`
			} `json:"album"`
		} `json:"songs"`
	} `json:"result"`
}

type neteaseLyricResp struct {
	LRC struct {
		Lyric string `json:"lyric"`
	} `json:"lrc"`
}

func searchNetEase(ctx context.Context, client *http.Client, baseURL, query string) ([]LyricsCandidate, error) {
	base := strings.TrimRight(baseURL, "/")
	searchURL := base + "/api/search/get/web?s=" + url.QueryEscape(query) + "&type=1&limit=6"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, searchURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", "https://music.163.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var parsed neteaseSearchResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&parsed); err != nil {
		return nil, err
	}
	songs := parsed.Result.Songs
	if len(songs) > 5 {
		songs = songs[:5]
	}
	if len(songs) == 0 {
		return nil, nil
	}

	out := make([]LyricsCandidate, len(songs))
	var wg sync.WaitGroup
	for i, s := range songs {
		wg.Add(1)
		go func(idx int, songID int64, name string, durMs int64, album string, artists []struct{ Name string `json:"name"` }) {
			defer wg.Done()
			lyricURL := fmt.Sprintf("%s/api/song/lyric?id=%d&lv=1&tv=-1", base, songID)
			lReq, lErr := http.NewRequestWithContext(ctx, http.MethodGet, lyricURL, nil)
			if lErr != nil {
				return
			}
			lReq.Header.Set("Referer", "https://music.163.com/")
			lReq.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36")
			lResp, lErr := client.Do(lReq)
			if lErr != nil {
				return
			}
			defer func() { _ = lResp.Body.Close() }()
			if lResp.StatusCode != http.StatusOK {
				return
			}
			var lr neteaseLyricResp
			if err := json.NewDecoder(io.LimitReader(lResp.Body, 1024*1024)).Decode(&lr); err != nil {
				return
			}
			rawLyric := strings.TrimSpace(lr.LRC.Lyric)
			if rawLyric == "" {
				return
			}
			artistNames := make([]string, 0, len(artists))
			for _, a := range artists {
				if n := strings.TrimSpace(a.Name); n != "" {
					artistNames = append(artistNames, n)
				}
			}
			hasSynced := lrcTagRe.MatchString(rawLyric)
			cand := LyricsCandidate{
				ID:          fmt.Sprintf("netease:%d", songID),
				Provider:    "netease",
				Title:       strings.TrimSpace(name),
				Artist:      strings.Join(artistNames, " / "),
				Album:       strings.TrimSpace(album),
				DurationSec: round2(float64(durMs) / 1000.0),
				HasSynced:   hasSynced,
			}
			if hasSynced {
				cand.SyncedLRC = rawLyric
				cand.Preview = buildPreviewLines(rawLyric, "")
			} else {
				cand.PlainLyrics = rawLyric
				cand.Preview = buildPreviewLines("", rawLyric)
			}
			out[idx] = cand
		}(i, s.ID, s.Name, s.Duration, s.Album.Name, s.Artists)
	}
	wg.Wait()

	filtered := make([]LyricsCandidate, 0, len(out))
	for _, c := range out {
		if c.ID != "" {
			filtered = append(filtered, c)
		}
	}
	return filtered, nil
}
