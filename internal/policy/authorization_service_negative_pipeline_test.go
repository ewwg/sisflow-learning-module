package policy

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

type negativePipelineSubjectResolver func(context.Context, AuthorizationPrincipal, string) (AuthorizationSubject, error)

func (f negativePipelineSubjectResolver) ResolveAuthorizationSubject(ctx context.Context, principal AuthorizationPrincipal, ref string) (AuthorizationSubject, error) {
	return f(ctx, principal, ref)
}

type negativePipelineResourceResolver func(context.Context, AuthorizationPrincipal, AuthorizationSubject, string) (AuthorizationResource, error)

func (f negativePipelineResourceResolver) ResolveAuthorizationResource(ctx context.Context, principal AuthorizationPrincipal, subject AuthorizationSubject, ref string) (AuthorizationResource, error) {
	return f(ctx, principal, subject, ref)
}

type negativePipelineRuleSetResolver func(context.Context, AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error)

func (f negativePipelineRuleSetResolver) ResolveAuthorizationRuleSet(ctx context.Context, request AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
	return f(ctx, request)
}

type negativePipelineFactProvider struct {
	name      string
	keys      []string
	facts     map[string]any
	sourceRef string
	err       error
}

func (p negativePipelineFactProvider) Name() string       { return p.name }
func (p negativePipelineFactProvider) FactKeys() []string { return p.keys }
func (p negativePipelineFactProvider) LoadAuthorizationFacts(context.Context, AuthorizationFactContext) (map[string]any, string, error) {
	return p.facts, p.sourceRef, p.err
}

func expectNegativePipelineFactRegistry(mock sqlmock.Sqlmock, normativeStatus string) {
	mock.ExpectQuery("SELECT fact_key, value_type, description, owner, normative_status").
		WillReturnRows(sqlmock.NewRows([]string{"fact_key", "value_type", "description", "owner", "normative_status"}).
			AddRow("facts.pipeline_clearance", "string", "Pipeline clearance", "pipeline-clearance-service", normativeStatus))
}

func expectNegativePipelineRuleSet(mock sqlmock.Sqlmock) {
	conditions := []byte(`[{"path":"facts.pipeline_clearance","operator":"equals","value":"approved"}]`)
	mock.ExpectQuery("SELECT[\\s\\S]*FROM public.policy_registry_rule_sets rs").
		WithArgs("authorization.pipeline-negative", 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"rule_set_id", "version", "policy_id", "policy_version", "decision_type_id", "scope", "outcomes",
			"rule_id", "effect", "priority", "rule_order", "conditions", "rationale",
		}).AddRow(
			"authorization.pipeline-negative", 1, "sisflow-authorization", 1,
			"authorization.operation", "kb.document", []byte(`["allowed","not_allowed","indeterminate"]`),
			"pipeline-negative-allow", AuthorizationAllowed, 10, 0, conditions,
			"Pipeline negative test allow rule.",
		))
	mock.ExpectQuery("SELECT source_rule_id, target_rule_id, relation_type, metadata").
		WithArgs("authorization.pipeline-negative", 1).
		WillReturnRows(sqlmock.NewRows([]string{"source_rule_id", "target_rule_id", "relation_type", "metadata"}))
}

func TestAuthorizationServiceAuthorizeFailsClosedAcrossPipelineStages(t *testing.T) {
	validSubject := negativePipelineSubjectResolver(func(context.Context, AuthorizationPrincipal, string) (AuthorizationSubject, error) {
		return AuthorizationSubject{Kind: "human_user", ID: "pipeline-negative-user"}, nil
	})
	validResource := negativePipelineResourceResolver(func(_ context.Context, _ AuthorizationPrincipal, subject AuthorizationSubject, _ string) (AuthorizationResource, error) {
		if subject.ID != "pipeline-negative-user" {
			return AuthorizationResource{}, errors.New("unexpected resolved subject")
		}
		return AuthorizationResource{Type: "kb_document", ID: "pipeline-negative-document"}, nil
	})
	validProvider := negativePipelineFactProvider{
		name: "pipeline-clearance-service", keys: []string{"facts.pipeline_clearance"},
		facts: map[string]any{"facts.pipeline_clearance": "approved"}, sourceRef: "pipeline-negative:record-1",
	}
	validRuleSetResolver := negativePipelineRuleSetResolver(func(context.Context, AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
		return AuthorizationRuleSetPin{RuleSetID: "authorization.pipeline-negative", Version: 1}, nil
	})

	tests := []struct {
		name              string
		normativeStatus   string
		subjectResolver   AuthorizationSubjectResolver
		resourceResolver  AuthorizationResourceResolver
		factProvider      AuthorizationFactProvider
		ruleSetResolver   AuthorizationRuleSetResolver
		expectRuleSetLoad bool
		ruleSetVersion    int
		ruleSetLoadError  error
		auditError        error
		wantError         string
	}{
		{
			name: "subject resolver error", normativeStatus: "approved",
			subjectResolver: negativePipelineSubjectResolver(func(context.Context, AuthorizationPrincipal, string) (AuthorizationSubject, error) {
				return AuthorizationSubject{}, errors.New("subject resolver unavailable")
			}),
			resourceResolver: validResource, factProvider: validProvider, ruleSetResolver: validRuleSetResolver,
			wantError: "resolve authorization subject: subject resolver unavailable",
		},
		{
			name: "resource resolver error", normativeStatus: "approved", subjectResolver: validSubject,
			resourceResolver: negativePipelineResourceResolver(func(context.Context, AuthorizationPrincipal, AuthorizationSubject, string) (AuthorizationResource, error) {
				return AuthorizationResource{}, errors.New("resource resolver unavailable")
			}),
			factProvider: validProvider, ruleSetResolver: validRuleSetResolver,
			wantError: "resolve authorization resource: resource resolver unavailable",
		},
		{
			name: "fact provider error", normativeStatus: "approved", subjectResolver: validSubject,
			resourceResolver: validResource,
			factProvider:     negativePipelineFactProvider{name: "pipeline-clearance-service", keys: []string{"facts.pipeline_clearance"}, err: errors.New("provider unavailable")},
			ruleSetResolver:  validRuleSetResolver,
			wantError:        `authorization fact provider "pipeline-clearance-service": provider unavailable`,
		},
		{
			name: "fact provider returns undeclared fact", normativeStatus: "approved", subjectResolver: validSubject,
			resourceResolver: validResource,
			factProvider: negativePipelineFactProvider{
				name: "pipeline-clearance-service", keys: []string{"facts.pipeline_clearance"},
				facts: map[string]any{"facts.unregistered": "approved"}, sourceRef: "pipeline-negative:record-2",
			},
			ruleSetResolver: validRuleSetResolver,
			wantError:       `authorization fact provider "pipeline-clearance-service" returned undeclared fact "facts.unregistered"`,
		},
		{
			name: "fact provider returns value with wrong type", normativeStatus: "approved", subjectResolver: validSubject,
			resourceResolver: validResource,
			factProvider: negativePipelineFactProvider{
				name: "pipeline-clearance-service", keys: []string{"facts.pipeline_clearance"},
				facts: map[string]any{"facts.pipeline_clearance": true}, sourceRef: "pipeline-negative:record-3",
			},
			ruleSetResolver: validRuleSetResolver,
			wantError:       `validate authorization facts: policy fact "facts.pipeline_clearance" must have value type string`,
		},
		{
			name: "fact definition is not approved", normativeStatus: "draft", subjectResolver: validSubject,
			resourceResolver: validResource, factProvider: validProvider, ruleSetResolver: validRuleSetResolver,
			wantError: `not normatively approved (status "draft")`,
		},
		{
			name: "Rule Set resolver error", normativeStatus: "approved", subjectResolver: validSubject,
			resourceResolver: validResource, factProvider: validProvider,
			ruleSetResolver: negativePipelineRuleSetResolver(func(context.Context, AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
				return AuthorizationRuleSetPin{}, errors.New("Rule Set resolver unavailable")
			}),
			wantError: "resolve server-pinned authorization Rule Set: Rule Set resolver unavailable",
		},
		{
			name: "Rule Set resolver returns invalid pin", normativeStatus: "approved", subjectResolver: validSubject,
			resourceResolver: validResource, factProvider: validProvider,
			ruleSetResolver: negativePipelineRuleSetResolver(func(context.Context, AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
				return AuthorizationRuleSetPin{RuleSetID: "authorization.pipeline-negative", Version: 0}, nil
			}),
			wantError: "Rule Set resolver returned an incomplete version pin",
		},
		{
			name: "resolver pins a nonexistent Rule Set version", normativeStatus: "approved", subjectResolver: validSubject,
			resourceResolver: validResource, factProvider: validProvider,
			ruleSetResolver: negativePipelineRuleSetResolver(func(context.Context, AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
				return AuthorizationRuleSetPin{RuleSetID: "authorization.pipeline-negative", Version: 2}, nil
			}),
			expectRuleSetLoad: true, ruleSetVersion: 2,
			wantError: "published Rule Set authorization.pipeline-negative v2 not found",
		},
		{
			name: "Rule Set Registry query error", normativeStatus: "approved", subjectResolver: validSubject,
			resourceResolver: validResource, factProvider: validProvider, ruleSetResolver: validRuleSetResolver,
			expectRuleSetLoad: true, ruleSetLoadError: errors.New("Rule Set Registry unavailable"),
			wantError: "load published Rule Set authorization.pipeline-negative v1: Rule Set Registry unavailable",
		},
		{
			name: "audit persistence error after allow evaluation", normativeStatus: "approved", subjectResolver: validSubject,
			resourceResolver: validResource, factProvider: validProvider, ruleSetResolver: validRuleSetResolver,
			expectRuleSetLoad: true, auditError: errors.New("audit store unavailable"),
			wantError: "persist authorization decision; request fails closed: audit store unavailable",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			expectNegativePipelineFactRegistry(mock, test.normativeStatus)
			if test.expectRuleSetLoad {
				if test.ruleSetLoadError != nil {
					version := test.ruleSetVersion
					if version == 0 {
						version = 1
					}
					mock.ExpectQuery("SELECT[\\s\\S]*FROM public.policy_registry_rule_sets rs").
						WithArgs("authorization.pipeline-negative", version).
						WillReturnError(test.ruleSetLoadError)
				} else if test.ruleSetVersion > 0 {
					mock.ExpectQuery("SELECT[\\s\\S]*FROM public.policy_registry_rule_sets rs").
						WithArgs("authorization.pipeline-negative", test.ruleSetVersion).
						WillReturnRows(sqlmock.NewRows([]string{
							"rule_set_id", "version", "policy_id", "policy_version", "decision_type_id", "scope", "outcomes",
							"rule_id", "effect", "priority", "rule_order", "conditions", "rationale",
						}))
				} else {
					expectNegativePipelineRuleSet(mock)
					mock.ExpectQuery("INSERT INTO public.policy_authorization_decisions").
						WillReturnError(test.auditError)
				}
			}

			service := &AuthorizationService{
				DB: db, SubjectResolver: test.subjectResolver,
				ResourceResolver: test.resourceResolver, RuleSetResolver: test.ruleSetResolver,
				FactProviders: []AuthorizationFactProvider{test.factProvider},
			}
			result, callErr := service.Authorize(context.Background(), AuthorizationPrincipal{
				Kind: "service", ID: "negative-pipeline-test", Caller: "authorization-negative-pipeline-test", RequestID: "negative-" + strings.ReplaceAll(test.name, " ", "-"),
			}, AuthorizationCommand{
				DecisionTypeID: "authorization.operation", Operation: "kb.document.read", Scope: "kb.document",
				SubjectRef: "pipeline-self", ResourceRef: "pipeline-document",
			})
			if callErr == nil || !strings.Contains(callErr.Error(), test.wantError) {
				t.Fatalf("expected error containing %q, got result=%#v error=%v", test.wantError, result, callErr)
			}
			if result.AuditID != 0 || result.Decision.Outcome != "" {
				t.Fatalf("failed authorization must not return a decision or audit id: %#v", result)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("unexpected later pipeline operation or missing expectation: %v", err)
			}
		})
	}
}
