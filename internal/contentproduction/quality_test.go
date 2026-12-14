package contentproduction

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRuntimeBundleRejectsMissingReferences(t *testing.T) {
	b := RuntimeBundle{Course: RuntimeCourse{ID: "c", Version: "1", Entry: "u", Units: []RuntimeUnit{{ID: "u", Screen: "missing", Content: "missing", Next: ptr("absent")}}}, Screens: map[string]json.RawMessage{}, Contents: map[string]RuntimeContent{}, Exercises: map[string]RuntimeExercise{}, PhotoSlots: map[string]RuntimePhotoSlot{}}
	if len(ValidateRuntimeBundle(b)) < 3 {
		t.Fatal("expected missing screen/content/navigation errors")
	}
}
func TestRuntimeBundleAcceptsValidReferences(t *testing.T) {
	b := RuntimeBundle{Course: RuntimeCourse{ID: "c", Version: "1", Entry: "u", Units: []RuntimeUnit{{ID: "u", Screen: "scr", Content: "c-u"}}}, Screens: map[string]json.RawMessage{"scr": {}}, Contents: map[string]RuntimeContent{"c-u": {ID: "c-u", Data: map[string]any{}}}}
	if errs := ValidateRuntimeBundle(b); len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestRuntimeBundleRejectsUnresolvableRequiredScreenBinding(t *testing.T) {
	b := RuntimeBundle{
		Course:   RuntimeCourse{ID: "c", Version: "1", Entry: "u", Units: []RuntimeUnit{{ID: "u", Screen: "scr", Content: "content-u"}}},
		Screens:  map[string]json.RawMessage{"scr": json.RawMessage(`{"bindings":[{"element":"photo","property":"data","source":"data.photo","required":true}]}`)},
		Contents: map[string]RuntimeContent{"content-u": {ID: "content-u", Data: map[string]any{"title": "No photo"}}},
	}
	errs := ValidateRuntimeBundle(b)
	found := false
	for _, err := range errs {
		if strings.Contains(err, `required binding "photo"."data" cannot resolve source "data.photo"`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected required binding error, got %v", errs)
	}
}

func TestRuntimeBundleAllowsMissingOptionalScreenBinding(t *testing.T) {
	b := RuntimeBundle{
		Course:   RuntimeCourse{ID: "c", Version: "1", Entry: "u", Units: []RuntimeUnit{{ID: "u", Screen: "scr", Content: "content-u"}}},
		Screens:  map[string]json.RawMessage{"scr": json.RawMessage(`{"bindings":[{"element":"photo","property":"data","source":"data.photo","required":false}]}`)},
		Contents: map[string]RuntimeContent{"content-u": {ID: "content-u", Data: map[string]any{"title": "No photo"}}},
	}
	if errs := ValidateRuntimeBundle(b); len(errs) != 0 {
		t.Fatalf("optional missing binding should be accepted, got %v", errs)
	}
}
