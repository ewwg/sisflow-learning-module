package content

import (
	"strings"
	"testing"
)

const validBundleJSON = `{"concepts":[{"id":"c1","title":"Concept","definition":{"version":"1","description":"d","evidence":[{"id":"e1","title":"Evidence","description":"d","levels":[{"level":1,"title":"1","description":"d"},{"level":2,"title":"2","description":"d"},{"level":3,"title":"3","description":"d"},{"level":4,"title":"4","description":"d"},{"level":5,"title":"5","description":"d"}],"sufficiency":{"window":3,"min_successes":2}}],"required_evidence":[{"evidence_id":"e1","required_level":1}],"suitable_mechanics":["m1"]}}],"mechanics":[{"id":"m1","title":"Mechanic","primary_operation":"recognize"}],"capabilities":[{"mechanic_id":"m1","evidence_id":"e1","max_level":1,"evaluation_mode":"backend"}],"variants":[{"id":"v1","concept_id":"c1","mechanic_id":"m1","target_evidence":"e1","target_level":1,"difficulty":1,"payload":{},"version":"1","status":"published"}]}`

func TestValidateContentBundleJSONAcceptsValidBundleAndDefaults(t *testing.T) {
	if issues := ValidateContentBundleJSON([]byte(validBundleJSON)); len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
}
func TestValidateContentBundleJSONRejectsStrictUnknownFields(t *testing.T) {
	data := strings.Replace(validBundleJSON, `"title":"Concept"`, `"title":"Concept","legacy":true`, 1)
	issues := ValidateContentBundleJSON([]byte(data))
	if len(issues) == 0 || issues[0].Path != "concepts[0].legacy" {
		t.Fatalf("expected strict unknown-field issue, got %+v", issues)
	}
}
func TestValidateContentBundleJSONRejectsMalformedNestedValues(t *testing.T) {
	data := strings.Replace(validBundleJSON, `"min_successes":2`, `"min_successes":4`, 1)
	data = strings.Replace(data, `"difficulty":1`, `"difficulty":0`, 1)
	issues := ValidateContentBundleJSON([]byte(data))
	if len(issues) < 2 {
		t.Fatalf("expected sufficiency and difficulty issues, got %+v", issues)
	}
}
func TestValidateContentBundleJSONRejectsDuplicateEvidenceLevels(t *testing.T) {
	data := strings.Replace(validBundleJSON, `{"level":5,"title":"5","description":"d"}`, `{"level":4,"title":"5","description":"d"}`, 1)
	issues := ValidateContentBundleJSON([]byte(data))
	found := false
	for _, issue := range issues {
		if strings.Contains(issue.Message, "duplicate level") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected duplicate level issue, got %+v", issues)
	}
}
