package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/config"
)

// ─────────────────────────────────────────────────────────
// Типы данных (соответствуют формату default.json)

type ConceptIndex struct {
	Concepts map[string]map[string][]string `json:"concepts"`
}

type CourseBundle struct {
	Course     Course               `json:"course"`
	Screens    map[string]Screen    `json:"screens"`
	Contents   map[string]Content   `json:"contents"`
	Exercises  map[string]Exercise  `json:"exercises"`
	PhotoSlots map[string]PhotoSlot `json:"photo_slots"`
}

type Course struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Title   string `json:"title"`
	Entry   string `json:"entry"`
	Units   []Unit `json:"units"`
}

type Unit struct {
	ID       string  `json:"id"`
	Type     string  `json:"type"`
	Screen   string  `json:"screen"`
	Content  string  `json:"content"`
	Exercise *string `json:"exercise,omitempty"`
	Next     *string `json:"next"`
}

type Screen struct {
	ID       string    `json:"id"`
	Version  string    `json:"version"`
	Layout   Layout    `json:"layout"`
	Elements []Element `json:"elements"`
	Bindings []Binding `json:"bindings"`
}

type Layout struct {
	Type      string `json:"type"`
	Direction string `json:"direction,omitempty"`
	Gap       string `json:"gap,omitempty"`
	Align     string `json:"align,omitempty"`
}

type Element struct {
	ID    string         `json:"id"`
	Type  string         `json:"type"`
	Props map[string]any `json:"props,omitempty"`
}

type Binding struct {
	Element  string `json:"element"`
	Property string `json:"property"`
	Source   string `json:"source"`
	Required bool   `json:"required"`
}

type Content struct {
	ID      string         `json:"id"`
	Version string         `json:"version"`
	Data    map[string]any `json:"data"`
}

type Exercise struct {
	ID            string `json:"id"`
	Version       string `json:"version"`
	Type          string `json:"type"`
	CorrectAnswer string `json:"correctAnswer,omitempty"`
}

type PhotoSlot struct {
	Role string `json:"role"`
	Code string `json:"code"`
}

// ─────────────────────────────────────────────────────────
// Определения уроков

type ValueSpec struct {
	Key   string
	Label string
	Desc  string
	Uses  string
}

type LessonSpec struct {
	ID      string
	Prefix  string
	Title   string
	Concept string
	Intro   string
	Values  []ValueSpec
}

var LESSONS = []LessonSpec{
	{
		ID: "neckline", Prefix: "nl",
		Title: "Вырез", Concept: "neckline",
		Intro: "Вырез — форма горловины. Именно он задаёт верхнюю часть образа.\n\nРазберём четыре самые частые формы.",
		Values: []ValueSpec{
			{Key: "v_neck", Label: "V-образный",
				Desc: "Углублённая форма в виде буквы V. Визуально удлиняет шею.",
				Uses: "Где встречается: блузы, платья, трикотаж."},
			{Key: "crew", Label: "Под горло (crew)",
				Desc: "Плотно облегает шею, неглубокий.",
				Uses: "Где встречается: футболки, свитшоты, свитеры."},
			{Key: "round", Label: "Круглый",
				Desc: "Мягкая округлая линия вокруг шеи.",
				Uses: "Где встречается: лёгкие блузы, топы."},
			{Key: "square", Label: "Квадратный",
				Desc: "Прямые линии, горловина идёт ровно вниз.",
				Uses: "Где встречается: летние топы, платья."},
		},
	},
	{
		ID: "sleeves", Prefix: "sl",
		Title: "Рукав", Concept: "sleeves",
		Intro: "Рукав задаёт объём и открытость верхней части образа.\n\nРазберём три базовые формы.",
		Values: []ValueSpec{
			{Key: "sleeveless", Label: "Без рукавов",
				Desc: "Плечи открыты, есть только бретели или лямки.",
				Uses: "Где встречается: летние топы, платья."},
			{Key: "short", Label: "Короткий",
				Desc: "Доходит до середины плеча или чуть ниже.",
				Uses: "Где встречается: футболки, лёгкие блузы."},
			{Key: "long", Label: "Длинный",
				Desc: "Закрывает руку полностью, до запястья.",
				Uses: "Где встречается: свитера, блузы, платья."},
		},
	},
	{
		ID: "waist", Prefix: "wt",
		Title: "Линия талии", Concept: "waist_design",
		Intro: "Линия талии — где вещь садится по фигуре.\n\nРазберём три варианта.",
		Values: []ValueSpec{
			{Key: "high", Label: "Высокая",
				Desc: "Посадка выше естественной талии, визуально удлиняет ноги.",
				Uses: "Где встречается: джинсы, брюки, юбки."},
			{Key: "elastic", Label: "На резинке",
				Desc: "Мягкая сборка, тянется по фигуре.",
				Uses: "Где встречается: спортивные брюки, лёгкие юбки."},
			{Key: "belted", Label: "С поясом",
				Desc: "Отдельный ремень или завязка акцентирует талию.",
				Uses: "Где встречается: платья, пальто, брюки."},
		},
	},
	{
		ID: "hem", Prefix: "hm",
		Title: "Подол", Concept: "hem",
		Intro: "Подол — нижний край изделия. Влияет на силуэт и стиль.\n\nРазберём три вида.",
		Values: []ValueSpec{
			{Key: "straight", Label: "Прямой",
				Desc: "Ровная линия, идёт параллельно полу.",
				Uses: "Где встречается: брюки, юбки, платья."},
			{Key: "wide", Label: "Широкий",
				Desc: "Объёмный низ, часто со сборками или плиссе.",
				Uses: "Где встречается: юбки-макси, брюки-палаццо."},
			{Key: "raw", Label: "Необработанный",
				Desc: "Край не подшит, видны нити.",
				Uses: "Где встречается: джинсы, casual-вещи."},
		},
	},
}

// ─────────────────────────────────────────────────────────
// Скрины (шаблоны экранов)

func screenWelcome() Screen {
	return Screen{
		ID: "scr-welcome", Version: "1.0",
		Layout: Layout{Type: "stack", Direction: "column", Gap: "18px"},
		Elements: []Element{
			{ID: "title", Type: "heading", Props: map[string]any{"level": 1}},
			{ID: "body", Type: "text"},
			{ID: "next", Type: "button", Props: map[string]any{"variant": "primary"}},
		},
		Bindings: []Binding{
			{Element: "title", Property: "data", Source: "data.title", Required: true},
			{Element: "body", Property: "data", Source: "data.body", Required: true},
			{Element: "next", Property: "data", Source: "data.next", Required: true},
		},
	}
}

func screenTopic() Screen {
	return Screen{
		ID: "scr-topic", Version: "1.0",
		Layout: Layout{Type: "stack", Direction: "column", Gap: "18px"},
		Elements: []Element{
			{ID: "title", Type: "heading", Props: map[string]any{"level": 1}},
			{ID: "photo", Type: "image", Props: map[string]any{"aspect": "portrait", "rounded": true}},
			{ID: "body", Type: "text"},
			{ID: "back", Type: "button", Props: map[string]any{"variant": "ghost"}},
			{ID: "next", Type: "button", Props: map[string]any{"variant": "primary"}},
		},
		Bindings: []Binding{
			{Element: "title", Property: "data", Source: "data.title", Required: true},
			{Element: "photo", Property: "data", Source: "data.photo", Required: true},
			{Element: "body", Property: "data", Source: "data.body", Required: true},
			{Element: "back", Property: "data", Source: "data.back", Required: true},
			{Element: "next", Property: "data", Source: "data.next", Required: true},
		},
	}
}

func screenSingle() Screen {
	return Screen{
		ID: "scr-single", Version: "1.0",
		Layout: Layout{Type: "stack", Direction: "column", Gap: "18px"},
		Elements: []Element{
			{ID: "title", Type: "heading", Props: map[string]any{"level": 2}},
			{ID: "photo", Type: "image", Props: map[string]any{"aspect": "portrait", "rounded": true}},
			{ID: "task", Type: "single_choice"},
			{ID: "next", Type: "button", Props: map[string]any{"variant": "primary"}},
		},
		Bindings: []Binding{
			{Element: "title", Property: "data", Source: "data.title", Required: true},
			{Element: "photo", Property: "data", Source: "data.photo", Required: true},
			{Element: "task", Property: "data", Source: "data.task", Required: true},
			{Element: "next", Property: "data", Source: "data.next", Required: true},
		},
	}
}

func screenSummary() Screen {
	return Screen{
		ID: "scr-summary", Version: "1.0",
		Layout: Layout{Type: "stack", Direction: "column", Align: "center", Gap: "18px"},
		Elements: []Element{
			{ID: "title", Type: "heading", Props: map[string]any{"level": 1}},
			{ID: "body", Type: "text"},
			{ID: "done", Type: "button", Props: map[string]any{"variant": "primary"}},
		},
		Bindings: []Binding{
			{Element: "title", Property: "data", Source: "data.title", Required: true},
			{Element: "body", Property: "data", Source: "data.body", Required: true},
			{Element: "done", Property: "data", Source: "data.done", Required: true},
		},
	}
}

// ─────────────────────────────────────────────────────────
// Main

func main() {
	idxPath := flag.String("index", "tools/concept-index.json", "concept index")
	outPath := flag.String("out", "learning/courses/womens-fashion-construction/config/default.json", "output")
	flag.Parse()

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

	// 1. Коды из БД
	dbCodes, err := loadDBCodes(db)
	if err != nil {
		log.Fatalf("load codes: %v", err)
	}
	log.Printf("кодов в БД: %d", len(dbCodes))

	// 2. Концепт-индекс
	idx, err := loadConceptIndex(*idxPath)
	if err != nil {
		log.Fatalf("concept-index: %v", err)
	}

	// 3. Фильтр — только фото, которые есть в БД
	filtered := filterIndex(idx, dbCodes)
	for _, lesson := range LESSONS {
		values := filtered.Concepts[lesson.Concept]
		for _, v := range lesson.Values {
			log.Printf("  %s/%s: %d фото", lesson.ID, v.Key, len(values[v.Key]))
		}
	}

	// 4. Сборка
	bundle := buildBundle(filtered)

	// 5. Запись
	data, _ := json.MarshalIndent(bundle, "", "  ")
	os.MkdirAll(filepath.Dir(*outPath), 0755)
	if err := os.WriteFile(*outPath, data, 0644); err != nil {
		log.Fatalf("write: %v", err)
	}
	log.Printf("OK: %s (%d байт, %d юнитов)", *outPath, len(data), len(bundle.Course.Units))
}

// ─────────────────────────────────────────────────────────
// DB / Index

func loadDBCodes(db *sql.DB) (map[string]bool, error) {
	rows, err := db.Query(`SELECT code FROM photos WHERE role = 'lesson'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		out[code] = true
	}
	return out, rows.Err()
}

func loadConceptIndex(path string) (*ConceptIndex, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var idx ConceptIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, err
	}
	return &idx, nil
}

func filterIndex(idx *ConceptIndex, dbCodes map[string]bool) *ConceptIndex {
	out := &ConceptIndex{Concepts: map[string]map[string][]string{}}
	for concept, values := range idx.Concepts {
		out.Concepts[concept] = map[string][]string{}
		for value, files := range values {
			for _, f := range files {
				code := codeFromFile(f)
				if dbCodes[code] {
					out.Concepts[concept][value] = append(out.Concepts[concept][value], code)
				}
			}
		}
	}
	return out
}

func codeFromFile(name string) string {
	n := name
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".JPG", ".JPEG", ".PNG"} {
		n = strings.TrimSuffix(n, ext)
	}
	return n
}

// ─────────────────────────────────────────────────────────
// Сборка bundle

func buildBundle(idx *ConceptIndex) *CourseBundle {
	contents := map[string]Content{}
	exercises := map[string]Exercise{}
	slots := map[string]PhotoSlot{}
	var units []Unit

	used := map[string]bool{} // чтобы не повторять фото

	for li, lesson := range LESSONS {
		lessonUnits, lessonContents, lessonExercises, lessonSlots, lessonUsed := buildLesson(lesson, idx, used, li == len(LESSONS)-1)
		for k, v := range lessonContents {
			contents[k] = v
		}
		for k, v := range lessonExercises {
			exercises[k] = v
		}
		for k, v := range lessonSlots {
			slots[k] = v
		}
		for k := range lessonUsed {
			used[k] = true
		}
		units = append(units, lessonUnits...)
	}

	// Связываем consecutive
	for i := 0; i < len(units); i++ {
		if i < len(units)-1 {
			next := units[i+1].ID
			units[i].Next = &next
		} else {
			units[i].Next = nil
		}
	}

	entry := ""
	if len(units) > 0 {
		entry = units[0].ID
	}

	return &CourseBundle{
		Course: Course{
			ID:      "womens-fashion-construction",
			Version: "1.0",
			Title:   "Женский гардероб — Конструкция",
			Entry:   entry,
			Units:   units,
		},
		Screens: map[string]Screen{
			"scr-welcome": screenWelcome(),
			"scr-topic":   screenTopic(),
			"scr-single":  screenSingle(),
			"scr-summary": screenSummary(),
		},
		Contents:   contents,
		Exercises:  exercises,
		PhotoSlots: slots,
	}
}

// buildLesson возвращает: units, contents, exercises, slots, used-codes
func buildLesson(
	lesson LessonSpec,
	idx *ConceptIndex,
	globalUsed map[string]bool,
	isLast bool,
) ([]Unit, map[string]Content, map[string]Exercise, map[string]PhotoSlot, map[string]bool) {

	contents := map[string]Content{}
	exercises := map[string]Exercise{}
	slots := map[string]PhotoSlot{}
	newlyUsed := map[string]bool{}
	var units []Unit

	pickTwo := func(value string) (string, string, bool) {
		photos := idx.Concepts[lesson.Concept][value]
		var ok []string
		for _, c := range photos {
			if globalUsed[c] || newlyUsed[c] {
				continue
			}
			ok = append(ok, c)
		}
		if len(ok) < 2 {
			// fallback: разрешаем переиспользование в этом уроке
			for _, c := range photos {
				if globalUsed[c] {
					continue
				}
				ok = append(ok, c)
				if len(ok) >= 2 {
					break
				}
			}
		}
		if len(ok) < 2 {
			return "", "", false
		}
		return ok[0], ok[1], true
	}

	// ─── 1. Welcome ───
	welcomeContentID := "c-" + lesson.Prefix + "-welcome"
	contents[welcomeContentID] = Content{
		ID: welcomeContentID, Version: "1.0",
		Data: map[string]any{
			"title": map[string]any{"text": lesson.Title},
			"body":  map[string]any{"markdown": lesson.Intro},
			"next":  map[string]any{"label": "Начать", "action": "next"},
		},
	}
	units = append(units, Unit{
		ID: lesson.Prefix + "-01", Type: "welcome",
		Screen: "scr-welcome", Content: welcomeContentID,
	})

	step := 1

	// ─── 2. По значению: topic + quiz ───
	for _, val := range lesson.Values {
		topicPhoto, quizPhoto, ok := pickTwo(val.Key)
		if !ok {
			log.Printf("SKIP %s/%s: не хватает фото", lesson.ID, val.Key)
			continue
		}
		newlyUsed[topicPhoto] = true
		newlyUsed[quizPhoto] = true

		// Topic
		step++
		topicSlotName := fmt.Sprintf("s-%s-%s-topic", lesson.Prefix, val.Key)
		slots[topicSlotName] = PhotoSlot{Role: "lesson", Code: topicPhoto}

		topicContentID := fmt.Sprintf("c-%s-%s-topic", lesson.Prefix, val.Key)
		topicBody := fmt.Sprintf("%s\n\n%s", val.Desc, val.Uses)
		contents[topicContentID] = Content{
			ID: topicContentID, Version: "1.0",
			Data: map[string]any{
				"title": map[string]any{"text": val.Label},
				"photo": map[string]any{"src": "@" + topicSlotName, "alt": val.Label},
				"body":  map[string]any{"markdown": topicBody},
				"back":  map[string]any{"label": "Назад", "action": "previous"},
				"next":  map[string]any{"label": "Проверим", "action": "next"},
			},
		}
		units = append(units, Unit{
			ID: fmt.Sprintf("%s-%02d", lesson.Prefix, step), Type: "topic",
			Screen: "scr-topic", Content: topicContentID,
		})

		// Quiz
		step++
		quizSlotName := fmt.Sprintf("s-%s-%s-quiz", lesson.Prefix, val.Key)
		slots[quizSlotName] = PhotoSlot{Role: "lesson", Code: quizPhoto}

		var options []map[string]any
		correctID := ""
		for oi, o := range lesson.Values {
			optID := string(rune('a' + oi))
			options = append(options, map[string]any{"id": optID, "label": o.Label})
			if o.Key == val.Key {
				correctID = optID
			}
		}

		exID := fmt.Sprintf("ex-%s-%s", lesson.Prefix, val.Key)
		exercises[exID] = Exercise{
			ID: exID, Version: "1.0", Type: "single_choice",
			CorrectAnswer: correctID,
		}

		quizContentID := fmt.Sprintf("c-%s-%s-quiz", lesson.Prefix, val.Key)
		contents[quizContentID] = Content{
			ID: quizContentID, Version: "1.0",
			Data: map[string]any{
				"title": map[string]any{"text": "Определите"},
				"photo": map[string]any{"src": "@" + quizSlotName, "alt": ""},
				"task": map[string]any{
					"prompt":  "Какой вариант на фото?",
					"options": options,
				},
				// дублируем на верхний уровень — для валидатора
				"options": options,
				"next":    map[string]any{"label": "Дальше", "action": "next"},
			},
		}
		exRef := exID
		units = append(units, Unit{
			ID: fmt.Sprintf("%s-%02d", lesson.Prefix, step), Type: "exercise",
			Screen: "scr-single", Content: quizContentID, Exercise: &exRef,
		})
	}

	// ─── 3. Summary ───
	step++
	summaryID := "c-" + lesson.Prefix + "-summary"
	doneAction := "next"
	doneLabel := "К следующему уроку"
	if isLast {
		doneAction = "finish_screen"
		doneLabel = "Завершить"
	}
	contents[summaryID] = Content{
		ID: summaryID, Version: "1.0",
		Data: map[string]any{
			"title": map[string]any{"text": lesson.Title + " — итог"},
			"body":  map[string]any{"markdown": fmt.Sprintf("Разобрали %d формы. Идём дальше.", len(lesson.Values))},
			"done":  map[string]any{"label": doneLabel, "action": doneAction},
		},
	}
	units = append(units, Unit{
		ID: fmt.Sprintf("%s-%02d", lesson.Prefix, step), Type: "summary",
		Screen: "scr-summary", Content: summaryID,
	})

	return units, contents, exercises, slots, newlyUsed
}

// защита от неиспользуемых импортов
var _ = sort.Strings
