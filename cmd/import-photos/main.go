package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "github.com/lib/pq"
	"github.com/sisflow/learning-module/internal/normalize"
)

// ─── Analysis ────────────────────────────────────────

type Analysis struct {
	SchemaVersion string `json:"schema_version"`
	FileName      string `json:"file_name"`
	IsMultiPerson bool   `json:"is_multi_person"`

	PhotoAspects struct {
		Scene struct {
			LocationType string `json:"location_type"`
		} `json:"scene"`
		Composition struct {
			Framing string `json:"framing"`
		} `json:"composition"`
	} `json:"photo_aspects"`

	StyleClassification struct {
		PrimaryCategory string `json:"primary_category"`
		Confidence      string `json:"confidence"`
	} `json:"style_classification"`

	FormalityLevel string `json:"formality_level"`

	OutfitFormula struct {
		SilhouetteShape string `json:"silhouette_shape"`
	} `json:"outfit_formula"`

	Subjects []struct {
		SubjectType string `json:"subject_type"`

		Person *struct {
			Pose struct {
				BodyPosition string `json:"body_position"`
				Orientation  string `json:"orientation"`
			} `json:"pose"`
		} `json:"person,omitempty"`

		Garment *struct {
			Identification struct {
				Category string `json:"category"`
				Type     string `json:"type"`
			} `json:"identification"`
			Appearance struct {
				Colors struct {
					Primary string `json:"primary"`
				} `json:"colors"`
				Material struct {
					Value string `json:"value"`
				} `json:"material"`
				Finish string `json:"finish"`
			} `json:"appearance"`
			ColorAnalysis struct {
				Temperature string `json:"temperature"`
				Depth       string `json:"depth"`
				Saturation  string `json:"saturation"`
			} `json:"color_analysis"`
			SurfaceAnalysis struct {
				Smoothness   string `json:"smoothness"`
				Transparency string `json:"transparency"`
			} `json:"surface_analysis"`
			Fit          string `json:"fit"`
			Construction struct {
				Silhouette struct{ Value string `json:"value"` } `json:"silhouette"`
				Length     struct{ Value string `json:"value"` } `json:"length"`
				Waist      struct{ Value string `json:"value"` } `json:"waist_design"`
				Neckline   struct{ Value string `json:"value"` } `json:"neckline"`
				Sleeves    struct{ Value string `json:"value"` } `json:"sleeves"`
				Hem        struct{ Value string `json:"value"` } `json:"hem"`
				Collar     struct{ Value string `json:"value"` } `json:"collar"`
			} `json:"construction"`
		} `json:"garment,omitempty"`

		Accessory *struct {
			Identification struct {
				Category string `json:"category"`
				Type     string `json:"type"`
			} `json:"identification"`
			Appearance struct {
				Colors struct {
					Primary string `json:"primary"`
				} `json:"colors"`
				Material struct {
					Value string `json:"value"`
				} `json:"material"`
				Finish string `json:"finish"`
			} `json:"appearance"`
		} `json:"accessory,omitempty"`
	} `json:"subjects"`
}

// ─── main ────────────────────────────────────────────

func main() {
	var (
		jsonsDir   = flag.String("jsons", "", "папка с JSON (обязательно)")
		photosDir  = flag.String("photos", "", "папка с JPG (обязательно)")
		source     = flag.String("source", "", "источник, напр. clothing-described")
		role       = flag.String("role", "lesson", "role для всех фото")
		codePrefix = flag.String("code-prefix", "", "префикс для code")
		dbURL      = flag.String("db", "", "DSN (по умолчанию из DATABASE_URL)")
		upsert     = flag.Bool("upsert", true, "обновлять существующие по code")
		dryRun     = flag.Bool("dry-run", false, "только показать, не писать в БД")
		limit      = flag.Int("limit", 0, "ограничить число файлов")
	)
	flag.Parse()

	if *jsonsDir == "" || *photosDir == "" {
		flag.Usage()
		log.Fatal("--jsons и --photos обязательны")
	}
	if *dbURL == "" {
		*dbURL = os.Getenv("DATABASE_URL")
	}
	if *dbURL == "" && !*dryRun {
		log.Fatal("нет DSN: укажи --db или DATABASE_URL")
	}

	jpgIndex, err := buildJPGIndex(*photosDir)
	if err != nil {
		log.Fatalf("scan photos: %v", err)
	}
	log.Printf("JPG найдено: %d (в %s)", len(jpgIndex), *photosDir)

	jsonFiles, err := collectJSONs(*jsonsDir)
	if err != nil {
		log.Fatalf("scan jsons: %v", err)
	}
	log.Printf("JSON найдено: %d (в %s)", len(jsonFiles), *jsonsDir)

	if *limit > 0 && len(jsonFiles) > *limit {
		jsonFiles = jsonFiles[:*limit]
		log.Printf("ограничение --limit=%d", *limit)
	}

	var db *sql.DB
	if !*dryRun {
		db, err = sql.Open("postgres", *dbURL)
		if err != nil {
			log.Fatalf("open db: %v", err)
		}
		defer db.Close()
		if err := db.Ping(); err != nil {
			log.Fatalf("ping db: %v", err)
		}
		log.Printf("БД подключена")
	}

	log.Printf("source=%q role=%q prefix=%q upsert=%v dry-run=%v",
		*source, *role, *codePrefix, *upsert, *dryRun)

	var imported, updated, skippedNoJPG, skippedNoChange, failed int
	var missingJSONs []string

	for i, jPath := range jsonFiles {
		base := strings.TrimSuffix(filepath.Base(jPath), filepath.Ext(jPath))
		code := *codePrefix + base

		jpgPath, ok := jpgIndex[base]
		if !ok {
			log.Printf("  [%d/%d] %s: нет JPG с basename %q", i+1, len(jsonFiles), base, base)
			missingJSONs = append(missingJSONs, base)
			skippedNoJPG++
			continue
		}

		analysis, err := parseAnalysis(jPath)
		if err != nil {
			log.Printf("  [%d/%d] %s: parse: %v", i+1, len(jsonFiles), base, err)
			failed++
			continue
		}

		tags := buildTags(analysis)
		scoreP := computeScorePerson(analysis)
		scoreG := computeScoreGarment(analysis)

		if *dryRun {
			log.Printf("  [%d/%d] %s → %s  tags=%d  p=%.1f g=%.1f",
				i+1, len(jsonFiles), code, filepath.Base(jpgPath), len(tags), scoreP, scoreG)
			log.Printf("      %v", tags)
			continue
		}

		analysisJSON, _ := json.Marshal(analysis)

		exists, err := photoExists(db, code)
		if err != nil {
			log.Printf("  [%d/%d] %s: exists: %v", i+1, len(jsonFiles), code, err)
			failed++
			continue
		}

		if exists {
			if !*upsert {
				skippedNoChange++
				continue
			}
			if err := updatePhoto(db, code, jpgPath, *source, *role, analysisJSON, tags, scoreP, scoreG); err != nil {
				log.Printf("  [%d/%d] %s: update: %v", i+1, len(jsonFiles), code, err)
				failed++
				continue
			}
			updated++
		} else {
			if err := insertPhoto(db, code, jpgPath, *source, *role, analysisJSON, tags, scoreP, scoreG); err != nil {
				log.Printf("  [%d/%d] %s: insert: %v", i+1, len(jsonFiles), code, err)
				failed++
				continue
			}
			imported++
		}

		if (imported+updated) > 0 && (imported+updated)%50 == 0 {
			log.Printf("  прогресс: imported=%d updated=%d skipped=%d failed=%d",
				imported, updated, skippedNoJPG+skippedNoChange, failed)
		}
	}

	log.Printf("")
	log.Printf("ГОТОВО:")
	log.Printf("  imported:       %d", imported)
	log.Printf("  updated:        %d", updated)
	log.Printf("  skipped (no jpg):%d", skippedNoJPG)
	log.Printf("  skipped (upsert off):%d", skippedNoChange)
	log.Printf("  failed:         %d", failed)

	if len(missingJSONs) > 0 {
		log.Printf("")
		log.Printf("НЕТ JPG для %d JSON:", len(missingJSONs))
		for _, name := range missingJSONs {
			log.Printf("  - %s", name)
		}
	}
}

// ─── scan ────────────────────────────────────────────

func buildJPGIndex(root string) (map[string]string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		absRoot = root
	}

	idx := map[string]string{}
	err = filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
			return nil
		}
		base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		if _, dup := idx[base]; dup {
			log.Printf("  ⚠ дубликат basename %q: %s (первый оставлен)", base, p)
			return nil
		}
		idx[base] = p
		return nil
	})
	return idx, err
}

func collectJSONs(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".json") {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

func parseAnalysis(path string) (*Analysis, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var a Analysis
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, err
	}
	if a.FileName == "" && len(a.Subjects) == 0 {
		return nil, fmt.Errorf("not a photo JSON (no file_name, no subjects)")
	}
	return &a, nil
}

// ─── tags ────────────────────────────────────────────

func buildTags(a *Analysis) []string {
	set := map[string]bool{}

	add := func(field normalize.Field, value string) {
		if value == "" {
			return
		}
		canon := normalize.Value(field, value)
		if canon == "" || normalize.IsSkip(canon) {
			return
		}
		set[string(field)+":"+canon] = true
	}

	addRaw := func(prefix, value string) {
		if value == "" {
			return
		}
		v := strings.ToLower(strings.TrimSpace(value))
		v = strings.ReplaceAll(v, " ", "_")
		set[prefix+":"+v] = true
	}

	addRaw("scene", a.PhotoAspects.Scene.LocationType)
	addRaw("style", a.StyleClassification.PrimaryCategory)
	addRaw("form",  a.FormalityLevel)
	add(normalize.FieldOutfitShape, a.OutfitFormula.SilhouetteShape)

	// main_cat — первая вещь или аксессуар.
	// main_cat / main_type / main_subtype — первая вещь.
	for _, s := range a.Subjects {
		if s.SubjectType == "garment" && s.Garment != nil {
			g := s.Garment
			if cat := g.Identification.Category; cat != "" && cat != "unknown" {
				addRaw("main_cat", cat)
			}
			add("main_type", g.Identification.Type)
			addRaw("main_subtype", g.Identification.Type)
			break
		}
		if s.SubjectType == "accessory" && s.Accessory != nil {
			addRaw("main_cat", "accessory")
			addRaw("main_subtype", s.Accessory.Identification.Type)
			break
		}
	}

	// Обработка garment.
	for _, s := range a.Subjects {
		if s.SubjectType != "garment" || s.Garment == nil {
			continue
		}
		g := s.Garment
		addRaw("cat",   g.Identification.Category)
		addRaw("color", g.Appearance.Colors.Primary)
		addRaw("subtype", g.Identification.Type)   // ← сырой подтип

		add(normalize.FieldType,       g.Identification.Type)
		add(normalize.FieldMaterial,   g.Appearance.Material.Value)
		add(normalize.FieldFinish,     g.Appearance.Finish)
		add(normalize.FieldSilhouette, g.Construction.Silhouette.Value)
		add(normalize.FieldLength,     g.Construction.Length.Value)
		add(normalize.FieldWaist,      g.Construction.Waist.Value)
		add(normalize.FieldNeckline,   g.Construction.Neckline.Value)
		add(normalize.FieldSleeves,    g.Construction.Sleeves.Value)
		add(normalize.FieldHem,        g.Construction.Hem.Value)
		add(normalize.FieldCollar,     g.Construction.Collar.Value)

		add(normalize.FieldColorTemp,    g.ColorAnalysis.Temperature)
		add(normalize.FieldColorDepth,   g.ColorAnalysis.Depth)
		add(normalize.FieldColorSat,     g.ColorAnalysis.Saturation)
		add(normalize.FieldSmoothness,   g.SurfaceAnalysis.Smoothness)
		add(normalize.FieldTransparency, g.SurfaceAnalysis.Transparency)
		add(normalize.FieldFit,          g.Fit)
	}

	// Обработка аксессуаров.
	for _, s := range a.Subjects {
		if s.SubjectType != "accessory" || s.Accessory == nil {
			continue
		}
		acc := s.Accessory
		addRaw("cat",   "accessory")
		addRaw("color", acc.Appearance.Colors.Primary)
		addRaw("subtype", acc.Identification.Type)   // ← сырой подтип

		add(normalize.FieldMaterial, acc.Appearance.Material.Value)
		add(normalize.FieldFinish,   acc.Appearance.Finish)
	}

	out := make([]string, 0, len(set))
	for t := range set {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// ─── scores ──────────────────────────────────────────

func computeScorePerson(a *Analysis) float64 {
	var s float64

	switch strings.ToLower(a.PhotoAspects.Scene.LocationType) {
	case "studio":
		s += 3
	case "outdoor":
		s -= 3
	}

	if a.IsMultiPerson {
		s -= 3
	} else {
		s += 2
	}

	framing := strings.ToLower(a.PhotoAspects.Composition.Framing)
	switch {
	case strings.Contains(framing, "full body"), strings.Contains(framing, "full-body"):
		s += 5
	case strings.Contains(framing, "three-quarter"), strings.Contains(framing, "three quarter"):
		s += 2
	case strings.Contains(framing, "garment-only"), strings.Contains(framing, "flat lay"):
		s -= 10
	case strings.Contains(framing, "close-up"):
		s -= 2
	}

	for _, sub := range a.Subjects {
		if sub.Person == nil {
			continue
		}
		switch strings.ToLower(sub.Person.Pose.BodyPosition) {
		case "seated", "sitting":
			s -= 6
		}
		orient := strings.ToLower(sub.Person.Pose.Orientation)
		if strings.Contains(orient, "back") || strings.Contains(orient, "rear") {
			s -= 2
		}
	}

	switch strings.ToLower(a.StyleClassification.Confidence) {
	case "high":
		s += 3
	case "low":
		s -= 2
	}

	switch strings.ToLower(a.FormalityLevel) {
	case "formal", "cocktail":
		s += 2
	case "very_casual", "very casual":
		s -= 1
	}

	return s
}

func computeScoreGarment(a *Analysis) float64 {
	var s float64

	if a.IsMultiPerson {
		s -= 5
	}

	garmentCount := 0
	for _, sub := range a.Subjects {
		if sub.SubjectType == "garment" {
			garmentCount++
		}
	}
	if garmentCount >= 1 && garmentCount <= 3 {
		s += 3
	}
	if garmentCount > 5 {
		s -= 2
	}

	switch strings.ToLower(a.PhotoAspects.Scene.LocationType) {
	case "studio":
		s += 2
	case "outdoor":
		s -= 1
	}

	framing := strings.ToLower(a.PhotoAspects.Composition.Framing)
	if strings.Contains(framing, "garment-only") || strings.Contains(framing, "flat lay") {
		s += 5
	}
	if strings.Contains(framing, "full body") || strings.Contains(framing, "full-body") {
		s += 3
	}

	if strings.EqualFold(a.StyleClassification.Confidence, "high") {
		s += 2
	}

	return s
}

// ─── DB ──────────────────────────────────────────────

func photoExists(db *sql.DB, code string) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT 1 FROM photos WHERE code = $1 LIMIT 1`, code).Scan(&n)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func insertPhoto(db *sql.DB, code, path, source, role string, analysis []byte, tags []string, scoreP, scoreG float64) error {
	_, err := db.Exec(`
		INSERT INTO photos (
			code, path, source, role,
			analysis, schema_version, is_multi_person,
			tags, teaching_score_person, teaching_score_garment
		) VALUES ($1,$2,$3,$4,$5,1,false,$6,$7,$8)
	`, code, path, source, role, analysis, pqArray(tags), scoreP, scoreG)
	return err
}

func updatePhoto(db *sql.DB, code, path, source, role string, analysis []byte, tags []string, scoreP, scoreG float64) error {
	_, err := db.Exec(`
		UPDATE photos SET
			path = $2, source = $3, role = $4,
			analysis = $5, tags = $6,
			teaching_score_person = $7, teaching_score_garment = $8
		WHERE code = $1
	`, code, path, source, role, analysis, pqArray(tags), scoreP, scoreG)
	return err
}

func pqArray(tags []string) string {
	if len(tags) == 0 {
		return "{}"
	}
	esc := make([]string, len(tags))
	for i, t := range tags {
		esc[i] = `"` + strings.ReplaceAll(t, `"`, `\"`) + `"`
	}
	return "{" + strings.Join(esc, ",") + "}"
}

var _ = fmt.Sprintf