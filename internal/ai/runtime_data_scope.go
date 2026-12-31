package ai

import (
	"errors"
	"strings"
)

// legacySingleUserStorageKey is the historical storage partition key for
// existing single-user rows. It is not an authorization principal, actor, or
// Organization Graph participant. Keep its use confined to storage adapters.
const legacySingleUserStorageKey = "local-user"

// RuntimeDataScope identifies the storage partition whose data an AI runtime
// operation may read or mutate. It is separate from the acting Governance
// participant and from notification recipients. A scope is not an authorization
// principal or an organizational role.
type RuntimeDataScope struct {
	storageKey string
}

// NewRuntimeDataScope creates an explicit data scope. Empty scopes are rejected
// so runtime code cannot silently fall back to a synthetic identity.
func NewRuntimeDataScope(storageKey string) (RuntimeDataScope, error) {
	storageKey = strings.TrimSpace(storageKey)
	if storageKey == "" {
		return RuntimeDataScope{}, errors.New("runtime data scope is required")
	}
	return RuntimeDataScope{storageKey: storageKey}, nil
}

// LegacySingleUserDataScope is a temporary compatibility adapter for the
// existing single-user storage partition. The returned value is a data-scope
// key only; it must never be used as an AuthorizationPrincipal or Governance
// participant. New storage ownership must replace this adapter in a later step.
func LegacySingleUserDataScope() RuntimeDataScope {
	return RuntimeDataScope{storageKey: "local-user"}
}

// StorageKey returns the explicit storage partition key, or an error for an
// uninitialized scope.
func (s RuntimeDataScope) StorageKey() (string, error) {
	key := strings.TrimSpace(s.storageKey)
	if key == "" {
		return "", errors.New("runtime data scope is required")
	}
	return key, nil
}

// RuntimeRecipient identifies where a user-facing notification is delivered.
// It is not a data scope and is not the acting AI participant.
type RuntimeRecipient struct {
	key string
}

// LegacySingleUserNotificationRecipient is a temporary compatibility adapter
// for the existing single-user notification inbox. It must not be used as an
// AuthorizationPrincipal or Governance participant.
func LegacySingleUserNotificationRecipient() RuntimeRecipient {
	return RuntimeRecipient{key: "local-user"}
}

// Key returns the recipient routing key, or an error for an uninitialized value.
func (r RuntimeRecipient) Key() (string, error) {
	key := strings.TrimSpace(r.key)
	if key == "" {
		return "", errors.New("runtime notification recipient is required")
	}
	return key, nil
}
