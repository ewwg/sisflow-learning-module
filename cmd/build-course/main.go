package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/config"
	"github.com/sisflow/learning-module/internal/photorepo"
)

type PlanLesson struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Explanation string    `json:"explanation,omitempty"`
	Examples    []string  `json:"examples,omitempty"`
	Photo       string    `json:"photo,omitempty"`
	Check       PlanCheck `json:"check,omitempty"`

	Activities []PlanActivity `json:"activities,omitempty"`
}
type PlanOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Image string `json:"image,omitempty"`
}
type PlanActivity struct {
	ID           string    `json:"id"`
	Operation    string    `json:"operation"`
	Title        string    `json:"title"`
	Explanation  string    `json:"explanation"`
	Examples     []string  `json:"examples,omitempty"`
	Photo        string    `json:"photo"`
	Check        PlanCheck `json:"check"`
	ExerciseType string    `json:"exercise_type"`
}

// ─── Спецификация курса ───────────────────────────────────

// type Spec struct {
// 	Course  CourseMeta   `json:"course"`
// 	Lessons []LessonSpec `json:"lessons"`
// }

type CourseMeta struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Title   string `json:"title"`
}

//////////added /////////////////

type Spec struct {
	Course       CourseMeta      `json:"course"`
	Lessons      []LessonSpec    `json:"lessons,omitempty"`
	Steps        []StepSpec      `json:"steps,omitempty"`
	LearningPlan *LearningPlan   `json:"learning_plan,omitempty"`
	PhotoSlots   map[string]Slot `json:"photo_slots,omitempty"`
}

// /////////////////////////
type LearningPlan struct {
	Goal         string       `json:"goal"`
	Introduction string       `json:"introduction"`
	Lessons      []PlanLesson `json:"lessons"`
}

type PlanCheck struct {
	Question        string       `json:"question"`
	Options         []PlanOption `json:"options,omitempty"`
	CorrectOption   string       `json:"correct_option,omitempty"`
	AcceptedAnswers []string     `json:"accepted_answers,omitempty"`
	Explanation     string       `json:"explanation,omitempty"`
}

// type StepSpec struct {
// 	ID       string         `json:"id"`
// 	Type     string         `json:"type"`
// 	Title    string         `json:"title,omitempty"`
// 	Screen   string         `json:"screen"`
// 	Content  map[string]any `json:"content"`
// 	Exercise *ExerciseSpec  `json:"exercise,omitempty"`
// 	Next     *string        `json:"next"`
// 	OnCorrect *string       `json:"on_correct,omitempty"`
// 	OnWrong   *string       `json:"on_wrong,omitempty"`
// 	Behavior  map[string]any `json:"behavior,omitempty"`
// }

type ExerciseSpec struct {
	ID              string            `json:"id"`
	Version         string            `json:"version"`
	Type            string            `json:"type"`
	Operation       string            `json:"operation"`
	CorrectAnswer   string            `json:"correctAnswer,omitempty"`
	CorrectAnswers  []string          `json:"correctAnswers,omitempty"`
	CorrectMatches  map[string]string `json:"correctMatches,omitempty"`
	AcceptedAnswers []string          `json:"acceptedAnswers,omitempty"`
	CaseSensitive   bool              `json:"caseSensitive,omitempty"`
	Mode            string            `json:"mode,omitempty"`
	SuccessMessage  string            `json:"successMessage,omitempty"`
}

////////////////////////

type LessonSpec struct {
	ID         string      `json:"id"`
	Prefix     string      `json:"prefix"`
	Title      string      `json:"title"`
	Concept    string      `json:"concept"`
	IntroTitle string      `json:"intro_title"`
	IntroText  string      `json:"intro_text"`
	QuizTitle  string      `json:"quiz_title"`
	QuizPrompt string      `json:"quiz_prompt"`
	Values     []ValueSpec `json:"values"`
}

///

type StepSpec struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Title     string         `json:"title,omitempty"`
	Screen    string         `json:"screen"`
	Content   map[string]any `json:"content"`
	Exercise  *Exercise      `json:"exercise,omitempty"`
	Next      *string        `json:"next"`
	OnCorrect *string        `json:"on_correct,omitempty"`
	OnWrong   *string        `json:"on_wrong,omitempty"`
	Behavior  map[string]any `json:"behavior,omitempty"`
}

///

type ValueSpec struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Markdown string `json:"markdown"`
	Hint     string `json:"hint,omitempty"`
}

// ─── Шаблон (course-template.json) ────────────────────────

type Template struct {
	Screens map[string]json.RawMessage `json:"screens"`
}

// ─── Выходной bundle ──────────────────────────────────────

type Bundle struct {
	Course     Course                     `json:"course"`
	Screens    map[string]json.RawMessage `json:"screens"`
	Contents   map[string]Content         `json:"contents"`
	Exercises  map[string]Exercise        `json:"exercises"`
	PhotoSlots map[string]Slot            `json:"photo_slots"`
}

type Course struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Title   string `json:"title"`
	Entry   string `json:"entry"`
	Units   []Unit `json:"units"`
}

type Content struct {
	ID      string         `json:"id"`
	Version string         `json:"version"`
	Data    map[string]any `json:"data"`
}

type Exercise struct {
	ID              string            `json:"id"`
	Version         string            `json:"version"`
	Type            string            `json:"type"`
	Operation       string            `json:"operation"`
	CorrectAnswer   string            `json:"correctAnswer,omitempty"`
	CorrectAnswers  []string          `json:"correctAnswers,omitempty"`
	CorrectMatches  map[string]string `json:"correctMatches,omitempty"`
	AcceptedAnswers []string          `json:"acceptedAnswers,omitempty"`
	CaseSensitive   bool              `json:"caseSensitive,omitempty"`
	Mode            string            `json:"mode,omitempty"`
	SuccessMessage  string            `json:"successMessage,omitempty"`
}

type Slot struct {
	Role    string `json:"role"`
	Code    string `json:"code"`
	ScoreBy string `json:"score_by,omitempty"`
}
type Unit struct {
	ID       string  `json:"id"`
	Type     string  `json:"type"`
	Title    string  `json:"title,omitempty"`
	Screen   string  `json:"screen"`
	Content  string  `json:"content"`
	Exercise *string `json:"exercise,omitempty"`
	Next     *string `json:"next"`
	////////////////
	OnCorrect *string        `json:"onCorrect,omitempty"`
	OnWrong   *string        `json:"onWrong,omitempty"`
	Behavior  map[string]any `json:"behavior,omitempty"`
}

// ─── concept-index ────────────────────────────────────────

type ConceptIndex struct {
	Concepts map[string]map[string][]string `json:"concepts"`
}

func stringPtr(s string) *string {
	return &s
}

// ─── main ─────────────────────────────────────────────────
func main() {
	var (
		specPath = flag.String("spec", "", "course spec JSON (обязательно)")

		templatePath = flag.String("template", "learning/templates/course-template.json", "course template JSON")

		outPath = flag.String("out", "", "output default.json (по умолчанию learning/courses/<id>/config/default.json)")
	)
	flag.Parse()

	if *specPath == "" {
		log.Fatal("--spec обязателен")
	}

	// 1. Спецификация
	spec, err := loadSpec(*specPath)
	if err != nil {
		log.Fatalf("spec: %v", err)
	}
	log.Printf("курс: %s (%s)", spec.Course.Title, spec.Course.ID)

	// 2. Шаблон — экраны
	tpl, err := loadTemplate(*templatePath)
	if err != nil {
		log.Fatalf("template: %v", err)
	}
	log.Printf("template: %s, экранов: %d", *templatePath, len(tpl.Screens))
	if len(tpl.Screens) == 0 {
		log.Fatal("в шаблоне нет screens")
	}

	// 3. Подключение к фото-БД нужно только для legacy lessons,
	// где изображения выбираются по тегам. learning_plan и steps
	// задают ссылки на фото непосредственно и собираются без БД.
	var repo *photorepo.Repo
	if spec.LearningPlan == nil && len(spec.Steps) == 0 && len(spec.Lessons) > 0 {
		cfg, err := config.Load()
		if err != nil {
			log.Fatalf("config: %v", err)
		}
		if cfg.DatabaseURL == "" {
			log.Fatal("DATABASE_URL не задан")
		}
		db, err := sql.Open("postgres", cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("open db: %v", err)
		}
		defer db.Close()
		if err := db.Ping(); err != nil {
			log.Fatalf("ping db: %v", err)
		}
		repo = photorepo.New(db, cfg.ExtractedDir, "/media/")
		log.Printf("db: подключено")
	}

	// 4. Сборка
	p := newPicker(repo)
	bundle := buildBundle(spec, tpl, p)

	if bundle == nil {
		log.Fatal("сборка курса завершилась ошибкой")
	}

	// 5. Куда писать
	out := *outPath
	if out == "" {
		out = fmt.Sprintf("learning/courses/%s/config/default.json", spec.Course.ID)
	}
	data, _ := json.MarshalIndent(bundle, "", "  ")
	os.MkdirAll(filepath.Dir(out), 0755)
	if err := os.WriteFile(out, data, 0644); err != nil {
		log.Fatalf("write: %v", err)
	}
	log.Printf("OK: %s (%d байт, %d юнитов)",
		out, len(data), len(bundle.Course.Units))
}

// ─── загрузка ─────────────────────────────────────────────

func loadSpec(path string) (*Spec, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Spec
	return &s, json.Unmarshal(b, &s)
}

func loadTemplate(path string) (*Template, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var t Template
	return &t, json.Unmarshal(b, &t)
}

// ─── picker ───────────────────────────────────────────────
// concept → префикс тега в БД.
// Синхронизирован с internal/httpapi/glossary.go.
var conceptToTagPrefix = map[string]string{
	"type":                      "type",
	"garment_category":          "main_cat",
	"construction_neckline":     "neckline",
	"construction_sleeves":      "sleeves",
	"construction_waist_design": "waist_design",
	"construction_hem":          "hem",
	"construction_collar":       "collar",
	"material":                  "material",
	"silhouette_shape":          "shape",
	"silhouette_emphasis":       "silhouette",
	"fit":                       "fit",
	"color_temperature":         "color_temp",
	"color_depth":               "color_depth",
	"color_saturation":          "color_sat",
	"smoothness":                "smoothness",
	"sheen":                     "finish",
	"transparency":              "transparency",
}

type picker struct {
	repo *photorepo.Repo
	used map[string]bool
}

func newPicker(repo *photorepo.Repo) *picker {
	return &picker{
		repo: repo,
		used: map[string]bool{},
	}
}

func (p *picker) pick(concept, value string, n int) []string {
	prefix := conceptToTagPrefix[concept]
	if prefix == "" {
		log.Printf("  pick: unknown concept %q", concept)
		return nil
	}
	tag := prefix + ":" + value

	// Запрашиваем больше, чтобы отфильтровать использованные.
	urls, err := p.repo.ByTag(tag, n*3)
	if err != nil {
		log.Printf("  pick %s: %v", tag, err)
		return nil
	}

	var codes []string
	for _, url := range urls {
		// URL вида /media/.../001.jpg → code=001
		base := path.Base(url)
		code := strings.TrimSuffix(base, path.Ext(base))
		if p.used[code] {
			continue
		}
		codes = append(codes, code)
		if len(codes) >= n {
			break
		}
	}

	for _, c := range codes {
		p.used[c] = true
	}
	return codes
}

// ─── сборка ───────────────────────────────────────────────

func buildBundle(spec *Spec, tpl *Template, p *picker) *Bundle {
	b := &Bundle{
		Course: Course{
			ID:      spec.Course.ID,
			Version: spec.Course.Version,
			Title:   spec.Course.Title,
		},
		Screens:    tpl.Screens,
		Contents:   map[string]Content{},
		Exercises:  map[string]Exercise{},
		PhotoSlots: map[string]Slot{},
	}
	if spec.LearningPlan != nil {
		if len(spec.Steps) > 0 {
			log.Printf("ERROR: use either learning_plan or steps, not both")
			return nil
		}

		generatedSteps, generatedSlots, err := compileLearningPlan(spec.LearningPlan)
		if err != nil {
			log.Printf("ERROR: compile learning plan: %v", err)
			return nil
		}

		compiledSpec := *spec
		compiledSpec.Steps = generatedSteps

		// объединяем слоты: пользовательские + сгенерированные
		if compiledSpec.PhotoSlots == nil {
			compiledSpec.PhotoSlots = map[string]Slot{}
		}
		for k, v := range generatedSlots {
			if _, exists := compiledSpec.PhotoSlots[k]; !exists {
				compiledSpec.PhotoSlots[k] = v
			}
		}
		spec = &compiledSpec
	}
	if len(spec.Steps) > 0 {
		bundle, err := buildScenario(spec, tpl)
		if err != nil {
			log.Printf("build scenario: %v", err)
			return nil
		}
		return &bundle
	}

	for li, lesson := range spec.Lessons {
		isLast := li == len(spec.Lessons)-1
		units := buildLesson(b, lesson, isLast, p)
		b.Course.Units = append(b.Course.Units, units...)
	}

	for i := range b.Course.Units {
		if i+1 < len(b.Course.Units) {
			next := b.Course.Units[i+1].ID
			b.Course.Units[i].Next = &next
		} else {
			b.Course.Units[i].Next = nil
		}
	}

	if len(b.Course.Units) > 0 {
		b.Course.Entry = b.Course.Units[0].ID
	}
	return b
}
func buildLesson(b *Bundle, lesson LessonSpec, isLast bool, p *picker) []Unit {
	var units []Unit
	step := 0
	nextID := func() string {
		step++
		return fmt.Sprintf("%s-%02d", lesson.Prefix, step)
	}

	// 1. welcome
	welcomeID := "c-" + lesson.Prefix + "-welcome"
	b.Contents[welcomeID] = Content{
		ID: welcomeID, Version: "1.0",
		Data: map[string]any{
			"title": map[string]any{"text": lesson.IntroTitle},
			"body":  map[string]any{"markdown": lesson.IntroText},
			"next":  map[string]any{"label": "Начать", "action": "next"},
		},
	}
	units = append(units, Unit{
		ID: nextID(), Type: "welcome",
		Title:  lesson.IntroTitle,
		Screen: "scr-welcome", Content: welcomeID,
	})

	// 2. topic + quiz
	valid := 0
	for _, v := range lesson.Values {
		photos := p.pick(lesson.Concept, v.Key, 2)
		if len(photos) < 2 {
			log.Printf("  SKIP %s/%s: %d фото", lesson.ID, v.Key, len(photos))
			continue
		}

		slotName := fmt.Sprintf("s-%s-%s", lesson.Prefix, v.Key)
		b.PhotoSlots[slotName] = Slot{Role: "lesson", Code: photos[0], ScoreBy: "person"}

		topicID := fmt.Sprintf("c-%s-%s-topic", lesson.Prefix, v.Key)
		b.Contents[topicID] = Content{
			ID: topicID, Version: "1.0",
			Data: map[string]any{
				"title": map[string]any{"text": v.Label},
				"photo": map[string]any{"src": "@" + slotName, "alt": v.Label},
				"body":  map[string]any{"markdown": v.Markdown},
				"hint":  v.Hint,
				"back":  map[string]any{"label": "Назад", "action": "previous"},
				"next":  map[string]any{"label": "Проверим", "action": "next"},
			},
		}
		units = append(units, Unit{
			ID: nextID(), Type: "topic",
			Title:  v.Label,
			Screen: "scr-topic", Content: topicID,
		})

		quizSlot := slotName + "-quiz"
		b.PhotoSlots[quizSlot] = Slot{Role: "lesson", Code: photos[1], ScoreBy: "person"}

		var options []map[string]any
		correctID := ""
		for i, opt := range lesson.Values {
			id := string(rune('a' + i))
			options = append(options, map[string]any{"id": id, "label": opt.Label})
			if opt.Key == v.Key {
				correctID = id
			}
		}
		quizID := fmt.Sprintf("c-%s-%s-quiz", lesson.Prefix, v.Key)
		b.Contents[quizID] = Content{
			ID: quizID, Version: "1.0",
			Data: map[string]any{
				"title":   map[string]any{"text": lesson.QuizTitle},
				"photo":   map[string]any{"src": "@" + quizSlot, "alt": ""},
				"prompt":  lesson.QuizPrompt,
				"options": options,
				"hint":    v.Hint,
				"next":    map[string]any{"label": "Дальше", "action": "next"},
			},
		}

		exID := fmt.Sprintf("ex-%s-%s", lesson.Prefix, v.Key)
		b.Exercises[exID] = Exercise{
			ID: exID, Version: "1.0", Type: "single_choice",
			Operation: "identify", CorrectAnswer: correctID,
		}
		exRef := exID
		units = append(units, Unit{
			ID: nextID(), Type: "exercise",
			Title:  lesson.QuizTitle + ": " + v.Label,
			Screen: "scr-exercise", Content: quizID,
			Exercise: &exRef,
		})
		valid++
	}

	// 3. summary
	summaryID := "c-" + lesson.Prefix + "-summary"
	doneAction := "next"
	doneLabel := "Следующий урок"
	if isLast {
		doneAction = "finish_screen"
		doneLabel = "Завершить"
	}
	b.Contents[summaryID] = Content{
		ID: summaryID, Version: "1.0",
		Data: map[string]any{
			"title": map[string]any{"text": lesson.Title + " — итог"},
			"body":  map[string]any{"markdown": fmt.Sprintf("Разобрали %d формы. Продолжаем.", valid)},
			"done":  map[string]any{"label": doneLabel, "action": doneAction},
		},
	}
	units = append(units, Unit{
		ID: nextID(), Type: "summary",
		Title:  lesson.Title + " — итог",
		Screen: "scr-summary", Content: summaryID,
	})

	return units
}
func buildScenario(spec *Spec, tpl *Template) (Bundle, error) {
	if spec == nil {
		return Bundle{}, fmt.Errorf("scenario: spec is nil")
	}
	if tpl == nil {
		return Bundle{}, fmt.Errorf("scenario: template is nil")
	}
	if len(spec.Steps) == 0 {
		return Bundle{}, fmt.Errorf("scenario has no steps")
	}

	bundle := Bundle{
		Course: Course{
			ID:      spec.Course.ID,
			Version: spec.Course.Version,
			Title:   spec.Course.Title,
			Entry:   spec.Steps[0].ID,
			Units:   make([]Unit, 0, len(spec.Steps)),
		},
		Screens:    tpl.Screens,
		Contents:   make(map[string]Content),
		Exercises:  make(map[string]Exercise),
		PhotoSlots: make(map[string]Slot),
	}

	// Прокинуть слоты из спеки.
	for k, v := range spec.PhotoSlots {
		bundle.PhotoSlots[k] = v
	}

	validUnitTypes := map[string]bool{
		"welcome":  true,
		"topic":    true,
		"exercise": true,
		"summary":  true,
	}

	validExerciseTypes := map[string]bool{
		"single_choice": true,
		"multi_choice":  true,
		"true_false":    true,
		"text_input":    true,
		"ordering":      true,
		"matching":      true,
		"image_choice":  true,
		"image_hotspot": true,
	}

	knownSteps := make(map[string]bool, len(spec.Steps))
	knownExercises := make(map[string]bool)

	// Первый проход: проверяем идентификаторы.
	for _, step := range spec.Steps {
		if strings.TrimSpace(step.ID) == "" {
			return Bundle{}, fmt.Errorf("scenario: step id is empty")
		}
		if knownSteps[step.ID] {
			return Bundle{}, fmt.Errorf(
				"scenario: duplicate step id %q", step.ID,
			)
		}
		knownSteps[step.ID] = true
	}

	// Второй проход: создаём содержимое и юниты.
	for _, step := range spec.Steps {
		if !validUnitTypes[step.Type] {
			return Bundle{}, fmt.Errorf(
				"step %q: unsupported unit type %q",
				step.ID, step.Type,
			)
		}

		if _, ok := tpl.Screens[step.Screen]; !ok {
			return Bundle{}, fmt.Errorf(
				"step %q: screen %q does not exist in template",
				step.ID, step.Screen,
			)
		}

		if step.Content == nil {
			return Bundle{}, fmt.Errorf(
				"step %q: content is required", step.ID,
			)
		}

		if step.Type == "exercise" && step.Exercise == nil {
			return Bundle{}, fmt.Errorf(
				"step %q: exercise definition is required",
				step.ID,
			)
		}

		if step.Type != "exercise" && step.Exercise != nil {
			return Bundle{}, fmt.Errorf(
				"step %q: exercise is only allowed on exercise units",
				step.ID,
			)
		}

		contentID := "c-" + step.ID

		if _, exists := bundle.Contents[contentID]; exists {
			return Bundle{}, fmt.Errorf(
				"step %q: duplicate generated content id %q",
				step.ID, contentID,
			)
		}

		bundle.Contents[contentID] = Content{
			ID:      contentID,
			Version: spec.Course.Version,
			Data:    step.Content,
		}

		unit := Unit{
			ID:        step.ID,
			Type:      step.Type,
			Title:     step.Title,
			Screen:    step.Screen,
			Content:   contentID,
			Next:      step.Next,
			OnCorrect: step.OnCorrect,
			OnWrong:   step.OnWrong,
			Behavior:  step.Behavior,
		}

		if step.Exercise != nil {
			ex := *step.Exercise

			if strings.TrimSpace(ex.ID) == "" {
				return Bundle{}, fmt.Errorf(
					"step %q: exercise id is empty", step.ID,
				)
			}
			if !validExerciseTypes[ex.Type] {
				return Bundle{}, fmt.Errorf(
					"step %q: unsupported exercise type %q",
					step.ID, ex.Type,
				)
			}
			if strings.TrimSpace(ex.Operation) == "" {
				return Bundle{}, fmt.Errorf(
					"step %q: exercise operation is required",
					step.ID,
				)
			}
			if knownExercises[ex.ID] {
				return Bundle{}, fmt.Errorf(
					"step %q: duplicate exercise id %q",
					step.ID, ex.ID,
				)
			}

			if ex.Version == "" {
				ex.Version = spec.Course.Version
			}

			knownExercises[ex.ID] = true
			bundle.Exercises[ex.ID] = ex

			exerciseID := ex.ID
			unit.Exercise = &exerciseID
		}

		bundle.Course.Units = append(bundle.Course.Units, unit)
	}

	// Третий проход: проверяем все переходы.
	for _, step := range spec.Steps {
		transitions := []struct {
			name   string
			target *string
		}{
			{name: "next", target: step.Next},
			{name: "on_correct", target: step.OnCorrect},
			{name: "on_wrong", target: step.OnWrong},
		}

		for _, transition := range transitions {
			if transition.target == nil {
				continue
			}

			if !knownSteps[*transition.target] {
				return Bundle{}, fmt.Errorf(
					"step %q: %s references unknown step %q",
					step.ID, transition.name, *transition.target,
				)
			}
		}
	}

	return bundle, nil
}

func compileLearningPlan(plan *LearningPlan) ([]StepSpec, map[string]Slot, error) {
	if plan == nil {
		return nil, nil, fmt.Errorf("learning_plan is nil")
	}
	if strings.TrimSpace(plan.Goal) == "" {
		return nil, nil, fmt.Errorf("learning_plan.goal is required")
	}
	if len(plan.Lessons) == 0 {
		return nil, nil, fmt.Errorf("learning_plan.lessons must not be empty")
	}

	type activityEntry struct {
		lessonID    string
		lessonTitle string
		activity    PlanActivity
	}
	slots := map[string]Slot{}
	var activities []activityEntry
	lessonIDs := make(map[string]bool)
	activityIDs := make(map[string]bool)

	for _, lesson := range plan.Lessons {
		if strings.TrimSpace(lesson.ID) == "" {
			return nil, nil, fmt.Errorf("lesson id is required")
		}
		if lessonIDs[lesson.ID] {
			return nil, nil, fmt.Errorf("duplicate lesson id %q", lesson.ID)
		}
		lessonIDs[lesson.ID] = true

		if strings.TrimSpace(lesson.Title) == "" {
			return nil, nil, fmt.Errorf("lesson %q: title is required", lesson.ID)
		}

		lessonActivities := lesson.Activities
		if len(lessonActivities) == 0 {
			lessonActivities = []PlanActivity{
				{
					ID:           "core",
					Operation:    "differentiate",
					ExerciseType: "single_choice",
					Title:        lesson.Title,
					Explanation:  lesson.Explanation,
					Examples:     lesson.Examples,
					Photo:        lesson.Photo,
					Check:        lesson.Check,
				},
			}
		}

		for _, activity := range lessonActivities {
			if strings.TrimSpace(activity.ID) == "" {
				return nil, nil, fmt.Errorf("lesson %q: activity id is required", lesson.ID)
			}
			if activityIDs[activity.ID] {
				return nil, nil, fmt.Errorf("duplicate activity id %q", activity.ID)
			}
			activityIDs[activity.ID] = true

			if strings.TrimSpace(activity.Operation) == "" {
				return nil, nil, fmt.Errorf("activity %q: operation is required", activity.ID)
			}
			if strings.TrimSpace(activity.Title) == "" {
				return nil, nil, fmt.Errorf("activity %q: title is required", activity.ID)
			}
			if strings.TrimSpace(activity.Explanation) == "" {
				return nil, nil, fmt.Errorf("activity %q: explanation is required", activity.ID)
			}
			if strings.TrimSpace(activity.Check.Question) == "" {
				return nil, nil, fmt.Errorf("activity %q: check.question is required", activity.ID)
			}
			if strings.TrimSpace(activity.Check.Explanation) == "" {
				return nil, nil, fmt.Errorf("activity %q: check.explanation is required", activity.ID)
			}

			exerciseType := strings.TrimSpace(activity.ExerciseType)
			if exerciseType == "" {
				exerciseType = "single_choice"
			}

			switch exerciseType {
			case "single_choice", "image_choice":
				if len(activity.Check.Options) < 2 {
					return nil, nil, fmt.Errorf(
						"activity %q: at least 2 options are required for %s",
						activity.ID,
						exerciseType,
					)
				}

				optionIDs := make(map[string]bool)
				correctFound := false

				for _, option := range activity.Check.Options {
					if strings.TrimSpace(option.ID) == "" {
						return nil, nil, fmt.Errorf(
							"activity %q: option id is required",
							activity.ID,
						)
					}
					if strings.TrimSpace(option.Label) == "" {
						return nil, nil, fmt.Errorf(
							"activity %q: option %q label is required",
							activity.ID,
							option.ID,
						)
					}
					if optionIDs[option.ID] {
						return nil, nil, fmt.Errorf(
							"activity %q: duplicate option id %q",
							activity.ID,
							option.ID,
						)
					}
					optionIDs[option.ID] = true

					if option.ID == activity.Check.CorrectOption {
						correctFound = true
					}
				}

				if !correctFound {
					return nil, nil, fmt.Errorf(
						"activity %q: correct_option %q not found in options",
						activity.ID,
						activity.Check.CorrectOption,
					)
				}

			case "text_input":
				if len(activity.Check.AcceptedAnswers) == 0 {
					return nil, nil, fmt.Errorf(
						"activity %q: accepted_answers are required for text_input",
						activity.ID,
					)
				}

				hasAnswer := false
				for _, answer := range activity.Check.AcceptedAnswers {
					if strings.TrimSpace(answer) != "" {
						hasAnswer = true
						break
					}
				}
				if !hasAnswer {
					return nil, nil, fmt.Errorf(
						"activity %q: accepted_answers must contain a non-empty answer",
						activity.ID,
					)
				}

			default:
				return nil, nil, fmt.Errorf(
					"activity %q: unsupported exercise_type %q",
					activity.ID,
					exerciseType,
				)
			}

			if exerciseType == "image_choice" {
				for _, option := range activity.Check.Options {
					if strings.TrimSpace(option.Image) == "" {
						return nil, nil, fmt.Errorf(
							"activity %q: option %q requires image for image_choice",
							activity.ID,
							option.ID,
						)
					}
				}
			}

			activity.ExerciseType = exerciseType
			activities = append(activities, activityEntry{
				lessonID:    lesson.ID,
				lessonTitle: lesson.Title,
				activity:    activity,
			})
		}
	}

	if len(activities) == 0 {
		return nil, nil, fmt.Errorf("learning_plan contains no activities")
	}

	steps := make([]StepSpec, 0, 2+len(activities)*3)

	startNext := "lp-activity-" + activities[0].activity.ID
	steps = append(steps, StepSpec{
		ID:     "lp-start",
		Type:   "welcome",
		Title:  "Начало обучения",
		Screen: "scr-welcome",
		Content: map[string]any{
			"title": plan.Goal,
			"body":  plan.Introduction,
			"next":  "Начать",
		},
		Next: stringPtr(startNext),
	})

	for i, entry := range activities {
		a := entry.activity
		activityID := a.ID

		activityStepID := "lp-activity-" + activityID
		questionStepID := "lp-question-" + activityID
		retryStepID := "lp-retry-" + activityID

		nextActivityID := "lp-summary"
		if i+1 < len(activities) {
			nextActivityID = "lp-activity-" + activities[i+1].activity.ID
		}

		examples := make([]any, 0, len(a.Examples))
		for _, example := range a.Examples {
			examples = append(examples, example)
		}

		activityContent := map[string]any{
			"title": a.Title,
			"body":  a.Explanation,
			"back":  "Назад",
			"next":  "Продолжить",
		}
		if a.Photo != "" {
			activityContent["photo"] = makeSlot(a.Photo, slots)
		}
		if len(examples) > 0 {
			activityContent["examples"] = examples
		}

		steps = append(steps, StepSpec{
			ID:      activityStepID,
			Type:    "topic",
			Title:   a.Title,
			Screen:  "scr-topic",
			Content: activityContent,
			Next:    stringPtr(questionStepID),
		})

		questionContent := map[string]any{
			"title":    a.Title,
			"question": a.Check.Question,
			"next":     "Ответить",
			"type":     a.ExerciseType,
		}

		exercise := Exercise{
			ID:        "ex-" + activityID,
			Version:   "1.0",
			Type:      a.ExerciseType,
			Operation: a.Operation,
		}

		switch a.ExerciseType {
		case "single_choice", "image_choice":
			options := make([]any, 0, len(a.Check.Options))
			for _, option := range a.Check.Options {
				optionData := map[string]any{
					"id":    option.ID,
					"label": option.Label,
				}
				if option.Image != "" {
					optionData["image"] = makeSlot(option.Image, slots)
				}
				options = append(options, optionData)
			}

			questionContent["options"] = options
			questionContent["correctAnswer"] = a.Check.CorrectOption
			exercise.CorrectAnswer = a.Check.CorrectOption

		case "text_input":
			acceptedAnswers := append([]string(nil), a.Check.AcceptedAnswers...)
			questionContent["acceptedAnswers"] = acceptedAnswers
			exercise.AcceptedAnswers = acceptedAnswers
		}

		if a.Photo != "" {
			questionContent["photo"] = makeSlot(a.Photo, slots)
		}

		steps = append(steps, StepSpec{
			ID:        questionStepID,
			Type:      "exercise",
			Title:     a.Title,
			Screen:    "scr-exercise",
			Content:   questionContent,
			Exercise:  &exercise,
			Next:      stringPtr(nextActivityID),
			OnCorrect: stringPtr(nextActivityID),
			OnWrong:   stringPtr(retryStepID),
		})

		retryText := a.Check.Explanation
		if strings.TrimSpace(retryText) == "" {
			retryText = a.Explanation
		}

		retryContent := map[string]any{
			"title": a.Title,
			"body":  retryText,
			"back":  "Назад",
			"next":  "Попробовать ещё раз",
		}
		if a.Photo != "" {
			retryContent["photo"] = makeSlot(a.Photo, slots)
		}

		steps = append(steps, StepSpec{
			ID:      retryStepID,
			Type:    "topic",
			Title:   "Разберём ответ",
			Screen:  "scr-topic",
			Content: retryContent,
			Next:    stringPtr(questionStepID),
		})
	}

	steps = append(steps, StepSpec{
		ID:     "lp-summary",
		Type:   "summary",
		Title:  "Обучение завершено",
		Screen: "scr-summary",
		Content: map[string]any{
			"title": "Обучение завершено",
			"body":  "Ты прошла все задания учебного плана.",
			"done":  "Завершить",
		},
	})

	return steps, slots, nil
}

// makeSlot — создаёт слот для ссылки на фото.
// Возвращает имя слота для использования как "@name".
func makeSlot(raw string, slots map[string]Slot) string {
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "@") {
		// пользователь сам указал слот — оставляем как есть
		return raw
	}

	// autoSlot: имя слота из значения
	var slotName string
	if isDigits(raw) {
		slotName = "ph-" + raw
	} else {
		slotName = "ph-" + sanitize(raw)
	}

	if _, exists := slots[slotName]; !exists {
		slots[slotName] = Slot{
			Role:    "lesson",
			Code:    raw,
			ScoreBy: "person",
		}
	}
	return "@" + slotName
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return strings.ToLower(b.String())
}
