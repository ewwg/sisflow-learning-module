package policy

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// TestPostgresConversationEndDecision exercises the real PostgreSQL-backed
// Rule Set loader, authoritative context read, shared AuthorizationService and append-only decision audit.
// It is opt-in because it writes one append-only policy_authorization_decisions audit row.
// Required environment:
//
//	SISFLOW_TEST_DATABASE_URL
//	SISFLOW_POLICY_TEST_CONVERSATION_ID (an existing active conversation UUID)
//	SISFLOW_POLICY_TEST_SOURCE_MESSAGE_ID (an existing positive message id)
//	SISFLOW_POLICY_TEST_EXPECTED_DECISION (allowed|not_allowed|indeterminate)
func TestPostgresConversationEndDecision(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	conversationID := strings.TrimSpace(os.Getenv("SISFLOW_POLICY_TEST_CONVERSATION_ID"))
	sourceMessageRaw := strings.TrimSpace(os.Getenv("SISFLOW_POLICY_TEST_SOURCE_MESSAGE_ID"))
	expected := strings.TrimSpace(os.Getenv("SISFLOW_POLICY_TEST_EXPECTED_DECISION"))
	if dsn == "" || conversationID == "" || sourceMessageRaw == "" || expected == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL, SISFLOW_POLICY_TEST_CONVERSATION_ID, SISFLOW_POLICY_TEST_SOURCE_MESSAGE_ID and SISFLOW_POLICY_TEST_EXPECTED_DECISION to run PostgreSQL integration test")
	}
	if expected != "allowed" && expected != "not_allowed" && expected != "indeterminate" {
		t.Fatalf("unsupported expected decision %q", expected)
	}
	sourceMessageID, err := strconv.ParseInt(sourceMessageRaw, 10, 64)
	if err != nil || sourceMessageID <= 0 {
		t.Fatalf("SISFLOW_POLICY_TEST_SOURCE_MESSAGE_ID must be a positive integer; got %q", sourceMessageRaw)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}

	engine := &Engine{DB: db}
	snapshot, err := engine.LoadContext(ctx, conversationID)
	if err != nil {
		t.Fatalf("load conversation context: %v", err)
	}
	decision, err := engine.CheckConversationEnd(ctx, &AuthorizationService{DB: db}, snapshot.RepresentativeRole, conversationID, sourceMessageID)
	if err != nil {
		t.Fatalf("CheckConversationEnd: %v", err)
	}
	if decision.Decision != expected {
		t.Fatalf("decision mismatch: got %q, want %q; rationale=%q missing=%v", decision.Decision, expected, decision.Rationale, decision.MissingContext)
	}
	if decision.PolicyID != ConversationEndPolicyID || decision.PolicyVersion < 1 ||
		decision.RuleSetID != ConversationEndPolicyID+".default" ||
		decision.RuleSetVersion != decision.PolicyVersion || decision.DecisionTypeID != "conversation.end" {
		t.Fatalf("decision lacks exact normalized policy identity: %+v", decision)
	}
	if decision.AuditID <= 0 {
		t.Fatalf("decision was not persisted to policy_authorization_decisions: %+v", decision)
	}

	var (
		auditDecision, policyID, ruleSetID, decisionTypeID string
		policyVersion, ruleSetVersion                      int
	)
	err = db.QueryRowContext(ctx, `
		SELECT outcome, policy_id, policy_version, rule_set_id, rule_set_version, decision_type_id
		FROM public.policy_authorization_decisions WHERE id=$1
	`, decision.AuditID).Scan(
		&auditDecision, &policyID, &policyVersion, &ruleSetID, &ruleSetVersion, &decisionTypeID,
	)
	if err != nil {
		t.Fatalf("read back policy decision audit row %d: %v", decision.AuditID, err)
	}
	if auditDecision != expected || policyID != decision.PolicyID || policyVersion != decision.PolicyVersion ||
		ruleSetID != decision.RuleSetID || ruleSetVersion != decision.RuleSetVersion || decisionTypeID != decision.DecisionTypeID {
		t.Fatalf("persisted audit metadata differs from returned decision: decision=%s policy=%s@%d ruleset=%s@%d type=%s", auditDecision, policyID, policyVersion, ruleSetID, ruleSetVersion, decisionTypeID)
	}

	t.Logf("PostgreSQL Policy Engine OK: decision=%s policy=%s@%d ruleset=%s@%d decision_type=%s matched=%v missing=%v audit_id=%d",
		decision.Decision, decision.PolicyID, decision.PolicyVersion, decision.RuleSetID,
		decision.RuleSetVersion, decision.DecisionTypeID, decision.MatchedRuleIDs,
		decision.MissingContext, decision.AuditID)
}
