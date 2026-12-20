package governance

import "context"

// IACAccessRequest is the dependency-neutral authorization contract consumed
// by Governance. The caller supplies only server-resolved actor identity and
// graph pins loaded from the persisted process.
type IACAccessRequest struct {
	SubjectID           string
	OperationID         string
	ObjectType          string
	ObjectID            string
	Resource            string
	TargetSubjectID     string
	Attributes          map[string]any
	OrganizationGraphID string
	OrganizationVersion int
	PolicyGraphID       string
	PolicyVersion       int
}

type IACAccessDecision struct {
	Allowed bool
	Effect  string
	Reason  string
}

type IACAccessAuthorizer interface {
	AuthorizeGovernance(context.Context, IACAccessRequest) (IACAccessDecision, error)
}
