package iac

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sisflow/learning-module/internal/governance"
)

type PostgresSnapshotStore struct {
	DB             *sql.DB
	GraphStore     *governance.GraphStore
	Operations     OperationSource
	OrgGraphID     string
	PolicyGraphID  string
	SystemSubjects []Subject
}

func NewPostgresSnapshotStore(db *sql.DB, orgGraphID, policyGraphID string) *PostgresSnapshotStore {
	return &PostgresSnapshotStore{
		DB: db, GraphStore: governance.NewGraphStore(db),
		Operations: GovernanceCommandRegistrySource{Registry: governance.DefaultCommands()},
		OrgGraphID: orgGraphID, PolicyGraphID: policyGraphID,
	}
}

func (s *PostgresSnapshotStore) LoadSnapshot(ctx context.Context) (Snapshot, error) {
	if s == nil || s.DB == nil {
		return Snapshot{}, errors.New("IAC PostgreSQL database is not configured")
	}
	orgVersion, err := latestPublishedVersion(ctx, s.DB, "organization", s.OrgGraphID)
	if err != nil {
		return Snapshot{}, err
	}
	policyVersion, err := latestPublishedVersion(ctx, s.DB, "policy", s.PolicyGraphID)
	if err != nil {
		return Snapshot{}, err
	}
	return s.LoadPinnedSnapshot(ctx, GraphVersionSelection{
		OrganizationGraphID: s.OrgGraphID, OrganizationVersion: orgVersion,
		PolicyGraphID: s.PolicyGraphID, PolicyVersion: policyVersion,
	})
}

func (s *PostgresSnapshotStore) LoadPinnedSnapshot(ctx context.Context, selection GraphVersionSelection) (Snapshot, error) {
	if s == nil || s.DB == nil || s.GraphStore == nil {
		return Snapshot{}, errors.New("IAC PostgreSQL graph store is not configured")
	}
	orgDoc, orgStatus, err := s.GraphStore.Get(ctx, governance.GraphOrganization, selection.OrganizationGraphID, selection.OrganizationVersion)
	if err != nil {
		return Snapshot{}, fmt.Errorf("load pinned Organization Graph: %w", err)
	}
	policyDoc, policyStatus, err := s.GraphStore.Get(ctx, governance.GraphPolicy, selection.PolicyGraphID, selection.PolicyVersion)
	if err != nil {
		return Snapshot{}, fmt.Errorf("load pinned Policy Graph: %w", err)
	}
	if orgStatus != "published" || policyStatus != "published" {
		return Snapshot{}, errors.New("IAC requires published Organization and Policy Graph versions")
	}
	var org governance.OrganizationGraph
	var policy governance.PolicyGraph
	if err := json.Unmarshal(orgDoc.Definition, &org); err != nil {
		return Snapshot{}, fmt.Errorf("decode Organization Graph: %w", err)
	}
	if err := json.Unmarshal(policyDoc.Definition, &policy); err != nil {
		return Snapshot{}, fmt.Errorf("decode Policy Graph: %w", err)
	}
	return BuildSnapshotWithOperationSource(org, policy, s.Operations, s.SystemSubjects)
}

func latestPublishedVersion(ctx context.Context, db *sql.DB, graphType, graphID string) (int, error) {
	var version int
	err := db.QueryRowContext(ctx, `
		SELECT version
		FROM public.governance_graph_definitions
		WHERE graph_type=$1 AND graph_id=$2 AND status='published'
		ORDER BY version DESC LIMIT 1`, graphType, graphID).Scan(&version)
	if err != nil {
		return 0, fmt.Errorf("resolve latest published %s graph %q: %w", graphType, graphID, err)
	}
	return version, nil
}

// PostgresRolePermissionSource preserves ai_roles.permissions as the existing
// additional AI-role allowlist. It can only further restrict Policy Graph grants.
type PostgresRolePermissionSource struct{ DB *sql.DB }

func (s PostgresRolePermissionSource) PermissionsForRole(ctx context.Context, roleID string) ([]string, error) {
	if s.DB == nil {
		return nil, errors.New("AI role catalog database is not configured")
	}
	var raw []byte
	err := s.DB.QueryRowContext(ctx, `
		SELECT permissions FROM public.ai_roles
		WHERE role_id=$1 AND enabled=true`, roleID).Scan(&raw)
	if err != nil {
		return nil, fmt.Errorf("load AI role %q allowlist: %w", roleID, err)
	}
	var permissions []string
	if err := json.Unmarshal(raw, &permissions); err != nil {
		return nil, fmt.Errorf("decode AI role %q permissions: %w", roleID, err)
	}
	return permissions, nil
}

// PostgresRoleAssignmentStore changes Organization Graph only by creating and
// publishing a new immutable graph version. Existing process-pinned versions
// are never edited.
type PostgresRoleAssignmentStore struct {
	DB         *sql.DB
	GraphStore *governance.GraphStore
	GraphID    string
}

func NewPostgresRoleAssignmentStore(db *sql.DB, graphID string) *PostgresRoleAssignmentStore {
	return &PostgresRoleAssignmentStore{DB: db, GraphStore: governance.NewGraphStore(db), GraphID: graphID}
}
func (s *PostgresRoleAssignmentStore) LoadOrganization(ctx context.Context) (governance.OrganizationGraph, error) {
	if s == nil || s.DB == nil || s.GraphStore == nil {
		return governance.OrganizationGraph{}, errors.New("IAC role assignment database is not configured")
	}
	version, err := latestPublishedVersion(ctx, s.DB, "organization", s.GraphID)
	if err != nil {
		return governance.OrganizationGraph{}, err
	}
	doc, status, err := s.GraphStore.Get(ctx, governance.GraphOrganization, s.GraphID, version)
	if err != nil {
		return governance.OrganizationGraph{}, err
	}
	if status != "published" {
		return governance.OrganizationGraph{}, errors.New("active Organization Graph is not published")
	}
	var org governance.OrganizationGraph
	if err := json.Unmarshal(doc.Definition, &org); err != nil {
		return governance.OrganizationGraph{}, err
	}
	return org, nil
}
func (s *PostgresRoleAssignmentStore) SaveOrganizationVersion(ctx context.Context, org governance.OrganizationGraph, actor string) error {
	if s == nil || s.DB == nil || s.GraphStore == nil {
		return errors.New("IAC role assignment database is not configured")
	}
	if org.ID != s.GraphID {
		return fmt.Errorf("Organization Graph ID mismatch: %q", org.ID)
	}
	definition, err := json.Marshal(org)
	if err != nil {
		return err
	}
	doc := governance.Document{
		ContractVersion: governance.ContractVersion, GraphType: governance.GraphOrganization,
		ID: org.ID, Version: org.Version, Definition: definition,
	}
	if err := s.GraphStore.SaveDraft(ctx, doc, actor); err != nil {
		return fmt.Errorf("save new Organization Graph version: %w", err)
	}
	if err := s.GraphStore.Publish(ctx, governance.GraphOrganization, org.ID, org.Version, actor); err != nil {
		return fmt.Errorf("publish new Organization Graph version: %w", err)
	}
	return nil
}

// PostgresDomainObjectResolver verifies actual Governance object existence;
// it never treats a caller-provided type/id pair as proof that an object exists.
type PostgresIACObjectResolver struct {
	Snapshots SnapshotSource
	Domain    PostgresDomainObjectResolver
}

// ResolveObject routes identity objects to the Organization Graph snapshot and
// domain objects directly to their owning PostgreSQL tables. Domain checks do
// not load the latest graph snapshot, so a process-pinned authorization cannot
// be affected by an unrelated newer publication.
func (r PostgresIACObjectResolver) ResolveObject(ctx context.Context, ref ObjectRef) (Object, error) {
	switch ref.Type {
	case "subject", "role", "role_assignment":
		return (SnapshotObjectResolver{Snapshots: r.Snapshots}).ResolveObject(ctx, ref)
	default:
		return r.Domain.ResolveDomainObject(ctx, ref)
	}
}

type PostgresDomainObjectResolver struct{ DB *sql.DB }

// ResolveObject adapts the authoritative PostgreSQL domain resolver directly.
// It intentionally avoids loading the latest graph snapshot merely to resolve
// a process object; authorization itself uses the process-pinned snapshot.
func (r PostgresDomainObjectResolver) ResolveObject(ctx context.Context, ref ObjectRef) (Object, error) {
	return r.ResolveDomainObject(ctx, ref)
}

func (r PostgresDomainObjectResolver) ResolveDomainObject(ctx context.Context, ref ObjectRef) (Object, error) {
	if r.DB == nil {
		return Object{}, ErrObjectNotFound
	}
	var status string
	var query string
	switch ref.Type {
	case "workflow":
		query = `SELECT status FROM public.governance_process_instances WHERE id::text=$1`
		err := r.DB.QueryRowContext(ctx, query, ref.ID).Scan(&status)
		if err == nil {
			return Object{Ref: ref, Attributes: map[string]any{"status": status, "object_kind": "process"}}, nil
		}
		// workflow.start targets a published workflow definition rather than an
		// already-created process instance.
		err = r.DB.QueryRowContext(ctx, `
			SELECT status FROM public.governance_graph_definitions
			WHERE graph_type='workflow' AND graph_id=$1 AND status='published'
			ORDER BY version DESC LIMIT 1`, ref.ID).Scan(&status)
		if err != nil {
			return Object{}, fmt.Errorf("%w: workflow %q: %v", ErrObjectNotFound, ref.ID, err)
		}
		return Object{Ref: ref, Attributes: map[string]any{"status": status, "object_kind": "workflow_definition"}}, nil
	case "assignment":
		query = `SELECT status FROM public.governance_assignments WHERE id=$1`
	case "directive":
		query = `SELECT status FROM public.governance_directives WHERE id=$1`
	case "conversation":
		query = `SELECT status FROM public.ai_conversations WHERE id=$1`
	case "conversation_message":
		query = `SELECT 'recorded' FROM public.ai_conversation_messages WHERE id=$1`
	case "memory":
		query = `SELECT status FROM public.ai_memories WHERE id=$1`
	case "intervention":
		query = `SELECT status FROM public.ai_interventions WHERE id=$1`
	case "governance_interaction":
		if ref.ID == "runtime" {
			var exists bool
			if err := r.DB.QueryRowContext(ctx, `SELECT to_regclass('public.governance_interactions') IS NOT NULL`).Scan(&exists); err != nil || !exists {
				if err != nil {
					return Object{}, err
				}
				return Object{}, ErrObjectNotFound
			}
			return Object{Ref: ref, Attributes: map[string]any{"object_kind": "governance_interaction_runtime"}}, nil
		}
		query = `SELECT status FROM public.governance_interactions WHERE id=$1`
	case "notification":
		query = `SELECT status FROM public.notifications WHERE id=$1`
	case "policy_decision":
		query = `SELECT 'recorded' FROM public.policy_decisions WHERE id=$1`
	case "policy_document":
		parts := strings.SplitN(ref.ID, "@", 2)
		if len(parts) != 2 {
			return Object{}, fmt.Errorf("policy_document object ID must be policy_id@version")
		}
		query = `SELECT status FROM public.policy_registry_documents WHERE policy_id=$1 AND version=$2`
		err := r.DB.QueryRowContext(ctx, query, parts[0], parts[1]).Scan(&status)
		if err != nil {
			return Object{}, fmt.Errorf("%w: policy document %q: %v", ErrObjectNotFound, ref.ID, err)
		}
		return Object{Ref: ref, Attributes: map[string]any{"status": status}}, nil
	default:
		return Object{}, ErrObjectNotFound
	}
	err := r.DB.QueryRowContext(ctx, query, ref.ID).Scan(&status)
	if err != nil {
		return Object{}, fmt.Errorf("%w: %s %q: %v", ErrObjectNotFound, ref.Type, ref.ID, err)
	}
	return Object{Ref: ref, Attributes: map[string]any{"status": status}}, nil
}

type PostgresAuditWriter struct{ DB *sql.DB }

func (w PostgresAuditWriter) WriteAccessDecision(ctx context.Context, decision AccessDecision) error {
	if w.DB == nil {
		return errors.New("IAC audit database is not configured")
	}
	payload, err := json.Marshal(decision)
	if err != nil {
		return err
	}
	_, err = w.DB.ExecContext(ctx, `
		INSERT INTO public.iac_access_decisions
		(subject_id, operation_id, object_type, object_id, effect, privilege_id, policy_rule_id,
		 organization_graph_id, organization_version, policy_graph_id, policy_version, reason, decision)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),NULLIF($7,''),NULLIF($8,''),NULLIF($9,0),NULLIF($10,''),NULLIF($11,0),$12,$13::jsonb)`,
		decision.SubjectID, decision.OperationID, decision.Object.Type, decision.Object.ID, string(decision.Effect),
		decision.PrivilegeID, decision.PolicyRuleID, decision.OrganizationGraph, decision.OrganizationVersion,
		decision.PolicyGraph, decision.PolicyVersion, decision.Reason, string(payload))
	if err != nil {
		return fmt.Errorf("persist IAC access decision: %w", err)
	}
	return nil
}
