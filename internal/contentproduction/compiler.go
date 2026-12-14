package contentproduction

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sisflow/learning-module/learning/coursegraph"
)

// RuntimeBundle is the existing SisFlow runtime bundle contract consumed by Core.
type RuntimeBundle struct {
	Course     RuntimeCourse               `json:"course"`
	Screens    map[string]json.RawMessage  `json:"screens"`
	Contents   map[string]RuntimeContent   `json:"contents"`
	Exercises  map[string]RuntimeExercise  `json:"exercises"`
	PhotoSlots map[string]RuntimePhotoSlot `json:"photo_slots"`
}
type RuntimeCourse struct {
	ID              string             `json:"id"`
	Version         string             `json:"version"`
	Title           string             `json:"title"`
	Entry           string             `json:"entry"`
	TransitionGraph *coursegraph.Graph `json:"transition_graph,omitempty"`
	Units           []RuntimeUnit      `json:"units"`
}
type RuntimeUnit struct {
	ID           string  `json:"id"`
	Type         string  `json:"type"`
	Title        string  `json:"title,omitempty"`
	Screen       string  `json:"screen"`
	Content      string  `json:"content"`
	Exercise     *string `json:"exercise,omitempty"`
	Next         *string `json:"next"`
	OnCorrect    *string `json:"onCorrect,omitempty"`
	OnWrong      *string `json:"onWrong,omitempty"`
	OnIncomplete *string `json:"onIncomplete,omitempty"`
}
type RuntimeContent struct {
	ID      string         `json:"id"`
	Version string         `json:"version"`
	Data    map[string]any `json:"data"`
}
type RuntimeExercise struct {
	ID               string            `json:"id"`
	Learning         *LearningBinding  `json:"learning,omitempty"`
	SkillCode        string            `json:"skill_code,omitempty"`
	ModuleCode       string            `json:"module_code,omitempty"`
	TopicCode        string            `json:"topic_code,omitempty"`
	ContextID        string            `json:"context_id,omitempty"`
	RequiredEvidence []string          `json:"required_evidence,omitempty"`
	Version          string            `json:"version"`
	Type             string            `json:"type"`
	Skill            string            `json:"skill"`
	Operation        string            `json:"operation"`
	CorrectAnswer    string            `json:"correctAnswer,omitempty"`
	CorrectAnswers   []string          `json:"correctAnswers,omitempty"`
	AcceptedAnswers  []string          `json:"acceptedAnswers,omitempty"`
	CorrectMatches   map[string]string `json:"correctMatches,omitempty"`
	CaseSensitive    bool              `json:"caseSensitive,omitempty"`
	Mode             string            `json:"mode,omitempty"`
	Basis            string            `json:"basis,omitempty"`
	Highlight        *RuntimeHotspot   `json:"highlight,omitempty"`
	Hotspots         []RuntimeHotspot  `json:"hotspots,omitempty"`
	SuccessMessage   string            `json:"successMessage,omitempty"`
}
type RuntimeHotspot struct {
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
type RuntimePhotoSlot struct {
	Role        string   `json:"role"`
	Code        string   `json:"code,omitempty"`
	TagsAll     []string `json:"tags_all,omitempty"`
	TagsAny     []string `json:"tags_any,omitempty"`
	TagsLikeAny []string `json:"tags_like_any,omitempty"`
	ScoreBy     string   `json:"score_by,omitempty"`
	TTL         string   `json:"ttl,omitempty"`
	Strict      bool     `json:"strict,omitempty"`
}

// Compile converts a validated canonical production spec to the runtime bundle.
// Assembly graph IDs must match lesson material IDs or exercise IDs. The graph
// controls navigation; no implicit ordering or remediation routes are invented.
func (s Spec) Compile(screens map[string]json.RawMessage) (RuntimeBundle, error) {
	if errs := s.Validate(); len(errs) > 0 {
		return RuntimeBundle{}, fmt.Errorf("production spec invalid: %s", strings.Join(errs, "; "))
	}
	if len(screens) == 0 {
		return RuntimeBundle{}, fmt.Errorf("runtime screens are empty")
	}
	b := RuntimeBundle{Course: RuntimeCourse{ID: s.Course.ID, Version: s.Course.Version, Title: s.Course.Title, Entry: s.Assembly.Entry}, Screens: screens, Contents: map[string]RuntimeContent{}, Exercises: map[string]RuntimeExercise{}, PhotoSlots: map[string]RuntimePhotoSlot{}}
	if s.Assembly.TransitionGraph != nil {
		graphCopy := *s.Assembly.TransitionGraph
		graphCopy.Nodes = append([]coursegraph.Node(nil), s.Assembly.TransitionGraph.Nodes...)
		graphCopy.Transitions = append([]coursegraph.Transition(nil), s.Assembly.TransitionGraph.Transitions...)
		b.Course.TransitionGraph = &graphCopy
	}
	materialByID := map[string]struct {
		lesson   Lesson
		material Material
	}{}
	for _, l := range s.Lessons {
		for _, m := range l.Materials {
			materialByID[m.ID] = struct {
				lesson   Lesson
				material Material
			}{l, m}
		}
	}
	exerciseByID := map[string]Exercise{}
	for _, e := range s.ExerciseBank {
		exerciseByID[e.ID] = e
	}
	skillCodeByID := map[string]string{}
	for _, section := range s.LearningMap.Sections {
		for _, skill := range section.Skills {
			skillCodeByID[skill.ID] = skill.CanonicalCode
		}
	}
	type topicBinding struct{ moduleCode, topicCode, contextID string }
	topicByID := map[string]topicBinding{}
	topicsByContext := map[string][]topicBinding{}
	for _, module := range s.Curriculum.Modules {
		for _, topic := range module.Topics {
			binding := topicBinding{moduleCode: module.CanonicalCode, topicCode: topic.CanonicalCode, contextID: topic.Context}
			topicByID[topic.ID] = binding
			topicsByContext[topic.Context] = append(topicsByContext[topic.Context], binding)
		}
	}
	mediaByTarget := map[string][]string{}
	for _, m := range s.MediaAssignments {
		slotID := "p-" + m.ID
		if _, exists := b.PhotoSlots[slotID]; exists {
			return RuntimeBundle{}, fmt.Errorf("duplicate generated photo slot %q", slotID)
		}
		b.PhotoSlots[slotID] = RuntimePhotoSlot{Role: m.Role, Code: m.AssetRef, TagsAll: m.TagsAll, TagsAny: m.TagsAny, TagsLikeAny: m.TagsLikeAny, ScoreBy: m.ScoreBy, TTL: m.TTL, Strict: m.Strict}
		mediaByTarget[m.TargetRef] = append(mediaByTarget[m.TargetRef], "@"+slotID)
	}
	graphIDs := map[string]bool{}
	for _, g := range s.Assembly.UnitGraph {
		if graphIDs[g.ID] {
			return RuntimeBundle{}, fmt.Errorf("duplicate graph unit %q", g.ID)
		}
		graphIDs[g.ID] = true
		if _, ok := screens[screenFor(g.Type)]; !ok {
			return RuntimeBundle{}, fmt.Errorf("unit %q: required screen %q missing", g.ID, screenFor(g.Type))
		}
		if g.Next != "" && !containsGraph(s.Assembly.UnitGraph, g.Next) {
			return RuntimeBundle{}, fmt.Errorf("unit %q: next target %q missing", g.ID, g.Next)
		}
		if g.OnCorrect != "" && !containsGraph(s.Assembly.UnitGraph, g.OnCorrect) {
			return RuntimeBundle{}, fmt.Errorf("unit %q: on_correct target %q missing", g.ID, g.OnCorrect)
		}
		if g.OnWrong != "" && !containsGraph(s.Assembly.UnitGraph, g.OnWrong) {
			return RuntimeBundle{}, fmt.Errorf("unit %q: on_wrong target %q missing", g.ID, g.OnWrong)
		}
		if g.OnIncomplete != "" && !containsGraph(s.Assembly.UnitGraph, g.OnIncomplete) {
			return RuntimeBundle{}, fmt.Errorf("unit %q: on_incomplete target %q missing", g.ID, g.OnIncomplete)
		}
		cID := "c-" + g.ID
		data := map[string]any{"title": map[string]any{"text": g.ID}, "next": map[string]any{"label": "Далее", "action": "next"}}
		u := RuntimeUnit{ID: g.ID, Type: runtimeUnitType(g.Type), Title: g.ID, Screen: screenFor(g.Type), Content: cID, Next: ptr(g.Next), OnCorrect: ptr(g.OnCorrect), OnWrong: ptr(g.OnWrong), OnIncomplete: ptr(g.OnIncomplete)}
		if x, ok := materialByID[g.ID]; ok {
			data["title"] = map[string]any{"text": x.lesson.Title}
			data["back"] = map[string]any{"label": "Назад", "action": "previous"}
			data["body"] = map[string]any{"markdown": x.material.Body}
			if x.material.Stage != "" {
				data["stage"] = x.material.Stage
			}
			if x.material.LearningOperation != "" {
				data["learning_operation"] = x.material.LearningOperation
			}
			if len(x.material.KeyPoints) > 0 {
				data["key_points"] = x.material.KeyPoints
			}
			if len(x.material.Steps) > 0 {
				data["steps"] = x.material.Steps
			}
			if nonblank(x.material.CheckQuestion) {
				data["check_question"] = x.material.CheckQuestion
			}
			if nonblank(x.material.ExpectedResponse) {
				data["expected_response"] = x.material.ExpectedResponse
			}
			if len(x.material.Counterexamples) > 0 {
				data["counterexamples"] = x.material.Counterexamples
			}
			if len(x.material.Examples) > 0 {
				data["examples"] = x.material.Examples
			}
			if refs := mediaByTarget[g.ID]; len(refs) > 0 {
				data["media"] = refs
				data["photo"] = refs[0]
			}
			u.Title = x.lesson.Title
		} else if e, ok := exerciseByID[g.ID]; ok {
			// Keep skip as a distinct learner action. The runtime transition graph
			// decides where it leads; the client must not disguise it as "next".
			data["skip"] = map[string]any{"label": "Пропустить задание", "action": "skip"}
			data["title"] = map[string]any{"text": e.Prompt}
			data["prompt"] = e.Prompt
			opts := make([]map[string]any, 0, len(e.Options))
			for _, o := range e.Options {
				opts = append(opts, map[string]any{"id": o.ID, "label": o.Label})
			}
			if len(opts) > 0 {
				data["options"] = opts
			}
			task := map[string]any{"prompt": e.Prompt}
			if len(opts) > 0 {
				task["options"] = opts
			}
			if refs := mediaByTarget[g.ID]; len(refs) > 0 {
				task["media"] = refs
				task["src"] = refs[0]
				data["photo"] = refs[0]
			}
			data["task"] = task
			if e.Quality.Difficulty != "" || e.Quality.VariantGroup != "" || e.Quality.DiagnosticTarget != "" || e.Quality.Hint != "" || e.Quality.Rationale != "" || len(e.Quality.DistractorRationales) > 0 {
				data["exercise_quality"] = e.Quality
			}
			binding := topicBinding{}
			if e.Topic != "" {
				binding = topicByID[e.Topic]
			} else if candidates := topicsByContext[e.Context]; len(candidates) == 1 {
				binding = candidates[0]
			}
			ex := RuntimeExercise{
				ID: e.ID, Learning: e.Learning, Version: s.Course.Version, Type: runtimeInteractionType(e.InteractionType),
				Skill: e.Skill, SkillCode: skillCodeByID[e.Skill], ModuleCode: binding.moduleCode,
				TopicCode: binding.topicCode, ContextID: e.Context, RequiredEvidence: append([]string(nil), e.RequiredEvidence...),
				Operation: e.Operation, SuccessMessage: e.Feedback.Correct,
			}

			if v, ok := e.InteractionData["mode"].(string); ok {
				ex.Mode = v
			}
			if v, ok := e.InteractionData["basis"].(string); ok {
				ex.Basis = v
			}
			if v, ok := e.InteractionData["case_sensitive"].(bool); ok {
				ex.CaseSensitive = v
			}
			if raw, ok := e.InteractionData["hotspots"]; ok {
				data, _ := json.Marshal(raw)
				if err := json.Unmarshal(data, &ex.Hotspots); err != nil {
					return RuntimeBundle{}, fmt.Errorf("exercise %q hotspots: %w", e.ID, err)
				}
			}
			if raw, ok := e.InteractionData["highlight"]; ok {
				data, _ := json.Marshal(raw)
				var h RuntimeHotspot
				if err := json.Unmarshal(data, &h); err != nil {
					return RuntimeBundle{}, fmt.Errorf("exercise %q highlight: %w", e.ID, err)
				}
				ex.Highlight = &h
			}
			if v, ok := e.AnswerKey["correct_answer"].(string); ok {
				ex.CorrectAnswer = v
			} else if v, ok := e.AnswerKey["correct_option"].(string); ok {
				ex.CorrectAnswer = v
			}
			if v, ok := e.AnswerKey["correct_answers"].([]any); ok {
				for _, a := range v {
					if z, ok := a.(string); ok {
						ex.CorrectAnswers = append(ex.CorrectAnswers, z)
					}
				}
			}
			if v, ok := e.AnswerKey["accepted_answers"].([]any); ok {
				for _, a := range v {
					if z, ok := a.(string); ok {
						ex.AcceptedAnswers = append(ex.AcceptedAnswers, z)
					}
				}
			}
			if v, ok := e.AnswerKey["correct_matches"].(map[string]any); ok {
				ex.CorrectMatches = map[string]string{}
				for k, a := range v {
					if z, ok := a.(string); ok {
						ex.CorrectMatches[k] = z
					}
				}
			}
			b.Exercises[e.ID] = ex
			u.Exercise = &ex.ID
			u.Title = e.Prompt
		} else {
			return RuntimeBundle{}, fmt.Errorf("graph unit %q does not match a material or exercise", g.ID)
		}
		b.Contents[cID] = RuntimeContent{ID: cID, Version: s.Course.Version, Data: data}
		b.Course.Units = append(b.Course.Units, u)
	}
	return b, nil
}

// runtimeUnitType maps CPS teaching-node labels to the existing Core unit vocabulary.
func runtimeUnitType(t string) string {
	switch t {
	case "lesson", "material":
		return "topic"
	default:
		return t
	}
}

func screenFor(t string) string {
	switch t {
	case "topic", "lesson", "material":
		return "scr-topic"
	case "exercise":
		return "scr-exercise"
	case "summary", "finish":
		return "scr-summary"
	case "welcome":
		return "scr-welcome"
	default:
		return ""
	}
}
func containsGraph(gs []GraphUnit, id string) bool {
	for _, g := range gs {
		if g.ID == id {
			return true
		}
	}
	return false
}
func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// runtimeInteractionType maps the canonical CPS vocabulary to Core's evaluator vocabulary.
func runtimeInteractionType(t string) string {
	if t == "hotspot" {
		return "image_hotspot"
	}
	return t
}
