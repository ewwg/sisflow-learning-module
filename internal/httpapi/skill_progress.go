package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

type canonicalOperation struct {
	ID            string `json:"operation_id"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	Attempts      int    `json:"attempts"`
	Correct       int    `json:"correct"`
	Accuracy      int    `json:"accuracy"`
	ExerciseCount int    `json:"exercise_count"`
	ActiveDays    int    `json:"active_days"`
	Level         string `json:"level"`
}

type canonicalSkill struct {
	ID           string               `json:"skill_id"`
	Code         string               `json:"skill_code"`
	Name         string               `json:"name"`
	Description  string               `json:"description,omitempty"`
	Evidence     []string             `json:"required_evidence,omitempty"`
	Level        string               `json:"level"`
	Status       string               `json:"status"`
	Attempts     int                  `json:"attempts"`
	Correct      int                  `json:"correct"`
	Accuracy     int                  `json:"accuracy"`
	Operations   []canonicalOperation `json:"operations"`
	LastAssessed string               `json:"last_assessed_at,omitempty"`
}

type canonicalTopic struct {
	ModuleID    string           `json:"module_id"`
	ModuleTitle string           `json:"module_title,omitempty"`
	TopicID     string           `json:"topic_id"`
	Code        string           `json:"topic_code"`
	Title       string           `json:"topic_title"`
	Skills      []canonicalSkill `json:"skills"`
}

type skillEvidence struct {
	attempts         int
	correct          int
	exercises        map[string]bool
	days             map[string]bool
	last             time.Time
	operations       map[string]*operationEvidence
	requiredEvidence map[string]bool
}
type operationEvidence struct {
	attempts  int
	correct   int
	exercises map[string]bool
	days      map[string]bool
}

// loadCanonicalSkillMap reads the curriculum map from the existing relational
// model. It deliberately does not maintain a second/static skill catalogue.
func loadCanonicalSkillMap(db *sql.DB, userID string) ([]canonicalTopic, error) {
	catalogRows, err := db.Query(`
		SELECT mt.module_id::text,
		       COALESCE(to_jsonb(m)->>'title',to_jsonb(m)->>'name',to_jsonb(m)->>'code',''),
		       mt.id::text, mt.code, mt.title,
		       sk.id::text, sk.code, sk.name, COALESCE(sk.description,''),
		       op.id::text, op.code, op.name
		FROM public.module_skill_operations mso
		JOIN public.module_topics mt ON mt.id = mso.topic_id
		JOIN public.modules m ON m.id = mt.module_id
		JOIN public.skills sk ON sk.id = mso.skill_id
		JOIN public.operations op ON op.id = mso.operation_id
		ORDER BY mt.module_id, mt.sort_order, mt.id, sk.id, mso.sort_order, op.id`)
	if err != nil {
		return nil, fmt.Errorf("load curriculum skill map: %w", err)
	}
	defer catalogRows.Close()

	type topicBuild struct {
		topic      canonicalTopic
		skills     map[string]*canonicalSkill
		operations map[string]map[string]bool
	}
	topics := map[string]*topicBuild{}
	for catalogRows.Next() {
		var moduleID, moduleTitle, topicID, topicCode, topicTitle, skillID, skillCode, skillName, description, opID, opCode, opName string
		if err := catalogRows.Scan(&moduleID, &moduleTitle, &topicID, &topicCode, &topicTitle, &skillID, &skillCode, &skillName, &description, &opID, &opCode, &opName); err != nil {
			return nil, err
		}
		t := topics[topicID]
		if t == nil {
			t = &topicBuild{topic: canonicalTopic{ModuleID: moduleID, ModuleTitle: moduleTitle, TopicID: topicID, Code: topicCode, Title: topicTitle, Skills: []canonicalSkill{}}, skills: map[string]*canonicalSkill{}, operations: map[string]map[string]bool{}}
			topics[topicID] = t
		}
		s := t.skills[skillID]
		if s == nil {
			s = &canonicalSkill{ID: skillID, Code: skillCode, Name: skillName, Description: description, Level: "not_assessed", Status: "not_assessed", Operations: []canonicalOperation{}}
			t.skills[skillID] = s
			t.operations[skillID] = map[string]bool{}
		}
		if !t.operations[skillID][opCode] {
			s.Operations = append(s.Operations, canonicalOperation{ID: opID, Code: opCode, Name: opName, Level: "not_assessed"})
			t.operations[skillID][opCode] = true
		}
	}
	if err := catalogRows.Err(); err != nil {
		return nil, err
	}

	evidenceRows, err := db.Query(`
		SELECT ssr.section_id, ssr.skill_id, ssr.total_attempts, ssr.total_correct,
		       ssr.operations, ssr.evidence, ssr.assessed_at
		FROM public.session_skill_results ssr
		JOIN public.sessions s ON s.id = ssr.session_id
		WHERE s.user_id = $1
		ORDER BY ssr.assessed_at`, userID)
	if err != nil {
		return nil, fmt.Errorf("load session skill evidence: %w", err)
	}
	defer evidenceRows.Close()
	evidence := map[string]*skillEvidence{}
	for evidenceRows.Next() {
		var sectionID, skillID string
		var attempts, correct int
		var opsRaw, evidenceRaw []byte
		var assessedAt time.Time
		if err := evidenceRows.Scan(&sectionID, &skillID, &attempts, &correct, &opsRaw, &evidenceRaw, &assessedAt); err != nil {
			return nil, err
		}
		key := skillID
		a := evidence[key]
		if a == nil {
			a = &skillEvidence{exercises: map[string]bool{}, days: map[string]bool{}, operations: map[string]*operationEvidence{}, requiredEvidence: map[string]bool{}}
			evidence[key] = a
		}
		a.attempts += attempts
		a.correct += correct
		if assessedAt.After(a.last) {
			a.last = assessedAt
		}
		var ev struct {
			ExerciseIDs      []string `json:"exercise_ids"`
			ActiveDates      []string `json:"active_dates"`
			RequiredEvidence []string `json:"required_evidence"`
		}
		_ = json.Unmarshal(evidenceRaw, &ev)
		for _, id := range ev.ExerciseIDs {
			if id != "" {
				a.exercises[id] = true
			}
		}
		for _, day := range ev.ActiveDates {
			if day != "" {
				a.days[day] = true
			}
		}
		for _, criterion := range ev.RequiredEvidence {
			if criterion != "" {
				a.requiredEvidence[criterion] = true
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
		_ = json.Unmarshal(opsRaw, &ops)
		for _, op := range ops {
			oe := a.operations[op.Code]
			if oe == nil {
				oe = &operationEvidence{exercises: map[string]bool{}, days: map[string]bool{}}
				a.operations[op.Code] = oe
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
			// Compatibility with earlier result rows that stored only counts.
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
	if err := evidenceRows.Err(); err != nil {
		return nil, err
	}

	out := make([]canonicalTopic, 0, len(topics))
	for _, t := range topics {
		for skillID, s := range t.skills {
			key := skillID
			a := evidence[key]
			if a != nil {
				s.Evidence = make([]string, 0, len(a.requiredEvidence))
				for criterion := range a.requiredEvidence {
					s.Evidence = append(s.Evidence, criterion)
				}
				sort.Strings(s.Evidence)
				s.Attempts = a.attempts
				s.Correct = a.correct
				s.Accuracy = percentage(a.correct, a.attempts)
				s.LastAssessed = timeString(a.last)
				assessedOps, proficientOps, masteredOps := 0, 0, 0
				for i := range s.Operations {
					op := &s.Operations[i]
					oe := a.operations[op.Code]
					if oe == nil {
						continue
					}
					op.Attempts = oe.attempts
					op.Correct = oe.correct
					op.Accuracy = percentage(oe.correct, oe.attempts)
					op.ExerciseCount = len(oe.exercises)
					op.ActiveDays = len(oe.days)
					op.Level = assessCanonicalLevel(op.Attempts, op.Correct, op.ExerciseCount, op.ActiveDays)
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
					s.Level = "not_assessed"
					s.Status = "not_assessed"
				case masteredOps == len(s.Operations):
					s.Level = "mastered"
					s.Status = "assessed"
				case proficientOps == len(s.Operations):
					s.Level = "proficient"
					s.Status = "assessed"
				default:
					s.Level = "developing"
					s.Status = "in_progress"
				}
			}
			sort.Slice(s.Operations, func(i, j int) bool { return s.Operations[i].ID < s.Operations[j].ID })
			t.topic.Skills = append(t.topic.Skills, *s)
		}
		sort.Slice(t.topic.Skills, func(i, j int) bool { return t.topic.Skills[i].ID < t.topic.Skills[j].ID })
		out = append(out, t.topic)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ModuleID != out[j].ModuleID {
			return out[i].ModuleID < out[j].ModuleID
		}
		return out[i].TopicID < out[j].TopicID
	})
	return out, nil
}

// loadCanonicalSkillCatalog returns the complete platform Skill registry.
// Curriculum mappings enrich catalog entries with operational progress, but
// an absent mapping is not treated as an absent Skill.
func loadCanonicalSkillCatalog(db *sql.DB, topicMap []canonicalTopic) ([]canonicalSkill, error) {
	progressByID := make(map[string]canonicalSkill)
	operationsByID := make(map[string]map[string]canonicalOperation)
	for _, topic := range topicMap {
		for _, skill := range topic.Skills {
			entry, exists := progressByID[skill.ID]
			if !exists {
				entry = skill
				entry.Operations = []canonicalOperation{}
				progressByID[skill.ID] = entry
				operationsByID[skill.ID] = map[string]canonicalOperation{}
			}
			for _, operation := range skill.Operations {
				if _, exists := operationsByID[skill.ID][operation.Code]; !exists {
					operationsByID[skill.ID][operation.Code] = operation
				}
			}
		}
	}

	rows, err := db.Query(`
		SELECT sk.id::text, sk.code, sk.name, COALESCE(sk.description, '')
		FROM public.skills sk
		ORDER BY sk.name, sk.id`)
	if err != nil {
		return nil, fmt.Errorf("query canonical Skill registry: %w", err)
	}
	defer rows.Close()

	catalog := make([]canonicalSkill, 0)
	for rows.Next() {
		var id, code, name, description string
		if err := rows.Scan(&id, &code, &name, &description); err != nil {
			return nil, fmt.Errorf("scan canonical Skill: %w", err)
		}
		entry, mapped := progressByID[id]
		if !mapped {
			entry = canonicalSkill{
				ID: id, Code: code, Name: name, Description: description,
				Level: "not_assessed", Status: "not_assessed",
				Operations: []canonicalOperation{},
			}
		} else {
			entry.Code, entry.Name, entry.Description = code, name, description
			for _, operation := range operationsByID[id] {
				entry.Operations = append(entry.Operations, operation)
			}
			sort.Slice(entry.Operations, func(i, j int) bool {
				if entry.Operations[i].Name != entry.Operations[j].Name {
					return entry.Operations[i].Name < entry.Operations[j].Name
				}
				return entry.Operations[i].ID < entry.Operations[j].ID
			})
		}
		catalog = append(catalog, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate canonical Skill registry: %w", err)
	}
	return catalog, nil
}

func assessCanonicalLevel(attempts, correct, exerciseCount, activeDays int) string {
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
