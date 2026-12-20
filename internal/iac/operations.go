package iac

import (
	"fmt"
	"sort"

	"github.com/sisflow/learning-module/internal/governance"
)

// OperationSource is the IAC boundary for the operation catalogue.
// IAC authorization depends on this contract, not on where operations are stored.
type OperationSource interface {
	ListOperations() ([]Operation, error)
}

// GovernanceCommandRegistrySource is the current adapter. It projects the
// existing Governance CommandRegistry into the IAC operation model.
// This adapter is intentionally replaceable by a JSON- or PostgreSQL-backed
// source without changing the IAC evaluator.
type GovernanceCommandRegistrySource struct {
	Registry *governance.CommandRegistry
}

func (s GovernanceCommandRegistrySource) ListOperations() ([]Operation, error) {
	if s.Registry == nil {
		return nil, fmt.Errorf("Governance CommandRegistry is not configured")
	}
	descriptors := s.Registry.List()
	operations := make([]Operation, 0, len(descriptors))
	for _, descriptor := range descriptors {
		operations = append(operations, Operation{
			ID:             descriptor.ID,
			Description:    descriptor.Description,
			ExecutionState: descriptor.ExecutionState,
			Source:         "governance.CommandRegistry",
		})
	}
	sort.Slice(operations, func(i, j int) bool {
		return operations[i].ID < operations[j].ID
	})
	return operations, nil
}
