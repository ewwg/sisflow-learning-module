package content

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/sisflow/learning-module/internal/domain"
)

type Catalog struct{ Trainers map[string]domain.Trainer }

func LoadCatalog(root string) (*Catalog, error) {
	c := &Catalog{Trainers: map[string]domain.Trainer{}}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(root, e.Name(), "trainer.json")
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		var t domain.Trainer
		if err := json.Unmarshal(b, &t); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		c.Trainers[t.ID] = t
	}
	return c, nil
}
func (c *Catalog) Get(id string) (domain.Trainer, bool) { t, ok := c.Trainers[id]; return t, ok }
func (c *Catalog) List() []domain.Trainer {
	out := make([]domain.Trainer, 0, len(c.Trainers))
	for _, t := range c.Trainers {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
