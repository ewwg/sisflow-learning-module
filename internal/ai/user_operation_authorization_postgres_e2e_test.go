package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// TestPostgresUserOperationAuthorizationE2E exercises the Stage 7 constraint
// provider, exact Registry pin, Policy Engine evaluation and durable audit
// against the explicitly configured isolated SisFlow test database.
// Constraint fixtures are revoked (never deleted); their append-only events
// and authorization audit rows intentionally remain as test evidence.
func TestPostgresUserOperationAuthorizationE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run Stage 7 PostgreSQL authorization E2E")
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(8)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}

	var databaseName, serverAddress string
	if err := db.QueryRowContext(ctx, `SELECT current_database(), COALESCE(inet_server_addr()::text, '')`).Scan(&databaseName, &serverAddress); err != nil {
		t.Fatalf("read PostgreSQL isolation identity: %v", err)
	}
	expectedDatabase := strings.TrimSpace(os.Getenv("SISFLOW_STAGE7_TEST_DATABASE_NAME"))
	if expectedDatabase == "" {
		expectedDatabase = "sisflow"
	}
	if databaseName != expectedDatabase {
		t.Skipf("refusing Stage 7 E2E against database %q; expected isolated test database %q", databaseName, expectedDatabase)
	}
	serverIP := net.ParseIP(serverAddress)
	if serverIP == nil {
		// Some PostgreSQL drivers/servers expose inet_server_addr() with a
		// host prefix length (for example, 127.0.0.1/32). Accept CIDR form
		// only when its parsed address is still a loopback IP.
		if parsedIP, _, parseErr := net.ParseCIDR(serverAddress); parseErr == nil {
			serverIP = parsedIP
		}
	}
	if serverIP == nil || !serverIP.IsLoopback() {
		t.Skipf("refusing Stage 7 E2E against non-loopback PostgreSQL server %q", serverAddress)
	}

	var policyReady bool
	if err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM public.policy_registry_documents d
			JOIN public.policy_registry_rule_sets rs
			  ON rs.policy_id=d.policy_id AND rs.policy_version=d.version
			WHERE d.policy_id='sisflow-user-operation-access'
			  AND d.version=3 AND d.status='published'
			  AND rs.rule_set_id='sisflow-user-operation-access.default'
			  AND rs.version=3 AND rs.decision_type_id='user.operation.access'
			  AND rs.scope='user.operation.access'
		)`).Scan(&policyReady); err != nil {
		t.Fatalf("check published Stage 7 Rule Set v3: %v", err)
	}
	if !policyReady {
		t.Fatal("published sisflow-user-operation-access.default@3 is unavailable")
	}

	rows, err := db.QueryContext(ctx, `SELECT role_id FROM public.ai_roles WHERE enabled=true ORDER BY role_id LIMIT 2`)
	if err != nil {
		t.Fatalf("load enabled AI roles: %v", err)
	}
	var roles []string
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			_ = rows.Close()
			t.Fatalf("scan enabled AI role: %v", err)
		}
		roles = append(roles, role)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close AI role rows: %v", err)
	}
	if len(roles) != 2 {
		t.Skipf("Stage 7 E2E requires at least two enabled AI roles; found %d", len(roles))
	}

	var nonce string
	if err := db.QueryRowContext(ctx, `SELECT replace(gen_random_uuid()::text, '-', '')`).Scan(&nonce); err != nil {
		t.Fatalf("generate Stage 7 fixture suffix: %v", err)
	}

	type ruleFixture struct {
		resourceType  string
		selectorType  string
		selectorValue string
		effect        string
	}
	constraintIDs := make([]string, 0, 8)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		for _, id := range constraintIDs {
			_, err := db.ExecContext(cleanupCtx, `
				UPDATE public.access_control_constraints
				SET status='revoked', closed_at=now(), closed_by='stage7-postgres-e2e',
				    closed_reason='Automatically revoked after isolated Stage 7 E2E'
				WHERE id=$1::uuid AND status='active'`, id)
			if err != nil {
				t.Errorf("revoke isolated Stage 7 constraint %s: %v", id, err)
			}
		}
	})

	addConstraint := func(operation string, rules ...ruleFixture) string {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatalf("begin constraint fixture transaction: %v", err)
		}
		defer func() { _ = tx.Rollback() }()

		var id string
		err = tx.QueryRowContext(ctx, `
			INSERT INTO public.access_control_constraints
				(subject_kind,subject_id,issued_by,reason,valid_from,valid_until)
			VALUES ('participant','sissy','stage7-postgres-e2e',$1,now()-interval '1 minute',now()+interval '15 minutes')
			RETURNING id::text`, "Stage 7 E2E "+nonce).Scan(&id)
		if err != nil {
			t.Fatalf("insert draft Stage 7 constraint: %v", err)
		}
		for _, rule := range rules {
			resourceType := rule.resourceType
			if resourceType == "" {
				resourceType = "ai_role"
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO public.access_control_constraint_rules
					(constraint_id,operation_id,resource_type,selector_type,selector_value,effect)
				VALUES ($1::uuid,$2,$3,$4,$5,$6)`,
				id, operation, resourceType, rule.selectorType, rule.selectorValue, rule.effect); err != nil {
				t.Fatalf("insert Stage 7 constraint rule: %v", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE public.access_control_constraints
			SET status='active', activated_at=now()
			WHERE id=$1::uuid`, id); err != nil {
			t.Fatalf("activate Stage 7 constraint: %v", err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit Stage 7 constraint fixture: %v", err)
		}
		constraintIDs = append(constraintIDs, id)
		return id
	}

	authorizer := NewUserOperationAccessAuthorizer(db)
	assertResourceDecision := func(operation, resourceType, resourceID, want string) {
		t.Helper()
		decision, err := authorizer.AuthorizeUserOperation(ctx, operation, resourceType, resourceID)
		if err != nil {
			t.Fatalf("authorize operation %s for resource %s:%s: %v", operation, resourceType, resourceID, err)
		}
		if decision.Outcome != want {
			t.Fatalf("operation %s for resource %s:%s: outcome=%q want=%q rationale=%q missing=%v", operation, resourceType, resourceID, decision.Outcome, want, decision.Rationale, decision.MissingContext)
		}
		if decision.AuditID <= 0 {
			t.Fatalf("operation %s for resource %s:%s returned no durable audit id", operation, resourceType, resourceID)
		}

		var correlationID, actorKind, actorID, caller, decisionType, gotOperation, scope string
		var subjectKind, subjectID, gotResourceType, gotResourceID, policyID, ruleSetID, outcome string
		var policyVersion, ruleSetVersion int
		var requestSnapshot, factsSnapshot, provenance []byte
		err = db.QueryRowContext(ctx, `
			SELECT correlation_id,actor_kind,actor_id,caller,decision_type_id,operation,scope,
			       subject_kind,subject_id,resource_type,resource_id,
			       policy_id,policy_version,rule_set_id,rule_set_version,outcome,
			       request_snapshot,facts_snapshot,fact_provenance
			FROM public.policy_authorization_decisions WHERE id=$1`, decision.AuditID).Scan(
			&correlationID, &actorKind, &actorID, &caller, &decisionType, &gotOperation, &scope,
			&subjectKind, &subjectID, &gotResourceType, &gotResourceID,
			&policyID, &policyVersion, &ruleSetID, &ruleSetVersion, &outcome,
			&requestSnapshot, &factsSnapshot, &provenance)
		if err != nil {
			t.Fatalf("read Stage 7 authorization audit row %d: %v", decision.AuditID, err)
		}
		if correlationID == "" || actorKind != "participant" || actorID != "sissy" ||
			caller != "http.ai.user_operation" || decisionType != userOperationAccessDecision ||
			gotOperation != operation || scope != userOperationAccessScope ||
			subjectKind != "participant" || subjectID != "sissy" ||
			resourceType != gotResourceType || resourceID != gotResourceID ||
			policyID != userOperationAccessPolicyID || policyVersion != 3 ||
			ruleSetID != userOperationAccessRuleSetID || ruleSetVersion != 3 || outcome != want {
			t.Fatalf("authorization audit row %d has unexpected identity/pin/outcome: actor=%s:%s caller=%s operation=%s subject=%s:%s resource=%s:%s policy=%s@%d ruleset=%s@%d outcome=%s",
				decision.AuditID, actorKind, actorID, caller, gotOperation, subjectKind, subjectID,
				gotResourceType, gotResourceID, policyID, policyVersion, ruleSetID, ruleSetVersion, outcome)
		}
		// The audit request snapshot must preserve the server-resolved
		// Organization Graph evidence. Checking only subject_kind/subject_id
		// would not prove that the resolver actually bound sissy to the
		// published active human learner participant.
		var requestAudit map[string]any
		if err := json.Unmarshal(requestSnapshot, &requestAudit); err != nil {
			t.Fatalf("decode authorization request snapshot %d: %v", decision.AuditID, err)
		}
		resolvedSubject, ok := requestAudit["resolved_subject"].(map[string]any)
		if !ok {
			t.Fatalf("authorization audit row %d has no resolved_subject object: %s", decision.AuditID, requestSnapshot)
		}
		subjectAttributes, ok := resolvedSubject["Attributes"].(map[string]any)
		if !ok {
			t.Fatalf("authorization audit row %d has no resolved subject attributes: %s", decision.AuditID, requestSnapshot)
		}
		graphID, _ := subjectAttributes["subject.governance.organization_graph.id"].(string)
		graphVersion, graphVersionOK := subjectAttributes["subject.governance.organization_graph.version"].(float64)
		participantKind, _ := subjectAttributes["subject.participant.kind"].(string)
		participantStatus, _ := subjectAttributes["subject.participant.status"].(string)
		learnerRole, learnerRoleOK := subjectAttributes["subject.role.learner"].(bool)
		if graphID != "sisflow-organization" || !graphVersionOK || graphVersion < 1 ||
			participantKind != "human" || participantStatus != "active" || !learnerRoleOK || !learnerRole {
			t.Fatalf("authorization audit row %d does not preserve active sissy learner Organization Graph binding: %s",
				decision.AuditID, requestSnapshot)
		}
		for _, key := range []string{"access_control.explicit_deny", "access_control.allowlist_applies", "access_control.in_allowlist"} {
			if !strings.Contains(string(factsSnapshot), `"`+key+`"`) {
				t.Errorf("audit row %d facts snapshot omits %s: %s", decision.AuditID, key, factsSnapshot)
			}
		}
		if !strings.Contains(string(provenance), userOperationAccessFactOwner) {
			t.Errorf("audit row %d fact provenance omits provider %s: %s", decision.AuditID, userOperationAccessFactOwner, provenance)
		}
	}
	assertDecision := func(operation, role, want string) {
		assertResourceDecision(operation, "ai_role", role, want)
	}

	baselineOp := "stage7.e2e." + nonce + ".baseline"
	assertDecision(baselineOp, roles[0], "allowed")

	denyOp := "stage7.e2e." + nonce + ".deny"
	addConstraint(denyOp, ruleFixture{selectorType: "exact", selectorValue: roles[0], effect: "deny"})
	assertDecision(denyOp, roles[0], "not_allowed")
	assertDecision(denyOp, roles[1], "allowed")

	allowOp := "stage7.e2e." + nonce + ".allow-only"
	addConstraint(allowOp, ruleFixture{selectorType: "exact", selectorValue: roles[0], effect: "allow_only"})
	assertDecision(allowOp, roles[0], "allowed")
	assertDecision(allowOp, roles[1], "not_allowed")

	unionOp := "stage7.e2e." + nonce + ".union"
	addConstraint(unionOp,
		ruleFixture{selectorType: "exact", selectorValue: roles[0], effect: "allow_only"},
		ruleFixture{selectorType: "exact", selectorValue: roles[1], effect: "allow_only"},
	)
	assertDecision(unionOp, roles[0], "allowed")
	assertDecision(unionOp, roles[1], "allowed")

	intersectionOp := "stage7.e2e." + nonce + ".intersection"
	addConstraint(intersectionOp, ruleFixture{selectorType: "all", selectorValue: "*", effect: "allow_only"})
	addConstraint(intersectionOp, ruleFixture{selectorType: "exact", selectorValue: roles[0], effect: "allow_only"})
	assertDecision(intersectionOp, roles[0], "allowed")
	assertDecision(intersectionOp, roles[1], "not_allowed")

	denyWinsOp := "stage7.e2e." + nonce + ".deny-wins"
	addConstraint(denyWinsOp, ruleFixture{selectorType: "all", selectorValue: "*", effect: "allow_only"})
	addConstraint(denyWinsOp, ruleFixture{selectorType: "exact", selectorValue: roles[0], effect: "deny"})
	assertDecision(denyWinsOp, roles[0], "not_allowed")
	assertDecision(denyWinsOp, roles[1], "allowed")

	// An expired active row is not effective and therefore leaves the baseline
	// policy in force. It is intentionally inserted as a draft, activated, and
	// then immediately expired through its immutable validity window.
	expiredOp := "stage7.e2e." + nonce + ".expired"
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin expired fixture transaction: %v", err)
	}
	var expiredID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO public.access_control_constraints
			(subject_kind,subject_id,issued_by,reason,valid_from,valid_until)
		VALUES ('participant','sissy','stage7-postgres-e2e',$1,now()-interval '2 hours',now()-interval '1 hour')
		RETURNING id::text`, "Expired Stage 7 E2E "+nonce).Scan(&expiredID)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("insert expired Stage 7 constraint: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO public.access_control_constraint_rules
			(constraint_id,operation_id,resource_type,selector_type,selector_value,effect)
		VALUES ($1::uuid,$2,'ai_role','exact',$3,'deny')`, expiredID, expiredOp, roles[0]); err != nil {
		_ = tx.Rollback()
		t.Fatalf("insert expired Stage 7 rule: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE public.access_control_constraints SET status='active',activated_at=now() WHERE id=$1::uuid`, expiredID); err != nil {
		_ = tx.Rollback()
		t.Fatalf("activate expired Stage 7 constraint: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit expired Stage 7 fixture: %v", err)
	}
	constraintIDs = append(constraintIDs, expiredID)
	assertDecision(expiredOp, roles[0], "allowed")

	// Exercise the real conversation resource resolver and fact-provider path
	// without modifying an existing conversation or its messages.
	var conversationID string
	err = db.QueryRowContext(ctx, `
		SELECT id::text FROM public.ai_conversations
		WHERE user_id IN ('sissy','local-user') AND status<>'archived'
		  AND COALESCE(lifecycle_status,'archived')='active'
		ORDER BY updated_at DESC LIMIT 1`).Scan(&conversationID)
	if err == nil {
		conversationOp := "stage7.e2e." + nonce + ".conversation-deny"
		addConstraint(conversationOp, ruleFixture{
			resourceType: "conversation", selectorType: "exact",
			selectorValue: conversationID, effect: "deny",
		})
		assertResourceDecision(conversationOp, "conversation", conversationID, "not_allowed")
	} else if err != sql.ErrNoRows {
		t.Fatalf("find an existing active sissy/legacy-scope conversation for resource E2E: %v", err)
	}

	// Stage 7.3: course and material resource types use the same v3 Rule Set,
	// fact provider and durable audit path as AI-role/conversation resources.
	courseID := "stage7-course-" + nonce
	courseOp := "stage7.e2e." + nonce + ".course-deny"
	addConstraint(courseOp, ruleFixture{
		resourceType: "course", selectorType: "exact",
		selectorValue: courseID, effect: "deny",
	})
	assertResourceDecision(courseOp, "course", courseID, "not_allowed")
	assertResourceDecision(courseOp, "course", "another-course-"+nonce, "allowed")

	moduleID := "stage7-module-" + nonce
	moduleOp := "stage7.e2e." + nonce + ".module-deny"
	addConstraint(moduleOp, ruleFixture{
		resourceType: "module", selectorType: "exact",
		selectorValue: moduleID, effect: "deny",
	})
	assertResourceDecision(moduleOp, "module", moduleID, "not_allowed")
	assertResourceDecision(moduleOp, "module", "another-module-"+nonce, "allowed")

	exerciseID := "stage7-exercise-" + nonce
	exerciseOp := "stage7.e2e." + nonce + ".exercise-deny"
	addConstraint(exerciseOp, ruleFixture{
		resourceType: "exercise", selectorType: "exact",
		selectorValue: exerciseID, effect: "deny",
	})
	assertResourceDecision(exerciseOp, "exercise", exerciseID, "not_allowed")
	assertResourceDecision(exerciseOp, "exercise", "another-exercise-"+nonce, "allowed")

	materialID := "stage7-material-" + nonce
	materialOp := "stage7.e2e." + nonce + ".material-deny"
	addConstraint(materialOp, ruleFixture{
		resourceType: "material", selectorType: "exact",
		selectorValue: materialID, effect: "deny",
	})
	assertResourceDecision(materialOp, "material", materialID, "not_allowed")
	assertResourceDecision(materialOp, "material", "another-material-"+nonce, "allowed")

	if len(constraintIDs) != 12 && len(constraintIDs) != 13 {
		t.Fatalf("unexpected number of isolated Stage 7 constraints created: %d", len(constraintIDs))
	}
	t.Logf("Stage 7 PostgreSQL E2E passed; nonce=%s constraints=%d audited decisions include baseline, deny, allow_only union/intersection, deny precedence, expiry, conversation, course, module, exercise and material scope; roles=%s,%s", nonce, len(constraintIDs), roles[0], roles[1])
}
