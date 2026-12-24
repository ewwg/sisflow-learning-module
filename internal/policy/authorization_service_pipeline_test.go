package policy

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

type pipelineSubjectResolver struct{}

func (pipelineSubjectResolver) ResolveAuthorizationSubject(_ context.Context, _ AuthorizationPrincipal, ref string) (AuthorizationSubject, error) {
	if ref != "pipeline-self" {
		return AuthorizationSubject{}, errors.New("unexpected subject reference")
	}
	return AuthorizationSubject{
		Kind: "human_user",
		ID:   "pipeline-user",
		Attributes: map[string]any{
			"subject.status": "active",
		},
	}, nil
}

type pipelineResourceResolver struct{}

func (pipelineResourceResolver) ResolveAuthorizationResource(_ context.Context, _ AuthorizationPrincipal, subject AuthorizationSubject, ref string) (AuthorizationResource, error) {
	if subject.ID != "pipeline-user" || ref != "pipeline-document" {
		return AuthorizationResource{}, errors.New("unexpected resource resolution input")
	}
	return AuthorizationResource{
		Type: "kb_document",
		ID:   "pipeline-document",
		Attributes: map[string]any{
			"resource.visibility": "internal",
		},
	}, nil
}

type pipelineRuleSetResolver struct{}

func (pipelineRuleSetResolver) ResolveAuthorizationRuleSet(_ context.Context, request AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
	if request.Subject.ID != "pipeline-user" || request.Resource.ID != "pipeline-document" || request.Operation != "kb.document.read" {
		return AuthorizationRuleSetPin{}, errors.New("unexpected Rule Set resolution context")
	}
	return AuthorizationRuleSetPin{RuleSetID: "authorization.pipeline-test", Version: 1}, nil
}

type pipelineFactProvider struct{}

func (pipelineFactProvider) Name() string       { return "pipeline-clearance-service" }
func (pipelineFactProvider) FactKeys() []string { return []string{"facts.pipeline_clearance"} }
func (pipelineFactProvider) LoadAuthorizationFacts(_ context.Context, request AuthorizationFactContext) (map[string]any, string, error) {
	if request.Subject.ID != "pipeline-user" || request.Resource.ID != "pipeline-document" {
		return nil, "", errors.New("fact provider did not receive resolved identities")
	}
	return map[string]any{"facts.pipeline_clearance": "approved"}, "pipeline-clearance:record-1", nil
}

type pipelineExpectedOutcome string

func (expected pipelineExpectedOutcome) Match(value driver.Value) bool {
	actual, ok := value.(string)
	return ok && actual == string(expected)
}

func TestAuthorizationServiceAuthorizeFullPipelineOutcomes(t *testing.T) {
	allowApproved := []byte(`[{"path":"facts.pipeline_clearance","operator":"equals","value":"approved"}]`)
	allowBlocked := []byte(`[{"path":"facts.pipeline_clearance","operator":"equals","value":"blocked"}]`)
	denyIfSuspended := []byte(`[{"path":"facts.pipeline_suspended","operator":"equals","value":true}]`)
	outcomes := []byte(`["allowed","not_allowed","indeterminate"]`)
	columns := []string{
		"rule_set_id", "version", "policy_id", "policy_version", "decision_type_id", "scope", "outcomes",
		"rule_id", "effect", "priority", "rule_order", "conditions", "rationale",
	}

	tests := []struct {
		name          string
		conditions    [][]byte
		ruleIDs       []string
		effects       []string
		expected      string
		missingFact   string
		matchedRuleID string
	}{
		{
			name:          "allowed after matching allow rule",
			conditions:    [][]byte{allowApproved},
			ruleIDs:       []string{"pipeline-allow"},
			effects:       []string{AuthorizationAllowed},
			expected:      AuthorizationAllowed,
			matchedRuleID: "pipeline-allow",
		},
		{
			name:       "not allowed by default deny",
			conditions: [][]byte{allowBlocked},
			ruleIDs:    []string{"pipeline-allow"},
			effects:    []string{AuthorizationAllowed},
			expected:   AuthorizationNotAllowed,
		},
		{
			name:          "indeterminate when a deny rule depends on a missing fact",
			conditions:    [][]byte{allowApproved, denyIfSuspended},
			ruleIDs:       []string{"pipeline-allow", "pipeline-suspension-deny"},
			effects:       []string{AuthorizationAllowed, AuthorizationNotAllowed},
			expected:      AuthorizationIndeterminate,
			missingFact:   "facts.pipeline_suspended",
			matchedRuleID: "pipeline-allow",
		},
	}

	for i, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			mock.ExpectQuery("SELECT fact_key, value_type, description, owner, normative_status").
				WillReturnRows(sqlmock.NewRows([]string{"fact_key", "value_type", "description", "owner", "normative_status"}).
					AddRow("facts.pipeline_clearance", "string", "Pipeline clearance", "pipeline-clearance-service", "approved"))

			ruleRows := sqlmock.NewRows(columns)
			for ruleIndex, ruleID := range test.ruleIDs {
				ruleRows.AddRow(
					"authorization.pipeline-test", 1, "sisflow-authorization", 1,
					"authorization.operation", "kb.document", outcomes,
					ruleID, test.effects[ruleIndex], 10-ruleIndex, ruleIndex,
					test.conditions[ruleIndex], fmt.Sprintf("pipeline test rule %s", ruleID),
				)
			}
			mock.ExpectQuery("SELECT[\\s\\S]*FROM public.policy_registry_rule_sets rs").
				WithArgs("authorization.pipeline-test", 1).
				WillReturnRows(ruleRows)
			mock.ExpectQuery("SELECT source_rule_id, target_rule_id, relation_type, metadata").
				WithArgs("authorization.pipeline-test", 1).
				WillReturnRows(sqlmock.NewRows([]string{"source_rule_id", "target_rule_id", "relation_type", "metadata"}))

			mock.ExpectQuery("INSERT INTO public.policy_authorization_decisions").
				WithArgs(
					sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
					sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
					sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
					sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), pipelineExpectedOutcome(test.expected),
					sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
					sqlmock.AnyArg(), sqlmock.AnyArg(),
				).
				WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(700 + i)))

			service := &AuthorizationService{
				DB:               db,
				SubjectResolver:  pipelineSubjectResolver{},
				ResourceResolver: pipelineResourceResolver{},
				RuleSetResolver:  pipelineRuleSetResolver{},
				FactProviders:    []AuthorizationFactProvider{pipelineFactProvider{}},
			}
			result, err := service.Authorize(context.Background(), AuthorizationPrincipal{
				Kind: "service", ID: "pipeline-test", Caller: "authorization-pipeline-test", RequestID: fmt.Sprintf("pipeline-request-%d", i),
			}, AuthorizationCommand{
				DecisionTypeID: "authorization.operation",
				Operation:      "kb.document.read",
				Scope:          "kb.document",
				SubjectRef:     "pipeline-self",
				ResourceRef:    "pipeline-document",
			})
			if err != nil {
				t.Fatalf("Authorize() returned error: %v", err)
			}
			if result.Decision.Outcome != test.expected {
				t.Fatalf("unexpected outcome: got %q, want %q; decision=%#v", result.Decision.Outcome, test.expected, result.Decision)
			}
			if result.AuditID != int64(700+i) {
				t.Fatalf("unexpected audit id: got %d, want %d", result.AuditID, 700+i)
			}
			if result.PolicyID != "sisflow-authorization" || result.PolicyVersion != 1 {
				t.Fatalf("unexpected pinned policy: %#v", result)
			}
			if test.missingFact != "" && (len(result.Decision.MissingContext) != 1 || result.Decision.MissingContext[0] != test.missingFact) {
				t.Fatalf("expected missing fact %q, got %#v", test.missingFact, result.Decision.MissingContext)
			}
			if test.matchedRuleID != "" && (len(result.Decision.MatchedRuleIDs) != 1 || result.Decision.MatchedRuleIDs[0] != test.matchedRuleID) {
				t.Fatalf("expected matched rule %q, got %#v", test.matchedRuleID, result.Decision.MatchedRuleIDs)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("not all full-pipeline expectations were met: %v", err)
			}
		})
	}
}


type pipelineServerResolvedFactProvider struct{}

func (pipelineServerResolvedFactProvider) Name() string { return "pipeline-process-access" }
func (pipelineServerResolvedFactProvider) FactKeys() []string {
	return []string{"resource.process.access"}
}
func (pipelineServerResolvedFactProvider) LoadAuthorizationFacts(_ context.Context, _ AuthorizationFactContext) (map[string]any, string, error) {
	return map[string]any{"resource.process.access": true}, "pipeline-process:record-1", nil
}

func TestAuthorizationServicePassesProviderOwnedServerResolvedFact(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery("SELECT fact_key, value_type, description, owner, normative_status").
		WillReturnRows(sqlmock.NewRows([]string{"fact_key", "value_type", "description", "owner", "normative_status"}).
			AddRow("resource.process.access", "boolean", "Process access", "pipeline-process-access", "approved"))

	conditions := []byte(`[{"path":"resource.process.access","operator":"equals","value":true}]`)
	mock.ExpectQuery("SELECT[\\s\\S]*FROM public.policy_registry_rule_sets rs").
		WithArgs("authorization.pipeline-test", 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"rule_set_id", "version", "policy_id", "policy_version", "decision_type_id", "scope", "outcomes",
			"rule_id", "effect", "priority", "rule_order", "conditions", "rationale",
		}).AddRow(
			"authorization.pipeline-test", 1, "sisflow-authorization", 1,
			"authorization.operation", "kb.document", []byte(`["allowed","not_allowed","indeterminate"]`),
			"allow-process-access", AuthorizationAllowed, 10, 0, conditions, "Process access provider confirmed access.",
		))
	mock.ExpectQuery("SELECT source_rule_id, target_rule_id, relation_type, metadata").
		WithArgs("authorization.pipeline-test", 1).
		WillReturnRows(sqlmock.NewRows([]string{"source_rule_id", "target_rule_id", "relation_type", "metadata"}))
	mock.ExpectQuery("INSERT INTO public.policy_authorization_decisions").
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), pipelineExpectedOutcome(AuthorizationAllowed),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(799)))

	service := &AuthorizationService{
		DB:               db,
		SubjectResolver:  pipelineSubjectResolver{},
		ResourceResolver: pipelineResourceResolver{},
		RuleSetResolver:  pipelineRuleSetResolver{},
		FactProviders:    []AuthorizationFactProvider{pipelineServerResolvedFactProvider{}},
	}
	result, err := service.Authorize(context.Background(), AuthorizationPrincipal{
		Kind: "service", ID: "pipeline-test", Caller: "authorization-pipeline-test", RequestID: "pipeline-server-fact-request",
	}, AuthorizationCommand{
		DecisionTypeID: "authorization.operation",
		Operation:      "kb.document.read",
		Scope:          "kb.document",
		SubjectRef:     "pipeline-self",
		ResourceRef:    "pipeline-document",
	})
	if err != nil {
		t.Fatalf("Authorize() rejected provider-owned server fact: %v", err)
	}
	if result.Decision.Outcome != AuthorizationAllowed || len(result.Decision.MatchedRuleIDs) != 1 || result.Decision.MatchedRuleIDs[0] != "allow-process-access" {
		t.Fatalf("unexpected decision for provider-owned server fact: %#v", result.Decision)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("not all server-fact pipeline expectations were met: %v", err)
	}
}
