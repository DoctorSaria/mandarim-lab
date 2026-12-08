package srs

import (
	"fmt"
	"math"
	"time"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

// Rating represents the 4 FSRS review recall grades.
type Rating int16

const (
	RatingAgain Rating = 1
	RatingHard  Rating = 2
	RatingGood  Rating = 3
	RatingEasy  Rating = 4
)

const (
	fsrsFactor = 19.0 / 81.0
	fsrsDecay  = -0.5
)

// DefaultWeights contains the official FSRS-5 default 19 parameters matching 0001_initial_schema.sql.
var DefaultWeights = [19]float64{
	0.40255, 1.18385, 3.173, 15.69105, 7.1949, 0.5345, 1.4604, 0.0046,
	1.54575, 0.1192, 1.01925, 1.9395, 0.11, 0.29605, 2.2698, 0.2315,
	2.9898, 0.51655, 0.6621,
}

// ScheduleResult holds the updated card state, immutable review log, and formatted interval.
type ScheduleResult struct {
	Card          domain.Card
	ReviewLog     domain.ReviewLog
	IntervalLabel string
}

// RatingPreview shows the label and projected interval for each of the 4 review buttons.
type RatingPreview struct {
	Rating        Rating `json:"rating"`
	Label         string `json:"label"`
	IntervalLabel string `json:"interval_label"`
}

// Scheduler implements the deterministic FSRS v5 algorithm without external dependencies.
type Scheduler struct {
	Weights          [19]float64
	DesiredRetention float64
	MaxInterval      int32
}

// NewScheduler creates a FSRS v5 scheduler with safe fallbacks for invalid weights or retention.
func NewScheduler(weights []float64, desiredRetention float64) *Scheduler {
	w := DefaultWeights
	if len(weights) == 19 {
		copy(w[:], weights)
	}
	ret := desiredRetention
	if ret <= 0.70 || ret >= 0.99 {
		ret = 0.90
	}
	return &Scheduler{
		Weights:          w,
		DesiredRetention: ret,
		MaxInterval:      36500,
	}
}

// Retrievability calculates the probability of recall after elapsedDays given stability.
func (s *Scheduler) Retrievability(elapsedDays, stability float64) float64 {
	if stability <= 0 {
		return 0
	}
	if elapsedDays <= 0 {
		return 1
	}
	return math.Pow(1.0+fsrsFactor*elapsedDays/stability, fsrsDecay)
}

// NextInterval converts stability into an integer day interval for DesiredRetention.
func (s *Scheduler) NextInterval(stability float64) int32 {
	if stability <= 0 {
		return 1
	}
	raw := stability / fsrsFactor * (math.Pow(s.DesiredRetention, 1.0/fsrsDecay) - 1.0)
	ivl := int32(math.Round(raw))
	if ivl < 1 {
		ivl = 1
	}
	if ivl > s.MaxInterval {
		ivl = s.MaxInterval
	}
	return ivl
}

// InitStability returns initial stability S0(G) for a new card rated 1..4.
func (s *Scheduler) InitStability(rating Rating) float64 {
	idx := int(rating) - 1
	if idx < 0 || idx > 3 {
		idx = 2
	}
	return math.Max(s.Weights[idx], 0.1)
}

// InitDifficulty returns initial difficulty D0(G) clamped to [1, 10].
func (s *Scheduler) InitDifficulty(rating Rating) float64 {
	d := s.Weights[4] - math.Exp(s.Weights[5]*float64(rating-1)) + 1.0
	return clampFloat(d, 1.0, 10.0)
}

// NextDifficulty computes D'(D, G) with linear damping and mean reversion.
func (s *Scheduler) NextDifficulty(d float64, rating Rating) float64 {
	deltaD := -s.Weights[6] * float64(rating-3)
	nextD := d + deltaD*(10.0-d)/9.0
	d0Easy := s.InitDifficulty(RatingEasy)
	reverted := s.Weights[7]*d0Easy + (1.0-s.Weights[7])*nextD
	return clampFloat(reverted, 1.0, 10.0)
}

// ShortTermStability computes intraday stability update for learning/relearning steps.
func (s *Scheduler) ShortTermStability(stability float64, rating Rating) float64 {
	base := math.Max(stability, 0.1)
	next := base * math.Exp(s.Weights[17]*(float64(rating-3)+s.Weights[18]))
	return math.Max(next, 0.1)
}

// NextRecallStability computes stability after a successful review (Hard/Good/Easy).
func (s *Scheduler) NextRecallStability(d, stability, r float64, rating Rating) float64 {
	hardPenalty := 1.0
	if rating == RatingHard {
		hardPenalty = s.Weights[15]
	}
	easyBonus := 1.0
	if rating == RatingEasy {
		easyBonus = s.Weights[16]
	}
	st := math.Max(stability, 0.1)
	inc := math.Exp(s.Weights[8]) *
		(11.0 - d) *
		math.Pow(st, -s.Weights[9]) *
		(math.Exp((1.0-r)*s.Weights[10]) - 1.0) *
		hardPenalty *
		easyBonus
	return math.Max(st*(1.0+inc), 0.1)
}

// NextForgetStability computes post-lapse stability clamped not to exceed pre-lapse stability.
func (s *Scheduler) NextForgetStability(d, stability, r float64) float64 {
	st := math.Max(stability, 0.1)
	newS := s.Weights[11] *
		math.Pow(d, -s.Weights[12]) *
		(math.Pow(st+1.0, s.Weights[13]) - 1.0) *
		math.Exp((1.0-r)*s.Weights[14])
	return math.Min(math.Max(newS, 0.1), st)
}

// Review applies rating (1..4) to card at timestamp now and returns updated card + immutable log.
func (s *Scheduler) Review(card domain.Card, rating Rating, now time.Time, durationMs int32) (ScheduleResult, error) {
	if rating < RatingAgain || rating > RatingEasy {
		return ScheduleResult{}, fmt.Errorf("%w: rating FSRS inválido (%d)", domain.ErrInvalidInput, rating)
	}
	if durationMs < 0 {
		durationMs = 0
	}

	var elapsedDays int32
	if card.LastReviewAt != nil && now.After(*card.LastReviewAt) {
		elapsedDays = int32(now.Sub(*card.LastReviewAt).Hours() / 24.0)
	}

	logEntry := domain.ReviewLog{
		CardID:           card.ID,
		UserID:           card.UserID,
		Rating:           int16(rating),
		StateBefore:      card.State,
		StabilityBefore:  card.Stability,
		DifficultyBefore: card.Difficulty,
		ElapsedDays:      elapsedDays,
		ReviewDurationMs: durationMs,
		ReviewedAt:       now,
	}

	next := card
	next.ElapsedDays = elapsedDays
	next.Reps++
	reviewedAt := now
	next.LastReviewAt = &reviewedAt
	next.UpdatedAt = now

	switch card.State {
	case domain.FSRSStateNew:
		next.Stability = s.InitStability(rating)
		next.Difficulty = s.InitDifficulty(rating)

		switch rating {
		case RatingAgain:
			next.State = domain.FSRSStateLearning
			next.LearningStep = 0
			next.ScheduledDays = 0
			next.DueAt = now.Add(1 * time.Minute)
		case RatingHard:
			next.State = domain.FSRSStateLearning
			next.LearningStep = 0
			next.ScheduledDays = 0
			next.DueAt = now.Add(5 * time.Minute)
		case RatingGood:
			next.State = domain.FSRSStateLearning
			next.LearningStep = 1
			next.ScheduledDays = 0
			next.DueAt = now.Add(10 * time.Minute)
		case RatingEasy:
			ivl := s.NextInterval(next.Stability)
			next.State = domain.FSRSStateReview
			next.LearningStep = 0
			next.ScheduledDays = ivl
			next.DueAt = now.Add(time.Duration(ivl) * 24 * time.Hour)
		}

	case domain.FSRSStateLearning, domain.FSRSStateRelearning:
		curS := card.Stability
		if curS <= 0 {
			curS = s.InitStability(rating)
		}
		curD := card.Difficulty
		if curD <= 0 {
			curD = s.InitDifficulty(rating)
		}
		next.Stability = s.ShortTermStability(curS, rating)
		next.Difficulty = s.NextDifficulty(curD, rating)

		switch rating {
		case RatingAgain:
			next.LearningStep = 0
			next.ScheduledDays = 0
			next.DueAt = now.Add(1 * time.Minute)
		case RatingHard:
			next.ScheduledDays = 0
			next.DueAt = now.Add(5 * time.Minute)
		case RatingGood:
			ivl := s.NextInterval(next.Stability)
			next.State = domain.FSRSStateReview
			next.LearningStep = 0
			next.ScheduledDays = ivl
			next.DueAt = now.Add(time.Duration(ivl) * 24 * time.Hour)
		case RatingEasy:
			goodS := s.ShortTermStability(curS, RatingGood)
			goodIvl := s.NextInterval(goodS)
			easyIvl := s.NextInterval(next.Stability)
			if easyIvl <= goodIvl {
				easyIvl = goodIvl + 1
			}
			next.State = domain.FSRSStateReview
			next.LearningStep = 0
			next.ScheduledDays = easyIvl
			next.DueAt = now.Add(time.Duration(easyIvl) * 24 * time.Hour)
		}

	default: // domain.FSRSStateReview
		curS := math.Max(card.Stability, 0.1)
		curD := clampFloat(card.Difficulty, 1.0, 10.0)
		r := s.Retrievability(float64(elapsedDays), curS)
		next.Difficulty = s.NextDifficulty(curD, rating)

		if rating == RatingAgain {
			next.State = domain.FSRSStateRelearning
			next.Lapses++
			next.LearningStep = 0
			next.Stability = s.NextForgetStability(curD, curS, r)
			next.ScheduledDays = 0
			next.DueAt = now.Add(5 * time.Minute)
		} else {
			hardS := s.NextRecallStability(curD, curS, r, RatingHard)
			goodS := s.NextRecallStability(curD, curS, r, RatingGood)
			easyS := s.NextRecallStability(curD, curS, r, RatingEasy)

			hardIvl := s.NextInterval(hardS)
			goodIvl := s.NextInterval(goodS)
			easyIvl := s.NextInterval(easyS)

			if hardIvl > goodIvl {
				goodIvl = hardIvl
			}
			if easyIvl <= goodIvl {
				easyIvl = goodIvl + 1
			}

			next.State = domain.FSRSStateReview
			next.LearningStep = 0
			switch rating {
			case RatingHard:
				next.Stability = hardS
				next.ScheduledDays = hardIvl
			case RatingGood:
				next.Stability = goodS
				next.ScheduledDays = goodIvl
			case RatingEasy:
				next.Stability = easyS
				next.ScheduledDays = easyIvl
			}
			next.DueAt = now.Add(time.Duration(next.ScheduledDays) * 24 * time.Hour)
		}
	}

	logEntry.ScheduledDays = next.ScheduledDays

	return ScheduleResult{
		Card:          next,
		ReviewLog:     logEntry,
		IntervalLabel: FormatInterval(next.DueAt, now),
	}, nil
}

// PreviewRatings computes the projected button labels and intervals for all 4 FSRS ratings.
func (s *Scheduler) PreviewRatings(card domain.Card, now time.Time) [4]RatingPreview {
	labels := [4]string{"Errei", "Difícil", "Bom", "Fácil"}
	var out [4]RatingPreview
	for i := 0; i < 4; i++ {
		r := Rating(i + 1)
		res, err := s.Review(card, r, now, 0)
		ivl := "-"
		if err == nil {
			ivl = res.IntervalLabel
		}
		out[i] = RatingPreview{
			Rating:        r,
			Label:         labels[i],
			IntervalLabel: ivl,
		}
	}
	return out
}

// FormatInterval formats a future due timestamp relative to now in compact Portuguese units.
func FormatInterval(dueAt, now time.Time) string {
	d := dueAt.Sub(now)
	if d <= 0 {
		return "agora"
	}
	mins := int(math.Round(d.Minutes()))
	if mins < 60 {
		if mins < 1 {
			mins = 1
		}
		return fmt.Sprintf("%dm", mins)
	}
	hours := d.Hours()
	if hours < 24 {
		return fmt.Sprintf("%dh", int(math.Round(hours)))
	}
	days := hours / 24.0
	if days < 30 {
		return fmt.Sprintf("%dd", int(math.Round(days)))
	}
	if days < 365 {
		return fmt.Sprintf("%.1fm", days/30.0)
	}
	return fmt.Sprintf("%.1fa", days/365.0)
}

func clampFloat(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}
