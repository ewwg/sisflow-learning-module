package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ─── Форматы вопросов ────────────────────────────────────

type QuestionFile struct {
	Questions []Question `json:"questions"`
}

type Question struct {
	QuestionID     string       `json:"question_id"`
	FileName       string       `json:"file_name"`
	QuestionType   string       `json:"question_type"`
	SkillID        string       `json:"skill_id"`
	Concept        string       `json:"concept"`
	Difficulty     string       `json:"difficulty"`
	Interaction    string       `json:"interaction"`
	Prompt         string       `json:"prompt"`
	Answer         any          `json:"answer"`
	Distractors    []HotspotRef `json:"distractors,omitempty"`
	StyleMarkers   []string     `json:"style_markers,omitempty"`
	Basis          string       `json:"basis,omitempty"`
	Knowledge      string       `json:"knowledge_required,omitempty"`
	ReasoningSteps []string     `json:"reasoning_steps,omitempty"`
}

type HotspotRef struct {
	HotspotID string `json:"hotspot_id"`
	Target    string `json:"target"`
	WhyWrong  string `json:"why_wrong,omitempty"`
}

// ─── Форматы hotspots ────────────────────────────────────

type HotspotsDoc struct {
	SchemaVersion string    `json:"schema_version"`
	FileName      string    `json:"file_name"`
	Image         ImageInfo `json:"image"`
	Hotspots      []Hotspot `json:"hotspots"`
}

type ImageInfo struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type Hotspot struct {
	HotspotID  string   `json:"hotspot_id"`
	Target     string   `json:"target"`
	Status     string   `json:"status"`
	Confidence string   `json:"confidence"`
	Geometry   Geometry `json:"geometry"`
}

type Geometry struct {
	Type        string      `json:"type"`
	Coordinates [][]float64 `json:"-"`
}

// UnmarshalJSON поддерживает и polygon ([[x,y],...]) и point ([x,y]).
func (g *Geometry) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type        string `json:"type"`
		Coordinates any    `json:"coordinates"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	g.Type = raw.Type

	arr, ok := raw.Coordinates.([]any)
	if !ok {
		return fmt.Errorf("coordinates must be array")
	}

	if len(arr) > 0 {
		if _, isPair := arr[0].([]any); isPair {
			coords := make([][]float64, 0, len(arr))
			for _, item := range arr {
				pair, ok := item.([]any)
				if !ok || len(pair) < 2 {
					continue
				}
				x, _ := pair[0].(float64)
				y, _ := pair[1].(float64)
				coords = append(coords, []float64{x, y})
			}
			g.Coordinates = coords
			return nil
		}

		if len(arr) >= 2 {
			x, ok1 := arr[0].(float64)
			y, ok2 := arr[1].(float64)
			if ok1 && ok2 {
				g.Coordinates = [][]float64{{x, y}}
				return nil
			}
		}
	}

	return fmt.Errorf("unsupported coordinates format")
}

// ─── Bundle ──────────────────────────────────────────────
type CourseDef struct {
	ID          string           `json:"id"`
	Version     string           `json:"version"`
	Title       string           `json:"title"`
	Description string           `json:"description,omitempty"`
	Entry       string           `json:"entry"`
	Behavior    map[string]any   `json:"behavior,omitempty"`
	Units       []map[string]any `json:"units"`
}


type Bundle struct {
	Course     CourseDef                 `json:"course"`
	Screens    map[string]any            `json:"screens"`
	Contents   map[string]any            `json:"contents"`
	Exercises  map[string]any            `json:"exercises"`
	PhotoSlots map[string]map[string]any `json:"photo_slots"`
}

// ─── Индексация ──────────────────────────────────────────

type IndexedHotspot struct {
	FileName string
	Image    ImageInfo
	Hotspot  Hotspot
}

// ─── main ────────────────────────────────────────────────

func main() {
	if len(os.Args) < 4 {
		fmt.Fprintln(os.Stderr,
			"usage: hotspot-converter <questions-dir> <hotspots.json> <out.json>")
		os.Exit(2)
	}

	questionsDir := os.Args[1]
	hotspotsFile := os.Args[2]
	outFile := os.Args[3]

	questions, err := loadQuestions(questionsDir)
	if err != nil {
		fatal(err)
	}
	if len(questions) == 0 {
		fatal(fmt.Errorf("no questions in %s", questionsDir))
	}

	hotspotsByPhoto, err := loadHotspots(hotspotsFile)
	if err != nil {
		fatal(err)
	}

	hsIndex := make(map[string]IndexedHotspot)
	for fileName, doc := range hotspotsByPhoto {
		for _, h := range doc.Hotspots {
			key := fileName + ":" + h.HotspotID
			hsIndex[key] = IndexedHotspot{
				FileName: fileName,
				Image:    doc.Image,
				Hotspot:  h,
			}
		}
	}

	bundle, err := buildBundle(questions, hsIndex)
	if err != nil {
		fatal(err)
	}


	if err := writeBundleDir(outFile, bundle); err != nil {
		fatal(err)
	}

	fmt.Printf("wrote %s\n", outFile)
	fmt.Printf("  units:     %d\n", len(bundle.Course.Units))
	fmt.Printf("  contents:  %d\n", len(bundle.Contents))
	fmt.Printf("  exercises: %d\n", len(bundle.Exercises))
	fmt.Printf("  slots:     %d\n", len(bundle.PhotoSlots))


}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

// ─── Загрузка ────────────────────────────────────────────

func loadQuestions(dir string) ([]Question, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read dir %q: %w", dir, err)
	}

	var all []Question
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", path, err)
		}

		var qf QuestionFile
		if err := json.Unmarshal(data, &qf); err != nil {
			fmt.Printf("skipped %-40s (not a questions file)\n", e.Name())
			continue
		}
		if len(qf.Questions) == 0 {
			fmt.Printf("skipped %-40s (no questions)\n", e.Name())
			continue
		}

		all = append(all, qf.Questions...)
		fmt.Printf("loaded  %-40s %d questions\n", e.Name(), len(qf.Questions))
	}

	sort.Slice(all, func(i, j int) bool {
		return all[i].QuestionID < all[j].QuestionID
	})

	return all, nil
}

func loadHotspots(path string) (map[string]HotspotsDoc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read hotspots %q: %w", path, err)
	}

	var docs []HotspotsDoc
	if err := json.Unmarshal(data, &docs); err != nil {
		return nil, fmt.Errorf("decode hotspots %q: %w", path, err)
	}

	result := make(map[string]HotspotsDoc, len(docs))
	for _, d := range docs {
		result[d.FileName] = d
	}
	return result, nil
}

// ─── Сборка bundle ───────────────────────────────────────

func buildBundle(
	questions []Question,
	hsIndex map[string]IndexedHotspot,
) (*Bundle, error) {

	slots := make(map[string]map[string]any)
	for _, q := range questions {
		photoID := photoIDFromFileName(q.FileName)
		if photoID == "" {
			continue
		}
		if _, exists := slots["photo-"+photoID]; exists {
			continue
		}
		slots["photo-"+photoID] = map[string]any{
			"role": "lesson",
			"code": photoID,
		}
	}

	screens := map[string]any{
		"scr-locate":       locateScreen(),
		"scr-locate-multi": locateMultiScreen(),
	}

	contents := make(map[string]any)
	exercises := make(map[string]any)
	units := make([]map[string]any, 0, len(questions))

	for i, q := range questions {
		unitID := "u-" + q.QuestionID
		nextID := ""
		if i+1 < len(questions) {
			nextID = "u-" + questions[i+1].QuestionID
		}

		refs := extractAnswerRefs(q.Answer)
		if len(refs) == 0 {
			return nil, fmt.Errorf(
				"question %s: empty answer", q.QuestionID)
		}

		correctZones := make([]map[string]any, 0, len(refs))
		highlights := make([]map[string]any, 0, len(refs))
		hasCorrect := false

		// Правильные зоны.
		for _, ref := range refs {
			entry, ok := hsIndex[q.FileName+":"+ref.HotspotID]
			if !ok {
				return nil, fmt.Errorf(
					"question %s: hotspot %s not found for %s",
					q.QuestionID, ref.HotspotID, q.FileName)
			}
			rect, err := normalize(entry.Hotspot, entry.Image)
			if err != nil {
				return nil, fmt.Errorf(
					"question %s: %w", q.QuestionID, err)
			}
			correctZones = append(correctZones, map[string]any{
				"id":      entry.Hotspot.HotspotID,
				"shape":   "rect",
				"x":       rect.X,
				"y":       rect.Y,
				"w":       rect.W,
				"h":       rect.H,
				"correct": true,
			})
			highlights = append(highlights, map[string]any{
				"x": rect.X, "y": rect.Y,
				"w": rect.W, "h": rect.H,
			})
			hasCorrect = true
		}

		// Дистракторы.
		for _, d := range q.Distractors {
			entry, ok := hsIndex[q.FileName+":"+d.HotspotID]
			if !ok {
				continue
			}
			rect, err := normalize(entry.Hotspot, entry.Image)
			if err != nil {
				continue
			}
			correctZones = append(correctZones, map[string]any{
				"id":       entry.Hotspot.HotspotID,
				"shape":    "rect",
				"x":        rect.X,
				"y":        rect.Y,
				"w":        rect.W,
				"h":        rect.H,
				"correct":  false,
				"whyWrong": d.WhyWrong,
			})
		}

		if !hasCorrect {
			return nil, fmt.Errorf(
				"question %s: no correct zones", q.QuestionID)
		}

		var (
			screen string
			mode   string
		)
		switch q.Interaction {
		case "hotspot_click":
			screen = "scr-locate"
			mode = "locate"
		case "hotspot_click_multi":
			screen = "scr-locate-multi"
			mode = "locate_multi"
		default:
			return nil, fmt.Errorf(
				"question %s: unknown interaction %q",
				q.QuestionID, q.Interaction)
		}

		photoID := photoIDFromFileName(q.FileName)
		slot := "@photo-" + photoID
		contentID := "c-" + q.QuestionID
		exerciseID := "ex-" + q.QuestionID

		contents[contentID] = map[string]any{
			"id": contentID, "version": "1.0",
			"data": map[string]any{
				"title":      "Локация",
				"prompt":     q.Prompt,
				"photo":      slot,
				"highlights": highlights,
				"reasoning":  q.ReasoningSteps,
				"nextLabel":  "Дальше",
			},
		}

		exercises[exerciseID] = map[string]any{
			"id": exerciseID, "version": "1.0",
			"type":           "image_hotspot",
			"operation":      q.QuestionType,
			"mode":           mode,
			"hotspots":       correctZones,
			"basis":          q.Basis,
			"successMessage": "Молодец. Верно!",
		}

		units = append(units, map[string]any{
			"id": unitID, "type": "exercise",
			"screen": screen, "content": contentID, "exercise": exerciseID,
			"next":      nilIfEmpty(nextID),
			"onCorrect": nilIfEmpty(nextID),
		})
	}

	entry := ""
	if len(units) > 0 {
		entry, _ = units[0]["id"].(string)
	}
	return &Bundle{
		Course: CourseDef{
			ID:          "hotspot-001-020",
			Version:     "1.0",
			Title:       "Hotspot-тренажёр",
			Description: "37 вопросов на локацию и идентификацию деталей",
			Entry:       entry,
			Behavior: map[string]any{
				"mode":           "practice",
				"allowSkip":      true,
				"allowHint":      true,
				"allowRetry":     true,
				"maxAttempts":    0,
				"showWhyWrong":   true,
				"showBasis":      true,
				"successMessage": "Молодец. Верно!",
			},
			Units: units,
		},
		Screens:    screens,
		Contents:   contents,
		Exercises:  exercises,
		PhotoSlots: slots,
	}, nil

}
func writeBundleDir(dir string, bundle *Bundle) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("mkdir %q: %w", dir, err)
	}

	// 1. default.json — весь bundle без behavior-полей в course.
	if err := writeJSON(filepath.Join(dir, "default.json"), bundle); err != nil {
		return err
	}

	// 2. course.behavior.json — только course.behavior.
	courseBehavior := bundle.Course.Behavior
	if courseBehavior == nil {
		courseBehavior = map[string]any{}
	}
	if err := writeJSON(
		filepath.Join(dir, "course.behavior.json"),
		courseBehavior,
	); err != nil {
		return err
	}

	// 3. units.behavior.json — map unit_id → behavior.
	unitsBehavior := map[string]any{}
	for _, u := range bundle.Course.Units {
		id, _ := u["id"].(string)
		if id == "" {
			continue
		}
		if b, ok := u["behavior"].(map[string]any); ok && len(b) > 0 {
			unitsBehavior[id] = b
		}
	}
	if err := writeJSON(
		filepath.Join(dir, "units.behavior.json"),
		unitsBehavior,
	); err != nil {
		return err
	}

	return nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %q: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("write %q: %w", path, err)
	}
	return nil
}
// ─── helpers ─────────────────────────────────────────────

func extractAnswerRefs(answer any) []HotspotRef {
	switch v := answer.(type) {
	case map[string]any:
		id, _ := v["hotspot_id"].(string)
		tgt, _ := v["target"].(string)
		if id == "" {
			return nil
		}
		return []HotspotRef{{HotspotID: id, Target: tgt}}

	case []any:
		out := make([]HotspotRef, 0, len(v))
		for _, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id, _ := m["hotspot_id"].(string)
			tgt, _ := m["target"].(string)
			if id == "" {
				continue
			}
			out = append(out, HotspotRef{HotspotID: id, Target: tgt})
		}
		return out
	}
	return nil
}

func photoIDFromFileName(name string) string {
	name = strings.TrimSuffix(name, ".jpg")
	name = strings.TrimSuffix(name, ".jpeg")
	name = strings.TrimSuffix(name, ".png")
	return name
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ─── geometry → rect [0..1] ──────────────────────────────

type Rect struct {
	X, Y, W, H float64
}

func normalize(h Hotspot, img ImageInfo) (Rect, error) {
	if img.Width == 0 || img.Height == 0 {
		return Rect{}, fmt.Errorf("image has no size")
	}

	switch h.Geometry.Type {
	case "polygon", "point":
		if len(h.Geometry.Coordinates) == 0 {
			return Rect{}, fmt.Errorf("no coordinates")
		}

		if h.Geometry.Type == "point" {
			px := h.Geometry.Coordinates[0][0]
			py := h.Geometry.Coordinates[0][1]
			const size = 0.04
			return Rect{
				X: px/float64(img.Width) - size/2,
				Y: py/float64(img.Height) - size/2,
				W: size,
				H: size,
			}, nil
		}

		minX, minY := h.Geometry.Coordinates[0][0], h.Geometry.Coordinates[0][1]
		maxX, maxY := minX, minY
		for _, pt := range h.Geometry.Coordinates {
			if len(pt) < 2 {
				continue
			}
			if pt[0] < minX {
				minX = pt[0]
			}
			if pt[0] > maxX {
				maxX = pt[0]
			}
			if pt[1] < minY {
				minY = pt[1]
			}
			if pt[1] > maxY {
				maxY = pt[1]
			}
		}
		return Rect{
			X: minX / float64(img.Width),
			Y: minY / float64(img.Height),
			W: (maxX - minX) / float64(img.Width),
			H: (maxY - minY) / float64(img.Height),
		}, nil
	}

	return Rect{}, fmt.Errorf("unsupported geometry %q", h.Geometry.Type)
}

// ─── Screens ─────────────────────────────────────────────

func locateScreen() map[string]any {
	return map[string]any{
		"id": "scr-locate", "version": "1.0",
		"layout": map[string]any{"type": "stack", "gap": "18px"},
		"elements": []map[string]any{
			{"id": "title", "type": "heading", "props": map[string]any{"level": 2}},
			{"id": "task", "type": "image_hotspot"},
			{"id": "next", "type": "button", "props": map[string]any{"variant": "primary"}},
		},
		"bindings": []map[string]any{
			{"element": "title", "property": "text", "source": "data.title", "required": true},
			{"element": "task", "property": "prompt", "source": "data.prompt", "required": true},
			{"element": "task", "property": "src", "source": "data.photo", "required": true},
			{"element": "task", "property": "highlights", "source": "data.highlights"},
			{"element": "task", "property": "reasoning", "source": "data.reasoning"},
			{"element": "next", "property": "label", "source": "data.nextLabel", "default": "Дальше"},
			{"element": "next", "property": "action", "source": "data.nextAction", "default": "next"},
		},
	}
}

func locateMultiScreen() map[string]any {
	s := locateScreen()
	s["id"] = "scr-locate-multi"
	return s
}

