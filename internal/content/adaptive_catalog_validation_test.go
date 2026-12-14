package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAdaptiveBundlesRejectsPublishedVariantWithoutCapability(t *testing.T) {
	root := t.TempDir()
	data := `{"concepts":[{"id":"c1","title":"Concept","definition":{"version":"1","description":"d","evidence":[{"id":"e1","title":"Evidence","description":"d","levels":[{"level":1,"title":"1","description":"d"},{"level":2,"title":"2","description":"d"},{"level":3,"title":"3","description":"d"},{"level":4,"title":"4","description":"d"},{"level":5,"title":"5","description":"d"}],"sufficiency":{"window":1,"min_successes":1}}],"required_evidence":[{"evidence_id":"e1","required_level":1}],"suitable_mechanics":["m1"],"required_mechanics":[],"mechanic_coverage":[],"prerequisites":[],"transfer_required":false}}],"mechanics":[{"id":"m1","title":"Mechanic","primary_operation":"recognize","capabilities":[]}],"capabilities":[],"variants":[{"id":"v1","concept_id":"c1","mechanic_id":"m1","target_evidence":"e1","target_level":1,"difficulty":1,"payload":{},"tags":[],"version":"1","status":"published"}]}`
	if err := os.WriteFile(filepath.Join(root, "bundle.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadAdaptiveBundles(root)
	if err == nil || !strings.Contains(err.Error(), "ERROR_CAPABILITY_MISSING") && !strings.Contains(err.Error(), "no capability") {
		t.Fatalf("expected published Variant capability validation error, got %v", err)
	}
}
