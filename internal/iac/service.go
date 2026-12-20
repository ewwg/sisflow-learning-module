package iac

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/sisflow/learning-module/internal/governance"
)

type Service struct {
	Identity        IdentitySource
	Snapshots       SnapshotSource
	Objects         ObjectResolver
	Audit           AuditWriter
	Roles           RoleAssignmentStore
	RolePermissions RolePermissionSource
	Catalog         *CatalogRegistry
}

func (s *Service) Authorize(ctx context.Context, req AccessRequest) (decision AccessDecision, err error) {
	decision = AccessDecision{Effect: EffectIndeterminate, OperationID: req.Operation.ID, Object: req.Object, Reason: "authorization not evaluated"}
	var audit AuditWriter
	if s != nil {
		audit = s.Audit
	}
	defer func() {
		if audit != nil {
			if auditErr := audit.WriteAccessDecision(ctx, decision); auditErr != nil && err == nil {
				err = fmt.Errorf("write IAC access audit: %w", auditErr)
			}
		}
	}()
	if s == nil || s.Identity == nil || s.Snapshots == nil || s.Objects == nil {
		decision.Reason = "IAC is not fully configured"
		return decision, nil
	}
	if err = validateObjectRef(req.Object); err != nil {
		decision.Effect, decision.Reason = EffectDeny, err.Error()
		return decision, nil
	}
	subjectID, identityErr := s.Identity.ResolveSubjectID(ctx)
	if identityErr != nil || subjectID == "" {
		decision.Reason = ErrIdentityUnavailable.Error()
		return decision, nil
	}
	decision.SubjectID = subjectID
	var snapshot Snapshot
	var loadErr error
	selection := GraphVersionSelection{
		OrganizationGraphID: req.Context.OrganizationGraphID,
		OrganizationVersion: req.Context.OrganizationVersion,
		PolicyGraphID:       req.Context.PolicyGraphID,
		PolicyVersion:       req.Context.PolicyVersion,
	}
	if selection.OrganizationVersion != 0 || selection.PolicyVersion != 0 {
		if selection.OrganizationVersion < 1 || selection.PolicyVersion < 1 || selection.OrganizationGraphID == "" || selection.PolicyGraphID == "" {
			decision.Reason = "pinned access context requires both graph IDs and positive versions"
			return decision, nil
		}
		pinned, ok := s.Snapshots.(PinnedSnapshotSource)
		if !ok {
			decision.Reason = "snapshot source does not support pinned graph versions"
			return decision, nil
		}
		snapshot, loadErr = pinned.LoadPinnedSnapshot(ctx, selection)
	} else {
		snapshot, loadErr = s.Snapshots.LoadSnapshot(ctx)
	}
	if loadErr != nil {
		decision.Reason = "load identity and access snapshot: " + loadErr.Error()
		return decision, nil
	}
	decision.OrganizationGraph, decision.OrganizationVersion = snapshot.Organization.ID, snapshot.Organization.Version
	decision.PolicyGraph, decision.PolicyVersion = snapshot.Policy.ID, snapshot.Policy.Version

	var subject *Subject
	for i := range snapshot.Subjects {
		if snapshot.Subjects[i].ID == subjectID {
			subject = &snapshot.Subjects[i]
			break
		}
	}
	if subject == nil || subject.Status != "active" {
		decision.Effect, decision.Reason = EffectDeny, ErrSubjectNotFound.Error()
		return decision, nil
	}
	resource := strings.TrimSpace(req.Context.Resource)
	if resource == "" {
		resource = req.Object.Resource()
	}
	if resource == "" {
		decision.Effect, decision.Reason = EffectDeny, "authorization resource is required"
		return decision, nil
	}
	effectiveRoles := activeRolesForSubject(snapshot.Organization, subjectID, resource)
	if len(effectiveRoles) == 0 {
		decision.Effect, decision.Reason = EffectDeny, "subject has no active role assignment for this object scope"
		return decision, nil
	}
	decision.SubjectRoles = append([]string(nil), effectiveRoles...)
	sort.Strings(decision.SubjectRoles)

	registered := false
	for _, op := range snapshot.Operations {
		if op.ID == req.Operation.ID {
			registered = true
			break
		}
	}
	if !registered && (s.Catalog == nil || !s.Catalog.ContainsOperation(req.Operation.ID)) {
		decision.Effect, decision.Reason = EffectDeny, ErrOperationNotRegistered.Error()
		return decision, nil
	}
	objectTypeRegistered := false
	for _, objectType := range snapshot.ObjectTypes {
		if objectType.ID == req.Object.Type {
			objectTypeRegistered = true
			break
		}
	}
	if !objectTypeRegistered && (s.Catalog == nil || !s.Catalog.ContainsObjectType(req.Object.Type)) {
		decision.Effect, decision.Reason = EffectDeny, "object type is not registered in IAC"
		return decision, nil
	}
	object, objectErr := s.Objects.ResolveObject(ctx, req.Object)
	if objectErr != nil {
		decision.Effect, decision.Reason = EffectDeny, ErrObjectNotFound.Error()
		return decision, nil
	}
	if object.Ref.Type != req.Object.Type || object.Ref.ID != req.Object.ID {
		decision.Effect, decision.Reason = EffectDeny, "object resolver returned a different object"
		return decision, nil
	}
	attributes := make(map[string]any, len(req.Context.Attributes)+2)
	for key, value := range req.Context.Attributes {
		attributes[key] = value
	}
	// Identity facts are always reconstructed from the server-resolved
	// subject/target. Caller-supplied maps cannot spoof actor or target claims.
	delete(attributes, "actor")
	delete(attributes, "target")
	attributes["actor"] = map[string]any{"id": subject.ID, "kind": subject.Kind}
	targetKind := ""
	targetRoles := []string(nil)
	if req.Context.TargetSubjectID != "" {
		var target *Subject
		for i := range snapshot.Subjects {
			if snapshot.Subjects[i].ID == req.Context.TargetSubjectID {
				target = &snapshot.Subjects[i]
				break
			}
		}
		if target == nil || target.Status != "active" {
			decision.Effect, decision.Reason = EffectDeny, "target subject is missing or inactive"
			return decision, nil
		}
		targetKind = target.Kind
		targetRoles = activeRolesForSubject(snapshot.Organization, target.ID, resource)
		attributes["target"] = map[string]any{"id": target.ID, "kind": target.Kind, "roles": targetRoles}
	}
	// The AI role catalog remains an additional allowlist. It can restrict a
	// Policy Graph grant, but it can never create one.
	if subject.Kind == "agent" {
		if s.RolePermissions == nil {
			decision.Effect, decision.Reason = EffectIndeterminate, "AI role permission allowlist source is not configured"
			return decision, nil
		}
		allowlisted := false
		for _, roleID := range effectiveRoles {
			allowed, permissionErr := s.RolePermissions.PermissionsForRole(ctx, roleID)
			if permissionErr != nil {
				decision.Effect, decision.Reason = EffectIndeterminate, "load AI role permission allowlist: "+permissionErr.Error()
				return decision, nil
			}
			if contains(allowed, req.Operation.ID) {
				allowlisted = true
			}
		}
		if !allowlisted {
			decision.Effect, decision.Reason = EffectDeny, "AI role permission allowlist does not include operation for any active role"
			return decision, nil
		}
	}
	bestPriority := -int(^uint(0)>>1) - 1
	bestEffect, bestID := "", ""
	principalRoles := map[string]bool{}
	for _, role := range effectiveRoles {
		principalRoles[role] = true
	}
	for _, privilege := range snapshot.Privileges {
		if privilege.OperationID != req.Operation.ID {
			continue
		}
		if privilege.RoleID != "*" && !principalRoles[privilege.RoleID] {
			continue
		}
		if !resourceMatches(privilege.Resource, resource) {
			continue
		}
		if privilege.TargetKind != "" && privilege.TargetKind != targetKind {
			continue
		}
		if privilege.TargetRole != "" && !contains(targetRoles, privilege.TargetRole) {
			continue
		}
		if !conditionsMatch(privilege.Conditions, attributes) {
			continue
		}
		if privilege.Priority > bestPriority {
			bestPriority, bestEffect, bestID = privilege.Priority, privilege.Effect, privilege.ID
		} else if privilege.Priority == bestPriority && privilege.Effect == "deny" {
			bestEffect, bestID = "deny", privilege.ID
		}
	}
	switch bestEffect {
	case "allow":
		decision.Effect, decision.PrivilegeID, decision.PolicyRuleID = EffectAllow, bestID, bestID
		decision.Reason = "matched explicit Policy Graph allow rule"
	case "deny":
		decision.Effect, decision.PrivilegeID, decision.PolicyRuleID = EffectDeny, bestID, bestID
		decision.Reason = "matched explicit Policy Graph deny rule"
	default:
		decision.Effect, decision.Reason = EffectDeny, "default deny: no matching role privilege"
	}
	return decision, nil
}

func (s *Service) AssignRole(ctx context.Context, participantID, roleID, scope, actorID string) error {
	return s.changeRoleAssignment(ctx, participantID, roleID, scope, actorID, true)
}
func (s *Service) RevokeRole(ctx context.Context, participantID, roleID, scope, actorID string) error {
	return s.changeRoleAssignment(ctx, participantID, roleID, scope, actorID, false)
}

// Role changes are immutable Organization Graph revisions. They are guarded by
// the same access evaluator; absent identity.role.assign/revoke policy grants
// means nobody is silently granted role-management authority.
func (s *Service) changeRoleAssignment(ctx context.Context, participantID, roleID, scope, actorID string, assign bool) error {
	if s == nil || s.Roles == nil {
		return fmt.Errorf("IAC role assignment store is not configured")
	}
	if s.Identity == nil {
		return ErrIdentityUnavailable
	}
	trustedActor, err := s.Identity.ResolveSubjectID(ctx)
	if err != nil || trustedActor == "" || trustedActor != actorID {
		return fmt.Errorf("role change actor is not the trusted caller")
	}
	op := "identity.role.revoke"
	if assign {
		op = "identity.role.assign"
	}
	snapshot, err := s.Snapshots.LoadSnapshot(ctx)
	if err != nil {
		return err
	}
	// Assignment targets an existing subject; revocation targets the exact
	// immutable role-assignment record, including its scope.
	objectType, objectID := "subject", participantID
	if !assign {
		objectType = "role_assignment"
		objectID = ""
		for _, assignment := range snapshot.Organization.RoleAssignments {
			if assignment.ParticipantID == participantID && assignment.RoleID == roleID &&
				assignment.Scope == scope && assignment.Status == "active" {
				objectID = assignment.ID
				break
			}
		}
		if objectID == "" {
			return fmt.Errorf("active role assignment not found")
		}
	}
	ref := ObjectRef{Type: objectType, ID: objectID}
	if scope != "" {
		ref.Scope = scope
	}
	decision, err := s.Authorize(ctx, AccessRequest{Operation: Operation{ID: op}, Object: ref, Context: AccessContext{TargetSubjectID: participantID, Attributes: map[string]any{"role_change": map[string]any{"role_id": roleID, "scope": scope}}}})
	if err != nil {
		return err
	}
	if decision.Effect != EffectAllow {
		return fmt.Errorf("IAC denied %s: %s", op, decision.Reason)
	}
	org := snapshot.Organization
	participantExists, roleExists := false, false
	for _, p := range org.Participants {
		if p.ID == participantID {
			participantExists = true
			break
		}
	}
	for _, r := range org.Roles {
		if r.ID == roleID {
			roleExists = true
			break
		}
	}
	if !participantExists || !roleExists {
		return fmt.Errorf("unknown participant or role")
	}
	found := -1
	for i, a := range org.RoleAssignments {
		if a.ParticipantID == participantID && a.RoleID == roleID && a.Scope == scope && a.Status == "active" {
			found = i
			break
		}
	}
	if assign {
		if found >= 0 {
			return fmt.Errorf("role assignment already active")
		}
		org.RoleAssignments = append(org.RoleAssignments, governance.RoleAssignment{
			ID:            fmt.Sprintf("iac-%s-%s-v%d", participantID, roleID, org.Version+1),
			ParticipantID: participantID, RoleID: roleID, Scope: scope, Status: "active",
		})
	} else {
		if found < 0 {
			return fmt.Errorf("active role assignment not found")
		}
		org.RoleAssignments[found].Status = "inactive"
	}
	org.Version++
	return s.Roles.SaveOrganizationVersion(ctx, org, trustedActor)
}

func activeRolesForSubject(org governance.OrganizationGraph, subjectID, resource string) []string {
	roles := make([]string, 0)
	roleExists := make(map[string]bool, len(org.Roles))
	for _, role := range org.Roles {
		roleExists[role.ID] = true
	}
	for _, assignment := range org.RoleAssignments {
		if assignment.ParticipantID != subjectID || assignment.Status != "active" || !roleExists[assignment.RoleID] {
			continue
		}
		if assignment.Scope != "" && !resourceMatches(assignment.Scope, resource) {
			continue
		}
		roles = append(roles, assignment.RoleID)
	}
	sort.Strings(roles)
	return roles
}

func resourceMatches(pattern, value string) bool {
	if pattern == "*" || pattern == value {
		return true
	}
	if strings.HasSuffix(pattern, ".*") {
		return strings.HasPrefix(value, strings.TrimSuffix(pattern, "*"))
	}
	return false
}
func contains(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}
func conditionsMatch(conditions []governance.PolicyCondition, attrs map[string]any) bool {
	for _, c := range conditions {
		value, ok := lookupPath(attrs, c.Path)
		switch c.Operator {
		case "exists":
			if !ok {
				return false
			}
		case "equals":
			if !ok || fmt.Sprint(value) != fmt.Sprint(c.Value) {
				return false
			}
		case "not_equals":
			if !ok || fmt.Sprint(value) == fmt.Sprint(c.Value) {
				return false
			}
		default:
			return false
		}
	}
	return true
}
func lookupPath(values map[string]any, path string) (any, bool) {
	var current any = values
	for _, part := range strings.Split(path, ".") {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}
