package supabase

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// LeechLapsesThreshold defines the minimum number of FSRS lapses to flag a card as a leech.
const LeechLapsesThreshold = 4

// HeatmapDay represents one cell in the 16-week FSRS consistency heatmap.
type HeatmapDay struct {
	DateISO  string
	DateBR   string
	Count    int
	Level    int
	IsFuture bool
}

// ForecastDay represents one day in the 14-day due review load forecast.
type ForecastDay struct {
	DateISO   string
	Label     string
	HanziDue  int
	VocabDue  int
	Total     int
	HeightPct int
}

// LeechItem represents an active card with high lapse count needing targeted practice.
type LeechItem struct {
	CardID      string
	SubjectType string
	Display     string
	Pinyin      string
	Lapses      int
	Stability   float64
}

// FSRSAnalytics aggregates retention, maturity, leeches, forecast, and consistency heatmap metrics.
type FSRSAnalytics struct {
	Retention7dPct       float64
	Reviews7d            int
	HasRetention7d       bool
	Retention30dPct      float64
	Reviews30d           int
	HasRetention30d      bool
	HanziRetention30dPct float64
	HanziReviews30d      int
	VocabRetention30dPct float64
	VocabReviews30d      int
	IsMatureBasis        bool
	AvgDurationSec       float64

	MaturityNew      int
	MaturityLearning int
	MaturityYoung    int
	MaturityMature   int
	MaturityTotal    int

	LeechCount int
	Leeches    []LeechItem

	Forecast14d    []ForecastDay
	MaxForecast    int
	DueNext7dTotal int

	HeatmapWeeks       [][]HeatmapDay
	ActiveDaysWindow   int
	TotalReviewsWindow int
	WindowDays         int
}

// AnalyticsCardInput carries minimal active card fields for pure Go FSRS analytics.
type AnalyticsCardInput struct {
	CardID      string
	SubjectType string
	State       string
	Display     string
	Pinyin      string
	DueAt       time.Time
	Stability   float64
	Lapses      int
}

// AnalyticsLogInput carries minimal review log fields for pure Go FSRS analytics.
type AnalyticsLogInput struct {
	ReviewedAt  time.Time
	Rating      int
	StateBefore string
	SubjectType string
	DurationMs  int
}

// SavedReaderText represents a text stored locally in SQLite for the i+1 Graded Reader.
type SavedReaderText struct {
	ID        string
	Title     string
	Content   string
	Preview   string
	CharCount int
	UpdatedAt time.Time
}

// ComputeFSRSAnalytics calculates deterministic FSRS health metrics from active cards and review logs.
func ComputeFSRSAnalytics(now time.Time, cards []AnalyticsCardInput, logs []AnalyticsLogInput) FSRSAnalytics {
	if now.IsZero() {
		now = time.Now()
	}
	loc := now.Location()
	nowLocal := now.In(loc)
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
	todayEnd := todayStart.AddDate(0, 0, 1).Add(-time.Nanosecond)
	cutoff7 := nowLocal.Add(-7 * 24 * time.Hour)
	cutoff30 := nowLocal.Add(-30 * 24 * time.Hour)

	out := FSRSAnalytics{
		WindowDays:  112,
		Forecast14d: make([]ForecastDay, 14),
	}
	for i := 0; i < 14; i++ {
		d := todayStart.AddDate(0, 0, i)
		lbl := d.Format("02/01")
		if i == 0 {
			lbl = "Hoje"
		} else if i == 1 {
			lbl = "Amanhã"
		}
		out.Forecast14d[i] = ForecastDay{
			DateISO: d.Format("2006-01-02"),
			Label:   lbl,
		}
	}

	var leeches []LeechItem
	for _, c := range cards {
		out.MaturityTotal++
		switch c.State {
		case "new":
			out.MaturityNew++
		case "learning", "relearning":
			out.MaturityLearning++
		case "review":
			if c.Stability >= 21.0 {
				out.MaturityMature++
			} else {
				out.MaturityYoung++
			}
		}

		if c.Lapses >= LeechLapsesThreshold && c.Display != "" {
			leeches = append(leeches, LeechItem{
				CardID:      c.CardID,
				SubjectType: c.SubjectType,
				Display:     c.Display,
				Pinyin:      c.Pinyin,
				Lapses:      c.Lapses,
				Stability:   c.Stability,
			})
		}

		if c.State == "new" || c.DueAt.IsZero() {
			continue
		}
		dueLocal := c.DueAt.In(loc)
		var bucketIdx = -1
		if !dueLocal.After(todayEnd) {
			bucketIdx = 0
		} else {
			dueDayStart := time.Date(dueLocal.Year(), dueLocal.Month(), dueLocal.Day(), 0, 0, 0, 0, loc)
			diffDays := int(math.Round(dueDayStart.Sub(todayStart).Hours() / 24.0))
			if diffDays >= 1 && diffDays < 14 {
				bucketIdx = diffDays
			}
		}
		if bucketIdx >= 0 {
			if c.SubjectType == "hanzi" {
				out.Forecast14d[bucketIdx].HanziDue++
			} else {
				out.Forecast14d[bucketIdx].VocabDue++
			}
			out.Forecast14d[bucketIdx].Total++
		}
	}

	sort.Slice(leeches, func(i, j int) bool {
		if leeches[i].Lapses != leeches[j].Lapses {
			return leeches[i].Lapses > leeches[j].Lapses
		}
		if leeches[i].Stability != leeches[j].Stability {
			return leeches[i].Stability < leeches[j].Stability
		}
		return leeches[i].Display < leeches[j].Display
	})
	out.LeechCount = len(leeches)
	if len(leeches) > 8 {
		out.Leeches = leeches[:8]
	} else {
		out.Leeches = leeches
	}

	for i := range out.Forecast14d {
		if out.Forecast14d[i].Total > out.MaxForecast {
			out.MaxForecast = out.Forecast14d[i].Total
		}
		if i < 7 {
			out.DueNext7dTotal += out.Forecast14d[i].Total
		}
	}
	if out.MaxForecast > 0 {
		for i := range out.Forecast14d {
			out.Forecast14d[i].HeightPct = (out.Forecast14d[i].Total * 100) / out.MaxForecast
		}
	}

	dayCounts := make(map[string]int, 128)
	hasReviewBefore30d := false
	var durSumMs int64
	var durCount int

	for _, l := range logs {
		if l.ReviewedAt.IsZero() {
			continue
		}
		rt := l.ReviewedAt.In(loc)
		dayCounts[rt.Format("2006-01-02")]++

		if !rt.Before(cutoff30) {
			if l.StateBefore == "review" {
				hasReviewBefore30d = true
			}
			if l.DurationMs > 0 && l.DurationMs <= 120000 {
				durSumMs += int64(l.DurationMs)
				durCount++
			}
		}
	}
	if durCount > 0 {
		out.AvgDurationSec = float64(durSumMs) / float64(durCount) / 1000.0
	}
	out.IsMatureBasis = hasReviewBefore30d

	var pass7, total7 int
	var pass30, total30 int
	var hPass30, hTotal30 int
	var vPass30, vTotal30 int

	for _, l := range logs {
		if l.ReviewedAt.IsZero() {
			continue
		}
		rt := l.ReviewedAt.In(loc)
		if rt.Before(cutoff30) {
			continue
		}
		if hasReviewBefore30d && l.StateBefore != "review" {
			continue
		}
		passed := l.Rating >= 2
		total30++
		if passed {
			pass30++
		}
		switch l.SubjectType {
		case "hanzi":
			hTotal30++
			if passed {
				hPass30++
			}
		case "vocab":
			vTotal30++
			if passed {
				vPass30++
			}
		}
		if !rt.Before(cutoff7) {
			total7++
			if passed {
				pass7++
			}
		}
	}

	if total7 > 0 {
		out.HasRetention7d = true
		out.Reviews7d = total7
		out.Retention7dPct = (float64(pass7) * 100.0) / float64(total7)
	}
	if total30 > 0 {
		out.HasRetention30d = true
		out.Reviews30d = total30
		out.Retention30dPct = (float64(pass30) * 100.0) / float64(total30)
	}
	if hTotal30 > 0 {
		out.HanziReviews30d = hTotal30
		out.HanziRetention30dPct = (float64(hPass30) * 100.0) / float64(hTotal30)
	}
	if vTotal30 > 0 {
		out.VocabReviews30d = vTotal30
		out.VocabRetention30dPct = (float64(vPass30) * 100.0) / float64(vTotal30)
	}

	// Build 16-week (Mon..Sun) consistency heatmap ending on current week.
	wd := (int(todayStart.Weekday()) + 6) % 7 // Monday = 0, Sunday = 6
	currentWeekMonday := todayStart.AddDate(0, 0, -wd)
	gridStart := currentWeekMonday.AddDate(0, 0, -15*7)

	out.HeatmapWeeks = make([][]HeatmapDay, 16)
	for w := 0; w < 16; w++ {
		week := make([]HeatmapDay, 7)
		for d := 0; d < 7; d++ {
			cur := gridStart.AddDate(0, 0, w*7+d)
			isFuture := cur.After(todayStart)
			iso := cur.Format("2006-01-02")
			cnt := 0
			if !isFuture {
				cnt = dayCounts[iso]
				out.TotalReviewsWindow += cnt
				if cnt > 0 {
					out.ActiveDaysWindow++
				}
			}
			week[d] = HeatmapDay{
				DateISO:  iso,
				DateBR:   cur.Format("02/01/2006"),
				Count:    cnt,
				Level:    heatmapLevel(cnt),
				IsFuture: isFuture,
			}
		}
		out.HeatmapWeeks[w] = week
	}

	return out
}

func heatmapLevel(cnt int) int {
	switch {
	case cnt <= 0:
		return 0
	case cnt < 10:
		return 1
	case cnt < 30:
		return 2
	case cnt < 60:
		return 3
	default:
		return 4
	}
}

// FormatRetentionPct formats a retention percentage cleanly for UI display.
func FormatRetentionPct(pct float64, has bool) string {
	if !has {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", pct)
}
