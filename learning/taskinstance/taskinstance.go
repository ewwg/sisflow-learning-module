// Package taskinstance creates deterministic, reproducible presentations from
// immutable published Variants. It is an internal Go backend component.
package taskinstance

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/sisflow/learning-module/learning/rotation"
)

const maxUint32 = uint64(math.MaxUint32)

// TaskInstance records the exact immutable Variant version and the seed and
// parameters needed to reproduce one concrete presentation.
type TaskInstance struct {
	ID             string         `json:"id"`
	VariantID      string         `json:"variant_id"`
	VariantVersion string         `json:"variant_version"`
	Seed           uint32         `json:"seed"`
	Parameters     map[string]any `json:"parameters"`
	CreatedAt      string         `json:"created_at"`
}

// Random is the Mulberry32 generator used by the former TypeScript
// implementation. Keeping the same algorithm preserves cross-language seeds
// and deterministic presentation order during migration.
type Random struct{ state uint32 }

func NewRandom(seed uint64) (*Random, error) {
	if seed > maxUint32 {
		return nil, errors.New("seed must be an unsigned 32-bit integer")
	}
	return &Random{state: uint32(seed)}, nil
}

func (r *Random) NextUint32() uint32 {
	value := r.state + 0x6d2b79f5
	r.state = value
	value = imul(value^(value>>15), value|1)
	value ^= value + imul(value^(value>>7), value|61)
	return value ^ (value >> 14)
}

func imul(a, b uint32) uint32 { return uint32(uint64(a) * uint64(b)) }

func (r *Random) Next() float64 { return float64(r.NextUint32()) / 4294967296.0 }

func (r *Random) Integer(minimum, maximum int64) (int64, error) {
	if maximum < minimum {
		return 0, errors.New("integer bounds must have maximum >= minimum")
	}
	span := uint64(maximum) - uint64(minimum)
	if span >= maxUint32+1 {
		return 0, errors.New("integer range is too large")
	}
	rangeSize := span + 1
	return minimum + int64(math.Floor(r.Next()*float64(rangeSize))), nil
}

// Shuffle returns a copy and never mutates the authored Variant payload.
func (r *Random) Shuffle(items []any) []any {
	result := append([]any(nil), items...)
	for index := len(result) - 1; index > 0; index-- {
		other, _ := r.Integer(0, int64(index))
		result[index], result[other] = result[other], result[index]
	}
	return result
}

// ParameterBuilder is a mechanic-specific deterministic presentation builder.
// It must use only the supplied Random and authored Variant data.
type ParameterBuilder func(variant rotation.Variant, random *Random) (map[string]any, error)

type CreateInput struct {
	ID        string
	Variant   rotation.Variant
	Seed      uint64
	CreatedAt string
	Build     ParameterBuilder
}

func Create(input CreateInput) (TaskInstance, error) {
	if strings.TrimSpace(input.ID) == "" {
		return TaskInstance{}, errors.New("task instance id is required")
	}
	if input.Variant.Status != "published" {
		return TaskInstance{}, fmt.Errorf("cannot create a TaskInstance from %s Variant %s", input.Variant.Status, input.Variant.ID)
	}
	if strings.TrimSpace(input.Variant.ID) == "" || strings.TrimSpace(input.Variant.Version) == "" ||
		strings.TrimSpace(input.Variant.ConceptID) == "" || strings.TrimSpace(input.Variant.MechanicID) == "" ||
		strings.TrimSpace(input.Variant.TargetEvidence) == "" {
		return TaskInstance{}, errors.New("Variant id, version, concept_id, mechanic_id, and target_evidence are required")
	}
	if input.Variant.TargetLevel < 1 || input.Variant.TargetLevel > 5 || input.Variant.Difficulty < 1 {
		return TaskInstance{}, errors.New("Variant target_level must be 1..5 and difficulty must be positive")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, input.CreatedAt)
	if err != nil {
		return TaskInstance{}, errors.New("created_at must be a valid RFC3339 date-time with timezone")
	}
	random, err := NewRandom(input.Seed)
	if err != nil {
		return TaskInstance{}, err
	}
	parameters := map[string]any{}
	if input.Build != nil {
		parameters, err = input.Build(input.Variant, random)
		if err != nil {
			return TaskInstance{}, fmt.Errorf("build TaskInstance parameters: %w", err)
		}
		if parameters == nil {
			parameters = map[string]any{}
		}
	}
	// JSON round-trip detaches nested maps/slices from caller-owned content.
	encoded, err := json.Marshal(parameters)
	if err != nil {
		return TaskInstance{}, fmt.Errorf("encode TaskInstance parameters: %w", err)
	}
	var detached map[string]any
	if err := json.Unmarshal(encoded, &detached); err != nil {
		return TaskInstance{}, fmt.Errorf("copy TaskInstance parameters: %w", err)
	}
	if detached == nil {
		detached = map[string]any{}
	}
	return TaskInstance{
		ID: input.ID, VariantID: input.Variant.ID, VariantVersion: input.Variant.Version,
		Seed: uint32(input.Seed), Parameters: detached,
		CreatedAt: createdAt.Format(time.RFC3339Nano),
	}, nil
}
