package ai

import (
	"strings"
	"testing"
)

// Retrieval must not depend on phrases recognized by DecisionEngine. The
// shared search_user_context tool is offered by the Orchestrator to every role.
func TestDecisionEngineDoesNotGateContextRetrievalByPhrases(t *testing.T) {
	queries := []string{
		"Как меня зовут?",
		"Найди контрольный сценарий CONTEXT-TEST-1209.",
		"Что мы обсуждали о силуэтах?",
		"Продолжим с того места, где остановились.",
		"Я опять столкнулась с той же проблемой.",
		"Скажи, что я обещала сделать на прошлом занятии.",
	}
	for _, roleID := range []string{"curator", "trainer", "psychologist", "owner"} {
		role := NewRoleEngine().Resolve(roleID, "")
		for _, query := range queries {
			t.Run(roleID+"/"+query, func(t *testing.T) {
				decision := NewDecisionEngine().Decide(DecisionInput{Role: role, Message: query})
				if decision.ContextNeeded || len(decision.SuggestedSources) != 0 {
					t.Fatalf("DecisionEngine must not gate retrieval for %s: %+v", query, decision)
				}
				instruction := decision.SystemInstruction()
				if strings.Contains(instruction, "search_user_context") || strings.Contains(instruction, "suggested_sources=") || strings.Contains(instruction, "context_needed=") {
					t.Fatalf("retrieval policy leaked into DecisionEngine: %s", instruction)
				}
			})
		}
	}
}
