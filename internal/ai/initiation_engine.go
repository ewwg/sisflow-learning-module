package ai

import "fmt"

// InitiationCandidate is a proposed, evidence-backed reason to contact the user.
// It is not a notification and never authorizes delivery by itself.
type InitiationCandidate struct {
	TriggerCode string         `json:"trigger_code"`
	Role        Role           `json:"role"`
	Priority    string         `json:"priority"`
	Title       string         `json:"title"`
	Message     string         `json:"message"`
	Reason      string         `json:"reason"`
	Evidence    map[string]any `json:"evidence"`
}

type InitiationEngine struct{}

func NewInitiationEngine() *InitiationEngine { return &InitiationEngine{} }

// Evaluate is deliberately conservative: only explicit telemetry-derived
// measurements can create a candidate. It does not infer emotions or motives.
func (e *InitiationEngine) Evaluate(role RoleContext, analysis *BehaviorAnalysis) []InitiationCandidate {
	if analysis == nil || analysis.AnswersEvaluated < 3 || analysis.Accuracy == nil || analysis.Incorrect < 3 {
		return []InitiationCandidate{}
	}
	incorrectRate := float64(analysis.Incorrect) / float64(analysis.AnswersEvaluated)
	if incorrectRate < 0.60 {
		return []InitiationCandidate{}
	}
	return []InitiationCandidate{{
		TriggerCode: "repeated_learning_errors",
		Role:        role.ID,
		Priority:    "normal",
		Title:       "Предложить помощь с упражнением",
		Message:     "В последних оценённых ответах зафиксировано несколько неправильных результатов. Можно разобрать задание вместе, если это будет полезно.",
		Reason:      "Порог срабатывания: не менее трёх оценённых ответов, не менее трёх неправильных и доля неправильных не ниже 60% в доступной выборке.",
		Evidence: map[string]any{
			"evidence_records":  analysis.EvidenceRecords,
			"answers_evaluated": analysis.AnswersEvaluated,
			"incorrect":         analysis.Incorrect,
			"incorrect_rate":    incorrectRate,
			"accuracy":          *analysis.Accuracy,
		},
	}}
}

func (c InitiationCandidate) Fingerprint(conversationID string) string {
	return fmt.Sprintf("%s:%s:%s", conversationID, c.Role, c.TriggerCode)
}
