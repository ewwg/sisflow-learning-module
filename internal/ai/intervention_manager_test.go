package ai

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestProposeAllowsStandaloneTestProposalWithoutConversation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	manager := NewInterventionManager(db)
	candidate := InitiationCandidate{
		TriggerCode: "manual_test_feedback_loop",
		Role:        RoleTrainer,
		Priority:    "normal",
		Title:       "ТЕСТ: проверка обратной связи",
		Message:     "Тестовое предложение",
		Reason:      "Проверка Stage 7",
		Evidence:    map[string]any{"test": true},
	}

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("INSERT INTO public.ai_interventions(user_id,conversation_id,trigger_code,role,priority,title,message,reason,evidence,status,fingerprint)")+".*").
		WithArgs("local-user", "", "manual_test_feedback_loop", "trainer", "normal", "ТЕСТ: проверка обратной связи", "Тестовое предложение", "Проверка Stage 7", `{"test":true}`, ":trainer:manual_test_feedback_loop").
		WillReturnRows(sqlmock.NewRows([]string{"id", "trigger_code", "conversation_id", "role", "priority", "title", "message", "reason", "evidence", "status", "created_at", "updated_at"}).
			AddRow("test-intervention-id", "manual_test_feedback_loop", "", "trainer", "normal", "ТЕСТ: проверка обратной связи", "Тестовое предложение", "Проверка Stage 7", []byte(`{"test":true}`), "pending", time.Now(), time.Now()))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.ai_intervention_events(intervention_id,user_id,event_type,actor,metadata)")).
		WithArgs("test-intervention-id", "local-user", `{"source":"intervention_manager"}`).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	item, err := manager.Propose(context.Background(), "local-user", "", candidate)
	if err != nil {
		t.Fatal(err)
	}
	if item.ID != "test-intervention-id" || item.ConversationID != "" || item.Status != "pending" {
		t.Fatalf("unexpected proposal: %+v", item)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSetStatusWritesImmutableLifecycleEvent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	manager := NewInterventionManager(db)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT status FROM public.ai_interventions WHERE id=$1::uuid AND user_id=$2 FOR UPDATE")).
		WithArgs("intervention-1", "local-user").WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("pending"))
	mock.ExpectQuery(regexp.QuoteMeta("UPDATE public.ai_interventions SET status=$3,updated_at=now() WHERE id=$1::uuid AND user_id=$2 RETURNING")+".*").
		WithArgs("intervention-1", "local-user", "accepted").WillReturnRows(sqlmock.NewRows([]string{"id", "trigger_code", "conversation_id", "role", "priority", "title", "message", "reason", "evidence", "status", "created_at", "updated_at"}).AddRow("intervention-1", "repeated_learning_errors", "", "trainer", "normal", "Помощь", "Разберём", "Порог", []byte(`{}`), "accepted", time.Now(), time.Now()))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.ai_intervention_events(intervention_id,user_id,event_type,actor,from_status,to_status) VALUES($1::uuid,$2,'status_changed','user',$3,$4)")).
		WithArgs("intervention-1", "local-user", "pending", "accepted").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	item, err := manager.SetStatus(context.Background(), "local-user", "intervention-1", "accepted")
	if err != nil {
		t.Fatal(err)
	}
	if item.Status != "accepted" {
		t.Fatalf("status=%q", item.Status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRecordFeedbackValidatesAndPersistsRating(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	manager := NewInterventionManager(db)
	rating := 4
	mock.ExpectQuery(regexp.QuoteMeta("INSERT INTO public.ai_intervention_events(intervention_id,user_id,event_type,actor,usefulness,comment)")+".*").
		WithArgs("intervention-1", "local-user", rating, "Помогло").
		WillReturnRows(sqlmock.NewRows([]string{"id", "intervention_id", "event_type", "actor", "usefulness", "comment", "metadata", "created_at"}).AddRow(7, "intervention-1", "feedback_submitted", "user", 4, "Помогло", []byte(`{}`), time.Now()))
	event, err := manager.RecordFeedback(context.Background(), "local-user", "intervention-1", &rating, " Помогло ")
	if err != nil {
		t.Fatal(err)
	}
	if event.Usefulness == nil || *event.Usefulness != 4 || event.Comment != "Помогло" {
		t.Fatalf("unexpected event: %+v", event)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRecordFeedbackRejectsEmptyOrOutOfRange(t *testing.T) {
	manager := &InterventionManager{}
	if _, err := manager.RecordFeedback(context.Background(), "local-user", "x", nil, " "); err == nil {
		t.Fatal("expected unavailable store error")
	}
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	manager = NewInterventionManager(db)
	bad := 6
	if _, err := manager.RecordFeedback(context.Background(), "local-user", "x", &bad, ""); err != ErrInvalidInterventionFeedback {
		t.Fatalf("err=%v", err)
	}
}
