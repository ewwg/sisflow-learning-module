package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/skilllevel"
)

func TestPostgresIntegrationLearningStateSkillsEndpoint(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SISFLOW_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("set SISFLOW_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	userID, sessionID := "skilllevel-it-user-"+suffix, "skilllevel-it-session-"+suffix
	if _, err := db.ExecContext(ctx, `INSERT INTO public.sessions (id, session_type, version, status, started_at, metadata, user_id) VALUES ($1, 'activity', 1, 'in_progress', now(), '{}'::jsonb, $2)`, sessionID, userID); err != nil {
		t.Fatalf("insert isolated activity session: %v", err)
	}
	defer func() {
		_, _ = db.Exec(`DELETE FROM public.learning_concept_states WHERE user_id=$1`, userID)
		_, _ = db.Exec(`DELETE FROM public.sessions WHERE id=$1 AND user_id=$2`, sessionID, userID)
	}()

	repo, err := learningstore.NewPostgres(db)
	if err != nil {
		t.Fatal(err)
	}
	state, err := json.Marshal(map[string]any{
		"concept_id": "skirt_silhouette_identification", "level": 2,
		"closure_status": "open", "evidence_states": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ProjectConceptState(ctx, sessionID, "skirt_silhouette_identification", func(_ []learningstore.HistoryRecord) (json.RawMessage, time.Time, error) {
		return state, time.Now().UTC(), nil
	}); err != nil {
		t.Fatalf("project ConceptState: %v", err)
	}

	h := &LearningStateHandler{Repository: repo, SkillMappings: []skilllevel.Mapping{{
		ConceptID: "skirt_silhouette_identification", TopicID: "1", TopicCode: "2.1",
		SkillID: "188", SkillCode: "silhouette_differentiation", Role: "primary", Weight: 1, Required: true,
	}}, SkillPolicies: []skilllevel.SkillPolicy{{SkillID: "188", SkillCode: "silhouette_differentiation", Version: "1.0.0", Aggregation: skilllevel.AggregateMinimum}}, MappingVersion: "2.0.0"}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/learning-state/skills", nil)
	r.Header.Set("X-Session-Id", sessionID)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET skills status=%d body=%s", w.Code, w.Body.String())
	}
	for _, want := range []string{`"skill_id":"188"`, `"level":2`, `"status":"developing"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("GET skills response missing %s: %s", want, w.Body.String())
		}
	}
}
