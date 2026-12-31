// Package grammar provides the evolving Mandarin Grammar & Pitfalls Course
// with builtin lessons, Gemini lesson block parsing, and progress aggregation.
package grammar

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed data/builtin_course.json
var rawBuiltinJSON []byte

var lessonBlockRE = regexp.MustCompile(`(?s):::lesson\s*\n(.*?)\n:::`)

// Track groups related grammar lessons into a progressive study track.
type Track struct {
	ID             string `json:"id"`
	Icon           string `json:"icon"`
	Title          string `json:"title"`
	Subtitle       string `json:"subtitle"`
	TotalLessons   int    `json:"total_lessons,omitempty"`
	MasteredCount  int    `json:"mastered_count,omitempty"`
	StudyingCount  int    `json:"studying_count,omitempty"`
	CompletionPct  int    `json:"completion_pct,omitempty"`
}

// UseItem explains one specific nuance or sub-use of a grammar pattern.
type UseItem struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// Example is a practical Mandarin sentence inside a grammar lesson.
type Example struct {
	ZH     string `json:"zh"`
	Pinyin string `json:"pinyin,omitempty"`
	PT     string `json:"pt"`
	Note   string `json:"note,omitempty"`
}

// QuizItem is an interactive multiple-choice comprehension check.
type QuizItem struct {
	Prompt  string   `json:"prompt"`
	Options []string `json:"options"`
	Answer  int      `json:"answer"`
	Explain string   `json:"explain,omitempty"`
}

// Lesson represents either a builtin or AI/user-created grammar lesson.
type Lesson struct {
	ID        string     `json:"id"`
	Track     string     `json:"track"`
	Order     int        `json:"order,omitempty"`
	HSKLevel  int        `json:"hsk_level,omitempty"`
	Title     string     `json:"title"`
	Pattern   string     `json:"pattern,omitempty"`
	Summary   string     `json:"summary"`
	Uses      []UseItem  `json:"uses,omitempty"`
	Examples  []Example  `json:"examples,omitempty"`
	Pitfall   string     `json:"pitfall,omitempty"`
	Quiz      []QuizItem `json:"quiz,omitempty"`
	Tags      []string   `json:"tags,omitempty"`
	Source    string     `json:"source"` // "builtin" | "tutor_ai" | "user"
	CreatedAt string     `json:"created_at,omitempty"`
}

// Progress tracks the user's status for one lesson.
type Progress struct {
	Status     string `json:"status"` // "not_started" | "studying" | "mastered"
	QuizPassed bool   `json:"quiz_passed,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

// LessonView combines a Lesson with its track metadata and user progress.
type LessonView struct {
	Lesson
	TrackTitle string `json:"track_title"`
	TrackIcon  string `json:"track_icon"`
	Status     string `json:"status"`
	QuizPassed bool   `json:"quiz_passed"`
	IsCustom   bool   `json:"is_custom"`
}

// TrackGroup pairs a Track summary with its ordered lessons.
type TrackGroup struct {
	Track   Track        `json:"track"`
	Lessons []LessonView `json:"lessons"`
}

// CourseView is the complete merged view rendered by /grammar and API endpoints.
type CourseView struct {
	Tracks        []Track      `json:"tracks"`
	Groups        []TrackGroup `json:"groups"`
	AllLessons    []LessonView `json:"all_lessons"`
	TotalLessons  int          `json:"total_lessons"`
	MasteredCount int          `json:"mastered_count"`
	StudyingCount int          `json:"studying_count"`
	CustomCount   int          `json:"custom_count"`
	CompletionPct int          `json:"completion_pct"`
}

type builtinFile struct {
	Tracks  []Track  `json:"tracks"`
	Lessons []Lesson `json:"lessons"`
}

var (
	builtinOnce sync.Once
	builtinData builtinFile
)

func loadBuiltin() builtinFile {
	builtinOnce.Do(func() {
		if err := json.Unmarshal(rawBuiltinJSON, &builtinData); err != nil {
			panic(fmt.Sprintf("grammar: builtin_course.json inválido: %v", err))
		}
	})
	return builtinData
}

// Tracks returns the ordered catalog of grammar tracks.
func Tracks() []Track {
	d := loadBuiltin()
	out := make([]Track, len(d.Tracks))
	copy(out, d.Tracks)
	return out
}

// BuiltinLessons returns a copy of all curated builtin grammar lessons.
func BuiltinLessons() []Lesson {
	d := loadBuiltin()
	out := make([]Lesson, len(d.Lessons))
	copy(out, d.Lessons)
	return out
}

// NormalizeTrack maps arbitrary track strings to a supported track ID.
func NormalizeTrack(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "particles", "complements", "structures", "traps", "pronunciation", "custom":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "custom"
	}
}

// NormalizeStatus validates a lesson progress status value.
func NormalizeStatus(raw string) string {
	switch strings.TrimSpace(raw) {
	case "studying", "mastered":
		return strings.TrimSpace(raw)
	default:
		return "not_started"
	}
}

// MergeCourse combines builtin lessons, custom/AI lessons, and progress into a filtered CourseView.
func MergeCourse(custom []Lesson, progress map[string]Progress, trackFilter, query string) CourseView {
	tracks := Tracks()
	trackMap := make(map[string]Track, len(tracks))
	for _, t := range tracks {
		trackMap[t.ID] = t
	}

	all := make([]LessonView, 0, len(loadBuiltin().Lessons)+len(custom))
	appendLesson := func(l Lesson, isCustom bool) {
		tid := NormalizeTrack(l.Track)
		if l.Source == "" {
			if isCustom {
				l.Source = "tutor_ai"
			} else {
				l.Source = "builtin"
			}
		}
		l.Track = tid
		tMeta := trackMap[tid]
		p := progress[l.ID]
		status := NormalizeStatus(p.Status)
		all = append(all, LessonView{
			Lesson:     l,
			TrackTitle: tMeta.Title,
			TrackIcon:  tMeta.Icon,
			Status:     status,
			QuizPassed: p.QuizPassed,
			IsCustom:   isCustom,
		})
	}

	for _, l := range BuiltinLessons() {
		appendLesson(l, false)
	}
	customSorted := make([]Lesson, len(custom))
	copy(customSorted, custom)
	sort.SliceStable(customSorted, func(i, j int) bool {
		return customSorted[i].CreatedAt > customSorted[j].CreatedAt
	})
	for _, l := range customSorted {
		appendLesson(l, true)
	}

	// Compute global and per-track stats before applying search/track filter.
	cv := CourseView{
		TotalLessons: len(all),
		CustomCount:  len(custom),
	}
	tStats := make(map[string]*Track, len(tracks))
	for i := range tracks {
		tStats[tracks[i].ID] = &tracks[i]
	}
	for _, lv := range all {
		if ts, ok := tStats[lv.Track]; ok {
			ts.TotalLessons++
			if lv.Status == "mastered" {
				ts.MasteredCount++
			} else if lv.Status == "studying" {
				ts.StudyingCount++
			}
		}
		if lv.Status == "mastered" {
			cv.MasteredCount++
		} else if lv.Status == "studying" {
			cv.StudyingCount++
		}
	}
	for i := range tracks {
		if tracks[i].TotalLessons > 0 {
			tracks[i].CompletionPct = (tracks[i].MasteredCount * 100) / tracks[i].TotalLessons
		}
	}
	if cv.TotalLessons > 0 {
		cv.CompletionPct = (cv.MasteredCount * 100) / cv.TotalLessons
	}
	cv.Tracks = tracks

	// Apply track + search filter.
	q := strings.ToLower(strings.TrimSpace(query))
	tf := strings.TrimSpace(trackFilter)
	groupMap := make(map[string][]LessonView, len(tracks))
	for _, lv := range all {
		if tf != "" && tf != "all" {
			if tf == "ai" {
				if !lv.IsCustom {
					continue
				}
			} else if lv.Track != tf {
				continue
			}
		}
		if q != "" && !matchesQuery(lv, q) {
			continue
		}
		cv.AllLessons = append(cv.AllLessons, lv)
		groupMap[lv.Track] = append(groupMap[lv.Track], lv)
	}

	for _, t := range tracks {
		list := groupMap[t.ID]
		if len(list) == 0 {
			continue
		}
		cv.Groups = append(cv.Groups, TrackGroup{
			Track:   t,
			Lessons: list,
		})
	}

	return cv
}

func matchesQuery(lv LessonView, q string) bool {
	if strings.Contains(strings.ToLower(lv.Title), q) ||
		strings.Contains(strings.ToLower(lv.Pattern), q) ||
		strings.Contains(strings.ToLower(lv.Summary), q) ||
		strings.Contains(strings.ToLower(lv.Pitfall), q) {
		return true
	}
	for _, tag := range lv.Tags {
		if strings.Contains(strings.ToLower(tag), q) {
			return true
		}
	}
	for _, ex := range lv.Examples {
		if strings.Contains(strings.ToLower(ex.ZH), q) || strings.Contains(strings.ToLower(ex.PT), q) {
			return true
		}
	}
	return false
}

// ParseLessonBlocks extracts :::lesson {json} ::: blocks from an LLM reply.
func ParseLessonBlocks(raw string) ([]Lesson, string) {
	matches := lessonBlockRE.FindAllStringSubmatch(raw, -1)
	if len(matches) == 0 {
		return nil, strings.TrimSpace(raw)
	}
	var out []Lesson
	for i, m := range matches {
		body := strings.TrimSpace(m[1])
		body = strings.TrimPrefix(body, "```json")
		body = strings.TrimPrefix(body, "```")
		body = strings.TrimSuffix(body, "```")
		body = strings.TrimSpace(body)
		var l Lesson
		if err := json.Unmarshal([]byte(body), &l); err != nil {
			continue
		}
		l = SanitizeCustomLesson(l, fmt.Sprintf("ai-%d-%d", time.Now().UTC().Unix(), i))
		if l.Title == "" || l.Summary == "" {
			continue
		}
		out = append(out, l)
	}
	cleaned := strings.TrimSpace(lessonBlockRE.ReplaceAllString(raw, ""))
	return out, cleaned
}

// SanitizeCustomLesson normalizes fields for a user or Gemini-generated lesson.
func SanitizeCustomLesson(l Lesson, fallbackID string) Lesson {
	l.ID = strings.TrimSpace(l.ID)
	if l.ID == "" {
		l.ID = fallbackID
	}
	l.Track = NormalizeTrack(l.Track)
	l.Title = strings.TrimSpace(l.Title)
	l.Pattern = strings.TrimSpace(l.Pattern)
	l.Summary = strings.TrimSpace(l.Summary)
	l.Pitfall = strings.TrimSpace(l.Pitfall)
	if l.HSKLevel < 0 || l.HSKLevel > 7 {
		l.HSKLevel = 0
	}
	if l.Source == "" || l.Source == "builtin" {
		l.Source = "tutor_ai"
	}
	if l.CreatedAt == "" {
		l.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	var validQuiz []QuizItem
	for _, q := range l.Quiz {
		if strings.TrimSpace(q.Prompt) == "" || len(q.Options) < 2 {
			continue
		}
		if q.Answer < 0 || q.Answer >= len(q.Options) {
			q.Answer = 0
		}
		validQuiz = append(validQuiz, q)
	}
	l.Quiz = validQuiz
	return l
}
