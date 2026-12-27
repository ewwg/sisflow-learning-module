package governance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"
)

var ErrNoDispatchableAssignment = errors.New("no dispatchable governance assignment")

// ExecutionRequest carries a stable idempotency key. Executors MUST make
// repeated calls with the same ExecutionID safe; a worker may retry after a
// crash or an expired lease.
type ExecutionRequest struct {
	ExecutionID string     `json:"execution_id"`
	Assignment  Assignment `json:"assignment"`
}

// ExecutionOutcome must contain exactly one terminal instruction. A result
// is submitted for human/manager review; the executor never approves itself.
type ExecutionOutcome struct {
	Result                json.RawMessage `json:"result,omitempty"`
	Started               json.RawMessage `json:"started,omitempty"`
	BlockedReason         string          `json:"blocked_reason,omitempty"`
	ClarificationQuestion string          `json:"clarification_question,omitempty"`
}

type Executor interface {
	Execute(context.Context, ExecutionRequest) (ExecutionOutcome, error)
}

type ExecutorRegistry struct {
	mu              sync.RWMutex
	executors       map[string]Executor
	defaultExecutor Executor
}

func NewExecutorRegistry() *ExecutorRegistry {
	return &ExecutorRegistry{executors: make(map[string]Executor)}
}

// Register is a server-side operation. There is intentionally no HTTP API for
// an arbitrary client to register itself as an executor.

func (r *ExecutorRegistry) Register(participantID string, executor Executor) error {
	if r == nil || strings.TrimSpace(participantID) == "" || executor == nil {
		return fmt.Errorf("executor registry, participant id and executor are required")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.executors == nil {
		r.executors = make(map[string]Executor)
	}

	if _, exists := r.executors[participantID]; exists {
		return fmt.Errorf("executor already registered for participant %q", participantID)
	}

	r.executors[participantID] = executor
	return nil
}

// RegisterDefault registers the universal executor used for dynamically
// discovered participants that do not have an explicit executor.
func (r *ExecutorRegistry) RegisterDefault(executor Executor) error {
	if r == nil || executor == nil {
		return fmt.Errorf("executor registry and default executor are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.defaultExecutor != nil {
		return fmt.Errorf("default executor is already registered")
	}
	r.defaultExecutor = executor
	return nil
}

func (r *ExecutorRegistry) lookup(participantID string) (Executor, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	// Explicit executor always takes precedence over the universal default.
	if executor, ok := r.executors[participantID]; ok {
		return executor, true
	}
	if r.defaultExecutor != nil {
		return r.defaultExecutor, true
	}
	return nil, false
}

func (r *ExecutorRegistry) hasDefault() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.defaultExecutor != nil
}

func (r *ExecutorRegistry) Count() int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	count := len(r.executors)
	if r.defaultExecutor != nil {
		count++
	}
	return count
}

func (r *ExecutorRegistry) participantIDs() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	ids := make([]string, 0, len(r.executors))
	for id := range r.executors {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

type DispatchEngine struct {
	DB               *sql.DB
	Store            *GraphStore
	Executors        *ExecutorRegistry
	Lease            time.Duration
	ExecutionTimeout time.Duration
	MaxTries         int
	// OnResultSubmitted invokes the assignment initiator's review after Dispatch
	// has durably submitted an executor result. The callback must perform the
	// review through the normal Governance authorization path.
	OnResultSubmitted func(context.Context, Assignment) error
}

func NewDispatchEngine(db *sql.DB, executors *ExecutorRegistry) *DispatchEngine {
	return &DispatchEngine{DB: db, Store: NewGraphStore(db), Executors: executors, Lease: 5 * time.Minute, ExecutionTimeout: 4 * time.Minute, MaxTries: 5}
}

// Run polls only for participants with a server-registered Executor. With an
// empty registry it is inert and leaves assignments queued, not failed.
func (e *DispatchEngine) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := e.DispatchOnce(ctx); err != nil && !errors.Is(err, ErrNoDispatchableAssignment) && ctx.Err() == nil {
			// A single bad assignment must not stop the worker. DispatchOnce
			// persists its own failure state; infrastructure errors are retried.
			log.Printf("[Governance][dispatch] worker iteration failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (e *DispatchEngine) DispatchOnce(ctx context.Context) error {
	if e == nil || e.DB == nil || e.Store == nil || e.Executors == nil {
		return fmt.Errorf("dispatch engine is not configured")
	}
	if reviewed, err := e.reviewPendingOnce(ctx); err != nil {
		return err
	} else if reviewed {
		return nil
	}
	ids := e.Executors.participantIDs()

	// Discover eligible AI participants from the Organization Graphs pinned
	// to their queued assignments. This is enabled only when a universal
	// default executor has been registered.
	if e.Executors.hasDefault() {
		discovered, err := e.discoverAIAssignees(ctx)
		if err != nil {
			return err
		}

		ids = append(ids, discovered...)
		sort.Strings(ids)
		ids = compactParticipantIDs(ids)
	}

	if len(ids) == 0 {
		return ErrNoDispatchableAssignment
	}
	for _, participantID := range ids {
		claim, err := e.claim(ctx, participantID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		log.Printf("[Governance][dispatch] assignment claimed assignment_id=%q participant_id=%q execution_id=%q attempt=%d", claim.AssignmentID, claim.ParticipantID, claim.ExecutionID, claim.Attempts)
		if err = e.executeClaim(ctx, claim); err != nil {
			return err
		}
		return nil
	}
	return ErrNoDispatchableAssignment
}

type dispatchClaim struct {
	AssignmentID, ParticipantID, ExecutionID string
	Attempts                                 int
}

const maxOwnerReviewAttempts = 5

func ownerReviewRetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := 30 * time.Second
	for i := 1; i < attempt && delay < 4*time.Minute; i++ {
		delay *= 2
	}
	if delay > 4*time.Minute {
		return 4 * time.Minute
	}
	return delay
}

func (e *DispatchEngine) claim(ctx context.Context, participantID string) (dispatchClaim, error) {
	return e.claimForAssignments(ctx, participantID, nil)
}

func (e *DispatchEngine) claimForAssignments(ctx context.Context, participantID string, assignmentIDs []string) (dispatchClaim, error) {
	lease := e.Lease
	if lease <= 0 {
		lease = 2 * time.Minute
	}
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return dispatchClaim{}, err
	}
	defer tx.Rollback()
	var c dispatchClaim
	query := `SELECT q.assignment_id::text,a.assigned_to,q.execution_id::text,q.attempts
		FROM public.governance_assignment_dispatch q
		JOIN public.governance_assignments a ON a.id=q.assignment_id
		JOIN public.governance_process_instances p ON p.id=a.process_id
		WHERE q.status IN ('pending','processing') AND q.available_at<=now()
		  AND (q.locked_until IS NULL OR q.locked_until<now()) AND a.assigned_to=$1
		  AND a.started_at IS NOT NULL`
	args := []any{participantID}
	if len(assignmentIDs) > 0 {
		placeholders := make([]string, 0, len(assignmentIDs))
		for _, assignmentID := range assignmentIDs {
			args = append(args, assignmentID)
			placeholders = append(placeholders, fmt.Sprintf("$%d::uuid", len(args)))
		}
		query += " AND q.assignment_id IN (" + strings.Join(placeholders, ",") + ")"
	}
	query += ` ORDER BY CASE UPPER(COALESCE(p.context #>> '{management_delegation,priority}', 'P2'))
		           WHEN 'P1' THEN 0 ELSE 1 END, q.available_at,q.created_at
		LIMIT 1 FOR UPDATE OF q SKIP LOCKED`
	err = tx.QueryRowContext(ctx, query, args...).Scan(&c.AssignmentID, &c.ParticipantID, &c.ExecutionID, &c.Attempts)
	if err != nil {
		return dispatchClaim{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch SET status='processing',attempts=attempts+1,locked_until=now()+($2 * interval '1 second'),updated_at=now() WHERE assignment_id=$1::uuid`, c.AssignmentID, int(lease.Seconds()))
	if err != nil {
		return dispatchClaim{}, err
	}
	c.Attempts++
	return c, tx.Commit()
}

func (e *DispatchEngine) executeClaim(ctx context.Context, c dispatchClaim) error {
	assignment, err := e.Store.GetAssignment(ctx, c.AssignmentID)
	if err != nil {
		return e.failClaim(ctx, c, err)
	}
	if err := validateDispatchExecutionClaim(assignment, c); err != nil {
		// A stale claim must never execute or mutate a newer assignment cycle.
		// In particular, do not mark the current cycle failed using stale data.
		return err
	}
	// The worker acts as the assignee only because the executor was registered
	// by trusted server code under this exact Organization participant ID.
	switch assignment.Status {
	case "assigned", "accepted":
		// Acknowledgement is recorded separately and never changes status.
	case "result_submitted":
		return e.finishClaim(ctx, c, "awaiting_review", "") // recovered by the durable review queue
	case "blocked", "clarification_requested":
		return e.finishClaim(ctx, c, "waiting_resolution", "") // recovered after exception-before-ack crash
	case "completed":
		return e.finishClaim(ctx, c, "not_dispatchable", "assignment is already completed")
	}
	if assignment.Status != "assigned" && assignment.Status != "accepted" {
		return e.finishClaim(ctx, c, "not_dispatchable", fmt.Sprintf("assignment status is %s", assignment.Status))
	}
	if err := e.Store.EnsureProcessExecutionStage(ctx, assignment.ProcessID); err != nil {
		return e.retryClaim(ctx, c, fmt.Errorf("advance parent Governance Process to execution: %w", err))
	}
	executor, ok := e.Executors.lookup(c.ParticipantID)
	if !ok {
		return e.failClaim(ctx, c, fmt.Errorf("executor is no longer registered"))
	}
	timeout := e.ExecutionTimeout
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	executionStarted := time.Now()
	log.Printf("[Governance][dispatch] executor started assignment_id=%q participant_id=%q execution_id=%q attempt=%d timeout=%s", c.AssignmentID, c.ParticipantID, c.ExecutionID, c.Attempts, timeout)
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	outcome, execErr := invokeExecutor(execCtx, executor, ExecutionRequest{ExecutionID: c.ExecutionID, Assignment: assignment})
	if execErr != nil {
		log.Printf("[Governance][dispatch] executor failed assignment_id=%q participant_id=%q execution_id=%q attempt=%d duration=%s error=%q", c.AssignmentID, c.ParticipantID, c.ExecutionID, c.Attempts, time.Since(executionStarted), execErr.Error())
		return e.retryClaim(ctx, c, execErr)
	}
	log.Printf("[Governance][dispatch] executor completed assignment_id=%q participant_id=%q execution_id=%q attempt=%d duration=%s result_bytes=%d started_bytes=%d blocked=%t clarification=%t",
		c.AssignmentID, c.ParticipantID, c.ExecutionID, c.Attempts, time.Since(executionStarted), len(outcome.Result), len(outcome.Started), strings.TrimSpace(outcome.BlockedReason) != "", strings.TrimSpace(outcome.ClarificationQuestion) != "")
	if err = validateExecutionOutcome(outcome); err != nil {
		return e.retryClaim(ctx, c, err)
	}
	switch {
	case len(outcome.Started) > 0:
		// The executor has launched an interactive Learning Runtime session.
		// The assignment remains assigned until course_completed telemetry
		// submits the actual result for review.
		return e.finishClaim(ctx, c, "execution_started", "")
	case len(outcome.Result) > 0:
		var value any
		if err = json.Unmarshal(outcome.Result, &value); err != nil {
			return e.retryClaim(ctx, c, fmt.Errorf("executor result is invalid JSON: %w", err))
		}
		_, submitErr := e.Store.AssignmentAction(ctx, assignment.ID, c.ParticipantID, "submit", map[string]any{"result": json.RawMessage(outcome.Result), "execution_id": c.ExecutionID, "source": "dispatch_engine"})
		if submitErr != nil {
			return e.retryClaim(ctx, c, fmt.Errorf("submit executor result: %w", submitErr))
		}
		return e.finishClaim(ctx, c, "awaiting_review", "")
	case strings.TrimSpace(outcome.BlockedReason) != "":
		_, err = e.Store.AssignmentAction(ctx, assignment.ID, c.ParticipantID, "block", map[string]any{"comment": outcome.BlockedReason, "execution_id": c.ExecutionID, "source": "dispatch_engine"})
		if err != nil {
			return e.retryClaim(ctx, c, err)
		}
		return e.finishClaim(ctx, c, "waiting_resolution", "")
	default:
		_, err = e.Store.AssignmentAction(ctx, assignment.ID, c.ParticipantID, "clarification", map[string]any{"comment": outcome.ClarificationQuestion, "execution_id": c.ExecutionID, "source": "dispatch_engine"})
		if err != nil {
			return e.retryClaim(ctx, c, err)
		}
		return e.finishClaim(ctx, c, "waiting_resolution", "")
	}
}

func validateDispatchExecutionClaim(assignment Assignment, claim dispatchClaim) error {
	if strings.TrimSpace(assignment.ID) != strings.TrimSpace(claim.AssignmentID) {
		return fmt.Errorf("dispatch claim assignment %q does not match loaded assignment %q", claim.AssignmentID, assignment.ID)
	}
	if strings.TrimSpace(assignment.AssignedTo) != strings.TrimSpace(claim.ParticipantID) {
		return fmt.Errorf("dispatch assignee changed unexpectedly")
	}
	if strings.TrimSpace(assignment.ExecutionID) == "" ||
		strings.TrimSpace(assignment.ExecutionID) != strings.TrimSpace(claim.ExecutionID) {
		return fmt.Errorf("dispatch claim execution id no longer matches the active assignment cycle")
	}
	if assignment.DispatchStatus != "processing" {
		return fmt.Errorf("dispatch claim is no longer processing (status=%s)", assignment.DispatchStatus)
	}
	if assignment.StartedAt == nil {
		return fmt.Errorf("assignment has not been explicitly or automatically started")
	}
	return nil
}

// reviewPendingOnce recovers results that were already awaiting review when the
// server restarted or when the review callback was added. A short lease prevents
// duplicate Owner reviews across concurrent Dispatch workers/processes.
func (e *DispatchEngine) reviewPendingOnce(ctx context.Context) (bool, error) {
	return e.reviewPendingOnceForAssignments(ctx, nil)
}

func (e *DispatchEngine) reviewPendingOnceForAssignments(ctx context.Context, assignmentIDs []string) (bool, error) {
	if e == nil || e.DB == nil || e.Store == nil || e.OnResultSubmitted == nil {
		return false, nil
	}

	// Do not treat every submitted assignment as an AI assignment. The queue
	// also contains learner work (for example, sissy). Only assignments whose
	// assignee is an active agent with exactly one active role in the process's
	// pinned Organization Graph may be handed to the AI reviewer.
	type reviewCandidate struct {
		assignmentID        string
		executionID         string
		participantID       string
		organizationID      string
		organizationVersion int
	}
	query := `
		SELECT q.assignment_id::text,q.execution_id::text,a.assigned_to,
		       p.organization_graph_id,p.organization_version
		FROM public.governance_assignment_dispatch q
		JOIN public.governance_assignments a ON a.id=q.assignment_id
		JOIN public.governance_process_instances p ON p.id=a.process_id
		WHERE q.status='awaiting_review' AND q.available_at<=now()
		  AND (q.locked_until IS NULL OR q.locked_until<now())
		  AND a.status='result_submitted'
		  AND COALESCE(p.organization_graph_id,'')<>''
		  AND COALESCE(p.organization_version,0)>0`
	args := make([]any, 0, len(assignmentIDs))
	if len(assignmentIDs) > 0 {
		placeholders := make([]string, 0, len(assignmentIDs))
		for _, assignmentID := range assignmentIDs {
			args = append(args, assignmentID)
			placeholders = append(placeholders, fmt.Sprintf("$%d::uuid", len(args)))
		}
		query += " AND q.assignment_id IN (" + strings.Join(placeholders, ",") + ")"
	}
	query += ` ORDER BY CASE UPPER(COALESCE(p.context #>> '{management_delegation,priority}', 'P2'))
		           WHEN 'P1' THEN 0 ELSE 1 END, q.available_at,q.updated_at`
	rows, err := e.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	candidates := make([]reviewCandidate, 0)
	for rows.Next() {
		var candidate reviewCandidate
		if err := rows.Scan(&candidate.assignmentID, &candidate.executionID, &candidate.participantID, &candidate.organizationID, &candidate.organizationVersion); err != nil {
			rows.Close()
			return false, err
		}
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	if err := rows.Close(); err != nil {
		return false, err
	}

	type graphKey struct {
		id      string
		version int
	}
	graphCache := make(map[graphKey]OrganizationGraph)
	graphLoaded := make(map[graphKey]bool)
	for _, candidate := range candidates {
		key := graphKey{id: candidate.organizationID, version: candidate.organizationVersion}
		org := graphCache[key]
		if !graphLoaded[key] {
			doc, status, loadErr := e.Store.Get(ctx, GraphOrganization, key.id, key.version)
			if loadErr != nil {
				return false, fmt.Errorf("load pinned Organization Graph %s@v%d for assignment review: %w", key.id, key.version, loadErr)
			}
			if status == "published" {
				if decodeErr := json.Unmarshal(doc.Definition, &org); decodeErr != nil {
					return false, fmt.Errorf("decode pinned Organization Graph %s@v%d for assignment review: %w", key.id, key.version, decodeErr)
				}
				graphCache[key] = org
			}
			graphLoaded[key] = true
		}
		if _, ok := graphCache[key]; !ok || !isActiveAIAssignee(org, candidate.participantID, "assignment."+candidate.assignmentID) {
			log.Printf("[Governance][review] skip non-AI assignment assignment_id=%q assignee=%q organization=%q version=%d", candidate.assignmentID, candidate.participantID, candidate.organizationID, candidate.organizationVersion)
			continue
		}

		// Lock only after the candidate has passed the Organization check. A
		// human assignment is never leased by the Owner-review recovery loop.
		tx, err := e.DB.BeginTx(ctx, nil)
		if err != nil {
			return false, err
		}
		var assignmentID, executionID string
		err = tx.QueryRowContext(ctx, `
			SELECT q.assignment_id::text,q.execution_id::text
			FROM public.governance_assignment_dispatch q
			JOIN public.governance_assignments a ON a.id=q.assignment_id
			WHERE q.assignment_id=$1::uuid AND q.execution_id=$2::uuid
			  AND q.status='awaiting_review' AND q.available_at<=now()
			  AND (q.locked_until IS NULL OR q.locked_until<now())
			  AND a.status='result_submitted'
			LIMIT 1 FOR UPDATE OF q SKIP LOCKED`, candidate.assignmentID, candidate.executionID).Scan(&assignmentID, &executionID)
		if errors.Is(err, sql.ErrNoRows) {
			tx.Rollback()
			continue
		}
		if err != nil {
			tx.Rollback()
			return false, err
		}
		var reviewAttempt int
		if err = tx.QueryRowContext(ctx, `SELECT review_attempts FROM public.governance_assignment_dispatch
			WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND status='awaiting_review' FOR UPDATE`, assignmentID, executionID).Scan(&reviewAttempt); err != nil {
			tx.Rollback()
			return false, err
		}
		if reviewAttempt >= maxOwnerReviewAttempts {
			if err = markOwnerReviewFailedTx(ctx, tx, assignmentID, executionID, reviewAttempt, "Owner review retry limit reached after worker recovery"); err != nil {
				tx.Rollback()
				return false, err
			}
			if err = tx.Commit(); err != nil {
				return false, err
			}
			log.Printf("[Governance][review] event=governance.assignment.review_failed assignment_id=%q execution_id=%q attempts=%d reason=%q", assignmentID, executionID, reviewAttempt, "retry limit reached")
			return true, nil
		}
		if err = tx.QueryRowContext(ctx, `UPDATE public.governance_assignment_dispatch
			SET review_attempts=review_attempts+1,locked_until=now()+interval '5 minutes',updated_at=now()
			WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND status='awaiting_review'
			RETURNING review_attempts`, assignmentID, executionID).Scan(&reviewAttempt); err != nil {
			tx.Rollback()
			return false, err
		}
		if err = tx.Commit(); err != nil {
			return false, err
		}

		assignment, err := e.Store.GetAssignment(ctx, assignmentID)
		if err == nil {
			reviewCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
			err = e.OnResultSubmitted(reviewCtx, assignment)
			cancel()
		}
		if err == nil {
			// A successful review must have committed approve/return and changed
			// the dispatch state. A no-op callback is a failed review attempt.
			var currentStatus string
			statusErr := e.DB.QueryRowContext(ctx, `SELECT status FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid AND execution_id=$2::uuid`, assignmentID, executionID).Scan(&currentStatus)
			if statusErr != nil {
				err = fmt.Errorf("verify Owner review outcome: %w", statusErr)
			} else if currentStatus == "awaiting_review" {
				err = fmt.Errorf("Owner review returned without approving or returning the assignment")
			}
		}
		if err != nil {
			if updateErr := recordOwnerReviewFailure(ctx, e.DB, assignmentID, executionID, reviewAttempt, err); updateErr != nil {
				return true, fmt.Errorf("assignment review failed (%v) and failure recording failed: %w", err, updateErr)
			}
			if reviewAttempt >= maxOwnerReviewAttempts {
				log.Printf("[Governance][review] event=governance.assignment.review_failed assignment_id=%q execution_id=%q attempts=%d error=%q; result remains submitted", assignmentID, executionID, reviewAttempt, err)
			} else {
				log.Printf("[Governance][review] event=governance.assignment.review_retry_scheduled assignment_id=%q execution_id=%q attempt=%d next_delay=%s error=%q", assignmentID, executionID, reviewAttempt, ownerReviewRetryDelay(reviewAttempt), err)
			}
			return true, nil
		}
		return true, nil
	}
	return false, nil
}

func markOwnerReviewFailedTx(ctx context.Context, tx *sql.Tx, assignmentID, executionID string, attempts int, reason string) error {
	result, err := tx.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET status='review_failed',locked_until=NULL,last_error=$3,updated_at=now()
		WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND status='awaiting_review'`, assignmentID, executionID, reason)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err != nil || updated == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
		VALUES($1::uuid,$2::uuid,'dispatch_review_failed',$3::jsonb)`, assignmentID, executionID,
		mustJSON(map[string]any{"attempts": attempts, "reason": reason, "result_preserved": true}))
	return err
}

func recordOwnerReviewFailure(ctx context.Context, db *sql.DB, assignmentID, executionID string, attempts int, cause error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if attempts >= maxOwnerReviewAttempts {
		if err = markOwnerReviewFailedTx(ctx, tx, assignmentID, executionID, attempts, cause.Error()); err != nil {
			return err
		}
	} else {
		delay := ownerReviewRetryDelay(attempts)
		result, updateErr := tx.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
			SET locked_until=NULL,available_at=now()+($3 * interval '1 second'),last_error=$4,updated_at=now()
			WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND status='awaiting_review'`, assignmentID, executionID, int(delay.Seconds()), cause.Error())
		if updateErr != nil {
			return updateErr
		}
		updated, rowsErr := result.RowsAffected()
		if rowsErr != nil || updated == 0 {
			return rowsErr
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
			VALUES($1::uuid,$2::uuid,'dispatch_review_retry_scheduled',$3::jsonb)`, assignmentID, executionID,
			mustJSON(map[string]any{"attempt": attempts, "next_delay_seconds": int(delay.Seconds()), "error": cause.Error()})); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (e *DispatchEngine) finishClaim(ctx context.Context, c dispatchClaim, status, message string) error {
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET status=$2,last_error=NULLIF($3,''),locked_until=NULL,updated_at=now()
		WHERE assignment_id=$1::uuid AND execution_id=$4::uuid
		  AND (status='processing' OR status=$2)`, c.AssignmentID, status, message, c.ExecutionID)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if updated == 0 {
		// The claim belongs to a superseded execution cycle or the assignment
		// advanced while the executor was running. Never overwrite that state.
		return tx.Commit()
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload)
		SELECT $1::uuid,$2::uuid,$3,$4::jsonb
		WHERE NOT EXISTS (
			SELECT 1 FROM public.governance_assignment_dispatch_events
			WHERE assignment_id=$1::uuid AND execution_id=$2::uuid AND event_type=$3
		)`, c.AssignmentID, c.ExecutionID, "dispatch_"+status, mustJSON(map[string]any{"message": message, "attempt": c.Attempts}))
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (e *DispatchEngine) retryClaim(ctx context.Context, c dispatchClaim, cause error) error {
	// Execution errors are terminal for this execution_id.
	// A new execution cycle requires an explicit Governance action.
	return e.finishClaim(ctx, c, "failed", cause.Error())
}
func (e *DispatchEngine) failClaim(ctx context.Context, c dispatchClaim, cause error) error {
	return e.finishClaim(ctx, c, "failed", cause.Error())
}
func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (e *DispatchEngine) GetStatus(ctx context.Context, assignmentID string) (map[string]any, error) {
	var status string
	var attempts int
	var reviewAttempts int
	var executionID string
	var available, updated time.Time
	var lastErr sql.NullString
	err := e.DB.QueryRowContext(ctx, `SELECT status,attempts,review_attempts,execution_id::text,available_at,updated_at,last_error FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, assignmentID).Scan(&status, &attempts, &reviewAttempts, &executionID, &available, &updated, &lastErr)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"assignment_id": assignmentID, "status": status, "attempts": attempts, "review_attempts": reviewAttempts, "execution_id": executionID, "available_at": available, "updated_at": updated}
	if lastErr.Valid {
		out["last_error"] = lastErr.String
	}
	return out, nil
}

// validateExecutionOutcome keeps adapter responses unambiguous and bounded.
func validateExecutionOutcome(outcome ExecutionOutcome) error {
	choices := 0
	if len(outcome.Result) > 0 {
		choices++
	}
	if len(outcome.Started) > 0 {
		choices++
	}
	if strings.TrimSpace(outcome.BlockedReason) != "" {
		choices++
	}
	if strings.TrimSpace(outcome.ClarificationQuestion) != "" {
		choices++
	}
	if choices != 1 {
		return fmt.Errorf("executor must return exactly one of result, started, blocked_reason or clarification_question")
	}
	if len(outcome.Result) > 1<<20 || len(outcome.Started) > 1<<20 {
		return fmt.Errorf("executor payload exceeds 1 MiB")
	}
	if len(outcome.BlockedReason) > 4000 || len(outcome.ClarificationQuestion) > 4000 {
		return fmt.Errorf("executor status message exceeds 4000 characters")
	}
	return nil
}

func invokeExecutor(ctx context.Context, executor Executor, request ExecutionRequest) (outcome ExecutionOutcome, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("executor panic: %v", recovered)
		}
	}()
	return executor.Execute(ctx, request)
}
