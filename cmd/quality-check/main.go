package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"github.com/sisflow/learning-module/internal/contentproduction"
	"os"
)

type templateFile struct {
	Screens map[string]json.RawMessage `json:"screens"`
}

func main() {
	specPath := flag.String("spec", "", "canonical production specification")
	templatePath := flag.String("template", "learning/templates/course-template.json", "runtime screen template")
	bundlePath := flag.String("bundle", "", "optional compiled runtime bundle to verify")
	out := flag.String("out", "", "optional JSON report path")
	flag.Parse()
	if *specPath == "" {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/quality-check --spec <spec.json> [--bundle <bundle.json>] [--out report.json]")
		os.Exit(2)
	}
	s, err := contentproduction.Load(*specPath)
	fatal(err)
	var bundle *contentproduction.RuntimeBundle
	if *bundlePath != "" {
		raw, e := os.ReadFile(*bundlePath)
		fatal(e)
		var b contentproduction.RuntimeBundle
		fatal(json.Unmarshal(raw, &b))
		bundle = &b
	} else {
		raw, e := os.ReadFile(*templatePath)
		fatal(e)
		var t templateFile
		fatal(json.Unmarshal(raw, &t))
		b, e := s.Compile(t.Screens)
		fatal(e)
		bundle = &b
	}
	report := contentproduction.CheckQuality(s, bundle)
	encoded, err := json.MarshalIndent(report, "", "  ")
	fatal(err)
	encoded = append(encoded, '\n')
	if *out != "" {
		fatal(os.WriteFile(*out, encoded, 0644))
	} else {
		_, _ = os.Stdout.Write(encoded)
	}
	if report.Status != "passed" {
		os.Exit(1)
	}
}
func fatal(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
