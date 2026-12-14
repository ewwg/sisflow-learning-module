package taskinstance

import (
	"reflect"
	"testing"

	"github.com/sisflow/learning-module/learning/rotation"
)

func publishedVariant() rotation.Variant {
	return rotation.Variant{ID: "variant-1", ConceptID: "concept-1", MechanicID: "single_choice", TargetEvidence: "evidence-1", TargetLevel: 2, Difficulty: 4, Payload: map[string]any{"stimuli": []any{"a", "b", "c", "d"}}, Version: "1.2.0", Status: "published"}
}

func TestMulberry32MatchesTypeScriptSequence(t *testing.T) {
	random, err := NewRandom(7)
	if err != nil {
		t.Fatal(err)
	}
	want := []uint32{50271532, 266108690, 4195786334, 3002305430, 2239590375, 1741702388, 2002453909, 1030470827}
	for i, expected := range want {
		if actual := random.NextUint32(); actual != expected {
			t.Fatalf("value %d = %d, want %d", i, actual, expected)
		}
	}
}

func TestCreateReproducesParametersFromSameSeed(t *testing.T) {
	build := func(variant rotation.Variant, random *Random) (map[string]any, error) {
		stimuli := variant.Payload["stimuli"].([]any)
		shuffled := random.Shuffle(stimuli)
		limit, err := random.Integer(20, 40)
		if err != nil {
			return nil, err
		}
		return map[string]any{"stimulus_order": shuffled, "time_limit_seconds": limit}, nil
	}
	input := CreateInput{ID: "task-1", Variant: publishedVariant(), Seed: 12345, CreatedAt: "2026-11-17T12:00:00.000Z", Build: build}
	first, err := Create(input)
	if err != nil {
		t.Fatal(err)
	}
	input.ID = "task-2"
	second, err := Create(input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Parameters, second.Parameters) {
		t.Fatalf("same seed produced different parameters: %#v vs %#v", first.Parameters, second.Parameters)
	}
	if first.VariantID != "variant-1" || first.VariantVersion != "1.2.0" {
		t.Fatalf("Variant identity not captured: %#v", first)
	}
	if first.Parameters["time_limit_seconds"] == nil {
		t.Fatalf("builder parameters missing: %#v", first.Parameters)
	}
}

func TestShuffleDoesNotMutateVariantPayload(t *testing.T) {
	variant := publishedVariant()
	original := append([]any(nil), variant.Payload["stimuli"].([]any)...)
	random, _ := NewRandom(12345)
	_ = random.Shuffle(variant.Payload["stimuli"].([]any))
	if !reflect.DeepEqual(variant.Payload["stimuli"], original) {
		t.Fatal("shuffle mutated authored Variant payload")
	}
}

func TestCreateRejectsInvalidInputs(t *testing.T) {
	base := CreateInput{ID: "task-1", Variant: publishedVariant(), Seed: 1, CreatedAt: "2026-11-17T12:00:00Z"}
	cases := []struct {
		name   string
		mutate func(*CreateInput)
	}{
		{"empty id", func(v *CreateInput) { v.ID = " " }},
		{"draft variant", func(v *CreateInput) { v.Variant.Status = "draft" }},
		{"empty variant version", func(v *CreateInput) { v.Variant.Version = "" }},
		{"invalid seed", func(v *CreateInput) { v.Seed = uint64(1) << 32 }},
		{"invalid timestamp", func(v *CreateInput) { v.CreatedAt = "not-a-date" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := base
			tc.mutate(&input)
			if _, err := Create(input); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
