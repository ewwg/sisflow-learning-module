package runtime

import (
	"fmt"

	"github.com/sisflow/learning-module/internal/photorepo"
)

// Material и PhotoQuery — теперь alias'ы на photorepo.
type Material = photorepo.Material
type PhotoQuery = photorepo.PhotoQuery

// MaterialRepository — интерфейс для dependency injection.
type MaterialRepository interface {
	Get(id string) (Material, error)
	GetMany(ids []string) (map[string]Material, error)
	FindOne(query PhotoQuery, exclude []string) (Material, error)
}

// ─── MemoryMaterialRepository ────────────────────────────

type MemoryMaterialRepository struct {
	items map[string]Material
}

func NewMemoryMaterialRepository(items map[string]Material) *MemoryMaterialRepository {
	if items == nil {
		items = make(map[string]Material)
	}
	return &MemoryMaterialRepository{items: items}
}

func (r *MemoryMaterialRepository) Get(id string) (Material, error) {
	m, ok := r.items[id]
	if !ok {
		return Material{}, fmt.Errorf("material %q not found", id)
	}
	return m, nil
}

func (r *MemoryMaterialRepository) GetMany(ids []string) (map[string]Material, error) {
	result := make(map[string]Material, len(ids))
	for _, id := range ids {
		if m, ok := r.items[id]; ok {
			result[id] = m
		}
	}
	return result, nil
}

func (r *MemoryMaterialRepository) FindOne(query PhotoQuery, exclude []string) (Material, error) {
	if query.Code != "" {
		return r.Get(query.Code)
	}
	excluded := make(map[string]bool, len(exclude))
	for _, c := range exclude {
		excluded[c] = true
	}
	for code, m := range r.items {
		if excluded[code] {
			continue
		}
		if !matchTags(m.Metadata, query) {
			continue
		}
		return m, nil
	}
	return Material{}, fmt.Errorf("no materials match query")
}

func matchTags(metadata map[string]any, query PhotoQuery) bool {
	if len(query.TagsAll) == 0 && len(query.TagsAny) == 0 {
		return true
	}
	tagsRaw, _ := metadata["tags"].([]string)
	have := make(map[string]bool, len(tagsRaw))
	for _, t := range tagsRaw {
		have[t] = true
	}
	for _, t := range query.TagsAll {
		if !have[t] {
			return false
		}
	}
	if len(query.TagsAny) > 0 {
		for _, t := range query.TagsAny {
			if have[t] {
				return true
			}
		}
		return false
	}
	return true
}
