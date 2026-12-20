package iac

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sisflow/learning-module/internal/governance"
)

type DecisionEffect string

const (
	EffectAllow         DecisionEffect = "allow"
	EffectDeny          DecisionEffect = "deny"
	EffectIndeterminate DecisionEffect = "indeterminate"
)

type Subject struct {
	ID          string
	Kind        string
	DisplayName string
	Status      string
	Attributes  map[string]any
	Roles       []string
}

type ObjectType struct {
	ID          string
	Description string
	Source      string
}

type ObjectRef struct {
	Type  string
	ID    string
	Scope string
}

func (o ObjectRef) Resource() string {
	if o.Type == "" || o.ID == "" {
		return ""
	}
	return o.Type + "." + o.ID
}

type Object struct {
	Ref        ObjectRef
	Attributes map[string]any
}

type Operation struct {
	ID             string `json:"id"`
	Description    string `json:"description"`
	ExecutionState string `json:"execution_state,omitempty"`
	Source         string `json:"source,omitempty"`
}

type Privilege struct {
	ID          string
	RoleID      string
	OperationID string
	Resource    string
	Effect      string
	Priority    int
	TargetRole  string
	TargetKind  string
	Conditions  []governance.PolicyCondition
	SourceRule  string
}

type RolePrivilege struct {
	RoleID      string
	PrivilegeID string
}

type AccessContext struct {
	// Resource is the policy resource being authorized. It may differ from Object
	// when an operation creates a new object but is authorized against an
	// existing process (for example directive.issue).
	Resource            string
	Attributes          map[string]any
	TargetSubjectID     string
	OrganizationGraphID string
	OrganizationVersion int
	PolicyGraphID       string
	PolicyVersion       int
}

type AccessRequest struct {
	Operation Operation
	Object    ObjectRef
	Context   AccessContext
}

type AccessDecision struct {
	Effect              DecisionEffect `json:"effect"`
	SubjectID           string         `json:"subject_id"`
	SubjectRoles        []string       `json:"subject_roles,omitempty"`
	OperationID         string         `json:"operation_id"`
	Object              ObjectRef      `json:"object"`
	PrivilegeID         string         `json:"privilege_id,omitempty"`
	PolicyRuleID        string         `json:"policy_rule_id,omitempty"`
	OrganizationGraph   string         `json:"organization_graph,omitempty"`
	OrganizationVersion int            `json:"organization_version,omitempty"`
	PolicyGraph         string         `json:"policy_graph,omitempty"`
	PolicyVersion       int            `json:"policy_version,omitempty"`
	Reason              string         `json:"reason"`
}

type IdentitySource interface {
	// ResolveSubjectID must use server-authenticated context, never request JSON.
	ResolveSubjectID(context.Context) (string, error)
}

type trustedSubjectContextKey struct{}

// WithTrustedSubjectID is for trusted server middleware/runtime only. Never
// call it with an ID copied from request JSON or a tool argument.
func WithTrustedSubjectID(ctx context.Context, subjectID string) context.Context {
	return context.WithValue(ctx, trustedSubjectContextKey{}, subjectID)
}

type ContextIdentitySource struct{}

func (ContextIdentitySource) ResolveSubjectID(ctx context.Context) (string, error) {
	subjectID, _ := ctx.Value(trustedSubjectContextKey{}).(string)
	if subjectID == "" {
		return "", ErrIdentityUnavailable
	}
	return subjectID, nil
}

type SnapshotSource interface {
	LoadSnapshot(context.Context) (Snapshot, error)
}

type GraphVersionSelection struct {
	OrganizationGraphID string
	OrganizationVersion int
	PolicyGraphID       string
	PolicyVersion       int
}

type PinnedSnapshotSource interface {
	LoadPinnedSnapshot(context.Context, GraphVersionSelection) (Snapshot, error)
}

type RolePermissionSource interface {
	// AI role permissions are an additional allowlist, not a grant source.
	PermissionsForRole(context.Context, string) ([]string, error)
}

type ObjectResolver interface {
	ResolveObject(context.Context, ObjectRef) (Object, error)
}

type AuditWriter interface {
	WriteAccessDecision(context.Context, AccessDecision) error
}

type RoleAssignmentStore interface {
	LoadOrganization(context.Context) (governance.OrganizationGraph, error)
	SaveOrganizationVersion(context.Context, governance.OrganizationGraph, string) error
}

type Snapshot struct {
	Organization    governance.OrganizationGraph
	Policy          governance.PolicyGraph
	Subjects        []Subject
	Roles           []governance.Role
	RoleAssignments []governance.RoleAssignment
	ObjectTypes     []ObjectType
	Operations      []Operation
	Privileges      []Privilege
	RolePrivileges  []RolePrivilege
}

var (
	ErrIdentityUnavailable    = errors.New("trusted identity is unavailable")
	ErrSubjectNotFound        = errors.New("subject not found")
	ErrObjectNotFound         = errors.New("object not found")
	ErrOperationNotRegistered = errors.New("operation is not registered")
)

func validIdentifier(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func validateObjectRef(ref ObjectRef) error {
	if !validIdentifier(ref.Type) || !validIdentifier(ref.ID) {
		return fmt.Errorf("object reference requires valid type and id")
	}
	return nil
}
