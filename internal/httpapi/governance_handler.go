package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sisflow/learning-module/internal/governance"
	"github.com/sisflow/learning-module/notifications"
)

const maxGovernanceRequestBytes = 256 << 10

type governanceAssignmentReader interface {
	ListAssignmentsForParticipant(context.Context, string, governance.GraphSelection) ([]governance.Assignment, error)
}

type governanceDispatchStatusReader interface {
	GetStatus(context.Context, string) (map[string]any, error)
}

type GovernanceHandler struct {
	ActorID            string // server-injected trusted Governance/API principal; empty means no trusted actor
	Registry           *governance.Registry
	Commands           *governance.CommandRegistry
	DB                 *sql.DB
	Dispatch           *governance.DispatchEngine
	GraphSelection     governance.GraphSelection // active graph versions loaded from server config
	PolicyOutbox       *notifications.PolicyOutbox
	IACAuthorizer      governance.IACAccessAuthorizer
	RegistryAuthorizer governance.GovernanceRegistryAuthorizer
	// Narrow seams for route-level tests. Production falls back to graphStore
	// and the configured DispatchEngine.
	assignmentReader     governanceAssignmentReader
	dispatchStatusReader governanceDispatchStatusReader
}

func governanceAssignmentVisibleToParticipant(assignments []governance.Assignment, assignmentID, participantID string) bool {
	for _, assignment := range assignments {
		if assignment.ID == assignmentID && assignment.AssignedTo == participantID {
			return true
		}
	}
	return false
}

func (h *GovernanceHandler) trustedActorID() string {
	if h != nil && strings.TrimSpace(h.ActorID) != "" {
		return strings.TrimSpace(h.ActorID)
	}
	return ""
}

func (h *GovernanceHandler) requireTrustedActorID(w http.ResponseWriter) (string, bool) {
	actorID := h.trustedActorID()
	if actorID == "" {
		writeGovernanceError(w, http.StatusForbidden, "a trusted Governance actor is required")
		return "", false
	}
	return actorID, true
}

func (h *GovernanceHandler) graphStore() *governance.GraphStore {
	store := governance.NewGraphStore(h.DB, h.PolicyOutbox)
	store.SetIACAuthorizer(h.IACAuthorizer)
	store.SetRegistryAuthorizer(h.RegistryAuthorizer)
	return store
}

func (h *GovernanceHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil {
		http.Error(w, "governance handler unavailable", http.StatusServiceUnavailable)
		return
	}
	registry := h.Registry
	if registry == nil {
		registry = governance.DefaultRegistry()
	}
	commands := h.Commands
	if commands == nil {
		commands = governance.DefaultCommands()
	}
	switch {
	case r.URL.Path == "/api/v1/governance/contracts":
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		executionEnabled := h.DB != nil && h.Dispatch != nil && h.Dispatch.Executors != nil && h.Dispatch.Executors.Count() > 0
		writeGovernanceJSON(w, http.StatusOK, map[string]any{"contract_version": governance.ContractVersion, "graphs": governance.Contracts(registry), "commands": commands.List(), "execution_enabled": executionEnabled})
	case r.URL.Path == "/api/v1/governance/graphs/validate":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var doc governance.Document
		if err := decodeGovernanceBody(w, r, &doc); err != nil {
			writeGovernanceError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := governance.ValidateDocument(doc, registry, commands); err != nil {
			writeGovernanceJSON(w, http.StatusUnprocessableEntity, map[string]any{"valid": false, "error": err.Error()})
			return
		}
		writeGovernanceJSON(w, http.StatusOK, map[string]any{"valid": true, "graph_type": doc.GraphType, "graph_id": doc.ID, "version": doc.Version})
	case r.URL.Path == "/api/v1/governance/workflows/resolve":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var input struct {
			Graph       governance.WorkflowGraph `json:"graph"`
			CurrentNode string                   `json:"current_node"`
			Command     string                   `json:"command"`
			Context     map[string]any           `json:"context"`
		}
		if err := decodeGovernanceBody(w, r, &input); err != nil {
			writeGovernanceError(w, http.StatusBadRequest, err.Error())
			return
		}
		if input.Context == nil {
			input.Context = map[string]any{}
		}
		raw, err := json.Marshal(input.Graph)
		if err != nil {
			writeGovernanceError(w, http.StatusBadRequest, "invalid graph")
			return
		}
		doc := governance.Document{ContractVersion: governance.ContractVersion, GraphType: governance.GraphWorkflow, ID: input.Graph.ID, Version: input.Graph.Version, Definition: raw}
		if err = governance.ValidateDocument(doc, registry, commands); err != nil {
			writeGovernanceJSON(w, http.StatusUnprocessableEntity, map[string]any{"resolved": false, "error": err.Error()})
			return
		}
		transition, err := governance.NewWorkflowRuntime(commands).Resolve(input.Graph, input.CurrentNode, input.Command, input.Context)
		if err != nil {
			writeGovernanceJSON(w, http.StatusConflict, map[string]any{"resolved": false, "error": err.Error()})
			return
		}
		writeGovernanceJSON(w, http.StatusOK, map[string]any{"resolved": true, "transition": transition, "execution_performed": false})
	case r.URL.Path == "/api/v1/governance/processes":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		participant, ok := h.requireTrustedActorID(w)
		if !ok {
			return
		}
		var input struct {
			// Legacy selector fields are accepted only when they repeat the
			// server-configured values. Clients cannot choose active graph versions.
			WorkflowID          string         `json:"workflow_id,omitempty"`
			WorkflowVersion     int            `json:"workflow_version,omitempty"`
			OrganizationID      string         `json:"organization_graph_id,omitempty"`
			OrganizationVersion int            `json:"organization_version,omitempty"`
			PolicyID            string         `json:"policy_graph_id,omitempty"`
			PolicyVersion       int            `json:"policy_version,omitempty"`
			Context             map[string]any `json:"context"`
		}
		if err := decodeGovernanceBody(w, r, &input); err != nil {
			writeGovernanceError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := h.GraphSelection.Validate(); err != nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "active Governance graph selection is not configured: "+err.Error())
			return
		}
		selection := h.GraphSelection
		if (input.WorkflowID != "" && input.WorkflowID != selection.Workflow.GraphID) ||
			(input.WorkflowVersion != 0 && input.WorkflowVersion != selection.Workflow.Version) ||
			(input.OrganizationID != "" && input.OrganizationID != selection.Organization.GraphID) ||
			(input.OrganizationVersion != 0 && input.OrganizationVersion != selection.Organization.Version) ||
			(input.PolicyID != "" && input.PolicyID != selection.Policy.GraphID) ||
			(input.PolicyVersion != 0 && input.PolicyVersion != selection.Policy.Version) {
			writeGovernanceError(w, http.StatusConflict, "requested Governance graph versions differ from the server-configured active selection")
			return
		}
		if h.DB == nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "governance database is not configured")
			return
		}
		process, err := h.graphStore().StartProcessWithAuthority(
			r.Context(), selection.Workflow.GraphID, selection.Workflow.Version,
			selection.Organization.GraphID, selection.Organization.Version,
			selection.Policy.GraphID, selection.Policy.Version, participant, input.Context,
		)
		if err != nil {
			writeGovernanceError(w, http.StatusForbidden, err.Error())
			return
		}
		writeGovernanceJSON(w, http.StatusCreated, map[string]any{"process": process, "authorization_source": "server_configured_pinned_graphs", "active_graphs": selection, "actor_id": participant})
	case r.URL.Path == "/api/v1/governance/directives":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		participant, ok := h.requireTrustedActorID(w)
		if !ok {
			return
		}
		var input struct {
			ProcessID string `json:"process_id"`
			Title     string `json:"title"`
			Body      string `json:"body"`
		}
		if err := decodeGovernanceBody(w, r, &input); err != nil {
			writeGovernanceError(w, http.StatusBadRequest, err.Error())
			return
		}
		if h.DB == nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "governance database is not configured")
			return
		}
		d, err := h.graphStore().CreateDirective(r.Context(), input.ProcessID, participant, input.Title, input.Body)
		if err != nil {
			writeGovernanceError(w, http.StatusForbidden, err.Error())
			return
		}
		writeGovernanceJSON(w, http.StatusCreated, map[string]any{"directive": d, "actor_id": participant})
	case r.URL.Path == "/api/v1/governance/assignments":
		if r.Method == http.MethodGet {
			if h.DB == nil {
				writeGovernanceError(w, http.StatusServiceUnavailable, "governance database is not configured")
				return
			}
			assignee := "sissy"
			items, err := h.graphStore().ListAssignmentsForParticipant(r.Context(), assignee, h.GraphSelection)
			if err != nil {
				writeGovernanceError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeGovernanceJSON(w, http.StatusOK, map[string]any{"assignments": items, "participant_id": assignee})
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		participant, ok := h.requireTrustedActorID(w)
		if !ok {
			return
		}
		var input struct {
			DirectiveID              string                    `json:"directive_id"`
			AssignedTo               string                    `json:"assigned_to"`
			Title                    string                    `json:"title"`
			Instructions             string                    `json:"instructions"`
			Execution                *governance.ExecutionSpec `json:"execution,omitempty"`
			DeadlineAt               *time.Time                `json:"deadline_at,omitempty"`
			EstimatedDurationMinutes *int                      `json:"estimated_duration_minutes,omitempty"`
		}
		if err := decodeGovernanceBody(w, r, &input); err != nil {
			writeGovernanceError(w, http.StatusBadRequest, err.Error())
			return
		}
		if h.DB == nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "governance database is not configured")
			return
		}
		a, err := h.graphStore().CreateAssignmentWithExecution(r.Context(), input.DirectiveID, participant, input.AssignedTo, input.Title, input.Instructions, input.Execution, governance.AssignmentPlan{DeadlineAt: input.DeadlineAt, EstimatedDurationMinutes: input.EstimatedDurationMinutes})
		if err != nil {
			writeGovernanceError(w, http.StatusForbidden, err.Error())
			return
		}
		writeGovernanceJSON(w, http.StatusCreated, map[string]any{"assignment": a, "actor_id": participant})
	case strings.HasPrefix(r.URL.Path, "/api/v1/governance/assignments/") && strings.HasSuffix(r.URL.Path, "/acknowledge"):
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/governance/assignments/"), "/")
		id := strings.TrimSuffix(path, "/acknowledge")
		id = strings.Trim(id, "/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		var input struct{}
		if err := decodeGovernanceBody(w, r, &input); err != nil {
			writeGovernanceError(w, http.StatusBadRequest, err.Error())
			return
		}
		if h.DB == nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "governance database is not configured")
			return
		}
		actor := "sissy"
		participant := "sissy"
		a, err := h.graphStore().AcknowledgeAssignment(r.Context(), id, actor, participant)
		if err != nil {
			writeGovernanceError(w, http.StatusConflict, err.Error())
			return
		}
		writeGovernanceJSON(w, http.StatusOK, map[string]any{"assignment": a, "actor_id": actor, "participant_id": participant, "status_changed": false})
	case strings.HasPrefix(r.URL.Path, "/api/v1/governance/assignments/") && strings.HasSuffix(r.URL.Path, "/start"):
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if h.DB == nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "governance database is not configured")
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/governance/assignments/"), "/")
		id := strings.TrimSuffix(path, "/start")
		id = strings.Trim(id, "/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		var input struct{}
		if err := decodeGovernanceBody(w, r, &input); err != nil {
			writeGovernanceError(w, http.StatusBadRequest, err.Error())
			return
		}
		actor := "sissy"
		participant := "sissy"
		a, err := h.graphStore().StartAssignment(r.Context(), id, actor, participant)
		if err != nil {
			writeGovernanceError(w, http.StatusConflict, err.Error())
			return
		}
		writeGovernanceJSON(w, http.StatusAccepted, map[string]any{"assignment": a, "actor_id": actor, "participant_id": participant, "dispatch_released": true})
	case strings.HasPrefix(r.URL.Path, "/api/v1/governance/assignments/") && strings.HasSuffix(r.URL.Path, "/schedule-slots"):
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if h.DB == nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "governance database is not configured")
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/governance/assignments/"), "/")
		id := strings.TrimSuffix(path, "/schedule-slots")
		id = strings.Trim(id, "/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		var input struct {
			StartsAt        time.Time `json:"starts_at"`
			DurationMinutes int       `json:"duration_minutes"`
			ScheduleMode    string    `json:"schedule_mode"`
		}
		if err := decodeGovernanceBody(w, r, &input); err != nil {
			writeGovernanceError(w, http.StatusBadRequest, err.Error())
			return
		}
		participant := "sissy"
		actor := "sissy"
		slot, err := h.graphStore().CreateAssignmentScheduleSlot(r.Context(), id, participant, actor, input.StartsAt, input.DurationMinutes, input.ScheduleMode)
		if err != nil {
			writeGovernanceError(w, http.StatusConflict, err.Error())
			return
		}
		writeGovernanceJSON(w, http.StatusCreated, map[string]any{"slot": slot})
	case strings.HasPrefix(r.URL.Path, "/api/v1/governance/assignments/") && strings.HasSuffix(r.URL.Path, "/dispatch"):
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if h.DB == nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "governance database is not configured")
			return
		}
		statusReader := h.dispatchStatusReader
		if statusReader == nil {
			statusReader = h.Dispatch
		}
		if statusReader == nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "dispatch engine is not configured")
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/governance/assignments/"), "/")
		if !strings.HasSuffix(path, "/dispatch") {
			http.NotFound(w, r)
			return
		}
		id := strings.TrimSuffix(path, "/dispatch")
		id = strings.Trim(id, "/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		// Dispatch status is part of the assignment resource. Reuse the
		// existing Registry-backed assignment.read boundary and the same
		// server-resolved participant as GET /assignments. Never accept an
		// actor or participant ID from the request.
		const participantID = "sissy"
		assignmentReader := h.assignmentReader
		if assignmentReader == nil {
			assignmentReader = h.graphStore()
		}
		assignments, err := assignmentReader.ListAssignmentsForParticipant(r.Context(), participantID, h.GraphSelection)
		if err != nil {
			writeGovernanceError(w, http.StatusForbidden, "assignment read authorization failed")
			return
		}
		if !governanceAssignmentVisibleToParticipant(assignments, id, participantID) {
			http.NotFound(w, r)
			return
		}
		status, err := statusReader.GetStatus(r.Context(), id)
		if err != nil {
			writeGovernanceError(w, http.StatusNotFound, err.Error())
			return
		}
		writeGovernanceJSON(w, http.StatusOK, status)
	case strings.HasPrefix(r.URL.Path, "/api/v1/governance/assignments/"):
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/governance/assignments/"), "/")
		parts := strings.Split(path, "/")
		if len(parts) != 2 || parts[0] == "" {
			http.NotFound(w, r)
			return
		}
		var input struct {
			Result  json.RawMessage `json:"result"`
			Comment string          `json:"comment"`
		}
		if err := decodeGovernanceBody(w, r, &input); err != nil {
			writeGovernanceError(w, http.StatusBadRequest, err.Error())
			return
		}
		if h.DB == nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "governance database is not configured")
			return
		}
		participant := "sissy"
		payload := map[string]any{}
		if len(input.Result) > 0 {
			payload["result"] = input.Result
		}
		if input.Comment != "" {
			payload["comment"] = input.Comment
		}
		a, err := h.graphStore().AssignmentAction(r.Context(), parts[0], participant, parts[1], payload)
		if err != nil {
			writeGovernanceError(w, http.StatusConflict, err.Error())
			return
		}
		writeGovernanceJSON(w, http.StatusOK, map[string]any{"assignment": a, "actor_id": participant})
	case strings.HasPrefix(r.URL.Path, "/api/v1/governance/processes/") && strings.HasSuffix(r.URL.Path, "/advance"):
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		participant, ok := h.requireTrustedActorID(w)
		if !ok {
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/governance/processes/")
		processID := strings.TrimSuffix(path, "/advance")
		processID = strings.Trim(processID, "/")
		if processID == "" || strings.Contains(processID, "/") {
			http.NotFound(w, r)
			return
		}
		var input struct {
			Command      string         `json:"command"`
			ContextPatch map[string]any `json:"context_patch"`
		}
		if err := decodeGovernanceBody(w, r, &input); err != nil {
			writeGovernanceError(w, http.StatusBadRequest, err.Error())
			return
		}
		if h.DB == nil {
			writeGovernanceError(w, http.StatusServiceUnavailable, "governance database is not configured")
			return
		}
		process, err := h.graphStore().AdvanceProcessWithAuthority(r.Context(), processID, participant, input.Command, input.ContextPatch)
		if err != nil {
			writeGovernanceError(w, http.StatusConflict, err.Error())
			return
		}
		writeGovernanceJSON(w, http.StatusOK, map[string]any{"process": process, "authorization_source": "pinned_graphs", "actor_id": participant})
	default:
		http.NotFound(w, r)
	}
}

func decodeGovernanceBody(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxGovernanceRequestBytes)
	defer r.Body.Close()
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		if err == nil {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	return nil
}
func writeGovernanceJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeGovernanceError(w http.ResponseWriter, status int, message string) {
	writeGovernanceJSON(w, status, map[string]any{"error": message})
}
