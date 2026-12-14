package courseauthoring

import (
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sisflow/learning-module/internal/contentproduction"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

//go:embed exercise_formats.json
var formatFS embed.FS

type ExerciseFormat struct {
	Slug          string `json:"slug"`
	Format        string `json:"format"`
	Category      string `json:"category"`
	Title         string `json:"title"`
	CourseSupport string `json:"course_support"`
}

type Draft struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Description string          `json:"description,omitempty"`
	Domain      string          `json:"domain,omitempty"`
	Version     string          `json:"version"`
	Status      string          `json:"status"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
	Spec        json.RawMessage `json:"spec,omitempty"`
}

type Handler struct {
	Dir          string
	Token        string
	TemplatePath string
	ReleaseDir   string
	IndexPath    string
	ContentDir   string
	mu           sync.Mutex
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Token == "" {
		writeError(w, http.StatusServiceUnavailable, "course authoring API token is not configured")
		return
	}
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		writeError(w, http.StatusUnauthorized, "valid bearer token required")
		return
	}
	auth := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if subtle.ConstantTimeCompare([]byte(auth), []byte(h.Token)) != 1 {
		writeError(w, http.StatusUnauthorized, "valid bearer token required")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/course-authoring"), "/")
	if path == "exercise-formats" && r.Method == http.MethodGet {
		h.formats(w, r)
		return
	}
	parts := strings.Split(path, "/")
	if path == "courses" {
		switch r.Method {
		case http.MethodGet:
			h.list(w)
		case http.MethodPost:
			h.create(w, r)
		default:
			methodNotAllowed(w, "GET, POST")
		}
		return
	}
	if len(parts) >= 2 && parts[0] == "courses" {
		id := parts[1]
		if len(parts) == 2 {
			switch r.Method {
			case http.MethodGet:
				h.get(w, id)
			case http.MethodPatch:
				h.update(w, r, id)
			default:
				methodNotAllowed(w, "GET, PATCH")
			}
			return
		}
		if len(parts) == 3 && parts[2] == "spec" && r.Method == http.MethodPut {
			h.putSpec(w, r, id)
			return
		}
		if len(parts) == 3 && parts[2] == "validate" && r.Method == http.MethodPost {
			h.validate(w, id)
			return
		}
		if len(parts) == 3 && parts[2] == "compile" && r.Method == http.MethodPost {
			h.compile(w, id)
			return
		}
		if len(parts) == 3 && parts[2] == "activation" && r.Method == http.MethodGet {
			h.activationStatus(w, id)
			return
		}
		if len(parts) == 3 && parts[2] == "rollback" && r.Method == http.MethodPost {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.rollback(w, id)
			return
		}
		if len(parts) == 5 && parts[2] == "releases" && parts[4] == "activate" && r.Method == http.MethodPost {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.activate(w, id, parts[3])
			return
		}
	}
	http.NotFound(w, r)
}

func (h *Handler) formats(w http.ResponseWriter, _ *http.Request) {
	b, err := formatFS.ReadFile("exercise_formats.json")
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	var all []ExerciseFormat
	if err = json.Unmarshal(b, &all); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	selectable := make([]ExerciseFormat, 0)
	for _, f := range all {
		if f.CourseSupport == "course_native" {
			selectable = append(selectable, f)
		}
	}
	writeJSON(w, 200, map[string]any{"formats": all, "course_selectable": selectable, "count": len(all)})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Domain      string `json:"domain"`
		Version     string `json:"version"`
	}
	if err := decode(r, &in); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if strings.TrimSpace(in.Title) == "" {
		writeError(w, 400, "title is required")
		return
	}
	if in.ID == "" {
		in.ID = slug(in.Title)
	}
	if !safeID(in.ID) {
		writeError(w, 400, "id must contain lowercase letters, digits and hyphens")
		return
	}
	if in.Version == "" {
		in.Version = "0.1.0"
	}
	now := time.Now().UTC()
	d := Draft{ID: in.ID, Title: in.Title, Description: in.Description, Domain: in.Domain, Version: in.Version, Status: "draft", CreatedAt: now, UpdatedAt: now}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := os.Stat(h.file(in.ID)); err == nil {
		writeError(w, 409, "course draft already exists")
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		writeError(w, 500, err.Error())
		return
	}
	if err := h.save(d); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, d)
}
func (h *Handler) list(w http.ResponseWriter) {
	h.mu.Lock()
	defer h.mu.Unlock()
	entries, err := os.ReadDir(h.Dir)
	if errors.Is(err, os.ErrNotExist) {
		writeJSON(w, 200, map[string]any{"courses": []Draft{}})
		return
	}
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	out := []Draft{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		d, err := h.load(strings.TrimSuffix(e.Name(), ".json"))
		if err == nil {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	writeJSON(w, 200, map[string]any{"courses": out})
}
func (h *Handler) get(w http.ResponseWriter, id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d, err := h.load(id)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, 404, "course draft not found")
		return
	}
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, d)
}
func (h *Handler) update(w http.ResponseWriter, r *http.Request, id string) {
	var p map[string]json.RawMessage
	if err := decode(r, &p); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	d, err := h.load(id)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, 404, "course draft not found")
		return
	}
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	for k, v := range p {
		switch k {
		case "title":
			_ = json.Unmarshal(v, &d.Title)
		case "description":
			_ = json.Unmarshal(v, &d.Description)
		case "domain":
			_ = json.Unmarshal(v, &d.Domain)
		case "version":
			_ = json.Unmarshal(v, &d.Version)
		default:
			writeError(w, 400, "unsupported field: "+k)
			return
		}
	}
	if strings.TrimSpace(d.Title) == "" || strings.TrimSpace(d.Version) == "" {
		writeError(w, 400, "title and version are required")
		return
	}
	d.UpdatedAt = time.Now().UTC()
	if err = h.save(d); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, d)
}
func (h *Handler) putSpec(w http.ResponseWriter, r *http.Request, id string) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	var v any
	if err = json.Unmarshal(raw, &v); err != nil {
		writeError(w, 400, "invalid JSON: "+err.Error())
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	d, err := h.load(id)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, 404, "course draft not found")
		return
	}
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	d.Spec = raw
	d.UpdatedAt = time.Now().UTC()
	if err = h.save(d); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, d)
}
func (h *Handler) validate(w http.ResponseWriter, id string) {
	h.mu.Lock()
	d, err := h.load(id)
	h.mu.Unlock()
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, 404, "course draft not found")
		return
	}
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if len(d.Spec) == 0 {
		writeJSON(w, 422, map[string]any{"valid": false, "errors": []string{"spec is not set"}})
		return
	}
	var spec contentproduction.Spec
	if err = json.Unmarshal(d.Spec, &spec); err != nil {
		writeJSON(w, 422, map[string]any{"valid": false, "errors": []string{err.Error()}})
		return
	}
	errs := spec.Validate()
	writeJSON(w, 200, map[string]any{"valid": len(errs) == 0, "errors": errs, "course_id": spec.Course.ID, "version": spec.Course.Version})
}

// compile builds an immutable Runtime release and verifies that the native
// Course Runtime loader can decode its config/default.json. It deliberately
// does not add the release to courses.index.json or activate it.
func (h *Handler) compile(w http.ResponseWriter, id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d, err := h.load(id)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "course draft not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(d.Spec) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "spec is not set")
		return
	}
	var spec contentproduction.Spec
	if err := json.Unmarshal(d.Spec, &spec); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid CPS spec: "+err.Error())
		return
	}
	if spec.Course.ID != d.ID {
		writeError(w, http.StatusUnprocessableEntity, "spec course.id must match draft id")
		return
	}
	if errs := spec.Validate(); len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"compiled": false, "errors": errs})
		return
	}
	templatePath := h.TemplatePath
	if templatePath == "" {
		templatePath = filepath.Join("learning", "templates", "course-template.json")
	}
	templateBytes, err := os.ReadFile(templatePath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read runtime screen template: "+err.Error())
		return
	}
	var screenTemplate struct {
		Screens map[string]json.RawMessage `json:"screens"`
	}
	if err := json.Unmarshal(templateBytes, &screenTemplate); err != nil {
		writeError(w, http.StatusInternalServerError, "decode runtime screen template: "+err.Error())
		return
	}
	bundle, err := spec.Compile(screenTemplate.Screens)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"compiled": false, "errors": []string{err.Error()}})
		return
	}
	release, err := contentproduction.BuildRelease(spec, bundle)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"compiled": false, "errors": []string{err.Error()}})
		return
	}
	var manifest contentproduction.ReleaseManifest
	if err := json.Unmarshal(release.Manifest, &manifest); err != nil {
		writeError(w, http.StatusInternalServerError, "decode release manifest: "+err.Error())
		return
	}
	releaseRoot := h.ReleaseDir
	if releaseRoot == "" {
		releaseRoot = filepath.Join(h.Dir, "releases")
	}
	versionHash := sha256.Sum256([]byte(spec.Course.Version))
	releasePath := filepath.Join(releaseRoot, d.ID, hex.EncodeToString(versionHash[:8]))
	if _, err := os.Stat(releasePath); err == nil {
		writeError(w, http.StatusConflict, "release already exists for this course version; increment course.version before rebuilding")
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	parent := filepath.Dir(releasePath)
	if err := os.MkdirAll(parent, 0755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmp, err := os.MkdirTemp(parent, ".compile-")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.RemoveAll(tmp)
	configDir := filepath.Join(tmp, "config")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	files := map[string][]byte{
		filepath.Join("config", "default.json"): release.Bundle,
		"bundle.json":                           release.Bundle,
		"quality-report.json":                   release.Quality,
		"manifest.json":                         release.Manifest,
		"source-spec.json":                      append(append([]byte(nil), d.Spec...), '\n'),
	}
	for name, data := range files {
		path := filepath.Join(tmp, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	loaded, err := learningruntime.LoadCourseBundleFromDir(configDir)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"compiled": true, "runtime_loadable": false, "errors": []string{err.Error()}})
		return
	}
	if loaded.Course.ID != d.ID || loaded.Course.Version != spec.Course.Version {
		writeError(w, http.StatusUnprocessableEntity, "runtime loader returned a course identity/version mismatch")
		return
	}
	if err := os.Rename(tmp, releasePath); err != nil {
		writeError(w, http.StatusInternalServerError, "commit release directory: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"compiled": true, "runtime_loadable": true, "activated": false,
		"course_id": d.ID, "version": spec.Course.Version,
		"release_id":   filepath.Base(releasePath),
		"release_path": filepath.ToSlash(releasePath),
		"counts":       map[string]int{"units": len(loaded.Course.Units), "exercises": len(loaded.Exercises), "screens": len(loaded.Screens), "contents": len(loaded.Contents), "photo_slots": len(loaded.PhotoSlots)},
		"manifest":     manifest,
	})
}

func (h *Handler) file(id string) string { return filepath.Join(h.Dir, id+".json") }
func (h *Handler) load(id string) (Draft, error) {
	if !safeID(id) {
		return Draft{}, os.ErrNotExist
	}
	b, e := os.ReadFile(h.file(id))
	if e != nil {
		return Draft{}, e
	}
	var d Draft
	e = json.Unmarshal(b, &d)
	return d, e
}
func (h *Handler) save(d Draft) error {
	if err := os.MkdirAll(h.Dir, 0755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	tmp := h.file(d.ID) + ".tmp"
	if err = os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, h.file(d.ID))
}
func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, 405, "method not allowed")
}
func safeID(s string) bool {
	if s == "" || len(s) > 100 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}
func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	translit := map[rune]string{'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya"}
	var b strings.Builder
	dash := false
	for _, r := range s {
		if replacement, ok := translit[r]; ok {
			if replacement == "" {
				continue
			}
			b.WriteString(replacement)
			dash = false
		} else if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
