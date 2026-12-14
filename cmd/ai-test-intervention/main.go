// Command ai-test-intervention creates one explicitly marked test proposal
// through the production InterventionManager.Propose path.
// It does not create a conversation, send notifications, or modify learning data.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/ai"
	"github.com/sisflow/learning-module/internal/config"
)

func main() {
	if os.Getenv("SISFLOW_ALLOW_TEST_INTERVENTION") != "1" {
		log.Fatal("refusing to write: set SISFLOW_ALLOW_TEST_INTERVENTION=1 to confirm this is an intentional test run")
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL is not configured")
	}

	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		log.Fatalf("connect database: %v", err)
	}

	candidate := ai.InitiationCandidate{
		TriggerCode: "manual_test_feedback_loop",
		Role:        ai.RoleTrainer,
		Priority:    "normal",
		Title:       "ТЕСТ: проверка обратной связи",
		Message:     "Это тестовое предложение SisFlow. Нажмите «Принять», «Отклонить» или «Завершить», затем при желании оцените полезность. Учебные данные не изменяются.",
		Reason:      "Создано вручную штатной командой для проверки Stage 7: списка предложений, смены статуса, журнала событий и оценки полезности.",
		Evidence: map[string]any{
			"test":       true,
			"test_kind":  "stage7_intervention_feedback_loop",
			"created_by": "cmd/ai-test-intervention",
		},
	}

	item, err := ai.NewInterventionManager(db).Propose(ctx, "local-user", "", candidate)
	if err != nil {
		log.Fatalf("create test proposal through InterventionManager.Propose: %v", err)
	}

	result := map[string]any{
		"created":           true,
		"test":              true,
		"intervention_id":   item.ID,
		"trigger_code":      item.TriggerCode,
		"role":              item.Role,
		"status":            item.Status,
		"conversation_id":   item.ConversationID,
		"feedback_api":      "/api/v1/ai/interventions/" + item.ID + "/feedback",
		"events_api":        "/api/v1/ai/interventions/" + item.ID + "/events",
		"list_api":          "/api/v1/ai/interventions",
		"notifications":     false,
		"learning_modified": false,
	}
	encoded, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(encoded))
}
