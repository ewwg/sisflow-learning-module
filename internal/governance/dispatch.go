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
}

func NewDispatchEngine(db *sql.DB, executors *ExecutorRegistry) *DispatchEngine {
	return &DispatchEngine{DB: db, Store: NewGraphStore(db), Executors: executors, Lease: 2 * time.Minute, ExecutionTimeout: 90 * time.Second, MaxTries: 5}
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

func (e *DispatchEngine) claim(ctx context.Context, participantID string) (dispatchClaim, error) {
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
	err = tx.QueryRowContext(ctx, `SELECT q.assignment_id::text,a.assigned_to,q.execution_id::text,q.attempts
		FROM public.governance_assignment_dispatch q
		JOIN public.governance_assignments a ON a.id=q.assignment_id
		WHERE q.status IN ('pending','processing') AND q.available_at<=now()
		  AND (q.locked_until IS NULL OR q.locked_until<now()) AND a.assigned_to=$1
		  AND a.started_at IS NOT NULL
		ORDER BY q.available_at,q.created_at
		LIMIT 1 FOR UPDATE OF q SKIP LOCKED`, participantID).Scan(&c.AssignmentID, &c.ParticipantID, &c.ExecutionID, &c.Attempts)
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
	if assignment.AssignedTo != c.ParticipantID {
		return e.failClaim(ctx, c, fmt.Errorf("dispatch assignee changed unexpectedly"))
	}
	// The worker acts as the assignee only because the executor was registered
	// by trusted server code under this exact Organization participant ID.
	switch assignment.Status {
	case "assigned", "accepted":
		// Acknowledgement is recorded separately and never changes status.
	case "result_submitted":
		return e.finishClaim(ctx, c, "awaiting_review", "") // recovered after submit-before-ack crash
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
		return e.releaseClaim(ctx, c, fmt.Errorf("executor is no longer registered"))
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
		_, err = e.Store.AssignmentAction(ctx, assignment.ID, c.ParticipantID, "submit", map[string]any{"result": json.RawMessage(outcome.Result), "execution_id": c.ExecutionID, "source": "dispatch_engine"})
		if err != nil {
			return e.retryClaim(ctx, c, fmt.Errorf("submit executor result: %w", err))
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
func (e *DispatchEngine) releaseClaim(ctx context.Context, c dispatchClaim, cause error) error {
	_, err := e.DB.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET status='pending',locked_until=NULL,last_error=$2,updated_at=now()
		WHERE assignment_id=$1::uuid AND execution_id=$3::uuid AND status='processing'`, c.AssignmentID, cause.Error(), c.ExecutionID)
	return err
}
func (e *DispatchEngine) retryClaim(ctx context.Context, c dispatchClaim, cause error) error {
	max := e.MaxTries
	if max <= 0 {
		max = 5
	}
	if c.Attempts >= max {
		return e.finishClaim(ctx, c, "failed", cause.Error())
	}
	delay := time.Duration(1<<minInt(c.Attempts, 8)) * time.Second
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE public.governance_assignment_dispatch
		SET status='pending',available_at=now()+($2 * interval '1 second'),locked_until=NULL,last_error=$3,updated_at=now()
		WHERE assignment_id=$1::uuid AND execution_id=$4::uuid AND status='processing'`, c.AssignmentID, int(delay.Seconds()), cause.Error(), c.ExecutionID)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if updated == 0 {
		return tx.Commit()
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.governance_assignment_dispatch_events(assignment_id,execution_id,event_type,payload) VALUES($1::uuid,$2::uuid,'dispatch_retry_scheduled',$3::jsonb)`, c.AssignmentID, c.ExecutionID, mustJSON(map[string]any{"error": cause.Error(), "attempt": c.Attempts, "delay_seconds": int(delay.Seconds())}))
	if err != nil {
		return err
	}
	return tx.Commit()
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
	var executionID string
	var available, updated time.Time
	var lastErr sql.NullString
	err := e.DB.QueryRowContext(ctx, `SELECT status,attempts,execution_id::text,available_at,updated_at,last_error FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, assignmentID).Scan(&status, &attempts, &executionID, &available, &updated, &lastErr)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"assignment_id": assignmentID, "status": status, "attempts": attempts, "execution_id": executionID, "available_at": available, "updated_at": updated}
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
