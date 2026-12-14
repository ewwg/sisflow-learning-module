// Package skilllevel projects canonical Skill levels from ConceptState.
// It does not read legacy session_skill_results or calculate exercise accuracy.
package skilllevel

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"

	"github.com/sisflow/learning-module/learning/mastery"
)

// MappingFile is the versioned, data-driven Concept -> Skill configuration.
type MappingFile struct {
	Version  string        `json:"version"`
	Mappings []Mapping     `json:"mappings"`
	Policies []SkillPolicy `json:"policies"`
}

type Mapping struct {
	ConceptID string  `json:"concept_id"`
	TopicID   string  `json:"topic_id,omitempty"`
	TopicCode string  `json:"topic_code,omitempty"`
	SkillID   string  `json:"skill_id"`
	SkillCode string  `json:"skill_code"`
	Role      string  `json:"role"`
	Weight    float64 `json:"weight"`
	Required  bool    `json:"required"`
}

// AggregationMethod is deliberately a small closed set. New policies can be
// added without changing the mapping graph or course content.
type AggregationMethod string

const (
	AggregateMinimum      AggregationMethod = "minimum"
	AggregateWeightedMean AggregationMethod = "weighted_mean"
	AggregateMaximum      AggregationMethod = "maximum"
)

type SkillPolicy struct {
	SkillID         string            `json:"skill_id"`
	SkillCode       string            `json:"skill_code"`
	Version         string            `json:"version"`
	Aggregation     AggregationMethod `json:"aggregation"`
	MinimumAssessed int               `json:"minimum_assessed,omitempty"`
}

type SkillState struct {
	SkillID          string   `json:"skill_id"`
	SkillCode        string   `json:"skill_code"`
	Level            int      `json:"level"`
	Status           string   `json:"status"`
	ConceptIDs       []string `json:"concept_ids"`
	AssessedConcepts int      `json:"assessed_concepts"`
	TotalConcepts    int      `json:"total_concepts"`
	MappingVersion   string   `json:"mapping_version"`
	PolicyVersion    string   `json:"policy_version"`
}

// LoadMappings parses and validates the complete mapping/policy document.
// Many-to-many Concept/Skill links are supported; every Skill must have an
// explicit aggregation policy so no universal aggregation rule is implied.
func LoadMappings(r io.Reader) (MappingFile, error) {
	var file MappingFile
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return MappingFile{}, fmt.Errorf("decode Skill mappings: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			return MappingFile{}, fmt.Errorf("decode Skill mappings: multiple JSON values")
		}
		return MappingFile{}, fmt.Errorf("decode trailing Skill mappings data: %w", err)
	}
	if err := ValidateMappings(file); err != nil {
		return MappingFile{}, err
	}
	return file, nil
}

func ValidateMappings(file MappingFile) error {
	if strings.TrimSpace(file.Version) == "" {
		return fmt.Errorf("Skill mappings version is required")
	}
	if len(file.Mappings) == 0 {
		return fmt.Errorf("at least one Concept-to-Skill mapping is required")
	}
	pairs := map[string]bool{}
	skillCodes := map[string]string{}
	conceptsBySkill := map[string]int{}
	for i, m := range file.Mappings {
		if strings.TrimSpace(m.ConceptID) == "" || strings.TrimSpace(m.SkillID) == "" || strings.TrimSpace(m.SkillCode) == "" {
			return fmt.Errorf("mapping %d requires concept_id, skill_id, and skill_code", i)
		}
		if m.Role != "primary" && m.Role != "contributing" {
			return fmt.Errorf("mapping %d has unsupported role %q", i, m.Role)
		}
		if m.Weight <= 0 || math.IsNaN(m.Weight) || math.IsInf(m.Weight, 0) {
			return fmt.Errorf("mapping %d weight must be a finite positive number", i)
		}
		pair := m.ConceptID + "\x00" + m.SkillID
		if pairs[pair] {
			return fmt.Errorf("duplicate Concept-to-Skill mapping for %q and %q", m.ConceptID, m.SkillID)
		}
		pairs[pair] = true
		if code, ok := skillCodes[m.SkillID]; ok && code != m.SkillCode {
			return fmt.Errorf("Skill ID %q has conflicting codes %q and %q", m.SkillID, code, m.SkillCode)
		}
		skillCodes[m.SkillID] = m.SkillCode
		conceptsBySkill[m.SkillID]++
	}
	policies := map[string]bool{}
	for i, p := range file.Policies {
		if strings.TrimSpace(p.SkillID) == "" || strings.TrimSpace(p.SkillCode) == "" || strings.TrimSpace(p.Version) == "" {
			return fmt.Errorf("policy %d requires skill_id, skill_code, and version", i)
		}
		if _, ok := conceptsBySkill[p.SkillID]; !ok {
			return fmt.Errorf("policy %d references unmapped Skill %q", i, p.SkillID)
		}
		if skillCodes[p.SkillID] != p.SkillCode {
			return fmt.Errorf("policy %d Skill code %q does not match mapping code %q", i, p.SkillCode, skillCodes[p.SkillID])
		}
		if policies[p.SkillID] {
			return fmt.Errorf("duplicate aggregation policy for Skill %q", p.SkillID)
		}
		policies[p.SkillID] = true
		switch p.Aggregation {
		case AggregateMinimum, AggregateWeightedMean, AggregateMaximum:
		default:
			return fmt.Errorf("policy %d has unsupported aggregation %q", i, p.Aggregation)
		}
		if p.MinimumAssessed < 0 || p.MinimumAssessed > conceptsBySkill[p.SkillID] {
			return fmt.Errorf("policy %d minimum_assessed is outside mapped Concept count", i)
		}
	}
	for skillID := range conceptsBySkill {
		if !policies[skillID] {
			return fmt.Errorf("Skill %q has no aggregation policy", skillID)
		}
	}
	return nil
}

// ProjectConfigured computes SkillLevel using the policy configured for each
// Skill. Missing required ConceptState blocks assessment; missing optional
// states are ignored. A Skill is not_assessed when too few Concepts are known.
func ProjectConfigured(file MappingFile, states map[string]mastery.ConceptState) ([]SkillState, error) {
	if err := ValidateMappings(file); err != nil {
		return nil, err
	}
	mappingsBySkill := map[string][]Mapping{}
	policies := make(map[string]SkillPolicy, len(file.Policies))
	for _, m := range file.Mappings {
		mappingsBySkill[m.SkillID] = append(mappingsBySkill[m.SkillID], m)
	}
	for _, p := range file.Policies {
		policies[p.SkillID] = p
	}
	out := make([]SkillState, 0, len(mappingsBySkill))
	for skillID, mappings := range mappingsBySkill {
		policy := policies[skillID]
		result := SkillState{SkillID: skillID, SkillCode: policy.SkillCode, MappingVersion: file.Version, PolicyVersion: policy.Version, TotalConcepts: len(mappings)}
		levels := make([]weightedLevel, 0, len(mappings))
		missingRequired := false
		for _, m := range mappings {
			result.ConceptIDs = append(result.ConceptIDs, m.ConceptID)
			state, ok := states[m.ConceptID]
			if !ok {
				if m.Required {
					missingRequired = true
				}
				continue
			}
			if state.ConceptID != "" && state.ConceptID != m.ConceptID {
				return nil, fmt.Errorf("ConceptState key %q contains Concept %q", m.ConceptID, state.ConceptID)
			}
			if state.Level < 0 || state.Level > mastery.MaxLevel {
				return nil, fmt.Errorf("Concept %q has out-of-range level %d", m.ConceptID, state.Level)
			}
			levels = append(levels, weightedLevel{level: state.Level, weight: m.Weight})
		}
		sort.Strings(result.ConceptIDs)
		result.AssessedConcepts = len(levels)
		minimum := policy.MinimumAssessed
		if minimum == 0 {
			minimum = 1
		}
		if missingRequired || len(levels) < minimum {
			result.Level, result.Status = 0, "not_assessed"
		} else {
			level, err := aggregateLevels(policy.Aggregation, levels)
			if err != nil {
				return nil, fmt.Errorf("project Skill %q: %w", skillID, err)
			}
			result.Level = level
			switch {
			case level == 0:
				result.Status = "introduced"
			case level == mastery.MaxLevel:
				result.Status = "mastered"
			default:
				result.Status = "developing"
			}
		}
		out = append(out, result)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SkillID < out[j].SkillID })
	return out, nil
}

type weightedLevel struct {
	level  int
	weight float64
}

func aggregateLevels(method AggregationMethod, levels []weightedLevel) (int, error) {
	if len(levels) == 0 {
		return 0, fmt.Errorf("no assessed Concepts")
	}
	switch method {
	case AggregateMinimum:
		result := mastery.MaxLevel
		for _, item := range levels {
			if item.level < result {
				result = item.level
			}
		}
		return result, nil
	case AggregateMaximum:
		result := 0
		for _, item := range levels {
			if item.level > result {
				result = item.level
			}
		}
		return result, nil
	case AggregateWeightedMean:
		var weighted, total float64
		for _, item := range levels {
			weighted += float64(item.level) * item.weight
			total += item.weight
		}
		if total <= 0 {
			return 0, fmt.Errorf("total mapping weight must be positive")
		}
		return int(math.Floor(weighted/total + 1e-9)), nil
	default:
		return 0, fmt.Errorf("unsupported aggregation %q", method)
	}
}
