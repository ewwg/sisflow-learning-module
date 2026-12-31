package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/internal/policy"
)

func TestEvaluateAccessControlConstraintMatches(t *testing.T) {
	tests := []struct {
		name        string
		matches     []accessControlConstraintRuleMatch
		target      string
		wantDeny    bool
		wantApplies bool
		wantInAllow bool
	}{
		{
			name:   "no constraints leaves baseline unconstrained",
			target: "curator", wantInAllow: true,
		},
		{
			name:    "exact deny matches target",
			matches: []accessControlConstraintRuleMatch{{ConstraintID: "d1", Effect: "deny", SelectorType: "exact", SelectorValue: "curator"}},
			target:  "curator", wantDeny: true, wantInAllow: true,
		},
		{
			name:    "wildcard deny matches every target",
			matches: []accessControlConstraintRuleMatch{{ConstraintID: "d1", Effect: "deny", SelectorType: "all", SelectorValue: "*"}},
			target:  "trainer", wantDeny: true, wantInAllow: true,
		},
		{
			name: "selectors within one allow-only constraint are unioned",
			matches: []accessControlConstraintRuleMatch{
				{ConstraintID: "a1", Effect: "allow_only", SelectorType: "exact", SelectorValue: "curator"},
				{ConstraintID: "a1", Effect: "allow_only", SelectorType: "exact", SelectorValue: "trainer"},
			},
			target: "trainer", wantApplies: true, wantInAllow: true,
		},
		{
			name: "different allow-only constraints intersect",
			matches: []accessControlConstraintRuleMatch{
				{ConstraintID: "a1", Effect: "allow_only", SelectorType: "all", SelectorValue: "*"},
				{ConstraintID: "a2", Effect: "allow_only", SelectorType: "exact", SelectorValue: "curator"},
			},
			target: "trainer", wantApplies: true, wantInAllow: false,
		},
		{
			name: "deny overrides an allow-only match",
			matches: []accessControlConstraintRuleMatch{
				{ConstraintID: "a1", Effect: "allow_only", SelectorType: "all", SelectorValue: "*"},
				{ConstraintID: "d1", Effect: "deny", SelectorType: "exact", SelectorValue: "curator"},
			},
			target: "curator", wantDeny: true, wantApplies: true, wantInAllow: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotDeny, gotApplies, gotInAllow := evaluateAccessControlConstraintMatches(tt.matches, tt.target)
			if gotDeny != tt.wantDeny || gotApplies != tt.wantApplies || gotInAllow != tt.wantInAllow {
				t.Fatalf("got (deny=%t applies=%t in_allowlist=%t), want (deny=%t applies=%t in_allowlist=%t)",
					gotDeny, gotApplies, gotInAllow, tt.wantDeny, tt.wantApplies, tt.wantInAllow)
			}
		})
	}
}

func TestUserOperationRuleSetResolverPinsExactV3(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create mock database: %v", err)
	}
	defer db.Close()

	query := regexp.QuoteMeta(`
		SELECT rs.rule_set_id, rs.version
		FROM public.policy_registry_rule_sets rs
		JOIN public.policy_registry_documents d
		  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
		WHERE rs.policy_id=$1 AND rs.rule_set_id=$2
		  AND rs.version=$3 AND rs.policy_version=$3
		  AND rs.decision_type_id=$4 AND rs.scope=$5
		  AND d.status='published'`)
	mock.ExpectQuery(query).
		WithArgs(userOperationAccessPolicyID, userOperationAccessRuleSetID, 3, userOperationAccessDecision, userOperationAccessScope).
		WillReturnRows(sqlmock.NewRows([]string{"rule_set_id", "version"}).AddRow(userOperationAccessRuleSetID, 3))

	got, err := (userOperationRuleSetResolver{db: db}).ResolveAuthorizationRuleSet(context.Background(), policyRuleSetContextForTest())
	if err != nil {
		t.Fatalf("ResolveAuthorizationRuleSet: %v", err)
	}
	if got.RuleSetID != userOperationAccessRuleSetID || got.Version != 3 {
		t.Fatalf("pin=%+v, want %s@3", got, userOperationAccessRuleSetID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func policyRuleSetContextForTest() policy.AuthorizationRuleSetContext {
	return policy.AuthorizationRuleSetContext{
		DecisionTypeID: userOperationAccessDecision,
		Scope:          userOperationAccessScope,
	}
}

func organizationGraphDocumentForUserOperation(participantKind, participantStatus, learnerAssignmentStatus string) []byte {
	org := governance.OrganizationGraph{
		ContractVersion: governance.ContractVersion,
		ID:              "sisflow-organization",
		Version:         7,
		Participants: []governance.Participant{
			{ID: "sissy", Kind: participantKind, DisplayName: "Sissy", Status: participantStatus},
			{ID: "owner", Kind: "agent", DisplayName: "Owner", Status: "active"},
		},
		Roles: []governance.Role{
			{ID: "learner", Name: "Learner"},
			{ID: "owner", Name: "Owner"},
		},
		RoleAssignments: []governance.RoleAssignment{
			{ID: "learner-assignment", ParticipantID: "sissy", RoleID: "learner", Status: learnerAssignmentStatus},
			{ID: "owner-assignment", ParticipantID: "owner", RoleID: "owner", Status: "active"},
		},
	}
	raw, _ := json.Marshal(org)
	doc := governance.Document{
		ContractVersion: governance.ContractVersion,
		GraphType:       governance.GraphOrganization,
		ID:              "sisflow-organization",
		Version:         7,
		Definition:      raw,
	}
	encoded, _ := json.Marshal(doc)
	return encoded
}

func TestUserOperationSubjectResolverRequiresActiveLearnerInPublishedOrganizationGraph(t *testing.T) {
	tests := []struct {
		name, participantKind, participantStatus, assignmentStatus string
		wantErr                                                    bool
	}{
		{name: "active human learner", participantKind: "human", participantStatus: "active", assignmentStatus: "active"},
		{name: "inactive participant", participantKind: "human", participantStatus: "inactive", assignmentStatus: "active", wantErr: true},
		{name: "agent cannot replace learner", participantKind: "agent", participantStatus: "active", assignmentStatus: "active", wantErr: true},
		{name: "missing active learner assignment", participantKind: "human", participantStatus: "active", assignmentStatus: "inactive", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("create mock database: %v", err)
			}
			defer db.Close()
			mock.ExpectQuery(regexp.QuoteMeta(`
		SELECT definition
		FROM public.governance_graph_definitions
		WHERE graph_type='organization'
		  AND graph_id='sisflow-organization'
		  AND status='published'
		ORDER BY version DESC
		LIMIT 1`)).
				WillReturnRows(sqlmock.NewRows([]string{"definition"}).
					AddRow(organizationGraphDocumentForUserOperation(tc.participantKind, tc.participantStatus, tc.assignmentStatus)))
			resolver := userOperationSubjectResolver{db: db}
			subject, err := resolver.ResolveAuthorizationSubject(context.Background(),
				policy.AuthorizationPrincipal{Kind: "participant", ID: "sissy"}, "sissy")
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected Organization Graph subject resolution to fail")
				}
			} else if err != nil {
				t.Fatalf("resolve active learner: %v", err)
			} else if subject.Kind != "participant" || subject.ID != "sissy" {
				t.Fatalf("subject=%+v, want participant/sissy", subject)
			} else if subject.Attributes["subject.governance.organization_graph.id"] != "sisflow-organization" ||
				subject.Attributes["subject.governance.organization_graph.version"] != 7 ||
				subject.Attributes["subject.participant.kind"] != "human" ||
				subject.Attributes["subject.participant.status"] != "active" ||
				subject.Attributes["subject.role.learner"] != true {
				t.Fatalf("subject attributes do not preserve resolved Organization Graph evidence: %+v", subject.Attributes)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("SQL expectations: %v", err)
			}
		})
	}
}

func TestUserOperationSubjectResolverRejectsOtherPrincipalsBeforeGraphLookup(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create mock database: %v", err)
	}
	defer db.Close()
	resolver := userOperationSubjectResolver{db: db}
	for _, tc := range []struct {
		principal policy.AuthorizationPrincipal
		ref       string
	}{
		{policy.AuthorizationPrincipal{Kind: "user", ID: "local-user"}, "local-user"},
		{policy.AuthorizationPrincipal{Kind: "participant", ID: "owner"}, "owner"},
		{policy.AuthorizationPrincipal{Kind: "participant", ID: "sissy"}, "owner"},
	} {
		if _, err := resolver.ResolveAuthorizationSubject(context.Background(), tc.principal, tc.ref); err == nil {
			t.Errorf("unexpectedly resolved principal=%s:%s ref=%s", tc.principal.Kind, tc.principal.ID, tc.ref)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected Graph query: %v", err)
	}
}

func TestUserOperationResourceResolverAcceptsSissyAndLegacyConversationScope(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create mock database: %v", err)
	}
	defer db.Close()

	query := regexp.QuoteMeta(`
		SELECT id::text, active_role, COALESCE(lifecycle_status, 'archived')
		FROM public.ai_conversations
		WHERE id=$1::uuid AND user_id IN ('sissy','local-user') AND status<>'archived'`)
	mock.ExpectQuery(query).WithArgs("00000000-0000-4000-8000-000000000001").
		WillReturnRows(sqlmock.NewRows([]string{"id", "active_role", "lifecycle_status"}).
			AddRow("00000000-0000-4000-8000-000000000001", "curator", "active"))

	principal := policy.AuthorizationPrincipal{Kind: "participant", ID: "sissy"}
	subject := policy.AuthorizationSubject{Kind: "participant", ID: "sissy"}
	resource, err := (userOperationResourceResolver{db: db}).ResolveAuthorizationResource(
		context.Background(), principal, subject, "conversation:00000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatalf("resolve legacy-scope conversation for sissy: %v", err)
	}
	if resource.Type != "conversation" || resource.ID != "00000000-0000-4000-8000-000000000001" {
		t.Fatalf("resource=%+v", resource)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestUserOperationSubjectResolverFailsClosedWhenOrganizationGraphMissing(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create mock database: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta(`
		SELECT definition
		FROM public.governance_graph_definitions
		WHERE graph_type='organization'
		  AND graph_id='sisflow-organization'
		  AND status='published'
		ORDER BY version DESC
		LIMIT 1`)).WillReturnError(sql.ErrNoRows)
	_, err = (userOperationSubjectResolver{db: db}).ResolveAuthorizationSubject(
		context.Background(),
		policy.AuthorizationPrincipal{Kind: "participant", ID: "sissy"},
		"sissy",
	)
	if err == nil {
		t.Fatal("missing Organization Graph must not resolve an authorization subject")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestUserOperationResourceResolverAcceptsLearningResourceTypes(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create mock database: %v", err)
	}
	defer db.Close()
	resolver := userOperationResourceResolver{db: db}
	principal := policy.AuthorizationPrincipal{Kind: "participant", ID: "sissy"}
	subject := policy.AuthorizationSubject{Kind: "participant", ID: "sissy"}
	for _, ref := range []string{"course:skirt-silhouette-mvp", "module:clothing-types", "exercise:exercise-1", "material:images/skirt/front.jpg"} {
		resource, resolveErr := resolver.ResolveAuthorizationResource(context.Background(), principal, subject, ref)
		if resolveErr != nil {
			t.Errorf("resolve %s: %v", ref, resolveErr)
			continue
		}
		if resource.ID == "" || resource.TargetID == "" {
			t.Errorf("resource %s has incomplete identity: %+v", ref, resource)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}
