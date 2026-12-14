package skilllevel

import (
	"os"
	"strings"
	"testing"

	"github.com/sisflow/learning-module/learning/mastery"
)

func TestLoadMappingsValidatesManyToManyAndExplicitPolicy(t *testing.T) {
	input := `{"version":"2.0.0","mappings":[{"concept_id":"c1","skill_id":"s1","skill_code":"skill_one","role":"primary","weight":1,"required":true},{"concept_id":"c1","skill_id":"s2","skill_code":"skill_two","role":"contributing","weight":0.5,"required":false}],"policies":[{"skill_id":"s1","skill_code":"skill_one","version":"1.0.0","aggregation":"minimum"},{"skill_id":"s2","skill_code":"skill_two","version":"1.0.0","aggregation":"weighted_mean"}]}`
	got, err := LoadMappings(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Mappings) != 2 || len(got.Policies) != 2 {
		t.Fatalf("unexpected config: %+v", got)
	}
}

func TestLoadMappingsRequiresPolicyForEverySkill(t *testing.T) {
	input := `{"version":"2.0.0","mappings":[{"concept_id":"c1","skill_id":"s1","skill_code":"skill_one","role":"primary","weight":1}],"policies":[]}`
	if _, err := LoadMappings(strings.NewReader(input)); err == nil {
		t.Fatal("expected missing policy error")
	}
}

func TestLoadMappingsRejectsDuplicatePairButAllowsConceptAcrossSkills(t *testing.T) {
	input := `{"version":"2.0.0","mappings":[{"concept_id":"c1","skill_id":"s1","skill_code":"skill_one","role":"primary","weight":1},{"concept_id":"c1","skill_id":"s1","skill_code":"skill_one","role":"contributing","weight":1}],"policies":[{"skill_id":"s1","skill_code":"skill_one","version":"1","aggregation":"minimum"}]}`
	if _, err := LoadMappings(strings.NewReader(input)); err == nil {
		t.Fatal("expected duplicate pair error")
	}
}

func TestProjectConfiguredSupportsPerSkillPolicies(t *testing.T) {
	file := MappingFile{Version: "2.0.0", Mappings: []Mapping{
		{ConceptID: "c1", SkillID: "s1", SkillCode: "skill_one", Role: "primary", Weight: 1, Required: true},
		{ConceptID: "c2", SkillID: "s1", SkillCode: "skill_one", Role: "contributing", Weight: 1, Required: true},
		{ConceptID: "c1", SkillID: "s2", SkillCode: "skill_two", Role: "primary", Weight: 1, Required: true},
		{ConceptID: "c2", SkillID: "s2", SkillCode: "skill_two", Role: "contributing", Weight: 3, Required: true},
	}, Policies: []SkillPolicy{
		{SkillID: "s1", SkillCode: "skill_one", Version: "1.0.0", Aggregation: AggregateMinimum},
		{SkillID: "s2", SkillCode: "skill_two", Version: "2.0.0", Aggregation: AggregateWeightedMean},
	}}
	states := map[string]mastery.ConceptState{"c1": {ConceptID: "c1", Level: 4}, "c2": {ConceptID: "c2", Level: 2}}
	got, err := ProjectConfigured(file, states)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d skills", len(got))
	}
	if got[0].SkillID != "s1" || got[0].Level != 2 || got[0].PolicyVersion != "1.0.0" {
		t.Fatalf("unexpected minimum projection: %+v", got[0])
	}
	// weighted mean = floor((4*1 + 2*3) / 4) = 2
	if got[1].SkillID != "s2" || got[1].Level != 2 || got[1].PolicyVersion != "2.0.0" {
		t.Fatalf("unexpected weighted projection: %+v", got[1])
	}
	if got[0].MappingVersion != "2.0.0" || got[0].AssessedConcepts != 2 || got[0].TotalConcepts != 2 {
		t.Fatalf("missing projection provenance: %+v", got[0])
	}
}

func TestProjectConfiguredMissingRequiredStateIsNotAssessed(t *testing.T) {
	file := MappingFile{Version: "2", Mappings: []Mapping{{ConceptID: "required", SkillID: "s", SkillCode: "skill", Role: "primary", Weight: 1, Required: true}, {ConceptID: "optional", SkillID: "s", SkillCode: "skill", Role: "contributing", Weight: 1}}, Policies: []SkillPolicy{{SkillID: "s", SkillCode: "skill", Version: "1", Aggregation: AggregateMaximum}}}
	got, err := ProjectConfigured(file, map[string]mastery.ConceptState{"optional": {ConceptID: "optional", Level: 5}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Status != "not_assessed" || got[0].Level != 0 {
		t.Fatalf("unexpected state: %+v", got[0])
	}
}

func TestProjectConfiguredIgnoresMissingOptionalState(t *testing.T) {
	file := MappingFile{Version: "2", Mappings: []Mapping{{ConceptID: "known", SkillID: "s", SkillCode: "skill", Role: "primary", Weight: 1, Required: true}, {ConceptID: "optional", SkillID: "s", SkillCode: "skill", Role: "contributing", Weight: 1}}, Policies: []SkillPolicy{{SkillID: "s", SkillCode: "skill", Version: "1", Aggregation: AggregateMaximum}}}
	got, err := ProjectConfigured(file, map[string]mastery.ConceptState{"known": {ConceptID: "known", Level: 3}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Status != "developing" || got[0].Level != 3 || got[0].AssessedConcepts != 1 {
		t.Fatalf("unexpected state: %+v", got[0])
	}
}

func TestProjectConfiguredRejectsMismatchedConceptState(t *testing.T) {
	file := MappingFile{Version: "2", Mappings: []Mapping{{ConceptID: "c1", SkillID: "s", SkillCode: "skill", Role: "primary", Weight: 1, Required: true}}, Policies: []SkillPolicy{{SkillID: "s", SkillCode: "skill", Version: "1", Aggregation: AggregateMinimum}}}
	if _, err := ProjectConfigured(file, map[string]mastery.ConceptState{"c1": {ConceptID: "other", Level: 1}}); err == nil {
		t.Fatal("expected mismatched ConceptState error")
	}
}

func TestDressesConceptProjectsToCanonicalSkill21(t *testing.T) {
	file, err := os.Open("../skill-mappings.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	config, err := LoadMappings(file)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]mastery.ConceptState{
		"dress_recognition_and_description": {ConceptID: "dress_recognition_and_description", Level: 1},
	}
	projected, err := ProjectConfigured(config, states)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range projected {
		if state.SkillID == "21" {
			if state.SkillCode != "t1_4_platya" || state.Level != 1 || state.Status != "developing" || state.AssessedConcepts != 1 {
				t.Fatalf("unexpected dresses Skill projection: %+v", state)
			}
			return
		}
	}
	t.Fatal("canonical dresses Skill 21 was not projected")
}

func TestRepositorySkillMappingConfigIsValid(t *testing.T) {
	file, err := os.Open("../skill-mappings.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	config, err := LoadMappings(file)
	if err != nil {
		t.Fatal(err)
	}
	if config.Version != "2.1.0" {
		t.Fatalf("mapping version = %q", config.Version)
	}
	foundDress := false
	for _, mapping := range config.Mappings {
		if mapping.ConceptID == "dress_recognition_and_description" {
			foundDress = mapping.SkillID == "21" && mapping.SkillCode == "t1_4_platya" && mapping.TopicID == "21" && mapping.TopicCode == "1.4"
		}
	}
	if !foundDress {
		t.Fatal("dresses Concept is not mapped to canonical Skill 21 / t1_4_platya and Topic 21 / 1.4")
	}
}
