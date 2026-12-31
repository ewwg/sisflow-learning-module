package main

import (
	"log"

	"github.com/sisflow/learning-module/database"
)

func main() {

	db, err := database.OpenDatabase()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(`
		DROP TABLE IF EXISTS photo_descriptions;
	`)
	if err != nil {
		log.Fatal(err)
	}

	if err := database.CreateSchema(db); err != nil {
		log.Fatal(err)
	}

	log.Println("photo_descriptions recreated")
}
