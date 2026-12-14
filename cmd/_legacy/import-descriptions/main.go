package main

import (
	"flag"
	"log"
"github.com/sisflow/learning-module/database"



	"github.com/sisflow/learning-module/importdescriptions"
)



func main() {
	jsonDir := flag.String(
		"json-dir",
		"",
		"directory containing JSON descriptions",
	)

	photoDir := flag.String(
		"photo-dir",
		"",
		"photo dataset directory",
	)

	flag.Parse()

	if *jsonDir == "" {
		log.Fatal("parameter --json-dir is required")
	}

	if *photoDir == "" {
		log.Fatal("parameter --photo-dir is required")
	}

	db, err := database.OpenDatabase()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if err := database.CreateSchema(db); err != nil {
		log.Fatal(err)
	}

	if err := importdescriptions.Run(
		db,
		*jsonDir,
		*photoDir,
	); err != nil {
		log.Fatal(err)
	}
}