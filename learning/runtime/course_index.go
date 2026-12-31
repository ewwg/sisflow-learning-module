package runtime

import (
	"encoding/json"
	"fmt"
	"os"
)

type CourseIndexEntry struct {
	Path   string `json:"path"`
	Active bool   `json:"active"`
}

type CourseIndex struct {
	Courses map[string]CourseIndexEntry `json:"courses"`
}

func LoadCourseIndex(path string) (*CourseIndex, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read index %q: %w", path, err)
	}

	var idx CourseIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("decode index %q: %w", path, err)
	}

	if idx.Courses == nil {
		idx.Courses = make(map[string]CourseIndexEntry)
	}

	return &idx, nil
}

func (idx *CourseIndex) ActiveCourses() map[string]CourseIndexEntry {
	result := make(map[string]CourseIndexEntry)
	for id, entry := range idx.Courses {
		if entry.Active {
			result[id] = entry
		}
	}
	return result
}
