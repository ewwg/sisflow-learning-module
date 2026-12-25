package governance

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/sisflow/learning-module/notifications"
)

var ErrGraphNotFound = errors.New("governance graph not found")
var ErrProcessNotFound = errors.New("governance process not found")

type GraphStore struct {
	DB                 *sql.DB
	Registry           *Registry
	Commands           *CommandRegistry
	PolicyOutbox       *notifications.PolicyOutbox
	IACAuthorizer      IACAccessAuthorizer
	RegistryAuthorizer GovernanceRegistryAuthorizer
}

func NewGraphStore(db *sql.DB, outboxes ...*notifications.PolicyOutbox) *GraphStore {
	store := &GraphStore{DB: db, Registry: DefaultRegistry(), Commands: DefaultCommands()}
	if len(outboxes) > 0 {
		store.PolicyOutbox = outboxes[0]
	}
	return store
}

// SetIACAuthorizer attaches the server's IAC enforcement adapter. Tests and
// offline tooling may omit it; production server wiring installs it on every
// Governance Runtime store before accepting requests.
func (s *GraphStore) SetIACAuthorizer(authorizer IACAccessAuthorizer) {
	if s != nil {
		s.IACAuthorizer = authorizer
	}
}

// SetRegistryAuthorizer attaches the universal Policy Registry shadow adapter.
// It is observational only until Governance parity is accepted and Enforcement
// is explicitly switched in a later migration stage.
func (s *GraphStore) SetRegistryAuthorizer(authorizer GovernanceRegistryAuthorizer) {
	if s != nil {
		s.RegistryAuthorizer = authorizer
	}
}

func (s *GraphStore) evaluateRegistryShadow(ctx context.Context, request GovernanceRegistryAuthorizationRequest) {
	if s == nil || s.DB == nil {
		return
	}
	var decision GovernanceRegistryAuthorizationDecision
	var registryErr error
	if request.RequestID == "" {
		request.RequestID = fmt.Sprintf("governance-shadow:%d:%s:%s", time.Now().UTC().UnixNano(), request.Operation, request.ActorID)
	}
	if request.LegacyOutcome != GovernanceAuthorizationAllowed && request.LegacyOutcome != GovernanceAuthorizationNotAllowed && request.LegacyOutcome != GovernanceAuthorizationIndeterminate && request.LegacyOutcome != GovernanceAuthorizationNotComparable {
		request.LegacyOutcome = GovernanceAuthorizationNotComparable
		if request.LegacyGate == "" {
			request.LegacyGate = "invalid_legacy_outcome"
		}
	}
	if request.LegacyOutcome == GovernanceAuthorizationNotComparable {
		status := GovernanceParityNotComparable
		if err := s.persistGovernanceParityObservation(ctx, request, decision, status, nil); err != nil {
			log.Printf("Governance Registry parity observation persistence failed: operation=%s process=%s actor=%s status=%s error=%v", request.Operation, request.Process.ID, request.ActorID, status, err)
		}
		return
	}
	if s.RegistryAuthorizer == nil {
		registryErr = fmt.Errorf("Governance Registry authorizer is not configured")
	} else {
		decision, registryErr = s.RegistryAuthorizer.AuthorizeGovernanceOperation(ctx, request)
	}
	if registryErr == nil && decision.RequestID != request.RequestID {
		registryErr = fmt.Errorf("Governance Registry correlation id %q does not match parity request %q", decision.RequestID, request.RequestID)
	}
	if registryErr == nil && decision.Outcome != GovernanceAuthorizationAllowed && decision.Outcome != GovernanceAuthorizationNotAllowed && decision.Outcome != GovernanceAuthorizationIndeterminate {
		registryErr = fmt.Errorf("Governance Registry returned invalid outcome %q", decision.Outcome)
	}
	status := governanceParityStatus(request.LegacyOutcome, decision.Outcome, registryErr)
	if registryErr != nil {
		log.Printf("Governance Registry shadow evaluation failed: operation=%s process=%s actor=%s legacy=%s gate=%s error=%v", request.Operation, request.Process.ID, request.ActorID, request.LegacyOutcome, request.LegacyGate, registryErr)
	} else if status == GovernanceParityMismatch {
		log.Printf("Governance Registry authorization parity mismatch: operation=%s process=%s actor=%s registry=%s legacy=%s gate=%s rule_set=%s@%d rationale=%q", request.Operation, request.Process.ID, request.ActorID, decision.Outcome, request.LegacyOutcome, request.LegacyGate, decision.RuleSetID, decision.RuleSetVersion, decision.Rationale)
	}
	if err := s.persistGovernanceParityObservation(ctx, request, decision, status, registryErr); err != nil {
		// Shadow persistence is observational and must never change the legacy
		// operation result. A persistence failure is visible for acceptance review.
		log.Printf("Governance Registry parity observation persistence failed: operation=%s process=%s actor=%s status=%s error=%v", request.Operation, request.Process.ID, request.ActorID, status, err)
	}
}

// ObserveRegistryShadow exposes the same observational comparison to application
// paths (such as process reads) whose legacy decision is made outside GraphStore.
func (s *GraphStore) ObserveRegistryShadow(ctx context.Context, request GovernanceRegistryAuthorizationRequest) {
	s.evaluateRegistryShadow(ctx, request)
}

// ObserveRegistryDecision persists a decision that was already evaluated by
// the Registry adapter. Unlike ObserveRegistryShadow, it does not evaluate the
// policy a second time. Persistence errors are returned so Enforcement callers
// can fail closed when the correlated observation cannot be recorded.
func (s *GraphStore) ObserveRegistryDecision(ctx context.Context, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("Governance database is not configured")
	}
	return observeGovernanceRegistryDecision(ctx, s.DB, request, decision, registryErr)
}

// ObserveRegistryDecisionTx writes the already-evaluated Registry decision in
// the caller's transaction. It never invokes the Registry or AuthorizationService.
func (s *GraphStore) ObserveRegistryDecisionTx(ctx context.Context, tx *sql.Tx, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if s == nil || s.DB == nil || tx == nil {
		return fmt.Errorf("Governance database transaction is not configured")
	}
	return observeGovernanceRegistryDecision(ctx, tx, request, decision, registryErr)
}

type governanceParityObservationExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func observeGovernanceRegistryDecision(ctx context.Context, exec governanceParityObservationExecutor, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("Governance Registry request ID is required")
	}
	if registryErr == nil && decision.RequestID != request.RequestID {
		registryErr = fmt.Errorf("Governance Registry correlation id %q does not match request %q", decision.RequestID, request.RequestID)
	}
	if registryErr == nil && decision.Outcome != GovernanceAuthorizationAllowed && decision.Outcome != GovernanceAuthorizationNotAllowed && decision.Outcome != GovernanceAuthorizationIndeterminate {
		registryErr = fmt.Errorf("Governance Registry returned invalid outcome %q", decision.Outcome)
	}
	if request.LegacyOutcome != GovernanceAuthorizationAllowed && request.LegacyOutcome != GovernanceAuthorizationNotAllowed && request.LegacyOutcome != GovernanceAuthorizationIndeterminate && request.LegacyOutcome != GovernanceAuthorizationNotComparable {
		request.LegacyOutcome = GovernanceAuthorizationNotComparable
	}
	status := governanceParityStatus(request.LegacyOutcome, decision.Outcome, registryErr)
	if err := persistGovernanceParityObservationWithExecutor(ctx, exec, request, decision, status, registryErr); err != nil {
		return err
	}
	return registryErr
}

func (s *GraphStore) persistGovernanceParityObservation(ctx context.Context, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, status string, registryErr error) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("Governance database is not configured")
	}
	return persistGovernanceParityObservationWithExecutor(ctx, s.DB, request, decision, status, registryErr)
}

func persistGovernanceParityObservationWithExecutor(ctx context.Context, exec governanceParityObservationExecutor, request GovernanceRegistryAuthorizationRequest, decision GovernanceRegistryAuthorizationDecision, status string, registryErr error) error {
	details, err := json.Marshal(map[string]any{
		"legacy_gate": request.LegacyGate, "legacy_reason": request.LegacyReason,
		"registry_rationale": decision.Rationale, "matched_rule_ids": decision.MatchedRuleIDs,
		"missing_context": decision.MissingContext, "attributes": request.Attributes,
	})
	if err != nil {
		return fmt.Errorf("encode parity observation details: %w", err)
	}
	errorText := ""
	if registryErr != nil {
		errorText = registryErr.Error()
	}
	processID := strings.TrimSpace(request.Process.ID)
	if processID == "" {
		processID = ""
	}
	_, err = exec.ExecContext(ctx, `
		INSERT INTO public.governance_authorization_parity_observations (
		 request_id, operation, actor_id, process_id, resource, target_id,
		 workflow_graph_id, workflow_graph_version, organization_graph_id, organization_version,
		 source_policy_graph_id, source_policy_version, legacy_outcome, legacy_gate,
		 registry_outcome, registry_policy_id, registry_policy_version, registry_rule_set_id,
		 registry_rule_set_version, registry_audit_id, parity_status, registry_error, details
		) VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,NULLIF($6,''),$7,$8,$9,$10,$11,$12,$13,$14,
		 NULLIF($15,''),NULLIF($16,''),NULLIF($17,0),NULLIF($18,''),NULLIF($19,0),NULLIF($20,0),$21,NULLIF($22,''),$23::jsonb)
	`, request.RequestID, request.Operation, request.ActorID, processID, request.Resource, request.TargetID,
		request.Process.GraphID, request.Process.GraphVersion, request.Process.OrganizationGraphID, request.Process.OrganizationVersion,
		request.Process.PolicyGraphID, request.Process.PolicyVersion, request.LegacyOutcome, request.LegacyGate,
		decision.Outcome, decision.PolicyID, decision.PolicyVersion, decision.RuleSetID, decision.RuleSetVersion,
		decision.AuditID, status, errorText, string(details))
	if err != nil {
		return fmt.Errorf("insert Governance parity observation: %w", err)
	}
	return nil
}

func (s *GraphStore) evaluateRegistryShadowForProcess(ctx context.Context, processID, actorID, operation, resource string, attributes map[string]any, legacyOutcome, legacyGate, legacyReason string) {
	if s == nil {
		return
	}
	process, err := s.GetProcess(ctx, processID)
	if err != nil {
		request := GovernanceRegistryAuthorizationRequest{ActorID: actorID, Operation: operation, Resource: resource, LegacyOutcome: legacyOutcome, LegacyGate: legacyGate, LegacyReason: legacyReason, Attributes: attributes}
		s.evaluateRegistryShadow(ctx, request)
		log.Printf("Governance Registry shadow could not resolve process: operation=%s process=%s actor=%s error=%v", operation, processID, actorID, err)
		return
	}
	targetID := ""
	for _, key := range []string{"assignee_id", "recipient_id", "participant_id", "assigned_to"} {
		if value, ok := attributes[key].(string); ok && strings.TrimSpace(value) != "" {
			targetID = strings.TrimSpace(value)
			break
		}
	}
	s.evaluateRegistryShadow(ctx, GovernanceRegistryAuthorizationRequest{
		ActorID: actorID, Process: process, Operation: operation, Resource: resource,
		TargetID: targetID, LegacyOutcome: legacyOutcome, LegacyGate: legacyGate,
		LegacyReason: legacyReason, Attributes: attributes,
	})
}

// enforceRegistryRequest evaluates the universal Registry exactly once, persists
// the correlated decision, and fails closed on resolver, engine, audit, or
// parity-observation errors. Legacy Policy Engine and IAC results are evidence
// for parity only; they cannot grant access when the Registry denies.
func (s *GraphStore) evaluateRegistryRequest(ctx context.Context, request GovernanceRegistryAuthorizationRequest) (GovernanceRegistryAuthorizationRequest, GovernanceRegistryAuthorizationDecision, error) {
	if s == nil || s.DB == nil {
		return request, GovernanceRegistryAuthorizationDecision{}, fmt.Errorf("Governance database is not configured")
	}
	if strings.TrimSpace(request.RequestID) == "" {
		request.RequestID = fmt.Sprintf("governance-enforcement:%d:%s:%s:%s",
			time.Now().UTC().UnixNano(), request.Operation, request.ActorID, request.Process.ID)
	}
	if s.RegistryAuthorizer == nil {
		return request, GovernanceRegistryAuthorizationDecision{}, fmt.Errorf("Governance Registry authorizer is not configured")
	}
	decision, err := s.RegistryAuthorizer.AuthorizeGovernanceOperation(ctx, request)
	return request, decision, err
}

// enforceRegistryRequest evaluates the universal Registry exactly once, persists
// the correlated decision, and fails closed on resolver, engine, audit, or
// parity-observation errors. Legacy Policy Engine and IAC results are evidence
// for parity only; they cannot grant access when the Registry denies.
func (s *GraphStore) enforceRegistryRequest(ctx context.Context, request GovernanceRegistryAuthorizationRequest) error {
	request, decision, registryErr := s.evaluateRegistryRequest(ctx, request)
	if err := s.ObserveRegistryDecision(ctx, request, decision, registryErr); err != nil {
		return fmt.Errorf("Governance Registry decision/audit persistence failed closed: %w", err)
	}
	return governanceRegistryEnforcementError(decision, nil)
}

func (s *GraphStore) VerifyAuthorizationParitySchema(ctx context.Context) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("Governance database is not configured")
	}
	var exists bool
	err := s.DB.QueryRowContext(ctx, `
		SELECT to_regclass('public.governance_authorization_parity_observations') IS NOT NULL
		 AND EXISTS (
		   SELECT 1 FROM pg_trigger
		   WHERE tgrelid=to_regclass('public.governance_authorization_parity_observations')
		     AND tgname='trg_governance_authorization_parity_append_only'
		     AND NOT tgisinternal
		 )
	`).Scan(&exists)
	if err != nil {
		return fmt.Errorf("verify Governance parity observation schema: %w", err)
	}
	if !exists {
		return fmt.Errorf("Governance parity observation schema or append-only trigger is missing; apply db/migrations/20261225_02_governance_authorization_parity_observations.sql")
	}
	return nil
}

func (s *GraphStore) authorizeIACWithDecision(ctx context.Context, request IACAccessRequest) (IACAccessDecision, error) {
	if s == nil || s.IACAuthorizer == nil {
		// Preserve the historical optional-IAC behavior in Shadow Mode, but
		// classify the legacy decision as indeterminate at the call site.
		return IACAccessDecision{Allowed: true, Effect: "not_configured", Reason: "IAC authorizer is not configured"}, nil
	}
	decision, err := s.IACAuthorizer.AuthorizeGovernance(ctx, request)
	if err != nil {
		return IACAccessDecision{}, fmt.Errorf("IAC authorization evaluation failed: %w", err)
	}
	if !decision.Allowed {
		return decision, fmt.Errorf("IAC denied %s: %s", request.OperationID, decision.Reason)
	}
	return decision, nil
}

func (s *GraphStore) authorizeIAC(ctx context.Context, request IACAccessRequest) error {
	if s == nil || s.IACAuthorizer == nil {
		return nil
	}
	decision, err := s.IACAuthorizer.AuthorizeGovernance(ctx, request)
	if err != nil {
		return fmt.Errorf("IAC authorization evaluation failed: %w", err)
	}
	if !decision.Allowed {
		return fmt.Errorf("IAC denied %s: %s", request.OperationID, decision.Reason)
	}
	return nil
}

// AuthorizeIAC exposes the same server-wired IAC gate to Governance domain
// services that persist interactions outside GraphStore's process methods.
func (s *GraphStore) AuthorizeIAC(ctx context.Context, request IACAccessRequest) error {
	return s.authorizeIAC(ctx, request)
}

type Process struct {
	ID                  string         `json:"id"`
	GraphType           GraphType      `json:"graph_type"`
	GraphID             string         `json:"graph_id"`
	GraphVersion        int            `json:"graph_version"`
	OrganizationGraphID string         `json:"organization_graph_id,omitempty"`
	OrganizationVersion int            `json:"organization_version,omitempty"`
	PolicyGraphID       string         `json:"policy_graph_id,omitempty"`
	PolicyVersion       int            `json:"policy_version,omitempty"`
	CurrentNode         string         `json:"current_node"`
	Status              string         `json:"status"`
	Context             map[string]any `json:"context"`
	CreatedBy           string         `json:"created_by"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
}

func (s *GraphStore) SaveDraft(ctx context.Context, doc Document, actor string) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("governance database is not configured")
	}
	if err := ValidateDocument(doc, s.Registry, s.Commands); err != nil {
		return err
	}
	if actor == "" {
		actor = "local-user"
	}
	definition, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(definition)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO public.governance_graph_definitions(graph_type,graph_id,version,contract_version,status,definition,checksum,created_by) VALUES($1,$2,$3,$4,'draft',$5::jsonb,$6,$7)`, doc.GraphType, doc.ID, doc.Version, doc.ContractVersion, string(definition), hex.EncodeToString(sum[:]), actor)
	if err != nil {
		return fmt.Errorf("save governance graph draft: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_graph_events(graph_type,graph_id,graph_version,event_type,actor_id,payload) VALUES($1,$2,$3,'graph_draft_created',$4,jsonb_build_object('checksum',$5::text))`, doc.GraphType, doc.ID, doc.Version, actor, hex.EncodeToString(sum[:])); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *GraphStore) Publish(ctx context.Context, kind GraphType, id string, version int, actor string) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("governance database is not configured")
	}
	if actor == "" {
		actor = "local-user"
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	var definition []byte
	err = tx.QueryRowContext(ctx, `SELECT status,definition FROM public.governance_graph_definitions WHERE graph_type=$1 AND graph_id=$2 AND version=$3 FOR UPDATE`, kind, id, version).Scan(&status, &definition)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGraphNotFound
	}
	if err != nil {
		return err
	}
	if status == "published" {
		return tx.Commit()
	}
	if status != "draft" {
		return fmt.Errorf("graph status %q cannot be published", status)
	}
	var doc Document
	if err = json.Unmarshal(definition, &doc); err != nil {
		return err
	}
	if err = ValidateDocument(doc, s.Registry, s.Commands); err != nil {
		return fmt.Errorf("publish validation: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE public.governance_graph_definitions SET status='published',published_at=now(),published_by=$4 WHERE graph_type=$1 AND graph_id=$2 AND version=$3`, kind, id, version, actor); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_graph_events(graph_type,graph_id,graph_version,event_type,actor_id,payload) VALUES($1,$2,$3,'graph_published',$4,'{}'::jsonb)`, kind, id, version, actor); err != nil {
		return err
	}
	return tx.Commit()
}

// EnsurePublished atomically creates and publishes a graph version, or verifies
// that an existing version has exactly the same canonical document checksum.
// It is safe to call concurrently from multiple bootstrap processes.
func (s *GraphStore) EnsurePublished(ctx context.Context, doc Document, actor string) (string, error) {
	if s == nil || s.DB == nil {
		return "", fmt.Errorf("governance database is not configured")
	}
	if err := ValidateDocument(doc, s.Registry, s.Commands); err != nil {
		return "", err
	}
	if actor == "" {
		actor = "governance-bootstrap"
	}
	definition, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(definition)
	checksum := hex.EncodeToString(sum[:])

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	// Serialize bootstrap attempts for this exact graph version. The database
	// uniqueness constraint remains the final integrity guard.
	lockKey := fmt.Sprintf("%s:%s:%d", doc.GraphType, doc.ID, doc.Version)
	var lockResult string
	if err = tx.QueryRowContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey).Scan(&lockResult); err != nil {
		return "", fmt.Errorf("lock governance graph version: %w", err)
	}

	var status, storedChecksum string
	err = tx.QueryRowContext(ctx, `
		SELECT status, checksum
		FROM public.governance_graph_definitions
		WHERE graph_type=$1 AND graph_id=$2 AND version=$3
		FOR UPDATE`,
		doc.GraphType, doc.ID, doc.Version,
	).Scan(&status, &storedChecksum)

	result := "created_and_published"
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO public.governance_graph_definitions
				(graph_type,graph_id,version,contract_version,status,definition,checksum,created_by)
			VALUES ($1,$2,$3,$4,'draft',$5::jsonb,$6,$7)`,
			doc.GraphType, doc.ID, doc.Version, doc.ContractVersion, string(definition), checksum, actor,
		)
		if err != nil {
			return "", fmt.Errorf("insert governance graph draft: %w", err)
		}
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO public.governance_graph_events
				(graph_type,graph_id,graph_version,event_type,actor_id,payload)
			VALUES ($1,$2,$3,'graph_draft_created',$4,jsonb_build_object('checksum',$5::text))`,
			doc.GraphType, doc.ID, doc.Version, actor, checksum,
		); err != nil {
			return "", fmt.Errorf("record governance graph draft: %w", err)
		}
		status = "draft"
	} else if err != nil {
		return "", fmt.Errorf("read existing governance graph: %w", err)
	} else {
		if strings.TrimSpace(storedChecksum) != checksum {
			return "", fmt.Errorf("governance graph %s/%s v%d already exists with different content (status=%s); refusing to overwrite",
				doc.GraphType, doc.ID, doc.Version, status)
		}
		if status == "published" {
			if err := tx.Commit(); err != nil {
				return "", err
			}
			return "already_published", nil
		}
		if status != "draft" {
			return "", fmt.Errorf("governance graph %s/%s v%d has status %q; refusing to publish",
				doc.GraphType, doc.ID, doc.Version, status)
		}
		result = "published_existing_draft"
	}

	if status != "draft" {
		return "", fmt.Errorf("unexpected governance graph status %q", status)
	}
	if _, err = tx.ExecContext(ctx, `
		UPDATE public.governance_graph_definitions
		SET status='published', published_at=now(), published_by=$4
		WHERE graph_type=$1 AND graph_id=$2 AND version=$3`,
		doc.GraphType, doc.ID, doc.Version, actor,
	); err != nil {
		return "", fmt.Errorf("publish governance graph: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO public.governance_graph_events
			(graph_type,graph_id,graph_version,event_type,actor_id,payload)
		VALUES ($1,$2,$3,'graph_published',$4,'{}'::jsonb)`,
		doc.GraphType, doc.ID, doc.Version, actor,
	); err != nil {
		return "", fmt.Errorf("record governance graph publication: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return result, nil
}

func (s *GraphStore) Get(ctx context.Context, kind GraphType, id string, version int) (Document, string, error) {
	if s == nil || s.DB == nil {
		return Document{}, "", fmt.Errorf("governance database is not configured")
	}
	var raw []byte
	var status string
	err := s.DB.QueryRowContext(ctx, `SELECT definition,status FROM public.governance_graph_definitions WHERE graph_type=$1 AND graph_id=$2 AND version=$3`, kind, id, version).Scan(&raw, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, "", ErrGraphNotFound
	}
	if err != nil {
		return Document{}, "", err
	}
	var doc Document
	if err = json.Unmarshal(raw, &doc); err != nil {
		return Document{}, "", err
	}
	if err = ValidateDocument(doc, s.Registry, s.Commands); err != nil {
		return Document{}, "", fmt.Errorf("stored governance graph is invalid: %w", err)
	}
	return doc, status, nil
}

func (s *GraphStore) StartProcess(ctx context.Context, kind GraphType, id string, version int, principal Principal, policy PolicyGraph, policyAttributes, processContext map[string]any) (Process, error) {
	if s == nil || s.DB == nil {
		return Process{}, fmt.Errorf("governance database is not configured")
	}
	if kind != GraphWorkflow {
		return Process{}, fmt.Errorf("only workflow graphs can start processes")
	}
	if principal.ID == "" || (principal.Role == "" && principal.Authority != "superuser") {
		return Process{}, fmt.Errorf("trusted principal identity and role are required")
	}
	actor := principal.ID
	startCommand, ok := s.Commands.Lookup("workflow.start")
	if !ok || startCommand.ExecutionState != "runtime_control" {
		return Process{}, fmt.Errorf("workflow.start is not enabled for process control")
	}
	decision := (PolicyEngine{}).Evaluate(policy, principal, "workflow.start", "workflow."+id, policyAttributes)
	if !decision.Allowed {
		return Process{}, fmt.Errorf("workflow start denied: %s", decision.Reason)
	}
	if processContext == nil {
		processContext = map[string]any{}
	}
	if err := validateProcessContextInput(processContext); err != nil {
		return Process{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Process{}, err
	}
	defer tx.Rollback()
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT definition FROM public.governance_graph_definitions WHERE graph_type=$1 AND graph_id=$2 AND version=$3 AND status='published'`, kind, id, version).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Process{}, ErrGraphNotFound
	}
	if err != nil {
		return Process{}, err
	}
	var doc Document
	if err = json.Unmarshal(raw, &doc); err != nil {
		return Process{}, err
	}
	if err = ValidateDocument(doc, s.Registry, s.Commands); err != nil {
		return Process{}, err
	}
	var graph WorkflowGraph
	if err = json.Unmarshal(doc.Definition, &graph); err != nil {
		return Process{}, err
	}
	ctxJSON, err := json.Marshal(processContext)
	if err != nil {
		return Process{}, err
	}
	var p Process
	err = tx.QueryRowContext(ctx, `INSERT INTO public.governance_process_instances(graph_type,graph_id,graph_version,current_node,status,context,created_by) VALUES($1,$2,$3,$4,'running',$5::jsonb,$6) RETURNING id::text,created_at,updated_at`, kind, id, version, graph.Entry, string(ctxJSON), actor).Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return Process{}, err
	}
	p.GraphType = kind
	p.GraphID = id
	p.GraphVersion = version
	p.CurrentNode = graph.Entry
	p.Status = "running"
	p.Context = processContext
	p.CreatedBy = actor
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,to_node,metadata) VALUES($1::uuid,'process_started',$2,$3,$4::jsonb)`, p.ID, actor, p.CurrentNode, string(ctxJSON)); err != nil {
		return Process{}, err
	}
	if err = tx.Commit(); err != nil {
		return Process{}, err
	}
	s.evaluateRegistryShadow(ctx, GovernanceRegistryAuthorizationRequest{
		ActorID: actor, Process: p, Operation: "workflow.start", Resource: "workflow." + id,
		LegacyOutcome: GovernanceAuthorizationNotComparable,
		LegacyGate:    "legacy_start_without_authority_pins",
		LegacyReason:  "GraphStore.StartProcess does not persist Organization/Policy pins required by the Registry resolver",
		Attributes:    policyAttributes,
	})
	return p, nil
}

func (s *GraphStore) AdvanceProcess(ctx context.Context, processID, command string, principal Principal, policy PolicyGraph, resource string, attributes, contextPatch map[string]any) (Process, error) {
	// Direct legacy callers retain their existing path. Runtime-authorized
	// transitions enter through AdvanceProcessWithAuthority below.
	return s.advanceProcess(ctx, processID, command, principal, policy, resource, attributes, contextPatch, false)
}

func (s *GraphStore) advanceProcess(ctx context.Context, processID, command string, principal Principal, policy PolicyGraph, resource string, attributes, contextPatch map[string]any, enforceRegistry bool) (Process, error) {
	if s == nil || s.DB == nil {
		return Process{}, fmt.Errorf("governance database is not configured")
	}
	if principal.ID == "" || (principal.Role == "" && principal.Authority != "superuser") {
		return Process{}, fmt.Errorf("trusted principal identity and role are required")
	}
	actor := principal.ID
	commandDescriptor, commandRegistered := s.Commands.Lookup(command)
	if !commandRegistered {
		return Process{}, fmt.Errorf("command %q is not registered", command)
	}
	if commandDescriptor.ExecutionState != "runtime_control" {
		return Process{}, fmt.Errorf("command %q is contract-only; its executor is not implemented", command)
	}
	if resource == "" {
		return Process{}, fmt.Errorf("resource is required for policy evaluation")
	}
	var registryProcess Process
	if enforceRegistry {
		var err error
		registryProcess, err = s.GetProcess(ctx, processID)
		if err != nil {
			return Process{}, fmt.Errorf("load process before Registry authorization: %w", err)
		}
	}

	decision := (PolicyEngine{}).Evaluate(policy, principal, command, resource, attributes)
	if !decision.Allowed {
		if enforceRegistry {
			if err := s.enforceRegistryProcessOperation(ctx, registryProcess, principal.ID, command, resource, attributes, GovernanceAuthorizationNotAllowed, "policy_engine", decision.Reason); err != nil {
				return Process{}, err
			}
		} else {
			s.evaluateRegistryShadowForProcess(ctx, processID, principal.ID, command, resource, attributes, GovernanceAuthorizationNotAllowed, "policy_engine", decision.Reason)
		}
		return Process{}, fmt.Errorf("workflow transition denied: %s", decision.Reason)
	}
	iacRequest := IACAccessRequest{SubjectID: principal.ID, OperationID: command, ObjectType: "workflow", ObjectID: processID, Resource: resource, Attributes: attributes, OrganizationGraphID: principal.OrganizationGraphID, OrganizationVersion: principal.OrganizationVersion, PolicyGraphID: policy.ID, PolicyVersion: policy.Version}
	iacDecision, iacErr := s.authorizeIACWithDecision(ctx, iacRequest)
	legacyOutcome, legacyGate, legacyReason := governanceLegacyOutcomeAfterIAC(iacDecision, iacErr)
	if enforceRegistry {
		if err := s.enforceRegistryProcessOperation(ctx, registryProcess, principal.ID, command, resource, attributes, legacyOutcome, legacyGate, legacyReason); err != nil {
			return Process{}, err
		}
	} else {
		s.evaluateRegistryShadowForProcess(ctx, processID, principal.ID, command, resource, attributes, legacyOutcome, legacyGate, legacyReason)
	}
	if iacErr != nil {
		return Process{}, iacErr
	}
	if contextPatch == nil {
		contextPatch = map[string]any{}
	}
	if err := validateProcessContextInput(contextPatch); err != nil {
		return Process{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Process{}, err
	}
	defer tx.Rollback()
	var p Process
	var ctxRaw []byte
	err = tx.QueryRowContext(ctx, `SELECT id::text,graph_type,graph_id,graph_version,COALESCE(organization_graph_id,''),COALESCE(organization_version,0),COALESCE(policy_graph_id,''),COALESCE(policy_version,0),current_node,status,context,created_by,created_at,updated_at FROM public.governance_process_instances WHERE id=$1::uuid FOR UPDATE`, processID).Scan(&p.ID, &p.GraphType, &p.GraphID, &p.GraphVersion, &p.OrganizationGraphID, &p.OrganizationVersion, &p.PolicyGraphID, &p.PolicyVersion, &p.CurrentNode, &p.Status, &ctxRaw, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Process{}, ErrProcessNotFound
	}
	if err != nil {
		return Process{}, err
	}
	if p.Status != "running" {
		return Process{}, fmt.Errorf("process is %s", p.Status)
	}
	if err = json.Unmarshal(ctxRaw, &p.Context); err != nil {
		return Process{}, err
	}
	if p.Context == nil {
		p.Context = map[string]any{}
	}
	for k, v := range contextPatch {
		p.Context[k] = v
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT definition FROM public.governance_graph_definitions WHERE graph_type=$1 AND graph_id=$2 AND version=$3`, p.GraphType, p.GraphID, p.GraphVersion).Scan(&raw)
	if err != nil {
		return Process{}, err
	}
	var doc Document
	if err = json.Unmarshal(raw, &doc); err != nil {
		return Process{}, err
	}
	if err = ValidateDocument(doc, s.Registry, s.Commands); err != nil {
		return Process{}, err
	}
	var graph WorkflowGraph
	if err = json.Unmarshal(doc.Definition, &graph); err != nil {
		return Process{}, err
	}
	transition, err := NewWorkflowRuntime(s.Commands).Resolve(graph, p.CurrentNode, command, p.Context)
	if err != nil {
		return Process{}, err
	}
	from := p.CurrentNode
	p.CurrentNode = transition.To
	for _, node := range graph.Nodes {
		if node.ID == p.CurrentNode && node.Kind == "terminal" {
			p.Status = "completed"
			break
		}
	}
	ctxJSON, err := json.Marshal(p.Context)
	if err != nil {
		return Process{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE public.governance_process_instances SET current_node=$2,status=$3,context=$4::jsonb,updated_at=now() WHERE id=$1::uuid`, p.ID, p.CurrentNode, p.Status, string(ctxJSON)); err != nil {
		return Process{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,from_node,to_node,command,metadata) VALUES($1::uuid,'transition_resolved',$2,$3,$4,$5,$6::jsonb)`, p.ID, actor, from, p.CurrentNode, command, string(ctxJSON)); err != nil {
		return Process{}, err
	}
	if p.Status == "completed" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO public.governance_process_events(process_id,event_type,actor_id,from_node,to_node,command,metadata) VALUES($1::uuid,'process_completed',$2,$3,$4,$5,'{}'::jsonb)`, p.ID, actor, from, p.CurrentNode, command); err != nil {
			return Process{}, err
		}
	}
	p.UpdatedAt = time.Now().UTC()
	if err = tx.Commit(); err != nil {
		return Process{}, err
	}
	return p, nil
}

// enforceRegistryProcessOperation makes the Registry decision authoritative
// for a pinned, existing process operation. The legacy result is recorded only
// for parity; it cannot grant access when the Registry denies or is indeterminate.
func (s *GraphStore) enforceRegistryProcessOperation(ctx context.Context, process Process, actor, operation, resource string, attributes map[string]any, legacyOutcome, legacyGate, legacyReason string) error {
	request := GovernanceRegistryAuthorizationRequest{
		ActorID: actor, Process: process, Operation: operation, Resource: resource,
		LegacyOutcome: legacyOutcome, LegacyGate: legacyGate, LegacyReason: legacyReason,
		RequestID:  fmt.Sprintf("governance-enforcement:%d:%s:%s", time.Now().UTC().UnixNano(), process.ID, operation),
		Attributes: attributes,
	}
	var registryDecision GovernanceRegistryAuthorizationDecision
	var registryErr error
	if s == nil || s.RegistryAuthorizer == nil {
		registryErr = fmt.Errorf("Governance Registry authorizer is not configured")
	} else {
		registryDecision, registryErr = s.RegistryAuthorizer.AuthorizeGovernanceOperation(ctx, request)
	}
	if err := s.ObserveRegistryDecision(ctx, request, registryDecision, registryErr); err != nil {
		return fmt.Errorf("Governance Registry enforcement failed closed: %w", err)
	}
	if err := governanceRegistryEnforcementError(registryDecision, registryErr); err != nil {
		return err
	}
	return nil
}

func governanceRegistryEnforcementError(decision GovernanceRegistryAuthorizationDecision, registryErr error) error {
	if registryErr != nil {
		return fmt.Errorf("Governance Registry evaluation failed closed: %w", registryErr)
	}
	switch decision.Outcome {
	case GovernanceAuthorizationAllowed:
		return nil
	case GovernanceAuthorizationNotAllowed:
		return fmt.Errorf("Governance Registry denied operation: %s", decision.Rationale)
	case GovernanceAuthorizationIndeterminate:
		return fmt.Errorf("Governance Registry decision is indeterminate; operation denied: %s", decision.Rationale)
	default:
		return fmt.Errorf("Governance Registry returned invalid authorization outcome %q", decision.Outcome)
	}
}

// analysis is a reserved Governance namespace. It may only be changed
// by the explicit Owner decision operation, never through generic context.
func validateProcessContextInput(input map[string]any) error {
	if input == nil {
		return nil
	}
	if _, exists := input["analysis"]; exists {
		return fmt.Errorf("analysis context is reserved; use the explicit analysis decision operation")
	}
	if _, exists := input["analysis.approved"]; exists {
		return fmt.Errorf("analysis.approved cannot be supplied through generic process context")
	}
	return nil
}

func (s *GraphStore) GetProcess(ctx context.Context, id string) (Process, error) {
	if s == nil || s.DB == nil {
		return Process{}, fmt.Errorf("governance database is not configured")
	}
	var p Process
	var raw []byte
	err := s.DB.QueryRowContext(ctx, `SELECT id::text,graph_type,graph_id,graph_version,COALESCE(organization_graph_id,''),COALESCE(organization_version,0),COALESCE(policy_graph_id,''),COALESCE(policy_version,0),current_node,status,context,created_by,created_at,updated_at FROM public.governance_process_instances WHERE id=$1::uuid`, id).Scan(&p.ID, &p.GraphType, &p.GraphID, &p.GraphVersion, &p.OrganizationGraphID, &p.OrganizationVersion, &p.PolicyGraphID, &p.PolicyVersion, &p.CurrentNode, &p.Status, &raw, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Process{}, ErrProcessNotFound
	}
	if err != nil {
		return Process{}, err
	}
	if err = json.Unmarshal(raw, &p.Context); err != nil {
		return Process{}, err
	}
	return p, nil
}
