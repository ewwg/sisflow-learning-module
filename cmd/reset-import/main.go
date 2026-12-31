package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"

	_ "modernc.org/sqlite"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./cmd/reset-import <json-file>")
	}

	sourcePath := os.Args[1]

	dbPath := `C:\Go\sisflow-learning-module-v2\data\sisflow.db`

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	result, err := db.Exec(`
		DELETE FROM imported_json_files
		WHERE source_path = ?
	`, sourcePath)
	if err != nil {
		log.Fatal(err)
	}

	count, err := result.RowsAffected()
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("deleted: %d\n", count)
	fmt.Printf("source: %s\n", sourcePath)
}
