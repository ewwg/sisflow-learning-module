package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"
)

// ProgressOverviewHandler builds the user's cross-product progress from the
// canonical activity telemetry. It deliberately does not use browser storage
// or Learning Runtime's per-course in-memory snapshot.
type ProgressOverviewHandler struct{ DB *sql.DB }

type progressEvent struct {
	SessionID string
	EventType string
	Payload   map[string]any
	CreatedAt time.Time
}

type progressCourse struct {
	CourseID         string `json:"course_id"`
	Opened           int    `json:"opened"`
	Completed        bool   `json:"completed"`
	StepsOpened      int    `json:"steps_opened"`
	StepsCompleted   int    `json:"steps_completed"`
	ExercisesOpened  int    `json:"exercises_opened"`
	Answers          int    `json:"answers"`
	CorrectAnswers   int    `json:"correct_answers"`
	IncorrectAnswers int    `json:"incorrect_answers"`
	Hints            int    `json:"hints"`
	Retries          int    `json:"retries"`
	ModulesOpened    int    `json:"modules_opened"`
	TopicsOpened     int    `json:"topics_opened"`
	LessonsOpened    int    `json:"lessons_opened"`
	MaterialsOpened  int    `json:"materials_opened"`
	LastActivityAt   string `json:"last_activity_at,omitempty"`
	unitOpened       map[string]bool
	unitCompleted    map[string]bool
	exerciseOpened   map[string]bool
}

type progressTopic struct {
	TopicID          string `json:"topic_id"`
	Title            string `json:"title,omitempty"`
	Opened           int    `json:"opened"`
	Completed        int    `json:"completed"`
	ExercisesOpened  int    `json:"exercises_opened"`
	ExercisesDone    int    `json:"exercises_completed"`
	Correct          int    `json:"correct"`
	Incorrect        int    `json:"incorrect"`
	LastActivityAt   string `json:"last_activity_at,omitempty"`
	exerciseOpened   map[string]bool
	exerciseFinished map[string]bool
}

type progressSkill struct {
	Skill     string `json:"skill"`
	Operation string `json:"operation"`
	Attempts  int    `json:"attempts"`
	Correct   int    `json:"correct"`
	Incorrect int    `json:"incorrect"`
	Accuracy  int    `json:"accuracy"`
}

func (h *ProgressOverviewHandler) Handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h == nil || h.DB == nil {
		http.Error(w, "progress database is not configured", http.StatusServiceUnavailable)
		return
	}
	userID := strings.TrimSpace(r.URL.Query().Get("user_id"))
	if userID == "" {
		userID = "local-user"
	}

	rows, err := h.DB.QueryContext(r.Context(), `
		SELECT te.session_id::text, te.event_type, COALESCE(te.payload, '{}'::jsonb), te.created_at
		FROM public.telemetry_events te
		JOIN public.sessions s ON s.id = te.session_id
		WHERE s.session_type = 'activity' AND s.user_id = $1
		ORDER BY te.created_at ASC
	`, userID)
	if err != nil {
		http.Error(w, "load progress events: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	events := make([]progressEvent, 0, 512)
	for rows.Next() {
		var event progressEvent
		var raw []byte
		if err := rows.Scan(&event.SessionID, &event.EventType, &raw, &event.CreatedAt); err != nil {
			http.Error(w, "scan progress event: "+err.Error(), http.StatusInternalServerError)
			return
		}
		event.Payload = map[string]any{}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &event.Payload)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, "read progress events: "+err.Error(), http.StatusInternalServerError)
		return
	}

	result := buildProgressOverview(userID, events)
	skillMap, skillErr := loadCanonicalSkillMap(h.DB, userID)
	if skillErr != nil {
		http.Error(w, "load skill progress: "+skillErr.Error(), http.StatusInternalServerError)
		return
	}
	result["skill_map"] = skillMap
	skillCatalog, catalogErr := loadCanonicalSkillCatalog(h.DB, skillMap)
	if catalogErr != nil {
		http.Error(w, "load canonical skill catalogue: "+catalogErr.Error(), http.StatusInternalServerError)
		return
	}
	result["skill_catalog"] = skillCatalog
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(result)
}

func buildProgressOverview(userID string, events []progressEvent) map[string]any {
	courses := map[string]*progressCourse{}
	startedCourses := map[string]bool{}
	topics := map[string]*progressTopic{}
	skills := map[string]*progressSkill{}
	pages := map[string]bool{}
	days := map[string]int{}
	sessions := map[string]bool{}
	var first, last time.Time

	var stepsOpened, stepsCompleted, learningExercisesOpened, practiceExercisesOpened, practiceExercisesCompleted int
	var answers, correct, incorrect, hints, retries int
	var attemptsStarted, attemptsCompleted, routeDecisions, mentoringMessages, skippedSteps int
	eventCounts := map[string]int{}
	var coursesStarted, coursesCompleted, topicsOpened, topicsCompleted int
	var modulesOpened, courseTopicsOpened, lessonsOpened, materialsOpened int
	for _, e := range events {
		eventCounts[e.EventType]++
		switch e.EventType {
		case "learning_attempt_started":
			attemptsStarted++
		case "learning_attempt_completed":
			attemptsCompleted++
		case "learning_route_decided":
			routeDecisions++
		case "learning_mentoring_generated":
			mentoringMessages++
		case "learning_skip_used":
			skippedSteps++
		}
		p := e.Payload
		if first.IsZero() || e.CreatedAt.Before(first) {
			first = e.CreatedAt
		}
		if last.IsZero() || e.CreatedAt.After(last) {
			last = e.CreatedAt
		}
		day := e.CreatedAt.UTC().Format("2006-01-02")
		days[day]++
		if v := stringValue(p, "page"); v != "" {
			pages[v] = true
		}
		if e.SessionID != "" {
			sessions[e.SessionID] = true
		}

		courseID := firstString(p, "course_id", "courseId")
		if courseID != "" {
			c := courses[courseID]
			if c == nil {
				c = &progressCourse{CourseID: courseID, unitOpened: map[string]bool{}, unitCompleted: map[string]bool{}, exerciseOpened: map[string]bool{}}
				courses[courseID] = c
			}
			c.LastActivityAt = e.CreatedAt.Format(time.RFC3339)
			switch e.EventType {
			case "course_opened":
				c.Opened++
				startedCourses[courseID] = true
			case "course_completed":
				if !c.Completed {
					c.Completed = true
					coursesCompleted++
				}
			case "learning_step_opened":
				stepsOpened++
				if id := stringValue(p, "unit_id"); id != "" {
					c.unitOpened[id] = true
				}
			case "learning_step_completed":
				stepsCompleted++
				if id := stringValue(p, "unit_id"); id != "" {
					c.unitCompleted[id] = true
				}
			case "module_opened":
				c.ModulesOpened++
				modulesOpened++
			case "topic_opened":
				c.TopicsOpened++
				courseTopicsOpened++
			case "lesson_opened":
				c.LessonsOpened++
				lessonsOpened++
			case "learning_material_opened":
				c.MaterialsOpened++
				materialsOpened++
			case "learning_exercise_opened":
				learningExercisesOpened++
				id := firstString(p, "exerciseId", "exercise_id", "unit_id")
				if id != "" {
					c.exerciseOpened[id] = true
				}
			case "learning_answer_evaluated":
				answers++
				c.Answers++
				if boolValue(p, "correct") {
					correct++
					c.CorrectAnswers++
				} else {
					incorrect++
					c.IncorrectAnswers++
				}
				addSkill(skills, p)
			case "learning_hint_requested":
				hints++
				c.Hints++
			case "learning_retry_used":
				retries++
				c.Retries++
			}
		}

		topicID := stringValue(p, "topic_id")
		if topicID != "" {
			t := topics[topicID]
			if t == nil {
				t = &progressTopic{TopicID: topicID, exerciseOpened: map[string]bool{}, exerciseFinished: map[string]bool{}}
				topics[topicID] = t
			}
			if title := stringValue(p, "topic_title"); title != "" {
				t.Title = title
			}
			t.LastActivityAt = e.CreatedAt.Format(time.RFC3339)
			switch e.EventType {
			case "practice_topic_opened":
				t.Opened++
				topicsOpened++
			case "practice_topic_completed":
				t.Completed++
				topicsCompleted++
			case "practice_exercise_opened":
				exercisesID := firstString(p, "exercise_id", "exerciseId")
				if exercisesID != "" {
					t.exerciseOpened[exercisesID] = true
				}
			case "practice_exercise_completed":
				id := firstString(p, "exercise_id", "exerciseId")
				if id != "" {
					t.exerciseFinished[id] = true
				}
				if passed, ok := p["passed"].(bool); ok {
					if passed {
						t.Correct++
					} else {
						t.Incorrect++
					}
				}
			}
		}
		if e.EventType == "practice_exercise_opened" {
			practiceExercisesOpened++
		}
		if e.EventType == "practice_exercise_completed" {
			practiceExercisesCompleted++
		}
	}

	courseList := make([]progressCourse, 0, len(courses))
	for _, c := range courses {
		c.StepsOpened = len(c.unitOpened)
		c.StepsCompleted = len(c.unitCompleted)
		c.ExercisesOpened = len(c.exerciseOpened)
		courseList = append(courseList, *c)
	}
	sort.Slice(courseList, func(i, j int) bool { return courseList[i].LastActivityAt > courseList[j].LastActivityAt })
	topicList := make([]progressTopic, 0, len(topics))
	for _, t := range topics {
		t.ExercisesOpened = len(t.exerciseOpened)
		t.ExercisesDone = len(t.exerciseFinished)
		topicList = append(topicList, *t)
	}
	sort.Slice(topicList, func(i, j int) bool { return topicList[i].LastActivityAt > topicList[j].LastActivityAt })
	skillList := make([]progressSkill, 0, len(skills))
	for _, s := range skills {
		if s.Attempts > 0 {
			s.Accuracy = s.Correct * 100 / s.Attempts
		}
		skillList = append(skillList, *s)
	}
	sort.Slice(skillList, func(i, j int) bool {
		if skillList[i].Skill == skillList[j].Skill {
			return skillList[i].Operation < skillList[j].Operation
		}
		return skillList[i].Skill < skillList[j].Skill
	})

	coursesStarted = len(startedCourses)
	activeDays := len(days)
	return map[string]any{
		"user_id": userID,
		"summary": map[string]any{
			"sessions": len(sessions), "active_days": activeDays, "total_events": len(events), "pages_visited": len(pages),
			"courses_started": coursesStarted, "courses_completed": coursesCompleted,
			"topics_opened": topicsOpened, "topics_completed": topicsCompleted,
			"steps_opened": stepsOpened, "steps_completed": stepsCompleted,
			"modules_opened": modulesOpened, "course_topics_opened": courseTopicsOpened,
			"lessons_opened": lessonsOpened, "materials_opened": materialsOpened,
			"learning_exercises_opened": learningExercisesOpened,
			"practice_exercises_opened": practiceExercisesOpened, "practice_exercises_completed": practiceExercisesCompleted,
			"answers": answers, "correct_answers": correct, "incorrect_answers": incorrect,
			"accuracy": percentage(correct, answers), "hints": hints, "retries": retries,
			"attempts_started": attemptsStarted, "attempts_completed": attemptsCompleted,
			"route_decisions": routeDecisions, "mentoring_messages": mentoringMessages, "skipped_steps": skippedSteps,
			"first_activity_at": timeString(first), "last_activity_at": timeString(last),
		},
		"courses": courseList, "practice_topics": topicList, "skills": skillList, "event_counts": eventCounts,
	}
}

func addSkill(skills map[string]*progressSkill, p map[string]any) {
	skill, operation := stringValue(p, "skill"), stringValue(p, "operation")
	if skill == "" && operation == "" {
		return
	}
	key := skill + "\x00" + operation
	s := skills[key]
	if s == nil {
		s = &progressSkill{Skill: skill, Operation: operation}
		skills[key] = s
	}
	s.Attempts++
	if boolValue(p, "correct") {
		s.Correct++
	} else {
		s.Incorrect++
	}
}
func stringValue(p map[string]any, key string) string {
	v, _ := p[key].(string)
	return strings.TrimSpace(v)
}
func firstString(p map[string]any, keys ...string) string {
	for _, k := range keys {
		if v := stringValue(p, k); v != "" {
			return v
		}
	}
	return ""
}
func boolValue(p map[string]any, key string) bool { v, _ := p[key].(bool); return v }
func percentage(a, b int) int {
	if b == 0 {
		return 0
	}
	return a * 100 / b
}
func timeString(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
