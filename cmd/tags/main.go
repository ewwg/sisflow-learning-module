package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"

	_ "github.com/lib/pq"
)

func main() {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("DATABASE_URL is required")
	}

	outPath := "tags_reference.md"
	if len(os.Args) > 1 {
		outPath = os.Args[1]
	}

	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	rows, err := db.Query(`
		SELECT DISTINCT unnest(tags) AS tag
		FROM photos
		WHERE role = 'lesson'
		  AND cardinality(tags) > 0
		ORDER BY 1
	`)
	if err != nil {
		log.Fatalf("query tags: %v", err)
	}
	defer rows.Close()

	byPrefix := make(map[string][]string)
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			log.Fatalf("scan tag: %v", err)
		}
		idx := strings.Index(tag, ":")
		if idx < 0 {
			byPrefix["(no prefix)"] = append(byPrefix["(no prefix)"], tag)
			continue
		}
		prefix := tag[:idx+1]
		byPrefix[prefix] = append(byPrefix[prefix], tag)
	}

	order := []string{
		"cat:", "type:", "color:", "mat:", "fin:",
		"sil:", "len:", "style:", "form:", "scene:",
		"(no prefix)",
	}

	var b strings.Builder
	b.WriteString("# Справочник тегов\n\n")
	b.WriteString("Сгенерировано из БД. Используется в `photo_slots` для фильтрации фото.\n\n")
	b.WriteString("**Правило:** тег в фильтре обязан начинаться с префикса. Без префикса — ловит мусор из других тегов.\n\n")

	for _, prefix := range order {
		tags, ok := byPrefix[prefix]
		if !ok || len(tags) == 0 {
			continue
		}
		sort.Strings(tags)

		b.WriteString(fmt.Sprintf("## `%s` — %d тегов\n\n", prefix, len(tags)))
		for _, t := range tags {
			b.WriteString("- `")
			b.WriteString(t)
			b.WriteString("`\n")
		}
		b.WriteString("\n")
	}

	if err := os.WriteFile(outPath, []byte(b.String()), 0644); err != nil {
		log.Fatalf("write %s: %v", outPath, err)
	}
	fmt.Printf("written: %s\n", outPath)
}
