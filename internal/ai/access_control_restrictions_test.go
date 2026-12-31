package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sisflow/learning-module/internal/governance"
)

func TestRestrictionResourceTypeAllowed(t *testing.T) {
	for _, resourceType := range []string{"ai_role", "conversation", "course", "module", "exercise", "material"} {
		if !restrictionResourceTypeAllowed(resourceType) {
			t.Errorf("resource type %q should be allowed", resourceType)
		}
	}
	for _, resourceType := range []string{"", "participant", "learning_state", "unknown"} {
		if restrictionResourceTypeAllowed(resourceType) {
			t.Errorf("resource type %q should be rejected", resourceType)
		}
	}
}

func TestDecodeRestrictionPayloadRejectsUnknownFields(t *testing.T) {
	var input accessRestrictionApplyInput
	err := decodeRestrictionPayload(map[string]any{
		"target_subject_id": "sissy",
		"reason":            "test",
		"valid_until":       "2030-01-01T00:00:00Z",
		"rules":             []any{map[string]any{"operation_id": "course.read", "resource_type": "course", "selector_type": "all", "selector_value": "*", "effect": "deny"}},
		"actor_id":          "owner",
	}, &input)
	if err == nil {
		t.Fatal("client-supplied actor identity must be rejected")
	}
}

func TestRestrictionAuthorizationFailsClosedWithoutIAC(t *testing.T) {
	store := governance.NewGraphStore(nil)
	runtime := &GovernanceRuntime{Store: store}
	if err := runtime.authorizeRestrictionTarget(context.Background(), "regime-control-head", "sissy", "apply"); err == nil {
		t.Fatal("restriction operation must fail closed when IAC is unavailable")
	}
}

type restrictionIACAuthorizerStub struct {
	decision governance.IACAccessDecision
	requests []governance.IACAccessRequest
}

func (s *restrictionIACAuthorizerStub) AuthorizeGovernance(_ context.Context, request governance.IACAccessRequest) (governance.IACAccessDecision, error) {
	s.requests = append(s.requests, request)
	return s.decision, nil
}

func restrictionTestRuntime(t *testing.T, db *sql.DB, iac *restrictionIACAuthorizerStub) *GovernanceRuntime {
	t.Helper()
	orgBytes, err := os.ReadFile("../../governance/examples/v1/organization-v7.example.json")
	if err != nil {
		t.Fatalf("read Organization Graph fixture: %v", err)
	}
	var organization governance.OrganizationGraph
	if err := json.Unmarshal(orgBytes, &organization); err != nil {
		t.Fatalf("decode Organization Graph fixture: %v", err)
	}
	definition, err := json.Marshal(organization)
	if err != nil {
		t.Fatalf("encode Organization Graph fixture: %v", err)
	}
	document := governance.Document{ContractVersion: governance.ContractVersion, GraphType: governance.GraphOrganization, ID: organization.ID, Version: organization.Version, Definition: definition}
	documentBytes, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("encode Organization Graph document: %v", err)
	}
	t.Setenv("SISFLOW_TEST_ORGANIZATION_DOCUMENT", string(documentBytes))
	store := governance.NewGraphStore(db)
	store.SetIACAuthorizer(iac)
	return &GovernanceRuntime{
		DB: db, Store: store,
		Selection: governance.GraphSelection{
			Organization: governance.GraphReference{GraphID: organization.ID, Version: organization.Version},
			Policy:       governance.GraphReference{GraphID: "sisflow-ai-governance-policy", Version: 21},
			Workflow:     governance.GraphReference{GraphID: "management-assignment-lifecycle", Version: 4},
		},
	}
}

func expectRestrictionOrganizationGraph(mock sqlmock.Sqlmock, t *testing.T) {
	t.Helper()
	raw, ok := os.LookupEnv("SISFLOW_TEST_ORGANIZATION_DOCUMENT")
	if !ok || raw == "" {
		t.Fatal("Organization Graph test document was not prepared")
	}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT definition,status FROM public.governance_graph_definitions WHERE graph_type=$1 AND graph_id=$2 AND version=$3`)).
		WithArgs(governance.GraphOrganization, "sisflow-organization", 7).
		WillReturnRows(sqlmock.NewRows([]string{"definition", "status"}).AddRow([]byte(raw), "published"))
}

func TestApplyAccessRestrictionUsesIACAndAtomicLifecycle(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	iac := &restrictionIACAuthorizerStub{decision: governance.IACAccessDecision{Allowed: true, Effect: "allow"}}
	runtime := restrictionTestRuntime(t, db, iac)
	expectRestrictionOrganizationGraph(mock, t)
	mock.ExpectBegin()
	constraintID := "11111111-1111-4111-8111-111111111111"
	mock.ExpectQuery("INSERT INTO public.access_control_constraints").
		WithArgs("sissy", "regime-control-head", "test restriction", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(constraintID))
	mock.ExpectExec("INSERT INTO public.access_control_constraint_rules").
		WithArgs(constraintID, "course.read", "course", "exact", "course-a", "deny").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE public.access_control_constraints").
		WithArgs(constraintID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	validUntil := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	result, err := runtime.applyAccessRestriction(context.Background(), "regime-control-head", map[string]any{
		"target_subject_id": "sissy", "reason": "test restriction", "valid_until": validUntil,
		"rules": []any{map[string]any{"operation_id": "course.read", "resource_type": "course", "selector_type": "exact", "selector_value": "course-a", "effect": "deny"}},
	})
	if err != nil {
		t.Fatalf("apply access restriction: %v", err)
	}
	if result["constraint_id"] != constraintID || result["status"] != "active" {
		t.Fatalf("unexpected apply result: %#v", result)
	}
	if len(iac.requests) != 1 || iac.requests[0].SubjectID != "regime-control-head" ||
		iac.requests[0].OperationID != restrictionApplyOperation || iac.requests[0].TargetSubjectID != "sissy" ||
		iac.requests[0].ObjectType != "subject" || iac.requests[0].ObjectID != "sissy" {
		t.Fatalf("restriction IAC request was not server-bound: %+v", iac.requests)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestRevokeAccessRestrictionUsesIACAndAtomicLifecycle(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	iac := &restrictionIACAuthorizerStub{decision: governance.IACAccessDecision{Allowed: true, Effect: "allow"}}
	runtime := restrictionTestRuntime(t, db, iac)
	constraintID := "22222222-2222-4222-8222-222222222222"
	mock.ExpectQuery("SELECT subject_kind, subject_id, status").
		WithArgs(constraintID).
		WillReturnRows(sqlmock.NewRows([]string{"subject_kind", "subject_id", "status"}).AddRow("participant", "sissy", "active"))
	expectRestrictionOrganizationGraph(mock, t)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE public.access_control_constraints").
		WithArgs(constraintID, "owner", "review completed").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	result, err := runtime.revokeAccessRestriction(context.Background(), "owner", map[string]any{
		"constraint_id": constraintID, "reason": "review completed",
	})
	if err != nil {
		t.Fatalf("revoke access restriction: %v", err)
	}
	if result["constraint_id"] != constraintID || result["status"] != "revoked" {
		t.Fatalf("unexpected revoke result: %#v", result)
	}
	if len(iac.requests) != 1 || iac.requests[0].SubjectID != "owner" ||
		iac.requests[0].Attributes["restriction.action"] != "revoke" {
		t.Fatalf("revoke IAC request was not server-bound: %+v", iac.requests)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestApplyAccessRestrictionStopsBeforeTransactionWhenIACDenies(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	iac := &restrictionIACAuthorizerStub{decision: governance.IACAccessDecision{Allowed: false, Effect: "deny", Reason: "not authorized"}}
	runtime := restrictionTestRuntime(t, db, iac)
	expectRestrictionOrganizationGraph(mock, t)
	_, err = runtime.applyAccessRestriction(context.Background(), "administrative-apparatus-head", map[string]any{
		"target_subject_id": "sissy", "reason": "test restriction", "valid_until": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		"rules": []any{map[string]any{"operation_id": "course.read", "resource_type": "course", "selector_type": "all", "selector_value": "*", "effect": "deny"}},
	})
	if err == nil || !strings.Contains(err.Error(), "IAC denied restriction") {
		t.Fatalf("expected IAC denial, got %v", err)
	}
	if len(iac.requests) != 1 {
		t.Fatalf("expected one IAC decision, got %d", len(iac.requests))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}
