package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/sisflow/learning-module/internal/photorepo"
)

type PracticeHandler struct {
	Repo *photorepo.Repo
	UserOperationAuthorizer LearningResourceAuthorizer
}

func NewPracticeHandler(repo *photorepo.Repo) *PracticeHandler {
	return &PracticeHandler{Repo: repo}
}

func (h *PracticeHandler) Handle(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.list(w, r)
	case http.MethodPost, http.MethodPut:
		h.save(w, r)
	case http.MethodDelete:
		h.delete(w, r)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *PracticeHandler) list(w http.ResponseWriter, r *http.Request) {
	topics, err := h.Repo.GetPracticeTopics()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if h.UserOperationAuthorizer == nil {
		http.Error(w, "learning resource AuthorizationService is unavailable", http.StatusServiceUnavailable)
		return
	}
	filtered := make([]photorepo.PracticeTopic, 0, len(topics))
	for _, topic := range topics {
		allowedExercises := make([]photorepo.PracticeExercise, 0, len(topic.Exercises))
		for _, exercise := range topic.Exercises {
			decision, authErr := h.UserOperationAuthorizer.AuthorizeUserOperation(r.Context(), "exercise.read", "exercise", exercise.ID)
			if authErr != nil {
				http.Error(w, "learning resource authorization could not be evaluated", http.StatusServiceUnavailable)
				return
			}
			if decision.Outcome == "allowed" {
				allowedExercises = append(allowedExercises, exercise)
			}
		}
		if len(allowedExercises) == 0 {
			continue
		}
		topic.Exercises = allowedExercises
		filtered = append(filtered, topic)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"topics": filtered})
}

func (h *PracticeHandler) save(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type     string          `json:"type"` // "topic" or "exercise"
		ID       string          `json:"id"`
		TopicID  string          `json:"topic_id,omitempty"`
		Title    string          `json:"title,omitempty"`
		Desc     string          `json:"description,omitempty"`
		Format   string          `json:"format,omitempty"`
		Level    int             `json:"level,omitempty"` // <--- ДОБАВИТЬ
		Slots    json.RawMessage `json:"slots,omitempty"`
		Content  json.RawMessage `json:"content,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if req.Type == "topic" {
		err := h.Repo.SaveTopic(photorepo.PracticeTopic{
			ID: req.ID, Title: req.Title, Description: req.Desc, Slots: req.Slots,
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	} else if req.Type == "exercise" {
		err := h.Repo.SaveExercise(photorepo.PracticeExercise{
			ID: req.ID, Format: req.Format,	Level:   req.Level,   // <--- ДОБАВИТЬ
			 Content: req.Content,
		}, req.TopicID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	} else {
		http.Error(w, "Unknown type", http.StatusBadRequest)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"ok": true}`))
}

func (h *PracticeHandler) delete(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/practice/")
	if id == "" {
		http.Error(w, "ID required", http.StatusBadRequest)
		return
	}
	
	// Если передан ?type=topic, удаляем тему, иначе упражнение
	if r.URL.Query().Get("type") == "topic" {
		h.Repo.DeleteTopic(id)
	} else {
		h.Repo.DeleteExercise(id)
	}
	
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"ok": true}`))
}
// Добавь этот метод в PracticeHandler
func (h *PracticeHandler) HandleBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Cannot read body", http.StatusBadRequest)
		return
	}

	var req struct {
		Topics []struct {
			ID          string          `json:"id"`
			Title       string          `json:"title"`
			Description string          `json:"description"`
			Slots       json.RawMessage `json:"slots"`
			Exercises   []struct {
				ID      string          `json:"id"`
				Format  string          `json:"format"`
				Level   int             `json:"level"` // <--- ДОБАВИТЬ СЮДА
				Content json.RawMessage `json:"content"`
			} `json:"exercises"`
		} `json:"topics"`
	}

	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	for _, t := range req.Topics {
		// Сохраняем тему
		err := h.Repo.SaveTopic(photorepo.PracticeTopic{
			ID: t.ID, Title: t.Title, Description: t.Description, Slots: t.Slots,
		})
		if err != nil {
			http.Error(w, "DB error topic: "+err.Error(), http.StatusInternalServerError)
			return
		}


					// Сохраняем упражнения для этой темы
			for _, ex := range t.Exercises {
				err := h.Repo.SaveExercise(photorepo.PracticeExercise{
					ID: ex.ID, Format: ex.Format, Level: ex.Level, Content: ex.Content, // <--- И СЮДА
				}, t.ID)

			if err != nil {
				http.Error(w, "DB error exercise: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"ok": true}`))
}