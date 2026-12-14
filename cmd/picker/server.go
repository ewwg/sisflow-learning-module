package main

import (
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"

	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

//go:embed index.html
var indexHTML []byte

type PickerServer struct {
	coursePath string
	materials  learningruntime.MaterialRepository

	mu     sync.Mutex
	bundle *learningruntime.CourseBundle

	http *http.ServeMux
}

func NewPickerServer(
	coursePath string,
	bundle *learningruntime.CourseBundle,
	materials learningruntime.MaterialRepository,
) *PickerServer {
	s := &PickerServer{
		coursePath: coursePath,
		bundle:     bundle,
		materials:  materials,
		http:       http.NewServeMux(),
	}
	s.http.HandleFunc("/", s.handleIndex)
	s.http.HandleFunc("/api/slots", s.handleSlots)
	s.http.HandleFunc("/api/candidates", s.handleCandidates)
	s.http.HandleFunc("/api/pick", s.handlePick)
	s.http.HandleFunc("/api/save", s.handleSave)
	return s
}

func (s *PickerServer) ListenAndServe(addr string) error {
	return http.ListenAndServe(addr, s.http)
}

func (s *PickerServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

type slotInfo struct {
	Name    string                      `json:"name"`
	Query   learningruntime.PhotoQuery  `json:"query"`
	Current string                      `json:"current"`
}

func (s *PickerServer) handleSlots(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make([]slotInfo, 0, len(s.bundle.PhotoSlots))
	for name, q := range s.bundle.PhotoSlots {
		result = append(result, slotInfo{
			Name:    name,
			Query:   q,
			Current: q.Code,
		})
	}

	writeJSON(w, result)
}

type candidateInfo struct {
	Code  string `json:"code"`
	Asset string `json:"asset"`
	Title string `json:"title"`
}

func (s *PickerServer) handleCandidates(w http.ResponseWriter, r *http.Request) {
	slotName := r.URL.Query().Get("slot")
	if slotName == "" {
		http.Error(w, "slot required", http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	query, ok := s.bundle.PhotoSlots[slotName]
	s.mu.Unlock()

	if !ok {
		http.Error(w, "slot not found", http.StatusNotFound)
		return
	}

	// Временно снимаем фиксацию, чтобы получить разные кандидаты.
	query.Code = ""

	candidates := make([]candidateInfo, 0, 6)
	seen := map[string]bool{}

	for i := 0; i < 40 && len(candidates) < 6; i++ {
		m, err := s.materials.FindOne(query, nil)
		if err != nil {
			break
		}
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		candidates = append(candidates, candidateInfo{
			Code:  m.ID,
			Asset: m.Asset,
			Title: m.Title,
		})
	}

	writeJSON(w, candidates)
}

type pickRequest struct {
	Slot string `json:"slot"`
	Code string `json:"code"`
}

func (s *PickerServer) handlePick(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	var req pickRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	q, ok := s.bundle.PhotoSlots[req.Slot]
	if !ok {
		s.mu.Unlock()
		http.Error(w, "slot not found", http.StatusNotFound)
		return
	}
	q.Code = req.Code
	s.bundle.PhotoSlots[req.Slot] = q
	s.mu.Unlock()

	writeJSON(w, map[string]string{"status": "ok"})
}

func (s *PickerServer) handleSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	s.mu.Lock()
	data, err := json.MarshalIndent(s.bundle, "", "  ")
	s.mu.Unlock()

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := os.WriteFile(s.coursePath, data, 0644); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	log.Printf("saved %s", s.coursePath)
	writeJSON(w, map[string]string{"status": "saved"})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}