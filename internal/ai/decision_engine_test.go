package ai

import (
	"strings"
	"testing"
)

func TestDecisionEngineClassifiesAnalyticsStyleWithoutChoosingSources(t *testing.T) {
	role := NewRoleEngine().Resolve("curator", "")
	got := NewDecisionEngine().Decide(DecisionInput{Role: role, Message: "Покажи мои метрики и историю сессий"})
	if got.Intent != "analytics" || got.ContextNeeded || got.ResponseMode != "analysis" {
		t.Fatalf("unexpected decision: %+v", got)
	}
	if len(got.SuggestedSources) != 0 {
		t.Fatalf("DecisionEngine must not choose retrieval sources: %+v", got.SuggestedSources)
	}
	if strings.Contains(got.SystemInstruction(), "suggested_sources") || strings.Contains(got.SystemInstruction(), "context_needed=") {
		t.Fatalf("retrieval hints leaked into model instruction: %s", got.SystemInstruction())
	}
}

func TestDecisionEngineDoesNotInferPsychologicalState(t *testing.T) {
	role := NewRoleEngine().Resolve("psychologist", "")
	got := NewDecisionEngine().Decide(DecisionInput{Role: role, Message: "Мне тревожно"})
	if got.Intent != "reflection" || len(got.SafetyBoundaries) == 0 {
		t.Fatalf("unexpected decision: %+v", got)
	}
	if strings.Contains(got.SystemInstruction(), "context_needed=") {
		t.Fatal("DecisionEngine must not set a context retrieval gate")
	}
}

func TestDecisionEngineDefaultsToDialogue(t *testing.T) {
	role := NewRoleEngine().Resolve("trainer", "")
	got := NewDecisionEngine().Decide(DecisionInput{Role: role, Message: "Привет"})
	if got.Intent != "dialogue" || got.ContextNeeded {
		t.Fatalf("unexpected decision: %+v", got)
	}
}

func TestTrainerDecisionClassifiesLearningStyleOnly(t *testing.T) {
	role := NewRoleEngine().Resolve("trainer", "")
	got := NewDecisionEngine().Decide(DecisionInput{Role: role, Message: "Я не понимаю, почему здесь A-line"})
	if got.Intent != "learning" || got.ContextNeeded || got.ResponseMode != "mentoring" {
		t.Fatalf("unexpected learning-style classification: %+v", got)
	}
	instruction := got.SystemInstruction()
	if strings.Contains(instruction, "suggested_sources") || strings.Contains(instruction, "context_needed=") {
		t.Fatalf("learning classification must not route retrieval: %s", instruction)
	}
}
