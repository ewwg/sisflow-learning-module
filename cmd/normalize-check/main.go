package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sisflow/learning-module/internal/normalize"
)

type Analysis struct {
	PhotoAspects struct {
		Scene struct {
			LocationType string `json:"location_type"`
		} `json:"scene"`
	} `json:"photo_aspects"`

	StyleClassification struct {
		PrimaryCategory string `json:"primary_category"`
	} `json:"style_classification"`

	FormalityLevel string `json:"formality_level"`

	OutfitFormula struct {
		SilhouetteShape string `json:"silhouette_shape"`
	} `json:"outfit_formula"`

	Subjects []struct {
		SubjectType string `json:"subject_type"`
		Garment     *struct {
			Identification struct {
				Type string `json:"type"`
			} `json:"identification"`
			Appearance struct {
				Material struct {
					Value string `json:"value"`
				} `json:"material"`
				Finish string `json:"finish"`
			} `json:"appearance"`
			Construction struct {
				Silhouette struct {
					Value string `json:"value"`
				} `json:"silhouette"`
				Length struct {
					Value string `json:"value"`
				} `json:"length"`
				Waist struct {
					Value string `json:"value"`
				} `json:"waist_design"`
				Neckline struct {
					Value string `json:"value"`
				} `json:"neckline"`
				Sleeves struct {
					Value string `json:"value"`
				} `json:"sleeves"`
				Hem struct {
					Value string `json:"value"`
				} `json:"hem"`
				Collar struct {
					Value string `json:"value"`
				} `json:"collar"`
			} `json:"construction"`
		} `json:"garment,omitempty"`
	} `json:"subjects"`
}

func main() {
	dir := flag.String("jsons", "", "папка с JSON")
	fieldFlag := flag.String("field", "", "только это поле")
	flag.Parse()
	if *dir == "" {
		log.Fatal("--jsons обязателен")
	}

	counters := map[normalize.Field]map[string]int{}

	err := filepath.WalkDir(*dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".json") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		var a Analysis
		if err := json.Unmarshal(b, &a); err != nil {
			return nil
		}

		add := func(f normalize.Field, val string) {
			if val == "" {
				return
			}
			if counters[f] == nil {
				counters[f] = map[string]int{}
			}
			counters[f][val]++
		}

		add(normalize.FieldOutfitShape, a.OutfitFormula.SilhouetteShape)

		for _, s := range a.Subjects {
			if s.SubjectType != "garment" || s.Garment == nil {
				continue
			}
			g := s.Garment
			add(normalize.FieldType, g.Identification.Type)
			add(normalize.FieldMaterial, g.Appearance.Material.Value)
			add(normalize.FieldFinish, g.Appearance.Finish)
			add(normalize.FieldSilhouette, g.Construction.Silhouette.Value)
			add(normalize.FieldLength, g.Construction.Length.Value)
			add(normalize.FieldWaist, g.Construction.Waist.Value)
			add(normalize.FieldNeckline, g.Construction.Neckline.Value)
			add(normalize.FieldSleeves, g.Construction.Sleeves.Value)
			add(normalize.FieldHem, g.Construction.Hem.Value)
			add(normalize.FieldCollar, g.Construction.Collar.Value)
		}
		return nil
	})
	if err != nil {
		log.Fatalf("walk: %v", err)
	}

	fields := []normalize.Field{
		normalize.FieldType,
		normalize.FieldMaterial,
		normalize.FieldFinish,
		normalize.FieldOutfitShape,
		normalize.FieldSilhouette,
		normalize.FieldLength,
		normalize.FieldWaist,
		normalize.FieldNeckline,
		normalize.FieldSleeves,
		normalize.FieldHem,
		normalize.FieldCollar,
	}
	if *fieldFlag != "" {
		fields = []normalize.Field{normalize.Field(*fieldFlag)}
	}

	for _, f := range fields {
		m := counters[f]
		if len(m) == 0 {
			continue
		}

		type pair struct {
			raw   string
			count int
		}
		byCanon := map[string][]pair{}
		var unmapped []pair

		for raw, cnt := range m {
			canon := normalize.Value(f, raw)
			if canon == "" {
				unmapped = append(unmapped, pair{raw, cnt})
				continue
			}
			if normalize.IsSkip(canon) {
				continue // "tucked into jeans" — не подол, пропускаем
			}
			byCanon[canon] = append(byCanon[canon], pair{raw, cnt})
		}
		fmt.Printf("\n=== %s ===\n", f)

		type kv struct {
			canon string
			items []pair
			total int
		}
		var sorted []kv
		for c, items := range byCanon {
			sort.Slice(items, func(i, j int) bool { return items[i].count > items[j].count })
			total := 0
			for _, it := range items {
				total += it.count
			}
			sorted = append(sorted, kv{c, items, total})
		}
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].total > sorted[j].total })

		for _, k := range sorted {
			fmt.Printf("  → %s  (всего %d)\n", k.canon, k.total)
			for _, it := range k.items {
				fmt.Printf("      %4d  %s\n", it.count, it.raw)
			}
		}

		if len(unmapped) > 0 {
			sort.Slice(unmapped, func(i, j int) bool { return unmapped[i].count > unmapped[j].count })
			fmt.Printf("  → ⚠ Not recognized  (%d counts):\n", len(unmapped))
			for _, u := range unmapped {
				fmt.Printf("      %4d  %s\n", u.count, u.raw)
			}
		}
	}
}
