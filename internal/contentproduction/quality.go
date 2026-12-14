package contentproduction

import (
	"encoding/json"
	"fmt"
	"github.com/sisflow/learning-module/learning/coursegraph"
	"sort"
	"strings"
)

// QualityReport is a deterministic summary of the production gates.
type QualityReport struct {
	CourseID string         `json:"course_id"`
	Version  string         `json:"version"`
	Status   string         `json:"status"`
	Errors   []string       `json:"errors"`
	Warnings []string       `json:"warnings"`
	Counts   map[string]int `json:"counts"`
}

// CheckQuality runs source-level CPS checks and, when supplied, runtime-bundle checks.
func CheckQuality(s Spec, bundle *RuntimeBundle) QualityReport {
	r := QualityReport{CourseID: s.Course.ID, Version: s.Course.Version, Counts: map[string]int{
		"sections": len(s.LearningMap.Sections), "skills": 0, "contexts": len(s.Contexts), "lessons": len(s.Lessons), "materials": 0, "exercises": len(s.ExerciseBank), "media_assignments": len(s.MediaAssignments), "units": len(s.Assembly.UnitGraph),
	}}
	r.Errors = append(r.Errors, s.Validate()...)
	for _, section := range s.LearningMap.Sections {
		r.Counts["skills"] += len(section.Skills)
	}
	for _, lesson := range s.Lessons {
		r.Counts["materials"] += len(lesson.Materials)
	}
	if bundle != nil {
		r.Errors = append(r.Errors, ValidateRuntimeBundle(*bundle)...)
	}
	sort.Strings(r.Errors)
	if len(r.Errors) > 0 {
		r.Status = "failed"
	} else {
		r.Status = "passed"
	}
	return r
}

// ValidateRuntimeBundle checks referential integrity after compilation, not just source validity.
func ValidateRuntimeBundle(b RuntimeBundle) []string {
	var errs []string
	if b.Course.ID == "" || b.Course.Version == "" || b.Course.Entry == "" {
		errs = append(errs, "runtime.course: id, version and entry are required")
	}
	unitIDs := map[string]RuntimeUnit{}
	for i, u := range b.Course.Units {
		if u.ID == "" {
			errs = append(errs, fmt.Sprintf("runtime.course.units[%d]: id required", i))
			continue
		}
		if _, ok := unitIDs[u.ID]; ok {
			errs = append(errs, "runtime: duplicate unit "+u.ID)
		}
		unitIDs[u.ID] = u
	}
	if _, ok := unitIDs[b.Course.Entry]; !ok {
		errs = append(errs, "runtime.course.entry: unresolved unit "+b.Course.Entry)
	}
	if graph := b.Course.TransitionGraph; graph != nil {
		for _, graphErr := range graph.Validate() {
			errs = append(errs, "runtime.course.transition_graph."+graphErr)
		}
		graphUnits := map[string]bool{}
		entryUnit := ""
		for _, node := range graph.Nodes {
			if node.Kind != coursegraph.NodeKindUnit {
				continue
			}
			if _, ok := unitIDs[node.UnitRef]; !ok {
				errs = append(errs, fmt.Sprintf("runtime transition node %s: unit %s missing", node.ID, node.UnitRef))
			}
			graphUnits[node.UnitRef] = true
			if node.ID == graph.Entry {
				entryUnit = node.UnitRef
			}
		}
		if entryUnit != b.Course.Entry {
			errs = append(errs, "runtime.course.transition_graph.entry must reference course.entry")
		}
		for id := range unitIDs {
			if !graphUnits[id] {
				errs = append(errs, "runtime.course.transition_graph missing unit node for "+id)
			}
		}
	}
	for _, u := range b.Course.Units {
		screen, screenOK := b.Screens[u.Screen]
		if !screenOK {
			errs = append(errs, fmt.Sprintf("runtime unit %s: missing screen %s", u.ID, u.Screen))
		}
		content, contentOK := b.Contents[u.Content]
		if !contentOK {
			errs = append(errs, fmt.Sprintf("runtime unit %s: missing content %s", u.ID, u.Content))
		}
		if screenOK && contentOK {
			validateScreenBindings(u.ID, screen, content, &errs)
		}
		if u.Exercise != nil {
			if _, ok := b.Exercises[*u.Exercise]; !ok {
				errs = append(errs, fmt.Sprintf("runtime unit %s: missing exercise %s", u.ID, *u.Exercise))
			}
		}
		for name, target := range map[string]*string{"next": u.Next, "onCorrect": u.OnCorrect, "onWrong": u.OnWrong} {
			if target != nil {
				if _, ok := unitIDs[*target]; !ok {
					errs = append(errs, fmt.Sprintf("runtime unit %s: %s target %s missing", u.ID, name, *target))
				}
			}
		}
	}
	// Every generated media reference must resolve to a declared photo slot.
	for id, c := range b.Contents {
		inspectPhotoRefs(c.Data, "content "+id, b.PhotoSlots, &errs)
	}
	return errs
}
func inspectPhotoRefs(v any, path string, slots map[string]RuntimePhotoSlot, errs *[]string) {
	switch x := v.(type) {
	case string:
		if len(x) > 1 && x[0] == '@' {
			if _, ok := slots[x[1:]]; !ok {
				*errs = append(*errs, fmt.Sprintf("%s: unresolved photo slot %s", path, x))
			}
		}
	case []any:
		for i, z := range x {
			inspectPhotoRefs(z, fmt.Sprintf("%s[%d]", path, i), slots, errs)
		}
	case []string:
		for i, z := range x {
			inspectPhotoRefs(z, fmt.Sprintf("%s[%d]", path, i), slots, errs)
		}
	case map[string]any:
		for k, z := range x {
			inspectPhotoRefs(z, path+"."+k, slots, errs)
		}
	}
}

// validateScreenBindings makes sure every required screen binding can be
// resolved from the content generated for the unit. This catches template / CPS
// mismatches at release time instead of failing when the learner opens a screen.
func validateScreenBindings(unitID string, raw json.RawMessage, content RuntimeContent, errs *[]string) {
	if len(raw) == 0 {
		return
	}
	var screen struct {
		Bindings []struct {
			Element  string          `json:"element"`
			Property string          `json:"property"`
			Source   string          `json:"source"`
			Required bool            `json:"required"`
			Default  json.RawMessage `json:"default"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(raw, &screen); err != nil {
		*errs = append(*errs, fmt.Sprintf("runtime unit %s: decode screen bindings: %v", unitID, err))
		return
	}
	for _, binding := range screen.Bindings {
		if !binding.Required || len(binding.Default) > 0 && string(binding.Default) != "null" {
			continue
		}
		if _, ok := resolveRuntimeDataPath(content, binding.Source); !ok {
			*errs = append(*errs, fmt.Sprintf("runtime unit %s: required binding %q.%q cannot resolve source %q from content %s", unitID, binding.Element, binding.Property, binding.Source, content.ID))
		}
	}
}

func resolveRuntimeDataPath(content RuntimeContent, source string) (any, bool) {
	if source == "id" {
		return content.ID, content.ID != ""
	}
	if source == "version" {
		return content.Version, content.Version != ""
	}
	if source == "data" {
		return content.Data, content.Data != nil
	}
	if len(source) < 5 || source[:5] != "data." {
		return nil, false
	}
	var current any = content.Data
	for _, part := range strings.Split(source[5:], ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}
