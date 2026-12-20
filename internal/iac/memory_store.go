package iac

import (
	"context"
	"fmt"
	"sync"

	"github.com/sisflow/learning-module/internal/governance"
)

// MemorySnapshotStore is intended for deterministic tests and local simulations.
// Production must provide a repository backed by published graph storage.
type MemorySnapshotStore struct {
	mu      sync.RWMutex
	Current Snapshot
	History []governance.OrganizationGraph
}

func (m *MemorySnapshotStore) LoadSnapshot(context.Context) (Snapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.Current, nil
}
func (m *MemorySnapshotStore) LoadOrganization(context.Context) (governance.OrganizationGraph, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.Current.Organization, nil
}
func (m *MemorySnapshotStore) SaveOrganizationVersion(_ context.Context, org governance.OrganizationGraph, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if org.Version != m.Current.Organization.Version+1 {
		return fmt.Errorf("organization version must increment by one")
	}
	m.History = append(m.History, m.Current.Organization)
	m.Current.Organization = org
	return nil
}

type MemoryObjectStore map[string]Object

func (m MemoryObjectStore) ResolveObject(_ context.Context, ref ObjectRef) (Object, error) {
	key := ref.Type + ":" + ref.ID
	object, ok := m[key]
	if !ok {
		return Object{}, ErrObjectNotFound
	}
	return object, nil
}

type MemoryIdentity string

func (m MemoryIdentity) ResolveSubjectID(context.Context) (string, error) {
	if string(m) == "" {
		return "", ErrIdentityUnavailable
	}
	return string(m), nil
}

type MemoryAudit struct {
	mu        sync.Mutex
	Decisions []AccessDecision
}

func (m *MemoryAudit) WriteAccessDecision(_ context.Context, decision AccessDecision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Decisions = append(m.Decisions, decision)
	return nil
}

// SnapshotObjectResolver resolves identity objects from Organization Graph and
// delegates domain objects to the host application's authoritative resolver.
type DomainObjectResolver interface {
	ResolveDomainObject(context.Context, ObjectRef) (Object, error)
}
type SnapshotObjectResolver struct {
	Snapshots SnapshotSource
	Domain    DomainObjectResolver
}

func (r SnapshotObjectResolver) ResolveObject(ctx context.Context, ref ObjectRef) (Object, error) {
	if r.Snapshots == nil {
		return Object{}, ErrObjectNotFound
	}
	snapshot, err := r.Snapshots.LoadSnapshot(ctx)
	if err != nil {
		return Object{}, err
	}
	switch ref.Type {
	case "subject":
		for _, subject := range snapshot.Subjects {
			if subject.ID == ref.ID && subject.Status == "active" {
				return Object{Ref: ref, Attributes: map[string]any{"kind": subject.Kind, "status": subject.Status}}, nil
			}
		}
		return Object{}, ErrObjectNotFound
	case "role":
		for _, role := range snapshot.Organization.Roles {
			if role.ID == ref.ID {
				return Object{Ref: ref, Attributes: map[string]any{"name": role.Name}}, nil
			}
		}
		return Object{}, ErrObjectNotFound
	case "role_assignment":
		for _, assignment := range snapshot.Organization.RoleAssignments {
			if assignment.ID == ref.ID && assignment.Status == "active" {
				return Object{Ref: ref, Attributes: map[string]any{"scope": assignment.Scope}}, nil
			}
		}
		return Object{}, ErrObjectNotFound
	default:
		if r.Domain == nil {
			return Object{}, ErrObjectNotFound
		}
		return r.Domain.ResolveDomainObject(ctx, ref)
	}
}

type MemoryDomainObjects map[string]Object

func (m MemoryDomainObjects) ResolveDomainObject(_ context.Context, ref ObjectRef) (Object, error) {
	object, ok := m[ref.Type+":"+ref.ID]
	if !ok {
		return Object{}, ErrObjectNotFound
	}
	return object, nil
}

func (m MemoryObjectStore) ResolveDomainObject(ctx context.Context, ref ObjectRef) (Object, error) {
	return m.ResolveObject(ctx, ref)
}

type StaticRolePermissions map[string][]string

func (m StaticRolePermissions) PermissionsForRole(_ context.Context, roleID string) ([]string, error) {
	permissions, ok := m[roleID]
	if !ok {
		return nil, fmt.Errorf("AI role %q has no configured allowlist", roleID)
	}
	return append([]string(nil), permissions...), nil
}
func (m *MemorySnapshotStore) LoadPinnedSnapshot(_ context.Context, selection GraphVersionSelection) (Snapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.Current.Organization.ID != selection.OrganizationGraphID || m.Current.Organization.Version != selection.OrganizationVersion ||
		m.Current.Policy.ID != selection.PolicyGraphID || m.Current.Policy.Version != selection.PolicyVersion {
		return Snapshot{}, fmt.Errorf("requested pinned graph versions are not present in memory snapshot")
	}
	return m.Current, nil
}
