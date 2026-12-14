package runtime

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

type Registry struct {
	Version  string              `json:"version"`
	Defs     map[string]Property `json:"$defs"`
	Elements map[string]Element  `json:"elements"`
}

type Element struct {
	Description string              `json:"description"`
	Bindings    map[string]Property `json:"bindings"`
	Props       map[string]Property `json:"props"`
}



type ScreenDocument struct {
	Screen Screen `json:"screen"`
}

type Screen struct {
	ID       string       `json:"id"`
	Version  string       `json:"version"`
	Layout   Layout       `json:"layout"`
	Elements []ElementDef `json:"elements"`
	Bindings []Binding    `json:"bindings"`
}

type Layout struct {
	Type      string `json:"type"`
	Direction string `json:"direction,omitempty"`
	Align     string `json:"align,omitempty"`
	Justify   string `json:"justify,omitempty"`
	Gap       string `json:"gap,omitempty"`
	Padding   string `json:"padding,omitempty"`
}

type ElementDef struct {
	ID    string         `json:"id"`
	Type  string         `json:"type"`
	Props map[string]any `json:"props,omitempty"`
}

type Binding struct {
	Element  string `json:"element"`
	Property string `json:"property"`
	Source   string `json:"source"`
	Required bool   `json:"required,omitempty"`
	Default  any    `json:"default,omitempty"`
}
type Property struct {
	Type                 string              `json:"type"`
	Ref                  string              `json:"$ref,omitempty"`
	Required             bool                `json:"required,omitempty"`
	Default              any                 `json:"default,omitempty"`
	Enum                 []interface{}       `json:"enum,omitempty"`
	Items                *Property           `json:"items,omitempty"`
	Properties           map[string]Property `json:"properties,omitempty"`
	AdditionalProperties *bool               `json:"additionalProperties,omitempty"`

	// NEW: если задано — значение binding'а трактуется как ID материала,
	// из репозитория тянется URL и подставляется вместо ID.
	// Тип материала должен совпадать ("image", "video", "audio").
	Material string `json:"material,omitempty"`
}
func LoadRegistry(data []byte) (Registry, error) {
	var registry Registry

	if err := json.Unmarshal(data, &registry); err != nil {
		return Registry{}, fmt.Errorf("decode registry: %w", err)
	}

	if registry.Defs == nil {
		registry.Defs = make(map[string]Property)
	}

	if registry.Elements == nil {
		registry.Elements = make(map[string]Element)
	}

	for name, property := range registry.Defs {
		resolved, err := resolveRegistryProperty(
			property,
			registry,
			map[string]bool{name: true},
		)
		if err != nil {
			return Registry{}, fmt.Errorf(
				"resolve $defs/%s: %w",
				name,
				err,
			)
		}

		registry.Defs[name] = resolved
	}

	for elementName, element := range registry.Elements {
		for propertyName, property := range element.Bindings {
			resolved, err := resolveRegistryProperty(
				property,
				registry,
				map[string]bool{},
			)
			if err != nil {
				return Registry{}, fmt.Errorf(
					"resolve element %q binding %q: %w",
					elementName,
					propertyName,
					err,
				)
			}

			element.Bindings[propertyName] = resolved
		}

		for propertyName, property := range element.Props {
			resolved, err := resolveRegistryProperty(
				property,
				registry,
				map[string]bool{},
			)
			if err != nil {
				return Registry{}, fmt.Errorf(
					"resolve element %q prop %q: %w",
					elementName,
					propertyName,
					err,
				)
			}

			element.Props[propertyName] = resolved
		}

		registry.Elements[elementName] = element
	}

	return registry, nil
}

func resolveRegistryProperty(
	property Property,
	registry Registry,
	stack map[string]bool,
) (Property, error) {
	if property.Ref != "" {
		refName, err := parseLocalRef(property.Ref)
		if err != nil {
			return Property{}, err
		}

		if stack[refName] {
			return Property{}, fmt.Errorf(
				"cyclic $ref detected at %q",
				property.Ref,
			)
		}

		definition, ok := registry.Defs[refName]
		if !ok {
			return Property{}, fmt.Errorf(
				"unknown $ref %q",
				property.Ref,
			)
		}

		nextStack := cloneBoolMap(stack)
		nextStack[refName] = true

		resolvedDefinition, err := resolveRegistryProperty(
			definition,
			registry,
			nextStack,
		)
		if err != nil {
			return Property{}, err
		}

		localRequired := property.Required
		hasLocalDefault := property.Default != nil
		localDefault := property.Default

		property = resolvedDefinition
		property.Ref = ""

		if localRequired {
			property.Required = true
		}

		if hasLocalDefault {
			property.Default = localDefault
		}
	}

	if property.Items != nil {
		resolvedItems, err := resolveRegistryProperty(
			*property.Items,
			registry,
			stack,
		)
		if err != nil {
			return Property{}, err
		}

		property.Items = &resolvedItems
	}

	if property.Properties != nil {
		resolvedProperties := make(
			map[string]Property,
			len(property.Properties),
		)

		for name, subProperty := range property.Properties {
			resolved, err := resolveRegistryProperty(
				subProperty,
				registry,
				stack,
			)
			if err != nil {
				return Property{}, fmt.Errorf(
					"property %q: %w",
					name,
					err,
				)
			}

			resolvedProperties[name] = resolved
		}

		property.Properties = resolvedProperties
	}

	return property, nil
}

func parseLocalRef(ref string) (string, error) {
	const prefix = "#/$defs/"

	if !strings.HasPrefix(ref, prefix) {
		return "", fmt.Errorf(
			"unsupported $ref %q: only local #/$defs/... references are supported",
			ref,
		)
	}

	name := strings.TrimPrefix(ref, prefix)

	if name == "" {
		return "", fmt.Errorf("empty $ref name")
	}

	return name, nil
}

func cloneBoolMap(source map[string]bool) map[string]bool {
	result := make(map[string]bool, len(source))

	for key, value := range source {
		result[key] = value
	}

	return result
}

func ValidateScreen(
	screen Screen,
	registry Registry,
) error {
	var errors []string

	if screen.ID == "" {
		errors = append(errors, "screen.id is required")
	}

	if screen.Version == "" {
		errors = append(errors, "screen.version is required")
	}

	if err := validateLayout(screen.Layout); err != nil {
		errors = append(errors, err.Error())
	}

	elementIDs := make(map[string]bool, len(screen.Elements))

	for _, element := range screen.Elements {
		if element.ID == "" {
			errors = append(errors, "element.id is required")
			continue
		}

		if elementIDs[element.ID] {
			errors = append(errors,
				fmt.Sprintf("duplicate element id %q", element.ID),
			)
			continue
		}

		elementIDs[element.ID] = true

		registryElement, ok := registry.Elements[element.Type]
		if !ok {
			errors = append(errors,
				fmt.Sprintf(
					"element %q has unknown element type %q",
					element.ID,
					element.Type,
				),
			)
			continue
		}

		if err := validateElementProps(element, registryElement); err != nil {
			errors = append(errors, err.Error())
		}
	}

	if err := validateBindings(
		screen.Bindings,
		screen.Elements,
		registry,
	); err != nil {
		errors = append(errors, err.Error())
	}

	if len(errors) > 0 {
		return fmt.Errorf(
			"screen validation failed:\n- %s",
			strings.Join(errors, "\n- "),
		)
	}

	return nil
}

func validateLayout(layout Layout) error {
	var errors []string

	switch layout.Type {
	case "stack", "grid", "split":
	default:
		errors = append(errors,
			fmt.Sprintf("invalid layout.type %q", layout.Type),
		)
	}

	if layout.Direction != "" {
		switch layout.Direction {
		case "row", "column":
		default:
			errors = append(errors,
				fmt.Sprintf(
					"invalid layout.direction %q",
					layout.Direction,
				),
			)
		}
	}

	if layout.Align != "" {
		switch layout.Align {
		case "start", "center", "end", "stretch":
		default:
			errors = append(errors,
				fmt.Sprintf(
					"invalid layout.align %q",
					layout.Align,
				),
			)
		}
	}

	if layout.Justify != "" {
		switch layout.Justify {
		case "start", "center", "end", "between":
		default:
			errors = append(errors,
				fmt.Sprintf(
					"invalid layout.justify %q",
					layout.Justify,
				),
			)
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf(
			"layout validation failed:\n- %s",
			strings.Join(errors, "\n- "),
		)
	}

	return nil
}

func validateElementProps(
	element ElementDef,
	registryElement Element,
) error {
	var errors []string

	for propertyName, value := range element.Props {
		property, ok := registryElement.Props[propertyName]
		if !ok {
			errors = append(errors,
				fmt.Sprintf(
					"element %q of type %q has unknown prop %q",
					element.ID,
					element.Type,
					propertyName,
				),
			)
			continue
		}

		if !validateValue(value, property) {
			errors = append(errors,
				fmt.Sprintf(
					"element %q prop %q has invalid value",
					element.ID,
					propertyName,
				),
			)
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf(
			"element %q props validation failed:\n- %s",
			element.ID,
			strings.Join(errors, "\n- "),
		)
	}

	return nil
}

func validateBindings(
	bindings []Binding,
	elements []ElementDef,
	registry Registry,
) error {
	var errors []string

	elementTypes := make(map[string]string, len(elements))

	for _, element := range elements {
		if element.ID != "" {
			elementTypes[element.ID] = element.Type
		}
	}

	seen := make(map[string]bool)

	for _, binding := range bindings {
		elementType, ok := elementTypes[binding.Element]
		if !ok {
			errors = append(errors,
				fmt.Sprintf(
					"binding references unknown element %q",
					binding.Element,
				),
			)
			continue
		}

		registryElement, ok := registry.Elements[elementType]
		if !ok {
			errors = append(errors,
				fmt.Sprintf(
					"unknown element type %q",
					elementType,
				),
			)
			continue
		}

		property, ok := registryElement.Bindings[binding.Property]
		if !ok {
			errors = append(errors,
				fmt.Sprintf(
					"element %q of type %q does not allow binding property %q",
					binding.Element,
					elementType,
					binding.Property,
				),
			)
			continue
		}

		key := binding.Element + ":" + binding.Property

		if seen[key] {
			errors = append(errors,
				fmt.Sprintf(
					"duplicate binding for %s",
					key,
				),
			)
			continue
		}

		seen[key] = true

		if binding.Source == "" {
			errors = append(errors,
				fmt.Sprintf(
					"binding %s has empty source",
					key,
				),
			)
		} else if !validSourcePath(binding.Source) {
			errors = append(errors,
				fmt.Sprintf(
					"binding %s has invalid source %q",
					key,
					binding.Source,
				),
			)
		}

		if binding.Default != nil &&
			!validateValue(binding.Default, property) {
			errors = append(errors,
				fmt.Sprintf(
					"binding %s has invalid default value",
					key,
				),
			)
		}
	}

	// Registry-required means the binding declaration must exist.
	// It does NOT mean the Content value must exist.
	for elementID, elementType := range elementTypes {
		registryElement := registry.Elements[elementType]

		for propertyName, property := range registryElement.Bindings {
			if !property.Required {
				continue
			}

			key := elementID + ":" + propertyName

			if !seen[key] {
				errors = append(errors,
					fmt.Sprintf(
						"required binding missing: element %q property %q",
						elementID,
						propertyName,
					),
				)
			}
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf(
			"binding validation failed:\n- %s",
			strings.Join(errors, "\n- "),
		)
	}

	return nil
}

func validSourcePath(source string) bool {
	if source == "" {
		return false
	}

	parts := strings.Split(source, ".")

	for _, part := range parts {
		if part == "" {
			return false
		}

		for index, char := range part {
			if index == 0 {
				if !isASCIIIdentifierStart(char) {
					return false
				}
			} else if !isASCIIIdentifierPart(char) {
				return false
			}
		}
	}

	return true
}

func isASCIIIdentifierStart(char rune) bool {
	return char >= 'A' && char <= 'Z' ||
		char >= 'a' && char <= 'z' ||
		char == '_'
}

func isASCIIIdentifierPart(char rune) bool {
	return isASCIIIdentifierStart(char) ||
		char >= '0' && char <= '9'
}

func validateValue(
	value any,
	property Property,
) bool {
	switch property.Type {
	case "string":
		if _, ok := value.(string); !ok {
			return false
		}

	case "number":
		if _, ok := value.(float64); !ok {
			return false
		}

	case "boolean":
		if _, ok := value.(bool); !ok {
			return false
		}

	case "array":
		valueArray, ok := value.([]any)
		if !ok {
			return false
		}

		if property.Items == nil {
			return false
		}

		for _, item := range valueArray {
			if !validateValue(item, *property.Items) {
				return false
			}
		}

	case "object":
		valueObject, ok := value.(map[string]any)
		if !ok {
			return false
		}

		for name, childProperty := range property.Properties {
			if childProperty.Required {
				if _, exists := valueObject[name]; !exists {
					return false
				}
			}
		}

		if property.AdditionalProperties != nil &&
			!*property.AdditionalProperties {
			for name := range valueObject {
				if _, exists := property.Properties[name]; !exists {
					return false
				}
			}
		}

		for name, childProperty := range property.Properties {
			childValue, exists := valueObject[name]
			if !exists {
				continue
			}

			if !validateValue(childValue, childProperty) {
				return false
			}
		}

	default:
		return false
	}

	if len(property.Enum) > 0 {
		for _, allowed := range property.Enum {
			if reflect.DeepEqual(value, allowed) {
				return true
			}

			if number, ok := value.(float64); ok {
				if allowedNumber, ok := allowed.(float64); ok &&
					number == allowedNumber {
					return true
				}
			}
		}

		return false
	}

	return true
}
