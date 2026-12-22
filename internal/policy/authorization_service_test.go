package policy

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

type testAuthorizationSubjectResolver struct{}

func (testAuthorizationSubjectResolver) ResolveAuthorizationSubject(_ context.Context, _ AuthorizationPrincipal, ref string) (AuthorizationSubject, error) {
	if ref != "self" {
		return AuthorizationSubject{}, errors.New("unexpected subject ref")
	}
	return AuthorizationSubject{
		Kind: "human_user", ID: "user-17",
		Attributes: map[string]any{"subject.status": "active"},
	}, nil
}

type testAuthorizationResourceResolver struct{}

func (testAuthorizationResourceResolver) ResolveAuthorizationResource(_ context.Context, _ AuthorizationPrincipal, subject AuthorizationSubject, ref string) (AuthorizationResource, error) {
	if subject.ID != "user-17" || ref != "document-9" {
		return AuthorizationResource{}, errors.New("unexpected resource resolution input")
	}
	return AuthorizationResource{
		Type: "kb_document", ID: "document-9",
		Attributes: map[string]any{"resource.visibility": "internal"},
	}, nil
}

type testAuthorizationRuleSetResolver struct{}

func (testAuthorizationRuleSetResolver) ResolveAuthorizationRuleSet(_ context.Context, request AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
	if request.Subject.ID != "user-17" || request.Resource.ID != "document-9" || request.Operation != "kb.document.read" {
		return AuthorizationRuleSetPin{}, errors.New("unexpected server-side Rule Set selection context")
	}
	return AuthorizationRuleSetPin{RuleSetID: "authorization.default", Version: 1}, nil
}

type testAuthorizationFactProvider struct{}

func (testAuthorizationFactProvider) Name() string       { return "test-clearance-provider" }
func (testAuthorizationFactProvider) FactKeys() []string { return []string{"facts.clearance"} }
func (testAuthorizationFactProvider) LoadAuthorizationFacts(_ context.Context, request AuthorizationFactContext) (map[string]any, string, error) {
	if request.Subject.ID != "user-17" || request.Resource.ID != "document-9" {
		return nil, "", errors.New("provider did not receive resolved server context")
	}
	return map[string]any{"facts.clearance": "approved"}, "clearance-record:44", nil
}

func newAuthorizationServiceTest(t *testing.T, auditErr error) (*AuthorizationService, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery("SELECT fact_key, value_type, description, owner, normative_status").
		WillReturnRows(sqlmock.NewRows([]string{"fact_key", "value_type", "description", "owner", "normative_status"}).
			AddRow("facts.clearance", "string", "Clearance status", "clearance-service", "approved"))

	conditions := `[{"path":"subject.kind","operator":"equals","value":"human_user"},{"path":"facts.clearance","operator":"equals","value":"approved"}]`
	mock.ExpectQuery("SELECT[\\s\\S]*FROM public.policy_registry_rule_sets rs").
		WillReturnRows(sqlmock.NewRows([]string{
			"rule_set_id", "version", "policy_id", "policy_version", "decision_type_id", "scope", "outcomes",
			"rule_id", "effect", "priority", "rule_order", "conditions", "rationale", "relations",
		}).AddRow(
			"authorization.default", 1, "sisflow-authorization", 1, "authorization.operation", "kb.document",
			[]byte(`["allowed","not_allowed","indeterminate"]`),
			"allow-active-user", "allowed", 10, 0, []byte(conditions), "Trusted clearance permits access.", []byte(`[]`),
		))

	insert := mock.ExpectQuery("INSERT INTO public.policy_authorization_decisions")
	if auditErr != nil {
		insert.WillReturnError(auditErr)
	} else {
		insert.WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(101)))
	}

	service := &AuthorizationService{
		Engine:           &Engine{DB: db, ContextBuilder: NewContextBuilder()},
		SubjectResolver:  testAuthorizationSubjectResolver{},
		ResourceResolver: testAuthorizationResourceResolver{},
		RuleSetResolver:  testAuthorizationRuleSetResolver{},
		FactProviders:    []AuthorizationFactProvider{testAuthorizationFactProvider{}},
	}
	cleanup := func() { db.Close() }
	return service, mock, cleanup
}

func TestAuthorizationServiceResolvesTrustedContextPinsAndAudits(t *testing.T) {
	service, mock, cleanup := newAuthorizationServiceTest(t, nil)
	defer cleanup()

	got, err := service.Authorize(context.Background(), AuthorizationPrincipal{
		Kind: "service", ID: "kb-access", Caller: "kb-access-service", RequestID: "req-123",
	}, AuthorizationCommand{
		DecisionTypeID: "authorization.operation", Operation: "kb.document.read", Scope: "kb.document",
		SubjectRef: "self", ResourceRef: "document-9",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Decision.Outcome != AuthorizationAllowed || got.AuditID != 101 || got.PolicyID != "sisflow-authorization" || got.PolicyVersion != 1 {
		t.Fatalf("unexpected authorization result: %#v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAuthorizationServiceFailsClosedWhenAuditCannotBePersisted(t *testing.T) {
	service, mock, cleanup := newAuthorizationServiceTest(t, errors.New("audit storage unavailable"))
	defer cleanup()

	got, err := service.Authorize(context.Background(), AuthorizationPrincipal{
		Kind: "service", ID: "kb-access", Caller: "kb-access-service", RequestID: "req-124",
	}, AuthorizationCommand{
		DecisionTypeID: "authorization.operation", Operation: "kb.document.read", Scope: "kb.document",
		SubjectRef: "self", ResourceRef: "document-9",
	})
	if err == nil {
		t.Fatal("authorization must fail when its audit row cannot be persisted")
	}
	if got.AuditID != 0 {
		t.Fatalf("unaudited result must not be returned: %#v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAuthorizationServiceRequiresServerSideRuleSetResolver(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := &AuthorizationService{
		Engine:           &Engine{DB: db, ContextBuilder: NewContextBuilder()},
		SubjectResolver:  testAuthorizationSubjectResolver{},
		ResourceResolver: testAuthorizationResourceResolver{},
	}
	_, err = service.Authorize(context.Background(), AuthorizationPrincipal{Kind: "service", ID: "test", Caller: "test", RequestID: "req"}, AuthorizationCommand{DecisionTypeID: "authorization.operation", Operation: "kb.document.read", Scope: "kb.document", SubjectRef: "self", ResourceRef: "document-9"})
	if err == nil || !strings.Contains(err.Error(), "Rule Set resolvers") {
		t.Fatalf("authorization must require a trusted server-side Rule Set resolver, got %v", err)
	}
}
