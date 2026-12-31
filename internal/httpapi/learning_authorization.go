package httpapi

import (
	"context"
	"net/http"

	"github.com/sisflow/learning-module/internal/ai"
)

// LearningResourceAuthorizer is the HTTP adapter to the single shared
// AuthorizationService. It deliberately exposes no client-supplied identity.
type LearningResourceAuthorizer interface {
	AuthorizeUserOperation(context.Context, string, string, string) (ai.UserOperationAuthorizationDecision, error)
}

func requireLearningResourceAccess(w http.ResponseWriter, r *http.Request, authorizer LearningResourceAuthorizer, operation, resourceType, resourceID string) bool {
	if authorizer == nil {
		http.Error(w, "learning resource AuthorizationService is unavailable", http.StatusServiceUnavailable)
		return false
	}
	decision, err := authorizer.AuthorizeUserOperation(r.Context(), operation, resourceType, resourceID)
	if err != nil {
		http.Error(w, "learning resource authorization could not be evaluated", http.StatusServiceUnavailable)
		return false
	}
	if decision.Outcome != "allowed" {
		http.Error(w, "learning resource access is not allowed", http.StatusForbidden)
		return false
	}
	return true
}
