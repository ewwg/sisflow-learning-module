package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type AdminHandler struct {
	ProjectRoot string
}

func NewAdminHandler(projectRoot string) *AdminHandler {
	return &AdminHandler{ProjectRoot: projectRoot}
}

type adminAction struct {
	Action   string            `json:"action"`
	CourseID string            `json:"course_id,omitempty"`
	Spec     string            `json:"spec,omitempty"`
	Extra    map[string]string `json:"extra,omitempty"`
}

type adminResult struct {
	OK         bool     `json:"ok"`
	Command    string   `json:"command"`
	DurationMs int64    `json:"duration_ms"`
	ExitCode   int      `json:"exit_code"`
	Stdout     string   `json:"stdout"`
	Stderr     string   `json:"stderr"`
	Output     []string `json:"output"`
}

func (h *AdminHandler) HandleRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req adminAction
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
		return
	}

	cmd, err := h.buildCommand(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()

	start := time.Now()
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Dir = h.ProjectRoot

	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr

	runErr := c.Run()
	dur := time.Since(start)

	exitCode := 0
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}

	result := adminResult{
		OK:         runErr == nil,
		Command:    strings.Join(cmd, " "),
		DurationMs: dur.Milliseconds(),
		ExitCode:   exitCode,
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		Output:     collectOutput(stdout.String(), stderr.String()),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func (h *AdminHandler) buildCommand(req adminAction) ([]string, error) {
	switch req.Action {

	case "validate-course":
		if req.CourseID == "" {
			return nil, fmt.Errorf("course_id обязателен")
		}
		if !validID(req.CourseID) {
			return nil, fmt.Errorf("invalid course_id")
		}
		path := filepath.Join("learning", "courses", req.CourseID, "config", "default.json")
		return []string{"go", "run", "./cmd/validate", path}, nil

	case "build-course":
		if req.Spec == "" {
			return nil, fmt.Errorf("spec обязателен")
		}
		if !validPath(req.Spec) {
			return nil, fmt.Errorf("invalid spec path")
		}
		return []string{"go", "run", "./cmd/build-course", "--spec", req.Spec}, nil

	case "build-concept-index":
		dir := "./tmp/all_files/"
		if v, ok := req.Extra["dir"]; ok && v != "" {
			if !validPath(v) {
				return nil, fmt.Errorf("invalid dir")
			}
			dir = v
		}
		return []string{"node", "./tools/build-concept-index.mjs", dir}, nil

	case "dump-photos":
		return []string{"go", "run", "./cmd/dump-photos"}, nil

	case "validate-all":
		return []string{"sh", "-c",
			"for c in learning/courses/*/config/default.json; do echo \"--- $c\"; go run ./cmd/validate \"$c\"; done",
		}, nil
	case "new-course-spec":
		if req.CourseID == "" {
			return nil, fmt.Errorf("course_id обязателен (используется как id спецификации)")
		}
		if !validID(req.CourseID) {
			return nil, fmt.Errorf("invalid course_id")
		}
		title := req.Extra["title"]
		if title == "" {
			title = req.CourseID
		}
		concepts := req.Extra["concepts"]
		args := []string{
			"go", "run", "./cmd/new-course-spec",
			"--id", req.CourseID,
			"--title", title,
			"--index", "./learning/concept-index.json",
			"--out-dir", "./learning/specs",
		}
		if concepts != "" {
			args = append(args, "--concepts", concepts)
		}
		if req.Extra["force"] == "true" {
			args = append(args, "--force")
		}
		return args, nil


			case "normalize-check":
		jsons := req.Extra["jsons"]
		if jsons == "" {
			return nil, fmt.Errorf("jsons обязателен (путь к папке с JSON)")
		}
		if !validPath(jsons) {
			return nil, fmt.Errorf("invalid jsons path")
		}
		args := []string{"go", "run", "./cmd/normalize-check", "--jsons", jsons}
		if f := req.Extra["field"]; f != "" {
			args = append(args, "--field", f)
		}
		return args, nil

	case "import-photos":
		jsons := req.Extra["jsons"]
		photos := req.Extra["photos"]
		if jsons == "" || photos == "" {
			return nil, fmt.Errorf("jsons и photos обязательны")
		}
		if !validPath(jsons) || !validPath(photos) {
			return nil, fmt.Errorf("invalid path")
		}
		args := []string{
			"go", "run", "./cmd/import-photos",
			"--jsons", jsons,
			"--photos", photos,
		}
		if s := req.Extra["source"]; s != "" {
			args = append(args, "--source", s)
		}
		if r := req.Extra["role"]; r != "" {
			args = append(args, "--role", r)
		}
		if req.Extra["dry_run"] == "true" {
			args = append(args, "--dry-run")
		}
		if n := req.Extra["limit"]; n != "" && n != "0" {
			args = append(args, "--limit", n)
		}
		if db := req.Extra["db"]; db != "" {
			args = append(args, "--db", db)
		}
		return args, nil
	default:
		return nil, fmt.Errorf("unknown action %q", req.Action)
	}
}

func validID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func validPath(s string) bool {
	if s == "" || len(s) > 256 {
		return false
	}
	if strings.Contains(s, "..") {
		return false
	}
	return true
}

func collectOutput(stdout, stderr string) []string {
	var out []string
	scan := func(s string) {
		sc := bufio.NewScanner(strings.NewReader(s))
		for sc.Scan() {
			out = append(out, sc.Text())
		}
	}
	scan(stdout)
	scan(stderr)
	return out
}