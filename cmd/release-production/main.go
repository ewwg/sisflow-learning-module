package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"github.com/sisflow/learning-module/internal/contentproduction"
	"os"
	"path/filepath"
)

type templateFile struct {
	Screens map[string]json.RawMessage `json:"screens"`
}

func main() {
	sp := flag.String("spec", "", "canonical production spec")
	tp := flag.String("template", "learning/templates/course-template.json", "runtime screen template")
	out := flag.String("out-dir", "", "release directory")
	flag.Parse()
	if *sp == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: release-production --spec <spec.json> --out-dir <dir> [--template <template.json>]")
		os.Exit(2)
	}
	s, e := contentproduction.Load(*sp)
	fatal(e)
	raw, e := os.ReadFile(*tp)
	fatal(e)
	var t templateFile
	fatal(json.Unmarshal(raw, &t))
	b, e := s.Compile(t.Screens)
	fatal(e)
	r, e := contentproduction.BuildRelease(s, b)
	fatal(e)
	fatal(os.MkdirAll(*out, 0755))
	for n, v := range map[string][]byte{"bundle.json": r.Bundle, "quality-report.json": r.Quality, "manifest.json": r.Manifest} {
		fatal(writeAtomic(filepath.Join(*out, n), v))
	}
	fmt.Printf("RELEASE READY: %s v%s -> %s\n", s.Course.ID, s.Course.Version, *out)
}
func writeAtomic(p string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(p), ".release-*")
	if e != nil {
		return e
	}
	n := f.Name()
	defer os.Remove(n)
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(n, p)
}
func fatal(e error) {
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
