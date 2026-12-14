// Package rotation chooses the next Evidence to train inside one Concept.
// It is a pure decision package: it does not mutate mastery, SRS, History,
// content, or create TaskInstances.
package rotation

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sisflow/learning-module/learning/mastery"
	"github.com/sisflow/learning-module/learning/srs"
)

const DefaultStabilityWindowSize = 3

type MechanicCapability struct {
	MechanicID     string `json:"mechanic_id"`
	EvidenceID     string `json:"evidence_id"`
	MaxLevel       int    `json:"max_level"`
	EvaluationMode string `json:"evaluation_mode"`
}

type Variant struct {
	ID             string         `json:"id"`
	ConceptID      string         `json:"concept_id"`
	MechanicID     string         `json:"mechanic_id"`
	TargetEvidence string         `json:"target_evidence"`
	TargetLevel    int            `json:"target_level"`
	Difficulty     int            `json:"difficulty"`
	Payload        map[string]any `json:"payload"`
	Tags           []string       `json:"tags"`
	Version        string         `json:"version"`
	Status         string         `json:"status"`
}

type MechanicDefinition struct {
	ID               string   `json:"id"`
	Title            string   `json:"title"`
	PrimaryOperation string   `json:"primary_operation"`
	Capabilities     []string `json:"capabilities"`
	Description      string   `json:"description,omitempty"`
}

type ContentBundle struct {
	Concepts     []mastery.Concept    `json:"concepts"`
	Mechanics    []MechanicDefinition `json:"mechanics"`
	Capabilities []MechanicCapability `json:"capabilities"`
	Variants     []Variant            `json:"variants"`
}

type EvidenceSelectionRecord struct {
	EvidenceID string `json:"evidence_id"`
	SelectedAt string `json:"selected_at"`
}

type EvidencePerformanceRecord struct {
	EvidenceID       string `json:"evidence_id"`
	OccurredAt       string `json:"occurred_at"`
	AttemptsOnScreen int    `json:"attempts_on_screen"`
	ConsecutiveWrong int    `json:"consecutive_wrong"`
	HintsUsed        int    `json:"hints_used"`
	SkipsUsed        int    `json:"skips_used"`
}

type RotationRequest struct {
	Bundle              ContentBundle               `json:"bundle"`
	ConceptState        mastery.ConceptState        `json:"concept_state"`
	ReviewStates        []srs.EvidenceReviewState   `json:"review_states"`
	ProgressionMode     mastery.ProgressionMode     `json:"progression_mode"`
	Now                 string                      `json:"now"`
	History             []EvidenceSelectionRecord   `json:"history,omitempty"`
	Performance         []EvidencePerformanceRecord `json:"performance,omitempty"`
	StabilityWindowSize int                         `json:"stability_window_size,omitempty"`
}

type TrainerRequest struct {
	ConceptID            string                  `json:"concept_id"`
	EvidenceID           string                  `json:"evidence_id"`
	CurrentLevel         int                     `json:"current_level"`
	ProgressionMode      mastery.ProgressionMode `json:"progression_mode"`
	StableAtCurrentLevel bool                    `json:"stable_at_current_level"`
	MechanicID           string                  `json:"mechanic_id,omitempty"`
	VariantID            string                  `json:"variant_id,omitempty"`
}

type TrainerPlan struct {
	Status             string                      `json:"status"`
	Progression        mastery.ProgressionDecision `json:"progression"`
	Variant            *Variant                    `json:"variant,omitempty"`
	VariantID          string                      `json:"variant_id,omitempty"`
	EligibleVariantIDs []string                    `json:"eligible_variant_ids,omitempty"`
	Reason             string                      `json:"reason,omitempty"`
}

type RotationCandidate struct {
	EvidenceID         string      `json:"evidence_id"`
	CurrentLevel       int         `json:"current_level"`
	TargetLevel        int         `json:"target_level"`
	EvidenceStatus     string      `json:"evidence_status"`
	IsDue              bool        `json:"is_due"`
	Bootstrap          bool        `json:"bootstrap"`
	LastSelectedAt     *string     `json:"last_selected_at"`
	SelectionCount     int         `json:"selection_count"`
	EligibleVariantIDs []string    `json:"eligible_variant_ids"`
	TrainerPlan        TrainerPlan `json:"trainer_plan"`
}

type RotationRejection struct {
	EvidenceID string `json:"evidence_id"`
	Code       string `json:"code"`
	Reason     string `json:"reason"`
}

type RotationResult struct {
	Status        string                  `json:"status"`
	RequestedMode mastery.ProgressionMode `json:"requested_mode"`
	Candidate     *RotationCandidate      `json:"candidate,omitempty"`
	Candidates    []RotationCandidate     `json:"candidates,omitempty"`
	Considered    []RotationCandidate     `json:"considered,omitempty"`
	Rejections    []RotationRejection     `json:"rejections"`
}

type rankedCandidate struct {
	candidate           RotationCandidate
	dueRank, statusRank int
	lastSelected        time.Time
	count               int
	friction            int
}

func parseDate(value, field string) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, fmt.Errorf("%s must be a valid date-time", field)
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s must be a valid date-time", field)
	}
	return t, nil
}

func resolveTrainingPlan(bundle ContentBundle, concept mastery.Concept, evidenceID string, currentLevel int, mode mastery.ProgressionMode, stable bool, mechanicID, variantID string) TrainerPlan {
	progression, err := mastery.CalculateProgressionTarget(currentLevel, mode, stable)
	if err != nil {
		return TrainerPlan{Status: "no_eligible_variant", Reason: err.Error()}
	}
	if !progression.Allowed {
		return TrainerPlan{Status: "progression_blocked", Progression: progression}
	}
	knownEvidence := false
	for _, item := range concept.Definition.Evidence {
		if item.ID == evidenceID {
			knownEvidence = true
			break
		}
	}
	if !knownEvidence {
		return TrainerPlan{Status: "no_eligible_variant", Progression: progression, Reason: fmt.Sprintf("evidence %s does not belong to concept %s", evidenceID, concept.ID)}
	}
	suitable := make(map[string]bool, len(concept.Definition.SuitableMechanics))
	for _, id := range concept.Definition.SuitableMechanics {
		suitable[id] = true
	}
	capabilities := make(map[string]int)
	for _, capability := range bundle.Capabilities {
		if capability.EvidenceID == evidenceID {
			capabilities[capability.MechanicID] = capability.MaxLevel
		}
	}
	eligible := make([]Variant, 0)
	for _, variant := range bundle.Variants {
		if variant.Status != "published" || variant.ConceptID != concept.ID || variant.TargetEvidence != evidenceID || variant.TargetLevel != progression.TargetLevel || !suitable[variant.MechanicID] {
			continue
		}
		if mechanicID != "" && variant.MechanicID != mechanicID {
			continue
		}
		if capabilities[variant.MechanicID] < variant.TargetLevel {
			continue
		}
		eligible = append(eligible, variant)
	}
	sort.Slice(eligible, func(i, j int) bool { return eligible[i].ID < eligible[j].ID })
	ids := make([]string, len(eligible))
	for i := range eligible {
		ids[i] = eligible[i].ID
	}
	if len(eligible) == 0 {
		return TrainerPlan{Status: "no_eligible_variant", Progression: progression, Reason: fmt.Sprintf("no published Variant at exact target level %d has a suitable mechanic and sufficient capability for evidence %s", progression.TargetLevel, evidenceID)}
	}
	if variantID != "" {
		for i := range eligible {
			if eligible[i].ID == variantID {
				selected := eligible[i]
				return TrainerPlan{Status: "selected", Progression: progression, Variant: &selected, EligibleVariantIDs: ids}
			}
		}
		return TrainerPlan{Status: "variant_not_eligible", Progression: progression, VariantID: variantID, EligibleVariantIDs: ids}
	}
	if len(eligible) > 1 {
		return TrainerPlan{Status: "selection_required", Progression: progression, EligibleVariantIDs: ids}
	}
	selected := eligible[0]
	return TrainerPlan{Status: "selected", Progression: progression, Variant: &selected, EligibleVariantIDs: ids}
}

// ResolveTrainingPlan is exported for callers that need to present or resolve
// a Trainer choice before creating a TaskInstance.
func ResolveTrainingPlan(bundle ContentBundle, conceptID, evidenceID string, currentLevel int, mode mastery.ProgressionMode, stable bool) TrainerPlan {
	for _, concept := range bundle.Concepts {
		if concept.ID == conceptID {
			return resolveTrainingPlan(bundle, concept, evidenceID, currentLevel, mode, stable, "", "")
		}
	}
	return TrainerPlan{Status: "no_eligible_variant", Reason: fmt.Sprintf("unknown concept: %s", conceptID)}
}

// ResolveTrainingPlanForRequest ports the complete Trainer Engine choice
// contract, including an explicit mechanic or Variant supplied by the caller.
func ResolveTrainingPlanForRequest(bundle ContentBundle, request TrainerRequest) TrainerPlan {
	for _, concept := range bundle.Concepts {
		if concept.ID == request.ConceptID {
			return resolveTrainingPlan(bundle, concept, request.EvidenceID, request.CurrentLevel, request.ProgressionMode, request.StableAtCurrentLevel, request.MechanicID, request.VariantID)
		}
	}
	return TrainerPlan{Status: "no_eligible_variant", Reason: fmt.Sprintf("unknown concept: %s", request.ConceptID)}
}

func SelectEvidenceForTraining(request RotationRequest) (RotationResult, error) {
	now, err := parseDate(request.Now, "now")
	if err != nil {
		return RotationResult{}, err
	}
	window := request.StabilityWindowSize
	if window == 0 {
		window = DefaultStabilityWindowSize
	}
	if window < 1 {
		return RotationResult{}, errors.New("stability_window_size must be a positive integer")
	}
	if strings.TrimSpace(request.ConceptState.ConceptID) == "" {
		return RotationResult{}, errors.New("concept_state.concept_id is required")
	}
	if request.ProgressionMode != mastery.ProgressionReinforce && request.ProgressionMode != mastery.ProgressionAdvance && request.ProgressionMode != mastery.ProgressionChallenge {
		return RotationResult{}, fmt.Errorf("unsupported progression mode: %q", request.ProgressionMode)
	}
	var concept *mastery.Concept
	for i := range request.Bundle.Concepts {
		if request.Bundle.Concepts[i].ID == request.ConceptState.ConceptID {
			concept = &request.Bundle.Concepts[i]
			break
		}
	}
	if concept == nil {
		return RotationResult{}, fmt.Errorf("unknown concept state: %s", request.ConceptState.ConceptID)
	}

	history := make(map[string]struct {
		count int
		last  *time.Time
	})
	for _, record := range request.History {
		ts, err := parseDate(record.SelectedAt, "history."+record.EvidenceID+".selected_at")
		if err != nil {
			return RotationResult{}, err
		}
		if ts.After(now) {
			return RotationResult{}, errors.New("history selection cannot be in the future")
		}
		item := history[record.EvidenceID]
		item.count++
		if item.last == nil || ts.After(*item.last) {
			copy := ts
			item.last = &copy
		}
		history[record.EvidenceID] = item
	}
	performanceByEvidence := make(map[string]EvidencePerformanceRecord)
	performanceAt := make(map[string]time.Time)
	for _, record := range request.Performance {
		ts, parseErr := parseDate(record.OccurredAt, "performance."+record.EvidenceID+".occurred_at")
		if parseErr != nil {
			return RotationResult{}, parseErr
		}
		if ts.After(now) {
			return RotationResult{}, errors.New("performance record cannot be in the future")
		}
		if record.AttemptsOnScreen < 0 || record.ConsecutiveWrong < 0 || record.HintsUsed < 0 || record.SkipsUsed < 0 {
			return RotationResult{}, errors.New("performance metrics cannot be negative")
		}
		if previous, ok := performanceAt[record.EvidenceID]; !ok || ts.After(previous) {
			performanceAt[record.EvidenceID] = ts
			performanceByEvidence[record.EvidenceID] = record
		}
	}
	reviews := make(map[string]srs.EvidenceReviewState)
	for _, review := range request.ReviewStates {
		if review.ConceptID != concept.ID {
			continue
		}
		if _, exists := reviews[review.EvidenceID]; exists {
			return RotationResult{}, fmt.Errorf("duplicate SRS state for Evidence %s", review.EvidenceID)
		}
		reviews[review.EvidenceID] = review
	}
	states := make(map[string]mastery.EvidenceState)
	for _, state := range request.ConceptState.EvidenceStates {
		if _, exists := states[state.EvidenceID]; !exists {
			states[state.EvidenceID] = state
		}
	}

	ranked := make([]rankedCandidate, 0)
	rejections := make([]RotationRejection, 0)
	for _, definition := range concept.Definition.Evidence {
		state, ok := states[definition.ID]
		if !ok {
			rejections = append(rejections, RotationRejection{definition.ID, "EVIDENCE_STATE_MISSING", "ConceptState has no state for this Evidence"})
			continue
		}
		if state.Status == "archived" {
			rejections = append(rejections, RotationRejection{definition.ID, "EVIDENCE_ARCHIVED", "archived Evidence cannot be trained"})
			continue
		}
		review, hasReview := reviews[definition.ID]
		due := true
		if hasReview {
			due, err = srs.IsEvidenceDue(review, request.Now)
			if err != nil {
				return RotationResult{}, fmt.Errorf("SRS state for %s: %w", definition.ID, err)
			}
		}
		stable, err := mastery.IsEvidenceStable(state.StabilityObservations, state.Level, window)
		if err != nil {
			return RotationResult{}, err
		}
		bootstrap := request.ProgressionMode == mastery.ProgressionReinforce && state.Level == 0
		trainerMode := request.ProgressionMode
		if bootstrap {
			trainerMode = mastery.ProgressionAdvance
		}
		plan := resolveTrainingPlan(request.Bundle, *concept, definition.ID, state.Level, trainerMode, stable, "", "")
		if plan.Status == "progression_blocked" {
			rejections = append(rejections, RotationRejection{definition.ID, "CHALLENGE_REQUIRES_STABILITY", "progression is blocked"})
			continue
		}
		if plan.Status != "selected" && plan.Status != "selection_required" {
			rejections = append(rejections, RotationRejection{definition.ID, "NO_ELIGIBLE_VARIANT", plan.Reason})
			continue
		}
		h := history[definition.ID]
		var lastText *string
		lastTime := time.Time{}
		if h.last != nil {
			formatted := time.UnixMilli(h.last.UnixMilli()).UTC().Format("2006-01-02T15:04:05.000Z")
			lastText = &formatted
			lastTime = *h.last
		}
		candidate := RotationCandidate{EvidenceID: definition.ID, CurrentLevel: state.Level, TargetLevel: plan.Progression.TargetLevel, EvidenceStatus: state.Status, IsDue: due, Bootstrap: bootstrap, LastSelectedAt: lastText, SelectionCount: h.count, EligibleVariantIDs: append([]string{}, plan.EligibleVariantIDs...), TrainerPlan: plan}
		dueRank := 1
		if due {
			dueRank = 0
		}
		statusRank := 1
		if state.Status == "unverified" {
			statusRank = 0
		}
		performance := performanceByEvidence[definition.ID]
		friction := performance.ConsecutiveWrong*3 + performance.HintsUsed*2 + performance.SkipsUsed*2
		if performance.AttemptsOnScreen > 1 {
			friction += performance.AttemptsOnScreen - 1
		}
		ranked = append(ranked, rankedCandidate{candidate: candidate, dueRank: dueRank, statusRank: statusRank, lastSelected: lastTime, count: h.count, friction: friction})
	}
	result := RotationResult{RequestedMode: request.ProgressionMode, Rejections: rejections}
	if len(ranked) == 0 {
		result.Status = "no_eligible_evidence"
		return result, nil
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.dueRank != b.dueRank {
			return a.dueRank < b.dueRank
		}
		if a.statusRank != b.statusRank {
			return a.statusRank < b.statusRank
		}
		// In REINFORCE, prioritize the Evidence that most recently showed
		// observable learning friction. Metrics are a tie-breaker after due
		// and verification status; they never override mastery or SRS.
		if request.ProgressionMode == mastery.ProgressionReinforce && a.friction != b.friction {
			return a.friction > b.friction
		}
		if !a.lastSelected.Equal(b.lastSelected) {
			return a.lastSelected.Before(b.lastSelected)
		}
		return a.count < b.count
	})
	considered := make([]RotationCandidate, len(ranked))
	for i := range ranked {
		considered[i] = ranked[i].candidate
	}
	best := ranked[0]
	tied := make([]RotationCandidate, 0)
	for _, item := range ranked {
		if item.dueRank == best.dueRank && item.statusRank == best.statusRank && item.lastSelected.Equal(best.lastSelected) && item.count == best.count && (request.ProgressionMode != mastery.ProgressionReinforce || item.friction == best.friction) {
			tied = append(tied, item.candidate)
		}
	}
	if len(tied) > 1 {
		result.Status = "selection_required"
		result.Candidates = tied
		return result, nil
	}
	result.Status = "selected"
	result.Candidate = &best.candidate
	result.Considered = considered
	return result, nil
}
