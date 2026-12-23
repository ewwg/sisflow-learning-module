package ai

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// TestPostgresAIMemoryPolicyAuthorizationE2E exercises metadata-only search,
// per-role Policy Engine decisions, content loading and durable authorization
// audit against a disposable SisFlow PostgreSQL database.
func TestPostgresAIMemoryPolicyAuthorizationE2E(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run PostgreSQL AI Memory authorization E2E")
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

	var nonce string
	if err := db.QueryRowContext(ctx, `SELECT replace(gen_random_uuid()::text, '-', '')`).Scan(&nonce); err != nil {
		t.Fatalf("generate fixture suffix: %v", err)
	}
	content := "проверочная память " + nonce
	var memoryID string
	if err := db.QueryRowContext(ctx, `
INSERT INTO public.ai_memories(user_id,memory_type,content,normalized_key,importance,confidence,status)
VALUES('local-user','fact',$1,$2,3,0.9,'active') RETURNING id::text`, content, "ai-memory-policy-e2e:"+nonce).Scan(&memoryID); err != nil {
		t.Fatalf("insert isolated AI Memory fixture: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM public.ai_memories WHERE id=$1::uuid`, memoryID); err != nil {
			t.Errorf("delete isolated AI Memory fixture: %v", err)
		}
	})

	var published int
	if err := db.QueryRowContext(ctx, `
SELECT count(*) FROM public.policy_registry_rule_sets rs
JOIN public.policy_registry_documents d ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
WHERE rs.policy_id='sisflow-ai-memory-access' AND rs.rule_set_id='sisflow-ai-memory-access.default'
  AND rs.decision_type_id='ai_memory.read' AND rs.scope='ai_memory.read' AND d.status='published'`).Scan(&published); err != nil {
		t.Fatalf("check published AI Memory policy: %v", err)
	}
	if published != 1 {
		t.Fatalf("expected one published AI Memory Rule Set, found %d", published)
	}

	candidates, _, err := (&MemoryStore{DB: db}).SearchCandidates(ctx, "local-user", "проверочная память", nil, "", 10)
	if err != nil {
		t.Fatalf("search metadata-only AI Memory candidates: %v", err)
	}
	var candidate *MemoryCandidate
	for i := range candidates {
		if candidates[i].ID == memoryID {
			candidate = &candidates[i]
			break
		}
	}
	if candidate == nil {
		t.Fatalf("isolated memory fixture was not returned as a candidate: %+v", candidates)
	}

	rows, err := db.QueryContext(ctx, `SELECT role_id FROM public.ai_roles WHERE enabled=true ORDER BY role_id`)
	if err != nil {
		t.Fatalf("load active AI roles: %v", err)
	}
	var roles []string
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			_ = rows.Close()
			t.Fatal(err)
		}
		roles = append(roles, role)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if len(roles) == 0 {
		t.Fatal("no active AI roles available for the shared-memory test")
	}

	authorizer := NewAIMemoryAuthorizer(db)
	for _, role := range roles {
		allowed, err := authorizer.AuthorizeMemoryRead(ctx, role, "local-user", memoryID)
		if err != nil {
			t.Fatalf("authorize shared memory for role %q: %v", role, err)
		}
		if !allowed {
			t.Errorf("active role %q was denied shared active memory", role)
		}
	}
	memory, err := (&MemoryStore{DB: db}).LoadAuthorizedCandidate(ctx, "local-user", *candidate)
	if err != nil {
		t.Fatalf("load content after allow: %v", err)
	}
	if memory.ID != memoryID || memory.Content != content {
		t.Fatalf("unexpected authorized memory content: %+v", memory)
	}

	var audited int
	if err := db.QueryRowContext(ctx, `
SELECT count(*) FROM public.policy_authorization_decisions
WHERE decision_type_id='ai_memory.read' AND resource_type='ai_memory' AND resource_id=$1
  AND outcome='allowed'`, memoryID).Scan(&audited); err != nil {
		t.Fatalf("count authorization audit decisions: %v", err)
	}
	if audited < len(roles) {
		t.Fatalf("authorization audit has %d allowed decisions; expected at least %d", audited, len(roles))
	}

	// The same policy denies a record that has expired, without introducing
	// role- or memory-type-specific restrictions.
	if _, err := db.ExecContext(ctx, `UPDATE public.ai_memories SET expires_at=now()-interval '1 minute',updated_at=now() WHERE id=$1::uuid`, memoryID); err != nil {
		t.Fatalf("expire isolated memory fixture: %v", err)
	}
	allowed, err := authorizer.AuthorizeMemoryRead(ctx, roles[0], "local-user", memoryID)
	if err != nil {
		t.Fatalf("authorize expired memory: %v", err)
	}
	if allowed {
		t.Fatal(fmt.Sprintf("expired memory was allowed for role %q", roles[0]))
	}
}
