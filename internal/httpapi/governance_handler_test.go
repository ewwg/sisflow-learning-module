package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sisflow/learning-module/internal/governance"
)

func TestGovernanceContractsEndpoint(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/governance/contracts", nil)
	w := httptest.NewRecorder()
	(&GovernanceHandler{}).ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Version          int                             `json:"contract_version"`
		Graphs           []governance.ContractDescriptor `json:"graphs"`
		ExecutionEnabled bool                            `json:"execution_enabled"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Version != 1 || len(body.Graphs) != 3 || body.ExecutionEnabled {
		t.Fatalf("unexpected response: %+v", body)
	}
}
func TestGovernanceValidateEndpoint(t *testing.T) {
	g := governance.WorkflowGraph{ContractVersion: 1, ID: "wf", Version: 1, Entry: "start", Nodes: []governance.WorkflowNode{{ID: "start", Kind: "start"}, {ID: "end", Kind: "terminal"}}, Transitions: []governance.WorkflowTransition{{ID: "finish", From: "start", To: "end", Command: "process.complete", Condition: governance.TransitionCondition{Type: "always"}}}}
	raw, _ := json.Marshal(g)
	doc := governance.Document{ContractVersion: 1, GraphType: governance.GraphWorkflow, ID: "wf", Version: 1, Definition: raw}
	body, _ := json.Marshal(doc)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/governance/graphs/validate", bytes.NewReader(body))
	w := httptest.NewRecorder()
	(&GovernanceHandler{}).ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}
func TestGovernanceWorkflowResolveIsDryRun(t *testing.T) {
	g := governance.WorkflowGraph{ContractVersion: 1, ID: "wf", Version: 1, Entry: "start", Nodes: []governance.WorkflowNode{{ID: "start", Kind: "start"}, {ID: "end", Kind: "terminal"}}, Transitions: []governance.WorkflowTransition{{ID: "finish", From: "start", To: "end", Command: "process.complete", Condition: governance.TransitionCondition{Type: "always"}}}}
	body, _ := json.Marshal(map[string]any{"graph": g, "current_node": "start", "command": "process.complete"})
	r := httptest.NewRequest(http.MethodPost, "/api/v1/governance/workflows/resolve", bytes.NewReader(body))
	w := httptest.NewRecorder()
	(&GovernanceHandler{}).ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["execution_performed"] != false {
		t.Fatalf("dry-run endpoint claims execution: %v", result)
	}
}
func TestGovernanceRejectsUnknownRequestFields(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/governance/graphs/validate", bytes.NewBufferString(`{"contract_version":1,"graph_type":"workflow","graph_id":"wf","version":1,"definition":{},"unexpected":true}`))
	w := httptest.NewRecorder()
	(&GovernanceHandler{}).ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGovernanceProcessStartRejectsClientSuppliedIdentity(t *testing.T) {
	body := []byte(`{"workflow_id":"wf","workflow_version":1,"organization_graph_id":"org","organization_version":1,"policy_graph_id":"policy","policy_version":1,"participant_id":"attacker"}`)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/governance/processes", bytes.NewReader(body))
	w := httptest.NewRecorder()
	(&GovernanceHandler{ActorID: "test-trusted-actor"}).ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("client-supplied participant identity must be rejected, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGovernanceProcessAdvanceRejectsClientSuppliedActor(t *testing.T) {
	body := []byte(`{"command":"workflow.advance","actor_id":"attacker"}`)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/governance/processes/00000000-0000-0000-0000-000000000001/advance", bytes.NewReader(body))
	w := httptest.NewRecorder()
	(&GovernanceHandler{ActorID: "test-trusted-actor"}).ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("client-supplied actor identity must be rejected, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGovernanceAssignmentEndpointsRejectClientActor(t *testing.T) {
	cases := []struct{ path, body string }{
		{"/api/v1/governance/directives", `{"process_id":"p","title":"t","body":"b","actor_id":"attacker"}`},
		{"/api/v1/governance/assignments", `{"directive_id":"d","assigned_to":"agent","title":"t","instructions":"i","actor_id":"attacker"}`},
		{"/api/v1/governance/assignments/a1/acknowledge", `{"actor_id":"attacker"}`},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
			w := httptest.NewRecorder()
			(&GovernanceHandler{ActorID: "test-trusted-actor"}).ServeHTTP(w, r)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("client-supplied actor identity must be rejected, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestGovernanceDispatchStatusRequiresConfiguredDatabase(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/governance/assignments/00000000-0000-0000-0000-000000000001/dispatch", nil)
	w := httptest.NewRecorder()
	(&GovernanceHandler{Dispatch: governance.NewDispatchEngine(nil, governance.NewExecutorRegistry())}).ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without database, got %d: %s", w.Code, w.Body.String())
	}

	r = httptest.NewRequest(http.MethodGet, "/api/v1/governance/assignments/00000000-0000-0000-0000-000000000001/dispatch", nil)
	w = httptest.NewRecorder()
	(&GovernanceHandler{ActorID: "test-trusted-actor", Dispatch: governance.NewDispatchEngine(nil, governance.NewExecutorRegistry())}).ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without database after trusted actor resolution, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGovernanceAssignmentAcknowledgeRequiresDatabase(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/governance/assignments/00000000-0000-0000-0000-000000000001/acknowledge", bytes.NewBufferString(`{}`))
	w := httptest.NewRecorder()
	(&GovernanceHandler{}).ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without database, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGovernanceProcessStartCannotOverrideConfiguredGraphSelection(t *testing.T) {
	selection := governance.GraphSelection{
		Organization: governance.GraphReference{GraphID: "sisflow-organization", Version: 3},
		Policy:       governance.GraphReference{GraphID: "sisflow-ai-governance-policy", Version: 3},
		Workflow:     governance.GraphReference{GraphID: "management-assignment-lifecycle", Version: 3},
	}
	body := []byte(`{"policy_graph_id":"management-policy-example","policy_version":2}`)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/governance/processes", bytes.NewReader(body))
	w := httptest.NewRecorder()
	(&GovernanceHandler{ActorID: "test-trusted-actor", GraphSelection: selection}).ServeHTTP(w, r)
	if w.Code != http.StatusConflict {
		t.Fatalf("expected configured graph selection to reject client override, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGovernanceProcessStartUsesConfiguredGraphSelection(t *testing.T) {
	selection := governance.GraphSelection{
		Organization: governance.GraphReference{GraphID: "sisflow-organization", Version: 3},
		Policy:       governance.GraphReference{GraphID: "sisflow-ai-governance-policy", Version: 3},
		Workflow:     governance.GraphReference{GraphID: "management-assignment-lifecycle", Version: 3},
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/governance/processes", bytes.NewBufferString(`{"context":{"source":"test"}}`))
	w := httptest.NewRecorder()
	(&GovernanceHandler{ActorID: "test-trusted-actor", GraphSelection: selection}).ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected request to proceed to database check using config selection, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "database is not configured") {
		t.Fatalf("unexpected response: %s", w.Body.String())
	}
}

type testGovernanceAssignmentReader struct {
	items         []governance.Assignment
	err           error
	participantID string
	selection     governance.GraphSelection
}

func (r *testGovernanceAssignmentReader) ListAssignmentsForParticipant(_ context.Context, participantID string, selection governance.GraphSelection) ([]governance.Assignment, error) {
	r.participantID = participantID
	r.selection = selection
	return r.items, r.err
}

type testGovernanceDispatchStatusReader struct {
	status       map[string]any
	err          error
	called       bool
	assignmentID string
}

func (r *testGovernanceDispatchStatusReader) GetStatus(_ context.Context, assignmentID string) (map[string]any, error) {
	r.called = true
	r.assignmentID = assignmentID
	return r.status, r.err
}

func TestGovernanceDispatchStatusUsesRegistryBackedAssignmentRead(t *testing.T) {
	selection := governance.GraphSelection{
		Organization: governance.GraphReference{GraphID: "sisflow-organization", Version: 7},
		Policy:       governance.GraphReference{GraphID: "sisflow-ai-governance-policy", Version: 22},
		Workflow:     governance.GraphReference{GraphID: "management-assignment-lifecycle", Version: 4},
	}
	reader := &testGovernanceAssignmentReader{
		items: []governance.Assignment{{ID: "assignment-1", AssignedTo: "sissy"}},
	}
	dispatch := &testGovernanceDispatchStatusReader{status: map[string]any{"status": "processing"}}
	handler := &GovernanceHandler{
		DB: &sql.DB{}, GraphSelection: selection,
		assignmentReader: reader, dispatchStatusReader: dispatch,
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/governance/assignments/assignment-1/dispatch", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if reader.participantID != "sissy" || reader.selection != selection {
		t.Fatalf("assignment read used participant=%q selection=%+v", reader.participantID, reader.selection)
	}
	if !dispatch.called || dispatch.assignmentID != "assignment-1" {
		t.Fatalf("dispatch status reader called=%t assignment=%q", dispatch.called, dispatch.assignmentID)
	}
}

func TestGovernanceDispatchStatusDoesNotExposeUnassignedOrUnknownAssignment(t *testing.T) {
	selection := governance.GraphSelection{
		Organization: governance.GraphReference{GraphID: "sisflow-organization", Version: 7},
		Policy:       governance.GraphReference{GraphID: "sisflow-ai-governance-policy", Version: 22},
		Workflow:     governance.GraphReference{GraphID: "management-assignment-lifecycle", Version: 4},
	}
	cases := []struct {
		name  string
		items []governance.Assignment
	}{
		{name: "unknown assignment"},
		{name: "assignment belongs to another participant", items: []governance.Assignment{{ID: "assignment-1", AssignedTo: "other-agent"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := &testGovernanceAssignmentReader{items: tc.items}
			dispatch := &testGovernanceDispatchStatusReader{status: map[string]any{"status": "processing"}}
			handler := &GovernanceHandler{
				DB: &sql.DB{}, GraphSelection: selection,
				assignmentReader: reader, dispatchStatusReader: dispatch,
			}
			request := httptest.NewRequest(http.MethodGet, "/api/v1/governance/assignments/assignment-1/dispatch", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusNotFound {
				t.Fatalf("status=%d body=%s; want 404", response.Code, response.Body.String())
			}
			if dispatch.called {
				t.Fatal("Dispatch.GetStatus was called before assignment visibility was established")
			}
		})
	}
}

func TestGovernanceDispatchStatusFailsClosedWhenAssignmentReadIsDenied(t *testing.T) {
	selection := governance.GraphSelection{
		Organization: governance.GraphReference{GraphID: "sisflow-organization", Version: 7},
		Policy:       governance.GraphReference{GraphID: "sisflow-ai-governance-policy", Version: 22},
		Workflow:     governance.GraphReference{GraphID: "management-assignment-lifecycle", Version: 4},
	}
	reader := &testGovernanceAssignmentReader{err: context.DeadlineExceeded}
	dispatch := &testGovernanceDispatchStatusReader{status: map[string]any{"status": "processing"}}
	handler := &GovernanceHandler{
		DB: &sql.DB{}, GraphSelection: selection,
		assignmentReader: reader, dispatchStatusReader: dispatch,
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/governance/assignments/assignment-1/dispatch", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s; want 403", response.Code, response.Body.String())
	}
	if dispatch.called {
		t.Fatal("Dispatch.GetStatus was called after assignment-read authorization failed")
	}
}
