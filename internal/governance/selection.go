package governance

import (
	"context"
	"fmt"
)

// GraphReference identifies one immutable, published Governance graph version.
type GraphReference struct {
	GraphID string `json:"graph_id"`
	Version int    `json:"version"`
}

// GraphSelection is the server-side active Governance configuration. A process
// pins these exact versions when it starts; later config changes affect only
// newly created processes.
type GraphSelection struct {
	Organization GraphReference `json:"organization"`
	Policy       GraphReference `json:"policy"`
	Workflow     GraphReference `json:"workflow"`
}

func (s GraphSelection) Validate() error {
	refs := []struct {
		name string
		ref  GraphReference
	}{
		{"organization", s.Organization},
		{"policy", s.Policy},
		{"workflow", s.Workflow},
	}
	for _, item := range refs {
		if !validID(item.ref.GraphID) {
			return fmt.Errorf("governance.%s.graph_id is required and must be a valid graph ID", item.name)
		}
		if item.ref.Version < 1 {
			return fmt.Errorf("governance.%s.version must be greater than zero", item.name)
		}
	}
	return nil
}

// ValidatePublished checks that all configured graph references exist, are
// published, and satisfy their registered contracts before the server starts.
func (s *GraphStore) ValidatePublished(ctx context.Context, selection GraphSelection) error {
	if err := selection.Validate(); err != nil {
		return err
	}
	refs := []struct {
		kind GraphType
		name string
		ref  GraphReference
	}{
		{GraphOrganization, "organization", selection.Organization},
		{GraphPolicy, "policy", selection.Policy},
		{GraphWorkflow, "workflow", selection.Workflow},
	}
	for _, item := range refs {
		_, status, err := s.Get(ctx, item.kind, item.ref.GraphID, item.ref.Version)
		if err != nil {
			return fmt.Errorf("load configured Governance %s graph %s v%d: %w", item.name, item.ref.GraphID, item.ref.Version, err)
		}
		if status != "published" {
			return fmt.Errorf("configured Governance %s graph %s v%d is %q, expected published", item.name, item.ref.GraphID, item.ref.Version, status)
		}
	}
	return nil
}
