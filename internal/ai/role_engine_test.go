package ai

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoleEngineResolvesAllRolesAndOwnerIdentity(t *testing.T) {
	engine := NewRoleEngine()
	cases := []struct {
		input string
		want  Role
	}{
		{"curator", RoleCurator}, {"trainer", RoleTrainer}, {"psychologist", RolePsychologist}, {"owner", RoleOwner}, {"content_provider", RoleContentProvider}, {"girlfriend", Role("girlfriend")}, {"new_runtime_role", Role("new_runtime_role")},
	}
	for _, tc := range cases {
		got := engine.Resolve(tc.input, "")
		if got.ID != tc.want {
			t.Fatalf("Resolve(%q)=%q want %q", tc.input, got.ID, tc.want)
		}
	}
	owner := engine.Resolve("owner", "")
	if owner.Authority != "role" {
		t.Fatalf("owner authority=%q", owner.Authority)
	}
	for _, id := range []string{"owner", "curator", "trainer", "psychologist", "content_provider", "custom_role"} {
		if got := engine.Resolve(id, "").Authority; got != "role" {
			t.Errorf("role %q was granted implicit authority %q", id, got)
		}
	}
	ownerPrompt, err := NewPromptStore("").Role(RoleOwner)
	if err != nil {
		t.Fatalf("load Owner prompt: %v", err)
	}
	if !strings.Contains(ownerPrompt, "Не заявляй") {
		t.Fatalf("Owner prompt lacks action boundary: %s", ownerPrompt)
	}
	for _, required := range []string{"`decide_analysis`", "`analysis.approved`", "Не передавай `analysis.approved` через `advance_process.context`", "директиву только на узле `directive`"} {
		if !strings.Contains(ownerPrompt, required) {
			t.Errorf("Owner prompt missing mandatory Governance instruction %q", required)
		}
	}
}

func TestRoleEngineKeepsCurrentRoleWhenNoNewRoleRequested(t *testing.T) {
	got := NewRoleEngine().Resolve("", "trainer")
	if got.ID != RoleTrainer {
		t.Fatalf("got role %q", got.ID)
	}
}

func TestTrainerPromptDefinesLongitudinalTeachingBehavior(t *testing.T) {
	trainerPrompt, err := NewPromptStore("").Role(RoleTrainer)
	if err != nil {
		t.Fatalf("load Trainer prompt: %v", err)
	}
	for _, required := range []string{
		"Непрерывность обучения",
		"Не считай один правильный ответ доказательством освоения навыка",
		"Если прежний подход не помог, измени его",
		"Не выдумывай названия существующих курсов",
	} {
		if !strings.Contains(trainerPrompt, required) {
			t.Errorf("Trainer prompt missing %q", required)
		}
	}
}

func TestContentProviderRoleUsesDedicatedPromptAndGovernanceIdentity(t *testing.T) {
	role := NewRoleEngine().Resolve("content_provider", "")
	if role.ID != RoleContentProvider {
		t.Fatalf("role=%q", role.ID)
	}
	prompt, err := NewPromptStore("").Role(RoleContentProvider)
	if err != nil {
		t.Fatalf("load Content Provider prompt: %v", err)
	}
	if !strings.Contains(prompt, "Content Provider") {
		t.Fatalf("unexpected prompt: %s", prompt)
	}
	if got := governanceParticipantForRole(RoleContentProvider); got != "content-provider" {
		t.Fatalf("Governance participant=%q", got)
	}
}

func TestOwnerGovernanceInstructionsCannotBeOverridden(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "owner.md"), []byte("custom runtime owner prompt"), 0600); err != nil {
		t.Fatal(err)
	}
	prompt, err := NewPromptStore(dir).Role(RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "custom runtime owner prompt") {
		t.Fatalf("runtime Owner prompt was not retained: %s", prompt)
	}
	for _, required := range []string{"Обязательный порядок Governance-делегирования", "`decide_analysis`", "`analysis.approved`"} {
		if !strings.Contains(prompt, required) {
			t.Errorf("mandatory Governance instruction %q was shadowed by runtime override: %s", required, prompt)
		}
	}
	if strings.Contains(prompt, `"analysis":{"approved":true}`) || strings.Contains(prompt, "context_equals") {
		t.Fatalf("runtime Owner prompt contains obsolete v3 decision instructions: %s", prompt)
	}
}

func TestRoleEngineRejectsInvalidRoleIDsWithoutAcceptingThem(t *testing.T) {
	engine := NewRoleEngine()
	if engine.Valid("not a role") || engine.Valid("../owner") || engine.Valid("") {
		t.Fatal("invalid role ID was accepted")
	}
	if got := engine.Resolve("not a role", "").ID; got != RoleCurator {
		t.Fatalf("invalid role fallback=%q want %q", got, RoleCurator)
	}
}

func TestPromptStoreLoadsPromptForDynamicRoleID(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "girlfriend.md"), []byte("runtime girlfriend prompt"), 0600); err != nil {
		t.Fatal(err)
	}
	prompt, err := NewPromptStore(dir).ChatRole(Role("girlfriend"))
	if err != nil {
		t.Fatal(err)
	}
	if prompt != "runtime girlfriend prompt" {
		t.Fatalf("unexpected dynamic role prompt: %q", prompt)
	}
}
