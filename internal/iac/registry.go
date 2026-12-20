package iac

import (
	"fmt"
	"sync"
)

// CatalogRegistry is the extension point for domain services. A service may
// register its real object types and operations without granting any access.
// Grants remain exclusively sourced from published Policy Graph rules.
type CatalogRegistry struct {
	mu          sync.RWMutex
	objectTypes map[string]ObjectType
	operations  map[string]Operation
}

func NewCatalogRegistry() *CatalogRegistry {
	return &CatalogRegistry{objectTypes: map[string]ObjectType{}, operations: map[string]Operation{}}
}

func (r *CatalogRegistry) RegisterObjectType(item ObjectType) error {
	if r == nil {
		return fmt.Errorf("IAC catalog registry is nil")
	}
	if !validIdentifier(item.ID) || item.Description == "" {
		return fmt.Errorf("object type ID and description are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.objectTypes[item.ID]; exists {
		return fmt.Errorf("object type %q already registered", item.ID)
	}
	if item.Source == "" {
		item.Source = "domain_service"
	}
	r.objectTypes[item.ID] = item
	return nil
}

func (r *CatalogRegistry) RegisterOperation(item Operation) error {
	if r == nil {
		return fmt.Errorf("IAC catalog registry is nil")
	}
	if !validIdentifier(item.ID) || item.Description == "" {
		return fmt.Errorf("operation ID and description are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.operations[item.ID]; exists {
		return fmt.Errorf("operation %q already registered", item.ID)
	}
	if item.Source == "" {
		item.Source = "domain_service"
	}
	r.operations[item.ID] = item
	return nil
}

func (r *CatalogRegistry) ContainsObjectType(id string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.objectTypes[id]
	return ok
}
func (r *CatalogRegistry) ContainsOperation(id string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.operations[id]
	return ok
}
func (r *CatalogRegistry) ObjectTypes() []ObjectType {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ObjectType, 0, len(r.objectTypes))
	for _, item := range r.objectTypes {
		out = append(out, item)
	}
	return out
}
func (r *CatalogRegistry) Operations() []Operation {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Operation, 0, len(r.operations))
	for _, item := range r.operations {
		out = append(out, item)
	}
	return out
}
