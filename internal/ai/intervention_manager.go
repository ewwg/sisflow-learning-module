package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrInterventionNotFound = errors.New("AI intervention not found")
var ErrInvalidInterventionStatus = errors.New("invalid AI intervention status")
var ErrInvalidInterventionFeedback = errors.New("invalid AI intervention feedback")

type Intervention struct {
	ID             string          `json:"id"`
	TriggerCode    string          `json:"trigger_code"`
	ConversationID string          `json:"conversation_id,omitempty"`
	Role           string          `json:"role"`
	Priority       string          `json:"priority"`
	Title          string          `json:"title"`
	Message        string          `json:"message"`
	Reason         string          `json:"reason"`
	Evidence       json.RawMessage `json:"evidence"`
	Status         string          `json:"status"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type InterventionEvent struct {
	ID             int64           `json:"id"`
	InterventionID string          `json:"intervention_id"`
	EventType      string          `json:"event_type"`
	Actor          string          `json:"actor"`
	FromStatus     string          `json:"from_status,omitempty"`
	ToStatus       string          `json:"to_status,omitempty"`
	Usefulness     *int            `json:"usefulness,omitempty"`
	Comment        string          `json:"comment,omitempty"`
	Metadata       json.RawMessage `json:"metadata"`
	CreatedAt      time.Time       `json:"created_at"`
}

type InterventionManager struct{ DB *sql.DB }

func NewInterventionManager(db *sql.DB) *InterventionManager { return &InterventionManager{DB: db} }

func (m *InterventionManager) Propose(ctx context.Context, userID, conversationID string, candidate InitiationCandidate) (Intervention, error) {
	if m == nil || m.DB == nil {
		return Intervention{}, errors.New("intervention store is unavailable")
	}
	if userID != "local-user" {
		return Intervention{}, errors.New("unsupported user scope")
	}
	if strings.TrimSpace(candidate.TriggerCode) == "" {
		return Intervention{}, errors.New("missing intervention trigger")
	}
	evidence, _ := json.Marshal(candidate.Evidence)
	tx, err := m.DB.BeginTx(ctx, nil)
	if err != nil {
		return Intervention{}, err
	}
	defer tx.Rollback()
	var item Intervention
	err = tx.QueryRowContext(ctx, `
		INSERT INTO public.ai_interventions(user_id,conversation_id,trigger_code,role,priority,title,message,reason,evidence,status,fingerprint)
		VALUES($1,NULLIF($2, '')::uuid,$3,$4,$5,$6,$7,$8,$9::jsonb,'pending',$10)
		ON CONFLICT (fingerprint) WHERE status='pending'
		DO UPDATE SET updated_at=now()
		RETURNING id::text,trigger_code,COALESCE(conversation_id::text,''),role,priority,title,message,reason,evidence,status,created_at,updated_at`,
		userID, conversationID, candidate.TriggerCode, string(candidate.Role), candidate.Priority, candidate.Title, candidate.Message, candidate.Reason, string(evidence), candidate.Fingerprint(conversationID)).Scan(
		&item.ID, &item.TriggerCode, &item.ConversationID, &item.Role, &item.Priority, &item.Title, &item.Message, &item.Reason, &item.Evidence, &item.Status, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Intervention{}, fmt.Errorf("persist AI intervention proposal: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.ai_intervention_events(intervention_id,user_id,event_type,actor,metadata) VALUES($1::uuid,$2,'proposal_created','system',$3::jsonb) ON CONFLICT DO NOTHING`, item.ID, userID, `{"source":"intervention_manager"}`)
	if err != nil {
		return Intervention{}, fmt.Errorf("record AI intervention creation: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return Intervention{}, err
	}
	return item, nil
}

func (m *InterventionManager) List(ctx context.Context, userID string, limit int) ([]Intervention, error) {
	if m == nil || m.DB == nil {
		return nil, errors.New("intervention store is unavailable")
	}
	if userID != "local-user" {
		return nil, errors.New("unsupported user scope")
	}
	if limit < 1 || limit > 100 {
		limit = 30
	}
	rows, err := m.DB.QueryContext(ctx, `SELECT id::text,trigger_code,COALESCE(conversation_id::text,''),role,priority,title,message,reason,evidence,status,created_at,updated_at FROM public.ai_interventions WHERE user_id=$1 ORDER BY created_at DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Intervention{}
	for rows.Next() {
		var v Intervention
		if err := rows.Scan(&v.ID, &v.TriggerCode, &v.ConversationID, &v.Role, &v.Priority, &v.Title, &v.Message, &v.Reason, &v.Evidence, &v.Status, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (m *InterventionManager) SetStatus(ctx context.Context, userID, id, status string) (Intervention, error) {
	if m == nil || m.DB == nil {
		return Intervention{}, errors.New("intervention store is unavailable")
	}
	if userID != "local-user" {
		return Intervention{}, errors.New("unsupported user scope")
	}
	if status != "accepted" && status != "dismissed" && status != "completed" {
		return Intervention{}, ErrInvalidInterventionStatus
	}
	tx, err := m.DB.BeginTx(ctx, nil)
	if err != nil {
		return Intervention{}, err
	}
	defer tx.Rollback()
	var previous string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM public.ai_interventions WHERE id=$1::uuid AND user_id=$2 FOR UPDATE`, id, userID).Scan(&previous); errors.Is(err, sql.ErrNoRows) {
		return Intervention{}, ErrInterventionNotFound
	} else if err != nil {
		return Intervention{}, err
	}
	if previous == "dismissed" || previous == "completed" {
		return Intervention{}, ErrInterventionNotFound
	}
	if (previous == "pending" && status == "completed") || (previous == "accepted" && status == "accepted") {
		return Intervention{}, ErrInvalidInterventionStatus
	}
	var v Intervention
	err = tx.QueryRowContext(ctx, `UPDATE public.ai_interventions SET status=$3,updated_at=now() WHERE id=$1::uuid AND user_id=$2 RETURNING id::text,trigger_code,COALESCE(conversation_id::text,''),role,priority,title,message,reason,evidence,status,created_at,updated_at`, id, userID, status).Scan(&v.ID, &v.TriggerCode, &v.ConversationID, &v.Role, &v.Priority, &v.Title, &v.Message, &v.Reason, &v.Evidence, &v.Status, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return Intervention{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.ai_intervention_events(intervention_id,user_id,event_type,actor,from_status,to_status) VALUES($1::uuid,$2,'status_changed','user',$3,$4)`, id, userID, previous, status); err != nil {
		return Intervention{}, fmt.Errorf("record intervention status change: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return Intervention{}, err
	}
	return v, nil
}

func (m *InterventionManager) RecordFeedback(ctx context.Context, userID, id string, usefulness *int, comment string) (InterventionEvent, error) {
	if m == nil || m.DB == nil {
		return InterventionEvent{}, errors.New("intervention store is unavailable")
	}
	if userID != "local-user" {
		return InterventionEvent{}, errors.New("unsupported user scope")
	}
	comment = strings.TrimSpace(comment)
	if usefulness == nil && comment == "" {
		return InterventionEvent{}, ErrInvalidInterventionFeedback
	}
	if usefulness != nil && (*usefulness < 1 || *usefulness > 5) {
		return InterventionEvent{}, ErrInvalidInterventionFeedback
	}
	if len(comment) > 1000 {
		return InterventionEvent{}, ErrInvalidInterventionFeedback
	}
	var event InterventionEvent
	var rating int
	err := m.DB.QueryRowContext(ctx, `
		INSERT INTO public.ai_intervention_events(intervention_id,user_id,event_type,actor,usefulness,comment)
		SELECT id,user_id,'feedback_submitted','user',$3,NULLIF($4,'')
		FROM public.ai_interventions WHERE id=$1::uuid AND user_id=$2
		RETURNING id,intervention_id::text,event_type,actor,COALESCE(usefulness,0),COALESCE(comment,''),metadata,created_at`, id, userID, usefulness, comment).Scan(
		&event.ID, &event.InterventionID, &event.EventType, &event.Actor, &rating, &event.Comment, &event.Metadata, &event.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return InterventionEvent{}, ErrInterventionNotFound
	}
	if err != nil {
		return InterventionEvent{}, err
	}
	if usefulness != nil {
		event.Usefulness = &rating
	}
	return event, nil
}

func (m *InterventionManager) ListEvents(ctx context.Context, userID, id string, limit int) ([]InterventionEvent, error) {
	if m == nil || m.DB == nil {
		return nil, errors.New("intervention store is unavailable")
	}
	if userID != "local-user" {
		return nil, errors.New("unsupported user scope")
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	rows, err := m.DB.QueryContext(ctx, `SELECT e.id,e.intervention_id::text,e.event_type,e.actor,COALESCE(e.from_status,''),COALESCE(e.to_status,''),e.usefulness,COALESCE(e.comment,''),e.metadata,e.created_at FROM public.ai_intervention_events e JOIN public.ai_interventions i ON i.id=e.intervention_id WHERE e.intervention_id=$1::uuid AND i.user_id=$2 ORDER BY e.created_at DESC,e.id DESC LIMIT $3`, id, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InterventionEvent{}
	for rows.Next() {
		var e InterventionEvent
		if err := rows.Scan(&e.ID, &e.InterventionID, &e.EventType, &e.Actor, &e.FromStatus, &e.ToStatus, &e.Usefulness, &e.Comment, &e.Metadata, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
