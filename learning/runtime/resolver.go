package runtime

import (
	"fmt"
	"strings"
)

type ResolvedScreen struct {
	ScreenID  string
	Version   string
	Layout    Layout
	Elements  []ResolvedElement
	Materials []Material
}

type ResolvedElement struct {
	ID         string
	Type       string
	Properties map[string]any
}

type ContentDocument struct {
	Content Content `json:"content"`
}

type Content struct {
	ID      string         `json:"id"`
	Version string         `json:"version"`
	Data    map[string]any `json:"data"`
}

type Resolver struct {
	Registry   Registry
	Materials  MaterialRepository
	PhotoSlots map[string]PhotoQuery
	Photos     *PhotoState
}

func NewResolver(
	registry Registry,
	materials MaterialRepository,
	photoSlots map[string]PhotoQuery,
	photos *PhotoState,
) *Resolver {
	if photoSlots == nil {
		photoSlots = make(map[string]PhotoQuery)
	}
	return &Resolver{
		Registry:   registry,
		Materials:  materials,
		PhotoSlots: photoSlots,
		Photos:     photos,
	}
}

func (r *Resolver) Resolve(
	screen Screen,
	content Content,
	unitID string,
) (ResolvedScreen, error) {
	if err := ValidateScreen(screen, r.Registry); err != nil {
		return ResolvedScreen{}, fmt.Errorf("validate screen: %w", err)
	}

	// 1. Элементы с props из registry + screen.
	elements := make(map[string]ResolvedElement, len(screen.Elements))

	for _, element := range screen.Elements {
		registryElement, ok := r.Registry.Elements[element.Type]
		if !ok {
			return ResolvedScreen{}, fmt.Errorf(
				"unknown element type %q", element.Type,
			)
		}

		properties := make(map[string]any)

		for propertyName, property := range registryElement.Props {
			if property.Default != nil {
				properties[propertyName] = property.Default
			}
		}

		for propertyName, value := range element.Props {
			properties[propertyName] = value
		}

		elements[element.ID] = ResolvedElement{
			ID:         element.ID,
			Type:       element.Type,
			Properties: properties,
		}
	}

	// Материалы, использованные в этом экране.
	usedMaterials := make(map[string]Material)

	// 2. Bindings.
	for _, binding := range screen.Bindings {

		// Special: property="data" source="data" → весь content.Data.
		// Special: property="data" source="data" → весь content.Data.
		if binding.Property == "data" && binding.Source == "data" {
			element, ok := elements[binding.Element]
			if !ok {
				return ResolvedScreen{}, fmt.Errorf(
					"binding references unknown element %q",
					binding.Element,
				)
			}
			resolved, err := r.resolveSlotValue(content.Data, unitID)
			if err != nil {
				return ResolvedScreen{}, fmt.Errorf(
					"%s.%s: %w",
					binding.Element, binding.Property, err,
				)
			}
			element.Properties["data"] = redactAnswerKeys(resolved)
			elements[binding.Element] = element
			continue
		}
		element, ok := elements[binding.Element]
		if !ok {
			return ResolvedScreen{}, fmt.Errorf(
				"binding references unknown element %q",
				binding.Element,
			)
		}

		registryElement, ok := r.Registry.Elements[element.Type]
		if !ok {
			return ResolvedScreen{}, fmt.Errorf(
				"unknown element type %q", element.Type,
			)
		}

		propertyDefinition, ok := registryElement.Bindings[binding.Property]
		if !ok {
			return ResolvedScreen{}, fmt.Errorf(
				"unknown binding property %q for element type %q",
				binding.Property, element.Type,
			)
		}

		value, found := resolveSource(content, binding.Source)

		if !found {
			if binding.Default != nil {
				value = binding.Default
				found = true
			} else if propertyDefinition.Default != nil {
				value = propertyDefinition.Default
				found = true
			}
		}

		if !found {
			if binding.Required {
				return ResolvedScreen{}, fmt.Errorf(
					"required binding %q.%q could not resolve source %q",
					binding.Element, binding.Property, binding.Source,
				)
			}
			continue
		}

		// 2b. Всегда пробуем резолвить "@slot" → URL.
		// resolveSlotValue рекурсивно обходит массивы и объекты,
		// не трогая строки без @ и слоты, которых нет в PhotoSlots.

		resolved, err := r.resolveSlotValue(value, unitID)
		if err != nil {
			return ResolvedScreen{}, fmt.Errorf(
				"%s.%s: %w",
				binding.Element, binding.Property, err,
			)
		}
		value = resolved

		// Если binding — общий "data", а пришла строка/число,
		// оборачиваем в объект с ключом по типу элемента.
		if binding.Property == "data" {
			value = wrapDataPrimitive(element.Type, value)
		}

		if !validateValue(value, propertyDefinition) {

			return ResolvedScreen{}, fmt.Errorf(
				"invalid value for %q.%q (source %q)",
				binding.Element, binding.Property, binding.Source,
			)
		}

		element.Properties[binding.Property] = value
		elements[binding.Element] = element
	}

	// 3. Порядок как в screen.Elements.
	result := ResolvedScreen{
		ScreenID:  screen.ID,
		Version:   screen.Version,
		Layout:    screen.Layout,
		Elements:  make([]ResolvedElement, 0, len(screen.Elements)),
		Materials: make([]Material, 0, len(usedMaterials)),
	}

	for _, element := range screen.Elements {
		resolved, ok := elements[element.ID]
		if !ok {
			return ResolvedScreen{}, fmt.Errorf(
				"resolved element %q not found", element.ID,
			)
		}
		resolved.Properties = redactAnswerKeys(resolved.Properties).(map[string]any)
		result.Elements = append(result.Elements, resolved)
	}

	for _, m := range usedMaterials {
		result.Materials = append(result.Materials, m)
	}

	return result, nil
}

// ─── resolveSlotValue ────────────────────────────────────

// resolveSlotValue рекурсивно проходит по значению и резолвит
// все строки вида "@slot_name" в URL материала.
//
// Работает на любой глубине: строка, массив объектов, вложенные объекты.
// Если строка начинается с "@", но слот не найден в PhotoSlots —
// возвращается как есть, без ошибки.
func (r *Resolver) resolveSlotValue(value any, unitID string) (any, error) {
	switch v := value.(type) {

	case string:
		if !strings.HasPrefix(v, "@") {
			return v, nil
		}
		slotName := strings.TrimPrefix(v, "@")
		if slotName == "" {
			return v, nil
		}

		query, ok := r.PhotoSlots[slotName]
		if !ok {
			// Слот не наш — не трогаем.
			return v, nil
		}

		if r.Photos == nil {
			return v, nil
		}

		// Всегда через ResolveLessonPhoto: кэш по имени слота,
		// а не по юниту. Иначе несколько слотов одного упражнения
		// (image_choice) получают одно фото.
		code, err := r.Photos.ResolveLessonPhoto(slotName, query)
		if err != nil {
			return nil, fmt.Errorf("photo slot %q: %w", slotName, err)
		}

		// Заглушка: если фото не нашли — возвращаем пустую строку.
		if code == "no-photo" {
			return "", nil
		}

		if r.Materials == nil {
			return nil, fmt.Errorf(
				"photo slot %q: no material repository", slotName,
			)
		}

		material, err := r.Materials.Get(code)
		if err != nil {
			return nil, fmt.Errorf("photo slot %q: %w", slotName, err)
		}

		return material.Asset, nil

	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			resolved, err := r.resolveSlotValue(item, unitID)
			if err != nil {
				return nil, err
			}
			out[i] = resolved
		}
		return out, nil

	case map[string]any:
		out := make(map[string]any, len(v))
		for k, val := range v {
			resolved, err := r.resolveSlotValue(val, unitID)
			if err != nil {
				return nil, err
			}
			out[k] = resolved
		}
		return out, nil
	}

	return value, nil
}

// ─── resolveSource ───────────────────────────────────────

// resolveSource — dot-path от объекта Content.
//
// Поддерживаемые корни:
//
//	id
//	version
//	data
//
// Примеры:
//
//	id
//	version
//	data.title
//	data.meta.author
//	data.options
//
// Массивы в путях не поддерживаются.
func resolveSource(content Content, source string) (any, bool) {
	if source == "" {
		return nil, false
	}

	parts := strings.Split(source, ".")

	var current any

	switch parts[0] {
	case "id":
		current = content.ID
	case "version":
		current = content.Version
	case "data":
		current = content.Data
	default:
		return nil, false
	}

	for _, part := range parts[1:] {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		value, exists := object[part]
		if !exists {
			return nil, false
		}
		current = value
	}

	return current, true
}

// wrapDataPrimitive превращает «голое» значение в объект,
// который ожидают компоненты фронта.
//
//	heading.data → { text:      "..." }
//	text.data    → { markdown:  "..." }
//	image.data   → { src:       "..." }
//	button.data  → { label:     "..." }
//
// Если значение уже объект/массив — возвращаем как есть.
func wrapDataPrimitive(elementType string, value any) any {
	if _, ok := value.(map[string]any); ok {
		return value
	}
	if _, ok := value.([]any); ok {
		return value
	}
	s, ok := value.(string)
	if !ok {
		return value
	}

	switch elementType {
	case "heading":
		return map[string]any{"text": s}
	case "text":
		return map[string]any{"markdown": s}
	case "image":
		return map[string]any{"src": s}
	case "button":
		return map[string]any{"label": s}
	}
	return value
}

// redactAnswerKeys removes answer-key fields from data sent to the client.
// Evaluation always uses the separately loaded server-side Exercise.
func redactAnswerKeys(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, child := range v {
			switch strings.ToLower(key) {
			case "correctanswer", "correctanswers", "correctanswerid", "correctoptionid", "answerkey", "correct_answer", "correct_answers", "correct_option_id", "answer_key":
				continue
			}
			out[key] = redactAnswerKeys(child)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = redactAnswerKeys(child)
		}
		return out
	default:
		return value
	}
}
