package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
)

// EventTriggerDispatcher resolves accepted telemetry events through the
// configurable Event -> Trigger -> Action -> Role relation.
type EventTriggerDispatcher struct {
	DB       *sql.DB
	Memories *LearningMemoryWriter
	Initiate func(context.Context, Role, string) (bool, error)
}

// HandleTelemetryEvent evaluates rules only after the source telemetry event
// has been committed. The initial implementation intentionally supports one
// event/action shape: repeated failures in one concrete exercise.
func (d *EventTriggerDispatcher) HandleTelemetryEvent(ctx context.Context, sessionID, eventType string, rawPayload json.RawMessage) error {
	if d == nil || d.DB == nil || d.Initiate == nil {
		return fmt.Errorf("event trigger dispatcher is not configured")
	}
	if eventType != "learning_attempt_completed" {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return fmt.Errorf("decode telemetry payload: %w", err)
	}
	exerciseID := firstPayloadString(payload, "exercise_id", "exerciseId", "unit_id", "unitId")
	if exerciseID == "" {
		return nil
	}
	// Consolidate the completed attempt independently of whether a dialogue
	// trigger is configured or fires. A failed memory write must not block the
	// existing short-window intervention rule or telemetry ingestion.
	if d.Memories != nil {
		updated, memoryErr := d.Memories.UpdateFromCompletedAttempt(ctx, sessionID, exerciseID)
		if memoryErr != nil {
			log.Printf("[AI][warn] event=ai.memory.learning_update_failed session_id=%q exercise_id=%q error=%q", sessionID, exerciseID, memoryErr)
		} else if updated > 0 {
			log.Printf("[AI][info] event=ai.memory.learning_updated session_id=%q exercise_id=%q memories=%d", sessionID, exerciseID, updated)
		}
	}

	var triggerCode, actionType, targetRole string
	var conditions []byte
	err := d.DB.QueryRowContext(ctx, `
		SELECT trigger_code, action_type, target_role, conditions
		FROM public.ai_trigger_rules
		WHERE event_type=$1 AND enabled=true
		ORDER BY priority DESC, trigger_code
		LIMIT 1`, eventType).Scan(&triggerCode, &actionType, &targetRole, &conditions)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load event trigger rule: %w", err)
	}
	if actionType != "analyze_and_initiate_dialogue" {
		return nil
	}
	var cfg struct {
		MinEvaluations  int `json:"min_evaluations"`
		LookbackMinutes int `json:"lookback_minutes"`
	}
	if err := json.Unmarshal(conditions, &cfg); err != nil {
		return fmt.Errorf("decode trigger conditions: %w", err)
	}
	if cfg.MinEvaluations < 1 {
		cfg.MinEvaluations = 6
	}
	if cfg.LookbackMinutes < 1 {
		cfg.LookbackMinutes = 60
	}

	var attempts, incorrect int
	err = d.DB.QueryRowContext(ctx, `
		SELECT COUNT(*), COUNT(*) FILTER (WHERE LOWER(COALESCE(payload->>'correct','false')) <> 'true')
		FROM public.telemetry_events
		WHERE session_id=$1
		  AND event_type='learning_answer_evaluated'
		  AND created_at >= now() - ($3 * interval '1 minute')
		  AND COALESCE(NULLIF(payload->>'exercise_id',''), NULLIF(payload->>'exerciseId',''), NULLIF(payload->>'unit_id',''), NULLIF(payload->>'unitId',''))=$2`,
		sessionID, exerciseID, cfg.LookbackMinutes).Scan(&attempts, &incorrect)
	if err != nil {
		return fmt.Errorf("count exercise evaluations: %w", err)
	}
	if attempts < cfg.MinEvaluations || incorrect != attempts {
		return nil
	}

	// Claim this trigger once per exercise in the activity session. Concurrent
	// telemetry events cannot start duplicate Trainer conversations.
	claim, err := d.DB.ExecContext(ctx, `
		INSERT INTO public.ai_trigger_dispatch_state (session_id, exercise_id, trigger_code)
		VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, sessionID, exerciseID, triggerCode)
	if err != nil {
		return fmt.Errorf("claim exercise trigger: %w", err)
	}
	claimed, err := claim.RowsAffected()
	if err != nil {
		return fmt.Errorf("check exercise trigger claim: %w", err)
	}
	if claimed == 0 {
		return nil
	}

	triggerContext := fmt.Sprintf("Значимое учебное событие SisFlow. Триггер: %s. Сессия: %s. Упражнение: %s. За последние %d минут зарегистрировано %d оценённых попыток, все неправильные. Текущая попытка уже оценена. Проанализируй конкретное затруднение. Не считай его доказательством неспособности пользователя; проверь содержание упражнения, доступные объяснения и характер ошибок. Если помощь уместна, самостоятельно начни диалог.", triggerCode, sessionID, exerciseID, cfg.LookbackMinutes, attempts)
	role := Role(strings.ToLower(strings.TrimSpace(targetRole)))
	started, err := d.Initiate(ctx, role, triggerContext)
	if err != nil {
		// A claim means the role was successfully dispatched, not merely that
		// an attempt was made. Release it so a later event can retry.
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, releaseErr := d.DB.ExecContext(releaseCtx, `
			DELETE FROM public.ai_trigger_dispatch_state
			WHERE session_id=$1 AND exercise_id=$2 AND trigger_code=$3`, sessionID, exerciseID, triggerCode); releaseErr != nil {
			return fmt.Errorf("run role %s for trigger %s: %w (also failed to release dispatch claim: %v)", role, triggerCode, err, releaseErr)
		}
		return fmt.Errorf("run role %s for trigger %s: %w", role, triggerCode, err)
	}
	log.Printf("[AI][info] event=ai.trigger.evaluated trigger=%q role=%q session_id=%q exercise_id=%q attempts=%d initiated=%t", triggerCode, role, sessionID, exerciseID, attempts, started)
	return nil
}

func firstPayloadString(payload map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := payload[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// TriggerContextTimeout is deliberately bounded because telemetry ingestion
// must not wait indefinitely for an AI provider.
const TriggerContextTimeout = 45 * time.Second
