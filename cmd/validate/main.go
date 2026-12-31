package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"

	_ "github.com/lib/pq"
	"github.com/sisflow/learning-module/internal/photorepo"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

func usage() {
	fmt.Fprintln(os.Stderr,
		"usage: validate <course.json> [--registry <registry.json>] [--db <DSN>]")
	fmt.Fprintln(os.Stderr,
		"  registry path can also be set via REGISTRY_PATH env var")
	fmt.Fprintln(os.Stderr,
		"  db DSN can also be set via config.json (database_url)")
	os.Exit(2)
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
	}

	coursePath := ""
	registryPath := os.Getenv("REGISTRY_PATH")
	if registryPath == "" {
		registryPath = "./learning/registry.json"
	}
	dbURL := ""

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-h", "--help":
			usage()
		case "--registry":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "missing value for --registry")
				os.Exit(2)
			}
			registryPath = args[i+1]
			i++
		case "--db":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "missing value for --db")
				os.Exit(2)
			}
			dbURL = args[i+1]
			i++
		default:
			if coursePath == "" {
				coursePath = args[i]
			} else {
				fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[i])
				os.Exit(2)
			}
		}
	}

	if coursePath == "" {
		usage()
	}

	// Если --db не передан — пробуем взять из config.json
	if dbURL == "" {
		if data, err := os.ReadFile("./config.json"); err == nil {
			var cfg struct {
				DatabaseURL string `json:"database_url"`
			}
			if json.Unmarshal(data, &cfg) == nil && cfg.DatabaseURL != "" {
				dbURL = cfg.DatabaseURL
			}
		}
	}

	// Registry
	regData, err := os.ReadFile(registryPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read registry %q: %v\n", registryPath, err)
		os.Exit(2)
	}
	registry, err := learningruntime.LoadRegistry(regData)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load registry %q: %v\n", registryPath, err)
		os.Exit(2)
	}

	// Course
	cb, err := learningruntime.LoadCourseBundle(coursePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load course %q: %v\n", coursePath, err)
		os.Exit(1)
	}

	// Validate structure
	if err := learningruntime.ValidateCourseBundle(cb, registry); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// Validate photo slots against DB
	if dbURL != "" {
		db, err := sql.Open("postgres", dbURL)
		if err != nil {
			fmt.Fprintf(os.Stderr, "open db: %v\n", err)
			os.Exit(1)
		}
		defer db.Close()

		if err := db.Ping(); err != nil {
			fmt.Fprintf(os.Stderr, "ping db: %v\n", err)
			os.Exit(1)
		}

		repo := photorepo.New(db, "", "")
		if err := learningruntime.ValidatePhotoSlots(cb, repo); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	fmt.Printf("OK: %s\n", cb.Course.ID)
	fmt.Printf("  units:       %d\n", len(cb.Course.Units))
	fmt.Printf("  screens:     %d\n", len(cb.Screens))
	fmt.Printf("  contents:    %d\n", len(cb.Contents))
	fmt.Printf("  exercises:   %d\n", len(cb.Exercises))
	fmt.Printf("  photo_slots: %d\n", len(cb.PhotoSlots))
}
