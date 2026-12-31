package runtime

import (
	"fmt"
	"sort"
	"strings"

	"github.com/sisflow/learning-module/internal/photorepo"
)

// ValidatePhotoSlots проверяет, что для каждого photo_slot в БД есть фото.
// Использует photorepo — никакого SQL здесь нет.
func ValidatePhotoSlots(cb *CourseBundle, repo *photorepo.Repo) error {
	if repo == nil || cb == nil || len(cb.PhotoSlots) == 0 {
		return nil
	}

	var errs []string

	names := make([]string, 0, len(cb.PhotoSlots))
	for name := range cb.PhotoSlots {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		query := cb.PhotoSlots[name]
		ok, err := repo.HasAnyForQuery(query)
		if err != nil {
			errs = append(errs, fmt.Sprintf("photo_slot %q: %v", name, err))
			continue
		}
		if !ok {
			errs = append(errs, fmt.Sprintf(
				"photo_slot %q: no photos match role=%q all=%v any=%v code=%q",
				name, query.Role, query.TagsAll, query.TagsAny, query.Code))
		}
	}

	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf(
		"photo slots validation failed: %d errors\n- %s",
		len(errs),
		strings.Join(errs, "\n- "),
	)
}
