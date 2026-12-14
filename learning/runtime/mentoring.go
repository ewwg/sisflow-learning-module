package runtime

// MentoringResponse is a coaching reaction grounded in the latest answer,
// current learning metrics, and the assessed level of the relevant operation.
type MentoringResponse struct {
	Kind           string       `json:"kind"`
	Focus          string       `json:"focus"`
	Message        string       `json:"message"`
	MasteryLevel   MasteryLevel `json:"masteryLevel"`
	Recommendation string       `json:"recommendation"`
}

func BuildMentoring(last *Evaluation, metrics *Metrics, assessment AssessmentSnapshot) *MentoringResponse {
	if last == nil || metrics == nil {
		return nil
	}
	var operationAssessment *OperationAssessment
	for i := range assessment.Operations {
		if assessment.Operations[i].Operation == last.Operation &&
			(assessment.Operations[i].Skill == last.Skill ||
				last.Skill == "") {
			operationAssessment = &assessment.Operations[i]
			break
		}
	}
	response := &MentoringResponse{Focus: last.Operation, MasteryLevel: MasteryNotAssessed, Recommendation: "continue_practice"}
	if operationAssessment != nil {
		response.MasteryLevel = operationAssessment.Level
		response.Recommendation = operationAssessment.Recommendation
	}
	if !last.Correct {
		if metrics.ConsecutiveWrong() >= 3 {
			response.Kind = "reframe"
			response.Message = "Остановись на одном решающем признаке. Сначала назови, что именно нужно различить, затем проверь варианты по этому признаку."
		} else {
			response.Kind = "targeted_hint"
			response.Message = "Не меняй ответ наугад. Найди решающий признак в условии и сопоставь его с выбранным вариантом."
		}
		return response
	}
	if response.MasteryLevel == MasteryProficient {
		response.Kind = "increase_challenge"
		response.Message = "Эта операция уже проявляется устойчиво на разных заданиях. Проверь её на новом примере и без знакомой формулировки."
		return response
	}
	response.Kind = "consolidate"
	response.Message = "Верно. Зафиксируй, какой признак определил ответ, чтобы применить тот же способ на другом примере."
	return response
}
