package srs

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

func TestSchedulerNewCardAndHanziGateThreshold(t *testing.T) {
	sched := NewScheduler(nil, 0.90)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	newCard := domain.Card{
		ID:           "c1",
		UserID:       "u1",
		SubjectType:  domain.CardSubjectHanzi,
		HanziLiteral: "发",
		Facet:        domain.FacetMeaning,
		State:        domain.FSRSStateNew,
	}

	// Rating Again on new Hanzi must keep stability < 1.0 (does NOT unlock Hanzi-First gate)
	againRes, err := sched.Review(newCard, RatingAgain, now, 1200)
	if err != nil {
		t.Fatalf("Review Again failed: %v", err)
	}
	if againRes.Card.State != domain.FSRSStateLearning || againRes.Card.Stability >= 1.0 {
		t.Fatalf("Again should keep learning with stability < 1.0, got state=%s stab=%.4f", againRes.Card.State, againRes.Card.Stability)
	}
	if againRes.IntervalLabel != "1 min" {
		t.Fatalf("Again interval = %q, want 1 min", againRes.IntervalLabel)
	}

	// Rating Good on new Hanzi must yield stability >= 1.0 (unlocks Hanzi-First gate)
	goodRes, err := sched.Review(newCard, RatingGood, now, 950)
	if err != nil {
		t.Fatalf("Review Good failed: %v", err)
	}
	if goodRes.Card.State != domain.FSRSStateLearning || goodRes.Card.Stability < 1.0 || goodRes.Card.Reps != 1 {
		t.Fatalf("Good on new Hanzi failed gate expectations: %+v", goodRes.Card)
	}
	if goodRes.IntervalLabel != "10 min" {
		t.Fatalf("Good interval = %q, want 10 min", goodRes.IntervalLabel)
	}

	// Rating Easy graduates immediately to review
	easyRes, err := sched.Review(newCard, RatingEasy, now, 700)
	if err != nil {
		t.Fatalf("Review Easy failed: %v", err)
	}
	if easyRes.Card.State != domain.FSRSStateReview || easyRes.Card.ScheduledDays < 1 {
		t.Fatalf("Easy should graduate immediately, got %+v", easyRes.Card)
	}
	if easyRes.ReviewLog.StateBefore != domain.FSRSStateNew || easyRes.ReviewLog.Rating != int16(RatingEasy) {
		t.Fatalf("unexpected review log: %+v", easyRes.ReviewLog)
	}
}

func TestSchedulerReviewLifecycleAndMonotonicity(t *testing.T) {
	sched := NewScheduler(nil, 0.90)
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	card := domain.Card{
		ID:          "c2",
		UserID:      "u1",
		SubjectType: domain.CardSubjectVocab,
		VocabID:     "v1",
		Facet:       domain.FacetMeaning,
		State:       domain.FSRSStateNew,
	}

	// Step 1: New -> Good (learning)
	r1, err := sched.Review(card, RatingGood, t0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	// Step 2: Learning -> Good (graduates to review)
	t1 := t0.Add(10 * time.Minute)
	r2, err := sched.Review(r1.Card, RatingGood, t1, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if r2.Card.State != domain.FSRSStateReview || r2.Card.ScheduledDays < 1 {
		t.Fatalf("expected review graduation, got %+v", r2.Card)
	}

	// Step 3: After due days, verify Hard <= Good < Easy monotonicity
	t2 := t1.Add(time.Duration(r2.Card.ScheduledDays) * 24 * time.Hour)
	hardRes, _ := sched.Review(r2.Card, RatingHard, t2, 1000)
	goodRes, _ := sched.Review(r2.Card, RatingGood, t2, 1000)
	easyRes, _ := sched.Review(r2.Card, RatingEasy, t2, 1000)

	if !(hardRes.Card.ScheduledDays <= goodRes.Card.ScheduledDays && goodRes.Card.ScheduledDays < easyRes.Card.ScheduledDays) {
		t.Fatalf("intervals not monotonic: hard=%d good=%d easy=%d",
			hardRes.Card.ScheduledDays, goodRes.Card.ScheduledDays, easyRes.Card.ScheduledDays)
	}

	// Step 4: Lapse (Again on Review) -> Relearning & lapses++
	againRes, err := sched.Review(r2.Card, RatingAgain, t2, 1500)
	if err != nil {
		t.Fatal(err)
	}
	if againRes.Card.State != domain.FSRSStateRelearning || againRes.Card.Lapses != 1 {
		t.Fatalf("expected relearning with 1 lapse, got state=%s lapses=%d", againRes.Card.State, againRes.Card.Lapses)
	}
	if againRes.Card.Stability > r2.Card.Stability {
		t.Fatalf("forget stability %.4f exceeded pre-lapse stability %.4f", againRes.Card.Stability, r2.Card.Stability)
	}
}

func TestRetrievabilityAndInvalidRating(t *testing.T) {
	sched := NewScheduler(nil, 0.90)
	r0 := sched.Retrievability(0, 5.0)
	r5 := sched.Retrievability(5.0, 5.0)
	if r0 != 1.0 {
		t.Fatalf("Retrievability(0) = %v, want 1", r0)
	}
	if math.Abs(r5-0.9) > 0.001 {
		t.Fatalf("Retrievability(S, S) = %v, want ~0.9", r5)
	}

	_, err := sched.Review(domain.Card{State: domain.FSRSStateNew}, Rating(9), time.Now(), 0)
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad rating, got %v", err)
	}

	previews := sched.PreviewRatings(domain.Card{State: domain.FSRSStateNew}, time.Now())
	if previews[0].IntervalLabel != "1 min" || previews[1].IntervalLabel != "5 min" || previews[2].IntervalLabel != "10 min" {
		t.Fatalf("unexpected previews: %+v", previews)
	}
}

func TestFSRS6ReferenceReviews(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	sched := NewScheduler(make([]float64, 19), 0.90)
	// Expected memory states from the upstream FSRS-6 equations with default weights.
	cases := []struct {
		name           string
		state          domain.FSRSState
		stability      float64
		difficulty     float64
		elapsed        time.Duration
		rating         Rating
		wantStability  float64
		wantDifficulty float64
		wantInterval   time.Duration
		wantLapses     int32
	}{
		{"new easy", domain.FSRSStateNew, 0, 0, 0, RatingEasy, 8.2956, 1, 8 * 24 * time.Hour, 0},
		{"early hard", domain.FSRSStateReview, 30, 5, 23 * time.Hour, RatingHard, 30, 6.66599537, 30 * 24 * time.Hour, 0},
		{"early easy", domain.FSRSStateReview, 30, 5, 23 * time.Hour, RatingEasy, 43.35294316, 3.31446137, 43 * 24 * time.Hour, 0},
		{"early lapse", domain.FSRSStateReview, 30, 5, 23 * time.Hour, RatingAgain, 8.51538557, 8.34176237, 5 * time.Minute, 1},
		{"delayed learning", domain.FSRSStateLearning, 30, 5, 30 * 24 * time.Hour, RatingGood, 85.02789144, 4.99022837, 85 * 24 * time.Hour, 0},
		{"long-term lapse", domain.FSRSStateReview, 30, 5, 30 * 24 * time.Hour, RatingAgain, 2.32398883, 8.34176237, 5 * time.Minute, 1},
		{"post-lapse ceiling", domain.FSRSStateReview, 0.002, 2, 24 * time.Hour, RatingAgain, 0.001903456, 7.35568277, 5 * time.Minute, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			card := domain.Card{State: tc.state, Stability: tc.stability, Difficulty: tc.difficulty, LastReviewAt: &t0, DueAt: t0.Add(30 * 24 * time.Hour)}
			now := t0.Add(tc.elapsed)
			res, err := sched.Review(card, tc.rating, now, 0)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(res.Card.Stability-tc.wantStability) > 1e-8 || math.Abs(res.Card.Difficulty-tc.wantDifficulty) > 1e-8 {
				t.Fatalf("got S=%g D=%g, want S=%g D=%g", res.Card.Stability, res.Card.Difficulty, tc.wantStability, tc.wantDifficulty)
			}
			if got := res.Card.DueAt.Sub(now); got != tc.wantInterval || res.Card.Lapses != tc.wantLapses {
				t.Fatalf("got interval=%s lapses=%d, want interval=%s lapses=%d", got, res.Card.Lapses, tc.wantInterval, tc.wantLapses)
			}
			if res.ReviewLog.StabilityBefore != card.Stability || res.ReviewLog.DifficultyBefore != card.Difficulty {
				t.Fatalf("previous memory state missing from review log: %+v", res.ReviewLog)
			}
		})
	}
}

func TestFSRS6ForgettingCurveAndRetention(t *testing.T) {
	weights := domain.DefaultUserSettings("u").FSRSWeights
	weights[20] = 0.5
	invalid := domain.DefaultUserSettings("u").FSRSWeights
	invalid[20] = 0
	cases := []struct {
		name       string
		weights    []float64
		wantRecall float64
		wantDays   int32
	}{
		{"default", nil, 0.84588464515, 12},
		{"legacy v5", make([]float64, 19), 0.84588464515, 12},
		{"invalid decay", invalid, 0.84588464515, 12},
		{"custom decay", weights, 0.82502864733, 14},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sched := NewScheduler(tc.weights, 0.95)
			if got := sched.Retrievability(60, 30); math.Abs(got-tc.wantRecall) > 1e-8 {
				t.Fatalf("R(60, 30) = %g, want %g", got, tc.wantRecall)
			}
			if got := sched.NextInterval(30); got != tc.wantDays {
				t.Fatalf("NextInterval(30) = %d, want %d", got, tc.wantDays)
			}
		})
	}
}

func TestFormatInterval(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		delta time.Duration
		want  string
	}{
		{0, "agora"},
		{1 * time.Minute, "1 min"},
		{5 * time.Minute, "5 min"},
		{10 * time.Minute, "10 min"},
		{4 * time.Hour, "4 h"},
		{24 * time.Hour, "1 dia"},
		{5 * 24 * time.Hour, "5 dias"},
		{30 * 24 * time.Hour, "1,0 mês"},
		{42 * 24 * time.Hour, "1,4 meses"},
		{69 * 24 * time.Hour, "2,3 meses"},
		{365 * 24 * time.Hour, "1,0 ano"},
		{400 * 24 * time.Hour, "1,1 anos"},
	}
	for _, tc := range tests {
		if got := FormatInterval(now.Add(tc.delta), now); got != tc.want {
			t.Fatalf("FormatInterval(%v) = %q, want %q", tc.delta, got, tc.want)
		}
	}
}
