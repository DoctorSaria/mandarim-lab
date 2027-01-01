package srs

import (
	"fmt"
	"math"
	"strings"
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
	minStability = 0.001
	maxStability = 36500
)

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

// Scheduler implements the deterministic FSRS-6 memory model and the app's review steps.
type Scheduler struct {
	Weights          [domain.FSRSWeightCount]float64
	DesiredRetention float64
	MaxInterval      int32
}

// NewScheduler creates an FSRS-6 scheduler with safe fallbacks for invalid weights or retention.
func NewScheduler(weights []float64, desiredRetention float64) *Scheduler {
	ret := desiredRetention
	if !(ret > 0.70 && ret < 0.99) {
		ret = 0.90
	}
	return &Scheduler{
		Weights:          domain.ResolveFSRSWeights(weights),
		DesiredRetention: ret,
		MaxInterval:      maxStability,
	}
}

// forgettingCurve uses the fitted decay and makes R(S) equal to 90%.
func (s *Scheduler) forgettingCurve() (decay, factor float64) {
	decay = -s.Weights[20]
	return decay, math.Expm1(math.Log(0.9) / decay)
}

// Retrievability calculates the probability of recall after elapsedDays given stability.
func (s *Scheduler) Retrievability(elapsedDays, stability float64) float64 {
	if stability <= 0 {
		return 0
	}
	if elapsedDays <= 0 {
		return 1
	}
	decay, factor := s.forgettingCurve()
	return math.Pow(1+factor*elapsedDays/stability, decay)
}

// NextInterval converts stability into an integer day interval for DesiredRetention.
func (s *Scheduler) NextInterval(stability float64) int32 {
	if stability <= 0 {
		return 1
	}
	decay, factor := s.forgettingCurve()
	raw := stability / factor * math.Expm1(math.Log(s.DesiredRetention)/decay)
	return int32(clampFloat(math.Round(raw), 1, float64(s.MaxInterval)))
}

// InitStability returns initial stability S0(G) for a new card rated 1..4.
func (s *Scheduler) InitStability(rating Rating) float64 {
	idx := int(rating) - 1
	if idx < 0 || idx > 3 {
		idx = 2
	}
	return clampFloat(s.Weights[idx], minStability, maxStability)
}

// InitDifficulty returns initial difficulty D0(G) clamped to [1, 10].
func (s *Scheduler) InitDifficulty(rating Rating) float64 {
	return clampFloat(s.initialDifficulty(rating), 1, 10)
}

func (s *Scheduler) initialDifficulty(rating Rating) float64 {
	return s.Weights[4] - math.Exp(s.Weights[5]*float64(rating-1)) + 1
}

// NextDifficulty computes D'(D, G) with linear damping and mean reversion.
func (s *Scheduler) NextDifficulty(d float64, rating Rating) float64 {
	deltaD := -s.Weights[6] * float64(rating-3)
	nextD := d + deltaD*(10.0-d)/9.0
	d0Easy := s.initialDifficulty(RatingEasy)
	reverted := s.Weights[7]*d0Easy + (1.0-s.Weights[7])*nextD
	return clampFloat(reverted, 1.0, 10.0)
}

// ShortTermStability computes stability when less than one full day has elapsed.
func (s *Scheduler) ShortTermStability(stability float64, rating Rating) float64 {
	multiplier := math.Exp(s.Weights[17]*(float64(rating-3)+s.Weights[18])) * math.Pow(stability, -s.Weights[19])
	if rating >= RatingHard {
		multiplier = math.Max(multiplier, 1)
	}
	return clampFloat(stability*multiplier, minStability, maxStability)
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
	inc := math.Exp(s.Weights[8]) *
		(11.0 - d) *
		math.Pow(stability, -s.Weights[9]) *
		math.Expm1((1.0-r)*s.Weights[10]) *
		hardPenalty *
		easyBonus
	return clampFloat(stability*(1+inc), minStability, maxStability)
}

// NextForgetStability computes post-lapse stability clamped not to exceed pre-lapse stability.
func (s *Scheduler) NextForgetStability(d, stability, r float64) float64 {
	newS := s.Weights[11] *
		math.Pow(d, -s.Weights[12]) *
		(math.Pow(stability+1, s.Weights[13]) - 1) *
		math.Exp((1.0-r)*s.Weights[14])
	lapseCeiling := stability / math.Exp(s.Weights[17]*s.Weights[18])
	return clampFloat(math.Min(newS, lapseCeiling), minStability, maxStability)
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

	firstReview := card.State == domain.FSRSStateNew || card.Stability <= 0
	curS := clampFloat(card.Stability, minStability, maxStability)
	curD := clampFloat(card.Difficulty, 1, 10)
	nextStability := func(grade Rating) float64 {
		if firstReview {
			return s.InitStability(grade)
		}
		if elapsedDays == 0 {
			return s.ShortTermStability(curS, grade)
		}
		r := s.Retrievability(float64(elapsedDays), curS)
		if grade == RatingAgain {
			return s.NextForgetStability(curD, curS, r)
		}
		return s.NextRecallStability(curD, curS, r, grade)
	}
	if firstReview {
		next.Difficulty = s.InitDifficulty(rating)
	} else {
		next.Difficulty = s.NextDifficulty(curD, rating)
	}
	next.Stability = nextStability(rating)

	switch card.State {
	case domain.FSRSStateNew:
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
			goodIvl := s.NextInterval(nextStability(RatingGood))
			easyIvl := min(s.MaxInterval, max(goodIvl+1, s.NextInterval(next.Stability)))
			next.State = domain.FSRSStateReview
			next.LearningStep = 0
			next.ScheduledDays = easyIvl
			next.DueAt = now.Add(time.Duration(easyIvl) * 24 * time.Hour)
		}

	default: // domain.FSRSStateReview
		if rating == RatingAgain {
			next.State = domain.FSRSStateRelearning
			next.Lapses++
			next.LearningStep = 0
			next.ScheduledDays = 0
			next.DueAt = now.Add(5 * time.Minute)
		} else {
			ivl := s.NextInterval(next.Stability)
			if rating >= RatingGood {
				hardIvl := s.NextInterval(nextStability(RatingHard))
				ivl = max(ivl, hardIvl)
				if rating == RatingEasy {
					goodIvl := max(hardIvl, s.NextInterval(nextStability(RatingGood)))
					ivl = min(s.MaxInterval, max(ivl, goodIvl+1))
				}
			}
			next.State = domain.FSRSStateReview
			next.LearningStep = 0
			next.ScheduledDays = ivl
			next.DueAt = now.Add(time.Duration(ivl) * 24 * time.Hour)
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

// FormatInterval formats a future due timestamp relative to now in unambiguous Portuguese units.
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
		return fmt.Sprintf("%d min", mins)
	}
	hours := d.Hours()
	if hours < 24 {
		return fmt.Sprintf("%d h", int(math.Round(hours)))
	}
	days := hours / 24.0
	if days < 30 {
		n := int(math.Round(days))
		if n <= 1 {
			return "1 dia"
		}
		return fmt.Sprintf("%d dias", n)
	}
	if days < 365 {
		months := days / 30.0
		s := strings.ReplaceAll(fmt.Sprintf("%.1f", months), ".", ",")
		if s == "1,0" {
			return "1,0 mês"
		}
		return fmt.Sprintf("%s meses", s)
	}
	years := days / 365.0
	s := strings.ReplaceAll(fmt.Sprintf("%.1f", years), ".", ",")
	if s == "1,0" {
		return "1,0 ano"
	}
	return fmt.Sprintf("%s anos", s)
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
