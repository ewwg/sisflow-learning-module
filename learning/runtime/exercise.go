package runtime

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ─── Модель ──────────────────────────────────────────────

// LearningEvidenceBinding explicitly connects a legacy runtime exercise to the
// Concept/Evidence model. It is authored content metadata; it is never inferred
// from skill, topic, operation, or required_evidence fields.
type LearningEvidenceBinding struct {
	ConceptID      string `json:"concept_id"`
	EvidenceID     string `json:"evidence_id"`
	VariantID      string `json:"variant_id"`
	TargetLevel    int    `json:"target_level"`
	MechanicID     string `json:"mechanic_id"`
	EvaluationMode string `json:"evaluation_mode"`
}

type Exercise struct {
	Learning         *LearningEvidenceBinding `json:"learning,omitempty"`
	ID               string                   `json:"id"`
	Version          string                   `json:"version"`
	Type             string                   `json:"type"`
	Operation        string                   `json:"operation"`
	Skill            string                   `json:"skill,omitempty"`       // CPS-local skill identifier
	SkillCode        string                   `json:"skill_code,omitempty"`  // canonical public.skills.code
	ModuleCode       string                   `json:"module_code,omitempty"` // canonical public.modules.code
	TopicCode        string                   `json:"topic_code,omitempty"`  // canonical public.module_topics.code
	ContextID        string                   `json:"context_id,omitempty"`
	RequiredEvidence []string                 `json:"required_evidence,omitempty"`
	TopicID          string                   `json:"topic_id,omitempty"` // legacy database topic ID

	// Для single_choice, image_choice, true_false, identify.
	CorrectAnswer string `json:"correctAnswer,omitempty"`

	// Для multi_choice, ordering.
	CorrectAnswers []string `json:"correctAnswers,omitempty"`

	// Для matching.
	CorrectMatches map[string]string `json:"correctMatches,omitempty"`

	// Для text_input.
	AcceptedAnswers []string `json:"acceptedAnswers,omitempty"`
	CaseSensitive   bool     `json:"caseSensitive,omitempty"`

	// Для image_hotspot.
	Mode      string    `json:"mode,omitempty"`
	Highlight *Hotspot  `json:"highlight,omitempty"`
	Hotspots  []Hotspot `json:"hotspots,omitempty"`

	// Обратная связь.
	Basis          string `json:"basis,omitempty"`
	SuccessMessage string `json:"successMessage,omitempty"`
}

// UnmarshalJSON accepts both the canonical runtime field "skill" and the
// legacy course-config field "skill_code". The canonical field wins when both
// are present, including when it is explicitly an empty string.
func (e *Exercise) UnmarshalJSON(data []byte) error {
	type exerciseAlias Exercise
	var raw struct {
		*exerciseAlias
		SkillCode *string `json:"skill_code"`
	}
	raw.exerciseAlias = (*exerciseAlias)(e)
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.SkillCode != nil {
		if e.SkillCode == "" {
			e.SkillCode = *raw.SkillCode
		}
		if e.Skill == "" {
			e.Skill = *raw.SkillCode
		}
	}
	return nil
}

type Hotspot struct {
	ID       string  `json:"id"`
	Shape    string  `json:"shape"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	W        float64 `json:"w,omitempty"`
	H        float64 `json:"h,omitempty"`
	R        float64 `json:"r,omitempty"`
	Correct  bool    `json:"correct"`
	WhyWrong string  `json:"whyWrong,omitempty"`
}

func (h Hotspot) contains(x, y float64) bool {
	switch h.Shape {
	case "rect":
		return x >= h.X && x <= h.X+h.W &&
			y >= h.Y && y <= h.Y+h.H
	case "circle":
		dx := x - h.X
		dy := y - h.Y
		return dx*dx+dy*dy <= h.R*h.R
	}
	return false
}

type EvaluationResult string

const (
	EvaluationCorrect EvaluationResult = "correct"
	EvaluationWrong   EvaluationResult = "wrong"
	EvaluationPartial EvaluationResult = "partial"
)

type Evaluation struct {
	Learning         *LearningEvidenceBinding `json:"learning,omitempty"`
	AttemptID        string                   `json:"attemptId,omitempty"`
	SubmittedAt      time.Time                `json:"submittedAt,omitempty"`
	ExerciseID       string                   `json:"exerciseId"`
	ElementID        string                   `json:"elementId"`
	Operation        string                   `json:"operation"`
	Answer           any                      `json:"answer"`
	Correct          bool                     `json:"correct"`
	PartialCredit    float64                  `json:"partialCredit,omitempty"`
	Result           EvaluationResult         `json:"result"`
	Skill            string                   `json:"skill,omitempty"`
	SkillCode        string                   `json:"skill_code,omitempty"`
	ModuleCode       string                   `json:"module_code,omitempty"`
	TopicCode        string                   `json:"topic_code,omitempty"`
	ContextID        string                   `json:"context_id,omitempty"`
	RequiredEvidence []string                 `json:"required_evidence,omitempty"`
	TopicID          string                   `json:"topic_id,omitempty"`
	// Дополнительная обратная связь.
	HitHotspotID   string `json:"hitHotspotId,omitempty"`
	WhyWrong       string `json:"whyWrong,omitempty"`
	Basis          string `json:"basis,omitempty"`
	SuccessMessage string `json:"successMessage,omitempty"`
}

// ─── Evaluate ────────────────────────────────────────────

func Evaluate(ex Exercise, elementID string, answer any) (Evaluation, error) {
	if ex.ID == "" {
		return Evaluation{}, fmt.Errorf("exercise id is empty")
	}
	if ex.Operation == "" {
		return Evaluation{}, fmt.Errorf("exercise operation is empty")
	}
	if elementID == "" {
		return Evaluation{}, fmt.Errorf("element id is empty")
	}
	if ex.Learning != nil {
		b := ex.Learning
		if strings.TrimSpace(b.ConceptID) == "" || strings.TrimSpace(b.EvidenceID) == "" || strings.TrimSpace(b.VariantID) == "" || strings.TrimSpace(b.MechanicID) == "" {
			return Evaluation{}, fmt.Errorf("exercise %q has incomplete learning evidence binding", ex.ID)
		}
		if b.TargetLevel < 1 || b.TargetLevel > 5 {
			return Evaluation{}, fmt.Errorf("exercise %q learning target_level must be between 1 and 5", ex.ID)
		}
		if b.EvaluationMode != "backend" && b.EvaluationMode != "client" && b.EvaluationMode != "hybrid" {
			return Evaluation{}, fmt.Errorf("exercise %q has invalid learning evaluation_mode %q", ex.ID, b.EvaluationMode)
		}
	}

	var (
		correct bool
		partial float64
		err     error
		hitID   string
		why     string
	)

	switch ex.Type {
	case "single_choice", "image_choice":
		correct, err = evalSingleChoice(ex, answer)
	case "true_false":
		correct, err = evalTrueFalse(ex, answer)
	case "multi_choice":
		correct, partial, err = evalMultiChoice(ex, answer)
	case "ordering":
		correct, partial, err = evalOrdering(ex, answer)
	case "matching":
		correct, partial, err = evalMatching(ex, answer)
	case "text_input":
		correct, err = evalTextInput(ex, answer)
	case "image_hotspot":
		mode := ex.Mode
		if mode == "" {
			mode = "locate"
		}
		switch mode {
		case "identify":
			s, ok := answer.(string)
			if !ok {
				return Evaluation{}, fmt.Errorf(
					"image_hotspot identify expects string answer, got %T",
					answer,
				)
			}
			if ex.CorrectAnswer == "" {
				return Evaluation{}, fmt.Errorf(
					"image_hotspot identify: correctAnswer is empty",
				)
			}
			correct = (s == ex.CorrectAnswer)
		case "locate_multi":
			correct, hitID, why, err = evalImageHotspotMulti(ex, answer)
		default:
			correct, hitID, why, err = evalImageHotspot(ex, answer)
		}
	default:
		return Evaluation{}, fmt.Errorf(
			"unknown exercise type %q", ex.Type,
		)
	}
	if err != nil {
		return Evaluation{}, err
	}

	result := EvaluationWrong
	if correct {
		result = EvaluationCorrect
	} else if partial > 0 {
		result = EvaluationPartial
	}

	evaluation := Evaluation{
		Learning:         cloneLearningBinding(ex.Learning),
		ExerciseID:       ex.ID,
		Skill:            ex.Skill,
		SkillCode:        ex.SkillCode,
		ModuleCode:       ex.ModuleCode,
		TopicCode:        ex.TopicCode,
		ContextID:        ex.ContextID,
		RequiredEvidence: append([]string(nil), ex.RequiredEvidence...),
		TopicID:          ex.TopicID,
		ElementID:        elementID,
		Operation:        ex.Operation,
		Answer:           answer,
		Correct:          correct,
		PartialCredit:    partial,
		Result:           result,
	}

	if ex.Type == "image_hotspot" {
		evaluation.HitHotspotID = hitID
		evaluation.WhyWrong = why
		if correct {
			evaluation.Basis = ex.Basis
			msg := ex.SuccessMessage
			if msg == "" {
				msg = "Молодец. Верно!"
			}
			evaluation.SuccessMessage = msg
		}
	}

	return evaluation, nil
}

// ─── Evaluators ──────────────────────────────────────────

func evalSingleChoice(ex Exercise, answer any) (bool, error) {
	s, ok := answer.(string)
	if !ok {
		return false, fmt.Errorf(
			"single_choice expects string answer, got %T", answer,
		)
	}
	return s == ex.CorrectAnswer, nil
}

func evalTrueFalse(ex Exercise, answer any) (bool, error) {
	s, ok := answer.(string)
	if !ok {
		return false, fmt.Errorf(
			"true_false expects string answer, got %T", answer,
		)
	}
	return s == ex.CorrectAnswer, nil
}

func evalMultiChoice(ex Exercise, answer any) (bool, float64, error) {
	arr, err := toStringSlice(answer)
	if err != nil {
		return false, 0, fmt.Errorf("multi_choice: %w", err)
	}

	want := make(map[string]bool, len(ex.CorrectAnswers))
	for _, a := range ex.CorrectAnswers {
		want[a] = true
	}

	if len(arr) == 0 {
		return false, 0, nil
	}

	got := make(map[string]bool, len(arr))
	extras := 0
	for _, a := range arr {
		got[a] = true
		if !want[a] {
			extras++
		}
	}

	allFound := true
	for _, a := range ex.CorrectAnswers {
		if !got[a] {
			allFound = false
			break
		}
	}
	if allFound && extras == 0 {
		return true, 1.0, nil
	}

	hits := len(ex.CorrectAnswers) - countMissing(ex.CorrectAnswers, got)
	denom := len(ex.CorrectAnswers) + extras
	if denom == 0 {
		return false, 0, nil
	}
	return false, float64(hits) / float64(denom), nil
}

func evalOrdering(ex Exercise, answer any) (bool, float64, error) {
	arr, err := toStringSlice(answer)
	if err != nil {
		return false, 0, fmt.Errorf("ordering: %w", err)
	}
	if len(arr) != len(ex.CorrectAnswers) {
		return false, 0, nil
	}

	hits := 0
	for i, a := range ex.CorrectAnswers {
		if i < len(arr) && arr[i] == a {
			hits++
		}
	}
	if hits == len(ex.CorrectAnswers) {
		return true, 1.0, nil
	}
	return false, float64(hits) / float64(len(ex.CorrectAnswers)), nil
}

func evalMatching(ex Exercise, answer any) (bool, float64, error) {
	m, ok := answer.(map[string]any)
	if !ok {
		return false, 0, fmt.Errorf(
			"matching expects map answer, got %T", answer,
		)
	}

	hits := 0
	for left, rightWant := range ex.CorrectMatches {
		rightGot, _ := m[left].(string)
		if rightGot == rightWant {
			hits++
		}
	}
	if len(ex.CorrectMatches) == 0 {
		return false, 0, nil
	}
	if hits == len(ex.CorrectMatches) {
		return true, 1.0, nil
	}
	return false, float64(hits) / float64(len(ex.CorrectMatches)), nil
}

func evalTextInput(ex Exercise, answer any) (bool, error) {
	s, ok := answer.(string)
	if !ok {
		return false, fmt.Errorf(
			"text_input expects string answer, got %T", answer,
		)
	}

	norm := func(v string) string {
		v = strings.TrimSpace(v)
		if !ex.CaseSensitive {
			v = strings.ToLower(v)
		}
		v = strings.Join(strings.Fields(v), " ")
		return v
	}

	got := norm(s)
	for _, accepted := range ex.AcceptedAnswers {
		if norm(accepted) == got {
			return true, nil
		}
	}
	return false, nil
}

// ─── image_hotspot ───────────────────────────────────────

// evalImageHotspot: одна точка.
// Ищет зону, в которую попал юзер. Возвращает:
//
//	correct, hitHotspotID, whyWrong, error
func evalImageHotspot(ex Exercise, answer any) (bool, string, string, error) {
	// Если пришёл массив — берём первый элемент.
	if arr, ok := answer.([]any); ok {
		if len(arr) == 0 {
			return false, "", "", nil
		}
		answer = arr[0]
	}

	m, ok := answer.(map[string]any)
	if !ok {
		return false, "", "", fmt.Errorf(
			"image_hotspot expects {x, y}, got %T", answer,
		)
	}

	x, ok := toFloat(m["x"])
	if !ok {
		return false, "", "", fmt.Errorf("image_hotspot: x must be number")
	}
	y, ok := toFloat(m["y"])
	if !ok {
		return false, "", "", fmt.Errorf("image_hotspot: y must be number")
	}

	if x < 0 || x > 1 || y < 0 || y > 1 {
		return false, "", "", fmt.Errorf(
			"image_hotspot: coordinates out of range (%.3f, %.3f)", x, y,
		)
	}

	for _, h := range ex.Hotspots {
		if h.contains(x, y) {
			if h.Correct {
				return true, h.ID, "", nil
			}
			return false, h.ID, h.WhyWrong, nil
		}
	}
	// Клик мимо всех зон.
	return false, "", "", nil
}

// evalImageHotspotMulti: массив точек.
// Правильно, если все correct-зоны покрыты и ни одна из точек не попала в дистрактор.
func evalImageHotspotMulti(ex Exercise, answer any) (bool, string, string, error) {
	arr, ok := answer.([]any)
	if !ok {
		return false, "", "", fmt.Errorf(
			"locate_multi expects array of points, got %T", answer,
		)
	}

	if len(arr) == 0 {
		return false, "", "", nil
	}

	correctHit := make(map[string]bool)
	var firstWrongID, firstWrongWhy string

	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		x, ok1 := toFloat(m["x"])
		y, ok2 := toFloat(m["y"])
		if !ok1 || !ok2 {
			continue
		}

		for _, h := range ex.Hotspots {
			if !h.contains(x, y) {
				continue
			}
			if h.Correct {
				correctHit[h.ID] = true
			} else if firstWrongID == "" {
				firstWrongID = h.ID
				firstWrongWhy = h.WhyWrong
			}
			break
		}
	}

	// Проверяем, что попали во все правильные зоны.
	allCorrectHit := true
	for _, h := range ex.Hotspots {
		if !h.Correct {
			continue
		}
		if !correctHit[h.ID] {
			allCorrectHit = false
			break
		}
	}

	if allCorrectHit && firstWrongID == "" {
		return true, "", "", nil
	}

	// Если попали в дистрактор — показываем его объяснение.
	if firstWrongID != "" {
		return false, firstWrongID, firstWrongWhy, nil
	}

	// Иначе — не все правильные зоны покрыты.
	return false, "", "", nil
}

// ─── helpers ─────────────────────────────────────────────

func toStringSlice(value any) ([]string, error) {
	switch v := value.(type) {
	case []string:
		return v, nil
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("array item is not string: %T", item)
			}
			out = append(out, s)
		}
		return out, nil
	case string:
		var arr []string
		if err := json.Unmarshal([]byte(v), &arr); err == nil {
			return arr, nil
		}
		return []string{v}, nil
	}
	return nil, fmt.Errorf("expected array, got %T", value)
}

func countMissing(want []string, got map[string]bool) int {
	missing := 0
	for _, w := range want {
		if !got[w] {
			missing++
		}
	}
	return missing
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

func cloneLearningBinding(binding *LearningEvidenceBinding) *LearningEvidenceBinding {
	if binding == nil {
		return nil
	}
	copy := *binding
	return &copy
}
