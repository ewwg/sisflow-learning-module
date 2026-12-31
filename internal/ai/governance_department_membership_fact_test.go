package ai

import (
	"context"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/sisflow/learning-module/internal/policy"
)

func departmentFactContext(operation string, organizationVersion int, includeTarget bool) policy.AuthorizationFactContext {
	subjectAttributes := map[string]any{
		"subject.governance.organization_graph.id":      "sisflow-organization",
		"subject.governance.organization_graph.version": organizationVersion,
	}
	resourceAttributes := map[string]any{}
	for _, department := range []string{"methodology", "regime_control", "profile_block", "administrative_apparatus"} {
		subjectAttributes["subject.department."+department] = department == "methodology"
		if includeTarget {
			resourceAttributes["resource.target.department."+department] = department == "methodology"
		}
	}
	targetID := ""
	if includeTarget {
		targetID = "methodology-specialist"
	}
	return policy.AuthorizationFactContext{
		Operation: operation,
		Subject:   policy.AuthorizationSubject{ID: "methodology-head", Attributes: subjectAttributes},
		Resource:  policy.AuthorizationResource{ID: "process-id", TargetID: targetID, Attributes: resourceAttributes},
	}
}

func TestGovernanceDepartmentMembershipFactProviderLoadsOnlyRelevantFacts(t *testing.T) {
	provider := governanceDepartmentMembershipFactProvider{}

	t.Run("unrelated operation does not require department context", func(t *testing.T) {
		facts, source, err := provider.LoadAuthorizationFacts(context.Background(), policy.AuthorizationFactContext{
			Operation: "governance.message.send",
			Subject:   policy.AuthorizationSubject{ID: "owner"},
		})
		if err != nil || len(facts) != 0 || source != "" {
			t.Fatalf("unrelated operation returned facts/source/error: %#v %q %v", facts, source, err)
		}
	})

	t.Run("historical Organization Graph does not require Stage 8 facts", func(t *testing.T) {
		facts, source, err := provider.LoadAuthorizationFacts(context.Background(), departmentFactContext("directive.issue", 7, false))
		if err != nil || len(facts) != 0 || source != "" {
			t.Fatalf("historical graph returned facts/source/error: %#v %q %v", facts, source, err)
		}
	})

	t.Run("directive issue loads actor department facts only", func(t *testing.T) {
		facts, source, err := provider.LoadAuthorizationFacts(context.Background(), departmentFactContext("directive.issue", 8, false))
		if err != nil {
			t.Fatal(err)
		}
		if len(facts) != 4 || facts["subject.department.methodology"] != true {
			t.Fatalf("unexpected department facts: %#v", facts)
		}
		if source == "" {
			t.Fatal("expected pinned Organization Graph provenance")
		}
	})

	t.Run("assignment create loads actor and target department facts", func(t *testing.T) {
		facts, source, err := provider.LoadAuthorizationFacts(context.Background(), departmentFactContext("assignment.create", 8, true))
		if err != nil {
			t.Fatal(err)
		}
		if len(facts) != 8 || facts["subject.department.methodology"] != true || facts["resource.target.department.methodology"] != true {
			t.Fatalf("unexpected department facts: %#v", facts)
		}
		if source == "" {
			t.Fatal("expected pinned Organization Graph provenance")
		}
	})

	t.Run("assignment create fails closed without target", func(t *testing.T) {
		_, _, err := provider.LoadAuthorizationFacts(context.Background(), departmentFactContext("assignment.create", 8, false))
		if err == nil {
			t.Fatal("missing target membership must fail closed")
		}
	})
}

func TestRegisterGovernanceDepartmentMembershipFactProviderIsConditionalOnActiveRegistry(t *testing.T) {
	query := regexp.QuoteMeta(`
		SELECT fact_key
		FROM public.policy_registry_fact_definitions
		WHERE fact_key IN (
			'subject.department.methodology','subject.department.regime_control',
			'subject.department.profile_block','subject.department.administrative_apparatus',
			'resource.target.department.methodology','resource.target.department.regime_control',
			'resource.target.department.profile_block','resource.target.department.administrative_apparatus'
		) AND value_type='boolean' AND owner=$1 AND normative_status='approved' AND status='active'
	`)

	t.Run("not installed yet leaves existing authorization paths untouched", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		mock.ExpectQuery(query).WithArgs("governance-department-membership-resolver").WillReturnRows(sqlmock.NewRows([]string{"fact_key"}))
		service := &policy.AuthorizationService{DB: db}
		if err := registerGovernanceDepartmentMembershipFactProvider(service); err != nil {
			t.Fatal(err)
		}
		if len(service.FactProviders) != 0 {
			t.Fatalf("provider registered before its facts: %#v", service.FactProviders)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("registers only when all eight approved active facts exist", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		rows := sqlmock.NewRows([]string{"fact_key"})
		for _, key := range (governanceDepartmentMembershipFactProvider{}).FactKeys() {
			rows.AddRow(key)
		}
		mock.ExpectQuery(query).WithArgs("governance-department-membership-resolver").WillReturnRows(rows)
		service := &policy.AuthorizationService{DB: db}
		if err := registerGovernanceDepartmentMembershipFactProvider(service); err != nil {
			t.Fatal(err)
		}
		if len(service.FactProviders) != 1 || service.FactProviders[0].Name() != "governance-department-membership-resolver" {
			t.Fatalf("unexpected provider registration: %#v", service.FactProviders)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}
