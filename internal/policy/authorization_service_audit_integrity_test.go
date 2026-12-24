package policy

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

type authorizationAuditArgument func(driver.Value) bool

func (m authorizationAuditArgument) Match(value driver.Value) bool { return m(value) }

func authorizationAuditJSONArgument(want any) sqlmock.Argument {
	return authorizationAuditArgument(func(value driver.Value) bool {
		var raw []byte
		switch typed := value.(type) {
		case string:
			raw = []byte(typed)
		case []byte:
			raw = typed
		default:
			return false
		}
		var got any
		if err := json.Unmarshal(raw, &got); err != nil {
			return false
		}
		wantRaw, err := json.Marshal(want)
		if err != nil {
			return false
		}
		var normalizedWant any
		if err := json.Unmarshal(wantRaw, &normalizedWant); err != nil {
			return false
		}
		return reflect.DeepEqual(got, normalizedWant)
	})
}

func TestAuthorizationAuditPersistsCompleteDecisionSnapshot(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	principal := AuthorizationPrincipal{Kind: "service", ID: "kb-access", Caller: "kb-access-service", RequestID: "audit-integrity-req-1"}
	command := AuthorizationCommand{DecisionTypeID: "authorization.operation", Operation: "kb.document.read", Scope: "kb.document", SubjectRef: "subject-ref-17", ResourceRef: "document-ref-9"}
	subject := AuthorizationSubject{Kind: "human_user", ID: "user-17", Attributes: map[string]any{"subject.status": "active"}}
	resource := AuthorizationResource{Type: "kb_document", ID: "document-9", Attributes: map[string]any{"resource.visibility": "internal"}}
	request := AuthorizationRequest{DecisionTypeID: command.DecisionTypeID, Operation: command.Operation, Scope: command.Scope, Subject: subject, Resource: resource}
	ruleSet := RuleSet{RuleSetID: "authorization.default", Version: 4, PolicyID: "sisflow-authorization", PolicyVersion: 7}
	decision := AuthorizationDecision{Outcome: AuthorizationAllowed, DecisionTypeID: command.DecisionTypeID, MatchedRuleIDs: []string{"allow-active-user"}, MissingContext: []string{"facts.optional_context"}, Rationale: "The active user satisfies the document access rule."}
	facts := map[string]any{"facts.clearance": "approved", "facts.optional_context": true}
	provenance := map[string]FactSource{
		"facts.clearance":        {Provider: "clearance-service", SourceRef: "clearance-record:44"},
		"facts.optional_context": {Provider: "context-service", SourceRef: "context-record:12"},
	}
	requestSnapshot := map[string]any{
		"principal":         principal,
		"command":           command,
		"resolved_subject":  subject,
		"resolved_resource": resource,
		"selected_policy":   map[string]any{"policy_id": ruleSet.PolicyID, "version": ruleSet.PolicyVersion},
		"selected_rule_set": map[string]any{"rule_set_id": ruleSet.RuleSetID, "version": ruleSet.Version},
	}

	mock.ExpectQuery("INSERT INTO public.policy_authorization_decisions").WithArgs(
		principal.RequestID, principal.Kind, principal.ID, principal.Caller,
		command.DecisionTypeID, command.Operation, command.Scope,
		subject.Kind, subject.ID, resource.Type, resource.ID,
		ruleSet.PolicyID, ruleSet.PolicyVersion, ruleSet.RuleSetID, ruleSet.Version,
		decision.Outcome,
		authorizationAuditJSONArgument(decision.MatchedRuleIDs),
		authorizationAuditJSONArgument(decision.MissingContext),
		decision.Rationale,
		authorizationAuditJSONArgument(requestSnapshot),
		authorizationAuditJSONArgument(facts),
		authorizationAuditJSONArgument(provenance),
	).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(404)))

	service := &AuthorizationService{DB: db}
	auditID, err := service.audit(context.Background(), principal, command, request, ruleSet, decision, facts, provenance)
	if err != nil {
		t.Fatalf("persist complete authorization audit: %v", err)
	}
	if auditID != 404 {
		t.Fatalf("unexpected audit id: got %d, want 404", auditID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("authorization audit did not persist the complete expected record: %v", err)
	}
}
