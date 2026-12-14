package httpapi

import (
	"testing"

	"github.com/sisflow/learning-module/internal/ai"
)

func TestExplicitMemoryRequest(t *testing.T) {
	tests := []struct {
		input, kind, want string
		ok                bool
	}{
		{"Запомни, что я предпочитаю подробные объяснения", "fact", "я предпочитаю подробные объяснения", true},
		{"Моя цель: освоить конструкцию одежды", "goal", "освоить конструкцию одежды", true},
		{"Я предпочитаю короткие ответы", "preference", "короткие ответы", true},
		{"Привет", "", "", false},
	}
	for _, tt := range tests {
		k, v, ok := explicitMemoryRequest(tt.input)
		if k != tt.kind || v != tt.want || ok != tt.ok {
			t.Errorf("explicitMemoryRequest(%q)=(%q,%q,%t), want (%q,%q,%t)", tt.input, k, v, ok, tt.kind, tt.want, tt.ok)
		}
	}
}

func TestRoleInstructionHasDistinctProfiles(t *testing.T) {
	roles := []ai.Role{ai.RoleCurator, ai.RoleTrainer, ai.RolePsychologist, ai.RoleOwner}
	store := ai.NewPromptStore("")
	seen := map[string]bool{}
	for _, role := range roles {
		instruction, err := store.Role(role)
		if err != nil {
			t.Fatalf("load instruction for role %s: %v", role, err)
		}
		if instruction == "" || seen[instruction] {
			t.Fatalf("missing or duplicate instruction for role %s", role)
		}
		seen[instruction] = true
	}
}
