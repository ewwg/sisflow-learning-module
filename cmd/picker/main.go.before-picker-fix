package main

import (
	"database/sql"
	"flag"
	"log"
	"os"

	_ "github.com/lib/pq"
	"github.com/sisflow/learning-module/internal/photorepo"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

func main() {
	coursePath := flag.String(
		"course", "",
		"path to course bundle.json",
	)
	dbURL := flag.String(
		"db", os.Getenv("DATABASE_URL"),
		"postgres url",
	)
	extracted := flag.String(
		"extracted",
		"C:/Go/sisflow-learning-module-v2/EXTRACTED",
		"extracted dir",
	)
	addr := flag.String("addr", ":8081", "listen address")
	flag.Parse()

	if *coursePath == "" {
		log.Fatal("usage: picker -course ./learning/courses/xxx.json")
	}

	if *dbURL == "" {
		log.Fatal("DATABASE_URL is required")
	}

	db, err := sql.Open("postgres", *dbURL)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	if err := db.Ping(); err != nil {
		log.Fatalf("ping db: %v", err)
	}
	db.SetMaxOpenConns(5)

		materials = photorepo.New(db, cfg.ExtractedDir, "/media/")

	cb, err := learningruntime.LoadCourseBundle(*coursePath)
	if err != nil {
		log.Fatalf("load course: %v", err)
	}

	srv := NewPickerServer(*coursePath, cb, materials)

	log.Printf("picker: http://localhost%s", *addr)
	log.Printf("course: %s", *coursePath)
	log.Printf("slots: %d", len(cb.PhotoSlots))

	log.Fatal(srv.ListenAndServe(*addr))
}