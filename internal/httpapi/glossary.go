package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/sisflow/learning-module/internal/photorepo"
)

type GlossaryHandler struct {
	GlossaryPath string
	Repo         *photorepo.Repo

	mu    sync.Mutex
	cache *glossaryCache
}

type glossaryCache struct {
	loadedAt time.Time
	data     *glossaryResponse
}

type glossaryResponse struct {
	Version    string                 `json:"version"`
	Categories []glossaryCategory     `json:"categories"`
	Terms      []glossaryTermResolved `json:"terms"`
}

type glossaryCategory struct {
	ID      string `json:"id"`
	TitleRu string `json:"title_ru"`
	TitleEn string `json:"title_en"`
	Count   int    `json:"count"`
}

type glossaryTermResolved struct {
	ID           string   `json:"id"`
	Category     string   `json:"category"`
	LabelRu      string   `json:"label_ru"`
	LabelEn      string   `json:"label_en"`
	SynonymsRu   []string `json:"synonyms_ru,omitempty"`
	DefinitionRu string   `json:"definition_ru"`
	DefinitionEn string   `json:"definition_en"`
	Photos       []string `json:"photos"`
}

type glossaryFile struct {
	Version    string `json:"version"`
	Categories []struct {
		ID      string `json:"id"`
		TitleRu string `json:"title_ru"`
		TitleEn string `json:"title_en"`
	} `json:"categories"`
	Terms []struct {
		ID           string   `json:"id"`
		Category     string   `json:"category"`
		Concept      string   `json:"concept"`
		Value        string   `json:"value"`
		LabelRu      string   `json:"label_ru"`
		LabelEn      string   `json:"label_en"`
		SynonymsRu   []string `json:"synonyms_ru,omitempty"`
		DefinitionRu string   `json:"definition_ru"`
		DefinitionEn string   `json:"definition_en"`
	} `json:"terms"`
}

var conceptToTagPrefix = map[string]string{
	"garment_category":          "main_cat",
	"construction_neckline":     "neckline",
	"construction_sleeves":      "sleeves",
	"construction_waist_design": "waist_design",
	"construction_hem":          "hem",
	"construction_collar":       "collar",
	"material":                  "material",
	"silhouette_shape":          "shape",
	"silhouette_emphasis":       "silhouette",
	"fit":                       "fit",
	"color_temperature":         "color_temp",
	"color_depth":               "color_depth",
	"color_saturation":          "color_sat",
	"smoothness":                "smoothness",
	"sheen":                     "finish",
	"transparency":              "transparency",
}

func NewGlossaryHandler(
	glossaryPath string,
	db *sql.DB,
	basePath string,
	urlPrefix string,
) *GlossaryHandler {
	return &GlossaryHandler{
		GlossaryPath: glossaryPath,
		Repo:         photorepo.New(db, basePath, urlPrefix),
	}
}

func (h *GlossaryHandler) Handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	resp, err := h.build()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (h *GlossaryHandler) build() (*glossaryResponse, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	const ttl = 5 * time.Minute
	if h.cache != nil && time.Since(h.cache.loadedAt) < ttl {
		return h.cache.data, nil
	}

	var gf glossaryFile
	b, err := os.ReadFile(h.GlossaryPath)
	if err != nil {
		return nil, fmt.Errorf("read glossary: %w", err)
	}
	if err := json.Unmarshal(b, &gf); err != nil {
		return nil, fmt.Errorf("decode glossary: %w", err)
	}

	const photosPerTerm = 3
	terms := make([]glossaryTermResolved, 0, len(gf.Terms))
	catCount := make(map[string]int)

	for _, t := range gf.Terms {
		prefix := conceptToTagPrefix[t.Concept]
		if prefix == "" {
			continue
		}
		if t.Value == "unknown" || t.Value == "" {
			continue
		}
		tag := prefix + ":" + t.Value

		photos, err := h.Repo.ByTag(tag, photosPerTerm)
		if err != nil {
			return nil, fmt.Errorf("query tag %q: %w", tag, err)
		}
		if len(photos) == 0 {
			continue
		}

		catCount[t.Category]++

		terms = append(terms, glossaryTermResolved{
			ID:           t.ID,
			Category:     t.Category,
			LabelRu:      t.LabelRu,
			LabelEn:      t.LabelEn,
			SynonymsRu:   t.SynonymsRu,
			DefinitionRu: t.DefinitionRu,
			DefinitionEn: t.DefinitionEn,
			Photos:       photos,
		})
	}

	cats := make([]glossaryCategory, 0, len(gf.Categories))
	for _, c := range gf.Categories {
		cats = append(cats, glossaryCategory{
			ID:      c.ID,
			TitleRu: c.TitleRu,
			TitleEn: c.TitleEn,
			Count:   catCount[c.ID],
		})
	}

	resp := &glossaryResponse{
		Version:    gf.Version,
		Categories: cats,
		Terms:      terms,
	}
	h.cache = &glossaryCache{loadedAt: time.Now(), data: resp}
	return resp, nil
}
