package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

func (b *ContextBuilder) loadCurriculum(ctx context.Context, userID string, snapshot *contextSnapshot) error {
	rows, err := b.DB.QueryContext(ctx, `
		SELECT mt.module_id::text,
		       COALESCE(to_jsonb(m)->>'title', to_jsonb(m)->>'name', to_jsonb(m)->>'code', ''),
		       mt.id::text, mt.code, mt.title,
		       sk.id::text, sk.code, sk.name, COALESCE(sk.description, ''),
		       op.code, op.name
		FROM public.module_skill_operations mso
		JOIN public.module_topics mt ON mt.id = mso.topic_id
		JOIN public.modules m ON m.id = mt.module_id
		JOIN public.skills sk ON sk.id = mso.skill_id
		JOIN public.operations op ON op.id = mso.operation_id
		ORDER BY mt.module_id, mt.sort_order, mt.id, sk.id, mso.sort_order, op.id`)
	if err != nil {
		return err
	}
	defer rows.Close()

	modules := map[string]*contextModule{}
	topics := map[string]*contextTopic{}
	skills := map[string]*contextMappedSkill{}
	for rows.Next() {
		var moduleID, moduleTitle, topicID, topicCode, topicTitle string
		var skillID, skillCode, skillName, description, operationCode, operationName string
		if err := rows.Scan(&moduleID, &moduleTitle, &topicID, &topicCode, &topicTitle, &skillID, &skillCode, &skillName, &description, &operationCode, &operationName); err != nil {
			return err
		}
		module := modules[moduleID]
		if module == nil {
			module = &contextModule{ID: moduleID, Title: moduleTitle, Topics: []contextTopic{}}
			modules[moduleID] = module
		}
		topic := topics[topicID]
		if topic == nil {
			topic = &contextTopic{ID: topicID, Code: topicCode, Title: topicTitle, Skills: []contextMappedSkill{}}
			topics[topicID] = topic
			module.Topics = append(module.Topics, *topic)
		}
		// module.Topics stores values, so update the canonical value through its index.
		topicIndex := findContextTopic(module.Topics, topicID)
		if topicIndex < 0 {
			module.Topics = append(module.Topics, *topic)
			topicIndex = len(module.Topics) - 1
		}
		skillKey := topicID + "/" + skillID
		skill := skills[skillKey]
		if skill == nil {
			skill = &contextMappedSkill{ID: skillID, Code: skillCode, Name: skillName, Description: description, Level: "not_assessed", Status: "not_assessed", Operations: []contextOperation{}}
			skills[skillKey] = skill
			module.Topics[topicIndex].Skills = append(module.Topics[topicIndex].Skills, *skill)
		}
		skillIndex := findContextSkill(module.Topics[topicIndex].Skills, skillID)
		if skillIndex < 0 {
			module.Topics[topicIndex].Skills = append(module.Topics[topicIndex].Skills, *skill)
			skillIndex = len(module.Topics[topicIndex].Skills) - 1
		}
		if !hasContextOperation(module.Topics[topicIndex].Skills[skillIndex].Operations, operationCode) {
			module.Topics[topicIndex].Skills[skillIndex].Operations = append(module.Topics[topicIndex].Skills[skillIndex].Operations, contextOperation{Code: operationCode, Name: operationName, Level: "not_assessed"})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	if err := b.applyCanonicalEvidence(ctx, userID, modules); err != nil {
		return err
	}
	for _, module := range modules {
		for ti := range module.Topics {
			sort.Slice(module.Topics[ti].Skills, func(i, j int) bool { return module.Topics[ti].Skills[i].ID < module.Topics[ti].Skills[j].ID })
			for si := range module.Topics[ti].Skills {
				sort.Slice(module.Topics[ti].Skills[si].Operations, func(i, j int) bool {
					return module.Topics[ti].Skills[si].Operations[i].Code < module.Topics[ti].Skills[si].Operations[j].Code
				})
			}
		}
		sort.Slice(module.Topics, func(i, j int) bool {
			if module.Topics[i].Code != module.Topics[j].Code {
				return module.Topics[i].Code < module.Topics[j].Code
			}
			return module.Topics[i].ID < module.Topics[j].ID
		})
		snapshot.Curriculum = append(snapshot.Curriculum, *module)
	}
	sort.Slice(snapshot.Curriculum, func(i, j int) bool { return snapshot.Curriculum[i].ID < snapshot.Curriculum[j].ID })
	return nil
}

func (b *ContextBuilder) applyCanonicalEvidence(ctx context.Context, userID string, modules map[string]*contextModule) error {
	rows, err := b.DB.QueryContext(ctx, `
		SELECT ssr.skill_id::text, ssr.total_attempts, ssr.total_correct,
		       ssr.operations, ssr.evidence, ssr.assessed_at
		FROM public.session_skill_results ssr
		JOIN public.sessions s ON s.id = ssr.session_id
		WHERE s.user_id = $1
		ORDER BY ssr.assessed_at`, userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	evidence := map[string]*canonicalSkillEvidence{}
	for rows.Next() {
		var skillID string
		var attempts, correct int
		var operationsRaw, evidenceRaw []byte
		var assessedAt time.Time
		if err := rows.Scan(&skillID, &attempts, &correct, &operationsRaw, &evidenceRaw, &assessedAt); err != nil {
			return err
		}
		e := evidence[skillID]
		if e == nil {
			e = &canonicalSkillEvidence{operations: map[string]*canonicalOperationEvidence{}, requiredEvidence: map[string]bool{}}
			evidence[skillID] = e
		}
		e.attempts += attempts
		e.correct += correct
		if assessedAt.After(e.last) {
			e.last = assessedAt
		}
		var ev struct {
			RequiredEvidence []string `json:"required_evidence"`
		}
		_ = json.Unmarshal(evidenceRaw, &ev)
		for _, value := range ev.RequiredEvidence {
			if value != "" {
				e.requiredEvidence[value] = true
			}
		}
		var ops []struct {
			Code          string   `json:"operation"`
			Attempts      int      `json:"total_attempts"`
			Correct       int      `json:"total_correct"`
			ExerciseCount int      `json:"exercise_count"`
			ActiveDays    int      `json:"active_days"`
			ExerciseIDs   []string `json:"exercise_ids"`
			ActiveDates   []string `json:"active_dates"`
		}
		_ = json.Unmarshal(operationsRaw, &ops)
		for _, op := range ops {
			oe := e.operations[op.Code]
			if oe == nil {
				oe = &canonicalOperationEvidence{exercises: map[string]bool{}, days: map[string]bool{}}
				e.operations[op.Code] = oe
			}
			oe.attempts += op.Attempts
			oe.correct += op.Correct
			for _, id := range op.ExerciseIDs {
				if id != "" {
					oe.exercises[id] = true
				}
			}
			for _, day := range op.ActiveDates {
				if day != "" {
					oe.days[day] = true
				}
			}
			if len(op.ExerciseIDs) == 0 {
				for i := 0; i < op.ExerciseCount; i++ {
					oe.exercises[fmt.Sprintf("legacy-%s-%d-%d", op.Code, assessedAt.UnixNano(), i)] = true
				}
			}
			if len(op.ActiveDates) == 0 {
				for i := 0; i < op.ActiveDays; i++ {
					oe.days[fmt.Sprintf("legacy-%s-%d-%d", op.Code, assessedAt.UnixNano(), i)] = true
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, module := range modules {
		for ti := range module.Topics {
			for si := range module.Topics[ti].Skills {
				skill := &module.Topics[ti].Skills[si]
				e := evidence[skill.ID]
				if e == nil {
					continue
				}
				skill.Attempts, skill.Correct = e.attempts, e.correct
				skill.Accuracy = percentage(e.correct, e.attempts)
				skill.RequiredEvidence = make([]string, 0, len(e.requiredEvidence))
				for criterion := range e.requiredEvidence {
					skill.RequiredEvidence = append(skill.RequiredEvidence, criterion)
				}
				sort.Strings(skill.RequiredEvidence)
				if !e.last.IsZero() {
					value := e.last
					skill.LastAssessed = &value
				}
				assessedOps, proficientOps, masteredOps := 0, 0, 0
				for oi := range skill.Operations {
					op := &skill.Operations[oi]
					oe := e.operations[op.Code]
					if oe == nil {
						continue
					}
					op.Attempts, op.Correct = oe.attempts, oe.correct
					op.Accuracy = percentage(oe.correct, oe.attempts)
					op.ExerciseCount, op.ActiveDays = len(oe.exercises), len(oe.days)
					op.Level = assessContextCanonicalLevel(op.Attempts, op.Correct, op.ExerciseCount, op.ActiveDays)
					if op.Attempts > 0 {
						assessedOps++
					}
					if op.Level == "proficient" || op.Level == "mastered" {
						proficientOps++
					}
					if op.Level == "mastered" {
						masteredOps++
					}
				}
				switch {
				case assessedOps == 0:
					skill.Level, skill.Status = "not_assessed", "not_assessed"
				case masteredOps == len(skill.Operations):
					skill.Level, skill.Status = "mastered", "assessed"
				case proficientOps == len(skill.Operations):
					skill.Level, skill.Status = "proficient", "assessed"
				default:
					skill.Level, skill.Status = "developing", "in_progress"
				}
			}
		}
	}
	return nil
}

type canonicalSkillEvidence struct {
	attempts         int
	correct          int
	last             time.Time
	operations       map[string]*canonicalOperationEvidence
	requiredEvidence map[string]bool
}
type canonicalOperationEvidence struct {
	attempts, correct int
	exercises, days   map[string]bool
}

// Keep this threshold logic aligned with httpapi.assessCanonicalLevel: both
// the Progress API and the AI context must describe the same canonical level.
func assessContextCanonicalLevel(attempts, correct, exerciseCount, activeDays int) string {
	if attempts >= 5 && correct >= 4 && float64(correct)/float64(attempts) >= 0.90 && exerciseCount >= 3 && activeDays >= 2 {
		return "mastered"
	}
	if attempts >= 3 && correct >= 2 && float64(correct)/float64(attempts) >= 0.80 && exerciseCount >= 2 {
		return "proficient"
	}
	if correct >= 2 && attempts > 0 && float64(correct)/float64(attempts) >= 0.50 {
		return "developing"
	}
	if attempts > 0 {
		return "introduced"
	}
	return "not_assessed"
}

func findContextTopic(topics []contextTopic, id string) int {
	for i := range topics {
		if topics[i].ID == id {
			return i
		}
	}
	return -1
}
func findContextSkill(skills []contextMappedSkill, id string) int {
	for i := range skills {
		if skills[i].ID == id {
			return i
		}
	}
	return -1
}
func hasContextOperation(operations []contextOperation, code string) bool {
	for _, operation := range operations {
		if operation.Code == code {
			return true
		}
	}
	return false
}
