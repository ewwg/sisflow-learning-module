package runtime

import (
	"encoding/json"
	"fmt"
	"os"
)

// CourseBundle — один курс со всеми его ресурсами.
// Registry живёт отдельно, он общий для всех курсов.
type CourseBundle struct {
	Course     CourseDefinition      `json:"course"`
	Screens    map[string]Screen     `json:"screens"`
	Contents   map[string]Content    `json:"contents"`
	Exercises  map[string]Exercise   `json:"exercises"`
	PhotoSlots map[string]PhotoQuery `json:"photo_slots"`
}

func LoadCourseBundle(path string) (*CourseBundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read course bundle %q: %w", path, err)
	}

	var cb CourseBundle
	if err := json.Unmarshal(data, &cb); err != nil {
		return nil, fmt.Errorf("decode course bundle %q: %w", path, err)
	}

	if cb.Screens == nil {
		cb.Screens = make(map[string]Screen)
	}
	if cb.Contents == nil {
		cb.Contents = make(map[string]Content)
	}
	if cb.Exercises == nil {
		cb.Exercises = make(map[string]Exercise)
	}
	if cb.PhotoSlots == nil {
		cb.PhotoSlots = make(map[string]PhotoQuery)
	}

	return &cb, nil
}

// ─── ResourceStore ───────────────────────────────────────

type ResourceStore interface {
	LoadCourse(id string) (CourseDefinition, error)
	LoadScreen(courseID, screenID string) (Screen, error)
	LoadContent(courseID, contentID string) (Content, error)
	LoadExercise(courseID, exerciseID string) (Exercise, error)
	LoadPhotoSlots(courseID string) (map[string]PhotoQuery, error)
}
