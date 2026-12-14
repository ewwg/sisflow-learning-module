package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sisflow/learning-module/internal/content"
	"github.com/sisflow/learning-module/internal/learningstore"
	"github.com/sisflow/learning-module/learning/mastery"
	"github.com/sisflow/learning-module/learning/rotation"
	"github.com/sisflow/learning-module/learning/skilllevel"
)

type taskLauncherStub struct {
	calls      int
	sessionID  string
	courseID   string
	exerciseID string
	taskID     string
}

func (s *taskLauncherStub) LaunchTask(_ context.Context, sessionID, courseID, exerciseID, taskID string) (json.RawMessage, error) {
	s.calls++
	s.sessionID, s.courseID, s.exerciseID, s.taskID = sessionID, courseID, exerciseID, taskID
	unitID := "u-q-a-line"
	switch exerciseID {
	case "ex-a-line-level2":
		unitID = "u-a-line-level2"
	case "ex-straight-level2":
		unitID = "u-straight-level2"
	}
	return json.RawMessage(fmt.Sprintf(`{"unit":{"id":%q,"exerciseId":%q},"state":"active","task_instance_id":%q}`, unitID, exerciseID, taskID)), nil
}

type learningStateRepoStub struct {
	concept     json.RawMessage
	review      json.RawMessage
	history     []learningstore.HistoryRecord
	lastSession string
}

type projectingLearningStateRepoStub struct {
	*learningStateRepoStub
	projectCalls int
}

func (s *projectingLearningStateRepoStub) ProjectConceptState(
	ctx context.Context,
	sessionID string,
	conceptID string,
	project func([]learningstore.HistoryRecord) (json.RawMessage, time.Time, error),
) error {
	s.projectCalls++
	state, updatedAt, err := project(s.history)
	if err != nil {
		return err
	}
	if updatedAt.IsZero() {
		return fmt.Errorf("projector returned zero updated_at")
	}
	s.concept = state
	s.lastSession = sessionID
	return nil
}

func (s *learningStateRepoStub) GetConceptState(_ context.Context, sessionID, _ string) (json.RawMessage, error) {
	s.lastSession = sessionID
	if s.concept == nil {
		return nil, learningstore.ErrNotFound
	}
	return s.concept, nil
}
func (s *learningStateRepoStub) GetMechanicState(_ context.Context, sessionID, _, _ string) (json.RawMessage, error) {
	s.lastSession = sessionID
	return json.RawMessage(`{"status":"COVERED"}`), nil
}
func (s *learningStateRepoStub) GetReviewState(_ context.Context, sessionID, _, _ string) (json.RawMessage, error) {
	s.lastSession = sessionID
	if s.review == nil {
		return nil, learningstore.ErrNotFound
	}
	return s.review, nil
}
func (s *learningStateRepoStub) AppendHistory(_ context.Context, sessionID string, event learningstore.HistoryEvent) (learningstore.HistoryRecord, error) {
	s.lastSession = sessionID
	for _, existing := range s.history {
		if existing.EventID == event.EventID {
			return existing, nil
		}
	}
	record := learningstore.HistoryRecord{HistoryEvent: event, Sequence: int64(len(s.history) + 1)}
	s.history = append(s.history, record)
	return record, nil
}
func (s *learningStateRepoStub) ListHistory(_ context.Context, sessionID string, _ int64, _ int) ([]learningstore.HistoryRecord, error) {
	s.lastSession = sessionID
	return s.history, nil
}

func TestLearningStateHandlerRequiresActivitySessionHeader(t *testing.T) {
	h := &LearningStateHandler{Repository: &learningStateRepoStub{}}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/learning-state/concepts/c1", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestLearningStateHandlerRejectsDirectWritesToDerivedState(t *testing.T) {
	repo := &learningStateRepoStub{}
	h := &LearningStateHandler{Repository: repo}
	cases := []struct {
		name string
		path string
	}{
		{name: "concept", path: "/api/v1/learning-state/concepts/c1"},
		{name: "mechanic", path: "/api/v1/learning-state/concepts/c1/mechanics/m1"},
		{name: "review", path: "/api/v1/learning-state/concepts/c1/reviews/e1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, method := range []string{http.MethodPost, http.MethodPut} {
				req := httptest.NewRequest(method, tc.path, strings.NewReader(`{"state":{"level":5}}`))
				req.Header.Set("X-Session-Id", "activity-1")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != http.StatusMethodNotAllowed {
					t.Fatalf("%s status = %d, want %d; body=%s", method, w.Code, http.StatusMethodNotAllowed, w.Body.String())
				}
				if w.Header().Get("Allow") != http.MethodGet {
					t.Fatalf("Allow = %q, want GET", w.Header().Get("Allow"))
				}
			}
		})
	}
}

func TestLearningStateHandlerHistoryIsReadOnly(t *testing.T) {
	repo := &learningStateRepoStub{history: []learningstore.HistoryRecord{{HistoryEvent: learningstore.HistoryEvent{
		EventID: "evt-1", EventType: "evidence_selected", Payload: json.RawMessage(`{"mode":"reinforce"}`),
	}, Sequence: 1}}}
	h := &LearningStateHandler{Repository: repo}
	post := httptest.NewRequest(http.MethodPost, "/api/v1/learning-state/history", strings.NewReader(`{"event_id":"forged","event_type":"evidence_observation_recorded","payload":{"observation":{}}}`))
	post.Header.Set("X-Session-Id", "activity-1")
	postW := httptest.NewRecorder()
	h.ServeHTTP(postW, post)
	if postW.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want %d; body=%s", postW.Code, http.StatusMethodNotAllowed, postW.Body.String())
	}
	if len(repo.history) != 1 {
		t.Fatalf("History was modified: %+v", repo.history)
	}

	get := httptest.NewRequest(http.MethodGet, "/api/v1/learning-state/history?after_sequence=0&limit=10", nil)
	get.Header.Set("X-Session-Id", "activity-2")
	getW := httptest.NewRecorder()
	h.ServeHTTP(getW, get)
	if getW.Code != http.StatusOK {
		t.Fatalf("GET status = %d", getW.Code)
	}
	if !strings.Contains(getW.Body.String(), `"event_type":"evidence_selected"`) {
		t.Fatalf("unexpected body: %s", getW.Body.String())
	}
}

func TestLearningStateHandlerMapsMissingStateTo404(t *testing.T) {
	h := &LearningStateHandler{Repository: &learningStateRepoStub{}}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/learning-state/concepts/missing", nil)
	r.Header.Set("X-Session-Id", "activity-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d", w.Code)
	}
}

func TestLearningStateHandlerReturnsConceptAndEvidenceNames(t *testing.T) {
	concept := mastery.Concept{ID: "c1", Title: "Различать силуэты юбок", Definition: mastery.ConceptDefinition{
		Description: "Определять характерную форму юбки",
		Evidence:    []mastery.EvidenceDefinition{{ID: "a_line", Title: "А-силуэт", Description: "Расширение от талии к низу"}},
	}}
	repo := &learningStateRepoStub{concept: json.RawMessage(`{"concept_id":"c1","level":0,"closure_status":"open","evidence_states":[]}`)}
	h := &LearningStateHandler{Repository: repo, Concepts: map[string]mastery.Concept{"c1": concept}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/learning-state/concepts/c1", nil)
	req.Header.Set("X-Session-Id", "activity-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	for _, want := range []string{`"title":"Различать силуэты юбок"`, `"description":"Определять характерную форму юбки"`, `"title":"А-силуэт"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("response missing %s: %s", want, w.Body.String())
		}
	}
}

func TestLearningStateHandlerReturnsConceptDefinitionBeforeFirstObservation(t *testing.T) {
	concept := mastery.Concept{ID: "c1", Title: "Различать силуэты юбок", Definition: mastery.ConceptDefinition{
		Evidence: []mastery.EvidenceDefinition{{ID: "a_line", Title: "А-силуэт"}},
	}}
	h := &LearningStateHandler{Repository: &learningStateRepoStub{}, Concepts: map[string]mastery.Concept{"c1": concept}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/learning-state/concepts/c1", nil)
	req.Header.Set("X-Session-Id", "activity-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"state":null`) || !strings.Contains(w.Body.String(), `"title":"А-силуэт"`) {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
}

func TestLearningStateHandlerReadsMechanicState(t *testing.T) {
	repo := &learningStateRepoStub{}
	h := &LearningStateHandler{Repository: repo}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/learning-state/concepts/c1/mechanics/m1", nil)
	r.Header.Set("X-Session-Id", "activity-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"COVERED"`) {
		t.Fatalf("GET status = %d, body=%s", w.Code, w.Body.String())
	}
}

func TestLearningStateHandlerProjectsSkillLevelFromConceptState(t *testing.T) {
	repo := &learningStateRepoStub{concept: json.RawMessage(`{"concept_id":"skirt_silhouette_identification","level":2,"closure_status":"open"}`)}
	h := &LearningStateHandler{Repository: repo, SkillMappings: []skilllevel.Mapping{{
		ConceptID: "skirt_silhouette_identification", SkillID: "188", SkillCode: "silhouette_differentiation", Role: "primary", Weight: 1, Required: true,
	}}, SkillPolicies: []skilllevel.SkillPolicy{{SkillID: "188", SkillCode: "silhouette_differentiation", Version: "1.0.0", Aggregation: skilllevel.AggregateMinimum}}, MappingVersion: "2.0.0",
		SkillCatalog: map[string]SkillCatalogEntry{"188": {Title: "Различать силуэты одежды", Description: "Определять силуэт по форме изделия"}},
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/learning-state/skills", nil)
	r.Header.Set("X-Session-Id", "activity-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	for _, want := range []string{`"skill_id":"188"`, `"skill_code":"silhouette_differentiation"`, `"title":"Различать силуэты одежды"`, `"level":2`, `"status":"developing"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("response missing %s: %s", want, w.Body.String())
		}
	}
	if repo.lastSession != "activity-1" {
		t.Fatalf("repository session = %q", repo.lastSession)
	}
}

func TestLearningStateHandlerProjectsHistoricalSkillTimeline(t *testing.T) {
	levels := make([]mastery.EvidenceLevelDefinition, mastery.MaxLevel)
	for i := range levels {
		levels[i] = mastery.EvidenceLevelDefinition{Level: i + 1, Title: fmt.Sprintf("Level %d", i+1), Description: "description"}
	}
	concept := mastery.Concept{ID: "c1", Title: "Concept", Definition: mastery.ConceptDefinition{
		Version: "1.0.0", Description: "definition",
		Evidence:         []mastery.EvidenceDefinition{{ID: "e1", Title: "Evidence", Description: "description", Levels: levels, Sufficiency: mastery.SufficiencyPolicy{Window: 1, MinSuccesses: 1}}},
		RequiredEvidence: []mastery.RequiredEvidence{{EvidenceID: "e1", RequiredLevel: 1}}, SuitableMechanics: []string{"m1"},
	}}
	occurredAt := time.Date(2026, 12, 2, 14, 20, 0, 0, time.UTC)
	payload := json.RawMessage(`{"observation":{"id":"obs-1","concept_id":"c1","evidence_id":"e1","variant_id":"v1","attempt_id":"a1","target_level":1,"observed_level":1,"success":true,"created_at":"2026-12-02T14:20:00Z"}}`)
	repo := &learningStateRepoStub{history: []learningstore.HistoryRecord{{
		HistoryEvent: learningstore.HistoryEvent{EventID: "evt-1", EventType: mastery.HistoryEvidenceObservationRecorded, OccurredAt: occurredAt, ConceptID: "c1", EvidenceID: "e1", Payload: payload},
		Sequence:     1,
	}}}
	h := &LearningStateHandler{
		Repository: repo, Concepts: map[string]mastery.Concept{"c1": concept},
		SkillMappings:  []skilllevel.Mapping{{ConceptID: "c1", SkillID: "21", SkillCode: "dress_skill", Role: "primary", Weight: 1, Required: true}},
		SkillPolicies:  []skilllevel.SkillPolicy{{SkillID: "21", SkillCode: "dress_skill", Version: "1.0.0", Aggregation: skilllevel.AggregateMinimum}},
		MappingVersion: "2.1.0",
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/learning-state/skills/timeline", nil)
	req.Header.Set("X-Session-Id", "activity-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	var response struct {
		Timeline []struct {
			Sequence int64                   `json:"sequence"`
			Skills   []skilllevel.SkillState `json:"skills"`
		} `json:"timeline"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Timeline) != 1 || response.Timeline[0].Sequence != 1 {
		t.Fatalf("timeline = %#v, want one point at sequence 1", response.Timeline)
	}
	if len(response.Timeline[0].Skills) != 1 || response.Timeline[0].Skills[0].Level != 1 {
		t.Fatalf("historical skills = %#v, want dress_skill level 1", response.Timeline[0].Skills)
	}
	if repo.lastSession != "activity-1" {
		t.Fatalf("repository session = %q", repo.lastSession)
	}
}

func TestLearningStateHandlerReturnsNotAssessedForMissingConceptState(t *testing.T) {
	h := &LearningStateHandler{Repository: &learningStateRepoStub{}, SkillMappings: []skilllevel.Mapping{{
		ConceptID: "skirt_silhouette_identification", SkillID: "188", SkillCode: "silhouette_differentiation", Role: "primary", Weight: 1, Required: true,
	}}, SkillPolicies: []skilllevel.SkillPolicy{{SkillID: "188", SkillCode: "silhouette_differentiation", Version: "1.0.0", Aggregation: skilllevel.AggregateMinimum}}, MappingVersion: "2.0.0"}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/learning-state/skills", nil)
	r.Header.Set("X-Session-Id", "activity-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"not_assessed"`) {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
}

func TestLearningStateHandlerSelectsNextEvidenceAndPersistsHistory(t *testing.T) {
	state := json.RawMessage(`{"concept_id":"c1","evidence_states":[{"concept_id":"c1","evidence_id":"e1","status":"unverified","level":0,"stability_observations":[]}]}`)
	repo := &learningStateRepoStub{concept: state}
	bundle := rotation.ContentBundle{
		Concepts:     []mastery.Concept{{ID: "c1", Title: "Concept", Definition: mastery.ConceptDefinition{Evidence: []mastery.EvidenceDefinition{{ID: "e1", Sufficiency: mastery.SufficiencyPolicy{Window: 1, MinSuccesses: 1}}}, SuitableMechanics: []string{"m1"}}}},
		Capabilities: []rotation.MechanicCapability{{MechanicID: "m1", EvidenceID: "e1", MaxLevel: 1}},
		Variants:     []rotation.Variant{{ID: "v1", ConceptID: "c1", MechanicID: "m1", TargetEvidence: "e1", TargetLevel: 1, Version: "1.0", Status: "published"}},
	}
	h := &LearningStateHandler{Repository: repo, ContentBundles: map[string]rotation.ContentBundle{"c1": bundle}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/learning-state/concepts/c1/next-evidence", strings.NewReader(`{"event_id":"select-1","progression_mode":"REINFORCE","now":"2026-11-20T10:00:00.000Z","created_at":"2026-11-20T10:00:00.000Z"}`))
	req.Header.Set("X-Session-Id", "activity-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"status":"selected"`) || !strings.Contains(w.Body.String(), `"event_type":"evidence_selected"`) {
		t.Fatalf("unexpected selection response: %s", w.Body.String())
	}
	if len(repo.history) != 1 || repo.history[0].EvidenceID != "e1" {
		t.Fatalf("selection was not persisted: %#v", repo.history)
	}
}

func TestLearningStateHandlerPersistsEvidenceSelectionAndPreservesVariantChoice(t *testing.T) {
	state := json.RawMessage(`{"concept_id":"c1","evidence_states":[{"concept_id":"c1","evidence_id":"e1","status":"unverified","level":0,"stability_observations":[]}]}`)
	repo := &learningStateRepoStub{concept: state}
	bundle := rotation.ContentBundle{
		Concepts:     []mastery.Concept{{ID: "c1", Title: "Concept", Definition: mastery.ConceptDefinition{Evidence: []mastery.EvidenceDefinition{{ID: "e1"}}, SuitableMechanics: []string{"m1"}}}},
		Capabilities: []rotation.MechanicCapability{{MechanicID: "m1", EvidenceID: "e1", MaxLevel: 1}},
		Variants:     []rotation.Variant{{ID: "v1", ConceptID: "c1", MechanicID: "m1", TargetEvidence: "e1", TargetLevel: 1, Version: "1.0", Status: "published"}, {ID: "v2", ConceptID: "c1", MechanicID: "m1", TargetEvidence: "e1", TargetLevel: 1, Version: "1.0", Status: "published"}},
	}
	h := &LearningStateHandler{Repository: repo, ContentBundles: map[string]rotation.ContentBundle{"c1": bundle}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/learning-state/concepts/c1/next-evidence", strings.NewReader(`{"event_id":"select-ambiguous","progression_mode":"REINFORCE","now":"2026-11-20T10:00:00.000Z","created_at":"2026-11-20T10:00:00.000Z"}`))
	req.Header.Set("X-Session-Id", "activity-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"selected"`) {
		t.Fatalf("unexpected response: status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"trainer_plan":{"status":"selection_required"`) {
		t.Fatalf("Trainer choice was not preserved: %s", w.Body.String())
	}
	if len(repo.history) != 1 || repo.history[0].EvidenceID != "e1" {
		t.Fatalf("selected Evidence must be recorded even when Variant choice remains explicit: %#v", repo.history)
	}
}

func TestNextTaskRebuildsConceptStateFromHistoryBeforeSelection(t *testing.T) {
	baseRepo := &learningStateRepoStub{}
	repo := &projectingLearningStateRepoStub{learningStateRepoStub: baseRepo}
	bundle := rotation.ContentBundle{
		Concepts: []mastery.Concept{{
			ID: "c1", Title: "Concept",
			Definition: mastery.ConceptDefinition{
				Version: "1.0.0", Description: "Test concept definition",
				Evidence: []mastery.EvidenceDefinition{{
					ID: "e1", Title: "Evidence", Description: "Test evidence",
					Levels: []mastery.EvidenceLevelDefinition{
						{Level: 1, Title: "Level 1", Description: "Level 1"},
						{Level: 2, Title: "Level 2", Description: "Level 2"},
						{Level: 3, Title: "Level 3", Description: "Level 3"},
						{Level: 4, Title: "Level 4", Description: "Level 4"},
						{Level: 5, Title: "Level 5", Description: "Level 5"},
					},
					Sufficiency: mastery.SufficiencyPolicy{Window: 1, MinSuccesses: 1},
				}},
				RequiredEvidence:  []mastery.RequiredEvidence{{EvidenceID: "e1", RequiredLevel: 1}},
				SuitableMechanics: []string{"m1"},
			},
		}},
		Capabilities: []rotation.MechanicCapability{{MechanicID: "m1", EvidenceID: "e1", MaxLevel: 1}},
		Variants:     []rotation.Variant{{ID: "v1", ConceptID: "c1", MechanicID: "m1", TargetEvidence: "e1", TargetLevel: 1, Difficulty: 1, Version: "1.0.0", Status: "published", Payload: map[string]any{"course_id": "course-a", "exercise_id": "exercise-a"}}},
	}
	launcher := &taskLauncherStub{}
	h := &LearningStateHandler{Repository: repo, TaskLauncher: launcher, ContentBundles: map[string]rotation.ContentBundle{"c1": bundle}}
	body := `{"event_id":"select-projected","task_event_id":"task-event-projected","task_instance_id":"task-projected","progression_mode":"REINFORCE","now":"2026-11-20T10:00:00Z","created_at":"2026-11-20T10:00:00Z"}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/learning-state/concepts/c1/next-task", strings.NewReader(body))
	request.Header.Set("X-Session-Id", "activity-1")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if repo.projectCalls != 1 || repo.lastSession != "activity-1" {
		t.Fatalf("ConceptState projection was not run for the activity session: calls=%d session=%q", repo.projectCalls, repo.lastSession)
	}
	if !strings.Contains(response.Body.String(), `"status":"created"`) {
		t.Fatalf("expected a created TaskInstance after projection: %s", response.Body.String())
	}
}

func TestAdaptiveCycleProjectsLevel1AndLaunchesLevel2Variant(t *testing.T) {
	bundles, err := content.LoadAdaptiveBundles("../../learning/content")
	if err != nil {
		t.Fatalf("load real adaptive content bundles: %v", err)
	}
	const conceptID = "skirt_silhouette_identification"
	if _, ok := bundles[conceptID]; !ok {
		t.Fatalf("adaptive bundle %q is missing", conceptID)
	}

	baseRepo := &learningStateRepoStub{}
	repo := &projectingLearningStateRepoStub{learningStateRepoStub: baseRepo}
	// Make the A-line Evidence the least recently selected item, so rotation
	// deterministically chooses it when both Evidence states have reached L1.
	selectedAt := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	baseRepo.history = append(baseRepo.history, learningstore.HistoryRecord{
		HistoryEvent: learningstore.HistoryEvent{
			EventID: "previous-selection-straight", EventType: "evidence_selected",
			OccurredAt: selectedAt, ConceptID: conceptID, EvidenceID: "identify_straight_silhouette",
			Payload: json.RawMessage(`{"requested_mode":"ADVANCE","target_level":1,"bootstrap":false}`),
		}, Sequence: 1,
	})

	observationTime := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	sequence := int64(2)
	for _, evidenceID := range []string{"identify_a_line_silhouette", "identify_straight_silhouette"} {
		for i := 1; i <= 4; i++ {
			createdAt := observationTime.Add(time.Duration(sequence) * time.Minute).Format(time.RFC3339Nano)
			observation := mastery.EvidenceObservation{
				ID: fmt.Sprintf("obs-%s-%d", evidenceID, i), ConceptID: conceptID, EvidenceID: evidenceID,
				VariantID: fmt.Sprintf("historical-%s-%d", evidenceID, i), AttemptID: fmt.Sprintf("attempt-%s-%d", evidenceID, i),
				TargetLevel: 1, ObservedLevel: 1, Success: true, CreatedAt: createdAt,
			}
			payload, marshalErr := json.Marshal(map[string]any{"observation": observation})
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			occurredAt, parseErr := time.Parse(time.RFC3339Nano, createdAt)
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			baseRepo.history = append(baseRepo.history, learningstore.HistoryRecord{
				HistoryEvent: learningstore.HistoryEvent{
					EventID:   fmt.Sprintf("observation-event-%s-%d", evidenceID, i),
					EventType: mastery.HistoryEvidenceObservationRecorded, OccurredAt: occurredAt,
					ConceptID: conceptID, EvidenceID: evidenceID, Payload: payload,
				}, Sequence: sequence,
			})
			sequence++
		}
	}

	launcher := &taskLauncherStub{}
	h := &LearningStateHandler{Repository: repo, TaskLauncher: launcher, ContentBundles: bundles}
	body := `{"event_id":"select-level2-a-line","task_event_id":"create-level2-a-line","task_instance_id":"task-level2-a-line","seed":90210,"progression_mode":"ADVANCE","now":"2026-11-27T12:00:00Z","created_at":"2026-11-27T12:00:00Z"}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/learning-state/concepts/"+conceptID+"/next-task", strings.NewReader(body))
	request.Header.Set("X-Session-Id", "adaptive-cycle-session")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("next-task status=%d body=%s", response.Code, response.Body.String())
	}

	var got struct {
		Status     string           `json:"status"`
		ExerciseID string           `json:"exercise_id"`
		Variant    rotation.Variant `json:"variant"`
		Selection  struct {
			Candidate *rotation.RotationCandidate `json:"candidate"`
		} `json:"selection"`
		Runtime struct {
			TaskInstanceID string `json:"task_instance_id"`
			Unit           struct {
				ID string `json:"id"`
			} `json:"unit"`
		} `json:"runtime"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode adaptive cycle response: %v; body=%s", err, response.Body.String())
	}
	if got.Status != "created" || got.ExerciseID != "ex-a-line-level2" || got.Variant.ID != "ex-a-line-level2" || got.Variant.TargetLevel != 2 {
		t.Fatalf("adaptive cycle did not select the A-line Level 2 Variant: %+v; body=%s", got, response.Body.String())
	}
	if got.Selection.Candidate == nil || got.Selection.Candidate.CurrentLevel != 1 || got.Selection.Candidate.TargetLevel != 2 {
		t.Fatalf("rotation did not advance from authoritative L1 to target L2: %+v", got.Selection.Candidate)
	}
	if got.Runtime.Unit.ID != "u-a-line-level2" || got.Runtime.TaskInstanceID != "task-level2-a-line" {
		t.Fatalf("Level 2 Runtime task was not launched with the expected unit and TaskInstance: %+v", got.Runtime)
	}
	if repo.projectCalls != 1 || len(repo.concept) == 0 || launcher.calls != 1 || launcher.exerciseID != "ex-a-line-level2" {
		t.Fatalf("adaptive cycle stages missing: projections=%d projected_state=%t launcher=%+v", repo.projectCalls, len(repo.concept) > 0, launcher)
	}
}

func TestLearningStateHandlerCreatesAndPersistsReproducibleTaskInstance(t *testing.T) {
	state := json.RawMessage(`{"concept_id":"c1","evidence_states":[{"concept_id":"c1","evidence_id":"e1","status":"unverified","level":0,"stability_observations":[]}]}`)
	repo := &learningStateRepoStub{concept: state}
	bundle := rotation.ContentBundle{
		Concepts:     []mastery.Concept{{ID: "c1", Title: "Concept", Definition: mastery.ConceptDefinition{Evidence: []mastery.EvidenceDefinition{{ID: "e1"}}, SuitableMechanics: []string{"m1"}}}},
		Capabilities: []rotation.MechanicCapability{{MechanicID: "m1", EvidenceID: "e1", MaxLevel: 1}},
		Variants:     []rotation.Variant{{ID: "v1", ConceptID: "c1", MechanicID: "m1", TargetEvidence: "e1", TargetLevel: 1, Difficulty: 1, Version: "1.0.0", Status: "published", Payload: map[string]any{"course_id": "skirt-silhouette-mvp", "exercise_id": "ex-a-line"}}},
	}
	launcher := &taskLauncherStub{}
	h := &LearningStateHandler{Repository: repo, TaskLauncher: launcher, ContentBundles: map[string]rotation.ContentBundle{"c1": bundle}}
	body := `{"event_id":"select-task-1","task_event_id":"task-event-1","task_instance_id":"task-1","seed":12345,"progression_mode":"REINFORCE","now":"2026-11-20T10:00:00.000Z","created_at":"2026-11-20T10:00:00.000Z"}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/learning-state/concepts/c1/next-task", strings.NewReader(body))
	request.Header.Set("X-Session-Id", "activity-1")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	for _, expected := range []string{`"status":"created"`, `"variant":{"id":"v1"`, `"variant_id":"v1"`, `"variant_version":"1.0.0"`, `"seed":12345`, `"event_type":"task_instance_created"`, `"runtime":{"unit":{"id":"u-q-a-line","exerciseId":"ex-a-line"}`} {
		if !strings.Contains(response.Body.String(), expected) {
			t.Fatalf("response missing %s: %s", expected, response.Body.String())
		}
	}
	var envelope struct {
		TaskInstance struct {
			ID string `json:"id"`
		} `json:"task_instance"`
		Runtime struct {
			TaskInstanceID string `json:"task_instance_id"`
		} `json:"runtime"`
		HistoryRecord struct {
			Payload struct {
				TaskInstance struct {
					ID string `json:"id"`
				} `json:"task_instance"`
			} `json:"payload"`
		} `json:"history_record"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode next-task response: %v", err)
	}
	if envelope.TaskInstance.ID != "task-1" || envelope.Runtime.TaskInstanceID != envelope.TaskInstance.ID || envelope.HistoryRecord.Payload.TaskInstance.ID != envelope.TaskInstance.ID {
		t.Fatalf("TaskInstance identity diverged across response, Runtime, and History: task=%q runtime=%q history=%q", envelope.TaskInstance.ID, envelope.Runtime.TaskInstanceID, envelope.HistoryRecord.Payload.TaskInstance.ID)
	}
	if len(repo.history) != 2 || repo.history[0].EventType != "evidence_selected" || repo.history[1].EventType != "task_instance_created" {
		t.Fatalf("expected selection and TaskInstance History, got %#v", repo.history)
	}
	if launcher.calls != 1 || launcher.sessionID != "activity-1" || launcher.courseID != "skirt-silhouette-mvp" || launcher.exerciseID != "ex-a-line" || launcher.taskID != "task-1" {
		t.Fatalf("TaskInstance was not launched through LearningRuntime: %#v", launcher)
	}
	// A retry with identical identifiers and inputs must reuse the same two
	// History records rather than append duplicate events.
	retry := httptest.NewRequest(http.MethodPost, "/api/v1/learning-state/concepts/c1/next-task", strings.NewReader(body))
	retry.Header.Set("X-Session-Id", "activity-1")
	retryResponse := httptest.NewRecorder()
	h.ServeHTTP(retryResponse, retry)
	if retryResponse.Code != http.StatusCreated {
		t.Fatalf("retry status=%d body=%s", retryResponse.Code, retryResponse.Body.String())
	}
	if len(repo.history) != 2 {
		t.Fatalf("retry appended duplicate History: %d records", len(repo.history))
	}
}

func TestLearningStateHandlerRequiresExplicitVariantWhenTrainerHasMultipleChoices(t *testing.T) {
	state := json.RawMessage(`{"concept_id":"c1","evidence_states":[{"concept_id":"c1","evidence_id":"e1","status":"unverified","level":0,"stability_observations":[]}]}`)
	repo := &learningStateRepoStub{concept: state}
	bundle := rotation.ContentBundle{
		Concepts:     []mastery.Concept{{ID: "c1", Title: "Concept", Definition: mastery.ConceptDefinition{Evidence: []mastery.EvidenceDefinition{{ID: "e1"}}, SuitableMechanics: []string{"m1"}}}},
		Capabilities: []rotation.MechanicCapability{{MechanicID: "m1", EvidenceID: "e1", MaxLevel: 1}},
		Variants: []rotation.Variant{
			{ID: "v1", ConceptID: "c1", MechanicID: "m1", TargetEvidence: "e1", TargetLevel: 1, Difficulty: 1, Version: "1.0.0", Status: "published", Payload: map[string]any{"course_id": "skirt-silhouette-mvp", "exercise_id": "ex-a-line"}},
			{ID: "v2", ConceptID: "c1", MechanicID: "m1", TargetEvidence: "e1", TargetLevel: 1, Difficulty: 1, Version: "1.0.0", Status: "published", Payload: map[string]any{"course_id": "skirt-silhouette-mvp", "exercise_id": "ex-a-line"}},
		},
	}
	launcher := &taskLauncherStub{}
	h := &LearningStateHandler{Repository: repo, TaskLauncher: launcher, ContentBundles: map[string]rotation.ContentBundle{"c1": bundle}}
	body := `{"event_id":"select-task-2","task_event_id":"task-event-2","task_instance_id":"task-2","seed":7,"progression_mode":"REINFORCE","now":"2026-11-20T10:00:00Z","created_at":"2026-11-20T10:00:00Z"}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/learning-state/concepts/c1/next-task", strings.NewReader(body))
	request.Header.Set("X-Session-Id", "activity-1")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"variant_selection_required"`) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if len(repo.history) != 1 || repo.history[0].EventType != "evidence_selected" {
		t.Fatalf("Evidence selection should be persisted before explicit Variant choice: %#v", repo.history)
	}

	chosenBody := strings.TrimSuffix(body, "}") + `,"variant_id":"v2"}`
	chosen := httptest.NewRequest(http.MethodPost, "/api/v1/learning-state/concepts/c1/next-task", strings.NewReader(chosenBody))
	chosen.Header.Set("X-Session-Id", "activity-1")
	chosenResponse := httptest.NewRecorder()
	h.ServeHTTP(chosenResponse, chosen)
	if chosenResponse.Code != http.StatusCreated || !strings.Contains(chosenResponse.Body.String(), `"variant_id":"v2"`) {
		t.Fatalf("explicit Variant selection failed: status=%d body=%s", chosenResponse.Code, chosenResponse.Body.String())
	}
	if len(repo.history) != 2 {
		t.Fatalf("expected one selection and one TaskInstance event, got %d", len(repo.history))
	}
	if launcher.calls != 1 || launcher.taskID != "task-2" || launcher.exerciseID != "ex-a-line" {
		t.Fatalf("explicitly selected Variant was not launched: %#v", launcher)
	}
}
