package runtime

import "sort"

type DevelopmentSnapshot struct {
	PracticeBreadth  int                    `json:"practiceBreadth"`
	RecoveryCount    int                    `json:"recoveryCount"`
	RecoveredUnits   int                    `json:"recoveredUnits"`
	HintsUsed        int                    `json:"hintsUsed"`
	MentoringActions int                    `json:"mentoringActions"`
	Retries          int                    `json:"retries"`
	Operations       []DevelopmentOperation `json:"operations"`
}

type DevelopmentOperation struct {
	Operation     string  `json:"operation"`
	Attempts      int     `json:"attempts"`
	Accuracy      float64 `json:"accuracy"`
	ExerciseCount int     `json:"exerciseCount"`
}

// BuildDevelopment derives observable practice, support-use and recovery
// indicators from the event history. It never treats a hint or retry as an
// answer attempt. A unit is recovered when a correct answer follows an
// incorrect answer in that same unit during the current recorded run.
func BuildDevelopment(events []Event) DevelopmentSnapshot {
	type aggregate struct {
		attempts, correct int
		exercises         map[string]struct{}
		wrongSinceCorrect bool
	}
	byOperation := make(map[string]*aggregate)
	wrongUnits := make(map[string]bool)
	recoveredUnits := make(map[string]bool)
	result := DevelopmentSnapshot{Operations: []DevelopmentOperation{}}
	for _, event := range events {
		switch event.Type {
		case "hint_used":
			result.HintsUsed++
		case "mentoring_generated":
			result.MentoringActions++
		case "retry_used":
			result.Retries++
		case "answer_submitted":
			if event.Payload == nil {
				continue
			}
			operation, _ := event.Payload["operation"].(string)
			correct, ok := event.Payload["correct"].(bool)
			if operation == "" || !ok {
				continue
			}
			exerciseID, _ := event.Payload["exerciseId"].(string)
			a := byOperation[operation]
			if a == nil {
				a = &aggregate{exercises: make(map[string]struct{})}
				byOperation[operation] = a
			}
			a.attempts++
			if exerciseID != "" {
				a.exercises[exerciseID] = struct{}{}
			}
			if correct {
				a.correct++
				if a.wrongSinceCorrect {
					result.RecoveryCount++
					a.wrongSinceCorrect = false
				}
				if event.UnitID != "" && wrongUnits[event.UnitID] {
					recoveredUnits[event.UnitID] = true
					delete(wrongUnits, event.UnitID)
				}
			} else {
				a.wrongSinceCorrect = true
				if event.UnitID != "" {
					wrongUnits[event.UnitID] = true
				}
			}
		}
	}
	result.PracticeBreadth = len(byOperation)
	result.RecoveredUnits = len(recoveredUnits)
	for operation, a := range byOperation {
		accuracy := float64(a.correct) / float64(a.attempts)
		result.Operations = append(result.Operations, DevelopmentOperation{Operation: operation, Attempts: a.attempts, Accuracy: accuracy, ExerciseCount: len(a.exercises)})
	}
	sort.Slice(result.Operations, func(i, j int) bool { return result.Operations[i].Operation < result.Operations[j].Operation })
	return result
}
