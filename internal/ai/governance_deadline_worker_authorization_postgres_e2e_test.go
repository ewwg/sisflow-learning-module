package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/governance"
)

// TestGovernanceDeadlineWorkerRegistryAuthorizationPostgresE2E verifies that
// the dedicated system principal is authorized only for the explicit overdue
// request escalation operation, against the exact Organization/Policy pins.
// It appends authorization audit evidence only; it does not mutate requests,
// processes, graph versions, pins, or prior audit records.
func TestGovernanceDeadlineWorkerRegistryAuthorizationPostgresE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run Governance deadline worker PostgreSQL E2E")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping PostgreSQL: %v", err)
	}

	const policyID = "sisflow-ai-governance-policy"
	var organizationID string
	var organizationVersion int
	if err := db.QueryRowContext(ctx, `SELECT graph_id,version FROM public.governance_graph_definitions
		WHERE graph_type='organization' AND graph_id='sisflow-organization' AND status='published'
		ORDER BY version DESC LIMIT 1`).Scan(&organizationID, &organizationVersion); err != nil {
		t.Fatalf("load published Organization Graph: %v", err)
	}
	var policyVersion int
	if err := db.QueryRowContext(ctx, `SELECT version FROM public.governance_graph_definitions
		WHERE graph_type='policy' AND graph_id=$1 AND version=21 AND status='published'`, policyID).Scan(&policyVersion); err != nil {
		t.Fatalf("published Governance Policy Graph v21 is required: %v", err)
	}
	var pinVersion int
	if err := db.QueryRowContext(ctx, `SELECT rule_set_version FROM public.governance_policy_registry_pins
		WHERE policy_graph_id=$1 AND policy_graph_version=$2 AND rule_set_id='sisflow-governance-access.default'`, policyID, policyVersion).Scan(&pinVersion); err != nil {
		t.Fatalf("load v21 Registry pin: %v", err)
	}
	if pinVersion != 7 {
		t.Fatalf("Policy Graph v21 pinned Rule Set v%d, want v7", pinVersion)
	}

	runtime := NewGovernanceRuntime(db, governance.GraphSelection{
		Organization: governance.GraphReference{GraphID: organizationID, Version: organizationVersion},
		Policy:       governance.GraphReference{GraphID: policyID, Version: policyVersion},
	})
	if runtime == nil || runtime.ProcessReadAuthorization == nil {
		t.Fatal("Governance AuthorizationService did not initialize")
	}
	orgDoc, status, err := runtime.Store.Get(ctx, governance.GraphOrganization, organizationID, organizationVersion)
	if err != nil || status != "published" {
		t.Fatalf("load pinned Organization Graph: status=%q err=%v", status, err)
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil {
		t.Fatalf("decode Organization Graph: %v", err)
	}
	ownerID := ""
	for _, assignment := range org.RoleAssignments {
		if assignment.RoleID == "owner" && assignment.Status == "active" {
			ownerID = assignment.ParticipantID
			break
		}
	}
	if ownerID == "" {
		t.Fatal("active Owner assignment is required")
	}

	newRequestID := func(label string) string {
		var id string
		if err := db.QueryRowContext(ctx, `SELECT $1 || ':' || replace(gen_random_uuid()::text,'-','')`, label).Scan(&id); err != nil {
			t.Fatalf("generate request id: %v", err)
		}
		return id
	}
	processPins := governance.Process{OrganizationGraphID: organizationID, OrganizationVersion: organizationVersion, PolicyGraphID: policyID, PolicyVersion: policyVersion}

	t.Run("explicit escalation operation allowed and audited", func(t *testing.T) {
		decision, err := runtime.ProcessReadAuthorization.AuthorizeGovernanceOperation(ctx, governance.GovernanceRegistryAuthorizationRequest{
			ActorID: governanceDeadlineWorkerPrincipal, Operation: "governance.request.deadline_escalate", Resource: "interaction.*", TargetID: ownerID,
			RequestID: newRequestID("deadline-worker-allow"), Process: processPins,
			Attributes: map[string]any{"request_id": "e2e-probe", "escalation_target": "owner"},
		})
		if err != nil {
			t.Fatalf("AuthorizationService: %v", err)
		}
		if decision.Outcome != governance.GovernanceAuthorizationAllowed || decision.AuditID <= 0 {
			t.Fatalf("deadline escalation decision must be allowed and audited: %+v", decision)
		}
	})
	t.Run("system principal cannot send ordinary requests", func(t *testing.T) {
		decision, err := runtime.ProcessReadAuthorization.AuthorizeGovernanceOperation(ctx, governance.GovernanceRegistryAuthorizationRequest{
			ActorID: governanceDeadlineWorkerPrincipal, Operation: "governance.request.send", Resource: "interaction.*", TargetID: ownerID,
			RequestID: newRequestID("deadline-worker-deny"), Process: processPins,
		})
		if err != nil {
			t.Fatalf("AuthorizationService: %v", err)
		}
		if decision.Outcome == governance.GovernanceAuthorizationAllowed || decision.AuditID <= 0 {
			t.Fatalf("deadline worker must not inherit participant request-send authority; decision=%+v", decision)
		}
	})

	t.Run("actual worker path authorizes against the pinned v21 Registry", func(t *testing.T) {
		if runtime.Store.RegistryAuthorizer == nil {
			t.Fatal("Governance deadline worker Registry authorizer is unavailable")
		}
		var missingInteractionID string
		if err := db.QueryRowContext(ctx, `SELECT gen_random_uuid()::text`).Scan(&missingInteractionID); err != nil {
			t.Fatalf("generate isolated no-op interaction ID: %v", err)
		}
		worker := NewGovernanceInteractionDeadlineWorker(db, runtime)
		err := worker.escalateOne(ctx, missingInteractionID, "methodology-head", ownerID,
			"Stage 6 deadline worker authorization probe", organizationID, organizationVersion,
			policyID, policyVersion, time.Now().UTC().Add(-time.Hour))
		if err != nil {
			t.Fatalf("deadline worker must pass Registry authorization on the v21 -> v7 pin: %v", err)
		}
		var auditCount int
		if err := db.QueryRowContext(ctx, `
			SELECT count(*) FROM public.policy_authorization_decisions
			WHERE operation='governance.request.deadline_escalate'
			  AND actor_id=$1 AND outcome='allowed'
			  AND correlation_id LIKE $2`,
			governanceDeadlineWorkerPrincipal,
			"governance-deadline-escalation:"+missingInteractionID+":%").Scan(&auditCount); err != nil {
			t.Fatalf("verify actual deadline worker Registry audit: %v", err)
		}
		if auditCount != 1 {
			t.Fatalf("actual deadline worker Registry audit rows=%d, want=1", auditCount)
		}
	})
}
