package governance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sisflow/learning-module/notifications"
)

var ErrDirectiveNotFound = errors.New("governance directive not found")
var ErrAssignmentNotFound = errors.New("governance assignment not found")

type Directive struct {
	ID        string    `json:"id"`
	ProcessID string    `json:"process_id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Status    string    `json:"status"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

type ExecutionSpec struct {
	AssignmentItemID string `json:"assignment_item_id"`
	CourseID         string `json:"course_id"`
	CourseVersion    string `json:"course_version"`
	Mode             string `json:"mode,omitempty"`
}

type Assignment struct {
	ID                       string                   `json:"id"`
	DirectiveID              string                   `json:"directive_id"`
	ProcessID                string                   `json:"process_id"`
	Title                    string                   `json:"title"`
	Instructions             string                   `json:"instructions"`
	Execution                *ExecutionSpec           `json:"execution,omitempty"`
	AssignedTo               string                   `json:"assigned_to"`
	Status                   string                   `json:"status"`
	Result                   json.RawMessage          `json:"result,omitempty"`
	ReviewComment            string                   `json:"review_comment,omitempty"`
	CreatedBy                string                   `json:"created_by"`
	CreatedAt                time.Time                `json:"created_at"`
	UpdatedAt                time.Time                `json:"updated_at"`
	AcknowledgedAt           *time.Time               `json:"acknowledged_at,omitempty"`
	AcknowledgedBy           string                   `json:"acknowledged_by,omitempty"`
	StartedAt                *time.Time               `json:"started_at,omitempty"`
	StartedBy                string                   `json:"started_by,omitempty"`
	DispatchStatus           string                   `json:"dispatch_status,omitempty"`
	ExecutionID              string                   `json:"execution_id,omitempty"`
	AcceptedAt               *time.Time               `json:"accepted_at,omitempty"` // legacy read compatibility only
	SubmittedAt              *time.Time               `json:"submitted_at,omitempty"`
	CompletedAt              *time.Time               `json:"completed_at,omitempty"`
	DeadlineAt               *time.Time               `json:"deadline_at,omitempty"`
	EstimatedDurationMinutes *int                     `json:"estimated_duration_minutes,omitempty"`
	ScheduleSlots            []AssignmentScheduleSlot `json:"schedule_slots,omitempty"`
}

type AssignmentPlan struct {
	DeadlineAt               *time.Time `json:"deadline_at,omitempty"`
	EstimatedDurationMinutes *int       `json:"estimated_duration_minutes,omitempty"`
}

type AssignmentScheduleSlot struct {
	ID              string    `json:"id"`
	AssignmentID    string    `json:"assignment_id"`
	StartsAt        time.Time `json:"starts_at"`
	DurationMinutes int       `json:"duration_minutes"`
	ScheduleMode    string    `json:"schedule_mode"`
}

func (s *GraphStore) CreateDirective(ctx context.Context, processID, actorID, title, body string) (Directive, error) {
	if strings.TrimSpace(title) == "" || len(title) > 240 || strings.TrimSpace(body) == "" || len(body) > 20000 {
		return Directive{}, fmt.Errorf("directive title/body is required and must be within limits")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Directive{}, err
	}
	defer tx.Rollback()
	process, _, _, _, err := s.loadAuthorizedProcessTx(ctx, tx, processID, actorID, "directive.issue", "directive.*", map[string]any{"process_id": processID})
	if err != nil {
		return Directive{}, err
	}
	if process.CurrentNode != "directive" {
		return Directive{}, fmt.Errorf("directive can only be issued while the pinned Workflow Process is at node directive (current=%q)", process.CurrentNode)
	}
	if err = requireApprovedAnalysisTx(ctx, tx, process); err != nil {
		return Directive{}, err
	}
	var d Directive
	err = tx.QueryRowContext(ctx, `INSERT INTO public.governance_directives(process_id,title,body,created_by) VALUES($1::uuid,$2,$3,$4) RETURNING id::text,process_id::text,title,body,status,created_by,created_at`, processID, strings.TrimSpace(title), strings.TrimSpace(body), actorID).Scan(&d.ID, &d.ProcessID, &d.Title, &d.Body, &d.Status, &d.CreatedBy, &d.CreatedAt)
	if err != nil {
		return Directive{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_directive_events(directive_id,event_type,actor_id,payload) VALUES($1::uuid,'directive_issued',$2,jsonb_build_object('process_id',$3::text))`, d.ID, actorID, processID); err != nil {
		return Directive{}, err
	}
	if err = tx.Commit(); err != nil {
		return Directive{}, err
	}
	return d, nil
}

func (s *GraphStore) CreateAssignment(ctx context.Context, directiveID, actorID, assigneeID, title, instructions string) (Assignment, error) {
	return s.CreateAssignmentWithExecution(ctx, directiveID, actorID, assigneeID, title, instructions, nil)
}

// validateAssignmentExecutionSpec keeps generic background work separate from
// course-bound learning execution and user-facing dialogue.
func validateAssignmentExecutionSpec(execution *ExecutionSpec) error {
	if execution == nil {
		return nil
	}
	execution.CourseID = strings.TrimSpace(execution.CourseID)
	execution.CourseVersion = strings.TrimSpace(execution.CourseVersion)
	execution.AssignmentItemID = strings.TrimSpace(execution.AssignmentItemID)
	switch execution.Mode {
	case "background":
		if execution.CourseID != "" || execution.CourseVersion != "" || execution.AssignmentItemID != "" {
			return fmt.Errorf("background execution must not specify course fields")
		}
	case "user_dialogue":
		if execution.CourseID != "" || execution.CourseVersion != "" || execution.AssignmentItemID != "" {
			return fmt.Errorf("user_dialogue execution must not specify course fields")
		}
	case "", "learning":
		if execution.CourseID == "" || execution.CourseVersion == "" || execution.AssignmentItemID == "" {
			return fmt.Errorf("execution.assignment_item_id, course_id and course_version are required")
		}
	default:
		return fmt.Errorf("unsupported assignment execution mode %q", execution.Mode)
	}
	return nil
}

func (s *GraphStore) CreateAssignmentWithExecution(ctx context.Context, directiveID, actorID, assigneeID, title, instructions string, execution *ExecutionSpec, plans ...AssignmentPlan) (Assignment, error) {
	var plan AssignmentPlan
	if len(plans) > 0 {
		plan = plans[0]
	}
	if plan.EstimatedDurationMinutes != nil && (*plan.EstimatedDurationMinutes < 1 || *plan.EstimatedDurationMinutes > 10080) {
		return Assignment{}, fmt.Errorf("estimated_duration_minutes must be between 1 and 10080")
	}
	if strings.TrimSpace(title) == "" || len(title) > 240 || strings.TrimSpace(instructions) == "" || len(instructions) > 20000 || assigneeID == "" {
		return Assignment{}, fmt.Errorf("assignment title, instructions and assignee are required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Assignment{}, err
	}
	defer tx.Rollback()
	var processID string
	if err = tx.QueryRowContext(ctx, `SELECT process_id::text FROM public.governance_directives WHERE id=$1::uuid AND status='issued'`, directiveID).Scan(&processID); errors.Is(err, sql.ErrNoRows) {
		return Assignment{}, ErrDirectiveNotFound
	} else if err != nil {
		return Assignment{}, err
	}
	process, org, _, _, err := s.loadAuthorizedProcessTx(ctx, tx, processID, actorID, "assignment.create", "assignment.*", map[string]any{"process_id": processID, "directive_id": directiveID, "assignee_id": assigneeID})
	if err != nil {
		return Assignment{}, err
	}
	if err = requireApprovedAnalysisTx(ctx, tx, process); err != nil {
		return Assignment{}, err
	}
	workflowDoc, err := loadGraphTx(ctx, tx, GraphWorkflow, process.GraphID, process.GraphVersion, true, s)
	if err != nil {
		return Assignment{}, err
	}
	var assignmentWorkflow WorkflowGraph
	if err = json.Unmarshal(workflowDoc.Definition, &assignmentWorkflow); err != nil {
		return Assignment{}, err
	}
	transitionContext := map[string]any{"process_id": processID, "directive_id": directiveID, "assignee_id": assigneeID}
	processTransition, err := NewWorkflowRuntime(s.Commands).Resolve(assignmentWorkflow, process.CurrentNode, "assignment.create", transitionContext)
	if err != nil {
		return Assignment{}, fmt.Errorf("assignment creation is not allowed at the current Governance Process node %q: %w", process.CurrentNode, err)
	}
	if processTransition.To != "assignment" {
		return Assignment{}, fmt.Errorf("assignment creation must advance Governance Process to assignment, graph resolved %q", processTransition.To)
	}
	initialTransition, err := NewWorkflowRuntime(s.Commands).Resolve(assignmentWorkflow, "assignment", "assignment.create", transitionContext)
	if err != nil {
		return Assignment{}, fmt.Errorf("assignment creation is not allowed by the pinned Workflow Graph: %w", err)
	}
	if initialTransition.To != "assigned" {
		return Assignment{}, fmt.Errorf("assignment creation must enter assigned state, graph resolved %q", initialTransition.To)
	}
	found := false
	for _, participant := range org.Participants {
		if participant.ID == assigneeID && participant.Status == "active" {
			found = true
			break
		}
	}
	if !found {
		return Assignment{}, fmt.Errorf("assignee %q is not an active organization participant", assigneeID)
	}
	if assigneeID == "sissy" && execution == nil {
		return Assignment{}, fmt.Errorf("execution specification is required for Sissy assignments")
	}
	if err := validateAssignmentExecutionSpec(execution); err != nil {
		return Assignment{}, err
	}
	executionJSON, err := json.Marshal(execution)
	if err != nil {
		return Assignment{}, err
	}
	var a Assignment
	err = tx.QueryRowContext(ctx, `INSERT INTO public.governance_assignments(directive_id,process_id,title,instructions,assigned_to,created_by,execution_spec,deadline_at,estimated_duration_minutes) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7::jsonb,$8,$9) RETURNING id::text,directive_id::text,process_id::text,title,instructions,assigned_to,status,created_by,created_at,updated_at`, directiveID, processID, strings.TrimSpace(title), strings.TrimSpace(instructions), assigneeID, actorID, string(executionJSON), plan.DeadlineAt, plan.EstimatedDurationMinutes).Scan(&a.ID, &a.DirectiveID, &a.ProcessID, &a.Title, &a.Instructions, &a.AssignedTo, &a.Status, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt)
	if execution != nil {
		a.Execution = execution
	}
	a.DeadlineAt = plan.DeadlineAt
	a.EstimatedDurationMinutes = plan.EstimatedDurationMinutes
	if err != nil {
		return Assignment{}, err
	}
	if err = s.assignmentEventTx(ctx, tx, a.ID, "assignment_created", actorID, map[string]any{"assigned_to": assigneeID, "execution": execution}); err != nil {
		return Assignment{}, err
	}
	// User-facing Governance assignments enter the existing notification policy
	// pipeline atomically with the assignment itself. AI-role assignments remain
	// silent here and continue through Dispatch.
	if assigneeID == "sissy" && s.PolicyOutbox != nil {
		executionMode := ""
		if execution != nil {
			executionMode = execution.Mode
		}
		eventID := "governance-assignment-created:" + a.ID
		event := notifications.GovernanceUserAssignmentCreatedEvent(eventID, a.ID, a.Title, a.Instructions, executionMode)
		if err = s.PolicyOutbox.EnqueueTx(ctx, tx, event); err != nil {
			return Assignment{}, fmt.Errorf("enqueue user assignment notification policy event: %w", err)
		}
	}
	if _, err = advancePinnedProcessTx(ctx, tx, process.ID, actorID, assignmentWorkflow, s.Commands, []string{"assignment.create"}, map[string]any{"source": "assignment_service", "assignment_id": a.ID, "directive_id": directiveID}); err != nil {
		return Assignment{}, fmt.Errorf("advance Governance Process to assignment: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return Assignment{}, err
	}
	return a, nil
}

// AutoStartAIAssignment releases an assignment for a verified active AI participant.
// Unlike the user-facing acknowledge/start operations, this is a trusted Dispatch
// operation: the immutable Organization Graph pinned to the process is checked
// here, and the normal participant Policy gate is not re-entered. Human participants
// (including sissy) can never pass isActiveAIAssignee.
func (s *GraphStore) AutoStartAIAssignment(ctx context.Context, assignmentID, participantID string, org OrganizationGraph) (Assignment, error) {
	if s == nil || s.DB == nil {
		return Assignment{}, fmt.Errorf("governance database is not configured")
	}
	if strings.TrimSpace(participantID) == "" {
		return Assignment{}, fmt.Errorf("AI participant is required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Assignment{}, err
	}
	defer tx.Rollback()

	var a Assignment
	var acknowledgedAt, startedAt sql.NullTime
	var organizationID string
	var organizationVersion int
	var dispatchStatus, executionID string
	err = tx.QueryRowContext(ctx, `
		SELECT a.id::text,a.process_id::text,a.assigned_to,a.status,
		       a.acknowledged_at,a.started_at,
		       COALESCE(p.organization_graph_id,''),COALESCE(p.organization_version,0),
		       d.status,d.execution_id::text
		FROM public.governance_assignments a
		JOIN public.governance_process_instances p ON p.id=a.process_id
		JOIN public.governance_assignment_dispatch d ON d.assignment_id=a.id
		WHERE a.id=$1::uuid
		FOR UPDATE OF a,d`, assignmentID).Scan(
		&a.ID, &a.ProcessID, &a.AssignedTo, &a.Status,
		&acknowledgedAt, &startedAt, &organizationID, &organizationVersion,
		&dispatchStatus, &executionID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Assignment{}, ErrAssignmentNotFound
	}
	if err != nil {
		return Assignment{}, fmt.Errorf("lock AI assignment for automatic start: %w", err)
	}
	if a.AssignedTo != participantID {
		return Assignment{}, fmt.Errorf("assignment does not belong to the discovered AI participant")
	}
	if organizationID != org.ID || organizationVersion != org.Version {
		return Assignment{}, fmt.Errorf("assignment Organization Graph pin does not match the discovered snapshot")
	}
	if !isActiveAIAssignee(org, participantID, "assignment."+a.ID) {
		return Assignment{}, fmt.Errorf("participant %q is not an active AI assignee for assignment %q", participantID, a.ID)
	}
	if a.Status != "assigned" && a.Status != "accepted" {
		return Assignment{}, fmt.Errorf("only an active AI assignment may be started (status=%s)", a.Status)
	}
	if startedAt.Valid {
		if err = tx.Commit(); err != nil {
			return Assignment{}, err
		}
		return s.GetAssignment(ctx, a.ID)
	}
	if !assignmentDispatchCanStart(dispatchStatus) {
		return Assignment{}, fmt.Errorf("AI assignment dispatch is %s; it cannot be automatically started", dispatchStatus)
	}
	authorizationAttributes := map[string]any{
		"assignment_id": a.ID, "process_id": a.ProcessID, "assignee_id": participantID,
		"assigned_to": participantID, "participant_id": participantID, "status": a.Status,
	}
	if !acknowledgedAt.Valid {
		if _, _, _, _, err = s.loadAuthorizedProcessTx(ctx, tx, a.ProcessID, participantID, "assignment.acknowledge", "assignment."+a.ID, authorizationAttributes); err != nil {
			return Assignment{}, fmt.Errorf("authorize automatic assignment acknowledgement through Registry: %w", err)
		}
	}
	if _, _, _, _, err = s.loadAuthorizedProcessTx(ctx, tx, a.ProcessID, participantID, "assignment.start", "assignment."+a.ID, authorizationAttributes); err != nil {
		return Assignment{}, fmt.Errorf("authorize automatic assignment start through Registry: %w", err)
	}

	if !acknowledgedAt.Valid {
		if _, err = tx.ExecContext(ctx, `
			UPDATE public.governance_assignments
			SET acknowledged_at=now(),acknowledged_by=$2,updated_at=now()
			WHERE id=$1::uuid`, a.ID, participantID); err != nil {
			return Assignment{}, err
		}
		if err = s.assignmentEventTx(ctx, tx, a.ID, "assignment_acknowledged", participantID, map[string]any{
			"source": "governance_dispatch", "automatic": true,
		}); err != nil {
			return Assignment{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, `
		UPDATE public.governance_assignments
		SET started_at=now(),started_by=$2,updated_at=now()
		WHERE id=$1::uuid AND started_at IS NULL`, a.ID, participantID); err != nil {
		return Assignment{}, err
	}
	if _, err = tx.ExecContext(ctx, `
		UPDATE public.governance_assignment_dispatch
		SET status='pending',available_at=now(),locked_until=NULL,last_error=NULL,updated_at=now()
		WHERE assignment_id=$1::uuid AND status IN ('pending','awaiting_user','awaiting_rework')`, a.ID); err != nil {
		return Assignment{}, err
	}
	if err = s.assignmentEventTx(ctx, tx, a.ID, "assignment_started", participantID, map[string]any{
		"participant_id": participantID,
		"execution_id":   executionID,
		"source":         "governance_dispatch",
		"automatic":      true,
	}); err != nil {
		return Assignment{}, err
	}
	if err = tx.Commit(); err != nil {
		return Assignment{}, err
	}
	return s.GetAssignment(ctx, a.ID)
}

// AcknowledgeAssignment records that the assigned participant has seen the assignment.
// It deliberately does not change the assignment status.
func (s *GraphStore) AcknowledgeAssignment(ctx context.Context, assignmentID, actorID, participantID string) (Assignment, error) {
	if actorID == "" {
		return Assignment{}, fmt.Errorf("server-resolved actor is required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Assignment{}, err
	}
	defer tx.Rollback()
	var a Assignment
	var acknowledgedAt sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT id::text,directive_id::text,process_id::text,title,instructions,assigned_to,status,created_by,created_at,updated_at,acknowledged_at,COALESCE(acknowledged_by,'') FROM public.governance_assignments WHERE id=$1::uuid FOR UPDATE`, assignmentID).Scan(&a.ID, &a.DirectiveID, &a.ProcessID, &a.Title, &a.Instructions, &a.AssignedTo, &a.Status, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt, &acknowledgedAt, &a.AcknowledgedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return Assignment{}, ErrAssignmentNotFound
	}
	if err != nil {
		return Assignment{}, err
	}
	if strings.TrimSpace(participantID) == "" || participantID != a.AssignedTo {
		return Assignment{}, fmt.Errorf("assignment does not belong to the authenticated participant")
	}
	if a.Status != "assigned" && a.Status != "accepted" {
		return Assignment{}, fmt.Errorf("only an active assignment may be acknowledged")
	}
	_, _, _, _, err = s.loadAuthorizedProcessTx(ctx, tx, a.ProcessID, actorID, "assignment.acknowledge", "assignment."+a.ID, map[string]any{"assignment_id": a.ID, "process_id": a.ProcessID, "assigned_to": a.AssignedTo, "status": a.Status, "participant_id": participantID})
	if err != nil {
		return Assignment{}, err
	}
	if !acknowledgedAt.Valid {
		_, err = tx.ExecContext(ctx, `UPDATE public.governance_assignments SET acknowledged_at=now(),acknowledged_by=$2,updated_at=now() WHERE id=$1::uuid`, a.ID, actorID)
		if err != nil {
			return Assignment{}, err
		}
		if err = s.assignmentEventTx(ctx, tx, a.ID, "assignment_acknowledged", actorID, map[string]any{"status_unchanged": true}); err != nil {
			return Assignment{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Assignment{}, err
	}
	return s.GetAssignment(ctx, a.ID)
}

// assignmentDispatchCanStart identifies queue states that may be released by
// the assigned participant. A newly created assignment is enqueued as pending;
// returned/restarted assignments use the explicit awaiting_* gates.
func assignmentDispatchCanStart(status string) bool {
	return status == "pending" || status == "awaiting_user" || status == "awaiting_rework"
}

// StartAssignment is the explicit user action that releases a queued assignment
// to Governance Dispatch. Actor and participant identities are intentionally
// separate: the trusted AI actor and the assigned participant identity are distinct;
// learner-originated operations resolve both to sissy.
func (s *GraphStore) StartAssignment(ctx context.Context, assignmentID, actorID, participantID string) (Assignment, error) {
	if strings.TrimSpace(actorID) == "" || strings.TrimSpace(participantID) == "" {
		return Assignment{}, fmt.Errorf("server-resolved actor and participant are required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Assignment{}, err
	}
	defer tx.Rollback()
	var a Assignment
	var acknowledgedAt, startedAt sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT id::text,process_id::text,assigned_to,status,acknowledged_at,started_at
		FROM public.governance_assignments WHERE id=$1::uuid FOR UPDATE`, assignmentID).Scan(&a.ID, &a.ProcessID, &a.AssignedTo, &a.Status, &acknowledgedAt, &startedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Assignment{}, ErrAssignmentNotFound
	}
	if err != nil {
		return Assignment{}, err
	}
	if a.AssignedTo != participantID {
		return Assignment{}, fmt.Errorf("assignment does not belong to the authenticated participant")
	}
	if a.Status != "assigned" && a.Status != "accepted" {
		return Assignment{}, fmt.Errorf("assignment cannot be started while status is %s", a.Status)
	}
	if !acknowledgedAt.Valid {
		return Assignment{}, fmt.Errorf("acknowledge the assignment before starting it")
	}
	_, _, _, _, err = s.loadAuthorizedProcessTx(ctx, tx, a.ProcessID, actorID, "assignment.start", "assignment."+a.ID, map[string]any{"assignment_id": a.ID, "participant_id": participantID, "status": a.Status})
	if err != nil {
		return Assignment{}, err
	}
	var dispatchStatus string
	var executionID string
	if err = tx.QueryRowContext(ctx, `SELECT status,execution_id::text FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid FOR UPDATE`, a.ID).Scan(&dispatchStatus, &executionID); err != nil {
		return Assignment{}, fmt.Errorf("read assignment dispatch gate: %w", err)
	}
	if startedAt.Valid {
		if err = tx.Commit(); err != nil {
			return Assignment{}, err
		}
		return s.GetAssignment(ctx, a.ID)
	}
	if !assignmentDispatchCanStart(dispatchStatus) {
		return Assignment{}, fmt.Errorf("assignment dispatch is %s; it cannot be started from this state", dispatchStatus)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE public.governance_assignments SET started_at=now(),started_by=$2,updated_at=now() WHERE id=$1::uuid`, a.ID, actorID); err != nil {
		return Assignment{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch SET status='pending',available_at=now(),locked_until=NULL,last_error=NULL,updated_at=now() WHERE assignment_id=$1::uuid AND status IN ('pending','awaiting_user','awaiting_rework')`, a.ID); err != nil {
		return Assignment{}, err
	}
	if err = s.assignmentEventTx(ctx, tx, a.ID, "assignment_started", actorID, map[string]any{"participant_id": participantID, "execution_id": executionID}); err != nil {
		return Assignment{}, err
	}
	if err = tx.Commit(); err != nil {
		return Assignment{}, err
	}
	return s.GetAssignment(ctx, a.ID)
}

// RetryFailedAssignmentExecution is an explicit Owner action. It creates a new
// execution_id only for a terminally failed cycle; the assigned participant
// must acknowledge and start the new cycle separately.
func (s *GraphStore) RetryFailedAssignmentExecution(ctx context.Context, assignmentID, actorID string) (Assignment, error) {
	if strings.TrimSpace(actorID) == "" {
		return Assignment{}, fmt.Errorf("server-resolved actor is required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Assignment{}, err
	}
	defer tx.Rollback()

	var a Assignment
	err = tx.QueryRowContext(ctx, `SELECT id::text,process_id::text,status,assigned_to
		FROM public.governance_assignments WHERE id=$1::uuid FOR UPDATE`, assignmentID).
		Scan(&a.ID, &a.ProcessID, &a.Status, &a.AssignedTo)
	if errors.Is(err, sql.ErrNoRows) {
		return Assignment{}, ErrAssignmentNotFound
	}
	if err != nil {
		return Assignment{}, err
	}
	if a.Status != "assigned" && a.Status != "accepted" {
		return Assignment{}, fmt.Errorf("only an active assignment can be retried (status=%s)", a.Status)
	}

	var dispatchStatus string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM public.governance_assignment_dispatch
		WHERE assignment_id=$1::uuid FOR UPDATE`, a.ID).Scan(&dispatchStatus); err != nil {
		return Assignment{}, fmt.Errorf("read assignment dispatch state: %w", err)
	}
	if dispatchStatus != "failed" {
		return Assignment{}, fmt.Errorf("assignment execution can be retried only from failed state (dispatch_status=%s)", dispatchStatus)
	}

	process, _, _, _, err := s.loadAuthorizedProcessTx(ctx, tx, a.ProcessID, actorID,
		"assignment.retry_execution", "assignment."+a.ID,
		map[string]any{"assignment_id": a.ID, "process_id": a.ProcessID, "assigned_to": a.AssignedTo, "dispatch_status": dispatchStatus})
	if err != nil {
		return Assignment{}, err
	}
	if err = validateFailedAssignmentRetry(a.Status, dispatchStatus, process.Status, process.CurrentNode); err != nil {
		return Assignment{}, err
	}
	if err = restartAssignmentDispatchCycleTx(ctx, tx, a.ID, "retry_execution", actorID); err != nil {
		return Assignment{}, err
	}
	if err = tx.Commit(); err != nil {
		return Assignment{}, err
	}
	return s.GetAssignment(ctx, a.ID)
}

// RetryFailedAssignmentReview is an explicit Owner action. It retries only the
// review handoff for an already-submitted result and never creates a new execution.
func (s *GraphStore) RetryFailedAssignmentReview(ctx context.Context, assignmentID, actorID string) (Assignment, error) {
	if strings.TrimSpace(actorID) == "" {
		return Assignment{}, fmt.Errorf("server-resolved actor is required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Assignment{}, err
	}
	defer tx.Rollback()
	var a Assignment
	err = tx.QueryRowContext(ctx, `SELECT id::text,process_id::text,status,assigned_to
		FROM public.governance_assignments WHERE id=$1::uuid FOR UPDATE`, assignmentID).
		Scan(&a.ID, &a.ProcessID, &a.Status, &a.AssignedTo)
	if errors.Is(err, sql.ErrNoRows) {
		return Assignment{}, ErrAssignmentNotFound
	}
	if err != nil {
		return Assignment{}, err
	}
	if a.Status != "result_submitted" {
		return Assignment{}, fmt.Errorf("only a submitted result can be returned to Owner review (assignment_status=%s)", a.Status)
	}
	var dispatchStatus string
	var executionID string
	var previousAttempts int
	err = tx.QueryRowContext(ctx, `SELECT status,execution_id::text,review_attempts
		FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid FOR UPDATE`, a.ID).
		Scan(&dispatchStatus, &executionID, &previousAttempts)
	if err != nil {
		return Assignment{}, fmt.Errorf("read assignment review state: %w", err)
	}
	if dispatchStatus != "review_failed" {
		return Assignment{}, fmt.Errorf("Owner review can be retried only from review_failed (dispatch_status=%s)", dispatchStatus)
	}
	if _, _, _, _, err = s.loadAuthorizedProcessTx(ctx, tx, a.ProcessID, actorID,
		"assignment.retry_review", "assignment."+a.ID,
		map[string]any{"assignment_id": a.ID, "process_id": a.ProcessID, "dispatch_status": dispatchStatus, "execution_id": executionID}); err != nil {
		return Assignment{}, err
	}
	if err = restartFailedAssignmentReviewTx(ctx, tx, a.ID, executionID, actorID, previousAttempts); err != nil {
		return Assignment{}, err
	}
	if err = tx.Commit(); err != nil {
		return Assignment{}, err
	}
	return s.GetAssignment(ctx, a.ID)
}

func restartFailedAssignmentReviewTx(ctx context.Context, tx *sql.Tx, assignmentID, executionID, actorID string, previousAttempts int) error {
	result, err := tx.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET status='awaiting_review',review_attempts=0,available_at=now(),locked_until=NULL,last_error=NULL,updated_at=now()
		WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND status='review_failed'`, assignmentID, executionID)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if updated != 1 {
		return fmt.Errorf("review retry state changed concurrently; expected one review_failed dispatch row, updated %d", updated)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
		VALUES($1::uuid,$2::uuid,'dispatch_review_restarted',$3::jsonb)`, assignmentID, executionID,
		mustJSON(map[string]any{"actor_id": actorID, "previous_review_attempts": previousAttempts, "execution_id_unchanged": true}))
	return err
}

// AssignmentAction is a closed state transition. Actor identity must come from the server.
func (s *GraphStore) AssignmentAction(ctx context.Context, assignmentID, actorID, action string, payload map[string]any) (Assignment, error) {
	if actorID == "" {
		return Assignment{}, fmt.Errorf("server-resolved actor is required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Assignment{}, err
	}
	defer tx.Rollback()
	var a Assignment
	var result, executionRaw sql.NullString
	var acknowledgedAt, startedAt, acceptedAt, submittedAt, completedAt sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT id::text,directive_id::text,process_id::text,title,instructions,assigned_to,status,result::text,COALESCE(review_comment,''),created_by,created_at,updated_at,acknowledged_at,started_at,COALESCE(acknowledged_by,''),accepted_at,submitted_at,completed_at,execution_spec::text FROM public.governance_assignments WHERE id=$1::uuid FOR UPDATE`, assignmentID).Scan(&a.ID, &a.DirectiveID, &a.ProcessID, &a.Title, &a.Instructions, &a.AssignedTo, &a.Status, &result, &a.ReviewComment, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt, &acknowledgedAt, &startedAt, &a.AcknowledgedBy, &acceptedAt, &submittedAt, &completedAt, &executionRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return Assignment{}, ErrAssignmentNotFound
	}
	if err != nil {
		return Assignment{}, err
	}
	if result.Valid {
		a.Result = json.RawMessage(result.String)
	}
	if executionRaw.Valid && executionRaw.String != "null" && executionRaw.String != "{}" {
		var spec ExecutionSpec
		if err := json.Unmarshal([]byte(executionRaw.String), &spec); err != nil {
			return Assignment{}, err
		}
		a.Execution = &spec
	}
	var dispatchExecutionID sql.NullString
	var dispatchStatus string
	if action == "submit" {
		if err := tx.QueryRowContext(ctx, `SELECT status,execution_id::text FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid FOR UPDATE`, a.ID).Scan(&dispatchStatus, &dispatchExecutionID); err != nil {
			return Assignment{}, fmt.Errorf("read active assignment execution: %w", err)
		}
		if err := validateAssignmentSubmitExecution(startedAt, dispatchStatus, dispatchExecutionID, payload); err != nil {
			return Assignment{}, err
		}
	}
	if acknowledgedAt.Valid {
		t := acknowledgedAt.Time
		a.AcknowledgedAt = &t
	}
	if acceptedAt.Valid {
		t := acceptedAt.Time
		a.AcceptedAt = &t
	}
	if submittedAt.Valid {
		t := submittedAt.Time
		a.SubmittedAt = &t
	}
	if completedAt.Valid {
		t := completedAt.Time
		a.CompletedAt = &t
	}
	command, event, err := resolveAssignmentAction(action, a, actorID, payload)
	if err != nil {
		return Assignment{}, err
	}
	attrs := map[string]any{"assignment_id": a.ID, "process_id": a.ProcessID, "assigned_to": a.AssignedTo, "created_by": a.CreatedBy, "status": a.Status}
	process, _, _, _, authErr := s.loadAuthorizedProcessTx(ctx, tx, a.ProcessID, actorID, command, "assignment."+a.ID, attrs)
	if authErr != nil {
		return Assignment{}, authErr
	}
	workflowDoc, graphErr := loadGraphTx(ctx, tx, GraphWorkflow, process.GraphID, process.GraphVersion, true, s)
	if graphErr != nil {
		return Assignment{}, graphErr
	}
	var workflow WorkflowGraph
	if graphErr = json.Unmarshal(workflowDoc.Definition, &workflow); graphErr != nil {
		return Assignment{}, graphErr
	}
	currentNode := a.Status
	if currentNode == "accepted" {
		currentNode = "assigned"
	} // legacy rows only
	transitionContext := map[string]any{"assignment_id": a.ID, "process_id": a.ProcessID, "action": action}
	if action == "approve" || action == "return" {
		transitionContext["review_action"] = action
	}
	transition, graphErr := NewWorkflowRuntime(s.Commands).Resolve(workflow, currentNode, command, transitionContext)
	if graphErr != nil {
		return Assignment{}, fmt.Errorf("assignment transition rejected by pinned Workflow Graph: %w", graphErr)
	}
	next := transition.To
	var resultJSON any
	var comment string
	if payload != nil {
		if v, ok := payload["result"]; ok {
			resultJSON = v
		}
		if v, ok := payload["comment"].(string); ok {
			comment = v
		}
	}
	if action == "submit" {
		raw, e := json.Marshal(resultJSON)
		if e != nil {
			return Assignment{}, e
		}
		if resultJSON == nil {
			raw, e = json.Marshal(payload)
			if e != nil {
				return Assignment{}, e
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE public.governance_assignments SET status=$2,result=$3::jsonb,submitted_at=now(),updated_at=now() WHERE id=$1::uuid`, a.ID, next, string(raw))
	} else if action == "approve" || action == "return" {
		_, err = tx.ExecContext(ctx, `UPDATE public.governance_assignments
			SET status=$2,
			    result=CASE WHEN $2='assigned' THEN NULL ELSE result END,
			    submitted_at=CASE WHEN $2='assigned' THEN NULL ELSE submitted_at END,
			    review_comment=$3,
			    completed_at=CASE WHEN $2='completed' THEN now() ELSE NULL END,
			    updated_at=now()
			WHERE id=$1::uuid`, a.ID, next, comment)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE public.governance_assignments SET status=$2,review_comment=NULLIF($3,''),updated_at=now() WHERE id=$1::uuid`, a.ID, next, comment)
	}
	if err != nil {
		return Assignment{}, err
	}
	if err = s.assignmentEventTx(ctx, tx, a.ID, event, actorID, payload); err != nil {
		return Assignment{}, err
	}
	if action == "submit" {
		commands := []string{}
		switch process.CurrentNode {
		case "assignment":
			commands = append(commands, "workflow.advance")
		case "execution":
		default:
			return Assignment{}, fmt.Errorf("assignment result can only be submitted while the parent Governance Process is at assignment or execution (current=%q)", process.CurrentNode)
		}
		if process.GraphVersion >= 3 {
			// Workflow v3 models result review as a real parent-process stage.
			// Keep both transitions in the same transaction as assignment and
			// dispatch updates so the state machines cannot drift apart.
			commands = append(commands, "assignment.submit_result")
		}
		if len(commands) > 0 {
			if _, err = advancePinnedProcessTx(ctx, tx, process.ID, actorID, workflow, s.Commands,
				commands, map[string]any{"source": "assignment_submission", "assignment_id": a.ID}); err != nil {
				return Assignment{}, fmt.Errorf("advance Governance Process after assignment submission: %w", err)
			}
		}
	}
	if action == "return" && process.GraphVersion >= 3 {
		if process.CurrentNode != "report" {
			return Assignment{}, fmt.Errorf("assignment result can only be returned while the parent Governance Process is at report (current=%q)", process.CurrentNode)
		}
		if _, err = advancePinnedProcessTx(ctx, tx, process.ID, actorID, workflow, s.Commands,
			[]string{"assignment.review_result"}, map[string]any{"source": "assignment_review", "assignment_id": a.ID, "review_action": "return"}); err != nil {
			return Assignment{}, fmt.Errorf("return Governance Process to execution after assignment review: %w", err)
		}
	}
	if action == "approve" {
		commands := []string{"assignment.submit_result", "workflow.advance", "process.complete"}
		if process.GraphVersion >= 3 {
			if process.CurrentNode != "report" {
				return Assignment{}, fmt.Errorf("assignment result can only be approved while the parent Governance Process is at report (current=%q)", process.CurrentNode)
			}
			commands = []string{"workflow.advance", "process.complete"}
		}
		if _, err = advancePinnedProcessTx(ctx, tx, process.ID, actorID, workflow, s.Commands,
			commands, map[string]any{"source": "assignment_review", "assignment_id": a.ID, "review_action": "approve"}); err != nil {
			return Assignment{}, fmt.Errorf("complete Governance Process after assignment approval: %w", err)
		}
	}
	dispatchStatus = ""
	switch action {
	case "block", "clarification":
		dispatchStatus = "waiting_resolution"
	case "resolve_blocker", "resolve_clarification", "return":
		dispatchStatus = "pending"
	case "submit":
		dispatchStatus = "awaiting_review"
	case "approve":
		dispatchStatus = "completed"
	}
	if dispatchStatus != "" {
		if dispatchStatus == "pending" {
			if err = restartAssignmentDispatchCycleTx(ctx, tx, a.ID, action, actorID); err != nil {
				return Assignment{}, err
			}
		} else if action == "submit" && dispatchExecutionID.Valid {
			result, updateErr := tx.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
				SET status=$2,locked_until=NULL,last_error=NULL,updated_at=now()
				WHERE assignment_id=$1::uuid AND execution_id=$3::uuid`, a.ID, dispatchStatus, dispatchExecutionID.String)
			if updateErr != nil {
				return Assignment{}, updateErr
			}
			updated, rowsErr := result.RowsAffected()
			if rowsErr != nil {
				return Assignment{}, rowsErr
			}
			if updated == 0 {
				return Assignment{}, fmt.Errorf("assignment execution changed before result submission")
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
				SELECT $1::uuid,$2::uuid,'dispatch_awaiting_review',$3::jsonb
				WHERE NOT EXISTS (SELECT 1 FROM public.governance_assignment_dispatch_events WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND event_type='dispatch_awaiting_review')`, a.ID, dispatchExecutionID.String, mustJSON(map[string]any{"source": "assignment_result_submitted"})); err != nil {
				return Assignment{}, err
			}
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch SET status=$2,available_at=CASE WHEN $2='pending' THEN now() ELSE available_at END,locked_until=NULL,last_error=NULL,updated_at=now() WHERE assignment_id=$1::uuid`, a.ID, dispatchStatus)
			if err != nil {
				return Assignment{}, err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return Assignment{}, err
	}
	return s.GetAssignment(ctx, a.ID)
}

func validateAssignmentSubmitExecution(startedAt sql.NullTime, dispatchStatus string, dispatchExecutionID sql.NullString, payload map[string]any) error {
	if !startedAt.Valid {
		return fmt.Errorf("assignment must be explicitly started before submitting a result")
	}
	if !dispatchExecutionID.Valid || strings.TrimSpace(dispatchExecutionID.String) == "" {
		return fmt.Errorf("assignment has no active dispatch execution")
	}
	executionID, ok := payload["execution_id"].(string)
	if !ok || strings.TrimSpace(executionID) == "" {
		return fmt.Errorf("execution_id is required when submitting an assignment result")
	}
	if dispatchExecutionID.String != executionID {
		return fmt.Errorf("stale assignment execution_id %q; active execution is %q", executionID, dispatchExecutionID.String)
	}
	if dispatchStatus != "processing" && dispatchStatus != "execution_started" {
		return fmt.Errorf("assignment execution is not active (dispatch_status=%q)", dispatchStatus)
	}
	return nil
}

// CreateAssignmentScheduleSlot adds a calendar slot without mutating assignment identity.
func (s *GraphStore) CreateAssignmentScheduleSlot(ctx context.Context, assignmentID, participantID, actorID string, startsAt time.Time, durationMinutes int, mode string) (AssignmentScheduleSlot, error) {
	if s == nil || s.DB == nil {
		return AssignmentScheduleSlot{}, fmt.Errorf("governance database is not configured")
	}
	if strings.TrimSpace(participantID) == "" || strings.TrimSpace(actorID) == "" {
		return AssignmentScheduleSlot{}, fmt.Errorf("participant and actor are required")
	}
	if durationMinutes < 1 || durationMinutes > 1440 {
		return AssignmentScheduleSlot{}, fmt.Errorf("duration_minutes must be between 1 and 1440")
	}
	if startsAt.IsZero() {
		return AssignmentScheduleSlot{}, fmt.Errorf("starts_at is required")
	}
	if mode != "fixed" && mode != "recommended" {
		return AssignmentScheduleSlot{}, fmt.Errorf("schedule_mode must be fixed or recommended")
	}
	var authorizedProcessID string
	if err := s.DB.QueryRowContext(ctx, `SELECT process_id::text FROM public.governance_assignments WHERE id=$1::uuid`, assignmentID).Scan(&authorizedProcessID); errors.Is(err, sql.ErrNoRows) {
		return AssignmentScheduleSlot{}, ErrAssignmentNotFound
	} else if err != nil {
		return AssignmentScheduleSlot{}, err
	}
	process, err := s.GetProcess(ctx, authorizedProcessID)
	if err != nil {
		return AssignmentScheduleSlot{}, fmt.Errorf("load pinned process for assignment schedule authorization: %w", err)
	}
	if process.OrganizationGraphID == "" || process.PolicyGraphID == "" || process.OrganizationVersion < 1 || process.PolicyVersion < 1 {
		return AssignmentScheduleSlot{}, fmt.Errorf("assignment schedule requires a process with pinned Organization and Policy graphs")
	}
	attrs := map[string]any{
		"process_id": process.ID, "assignment_id": assignmentID, "participant_id": participantID,
		"starts_at": startsAt.UTC().Format(time.RFC3339Nano), "duration_minutes": durationMinutes, "schedule_mode": mode,
	}
	request := GovernanceRegistryAuthorizationRequest{
		ActorID: actorID, Process: process, Operation: "assignment.schedule.create",
		Resource: "assignment." + assignmentID, TargetID: participantID,
		LegacyOutcome: GovernanceAuthorizationNotComparable, LegacyGate: "no_legacy_schedule_authorizer",
		Attributes: attrs,
	}
	if err := s.enforceRegistryRequest(ctx, request); err != nil {
		return AssignmentScheduleSlot{}, err
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return AssignmentScheduleSlot{}, err
	}
	defer tx.Rollback()
	var assignedTo, status, currentProcessID string
	if err = tx.QueryRowContext(ctx, `SELECT assigned_to,status,process_id::text FROM public.governance_assignments WHERE id=$1::uuid FOR UPDATE`, assignmentID).Scan(&assignedTo, &status, &currentProcessID); errors.Is(err, sql.ErrNoRows) {
		return AssignmentScheduleSlot{}, ErrAssignmentNotFound
	} else if err != nil {
		return AssignmentScheduleSlot{}, err
	}
	if currentProcessID != authorizedProcessID {
		return AssignmentScheduleSlot{}, fmt.Errorf("assignment process changed during schedule authorization; retry")
	}
	var lockedProcess Process
	err = tx.QueryRowContext(ctx, `SELECT id::text,graph_type,graph_id,graph_version,COALESCE(organization_graph_id,''),COALESCE(organization_version,0),COALESCE(policy_graph_id,''),COALESCE(policy_version,0),current_node,status,created_by,created_at,updated_at FROM public.governance_process_instances WHERE id=$1::uuid FOR SHARE`, authorizedProcessID).Scan(
		&lockedProcess.ID, &lockedProcess.GraphType, &lockedProcess.GraphID, &lockedProcess.GraphVersion,
		&lockedProcess.OrganizationGraphID, &lockedProcess.OrganizationVersion, &lockedProcess.PolicyGraphID, &lockedProcess.PolicyVersion,
		&lockedProcess.CurrentNode, &lockedProcess.Status, &lockedProcess.CreatedBy, &lockedProcess.CreatedAt, &lockedProcess.UpdatedAt,
	)
	if err != nil {
		return AssignmentScheduleSlot{}, fmt.Errorf("recheck pinned process under schedule transaction: %w", err)
	}
	if lockedProcess.ID != process.ID || lockedProcess.GraphType != process.GraphType ||
		lockedProcess.GraphID != process.GraphID || lockedProcess.GraphVersion != process.GraphVersion ||
		lockedProcess.OrganizationGraphID != process.OrganizationGraphID || lockedProcess.OrganizationVersion != process.OrganizationVersion ||
		lockedProcess.PolicyGraphID != process.PolicyGraphID || lockedProcess.PolicyVersion != process.PolicyVersion ||
		lockedProcess.CurrentNode != process.CurrentNode || lockedProcess.Status != process.Status ||
		!lockedProcess.UpdatedAt.Equal(process.UpdatedAt) {
		return AssignmentScheduleSlot{}, fmt.Errorf("process state or authority pins changed after schedule authorization; retry")
	}
	if assignedTo != participantID {
		return AssignmentScheduleSlot{}, fmt.Errorf("assignment does not belong to this participant")
	}
	if status == "completed" || status == "cancelled" {
		return AssignmentScheduleSlot{}, fmt.Errorf("closed assignment cannot be scheduled")
	}
	var slot AssignmentScheduleSlot
	err = tx.QueryRowContext(ctx, `INSERT INTO public.governance_assignment_schedule_slots(assignment_id,starts_at,duration_minutes,schedule_mode,created_by) VALUES($1::uuid,$2,$3,$4,$5) RETURNING id::text,assignment_id::text,starts_at,duration_minutes,schedule_mode`, assignmentID, startsAt, durationMinutes, mode, actorID).Scan(&slot.ID, &slot.AssignmentID, &slot.StartsAt, &slot.DurationMinutes, &slot.ScheduleMode)
	if err != nil {
		return AssignmentScheduleSlot{}, err
	}
	payload, _ := json.Marshal(map[string]any{"starts_at": startsAt, "duration_minutes": durationMinutes, "schedule_mode": mode})
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_schedule_events(assignment_id,slot_id,event_type,actor_id,payload) VALUES($1::uuid,$2::uuid,'slot_created',$3,$4::jsonb)`, assignmentID, slot.ID, actorID, string(payload)); err != nil {
		return AssignmentScheduleSlot{}, err
	}
	if err = tx.Commit(); err != nil {
		return AssignmentScheduleSlot{}, err
	}
	return slot, nil
}

// AuthorizeAssignmentDispatchRead authorizes access to one assignment's
// Dispatch status using the immutable Governance graph versions pinned to the
// assignment's parent process. It deliberately does not require the process to
// remain running: the status of a completed or otherwise terminal assignment
// remains readable under the same pinned authority.
func (s *GraphStore) AuthorizeAssignmentDispatchRead(ctx context.Context, assignmentID, actorID string) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("governance database is not configured")
	}
	if strings.TrimSpace(actorID) == "" {
		return fmt.Errorf("server-resolved Governance actor is required")
	}

	var processID, assignedTo string
	var process Process
	err := s.DB.QueryRowContext(ctx, `
		SELECT a.process_id::text,a.assigned_to,
		       p.graph_type,p.graph_id,p.graph_version,
		       COALESCE(p.organization_graph_id,''),COALESCE(p.organization_version,0),
		       COALESCE(p.policy_graph_id,''),COALESCE(p.policy_version,0)
		FROM public.governance_assignments a
		JOIN public.governance_process_instances p ON p.id=a.process_id
		WHERE a.id=$1::uuid`, assignmentID).Scan(
		&processID, &assignedTo, &process.GraphType, &process.GraphID, &process.GraphVersion,
		&process.OrganizationGraphID, &process.OrganizationVersion,
		&process.PolicyGraphID, &process.PolicyVersion,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAssignmentNotFound
	}
	if err != nil {
		return fmt.Errorf("load assignment and pinned Governance authority for Dispatch read: %w", err)
	}
	if process.GraphType != GraphWorkflow ||
		strings.TrimSpace(process.GraphID) == "" || process.GraphVersion < 1 ||
		strings.TrimSpace(process.OrganizationGraphID) == "" || process.OrganizationVersion < 1 ||
		strings.TrimSpace(process.PolicyGraphID) == "" || process.PolicyVersion < 1 {
		return fmt.Errorf("assignment parent process has incomplete pinned Governance authority")
	}
	process.ID = processID

	request := GovernanceRegistryAuthorizationRequest{
		ActorID:       actorID,
		Process:       process,
		Operation:     "assignment.read",
		Resource:      "assignment." + assignmentID,
		TargetID:      assignedTo,
		LegacyOutcome: GovernanceAuthorizationNotComparable,
		LegacyGate:    "dispatch_status_read_has_no_legacy_registry_equivalent",
		Attributes: map[string]any{
			"assignment_id":  assignmentID,
			"process_id":     processID,
			"assigned_to":    assignedTo,
			"participant_id": assignedTo,
			"read_scope":     "dispatch_status",
		},
	}
	if err := s.enforceRegistryRequest(ctx, request); err != nil {
		return fmt.Errorf("authorize Dispatch status read through Registry: %w", err)
	}
	return nil
}

// ListAssignmentsForParticipant returns only assignments addressed to the server-resolved participant.
func (s *GraphStore) ListAssignmentsForParticipant(ctx context.Context, participantID string, selection GraphSelection) ([]Assignment, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("governance database is not configured")
	}
	if strings.TrimSpace(participantID) == "" {
		return nil, fmt.Errorf("participant id is required")
	}
	if err := selection.Validate(); err != nil {
		return nil, fmt.Errorf("assignment list requires the active Governance graph selection: %w", err)
	}
	request := GovernanceRegistryAuthorizationRequest{
		ActorID: participantID,
		Process: Process{GraphType: GraphWorkflow, GraphID: selection.Workflow.GraphID, GraphVersion: selection.Workflow.Version,
			OrganizationGraphID: selection.Organization.GraphID, OrganizationVersion: selection.Organization.Version,
			PolicyGraphID: selection.Policy.GraphID, PolicyVersion: selection.Policy.Version},
		Operation: "assignment.read", Resource: "assignment.*", TargetID: participantID,
		LegacyOutcome: GovernanceAuthorizationNotComparable, LegacyGate: "legacy_assignment_list_filter_retired",
		Attributes: map[string]any{"participant_id": participantID, "read_scope": "assigned_to"},
	}
	if err := s.enforceRegistryRequest(ctx, request); err != nil {
		return nil, fmt.Errorf("authorize assignment list through Registry: %w", err)
	}
	rows, err := s.DB.QueryContext(ctx, `
 SELECT a.id::text,a.directive_id::text,a.process_id::text,a.title,a.instructions,a.assigned_to,a.status,
        a.result::text,COALESCE(a.review_comment,''),a.created_by,a.created_at,a.updated_at,
        a.acknowledged_at,COALESCE(a.acknowledged_by,''),a.accepted_at,a.submitted_at,a.completed_at,
        a.execution_spec::text,a.deadline_at,a.estimated_duration_minutes,
        a.started_at,COALESCE(a.started_by,''),COALESCE(d.status,''),COALESCE(d.execution_id::text,'')
 FROM public.governance_assignments a
 LEFT JOIN public.governance_assignment_dispatch d ON d.assignment_id=a.id
 WHERE a.assigned_to=$1
 ORDER BY CASE WHEN a.status IN ('completed','cancelled') THEN 1 ELSE 0 END,
          a.deadline_at NULLS LAST,a.created_at DESC`, participantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Assignment, 0)
	for rows.Next() {
		var a Assignment
		var result, executionRaw sql.NullString
		var ack, accepted, submitted, completed, deadline, started sql.NullTime
		var duration sql.NullInt64
		if err := rows.Scan(&a.ID, &a.DirectiveID, &a.ProcessID, &a.Title, &a.Instructions, &a.AssignedTo, &a.Status,
			&result, &a.ReviewComment, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt, &ack, &a.AcknowledgedBy, &accepted, &submitted, &completed,
			&executionRaw, &deadline, &duration, &started, &a.StartedBy, &a.DispatchStatus, &a.ExecutionID); err != nil {
			return nil, err
		}
		if result.Valid {
			a.Result = json.RawMessage(result.String)
		}
		if executionRaw.Valid && executionRaw.String != "null" && executionRaw.String != "{}" {
			var spec ExecutionSpec
			if err := json.Unmarshal([]byte(executionRaw.String), &spec); err != nil {
				return nil, err
			}
			a.Execution = &spec
		}
		if ack.Valid {
			t := ack.Time
			a.AcknowledgedAt = &t
		}
		if started.Valid {
			t := started.Time
			a.StartedAt = &t
		}
		if accepted.Valid {
			t := accepted.Time
			a.AcceptedAt = &t
		}
		if submitted.Valid {
			t := submitted.Time
			a.SubmittedAt = &t
		}
		if completed.Valid {
			t := completed.Time
			a.CompletedAt = &t
		}
		if deadline.Valid {
			t := deadline.Time
			a.DeadlineAt = &t
		}
		if duration.Valid {
			v := int(duration.Int64)
			a.EstimatedDurationMinutes = &v
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		slots, err := s.DB.QueryContext(ctx, `SELECT id::text,assignment_id::text,starts_at,duration_minutes,schedule_mode FROM public.governance_assignment_schedule_slots WHERE assignment_id=$1::uuid ORDER BY starts_at`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for slots.Next() {
			var slot AssignmentScheduleSlot
			if err := slots.Scan(&slot.ID, &slot.AssignmentID, &slot.StartsAt, &slot.DurationMinutes, &slot.ScheduleMode); err != nil {
				slots.Close()
				return nil, err
			}
			out[i].ScheduleSlots = append(out[i].ScheduleSlots, slot)
		}
		if err := slots.Err(); err != nil {
			slots.Close()
			return nil, err
		}
		slots.Close()
	}
	return out, nil
}

func (s *GraphStore) GetAssignment(ctx context.Context, id string) (Assignment, error) {
	var a Assignment
	var result, executionRaw sql.NullString
	var acknowledgedAt, acceptedAt, submittedAt, completedAt sql.NullTime
	var startedAt sql.NullTime
	err := s.DB.QueryRowContext(ctx, `SELECT a.id::text,a.directive_id::text,a.process_id::text,a.title,a.instructions,a.assigned_to,a.status,a.result::text,COALESCE(a.review_comment,''),a.created_by,a.created_at,a.updated_at,a.acknowledged_at,COALESCE(a.acknowledged_by,''),a.accepted_at,a.submitted_at,a.completed_at,a.execution_spec::text,a.started_at,COALESCE(a.started_by,''),COALESCE(d.status,''),COALESCE(d.execution_id::text,'')
		FROM public.governance_assignments a LEFT JOIN public.governance_assignment_dispatch d ON d.assignment_id=a.id WHERE a.id=$1::uuid`, id).Scan(&a.ID, &a.DirectiveID, &a.ProcessID, &a.Title, &a.Instructions, &a.AssignedTo, &a.Status, &result, &a.ReviewComment, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt, &acknowledgedAt, &a.AcknowledgedBy, &acceptedAt, &submittedAt, &completedAt, &executionRaw, &startedAt, &a.StartedBy, &a.DispatchStatus, &a.ExecutionID)
	if errors.Is(err, sql.ErrNoRows) {
		return Assignment{}, ErrAssignmentNotFound
	}
	if err != nil {
		return Assignment{}, err
	}
	if result.Valid {
		a.Result = json.RawMessage(result.String)
	}
	if executionRaw.Valid && executionRaw.String != "null" && executionRaw.String != "{}" {
		var spec ExecutionSpec
		if err := json.Unmarshal([]byte(executionRaw.String), &spec); err != nil {
			return Assignment{}, err
		}
		a.Execution = &spec
	}
	if acknowledgedAt.Valid {
		t := acknowledgedAt.Time
		a.AcknowledgedAt = &t
	}
	if startedAt.Valid {
		t := startedAt.Time
		a.StartedAt = &t
	}
	if acceptedAt.Valid {
		t := acceptedAt.Time
		a.AcceptedAt = &t
	}
	if submittedAt.Valid {
		t := submittedAt.Time
		a.SubmittedAt = &t
	}
	if completedAt.Valid {
		t := completedAt.Time
		a.CompletedAt = &t
	}
	return a, nil
}

// requireApprovedAnalysisTx prevents a Directive or Assignment from being
// created in Workflow v4 unless the explicit Owner decision was persisted.
func requireApprovedAnalysisTx(ctx context.Context, tx *sql.Tx, process Process) error {
	if process.GraphID != "management-assignment-lifecycle" || process.GraphVersion < 4 {
		return nil // Preserve already-running legacy Workflow instances.
	}
	var approved bool
	var authorID, reason, decidedAt string
	err := tx.QueryRowContext(ctx, `SELECT
		COALESCE(context #>> '{analysis,approved}', 'false') = 'true',
		COALESCE(context #>> '{analysis,author_id}', ''),
		COALESCE(context #>> '{analysis,reason}', ''),
		COALESCE(context #>> '{analysis,decided_at}', '')
		FROM public.governance_process_instances WHERE id=$1::uuid`, process.ID).
		Scan(&approved, &authorID, &reason, &decidedAt)
	if err != nil {
		return fmt.Errorf("verify persisted Owner analysis decision: %w", err)
	}
	if !approved || strings.TrimSpace(authorID) == "" || strings.TrimSpace(reason) == "" || strings.TrimSpace(decidedAt) == "" {
		return fmt.Errorf("Workflow v4 requires an explicit approved Owner analysis decision before issuing a Directive or Assignment")
	}
	return nil
}

func (s *GraphStore) loadAuthorizedProcessTx(ctx context.Context, tx *sql.Tx, processID, actorID, command, resource string, attrs map[string]any) (Process, OrganizationGraph, PolicyGraph, Principal, error) {
	var p Process
	var ctxRaw []byte
	err := tx.QueryRowContext(ctx, `SELECT id::text,graph_type,graph_id,graph_version,COALESCE(organization_graph_id,''),COALESCE(organization_version,0),COALESCE(policy_graph_id,''),COALESCE(policy_version,0),current_node,status,context,created_by,created_at,updated_at FROM public.governance_process_instances WHERE id=$1::uuid FOR SHARE`, processID).Scan(&p.ID, &p.GraphType, &p.GraphID, &p.GraphVersion, &p.OrganizationGraphID, &p.OrganizationVersion, &p.PolicyGraphID, &p.PolicyVersion, &p.CurrentNode, &p.Status, &ctxRaw, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return p, OrganizationGraph{}, PolicyGraph{}, Principal{}, ErrProcessNotFound
	}
	if err != nil {
		return p, OrganizationGraph{}, PolicyGraph{}, Principal{}, err
	}
	if p.Status != "running" {
		return p, OrganizationGraph{}, PolicyGraph{}, Principal{}, fmt.Errorf("governance process is %s", p.Status)
	}
	var orgRaw, policyRaw []byte
	err = tx.QueryRowContext(ctx, `SELECT definition FROM public.governance_graph_definitions WHERE graph_type='organization' AND graph_id=$1 AND version=$2`, p.OrganizationGraphID, p.OrganizationVersion).Scan(&orgRaw)
	if err != nil {
		return p, OrganizationGraph{}, PolicyGraph{}, Principal{}, err
	}
	err = tx.QueryRowContext(ctx, `SELECT definition FROM public.governance_graph_definitions WHERE graph_type='policy' AND graph_id=$1 AND version=$2`, p.PolicyGraphID, p.PolicyVersion).Scan(&policyRaw)
	if err != nil {
		return p, OrganizationGraph{}, PolicyGraph{}, Principal{}, err
	}
	var od, pd Document
	if err = json.Unmarshal(orgRaw, &od); err != nil {
		return p, OrganizationGraph{}, PolicyGraph{}, Principal{}, err
	}
	if err = json.Unmarshal(policyRaw, &pd); err != nil {
		return p, OrganizationGraph{}, PolicyGraph{}, Principal{}, err
	}
	if err = ValidateDocument(od, s.Registry, s.Commands); err != nil {
		return p, OrganizationGraph{}, PolicyGraph{}, Principal{}, fmt.Errorf("pinned organization graph is invalid: %w", err)
	}
	if err = ValidateDocument(pd, s.Registry, s.Commands); err != nil {
		return p, OrganizationGraph{}, PolicyGraph{}, Principal{}, fmt.Errorf("pinned policy graph is invalid: %w", err)
	}
	var org OrganizationGraph
	var policy PolicyGraph
	if err = json.Unmarshal(od.Definition, &org); err != nil {
		return p, org, policy, Principal{}, err
	}
	if err = json.Unmarshal(pd.Definition, &policy); err != nil {
		return p, org, policy, Principal{}, err
	}
	principal, err := resolveGovernancePrincipal(org, actorID, resource)
	if err != nil {
		return p, org, policy, Principal{}, err
	}
	var decision PolicyDecision
	recipientID := ""
	if value, ok := attrs["assignee_id"].(string); ok {
		recipientID = value
	}
	if value, ok := attrs["recipient_id"].(string); ok && recipientID == "" {
		recipientID = value
	}
	var recipient *Participant
	var recipientRoles []string
	if recipientID != "" {
		for i := range org.Participants {
			if org.Participants[i].ID == recipientID {
				recipient = &org.Participants[i]
				break
			}
		}
		if recipient == nil || recipient.Status != "active" {
			return p, org, policy, principal, fmt.Errorf("recipient %q is not an active organization participant", recipientID)
		}
		recipientRoles = activeParticipantRoles(org, recipientID, resource)
		if len(recipientRoles) == 0 {
			return p, org, policy, principal, fmt.Errorf("recipient %q has no active role assignment", recipientID)
		}
	} else if command == "assignment.create" {
		return p, org, policy, principal, fmt.Errorf("assignment.create requires a server-resolved recipient")
	}
	attrs = withDepartmentAuthorizationAttributes(org, actorID, recipientID, attrs)
	if recipient != nil {
		decision = (PolicyEngine{}).EvaluateForRecipient(policy, principal, command, resource, attrs, recipient.Kind, recipientRoles)
	} else {
		decision = (PolicyEngine{}).Evaluate(policy, principal, command, resource, attrs)
	}
	targetSubjectID := recipientID
	if targetSubjectID == "" {
		if value, ok := attrs["participant_id"].(string); ok {
			targetSubjectID = value
		}
	}
	if targetSubjectID == "" {
		if value, ok := attrs["assigned_to"].(string); ok {
			targetSubjectID = value
		}
	}
	registryRequest := GovernanceRegistryAuthorizationRequest{
		ActorID: actorID, Process: p, Operation: command, Resource: resource,
		TargetID: targetSubjectID,
	}
	if !decision.Allowed {
		registryRequest.LegacyOutcome = GovernanceAuthorizationNotAllowed
		registryRequest.LegacyGate = "policy_engine"
		registryRequest.LegacyReason = decision.Reason
	}
	iacRequest := IACAccessRequest{SubjectID: actorID, OperationID: command, ObjectType: "workflow", ObjectID: p.ID, Resource: resource, TargetSubjectID: targetSubjectID, Attributes: attrs, OrganizationGraphID: p.OrganizationGraphID, OrganizationVersion: p.OrganizationVersion, PolicyGraphID: p.PolicyGraphID, PolicyVersion: p.PolicyVersion}
	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)
	if registryRequest.LegacyOutcome == GovernanceAuthorizationAllowed || registryRequest.LegacyOutcome == "" {
		registryRequest.LegacyOutcome, registryRequest.LegacyGate, registryRequest.LegacyReason = governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	}
	if enforceErr := s.enforceRegistryRequest(ctx, registryRequest); enforceErr != nil {
		return p, org, policy, principal, enforceErr
	}
	// IAC remains parity evidence. The Registry decision is authoritative.
	return p, org, policy, principal, nil
}

// validateFailedAssignmentRetry prevents retrying a non-terminal or already
// completed assignment. The parent may still be at assignment if advancing to
// execution itself failed; Dispatch will retry that stage after the new Start.
func validateFailedAssignmentRetry(assignmentStatus, dispatchStatus, processStatus, currentNode string) error {
	if assignmentStatus != "assigned" && assignmentStatus != "accepted" {
		return fmt.Errorf("only an active assignment can be retried (status=%s)", assignmentStatus)
	}
	if dispatchStatus != "failed" {
		return fmt.Errorf("assignment execution can be retried only from failed state (dispatch_status=%s)", dispatchStatus)
	}
	if processStatus != "running" || (currentNode != "assignment" && currentNode != "execution") {
		return fmt.Errorf("failed execution can be retried only while the parent process is running at assignment or execution (status=%s node=%s)", processStatus, currentNode)
	}
	return nil
}

// restartAssignmentDispatchCycleTx creates a new Runtime execution identity
// while preserving the previous cycle in append-only dispatch history.
func assignmentRestartDispatchStatus(reason string) string {
	if reason == "return" {
		return "awaiting_rework"
	}
	return "awaiting_user"
}

func restartAssignmentDispatchCycleTx(ctx context.Context, tx *sql.Tx, assignmentID, reason, actorID string) error {
	var previousExecutionID, nextExecutionID string
	if err := tx.QueryRowContext(ctx, `SELECT execution_id::text FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid FOR UPDATE`, assignmentID).Scan(&previousExecutionID); err != nil {
		return fmt.Errorf("read previous assignment execution cycle: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE public.governance_assignments
		SET acknowledged_at=NULL,acknowledged_by=NULL,started_at=NULL,started_by=NULL,updated_at=now()
		WHERE id=$1::uuid`, assignmentID); err != nil {
		return fmt.Errorf("reset user start for new execution cycle: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET status=$2, execution_id=gen_random_uuid(), attempts=0, review_attempts=0,
		    available_at=now(), locked_until=NULL, last_error=NULL, updated_at=now()
		WHERE assignment_id=$1::uuid RETURNING execution_id::text`, assignmentID, assignmentRestartDispatchStatus(reason)).Scan(&nextExecutionID); err != nil {
		return fmt.Errorf("start a new assignment execution cycle: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
		VALUES($1::uuid,$2::uuid,'dispatch_execution_restarted',$3::jsonb)`, assignmentID, nextExecutionID, mustJSON(map[string]any{"reason": reason, "actor_id": actorID, "previous_execution_id": previousExecutionID})); err != nil {
		return err
	}
	return nil
}

// advancePinnedProcessTx applies one or more transitions to the parent
// Governance Process in the same transaction as the Directive/Assignment action.
// This keeps the upper process and the assignment lifecycle from drifting apart.
func advancePinnedProcessTx(ctx context.Context, tx *sql.Tx, processID, actorID string, graph WorkflowGraph, commandsRegistry *CommandRegistry, commands []string, metadata map[string]any) (string, error) {
	if len(commands) == 0 {
		return "", fmt.Errorf("at least one process transition command is required")
	}
	var currentNode, status string
	if err := tx.QueryRowContext(ctx, `SELECT current_node,status FROM public.governance_process_instances WHERE id=$1::uuid FOR UPDATE`, processID).Scan(&currentNode, &status); err != nil {
		return "", err
	}
	if status != "running" {
		return "", fmt.Errorf("Governance Process %s is %s", processID, status)
	}
	from := currentNode
	runtime := NewWorkflowRuntime(commandsRegistry)
	resolved := make([]WorkflowTransition, 0, len(commands))
	for _, command := range commands {
		transition, err := runtime.Resolve(graph, currentNode, command, metadata)
		if err != nil {
			return "", fmt.Errorf("resolve parent process transition %s from %s: %w", command, currentNode, err)
		}
		resolved = append(resolved, transition)
		currentNode = transition.To
	}
	terminal := false
	for _, node := range graph.Nodes {
		if node.ID == currentNode && node.Kind == "terminal" {
			terminal = true
			break
		}
	}
	newStatus := "running"
	if terminal {
		newStatus = "completed"
	}
	if _, err := tx.ExecContext(ctx, `UPDATE public.governance_process_instances SET current_node=$2,status=$3,updated_at=now() WHERE id=$1::uuid`, processID, currentNode, newStatus); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return "", err
	}
	// Persist each graph transition separately for an auditable path.
	cursor := from
	for i, transition := range resolved {
		if _, err := tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,from_node,to_node,command,metadata)
			VALUES($1::uuid,'transition_resolved',$2,$3,$4,$5,$6::jsonb)`, processID, actorID, cursor, transition.To, commands[i], string(encoded)); err != nil {
			return "", err
		}
		cursor = transition.To
	}
	if terminal {
		lastCommand := commands[len(commands)-1]
		if _, err := tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,from_node,to_node,command,metadata)
			VALUES($1::uuid,'process_completed',$2,$3,$4,$5,$6::jsonb)`, processID, actorID, from, currentNode, lastCommand, string(encoded)); err != nil {
			return "", err
		}
	}
	return currentNode, nil
}

func (s *GraphStore) assignmentEventTx(ctx context.Context, tx *sql.Tx, id, event, actor string, payload map[string]any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_events(assignment_id,event_type,actor_id,payload) VALUES($1::uuid,$2,$3,$4::jsonb)`, id, event, actor, string(raw))
	return err
}

func resolveAssignmentAction(action string, a Assignment, actorID string, payload map[string]any) (command, event string, err error) {
	switch action {
	case "block":
		command, event = "assignment.report_blocked", "assignment_blocked"
		if actorID != a.AssignedTo {
			err = fmt.Errorf("only the assigned executor may report a blockage")
		}
	case "clarification":
		command, event = "assignment.request_clarification", "clarification_requested"
		if actorID != a.AssignedTo {
			err = fmt.Errorf("only the assigned executor may request clarification")
		}
	case "resolve_blocker":
		command, event = "assignment.resolve_blocker", "assignment_unblocked"
	case "resolve_clarification":
		command, event = "assignment.resolve_clarification", "assignment_clarification_resolved"
	case "submit":
		command, event = "assignment.submit_result", "result_submitted"
		if actorID != a.AssignedTo {
			err = fmt.Errorf("only the assigned executor may submit a result")
		}
		if len(payload) == 0 {
			err = fmt.Errorf("result payload is required")
		}
	case "approve":
		command, event = "assignment.review_result", "result_accepted"
		if actorID == a.AssignedTo {
			err = fmt.Errorf("the assigned executor cannot review its own result")
		}
	case "return":
		command, event = "assignment.review_result", "result_returned"
		comment, _ := payload["comment"].(string)
		if actorID == a.AssignedTo {
			err = fmt.Errorf("the assigned executor cannot review its own result")
		}
		if err == nil && strings.TrimSpace(comment) == "" {
			err = fmt.Errorf("a review comment is required when returning a result")
		}
	default:
		err = fmt.Errorf("unsupported assignment action %q", action)
	}
	return
}
