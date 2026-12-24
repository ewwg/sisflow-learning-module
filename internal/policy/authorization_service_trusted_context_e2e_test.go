package policy

import (
	"context"
	"errors"
	"testing"
)

var errUnexpectedSecurityE2EResolution = errors.New("unexpected security E2E resolver input")

type securityE2ESubjectResolver struct{}

func (securityE2ESubjectResolver) ResolveAuthorizationSubject(_ context.Context, principal AuthorizationPrincipal, ref string) (AuthorizationSubject, error) {
	if principal.Kind != "service" || principal.ID != "authenticated-principal" || ref != "subject-selector:current" {
		return AuthorizationSubject{}, errUnexpectedSecurityE2EResolution
	}
	return AuthorizationSubject{
		Kind: "human_user",
		ID:   "resolved-subject-17",
		Attributes: map[string]any{
			"subject.status": "active",
		},
	}, nil
}

type securityE2EResourceResolver struct{}

func (securityE2EResourceResolver) ResolveAuthorizationResource(_ context.Context, _ AuthorizationPrincipal, subject AuthorizationSubject, ref string) (AuthorizationResource, error) {
	if subject.ID != "resolved-subject-17" || ref != "resource-selector:requested-document" {
		return AuthorizationResource{}, errUnexpectedSecurityE2EResolution
	}
	return AuthorizationResource{
		Type: "kb_document",
		ID:   "resolved-document-9",
		Attributes: map[string]any{
			"resource.visibility": "internal",
		},
	}, nil
}

type securityE2ERuleSetResolver struct{}

func (securityE2ERuleSetResolver) ResolveAuthorizationRuleSet(_ context.Context, request AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error) {
	if request.Subject.ID != "resolved-subject-17" || request.Resource.ID != "resolved-document-9" {
		return AuthorizationRuleSetPin{}, errUnexpectedSecurityE2EResolution
	}
	return AuthorizationRuleSetPin{RuleSetID: "authorization.default", Version: 1}, nil
}

type securityE2EFactProvider struct {
	got AuthorizationFactContext
}

func (*securityE2EFactProvider) Name() string { return "clearance-service" }

func (*securityE2EFactProvider) FactKeys() []string { return []string{"facts.clearance"} }

func (p *securityE2EFactProvider) LoadAuthorizationFacts(_ context.Context, request AuthorizationFactContext) (map[string]any, string, error) {
	p.got = request
	return map[string]any{"facts.clearance": "approved"}, "clearance-record:security-e2e", nil
}

func TestAuthorizationServicePassesOnlyResolvedContextToTrustedFactProvider(t *testing.T) {
	service, mock, cleanup := newAuthorizationServiceTest(t, nil)
	defer cleanup()

	provider := &securityE2EFactProvider{}
	service.SubjectResolver = securityE2ESubjectResolver{}
	service.ResourceResolver = securityE2EResourceResolver{}
	service.RuleSetResolver = securityE2ERuleSetResolver{}
	service.FactProviders = []AuthorizationFactProvider{provider}

	_, err := service.Authorize(context.Background(), AuthorizationPrincipal{
		Kind: "service", ID: "authenticated-principal", Caller: "security-e2e", RequestID: "security-e2e-001",
	}, AuthorizationCommand{
		DecisionTypeID: "authorization.operation",
		Operation:      "kb.document.read",
		Scope:          "kb.document",
		SubjectRef:     "subject-selector:current",
		ResourceRef:    "resource-selector:requested-document",
	})
	if err != nil {
		t.Fatalf("Authorize returned error: %v", err)
	}

	if provider.got.Principal.ID != "authenticated-principal" {
		t.Errorf("provider principal = %q, want authenticated-principal", provider.got.Principal.ID)
	}
	if provider.got.Subject.ID != "resolved-subject-17" {
		t.Errorf("provider subject = %q, want resolved-subject-17", provider.got.Subject.ID)
	}
	if provider.got.Resource.ID != "resolved-document-9" {
		t.Errorf("provider resource = %q, want resolved-document-9", provider.got.Resource.ID)
	}
	if provider.got.Operation != "kb.document.read" || provider.got.Scope != "kb.document" {
		t.Errorf("provider received unexpected operation/scope: %q/%q", provider.got.Operation, provider.got.Scope)
	}
	if provider.got.Subject.ID == "subject-selector:current" || provider.got.Resource.ID == "resource-selector:requested-document" {
		t.Fatal("opaque command selectors must never be treated as resolved identities")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
