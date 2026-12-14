// Package srs implements the FSRS-5 review scheduler for one Concept × Evidence
// pair. It owns review timing only; it does not change mastery or observations.
package srs

import (
	"errors"
	"fmt"
	"math"
	"time"
)

type ReviewGrade int

const (
	GradeAgain ReviewGrade = 1
	GradeHard  ReviewGrade = 2
	GradeGood  ReviewGrade = 3
	GradeEasy  ReviewGrade = 4
)

type ReviewState string

const (
	ReviewNew    ReviewState = "new"
	ReviewActive ReviewState = "review"
)

type EvidenceReviewState struct {
	ConceptID      string      `json:"concept_id"`
	EvidenceID     string      `json:"evidence_id"`
	State          ReviewState `json:"state"`
	Stability      float64     `json:"stability"`
	Difficulty     float64     `json:"difficulty"`
	DueAt          *string     `json:"due_at"`
	LastReviewedAt *string     `json:"last_reviewed_at"`
	ScheduledDays  int         `json:"scheduled_days"`
	ElapsedDays    float64     `json:"elapsed_days"`
	Reps           int         `json:"reps"`
	Lapses         int         `json:"lapses"`
	UpdatedAt      string      `json:"updated_at"`
}

type FSRSParameters struct {
	RequestRetention    float64   `json:"request_retention"`
	MaximumIntervalDays float64   `json:"maximum_interval_days"`
	Weights             []float64 `json:"weights"`
}

func DefaultParameters() FSRSParameters {
	return FSRSParameters{
		RequestRetention:    0.9,
		MaximumIntervalDays: 36500,
		Weights:             []float64{0.40255, 1.18385, 3.173, 15.69105, 7.1949, 0.5345, 1.4604, 0.0046, 1.54575, 0.1192, 1.01925, 1.9395, 0.11, 0.29605, 2.2698, 0.2315, 2.9898},
	}
}

const (
	factor        = 19.0 / 81.0
	decay         = -0.5
	minDifficulty = 1.0
	maxDifficulty = 10.0
	minStability  = 0.01
)

func parseTime(value, field string) (time.Time, error) {
	if value == "" {
		return time.Time{}, fmt.Errorf("%s is required", field)
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s must be a valid date-time: %w", field, err)
	}
	return t, nil
}

func finite(value float64) bool              { return !math.IsNaN(value) && !math.IsInf(value, 0) }
func clamp(value, low, high float64) float64 { return math.Min(high, math.Max(low, value)) }

func validateParameters(p FSRSParameters) error {
	if !(p.RequestRetention > 0 && p.RequestRetention < 1) {
		return errors.New("request_retention must be between 0 and 1")
	}
	if !finite(p.MaximumIntervalDays) || p.MaximumIntervalDays < 1 {
		return errors.New("maximum_interval_days must be at least 1")
	}
	if len(p.Weights) != 17 {
		return errors.New("FSRS-5 requires exactly 17 finite weights")
	}
	for _, w := range p.Weights {
		if !finite(w) {
			return errors.New("FSRS-5 requires exactly 17 finite weights")
		}
	}
	return nil
}

func CreateInitialReviewState(conceptID, evidenceID, now string) (EvidenceReviewState, error) {
	if conceptID == "" {
		return EvidenceReviewState{}, errors.New("conceptId is required")
	}
	if evidenceID == "" {
		return EvidenceReviewState{}, errors.New("evidenceId is required")
	}
	if _, err := parseTime(now, "now"); err != nil {
		return EvidenceReviewState{}, err
	}
	return EvidenceReviewState{ConceptID: conceptID, EvidenceID: evidenceID, State: ReviewNew, UpdatedAt: now}, nil
}

func CalculateRetrievability(elapsedDays, stability float64) (float64, error) {
	if !finite(elapsedDays) || elapsedDays < 0 {
		return 0, errors.New("elapsedDays must be a non-negative finite number")
	}
	if !finite(stability) || stability <= 0 {
		return 0, errors.New("stability must be a positive finite number")
	}
	return math.Pow(1+factor*elapsedDays/stability, decay), nil
}

func initialStability(grade ReviewGrade, w []float64) float64 { return w[int(grade)-1] }
func initialDifficulty(grade ReviewGrade, w []float64) float64 {
	return clamp(w[4]-math.Exp(w[5]*float64(int(grade)-1))+1, minDifficulty, maxDifficulty)
}
func nextDifficulty(current float64, grade ReviewGrade, w []float64) float64 {
	initialEasy := initialDifficulty(GradeEasy, w)
	return clamp(w[7]*initialEasy+(1-w[7])*(current-w[6]*float64(int(grade)-3)), minDifficulty, maxDifficulty)
}
func nextStability(current, difficulty float64, grade ReviewGrade, retrievability float64, w []float64) float64 {
	if grade == GradeAgain {
		forgotten := w[11] * math.Pow(difficulty, -w[12]) * (math.Pow(current+1, w[13]) - 1) * math.Exp(w[14]*(1-retrievability))
		return math.Max(minStability, forgotten)
	}
	hardPenalty, easyBonus := 1.0, 1.0
	if grade == GradeHard {
		hardPenalty = w[15]
	}
	if grade == GradeEasy {
		easyBonus = w[16]
	}
	growth := math.Exp(w[8]) * (11 - difficulty) * math.Pow(current, -w[9]) * (math.Exp(w[10]*(1-retrievability)) - 1) * hardPenalty * easyBonus
	return math.Max(minStability, current*(1+growth))
}
func intervalFromStability(stability float64, p FSRSParameters) int {
	raw := (stability / factor) * (math.Pow(p.RequestRetention, 1/decay) - 1)
	return int(math.Round(clamp(raw, 1, p.MaximumIntervalDays)))
}

func ReviewEvidence(current EvidenceReviewState, grade ReviewGrade, reviewedAt string, parameters *FSRSParameters) (EvidenceReviewState, error) {
	if grade < GradeAgain || grade > GradeEasy {
		return EvidenceReviewState{}, errors.New("grade must be 1 (Again), 2 (Hard), 3 (Good), or 4 (Easy)")
	}
	p := DefaultParameters()
	if parameters != nil {
		p = *parameters
	}
	if err := validateParameters(p); err != nil {
		return EvidenceReviewState{}, err
	}
	reviewed, err := parseTime(reviewedAt, "reviewedAt")
	if err != nil {
		return EvidenceReviewState{}, err
	}
	updatedAt, err := parseTime(current.UpdatedAt, "current.updated_at")
	if err != nil {
		return EvidenceReviewState{}, err
	}
	if reviewed.Before(updatedAt) {
		return EvidenceReviewState{}, errors.New("reviewedAt cannot precede current.updated_at")
	}
	var elapsed float64
	if current.LastReviewedAt != nil {
		last, err := parseTime(*current.LastReviewedAt, "current.last_reviewed_at")
		if err != nil {
			return EvidenceReviewState{}, err
		}
		if reviewed.Before(last) {
			return EvidenceReviewState{}, errors.New("reviewedAt cannot precede last_reviewed_at")
		}
		elapsed = float64(reviewed.UnixMilli()-last.UnixMilli()) / 86400000
	}
	stability, difficulty := 0.0, 0.0
	if current.State == ReviewNew {
		stability = initialStability(grade, p.Weights)
		difficulty = initialDifficulty(grade, p.Weights)
	} else if current.State == ReviewActive {
		retrievability, err := CalculateRetrievability(elapsed, current.Stability)
		if err != nil {
			return EvidenceReviewState{}, err
		}
		stability = nextStability(current.Stability, current.Difficulty, grade, retrievability, p.Weights)
		difficulty = nextDifficulty(current.Difficulty, grade, p.Weights)
	} else {
		return EvidenceReviewState{}, fmt.Errorf("unsupported review state: %q", current.State)
	}
	days := intervalFromStability(stability, p)
	due := time.UnixMilli(reviewed.UnixMilli() + int64(days)*86400000).UTC().Format("2006-01-02T15:04:05.000Z")
	last := time.UnixMilli(reviewed.UnixMilli()).UTC().Format("2006-01-02T15:04:05.000Z")
	out := current
	out.State, out.Stability, out.Difficulty = ReviewActive, stability, difficulty
	out.DueAt, out.LastReviewedAt = &due, &last
	out.ScheduledDays, out.ElapsedDays = days, elapsed
	out.Reps++
	if grade == GradeAgain && current.State == ReviewActive {
		out.Lapses++
	}
	out.UpdatedAt = last
	return out, nil
}

func IsEvidenceDue(state EvidenceReviewState, at string) (bool, error) {
	now, err := parseTime(at, "at")
	if err != nil {
		return false, err
	}
	if state.DueAt == nil {
		return true, nil
	}
	due, err := parseTime(*state.DueAt, "state.due_at")
	if err != nil {
		return false, err
	}
	return !now.Before(due), nil
}
