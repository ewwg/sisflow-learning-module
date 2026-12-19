package policy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func historyTestDocument() Document {
	return Document{
		PolicyID: ConversationEndPolicyID,
		Version:  2,
		Scope:    "conversation.end",
		Rules: []Rule{{
			ID:     "allow",
			Effect: "allowed",
			When:   []Condition{{Path: "resident.exit_allowed", Operator: "equals", Value: true}},
		}},
	}
}

func historyTestDocumentRaw(t *testing.T) []byte {
	t.Helper()
	raw, err := json.Marshal(historyTestDocument())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func expectNormalizedRuleProjection(mock sqlmock.Sqlmock) {
	ruleSetID := ConversationEndPolicyID + ".default"
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.policy_registry_rule_sets(rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb) ON CONFLICT(rule_set_id,version) DO UPDATE SET policy_id=EXCLUDED.policy_id,policy_version=EXCLUDED.policy_version,decision_type_id=EXCLUDED.decision_type_id,scope=EXCLUDED.scope,metadata=EXCLUDED.metadata")).
		WithArgs(ruleSetID, 2, ConversationEndPolicyID, 2, "conversation.end", "conversation.end", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM public.policy_registry_rules WHERE rule_set_id=$1 AND rule_set_version=$2 AND rule_id NOT IN ($3)")).
		WithArgs(ruleSetID, 2, "allow").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.policy_registry_rules(rule_set_id,rule_set_version,rule_id,priority,rule_order,effect,conditions,rationale) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb,$8) ON CONFLICT(rule_set_id,rule_set_version,rule_id) DO UPDATE SET priority=EXCLUDED.priority,rule_order=EXCLUDED.rule_order,effect=EXCLUDED.effect,conditions=EXCLUDED.conditions,rationale=EXCLUDED.rationale")).
		WithArgs(ruleSetID, 2, "allow", 0, 0, "allowed", sqlmock.AnyArg(), "").
		WillReturnResult(sqlmock.NewResult(0, 1))
}

func TestSaveDraftRegistersDocumentInPublicationHistory(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine := &Engine{DB: db}

	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by) VALUES($1,$2,'draft',$3::jsonb,$4) ON CONFLICT(policy_id,version) DO NOTHING")).
		WithArgs(ConversationEndPolicyID, 2, sqlmock.AnyArg(), "owner").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details) VALUES($1,$2,'document_registered',$3,'{}'::jsonb)")).
		WithArgs(ConversationEndPolicyID, 2, "owner").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	if err := engine.SaveDraft(context.Background(), historyTestDocument(), "owner"); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSaveDraftRejectsImmutableVersionWithoutHistoryMutation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine := &Engine{DB: db}

	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by) VALUES($1,$2,'draft',$3::jsonb,$4) ON CONFLICT(policy_id,version) DO NOTHING")).
		WithArgs(ConversationEndPolicyID, 2, sqlmock.AnyArg(), "owner").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE public.policy_registry_documents SET document=$3::jsonb WHERE policy_id=$1 AND version=$2 AND status='draft'")).
		WithArgs(ConversationEndPolicyID, 2, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	if err := engine.SaveDraft(context.Background(), historyTestDocument(), "owner"); err == nil {
		t.Fatal("expected immutable version to be rejected")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPublishRecordsRetirementAndPublicationAtomically(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine := &Engine{DB: db}

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT status,document FROM public.policy_registry_documents WHERE policy_id=$1 AND version=$2 FOR UPDATE")).
		WithArgs(ConversationEndPolicyID, 2).
		WillReturnRows(sqlmock.NewRows([]string{"status", "document"}).AddRow("draft", historyTestDocumentRaw(t)))
	expectNormalizedRuleProjection(mock)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT version FROM public.policy_registry_documents WHERE policy_id=$1 AND status='published' FOR UPDATE")).
		WithArgs(ConversationEndPolicyID).
		WillReturnRows(sqlmock.NewRows([]string{"version"}).AddRow(int64(1)))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE public.policy_registry_documents SET status='retired' WHERE policy_id=$1 AND version=$2 AND status='published'")).
		WithArgs(ConversationEndPolicyID, int64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details) VALUES($1,$2,'retired',$3,$4::jsonb)")).
		WithArgs(ConversationEndPolicyID, int64(1), "owner", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE public.policy_registry_documents SET status='published',published_by=$3,published_at=now() WHERE policy_id=$1 AND version=$2")).
		WithArgs(ConversationEndPolicyID, 2, "owner").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details) VALUES($1,$2,'published',$3,'{}'::jsonb)")).
		WithArgs(ConversationEndPolicyID, 2, "owner").
		WillReturnResult(sqlmock.NewResult(2, 1))
	mock.ExpectCommit()

	if err := engine.Publish(context.Background(), ConversationEndPolicyID, 2, "owner"); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPublishRollsBackWhenHistoryWriteFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine := &Engine{DB: db}

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT status,document FROM public.policy_registry_documents WHERE policy_id=$1 AND version=$2 FOR UPDATE")).
		WithArgs(ConversationEndPolicyID, 2).
		WillReturnRows(sqlmock.NewRows([]string{"status", "document"}).AddRow("draft", historyTestDocumentRaw(t)))
	expectNormalizedRuleProjection(mock)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT version FROM public.policy_registry_documents WHERE policy_id=$1 AND status='published' FOR UPDATE")).
		WithArgs(ConversationEndPolicyID).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectExec(regexp.QuoteMeta("UPDATE public.policy_registry_documents SET status='published',published_by=$3,published_at=now() WHERE policy_id=$1 AND version=$2")).
		WithArgs(ConversationEndPolicyID, 2, "owner").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details) VALUES($1,$2,'published',$3,'{}'::jsonb)")).
		WithArgs(ConversationEndPolicyID, 2, "owner").
		WillReturnError(errors.New("history unavailable"))
	mock.ExpectRollback()

	if err := engine.Publish(context.Background(), ConversationEndPolicyID, 2, "owner"); err == nil {
		t.Fatal("expected history failure")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPublishRollsBackWhenNormalizedRuleSyncFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine := &Engine{DB: db}

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT status,document FROM public.policy_registry_documents WHERE policy_id=$1 AND version=$2 FOR UPDATE")).
		WithArgs(ConversationEndPolicyID, 2).
		WillReturnRows(sqlmock.NewRows([]string{"status", "document"}).AddRow("draft", historyTestDocumentRaw(t)))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.policy_registry_rule_sets(rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb) ON CONFLICT(rule_set_id,version) DO UPDATE SET policy_id=EXCLUDED.policy_id,policy_version=EXCLUDED.policy_version,decision_type_id=EXCLUDED.decision_type_id,scope=EXCLUDED.scope,metadata=EXCLUDED.metadata")).
		WithArgs(ConversationEndPolicyID+".default", 2, ConversationEndPolicyID, 2, "conversation.end", "conversation.end", sqlmock.AnyArg()).
		WillReturnError(errors.New("registry unavailable"))
	mock.ExpectRollback()

	if err := engine.Publish(context.Background(), ConversationEndPolicyID, 2, "owner"); err == nil {
		t.Fatal("expected normalized registry failure")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
