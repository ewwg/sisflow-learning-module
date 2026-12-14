package ai

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

// BehaviorAnalysis contains descriptive, telemetry-grounded observations only.
// It is transient: this analyzer does not persist profiles or infer psychology.
type BehaviorAnalysis struct {
	EvidenceRecords       int      `json:"evidence_records"`
	AnswersSubmitted      int      `json:"answers_submitted"`
	AnswersEvaluated      int      `json:"answers_evaluated"`
	Correct               int      `json:"correct,omitempty"`
	Incorrect             int      `json:"incorrect,omitempty"`
	Accuracy              *float64 `json:"accuracy,omitempty"`
	AnswerChanges         int      `json:"answer_changes"`
	MaxRetryDepthObserved int      `json:"max_retry_depth_observed"`
	MeanResponseMS        *float64 `json:"mean_response_ms,omitempty"`
	FirstToLast           string   `json:"first_to_last_result,omitempty"`
	Observations          []string `json:"observations,omitempty"`
	Limitations           []string `json:"limitations,omitempty"`
}

type BehaviorAnalyzer struct{}

func NewBehaviorAnalyzer() *BehaviorAnalyzer { return &BehaviorAnalyzer{} }

type behaviorPoint struct {
	at      time.Time
	correct bool
}

// Analyze extracts only metrics explicitly present in answer/interaction
// telemetry. Missing fields are not treated as zero or as negative evidence.
func (a *BehaviorAnalyzer) Analyze(results []DataReadResult) BehaviorAnalysis {
	out := BehaviorAnalysis{Observations: []string{}, Limitations: []string{}}
	var correctness []behaviorPoint
	var responseTotal float64
	var responseN int
	for _, result := range results {
		for _, record := range result.Records {
			out.EvidenceRecords++
			var payload map[string]any
			if err := json.Unmarshal(record.Value, &payload); err != nil || payload == nil {
				continue
			}
			switch record.EventType {
			case "learning_answer_submitted":
				out.AnswersSubmitted++
			case "learning_answer_evaluated":
				if correct, ok := boolField(payload, "correct"); ok {
					out.AnswersEvaluated++
					if correct {
						out.Correct++
					} else {
						out.Incorrect++
					}
					if record.ObservedAt != nil {
						correctness = append(correctness, behaviorPoint{at: *record.ObservedAt, correct: correct})
					}
				}
			case "exercise_answer_changed":
				if n, ok := numberField(payload, "answer_changes"); ok {
					out.AnswerChanges += int(n)
				} else {
					out.AnswerChanges++
				}
			}
			if n, ok := numberField(payload, "attempt_number"); ok && n > 1 {
				if int(n)-1 > out.MaxRetryDepthObserved {
					out.MaxRetryDepthObserved = int(n) - 1
				}
			}
			if n, ok := numberField(payload, "retry_count"); ok && n > float64(out.MaxRetryDepthObserved) {
				out.MaxRetryDepthObserved = int(n)
			}
			if n, ok := numberField(payload, "first_response_time_ms"); ok && n >= 0 {
				responseTotal += n
				responseN++
			}
		}
	}
	if out.AnswersEvaluated > 0 {
		accuracy := float64(out.Correct) / float64(out.AnswersEvaluated) * 100
		out.Accuracy = &accuracy
		out.Observations = append(out.Observations, "Доля правильных ответов рассчитана только по событиям оценки, где явно присутствует поле correct.")
	}
	if responseN > 0 {
		mean := responseTotal / float64(responseN)
		out.MeanResponseMS = &mean
	}
	if len(correctness) >= 2 {
		sort.Slice(correctness, func(i, j int) bool { return correctness[i].at.Before(correctness[j].at) })
		first, last := correctness[0].correct, correctness[len(correctness)-1].correct
		switch {
		case !first && last:
			out.FirstToLast = "incorrect_to_correct"
		case first && !last:
			out.FirstToLast = "correct_to_incorrect"
		case first && last:
			out.FirstToLast = "correct_to_correct"
		default:
			out.FirstToLast = "incorrect_to_incorrect"
		}
	}
	if out.AnswersEvaluated == 0 {
		out.Limitations = append(out.Limitations, "Нет достаточных событий оценки с явным boolean-полем correct; точность не рассчитана.")
	}
	if out.AnswersSubmitted > out.AnswersEvaluated {
		out.Limitations = append(out.Limitations, "Часть отправленных ответов не имеет соответствующего доступного события оценки в выбранной выборке.")
	}
	if out.AnswerChanges > 0 {
		out.Observations = append(out.Observations, "Зафиксированы изменения ответов; это описывает действия в интерфейсе, но само по себе не доказывает затруднение или неуверенность.")
	}
	if out.MaxRetryDepthObserved > 0 {
		out.Observations = append(out.Observations, "В телеметрии есть сведения о повторных попытках; интерпретировать их следует в контексте конкретного упражнения.")
	}
	if out.EvidenceRecords == 0 {
		out.Limitations = append(out.Limitations, "Анализ не получил записей телеметрии.")
	}
	return out
}

func (b BehaviorAnalysis) SystemInstruction() string {
	if b.EvidenceRecords == 0 {
		return "АНАЛИЗ ПОВЕДЕНИЯ: данных для наблюдений нет. Не делай выводов о поведении пользователя."
	}
	encoded, _ := json.Marshal(b)
	return "ДЕСКРИПТИВНЫЙ АНАЛИЗ ТЕЛЕМЕТРИИ SISFLOW (вычисленные показатели, не психологический профиль): " + string(encoded) +
		". Разделяй зарегистрированные события и интерпретации. Не выводи диагнозы, черты личности, мотивацию, эмоциональное состояние или устойчивые способности. Не считай отсутствие события доказательством отсутствия действия. Учитывай ограничения выборки."
}

func boolField(values map[string]any, key string) (bool, bool) {
	v, ok := values[key]
	if !ok {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

func numberField(values map[string]any, key string) (float64, bool) {
	v, ok := values[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case int:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	default:
		return 0, false
	}
}
