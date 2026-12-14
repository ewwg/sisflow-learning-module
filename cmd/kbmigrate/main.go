package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/config"
)

// kbmigrate применяет SQL-файлы к базе из config.json по порядку аргументов.
// Пример:
//
//	go run ./cmd/kbmigrate db/migrations/20261119_kb_schema.sql db/migrations/20261119_kb_seed_topics.sql
func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: kbmigrate <file.sql> [file.sql ...]")
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if cfg.DatabaseURL == "" {
		log.Fatal("database_url is empty in config")
	}

	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatalf("ping db: %v", err)
	}

	for _, path := range os.Args[1:] {
		body, err := os.ReadFile(path)
		if err != nil {
			log.Fatalf("read %s: %v", path, err)
		}
		if _, err := db.Exec(string(body)); err != nil {
			log.Fatalf("apply %s: %v", path, err)
		}
		fmt.Printf("applied %s\n", path)
	}

	var domains, topics, notes int
	if err := db.QueryRow(`SELECT count(*) FROM public.kb_domains`).Scan(&domains); err == nil {
		_ = db.QueryRow(`SELECT count(*) FROM public.kb_topics`).Scan(&topics)
		_ = db.QueryRow(`SELECT count(*) FROM public.kb_notes`).Scan(&notes)
		fmt.Printf("kb_domains=%d kb_topics=%d kb_notes=%d\n", domains, topics, notes)
	}
}
