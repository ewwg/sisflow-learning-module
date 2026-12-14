package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/sisflow/learning-module/notifications"
)

const (
	defaultProactivityPollInterval = 30 * time.Second
	defaultProactivityLookback     = 30 * time.Minute
	defaultProactivityCooldown     = 24 * time.Hour
	defaultProactivityBatchSize    = 50
	defaultProactivitySampleSize   = 40
)

// ProactivityWorker observes recent learning telemetry independently of chat
// requests. It creates a user-visible intervention only when InitiationEngine
// finds a conservative, evidence-backed trigger.
type ProactivityWorker struct {
	DB            *sql.DB
	Notifications notifications.Service
	PollInterval  time.Duration
	Lookback      time.Duration
	Cooldown      time.Duration
	BatchSize     int
	SampleSize    int
}

func NewProactivityWorker(db *sql.DB, service notifications.Service) *ProactivityWorker {
	return &ProactivityWorker{
		DB: db, Notifications: service,
		PollInterval: defaultProactivityPollInterval,
		Lookback:     defaultProactivityLookback,
		Cooldown:     defaultProactivityCooldown,
		BatchSize:    defaultProactivityBatchSize,
		SampleSize:   defaultProactivitySampleSize,
	}
}

type proactivitySession struct {
	ID string
}

func (w *ProactivityWorker) RunOnce(ctx context.Context) (int, error) {
	if w == nil || w.DB == nil {
		return 0, errors.New("AI proactivity database is required")
	}
	lookback := w.Lookback
	if lookback <= 0 {
		lookback = defaultProactivityLookback
	}
	batchSize := w.BatchSize
	if batchSize < 1 || batchSize > 500 {
		batchSize = defaultProactivityBatchSize
	}
	sampleSize := w.SampleSize
	if sampleSize < 1 || sampleSize > 200 {
		sampleSize = defaultProactivitySampleSize
	}

	rows, err := w.DB.QueryContext(ctx, `
		SELECT session_id, MAX(created_at)
		FROM public.telemetry_events
		WHERE event_type = 'learning_answer_evaluated'
		  AND created_at >= now() - ($1 * interval '1 second')
		GROUP BY session_id
		ORDER BY MAX(created_at) DESC
		LIMIT $2`, lookback.Seconds(), batchSize)
	if err != nil {
		return 0, fmt.Errorf("find recently active learning sessions: %w", err)
	}
	sessions := make([]proactivitySession, 0, batchSize)
	for rows.Next() {
		var session proactivitySession
		var latest time.Time
		if err := rows.Scan(&session.ID, &latest); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan active learning session: %w", err)
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}

	created := 0
	for _, session := range sessions {
		if err := ctx.Err(); err != nil {
			return created, err
		}
		records, err := w.loadEvidence(ctx, session.ID, lookback, sampleSize)
		if err != nil {
			log.Printf("[AI][warn] event=ai.proactivity.evidence_failed session_id=%q error=%q", session.ID, err)
			continue
		}
		candidate := buildProactivityCandidate(session.ID, records)
		if candidate == nil {
			continue
		}
		item, ok, err := w.persistCandidate(ctx, session.ID, records, *candidate)
		if err != nil {
			log.Printf("[AI][warn] event=ai.proactivity.persist_failed session_id=%q trigger=%q error=%q", session.ID, candidate.TriggerCode, err)
			continue
		}
		if !ok {
			continue
		}
		created++
		if w.Notifications != nil {
			// Autonomous outreach is deliberately In-App only in this stage.
			// External channels require a later explicit user/configuration choice.
			err := w.Notifications.Send(ctx, notifications.Message{
				UserKey: "local-user", Type: "info",
				SourceEventID: "ai-intervention:" + item.ID,
				Title:         item.Title, Body: item.Message,
				Channels: []notifications.Channel{notifications.ChannelInApp},
				Metadata: map[string]interface{}{
					"source": "ai_proactivity", "intervention_id": item.ID,
					"trigger_code": item.TriggerCode, "session_id": session.ID,
				},
			})
			if err != nil {
				log.Printf("[AI][warn] event=ai.proactivity.notification_failed intervention_id=%q error=%q", item.ID, err)
			}
		}
		log.Printf("[AI][info] event=ai.proactivity.intervention_created intervention_id=%q session_id=%q trigger=%q", item.ID, session.ID, item.TriggerCode)
	}
	return created, nil
}

func (w *ProactivityWorker) loadEvidence(ctx context.Context, sessionID string, lookback time.Duration, limit int) ([]ContextEvidence, error) {
	rows, err := w.DB.QueryContext(ctx, `
		SELECT id::text, event_type, payload, created_at
		FROM public.telemetry_events
		WHERE session_id = $1
		  AND event_type IN ('learning_answer_submitted','learning_answer_evaluated','exercise_answer_changed')
		  AND created_at >= now() - ($2 * interval '1 second')
		ORDER BY created_at DESC, id DESC
		LIMIT $3`, sessionID, lookback.Seconds(), limit)
	if err != nil {
		return nil, fmt.Errorf("read session learning evidence: %w", err)
	}
	defer rows.Close()
	out := make([]ContextEvidence, 0, limit)
	for rows.Next() {
		var id, eventType string
		var payload []byte
		var observedAt time.Time
		if err := rows.Scan(&id, &eventType, &payload, &observedAt); err != nil {
			return nil, err
		}
		out = append(out, ContextEvidence{
			SourceID: "telemetry", RecordID: id, SessionID: sessionID,
			EventType: eventType, ObservedAt: &observedAt,
			Value: json.RawMessage(payload), ConfidenceKind: "recorded",
		})
	}
	return out, rows.Err()
}

func buildProactivityCandidate(sessionID string, records []ContextEvidence) *InitiationCandidate {
	analysis := NewBehaviorAnalyzer().Analyze([]DataReadResult{{SourceID: "answers", Records: records}})
	role := NewRoleEngine().Resolve(string(RoleTrainer), "")
	candidates := NewInitiationEngine().Evaluate(role, &analysis)
	if len(candidates) == 0 {
		return nil
	}
	candidate := candidates[0]
	candidate.Evidence["session_id"] = sessionID
	candidate.Evidence["analysis_window"] = "last 30 minutes"
	candidate.Evidence["trigger_source"] = "telemetry_events"
	return &candidate
}

func (w *ProactivityWorker) persistCandidate(ctx context.Context, sessionID string, records []ContextEvidence, candidate InitiationCandidate) (Intervention, bool, error) {
	cooldown := w.Cooldown
	if cooldown <= 0 {
		cooldown = defaultProactivityCooldown
	}
	lastEventID := ""
	if len(records) > 0 {
		lastEventID = records[0].RecordID
	}
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return Intervention{}, false, err
	}
	defer tx.Rollback()

	// Atomic per-session cooldown: concurrent worker instances cannot create
	// repeated proposals inside the configured interval.
	var stateSession string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO public.ai_proactivity_state
			(user_id, session_id, trigger_code, cooldown_until, last_candidate_at, last_event_id)
		VALUES ('local-user',$1,$2,now()+($3 * interval '1 second'),now(),NULLIF($4,''))
		ON CONFLICT (user_id, trigger_code) DO UPDATE
		SET session_id=EXCLUDED.session_id,
		    cooldown_until=now()+($3 * interval '1 second'),
		    last_candidate_at=now(), last_event_id=NULLIF($4,'')
		WHERE public.ai_proactivity_state.cooldown_until <= now()
		RETURNING session_id`, sessionID, candidate.TriggerCode, cooldown.Seconds(), lastEventID).Scan(&stateSession)
	if errors.Is(err, sql.ErrNoRows) {
		return Intervention{}, false, nil
	}
	if err != nil {
		return Intervention{}, false, fmt.Errorf("claim proactivity cooldown: %w", err)
	}

	evidence, err := json.Marshal(candidate.Evidence)
	if err != nil {
		return Intervention{}, false, err
	}
	fingerprint := "proactive:" + sessionID + ":" + candidate.TriggerCode
	var item Intervention
	err = tx.QueryRowContext(ctx, `
		INSERT INTO public.ai_interventions
			(user_id, conversation_id, trigger_code, role, priority, title, message, reason, evidence, status, fingerprint)
		VALUES ('local-user',NULL,$1,$2,$3,$4,$5,$6,$7::jsonb,'pending',$8)
		ON CONFLICT (fingerprint) WHERE status='pending'
		DO UPDATE SET updated_at=now()
		RETURNING id::text,trigger_code,COALESCE(conversation_id::text,''),role,priority,title,message,reason,evidence,status,created_at,updated_at`,
		candidate.TriggerCode, string(candidate.Role), candidate.Priority, candidate.Title,
		candidate.Message, candidate.Reason, string(evidence), fingerprint).Scan(
		&item.ID, &item.TriggerCode, &item.ConversationID, &item.Role, &item.Priority,
		&item.Title, &item.Message, &item.Reason, &item.Evidence, &item.Status,
		&item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Intervention{}, false, fmt.Errorf("insert proactive intervention: %w", err)
	}
	creationMetadata, _ := json.Marshal(map[string]string{"source": "proactivity_worker", "session_id": sessionID})
	if _, err := tx.ExecContext(ctx, `INSERT INTO public.ai_intervention_events(intervention_id,user_id,event_type,actor,metadata) VALUES($1::uuid,'local-user','proposal_created','system',$2::jsonb) ON CONFLICT DO NOTHING`, item.ID, string(creationMetadata)); err != nil {
		return Intervention{}, false, fmt.Errorf("record proactive intervention creation: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE public.ai_proactivity_state SET last_intervention_id=$3::uuid, updated_at=now()
		WHERE user_id='local-user' AND session_id=$1 AND trigger_code=$2`, sessionID, candidate.TriggerCode, item.ID); err != nil {
		return Intervention{}, false, fmt.Errorf("link proactivity state: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Intervention{}, false, err
	}
	return item, true, nil
}

// Run is intentionally inert. The legacy polling loop is not started by the
// server: autonomous AI work must be dispatched from an explicit significant
// event, not from process startup or a periodic scan.
func (w *ProactivityWorker) Run(ctx context.Context) error {
	if w == nil || w.DB == nil {
		return errors.New("AI proactivity worker is not configured")
	}
	<-ctx.Done()
	return ctx.Err()
}
