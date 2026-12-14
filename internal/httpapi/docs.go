package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sisflow/learning-module/internal/config"
)

type DocsHandler struct {
	ProjectRoot string
	Cfg         config.AdminDocsConfig
}

func NewDocsHandler(projectRoot string, cfg config.AdminDocsConfig) *DocsHandler {
	return &DocsHandler{ProjectRoot: projectRoot, Cfg: cfg}
}

type docMeta struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	Title       string `json:"title"`
	Group       string `json:"group"`
	Folder      string `json:"folder"`
	Description string `json:"description,omitempty"`
	Size        int64  `json:"size"`
	UpdatedAt   string `json:"updated_at"`
	Exists      bool   `json:"exists"`
}

func (h *DocsHandler) metaFor(relPath, title, group, folder string) docMeta {
	meta := docMeta{
		ID:     idFromPath(relPath),
		Path:   relPath,
		Title:  title,
		Group:  group,
		Folder: folder,
	}
	full := filepath.Join(h.ProjectRoot, relPath)
	if st, err := os.Stat(full); err == nil {
		meta.Exists = true
		meta.Size = st.Size()
		meta.UpdatedAt = st.ModTime().Format(time.RFC3339)

		// Читаем _meta.title / _meta.description
		if b, err := os.ReadFile(full); err == nil {
			var parsed struct {
				Meta struct {
					Title       string `json:"title"`
					Description string `json:"description"`
				} `json:"_meta"`
			}
			if json.Unmarshal(b, &parsed) == nil {
				if parsed.Meta.Title != "" {
					meta.Title = parsed.Meta.Title
				}
				if parsed.Meta.Description != "" {
					meta.Description = parsed.Meta.Description
				}
			}
		}
	}
	return meta
}

func idFromPath(p string) string {
	return strings.NewReplacer("/", "_", "\\", "_").Replace(p)
}

func (h *DocsHandler) resolvePath(id string) (string, bool) {
	for _, d := range h.listDocs() {
		if d.ID == id {
			return d.Path, true
		}
	}
	for _, folder := range h.Cfg.Folders {
		if strings.HasPrefix(id, folder.Path) {
			return id, true
		}
	}
	return "", false
}

func (h *DocsHandler) Handle(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/docs")
	id = strings.TrimPrefix(id, "/")

	switch r.Method {
	case http.MethodGet:
		if id == "" {
			h.list(w)
			return
		}
		h.get(w, id)
	case http.MethodPut:
		h.put(w, r, id)
	case http.MethodPost:
		h.create(w, r)
	case http.MethodDelete:
		h.delete(w, r, id)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}



func (h *DocsHandler) get(w http.ResponseWriter, id string) {
	relPath, ok := h.resolvePath(id)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	full := filepath.Join(h.ProjectRoot, relPath)
	b, err := os.ReadFile(full)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	meta := h.metaFor(relPath, filepath.Base(relPath), "", "")
	// description тянем из cfg.Files, если задан
	description := ""
	for _, f := range h.Cfg.Files {
		if f.Path == relPath {
			description = f.Description
			break
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"id":          meta.ID,
		"path":        relPath,
		"title":       meta.Title,
		"group":       meta.Group,
		"description": description,
		"content":     string(b),
		"updated_at":  meta.UpdatedAt,
	})
}

func (h *DocsHandler) put(w http.ResponseWriter, r *http.Request, id string) {
	if id == "" {
		http.Error(w, "id required", http.StatusBadRequest)
		return
	}
	relPath, ok := h.resolvePath(id)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
		return
	}

	if strings.HasSuffix(relPath, ".json") {
		var tmp any
		if err := json.Unmarshal([]byte(body.Content), &tmp); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]any{
				"ok":    false,
				"error": "invalid JSON: " + err.Error(),
			})
			return
		}
	}

	full := filepath.Join(h.ProjectRoot, relPath)
	if b, err := os.ReadFile(full); err == nil {
		_ = os.WriteFile(full+".bak", b, 0644)
	}
	if err := os.WriteFile(full, []byte(body.Content), 0644); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "path": relPath})
}

func (h *DocsHandler) create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Folder  string `json:"folder"`
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
		return
	}

	var allowed bool
	for i := range h.Cfg.Folders {
		if h.Cfg.Folders[i].Path == body.Folder {
			allowed = true
			break
		}
	}
	if !allowed {
		http.Error(w, "folder not allowed", http.StatusBadRequest)
		return
	}

	if !strings.HasSuffix(body.Name, ".json") {
		body.Name += ".json"
	}
	if strings.ContainsAny(body.Name, "/\\") || body.Name == ".json" {
		http.Error(w, "invalid name", http.StatusBadRequest)
		return
	}

	relPath := filepath.ToSlash(filepath.Join(body.Folder, body.Name))
	full := filepath.Join(h.ProjectRoot, relPath)

	if _, err := os.Stat(full); err == nil {
		http.Error(w, "file already exists", http.StatusConflict)
		return
	}

	if body.Content == "" {
		body.Content = "{}\n"
	}
	if strings.HasSuffix(relPath, ".json") {
		var tmp any
		if err := json.Unmarshal([]byte(body.Content), &tmp); err != nil {
			http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
	}

	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := os.WriteFile(full, []byte(body.Content), 0644); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":   true,
		"id":   idFromPath(relPath),
		"path": relPath,
	})
}

func (h *DocsHandler) delete(w http.ResponseWriter, r *http.Request, id string) {
	if id == "" {
		http.Error(w, "id required", http.StatusBadRequest)
		return
	}
	relPath, ok := h.resolvePath(id)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	deletable := false
	for _, folder := range h.Cfg.Folders {
		if strings.HasPrefix(relPath, folder.Path) {
			deletable = true
			break
		}
	}
	if !deletable {
		http.Error(w, "this file is protected", http.StatusForbidden)
		return
	}

	full := filepath.Join(h.ProjectRoot, relPath)
	if err := os.Remove(full); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = os.Remove(full + ".bak")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}




func (h *DocsHandler) listDocs() []docMeta {
	var out []docMeta

	// 1. Явно заданные файлы.
	for _, f := range h.Cfg.Files {
		title := f.Title
		if title == "" {
			title = strings.TrimSuffix(filepath.Base(f.Path), ".json")
		}
		meta := h.metaFor(f.Path, title, f.Group, "")
		meta.Description = f.Description
		out = append(out, meta)
	}

	// 2. Сканируемые папки.
	seen := map[string]bool{}
	for _, d := range out {
		seen[d.Path] = true
	}
	for _, folder := range h.Cfg.Folders {
		dir := filepath.Join(h.ProjectRoot, folder.Path)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			rel := filepath.ToSlash(filepath.Join(folder.Path, e.Name()))
			if seen[rel] {
				continue
			}
			title := strings.TrimSuffix(e.Name(), ".json")
			out = append(out, h.metaFor(rel, title, folder.Group, folder.Path))
		}
	}

	// Сортировка: сначала по order группы (если задан), потом по title.
	order := map[string]int{}
	for i, g := range h.Cfg.Groups {
		order[g.ID] = g.Order
		if order[g.ID] == 0 {
			order[g.ID] = i
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		oi, oj := order[out[i].Group], order[out[j].Group]
		if oi != oj {
			return oi < oj
		}
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].Title < out[j].Title
	})
	return out
}

func (h *DocsHandler) list(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"documents": h.listDocs(),
		"folders":   h.Cfg.Folders,
		"groups":    h.Cfg.Groups,
	})
}