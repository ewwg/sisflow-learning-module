package content

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// ValidateContentBundleJSON validates the structural portion of the former
// @sisflow/contract ContentBundleSchema. It deliberately validates raw JSON
// before unmarshalling into Go structs so strict-object unknown-field checks
// are not lost during decoding.
func ValidateContentBundleJSON(data []byte) []ValidationIssue {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return []ValidationIssue{{Code: "ERROR_INVALID_SCHEMA", Path: "$", Message: err.Error()}}
	}
	v := bundleSchemaValidator{}
	obj := v.object(root, "$", []string{"concepts", "mechanics", "capabilities", "variants"}, []string{"concepts", "mechanics", "capabilities", "variants"})
	if obj == nil {
		return v.issues
	}
	concepts := v.array(obj["concepts"], "concepts", 0)
	for i, item := range concepts {
		v.concept(item, fmt.Sprintf("concepts[%d]", i))
	}
	mechanics := v.array(obj["mechanics"], "mechanics", 0)
	for i, item := range mechanics {
		v.mechanic(item, fmt.Sprintf("mechanics[%d]", i))
	}
	capabilities := v.array(obj["capabilities"], "capabilities", 0)
	for i, item := range capabilities {
		v.capability(item, fmt.Sprintf("capabilities[%d]", i))
	}
	variants := v.array(obj["variants"], "variants", 0)
	for i, item := range variants {
		v.variant(item, fmt.Sprintf("variants[%d]", i))
	}
	return v.issues
}

type bundleSchemaValidator struct{ issues []ValidationIssue }

func (v *bundleSchemaValidator) add(path, message string) {
	v.issues = append(v.issues, ValidationIssue{Code: "ERROR_INVALID_SCHEMA", Path: path, Message: message})
}
func (v *bundleSchemaValidator) object(value any, path string, required, allowed []string) map[string]any {
	m, ok := value.(map[string]any)
	if !ok {
		v.add(path, "expected object")
		return nil
	}
	allow := make(map[string]bool, len(allowed))
	for _, k := range allowed {
		allow[k] = true
	}
	for k := range m {
		if !allow[k] {
			v.add(path+"."+k, "unknown field")
		}
	}
	for _, k := range required {
		if _, ok := m[k]; !ok {
			v.add(path+"."+k, "required field is missing")
		}
	}
	return m
}
func (v *bundleSchemaValidator) array(value any, path string, min int) []any {
	a, ok := value.([]any)
	if !ok {
		v.add(path, "expected array")
		return nil
	}
	if len(a) < min {
		v.add(path, fmt.Sprintf("must contain at least %d item(s)", min))
	}
	return a
}
func (v *bundleSchemaValidator) str(value any, path string, nonempty bool) {
	s, ok := value.(string)
	if !ok {
		v.add(path, "expected string")
		return
	}
	if nonempty && strings.TrimSpace(s) == "" {
		v.add(path, "must be a non-empty string")
	}
}
func (v *bundleSchemaValidator) integer(value any, path string, min, max float64) {
	n, ok := value.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
		v.add(path, "expected integer")
		return
	}
	if n < min || n > max {
		v.add(path, fmt.Sprintf("must be between %v and %v", min, max))
	}
}
func (v *bundleSchemaValidator) enum(value any, path string, values ...string) {
	s, ok := value.(string)
	if !ok {
		v.add(path, "expected string enum")
		return
	}
	for _, x := range values {
		if s == x {
			return
		}
	}
	v.add(path, fmt.Sprintf("must be one of: %s", strings.Join(values, ", ")))
}
func (v *bundleSchemaValidator) stringArray(value any, path string, min int) {
	for i, item := range v.array(value, path, min) {
		v.str(item, fmt.Sprintf("%s[%d]", path, i), true)
	}
}
func (v *bundleSchemaValidator) concept(value any, path string) {
	m := v.object(value, path, []string{"id", "title", "definition"}, []string{"id", "title", "definition"})
	if m == nil {
		return
	}
	v.str(m["id"], path+".id", true)
	v.str(m["title"], path+".title", true)
	d := v.object(m["definition"], path+".definition", []string{"version", "description", "evidence", "required_evidence", "suitable_mechanics"}, []string{"version", "description", "evidence", "required_evidence", "suitable_mechanics", "required_mechanics", "mechanic_coverage", "prerequisites", "transfer_required"})
	if d == nil {
		return
	}
	v.str(d["version"], path+".definition.version", true)
	v.str(d["description"], path+".definition.description", true)
	for i, e := range v.array(d["evidence"], path+".definition.evidence", 1) {
		v.evidence(e, fmt.Sprintf("%s.definition.evidence[%d]", path, i))
	}
	for i, e := range v.array(d["required_evidence"], path+".definition.required_evidence", 1) {
		p := fmt.Sprintf("%s.definition.required_evidence[%d]", path, i)
		x := v.object(e, p, []string{"evidence_id", "required_level"}, []string{"evidence_id", "required_level", "required_stability_checks"})
		if x != nil {
			v.str(x["evidence_id"], p+".evidence_id", true)
			v.integer(x["required_level"], p+".required_level", 1, 5)
			if n, ok := x["required_stability_checks"]; ok {
				v.integer(n, p+".required_stability_checks", 0, math.MaxInt32)
			}
		}
	}
	v.stringArray(d["suitable_mechanics"], path+".definition.suitable_mechanics", 1)
	for _, field := range []string{"required_mechanics", "prerequisites"} {
		if x, ok := d[field]; ok {
			v.stringArray(x, path+".definition."+field, 0)
		}
	}
	if x, ok := d["mechanic_coverage"]; ok {
		for i, item := range v.array(x, path+".definition.mechanic_coverage", 0) {
			p := fmt.Sprintf("%s.definition.mechanic_coverage[%d]", path, i)
			q := v.object(item, p, []string{"mechanic_id", "min_valid_attempts"}, []string{"mechanic_id", "min_valid_attempts"})
			if q != nil {
				v.str(q["mechanic_id"], p+".mechanic_id", true)
				v.integer(q["min_valid_attempts"], p+".min_valid_attempts", 0, math.MaxInt32)
			}
		}
	}
	if x, ok := d["transfer_required"]; ok {
		if _, ok := x.(bool); !ok {
			v.add(path+".definition.transfer_required", "expected boolean")
		}
	}
}
func (v *bundleSchemaValidator) evidence(value any, path string) {
	m := v.object(value, path, []string{"id", "title", "description", "levels", "sufficiency"}, []string{"id", "title", "description", "levels", "sufficiency"})
	if m == nil {
		return
	}
	for _, k := range []string{"id", "title", "description"} {
		v.str(m[k], path+"."+k, true)
	}
	levels := v.array(m["levels"], path+".levels", 5)
	if len(levels) != 5 {
		v.add(path+".levels", "must define exactly five levels")
	}
	seen := map[int]bool{}
	for i, item := range levels {
		p := fmt.Sprintf("%s.levels[%d]", path, i)
		x := v.object(item, p, []string{"level", "title", "description"}, []string{"level", "title", "description"})
		if x != nil {
			v.integer(x["level"], p+".level", 1, 5)
			if n, ok := x["level"].(float64); ok && n >= 1 && n <= 5 {
				if seen[int(n)] {
					v.add(p+".level", "duplicate level")
				}
				seen[int(n)] = true
			}
			v.str(x["title"], p+".title", true)
			v.str(x["description"], p+".description", true)
		}
	}
	s := v.object(m["sufficiency"], path+".sufficiency", []string{"window", "min_successes"}, []string{"window", "min_successes"})
	if s != nil {
		v.integer(s["window"], path+".sufficiency.window", 1, math.MaxInt32)
		v.integer(s["min_successes"], path+".sufficiency.min_successes", 1, math.MaxInt32)
		w, wok := s["window"].(float64)
		n, nok := s["min_successes"].(float64)
		if wok && nok && n > w {
			v.add(path+".sufficiency.min_successes", "min_successes cannot exceed window")
		}
	}
}
func (v *bundleSchemaValidator) mechanic(value any, path string) {
	m := v.object(value, path, []string{"id", "title", "primary_operation"}, []string{"id", "title", "primary_operation", "capabilities", "description"})
	if m == nil {
		return
	}
	v.str(m["id"], path+".id", true)
	v.str(m["title"], path+".title", true)
	v.enum(m["primary_operation"], path+".primary_operation", "recognize", "recall", "localize", "procedure", "categorize", "react", "assemble", "discriminate", "imitate", "transform", "simulate")
	if x, ok := m["capabilities"]; ok {
		for i, y := range v.array(x, path+".capabilities", 0) {
			v.enum(y, fmt.Sprintf("%s.capabilities[%d]", path, i), "recognize", "recall", "localize", "procedure", "categorize", "react", "assemble", "discriminate", "imitate", "transform", "simulate")
		}
	}
	if x, ok := m["description"]; ok {
		v.str(x, path+".description", true)
	}
}
func (v *bundleSchemaValidator) capability(value any, path string) {
	m := v.object(value, path, []string{"mechanic_id", "evidence_id", "max_level", "evaluation_mode"}, []string{"mechanic_id", "evidence_id", "max_level", "evaluation_mode"})
	if m == nil {
		return
	}
	v.str(m["mechanic_id"], path+".mechanic_id", true)
	v.str(m["evidence_id"], path+".evidence_id", true)
	v.integer(m["max_level"], path+".max_level", 1, 5)
	v.enum(m["evaluation_mode"], path+".evaluation_mode", "backend", "client", "hybrid")
}
func (v *bundleSchemaValidator) variant(value any, path string) {
	m := v.object(value, path, []string{"id", "concept_id", "mechanic_id", "target_evidence", "target_level", "difficulty", "payload", "version", "status"}, []string{"id", "concept_id", "mechanic_id", "target_evidence", "target_level", "difficulty", "payload", "tags", "version", "status"})
	if m == nil {
		return
	}
	for _, k := range []string{"id", "concept_id", "mechanic_id", "target_evidence", "version"} {
		v.str(m[k], path+"."+k, true)
	}
	v.integer(m["target_level"], path+".target_level", 1, 5)
	v.integer(m["difficulty"], path+".difficulty", 1, math.MaxInt32)
	if _, ok := m["payload"].(map[string]any); !ok {
		v.add(path+".payload", "expected object")
	}
	if x, ok := m["tags"]; ok {
		v.stringArray(x, path+".tags", 0)
	}
	v.enum(m["status"], path+".status", "draft", "published", "archived")
}
