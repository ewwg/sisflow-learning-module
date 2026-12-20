package iac

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/sisflow/learning-module/internal/governance"
)

// GovernanceAuthorizer adapts the standalone IAC evaluator to Governance's
// dependency-neutral contract. Identity is copied into the private trusted
// context only from Governance's server-resolved actor argument.
type GovernanceAuthorizer struct{ Service *Service }

func NewPostgresGovernanceAuthorizer(db *sql.DB, organizationGraphID, policyGraphID string) (*GovernanceAuthorizer, error) {
	if db == nil {
		return nil, fmt.Errorf("IAC requires a PostgreSQL database")
	}
	snapshots := &PostgresSnapshotStore{DB: db, GraphStore: governance.NewGraphStore(db), Operations: GovernanceCommandRegistrySource{Registry: governance.DefaultCommands()}, OrgGraphID: organizationGraphID, PolicyGraphID: policyGraphID}
	service := &Service{
		Identity:        ContextIdentitySource{},
		Snapshots:       snapshots,
		Objects:         PostgresIACObjectResolver{Snapshots: snapshots, Domain: PostgresDomainObjectResolver{DB: db}},
		Audit:           PostgresAuditWriter{DB: db},
		RolePermissions: PostgresRolePermissionSource{DB: db},
	}
	return &GovernanceAuthorizer{Service: service}, nil
}

// VerifySchema fails startup early rather than allowing an authorization
// decision to proceed without its mandatory append-only audit record.
func (a *GovernanceAuthorizer) VerifySchema(ctx context.Context, db *sql.DB) error {
	if a == nil || a.Service == nil || db == nil {
		return fmt.Errorf("IAC PostgreSQL authorizer is not configured")
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.iac_access_decisions') IS NOT NULL AND EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid=to_regclass('public.iac_access_decisions') AND tgname='trg_iac_access_decisions_append_only' AND NOT tgisinternal)`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("IAC audit schema or append-only trigger is missing; apply db/migrations/20261220_01_iac_access_decisions.sql")
	}
	return nil
}

func (a *GovernanceAuthorizer) AuthorizeGovernance(ctx context.Context, request governance.IACAccessRequest) (governance.IACAccessDecision, error) {
	if a == nil || a.Service == nil {
		return governance.IACAccessDecision{}, fmt.Errorf("IAC service is not configured")
	}
	if strings.TrimSpace(request.SubjectID) == "" || strings.TrimSpace(request.OperationID) == "" || strings.TrimSpace(request.ObjectType) == "" || strings.TrimSpace(request.ObjectID) == "" {
		return governance.IACAccessDecision{}, fmt.Errorf("IAC request is missing server-resolved identity, operation or object")
	}
	ctx = WithTrustedSubjectID(ctx, request.SubjectID)
	decision, err := a.Service.Authorize(ctx, AccessRequest{
		Operation: Operation{ID: request.OperationID},
		Object:    ObjectRef{Type: request.ObjectType, ID: request.ObjectID, Scope: request.Resource},
		Context: AccessContext{
			Resource: request.Resource, Attributes: request.Attributes, TargetSubjectID: request.TargetSubjectID,
			OrganizationGraphID: request.OrganizationGraphID, OrganizationVersion: request.OrganizationVersion,
			PolicyGraphID: request.PolicyGraphID, PolicyVersion: request.PolicyVersion,
		},
	})
	if err != nil {
		return governance.IACAccessDecision{}, err
	}
	return governance.IACAccessDecision{Allowed: decision.Effect == EffectAllow, Effect: string(decision.Effect), Reason: decision.Reason}, nil
}
