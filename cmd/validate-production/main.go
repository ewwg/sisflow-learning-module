package main

import (
	"flag"
	"fmt"
	"github.com/sisflow/learning-module/internal/contentproduction"
	"os"
)

func main() {
	p := flag.String("spec", "", "canonical production specification JSON")
	flag.Parse()
	if *p == "" {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/validate-production --spec <file.json>")
		os.Exit(2)
	}
	s, e := contentproduction.Load(*p)
	if e != nil {
		fmt.Fprintln(os.Stderr, "decode:", e)
		os.Exit(1)
	}
	if e = s.ValidateError(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
	fmt.Printf("OK: %s v%s — CPS specification is valid\n", s.Course.ID, s.Course.Version)
}
