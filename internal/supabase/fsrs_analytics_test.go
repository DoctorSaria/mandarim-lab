package supabase

import (
	"testing"
	"time"
)

func TestComputeFSRSAnalytics(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, loc) // Wednesday

	cards := []AnalyticsCardInput{
		{CardID: "c1", SubjectType: "hanzi", State: "new", Display: "新", Pinyin: "xīn", DueAt: now.Add(time.Hour)},
		{CardID: "c2", SubjectType: "hanzi", State: "learning", Display: "学", Pinyin: "xué", DueAt: now.Add(-2 * time.Hour), Lapses: 5, Stability: 1.2},
		{CardID: "c3", SubjectType: "hanzi", State: "review", Display: "水", Pinyin: "shuǐ", DueAt: now.Add(24 * time.Hour), Stability: 12.0, Lapses: 1},
		{CardID: "c4", SubjectType: "vocab", State: "review", Display: "学习", Pinyin: "xuéxí", DueAt: now.Add(48 * time.Hour), Stability: 35.0, Lapses: 4},
		{CardID: "c5", SubjectType: "vocab", State: "review", Display: "朋友", Pinyin: "péngyou", DueAt: now.Add(-26 * time.Hour), Stability: 25.0, Lapses: 0},
	}

	logs := []AnalyticsLogInput{
		// Review-stage logs inside 7d and 30d
		{ReviewedAt: now.Add(-2 * time.Hour), Rating: 3, StateBefore: "review", SubjectType: "hanzi", DurationMs: 2500},
		{ReviewedAt: now.Add(-24 * time.Hour), Rating: 1, StateBefore: "review", SubjectType: "vocab", DurationMs: 4500},
		{ReviewedAt: now.Add(-10 * 24 * time.Hour), Rating: 4, StateBefore: "review", SubjectType: "hanzi", DurationMs: 3000},
		// Learning log (ignored for retention when review logs exist, still counted in heatmap)
		{ReviewedAt: now.Add(-2 * time.Hour), Rating: 1, StateBefore: "learning", SubjectType: "hanzi", DurationMs: 2000},
		// Old log beyond 30d but inside 16-week heatmap
		{ReviewedAt: now.AddDate(0, 0, -45), Rating: 3, StateBefore: "review", SubjectType: "hanzi", DurationMs: 3000},
	}

	got := ComputeFSRSAnalytics(now, cards, logs)

	if got.MaturityTotal != 5 || got.MaturityNew != 1 || got.MaturityLearning != 1 || got.MaturityYoung != 1 || got.MaturityMature != 2 {
		t.Fatalf("unexpected maturity counts: %+v", got)
	}
	if !got.IsMatureBasis {
		t.Fatalf("expected IsMatureBasis=true when review-state logs exist")
	}
	if got.Reviews7d != 2 || got.Retention7dPct != 50.0 {
		t.Fatalf("unexpected 7d retention: reviews=%d pct=%.1f", got.Reviews7d, got.Retention7dPct)
	}
	if got.Reviews30d != 3 || got.HanziReviews30d != 2 || got.HanziRetention30dPct != 100.0 || got.VocabReviews30d != 1 || got.VocabRetention30dPct != 0.0 {
		t.Fatalf("unexpected 30d retention breakdown: %+v", got)
	}
	if got.AvgDurationSec != 3.0 {
		t.Fatalf("expected AvgDurationSec=3.0, got %.2f", got.AvgDurationSec)
	}
	if got.LeechCount != 2 || len(got.Leeches) != 2 || got.Leeches[0].Display != "学" || got.Leeches[1].Display != "学习" {
		t.Fatalf("unexpected leeches ordering: count=%d items=%+v", got.LeechCount, got.Leeches)
	}
	if len(got.Forecast14d) != 14 {
		t.Fatalf("expected 14 forecast days, got %d", len(got.Forecast14d))
	}
	// Hoje = c2 (learning, due -2h) + c5 (review, overdue -26h) = 2; new card c1 excluded.
	if got.Forecast14d[0].Label != "Hoje" || got.Forecast14d[0].Total != 2 || got.Forecast14d[0].HanziDue != 1 || got.Forecast14d[0].VocabDue != 1 {
		t.Fatalf("unexpected Hoje forecast: %+v", got.Forecast14d[0])
	}
	if got.Forecast14d[1].Label != "Amanhã" || got.Forecast14d[1].Total != 1 || got.Forecast14d[2].Total != 1 {
		t.Fatalf("unexpected next days forecast: d1=%+v d2=%+v", got.Forecast14d[1], got.Forecast14d[2])
	}
	if got.DueNext7dTotal != 4 {
		t.Fatalf("expected DueNext7dTotal=4, got %d", got.DueNext7dTotal)
	}
	if len(got.HeatmapWeeks) != 16 || len(got.HeatmapWeeks[0]) != 7 {
		t.Fatalf("unexpected heatmap dimensions: %dx%d", len(got.HeatmapWeeks), len(got.HeatmapWeeks[0]))
	}
	if got.TotalReviewsWindow != 5 || got.ActiveDaysWindow != 4 {
		t.Fatalf("unexpected heatmap totals: reviews=%d activeDays=%d", got.TotalReviewsWindow, got.ActiveDaysWindow)
	}
}

func TestComputeFSRSAnalyticsFallbackToLearning(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	logs := []AnalyticsLogInput{
		{ReviewedAt: now.Add(-time.Hour), Rating: 3, StateBefore: "new", SubjectType: "hanzi", DurationMs: 2000},
		{ReviewedAt: now.Add(-2 * time.Hour), Rating: 1, StateBefore: "learning", SubjectType: "hanzi", DurationMs: 4000},
	}
	got := ComputeFSRSAnalytics(now, nil, logs)
	if got.IsMatureBasis {
		t.Fatalf("expected IsMatureBasis=false when only new/learning logs exist")
	}
	if !got.HasRetention7d || got.Reviews7d != 2 || got.Retention7dPct != 50.0 {
		t.Fatalf("unexpected fallback retention: %+v", got)
	}
}
