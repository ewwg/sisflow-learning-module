package runtime

import (
	"fmt"
	"strings"

	"github.com/sisflow/learning-module/learning/coursegraph"
)

var validUnitTypes = map[string]bool{
	"welcome":  true,
	"topic":    true,
	"exercise": true,
	"summary":  true,
}

var validPhotoRoles = map[string]bool{
	"lesson":   true,
	"exercise": true,
}

var validScoreBy = map[string]bool{
	"person":  true,
	"garment": true,
}

//var validTagPrefixes = []string{
//	"cat:", "type:", "color:", "mat:", "fin:",
//	"sil:", "len:", "style:", "form:", "scene:",
//}

var validTagPrefixes = []string{
	"type:", "cat:", "main_cat:", "subtype:",

	"color:", "color_temp:", "color_depth:", "color_sat:",
	"material:", "finish:", "smoothness:", "transparency:",
	"silhouette:", "shape:", "fit:", "length:",
	"neckline:", "sleeves:", "waist_design:", "hem:", "collar:",
	"scene:", "style:", "form:",

	// устаревшие
	"mat:", "fin:", "sil:", "len:",
}

// ValidateCourseBundle проверяет весь курс целиком.
// Собирает ВСЕ ошибки, не падает на первой.
func ValidateCourseBundle(cb *CourseBundle, registry Registry) error {
	var errors []string

	c := &cb.Course
	if err := validateBehavior(c.Behavior, "course.behavior"); err != nil {
		errors = append(errors, err.Error())
	}
	// ─── 1. Course meta ───────────────────────────────

	if c.ID == "" {
		errors = append(errors, "course.id is empty")
	}
	if c.Version == "" {
		errors = append(errors, "course.version is empty")
	}
	if c.Title == "" {
		errors = append(errors, "course.title is empty")
	}
	if len(c.Units) == 0 {
		errors = append(errors, "course.units is empty")
		return formatCourseErrors(errors)
	}

	// ─── 2. Unit IDs (уникальность) ───────────────────

	unitIDs := make(map[string]bool, len(c.Units))
	for i, u := range c.Units {
		if u.ID == "" {
			errors = append(errors, fmt.Sprintf("units[%d]: id is empty", i))
			continue
		}
		if unitIDs[u.ID] {
			errors = append(errors, fmt.Sprintf("unit %q: duplicate id", u.ID))
		}
		unitIDs[u.ID] = true
	}

	// ─── 3. Entry ─────────────────────────────────────

	if c.Entry == "" {
		errors = append(errors, "course.entry is empty")
	} else if !unitIDs[c.Entry] {
		errors = append(errors, fmt.Sprintf(
			"course.entry %q not found among units", c.Entry))
	}

	// ─── 4. Navigation contract ────────────────────────
	if c.TransitionGraph != nil {
		for _, graphErr := range c.TransitionGraph.Validate() {
			errors = append(errors, "course.transition_graph."+graphErr)
		}
		graphUnits := map[string]bool{}
		for _, node := range c.TransitionGraph.Nodes {
			if node.Kind == coursegraph.NodeKindUnit {
				if !unitIDs[node.UnitRef] {
					errors = append(errors, fmt.Sprintf("course.transition_graph node %q references unknown unit %q", node.ID, node.UnitRef))
				}
				graphUnits[node.UnitRef] = true
			}
		}
		for id := range unitIDs {
			if !graphUnits[id] {
				errors = append(errors, "course.transition_graph missing unit node for "+id)
			}
		}
		if graphEntryUnit := courseGraphEntryUnit(c.TransitionGraph); graphEntryUnit != c.Entry {
			errors = append(errors, "course.transition_graph entry must reference course.entry")
		}
		for i, unit := range c.Units {
			if unit.Next != nil || unit.OnCorrect != nil || unit.OnWrong != nil || unit.OnIncomplete != nil {
				errors = append(errors, fmt.Sprintf("units[%d]: legacy navigation fields must be empty when transition_graph is present", i))
			}
		}
	} else {
		hasTerminal := false
		for _, u := range c.Units {
			if u.Next == nil {
				hasTerminal = true
				break
			}
		}
		if !hasTerminal {
			errors = append(errors, "no unit has next=null (course is infinite)")
		}
	}

	// ─── 5. Per-unit checks ───────────────────────────

	for i, u := range c.Units {
		path := fmt.Sprintf("units[%d] (%s)", i, u.ID)
		if u.Behavior != nil {
			label := fmt.Sprintf("%s.behavior", path)
			if err := validateBehavior(u.Behavior, label); err != nil {
				errors = append(errors, err.Error())
			}
		}
		if u.ID == "" {
			continue
		}

		// type
		if !validUnitTypes[u.Type] {
			errors = append(errors, fmt.Sprintf(
				"%s: type %q not allowed (welcome, topic, exercise, summary)",
				path, u.Type,
			))
		}

		// screen
		var scr Screen
		var hasScreen bool
		if u.Screen == "" {
			errors = append(errors, fmt.Sprintf("%s: screen is empty", path))
		} else if scr, hasScreen = cb.Screens[u.Screen]; !hasScreen {
			errors = append(errors, fmt.Sprintf(
				"%s: screen %q not found", path, u.Screen))
		}

		// content
		var ct Content
		var hasContent bool
		if u.Content == "" {
			errors = append(errors, fmt.Sprintf("%s: content is empty", path))
		} else if ct, hasContent = cb.Contents[u.Content]; !hasContent {
			errors = append(errors, fmt.Sprintf(
				"%s: content %q not found", path, u.Content))
		}

		// exercise
		if u.Type == "exercise" {
			if u.Exercise == nil || *u.Exercise == "" {
				errors = append(errors, fmt.Sprintf(
					"%s: type=exercise requires exercise field", path))
			} else if ex, ok := cb.Exercises[*u.Exercise]; !ok {
				errors = append(errors, fmt.Sprintf(
					"%s: exercise %q not found", path, *u.Exercise))
			} else if hasContent {
				if err := checkExerciseContentMatch(ex, ct); err != nil {
					errors = append(errors, fmt.Sprintf(
						"%s: exercise %q: %v", path, ex.ID, err))
				}
			}
		}

		// transitions
		checkRef := func(name string, val *string) {
			if val == nil {
				return
			}
			if *val == "" {
				errors = append(errors, fmt.Sprintf(
					"%s: %s is empty", path, name))
				return
			}
			if !unitIDs[*val] {
				errors = append(errors, fmt.Sprintf(
					"%s: %s refers to unknown unit %q", path, name, *val))
			}
		}
		checkRef("next", u.Next)
		checkRef("onCorrect", u.OnCorrect)
		checkRef("onWrong", u.OnWrong)
		checkRef("onIncomplete", u.OnIncomplete)

		// required bindings
		// required bindings
		if hasScreen && hasContent {
			for _, b := range scr.Bindings {
				if !b.Required {
					continue
				}
				// Special: property="data" source="data" → весь content.Data.
				if b.Property == "data" && b.Source == "data" {
					continue
				}

				val, ok := resolveDataPath(ct.Data, b.Source)
				if !ok {
					errors = append(errors, fmt.Sprintf(
						"%s: binding %s.%s requires %q, not found in content %q",
						path, b.Element, b.Property, b.Source, u.Content))
					continue
				}

				// NEW: пустой объект — тоже ошибка
				if obj, isObj := val.(map[string]any); isObj && len(obj) == 0 {
					errors = append(errors, fmt.Sprintf(
						"%s: binding %s.%s source %q resolves to empty object in content %q",
						path, b.Element, b.Property, b.Source, u.Content))
				}
			}
		}
	}

	// ─── 6. Screens ───────────────────────────────────

	for key, scr := range cb.Screens {
		if scr.ID != key {
			errors = append(errors, fmt.Sprintf(
				"screen %q: id %q does not match key", key, scr.ID))
		}
		if err := ValidateScreen(scr, registry); err != nil {
			errors = append(errors, fmt.Sprintf(
				"screen %q: %v", key, err))
		}
	}

	// ─── 7. Contents: photo refs ──────────────────────

	for key, ct := range cb.Contents {
		if ct.ID != key {
			errors = append(errors, fmt.Sprintf(
				"content %q: id %q does not match key", key, ct.ID))
		}
		if photoVal, ok := ct.Data["photo"].(string); ok &&
			strings.HasPrefix(photoVal, "@") {
			slotName := strings.TrimPrefix(photoVal, "@")
			if _, ok := cb.PhotoSlots[slotName]; !ok {
				errors = append(errors, fmt.Sprintf(
					"content %q: references photo slot %q, not found",
					key, slotName))
			}
		}
	}

	// ─── 8. Exercises: id match + type ────────────────

	validExerciseTypes := map[string]bool{
		"single_choice": true,
		"multi_choice":  true,
		"true_false":    true,
		"text_input":    true,
		"ordering":      true,
		"matching":      true,
		"image_choice":  true,
		"image_hotspot": true,
	}

	for key, ex := range cb.Exercises {
		if ex.ID != key {
			errors = append(errors, fmt.Sprintf(
				"exercise %q: id %q does not match key", key, ex.ID))
		}
		if ex.Type == "" {
			errors = append(errors, fmt.Sprintf(
				"exercise %q: type is empty", key))
		} else if !validExerciseTypes[ex.Type] {
			errors = append(errors, fmt.Sprintf(
				"exercise %q: unknown type %q", key, ex.Type))
		}
	}

	// ─── 9. Photo slots ───────────────────────────────

	for name, slot := range cb.PhotoSlots {
		if slot.Role == "" {
			errors = append(errors, fmt.Sprintf(
				"photo_slot %q: role is empty", name))
		} else if !validPhotoRoles[slot.Role] {
			errors = append(errors, fmt.Sprintf(
				"photo_slot %q: role %q not allowed (lesson, exercise)",
				name, slot.Role))
		}

		if slot.ScoreBy != "" && !validScoreBy[slot.ScoreBy] {
			errors = append(errors, fmt.Sprintf(
				"photo_slot %q: score_by %q not allowed (person, garment)",
				name, slot.ScoreBy))
		}

		if slot.Code == "" &&
			len(slot.TagsAll) == 0 &&
			len(slot.TagsAny) == 0 &&
			len(slot.TagsLikeAny) == 0 {
			errors = append(errors, fmt.Sprintf(
				"photo_slot %q: no selection (need code, tags_all, tags_any, or tags_like_any)",
				name))
		}

		// Проверка префиксов в точных тегах.
		for _, tag := range slot.TagsAll {
			if err := checkTagPrefix(tag, false); err != nil {
				errors = append(errors, fmt.Sprintf(
					"photo_slot %q: tags_all: %v", name, err))
			}
		}
		for _, tag := range slot.TagsAny {
			if err := checkTagPrefix(tag, false); err != nil {
				errors = append(errors, fmt.Sprintf(
					"photo_slot %q: tags_any: %v", name, err))
			}
		}
		for _, tag := range slot.TagsLikeAny {
			if err := checkTagPrefix(tag, true); err != nil {
				errors = append(errors, fmt.Sprintf(
					"photo_slot %q: tags_like_any: %v", name, err))
			}
		}
	}

	return formatCourseErrors(errors)
}

// ─── helpers ────────────────────────────────────────────

// checkTagPrefix проверяет, что тег начинается с одного из допустимых префиксов.
// Если like=true — требует также наличие символа '%' в шаблоне.
func checkTagPrefix(tag string, like bool) error {
	if tag == "" {
		return fmt.Errorf("tag is empty")
	}

	hasPrefix := false
	for _, p := range validTagPrefixes {
		if strings.HasPrefix(tag, p) {
			hasPrefix = true
			break
		}
	}
	if !hasPrefix {
		return fmt.Errorf(
			"tag %q has no prefix (need cat:, type:, color:, mat:, fin:, sil:, len:, style:, form:, scene:)",
			tag,
		)
	}

	if like && !strings.Contains(tag, "%") {
		return fmt.Errorf("LIKE tag %q has no %% wildcard", tag)
	}

	return nil
}

func formatCourseErrors(errors []string) error {
	if len(errors) == 0 {
		return nil
	}
	return fmt.Errorf(
		"course validation failed: %d errors\n- %s",
		len(errors),
		strings.Join(errors, "\n- "),
	)
}

func resolveDataPath(data map[string]any, source string) (any, bool) {
	if data == nil {
		return nil, false
	}
	const prefix = "data."
	if !strings.HasPrefix(source, prefix) {
		return nil, false
	}
	path := strings.TrimPrefix(source, prefix)
	if path == "" {
		return nil, false
	}

	parts := strings.Split(path, ".")
	var current any = data
	for _, p := range parts {
		obj, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		val, exists := obj[p]
		if !exists {
			return nil, false
		}
		current = val
	}
	return current, true
}

func checkExerciseContentMatch(ex Exercise, ct Content) error {
	data := ct.Data
	if data == nil {
		return fmt.Errorf(
			"exercise %q: content data is empty",
			ex.ID,
		)
	}

	getString := func(key string) string {
		value, _ := data[key].(string)
		return strings.TrimSpace(value)
	}

	getStringSlice := func(key string) []string {
		raw, ok := data[key].([]any)
		if !ok {
			return nil
		}

		result := make([]string, 0, len(raw))
		for _, item := range raw {
			if value, ok := item.(string); ok {
				value = strings.TrimSpace(value)
				if value != "" {
					result = append(result, value)
				}
			}
		}
		return result
	}

	getOptionIDsLocal := func() []string {
		raw, ok := data["options"].([]any)
		if !ok {
			return nil
		}

		ids := make([]string, 0, len(raw))
		for _, item := range raw {
			option, ok := item.(map[string]any)
			if !ok {
				continue
			}

			id, ok := option["id"].(string)
			if ok && strings.TrimSpace(id) != "" {
				ids = append(ids, strings.TrimSpace(id))
			}
		}
		return ids
	}

	contains := func(values []string, target string) bool {
		for _, value := range values {
			if value == target {
				return true
			}
		}
		return false
	}

	switch ex.Type {
	case "single_choice", "image_choice":
		if strings.TrimSpace(ex.CorrectAnswer) == "" {
			return fmt.Errorf(
				"exercise %q: correctAnswer is empty",
				ex.ID,
			)
		}

		optionIDs := getOptionIDsLocal()
		if len(optionIDs) < 2 {
			return fmt.Errorf(
				"exercise %q: content must contain at least 2 options with IDs",
				ex.ID,
			)
		}

		if !contains(optionIDs, ex.CorrectAnswer) {
			return fmt.Errorf(
				"exercise %q: correctAnswer %q does not match any option ID",
				ex.ID,
				ex.CorrectAnswer,
			)
		}

		if answer := getString("correctAnswer"); answer != "" &&
			answer != ex.CorrectAnswer {
			return fmt.Errorf(
				"exercise %q: content correctAnswer %q does not match exercise correctAnswer %q",
				ex.ID,
				answer,
				ex.CorrectAnswer,
			)
		}

	case "true_false":
		if ex.CorrectAnswer != "true" && ex.CorrectAnswer != "false" {
			return fmt.Errorf(
				"exercise %q: correctAnswer must be true or false",
				ex.ID,
			)
		}

		if answer := getString("correctAnswer"); answer != "" &&
			answer != ex.CorrectAnswer {
			return fmt.Errorf(
				"exercise %q: content correctAnswer does not match exercise",
				ex.ID,
			)
		}

	case "multi_choice", "ordering":
		if len(ex.CorrectAnswers) == 0 {
			return fmt.Errorf(
				"exercise %q: correctAnswers is empty",
				ex.ID,
			)
		}

		optionIDs := getOptionIDsLocal()
		if len(optionIDs) == 0 {
			return fmt.Errorf(
				"exercise %q: content options with IDs are required",
				ex.ID,
			)
		}

		for _, answer := range ex.CorrectAnswers {
			if !contains(optionIDs, answer) {
				return fmt.Errorf(
					"exercise %q: correct answer %q does not match any option ID",
					ex.ID,
					answer,
				)
			}
		}

		if answers := getStringSlice("correctAnswers"); len(answers) > 0 {
			if len(answers) != len(ex.CorrectAnswers) {
				return fmt.Errorf(
					"exercise %q: content correctAnswers length does not match exercise",
					ex.ID,
				)
			}

			for _, answer := range ex.CorrectAnswers {
				if !contains(answers, answer) {
					return fmt.Errorf(
						"exercise %q: content correctAnswers does not match exercise",
						ex.ID,
					)
				}
			}
		}

	case "text_input":
		if len(ex.AcceptedAnswers) == 0 {
			return fmt.Errorf(
				"exercise %q: acceptedAnswers is empty",
				ex.ID,
			)
		}

		contentAnswers := getStringSlice("acceptedAnswers")
		if len(contentAnswers) == 0 {
			return fmt.Errorf(
				"exercise %q: content acceptedAnswers is empty",
				ex.ID,
			)
		}

		for _, answer := range ex.AcceptedAnswers {
			if !contains(contentAnswers, answer) {
				return fmt.Errorf(
					"exercise %q: accepted answer %q is missing from content",
					ex.ID,
					answer,
				)
			}
		}

	case "matching":
		if len(ex.CorrectMatches) == 0 {
			return fmt.Errorf(
				"exercise %q: correctMatches is empty",
				ex.ID,
			)
		}

		raw, ok := data["correctMatches"].(map[string]any)
		if !ok {
			return fmt.Errorf(
				"exercise %q: content correctMatches is missing",
				ex.ID,
			)
		}

		for left, expectedRight := range ex.CorrectMatches {
			actualRight, ok := raw[left].(string)
			if !ok || actualRight != expectedRight {
				return fmt.Errorf(
					"exercise %q: content match for %q does not match exercise",
					ex.ID,
					left,
				)
			}
		}

	case "image_hotspot":
		if len(ex.Hotspots) == 0 && ex.Highlight == nil {
			return fmt.Errorf(
				"exercise %q: hotspots and highlight are both empty",
				ex.ID,
			)
		}

	default:
		return fmt.Errorf(
			"exercise %q: unsupported exercise type %q",
			ex.ID,
			ex.Type,
		)
	}

	return nil
}

// ─── option helpers ────────────────────────────────────

func hasOption(ct Content, id string) bool {
	return contains(getOptionIDs(ct, "options"), id)
}

func hasItems(ct Content, ids []string) bool {
	items := getOptionIDs(ct, "items")
	for _, id := range ids {
		if !contains(items, id) {
			return false
		}
	}
	return true
}

func getOptionIDs(ct Content, key string) []string {
	raw, ok := ct.Data[key]
	if !ok {
		return nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	ids := make([]string, 0, len(arr))
	for _, o := range arr {
		m, ok := o.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := m["id"].(string); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func contains(arr []string, s string) bool {
	for _, x := range arr {
		if x == s {
			return true
		}
	}
	return false
}

// validateBehavior проверяет типы полей behavior.
// Поля опциональны, но если есть — должны быть правильного типа.
func validateBehavior(behavior map[string]any, label string) error {
	if behavior == nil {
		return nil
	}

	if v, ok := behavior["mode"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s.mode must be string", label)
		}
		switch s {
		case "learning", "practice", "exam":
		default:
			return fmt.Errorf(
				"%s.mode must be learning, practice or exam, got %q",
				label, s,
			)
		}
	}

	for _, field := range []string{
		"allowSkip", "allowHint", "allowRetry",
		"showWhyWrong", "showBasis",
	} {
		if v, ok := behavior[field]; ok {
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("%s.%s must be boolean", label, field)
			}
		}
	}

	if v, ok := behavior["maxAttempts"]; ok {
		n, ok := v.(float64)
		if !ok {
			return fmt.Errorf("%s.maxAttempts must be number", label)
		}
		if n < 0 || n != float64(int(n)) {
			return fmt.Errorf(
				"%s.maxAttempts must be non-negative integer",
				label,
			)
		}
	}

	if v, ok := behavior["successMessage"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s.successMessage must be string", label)
		}
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s.successMessage must not be empty", label)
		}
	}

	return nil
}

func courseGraphEntryUnit(graph *coursegraph.Graph) string {
	if graph == nil {
		return ""
	}
	for _, node := range graph.Nodes {
		if node.ID == graph.Entry && node.Kind == coursegraph.NodeKindUnit {
			return node.UnitRef
		}
	}
	return ""
}
