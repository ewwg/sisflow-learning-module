package ai

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sisflow/learning-module/internal/policy"
)

type recordingKnowledgeAuthorizer struct {
	roles   []string
	allowed map[string]bool
	err     error
}

func (a *recordingKnowledgeAuthorizer) AuthorizeKnowledgeRead(_ context.Context, roleID, resourceType, resourceCode string) (bool, error) {
	a.roles = append(a.roles, roleID+":"+resourceType+":"+resourceCode)
	return a.allowed[resourceCode], a.err
}

func TestKnowledgeAuthorizationOutcomeFailsClosed(t *testing.T) {
	tests := []struct {
		name    string
		outcome string
		want    bool
	}{
		{name: "allowed", outcome: policy.AuthorizationAllowed, want: true},
		{name: "not allowed", outcome: policy.AuthorizationNotAllowed, want: false},
		{name: "indeterminate", outcome: policy.AuthorizationIndeterminate, want: false},
		{name: "unknown outcome", outcome: "unexpected", want: false},
		{name: "empty outcome", outcome: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := knowledgeAuthorizationAllows(tt.outcome); got != tt.want {
				t.Fatalf("knowledgeAuthorizationAllows(%q) = %t, want %t", tt.outcome, got, tt.want)
			}
		})
	}
}

func TestDataAccessKnowledgeBaseFailsClosedWithoutPolicyAuthorizer(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = (&DataAccess{DB: db}).Read(context.Background(), "local-user", DataReadRequest{
		SourceID: "knowledge_base", RoleID: "trainer", Query: "материал", Limit: 5,
	})
	if err == nil {
		t.Fatal("expected missing Policy Engine adapter to deny KB access")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDataAccessKnowledgeBaseAuthorizesEachCandidateBeforeReturningContent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	observed := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT kind,code,status,visibility,version,version_id,updated_at")).
		WithArgs("материал", 5, 0).
		WillReturnRows(sqlmock.NewRows([]string{"kind", "code", "status", "visibility", "version", "version_id", "updated_at"}).
			AddRow("note", "allowed-note", "reviewed", "internal", 1, int64(0), observed).
			AddRow("note", "denied-note", "draft", "private", 2, int64(0), observed))
	mock.ExpectQuery(`(?s)SELECT 'note',n\.code,n\.title.*WHERE n\.code=\$1.*n\.status=\$2.*n\.version=\$4 AND n\.updated_at=\$5`).
		WithArgs("allowed-note", "reviewed", "internal", 1, observed).
		WillReturnRows(sqlmock.NewRows([]string{"kind", "code", "title", "summary", "body_md", "body_truncated", "status", "visibility", "version", "updated_at", "topic_code", "domain_code"}).
			AddRow("note", "allowed-note", "Allowed", "summary", "secret body", false, "reviewed", "internal", 1, observed, "topic", "domain"))

	authorizer := &recordingKnowledgeAuthorizer{allowed: map[string]bool{"allowed-note": true, "denied-note": false}}
	result, err := (&DataAccess{DB: db, KnowledgeAuthorizer: authorizer}).Read(context.Background(), "local-user", DataReadRequest{
		SourceID: "knowledge_base", RoleID: "trainer", Query: "материал", Limit: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 1 || result.Records[0].RecordID != "note:allowed-note" {
		t.Fatalf("unexpected authorized records: %+v", result.Records)
	}
	if len(authorizer.roles) != 2 || authorizer.roles[0] != "trainer:kb_note:allowed-note" || authorizer.roles[1] != "trainer:kb_note:denied-note" {
		t.Fatalf("authorization did not receive the server role for every candidate: %+v", authorizer.roles)
	}
	var hit map[string]any
	if err := json.Unmarshal(result.Records[0].Value, &hit); err != nil {
		t.Fatal(err)
	}
	if relations, ok := hit["relations"].([]any); !ok || len(relations) != 0 {
		t.Fatalf("unauthorized relation metadata escaped: %s", result.Records[0].Value)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestKnowledgeRuleSetResolverPinsOnlyTheKBPolicy(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(`(?s)SELECT rs\.rule_set_id, rs\.version.*WHERE rs\.policy_id=\$1.*rs\.rule_set_id=\$2.*rs\.decision_type_id=\$3.*rs\.scope=\$4.*MAX\(active\.version\)`).
		WithArgs("sisflow-kb-access", "sisflow-kb-access.default", "kb.read", "kb.read").
		WillReturnRows(sqlmock.NewRows([]string{"rule_set_id", "version"}).AddRow("sisflow-kb-access.default", 1))

	pin, err := (knowledgeAuthorizationRuleSetResolver{db: db}).ResolveAuthorizationRuleSet(context.Background(), policy.AuthorizationRuleSetContext{
		DecisionTypeID: "kb.read", Scope: "kb.read",
	})
	if err != nil {
		t.Fatal(err)
	}
	if pin.RuleSetID != "sisflow-kb-access.default" || pin.Version != 1 {
		t.Fatalf("unexpected Rule Set pin: %+v", pin)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDataAccessKnowledgeBaseDiscardsAllResultsOnAuthorizationError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	observed := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT kind,code,status,visibility,version,version_id,updated_at")).
		WithArgs("материал", 5, 0).
		WillReturnRows(sqlmock.NewRows([]string{"kind", "code", "status", "visibility", "version", "version_id", "updated_at"}).
			AddRow("note", "candidate-1", "reviewed", "internal", 1, int64(0), observed))

	authorizer := &recordingKnowledgeAuthorizer{allowed: map[string]bool{}, err: errors.New("policy registry unavailable")}
	result, err := (&DataAccess{DB: db, KnowledgeAuthorizer: authorizer}).Read(context.Background(), "local-user", DataReadRequest{
		SourceID: "knowledge_base", RoleID: "trainer", Query: "материал", Limit: 5,
	})
	if err == nil {
		t.Fatal("expected authorization infrastructure error")
	}
	if len(result.Records) != 0 {
		t.Fatalf("partially authorized results escaped after error: %+v", result.Records)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
