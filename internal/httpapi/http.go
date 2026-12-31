package httpapi

import (
	"encoding/json"
	//"log"
	"net/http"
	"strings"

	"github.com/sisflow/learning-module/internal/domain"
	"github.com/sisflow/learning-module/internal/engine"

	"os"
	"path/filepath"
)

type API struct {
	svc        *engine.Service
	contentDir string
	learning   *LearningHandler
}

func (a *API) SetLearningHandler(
	h *LearningHandler,
) {
	a.learning = h
}

func New(
	s *engine.Service,
	contentDir string,
) *API {

	return &API{

		svc: s,

		contentDir: contentDir,
	}

}
func (a *API) Handler() http.Handler {
	m := http.NewServeMux()

	m.HandleFunc("/api/v1/health", a.health)
	m.HandleFunc("/api/v1/trainers", a.trainers)
	m.HandleFunc("/api/v1/trainers/", a.trainer)
	m.HandleFunc("/api/v1/sessions", a.sessions)
	m.HandleFunc("/api/v1/sessions/", a.sessionRoutes)
	m.HandleFunc("/api/v1/lessons/", a.lesson)

	if a.learning != nil {
		m.HandleFunc(
			"/api/v1/learning/",
			a.learning.Handle,
		)
	}

	m.Handle(
		"/",
		http.FileServer(http.Dir("./web")),
	)

	return cors(m)
}
func cors(n http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-External-Platform")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		n.ServeHTTP(w, r)
	})
}
func jsonOut(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func (a *API) health(w http.ResponseWriter, r *http.Request) {
	jsonOut(w, 200, map[string]string{"status": "ok"})
}
func (a *API) trainers(w http.ResponseWriter, r *http.Request) {
	jsonOut(w, 200, map[string]any{"trainers": a.svc.Trainers()})
}
func (a *API) trainer(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/trainers/")
	t, e := a.svc.Trainer(id)
	if e != nil {
		jsonOut(w, 404, map[string]string{"error": e.Error()})
		return
	}
	jsonOut(w, 200, t)
}
func (a *API) sessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var in engine.CreateSessionInput
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		jsonOut(w, 400, map[string]string{"error": "invalid JSON"})
		return
	}
	x, e := a.svc.CreateSession(in)
	if e != nil {
		jsonOut(w, 400, map[string]string{"error": e.Error()})
		return
	}
	jsonOut(w, 201, x)
}
func (a *API) sessionRoutes(w http.ResponseWriter, r *http.Request) {
	p := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/sessions/"), "/"), "/")
	if len(p) == 0 || p[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := p[0]
	if len(p) == 1 && r.Method == http.MethodGet {
		x, e := a.svc.Session(id)
		if e != nil {
			jsonOut(w, 404, map[string]string{"error": e.Error()})
			return
		}
		jsonOut(w, 200, x)
		return
	}
	if len(p) == 2 && p[1] == "task" && r.Method == http.MethodGet {
		st, t, e := a.svc.CurrentTask(id)
		if e != nil {
			jsonOut(w, 404, map[string]string{"error": e.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"stage": st, "task": t})
		return
	}
	if len(p) == 2 && p[1] == "respond" && r.Method == http.MethodPost {
		var x domain.Response
		if json.NewDecoder(r.Body).Decode(&x) != nil {
			jsonOut(w, 400, map[string]string{"error": "invalid JSON"})
			return
		}
		x.SessionID = id
		ev, e := a.svc.Respond(id, x)
		if e != nil {
			jsonOut(w, 400, map[string]string{"error": e.Error()})
			return
		}
		jsonOut(w, 200, ev)
		return
	}
	if len(p) == 2 && p[1] == "progress" && r.Method == http.MethodGet {
		x, e := a.svc.Progress(id)
		if e != nil {
			jsonOut(w, 404, map[string]string{"error": e.Error()})
			return
		}
		jsonOut(w, 200, x)
		return
	}
	if len(p) == 2 && p[1] == "metrics" && r.Method == http.MethodGet {
		x, e := a.svc.Metrics(id)
		if e != nil {
			jsonOut(w, 404, map[string]string{"error": e.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"metrics": x})
		return
	}
	if len(p) == 2 && p[1] == "events" && r.Method == http.MethodGet {
		x, e := a.svc.Events(id)
		if e != nil {
			jsonOut(w, 404, map[string]string{"error": e.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"events": x})
		return
	}
	http.NotFound(w, r)
}

func (a *API) lesson(
	w http.ResponseWriter,
	r *http.Request,
) {
	id := strings.TrimPrefix(
		r.URL.Path,
		"/api/v1/lessons/",
	)

	if id == "" {
		jsonOut(
			w,
			http.StatusBadRequest,
			map[string]string{
				"error": "lesson id required",
			},
		)
		return
	}

	file := filepath.Join(
		a.contentDir,
		"lessons",
		"lesson-"+id+".json",
	)

	data, err := os.ReadFile(file)

	if err != nil {
		jsonOut(
			w,
			http.StatusNotFound,
			map[string]string{
				"error": "lesson not found",
			},
		)
		return
	}

	var lesson any

	if err := json.Unmarshal(
		data,
		&lesson,
	); err != nil {
		jsonOut(
			w,
			http.StatusInternalServerError,
			map[string]string{
				"error": "invalid lesson json",
			},
		)
		return
	}

	jsonOut(
		w,
		http.StatusOK,
		lesson,
	)
}
