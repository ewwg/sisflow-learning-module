package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type ConceptIndex struct {
	Concepts map[string]map[string][]string `json:"concepts"`
}

type Spec struct {
	Course  CourseMeta   `json:"course"`
	Lessons []LessonSpec `json:"lessons"`
}

type CourseMeta struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Title   string `json:"title"`
}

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

type ValueSpec struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Markdown string `json:"markdown"`
}

func main() {
	var (
		id         = flag.String("id", "", "course id (обязательно)")
		title      = flag.String("title", "", "course title (обязательно)")
		conceptsCSV = flag.String("concepts", "", "концепты через запятую (по умолчанию все)")
		indexPath  = flag.String("index", "./learning/concept-index.json", "concept-index.json")
		outDir     = flag.String("out-dir", "./learning/specs", "куда писать")
		minPhotos  = flag.Int("min-photos", 5, "минимум фото для значения")
		force      = flag.Bool("force", false, "перезаписать, если файл существует")
	)
	flag.Parse()

	if *id == "" || *title == "" {
		log.Fatal("--id и --title обязательны")
	}
	if !validID(*id) {
		log.Fatal("invalid id: только a-z, 0-9, дефис, подчёркивание")
	}

	idx, err := loadIndex(*indexPath)
	if err != nil {
		log.Fatalf("index: %v", err)
	}

	concepts := parseCSV(*conceptsCSV)
	if len(concepts) == 0 {
		for k := range idx.Concepts {
			concepts = append(concepts, k)
		}
		sort.Strings(concepts)
	}

	var lessons []LessonSpec
	for _, concept := range concepts {
		values := idx.Concepts[concept]
		if len(values) == 0 {
			log.Printf("SKIP %q: нет значений в индексе", concept)
			continue
		}

		// Собираем значения с достаточным количеством фото.
		type kv struct {
			key   string
			count int
		}
		var filtered []kv
		for k, files := range values {
			if len(files) < *minPhotos {
				continue
			}
			filtered = append(filtered, kv{k, len(files)})
		}
		if len(filtered) == 0 {
			log.Printf("SKIP %q: нет значений с %d+ фото", concept, *minPhotos)
			continue
		}
		sort.Slice(filtered, func(i, j int) bool {
			return filtered[i].count > filtered[j].count
		})

		lesson := LessonSpec{
			ID:         concept,
			Prefix:     shortPrefix(concept),
			Title:      concept,        // заглушка — потом поправишь
			Concept:    concept,
			IntroTitle: concept,
			IntroText:  "TODO: короткое описание урока.",
			QuizTitle:  "Определите",
			QuizPrompt: "Что на фото?",
		}
		for _, v := range filtered {
			lesson.Values = append(lesson.Values, ValueSpec{
				Key:      v.key,
				Label:    v.key,          // заглушка
				Markdown: "TODO: описание значения.",
			})
		}
		lessons = append(lessons, lesson)
	}

	if len(lessons) == 0 {
		log.Fatal("ни одного урока не собралось")
	}

	spec := Spec{
		Course: CourseMeta{
			ID:      *id,
			Version: "1.0",
			Title:   *title,
		},
		Lessons: lessons,
	}

	if err := os.MkdirAll(*outDir, 0755); err != nil {
		log.Fatalf("mkdir: %v", err)
	}
	out := filepath.Join(*outDir, *id+".json")

	if !*force {
		if _, err := os.Stat(out); err == nil {
			log.Fatalf("файл уже существует: %s (используй --force)", out)
		}
	}

	data, _ := json.MarshalIndent(spec, "", "  ")
	if err := os.WriteFile(out, data, 0644); err != nil {
		log.Fatalf("write: %v", err)
	}

	log.Printf("OK: %s", out)
	log.Printf("  уроков:      %d", len(lessons))
	totalValues := 0
	for _, l := range lessons {
		totalValues += len(l.Values)
	}
	log.Printf("  значений:    %d", totalValues)
	log.Printf("")
	log.Printf("Открой /settings → Документы → отредактируй тексты и метки.")
}

func loadIndex(path string) (*ConceptIndex, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var idx ConceptIndex
	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, err
	}
	return &idx, nil
}

func parseCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func shortPrefix(concept string) string {
	// Срезаем префиксы вида "construction_".
	name := concept
	for _, pref := range []string{"construction_", "silhouette_", "body_"} {
		name = strings.TrimPrefix(name, pref)
	}
	// Первые 2 буквы.
	name = strings.ReplaceAll(name, "_", "")
	if len(name) >= 2 {
		return name[:2]
	}
	if len(name) == 1 {
		return name + "x"
	}
	return "xx"
}

func validID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

var _ = fmt.Sprintf