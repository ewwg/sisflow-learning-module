package policy

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAuthorizationServiceMissingRequiredFactIsIndeterminate(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	expectNegativePipelineFactRegistry(mock, "approved")

	allowConditions := []byte(`[{"path":"facts.pipeline_clearance","operator":"equals","value":"approved"}]`)
	denyConditions := []byte(`[{"path":"facts.pipeline_clearance","operator":"equals","value":"blocked"}]`)
	mock.ExpectQuery("SELECT[\\s\\S]*FROM public.policy_registry_rule_sets rs").
		WithArgs("authorization.pipeline-negative", 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"rule_set_id", "version", "policy_id", "policy_version", "decision_type_id", "scope", "outcomes",
			"rule_id", "effect", "priority", "rule_order", "conditions", "rationale",
		}).
			AddRow("authorization.pipeline-negative", 1, "sisflow-authorization", 1,
				"authorization.operation", "kb.document", []byte(`["allowed","not_allowed","indeterminate"]`),
				"allow-on-approved-clearance", AuthorizationAllowed, 20, 0, allowConditions,
				"Clearance approved.").AddRow("authorization.pipeline-negative", 1, "sisflow-authorization", 1,
				"authorization.operation", "kb.document", []byte(`["allowed","not_allowed","indeterminate"]`),
				"deny-on-blocked-clearance", AuthorizationNotAllowed, 10, 1, denyConditions,
				"Clearance blocked."))

	mock.ExpectQuery("SELECT source_rule_id, target_rule_id, relation_type, metadata").
		WithArgs("authorization.pipeline-negative", 1).
		WillReturnRows(sqlmock.NewRows([]string{"source_rule_id", "target_rule_id", "relation_type", "metadata"}))

	mock.ExpectQuery("INSERT INTO public.policy_authorization_decisions").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(901)))

	subjectResolver := negativePipelineSubjectResolver(func(context.Context, AuthorizationPrincipal, string) (AuthorizationSubject, error) {
		return AuthorizationSubject{Kind: "human_user", ID: "missing-fact-user"}, nil
	})
	resourceResolver := negativePipelineResourceResolver(func(context.Context, AuthorizationPrincipal, AuthorizationSubject, string) (AuthorizationResource, error) {
		return AuthorizationResource{Type: "kb_document", ID: "missing-fact-document"}, nil
	})
	ruleSetResolver := negativePipelineRuleSetResolver(func(context.Context, AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
		return AuthorizationRuleSetPin{RuleSetID: "authorization.pipeline-negative", Version: 1}, nil
	})

	service := &AuthorizationService{
		DB:               db,
		SubjectResolver:  subjectResolver,
		ResourceResolver: resourceResolver,
		RuleSetResolver:  ruleSetResolver,
		FactProviders: []AuthorizationFactProvider{
			negativePipelineFactProvider{
				name: "pipeline-clearance-service",
				keys: []string{"facts.pipeline_clearance"},
				// The provider succeeded but could not confirm the registered fact.
				facts: map[string]any{},
			},
		},
	}

	result, err := service.Authorize(context.Background(), AuthorizationPrincipal{
		Kind: "service", ID: "missing-fact-test", Caller: "authorization-missing-fact-test", RequestID: "missing-fact-1",
	}, AuthorizationCommand{
		DecisionTypeID: "authorization.operation", Operation: "kb.document.read", Scope: "kb.document",
		SubjectRef: "subject-ref", ResourceRef: "resource-ref",
	})
	if err != nil {
		t.Fatalf("missing fact should produce an auditable indeterminate decision, not a pipeline error: %v", err)
	}
	if result.Decision.Outcome != AuthorizationIndeterminate {
		t.Fatalf("missing required fact must never produce an allow: got %q, decision=%#v",
			result.Decision.Outcome, result.Decision)
	}
	if len(result.Decision.MissingContext) != 1 || result.Decision.MissingContext[0] != "facts.pipeline_clearance" {
		t.Fatalf("missing fact must be reported in MissingContext: %#v", result.Decision.MissingContext)
	}
	if result.AuditID != 901 {
		t.Fatalf("indeterminate decision must be audited; audit id=%d", result.AuditID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected pipeline operation or missing audit: %v", err)
	}
}

func TestAuthorizationServiceFailsClosedWhenFactRegistryIsUnavailable(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery("SELECT fact_key, value_type, description, owner, normative_status").
		WillReturnError(errors.New("Fact Registry unavailable"))

	service := &AuthorizationService{
		DB: db,
		SubjectResolver: negativePipelineSubjectResolver(func(context.Context, AuthorizationPrincipal, string) (AuthorizationSubject, error) {
			return AuthorizationSubject{Kind: "human_user", ID: "registry-outage-user"}, nil
		}),
		ResourceResolver: negativePipelineResourceResolver(func(context.Context, AuthorizationPrincipal, AuthorizationSubject, string) (AuthorizationResource, error) {
			return AuthorizationResource{Type: "kb_document", ID: "registry-outage-document"}, nil
		}),
		RuleSetResolver: negativePipelineRuleSetResolver(func(context.Context, AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
			return AuthorizationRuleSetPin{RuleSetID: "authorization.pipeline-negative", Version: 1}, nil
		}),
	}

	result, err := service.Authorize(context.Background(), AuthorizationPrincipal{
		Kind: "service", ID: "registry-outage-test", Caller: "authorization-registry-outage-test", RequestID: "registry-outage-1",
	}, AuthorizationCommand{
		DecisionTypeID: "authorization.operation", Operation: "kb.document.read", Scope: "kb.document",
		SubjectRef: "subject-ref", ResourceRef: "resource-ref",
	})
	if err == nil || !strings.Contains(err.Error(), "Fact Registry unavailable") {
		t.Fatalf("Fact Registry outage must fail closed, got result=%#v error=%v", result, err)
	}
	if result.AuditID != 0 || result.Decision.Outcome != "" {
		t.Fatalf("Registry failure must not return an authorization decision: %#v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected later pipeline operation after Registry failure: %v", err)
	}
}
