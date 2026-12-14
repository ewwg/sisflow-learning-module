package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/sisflow/learning-module/internal/contentproduction"
)

type screenTemplate struct {
	Screens map[string]json.RawMessage `json:"screens"`
}

func main() {
	specPath := flag.String("spec", "", "canonical production specification JSON")
	templatePath := flag.String("template", "learning/templates/course-template.json", "runtime screen template JSON")
	outputPath := flag.String("out", "", "output runtime bundle JSON")
	flag.Parse()
	if *specPath == "" || *outputPath == "" {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/compile-production --spec <course.json> --out <bundle.json> [--template <template.json>]")
		os.Exit(2)
	}
	spec, err := contentproduction.Load(*specPath)
	fatalIf(err)
	if err := spec.ValidateError(); err != nil {
		fatalIf(err)
	}
	templateBytes, err := os.ReadFile(*templatePath)
	fatalIf(err)
	var template screenTemplate
	fatalIf(json.Unmarshal(templateBytes, &template))
	bundle, err := spec.Compile(template.Screens)
	fatalIf(err)
	encoded, err := json.MarshalIndent(bundle, "", "  ")
	fatalIf(err)
	encoded = append(encoded, '\n')
	fatalIf(os.WriteFile(*outputPath, encoded, 0644))
	fmt.Printf("OK: compiled %s v%s -> %s (%d units, %d exercises, %d photo slots)\n", spec.Course.ID, spec.Course.Version, *outputPath, len(bundle.Course.Units), len(bundle.Exercises), len(bundle.PhotoSlots))
}

func fatalIf(err error) {
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
