package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type FileCourseStore struct {
	Index *CourseIndex

	mu    sync.RWMutex
	cache map[string]*CourseBundle
}

////////////////////////////

func (s *FileCourseStore) LoadScreen(courseID, id string) (Screen, error) {
	cb, err := s.get(courseID)
	if err != nil {
		return Screen{}, err
	}
	if scr, ok := cb.Screens[id]; ok {
		return scr, nil
	}
	return Screen{}, fmt.Errorf("screen %q not found in course %q", id, courseID)
}

func (s *FileCourseStore) LoadContent(courseID, id string) (Content, error) {
	cb, err := s.get(courseID)
	if err != nil {
		return Content{}, err
	}
	if c, ok := cb.Contents[id]; ok {
		return c, nil
	}
	return Content{}, fmt.Errorf("content %q not found in course %q", id, courseID)
}

func (s *FileCourseStore) LoadExercise(courseID, id string) (Exercise, error) {
	cb, err := s.get(courseID)
	if err != nil {
		return Exercise{}, err
	}
	if e, ok := cb.Exercises[id]; ok {
		return e, nil
	}
	return Exercise{}, fmt.Errorf("exercise %q not found in course %q", id, courseID)
}
///////////////////////////
func NewFileCourseStore(index *CourseIndex) *FileCourseStore {
	return &FileCourseStore{
		Index: index,
		cache: make(map[string]*CourseBundle),
	}
}

// ─── Загрузка ────────────────────────────────────────────

func (s *FileCourseStore) get(courseID string) (*CourseBundle, error) {
	s.mu.RLock()
	if cb, ok := s.cache[courseID]; ok {
		s.mu.RUnlock()
		return cb, nil
	}
	s.mu.RUnlock()

	entry, ok := s.Index.Courses[courseID]
	if !ok {
		return nil, fmt.Errorf("course %q not in index", courseID)
	}
	if !entry.Active {
		return nil, fmt.Errorf("course %q is inactive", courseID)
	}

	cb, err := LoadCourseBundleFromDir(entry.Path)
	if err != nil {
		return nil, err
	}
	if cb.Course.ID != courseID {
		return nil, fmt.Errorf(
			"course id mismatch: index=%q, file=%q",
			courseID, cb.Course.ID,
		)
	}

	s.mu.Lock()
	s.cache[courseID] = cb
	s.mu.Unlock()

	return cb, nil
}

// LoadCourseBundleFromDir читает папку config/:
//   - default.json — базовый bundle (обязательно)
//   - *.json кроме default.json — override-файлы
//
// Разрешённые override-файлы:
//   - course.behavior.json
//   - units.behavior.json
func LoadCourseBundleFromDir(dir string) (*CourseBundle, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("stat %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q is not a directory", dir)
	}

	// 1. default.json — обязательно.
	defaultPath := filepath.Join(dir, "default.json")
	bundle, err := LoadCourseBundle(defaultPath)
	if err != nil {
		return nil, fmt.Errorf("load default.json: %w", err)
	}

	// 2. Все остальные .json в папке — override.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read dir %q: %w", dir, err)
	}

	var overrideFiles []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if e.Name() == "default.json" {
			continue
		}
		overrideFiles = append(overrideFiles, e.Name())
	}

	// Детерминированный порядок применения.
	sort.Strings(overrideFiles)

	// 3. Применяем каждый override.
	for _, name := range overrideFiles {
		path := filepath.Join(dir, name)
		if err := applyOverride(bundle, path, name); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}

	return bundle, nil
}

func applyOverride(
	bundle *CourseBundle,
	path string,
	name string,
) error {
	switch name {
	case "course.behavior.json":
		return applyCourseBehaviorFile(bundle, path)

	case "units.behavior.json":
		return applyUnitsBehaviorFile(bundle, path)

	default:
		return fmt.Errorf(
			"unknown override file %q (supported: course.behavior.json, units.behavior.json)",
			name,
		)
	}
}

func applyCourseBehaviorFile(bundle *CourseBundle, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var override map[string]any
	if err := json.Unmarshal(data, &override); err != nil {
		return fmt.Errorf("decode: %w", err)
	}

	if bundle.Course.Behavior == nil {
		bundle.Course.Behavior = make(map[string]any)
	}
	for k, v := range override {
		bundle.Course.Behavior[k] = v
	}
	return nil
}

func applyUnitsBehaviorFile(bundle *CourseBundle, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var override map[string]map[string]any
	if err := json.Unmarshal(data, &override); err != nil {
		return fmt.Errorf("decode: %w", err)
	}

	for unitID, behavior := range override {
		found := false
		for i := range bundle.Course.Units {
			if bundle.Course.Units[i].ID != unitID {
				continue
			}
			if bundle.Course.Units[i].Behavior == nil {
				bundle.Course.Units[i].Behavior = make(map[string]any)
			}
			for k, v := range behavior {
				bundle.Course.Units[i].Behavior[k] = v
			}
			found = true
			break
		}
		if !found {
			return fmt.Errorf("unit %q not found in course", unitID)
		}
	}
	return nil
}

// ─── Интерфейс ResourceStore ─────────────────────────────

func (s *FileCourseStore) LoadCourse(id string) (CourseDefinition, error) {
	cb, err := s.get(id)
	if err != nil {
		return CourseDefinition{}, err
	}
	return cb.Course, nil
}



func (s *FileCourseStore) LoadPhotoSlots(courseID string) (map[string]PhotoQuery, error) {
	cb, err := s.get(courseID)
	if err != nil {
		return nil, err
	}
	return cb.PhotoSlots, nil
}

// LoadCourseBundle публично отдаёт bundle для внешних вызовов (каталог).
func (s *FileCourseStore) LoadCourseBundle(courseID string) (*CourseBundle, error) {
	return s.get(courseID)
}