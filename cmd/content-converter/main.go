package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr,
			"usage: content-converter <in.json> <out.json>")
		os.Exit(2)
	}

	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		fatal(err)
	}

	var bundle map[string]any
	if err := json.Unmarshal(data, &bundle); err != nil {
		fatal(err)
	}

	courses, ok := bundle["course"].(map[string]any)
	if !ok {
		fatal(fmt.Errorf("no course section"))
	}

	units, ok := courses["units"].([]any)
	if !ok {
		fatal(fmt.Errorf("no units"))
	}

	screens, ok := bundle["screens"].(map[string]any)
	if !ok {
		fatal(fmt.Errorf("no screens"))
	}

	contents, ok := bundle["contents"].(map[string]any)
	if !ok {
		fatal(fmt.Errorf("no contents"))
	}

	converted := 0

	for _, u := range units {
		unit, ok := u.(map[string]any)
		if !ok {
			continue
		}

		screenID, _ := unit["screen"].(string)
		contentID, _ := unit["content"].(string)
		if screenID == "" || contentID == "" {
			continue
		}

		screen, ok := screens[screenID].(map[string]any)
		if !ok {
			continue
		}

		content, ok := contents[contentID].(map[string]any)
		if !ok {
			continue
		}

		contentData, _ := content["data"].(map[string]any)
		if contentData == nil {
			contentData = map[string]any{}
		}

		elements, _ := screen["elements"].([]any)
		bindings, _ := screen["bindings"].([]any)

		// 1. Собираем список element_id, чтобы знать какие элементы есть.
		elementIDs := make(map[string]bool)
		for _, e := range elements {
			el, ok := e.(map[string]any)
			if !ok {
				continue
			}
			id, _ := el["id"].(string)
			if id != "" {
				elementIDs[id] = true
			}
		}

		// 2. Для каждого элемента — свой объект data.
		elementData := make(map[string]map[string]any)
		for id := range elementIDs {
			elementData[id] = map[string]any{}
		}

		// 3. Пробегаем по bindings, раскладываем значения в elementData.
		for _, b := range bindings {
			binding, ok := b.(map[string]any)
			if !ok {
				continue
			}

			elemID, _ := binding["element"].(string)
			property, _ := binding["property"].(string)
			source, _ := binding["source"].(string)
			def := binding["default"]
			required, _ := binding["required"].(bool)

			if elemID == "" || property == "" {
				continue
			}
			if _, exists := elementData[elemID]; !exists {
				continue
			}

			var (
				value any
				found bool
			)
			if source == "data" {
				// Rich-компонент в старом формате: весь content.data —
				// это и есть data этого элемента. Без лишней обёртки.
				for k, v := range contentData {
					elementData[elemID][k] = v
				}
				continue
			} else if strings.HasPrefix(source, "data.") {

				path := strings.TrimPrefix(source, "data.")
				value, found = resolvePath(contentData, path)
			}

			if !found && def != nil {
				value = def
				found = true
			}

			if !found {
				if required {
					fmt.Fprintf(os.Stderr,
						"warning: %s.%s required, source %q missing\n",
						elemID, property, source)
				}
				continue
			}

			elementData[elemID][property] = value
		}

		// 4. Новые bindings: по одному на каждый элемент.
		newBindings := make([]any, 0, len(elements))
		newData := make(map[string]any, len(elements))

		for _, e := range elements {
			el, ok := e.(map[string]any)
			if !ok {
				continue
			}
			id, _ := el["id"].(string)
			if id == "" {
				continue
			}

			newData[id] = elementData[id]

			newBindings = append(newBindings, map[string]any{
				"element":  id,
				"property": "data",
				"source":   "data." + id,
				"required": true,
			})
		}

		content["data"] = newData
		screen["bindings"] = newBindings
		converted++
	}

	out, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		fatal(err)
	}

	if err := os.WriteFile(os.Args[2], out, 0644); err != nil {
		fatal(err)
	}

	fmt.Printf("converted %d units\n", converted)
	fmt.Printf("wrote %s\n", os.Args[2])
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func resolvePath(obj map[string]any, path string) (any, bool) {
	if path == "" {
		return nil, false
	}
	parts := strings.Split(path, ".")
	var current any = obj
	for _, p := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[p]
		if !exists {
			return nil, false
		}
		current = v
	}
	return current, true
}
